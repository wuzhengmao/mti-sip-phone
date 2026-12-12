//go:build windows

package ui

import "testing"

// blankPixels 的判据（真机缺陷：GL 上下文失效后窗口整片纯白）。
func TestBlankPixels(t *testing.T) {
	const white = 0xFFFFFFFF
	const dark = 0xFF202020

	mk := func(n int, v uint32) []uint32 {
		p := make([]uint32, n)
		for i := range p {
			p[i] = v
		}
		return p
	}

	cases := []struct {
		name string
		pix  []uint32
		want bool
	}{
		{"全白 = 空白", mk(10000, white), true},
		{"纯白但不透明位为 0 也算空白（忽略 alpha）", mk(10000, 0x00FFFFFF), true},
		{"深色 = 正常界面", mk(10000, dark), false},
		{"全白里有一条深色文字行 = 正常界面", func() []uint32 {
			p := mk(10000, white)
			for i := 5000; i < 6000; i++ { // 中间 10% 深色（文字/按钮）
				p[i] = dark
			}
			return p
		}(), false},
		{"极少量抗锯齿差异仍按空白算", func() []uint32 {
			p := mk(10000, white)
			for i := 5000; i < 5050; i++ { // 中间 0.5% 的近白杂色
				p[i] = 0xFFF0F0F0
			}
			return p
		}(), true},
		{"空切片不判空白", nil, false},
	}
	for _, c := range cases {
		if got := blankPixels(c.pix); got != c.want {
			t.Errorf("%s: blankPixels()=%v，期望 %v", c.name, got, c.want)
		}
	}
}