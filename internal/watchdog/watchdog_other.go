//go:build !windows

package watchdog

// Start 非 Windows 平台暂时不启用健康看门狗（假死实际出现在 Windows 真机上；
// Linux 的更新重启已有 spawn 侧的兜底看门狗）。保留同一 API 便于后续扩展。
func Start(exePath string, wsPort int, logDir string, restartArgs []string) error { return nil }

// Run 非 Windows 平台不会被调用（没有 -watchdog 子进程）。
func Run(opts Options) {}
