package video

import (
	"context"
	"testing"
	"time"
)

// 内置测试画面的单元测试（不需要摄像头，任何平台任何构建配置都能跑）。

func TestTestPatternCameraFrame(t *testing.T) {
	const w, h, fps = 320, 240, 20
	cam := newTestPatternCamera(w, h, fps)
	if gw, gh, gf := cam.Format(); gw != w || gh != h || gf != fps {
		t.Fatalf("Format()=%d,%d,%d，期望 %d,%d,%d", gw, gh, gf, w, h, fps)
	}

	f, err := cam.ReadFrame(context.Background())
	if err != nil {
		t.Fatalf("读帧失败: %v", err)
	}
	if f.W != w || f.H != h || len(f.Y) != w*h || len(f.U) != (w/2)*(h/2) || len(f.V) != (w/2)*(h/2) {
		t.Fatalf("帧尺寸不对: %dx%d Y=%d U=%d V=%d", f.W, f.H, len(f.Y), len(f.U), len(f.V))
	}

	// 八色彩条：每条中心点的亮度应与表一致
	for i := 0; i < 8; i++ {
		x := i*(w/8) + w/16
		got := f.Y[10*w+x]
		if want := testPatternBars[i][0]; got != want {
			t.Fatalf("第 %d 条彩条 Y=%d，期望 %d", i+1, got, want)
		}
	}
	// 底部指示带：应该有高于深灰(32)的移动白块
	bandTop := h - cam.bandH
	hasMark := false
	for y := bandTop; y < h && !hasMark; y++ {
		for x := 0; x < w; x++ {
			if f.Y[y*w+x] == 235 {
				hasMark = true
				break
			}
		}
	}
	if !hasMark {
		t.Fatal("底部指示带里没有移动白块")
	}
}

func TestTestPatternCameraMarkerMoves(t *testing.T) {
	cam := newTestPatternCamera(320, 240, 20)
	f1, err := cam.ReadFrame(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f2, err := cam.ReadFrame(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bandTop := cam.h - cam.bandH
	// 静止区（彩条部分）两帧必须一致
	for y := 0; y < bandTop; y++ {
		for x := 0; x < cam.w; x++ {
			if f1.Y[y*cam.w+x] != f2.Y[y*cam.w+x] {
				t.Fatalf("静止区在 (%d,%d) 发生了变化", x, y)
			}
		}
	}
	// 指示带必须变化（白块在移动）
	same := true
	for y := bandTop; y < cam.h && same; y++ {
		for x := 0; x < cam.w; x++ {
			if f1.Y[y*cam.w+x] != f2.Y[y*cam.w+x] {
				same = false
				break
			}
		}
	}
	if same {
		t.Fatal("底部白块没有移动（两帧指示带完全相同）")
	}
}

func TestOpenCameraTestPattern(t *testing.T) {
	for _, id := range []string{TestPatternID, TestPatternName} {
		cam, err := OpenCamera(id, 64, 48, 10)
		if err != nil {
			t.Fatalf("OpenCamera(%q) 失败: %v", id, err)
		}
		if w, h, _ := cam.Format(); w != 64 || h != 48 {
			t.Fatalf("Format()=%dx%d，期望 64x48", w, h)
		}
		if _, err := cam.ReadFrame(context.Background()); err != nil {
			t.Fatalf("读帧失败: %v", err)
		}
		if err := cam.Close(); err != nil {
			t.Fatalf("Close 失败: %v", err)
		}
	}
}

func TestTestPatternCameraCancel(t *testing.T) {
	// fps=5 → 帧间隔 200ms；首帧立即返回，之后才进入节拍等待
	cam := newTestPatternCamera(64, 48, 5)
	if _, err := cam.ReadFrame(context.Background()); err != nil { // 首帧立即返回
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if _, err := cam.ReadFrame(ctx); err == nil {
		t.Fatal("取消后读帧应返回错误")
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("取消后应立即返回，实际等了 %v", d)
	}
}

// TestListCamerasAlwaysHasTestPattern 有采集后端时必须始终列出测试画面。
func TestListCamerasAlwaysHasTestPattern(t *testing.T) {
	if !cameraSupported() {
		t.Skip("当前构建/平台没有采集后端")
	}
	cams, err := ListCameras()
	if err != nil {
		t.Fatalf("ListCameras 失败: %v", err)
	}
	found := false
	for _, c := range cams {
		if c.ID == TestPatternID && c.Name == TestPatternName {
			found = true
		}
	}
	if !found {
		t.Fatalf("设备列表里没有内置测试画面: %+v", cams)
	}
}
