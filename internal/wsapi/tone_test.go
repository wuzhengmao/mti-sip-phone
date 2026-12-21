package wsapi

// 网页 call.dtmf 的本机按键音（端到端）：
// WS 方法 → core.SendDTMF → 提示音播放器只响一次（与桌面号码盘同一条链路）。

import (
	"encoding/json"
	"reflect"
	"sync"
	"testing"
)

type wsToneRecorder struct {
	mu     sync.Mutex
	events []string
}

func (r *wsToneRecorder) add(e string) {
	r.mu.Lock()
	r.events = append(r.events, e)
	r.mu.Unlock()
}

func (r *wsToneRecorder) PlayRing()             { r.add("ring") }
func (r *wsToneRecorder) PlayRingback()         { r.add("ringback") }
func (r *wsToneRecorder) PlayBusy()             { r.add("busy") }
func (r *wsToneRecorder) PlayHangup()           { r.add("hangup") }
func (r *wsToneRecorder) PlayBeep()             { r.add("beep") }
func (r *wsToneRecorder) PlayDTMF(digit string) { r.add("dtmf:" + digit) }
func (r *wsToneRecorder) StopRing()             { r.add("stop") }

func (r *wsToneRecorder) reset() {
	r.mu.Lock()
	r.events = nil
	r.mu.Unlock()
}

func (r *wsToneRecorder) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.events
	r.events = nil
	return e
}

// TestWebDTMFPlaysToneOnce 网页发一个 DTMF：电话层收到一次，本机按键音响一次。
func TestWebDTMFPlaysToneOnce(t *testing.T) {
	ts, app, tel := newTestServerAll(t)
	rec := &wsToneRecorder{}
	app.SetTonePlayer(rec)

	conn := dialWS(t, ts.URL)
	waitEvent(t, conn, "system.state")

	sendRequest(t, conn, Message{ID: json.RawMessage("1"), Method: "call.dial",
		Params: json.RawMessage(`{"target":"1001"}`)})
	resp, _ := waitResponseAndEvent(t, conn, "call.dialing")
	callID := resp.Data.(map[string]any)["callId"].(string)
	waitEvent(t, conn, "call.established")
	rec.reset() // 丢掉呼叫阶段的回铃/停止记录

	sendRequest(t, conn, Message{ID: json.RawMessage("2"), Method: MethodDTMF,
		Params: json.RawMessage(`{"callId":"` + callID + `","digit":"5"}`)})
	got := waitResponse(t, conn)
	if got.OK == nil || !*got.OK {
		t.Fatalf("网页发送 DTMF 应成功，收到: %+v（错误: %+v）", got, got.Error)
	}

	if gotTones, want := rec.take(), []string{"dtmf:5"}; !reflect.DeepEqual(gotTones, want) {
		t.Fatalf("网页 DTMF 的本机按键音序列 = %v，期望 %v（只响一次）", gotTones, want)
	}
	if digits := tel.dtmfDigits(); !reflect.DeepEqual(digits, []string{"5"}) {
		t.Fatalf("电话层收到的 DTMF = %v，期望 [5]", digits)
	}
}
