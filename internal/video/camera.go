package video

import (
	"context"

	"mti-sip-phone/internal/logx"
)

// CameraInfo 一个摄像头设备。
//
// Windows 侧的 ID 是 DirectShow 设备路径（稳定标识，跨进程不变）；配置里
// 持久化的是设备**名称**，打开时按「ID 精确匹配 → 名称精确匹配 → 默认设备」
// 逐级回退（见 PickCamera）。
type CameraInfo struct {
	ID   string
	Name string
}

// Camera 已打开的摄像头（单 goroutine 使用）。
type Camera interface {
	// Format 实际生效的分辨率与帧率（可能不等于请求值，设备会就近选择）。
	Format() (w, h, fps int)
	// ReadFrame 阻塞读取一帧并转换为 I420。ctx 取消或读超时返回错误。
	ReadFrame(ctx context.Context) (*YUV420P, error)
	Close() error
}

// ListCameras 枚举摄像头。可能耗时（V4L2 逐个探测 / DirectShow 枚举），
// 调用方必须放进后台 goroutine（与 audio.Manager.Devices 的约定一致）。
//
// 有采集后端时**总是**多给一项「内置测试画面（彩条）」（见 camera_testpattern.go）：
// 没有摄像头 / 摄像头被占用 / 虚拟摄像头格式不兼容时，仍能验证整条视频链路。
// 系统枚举失败也不影响它——此时只返回测试画面并把失败记进日志。
func ListCameras() ([]CameraInfo, error) {
	cams, err := listCameras()
	if !cameraSupported() {
		return cams, err
	}
	if err != nil {
		logx.Logger().Warn("枚举摄像头失败，仅提供内置测试画面", "err", err)
		cams = nil
	}
	out := make([]CameraInfo, 0, len(cams)+1)
	out = append(out, cams...)
	out = append(out, CameraInfo{ID: TestPatternID, Name: TestPatternName})
	return out, nil
}

// OpenCamera 打开指定摄像头；id 为空时取第一个可用设备。
// 内置测试画面（TestPatternID / TestPatternName）走本地生成，不碰任何硬件。
func OpenCamera(id string, w, h, fps int) (Camera, error) {
	if id == TestPatternID || id == TestPatternName {
		return newTestPatternCamera(w, h, fps), nil
	}
	return openCamera(id, w, h, fps)
}

// CameraSupported 当前构建/平台是否支持摄像头采集。
//
// 与 Supported()（编解码能力）区分开：darwin 这类目标**编解码可用、
// 摄像头不可用**（没有采集后端），上层据此把视频呼叫降级为"只收不发"，
// 并把设置页的摄像头选择置灰。
func CameraSupported() bool { return cameraSupported() }

// PickCamera 按 ID → 名称的顺序在枚举结果中挑选设备。
// 返回空字符串表示用系统默认设备（第一个）。
// 设备 ID 不稳定（每次启动可能变），所以名称是更可靠的持久化标识。
func PickCamera(cams []CameraInfo, wantID, wantName string) (id string) {
	if wantID != "" {
		for _, c := range cams {
			if c.ID == wantID {
				return c.ID
			}
		}
	}
	if wantName != "" {
		for _, c := range cams {
			if c.Name == wantName {
				return c.ID
			}
		}
	}
	return ""
}
