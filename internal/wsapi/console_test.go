package wsapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"mti-sip-phone/internal/config"
	"mti-sip-phone/internal/core"
)

// TestConsoleWindowName 控制台窗口标识的生成规则（验收 a）：
// "mti-sip-phone_" + host（冒号换成下划线）。
func TestConsoleWindowName(t *testing.T) {
	cases := []struct{ host, want string }{
		{"127.0.0.1:8765", "mti-sip-phone_127.0.0.1_8765"},
		{"127.0.0.1:8785", "mti-sip-phone_127.0.0.1_8785"},
		{"localhost:8765", "mti-sip-phone_localhost_8765"},
		{"127.0.0.1", "mti-sip-phone_127.0.0.1"},
	}
	for _, c := range cases {
		if got := ConsoleWindowName(c.host); got != c.want {
			t.Errorf("ConsoleWindowName(%q) = %q，期望 %q", c.host, got, c.want)
		}
	}
}

// TestIndexInjectsConsoleWindowName 控制台页面返回时按请求 Host 注入 window.name。
func TestIndexInjectsConsoleWindowName(t *testing.T) {
	app := core.New(config.Default(), nil, core.NewBus())
	srv := New(app)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("请求控制台页面失败: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("状态码应为 200，收到 %d", resp.StatusCode)
	}

	host := strings.TrimPrefix(ts.URL, "http://")
	want, _ := json.Marshal(ConsoleWindowName(host))
	if !strings.Contains(string(body), string(want)) {
		t.Fatalf("页面缺少注入的 window.name %s", want)
	}
	if strings.Contains(string(body), consoleWindowNamePlaceholder) {
		t.Fatal("页面残留 window.name 占位符")
	}
}

// dialWSClient 按 ?client= 标识建立 WS 连接（空 = 不带标识）。
func dialWSClient(t *testing.T, base, query string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(base, "http") + "/ws" + query
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("WS 连接失败(%s): %v", query, err)
	}
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") })
	// 等到服务端完成登记（连接建立后先推 system.state）。
	waitEvent(t, conn, "system.state")
	return conn
}

// waitConsoleConnected 轮询等待 ConsoleConnected 变成 want（断开登记在后台完成）。
func waitConsoleConnected(srv *Server, want bool) bool {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if srv.ConsoleConnected() == want {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return srv.ConsoleConnected() == want
}

// TestConsoleConnectedOnlyCountsConsoleClients 控制台与 SDK 连接的确定性区分（验收 b/c/d）：
//   - 未带标识 / ?client=sdk 的连接都不算"控制台已打开"（默认按 SDK 处理）；
//   - 只有 ?client=console 的连接才算；
//   - 控制台断开后立刻回到"未打开"。
func TestConsoleConnectedOnlyCountsConsoleClients(t *testing.T) {
	app := core.New(config.Default(), nil, core.NewBus())
	app.Start(context.Background())
	srv := New(app)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	if srv.ConsoleConnected() {
		t.Fatal("没有任何连接时不应判定为控制台已打开")
	}

	// 未带标识：一律按 SDK，不算控制台。
	_ = dialWSClient(t, ts.URL, "")
	if srv.ConsoleConnected() {
		t.Fatal("未带 client 标识的连接不应算控制台")
	}

	// SDK 明确标识：不算控制台（关键：SDK 连着而控制台没开时托盘必须还能打开）。
	sdkConn := dialWSClient(t, ts.URL, "?client=sdk")
	if srv.ConsoleConnected() {
		t.Fatal("只有 SDK 连接时不应判定为控制台已打开")
	}

	// 控制台连接：算。
	consoleConn := dialWSClient(t, ts.URL, "?client=console")
	if !srv.ConsoleConnected() {
		t.Fatal("有 ?client=console 连接时应判定为控制台已打开")
	}

	// 控制台断开 → 立即回到未打开（SDK 连接仍在，不能把它算进来）。
	_ = consoleConn.Close(websocket.StatusNormalClosure, "")
	if !waitConsoleConnected(srv, false) {
		t.Fatal("控制台断开后应回到未打开（SDK 连接不算控制台）")
	}

	// SDK 断开 → 仍然未打开。
	_ = sdkConn.Close(websocket.StatusNormalClosure, "")
	if srv.ConsoleConnected() {
		t.Fatal("全部断开后不应判定为控制台已打开")
	}
}
