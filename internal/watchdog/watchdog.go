// Package watchdog 提供进程健康看门狗：主进程启动后由同可执行文件的隐藏
// 子进程持续监视主进程，一旦「假死」就强制结束并按原参数重启。
//
// 背景：真机两次（2026-11-13、2026-12-12）出现同款假死——进程还在、端口
// 仍在监听，但线程数跌到 1、日志停摆，桌面与网页都无响应。进程内任何
// 自愈手段都会随线程一起消失，只能靠进程外看门狗兜底。判定只走本机
// （线程计数 + 127.0.0.1 回环健康检查），与外部网络状态无关。
package watchdog

import "time"

const (
	checkInterval    = 2 * time.Second  // 巡检间隔
	failThreshold    = 3                // 连续异常次数达到后重启
	httpTimeout      = 3 * time.Second  // 回环健康检查超时
	unhealthyThreads = 2                // 线程数 <= 2 视为假死（正常十几到几十）
	gracePeriod      = 15 * time.Second // 启动宽限（WS 服务刚拉起时可能未就绪）
)

// Options 看门狗参数（由主进程通过隐藏命令行参数注入）。
type Options struct {
	ParentPID   int      // 被监视的主进程 PID
	WSPort      int      // 主进程本机 WS 端口（回环健康检查，0 表示只看线程数）
	LogDir      string   // 日志目录（watchdog.log）
	ExePath     string   // 主进程可执行文件（重启用）
	RestartArgs []string // 重启主进程时使用的原始参数
	// Grace 启动宽限；<=0 用默认值（测试可调小）。
	Grace time.Duration
}

// unhealthy 汇总一次巡检的判定：线程数过低，或回环健康检查失败。
// 任一条成立即视为本次异常（失败计数由 nextFailures 维护）。
func unhealthy(threadCount int, threadErr error, httpErr error) bool {
	return (threadErr == nil && threadCount <= unhealthyThreads) || httpErr != nil
}

// nextFailures 维护连续异常计数：异常 +1，正常清零。
func nextFailures(prev int, bad bool) int {
	if bad {
		return prev + 1
	}
	return 0
}
