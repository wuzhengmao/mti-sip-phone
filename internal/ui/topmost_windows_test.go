//go:build windows

package ui

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// 窗口标题查找的回归测试（2026-11-22 闪退的根因在此）。
//
// 曾经的实现是 EnumWindows + 每次调用新建一个**捕获变量**的闭包回调：
// syscall.NewCallback 占的是 Go 运行期固定大小（cb_max=2000）且**永不释放**的
// 回调表，捕获变量的闭包每次都是新的 funcval、去重失效 → 每查一次标题就永久
// 占掉一个槽 → 用满即 throw("too many callback functions")，进程当场消失。
// 现在实现走窗口链表（GetTopWindow + GetWindow(GW_HWNDNEXT)），不占回调槽。

var winTestUser32 = syscall.NewLazyDLL("user32.dll")

// winMsg 与 Win32 的 MSG 结构对齐（GetMessage/PeekMessage 用）。
type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	PtX     int32
	PtY     int32
}

// 枚举用的回调：测试进程里建一次就够（这里用包级状态 + 互斥，
// EnumWindows 是在调用线程上同步回调的，不会与别的 goroutine 交错）。
var (
	winTestEnumMu   sync.Mutex
	winTestEnumSeen map[uintptr]bool
	winTestEnumCB   uintptr
)

func winTestEnumProc(hwnd syscall.Handle, lParam uintptr) uintptr {
	winTestEnumMu.Lock()
	winTestEnumSeen[uintptr(hwnd)] = true
	winTestEnumMu.Unlock()
	return 1 // 继续枚举
}

// enumAllTopLevelWindows 参考实现：EnumWindows 枚举全部顶层窗口（含不可见的）。
func enumAllTopLevelWindows(t *testing.T) map[uintptr]bool {
	t.Helper()
	winTestEnumMu.Lock()
	winTestEnumSeen = make(map[uintptr]bool)
	winTestEnumMu.Unlock()

	if winTestEnumCB == 0 {
		winTestEnumCB = syscall.NewCallback(winTestEnumProc)
	}
	winTestUser32.NewProc("EnumWindows").Call(winTestEnumCB, 0)

	winTestEnumMu.Lock()
	defer winTestEnumMu.Unlock()
	out := make(map[uintptr]bool, len(winTestEnumSeen))
	for h := range winTestEnumSeen {
		out[h] = true
	}
	return out
}

// walkAllTopLevelWindows 被测实现的枚举范围（窗口链表遍历）。
func walkAllTopLevelWindows(t *testing.T) map[uintptr]bool {
	t.Helper()
	desktop, _, _ := winTestUser32.NewProc("GetDesktopWindow").Call()
	hwnd, _, _ := winTestUser32.NewProc("GetTopWindow").Call(desktop)
	out := make(map[uintptr]bool)
	for hwnd != 0 {
		out[hwnd] = true
		next, _, _ := winTestUser32.NewProc("GetWindow").Call(hwnd, 2) // GW_HWNDNEXT
		if next == hwnd {
			break
		}
		hwnd = next
	}
	return out
}

// newTestWindow 在本进程里建一个**不可见**的顶层窗口（用预定义的 STATIC 类，
// 不必注册窗口类），返回句柄。
//
// ⚠️ 窗口必须建在**一条会泵消息的线程**上：GetWindowTextW 对本进程的窗口会发
// WM_GETTEXT（SendMessage），收不到回复就一直等——生产里是 GLFW 主线程在泵，
// 测试里得自己开一条。（Go 的 goroutine 会在线程间迁移，所以窗口的"所属线程"
// 不是想当然的那条，必须 LockOSThread 固定住并自己泵。）
func newTestWindow(t *testing.T, title string) uintptr {
	t.Helper()
	ready := make(chan uintptr, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		cls, err := syscall.UTF16PtrFromString("STATIC")
		if err != nil {
			ready <- 0
			return
		}
		text, err := syscall.UTF16PtrFromString(title)
		if err != nil {
			ready <- 0
			return
		}
		hinst, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
		// 不加 WS_VISIBLE：应用要能在窗口隐藏（收进托盘）时按标题找到它，
		// 所以「不可见的窗口也能被找到」是必须守住的行为。
		const wsOverlappedWindow = 0x00CF0000
		hwnd, _, _ := winTestUser32.NewProc("CreateWindowExW").Call(
			0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(text)),
			wsOverlappedWindow,
			100, 100, 320, 240, 0, 0, hinst, 0)
		ready <- hwnd

		// 泵消息：别的线程 GetWindowTextW 本进程窗口时，WM_GETTEXT 要有人应答
		peek := winTestUser32.NewProc("PeekMessageW")
		var msg winMsg
		for {
			r, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) // PM_REMOVE
			if r == 0 {
				time.Sleep(5 * time.Millisecond)
			}
		}
	}()
	hwnd := <-ready
	if hwnd == 0 {
		t.Fatalf("创建测试窗口失败")
	}
	t.Cleanup(func() {
		// 跨线程销毁：让窗口自己的线程去关（WM_CLOSE → DefWindowProc 销毁）
		winTestUser32.NewProc("PostMessageW").Call(hwnd, 0x0010, 0, 0)
	})
	return hwnd
}

// TestFindWindowByTitlePrefixFindsOwnWindow 本进程自己的窗口：按前缀能找到，
// 按别的标题前缀找不到。
func TestFindWindowByTitlePrefixFindsOwnWindow(t *testing.T) {
	title := fmt.Sprintf("SIPFindWindowTest-%d-%d", os.Getpid(), time.Now().UnixNano())
	hwnd := newTestWindow(t, title)

	if got := findWindowByTitlePrefix(title); got != hwnd {
		t.Fatalf("按完整标题应找到 %#x，实际 %#x", hwnd, got)
	}
	if got := findWindowByTitlePrefix(title[:len(title)-4]); got != hwnd {
		t.Fatalf("按标题前缀应找到 %#x，实际 %#x", hwnd, got)
	}
	if got := findWindowByTitlePrefix("绝不可能存在的窗口标题前缀-zzz"); got != 0 {
		t.Fatalf("不存在的标题应返回 0，实际 %#x", got)
	}
}

// TestFindWindowByTitlePrefixSkipsOtherProcesses 进程过滤：别的进程的窗口
// 不能被当成自己的窗口。
func TestFindWindowByTitlePrefixSkipsOtherProcesses(t *testing.T) {
	title := fmt.Sprintf("SIPFindWindowOther-%d-%d", os.Getpid(), time.Now().UnixNano())
	hwnd := newTestWindow(t, title)

	// 找一个**不属于本进程**的窗口，用它的标题查一遍：必须查不到（进程过滤）。
	ours := map[uintptr]bool{hwnd: true}
	checked := 0
	for h := range enumAllTopLevelWindows(t) {
		if ours[h] {
			continue
		}
		var pid uint32
		winTestUser32.NewProc("GetWindowThreadProcessId").Call(h, uintptr(unsafe.Pointer(&pid)))
		if int(pid) == os.Getpid() {
			continue
		}
		text := windowText(h)
		if text == "" {
			continue
		}
		if got := findWindowByTitlePrefix(text); got == h {
			t.Fatalf("别的进程的窗口 %#x（标题 %q）不该被匹配到", h, text)
		}
		checked++
		if checked >= 20 {
			break
		}
	}
	if checked == 0 {
		t.Skip("桌面上没有可检查的其他进程窗口，跳过")
	}
}

// windowText 读窗口标题（测试辅助）。对**别的进程**的窗口 GetWindowTextW 不发
// 消息、直接取内部标题，不会卡住。
func windowText(hwnd uintptr) string {
	buf := make([]uint16, 256)
	n, _, _ := winTestUser32.NewProc("GetWindowTextW").Call(
		hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

// TestFindWindowByTitlePrefixEnumeratesSameWindows 枚举范围必须与 EnumWindows
// 一致（同一批顶层窗口，含不可见的）——改用窗口链表遍历后要钉住这条。
func TestFindWindowByTitlePrefixEnumeratesSameWindows(t *testing.T) {
	ref := enumAllTopLevelWindows(t)
	got := walkAllTopLevelWindows(t)
	if len(ref) == 0 {
		t.Skip("桌面没有顶层窗口，跳过")
	}
	if len(ref) != len(got) {
		t.Fatalf("枚举到的顶层窗口数不一致：EnumWindows %d 个，窗口链表 %d 个", len(ref), len(got))
	}
	for h := range ref {
		if !got[h] {
			t.Fatalf("EnumWindows 枚举到 %#x，窗口链表遍历漏了它", h)
		}
	}
}

// TestFindWindowByTitlePrefixDoesNotLeakCallbackSlots 回归测试：反复查找标题
// **不得**耗尽 Go 运行期的回调表（2000 槽，用满即进程当场死亡）。
// 曾经的实现每次调用都新建一个回调，跑满 2000 次就 fatal error。
func TestFindWindowByTitlePrefixDoesNotLeakCallbackSlots(t *testing.T) {
	title := fmt.Sprintf("SIPFindWindowLeak-%d-%d", os.Getpid(), time.Now().UnixNano())
	hwnd := newTestWindow(t, title)

	// 超过 cb_max（2000）次：旧实现在这里直接 fatal error，测试进程被杀。
	for i := 0; i < 2500; i++ {
		if got := findWindowByTitlePrefix(title); got != hwnd {
			t.Fatalf("第 %d 次查找应找到 %#x，实际 %#x", i, hwnd, got)
		}
	}
}
