package core

// 提示音编排（GUI 与仅托盘无 UI 版共用一份）。
//
// 早期编排写在 internal/ui 的事件处理里，于是 no-ui 版（不链接界面层）整组
// 提示音都不会响：来电振铃、本地回铃、遇忙/挂断、自动接听"嘀"、按键回显。
// 现在统一由 core 在**状态更新点**触发（OnIncoming / OnRinging / OnEstablished /
// OnTerminated / OnFailed / SendDTMF），界面只负责画面，无 UI 版与网页走同一条路。
//
// 约束：
//   - 播放实现由 internal/audio.Manager 提供（main 注入），方法全部是
//     "排队后立即返回"（见 audio/manager.go 的线程模型），这里在 SIP/事件
//     goroutine 上同步调用也不会阻塞信令；
//   - 状态（回铃是否在放、结束音是否已放）记在 Call 上，与通话同一把锁更新，
//     SIP 层重复上报结束也不会让提示音重复响；
//   - 日志：无 UI 版没有画面可看，Info 级记录每条提示音的触发（唯一可核对的
//     运行证据）；GUI 版保持 Debug，避免日志变噪（默认 info 级不输出）。

import (
	"fmt"

	"mti-sip-phone/internal/logx"
	"mti-sip-phone/internal/variant"
)

// TonePlayer 提示音播放能力（internal/audio.Manager 实现，main 注入；
// nil = 无声，例如测试或音频后端不可用）。
type TonePlayer interface {
	// PlayRing 循环播放来电振铃（振铃专用扬声器）。
	PlayRing()
	// PlayRingback 循环播放本地回铃音（呼出无早期媒体时）。
	PlayRingback()
	// PlayBusy 播放一次遇忙音（486 / 600）。
	PlayBusy()
	// PlayHangup 播放一次挂断音（其余结束原因）。
	PlayHangup()
	// PlayBeep 播放一次自动接听接通提示音（"嘀"）。
	PlayBeep()
	// PlayDTMF 播放一次按键回显音。
	PlayDTMF(digit string)
	// StopRing 停止当前提示音（振铃/回铃/接通"嘀"）。
	StopRing()
}

// 提示音种类（日志字段，便于 grep）。
const (
	toneKindRing     = "ring"
	toneKindRingback = "ringback"
	toneKindStop     = "stop"
	toneKindBusy     = "busy"
	toneKindHangup   = "hangup"
	toneKindBeep     = "beep"
	toneKindDTMF     = "dtmf"
)

// SetTonePlayer 注入提示音播放能力（main 在组装阶段调用一次）。
func (a *App) SetTonePlayer(tp TonePlayer) { a.tonePlayer = tp }

// logTone 记录一次提示音触发：无 UI 版走 Info（没有界面，日志是唯一证据），
// GUI 版走 Debug（默认级别不输出，不增加日常日志噪音）。
func logTone(kind, callID, detail string) {
	log := logx.Logger().Debug
	if variant.NoUI {
		log = logx.Logger().Info
	}
	log("提示音已触发", "kind", kind, "callId", callID, "detail", detail)
}

// PlayKeyTone 本机播放一次按键回显音。
//
// 桌面空闲拨号盘（只输入号码、不发 DTMF）走这里；通话中的按键交给
// SendDTMF 统一触发（网页 call.dtmf 与桌面号码盘是同一条路，避免双响）。
func (a *App) PlayKeyTone(digit string) {
	if a.tonePlayer == nil {
		return
	}
	logTone(toneKindDTMF, "", digit)
	a.tonePlayer.PlayDTMF(digit)
}

func (a *App) playRing(callID string) {
	if a.tonePlayer == nil {
		return
	}
	logTone(toneKindRing, callID, "")
	a.tonePlayer.PlayRing()
}

func (a *App) playRingback(callID string) {
	if a.tonePlayer == nil {
		return
	}
	logTone(toneKindRingback, callID, "")
	a.tonePlayer.PlayRingback()
}

func (a *App) playBusy(callID, reason string) {
	if a.tonePlayer == nil {
		return
	}
	logTone(toneKindBusy, callID, reason)
	a.tonePlayer.PlayBusy()
}

func (a *App) playHangup(callID, reason string) {
	if a.tonePlayer == nil {
		return
	}
	logTone(toneKindHangup, callID, reason)
	a.tonePlayer.PlayHangup()
}

func (a *App) playBeep(callID string) {
	if a.tonePlayer == nil {
		return
	}
	logTone(toneKindBeep, callID, "")
	a.tonePlayer.PlayBeep()
}

func (a *App) stopToneRing(callID, why string) {
	if a.tonePlayer == nil {
		return
	}
	logTone(toneKindStop, callID, why)
	a.tonePlayer.StopRing()
}

// IsBusyReason 结束原因是否属于"忙"：486 Busy Here / 600 Busy Everywhere
// （SIP 层给的 reason 形如 "486 Busy Here"）。提示音编排与界面共用这一份。
func IsBusyReason(reason string) bool {
	code := 0
	if _, err := fmt.Sscanf(reason, "%d", &code); err != nil {
		return false
	}
	return code == 486 || code == 600
}

// OnAutoAnswered 自动接听即将进入接通流程（sip 层在启动全双工音频流之前
// 调用）：先停掉可能仍在响的振铃（延迟接听 answer-after>0 会先振铃），
// 再播一次接通提示音"嘀"。
//
// 必须早于音频流启动：提示音设备若在全双工流设备运行期间创建，首通会静默
// （见 internal/sip/phone_video.go 的 answerIncoming）。手动接听不调用。
// 标记 autoAnswered 后，OnEstablished 不再 StopRing——否则会把"嘀"停掉。
func (a *App) OnAutoAnswered(callID string) {
	if !a.updateCall(callID, func(c *Call) { c.autoAnswered = true }) {
		return
	}
	a.stopToneRing(callID, "自动接听")
	a.playBeep(callID)
}
