//go:build windows

package tray

import (
	"strings"
	"time"
	"unsafe"

	"fyne.io/systray"
	"golang.org/x/sys/windows"

	"mti-sip-phone/internal/logx"
)

// 托盘气泡提示（Windows）：fyne.io/systray 没有导出通知 API，但它在进程里
// 创建了一个隐藏窗口（窗口类 "SystrayClass"）并注册了托盘图标（固定 ID 100，
// 见 systray_windows.go 的 notifyIconData）。这里用同一个 hWnd + ID 发
// NIM_MODIFY + NIF_INFO，让气泡挂**现有的**托盘图标上（不新增第二个图标）。
//
// 找窗口必须按"本进程"过滤：同一台机器可能同时跑多个实例（多实例沙箱），
// 只按窗口类找会拿到别的实例的托盘窗口、把气泡弹到别人的图标上。
// 遍历用 GetTopWindow/GetWindow 链表，**不用 EnumWindows 回调**——捕获变量的
// syscall.NewCallback 每次调用都占一个永不释放的槽位（见 CLAUDE.md 的回调表坑）。
const (
	systrayWindowClass = "SystrayClass"
	systrayIconID      = 100 // fyne.io/systray 内部固定值

	nimModify  = 0x00000001 // NIM_MODIFY
	nifInfo    = 0x00000010 // NIF_INFO
	niifInfo   = 0x00000001 // NIIF_INFO
	gwHwndNext = 2

	noticeTimeoutMS = 8000
	noticeRestore   = 8 * time.Second
)

// notifyIconData 与 fyne.io/systray 内部的 NOTIFYICONDATAW（Vista+）字段
// 顺序、大小完全一致；cbSize 也按同一个结构体大小计算。
type notifyIconData struct {
	Size                       uint32
	Wnd                        windows.Handle
	ID, Flags, CallbackMessage uint32
	Icon                       windows.Handle
	Tip                        [128]uint16
	State, StateMask           uint32
	Info                       [256]uint16
	Timeout, Version           uint32
	InfoTitle                  [64]uint16
	InfoFlags                  uint32
	GuidItem                   windows.GUID
	BalloonIcon                windows.Handle
}

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	procGetTopWindow     = user32.NewProc("GetTopWindow")
	procGetWindow        = user32.NewProc("GetWindow")
	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
)

// ownSystrayWindow 找到**本进程**的 systray 隐藏窗口。
func ownSystrayWindow() windows.HWND {
	// 与 internal/ui/topmost_windows.go 的窗口链表遍历同一手法：
	// GetTopWindow(桌面) 拿到第一个顶层窗口，再靠 GW_HWNDNEXT 走完整条链。
	hwnd, _, _ := procGetTopWindow.Call(uintptr(windows.GetDesktopWindow()))
	for hwnd != 0 {
		var buf [64]uint16
		n, _ := windows.GetClassName(windows.HWND(hwnd), &buf[0], int32(len(buf)))
		if n > 0 && windows.UTF16ToString(buf[:n]) == systrayWindowClass {
			var pid uint32
			windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
			if pid == windows.GetCurrentProcessId() {
				return windows.HWND(hwnd)
			}
		}
		next, _, _ := procGetWindow.Call(hwnd, gwHwndNext)
		hwnd = next
	}
	return 0
}

// showNotice 弹一条 Windows 托盘气泡；失败时退回悬停提示（临时改 tooltip）。
func showNotice(title, text string) {
	hwnd := ownSystrayWindow()
	if hwnd == 0 {
		logx.Logger().Warn("找不到托盘窗口，气泡提示退回悬停提示")
		fallbackNotice(text)
		return
	}

	var nid notifyIconData
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd = windows.Handle(hwnd)
	nid.ID = systrayIconID
	nid.Flags = nifInfo
	nid.InfoFlags = niifInfo
	nid.Timeout = noticeTimeoutMS
	putUTF16(nid.InfoTitle[:], title)
	putUTF16(nid.Info[:], text)

	res, _, err := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	if res == 0 {
		logx.Logger().Warn("托盘气泡提示失败，退回悬停提示", "err", err)
		fallbackNotice(text)
		return
	}
	logx.Logger().Debug("托盘气泡提示已显示", "title", title)
}

// putUTF16 把 s 写进定长 UTF-16 缓冲（保留结尾 NUL；超长截断）。
func putUTF16(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	s = strings.ReplaceAll(s, "\x00", " ")
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return
	}
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}

// fallbackNotice 气泡不可用时的可见反馈：临时把悬停提示改成提醒文案，几秒后恢复。
func fallbackNotice(text string) {
	if !trayReady() {
		return
	}
	systray.SetTooltip(text)
	time.AfterFunc(noticeRestore, applyTooltip)
}
