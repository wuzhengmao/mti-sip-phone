//go:build noui

package core

// 提示音编排的回归测试（仅托盘无 UI 版构建路径）。
//
// 背景：编排原先写在 internal/ui 的事件处理里，no-ui 版不链接界面层，
// 于是振铃/回铃/挂断/忙音全都不响。现在编排在 core（见 tones.go），GUI 与
// no-ui 共用同一份；这些用例用假播放器断言"什么事件触发哪种提示音、何时停、
// 是否只响一次"，不打开任何声卡，可在无音频设备的 CI 上跑。

import (
	"reflect"
	"testing"

	"mti-sip-phone/internal/config"
)

// fakeTonePlayer 记录提示音调用序列。
type fakeTonePlayer struct {
	events []string
}

func (f *fakeTonePlayer) PlayRing()             { f.events = append(f.events, "ring") }
func (f *fakeTonePlayer) PlayRingback()         { f.events = append(f.events, "ringback") }
func (f *fakeTonePlayer) PlayBusy()             { f.events = append(f.events, "busy") }
func (f *fakeTonePlayer) PlayHangup()           { f.events = append(f.events, "hangup") }
func (f *fakeTonePlayer) PlayBeep()             { f.events = append(f.events, "beep") }
func (f *fakeTonePlayer) PlayDTMF(digit string) { f.events = append(f.events, "dtmf:"+digit) }
func (f *fakeTonePlayer) StopRing()             { f.events = append(f.events, "stop") }

// take 取走并清空已记录的事件（分段断言用）。
func (f *fakeTonePlayer) take() []string {
	e := f.events
	f.events = nil
	return e
}

func newToneTestApp() (*App, *fakeTonePlayer) {
	app := New(config.Default(), nil, NewBus())
	tp := &fakeTonePlayer{}
	app.SetTonePlayer(tp)
	return app, tp
}

func wantToneEvents(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("提示音调用序列 = %v，期望 %v", got, want)
	}
}

// TestToneIncomingRing 来电振铃与停止：
// 来电 → 开始循环振铃；接听 / 拒接 / 对端取消 → 停止振铃。
func TestToneIncomingRing(t *testing.T) {
	cases := []struct {
		name string
		end  func(*App)
		want []string // 结束动作触发的提示音
	}{
		{"接听", func(a *App) { a.OnEstablished("c1") }, []string{"stop"}},
		{"拒接", func(a *App) { a.OnTerminated("c1", "rejected") }, []string{"stop", "hangup"}},
		{"对端取消", func(a *App) { a.OnTerminated("c1", "remote_cancel") }, []string{"stop", "hangup"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			app, tp := newToneTestApp()
			app.OnIncoming("c1", IncomingCall{Remote: "1002"})
			wantToneEvents(t, tp.take(), []string{"ring"})
			c.end(app)
			wantToneEvents(t, tp.take(), c.want)
		})
	}
}

// TestToneAutoAnswer 自动接听：
//   - 立即自动接听（本地开关 / answer-after=0）不播振铃，先停掉任何残留提示音，
//     再播一次接通"嘀"；接通时不能再 StopRing（会把"嘀"停掉）。
//   - 延迟自动接听（answer-after>0）此前在振铃：停止振铃后播"嘀"。
func TestToneAutoAnswer(t *testing.T) {
	t.Run("立即自动接听", func(t *testing.T) {
		app, tp := newToneTestApp()
		app.OnIncoming("c1", IncomingCall{Remote: "1002", AutoAnswer: true})
		wantToneEvents(t, tp.take(), nil) // 不播振铃
		app.OnAutoAnswered("c1")
		app.OnEstablished("c1")
		wantToneEvents(t, tp.take(), []string{"stop", "beep"})
	})

	t.Run("延迟自动接听", func(t *testing.T) {
		app, tp := newToneTestApp()
		app.OnIncoming("c1", IncomingCall{Remote: "1002"})
		wantToneEvents(t, tp.take(), []string{"ring"})
		app.OnAutoAnswered("c1")
		app.OnEstablished("c1")
		wantToneEvents(t, tp.take(), []string{"stop", "beep"})
	})

	t.Run("手动接听只停振铃不播嘀", func(t *testing.T) {
		app, tp := newToneTestApp()
		app.OnIncoming("c1", IncomingCall{Remote: "1002"})
		tp.take()
		app.OnEstablished("c1")
		wantToneEvents(t, tp.take(), []string{"stop"})
	})
}

// TestToneOutgoingRingback 本地回铃音：
// 180（无早期媒体）→ 开始放；183+SDP（对端回铃音）→ 停止；
// 接通 / 失败 → 停止。重复的 180 不重复起播。
func TestToneOutgoingRingback(t *testing.T) {
	newOutgoing := func() (*App, *fakeTonePlayer) {
		app, tp := newToneTestApp()
		app.upsertCall(&Call{ID: "c2", Direction: "outgoing", State: CallRinging})
		return app, tp
	}

	t.Run("180 起播且不重复", func(t *testing.T) {
		app, tp := newOutgoing()
		app.OnRinging("c2", false)
		app.OnRinging("c2", false) // 重传的 180：不能重复起播
		wantToneEvents(t, tp.take(), []string{"ringback"})
	})

	t.Run("183 早期媒体停止本地回铃", func(t *testing.T) {
		app, tp := newOutgoing()
		app.OnRinging("c2", false)
		app.OnRinging("c2", true)
		wantToneEvents(t, tp.take(), []string{"ringback", "stop"})
	})

	t.Run("接通停止", func(t *testing.T) {
		app, tp := newOutgoing()
		app.OnRinging("c2", false)
		app.OnEstablished("c2")
		wantToneEvents(t, tp.take(), []string{"ringback", "stop"})
	})

	t.Run("失败停止", func(t *testing.T) {
		app, tp := newOutgoing()
		app.OnRinging("c2", false)
		app.OnFailed("c2", "486 Busy Here")
		wantToneEvents(t, tp.take(), []string{"ringback", "stop", "busy"})
	})
}

// TestToneEndOnce 结束提示音：
//   - 结束原因为忙（486/600）→ 一次忙音；
//   - 其它结束原因 → 一次挂断音；
//   - 同一通话重复上报结束（SIP 层可能发生）→ 不再重复响。
func TestToneEndOnce(t *testing.T) {
	t.Run("忙音且只响一次", func(t *testing.T) {
		app, tp := newToneTestApp()
		app.OnIncoming("c1", IncomingCall{Remote: "1002"})
		tp.take()
		app.OnFailed("c1", "486 Busy Here")
		wantToneEvents(t, tp.take(), []string{"stop", "busy"})
		app.OnFailed("c1", "486 Busy Here")     // 重复上报：不再响
		app.OnTerminated("c1", "remote_hangup") // 同一通话的迟到结束：同样不再响
		wantToneEvents(t, tp.take(), nil)
	})

	t.Run("600 也算忙", func(t *testing.T) {
		app, tp := newToneTestApp()
		app.upsertCall(&Call{ID: "c2", Direction: "outgoing", State: CallRinging})
		app.OnFailed("c2", "600 Busy Everywhere")
		wantToneEvents(t, tp.take(), []string{"stop", "busy"})
	})

	t.Run("其它原因放挂断音且只响一次", func(t *testing.T) {
		app, tp := newToneTestApp()
		app.OnIncoming("c3", IncomingCall{Remote: "1002"})
		tp.take()
		app.OnTerminated("c3", "remote_hangup")
		wantToneEvents(t, tp.take(), []string{"stop", "hangup"})
		app.OnTerminated("c3", "remote_hangup")
		wantToneEvents(t, tp.take(), nil)
	})
}

// toneFakeTel 只实现 SendDTMF（其余方法由内嵌 nil 接口兜底，调用会 panic）。
type toneFakeTel struct {
	Telephony
	sent []string
}

func (f *toneFakeTel) SendDTMF(callID, digit string) error {
	f.sent = append(f.sent, callID+":"+digit)
	return nil
}

// TestToneDTMFOnce 网页 call.dtmf（与桌面通话中按键同一条 core.SendDTMF）
// → 本机只响一次按键音，同时把 DTMF 送到电话层。
func TestToneDTMFOnce(t *testing.T) {
	tel := &toneFakeTel{}
	app := New(config.Default(), tel, NewBus())
	tp := &fakeTonePlayer{}
	app.SetTonePlayer(tp)
	app.upsertCall(&Call{ID: "c1", Direction: "incoming", State: CallEstablished})

	if err := app.SendDTMF("c1", "5"); err != nil {
		t.Fatalf("发送 DTMF 失败: %v", err)
	}
	wantToneEvents(t, tp.take(), []string{"dtmf:5"})
	if len(tel.sent) != 1 || tel.sent[0] != "c1:5" {
		t.Fatalf("电话层收到的 DTMF = %v，期望 [c1:5]", tel.sent)
	}

	// 未接通不发、不响。
	app.upsertCall(&Call{ID: "r1", Direction: "outgoing", State: CallRinging})
	if err := app.SendDTMF("r1", "9"); err == nil {
		t.Fatal("振铃中的通话发送 DTMF 应失败")
	}
	wantToneEvents(t, tp.take(), nil)
}

// TestToneNoPlayer 未注入播放器（音频不可用）时不得 panic。
func TestToneNoPlayer(t *testing.T) {
	app := New(config.Default(), nil, NewBus())
	app.OnIncoming("c1", IncomingCall{Remote: "1002"})
	app.OnRinging("c1", false)
	app.OnEstablished("c1")
	app.OnTerminated("c1", "remote_hangup")
}
