//go:build !windows

package tray

import (
	"time"

	"fyne.io/systray"
)

// showNotice 非 Windows 的可见反馈：systray 没有跨平台的通知 API，
// 临时把托盘标题/悬停提示改成提醒文案，几秒后恢复。
// （Windows 走真正的托盘气泡，见 notice_windows.go。）
func showNotice(title, text string) {
	if !trayReady() {
		return
	}
	systray.SetTooltip(text)
	systray.SetTitle(text)
	time.AfterFunc(5*time.Second, func() {
		systray.SetTitle("")
		applyTooltip()
	})
}
