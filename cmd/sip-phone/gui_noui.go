//go:build noui

package main

import (
	"context"
	"fmt"

	"mti-sip-phone/internal/audio"
	"mti-sip-phone/internal/config"
	"mti-sip-phone/internal/core"
	"mti-sip-phone/internal/logx"
	"mti-sip-phone/internal/tray"
)

// runGUI 仅托盘无 UI 版（-tags noui，产物 mti-sip-phone-no-ui）：
// **只起系统托盘，不创建任何窗口**——主界面、通话面板、视频窗口、更新提示窗
// 都不存在（本构建根本不链接 internal/ui 与 fyne），所有操作都在网页控制台里做
// （托盘左键点击或菜单「打开控制台」→ 系统默认浏览器）。
//
// 参数表必须与 gui.go 的 !headless 版本逐一对齐（含最后的实例槽位 slot）——
// 历史踩坑：多实例那次改动漏了 headless 桩的参数，纯 Go 构建直接编不过。
// 这里前三个参数（audioMgr / cfgPath / slot）本变体用不到，用 _ 忽略：
// 音频设备经 main 注入 core（见 SetAudioControl），配置落盘也在 core 里。
func runGUI(app *core.App, _ *audio.Manager, cfg *config.Config, _ string, ctx context.Context, _ func() error, _ int) {
	url := fmt.Sprintf("http://127.0.0.1:%d/", cfg.WS.Port)

	// 托盘图标反映注册状态（REQ-UI-011）+「登录账号/退出账号」菜单项
	// （REQ-ACC-024）：先按核心状态快照置初值，之后每次 register.state 事件
	// 刷新。托盘内部用 regState 决定图标颜色（只有 registered 变绿，
	// registering 保持原色）与菜单项标签（registered/registering → 退出账号）。
	//
	// 坐席模式（REQ-ACC-028）：CTI 推 AGENT_ONLINE 后，托盘提示在
	// "MTI 软电话 - 2999" 后面追加坐席 displayName。
	snapshot := app.State()
	curReg := string(snapshot.Register.State)
	agentName := app.AgentDisplayName()
	// 坐席状态驱动托盘图标颜色（已注册且置忙/离席=黄、整理中=蓝，REQ-UI-011 修订）
	tray.SetAgentStatus(app.AgentStatus())
	detail := func() string {
		d := accountDetail(cfg)
		if agentName != "" {
			d += " " + agentName
		}
		// 座席状态跟在名字后面（用户口径，空格隔开）
		if st := app.AgentStatusText(); st != "" {
			d += " " + st
		}
		return d
	}
	applyReg := func(state string) {
		curReg = state
		tray.SetState(state, detail())
	}
	applyReg(curReg)

	// 只订阅注册状态与坐席模式：call.* / video.* / system.update 一律不处理
	// （没有窗口可弹，网页侧自己收这些事件）
	sub := app.Bus().Subscribe()
	defer app.Bus().Unsubscribe(sub)
	go func() {
		for ev := range sub {
			switch ev.Name {
			case "register.state":
				if data, ok := ev.Data.(map[string]any); ok {
					if state, ok := data["state"].(string); ok {
						applyReg(state)
					}
				}
			case "cti.agent":
				// 坐席模式（REQ-ACC-028/029）：在线时把 displayName 追加到托盘
				// 提示；坐席状态（空闲/置忙/整理中/离席）跟在其后，并驱动图标
				// 颜色（置忙/离席黄、整理中蓝）。
				if data, ok := ev.Data.(map[string]any); ok {
					mode, _ := data["agentMode"].(string)
					on := mode != core.AgentModeNone
					if on {
						agentName, _ = data["displayName"].(string)
					} else {
						agentName = ""
					}
					tray.SetAgentStatus(app.AgentStatus())
					tray.SetState(curReg, detail())
				}
			}
		}
	}()

	// 退出信号（SIGTERM / 自动更新重启）→ 结束托盘消息循环，回到 main 的
	// 退出收尾（SIP 注销、关库、释放单实例锁、必要时拉起新进程）
	go func() {
		<-ctx.Done()
		logx.Logger().Info("收到退出信号，正在关闭托盘")
		tray.Quit()
	}()

	logx.Logger().Info("仅托盘无 UI 版已启动（无界面，全部操作走网页控制台）",
		"控制台", url, "版本", core.Version)
	open := func(why string) {
		logx.Logger().Info("打开网页控制台", "url", url, "方式", why)
		if err := tray.OpenBrowser(url); err != nil {
			// 托盘点不开浏览器时用户会以为"点了没反应"，日志是唯一线索
			logx.Logger().Warn("打开浏览器失败", "url", url, "err", err)
		}
	}
	tray.Run(tray.Options{
		// 托盘提示与完整版**完全一致**（形如 "MTI 软电话 - 2999"）：
		// 不带版本号、也不区分变体名——两个版本是同一个应用（用户要求）
		Title: "MTI 软电话",
		// 当前有没有网页控制台在用（main 注入的 wsapi.Server.ConsoleConnected）。
		// 只有 ?client=console 的 WS 连接算数；SDK 客户端不算——否则 SDK 连着
		// 而控制台没开时会误判成"已打开"，点托盘什么都不做。
		ConsoleConnected: consoleConnected,
		OnOpen: func() {
			// 托盘已确认当前没有控制台连接
			open("左键/菜单")
		},
		OnOpenNew: func() {
			// 逃生口：连接状态可能滞后（标签已关、WS 还没清掉），无条件新开
			open("强制新窗口")
		},
		// 「登录账号 / 退出账号」（REQ-ACC-024，与完整版托盘菜单一致）：signedIn
		// 为当前是否在"已注册侧"，点击取反执行登录/退出。SetRegistered 会落盘 +
		// 注册/注销（可能等网络响应），放 goroutine 不阻塞 systray 消息循环。
		OnAccount: func(signedIn bool) {
			go func() {
				if err := app.SetRegistered(!signedIn); err != nil {
					logx.Logger().Warn("登录/退出账号失败", "signedIn", signedIn, "err", err)
				}
			}()
		},
		OnQuit: func() {
			// 菜单「退出」：结束消息循环，main 照常走退出收尾
			tray.Quit()
		},
	})
}

// accountDetail 托盘提示里的附加信息（" - 2999"），未配置账号时为空。
func accountDetail(cfg *config.Config) string {
	if cfg == nil || cfg.Account.Account == "" {
		return ""
	}
	return " - " + cfg.Account.Account
}
