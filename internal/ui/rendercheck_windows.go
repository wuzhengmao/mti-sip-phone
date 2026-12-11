//go:build windows

package ui

import (
	"syscall"
	"unsafe"
)

// mainWindowBlank 判断主窗口当前是否「整片空白、没有出画面」。
//
// 背景（真机缺陷，2026-12-10）：Fyne/GLFW 没有任何「GL 上下文已失效」的
// 通知——进程长时间运行时经历远程桌面会话切换 / 休眠唤醒之后，那条 WGL
// 上下文可能已经画不出东西：窗口照样显示、标题栏正常，但客户区整片纯白
// （DWM 上是一张空表面，连 Fyne 的深色背景都没画上），任何重绘、
// InvalidateRect 都救不回来。实测同一 exe 新起一个进程渲染完全正常，
// 说明是**该进程的图形上下文**死了，而不是构建或系统的问题。唯一的恢复
// 办法是重建 GL 上下文——Fyne 没有重建 API，只能重启进程（见
// App.watchMainRender）。
//
// 判定方法：PrintWindow(PW_RENDERFULLCONTENT) 读窗口在 DWM 里的合成结果
// （不受遮挡影响、不依赖窗口线程处理 WM_PRINT），抽样检查像素——**全部是
// 同一种很亮的颜色**才算空白。正常界面是深色主题 + 文字/按钮，不可能整片
// 同色，因此不会误判。
func mainWindowBlank() bool {
	hwnd := findWindowByTitlePrefix(appDisplayName)
	if hwnd == 0 {
		return false
	}
	user32 := syscall.NewLazyDLL("user32.dll")
	if r, _, _ := user32.NewProc("IsWindowVisible").Call(hwnd); r == 0 {
		return false // 已隐藏：不判（比如刚进了通话）
	}
	if r, _, _ := user32.NewProc("IsIconic").Call(hwnd); r != 0 {
		return false // 最小化
	}
	var rc struct{ Left, Top, Right, Bottom int32 }
	if r, _, _ := user32.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&rc))); r == 0 {
		return false
	}
	w, h := int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
	if w <= 0 || h <= 0 {
		return false
	}

	hdcScreen, _, _ := user32.NewProc("GetDC").Call(0)
	if hdcScreen == 0 {
		return false
	}
	defer user32.NewProc("ReleaseDC").Call(0, hdcScreen) //nolint:errcheck

	gdi32 := syscall.NewLazyDLL("gdi32.dll")
	hdcMem, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(hdcScreen)
	if hdcMem == 0 {
		return false
	}
	defer gdi32.NewProc("DeleteDC").Call(hdcMem) //nolint:errcheck

	// 32 位自上而下 DIB：直接按行扫描，不用翻行
	var bmi struct {
		Size          uint32
		Width         int32
		Height        int32
		Planes        uint16
		BitCount      uint16
		Compression   uint32
		SizeImage     uint32
		XPelsPerMeter int32
		YPelsPerMeter int32
		ClrUsed       uint32
		ClrImportant  uint32
		Colors        uint32
	}
	bmi.Size = 40
	bmi.Width = int32(w)
	bmi.Height = int32(-h)
	bmi.Planes = 1
	bmi.BitCount = 32

	var bits unsafe.Pointer
	dib, _, _ := gdi32.NewProc("CreateDIBSection").Call(hdcMem,
		uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		return false
	}
	defer gdi32.NewProc("DeleteObject").Call(dib) //nolint:errcheck
	old, _, _ := gdi32.NewProc("SelectObject").Call(hdcMem, dib)
	defer gdi32.NewProc("SelectObject").Call(hdcMem, old) //nolint:errcheck

	const pwRenderFullContent = 2
	if r, _, _ := user32.NewProc("PrintWindow").Call(hwnd, hdcMem, pwRenderFullContent); r == 0 {
		return false // 取不到画面时不判（宁可漏报，不要误重启）
	}

	pix := unsafe.Slice((*uint32)(bits), w*h)
	return blankPixels(pix)
}

// blankPixels 判断一批 32 位像素（忽略 alpha）是否符合「空表面」的特征：
// **整片都是同一种很亮的颜色**。正常界面是深色主题 + 文字/按钮，不可能
// 整片同色，因此不会误判。
//
// 独立成纯函数便于单测（真机缺陷见 mainWindowBlank 的说明）。
func blankPixels(pix []uint32) bool {
	if len(pix) == 0 {
		return false
	}
	first := pix[0] & 0x00FFFFFF
	r0, g0, b0 := byte(first>>16), byte(first>>8), byte(first)
	if r0 < 0xE0 || g0 < 0xE0 || b0 < 0xE0 {
		return false // 不是「很亮的底色」：有人画了东西
	}
	const step = 7 // 抽样步长：640x1240 约 11 万个样本，够用且快
	diff, total := 0, 0
	for i := 0; i < len(pix); i += step {
		total++
		if pix[i]&0x00FFFFFF != first {
			diff++
		}
	}
	// 允许 ≤1% 的差异像素（抗锯齿边角），再多就是真在画界面
	return diff*100 <= total
}