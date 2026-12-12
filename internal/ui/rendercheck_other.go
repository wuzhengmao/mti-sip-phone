//go:build !windows

package ui

// mainWindowBlank 其他平台不做渲染健康检查：白屏是 Windows 上 GL 上下文
// 在远程桌面会话切换/休眠唤醒后失效导致的具体问题，见
// rendercheck_windows.go。返回 false = 「看上去正常」，不触发重启。
func mainWindowBlank() bool { return false }