package ui

// 桌面按键音的"不双响"契约测试（REQ-UI-029 + 网页 call.dtmf）：
// 通话中的按键音由 core.SendDTMF 统一播放（网页与桌面同一条路），
// 界面不能在调用它之外再单独响一次；空闲拨号盘只回显、不发 DTMF。
//
// 用假播放器断言调用序列，不打开声卡，也不依赖任何界面控件。

import (
	"reflect"
	"testing"

	"mti-sip-phone/internal/config"
	"mti-sip-phone/internal/core"
)

type uiToneRecorder struct {
	events []string
}

func (r *uiToneRecorder) PlayRing()             { r.events = append(r.events, "ring") }
func (r *uiToneRecorder) PlayRingback()         { r.events = append(r.events, "ringback") }
func (r *uiToneRecorder) PlayBusy()             { r.events = append(r.events, "busy") }
func (r *uiToneRecorder) PlayHangup()           { r.events = append(r.events, "hangup") }
func (r *uiToneRecorder) PlayBeep()             { r.events = append(r.events, "beep") }
func (r *uiToneRecorder) PlayDTMF(digit string) { r.events = append(r.events, "dtmf:"+digit) }
func (r *uiToneRecorder) StopRing()             { r.events = append(r.events, "stop") }

type uiToneTel struct {
	core.Telephony
	sent []string
}

func (t *uiToneTel) SendDTMF(callID, digit string) error {
	t.sent = append(t.sent, callID+":"+digit)
	return nil
}

// TestKeypadInCallToneOnce 通话中按键：一次按键音 + 一次 DTMF，不得双响。
func TestKeypadInCallToneOnce(t *testing.T) {
	tel := &uiToneTel{}
	c := core.New(config.Default(), tel, core.NewBus())
	rec := &uiToneRecorder{}
	c.SetTonePlayer(rec)
	c.OnIncoming("c1", core.IncomingCall{Remote: "1002"})
	c.OnEstablished("c1")
	rec.events = nil // 丢掉来电振铃/停止的记录，只看按键

	a := &App{core: c, uiState: uiInCall, activeCallID: "c1"}
	a.onKeypadDigit("5")

	if want := []string{"dtmf:5"}; !reflect.DeepEqual(rec.events, want) {
		t.Fatalf("通话中按键的提示音序列 = %v，期望 %v（同一按键只响一次）", rec.events, want)
	}
	if want := []string{"c1:5"}; !reflect.DeepEqual(tel.sent, want) {
		t.Fatalf("电话层收到的 DTMF = %v，期望 %v", tel.sent, want)
	}
}

// TestKeypadIdleToneWithoutDTMF 空闲拨号盘：响一声按键音，不发 DTMF。
func TestKeypadIdleToneWithoutDTMF(t *testing.T) {
	c := core.New(config.Default(), nil, core.NewBus())
	rec := &uiToneRecorder{}
	c.SetTonePlayer(rec)

	a := &App{core: c} // uiState 零值 = uiIdle
	a.onKeypadDigit("7")

	if want := []string{"dtmf:7"}; !reflect.DeepEqual(rec.events, want) {
		t.Fatalf("空闲拨号的提示音序列 = %v，期望 %v", rec.events, want)
	}
}

// TestKeypadCTIDialModeToneOnly CTI 拨号复用只输入号码（不发 DTMF），
// 仍要有一声按键回显。
func TestKeypadCTIDialModeToneOnly(t *testing.T) {
	c := core.New(config.Default(), nil, core.NewBus())
	rec := &uiToneRecorder{}
	c.SetTonePlayer(rec)

	a := &App{core: c, uiState: uiInCall, activeCallID: "c1", ctiDialMode: "consult"}
	a.onKeypadDigit("3")

	if want := []string{"dtmf:3"}; !reflect.DeepEqual(rec.events, want) {
		t.Fatalf("CTI 拨号复用的提示音序列 = %v，期望 %v", rec.events, want)
	}
}
