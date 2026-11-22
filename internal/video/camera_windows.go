//go:build video && cgo && windows

package video

import (
	"context"
	"fmt"
	"image"
	"sync"
	"time"

	"github.com/pion/mediadevices/pkg/io/video"
	"github.com/pion/mediadevices/pkg/prop"

	"mti-sip-phone/internal/logx"
	// DirectShow 摄像头驱动：仓库内的一份实现（从 mediadevices 的
	// pkg/driver/camera 复制，补上了上游漏写的 STDMETHODCALLTYPE 调用约定）
	// ——**amd64 与 386 共用**。不能改回上游的 camera 包：它在 i686 上编不过，
	// windows-386 会再次丢摄像头。枚举与打开走 dshow.List / dshow.NewDevice
	//（每次实时枚举，不经过 mediadevices 管理器的一次性注册缓存）。
	"mti-sip-phone/internal/video/dshow"
)

// Windows 摄像头：DirectShow（cgo + C++，链接 mingw 自带的
// strmiids/ole32/oleaut32/quartz）。
//
// ⚠️ 上游 mediadevices 的 camera 驱动在 i686 上编不过（回调漏写
// STDMETHODCALLTYPE，与 qedit.h 的 __stdcall 冲突），所以本仓库内保留了一份
// 修好的副本（internal/video/dshow），两个架构都走它。
//
// 枚举与打开都走 dshow.List / dshow.NewDevice——**每次实时枚举**，应用运行
// 期间摄像头关闭/拔出/插入都会反映到设备列表（不走 mediadevices 管理器
// 的一次性注册缓存）。设备 ID 现在是 DirectShow 设备路径（稳定标识）；
// 配置里仍存设备**名称**，打开时按 ID → 名称逐级回退（PickCamera）。

// 包级串行化：DirectShow 同一设备不能并发打开，且上一路 Close 未完成时
// 立刻开下一路会失败。用一把锁把 Open/Close 串起来。
var cameraOpenMu sync.Mutex

type windowsCamera struct {
	drv      dshow.Device
	reader   video.Reader
	w, h     int
	fps      int
	closed   bool
	lastRead time.Time
}

// cameraSupported Windows（cgo）有 DirectShow 采集后端，amd64 / 386 皆可。
func cameraSupported() bool { return true }

func listCameras() ([]CameraInfo, error) {
	list, err := dshow.List()
	if err != nil {
		return nil, err
	}
	out := make([]CameraInfo, 0, len(list))
	for _, d := range list {
		out = append(out, CameraInfo{ID: d.ID, Name: d.Name})
	}
	return out, nil
}

func openCamera(id string, w, h, fps int) (Camera, error) {
	cameraOpenMu.Lock()
	defer cameraOpenMu.Unlock()

	// 每次实时枚举：配置里存的旧 ID（历史随机 UUID）或名称都可能对不上，
	// 按「ID（设备路径）精确匹配 → 名称匹配 → 第一个设备」回退。
	list, err := dshow.List()
	if err != nil {
		return nil, fmt.Errorf("枚举摄像头失败: %w", err)
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("未找到可用摄像头")
	}
	target := list[0].ID
	for _, d := range list {
		if d.ID == id || d.Name == id {
			target = d.ID
			break
		}
	}
	drv := dshow.NewDevice(target)

	// 格式与分辨率都由 C 侧在设备支持的能力里协商回退：
	// 格式 NV12 → YUY2 → RGB24 → RGB32（RGB 是 OBS 这类虚拟摄像头的兜底），
	// 分辨率优先精确匹配、否则就近选择。
	//
	// ⚠️ 只尝试一次、不再由 Go 侧按格式循环重开：协商已经覆盖了
	// "摄像头只支持 YUY2/RGB" 的情况，反复 Open/Close 反而更慢。
	if err := drv.Open(); err != nil {
		return nil, fmt.Errorf("打开设备失败（可能被其他程序占用）: %w", err)
	}
	reader, err := drv.VideoRecord(prop.Media{
		Video: prop.Video{
			Width:     w,
			Height:    h,
			FrameRate: float32(fps),
			// FrameFormat 留空 = 由驱动按优先级挑
		},
	})
	if err != nil {
		_ = drv.Close()
		return nil, fmt.Errorf("启动摄像头采集失败: %w", err)
	}
	// 实际协商结果可能与请求不同（虚拟摄像头常常只给固定几档尺寸）；
	// Format() 必须上报实际值，否则编码器会按错误尺寸建、读到越界内存。
	info := drv.Info()
	logx.Logger().Info("摄像头已打开",
		"id", id, "格式", string(info.Format),
		"实际", fmt.Sprintf("%dx%d@%d", info.Width, info.Height, fps),
		"请求", fmt.Sprintf("%dx%d@%d", w, h, fps))
	return &windowsCamera{drv: drv, reader: reader, w: info.Width, h: info.Height, fps: fps}, nil
}

func (c *windowsCamera) Format() (w, h, fps int) { return c.w, c.h, c.fps }

func (c *windowsCamera) ReadFrame(ctx context.Context) (*YUV420P, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	img, release, err := c.reader.Read()
	if err != nil {
		// DirectShow 在设备拔出等情况下会持续报错，避免忙等
		time.Sleep(50 * time.Millisecond)
		return nil, err
	}
	if release != nil {
		defer release()
	}
	if yc, ok := img.(*image.YCbCr); ok {
		return ycbcrToI420(yc), nil
	}
	// RGB24/RGB32（DirectShow 的 BGR 字节序，可能带行填充、可能自下而上）
	if raw, ok := img.(*dshow.RawFrame); ok {
		return bgrToI420(raw.Pix, raw.Stride, raw.Width, raw.Height, raw.BPP, raw.BottomUp), nil
	}
	if rgba, ok := img.(*image.RGBA); ok {
		b := rgba.Bounds()
		return rgbaToI420(rgba.Pix[rgba.PixOffset(b.Min.X, b.Min.Y):], rgba.Stride, b.Dx(), b.Dy()), nil
	}
	return rgbaToI420FromImage(img), nil
}

func (c *windowsCamera) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	cameraOpenMu.Lock()
	defer cameraOpenMu.Unlock()
	return c.drv.Close()
}
