package main

import (
	"flag"
	"os"

	"mti-sip-phone/internal/logx"
	"mti-sip-phone/internal/watchdog"
)

// 健康看门狗参数：由主进程拉起自身（隐藏子进程）时注入，用户不应手动使用。
// 见 internal/watchdog——主进程假死（线程数骤降 / 回环健康检查超时）时，
// 子进程强杀并按原参数重启。所有探测只走本机，与外部网络状态无关。
var (
	watchdogMode   = flag.Bool("watchdog", false, "内部：健康看门狗子进程（勿手动使用）")
	watchdogParent = flag.Int("watchdog-parent", 0, "内部：被监视主进程 PID")
	watchdogPort   = flag.Int("watchdog-port", 0, "内部：回环健康检查端口")
	watchdogLogDir = flag.String("watchdog-logdir", "", "内部：看门狗日志目录")
)

// runWatchdogIfRequested 在看门狗模式下运行监控循环并返回 true（main 直接
// 结束）。必须放在自安装/单实例/日志初始化之前：看门狗不参与这些流程。
func runWatchdogIfRequested() bool {
	if !*watchdogMode {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	// `--` 之后的参数是主进程的原始启动参数，重启时原样使用
	//（flag.Parse 遇到 `--` 停止，剩余部分在 flag.Args()）。
	watchdog.Run(watchdog.Options{
		ParentPID:   *watchdogParent,
		WSPort:      *watchdogPort,
		LogDir:      *watchdogLogDir,
		ExePath:     exe,
		RestartArgs: flag.Args(),
	})
	return true
}

// startHealthWatchdog 在主进程里拉起健康看门狗（WS 服务就绪后调用）。
// 失败只告警，不影响启动。
func startHealthWatchdog(exePath string, wsPort int, logDir string) {
	if exePath == "" {
		logx.Logger().Warn("可执行文件路径为空，健康看门狗未启动")
		return
	}
	if err := watchdog.Start(exePath, wsPort, logDir, os.Args[1:]); err != nil {
		logx.Logger().Warn("启动健康看门狗失败（假死时不会自动恢复）", "err", err)
		return
	}
	logx.Logger().Info("健康看门狗已启动（假死时自动强杀并按原参数重启）", "wsPort", wsPort)
}
