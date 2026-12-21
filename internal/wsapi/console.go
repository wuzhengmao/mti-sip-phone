package wsapi

import "strings"

// ConsoleWindowName 网页控制台的窗口标识（window.name）：
// "mti-sip-phone_" + host，冒号换成下划线。
//
// 例：127.0.0.1:8765 → mti-sip-phone_127.0.0.1_8765。
// 服务端在返回 index.html 时按请求的 Host 把标识注入页面；页面里同时保留
// 按 location.host 计算的同规则回退（直接以文件方式打开时也能得到一致的标识）。
func ConsoleWindowName(host string) string {
	return "mti-sip-phone_" + strings.ReplaceAll(host, ":", "_")
}

// ConsoleConnected 当前是否有网页控制台在用。
//
// 信息源是 conns 连接表，但**只认握手时带 ?client=console 的连接**（控制台
// 页面在 web/js/store.js 里显式带这个标识；SDK 带 ?client=sdk，未带标识的
// 第三方连接也按 SDK 处理）。不能拿"存在任意 WS 连接"当控制台已打开——
// SDK 连着而控制台没开时，误判会让用户以为控制台开着、点托盘毫无反应。
func (s *Server) ConsoleConnected() bool {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	for _, console := range s.conns {
		if console {
			return true
		}
	}
	return false
}
