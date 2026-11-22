//go:build windows

package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"fyne.io/fyne/v2"
	"golang.org/x/sys/windows/registry"

	"mti-sip-phone/internal/logx"
)

// callWindowProc 转发消息给窗口的原过程（子类化用，见 videoWndProc）。
var callWindowProc = syscall.NewLazyDLL("user32.dll").NewProc("CallWindowProcW")

// screenWorkArea 屏幕工作区尺寸（**物理像素**）——需求 6 用它把视频窗口
// 限制在屏幕的 1/2 以内；调用方按 Canvas().Scale() 换算成 DIP。
// SPI_GETWORKAREA 返回的是工作区（不含任务栏），取不到时回退整屏指标。
func screenWorkArea() (float32, float32) {
	user32 := syscall.NewLazyDLL("user32.dll")
	spi := user32.NewProc("SystemParametersInfoW")
	if spi.Find() == nil {
		var r struct{ Left, Top, Right, Bottom int32 }
		const spiGetWorkArea = 0x0030
		ret, _, _ := spi.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0)
		if ret != 0 {
			w, h := r.Right-r.Left, r.Bottom-r.Top
			if w > 0 && h > 0 {
				return float32(w), float32(h)
			}
		}
	}
	// 回退：整屏指标（SM_CXSCREEN=0 / SM_CYSCREEN=1）
	get := user32.NewProc("GetSystemMetrics")
	if get.Find() != nil {
		return 1280, 800
	}
	cx, _, _ := get.Call(0)
	cy, _, _ := get.Call(1)
	if cx > 0 && cy > 0 {
		return float32(cx), float32(cy)
	}
	return 1280, 800
}

// setTopMost 设置主窗口是否置顶（REQ-UI-008）。
// Fyne 的 RequestAlwaysOnTop 只有置顶没有取消，这里直接用 Win32
// SetWindowPos 按窗口标题查找句柄，实现可撤销的置顶控制。
// 主窗口标题为 "MTI 软电话 - 号码"，按前缀匹配。
func setTopMost(on bool) {
	hwnd := findWindowByTitlePrefix(appDisplayName)
	if hwnd == 0 {
		return
	}

	const (
		hwndTopMost    = ^uintptr(0) // HWND_TOPMOST = -1
		hwndNotTopMost = ^uintptr(1) // HWND_NOTOPMOST = -2
		swpNoMove      = 0x0002
		swpNoSize      = 0x0001
	)
	insertAfter := hwndNotTopMost
	if on {
		insertAfter = hwndTopMost
	}
	user32 := syscall.NewLazyDLL("user32.dll")
	setWindowPos := user32.NewProc("SetWindowPos")
	setWindowPos.Call(hwnd, insertAfter, 0, 0, 0, 0, swpNoMove|swpNoSize)
}

// windowTitleOf 取窗口标题（诊断用）。
func windowTitleOf(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	buf := make([]uint16, 256)
	user32 := syscall.NewLazyDLL("user32.dll")
	user32.NewProc("GetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), 256)
	return syscall.UTF16ToString(buf)
}

// raiseVideoWindow 把视频窗口带到最前面（用户要求：每次打开视频窗口都放最前）。
// 与"置顶"不同——只是这一次显示时抢到前台，之后仍可被其他窗口盖住。
// 窗口刚创建时句柄还没出来，所以带重试（同 placeVideoWindow 的做法）。
func raiseVideoWindow(_ fyne.Window, keepTopmost bool) {
	go func() {
		var hwnd uintptr
		for i := 0; i < 20; i++ {
			if hwnd = findWindowByTitlePrefix(videoWindowTitlePrefix); hwnd != 0 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if hwnd == 0 {
			logx.Logger().Debug("未找到视频窗口句柄，跳过带到前台")
			return
		}
		// 1) 先试激活到前台（用户正在别的程序里打字时，Windows 前台锁多半会拒绝）
		forceForegroundWindow(hwnd)
		// 2) 再抬 Z 序——**这一步才是"不被浏览器挡住"的关键**：
		//    后台进程无法把窗口抬到前台窗口之上，但"临时置顶再取消"可以
		//    （先 HWND_TOPMOST 抬到最顶，随即 HWND_NOTOPMOST 复位成普通窗口，
		//    抬高的 Z 序保留下来）。用户自己开了置顶时就不要取消。
		const (
			hwndTopMost    = ^uintptr(0) // HWND_TOPMOST = -1
			hwndNotTopMost = ^uintptr(1) // HWND_NOTOPMOST = -2
			swpNoMove      = 0x0002
			swpNoSize      = 0x0001
			swpNoActivate  = 0x0010
		)
		user32 := syscall.NewLazyDLL("user32.dll")
		setWindowPos := user32.NewProc("SetWindowPos")
		flags := uintptr(swpNoMove | swpNoSize | swpNoActivate)
		r1, _, _ := setWindowPos.Call(hwnd, hwndTopMost, 0, 0, 0, 0, flags)
		r2 := uintptr(0)
		if !keepTopmost {
			r2, _, _ = setWindowPos.Call(hwnd, hwndNotTopMost, 0, 0, 0, 0, flags)
		}
		// 诊断：置顶调用是否被系统接受、窗口此刻的上一层邻居是谁
		getWindowLong := user32.NewProc("GetWindowLongW")
		getWindow := user32.NewProc("GetWindow")
		ex, _, _ := getWindowLong.Call(hwnd, ^uintptr(19)) // GWL_EXSTYLE = -20
		prev, _, _ := getWindow.Call(hwnd, 3)              // GW_HWNDPREV = 3
		logx.Logger().Info("视频窗口已带到最前", "hwnd", hwnd, "保持置顶", keepTopmost,
			"topmostRet", r1, "notTopmostRet", r2,
			"仍带topmost样式", ex&0x8 != 0, "上方窗口", windowTitleOf(prev))
	}()
}

// setVideoWindowTopmost 视频窗口置顶开关（用户要求，可撤销）。
// 与主窗口的 setTopMost 同套路：按「视频通话」标题前缀找句柄 + SetWindowPos。
// 视频窗口保留系统标题栏，句柄一直在，开关随时生效。
func setVideoWindowTopmost(_ fyne.Window, on bool) {
	hwnd := findWindowByTitlePrefix(videoWindowTitlePrefix)
	if hwnd == 0 {
		logx.Logger().Debug("未找到视频窗口句柄，跳过置顶")
		return
	}
	const (
		hwndTopMost    = ^uintptr(0) // HWND_TOPMOST = -1
		hwndNotTopMost = ^uintptr(1) // HWND_NOTOPMOST = -2
		swpNoMove      = 0x0002
		swpNoSize      = 0x0001
	)
	insertAfter := hwndNotTopMost
	if on {
		insertAfter = hwndTopMost
	}
	user32 := syscall.NewLazyDLL("user32.dll")
	user32.NewProc("SetWindowPos").Call(hwnd, insertAfter, 0, 0, 0, 0, swpNoMove|swpNoSize)
}

// callWindowTitle 通话面板标题（中文）：findWindowByTitlePrefix 依赖
// 「通话面板」前缀定位窗口，Windows 下保持原样。
func callWindowTitle(account string) string {
	title := callWindowTitlePrefix
	if account != "" {
		title += " - " + account
	}
	return title
}

// updateWindowTitle 更新提示窗标题：findWindowByTitlePrefix 依赖
// 「更新提示」前缀定位窗口，必须与 updateWindowTitlePrefix 一致。
func updateWindowTitle() string { return updateWindowTitlePrefix }

// videoWindowTitle 视频窗口标题（显示标题栏、可拖动，故与面板区分前缀）。
func videoWindowTitle(account string) string {
	title := videoWindowTitlePrefix
	if account != "" {
		title += " - " + account
	}
	return title
}

// markTrayQuit Windows 侧不打 IsQuit 标记（保持现状：Fyne 会补 Quit 项）。
func markTrayQuit(item *fyne.MenuItem) {}

// 通话面板固定尺寸（DIP，与 buildCallPanelIfNeeded 的 Resize 保持一致）：
// 126 = 上下 4px 留白 + 行距 2×2px + 三行各 38px（36 紧凑按钮 + 2 行距垫）。
const (
	callPanelWidth = 260
	// callPanelHeight 142 = 上下留白 8 + 三行各 36 + 行间 2 + 2（第 2、3 行整体
	// 下移 2px，用户要求）+ 第一行后的额外 2px。126 时行距被压成 0，按钮上下相连
	// （历史实测）；140 时三行贴得偏上，加 2px 后更透气。
	callPanelHeight     = 144
	callPanelButtonSize = 36
)

// 更新提示窗尺寸（DIP，与 buildUpdatePanelIfNeeded 的 Resize 保持一致）。
const (
	updatePanelWidth  = 340
	updatePanelHeight = 240
)

// 窗口标题前缀：findWindowByTitlePrefix 按前缀定位本进程窗口，
// 必须在标题函数中同样以该前缀开头（见 callWindowTitle / updateWindowTitle）。
const (
	callWindowTitlePrefix   = "通话面板"
	updateWindowTitlePrefix = "更新提示"
	// videoWindowTitlePrefix 视频窗口标题前缀。
	// ⚠️ **必须与 callWindowTitlePrefix 不同**：Windows 靠 strings.HasPrefix
	// 查找窗口，若视频窗口标题也以「通话面板」开头，moveCallWindowToCorner
	// 会把它当成通话面板——去标题栏、钳到 260×126、拉到右下角压在面板上。
	videoWindowTitlePrefix = "视频通话"

	// callPanelMargin 面板距工作区右下角的留白（物理像素）。
	callPanelMargin = 16
)

// moveCallWindowToCorner 把通话面板移动到屏幕右下角（留 16px 边距），
// 并去除窗口装饰。Fyne Show 后窗口异步创建，带重试。
// 注意：必须按"通话面板"前缀查找（此前用精确标题"通话"，标题改为
// "通话面板 - 号码"后永远匹配不到，定位从未生效——bug 修复）。
func moveCallWindowToCorner(w fyne.Window) {
	moveWindowToCorner(w, callWindowTitlePrefix, callPanelWidth, callPanelHeight, positionCallWindow)
}

// placeVideoWindow 把视频窗口摆到**通话面板正上方、右边缘对齐**（只移动）。
//
// 多实例（REQ-NFR-007）：视频跟着**本实例的面板**走（右边缘对齐面板）——面板已按
// 槽位整列左移，所以这里不需要再算槽位；两个实例的视频窗口允许重叠（用户可拖动）。
//
// 尺寸**不在这里设**：窗口有标题栏，SetWindowPos 的宽高是**窗口矩形**，
// 按客户区尺寸设下去会让客户区少掉一条标题栏的高度——宽高比随之改变，
// canvas.Image 的 ImageFillContain 就在左右补出黑边（用户实测"左右各一条黑边"）。
// 尺寸归 Fyne 的 Window.Resize（GLFW 语义是设客户区），本函数只负责位置。
func placeVideoWindow(w fyne.Window) {
	if w == nil {
		return
	}
	scale := w.Canvas().Scale()
	go func() {
		var hwnd uintptr
		for i := 0; i < 20; i++ {
			if hwnd = findWindowByTitlePrefix(videoWindowTitlePrefix); hwnd != 0 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if hwnd == 0 {
			logx.Logger().Debug("未找到视频窗口句柄，跳过定位")
			return
		}
		user32 := syscall.NewLazyDLL("user32.dll")
		type rect struct{ left, top, right, bottom int32 }

		// 目标可见右边缘 / 可见底边；面板优先，找不到时按工作区兜底
		var targetRight, targetBottom int32
		gap := int32(8 * scale)
		if panel := findWindowByTitlePrefix(callWindowTitlePrefix); panel != 0 {
			if pv, pok := visibleRect(panel); pok {
				targetRight = pv.right
				targetBottom = pv.top - gap
			}
		}
		if targetRight == 0 {
			var work rect
			user32.NewProc("SystemParametersInfoW").Call(0x0030, 0, uintptr(unsafe.Pointer(&work)), 0)
			if work.right == 0 {
				return
			}
			targetRight = work.right - callPanelMargin
			targetBottom = work.bottom - int32(callPanelHeight*scale) - callPanelMargin - gap
		}

		move := func() {
			h := findWindowByTitlePrefix(videoWindowTitlePrefix)
			if h == 0 {
				return
			}
			vis, ok := visibleRect(h)
			if !ok {
				return
			}
			var wr rect
			user32.NewProc("GetWindowRect").Call(h, uintptr(unsafe.Pointer(&wr)))
			// 只移动（SWP_NOSIZE）：移动会同时平移窗口矩形与可见矩形，用差值修正
			// 即可，与边框宽度无关。
			x := wr.left + (targetRight - vis.right)
			y := wr.top + (targetBottom - vis.bottom)
			const swpNoSize, swpNoZOrder, swpNoActivate = 0x0001, 0x0004, 0x0010
			// 程序化移动：让"视频窗口锁定"的消息钳制放行（REQ-VIDEO-015）
			videoProgMove.Store(true)
			user32.NewProc("SetWindowPos").Call(h, 0, uintptr(x), uintptr(y), 0, 0,
				swpNoSize|swpNoZOrder|swpNoActivate)
			videoProgMove.Store(false)
			logx.Logger().Debug("视频窗口已摆放",
				"targetRight", targetRight, "targetBottom", targetBottom,
				"vis", fmt.Sprintf("%dx%d@%d,%d", vis.right-vis.left, vis.bottom-vis.top, vis.left, vis.top),
				"pos", fmt.Sprintf("%d,%d", x, y))
		}
		move()
		// 尺寸由 Fyne 异步生效（GLFW 可能稍后再应用一次），延后多次校正位置，
		// 节奏与 moveWindowToCorner 一致。
		for _, delay := range []time.Duration{150 * time.Millisecond, 350 * time.Millisecond, 800 * time.Millisecond} {
			time.Sleep(delay)
			if findWindowByTitlePrefix(videoWindowTitlePrefix) == 0 {
				return
			}
			move()
		}
	}()
}

// visibleRect 窗口的**可见**边界。
// GetWindowRect 含 Windows 10+ 不可见的调整边框（约 8px），带标题栏的窗口
// 比无边框的通话面板在右边多出这一圈——直接按窗口矩形定位就会"右边缘对不齐"。
// 优先用 DWM 的扩展框架边界；取不到（老系统/dwmapi 不可用）时退回窗口矩形。
type winRect struct{ left, top, right, bottom int32 }

func visibleRect(hwnd uintptr) (winRect, bool) {
	var wr winRect
	user32 := syscall.NewLazyDLL("user32.dll")
	if r1, _, _ := user32.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&wr))); r1 == 0 {
		return wr, false
	}
	dwm := syscall.NewLazyDLL("dwmapi.dll")
	if dwm.Load() == nil {
		fn := dwm.NewProc("DwmGetWindowAttribute")
		if fn.Find() == nil {
			var vis winRect
			const dwmwaExtendedFrameBounds = 9
			if r1, _, _ := fn.Call(hwnd, dwmwaExtendedFrameBounds,
				uintptr(unsafe.Pointer(&vis)), unsafe.Sizeof(vis)); r1 == 0 {
				return vis, true
			}
		}
	}
	return wr, true
}

// moveUpdateWindowToCorner 把更新提示窗移动到屏幕右下角（留 16px 边距），
// 并去除窗口装饰；节奏与通话面板一致（句柄异步重试 + 多次延时校正）。
// 尺寸取窗口当前值（内容自适应调整过），而不是固定常量。
func moveUpdateWindowToCorner(w fyne.Window) {
	size := w.Canvas().Size()
	moveWindowToCorner(w, updateWindowTitlePrefix, size.Width, size.Height, positionUpdateWindow)
}

// moveWindowToCorner 通用的"置右下角"实现：按标题前缀找句柄（Show 后
// 窗口异步创建，带重试），定位后再延后多次校正（fyne/GLFW 可能异步
// 再调窗口尺寸，一次校正不够，REQ-UI-025 修订）。
//
// 重试必须放在后台 goroutine：调用方是 UI 线程（事件回调里 Show 之后
// 立即定位），同步 sleep 重试会把 UI 线程连同 Fyne 事件循环一起卡住——
// 窗口尚未创建时永远等不到，去装饰与定位全部失效（历史上表现为
// 更新提示窗带标题栏、尺寸不对、未吸附右下角）。
func moveWindowToCorner(w fyne.Window, titlePrefix string, wDip, hDip float32, position func(hwnd, width, height uintptr, xShift int32)) {
	// 目标物理尺寸 = DIP 尺寸 × 系统缩放
	scale := w.Canvas().Scale()
	width := uintptr(wDip * scale)
	height := uintptr(hDip * scale)
	// 多实例（沙箱槽位）：整列按槽位左移，实例之间不互相叠住（REQ-NFR-007）
	xShift := instanceColumnShiftPx(scale)

	go func() {
		var hwnd uintptr
		for i := 0; i < 40; i++ {
			if hwnd = findWindowByTitlePrefix(titlePrefix); hwnd != 0 {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if hwnd == 0 {
			logx.Logger().Warn("未找到窗口句柄，跳过右下角定位", "title", titlePrefix)
			return
		}
		position(hwnd, width, height, xShift)
		for _, delay := range []time.Duration{150 * time.Millisecond, 350 * time.Millisecond, 800 * time.Millisecond} {
			time.Sleep(delay)
			if h := findWindowByTitlePrefix(titlePrefix); h != 0 {
				position(h, width, height, xShift)
			}
		}
	}()
}

// positionCallWindow 定位通话面板：收紧窗口样式 + 固定尺寸 + 移动到
// 工作区右下角 + 置顶。尺寸通过窗口过程子类化钳制——GLFW 每次
// SetSize 附加的"幽灵标题栏高度"在 WM_WINDOWPOSCHANGING 中被强制
// 拉回目标值，窗口尺寸精确可控（REQ-UI-025 修订）。
// positionCallWindow 通话面板只做定位：**刻意不去装饰、不钳尺寸**。
//
// 面板改用「保留标题栏 + Fyne 的 SetFixedSize」来固定尺寸：
// 去装饰（stripWindowChrome）是**绕过 GLFW** 改窗口样式的，会让 GLFW 的边框
// 尺寸缓存永久失准——它仍按"有标题栏"换算客户区，Fyne 于是认为画布比真实
// 客户区高出一条标题栏（"幽灵标题栏"），内容整体下移、**第一行被顶出可视区**。
// 现象极具迷惑性：来电振铃时三行正常（ringFill 定时重绘掩盖了），一点接听就只剩两行。
// 保留标题栏后 GLFW 的缓存始终有效，画布 == 客户区，问题从源头消失。
func positionCallWindow(hwnd, width, height uintptr, xShift int32) {
	setToolWindowStyle(hwnd) // 兜底：面板同样不占任务栏（见 showWindowAsTool）
	positionCornerWindow(hwnd, width, height, xShift)
}

// positionUpdateWindow 定位更新提示窗（同通话面板，尺寸另配）：
// 尺寸交给 Fyne（对齐通话面板），任务栏样式已在显示时处理（见 showWindowAsTool）。
func positionUpdateWindow(hwnd, width, height uintptr, xShift int32) {
	setToolWindowStyle(hwnd) // 兜底：万一还没改过（正常已在显示前改好）
	positionCornerWindow(hwnd, width, height, xShift)
}
func showUpdateWindow(w fyne.Window) {
	showWindowAsTool(w, updateWindowTitlePrefix)
}

// showCallWindow 显示通话面板，同样按工具窗口显示（不占任务栏）。
func showCallWindow(w fyne.Window) {
	showWindowAsTool(w, callWindowTitlePrefix)
}

// showWindowAsTool 显示窗口，并保证它**不会被外壳建成任务栏按钮**。
//
// 为什么需要这么绕：GLFW 给每个顶层窗口都加了 WS_EX_APPWINDOW
// （glfw/src/win32_window.c 的 getWindowExStyle 写死），而该样式的作用就是
// "强制生成任务栏按钮"——它压过 WS_POPUP 本来不占任务栏的语义。
// 只在窗口显示之后异步改样式不够：外壳是**状态驱动**地扫描任务栏窗口，
// 往往已经按 APPWINDOW 把按钮建出来了，之后再改样式或隐藏都不会把这个按钮
// 收回去（用户实测：点「稍后」关掉更新提示窗后，任务栏还残留点不动的按钮）。
// 所以这里在**第一次显示的同一步内**走一遍 Hide → 改成 WS_EX_TOOLWINDOW →
// Show：外壳还没轮到处理"显示"这件事，窗口已经是工具窗口了，按钮根本不会建。
// 后续的重复显示（isToolWindow 已为真）直接 Show，不折腾、不闪。
func showWindowAsTool(w fyne.Window, titlePrefix string) {
	w.Show() // 首次 Show 才会创建 GLFW 窗口
	hwnd := findWindowByTitlePrefix(titlePrefix)
	if hwnd == 0 || isToolWindow(hwnd) {
		return
	}
	w.Hide()
	setToolWindowStyle(hwnd)
	w.Show()
	logx.Logger().Debug("窗口已按工具窗口显示（不占任务栏）", "title", titlePrefix, "hwnd", hwnd)
}

// exStyle 常量与读写的公共部分（32 位回退见下方注释）。
const (
	gwlExStyle    = ^uintptr(19) // GWL_EXSTYLE = -20
	wsExAppWindow = 0x00040000   // 强制任务栏按钮（GLFW 给每个窗口都加的）
	wsExToolWnd   = 0x00000080   // 工具窗口：不占任务栏
)

// longPtrProcs 返回读写窗口"长整数"属性的两个导出（扩展样式 GWL_EXSTYLE、
// 窗口过程 GWLP_WNDPROC 等都用它）。
//
// ⚠️ 32 位 user32.dll 没有 GetWindowLongPtrW / SetWindowLongPtrW 导出，
// LazyProc.Call 找不到过程会直接 panic（GUI 子系统无控制台，panic 毫无可见
// 输出）；32 位下 LONG_PTR 与 LONG 同宽，回退到 GetWindowLongW / SetWindowLongW
// 语义等价（同 CLAUDE.md「32 位 Win32 调用」条）。
func longPtrProcs() (getLong, setLong *syscall.LazyProc) {
	user32 := syscall.NewLazyDLL("user32.dll")
	getLong = user32.NewProc("GetWindowLongPtrW")
	setLong = user32.NewProc("SetWindowLongPtrW")
	if getLong.Find() != nil || setLong.Find() != nil {
		getLong = user32.NewProc("GetWindowLongW")
		setLong = user32.NewProc("SetWindowLongW")
	}
	return getLong, setLong
}

// isToolWindow 报告窗口是否已经是"工具窗口"（WS_EX_TOOLWINDOW 已置、
// WS_EX_APPWINDOW 已清）——即已经处理过、不占任务栏。
func isToolWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return true
	}
	getLong, _ := longPtrProcs()
	ex, _, _ := getLong.Call(hwnd, gwlExStyle)
	return ex&wsExToolWnd != 0 && ex&wsExAppWindow == 0
}

// setToolWindowStyle 把 WS_EX_APPWINDOW 换成 WS_EX_TOOLWINDOW（工具窗口不占
// 任务栏）。幂等：已经改过就什么都不做。
func setToolWindowStyle(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	getLong, setLong := longPtrProcs()
	ex, _, _ := getLong.Call(hwnd, gwlExStyle)
	want := (ex | wsExToolWnd) &^ uintptr(wsExAppWindow)
	if want == ex {
		return
	}
	setLong.Call(hwnd, gwlExStyle, want)
}

// guid Win32 GUID 布局。
type guid struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

// positionCornerWindow 把窗口移到工作区右下角并置顶（留 callPanelMargin）。
//
// **只移动、不改尺寸**：通话面板与更新提示窗都已是 Fyne 的 splash 窗口
// （GLFW 从创建起就按无边框处理），尺寸由 Fyne 的 Resize/SetFixedSize 决定，
// 这里若再按客户区尺寸设窗口矩形，无边框下虽等价、却容易与 Fyne 的意图打架。
func positionCornerWindow(hwnd, width, height uintptr, xShift int32) {

	user32 := syscall.NewLazyDLL("user32.dll")
	setWindowPos := user32.NewProc("SetWindowPos")

	// 工作区尺寸（不含任务栏）：SystemParametersInfo SPI_GETWORKAREA
	type rect struct{ left, top, right, bottom int32 }
	var workRect rect
	systemParametersInfo := user32.NewProc("SystemParametersInfoW")
	const spiGetWorkArea = 0x0030
	systemParametersInfo.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&workRect)), 0)

	const (
		hwndTopMost = ^uintptr(0)
		swpShowWin  = 0x0040
		swpNoSize   = 0x0001
	)
	// 用窗口实际尺寸摆位，并按 SWP_NOSIZE 只移动
	var wr rect
	user32.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&wr)))
	w, h := int32(width), int32(height)
	if wr.right > wr.left && wr.bottom > wr.top {
		w, h = wr.right-wr.left, wr.bottom-wr.top
	}
	flags := uintptr(swpShowWin) | swpNoSize
	x := workRect.right - w - callPanelMargin - xShift
	y := workRect.bottom - h - callPanelMargin
	setWindowPos.Call(hwnd, hwndTopMost, uintptr(x), uintptr(y), uintptr(w), uintptr(h), flags)
}

// windowPos WINDOWPOS 结构（x64 布局，共 36 字节）。
type windowPos struct {
	hwnd            uintptr
	hwndInsertAfter uintptr
	x, y, cx, cy    int32
	flags           uint32
}

// flashWindowEx 开始循环闪烁窗口（任务栏+标题栏），内容不动。
func flashWindowEx(hwnd uintptr) {
	user32 := syscall.NewLazyDLL("user32.dll")
	flashWindowEx := user32.NewProc("FlashWindowEx")
	type flashWInfo struct {
		cbSize    uint32
		hwnd      uintptr
		dwFlags   uint32
		uCount    uint32
		dwTimeout uint32
	}
	const (
		flashwAll       = 0x00000003 // 任务栏 + 标题栏
		flashwTimerNoFg = 0x0000000C // 连续闪烁直到 FlashWindowEx(0) 停止
	)
	info := flashWInfo{
		cbSize:    uint32(unsafe.Sizeof(flashWInfo{})),
		hwnd:      hwnd,
		dwFlags:   flashwAll | flashwTimerNoFg,
		uCount:    0,
		dwTimeout: 0,
	}
	flashWindowEx.Call(uintptr(unsafe.Pointer(&info)))
}

// stopFlashWindowEx 停止闪烁。
func stopFlashWindowEx(hwnd uintptr) {
	user32 := syscall.NewLazyDLL("user32.dll")
	flashWindowEx := user32.NewProc("FlashWindowEx")
	type flashWInfo struct {
		cbSize    uint32
		hwnd      uintptr
		dwFlags   uint32
		uCount    uint32
		dwTimeout uint32
	}
	info := flashWInfo{cbSize: uint32(unsafe.Sizeof(flashWInfo{})), hwnd: hwnd}
	flashWindowEx.Call(uintptr(unsafe.Pointer(&info)))
}

// setForegroundWindow 尝试把窗口带到前台（Windows 前台锁可能拒绝，
// 失败时仅任务栏闪烁——平台级限制）。
func setForegroundWindow(hwnd uintptr) {
	user32 := syscall.NewLazyDLL("user32.dll")
	proc := user32.NewProc("SetForegroundWindow")
	proc.Call(hwnd)
}

// forceForegroundWindow 强力带到前台：SetForegroundWindow 在应用非
// 前台时会被 Windows 前台锁拒绝，通过 AttachThreadInput 附加到当前
// 前台线程临时绕过限制（随后立即分离）。失败时回退普通调用。
func forceForegroundWindow(hwnd uintptr) {
	user32 := syscall.NewLazyDLL("user32.dll")
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	setForegroundWindow := user32.NewProc("SetForegroundWindow")
	getForegroundWindow := user32.NewProc("GetForegroundWindow")
	getWindowThreadProcessID := user32.NewProc("GetWindowThreadProcessId")
	getCurrentThreadID := kernel32.NewProc("GetCurrentThreadId")
	attachThreadInput := user32.NewProc("AttachThreadInput")

	// 先直接尝试
	if r, _, _ := setForegroundWindow.Call(hwnd); r != 0 {
		return
	}
	// 前台锁拒绝：附加到前台线程再试（经典 Windows 技巧）
	fg, _, _ := getForegroundWindow.Call()
	if fg == 0 {
		return
	}
	fgThread, _, _ := getWindowThreadProcessID.Call(fg, 0)
	myThread, _, _ := getCurrentThreadID.Call()
	if fgThread == myThread {
		return
	}
	const attachTrue = 1
	if r, _, _ := attachThreadInput.Call(myThread, fgThread, attachTrue); r != 0 {
		setForegroundWindow.Call(hwnd)
		attachThreadInput.Call(myThread, fgThread, 0)
	}
}

// ---------------------------------------------------------------------------
// 振铃边框彩色闪烁（DWM 边框颜色，Windows 11）
// ---------------------------------------------------------------------------

// setWindowBorderColor 设置窗口边框颜色（DWM，Win11）。失败静默——
// 老系统无边框着色能力，振铃提醒退化为任务栏闪烁。
// 注意：无边框通话面板无 DWM 边框，可见闪烁由 ui_call.go 的内容
// 描边矩形实现（ringBorderColors 已移至该文件）。
func setWindowBorderColor(hwnd uintptr, color uint32) {
	dwmapi := syscall.NewLazyDLL("dwmapi.dll")
	proc := dwmapi.NewProc("DwmSetWindowAttribute")
	const dwmwaBorderColor = 34
	proc.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&color)), unsafe.Sizeof(color))
}

// ringBorderFlash 循环切换窗口边框颜色，直到 stop 关闭；结束时恢复默认色。
func ringBorderFlash(hwnd uintptr, stop <-chan struct{}) {
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	i := 0
	for {
		select {
		case <-stop:
			setWindowBorderColor(hwnd, 0xFFFFFFFF) // DWMWA_COLOR_DEFAULT
			return
		case <-ticker.C:
			setWindowBorderColor(hwnd, ringBorderColors[i%len(ringBorderColors)])
			i++
		}
	}
}

// findWindowByTitlePrefix 按标题前缀查找**本进程**的顶层窗口。
// 进程过滤必不可少：其他进程窗口标题可能包含应用名（如浏览器标签页
// "MTI 软电话 测试页面 - Edge"），误匹配会导致可见性误判
// （主窗口隐藏却被判为可见——bug 修复）。
//
// ⚠️ 这里**不能用 EnumWindows + syscall.NewCallback**（2026-11-22 闪退的根因）：
// NewCallback 占的是 Go 运行期固定大小的回调表（cb_max=2000），**永不释放**；
// 而下面这种**捕获了变量**的闭包每次调用都是新的 funcval，Go 的去重（同 funcval
// 复用同一槽）失效 → 每查一次标题就永久占掉一个槽。用满即
// throw("too many callback functions")——进程当场消失、只剩 crash.log。
// 本函数被窗口摆放/定位的重试循环高频调用（一通视频电话几十次，跑一天必爆：
// 2026-11-22 的现场就是第 20 通视频电话时炸的）。
//
// 现在改为直接走**窗口链表**（GetTopWindow + GetWindow(GW_HWNDNEXT)）：与
// EnumWindows 枚举的是同一批顶层窗口（含不可见的——本进程隐藏到托盘的主窗口
// 就是靠这个找得到的），但**一个回调槽都不占**。
func findWindowByTitlePrefix(prefix string) uintptr {
	user32 := syscall.NewLazyDLL("user32.dll")
	getTopWindow := user32.NewProc("GetTopWindow")
	getWindow := user32.NewProc("GetWindow")
	getWindowText := user32.NewProc("GetWindowTextW")
	getWindowThreadProcessID := user32.NewProc("GetWindowThreadProcessId")
	currentPID := os.Getpid()

	// GetTopWindow(GetDesktopWindow())：桌面窗口的第一个子窗口 = 顶层窗口链表头
	desktop, _, _ := user32.NewProc("GetDesktopWindow").Call()
	hwnd, _, _ := getTopWindow.Call(desktop)
	var buf [256]uint16
	for hwnd != 0 {
		// 仅匹配本进程窗口
		var pid uint32
		getWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if int(pid) == currentPID {
			n, _, _ := getWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
			if n != 0 && strings.HasPrefix(syscall.UTF16ToString(buf[:n]), prefix) {
				return hwnd
			}
		}
		// GW_HWNDNEXT = 2：Z 序里的下一个顶层窗口
		next, _, _ := getWindow.Call(hwnd, 2)
		if next == hwnd {
			break // 防御：指针成环时别转圈
		}
		hwnd = next
	}
	return 0
}

// ---------------------------------------------------------------------------
// 窗口位置记忆与锁定（REQ-UI-040 / REQ-VIDEO-015）
// ---------------------------------------------------------------------------
//
// 坐标空间：**物理像素、屏幕绝对坐标、窗口矩形左上角**（GetWindowRect 的
// left/top）。读（GetWindowRect）与写（SetWindowPos）用同一空间，往返自洽；
// 带标题栏的视频窗口含不可见的调整边框，别与 visibleRect 混用（那个只用于
// 默认摆放时与通话面板对齐）。

// winRectAt 读窗口矩形左上角（物理像素）。
func winRectAt(hwnd uintptr) (x, y int, ok bool) {
	if hwnd == 0 {
		return 0, 0, false
	}
	var wr winRect
	user32 := syscall.NewLazyDLL("user32.dll")
	if r, _, _ := user32.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&wr))); r == 0 {
		return 0, 0, false
	}
	return int(wr.left), int(wr.top), true
}

// moveWindowXY 只移动窗口（不改尺寸、不改 z 序、不激活）。
func moveWindowXY(hwnd uintptr, x, y int) {
	if hwnd == 0 {
		return
	}
	const (
		swpNoSize     = 0x0001
		swpNoZOrder   = 0x0004
		swpNoActivate = 0x0010
	)
	user32 := syscall.NewLazyDLL("user32.dll")
	user32.NewProc("SetWindowPos").Call(hwnd, 0, uintptr(x), uintptr(y), 0, 0,
		swpNoSize|swpNoZOrder|swpNoActivate)
}

// cursorScreenPos 屏幕绝对光标位置（物理像素）。
func cursorScreenPos() (x, y int, ok bool) {
	var p struct{ x, y int32 }
	user32 := syscall.NewLazyDLL("user32.dll")
	if r, _, _ := user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p))); r == 0 {
		return 0, 0, false
	}
	return int(p.x), int(p.y), true
}

// screenBounds 整个虚拟桌面（多显示器）的边界（物理像素，原点可为负）。
//
// **不要用 SPI_GETWORKAREA 判越界**：它只覆盖主显示器，副屏上的窗口会被
// 误判成"越界"而被拉回默认位置。
func screenBounds() (x, y, w, h int) {
	user32 := syscall.NewLazyDLL("user32.dll")
	get := user32.NewProc("GetSystemMetrics")
	if get.Find() != nil {
		return 0, 0, 1280, 800
	}
	const (
		smXVirtualScreen  = 76
		smYVirtualScreen  = 77
		smCxVirtualScreen = 78
		smCyVirtualScreen = 79
	)
	xv, _, _ := get.Call(smXVirtualScreen)
	yv, _, _ := get.Call(smYVirtualScreen)
	cx, _, _ := get.Call(smCxVirtualScreen)
	cy, _, _ := get.Call(smCyVirtualScreen)
	if int32(cx) <= 0 || int32(cy) <= 0 {
		// 指标异常：退化为工作区
		ww, hh := screenWorkArea()
		return 0, 0, int(ww), int(hh)
	}
	return int(int32(xv)), int(int32(yv)), int(int32(cx)), int(int32(cy))
}

// ---- 通话面板拖动会话（REQ-UI-040）----
//
// 拖动**不在 Fyne 的每条拖动事件里挪窗口**，而是 begin 时起一条会话 goroutine
// 以 ~60Hz 读屏幕绝对光标跟随移动：主线程零负担（拖动中它还要跑动画/事件），
// 且与 Linux 侧的实现对称（那边取窗口句柄必须离开主线程）。
// 位置按锚点法算（见 ui_window_pos.go 的 dragTarget），窗口跟随光标不会有自反馈。

type callPanelDragSession struct {
	hwnd       uintptr
	winX, winY int // 按下时的窗口左上角
	curX, curY int // 按下时的屏幕光标
	stop       chan struct{}
	done       chan struct{}
	stopOnce   sync.Once
}

var (
	callPanelDragMu  sync.Mutex
	callPanelDragCur *callPanelDragSession
)

// beginCallPanelDrag 开始拖动（幂等：已在拖则先收掉旧会话再按当前状态重锚）。
func beginCallPanelDrag(w fyne.Window) {
	if w == nil {
		return
	}
	hwnd := findWindowByTitlePrefix(callWindowTitlePrefix)
	if hwnd == 0 {
		return
	}
	winX, winY, ok := winRectAt(hwnd)
	if !ok {
		return
	}
	curX, curY, ok := cursorScreenPos()
	if !ok {
		return
	}
	// 旧会话先收掉（拖动中重复触发时重锚，不会有两个 mover 抢同一个窗口）
	cancelCallPanelDrag(w)

	d := &callPanelDragSession{
		hwnd: hwnd, winX: winX, winY: winY, curX: curX, curY: curY,
		stop: make(chan struct{}), done: make(chan struct{}),
	}
	callPanelDragMu.Lock()
	callPanelDragCur = d
	callPanelDragMu.Unlock()
	go d.run()
}

func (d *callPanelDragSession) run() {
	defer close(d.done)
	ticker := time.NewTicker(time.Second / 60)
	defer ticker.Stop()
	for {
		select {
		case <-d.stop:
			return
		case <-ticker.C:
			cx, cy, ok := cursorScreenPos()
			if !ok {
				continue
			}
			x, y := dragTarget(d.winX, d.winY, cx, cy, d.curX, d.curY)
			moveWindowXY(d.hwnd, x, y)
		}
	}
}

// stopCallPanelDrag 收掉当前会话（keep=false 时丢弃，不读回位置）。
func stopCallPanelDrag() *callPanelDragSession {
	callPanelDragMu.Lock()
	d := callPanelDragCur
	callPanelDragCur = nil
	callPanelDragMu.Unlock()
	if d == nil {
		return nil
	}
	d.stopOnce.Do(func() { close(d.stop) })
	return d
}

// endCallPanelDrag 结束拖动并读回窗口左上角（物理像素）。
func endCallPanelDrag(w fyne.Window) (x, y int, ok bool) {
	d := stopCallPanelDrag()
	if d == nil {
		return 0, 0, false
	}
	select {
	case <-d.done:
	case <-time.After(200 * time.Millisecond): // mover 顶多在处理一帧，正常瞬时返回
	}
	return winRectAt(d.hwnd)
}

// cancelCallPanelDrag 丢弃拖动会话（窗口隐藏/挂断时兜底：DragEnd 可能不来）。
func cancelCallPanelDrag(w fyne.Window) {
	d := stopCallPanelDrag()
	if d == nil {
		return
	}
	select {
	case <-d.done:
	case <-time.After(200 * time.Millisecond):
	}
}

// moveCallPanelToSaved 把通话面板移到保存的位置：句柄异步重试 + 多次延迟校正，
// 节奏与 moveWindowToCorner 一致（Fyne/GLFW 可能在 Show 之后再应用一次位置）。
func moveCallPanelToSaved(w fyne.Window, x, y int) {
	if w == nil {
		return
	}
	go func() {
		moved := false
		for i := 0; i < 40; i++ {
			if h := findWindowByTitlePrefix(callWindowTitlePrefix); h != 0 {
				moved = true
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !moved {
			logx.Logger().Warn("未找到通话面板句柄，跳过位置恢复")
			return
		}
		place := func() {
			if h := findWindowByTitlePrefix(callWindowTitlePrefix); h != 0 {
				moveWindowXY(h, x, y)
			}
		}
		place()
		for _, delay := range []time.Duration{150 * time.Millisecond, 350 * time.Millisecond, 800 * time.Millisecond} {
			time.Sleep(delay)
			place()
		}
	}()
}

// ---- 视频窗口位置与锁定（REQ-VIDEO-015）----

// moveVideoWindowToSaved 把视频窗口移到保存的位置（节奏同上，句柄等待更短）。
func moveVideoWindowToSaved(w fyne.Window, x, y int) {
	if w == nil {
		return
	}
	go func() {
		for i := 0; i < 20; i++ {
			if findWindowByTitlePrefix(videoWindowTitlePrefix) != 0 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		place := func() {
			h := findWindowByTitlePrefix(videoWindowTitlePrefix)
			if h == 0 {
				return
			}
			videoProgMove.Store(true)
			moveWindowXY(h, x, y)
			videoProgMove.Store(false)
		}
		place()
		for _, delay := range []time.Duration{150 * time.Millisecond, 350 * time.Millisecond, 800 * time.Millisecond} {
			time.Sleep(delay)
			if findWindowByTitlePrefix(videoWindowTitlePrefix) == 0 {
				return
			}
			place()
		}
	}()
}

var (
	// videoLocked 视频窗口是否锁定（锁定时不允许移动与改大小）。
	videoLocked atomic.Bool
	// videoProgMove 程序化移动进行中：锁定钳制在此期间放行（我们自己的摆放、
	// 全屏切换都走它），否则会把自己的移动也挡回去。
	videoProgMove atomic.Bool
	// videoMoveHook 用户拖动/缩放结束的回调（物理像素坐标）。
	videoMoveHookMu sync.Mutex
	videoMoveHook   func(x, y int)
	// videoWndProcCB 子类化用的窗口过程回调（必须包级存活，否则会被 GC）。
	videoWndProcCB  uintptr
	videoOldProc    uintptr
	videoHookedHwnd uintptr
)

// SetVideoWindowMoveHook 注册"用户拖动/缩放结束"回调（由 showVideoWindow 之后的
// startVideoWindowWatch 与 Windows 的 WM_EXITSIZEMOVE 触发）。回调可能来自任意
// 线程，调用方自行用 fyne.Do 回主线程。
func SetVideoWindowMoveHook(fn func(x, y int)) {
	videoMoveHookMu.Lock()
	videoMoveHook = fn
	videoMoveHookMu.Unlock()
}

func fireVideoMoveHook(x, y int) {
	videoMoveHookMu.Lock()
	fn := videoMoveHook
	videoMoveHookMu.Unlock()
	if fn != nil {
		fn(x, y)
	}
}

// setVideoWindowLock 切换视频窗口锁定：锁定时禁止移动与边框改大小
// （关闭/最小化照常），并安装窗口过程钩子。
func setVideoWindowLock(w fyne.Window, locked bool) {
	videoLocked.Store(locked)
	if hwnd := findWindowByTitlePrefix(videoWindowTitlePrefix); hwnd != 0 {
		installVideoWindowProc(hwnd)
	}
}

// installVideoWindowProc 给视频窗口装窗口过程钩子（幂等）。
//
// 这是**唯一**能拦住"用户从标题栏拖动/从边框改大小"的地方：GLFW 的窗口样式
// 不能动（改了会让它的边框缓存失准，CLAUDE.md 有历史教训），所以在消息层面拦。
func installVideoWindowProc(hwnd uintptr) {
	if videoWndProcCB == 0 {
		videoWndProcCB = syscall.NewCallback(videoWndProc)
	}
	if videoHookedHwnd == hwnd {
		return
	}
	const gwlpWndProc = ^uintptr(3) // GWLP_WNDPROC = -4
	getLong, setLong := longPtrProcs()
	old, _, _ := getLong.Call(hwnd, gwlpWndProc)
	if old == 0 || old == videoWndProcCB {
		return
	}
	videoOldProc = old
	setLong.Call(hwnd, gwlpWndProc, videoWndProcCB)
	videoHookedHwnd = hwnd
	logx.Logger().Debug("视频窗口过程钩子已安装", "hwnd", hwnd)
}

// videoWndProc 视频窗口的窗口过程：锁定时拦移动/缩放相关的消息，其余一律转给
// 原过程（**只拦消息，不碰窗口样式与几何**）。
func videoWndProc(hwnd uintptr, msg uint32, wparam uintptr, lparam unsafe.Pointer) uintptr {
	const (
		wmNCHitTest         = 0x0084
		wmNCLButtonDown     = 0x00A1
		wmNCLButtonDblClk   = 0x00A3
		wmSysCommand        = 0x0112
		wmWindowPosChanging = 0x0046
		wmExitSizeMove      = 0x0232

		htCaption                                         = 2
		htBorder                                          = 18
		htLeft                                            = 10
		htRight                                           = 11
		htTop                                             = 12
		htTopLeft                                         = 13
		htTopRight, htBottom, htBottomLeft, htBottomRight = 14, 15, 16, 17

		scSize     = 0xF000
		scMove     = 0xF010
		scMaximize = 0xF030

		swpNoMove       = 0x0002
		swpFrameChanged = 0x0020
	)
	locked := videoLocked.Load()
	isResizeHit := func(ht int32) bool {
		return ht >= htLeft && ht <= htBottomRight && ht != htCaption
	}

	switch msg {
	case wmNCLButtonDown, wmNCLButtonDblClk:
		// 标题栏按下（拖标题栏 / 双击最大化）与边框按下（改大小）：锁定即吞掉
		if locked {
			if ht := int32(wparam); ht == htCaption || (ht >= htLeft && ht <= htBottomRight) {
				return 0
			}
		}
	case wmNCHitTest:
		// 锁定时把边框命中降级为 HTBORDER：不给"能改大小"的误导性光标
		if locked {
			hr, _, _ := callWindowProc.Call(videoOldProc, hwnd, uintptr(msg), wparam, uintptr(lparam))
			if isResizeHit(int32(hr)) {
				return htBorder
			}
			return hr
		}
	case wmSysCommand:
		// 系统菜单/键盘/贴靠：SC_MOVE / SC_SIZE / SC_MAXIMIZE 一律拦掉，
		// SC_CLOSE 与 SC_MINIMIZE 不拦（关闭与最小化照常可用）
		if locked {
			switch wparam & 0xFFF0 {
			case scMove, scSize, scMaximize:
				return 0
			}
		}
	case wmWindowPosChanging:
		// 兜底钳制：Win+方向键、Win11 贴靠这些由外壳直接 SetWindowPos 的路径
		// 走不到上面的消息。锁定且非程序化移动时把位置回填成旧值；带
		// SWP_FRAMECHANGED 的是全屏/换显示器这类系统性变更，放行。
		if locked && !videoProgMove.Load() {
			wp := (*windowPos)(lparam)
			if wp.flags&swpNoMove == 0 && wp.flags&swpFrameChanged == 0 {
				if x, y, ok := winRectAt(hwnd); ok && (int(wp.x) != x || int(wp.y) != y) {
					wp.x, wp.y = int32(x), int32(y)
				}
			}
		}
	case wmExitSizeMove:
		// 只由**交互式**移动/缩放产生（程序化 SetWindowPos 不会触发）：
		// 这是"用户把窗口挪到哪了"的准确时机，记下来落盘
		if !locked {
			if x, y, ok := winRectAt(hwnd); ok {
				fireVideoMoveHook(x, y)
			}
		}
	}
	r, _, _ := callWindowProc.Call(videoOldProc, hwnd, uintptr(msg), wparam, uintptr(lparam))
	return r
}

// startVideoWindowWatch / stopVideoWindowWatch：Windows 侧靠 WM_EXITSIZEMOVE
// 事件，不需要轮询（保留同名函数只为与 Linux 侧实现对称）。
func startVideoWindowWatch(w fyne.Window) {}
func stopVideoWindowWatch(w fyne.Window)  {}

// suspendVideoWindowLockClamp / resumeVideoWindowLockClamp 让锁定钳制临时放行
// （全屏切换这类由 GLFW 直接 SetWindowPos 的操作要用）。
func suspendVideoWindowLockClamp() { videoProgMove.Store(true) }
func resumeVideoWindowLockClamp()  { videoProgMove.Store(false) }

// ---- 托盘图标"常显"（不被收进 ^ 溢出区）----

// startTrayIconPromotion 尽力让托盘图标显示在通知区（而不是收进 ^）。
//
// Windows 没有官方 API：通知区哪些图标常显由外壳按用户设置决定（Windows 11
// 存在 HKCU\Control Panel\NotifyIconSettings\<id> 的 IsPromoted 值）。这里等
// 外壳登记完本程序的图标后，把对应项置成 IsPromoted=1。**尽力而为**：生效
// 时机由外壳决定（通常下次启动资源管理器/重新登录时读取），失败只记日志。
func startTrayIconPromotion() {
	go func() {
		time.Sleep(3 * time.Second) // 等外壳把托盘图标登记进通知区设置
		matched, changed, err := promoteTrayIcon()
		if err != nil {
			logx.Logger().Debug("托盘图标常显设置失败", "err", err)
			return
		}
		switch {
		case matched == 0:
			logx.Logger().Debug("未在通知区设置里找到本程序图标，跳过常显设置")
		case changed > 0:
			logx.Logger().Info("已把托盘图标设为常显（IsPromoted=1）", "条目", changed)
		default:
			logx.Logger().Info("托盘图标已是常显设置（IsPromoted=1）", "条目", matched)
		}
	}()
}

// promoteTrayIcon 把本程序在通知区设置里的 IsPromoted 置 1，返回匹配到的条目数
// 与实际改动的条目数。Windows 10（<22000）的托盘设置是二进制 IconStreams 块，
// 不去动它。
func promoteTrayIcon() (matched, changed int, err error) {
	if !windows11OrLater() {
		return 0, 0, nil
	}
	exe, exeErr := os.Executable()
	if exeErr != nil {
		return 0, 0, exeErr
	}
	root, err := registry.OpenKey(registry.CURRENT_USER,
		`Control Panel\NotifyIconSettings`, registry.READ)
	if err != nil {
		return 0, 0, err
	}
	defer root.Close()
	names, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return 0, 0, err
	}
	for _, name := range names {
		k, err := registry.OpenKey(root, name, registry.READ|registry.SET_VALUE)
		if err != nil {
			continue
		}
		raw, _, err := k.GetStringValue("ExecutablePath")
		if err == nil && sameExecutable(raw, exe) {
			matched++
			if v, _, err := k.GetIntegerValue("IsPromoted"); err != nil || v != 1 {
				if err := k.SetDWordValue("IsPromoted", 1); err == nil {
					changed++
				}
			}
		}
		k.Close()
	}
	return matched, changed, nil
}

// sameExecutable 比较通知区设置里的可执行文件路径与当前程序是否一致。
// 外壳可能把已知文件夹写成 GUID 前缀（如 {3EB685DB-…}\mti-sip-phone\…）。
func sameExecutable(raw, exe string) bool {
	if raw == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(expandKnownFolder(raw)), filepath.Clean(exe))
}

// knownFolderPrefixes 外壳在通知区设置里使用的已知文件夹 GUID（只列会用到前缀）。
var knownFolderPrefixes = []struct{ guid, env string }{
	{"{3EB685DB-65F9-4CF6-A03A-E3EF65729F3D}", "APPDATA"},      // RoamingAppData
	{"{F1B32785-6FBA-4FCF-9D55-7B8E7F157091}", "LOCALAPPDATA"}, // LocalAppData
	{"{6D809377-6AF0-444B-8957-A3773F02200E}", "ProgramFiles"}, // ProgramFilesX64
	{"{905E63B6-C1BF-494E-B29C-65B732D3D21A}", "ProgramFiles"}, // ProgramFiles
	{"{7C5A40EF-A0FB-4BFC-874A-C0F2E0B9FA8E}", "ProgramFiles(x86)"},
}

// expandKnownFolder 把路径开头的已知文件夹 GUID 换成实际目录。
func expandKnownFolder(p string) string {
	upper := strings.ToUpper(p)
	for _, kf := range knownFolderPrefixes {
		if strings.HasPrefix(upper, kf.guid) {
			base := os.Getenv(kf.env)
			if base == "" {
				return p
			}
			return base + p[len(kf.guid):]
		}
	}
	return p
}

// windows11OrLater 当前是否是 Windows 11（内部版本 ≥ 22000）。
func windows11OrLater() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.READ)
	if err != nil {
		return false
	}
	defer k.Close()
	s, _, err := k.GetStringValue("CurrentBuildNumber")
	if err != nil {
		return false
	}
	n, err := strconv.Atoi(s)
	return err == nil && n >= 22000
}
