// mti-sip-phone 跨平台 SIP 软电话入口。
//
// 启动流程：
//  1. 解析命令行（sip:// 协议拉起参数）
//  2. 加载配置、初始化日志
//     2.5 自安装（REQ-UPD-024）：不在固定数据目录时复制过去、生成桌面快捷方式
//     并从固定目录重启（单实例锁之前，本进程不碰锁直接退出）
//  3. 单实例：第二实例把参数转发给第一实例后退出
//  4. 注册 sip:// 系统协议（幂等）
//  5. 组装核心：事件总线 + SIP 电话层 + 音频 + GUI + WS 服务
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	"mti-sip-phone/internal/audio"
	"mti-sip-phone/internal/autostart"
	"mti-sip-phone/internal/calllog"
	"mti-sip-phone/internal/config"
	"mti-sip-phone/internal/contacts"
	"mti-sip-phone/internal/core"
	"mti-sip-phone/internal/logx"
	"mti-sip-phone/internal/macurl"
	"mti-sip-phone/internal/multiinstance"
	"mti-sip-phone/internal/protocol"
	"mti-sip-phone/internal/selfinstall"
	"mti-sip-phone/internal/single"
	"mti-sip-phone/internal/sip"
	"mti-sip-phone/internal/updater"
	"mti-sip-phone/internal/variant"
	"mti-sip-phone/internal/wsapi"
)

// headless 无界面模式：跳过 GUI（仅 WS 服务），用于 Linux 服务器等无显示环境。
var headless = flag.Bool("headless", false, "无界面模式（不启动 GUI）")

// instanceSlot 实例槽位（多实例沙箱）：0/缺省 = 主实例（用原目录）；
// ≥1 = 沙箱实例，用独立数据目录（见 config.InstanceDir）。sip:// 链接也可用
// 查询参数 instance=N 指定（见 internal/protocol）。
var instanceSlot = flag.Int("instance", 0, "实例槽位（多实例沙箱，0=主实例）")

// showVersion 打印版本与目标平台后退出（CI 冒烟测试用：不需要图形会话）。
var showVersion = flag.Bool("version", false, "打印版本号后退出")

// consoleConnected 当前是否有网页控制台连接（?client=console 的 WS 连接）。
// 仅 no-ui 托盘使用（见 gui_noui.go 的 tray.Options.ConsoleConnected）；
// WS 服务创建后由 main 注入，其它变体不读取。
var consoleConnected func() bool

func main() {
	// macOS：AppKit 只能在**主线程**上使用。仅托盘无 UI 版的 systray.Run 只做
	// LockOSThread（锁住"调用它的当前线程"），Fyne 的 GLFW 同理——main 一开始
	// 就把主 goroutine 锁在主线程上，才能保证那个"当前线程"就是主线程。
	// 其余平台无副作用（本行不会执行）。
	if runtime.GOOS == "darwin" {
		runtime.LockOSThread()
	}
	flag.Parse()
	if *showVersion {
		fmt.Printf("mti-sip-phone %s (%s)\n", core.Version, core.Platform())
		return
	}
	// 健康看门狗模式（内部参数，见 internal/watchdog）：作为隐藏子进程只
	// 监视主进程，不参与自安装/单实例/日志初始化等任何启动流程。
	if runWatchdogIfRequested() {
		return
	}
	// 多实例协作用：早于这个时刻写入的「重启标记」属于上一次运行，不再触发重启。
	startedAt := time.Now()

	// macOS 的 sip:// 链接走苹果事件（点击链接时系统不给命令行参数）：处理器
	// 要尽早装上，否则"点链接冷启动"的那一次会漏掉。其余平台为空操作。
	macurl.Start()

	// 1. 解析 sip:// / sips:// 协议拉起参数（Windows 下形如 "proto:sips://..."）
	sipURL := protocol.FindURL(os.Args[1:])

	// 1.1 实例槽位：`-instance N` 优先，其次 sip:// 的 instance=N（缺省 0 = 主实例）。
	slot := *instanceSlot
	if slot <= 0 && sipURL != "" {
		if acc, err := protocol.ParseSipURL(sipURL); err == nil {
			slot = acc.Instance
		}
	}
	if slot < 0 || slot > 99 {
		fmt.Fprintf(os.Stderr, "实例槽位非法: %d（应为 0–99）\n", slot)
		os.Exit(1)
	}

	// 2. 配置与日志（沙箱实例用独立目录，配置/记录/通信录/日志互不影响）
	cfgDir, err := config.InstanceDir(slot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "获取配置目录失败: %v\n", err)
		os.Exit(1)
	}
	cfgPath := filepath.Join(cfgDir, "config.json")

	// ⚠️ 要在 Load **之前**记下"配置文件是否存在"：config.Load 在文件缺失时会
	// 立刻落盘一份默认配置（WS 端口 8765），之后再判就来不及改沙箱的端口起点了。
	_, statErr := os.Stat(cfgPath)
	cfgExisted := !os.IsNotExist(statErr)

	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载配置失败: %v\n", err)
		os.Exit(1)
	}
	logDir := cfg.Log.Dir
	if logDir == "" {
		logDir = filepath.Join(cfgDir, "logs")
	}
	// 日志输出：写文件时不输出控制台（REQ-LOG-006），文件关闭时输出控制台
	if err := logx.Init(cfg.Log.Level, logDir, cfg.Log.File, cfg.Log.Console); err != nil {
		fmt.Fprintf(os.Stderr, "初始化日志失败: %v\n", err)
		os.Exit(1)
	}
	defer logx.Close()

	// 2.5 自安装（REQ-UPD-024）：首次从"临时位置"（下载目录等）运行时，把自身
	// 复制到固定数据目录、在桌面生成指向副本的快捷方式，并从固定目录重启——
	// 固定自更新的替换目标与自启/协议注册目标，避免下载产物被清理后程序
	// "消失"。必须在单实例锁之前：本进程不碰锁直接退出，新进程正常拿锁，
	// 没有转发竞态；复制/启动失败回退原地运行（不阻断启动）。
	// macOS：点链接冷启动时 URL 是苹果事件（已缓存在 macurl），而自安装会把
	// 进程搬迁到 .app 并重启——事件不会跟着新进程走。先取出来：要搬迁就并入
	// 重启参数，不搬迁则在下方 SetHandler 之后补处理（否则首个 sip:// 链接会丢）。
	pendingURLs := macurl.Pending()

	exePath, exeErr := os.Executable()
	if exeErr != nil {
		logx.Logger().Warn("无法获取可执行文件路径，跳过自安装检查", "err", exeErr)
	} else if relocated, dst, err := selfinstall.Relocate(exePath,
		append(append([]string{}, os.Args[1:]...), pendingURLs...)); err != nil {
		logx.Logger().Warn("自安装失败，继续从当前位置运行", "err", err)
	} else if relocated {
		logx.Logger().Info("已复制到固定数据目录并重启", "src", exePath, "dst", dst)
		os.Exit(0)
	}

	// 沙箱实例：首次启动（还没有配置文件）时按「8765 + 10×槽位」给 WS 端口一个
	// 起点（槽位 1 → 8775、槽位 2 → 8785，被占用仍会自动 +1 并存入本实例自己的
	// 配置），免得与主实例及其它槽位抢。已有配置（用户改过端口）时不覆盖。
	if slot >= 1 && !cfgExisted {
		cfg.WS.Port = config.SandboxWSPort(slot)
		// 沙箱实例本来就不做系统级自启注册（只由主实例负责），配置项也一并
		// 初始化为关，免得它的设置页显示"已开启"却其实没注册。
		cfg.AutoStart = false
		if err := cfg.Save(cfgPath); err != nil {
			logx.Logger().Warn("沙箱实例：改写 WS 端口起点失败", "err", err)
		} else {
			logx.Logger().Info("沙箱实例：首次启动，WS 端口起点已设为 8765+10×槽位",
				"instance", slot, "config", cfgPath, "wsPort", cfg.WS.Port)
		}
	}

	// 3. 单实例：锁文件在配置目录（沙箱实例有自己的锁，与其他槽位互不干扰）
	lockPath := filepath.Join(cfgDir, "instance.lock")
	releaseLock, err := single.Run(lockPath, os.Args[1:])
	if err != nil {
		if err == single.ErrAlreadyRunning {
			// 同时写日志：自更新重启时，新进程若因锁冲突走到这里会静默退出，
			// 日志是唯一线索（此前只打 stdout，无控制台时看不到）
			logx.Logger().Warn("检测到已有实例在运行，本进程转发参数后退出", "lock", lockPath, "args", os.Args[1:])
			fmt.Println("mti-sip-phone 已在运行，参数已转发给现有实例。")
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "单实例检查失败: %v\n", err)
		os.Exit(1)
	}

	// 崩溃现场记录：托盘版是 GUI 子系统构建（没有控制台），未捕获的 panic、
	// 运行期致命错误、cgo 里的非法访问都只会写 stderr——那里没人接，Windows
	// 事件日志也不会有记录（进程是「自己退出」的），表现为「软件凭空消失、
	// 日志停在半截」。这里把运行期崩溃输出另存一份，并把没有控制台时的
	// stderr 一并落到日志目录（有控制台时不动，控制台输出照旧）。
	//
	// ⚠️ 必须放在**单实例检查之后**：第二实例走到 single.Run 会转发参数后退出，
	// 若它在退出前也装一遍崩溃记录，会把**正在运行的实例**刚写好的 crash.log
	// 标题行冲掉（O_TRUNC），导致真正崩溃的那个实例现场丢失（真机踩过：多实例
	// 场景下挂机崩溃，crash.log 里只剩转发实例的标题、没有崩溃内容）。
	crashPath, archivedCrash, crashErr := logx.InstallCrashHandler(logDir, fmt.Sprintf(
		"mti-sip-phone %s (%s) pid=%d 实例=%d 参数=%q",
		core.Version, core.Platform(), os.Getpid(), slot, os.Args[1:]))
	if crashErr != nil {
		logx.Logger().Warn("崩溃记录未启用（崩溃时可能没有现场可查）", "err", crashErr)
	} else {
		logx.Logger().Info("崩溃记录已启用", "file", crashPath)
		if archivedCrash != "" {
			logx.Logger().Warn("上次运行的崩溃现场已归档（上次是异常退出）", "file", archivedCrash)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 自动更新的重启请求：只做标记并取消 ctx，真正的"释放单实例锁 →
	// 拉起新进程"统一放在退出收尾（spawnNewProcessIfRequested）——必须等
	// WS/SIP 监听关闭、SIP 注销完成后再启动新进程，否则新进程会把被占用的
	// WS 端口 +1 写回配置，并与旧进程重复注册。
	// exePath 在上方自安装步骤已取到（协议/自启注册、自动更新与重启共用）。
	var restartRequested atomic.Bool
	// notifyRestarting 在真正退出前用 WS **关闭帧**告诉网页端「我是主动重启」，
	// 引导器据此只做原端口重连、不走拉起逻辑（详见 internal/wsapi 的 CloseAllWithReason）。
	// WS 服务创建后赋值；未赋值（如极早期失败路径）时静默跳过。
	var notifyRestarting func(string)
	// restartWith 请求重启：reason 会进 WS 关闭帧（restart = 手动重启，
	// update = 安装更新——本实例自己升级或其它实例通知）。
	restartWith := func(reason string) error {
		if notifyRestarting != nil {
			notifyRestarting(reason)
		}
		restartRequested.Store(true)
		// Unix 侧先起看门狗兜底：正常退出时它只是多起一个实例（会被
		// 单实例锁拦住并自行退出），若退出收尾卡住则由它强杀旧进程并拉起
		// 新进程（实测 Debian X11 上更新后曾卡在 UI 退出阶段）
		startRestartWatchdog(exePath, os.Args[1:])
		stop()
		return nil
	}
	restart := func() error { return restartWith("restart") }

	logx.Logger().Info("mti-sip-phone 启动",
		"version", core.Version, "config", cfgPath, "instance", slot)

	// 4. 注册 sip:// 系统协议与开机自启：**只有主实例做**（沙箱实例的系统级
	// 注册会与主实例互相覆盖——尤其自启项：沙箱的空白配置默认开启自启，
	// 会把主实例注册的那条改写成不带槽位的启动项）。
	if slot != 0 {
		// 沙箱实例跳过系统级注册
	} else if exeErr != nil {
		logx.Logger().Warn("无法获取可执行文件路径，跳过协议注册", "err", exeErr)
	} else {
		if err := protocol.RegisterProtocol(exePath); err != nil {
			logx.Logger().Warn("注册 sip:// 协议失败（可稍后重试）", "err", err)
		}
		// 开机自动启动（REQ-UI-022）：按配置同步注册/移除，默认启用
		if cfg.AutoStart {
			if err := autostart.Enable(exePath); err != nil {
				logx.Logger().Warn("注册开机自启失败", "err", err)
			} else {
				logx.Logger().Debug("开机自启已注册", "exe", exePath)
			}
		} else {
			if err := autostart.Disable(); err != nil {
				logx.Logger().Warn("移除开机自启失败", "err", err)
			}
		}
	}

	// 5. 组装核心
	bus := core.NewBus()
	app := core.New(cfg, nil, bus)
	app.SetConfigPath(cfgPath)
	app.SetInstanceSlot(slot) // 诊断页拼 sip:// 拉起链接要用（沙箱实例要带 ?instance=N）
	// 网页控制台的配置能力（REQ-WS-016 起）：重启程序、开机自启项的注册/移除、
	// SIP 信令记录开关——core 拿不到这些（都在 main 里），按注入方式接进去。
	// 沙箱实例（slot != 0）本就不做系统级注册，这里传 nil 表示"该能力未接入"，
	// 网页端调用会得到明确的错误而不是静默生效。
	app.SetRestartFunc(restart)
	if slot == 0 {
		app.SetAutoStartController(func(on bool) error {
			if on {
				return autostart.Enable(exePath)
			}
			return autostart.Disable()
		})
	}
	app.SetSIPTraceController(sip.SetTraceEnabled)

	// 多实例协作：其它实例安装更新后会写共享标记（见 updater.OnInstalled）；
	// 本实例轮询到「新版本已就位、但自己跑的还是旧镜像」时，等**没有进行中的
	// 通话**再重启，避免打断话务。指纹取启动时的 exe——重启后的新进程与标记
	// 一致，不会再被同一条标记触发。
	if exePath != "" {
		go func() {
			fp, err := multiinstance.FileSHA256(exePath)
			if err != nil {
				logx.Logger().Warn("计算本实例可执行文件指纹失败，改按版本号判断升级标记", "err", err)
			}
			multiinstance.Watch(ctx, multiinstance.WatchOptions{
				OwnSlot:        slot,
				OwnFingerprint: fp,
				OwnVersion:     core.Version,
				StartedAt:      startedAt,
				IsBusy:         app.HasActiveCall,
				OnStale: func(m multiinstance.Marker) {
					logx.Logger().Info("其它实例已升级，本实例空闲后重启",
						"version", m.Version, "sourceSlot", m.SourceSlot, "instance", slot)
					if err := restartWith("update"); err != nil {
						logx.Logger().Warn("请求重启失败", "err", err)
					}
				},
			})
		}()
	}

	// 通话记录（REQ-CALL-007）：本地 SQLite（纯 Go 驱动，不影响交叉编译）。
	// 打不开只降级为"本次运行不记录"，不阻断启动。Close 幂等，退出收尾与
	// defer 都会调（见下方 spawnNewProcessIfRequested 之前那次）。
	var closeCallLog = func() {}
	if store, err := calllog.Open(filepath.Join(cfgDir, "call-log.db")); err != nil {
		logx.Logger().Warn("打开通话记录数据库失败，本次运行不记录通话记录", "err", err)
	} else {
		app.SetCallLog(store)
		closeCallLog = func() { _ = store.Close() }
	}
	defer closeCallLog()

	// 通信录（REQ-UI-032）：独立数据库文件（与通话记录分开，损坏互不影响）。
	// 只要打不开就降级为"本次运行没有通信录"，不阻断启动；Close 幂等，
	// 退出收尾与 defer 都会调（放在通话记录之后，退出时一并放掉）。
	var closeContacts = func() {}
	if store, err := contacts.Open(filepath.Join(cfgDir, "contacts.db")); err != nil {
		logx.Logger().Warn("打开通信录数据库失败，本次运行没有通信录", "err", err)
	} else {
		app.SetContacts(store) // 内部立刻载入内存快照（第一通来电就能显示名字）
		closeContacts = func() { _ = store.Close() }
	}
	defer closeContacts()

	// 自动更新（REQ-UPD-*）：**软电话自己**按配置的周期查询更新站点
	//（REQ-UPD-017，配了站点才查），查到新版本提示用户，用户确认后才下载、
	// 替换当前可执行文件并重启；业务前端仍可经 WS 强制推送。Cleanup 清理上次
	// 更新的残留文件，必须放在单实例锁之后（避免删到另一实例正在使用的文件）。
	upd := updater.New(updater.Options{
		Bus:     bus,
		ExePath: exePath,
		// 安装更新后的重启：关闭帧原因标成 update（网页端可区分，行为相同）
		Restart: func() error {
			return restartWith("update")
		},
		// 多实例：可执行文件替换成功后写共享标记，其它实例轮询到后会在空闲时重启。
		// 必须在本进程重启之前写（见 updater.applyNow 的调用时机）。
		OnInstalled: func(info core.UpdateInfo) {
			if exePath == "" {
				return
			}
			if err := multiinstance.RequestRestart(exePath, slot, info.Version); err != nil {
				logx.Logger().Warn("写入多实例重启标记失败，其它实例不会自动重启", "err", err)
				return
			}
			logx.Logger().Info("已通知其它实例：升级后空闲时一并重启", "version", info.Version, "instance", slot)
		},
		IsBusy: app.HasActiveCall,
		// 无 UI 版通常不会开着控制台，没人工可点：查到新版本就自动下载，下载完
		// 自动安装，有通话时 applyNow 会挂起等待（通话结束后再替换并重启）。
		AutoUpdate: variant.NoUI,
	})
	upd.Cleanup()
	app.SetUpdater(upd)
	// 下发配置里的更新站点（空 = 不检查）并启动轮询；headless 模式同样生效
	upd.SetUpdateConfig(core.SiteConfigSnapshot{
		URL:        cfg.Update.URL,
		AppID:      cfg.Update.AppID,
		Interval:   cfg.Update.Interval(),
		Prerelease: cfg.Update.Prerelease,
	})
	upd.Start(ctx)

	// 音频管理器：设备枚举与选择（REQ-MEDIA-002）。
	// 后端初始化在后台进行（音频服务不可达时 miniaudio 会长时间阻塞），
	// 最多等 2 秒即继续启动，就绪后由界面刷新设备列表。
	audioMgr := audio.NewManager()
	defer audioMgr.Close()
	// 网页控制台的配置页要枚举/选择音频设备（REQ-WS-016）：core 不能 import
	// internal/audio（会循环），所以注入一个适配器。
	app.SetAudioControl(audio.NewControl(audioMgr))
	// 提示音播放（振铃/回铃/挂断/忙音/自动接听"嘀"/按键音）：编排在 core，
	// GUI 与仅托盘无 UI 版共用（no-ui 不链接界面层，必须由核心层触发）。
	app.SetTonePlayer(audioMgr)
	// 音频后端是后台初始化的：就绪后广播 audio.ready，网页据此刷新设备列表
	//（桌面版用自己的 OnReady 回调刷新下拉，两者互不顶掉，见 Manager.OnReady）
	audioMgr.OnReady(app.NotifyAudioReady)
	// SIP 软电话：本地监听端口 40000~50000 随机选择空闲端口（REQ-ACC-013 修订），
	// rport 按配置开关（REQ-ACC-016，默认开启）
	sip.SetTraceEnabled(cfg.Log.SIPTrace) // SIP 信令记录按配置开关（默认关）
	phone, err := sip.NewPhone(app, audioMgr, cfg.Account.RPort)
	if err != nil {
		logx.Logger().Error("初始化 SIP 软电话失败", "err", err)
		os.Exit(1)
	}
	// TLS（REQ-ACC-006）：自签证书与密钥放实例自己的数据目录（多实例各一份）；
	// 只在传输方式为 tls 时才生成/启动 TLS 监听（见 Phone.Register）
	phone.SetTLSDir(filepath.Join(cfgDir, "tls"))
	// 监听本地 SIP 端口（呼入通道）：UDP 与 TCP 各起监听。
	// **探测即绑定**（BindSIPListenerPair 返回已占用的 listener）：多实例几乎
	// 同时启动时不会出现"各自探测到同一空闲端口、后绑定者失败"的 TOCTOU 竞态。
	udpLn, tcpLn, _, lnErr := sip.BindSIPListenerPair()
	if lnErr != nil {
		logx.Logger().Error("本地 SIP 监听端口不可用，呼入不可用（呼出不受影响）", "err", lnErr)
	} else {
		go func() {
			if err := phone.ServeUDP(ctx, udpLn); err != nil && ctx.Err() == nil {
				logx.Logger().Error("UDP SIP 监听失败", "err", err)
			}
		}()
		go func() {
			if err := phone.ServeTCP(ctx, tcpLn); err != nil && ctx.Err() == nil {
				logx.Logger().Error("TCP SIP 监听失败", "err", err)
			}
		}()
	}
	tel := core.Telephony(phone)
	defer phone.Close()
	// 按配置预选音频设备（仅记录选择，音频流在通话时按选择启动）
	if cfg.Audio.MicID != "" {
		audioMgr.SetMic(cfg.Audio.MicID)
	}
	if cfg.Audio.SpeakerID != "" {
		audioMgr.SetSpeaker(cfg.Audio.SpeakerID)
	}
	if cfg.Audio.RingSpeakerID != "" {
		audioMgr.SetRingSpeaker(cfg.Audio.RingSpeakerID)
	}
	// 音频预处理（REQ-MEDIA-007）：开关随通话流创建时生效
	audioMgr.SetPreprocess(audio.Preprocess{AEC: cfg.Audio.AEC, NS: cfg.Audio.NS, AGC: cfg.Audio.AGC})
	// 视频配置（REQ-VIDEO-002/005）：摄像头选择与采集参数在通话建立时生效
	phone.SetVideoConfig(cfg.Video)
	app.SetTel(tel)
	app.Start(ctx)
	defer func() { _ = tel.Close() }()

	// 6. 单实例参数转发服务（接收第二实例的 sip:// 拉起）
	go func() {
		port, err := single.ServeForward(lockPath, func(args []string) {
			handleLaunchArgs(app, cfg, args, nil)
		})
		if err != nil {
			logx.Logger().Warn("启动参数转发服务失败", "err", err)
			return
		}
		logx.Logger().Debug("参数转发服务已启动", "port", port)
	}()

	// 7. 本地 WS 控制服务。
	// WS 端口可配置（默认 8765），被占用时自动 +1 选择空闲端口并保存。
	// sip:// 引导器拉起时可能带 ?listen=<端口>：以它作为**起始端口**（引导器已
	// 探明它空闲，拉起后就等这个端口），被占用时仍走原有的 +1 回退并保存。
	wsStart := cfg.WS.Port
	if sipURL != "" {
		if acc, err := protocol.ParseSipURL(sipURL); err == nil && acc.Listen > 0 {
			wsStart = acc.Listen
		}
	}
	if wsPort := wsapi.FindFreeWSPort(wsStart, cfg.WS.AllowRemote); wsPort != cfg.WS.Port {
		logx.Logger().Info("WS 端口被占用，自动选择空闲端口", "port", wsPort, "起始", wsStart)
		cfg.WS.Port = wsPort
		_ = cfg.Save(cfgPath)
	}
	srv := wsapi.New(app)
	// no-ui 托盘判断"网页控制台是否已打开"的数据源（只认 ?client=console 的连接，
	// 见 internal/wsapi/console.go；SDK 连接不算）。
	consoleConnected = srv.ConsoleConnected
	// 重启/安装更新前用它把「即将重启」写进 WS 关闭帧（浏览器的 CloseEvent 能读到 code+reason）
	notifyRestarting = func(reason string) { srv.CloseAllWithReason(reason) }
	go func() {
		if err := srv.ListenAndServe(ctx, cfg.WS.Port, cfg.WS.AllowRemote); err != nil {
			logx.Logger().Error("WS 服务异常退出", "err", err)
			stop()
		}
	}()

	// 7.5 健康看门狗（Windows 实现，其他平台为空操作）：主进程假死——线程数
	// 骤降、日志停摆、端口仍在监听——时，由随进程启动的隐藏子进程强杀并按原
	// 参数重启。两次真机假死（2026-11-13、2026-12-12）线程全部消失，进程内
	// 自愈无从运行，只有进程外兜底能恢复。探测全部走本机，与外部网络无关。
	startHealthWatchdog(exePath, cfg.WS.Port, logDir)

	// 8. 处理启动时的 sip:// 参数
	if sipURL != "" {
		handleLaunchArgs(app, cfg, []string{sipURL}, nil)
	}

	// 8.5 macOS：接上苹果事件的 sip:// 链接（点击链接拉起/唤醒本实例时，
	// 系统是把 URL 投递给运行中的应用，而不是重新起进程带参数——那条路走
	// 单实例转发，这条路走这里）。其余平台为空操作。
	macurl.SetHandler(func(u string) {
		logx.Logger().Info("收到苹果事件的 sip:// 链接", "url", u)
		go handleLaunchArgs(app, cfg, []string{u}, nil)
	})
	// 搬迁前取出、又没搬迁（仍在原位置运行）的链接在这里补处理
	for _, u := range pendingURLs {
		go handleLaunchArgs(app, cfg, []string{u}, nil)
	}

	// 启动信息：GUI 子系统构建下无控制台（REQ-UI-013），统一写入日志；
	// 仅在 headless 模式（控制台子系统）下打印到标准输出。
	logx.Logger().Info("mti-sip-phone 已启动",
		"测试页面", fmt.Sprintf("http://127.0.0.1:%d/", cfg.WS.Port),
		"WS地址", fmt.Sprintf("ws://127.0.0.1:%d/ws", cfg.WS.Port),
		"配置目录", cfgDir)
	if *headless {
		fmt.Println("mti-sip-phone 已启动（headless）")
		fmt.Printf("测试页面: http://127.0.0.1:%d/\n", cfg.WS.Port)
	}

	// 9. GUI（无界面模式跳过；runGUI 按构建标签拆分——
	// headless 构建不含界面层，供纯 Go 交叉编译）。
	if !*headless {
		runGUI(app, audioMgr, cfg, cfgPath, ctx, restart, slot)
		stop()
		shutdown(app, tel) // 退出前注销 SIP（REQ-ACC-009）
		closeCallLog()     // 先放掉数据库，避免新进程启动时撞上旧库的写锁
		closeContacts()
		spawnNewProcessIfRequested(&restartRequested, exePath, releaseLock)
		return
	}

	<-ctx.Done()
	logx.Logger().Info("收到退出信号，正在关闭")
	shutdown(app, tel)
	closeCallLog()
	closeContacts()
	spawnNewProcessIfRequested(&restartRequested, exePath, releaseLock)
}

// spawnNewProcessIfRequested 自动更新/重启的收尾：释放单实例锁并拉起新进程。
// 只能在退出收尾调用（WS/SIP 监听已关闭、SIP 已注销）：先释放锁再启动，
// 否则新进程因锁冲突转发参数后退出；放在 shutdown 之后则避免 WS 端口漂移
// 与 SIP 双注册。拉起失败时新版本文件已就位，用户手动启动即可。
func spawnNewProcessIfRequested(requested *atomic.Bool, exePath string, releaseLock func()) {
	if !requested.Load() {
		return
	}
	logx.Logger().Info("重启收尾：释放单实例锁", "exe", exePath)
	if releaseLock != nil {
		releaseLock()
	}
	if exePath == "" {
		logx.Logger().Error("无法确定可执行文件路径，重启失败，请手动启动程序")
		return
	}
	cmd := exec.Command(exePath, os.Args[1:]...)
	// Unix 侧脱离父进程会话（setsid），避免随父进程/终端退出被终止
	cmd.SysProcAttr = detachSysProcAttr()
	if err := cmd.Start(); err != nil {
		logx.Logger().Error("拉起新进程失败，请手动启动程序", "exe", exePath, "err", err)
		return
	}
	logx.Logger().Info("已拉起新进程，当前进程退出", "pid", cmd.Process.Pid)
}

// shutdown 退出清理：注销 SIP 账户（发送 expires=0 的 REGISTER，REQ-ACC-009）。
// 给注销留出最多 3 秒发送时间，超时不影响退出。
func shutdown(app *core.App, tel core.Telephony) {
	if tel == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := tel.Unregister(ctx); err != nil {
		logx.Logger().Warn("退出注销失败", "err", err)
	}
}

// handleLaunchArgs 处理 sip:// / sips:// 协议拉起：解析注册信息 → 更新配置 → 触发注册。
// onDone 在 GUI 就绪后显示主界面（由调用方注入）。
func handleLaunchArgs(app *core.App, cfg *config.Config, args []string, onDone func()) {
	for _, a := range args {
		raw, ok := protocol.SplitURL(a)
		if !ok {
			continue
		}
		acc, err := protocol.ParseSipURL(raw)
		if err != nil {
			logx.Logger().Warn("sip:// / sips:// 链接解析失败", "url", raw, "err", err)
			continue
		}
		logx.Logger().Info("协议拉起", "url", logx.MaskSecrets(raw), "server", acc.Server, "account", acc.Account, "transport", acc.Transport)

		// 更新账户配置并触发注册
		newAcc := cfg.Account
		newAcc.Enabled = true
		// sip:// 拉起是**显式要求登录**（REQ-ACC-024）：强制启用账户（同时
		// 持久化，下次启动也会自动注册），不受此前「退出账号」（禁用账户）影响。
		newAcc.Server = acc.Server
		newAcc.Port = acc.Port
		newAcc.Transport = acc.Transport
		newAcc.Account = acc.Account
		newAcc.AuthUser = acc.Account
		// 备用 SIP 服务器（查询参数 slave，可重复）：整份替换。链接没带 slave
		// 参数就清掉已保存的备用列表（sip:// 拉起是整份覆盖账户语义）。
		newAcc.Slaves = acc.Slaves
		// 优先使用主节点（查询参数 preferprimary）：整份覆盖。
		newAcc.PreferPrimary = acc.PreferPrimary
		// 链接里**没带密码就不要动已保存的密码**：引导器拉起用的是不含明文密码的
		// 地址（页面拿不到密码，也不该下发），本机配置里已有密码；照抄空值会把
		// 内存里的密码清掉，注册直接 401 失败（真机踩过）。
		if acc.Password != "" {
			newAcc.Password = acc.Password
		}
		if err := app.UpdateAccount(newAcc); err != nil {
			logx.Logger().Error("应用 sip:// 配置失败", "err", err)
			continue
		}
		// sip:// 链接附带 updatesite（REQ-UPD-022）：把更新站点写进**本实例**的
		// 更新配置（只改 URL，应用 ID/周期/预览版保持原值）；省略 = 不改。
		// 走 SetUpdateConfig 拿全套：http/https 校验、落盘、下发 updater
		//（配置变化即立即查一次）、广播 system.updateConfig 同步桌面与网页。
		// 非法站点只告警，不中断账户拉起。
		if acc.UpdateSite != "" {
			upd := app.UpdateConfig()
			upd.URL = acc.UpdateSite
			if err := app.SetUpdateConfig(upd); err != nil {
				logx.Logger().Warn("应用 sip:// 链接里的更新站点失败", "url", acc.UpdateSite, "err", err)
			}
		}
		if onDone != nil {
			onDone()
		}
	}
}
