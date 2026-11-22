package media

import (
	"testing"
	"time"

	"mti-sip-phone/internal/video"
)

// 占位画面的接管条件（REQ-VIDEO-005）：摄像头禁用要发，摄像头打不开/不出帧也要发。
func TestPlaceholderNeeded(t *testing.T) {
	fresh := time.Now().UnixNano()
	old := time.Now().Add(-3 * time.Second).UnixNano()

	cases := []struct {
		name     string
		send     bool
		captured int64
		startAgo time.Duration
		want     bool
	}{
		{"摄像头禁用（sendEnabled=false）→ 发占位", false, 0, time.Hour, true},
		{"摄像头禁用即使刚出过帧 → 仍按禁用口径发占位", false, fresh, time.Hour, true},
		{"正常出帧 → 不发占位", true, fresh, time.Hour, false},
		{"要发视频但从未出帧且已过宽限 → 发占位", true, 0, 3 * time.Second, true},
		{"要发视频但从未出帧、仍在宽限内 → 先不发", true, 0, 0, false},
		{"出过帧但已停 3 秒（驱动卡死）→ 发占位", true, old, time.Hour, true},
	}
	for _, c := range cases {
		v := &VideoEngine{startAt: time.Now().Add(-c.startAgo)}
		v.sendEnabled.Store(c.send)
		if c.captured != 0 {
			v.captureFrameAt.Store(c.captured)
		}
		if got := v.placeholderNeeded(); got != c.want {
			t.Errorf("%s: placeholderNeeded()=%v，期望 %v", c.name, got, c.want)
		}
	}
}

// 冻结帧：摄像头停帧时占位循环要拿到最后一帧真实画面，而不是发灰块把它覆盖掉。
func TestFreezeFrameStash(t *testing.T) {
	var v VideoEngine
	var dst *video.YUV420P

	if got := v.freezeFrame(&dst); got != nil {
		t.Fatalf("还没有任何真实帧时应返回 nil，实际 %dx%d", got.W, got.H)
	}

	f := video.NewYUV420P(4, 4)
	for i := range f.Y {
		f.Y[i] = byte(i)
	}
	for i := range f.U {
		f.U[i] = 0x11
	}
	for i := range f.V {
		f.V[i] = 0x22
	}
	v.stashFreezeFrame(f)

	got := v.freezeFrame(&dst)
	if got == nil || got.W != 4 || got.H != 4 {
		t.Fatalf("冻结帧尺寸不对: %+v", got)
	}
	for i := range f.Y {
		if got.Y[i] != f.Y[i] {
			t.Fatalf("Y[%d]=%d，与采集帧 %d 不一致", i, got.Y[i], f.Y[i])
		}
	}
	for i := range f.U {
		if got.U[i] != 0x11 || got.V[i] != 0x22 {
			t.Fatalf("色度[%d] 与采集帧不一致", i)
		}
	}

	// 返回的必须是拷贝：调用方（编码器）可能改写缓冲
	got.Y[0] = 0xFF
	if again := v.freezeFrame(&dst); again.Y[0] == 0xFF {
		t.Fatal("freezeFrame 返回的应是一份拷贝")
	}

	// 采集分辨率变了要重建缓冲
	big := video.NewYUV420P(6, 6)
	for i := range big.Y {
		big.Y[i] = 0x77
	}
	v.stashFreezeFrame(big)
	got = v.freezeFrame(&dst)
	if got.W != 6 || got.H != 6 || got.Y[0] != 0x77 {
		t.Fatalf("换了分辨率后冻结帧不对: %dx%d Y0=%d", got.W, got.H, got.Y[0])
	}
}
