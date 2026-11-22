package video

import (
	"context"
	"time"
)

// 内置视频测试画面（彩条）。
//
// 用途：没有可用摄像头时（没插摄像头、被别的程序占用、虚拟摄像头格式不兼容）
// 仍能验证**整条视频链路**——本地回显、编码、RTP 发送、对端解码，看到的是一张
// 确定的画面，能立刻分辨"没画面"是采集的问题还是传输的问题。
// 在设备列表里显示为「内置测试画面（彩条）」，选中即用，不依赖任何硬件与驱动。
const (
	// TestPatternID 测试画面的稳定设备 ID（配置里持久化；与真实设备路径不冲突，
	// DirectShow 路径/@device: 开头，Linux 是 /dev/video*）。
	TestPatternID = "builtin:test-pattern"
	// TestPatternName 设备列表里的展示名（配置里的 cameraName 也存它）。
	TestPatternName = "内置测试画面（彩条）"
)

// testPatternBars 八色彩条（BT.601 的 Y/U/V）。
var testPatternBars = [8][3]byte{
	{235, 128, 128}, // 白
	{210, 16, 146},  // 黄
	{170, 166, 16},  // 青
	{145, 54, 34},   // 绿
	{106, 202, 222}, // 品红
	{81, 90, 240},   // 红
	{41, 240, 110},  // 蓝
	{16, 128, 128},  // 黑
}

// testPatternCamera 内置测试画面摄像头（实现 Camera 接口）。
//
// 画面 = 上部八色彩条（静止）+ 底部指示带里一个从左向右缓慢移动的白块。
// 白块不是装饰：纯静止画面无法区分"采集在出帧"和"链路卡死画面不动"。
type testPatternCamera struct {
	w, h, fps int
	next      time.Time
	phase     float64 // 白块位置 0..1（2 秒扫一遍）
	baseY     []byte  // 静态 Y 平面
	baseU     []byte
	baseV     []byte
	bandH     int // 底部指示带高度
	markW     int // 移动白块宽度
	closed    bool
}

func newTestPatternCamera(w, h, fps int) *testPatternCamera {
	if w < 2 {
		w = 2
	}
	if h < 2 {
		h = 2
	}
	w &^= 1 // I420 宽高取偶数
	h &^= 1
	if fps <= 0 {
		fps = 25
	}
	c := &testPatternCamera{w: w, h: h, fps: fps}
	c.bandH = h / 16
	if c.bandH < 4 {
		c.bandH = 4
	}
	if c.bandH > h/4 {
		c.bandH = h / 4
	}
	c.markW = w / 16
	if c.markW < 4 {
		c.markW = 4
	}
	c.baseY = make([]byte, w*h)
	c.baseU = make([]byte, (w/2)*(h/2))
	c.baseV = make([]byte, (w/2)*(h/2))
	c.drawStatic()
	c.next = time.Now()
	return c
}

// drawStatic 画静态部分：上部彩条、底部深灰指示带；色度按 2x2 块填。
func (c *testPatternCamera) drawStatic() {
	bandTop := c.h - c.bandH
	for y := 0; y < bandTop; y++ {
		row := c.baseY[y*c.w : (y+1)*c.w]
		for x := 0; x < c.w; x++ {
			row[x] = testPatternBars[x*8/c.w][0]
		}
	}
	for y := bandTop; y < c.h; y++ {
		row := c.baseY[y*c.w : (y+1)*c.w]
		for x := range row {
			row[x] = 32
		}
	}
	cw, ch := c.w/2, c.h/2
	for by := 0; by < ch; by++ {
		yy := by * 2
		for bx := 0; bx < cw; bx++ {
			x := bx * 2
			var u, v byte = 128, 128
			if yy < bandTop {
				bar := testPatternBars[x*8/c.w]
				u, v = bar[1], bar[2]
			}
			c.baseU[by*cw+bx] = u
			c.baseV[by*cw+bx] = v
		}
	}
}

// Format 请求的分辨率与帧率（测试画面按请求值精确输出）。
func (c *testPatternCamera) Format() (w, h, fps int) { return c.w, c.h, c.fps }

// ReadFrame 按 fps 节拍返回一帧 I420（第一帧不等待）。
func (c *testPatternCamera) ReadFrame(ctx context.Context) (*YUV420P, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if wait := time.Until(c.next); wait > 0 {
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	interval := time.Second / time.Duration(c.fps)
	if now := time.Now(); now.After(c.next.Add(interval)) {
		// 落后太多（比如系统休眠）：从现在重新计时，别补跑一串帧
		c.next = now.Add(interval)
	} else {
		c.next = c.next.Add(interval)
	}

	dst := NewYUV420P(c.w, c.h)
	copy(dst.Y, c.baseY)
	copy(dst.U, c.baseU)
	copy(dst.V, c.baseV)

	// 底部移动白块：证明采集循环在持续出帧
	bandTop := c.h - c.bandH
	span := c.w - c.markW
	if span < 1 {
		span = 1
	}
	mx := int(c.phase * float64(span))
	for y := bandTop; y < c.h; y++ {
		row := dst.Y[y*c.w : (y+1)*c.w]
		for x := mx; x < mx+c.markW && x < c.w; x++ {
			row[x] = 235
		}
	}
	c.phase += 1.0 / (2 * float64(c.fps)) // 2 秒扫一遍
	if c.phase >= 1 {
		c.phase -= 1
	}
	return dst, nil
}

// Close 测试画面没有设备可释放，幂等。
func (c *testPatternCamera) Close() error {
	c.closed = true
	return nil
}
