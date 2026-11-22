package video

import "testing"

// DirectShow 的 RGB24/RGB32 转换（OBS 这类只给 RGB 的虚拟摄像头走这条路）。
// 钉住三件最容易搞错的事：B/R 通道顺序、行尾填充、自下而上的翻转。

// bgrToI420 与 rgbaToI420 必须给出完全相同的结果——两者只差源数据的字节序，
// 这一条同时钉住了 B/R 顺序与 BT.601 系数。
func TestBGRToI420MatchesRGBA(t *testing.T) {
	const w, h = 8, 6
	rgba := make([]byte, w*4*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			o := (y*w + x) * 4
			rgba[o] = byte(x*31 + y*7) // R
			rgba[o+1] = byte(y*40 + x) // G
			rgba[o+2] = byte(x * y * 13)
			rgba[o+3] = 0xff
		}
	}
	want := rgbaToI420(rgba, w*4, w, h)

	for _, bpp := range []int{3, 4} {
		src := make([]byte, w*bpp*h)
		for i := 0; i < w*h; i++ {
			src[i*bpp] = rgba[i*4+2]   // B
			src[i*bpp+1] = rgba[i*4+1] // G
			src[i*bpp+2] = rgba[i*4]   // R
			if bpp == 4 {
				src[i*bpp+3] = 0xff
			}
		}
		got := bgrToI420(src, w*bpp, w, h, bpp, false)
		if got.W != want.W || got.H != want.H {
			t.Fatalf("bpp=%d 尺寸 %dx%d，期望 %dx%d", bpp, got.W, got.H, want.W, want.H)
		}
		for i := range want.Y {
			if got.Y[i] != want.Y[i] {
				t.Fatalf("bpp=%d Y[%d]=%d，期望 %d", bpp, i, got.Y[i], want.Y[i])
			}
		}
		for i := range want.U {
			if got.U[i] != want.U[i] || got.V[i] != want.V[i] {
				t.Fatalf("bpp=%d 色度[%d]=(%d,%d)，期望 (%d,%d)",
					bpp, i, got.U[i], got.V[i], want.U[i], want.V[i])
			}
		}
	}
}

// 纯色像素的黄金值：红/蓝搞反的话 U/V 会整体对调。
func TestBGRToI420ColorOrder(t *testing.T) {
	mk := func(b, g, r byte) []byte {
		buf := make([]byte, 2*3*2) // 2x2 RGB24
		for i := 0; i < 4; i++ {
			buf[i*3], buf[i*3+1], buf[i*3+2] = b, g, r
		}
		return buf
	}
	cases := []struct {
		name    string
		buf     []byte
		y, u, v byte
	}{
		{"红", mk(0, 0, 255), 76, 85, 255},
		{"绿", mk(0, 255, 0), 149, 43, 21},
		{"蓝", mk(255, 0, 0), 28, 255, 107},
	}
	for _, c := range cases {
		got := bgrToI420(c.buf, 6, 2, 2, 3, false)
		if got.Y[0] != c.y || got.U[0] != c.u || got.V[0] != c.v {
			t.Errorf("%s: YUV=(%d,%d,%d)，期望 (%d,%d,%d)",
				c.name, got.Y[0], got.U[0], got.V[0], c.y, c.u, c.v)
		}
	}
}

// 行尾填充不能被当成像素读进来。
func TestBGRToI420Stride(t *testing.T) {
	const w, h, bpp, stride = 4, 4, 3, 16
	tight := make([]byte, w*bpp*h)
	padded := make([]byte, stride*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w*bpp; x++ {
			v := byte(y*40 + x*3)
			tight[y*w*bpp+x] = v
			padded[y*stride+x] = v
		}
		for x := w * bpp; x < stride; x++ {
			padded[y*stride+x] = 0xEE // 填充区的垃圾数据
		}
	}
	a := bgrToI420(tight, w*bpp, w, h, bpp, false)
	b := bgrToI420(padded, stride, w, h, bpp, false)
	for i := range a.Y {
		if a.Y[i] != b.Y[i] {
			t.Fatalf("有填充与无填充的 Y[%d] 不一致: %d vs %d", i, a.Y[i], b.Y[i])
		}
	}
	for i := range a.U {
		if a.U[i] != b.U[i] || a.V[i] != b.V[i] {
			t.Fatalf("有填充与无填充的色度[%d] 不一致", i)
		}
	}
}

// bottomUp 要把源图像上下翻过来（DirectShow 的 biHeight > 0 约定）。
func TestBGRToI420BottomUp(t *testing.T) {
	const w, h = 2, 4
	src := make([]byte, w*3*h)
	for y := 0; y < h; y++ {
		v := byte(20 + y*50)
		for x := 0; x < w; x++ {
			o := (y*w + x) * 3
			src[o], src[o+1], src[o+2] = v, v, v
		}
	}
	top := bgrToI420(src, w*3, w, h, 3, false)
	bottom := bgrToI420(src, w*3, w, h, 3, true)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if bottom.Y[y*w+x] != top.Y[(h-1-y)*w+x] {
				t.Fatalf("翻转后第 %d 行应等于未翻转的第 %d 行", y, h-1-y)
			}
		}
	}
}

// 驱动给的缓冲比一帧还短时不能越界读（只填能填的部分）。
func TestBGRToI420ShortBuffer(t *testing.T) {
	got := bgrToI420(make([]byte, 10), 6, 2, 2, 3, false)
	if got == nil || got.W != 2 || got.H != 2 {
		t.Fatalf("短缓冲应返回同尺寸的黑帧，实际 %+v", got)
	}
}
