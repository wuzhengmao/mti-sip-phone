//go:build windows

package watchdog

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// stillActive 是 GetExitCodeProcess 对仍在运行的进程返回的固定值（STILL_ACTIVE）。
const stillActive = 259

// Run 运行看门狗主循环（阻塞）。父进程正常退出时返回；执行重启后也返回
// （新主进程会拉起自己的看门狗，不会出现双看门狗）。
func Run(opts Options) {
	logf := newLogger(opts.LogDir)
	logf("看门狗启动 pid=%d 监视主进程 pid=%d wsPort=%d", os.Getpid(), opts.ParentPID, opts.WSPort)

	if opts.ParentPID <= 0 {
		logf("非法的父进程 PID，看门狗退出")
		return
	}
	grace := opts.Grace
	if grace <= 0 {
		grace = gracePeriod
	}
	client := &http.Client{
		Timeout:   httpTimeout,
		Transport: &http.Transport{}, // 零值即不使用任何代理，保证只走回环
	}
	started := time.Now()
	failures := 0

	for {
		if !processAlive(opts.ParentPID) {
			logf("主进程 pid=%d 已退出，看门狗退出", opts.ParentPID)
			return
		}
		if time.Since(started) >= grace {
			tc, tcErr := threadCount(opts.ParentPID)
			httpErr := probeWS(client, opts.WSPort)
			failures = nextFailures(failures, unhealthy(tc, tcErr, httpErr))
			if failures > 0 {
				logf("主进程健康异常（连续 %d/%d）：线程数=%d(%v) 回环探测=%v",
					failures, failThreshold, tc, tcErr, httpErr)
			}
			if failures >= failThreshold {
				logf("判定主进程 pid=%d 假死，强制结束并按原参数重启", opts.ParentPID)
				terminate(opts.ParentPID, logf)
				waitGone(opts.ParentPID, 10*time.Second, logf)
				waitPortFree(opts.WSPort, 10*time.Second, logf)
				if err := spawn(opts.ExePath, opts.RestartArgs); err != nil {
					logf("重启主进程失败：%v（看门狗退出，请手动启动）", err)
					return
				}
				logf("已按原参数拉起新主进程，看门狗退出（新进程会拉起自己的看门狗）")
				return
			}
		}
		time.Sleep(checkInterval)
	}
}

// Start 由主进程调用：拉起看门狗子进程（隐藏窗口，随主进程启动一次）。
// restartArgs 是主进程的原始启动参数，看门狗重启主进程时原样使用。
func Start(exePath string, wsPort int, logDir string, restartArgs []string) error {
	if exePath == "" {
		return fmt.Errorf("可执行文件路径为空")
	}
	args := []string{
		"-watchdog",
		"-watchdog-parent", strconv.Itoa(os.Getpid()),
		"-watchdog-port", strconv.Itoa(wsPort),
		"-watchdog-logdir", logDir,
		"--",
	}
	args = append(args, restartArgs...)
	cmd := exec.Command(exePath, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// processAlive 进程是否仍在运行（PID 存在且未退出）。
func processAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return true // 拿不到退出码（权限等）时保守认为还活着
	}
	return code == stillActive
}

// threadCount 统计指定进程的线程数（Toolhelp 快照，跨进程可用）。
func threadCount(pid int) (int, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snap)
	var te windows.ThreadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	n := 0
	err = windows.Thread32First(snap, &te)
	for err == nil {
		if int(te.OwnerProcessID) == pid {
			n++
		}
		err = windows.Thread32Next(snap, &te)
	}
	return n, nil
}

// probeWS 对主进程本机 WS 的健康接口做一次探测（只走 127.0.0.1）。
func probeWS(client *http.Client, port int) error {
	if port <= 0 {
		return nil
	}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/status", port))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// terminate 强制结束进程（TerminateProcess；对假死进程 taskkill 也可能失效，
// 这里直接用内核 API）。
func terminate(pid int, logf func(string, ...any)) {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		logf("打开主进程失败：%v", err)
		return
	}
	defer windows.CloseHandle(h)
	if err := windows.TerminateProcess(h, 1); err != nil {
		logf("TerminateProcess 失败：%v", err)
		return
	}
	logf("已强制结束主进程 pid=%d", pid)
}

// waitGone 等待进程真正消失（退出后 OS 释放单实例锁与端口）。
func waitGone(pid int, timeout time.Duration, logf func(string, ...any)) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	logf("等待主进程退出超时（继续重启）")
}

// waitPortFree 等待 WS 端口可再次绑定（主进程监听 0.0.0.0 时 127.0.0.1 也绑不上，
// 能绑上即端口已释放）。超时也继续，端口最多自动 +1。
func waitPortFree(port int, timeout time.Duration, logf func(string, ...any)) {
	if port <= 0 {
		return
	}
	deadline := time.Now().Add(timeout)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	for time.Now().Before(deadline) {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			_ = ln.Close()
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	logf("等待端口 %d 释放超时（继续重启）", port)
}

// spawn 按原参数启动主进程。
func spawn(exePath string, args []string) error {
	cmd := exec.Command(exePath, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd.Start()
}

// newLogger 返回追加写 watchdog.log 的日志函数（独立文件，不参与主日志轮转；
// 看门狗运行期极短，文件很小）。
func newLogger(dir string) func(string, ...any) {
	if dir == "" {
		dir = os.TempDir()
	}
	path := filepath.Join(dir, "watchdog.log")
	return func(format string, args ...any) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return
		}
		defer f.Close()
		fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05.000"), fmt.Sprintf(format, args...))
	}
}
