package tray

import (
	"testing"
	"time"
)

// resetTrayState 清掉托盘全局状态，避免用例之间互相影响。
func resetTrayState() {
	state.mu.Lock()
	state.opts = Options{}
	state.lastOpen = time.Time{}
	state.ready = false
	state.mu.Unlock()
}

// TestOpenControlPageDecision 托盘"打开控制台"的行为判定（验收 b/c/d）：
//   - 已有网页控制台连接（ConsoleConnected=true）→ 不开新页，走"已打开"反馈；
//   - 只有 SDK 连接 / 完全没有连接（ConsoleConnected=false）→ 打开控制台；
//   - 菜单「在新窗口打开控制台」（force）→ 无条件走 OnOpenNew。
//
// 用回调替身断言，不依赖真实浏览器与真实托盘。
func TestOpenControlPageDecision(t *testing.T) {
	t.Cleanup(resetTrayState)

	cases := []struct {
		name             string
		consoleConnected bool
		force            bool
		wantOpen         int // OnOpen（真正打开浏览器）
		wantOpenNew      int // OnOpenNew（强制新窗口）
		wantNotice       int // OnAlreadyOpen（已打开反馈）
	}{
		{"控制台已连接：不新开、给反馈", true, false, 0, 0, 1},
		{"只有 SDK/无连接：打开控制台", false, false, 1, 0, 0},
		{"强制新窗口：无条件打开", true, true, 0, 1, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resetTrayState()
			var open, openNew, notice int
			state.mu.Lock()
			state.opts = Options{
				Title:            "MTI 软电话",
				ConsoleConnected: func() bool { return c.consoleConnected },
				OnOpen:           func() { open++ },
				OnOpenNew:        func() { openNew++ },
				OnAlreadyOpen:    func() { notice++ },
			}
			state.mu.Unlock()

			openControlPage(c.force)

			if open != c.wantOpen || openNew != c.wantOpenNew || notice != c.wantNotice {
				t.Fatalf("打开=%d 强制新开=%d 已打开反馈=%d，期望 %d/%d/%d",
					open, openNew, notice, c.wantOpen, c.wantOpenNew, c.wantNotice)
			}
		})
	}
}

// TestForcedOpenBypassesDebounce 用户刚点托盘收到"已打开"提醒后，立刻用菜单
// 「在新窗口打开控制台」必须马上生效（不能被 1 秒防抖挡住）。
func TestForcedOpenBypassesDebounce(t *testing.T) {
	t.Cleanup(resetTrayState)
	resetTrayState()

	var openNew, notice int
	state.mu.Lock()
	state.opts = Options{
		ConsoleConnected: func() bool { return true },
		OnOpenNew:        func() { openNew++ },
		OnAlreadyOpen:    func() { notice++ },
	}
	state.mu.Unlock()

	openControlPage(false) // 左键：已打开，弹提醒
	if notice != 1 {
		t.Fatalf("已打开时应给一次反馈，实际 %d", notice)
	}
	openControlPage(true) // 立刻强制新开：必须生效
	if openNew != 1 {
		t.Fatalf("强制新开应立即生效，实际调用 %d 次", openNew)
	}
}
