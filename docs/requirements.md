# mti-sip-phone 需求文档

> 本文档记录项目的全部需求，按模块与编号组织。需求变更时直接修改对应条目，并在 [changelog.md](../changelog.md) 中登记变更。
>
> 当前版本：**1.0.21**（已定版并合并到 master；更新时间 2026-10-31）

## 1. 项目概述

| 项 | 说明 |
| --- | --- |
| 项目定位 | 跨平台 SIP 软电话客户端（桌面 GUI 应用） |
| 技术栈 | Go 语言 |
| 目标平台 | Windows（x86_64、x86 32 位、ARM64）与 Linux（x86_64、arm64） |
| 对接服务端 | 标准 SIP 服务器，遵循 RFC 3261，不绑定具体厂商实现 |
| 媒体能力 | 完整语音通话（PCMA / PCMU / Opus，真实收发 RTP，接入本地音频设备） |
| 使用场景 | 网页操控型软电话：常驻托盘，通过本地 WebSocket 由网页控制，亦可独立拨号 |

## 2. 文档约定

| 项 | 说明 |
| --- | --- |
| 编号规则 | `REQ-<模块代号>-<三位序号>`，如 `REQ-WS-001` |
| 优先级 | **P0** 必须实现（1.0.0 交付范围）/ **P1** 重要 / **P2** 可选 |
| 状态 | 待开发 / 待验证 / 开发中 / 已完成 / 已废弃 |

## 3. 模块划分

| 代号 | 模块 | 说明 |
| --- | --- | --- |
| ACC | 账户与注册 | 账户配置、SIP 注册 |
| CALL | 呼叫控制 | 呼出、呼入、振铃、接听、挂断、通话记录 |
| CONTACT | 通信录 | 联系人（号码/名称/备注/常用）、拼音搜索、CSV 导入导出 |
| MEDIA | 媒体与音频 | PCMA/PCMU/Opus、麦克风与扬声器选择 |
| UI | 界面交互 | 完整版：托盘、主界面、来电窗口、通话面板、设置；仅托盘无 UI 版：只有托盘 |
| WS | 本地 WebSocket 接口 | 网页通过本机 WS 控制与监听软电话 |
| PROTO | sip:// 协议 | 网页通过 sip:// 拉起软电话并携带注册信息 |
| SDK | JS SDK | 供网页集成，封装 WS 控制与事件监听 |
| UPD | 自动更新 | 版本/架构上报、SDK 定时查询更新站点、下载替换与重启 |
| WEB | 网页控制台 | 用 JS SDK 实现的完整控制端：通话 / 通话记录 / 通信录 / 配置 / 诊断五个页面（1.0.15 取代原「测试页面」，并兼作仅托盘无 UI 版的唯一界面） |
| LOG | 日志 | 本地日志文件、SIP 信令与关键信息记录 |
| REL | 发布与版本 | 版本号约定（开发版 -rc / 正式版）、更新站点发布脚本与发布物元数据 |
| NFR | 非功能需求 | 跨平台构建、稳定性、安全 |

---

## 4. 需求清单

### 4.1 账户与注册（ACC）

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-ACC-001 | 支持配置 SIP 账户：服务器地址、端口、账号（AOR）、认证 ID、密码、显示名 | P0 | 已完成|
| REQ-ACC-002 | 支持传输协议 UDP、TCP、TLS（TLS 见 REQ-ACC-006） | P0 | 已完成|
| REQ-ACC-003 | 支持 SIP Digest 认证（MD5） | P0 | 已完成|
| REQ-ACC-004 | 显示注册状态：未注册 / 注册中 / 已注册 / 注册失败（含失败原因） | P0 | 已完成|
| REQ-ACC-005 | 按服务端返回的 expires 自动续注册；注册失败按指数退避重试 | P0 | 已完成|
| REQ-ACC-006 | **TLS(SIPS) 传输**：传输方式增加 `tls`（配置页「传输」下拉、配置文件 `account.transport`、`sip://…?transport=tls` 与 **`sips://账号:密码@服务器:端口`** 前缀三条入口，sips:// 即 TLS 且默认端口 **5061**）——注册、呼出（INVITE/ACK/BYE）、呼入信令全走 TLS：R-URI 与 Contact 用 `sips:`、Contact 带 `transport=tls`、Via 协议 `TLS`。**本端 TLS 监听**（接收 TLS 呼入）在传输为 tls 时按需启动，端口在 40000–50000 里另找一个空闲 TCP 端口（TLS 与明文 TCP 不能共用端口），证书为**自动生成的自签名证书**（RSA 2048、SAN 含本机各网卡 IP/hostname、有效期 10 年，持久化在实例数据目录 `tls/local-{cert,key}.pem`，重启不变、多实例各一份）。**服务器证书默认不校验**（内网自签开箱即用），配置页勾选「校验服务器证书」后按系统根证书校验并校验主机名；**不做客户端证书（mTLS）**。sip:// 与 sips:// 都注册为系统协议（Windows 两个方案各一个 ProgID、Linux .desktop 两个 MimeType）。**只加密信令：媒体仍是明文 RTP**（SRTP 见 REQ-MEDIA-009），界面已写明。**TCP/TLS 的 Contact 带 `transport` 参数**（`sips:` 带 `;transport=tls`、tcp 带 `;transport=tcp`；udp 不加，缺省即 udp）——对端按 Contact 的 URI 决定用哪种传输回来。**连接型传输自己做保活**：每 30 秒在既有连接上发 CRLF（RFC 5626 §3.5.1），防止服务端连接空闲超时（OpenSIPS `tcp_connection_lifetime` 分钟级 < 我们 210 秒的续注册周期）把连接关掉、导致对端 in-dialog 请求（BYE/ACK）送不回来。**本端 NAT 后的入向依赖服务端把 in-dialog 请求送回本端连接**（服务端路由配置责任，见 changelog「修复」末尾说明） | P2 | 已完成（真机联调通过：OpenSIPS 的 TLS 监听 10.168.4.40:15061 注册成功、Contact 为 `sips:…;transport=tls`；呼出、被叫、挂断、振铃中取消、长通话挂断均验证；本机两实例互拨的 INVITE/ACK/BYE 全走 TLS） |
| REQ-ACC-007 | 账户等配置持久化到配置文件，路径遵循平台规范（Windows 使用 AppData） | P0 | 已完成 |
| REQ-ACC-008 | 账户密码加密存储，不得明文落盘 | P0 | 已完成 |
| REQ-ACC-009 | 退出程序时发送 expires=0 的 REGISTER 注销，通知服务端下线 | P0 | 已完成 |
| REQ-ACC-010 | 配置了 SIP 账户（启用且服务器/账号非空）时，启动程序即自动发起注册，无需进设置页。**1.0.18 修订**：「启用账户」同时是登录/退出账号的总开关（REQ-ACC-024）——取消勾选（或托盘「退出账号」）后启动不注册；**sip:// 拉起强制启用并立即注册** | P0 | 已完成 |
| REQ-ACC-011 | SIP 服务器相关配置修改保存后，立即取消旧注册并以新配置重新注册。**1.0.18 修订**：**换账号**（服务器/端口/传输/账号/认证 ID 任一变化）时**先给旧账号发 expires=0 的 REGISTER 让它立即过期**，再注册新账号——此前只停本端旧注册循环，服务端旧绑定要等自然过期（默认 300 秒），期间打旧号码仍会送到本机。顺序与口径：先停旧注册循环（防它续注册）→ **在切配置之前**发注销（Contact 必须与注册时一致，服务端按 Contact URI 匹配删除）→ 静默路径（不发注册状态，界面不闪"未注册"）→ 尽力而为（最多等 2 秒，失败只记日志，不阻断新注册）。纯改密码/显示名/STUN 等的重注册**不打扰服务端** | P0 | 已完成 |
| REQ-ACC-012 | REGISTER 报文兼容 OpenSIPS：请求行与 To/From 携带用户名，location 表 username 显示账号名 | P0 | 已完成 |
| REQ-ACC-013 | 本地 SIP 监听端口可配置，默认 5060；启动时检测端口占用，被占用则 +1 递增探测 | P0 | 已完成 |
| REQ-ACC-014 | SIP 报文的 User-Agent 头为 "mti-sip-phone v<版本号>" 格式（如 mti-sip-phone v1.0.0） | P1 | 已完成 |
| REQ-ACC-020 | ~~**服务端心跳检测（仅 UDP 传输）**~~ **已取消（2026-10-23 用户要求）**：设置项、注册报文 User-Agent 的 `optchk` 标记、传输层 OPTIONS 计数与超时重注册整套移除；配置项 `account.optchk` 不再存在（旧配置里的该字段被忽略）。当前的反向通道心跳是 CTI 的 `MSP_HEARTBEAT`（REQ-ACC-026），与本项无关 | — | 已取消 |
| REQ-ACC-022 | **SIP 域名（可选）**：配置页 SIP 账户新增「域名」输入框（`account.domain`），**留空 = 用 SIP 服务器地址做域名**（历史行为一字不变）。配了域名后，**URI 里的域**用域名——REGISTER 的 R-URI/From/To、呼出 INVITE 的 From 与 To/R-URI（纯号码补全为 `sip:号码@域名`）；**网络目的地仍是 Server:Port**（域名多半只在服务器内部解析，本机不一定解析得了）：REGISTER 用 `SetDestination`，INVITE 用首条 `Route: <sip:服务器:端口;lr>`（与出站代理同一手法，**代理配置优先**）。Contact 不受影响（永远是本机地址）。域名允许带 `sip:`/`sips:` 前缀、`user@` 与端口，规范化时一律去掉（见 `config.NormalizeDomain`） | P1 | 已完成 |
| REQ-ACC-024 | **托盘菜单「登录账号 / 退出账号」+ 服务端注销通知**：① 托盘右键菜单在「显示主界面」下面**按当前注册状态**动态显示——**已注册/注册中 →「退出账号」**（发 expires=0、停注册周期，并把「启用账户」置 false，下次启动不再自动注册）、**未注册/注册失败 →「登录账号」**（启用账户并立即注册）；**共用「启用账户」这一个配置项**（与配置页勾选、WS `system.setAccount` 是同一开关，不另设「启动自动注册」）。② 支持服务端**注销通知**（私有控制协议的 `MSP_UNREGISTER`，见 REQ-ACC-025）：先同步回 200，再校验来源为注册服务器（`regPeerIP` 优先，未注册时解析配置服务器地址；判断不了时放行并告警）→ **记 Warn 日志、退出账号**；Event 不符/来源不符忽略。③ sip:// 拉起强制启用账户并注册；WS 断线自动注销（REQ-WS-020）的恢复同样尊重「启用账户」 | P1 | 已完成 |
| REQ-ACC-025 | **服务端私有控制协议（SIP NOTIFY `Event: MSP_*`，协议见 `docs/cti-sip-phone-protocol.md`）**：收到 out-of-dialog NOTIFY 时按 `Event` 头匹配 5 个事件并执行——`MSP_DIAL`（`{"destNo","withVideo"}` 拨号）、`MSP_ANSWER`（`{"withVideo"}` 接听当前来电）、`MSP_HANGUP`（无参，挂断当前通话）、`MSP_SET_AUTOANSWER`（`{"autoAnswer"}` 改自动接听开关）、`MSP_UNREGISTER`（`{"reason"}` 注销，即原 REQ-ACC-024 的注销通知）。**视频能力一律静默降级**：`withVideo=true` 但话机视频不可用（`VideoUsable()` = 构建支持 + 配置总开关）或呼入本身不含视频（`Call.HasVideo`）时，降级为纯音频拨号/接听，只记 Info 日志、不报错。实现要求：handler 内**先同步回 200**（sipgo 对可靠传输会在 handler 返回时立即终止未定事务）再异步执行；**只接受注册服务器来源**（`regPeerIP` 优先，判断不了时放行并告警）；REGISTER 的 `Allow` 头含 `NOTIFY`（否则 OpenSIPS `lookup("location","m")` 按方法过滤回 511） | P1 | 已完成 |
| REQ-ACC-026 | **反向话务控制（out-of-dialog SIP NOTIFY）+ 坐席心跳 + 通话面板复杂话务状态（MSP_EVENT_*）**（协议见 `docs/cti-sip-phone-protocol.md` 第二/三部分）：① 反向指令走 **out-of-dialog SIP NOTIFY**（`Event: MSP_ACTION`，body `{seq, extension, action, ...}`；早期版本的 in-dialog INFO 已废弃，**不要求正在通话**，monitor/takeover 等动作在通话外发起），动作含 consult / consultTransfer / consultThreeWay / finishConsult / exitThreeWay / transfer / whisper / stopWhisper / intervene / intercept / addConferenceMembers / removeConferenceMembers / mute·deaf·vmute 系列 / finishConference；**同一时间只允许一条在途**，**2 秒内没收到 `MSP_RESULT` 即判失败**，结果按 `seq` 对齐（超时与回执竞态只第一个生效）。② REGISTER Contact 追加 `;msp=support` 做能力协商。③ 话机注册成功后**周期性发送 `MSP_HEARTBEAT`**（`Event` 头区分，body `{seq, extension, expires, agentMode, displayName}`）：间隔可配置（`account.ctiHeartbeat`，默认 20 秒），`expires` = 间隔 × 2.5，注销即停；④ **协议 2026-10 修订：细粒度话务事件不再下发**——`MSP_EVENT_CALL_*` / `CONSULT_*` / `MONITOR_*` / `THREE_WAY_*` / `CONFERENCE_*` 全部取消，改为两条**整份面板**事件：`MSP_CALL_PANEL_UPDATED`（`callId`/`agent`/`callType`/`callMode`/`owner`/`state`/`startTime`/`failCause`/`callList[{callerNo, calledNo, peer, peerName, intercom, skillGroup, callType, callStatus, startTime, ringingTime, offhookTime}]`）与 `MSP_CONFERENCE_PANEL_UPDATED`（`confId`/`owner`/`memberList[{member, memberName, intercom, owner, state, timestamp}]`）。话机**整份覆盖**本地面板并发布 `call.panel`（桌面通话面板/话务条、网页控制台与 SDK 都基于它渲染；`state` 里 `monitor`/`listening` 映射成 `monitoring`、`whisper`/`whispering` 映射成 `whispering`）；**对外快照保留协议属性名、不丢弃话机未用到的属性**（`callStatus`/`callerNo`/`calledNo`/`intercom`/`ringingTime`/`offhookTime` 等原样交给 SDK，应用可能要用；唯一改写是 `peer`/`member` 合并成 `{number,name,note}` 对象（`note` 只在协议没给名称、回退通信录时才有），会议面板为 `{confId, owner, memberList[{member:{number,name,note}, intercom, owner, state, timestamp}]}`）；`callId` 为空表示面板空闲（关闭面板），会议 `memberList` 为空表示会议结束/被移出（退出会议界面并挂断本端）；`failCause`（cancel/refuse/takeover/fail）翻成中文经 `cti.failed` 提示。桌面面板沿用既有布局：服务端面板同时翻译进 `Call.CTI`（咨询/三方/监听/会议的各方与阶段）。**角色判定（用户口径，协议 §16.2 的 `owner`）**：`callMode=normal` 才显示「咨询/转移/会议」入口；`callMode=consult` 时 **`owner`（咨询方）显示三方/咨询转移/结束咨询，非 owner（被咨询方）不显示任何咨询相关控制**、按普通通话显示（`owner` 缺失的老服务端回退「`callList` 里有 `callType=consult` 的腿」）；`callMode=three-way` 时**只有 owner 显示移除/强制挂断按钮**，其他参与方只看到号码。**旧细粒度事件仅作为老服务端兜底保留**（收到过服务端面板后旧事件一律忽略）。⑤ 面板：两方通话保持左侧加咨询/转移/会议三按钮；号码与状态两行对换、呼出号码后绿色动态箭头；咨询/三方/监听/会议各有对应行与按钮；三方**不显示自己**、只列两个对端；会议成员行用矢量图标表示通话状态，owner 可点击切换成员的静音/禁听/禁视频并有移除(X)，普通成员只看状态、自己的会控用最下一排；主窗体拨号框可复用于咨询/转移/加会（复用期间只输入、不发 DTMF） | P1 | 已完成 |
| REQ-ACC-027 | **NAT 后的 UDP 监听端口映射保活**：UDP 传输 + 宣告了 NAT 地址（`account.publicIP` 或 STUN 公网 IP）时，每 20 秒**从 SIP 监听 socket 本身**向注册服务器发 CRLF 保活包（注册成功后立即补发一次），建立并刷新「公网地址:监听端口」的 NAT 映射——否则服务端按 Contact 送来的 in-dialog 请求（BYE/INFO）会被 NAT 丢弃（真机现象：一方挂断后另一方一直挂着）。TLS/TCP 走连接复用，无需保活。使用前提：UDP + NAT 环境需在配置页把「声明 IP」设为服务端看到的公网地址 | P1 | 已完成 |
| REQ-ACC-028 | **坐席模式（MSP_EVENT_AGENT_ONLINE / AGENT_OFFLINE）**：收到 `MSP_EVENT_AGENT_ONLINE`（body `{"extension","displayName","agentMode","isBusy","acw","isLeave","status","timestamp"}`）进入坐席模式，**不再按 expires 计时**（新协议里坐席状态的保持改由话机周期发送的 `MSP_HEARTBEAT` 维持，CTI 只在登录/登出/状态不一致时推一次 ONLINE/OFFLINE）；**`status`（CTI 侧记录的话机状态：free/dialing/ringing/talking/holding，大小写不敏感）与本地 `callStatus()` 比对，不一致时立即补发一次 `MSP_HEARTBEAT` 上报本地真实状态**（否则要等下一个心跳周期才能收敛）；`MSP_EVENT_AGENT_OFFLINE` 立即退出。**坐席状态归纳**（离席优先级最高）：`isLeave=true` → 离席，`isBusy=true && acw=true` → 整理中，`isBusy=true` → 置忙，否则空闲。**只有坐席模式才在通话面板第一行显示高级话务按钮**（咨询/转移/会议），且**只在两方通话已接通时显示**——拨号中、振铃中即使处于坐席模式也不显示。**坐席显示名**：进入坐席模式后窗口标题与托盘提示在「MTI 软电话 - 2999」后追加 `displayName` 与座席状态（空格隔开）；主窗体「已注册」后面显示**坐席按钮**（图标与交互见 REQ-ACC-034），非坐席模式（agentMode=none）隐藏。坐席状态统一发布 `cti.agent` 事件（`{displayName, agentMode, isBusy, acw, isLeave}`，`agentMode=none` 表示不在线）；`system.getState` 只带 `agentMode`（none=不在线），`call.panel` 不再携带坐席字段（避免重复）；退出坐席模式时若正停留在拨号复用（咨询/转移/加会）则一并退出；**登出账号（托盘/网页/SDK/服务端注销/断线自动注销）同样立即退出坐席模式** | P1 | 已完成 |
| REQ-ACC-029 | **INVITE 的 Call-Info：对端名称与呼叫类型**：呼入时解析 `Call-Info: <sip:2901@域>;display-name=%E6%B5%8B%E8%AF%951;call-type=consult`——`display-name` 做 URL 解码后作为对端名称（`Call.PeerName`），**显示时优先于通信录名称**（通话面板、未接通知、网页控制台一致）；`call-type=consult` 表示这是服务端推来的**咨询腿**（`Call.Consult`）——接通后通话面板第一排的咨询/转移/会议入口**不显示**。呼出时在 INVITE 里带上 `Call-Info: <sip:被叫@域>;display-name=<被叫名称，百分号编码>;call-type=call`（名称取通信录，没有就只带 `call-type`）；`answer-after` 与 `display-name`/`call-type` 共用同一套参数解析 | P1 | 已完成 |
| REQ-ACC-030 | **咨询转接完成（`MSP_EVENT_CONSULT_TRANSFER`，协议 §16.3）**：事件同时发给转移方与被咨询方——**被咨询方**的话机**接管原通话**：话务状态复位成双方通话（`TalkState=twoParty`）、**对端号码与名称换成原通话的另一方**（`callerNo`/`calledNo` 里不是本机的那一个，名称取对应的 `xxxName`，按号码规范化后比较），并清掉「咨询腿」标记（`Call.Consult=false`），使通话面板第一排的咨询/转移/会议入口**恢复显示**；**转移方**（body 的 `transferor` 与本机分机号一致）收到即**挂断本通话结束话务**。变更随 `cti.state` 事件下发，界面同步刷新对端展示 | P1 | 已完成 |
| REQ-ACC-031 | **咨询期间非发起方隐藏话务入口**：`MSP_EVENT_CONSULT_STARTED` 现在也发给**原通话双方 + 被咨询方**（协议 §16.3）——非咨询发起方（body 的 `consulter` 与本机分机号不一致）**不切换面板**，保持双方通话、只隐藏咨询/转移/会议入口（`CTIState.ConsultInProgress`），避免咨询期间误操作；收到 `MSP_EVENT_CONSULT_FINISHED` 后随状态复位自动恢复入口。**协议修订：`CONSULT_RINGING`/`CONSULT_CONNECTED` 现在也发给被咨询方与原通话的另一方**——这三类事件**只有咨询发起方（本机 = `consulter`）才切换咨询面板**，其余两方一律保持双方通话、置 `ConsultInProgress`；body 缺 `consulter` 时沿用已有状态判断，避免把发起方误判成非咨询方 | P1 | 已完成 |
| REQ-ACC-032 | **三方通话字段与结束逻辑对齐协议 §16.4**：`MSP_EVENT_THREE_WAY_STARTED` 改按 `firstParty`/`secondParty`（三方建立时原通话的双方，`firstParty` 为发起方一侧）与 `thirdParty`（新加入方）解析（`owner` 不变），面板照旧只列除自己以外的两方；`MSP_EVENT_THREE_WAY_FINISHED` 携带 `callerNo`/`calledNo`（及可选的 `agent` 接听坐席）——话机据此收敛为两方通话，**对端（保留的一方）按用户口径判定**：`agent` 存在且 = 本机 → 对端取 `callerNo`；否则 `callerNo` = 本机 → 取 `calledNo`；否则 `calledNo` = 本机 → 取 `callerNo`（矛盾组合回退为"剩余两方里不是本机的一方"）；对端换了时沿用三方面板里该方显示名，否则号码与名称保持不变 | P1 | 已完成 |
| REQ-ACC-033 | **心跳扩展 `status` 字段**：`MSP_HEARTBEAT` 的 body 增加 `status`（**协议约定的字符串**）：`free`（空闲）/ `dialing`（呼出：呼叫中或回铃振铃）/ `ringing`（呼入振铃）/ `talking`（通话中）/ `holding`（保持中，与通话面板的保持按钮状态同步）。**话务状态一变化就立即补发一条心跳**（否则最多要等一个心跳周期才同步给 CTI） | P1 | 已完成 |
| REQ-ACC-034 | **坐席置忙/置闲 + 坐席模式图标 + 图标颜色**（协议 §9.3 / §10 / §16.1）：① `MSP_ACTION` 新增 `setIdle` / `setBusy`（无参数），结果走 `MSP_RESULT`，CTI 之后另推一条 `MSP_EVENT_AGENT_ONLINE` 同步最新 `isBusy`。② `MSP_HEARTBEAT` 与 `MSP_EVENT_AGENT_ONLINE` 新增 `agentMode`（`none`/`normal`/`dial_out`/`monitor`）、`isBusy`（布尔）、`acw`（话后整理态）、`isLeave`（离席）——心跳如实上报本地状态（`acw`/`isLeave` 回显 CTI 最近一次 ONLINE 给出的值）；ONLINE 携带这些字段，`agentMode=none` 表示话机不该处于坐席模式（按退出坐席处理）。③ 主窗体「已注册」后的坐席图示改为 `icons/座席.png`：**绿色 = 空闲、黄色 = 置忙/离席、蓝色 = 整理中（isBusy=true 且 acw=true）**，悬停显示「座席空闲/置忙/整理中/离席 - 显示名（点击置忙/置闲/复席）」，非坐席模式隐藏；**点击切换**（空闲发 `setBusy`、离席发 `resume`、置忙/整理中发 `setIdle`，共用 CTI 指令的在途互斥与错误提示）。④ `agentMode=monitor`（班长模式）时坐席按钮旁再显示**监听按钮**（交互待定，仅展示 + 悬停说明）。⑤ 自动接听按钮改为**图形按钮**（`icons/自动接听开启.png`，开启绿色/关闭灰色），文案走悬停提示。⑥ 应用与托盘图标颜色（REQ-UI-011 修订）：未注册与**注册中**红色、已注册且坐席空闲绿色、**已注册且坐席置忙/离席黄色、已注册且整理中蓝色** | P1 | 已完成 |
| REQ-ACC-035 | **在线座席页 + 列表行话务按钮随状态变化**（协议 §9.5 / §11）：① 坐席模式下主窗体「已注册」后、坐席状态按钮的**右侧**显示「座位表」图标（`icons/座位表.png`），点击进入在线座席页；非坐席模式隐藏。② 页面调用 CTI 动作 `listAgents`（结果走 `MSP_RESULT.data`，按座席号排序），顶部搜索框按**座席号 / 显示名 / 技能组**过滤，右侧刷新按钮重新拉取。③ 列表与通信录同款两行（上=座席号、下=显示名），左侧座席图标颜色表示状态：**绿=空闲；黄=呼叫中/振铃中/通话中；红=置忙或异常**（busy/leave/not_ready/miss_phone/offline/free_offhook）。④ 右侧操作按钮**按座席自身状态**显示：**非通话状态**——座席**空闲**=呼叫/视频呼叫、座席**通话中**=监听（仅班长模式）、座席**振铃中**=代接（普通/班长模式都有；新增 `icons/代接.png` 图标，点击下发 CTI 动作 `takeover`，参数 `target`）、其它状态（呼叫中/置忙/离席/示忙/话机未连接/离线）不显示；**咨询复用**只有**空闲**座席可操作，显示咨询/三方；**转移复用**只有空闲座席，显示直接转移/咨询转移；**会议复用**只有空闲座席，显示**加入会议**（悬停提示「加入会议」，动作为 `addConferenceMembers`）；本机通话中（且未进入拨号复用）全部隐藏；**通信录/通话记录行**不看座席状态（空闲=呼叫/视频、复用模式照常）。点击与"主窗体输入号码后点动作按钮"一致（`runCTI` + 记入最近呼叫）。**直接呼叫/视频呼叫时把该座席的 `displayName` 带进呼叫**：呼叫面板/通话条等展示名称时**优先用它，其次才回退通信录名称**（桌面走 `core.DialNamed/DialVideoNamed`，网页走 `call.dial` 的可选 `name` 参数，SDK 为 `dial(target, {name})` / `dialVideo(target, name)`）。⑤ **在线座席、通信录、通话记录在通话中都允许打开**（只浏览或按上述规则给出话务动作） | P1 | 已完成 |
| REQ-ACC-036 | **监听话务主被叫显示（协议 §16.4）**：`MSP_EVENT_MONITOR_STARTED` 新增 `callerNo`/`callerName`/`calledNo`/`calledName`（**被监听话务**的主被叫，不是班长与被监听坐席）。监听面板第二行据此显示主被叫：**callerNo 是 target 时显示 `callerNo → calledNo`，否则显示 `callerNo → target`**；名称优先用协议给的 `xxxName`、回退通信录；中间的箭头用**矢量图标**（不再用字符 `>>>`）。**号码与名称分成独立文本**：空间不足时**号码始终完整显示**、名称按剩余空间截断（省略号），被截断的名称**悬停显示全文**；`MONITOR_WHISPER`/`MONITOR_INTERCEPT` 不重复携带主被叫，话机沿用 STARTED 的值。另：**通话中自动接听按钮保持可点**；「三方通话」图标两处略放大（通话面板 20→22px、列表行 14→16px） | P1 | 已完成 |
| REQ-ACC-037 | **会议成员退出（`MSP_EVENT_CONFERENCE_MEMBER_REMOVED`，协议 §16.6 新增）**：被移出/退出的成员**不再收到 `MEMBERS_CHANGED`**（变化后的列表里已经没有他），改为收到这条事件（`{confId, owner, member}`——新协议已去掉 name 相关字段）。话机收到即**关闭通话面板**（等同于收到 BYE：直接挂断本端，`call.terminated` 后面板收起）；事件 `member`（旧版本字段名 `telNo`，兼容）不是本机分机号时忽略（防御性，避免误挂别人的通话）。回归：`TestConferenceMemberRemovedHangsUp` | P1 | 已完成 |
| REQ-ACC-038 | **多 SIP 服务器注册（备用服务器，各服务器对等无主从）**：配置的 SIP 账户新增「备用服务器」列表（`account.slaves`，每项 `server/port/domain`，账号/密码/认证 ID/显示名/传输等共享主账户，域名缺省 = 服务器地址），注册时同时向主账户与全部备用服务器注册，**任一注册成功即视为已注册**（全局状态，各服务器成/败经 `noteRegResult` 聚合）。**话务全局唯一**：单通话限制对所有服务器生效——已有一通进行中时，任一服务器过来的 INVITE 都回 486。**各服务器对等、无主从**：out-of-dialog 出站（新呼叫、`MSP_HEARTBEAT`、`MSP_ACTION`）从**已注册**服务器里**轮询**选择一个发送（`roundRobinRegistrar`，没有任何服务器注册成功时直接失败、不向未注册服务器出站；**可选「优先使用主节点」**（`account.preferPrimary`，默认 false）：勾选后主节点已注册时主动出站一律走主节点、仅主节点未注册才在已注册的备用节点里轮询），心跳/CTI 指令两个域都能收到；呼入与 in-dialog 请求仍按实际来源/通话绑定。**UDP 出站复用本地监听 socket**（NAT + rport 正解）：经 sipgo `connAddr` 反射写入，出站 REGISTER/INVITE/NOTIFY 源端口 = 监听端口，服务端 `received`/`rport` 重写后的 Contact 才指向监听端口；TCP/TLS 走连接复用（`;ob`），出站清空 `connAddr`。**监听端口 NAT 映射保活 UDP 一律开启**（每 20 秒从监听 socket 发 CRLF，不再要求声明 IP/STUN，与 `MSP_HEARTBEAT` 解耦——心跳可能被服务端关掉）。TCP/TLS 信令保活、网络变化丢弃旧连接、UDP 监听端口 NAT 映射保活均扩展到全部注册目标。`sip://` 拉起支持 `slave`（可重复）参数指定备用服务器，另支持 `preferprimary=1`；桌面配置页新增「备用服务器（多注册）」多行输入（`服务器[:端口][;域名]`）与「优先使用主节点」勾选；网页经 `system.setAccount`（`slaves`/`preferPrimary` 字段）整份替换；注册状态悬浮（桌面「已注册」/网页注册徽章）显示各服务器绿√/红× | P1 | 已完成 |
| REQ-ACC-023 | **声明 IP（Via/Contact/SDP）**：配置页新增「声明 IP（Via/Contact/SDP）」——**可输入的下拉**（`widget.SelectEntry`，与主窗体拨号框同款）：**留空 = 自动**（默认，历史行为：STUN 公网地址 → 本机出口 IP → hostname），下拉候选是本机可用网卡 IPv4，也可直接手填任意 IP（手填内容必须是 IP 字面量，域名/SDP 非法的写法在保存时当场拦下）。候选由 `sip.LocalIPv4s()` 生成：**过滤掉回环、链路本地与虚拟网卡**（Hyper-V/WSL/VMware/VirtualBox/Docker/VPN/TAP，按 MAC 厂商前缀 + 网卡名双重判定），并**按可达性排序：公网地址在前，其次运营商级 NAT（100.64/10），RFC1918 内网地址排在最后**。非「自动」时该地址**优先于 STUN**，并同时写进三处：Contact 的主机、SDP 的 `c=`/`o=`（`SetSDPIP`）、**Via 的 sent-by**（sipgo `Client.host`，通过反射写入，保存账户即生效、无需重启；只改"声明"，连接仍绑本机真实网卡）。用于 NAT 后服务器/对端需要看到固定公网地址的场景 | P1 | 已完成 |
| REQ-ACC-021 | ~~**心跳间隔自学习 + 超时恢复**~~ **已取消（2026-10-23，随 REQ-ACC-020 一并移除）**：服务端 OPTIONS 探测的间隔自学习、2.5 周期漏检判定与立即重新注册不再存在。注册恢复仍由注册看护（REQ-CALL-009：休眠唤醒/网络切换）负责 | — | 已取消 |
| REQ-UI-015 | 界面注册状态与托盘图标颜色必须与实际注册状态一致（启动时从核心状态快照初始化，而非仅依赖事件） | P0 | 已完成 |
| REQ-UI-016 | 设置项修改后自动保存（本地 SIP 监听端口、音频设备选择），无需手动点保存 | P0 | 已完成 |
| REQ-UI-017 | 本地 SIP 监听端口修改后弹窗提示重启，确认后自动退出并重启程序（释放单实例锁后再拉起新进程） | P0 | 已完成 |

### 4.2 呼叫控制（CALL）

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-CALL-001 | 呼出：输入号码或 SIP URI 发起呼叫 | P0 | 已完成|
| REQ-CALL-002 | 呼入：接收 INVITE，振铃并弹出来电窗口 | P0 | 已完成|
| REQ-CALL-003 | 来电显示：展示主叫号码与显示名 | P0 | 已完成|
| REQ-CALL-004 | 接听、拒接（486/603）、挂断（BYE / CANCEL） | P0 | 已完成|
| REQ-CALL-005 | 通话中静音：停止发送本地音频，保持接收 | P0 | 已完成|
| REQ-CALL-006 | DTMF 发送：RFC 2833（RTP telephone-event） | P1 | 已完成 |
| REQ-CALL-007 | 通话记录：呼入 / 呼出 / 未接，记录对方号码与显示名、**座席显示名（`display_name`，在线座席列表直接呼出时保存，展示优先于通信录名称）**、开始/接通/结束时刻、是否视频、结束原因；存**本地 SQLite**（配置目录 `call-log.db`，纯 Go 驱动 `modernc.org/sqlite`，不引入 CGO 约束），**永久保留**不自动清理。展示口径：**已接通**显示通话时长（接通→结束）；**未接通**来电显示振铃时长（开始→结束）、呼出显示拨号时长，未接来电醒目标红（未接口径复用核心的 `missedOnEnd`：本端拒接与振铃中本端挂断不算未接）。同一通话按 callID **幂等**（SIP 层对未接通的呼出会上报两次结束：OnFailed 后 defer 还会再报一次 OnTerminated——只认第一次、保留更具体的原因）；进程异常退出/自更新重启留下的"进行中"记录在下次启动清扫为「已中断」。**不记录**：同步拨号失败（INVITE 未发出）、忙时被 486 直接拒掉的来电（不经核心层），以及**主叫号码就是本机分机号的来电**（CTI 平台在监听/会议等场景会以本机号码回呼话机，号码按 `NormalizeNumber` 比较；通话本身照常处理，只是不写记录）。界面见 REQ-UI-031；**SIP 信令里的占位显示名会被过滤**（`core.CleanDisplayName`：`Outbound Call`/`OutboundCall`/`Inbound Call`/`Unknown`/`Anonymous` 等，大小写与多余空格不敏感）：新记录写入时过滤、老记录读取时同样过滤，避免网关的固定 display-name 抢在号码前面显示（真机现象：`91381003` 显示成「91381003 Outbound Call」） | P1 | 已完成 |
| REQ-CALL-008 | 呼叫失败处理：忙线、无应答、号码不存在等场景给出明确提示 | P0 | 已完成|
| REQ-CALL-009 | 系统休眠 / 网络切换后自动恢复注册：注册看护每 5 秒巡检**墙钟跳变**（休眠唤醒）与**到服务器的出向源地址变化/网络恢复**，命中即刻重新注册（STUN 启用时先重探公网地址）；TCP 传输同时丢弃复用的旧信令连接（实机休眠与切网已验证） | P1 | 已完成 |
| REQ-CALL-014 | 自动接听开关：开启后来电自动接听（界面按钮切换）；网页可经 WS `system.setAutoAnswer` 设置，**两端共用一份状态**（谁改都广播 `system.autoAnswer`，另一端按钮同步） | P0 | 已完成 |
| REQ-CALL-015 | 支持 INVITE 的 Call-Info 头 answer-after=x：x=0 立即自动接听，x>0 延迟 x 秒后自动接听 | P0 | 已完成 |
| REQ-CALL-016 | 保持发送 re-INVITE：本端保持时 SDP 方向 a=sendonly，取消保持恢复 a=sendrecv；通话中处理对端 re-INVITE（对端保持时 offer 为 a=recvonly），按镜像方向应答；保持状态每通通话结束后复原 | P0 | 已完成 |
| REQ-CALL-017 | 单通话限制：呼叫/振铃/通话中不允许发起新的呼叫；此时来电直接拒绝（486 USER_BUSY） | P0 | 已完成 |
| REQ-CALL-018 | **收到对端的 DTMF 时本机发声**：RFC 4733 telephone-event 是事件包不是音频，收到后按标准合成按键音播放（否则用户完全听不到对端按键）；按**对端 SDP 声明**的 telephone-event 负载类型号识别（发送方向恒用本端声明的 101），同一事件的冗余重传只播一次 | P1 | 已完成 |
| REQ-UI-018 | 注册状态用大圆点表示（绿=注册成功且坐席空闲/黄=注册成功且坐席置忙/红=注册中或注册失败/灰=未配置——与托盘图标同口径），**圆点后紧跟状态文字**（已注册 / 注册中 / 注册失败 / 未注册）——文字颜色与圆点一致、加粗、字号同「自动接听」按钮，间距 2px；**本机号码不在顶栏显示**（见窗口标题与配置页）。启动时的初始状态同样按核心快照设置 | P0 | 已完成 |
| REQ-UI-019 | 主窗口尺寸固定（切配置页不撑大），配置页字体不放大；配置表单采用 label 在上、控件在下的堆叠布局防止撑宽 | P0 | 已完成 |
| REQ-UI-020 | 通话面板三行布局：标题统一「通话面板 - 本机号码」；呼叫=行1号码/行2"呼叫中"+挂断/行3拨号时长；振铃=行1号码+接听/行2"来电"+挂断/行3振铃时长；通话=行1号码+保持/行2"通话中"+挂断/行3通话时长；面板置顶显示于右下角，显示时隐藏主窗口 | P0 | 已完成 |
| REQ-UI-021 | 挂断/拒接/取消信令必须完整送达对端：呼出振铃挂断发 CANCEL、呼入振铃挂断发 603、接通后挂断发 BYE（呼入接听未确认阶段挂断同样发 BYE）；对端 CANCEL/BYE 到达后本地通话窗口必须结束 | P0 | 已完成 |
| REQ-UI-022 | 开机自动启动：配置项默认启用，Windows（HKCU Run 注册表）与 Linux（XDG autostart）环境系统启动时自动运行；启动时默认隐藏主窗体仅显示托盘；通话结束后仅当主窗体是被通话自动隐藏时恢复显示 | P0 | 已完成 |
| REQ-UI-039 | 呼出回铃音：接收 SIP 服务器下发的 183 早期媒体并播放（不本地生成回铃音） | P0 | 已完成 |
| REQ-WS-011 | 本地 WS 监听端口可配置（默认 8765），被占用时自动 +1 选择空闲端口并保存 | P0 | 已完成 |
| REQ-WS-012 | 网页接入无需 token 鉴权（仅回环监听保证安全）；SDK 支持 options.sipUri——首次 WS 连接失败时自动通过系统协议拉起软电话，仅一次（**1.0.17 修订**：`schemaUri` 改名为 `sipUri` 并扩展"连上后按 URI 注册信息登录"，见 REQ-SDK-007） | P0 | 已完成 |

### 4.3 媒体与音频（MEDIA）

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-MEDIA-001 | 编解码支持 PCMA（G.711 A-law）与 PCMU（G.711 μ-law） | P0 | 已完成|
| REQ-MEDIA-002 | 音频设备枚举：麦克风与扬声器可分别选择（枚举真实系统设备），支持设备热插拔刷新 | P0 | 已完成 |
| REQ-MEDIA-003 | 全双工音频采集与播放 | P0 | 已完成|
| REQ-MEDIA-004 | SDP 协商：按能力集与服务端协商编解码与 RTP 端口；**RTP 端口按 RFC 3550 取偶数、RTCP = RTP + 1**（随机端口命中奇数时重选），SDP 用 `a=rtcp` 宣告 RTCP 端口 | P0 | 已完成|
| REQ-MEDIA-005 | 抖动缓冲（jitter buffer）与丢包隐藏（PLC） | P0 | 已完成|
| REQ-MEDIA-006 | 音量控制：麦克风增益与扬声器音量可调，支持通话中调整——**不新增桌面控件**：通话面板已有的扬声器/麦克风按钮支持**鼠标滚轮**调节（悬停其上向上调大、向下调小，每格 5%），按钮底色按百分比**圆周填充**（从正上方起**顺时针**扫过，12→3→6→9；按钮外形不变，调小时颜色从末端逆时针退回正上方，0% 整圈消失）：**100% 就是满蓝**，麦克风 100%→200% 的增益段在蓝色之上再叠一层**橙色**（200% 整块橙，一眼看出"已经在放大"）；**0% 即禁用**（浅灰底 + 红色关图标，等同开关的「关」：麦克风停发、扬声器停播），100% 时与原来的蓝底白图标观感一致；滚动调节时在**指针处弹出百分比提示**（约 1 秒后收起）。量程：扬声器 0–100%、麦克风 0–200%；点击按钮仍在 0% 与上次非零值之间切换；状态**会话内记忆**（不持久化，重启回默认 100%），并与网页共用一份（`call.setMicGain` / `call.setSpeakerVolume`，测试页有两个滑块） | P1 | 已完成 |
| REQ-MEDIA-007 | **音频预处理：回声消除（AEC）/ 降噪（NS）/ 自动增益（AGC）**（webrtc-audio-processing 1.3）：静态库由 `scripts/build-audio-libs.sh` 的 APM 目标生成（abseil + webrtc-audio-processing，随仓库携带三个补丁），构建脚本探测到 `third_party/audio/<target>/lib/libwebrtc-audio-processing-1.a` 就自动加 `apm` 标签；缺库时该构建降级为**无预处理**（配置页三个开关置灰），与 Opus 各自独立降级。处理点在**全双工音频回调**里：**参考信号 = 本拍即将播放的样本**（AEC 用它消掉扬声器回声）、输入 = 本拍采集样本，AEC → NS → AGC 之后才进 `FeedMic`；APM 只吃**定长 10ms 帧**，回调的任意帧长由一层分帧缓冲累积/切帧（采集路径因此多出不到 10ms 的延迟）。三项开关写入 `audio.aec`/`audio.ns`/`audio.agc`，**默认 AEC 与 NS 开、AGC 关**（AGC 会与 REQ-MEDIA-006 的手动麦克风增益较劲）；设置页「音频预处理」小节三个勾选框，改动立即保存、**从下一通电话生效**（音频流在每通电话开始时重建）。8 kHz（G.711/Opus）与 16 kHz（G.722）都支持，跟随编解码器。⚠️ 实测 `mobile_mode` 与 NS/AGC 同时开启会让 APM 的 `ProcessStream` 返回 -11，故用默认的桌面档 AEC3。回归测试：`go test -tags apm ./internal/audio/` 里的 `TestAPMSuppressesEcho`（合成“延迟衰减回声”，断言收敛后抑制量 ≥6 dB，实测 ≈27 dB） | P1 | 已完成 |
| REQ-MEDIA-008 | 编解码扩展：Opus（SDP 优先级排在 PCMA/PCMU 之后，本端 offer 固定 PT 96、rtpmap `opus/48000/2`；answer 按 RFC 3264 复用对端 PT；编解码器内部按 8kHz 窄带工作，对端宽带包也能解码） | P2 | 已完成 |
| REQ-MEDIA-009 | 媒体加密：**SRTP（SDES，RFC 4568）**——密钥随 SDP 的 `a=crypto:… inline:<base64(主密钥‖盐)>` 交换，**加密 RTP 与 RTCP**（音频、视频、DTMF 事件包全覆盖；SIP 信令不归它管，那是传输层 TLS 的职责）。四档策略 `account.srtp`：**关闭**（完全不协商，对端要求也按明文应答）/ **支持**（默认：本端 offer **不声明** SRTP，对端 offer 带 crypto 则回带 crypto 的 answer）/ **建议**（offer 声明，对端不接受则明文继续）/ **必要**（对端 offer/answer 没有可接受的 crypto 就拒绝：呼入回 488、呼出挂断；重协商里去掉 crypto 也回 488）。套件六种，offer 按此顺序：`AES_CM_128_HMAC_SHA1_80`（事实标准，排第一）> `AES_256_CM_HMAC_SHA1_80` > `AES_CM_128_HMAC_SHA1_32` > `AES_256_CM_HMAC_SHA1_32` > `AEAD_AES_128_GCM` > `AEAD_AES_256_GCM`；answer **复用对端选中那条的 tag 与套件、只换自己的密钥**（RFC 4568 §6.1）；不认识的套件/带 lifetime/MKI/会话参数的行一律跳过（不做半吊子的"只认证不加密"）。密钥方向按 RFC 4568：**SDP 里的密钥是写这条 SDP 的一方用来加密"它自己发出"的媒体**（单向密钥、双向套件）；主密钥与盐用 crypto/rand 生成，**每个 m= 行独立**、**每通电话新生成**、通话内重协商复用（换密钥只在 tag 变化时发生）；`a=crypto` 在重协商的 SDP 里必须重复出现（不出现 = 取消加密，非"必要"策略下降级为明文并打 Warn）。接收侧开重放保护（窗口 64，pion 默认是关的）；换流（SSRC 变化/序号大跳变）时重置接收侧序号状态；日志脱敏会抹掉 `a=crypto` 的密钥。**不做**：DTLS-SRTP（RFC 5763/5764，对端主要是 WebRTC 网关，SDES 已覆盖 SIP 生态）、ZRTP、客户端证书 | P2 | 已完成 |
| REQ-MEDIA-010 | 通话录音 | P2 | 待开发 |
| REQ-MEDIA-011 | 编解码扩展：G.722（64 kbit/s 模式 1，静态 PT 9、`a=rtpmap:9 G722/8000`）：**纯 Go 实现**（无 CGO/第三方库，任何构建都带），正确性用 FFmpeg 参考实现生成的 golden 向量钉死（编码逐字节、解码逐样本一致）；**按需 16 kHz**——只有协商到 G.722 的通话整条 PCM 管线（音频设备、播放缓冲、诊断 WAV）切到 16 kHz 真宽频，G.711/Opus 通话维持 8 kHz 一字不变；**SDP 优先级排在 Opus 之前**（PCMA > PCMU > G.722 > Opus：对端有 G.711 时仍走 G.711，同时给出 G.722 与 Opus 时选 G.722），answer 复用对端 PT；时间戳步长 160（RTP 时钟 8000）与 PCM 帧长 320（20ms @16kHz）各归各；丢包仍补静音（不做 PLC，与 G.711 一致） | P1 | 已完成 |

### 4.4 界面交互（UI）

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-UI-001 | 最小化运行在系统托盘，无主窗口时程序照常运行 | P0 | 已完成|
| REQ-UI-002 | 单击托盘图标唤出主界面，用于拨号与配置（Fyne 托盘只有单击回调，没有原生双击——原"双击"的实现已按单击交付） | P0 | 已完成|
| REQ-UI-003 | 来电自动弹出振铃窗口，窗口可置顶（always-on-top） | P0 | 已完成|
| REQ-UI-004 | 通话时显示通话面板，窗口可置顶 | P0 | 已完成|
| REQ-UI-005 | 主界面为拨号盘：上方号码输入框（可手动输入），下方 3×4 拨号按键，绿色呼叫按钮 | P0 | 已完成 |
| REQ-UI-006 | 设置界面：SIP 账户、音频设备（麦克风/扬声器）、网络、日志等配置项 | P0 | 已完成 |
| REQ-UI-007 | 界面语言为中文 | P0 | 已完成|
| REQ-UI-008 | 呼叫状态聚焦主窗口：拨号中输入栏显示「呼叫 xxx 中... 计时」且按键禁用；通话中输入栏显示「与 xxx 通话中 计时」且按键发送 DTMF；呼叫按钮变红色挂断；主窗口置顶，结束后恢复并取消置顶 | P0 | 已完成 |
| REQ-UI-009 | 托盘菜单：显示主界面 / 退出 | P0 | 已完成|
| REQ-UI-010 | 未接来电展示桌面通知：呼入**振铃过但没接**（对端取消/挂断、协商失败）即弹系统通知，标题「未接来电」，正文「显示名（号码） - 振铃 N 秒」（Windows 为系统 toast：首次发通知前注册 HKCU 下的 AUMID，未打包的便携 exe 不注册会静默失败；Linux 走 D-Bus 通知）；**本端拒接与振铃中本端挂断不弹**（用户当场处理了），忙时被 486 拒掉的来电也不弹（该路径不经界面）；`call.terminated`/`call.failed` 事件带 `missed` 字段供网页同步（实机验证：对端振铃后挂断弹通知，已通过） | P1 | 已完成 |
| REQ-UI-011 | 托盘图标为话机形状：未注册时红色，注册到 SIP 服务器后绿色 | P0 | 已完成 |
| REQ-UI-012 | 主界面右上角设置图标，点击切换到配置界面（仅非通话状态可用），配置界面可返回拨号盘 | P0 | 已完成 |
| REQ-UI-013 | Windows 下运行时不显示控制台窗口（GUI 子系统构建），静默最小化运行于系统托盘 | P0 | 已完成 |
| REQ-UI-023 | 通话面板时长行右侧增加扬声器/麦克风开关按钮（呼叫/振铃/通话三态都显示）：默认都打开，点击切换开/关；打开=蓝底白图标，关闭=浅灰底红图标（轮廓可见）；接听/挂断/保持/取消保持及呼叫按钮图标统一白色前景；扬声器关=纯本地停止播放（继续接收），呼叫状态（183 回铃音）同样生效，麦克风关=纯本地停止发送（不发 SIP 信令，区别于保持）；开关状态会话内记忆（再次弹出通话面板沿用上次状态），不持久化，应用重启后恢复默认都打开；**开关即音量**（REQ-MEDIA-006）：按钮上滚轮可调（扬声器 0–100%、麦克风 0–200%，每格 5%），底色按百分比**圆周填充**（从正上方顺时针扫过，0% 整圈消失），0% 就是「关」 | P0 | 已完成 |
| REQ-UI-024 | 主窗体输入交互：输入框内回车或主窗体任意位置按回车直接呼出（无需聚焦输入框）；呼出后号码视为完成输入，下次点号码盘清空重新输入；主窗体任意位置可直接输入数字/星号/井号，按退格删除输入框末尾字符；呼叫按钮图标黑色与文字一致（挂断态白图标）；自动接听按钮未选中时浅灰底（与通话面板开关关闭态一致） | P0 | 已完成 **1.0.15 修订**：拨号输入框**边打边查通信录**（桌面版**去掉输入框右侧的下拉箭头**：改用普通输入框 + 内容图层下拉，**获得焦点且内容为空时列出最近呼叫**、**失去焦点收起**；**下拉只在输入框有焦点时出现**（点击拨号按键/主窗体敲数字也会改内容，但那两条路径输入框没有焦点，不弹））——输入时在下方弹出建议（通信录匹配走 contactsearch，与通信录页同一套；另有"最近呼叫"里包含该串的），点选把号码填进输入框。桌面与网页一致 |
| REQ-UI-025 | 通话面板无窗口装饰：去除标题栏与关闭按钮，只显示窗体内容；位置由程序自动放置屏幕右下角 | P0 | 已完成 |
| REQ-UI-027 | 设置页日志目录：选择目录使用**系统文件夹选择对话框**（Windows 原生 IFileOpenDialog；Linux 依次尝试 zenity/kdialog/yad；都没有时回退 Fyne 内置对话框），独立窗口、不受 320px 主窗体尺寸限制，取消与不可用区分处理；并在「保存日志配置」下增加「打开日志目录」按钮（Windows explorer / Linux xdg-open，目录不存在时自动创建） | P1 | 已完成 |
| REQ-UI-028 | 呼叫提示音：呼出时**没有早期媒体**（对端未下发回铃音）才播放本地回铃音 `ringback.wav`（循环，接通/失败即停；对端一旦回 183+SDP 立刻停掉本地音，避免两种回铃音叠加）；对端回 **486 Busy Here / 600 Busy Everywhere** 时播放遇忙音 `busy.wav`，其余失败播放挂断音；**挂断提示音、本地回铃音、遇忙音都走当前选择的扬声器**，只有来电振铃走振铃专用扬声器。**1.0.26 修订**：提示音编排统一在 core（完整版与仅托盘无 UI 版共用同一份实现），修复 no-ui 版整组提示音不响；同一通话的结束提示音只响一次 | P1 | 已完成 |
| REQ-UI-029 | 拨号按键音与键盘数字：**点按拨号盘按键**、或在**未聚焦输入框时**于主窗体任意位置敲数字都回显按键音（**在号码输入框里输入数字不响、也不发 DTMF**）；**通话中**同时向对端发 DTMF（RFC 4733，REQ-CALL-006），空闲时只响铃不发信令；通话面板上敲数字同样发 DTMF。按键音按 ITU-T 双音多频频率合成（8kHz 单声道 120ms，首尾淡入淡出），走独立提示音播放设备（不干扰通话媒体流），连续按键复用设备、空闲后自动关闭。**1.0.26 修订**：通话中的按键音由 core 统一触发——网页 `call.dtmf` 与桌面号码盘/键盘同一条路径，本机各响一次（不双响） | P1 | 已完成 |
| REQ-UI-030 | 通话中可从托盘唤出主窗体，但**只放开号码按键与键盘数字输入**（都发 DTMF）：输入框（含最近号码下拉）、设置、自动接听、呼叫/视频呼叫按钮一律禁用并强制回到拨号盘页；号码按键仅在通话接通后可用（呼出/振铃中禁用）；**通话结束时的主窗体显示**：通话前打开的 → 一律保持打开（不管通话中开关过没有），通话前没打开的 → 保留通话中的最后状态（自己打开又没关就保持，关掉了就不显示） | P1 | 已完成 |
| REQ-UI-026 | 配置页底部常驻版本信息行：显示版本号、编译目标平台/架构（如 windows/amd64）与构建时间（构建脚本注入；未注入时取可执行文件修改时间） | P0 | 已完成 |
| REQ-UI-031 | 通话记录页（REQ-CALL-007）：主窗体顶栏新增「通话记录」按钮，位于**「配置」按钮左侧**，通话中与「配置」一并禁用（沿用 REQ-UI-030）；**与配置页一样切在主窗体内，不新开窗口**。页面紧凑、字号小、竖屏手机式，**一条记录两行**：行首是**方向图标**（实心话机 + 粗箭头压在它的右上角，↗ 呼出 / ↙ 呼入），**绿色=已接通、红色=未接通**；**视频通话不在方向图标上体现**，而是在第一行号码右边紧跟一个小摄像头标记，颜色与行内文字一致（主题前景色）；第一行是号码/显示名，右侧**开始时间**（右边缘顶到按钮左边缘）；第二行是「状态 · 振铃/拨号时长（· 通话时长）」——状态来电为**未接听 / 拒接 / 已接通**、呼出为**未接通 / 取消 / 已接通**（未接口径复用核心 `missedOnEnd`，本端拒接与振铃中本端挂断不算未接）。**列表文字统一用主题前景色**（深色主题白、浅色主题黑），行距 2px，行间一条细分割线（深色主题深灰、浅色主题浅灰）。行右侧是**纵向居中、蓝底白图标**的「呼叫」「视频呼叫」按钮（不支持视频的构建隐藏视频入口；已有通话进行中时提示且不误挂断）。页面顶部一行：返回图标 + 标题「通话记录」 + **居右的「清空通话记录」按钮**（Fyne 标准按钮 + `DangerImportance`（主题错误红）+ 左侧垃圾桶图标，**文字与图标颜色都取主题**（错误色上的对比色，深色主题下接近黑色），不做任何自定义样式，二次确认）；**配置页顶栏同款**（返回图标 + 标题「配置」，不再用「← 返回」）；其下是按号码子串筛选的输入框（输入防抖 300ms，`%`/`_` 当普通字符）。**列表没有删除按钮，删除走右键菜单**：右键某行弹出「删除这条记录 / 删除选中的 N 条记录」（后者当该行在选中集合里时），**右键不改变选中状态**。列表**滚动加载**：滚到距底部约 4 行时自动加载下一批（每批 50 条），**不做页码/上一页下一页，也不显示记录总数**。**多选不设复选框、全选、多选框**：单击某行只选它（再点一次取消），**Shift + 单击**加入/移出该行，**按住拖动**选中连续区间（选中行以主题选中色高亮），供右键菜单批量删除使用。通话结束时若正停在记录页自动刷新 | P1 | 已完成 |

| REQ-UI-032 | **通信录页**（REQ-CONTACT-001）：主窗体顶栏新增「通信录」按钮，位于**「通话记录」按钮右侧**（通话中随其它按钮一并禁用，沿用 REQ-UI-030）；与通话记录页一样**切在主窗体内、不新开窗口**。页面分**两个 tab**：**常用联系人**（只列常用）与**所有联系人**（全部，含搜索框）；tab 用自绘紧凑分段控件（不用 Fyne 的 AppTabs——本主题下其 tab 按钮高约 43px，620px 主窗体里太占地方）。**一条联系人两行**：第一行是**号码 + 常用标记 ★**（金色五角星自绘图标，不常用则不显示），第二行是**名称 + 备注**（名称优先占位、备注吃剩余宽度并在过长时截断补省略号，不会挤乱布局），右侧是**纵向居中、蓝底白图标**的「呼叫」「视频呼叫」按钮（不支持视频的构建隐藏后者）。行距 2px、行间细分割线，字号与通话记录页一致。顶栏右侧四个图标按钮：**增加 / 导入 / 导出 / 清空**（清空用主题错误红 + 垃圾桶图标，二次确认）。列表**滚动分页**（滚到接近底部再渲染下一批，每批 50 行）；进入页面默认停在「常用联系人」 | P1 | 已完成 |
| REQ-UI-033 | **通信录增删改**：顶栏「增加」按钮弹对话框录入**号码、名称、备注、常用**四项，可修改与删除已有条目。**按号码去重**：新增或改号撞上已有号码时**当场在对话框里提示「该号码已在通信录中」且不关窗**（存储层再用主键兜底，并发导入也不会写重）。号码按规范化结果比较（`2999` / `sip:2999@10.168.4.40:5060` / `+86 138-0000-0000` 各写法视为同一个号）。删除与清空都要二次确认 | P1 | 已完成 |
| REQ-UI-034 | **通信录多选与右键菜单**：选择手势与通话记录页一致（单击选中/再点取消、**Shift + 单击**增减、**按住拖动**选连续区间，选中行以主题选中色高亮）。**右键菜单**：单行 = 设为常用 / 取消常用 / 修改 / 删除；多选（右键的行已在选中集合里且多于一条）= 批量设为常用 / 批量取消常用 / 删除选中的 N 条——批量项**不带条数**，且**选中项全是常用时不显示「批量设为常用」、全不是时不显示「批量取消常用」**。**右键的条目没被选中时先单选它再弹菜单**，已选中则保持原选中集合不变（与资源管理器一致）。菜单里不加分隔线，与通话记录页的右键菜单同款 | P1 | 已完成 |
| REQ-UI-038 | **通话记录右键添加联系人**：通话记录的右键菜单在单条记录上提供「**添加到通信录**」——号码已在通信录里时该项变成「**编辑联系人**」（打开修改对话框），否则打开新增对话框并**预填该号码**；保存成功后自动刷新通话记录页，该行的号码右边立刻显示新加的联系人名称（REQ-UI-037）；号码已有联系人时另有「**删除联系人**」（二次确认） | P1 | 已完成 |
| REQ-UI-035 | **通信录拼音搜索**（仅「所有联系人」tab 顶部搜索框，输入防抖 300ms）：支持**音头（首字母）、全拼、汉字以及它们的任意组合**匹配**名称**——`zs` / `zhangsan` / `zhangs` / `张三` / `张san` 都能命中「张三」，多音字（如「重庆」的 chong/zhong）任一读音都能命中；同时**模糊匹配号码与备注**（子串，号码另按纯数字比较，输入 `138` 命中 `+86 138-0000-0000`）。排序按**名称的拼音**（空名称排最前，便于刚建好还没起名的条目一眼看到），同音/同名再按号码，顺序稳定 | P1 | 已完成 |
| REQ-UI-041 | **仅托盘无 UI 版本**（构建标签 `noui`，产物 `mti-sip-phone-no-ui`）：只启动系统托盘，**不创建任何窗口**（无主界面、通话面板、视频窗口、更新提示窗），所有交互走网页控制台。托盘**左键点击**用系统默认浏览器打开控制台（`http://127.0.0.1:<WS端口>/`，点一次开一个、1 秒防抖防双击开两个标签），**右键菜单**两项：「打开控制台」「退出」（退出走正常收尾：SIP 注销、释放单实例锁）。托盘图标仍按注册状态变色（REQ-UI-011：已注册绿、其余红），悬停提示与完整版**完全一致**（形如 `MTI 软电话 - 2999`：不带版本号、不带变体名、不带状态后缀，注册状态看图标颜色）。该变体**不链接 fyne/GLFW/OpenGL**（托盘直接用 `fyne.io/systray`；图标由 `internal/appicon` 的同一份 SVG 运行期光栅化成 PNG/ICO），因此 Linux 侧交叉构建也不再需要 X11/Wayland/GL 开发包。与完整版是**替代关系**：共用同一份配置目录、单实例锁、sip:// 注册与开机自启项，同机只能运行一个；配置里的 `update.appId` 按变体自动取默认值（见 REQ-UPD-021） | P1 | 已完成 |
| REQ-UI-036 | **通信录 CSV 一键导入导出**：顶栏「导出」「导入」按钮（系统文件对话框，Windows 走原生 IFileOpenDialog/IFileSaveDialog，Linux 走 zenity/kdialog/yad，都没有时回退 Fyne 内置对话框）。导出为**标准 CSV**：表头 `号码,名称,备注,常用`，RFC 4180 转义，**UTF-8 带 BOM**（中文 Windows 上 Excel 双击打开不乱码），常用列写「是/否」。导入**按号码去重**：已存在的条目只覆盖号码/名称/备注，**常用标志只增不减**（本地已标常用就保持，本地没标而 CSV 标了则变成常用）；不存在的整条新增（常用取 CSV 值）。解析容忍 BOM、缺表头（按列序解析）、表头列序不同、列数不足/多余、空行与不规范引号，`常用` 列接受 是/否/1/0/true/false/yes/no；没有号码或整行解析失败的行计入「跳过」并在结果里提示。导入完成后提示「新增 N 条、覆盖 M 条、跳过 K 行」 | P1 | 已完成 |
| REQ-UI-040 | **通话面板拖动条与位置记忆**：面板**顶部居中一条 50% 宽、2px 高的细线**（距顶边约 4px；深色主题用深灰、浅色主题用浅灰）作为窗口的“抓手”——**鼠标移到这条线上变成“可移动”光标**（四向箭头；Fyne 标准光标没有 move 这一种，用自绘位图实现），**按住拖动即可移动窗口**（Windows 用屏幕绝对光标 + `SetWindowPos` 跟随；Linux/X11 用 `XQueryPointer` + `XMoveWindow`）。拖动结束记录位置并**持久化**（`ui.callPanel`），下次弹出（含退出重启后）固定在该位置；**没移动过时沿用原默认摆放**（工作区右下角 + 多实例按槽位整列左移），移动过后默认摆放不再覆盖。坐标存物理像素；恢复时若保存位置已不在当前屏幕范围内（拔屏/换分辨率）则回退默认摆放，**但不清配置值**（屏幕回来还能用）。抓手区域只有细线那一小条（比细线略高、便于抓取，不伸进第一行内容），**不实现 Tappable/Hoverable**，面板上的按钮点击、名称备注悬停、音量滚轮与从前完全一致；面板**没有锁**（随时可拖） | P1 | 已完成 |
| REQ-UI-037 | **通信录联动显示**：命中通信录时，**通话记录行**与**通话面板**都在**号码右边**显示通信录名称（未命中沿用原行为：SIP 显示名优先、其次号码；通话记录行仍是「显示名（号码）」），**常用联系人在名称右边再加金色 ★**；**名称上鼠标悬停**以提示框显示该联系人的备注（无备注不弹）。视频窗口标题与未接来电通知同样优先用通信录名称（通知正文仍保留号码）。悬停提示是**窗口内容里的顶层图层**（自绘圆角矩形 + 文本，不含 Hoverable/Tappable）：不能用 `widget.PopUp`/`canvas.Overlays()`——画布上一旦有 overlay，Fyne 的指针命中测试就**只查 overlay 层、不再回落内容层**，被提示控件会立刻收到 MouseOut（提示闪烁），做成非 Hoverable 则整个界面在提示期间收不到指针事件 | P1 | 已完成 |
| REQ-UI-042 | **Windows 可执行文件图标**：Windows 产物（完整版/无 UI 版/控制台版，amd64 与 386）带**绿色话机**文件图标（资源管理器/任务栏显示，与托盘/窗口同一份 SVG 真相源 `internal/appicon.PhoneGreenSVG()` 经 `tools/gen-appicon` 光栅化成多尺寸 ICO，再打成 `cmd/sip-phone/rsrc_windows_{amd64,386,arm64}.syso` 提交进仓库——Go 对 Windows 目标自动链接，**构建脚本零改动**） | P1 | 已完成 |
### 4.5 本地 WebSocket 接口（WS）

> 核心场景：网页通过本机 WebSocket 连接软电话，控制拨号/接听/挂断，并接收振铃、挂断等事件。

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-WS-001 | 本地 WebSocket 服务：监听 127.0.0.1 固定端口，供本机网页连接 | P0 | 已完成 |
| REQ-WS-002 | 控制消息：拨号（outgoing call）、接听（answer）、挂断（hangup）、拒接（reject） | P0 | 已完成 |
| REQ-WS-003 | 事件推送：振铃（incoming call）、通话建立（established）、挂断（terminated）、注册状态变化、通话失败 | P0 | 已完成 |
| REQ-WS-004 | 请求-响应关联：客户端请求可通过 id 关联到对应的成功/失败响应 | P0 | 已完成 |
| REQ-WS-005 | 安全：**默认**只允许本机回环连接（服务只绑定 127.0.0.1，并拒绝非回环来源）；不做鉴权，token 方案已取消，见 REQ-WS-012。**1.0.15 修订**：配置页「网页接入」新增勾选项 **`ws.allowRemote`「允许远程连接」**（默认**不勾**）——勾选后监听 **0.0.0.0** 且**不再拒绝非回环来源**，其他 IP 可以在浏览器里控制本机软电话（完整的拨号/接听/挂断/通话记录/通信录/配置/重启都开放）。⚠️ 接口**没有鉴权**，放开等于把控制权交给整个网段，只在受控网络里开；界面（桌面配置页与网页配置页）都带明确警告，勾选时网页会二次确认，软电话启动时打 WARN 日志。绑定地址在启动时确定，**改完需重启生效** | P0 | 已完成 |
| REQ-WS-006 | 跨域：HTTP 端点允许网页跨域访问（CORS） | P0 | 已完成 |
| REQ-WS-007 | 连接管理：支持多客户端同时连接，事件向所有连接广播 | P1 | 已完成 |
| REQ-WS-008 | 状态查询：网页可查询当前账户、注册状态、通话状态（`system.getState`）。**1.0.15 修订**：音频/视频设备与各项设置已对网页开放（见 REQ-WS-016），"设备只在软电话上设置"的旧口径作废 | P1 | 已完成 |
| REQ-WS-013 | 通话中媒体控制：`call.muteMic` / `call.muteSpeaker`（麦克风、扬声器开关）、`call.setMicGain` / `call.setSpeakerVolume`（增益/音量，百分比整数，**0 = 禁用**，REQ-MEDIA-006）与 `call.setVideo`（视频总开关），均为纯本地动作、不发 SIP 信令；麦克风/扬声器状态记入通话快照（`micMuted`/`speakerMuted`/`micGain`/`speakerVolume`）并推 `call.audio` 事件（连续调节时事件合并、最多 150ms 一条），网页与桌面面板状态一致；测试页通话控制卡片提供**两个音量滑块** | P1 | 已完成 |
| REQ-WS-014 | `call.dtmf`：发送 DTMF（`{callId, digit}`，digit 为单个字符 0-9 * # A-D）；通话未接通返回 `internal`（软电话侧"通话未接通，无法发送 DTMF"），digit 非单字符返回 `invalid_params` | P1 | 已完成 |
| REQ-WS-015 | `contact.export` / `contact.import`（通信录的网页路径，REQ-UI-036）：**导出**返回整份 CSV 文本与条数；**导入**接收 CSV 文本，按号码去重、已存在的只覆盖号码/名称/备注（**常用标志只增不减**），返回 `{added, updated, skipped, total}`。**1.0.15 修订**：网页端的通信录增删改查已开放（见 REQ-WS-018），"网页不做增删改查"的旧口径作废。另：WS 单条消息读上限从框架默认的 32KB 放开到 **4MB**（CSV 导入稍大就会被默认上限拒掉，表现为连接断开、没有任何业务错误） | P1 | 已完成 |

| REQ-WS-016 | **设备枚举**：`audio.devices` 返回 `{mics, speakers, ready, preprocessSupported}`（每项 `{id, name}`），`video.devices` 返回 `{cameras, supported, cameraSupported}`。**异步回包**：枚举可能阻塞数秒（音频服务不可达时 miniaudio 长时间等待），服务端放独立 goroutine 做完再回包，并在服务端做**单飞 + 2 秒缓存 + 3 秒超时**（连点刷新/多标签不会打出一串枚举；超时先回空列表 + `ready:false`，页面显示"枚举中"而不是当成没有设备）。另新增事件 `audio.ready`：音频后端后台初始化完成时广播（无 UI 版没有界面，网页靠它刷新设备列表） | P1 | 已完成 |
| REQ-WS-017 | **通话记录**（REQ-CALL-007 的网页路径）：`calllog.query`（`{remote?, limit?, offset?}`，limit 默认 50、上限 200）返回 `{records, total, hasMore}`，每条记录含 `callId/direction/remote/remoteName/displayName/startedAt/answeredAt/endedAt/hasVideo/missed/reason`（`displayName` = 座席显示名，展示优先于通信录名称），**时间戳一律毫秒整数、0 表示未发生**（不把 time.Time 零值序列化成 0001-01-01）；`calllog.delete`（`{callIds}`，空数组 = `invalid_params`）与 `calllog.clear` 返回 `{deleted}`；删除/清空后广播 `calllog.changed`（新增记录仍由 `call.terminated`/`call.failed` 驱动刷新）。数据库未接入时错误码 `calllog_unavailable` | P1 | 已完成 |
| REQ-WS-018 | **通信录增删改查**：`contact.list`（`{query?}`，返回 `{count, total, contacts}`；给了 query 就在服务端**按拼音过滤**——音头/全拼/汉字/号码/备注/纯数字，与桌面通信录页共用 `internal/contactsearch`，结果按拼音排序）、`contact.save`（`{prevNumber?, number, name?, note?, starred?}`，号码重复/为空 → `invalid_params`）、`contact.delete`（`{numbers}`）、`contact.setStarred`（`{numbers, starred}`）、`contact.clear`。写入统一走 `core.App` 的 `mutateContacts`（"写存储 + 重建内存快照"整体串行），成功后广播 **`contact.changed`**（`{action, total}`）——桌面界面、网页、CSV/JSON 导入**所有写入路径都经这一处**，多标签与两端列表据此刷新 | P1 | 已完成 |
| REQ-WS-019 | **配置读写**：`system.getConfig` 返回脱敏快照（账户 / 音频 / 视频 / 日志 / WS 端口（含实际监听端口）/ 自动更新 / 开机自启）；`system.setAccount`、`system.setAudioConfig`、`system.setVideoConfig`、`system.setLogConfig`、`system.setWSPort`、`system.setAutoStart` 逐个修改对应段落——**只改传入的字段**（可选字段一律指针，nil = 不改，与 `system.setUpdateConfig` 同款），校验失败回 `invalid_params` 且不落盘不改内存，成功即"改内存 → 落盘 → 广播 `system.config`"（`{section, values}`）。**密码只写不读**：快照只回 `passwordSet` 布尔，写入用 `password`（缺省 = 不改）或 `clearPassword`（显式清空）。生效时机与桌面口径一致：设备/总开关/日志级别/信令开关立即生效，采集参数与音频预处理从下一通电话生效，写文件/控制台与 WS 端口重启后生效。另：`system.restart` 重启程序、`call.setVideoPreview` 本地回显开关——**两者都是先回响应再动手**（重启/安装会终止本进程，先动手响应就发不出去） | P1 | 已完成 |
| REQ-WS-021 | **登录 / 退出账号**（REQ-ACC-024 的网页路径）：`system.register` / `system.unregister`（无参数）——与托盘菜单一致：`register` **启用账户**并立即注册；`unregister` 发 expires=0、停注册周期并**禁用账户**（与配置页「启用账户」是同一配置项）。两者都**落盘**并返回 `{enabled, state}`（只表示"已接受"，注册/注销在后台进行，结果经 `register.state` 事件回显） | P1 | 已完成 |
| REQ-WS-022 | **CTI 坐席与话务**（REQ-ACC-026 / REQ-ACC-034 / REQ-ACC-035 的网页路径）：① 新增 `cti.action`（`{action, target?, members?}`）——把 MSP_ACTION 指令下发给 CTI（consult/consultThreeWay/transfer/consultTransfer/monitor/takeover/exitThreeWay 带 `target`；addConferenceMembers/removeConferenceMembers 带 `members`；finishConsult/finishConference/whisper/intervene/intercept/setBusy/setIdle 无参数），**等 MSP_RESULT 回来后同步回包**（`{action, seq, data?}`，最多约 3 秒）；错误码 `cti_failed`（平台拒绝，message 带平台错误码）/`cti_busy`（已有指令在途）/`cti_timeout`/`cti_not_agent`（非坐席模式）/`invalid_params`。② 新增 `cti.listAgents`（无参数）——拉在线座席并归一化为 `{agents:[{agent,displayName,acd,agentMode,agentStatus}], count}`（按座席号排序）。③ 事件 `cti.agent`（坐席状态：`{displayName, agentMode, isBusy, acw, isLeave}`，agentMode=none 表示不在线）、`cti.state`（通话话务状态，负载带完整 call）、`cti.result`（MSP_RESULT）随总线转发给所有连接；`system.getState` 快照带 `agentMode`（none=不在线）。**连接建立时按 `system.state` → `cti.agent` → `call.panel` 顺序推送** | P1 | 已完成 |
| REQ-WS-023 | **通话面板快照事件 `call.panel`**：每次话务/坐席状态变化（以及连接建立时）推送 `{agentMode, isBusy, callPanel, conferencePanel}`，应用**直接基于它构建自己的通话面板**，不必解析 `call.*` / `cti.*` 明细。`callPanel`：`callId`、`agent`（坐席号）、`callType`、`callMode`、`owner`（**当前操作的发起方**：咨询=咨询方、三方=发起方、监听=班长；`normal` 时无）、`startTime`（话务开始毫秒时间戳）、`title`（面板状态文案）、`state`（dialing/ringing/incoming/talking/consult-dialing/consult-ringing/consult-talking/three-way/monitoring/whispering，应用据此决定按钮）、`skillGroup`（补充字段，取自腿）、`failCause`、`callList`。**`callList` 的字段与 CTI 协议 §16.2 一致、属性名不改、未用到的也保留**（`callerNo`/`calledNo`/`peer{number,name,note}`/`intercom`/`skillGroup`/`callType`/`callStatus`（incoming/dialing/ringing/talking/holding）/`startTime`/`ringingTime`/`offhookTime`；监听另有本端补充的 `target` 表示被叫）。`conferencePanel`（会议时）：`confId`、`owner`（主持人号码）、`memberList[{member:{number,name,note}, intercom, owner, state（透传 dialing/ringing/talking/holding 与会控 muted/deafened/vmuted）, timestamp}]`（`member` 与 `peer` 同为对象），主持人固定第一行。**`peer`/`member` 的 `note` 只在协议没给名称、回退到通信录时才有**（协议已给名称时只有 `name`）。**`callPanel` 与 `conferencePanel` 互斥**：会议接通后只推 `conferencePanel`（不再带 `callPanel`）；**被叫收到会议邀请的振铃阶段仍只有 `callPanel`（来电）**，CTI 提前下发的会议事件不生成会议面板，接通后才切换。**通话面板关闭（无进行中的通话）时两者均为 `null`** | P1 | 已完成 |
| REQ-WS-024 | **`GET /api/status` 状态端点**：返回 `{version, buildTime, os, arch}`（`buildTime` 为构建时间，未注入时为空），供 SDK 引导器探测软电话是否运行并生成 SDK 加载指纹；跨域可访问（CORS 同其它 HTTP 接口）、`Cache-Control: no-cache`，与静态资源一致不做来源限制（默认仅回环监听；放开远程时也不含敏感信息）。另：`/sdk/*` 继续提供内嵌的 SDK 与引导器脚本（一律 no-cache） | P1 | 已完成 |
| REQ-WS-025 | **重启/安装更新经 WS 关闭帧通知网页端**：重启前由 `wsapi.Server.CloseAllWithReason` 以关闭码 **4409**（私有段，浏览器仅对 1000/3000–4999 暴露 `CloseEvent.reason`）关闭全部连接，`reason` = `restart`（手动重启）/ `update`（安装更新，见 `updater.Options.Restart` 的包装）；SDK 把 `{code, reason}` 放进 `disconnected` 负载，引导器据此只做**原端口重连**（短退避轮询 `/api/status`，不扫描/不拉起），连上后照常按 `version\|buildTime` 热更新；120 秒未恢复回落常规流程 | P1 | 已完成 |
| REQ-SDK-010 | **通话面板事件**（REQ-WS-023 的 SDK 路径）：SDK 无需新增方法，`sdk.on('call.panel', fn)` 即可拿到面板快照（事件名与负载同上；类型 `SipCallPanelState` / `SipCallPanel` / `SipCallPanelLeg` / `SipConferencePanel` / `SipConferenceMemberPanel` / `SipPanelParty` 已在 `sip-phone-sdk.d.ts` 声明）。应用按 `callPanel.state` 与 `callPanel.owner` 决定显示什么按钮（**只有 owner 显示咨询三方/转移、三方的移除**）、按 `callList`/`conferencePanel.memberList` 渲染各方，并在两个 panel 都为 `null` 时关闭自己的面板；协议属性（`callerNo`/`calledNo`/`callStatus` 等）原样透传，应用可以按需使用 | P1 | 已完成 |
| REQ-SDK-011 | **SDK 引导器（bootstrap）与动态加载**：新增 `web/sdk/sip-phone-bootstrap.js` / `.d.ts`（`SipPhoneBootstrap`），应用只打包引导器、SDK 每次从软电话加载（`/sdk/sip-phone-sdk.js?v=<version>|<buildTime>`），API：`ensurePhone()`（探测/拉起）、`load()`（加载 SDK 类）、`connect({onClient,...})`（完整生命周期）、`setLaunchUri(uri)`（动态给拉起地址）、`launchFromGesture()`（用户手势兜底）。**断线后控制交回引导器**：SDK 的 `autoReconnect` 被关闭，引导器按指数退避（1s→…→30s）循环「探测 `/api/status` → 扫描端口 → 拉起 `sip://` → 等待」，软电话回来后重连；拉起前探测空闲端口并以 `?listen=` 指定，账号/密码改为查询参数（`?account=&password=`，避开浏览器对 `user:pass@` 的拦截），拉起前打印日志。**热更新**：连上后比对 `version|buildTime` 指纹，变化则重新加载 SDK、`destroy()` 旧实例（清事件/未完成请求/心跳/视频渲染器并停 MediaStream track）、`onClient` 回调新实例。**`connect()` 同步返回稳定门面**：方法/属性转发到当前实例、事件订阅自动重挂，视频订阅由门面在热更新后自动重订；**首次连接失败时 `ready` 只 reject 一次，引导器继续在后台重试**（软电话就绪后补上 SDK 加载与实例创建，之后靠 `connected` 事件）。SDK 新增 `getBuildInfo()`；`system.getState`/`/api/status` 新增 `buildTime`。见 `docs/sdk-bootstrap.md` | P1 | 已完成 |
| REQ-WS-020 | **WS 断开自动取消注册**：新增 `system.setUnregisterOnDisconnect`（`{enabled}`，**应用级开关、默认关、不持久化**——SDK 的 `unregisterOnDisconnect` 参数每次连上后下发，多页面同时连时最后一次设置生效）。开启后：**所有** WS 连接断开并**超过 3 秒**仍未回来（延迟确认窗口，页面刷新/瞬时断网不触发）→ 自动取消 SIP 注册（等同关闭「启用账户」）；**呼叫/振铃/通话中**自动**排队**，等话务结束再注销；等待期间有连接回来（重连）→ **取消**排队任务，并恢复已被自动取消的注册（重新注册）。实现见 `internal/wsapi/unreg.go`（连接计数 + 定时器 + 事件等待的状态机，有回归测试钉着四个阶段的完整流程） | P1 | 已完成 |

### 4.6 sip:// 协议（PROTO）

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-PROTO-001 | 注册系统自定义协议 `sip://` 与 `sips://`（REQ-ACC-006），网页链接可拉起软电话（Windows 按 ProgID+Capabilities 完整注册为默认应用候选，两个方案各一个 ProgID；默认处理器由用户在「设置 → 默认应用 → 按协议选择默认值 → SIP」中手动选择。Linux .desktop 的 MimeType 同时声明两个方案） | P0 | 已完成|
| REQ-PROTO-002 | 支持通过 sip:// 携带注册信息：`sip://account:password@host:5060`（传输协议等参数通过查询参数携带）；`sips://account:password@host:5061` 表示走 TLS（前缀比查询参数优先，默认端口 5061） | P0 | 已完成|
| REQ-PROTO-003 | 协议拉起时：解析参数 → 写入/更新账户配置 → 启动注册 → 展示主界面确认 | P0 | 已完成|
| REQ-PROTO-004 | 已运行实例处理：再次通过 sip:// 拉起时，将新参数交给已有进程，不重复启动 | P1 | 已完成|
| REQ-PROTO-005 | 参数校验：非法 URL（缺账号、端口非法、主机缺失）需给出可见错误提示 | P0 | 已完成|
| REQ-PROTO-006 | **macOS 协议注册与链接接收**：URL scheme 只能由 `.app` 应用包声明——`Info.plist` 的 `CFBundleURLTypes` 同时声明 `sip`/`sips`，用系统自带的 `lsregister -f` 让 LaunchServices 立刻收录，再经 `LSSetDefaultHandlerForURLScheme` 设为默认处理器（失败只告警，应用仍作为候选）。**URL 不走命令行参数**：macOS 点击链接时系统投递 Apple Event（`kAEGetURL`），由 `internal/macurl` 在 main 最早期装好 `NSAppleEventManager` 处理器接收，接到后走与命令行参数相同的 `handleLaunchArgs`（账户配置入盘 → 注册）；"核心还没组装好"时先缓存、接上回调后补发。裸二进制（不在 `.app` 内）无法注册，返回明确错误 | P1 | 已完成|

### 4.7 JS SDK（SDK）

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-SDK-001 | 提供 JS SDK：封装与软电话 WS 的连接、重连、消息收发 | P0 | 已完成 |
| REQ-SDK-002 | SDK 提供控制 API：拨号、接听、挂断、拒接 | P0 | 已完成 |
| REQ-SDK-003 | SDK 提供事件订阅 API：振铃、通话建立、挂断、注册状态变化等事件回调 | P0 | 已完成 |
| REQ-SDK-004 | SDK 支持 TypeScript 类型声明 | P1 | 已完成 |
| REQ-SDK-005 | SDK 可脱离构建工具直接以 `<script>` 标签引用（浏览器原生可用） | P1 | 已完成 |
| REQ-SDK-006 | **通信录**：通话对象（事件负载与 `system.getState` 的 `calls[]`）新增 `contact` 字段 `{name, note, starred}`（对端号码命中通信录时才有），页面据此在号码旁显示名称、★ 与备注提示；SDK 新增 `exportContacts()`（经 WS 取 CSV 文本）、`importContacts(csv)`（经 WS 导入文本）、`downloadContacts()`（一键下载为 CSV 文件，走 **HTTP** `/api/contacts.csv`）、`importContactsFromFile()` / `importContactsFile(file)`（选文件或按 File 对象导入，走 **HTTP** `/api/contacts/import`）——一键路径走 HTTP 是为了不受 WS 单条消息大小限制（REQ-CONTACT-004）；另有 **JSON 版** `exportContactsJSON()` / `importContactsJSON(list)`（REST `/api/contacts`，REQ-CONTACT-005）；文件选择取消以 `code='cancelled'` 拒绝 | P1 | 已完成 |
| REQ-SDK-008 | **`register()` / `unregister()`**（REQ-ACC-024 的 SDK 路径）：与托盘菜单的「登录账号 / 退出账号」一致——`register()` 启用账户并立即注册；`unregister()` 发 expires=0、停注册周期并禁用账户。两者返回 `{enabled, state}`（只表示已接受配置，结果经 `register.state` 事件回显） | P1 | 已完成 |
| REQ-SDK-009 | **CTI 坐席/话务方法**（REQ-WS-022 的 SDK 封装）：`listAgents()`；`setAgentBusy(busy)` / `setBusy()` / `setIdle()`；通用 `ctiAction(action, arg?)`（字符串 = target、数组 = members）以及逐一封装 `consult(target)` / `consultThreeWay(target)` / `transfer(target)` / `consultTransfer(target)` / `monitor(target)` / `takeover(target)` / `exitThreeWay(target)` / `addConferenceMembers(members)` / `removeConferenceMembers(members)` / `finishConsult()` / `finishConference()` / `whisper()` / `intervene()` / `intercept()`。方法均等 MSP_RESULT 后 resolve，失败 code 见 REQ-WS-022；类型声明补齐 `SipAgent`、`SipCTIActionResult`、`SipCTIState`（`call.cti`）与 `getState()` 的坐席字段 | P1 | 已完成 |
| REQ-SDK-007 | **`sipUri` 参数与 `unregisterOnDisconnect` 参数**（构造参数，均可选）：① `sipUri`（原 `schemaUri` **改名并扩展**，sip:// 或 sips:// 链接）：保留"首次 WS 连接失败时用 URI 走系统协议拉起软电话（每页会话仅一次）"的既有行为；**新增**——每次 WS 连接成功后，解析 URI 的注册信息（账号/密码/服务器/端口/传输，口径与 `internal/protocol.ParseSipURL` 一致）经 `system.setAccount` 登录 SIP 服务器（`enabled:true`），**与软电话现有注册相同时自动忽略**（比较服务器/端口/传输/账号/认证 ID；密码只写不读，URI 带密码而软电话没设过密码时视为不同）；解析失败只记控制台错误。② `unregisterOnDisconnect`（默认 `false`）：为 `true` 时每次连上后经 `system.setUnregisterOnDisconnect` 下发断线自动注销开关（行为见 REQ-WS-020） | P1 | 已完成 |

### 4.8 网页控制台（WEB）

> 原「测试页面」在 1.0.15 改造成**网页控制台**：单页外壳 + hash 路由
> （`#/call`、`#/history`、`#/contacts`、`#/settings`），一条 WS 连接贯穿所有视图，
> 顶部有常驻通话条（任何页面都能接听/挂断）。它同时是**仅托盘无 UI 版**的唯一界面
> （REQ-UI-041），并覆盖桌面版的全部功能。

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-WEB-001 | **五个页面**：通话（呼叫入口是**拨号对话框**——号码输入 + 通信录快搜 + 最近呼叫 + 号码盘（**无按键音**），接通后同一组按键变成 DTMF；外加多方通话控制、视频订阅、更新提示）、通话记录（REQ-WS-017，含筛选/分页/批量删除/回拨；对端显示「号码 名称 - 备注★」，方向列用**来电/呼出箭头图标**、视频通话再叠一个摄像头图标，**振铃/拨号时长与通话时长分两列**）、通信录（REQ-WS-018，含搜索/常用筛选/增删改/批量操作/CSV 与 JSON 导入导出）、配置（REQ-WS-019 的全部非窗口项）、顶栏另有**全局更新徽章**（`available/downloading/ready/failed` 时出现，点它跳到「通话」页并把更新卡片滚进视野）。**诊断**（运行信息 + 事件日志 + sip:// 拉起链接生成器——**打开即按当前配置自动填好并生成一条链接**，程序关掉后点它就能用同样的参数拉起来；密码不下发，需要带密码的链接要手填一次）。导航用普通链接（hash），**不整页刷新**——视频订阅是连接级的，整页跳转会丢订阅，通话控制也必须随时在手边。**拨号盘只有一个**（在拨号卡片里：未接通时点按填号、接通后同一组按键直接发 DTMF）。远端/本地两路画面**并排**（两列、单路最高 200px），**每路自己的旋转/镜像按钮就放在这一路的表头里**（与该路画面对齐），通话页一屏放下不出竖向滚动条。**仅托盘无 UI 版**（`system.state.noUI`）下：连上即**自动订阅本地 + 远端视频**、隐藏「本地画面」与「保留软电话窗口」两个勾选项及窗口相关提示、**不允许取消订阅**（没有桌面视频窗口；要停就关配置页的「启用视频通话」）。**修订（2026-10-23）**：顶栏应用名统一为「**MTI 软电话**」（与桌面版一致）；导航只剩 **通话 / 通话记录 / 通信录 / 配置 / 诊断** 五项（在线座席已移到拨号对话框页签，见 REQ-WEB-005），当前页用**下划线高亮**而不是按钮底色；空闲状态的「呼叫」按钮带呼叫图标 | P1 | 已完成 |
| REQ-WEB-002 | **常驻通话条**：来电/呼叫/通话中出现在任何视图上方，提供接听、视频接听、拒接、挂断、保持与计时；来电振铃时通话条高亮 | P1 | 已完成 |
| REQ-WEB-003 | **路由与兼容**：`/` 与 `/index.html` 返回控制台；`/history`、`/contacts`、`/settings`、`/diag`、`/test.html` 作为别名同样返回控制台（旧书签不 404）；`/css/app.css`、`/js/*.js` 由白名单静态处理器提供，**一律 no-cache**（内嵌资源，升级后浏览器拿旧页面是最容易踩的坑）；未知路径 404 | P1 | 已完成 |
| REQ-WEB-004 | **前端安全与健壮性**：所有来自服务端的数据（通信录名称/备注、通话记录显示名）一律用 `textContent` 渲染，不用 innerHTML 拼串（防 XSS）；诊断日志最多保留 200 条且默认不回显 `video.frame`（30fps 会刷爆）；音量滑块在拖动中不被事件回推覆盖（沿用原测试页的 `document.activeElement` 判断） | P1 | 已完成 |
| REQ-WEB-005 | **坐席状态徽章 + 在线座席页（导航入口已取消，列表见拨号对话框的页签）**（REQ-ACC-034 / REQ-ACC-035 的网页路径）：① 顶栏新增**坐席徽章**（仅坐席模式**且已连接软电话**时显示——断线时留的是旧快照，点了也发不出去）——文字为「坐席·模式·空闲/置忙」（模式 normal 普通 / dial_out 外呼 / monitor 班长），空闲绿、置忙黄，悬停显示显示名与点击动作；点击切换 `setBusy`/`setIdle`，状态由 `cti.agent` 事件回显（不做本地乐观更新）。② ~~导航新增「在线座席」（`#/agents`）~~ **2026-10-23 取消**：在线座席列表统一放在拨号对话框的「在线座席」页签里（导航栏不再单独入口）；列表功能保持：搜索框（座席号/名称/技能组）+ 刷新按钮；表格列 = 状态（圆点+文字：绿=空闲、黄=呼叫中/振铃中/通话中、红=置忙或异常）、座席号、名称、技能组（tag，多个时只显示第一个 + `more` tag，悬停看其余）、操作按钮；**本机座席过滤不显示**。③ 行内操作按钮按座席状态显示：空闲 → 呼叫/视频呼叫；通话中 → 监听（仅班长模式）；振铃中 → 代接；其余状态无按钮。④ 页内「话务动作」模式（直接/咨询/转移/会议，后三个**仅通话接通后可选**）：咨询 → 空闲座席给咨询/三方；转移 → 直接转移/咨询转移；会议 → 加入会议；动作成功后回到直接模式并刷新列表。⑤ 常驻通话条在接通后优先显示话务状态（咨询中/三方通话中/监听中/会议中） | P1 | 已完成 |
| REQ-WEB-006 | **拨号对话框与多方通话界面**（REQ-WEB-001 修订）：① 通话页**删除常驻拨号卡片**，改为**拨号对话框**——点「呼叫/咨询/转移/会议（添加成员）」时浮出，**点遮罩空白处自动关闭**。② 对话框两个页签：**拨号盘**（号码输入 + 通信录/最近呼叫建议 + 号码盘 + 底部动作按钮，去掉按键音与提示行；动作按钮随模式：呼叫/视频呼叫、咨询/三方、直接转移/咨询转移、加入会议）与**在线座席**（仅坐席模式显示；座席列表操作按钮与桌面在线座席页同一规则）。③ 两方通话接通后在通话卡片与话务条的保持/挂断左侧增加**咨询、转移、会议**按钮（打开对话框，按钮随模式调整）。④ 这些按钮最左侧是**拨号盘图标**，点击浮出**迷你拨号盘**发送 DTMF。⑤ 通话控制卡片支持多方：第一行状态（呼叫中/振铃中/通话中/咨询呼叫中/咨询通话中/三方通话中/监听中/会议中）+ 右侧计时；第二行起按方展示（咨询=原对端+被咨询方、三方=其余两方、会议=全部成员），**每方的控制按钮在该行右侧**（结束咨询、强制挂断、会议成员禁音/禁听/禁视频/移除、结束监听），全局操作在最后一行。⑥ **话务条按方分块**：每方一个块，块右侧是该方的图形按钮；**会议只显示主持人块**，悬停浮现成员列表。⑦ **来电振铃时话务条不显示「挂断」**（与拒接同义），只有接听/视频接听/拒接。**修订（同日）**：拨号对话框与迷你 DTMF 盘**跟随鼠标点击位置浮现、无遮罩**，点对话框外面关闭；页签改为 **Edge 风格**（下划线，不做成按钮）；关闭按钮用 **X**；**打开时不自动聚焦输入框**（避免建议下拉挡住按钮），但在对话框内**直接键入数字/退格**仍然有效；迷你 DTMF 盘**去掉大「关闭」按钮**；通话卡片与话务条的操作按钮改为**文字按钮**（拨号盘例外，仍是图形按钮）；图形按钮统一使用桌面 UI 的同一份 PNG 图标；在线座席行左侧改为**座位图标**（绿/黄/红按状态着色，与 UI 一致）；**续修**：在线座席行布局与 UI 一致（左图标、中号/名、右上状态、右下技能组 tag）；咨询/转移/会议等话务文字按钮统一蓝色；**监听显示为一行**「主叫 → 被叫」（箭头图标），去掉逐方结束监听按钮、统一用底部挂断（文案「结束监听」）；咨询阶段 `CONSULT_RINGING` 显示**咨询振铃中**；**通话方右侧的按钮为图形按钮**（结束咨询/强制挂断/会议会控/移除，图标与 UI 一致），全局按钮仍为文字；**续修**：在线座席行的状态与技能组右对齐、与操作按钮拉开距离；咨询状态下话务条按钮名为「三方通话」；话务条的拨号盘按钮蓝色底；**「会议」按钮点击直接转成会议**（`addConferenceMembers` 空成员，与 UI 一致），进入会议模式后 owner 才显示「添加成员」，点它才打开拨号对话框；**续修**：监听行主叫名称只取 `callerName`（不回退监听座席名）；`call.muted` 负载并入状态使「保持/取消保持」正确切换（取消保持仍为黄色）；会议列表主持人永远第一行、非视频会议不显示禁视频、会控顺序 禁视频/禁音/禁听、移除成员黄色在最左、主持人图标在名字左侧且悬停提示「主持人」（桌面同步加提示）；话务条悬停成员列表与通话列表同一套行；**续修**：桌面 UI 的「取消保持」底色保持**黄色**；网页会议行首列固定 30px（移除/主持人/空位同列并居中，号码左缘对齐）；话务条悬停列表与方块无间隙、**固定 340px 宽**，行内首列与按钮同样对齐；**点列表内的会控按钮不关闭列表（重画后保持展开），鼠标离开才收起**；成员行行距加大；**续修**：通话卡片的「结束会议」为红色；通话卡片/话务条/拨号对话框的**文字按钮都带图标**（与 UI 同一套，**图标颜色随文字**）；MSP_ACTION 类按钮点击后图标换成**旋转圆圈并禁用**，同一时间仅一条在途（与 UI 一致）；图标与文字纵向居中；拨号对话框内「呼叫/视频呼叫」成功后自动关闭；**续修（2026-10-24）**：**失败原因要在网页上提示**——SIP 信令失败（`call.failed`，reason 如 `486 Busy Here`）显示「呼叫失败：<原因>」，CTI 话务失败（`cti.failed`，如呼叫已取消/未接通/被代接）直接显示其中文消息；**收到过 `CALL_RINGING` 的 CTI 话务不再显示 SIP 原因**（`call.failed.ctiManaged`，避免「603 …」与「呼叫未接通」两条同时出现，桌面与网页一致）；**续修（2026-10-24）**：**迷你 DTMF 拨号盘**（话务条拨号盘按钮弹出的那个）收窄成约 **3:4** 的竖长比例（内容宽 110px）——**呼叫/咨询/转移对话框里的号码盘保持原样**；修复话务条的**咨询/转移/添加成员按钮点了没反应**（`mk()` 的点击处理器没把事件对象传给动作，`e.clientX` 取不到坐标）；**会议成员列表中普通成员（非主持人）的 禁视频/禁音/禁听 为只读**：按钮置灰（opacity .45）、鼠标为默认箭头、悬停没有底色变化（CSS `:disabled` 覆盖 hover），看起来就是不可用；主持人视角正常可点 | P1 | 已完成 |
| REQ-WEB-007 | **通话控制卡片与话务条改由 `call.panel` 驱动**（REQ-WS-023）：通话卡片的状态文案取 `callPanel.title`，各方列表取 `callPanel.callList`（监听的「主叫 → 被叫」取 `peer`/`target`），会议成员取 `conferencePanel.memberList`（`owner` 是主持人号码、主持人第一行、房东可会控）；底部按钮按 `callPanel.state` 与 **`callPanel.owner`** 决定（dialing/ringing 只挂断、incoming 接听/视频接听/拒接、talking 咨询/转移/会议/保持、consult-talking **只有 owner** 显示三方/咨询转移、three-way **只有 owner** 显示强制挂断、monitoring 耳语/插话/强拦（whispering 时「耳语」改为「监听」= `stopWhisper`，插话/强拦保留）、conference 添加成员/结束会议、挂断文案随状态变「退出三方/结束监听/退出会议」）。话务条同样按该快照渲染各方与按钮；`callPanel`/`conferencePanel` 都为 null 时收起卡片与话务条。无面板快照时回退旧的 `call.cti` 口径（兼容旧版软电话）。**续修**：来电振铃以**本地 SIP 通话**（`call.state=ringing` 且方向 incoming）为准显示接听/视频接听/拒接（服务端面板 state 可能是 `ringing`，被咨询方的咨询腿就是这种）；**咨询发起方不显示通用「挂断」**（与桌面一致，退出咨询走各方行的「取消咨询/结束咨询」）；咨询腿未接通用「取消咨询」、接通后用「结束咨询」 | P1 | 已完成 |
| REQ-TEST-001 | 提供测试页面：使用 JS SDK 连接软电话，演示网页拨号、接听、挂断（**1.0.15 起并入网页控制台**，功能见 REQ-WEB-001） | P0 | 已完成 |
| REQ-TEST-002 | 展示连接状态、注册状态、通话状态与事件日志（现在位于控制台顶栏与配置页「诊断」区） | P0 | 已完成 |
| REQ-TEST-003 | 测试页面与软电话发布物一起分发，开箱即用 | P0 | 已完成 |
| REQ-TEST-004 | 测试页通话控制：接通后提供保持、麦克风开关、扬声器开关、视频开关（视频开关仅视频通话显示，**按钮排在「挂断」之后**），按钮文案随状态变化 | P1 | 已完成 |
| REQ-TEST-005 | 测试页提供**自动接听开关**（勾选框）：与软电话界面按钮共用一份状态，勾选/取消即调 `system.setAutoAnswer`，软电话那边的改动经 `system.autoAnswer` 事件同步回来 | P1 | 已完成 |
| REQ-TEST-006 | 测试页提供 **DTMF 拨号盘**（3×4，通话接通后显示）：点按经 SDK `sendDTMF()` 走 WS `call.dtmf`，让软电话向对端发 RFC 4733；未接通时按钮不显示（REQ-CALL-006） | P1 | 已完成 |
| REQ-TEST-007 | 测试页新增**通信录卡片**（放在**左列**、「通话控制」卡片下方）：一键导出（浏览器下载 CSV）与一键导入（选文件后合并），另有 **JSON 导出/导入**两个按钮演示 REST 接口（`GET/POST /api/contacts`），结果显示在一行里并写进事件日志；通话卡片的对端名称改为优先显示通信录名称与 ★（备注作为悬停提示） | P1 | 已完成 |

### 4.9 日志（LOG）

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-LOG-001 | 分级日志（DEBUG / INFO / WARN / ERROR）写入本地文件 | P0 | 已完成 |
| REQ-LOG-002 | 记录 SIP 信令（收发的 SIP 消息全文，含 Call-ID / CSeq 等关键字段） | P0 | 已完成|
| REQ-LOG-003 | 记录关键运行信息：注册过程、呼叫状态流转、音频设备切换、WS 连接等 | P0 | 已完成 |
| REQ-LOG-004 | 日志按大小或日期滚动，避免无限增长 | P0 | 已完成 |
| REQ-LOG-005 | 敏感信息脱敏：日志中不得输出密码、认证摘要等凭据 | P0 | 已完成 |
| REQ-LOG-006 | 日志级别、存放目录、是否写入文件可配置（默认写入文件）；写入文件时不输出控制台日志，关闭文件记录时输出控制台 | P1 | 已完成 |
| REQ-LOG-007 | 归档日志压缩存储（gzip） | P1 | 已完成 |
| REQ-LOG-008 | SIP 信令记录可配置开关（默认关闭），开启后收发报文全文写入日志 | P0 | 已完成 |
| REQ-LOG-009 | **崩溃现场记录**：未捕获的 panic、运行期致命错误（并发 map 读写、栈溢出）与 cgo 里的非法内存访问，其现场（含全部 goroutine 栈）写入日志目录的 `crash.log`；下次启动把上次的现场归档为 `crash-<时间>.log` 并在主日志里提示「上次运行异常退出」（只有标题行 = 上次正常退出，不提示）；stderr **没有去处**时（GUI 子系统从资源管理器/快捷方式启动）把标准错误接到 `stderr.log`，有控制台或被显式重定向时不动 | P1 | 已完成 |

### 4.10 自动更新（UPD）

> 链路：**软电话自己**按配置的周期（REQ-UPD-017）向更新站点查询（带上自身版本与平台/架构）→ 站点判定有没有更高版本 → 有则软电话右下角提示用户、由用户确认后下载、替换自身并重启（REQ-UPD-003~005）。更新站点与周期等参数在软电话配置页设置，也可由网页经 WS `system.setUpdateConfig` 写入（REQ-UPD-018）。网页/业务前端另有**强制推送**通道（`system.notifyUpdate` + force，REQ-UPD-015），不受版本与预览版约束；SDK 不再自己查询站点。

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-UPD-001 | 状态快照（system.state）与 system.getState 返回软电话版本号与编译目标平台/架构（version / os / arch），供前端查询对应架构的更新 | P0 | 已完成 |
| REQ-UPD-002 | 新增 WS 方法 system.notifyUpdate：接收前端告知的版本号与下载地址（可选 sha256、更新说明、目标平台/架构）；版本不高于当前返回 update_not_newer；参数非法返回 invalid_params；同版本重复告知幂等 | P0 | 已完成 |
| REQ-UPD-003 | 收到更高版本后：右下角弹出提醒窗口（显示新版本、当前版本、下载来源主机名；「立即更新」「稍后」），主窗体呼叫按钮上方同时显示更新提示行；弹窗本次运行内同版本只弹一次、关闭后提示行保留；通话中不弹窗（避免与通话面板抢右下角），通话结束后补弹 | P0 | 已完成 |
| REQ-UPD-004 | 用户点击后自动下载：显示进度；提供 sha256 时强校验，并校验可执行文件魔数；失败给出友好中文提示（网络/超时/校验失败/目录不可写等）且可重试；下载可在任意状态下进行，下载完成前不替换文件 | P0 | 已完成 |
| REQ-UPD-005 | 下载完成后自动替换当前可执行文件（旧文件改名备份 .old、新文件就位，失败回滚）并重启运行；通话中等待通话结束后自动重启；重启走正常退出路径（先关闭 WS/SIP 监听、注销 SIP、释放单实例锁，再拉起新进程） | P0 | 已完成 |
| REQ-UPD-006 | 启动时清理更新残留文件（.old / .new / .new.tmp）；跨 Windows（amd64/386/arm64）与 Linux（amd64/arm64） | P0 | 已完成 |
| REQ-UPD-007 | 服务端→客户端事件 system.update 推送更新状态（phase/进度/来源/等待通话/失败原因），网页可据此显示进度 | P1 | 已完成 |
| REQ-UPD-008 | JS SDK 提供 notifyUpdate(info) 方法；getState 返回类型与测试页面同步（版本/平台显示、告知新版本演示） | P0 | 已完成 |
| REQ-UPD-009 | 更新源安全：不强制 HTTPS、不做域名白名单，但提示窗口必须显示下载地址主机名；**下载必须由用户在软电话界面上点击触发**（WS 仅能告知，不能触发下载/重启）。**1.0.21 修订：仅托盘无 UI 版例外**——自动下载/安装，见 REQ-UPD-027 | P0 | 已完成 |
| REQ-UPD-010 | **软电话定时查询更新站点**（原「SDK 定时查询」已废弃）：软电话按配置（REQ-UPD-017）每隔一个周期向 `GET {站点}/api/v1/apps/{应用 ID}/check` 查询（带 `version`/`os`/`arch`，开启预览版时带 `prerelease=true`，**不带通道参数**——用站点的应用默认通道）；判定权在站点（只看 `updateAvailable`），查到更高版本且有本平台产物时走 `system.notifyUpdate` 同一条内部链路进入 available 状态；**同一版本 + 同一 sha256 只提示一次**（重复的周期查询不反复弹窗）；启动后立即查一次，之后按周期查 | P0 | 已完成 |
| REQ-UPD-011 | **更新查询的容错与可见性**：查询失败（网络/超时/站点 404/响应非法）只记日志（Warn，含站点与原因）、不影响其它功能，也不改变更新状态；「有新版本但本平台无产物」（`download` 为空）视为暂不更新（不算错误）；软电话侧另外提供「立即检查」按钮（配置页），结果文字化显示（已是最新 / 发现 vX / 站点没有本平台安装包 / 失败原因） | P1 | 已完成 |
| REQ-UPD-012 | **预览版策略**：配置页「接受预览版」单个勾选开关（默认**不勾**）；勾上时查询带 `prerelease=true`（站点返回预发布版），不勾则只认正式版（站点的默认行为，避免把正式用户带到候选版） | P1 | 已完成 |
| REQ-UPD-013 | 测试页自动更新卡片：保留「更新站点 / 应用 ID / 检查周期 / 接受预览版」输入与「检查更新」按钮，**查询改由页面自己 fetch 站点接口**（SDK 不再负责查询）；新增「写入软电话配置」按钮（`setUpdateConfig`，把卡片里的值写进软电话，之后由软电话自己定时检查）；展示站点版本列表与查询结果 | P1 | 已完成 |
| REQ-UPD-014 | 更新提示窗不占任务栏（Windows：GLFW 的 `WS_EX_APPWINDOW` 换成 `WS_EX_TOOLWINDOW` 并刷新外壳；Linux 保持既有行为），窗口图标固定为绿色话机；应用图标同样固定为绿色话机，红色只作异常提醒（托盘图标按注册状态红/绿，REQ-UI-011 不变） | P1 | 已完成 |
| REQ-UPD-015 | **强制推送**：`system.notifyUpdate` 新增可选 `force` 参数，为真时跳过"版本必须更高"的检查（平台一致性等其余校验照旧）；`updater.Notify` 的日志记录是否强制。**SDK 的定时查询不带该参数**——自动更新仍按版本高低决定要不要提示，force 只供页面手动推送（联调/回滚）使用 | P1 | 已完成 |
| REQ-UPD-016 | 测试页自动更新卡片：列出更新站点的**最新版本**与**最新稳定版**（各带本平台产物信息，由页面自己请求 `/latest`；两个请求分别显式带 `prerelease=true` / `prerelease=false`），列表用小一号字，每行一个黄底白字的「推送」按钮（`notifyUpdate({..., })`，内部恒为强制推送，可推低版本/同版本） | P1 | 已完成 |
| REQ-UPD-017 | **软电话自检更新**：配置页新增「自动更新」卡片——更新站点（默认**空 = 不检查**）、应用 ID（默认 mti-sip-phone）、检查周期（分钟，默认 5，钳制 1–1440）、接受预览版（默认否）；配了站点后软电话**启动即查一次**并按周期自动检查，有更新走既有提示窗流程（REQ-UPD-003）；「立即检查」按钮可手动触发并把结果文字化显示 | P1 | 已完成 |
| REQ-UPD-018 | **网页写入更新配置**：WS 方法 `system.setUpdateConfig`（`{url?, appId?, intervalMinutes?, prerelease?}`，字段可选、只改传入的），写入后落盘、立即生效并广播 `system.updateConfig`（桌面配置页与其它网页同步）；`system.getState` 的 `updateConfig` 字段返回当前值；JS SDK 提供 `setUpdateConfig(cfg)`，构造参数 `updateUrl`/`updateAppId`/`updateIntervalMinutes`/`updatePrerelease` 在连上软电话后自动写入一次 | P1 | 已完成 |
| REQ-UPD-020 | **网页触发下载/安装**（修订 REQ-UPD-009 的口径）：新增 WS `update.start` / `update.cancel` / `update.apply` / `update.status` 与 `system.checkUpdateNow`（立即检查，20 秒超时）。**仍必须由用户在可控界面上点击**（无 UI 版里网页就是唯一界面），不做静默自动安装。**1.0.21 修订：仅托盘无 UI 版改为自动下载/安装**（REQ-UPD-027），完整版不变。`update.apply` 前置校验 phase 必须是 `ready`，否则 `invalid_params`；安装与重启都是**先回响应、再异步执行**。无 UI 版在更新站点上是**独立应用**（APP_ID `mti-sip-phone-no-ui`，与完整版分开归档与令牌） | P1 | 已完成 |
| REQ-UPD-021 | **变体默认应用 ID**：`update.appId` 的默认值按构建变体取（完整版 `mti-sip-phone` / 无 UI 版 `mti-sip-phone-no-ui`）。两个变体共用同一份配置文件，所以 `config.Load` 归一化时把"另一个变体的默认值"当成未设置并改回本变体默认（用户手填的其它应用 ID 原样保留）——否则无 UI 版会去查完整版的发布物，把**自己**（updater 替换的是 `os.Executable()`）换成完整版 exe | P1 | 已完成 |
| REQ-UPD-022 | **sip:// 拉起的 updatesite 参数**：`sip://账号@服务器?updatesite=https://…` 拉起时把更新站点写进**本实例**的更新配置（只改 URL，应用 ID/周期/预览版保持原值）；**省略 = 不改配置**；非法站点（非 http/https）只记告警日志、不中断账户拉起。写入走 `SetUpdateConfig` 全套（校验/落盘/立即检查/广播同步桌面与网页）。诊断页生成拉起链接时按当前配置里的更新站点**自动附加** `updatesite` 参数（百分号编码，无输入框），配置变化（含其它网页保存）后缓存即时刷新 | P1 | 已完成 |
| REQ-UPD-023 | **网页配置页「使用主站点」按钮**：自动更新卡片「更新站点」标签旁新增小按钮，点击把官方站点填进输入框、**不自动保存**（与桌面版一致）。官方地址单一真相源为 `config.PrimaryUpdateSite`（桌面/网页共用），网页经 `system.state.updatePrimarySite` 下发、**不硬编码** | P1 | 已完成 |
| REQ-UPD-019 | **SDK 只保留强制推送**：SDK 移除全部站点查询能力（`checkUpdate`/`listReleases`/`setUpdateSource`/定时器/`update.check` 事件与相关构造参数），只保留 `notifyUpdate(info)`——**恒为强制推送**（不受版本高低与预览版约束），供页面手动推送/联调；「有没有新版本」由软电话自己查询 | P1 | 已完成 |
| REQ-UPD-024 | **自安装到固定数据目录**：首次从"临时位置"（下载目录等）运行时，程序把自身复制到固定数据目录（Windows `%APPDATA%\mti-sip-phone`——与配置目录同一处；Linux `~/.local/share/mti-sip-phone`）、**生成指向副本的快捷方式「MTI 软电话」**（Windows 桌面 .lnk / Linux 桌面与应用菜单各一份 .desktop，失败只告警），再从固定目录重启。Linux 侧细节：**ELF 二进制不能内嵌图标**，把绿色话机 256px PNG 写到程序旁、由 .desktop 的 `Icon=` 引用；**桌面目录按 `xdg-user-dir`/`~/.config/user-dirs.dirs` 解析**（本地化目录如「~/桌面」也能命中，取不到只跳过桌面那份）；桌面那份尽力 `gio set metadata::trusted true`（GNOME 43+ 未标记的桌面快捷方式双击不执行、图标显示成通用齿轮，gio 缺失静默忽略）；**应用菜单入口不受桌面图标开关影响**（GNOME 默认关闭桌面图标）——自更新替换、开机自启、sip:// 协议注册、更新后重启全部围绕这个固定位置，不受"下载产物被清理"影响。行为细节：**已在固定目录则直接运行不复制**；**复制/启动失败回退原地运行**（绝不因此启动失败）；`go run` 的临时 exe 与 `SIP_PHONE_NO_RELOCATE=1` 环境变量跳过（开发逃生口）；复制**保留原文件名**（完整版与无 UI 版互不覆盖）；检查点在**单实例锁之前**（旧进程不碰锁直接退出、新进程正常拿锁，无转发竞态）；多实例沙箱各槽位共用同一个 exe 位置 | P1 | 已完成 |
| REQ-UPD-025 | **macOS 自安装（.app 应用包形态）**：裸二进制直接运行时在固定数据目录（`~/Library/Application Support/mti-sip-phone/`）生成**应用包** `MTI软电话.app`（完整版）或 `MTI软电话-无UI版.app`（仅托盘无 UI 版），把可执行文件放进 `Contents/MacOS/`、写 `Info.plist`（bundle 标识、版本、`LSUIElement`、麦克风/摄像头用途说明、`CFBundleURLTypes`）与 `Contents/Resources/AppIcon.icns`（`internal/appicon.ICNS` 纯 Go 生成，多尺寸 PNG 内嵌），再**从包内可执行文件重启**（进程因此带应用包身份：Dock/菜单栏图标、协议注册都成立）。桌面放一个指向该包的**符号链接**（Finder 显示应用图标；同名真实文件不覆盖）。**已在任一 `.app` 内则不再搬迁**（`/Volumes/…` DMG 挂载点与 `…/AppTranslocation/…` 临时路径除外——那两处随时消失，仍要装到固定目录）。两个变体的包名、bundle 标识、包内可执行文件名都不同（互不覆盖）；`Info.plist`/图标内容没变就不重写（避免每次启动刷新 LaunchServices 缓存） | P1 | 已完成 |
| REQ-UPD-026 | **多实例升级联动**：任一实例安装更新（可执行文件替换成功）后，把「新版本已就位」写入主配置目录的共享标记 `restart-all.json`（`version` / 新可执行文件 `sha256` / 来源槽位 `sourceSlot` / 写入时间 `updatedAt`）；其它实例每 2 秒轮询该标记，**本实例没有进行中的通话**（`HasActiveCall()` 为假）时自动重启到新版本——**通话中不打断，结束后自动重启**。判定规则：来源槽位是自己的忽略（该实例自己会重启）；`updatedAt` 早于本进程启动时刻的忽略（重启后的新进程不会被同一条标记再次触发，避免循环重启）；`sha256` 与启动时算出的自身指纹相同则忽略；指纹缺失时退回版本号比较。升级/联动重启的网页端关闭帧 `reason=update`。共享标记写入失败只告警，不影响本实例更新 | P1 | 已完成 |
| REQ-UPD-027 | **仅托盘无 UI 版自动升级**（修订 REQ-UPD-009 / REQ-UPD-020 的「必须用户点击」口径，**仅限无 UI 变体**）：无 UI 版通常不会打开控制台、没人可点，因此查到新版本或收到强制推送后**自动开始下载**（`updater.Options.AutoUpdate`，`variant.NoUI` 时开启）；下载完成后沿用既有链路**自动安装**——有振铃/通话时挂起等待，**空闲后替换并重启**。下载/安装失败时下一轮站点检查允许重新通知并重试（去重键相同但 `phase=failed` 放行）。完整版保持「提示 → 用户点击下载 → 确认安装」不变 | P1 | 已完成 |

### 4.11 非功能需求（NFR）

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-NFR-001 | 构建产物覆盖五个平台组合：Windows x64 / x86（32 位）/ ARM64 与 Linux x64 / arm64。**Windows ARM64 固定为基础版**（该架构没有视频/Opus/AEC 三套静态库：G.711/G.722 + 音频设备 + 界面 + 信令 + WS，无视频与摄像头采集），其余四个为完整功能版（视频编解码、Opus、AEC/NS/AGC、DirectShow / V4L2 摄像头采集）。**Windows ARM64 产物的真机验证尚未做**（只完成编译验证与 PE 头检查，x64 Windows 跑不了 ARM64 程序，需在 ARM64 设备上验收） | P0 | 已完成 |
| REQ-NFR-002 | 空闲状态内存与 CPU 占用保持低位，不因长期挂机而增长 | P0 | 已完成 |
| REQ-NFR-003 | 网络抖动或短暂中断后可自动恢复，不导致进程退出 | P0 | 已完成 |
| REQ-NFR-004 | 长时间通话稳定不断线、不崩溃、无内存泄漏 | P1 | 待开发 |
| REQ-NFR-005 | WS 服务绑定 127.0.0.1，不对外网暴露 | P0 | 已完成 |
| REQ-NFR-006 | 单实例运行：重复启动时激活已有进程而非新开进程 | P1 | 已完成|
| REQ-NFR-007 | **多实例（沙箱槽位）**：用 `-instance N`（N=1–99）或 `sip://账号:密码@服务器:端口?instance=N` 再启动实例：**槽位 0 = 主实例**（原目录与行为完全不变）；**槽位 ≥1 使用独立数据目录** `<配置目录>/instances/N/`（配置、通话记录、通信录、日志、单实例锁各自一份，互不影响），首次启动生成**空白默认配置**并把 WS 端口起点设为 **8765 + 10×N**（槽位 1 → 8775、槽位 2 → 8785…，被占用仍自动 +1 并存入该实例自己的配置；之后以该实例配置里保存的端口为准，可在控制台配置页修改）。沙箱实例**不做系统级注册**（sip:// 协议与开机自启只由主实例负责，避免互相覆盖）；**没有配置开关**——槽位只能显式指定（不带参就是主实例，日常启动行为一字不变）；sip:// 拉起仍转发给**主实例**。用途：多端点联调/对比（如两个账号互相打视频） | P1 | 已完成 |
| REQ-NFR-008 | **macOS 平台产物**：darwin/arm64 与 darwin/amd64（Apple Silicon / Intel），完整版与仅托盘无 UI 版各一份；支持 `lipo` 合成 universal。**在 macOS 宿主上用 Apple clang 构建**（Fyne OpenGL 与 miniaudio CoreAudio 都要 CGO；Apple clang 可 `-arch` 跨编对侧架构，不需要第二台机器）。**固定为基础版**：G.711/G.722 + 音频设备 + 界面/托盘 + 信令 + WS，无视频（`internal/video/camera_other.go`：macOS 摄像头采集未实现）、无 Opus/AEC 静态库。运行要求 macOS 12+（`LSMinimumSystemVersion`）；未做 Apple 开发者签名/公证，首次打开需右键「打开」或 `xattr -cr` 去隔离属性。**窗口行为与 Windows/Linux 对齐**：通话面板吸附工作区右下角、悬浮置顶、不进 Mission Control/窗口切换器、拖动记忆位置（`internal/ui/topmost_darwin.go`，AppKit；坐标口径同为「主屏左上原点物理像素」） | P1 | 已完成 |
| REQ-NFR-009 | **健康看门狗（进程假死自动恢复）**：主进程启动后拉起同可执行文件的隐藏子进程（`-watchdog` 内部参数）持续监视——每 2 秒检查主进程线程数与 `127.0.0.1:<WS端口>/api/status` 回环健康检查；线程数 ≤2 或回环探测连续 3 次失败（约 6–20 秒）即判定假死，**强制结束主进程（TerminateProcess）并按原参数重启**。两次真机同款假死（2026-11-13、2026-12-12：线程数跌到 1、日志停摆、端口仍监听、crash.log 无内容）进程内自愈无从运行，只能进程外兜底。探测全部走本机（线程计数 + 回环），**与外部网络状态无关**；主进程正常退出时看门狗随之退出，重启后的新进程拉起自己的看门狗（不出现双看门狗）。Windows 实现（`internal/watchdog`），其他平台为空操作 | P0 | 已完成 |

### 4.12 视频（VIDEO）

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-VIDEO-001 | 支持发起与接收视频呼叫；视频编解码 h264 / h263 / vp8 / vp9（SDP 按优先级协商，本端 offer 的 PT 固定为 H264=99 / H263-1998=98 / VP8=100 / VP9=101）；音频编解码优先级 PCMA > PCMU > Opus；音频播放缓冲深度封顶（丢包补静音/对端突发不再累积成几秒延迟）；视频丢包后重置解包器并请求关键帧（不再花屏）；对端 offer 里 H264 只声明 `packetization-mode=0`（单 NAL）时**照常接受视频**——该参数只管对端自己怎么发，answer 的 fmtp 回对端声明的模式（早期直接跳过 H264 导致 200 OK 回 `m=video 0`，接听后两边都没画面） | P0 | 已完成 |
| REQ-VIDEO-002 | 配置页可选择摄像头（枚举系统设备），设置即时生效并保存；**视频总开关关闭时该选择不可用（置灰），但保留已选设备不被改写**（REQ-VIDEO-014） | P0 | 已完成 |
| REQ-VIDEO-003 | 主窗体呼叫按钮缩小，右侧新增视频呼叫按钮（仅图标无文字），点击发起视频呼叫：**视频窗口随即打开并显示本地回显**（不等对端接听）；**收到 183 早期媒体（含 m=video）即提前协商并启动视频引擎**——对端在早期媒体阶段就可能开始送画面，而且本端越早在该腿发东西，对端越早把发送目标切到我们的真实地址（实测把"接通后才出画面"从数秒压到亚秒级；早期阶段不因缺视频段而回收引擎，等 2xx 定案）；对端没有视频时自动关闭视频窗口与摄像头，本次通话退化为纯音频 | P0 | 已完成 |
| REQ-VIDEO-004 | 来电含视频时，来电弹窗在「接听」左侧显示「视频接听」按钮：点它打开摄像头双向视频；只点普通「接听」= **不接受视频**（answer 里 m=video 端口置 0，对端也不再发）；**自动接听**（SIP 头 answer-after 与自动接听开关）对视频呼叫等同「视频接听」——打开摄像头双向视频，摄像头被禁用/不可用时退化成 recvonly（只收不发） | P0 | 已完成 |
| REQ-VIDEO-005 | 摄像头支持「禁用」选项：禁用后**不采集、不显示本地画面**（来电照常显示「视频接听」，仍可查看对方视频，SDP 方向 recvonly）。**摄像头不可用（禁用/打不开）但本次通话要发视频时，发送一路低帧率占位画面**（320×240 静止深灰、5fps、每秒一个关键帧）——对端（实测 FreeSWITCH）只在**收到该腿有效媒体**之后才把发送目标切到实际源地址，本端不发则对端始终发往我们收不到的宣告地址（本机内网地址；出向端口还会被 NAT 改写），表现为"看不到对方画面、连视频窗口都不出现"；对端屏幕上是一块静止深灰（不是本端画面） | P0 | 已完成 |
| REQ-VIDEO-006 | 视频窗口「有内容才显示，不留空窗口」（本地回显算内容：视频呼叫一拨出就显示；纯音频通话与对端无视频时不显示）。**振铃期的两套口径**（用户要求）：本端不推流（摄像头禁用/不可用）时**振铃期不显示窗口**（早期媒体/回铃画面即使到了也不展示），接通后才显示对端画面；本端在推流时振铃期即显示窗口，但**里面只有本地回显**，对端画面接通后才放进来。窗口尺寸**按对方视频宽高等比放到固定上限 640×640 内的最大尺寸**（**不再按屏幕大小计算**，长边恒为 640；**比 640 小的流也放大到窗口**，小流不再开小窗），且**对端分辨率变化时重新适配**（首帧、通话中换分辨率/换流都会重设；尺寸没变时不重复定位窗口）；双击切换全屏；窗口**不置顶**、保留标题栏可拖动，摆在通话面板正上方且右边缘对齐；视频窗口左上角提供**远端画面旋转/水平镜像**按钮（旋转每次 +90°，**宽高随之互换、窗口尺寸跟着变**） | P0 | 已完成 |
| REQ-VIDEO-007 | 本地视频回显叠加在视频窗口**右上角**，占 1/3 宽高，带 2px 绿色描边；回显区右上角有开关按钮，点击**只关闭本地回显**（既不影响推送到远端、**也不影响网页订阅的本地画面**——只有"关闭视频"才两边都没有），再次点击恢复；摄像头打开失败时回显区仍显示（黑底）；回显区右上角另有两个按钮：**旋转**（每次 +90°，回显区宽高比随之互换）与**水平镜像**（自拍镜像）。**振铃期例外**：本端在推流且尚未接通时，本地回显**铺满整个窗口**（不画描边、不显示对端画面），接通后回显**缩回右上角小窗**、开始显示对端画面 | P0 | 已完成 |
| REQ-VIDEO-008 | 通话面板在扬声器左侧新增「关闭视频」开关：点击后不显示远端视频、不推送本地视频、视频窗口关闭（**画面清空，不留定格帧**）；再次点击恢复（纯本地动作，不发 SIP 信令）。**纯音频通话不显示该开关** | P0 | 已完成 |
| REQ-VIDEO-009 | 网页 SDK 订阅视频流：`video.subscribe` 按通道传参——**必定包含远端画面**（`remote` 缺省也有默认参数），本地画面可选（不传 `local` = 不订阅本地回显），两条通道各带各的 `maxWidth/maxHeight/fps/quality`（缺省 640×640 / 30fps / 质量 75，越界值钳制）；画面以 JPEG 逐帧经 **WS 二进制消息**推送（通道 + 序号 + JPEG）；**订阅后软电话自动关闭视频窗口**（**`keepWindow` 可选、默认 `false`**：传 `true` 则订阅后窗口**继续显示**，桌面与网页同时看；多连接按"任一订阅者没要求保持就隐藏"汇总），退订或连接断开后自动恢复。SDK 侧 `subscribeVideo` 直接收 `<video>` 元素并自行渲染（可选本地回显、可按通道给参、参数缺省取元素显示尺寸），页面不接触帧回调；关闭视频/挂断/退订自动把画面清成黑底；订阅后可**逐路旋转**（每次 +90°，宽高随之互换、`<video>` 的框跟着变）与**水平镜像**（`sub.rotate(channel)` / `sub.mirror(channel)`） | P1 | 已完成 |
| REQ-VIDEO-010 | 视频编码静态库（FFmpeg 解码 + libvpx/OpenH264 编码）由 scripts/build-video-libs.* 一次性生成并缓存；缺失时构建自动降级为无视频，音频功能不受影响 | P0 | 已完成 |
| REQ-VIDEO-011 | 测试页视频功能：拨号卡片增加「视频呼叫」；视频来电时通话控制卡显示「视频接听」；视频卡片提供最大宽/最大高/帧率/质量选择框、**订阅/取消订阅（合并为一个可切换的按钮）**、远端与本地两个 h5 video（角标显示分辨率/帧率/码率） | P1 | 已完成 |
| REQ-VIDEO-012 | 画面旋转/水平镜像：桌面视频窗口（远端、本地回显各一套按钮）与网页（`video.setTransform`）共用**同一份状态**，任一侧改动都广播 `video.transform`、另一侧按钮与画面随之同步；旋转每次 +90°（90°/270° 宽高互换，桌面窗口与网页 `<video>` 的框都跟着变）；**状态不随订阅/退订丢失**，网页断线重连后自动恢复订阅并沿用当前状态；`system.state` 带 `video` 字段供重连时对齐 | P1 | 已完成 |
| REQ-VIDEO-013 | 视频窗口标题栏功能开关：窗口内含「置顶」按钮（工具栏），点击置顶、再点取消（默认不置顶，用户手动开启；状态持久化，见 REQ-VIDEO-015，窗口重新显示时再次施加）；另含远端/本地各自的旋转与水平镜像按钮，未生效时深灰底、生效中蓝底 | P1 | 已完成 |
| REQ-VIDEO-014 | **「启用视频通话」总开关**（配置页「视频设备」卡片顶部、摄像头选择之上，**默认勾选**）：取消勾选后视频功能**整体隐藏**——配置页摄像头选择不可用（置灰）、主窗体视频呼叫按钮不显示、通话记录与通信录行内的视频呼叫按钮不显示、来电不显示「视频接听」按钮（也不上报视频）、**SDP 不含 m=video**（offer 不创建视频引擎；来电 offer 带视频也当纯音频处理，answer 只回 m=audio）、网页 `video.subscribe` / `call.dial{video:true}` / `call.answer{video:true}` 返回 `video_unsupported`，SDK 的 `subscribeVideo` Promise 失败。开关**立即生效并保存**（写入配置 `video.disabled`，**零值即启用**：旧配置无该字段、沙箱空白配置都保持启用）；本构建没有视频能力时该勾选框置灰不可点 | P0 | 已完成 |
| REQ-VIDEO-015 | **视频窗口锁定与显示状态持久化**：窗口工具栏新增**锁按钮**（默认**锁定**，锁定时窗口**既不能移动也不能用边框改大小**——标题栏拖动、标题栏双击最大化、系统菜单的移动/大小、Win+方向键与贴靠全部无效，**关闭与最小化照常可用**；锁的状态不持久化）；窗口位置持久化（`ui.videoWindow`，移动过则下次弹出固定原位，未移动过沿用「通话面板正上方、右边缘对齐」的默认摆放，默认摆放在尺寸变化时仍会重新对齐）。工具栏「**置顶**」与**本地回显**的旋转/水平镜像一并持久化（`ui.videoTopmost` / `ui.localPreviewRotation` / `ui.localPreviewMirror`，桌面按钮与网页 `video.setTransform` 任一侧改动都会落盘）；**远端画面的旋转/镜像不持久化**（每次启动归零）。Windows 用窗口过程子类化拦消息 + `WM_EXITSIZEMOVE` 记录用户拖动（32 位回退 `Get/SetWindowLongW`）；Linux/X11 客户端拦不住 WM 的移动，用「显示期间轮询位置，被挪走就挪回」（尺寸另用 `WM_NORMAL_HINTS` min=max 让 WM 拒绝缩放）兜底 | P1 | 已完成 |
| REQ-VIDEO-016 | **内置视频测试画面（彩条）**：摄像头列表里始终提供一项「内置测试画面（彩条）」（稳定 ID `builtin:test-pattern`），选中后由程序**本地生成**画面（上部八色彩条 + 底部指示带里一个每 2 秒扫过一遍的白色移动块——纯静止画面分不出"采集在出帧"和"链路卡死"），按配置的分辨率/帧率输出 I420，**不依赖任何摄像头硬件**：没插摄像头、设备被别的程序占用、虚拟摄像头格式不兼容时，仍能验证本地回显→编码→RTP 发送→对端解码整条链路；系统枚举摄像头失败时列表里仍保留这一项（失败记 WARN）。**配套修正**：摄像头**打不开/打开后不出帧**但本次通话要发视频时，占位画面在 2 秒宽限后自动接管发送（此前只覆盖"摄像头被禁用"，摄像头打不开时该腿一个视频包都不发，对端因未收到本端媒体而不锁定媒体地址，于是双方都看不到画面——见 REQ-VIDEO-005） | P1 | 已完成 |
| REQ-VIDEO-017 | **采集格式与分辨率回退（Windows/DirectShow）**：像素格式按 **NV12 → YUY2 → RGB24 → RGB32** 优先级协商，**RGB24/RGB32 自动转换 I420**（DirectShow 是 BGR 字节序，处理行尾填充与 `biHeight > 0` 的自下而上翻转）；配置的分辨率在设备能力里**优先精确匹配，没有就就近回退**（优先不小于请求的最小档，其次最大档）。**实际协商的格式与尺寸必须上报**给媒体层（`Format()` 与帧的 `W/H`），编码器按实际尺寸建（否则越界读会崩溃）；摄像头打开日志同时打印「实际」与「请求」。动机：OBS 这类虚拟摄像头常常只给 RGB 格式或与配置不同的固定尺寸档，旧实现只支持 NV12/YUY2 且要求尺寸精确相等，导致采集链路直接起不来（本地回显与远端都黑） | P0 | 已完成 |
| REQ-VIDEO-018 | **摄像头停帧时发送最后一帧真实画面**：摄像头出过帧但随后停帧（OBS 这类**静态虚拟摄像头只在画面变化时出帧**）时，占位循环优先重发**最后一帧真实采集画面**，而不是 320×240 深灰块（灰块会把真实画面覆盖掉）；编码器按该帧尺寸建、尺寸变化时重建（否则越界读崩溃）。只有本次通话一帧都没出过、或**摄像头被禁用**（用户本就不想让对方看到画面）时才发灰块。占位帧率仍 5fps、每秒一个关键帧；冻结帧由采集循环拷贝保存（编码器可能改写源缓冲） | P1 | 已完成 |

### 4.13 发布与版本（REL）

> 更新站点是独立的「软件更新中心」，其《应用发布规范 v1》定义了归档目录结构与元数据。
> 本仓库只负责产出符合规范的发布物并上传。

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-REL-001 | **版本号约定**：`internal/core/buildinfo.go` 的 `Version` 是唯一真相源（脚本只读不改，升版须人工确认）；开发构建由构建脚本注入 `-rc`（如 `1.0.5-rc`，非正式版），正式构建用 `SIP_PHONE_RELEASE=1` 注入基础版本号（如 `1.0.5`）；构建输出打印本次版本号 | P0 | 已完成 |
| REQ-REL-002 | **版本比较支持预发布**：`1.0.5-rc < 1.0.5`、`1.0.5-rc > 1.0.4`、`1.0.5-rc < 1.0.5-rc.1`（`-`/`_` 引入预发布标识且低于同号正式版，`+` 为构建元数据不参与比较）；无法解析的版本号一律放行。据此，正式版发布时数字相同的开发版（`-rc`）也能收到更新通知 | P0 | 已完成 |
| REQ-REL-003 | **一键发布脚本**（`scripts/release.sh`，Windows 用 `release.bat` 走 git-bash）：编译 → 按更新站点规范打包 → 上传；站点地址、应用 ID、上传令牌、归档目录放配置文件 `release/release.conf`（可用环境变量覆盖）；支持正式版/预发布版（`--pre`）、`--dry-run`、`--no-build`、标题/通道/强制更新等参数 | P0 | 已完成 |
| REQ-REL-004 | **发布物内容**符合站点规范：产物按 `<应用ID>-<平台>-<架构>[.exe]` 命名（**不含版本号**，同一平台的下载地址跨版本不变；平台/架构用规范 id，Windows 用 x64/x86/arm64、Linux 用 x64/arm64）；`release.json` 显式声明 channel/title/publishedAt/prerelease/mandatory 与每个产物的 file/name/kind/os/arch/sha256/size；`CHANGELOG.md` 取自根 changelog.md 的对应版本段（预发布版回落到底版本段）；`SHA256SUMS` 校验和清单；打包为 tar.gz 上传 | P0 | 已完成 |
| REQ-REL-005 | **应用级元数据走站点接口**（不直接操作归档目录）：`release/app.json` → `PUT /api/v1/apps/<应用ID>/metadata`（整份替换，字段须写全，`icon` 字段由图标接口维护）；`release/icon.svg` → `PUT /api/v1/apps/<应用ID>/icon`（类型按内容判定）。两个接口与上传同令牌（站点未配置 `UPLOAD_SECRET` 时返回 403），失败即中止本次发布并打印服务端错误 | P1 | 已完成 |
| REQ-REL-006 | **发布物新鲜度校验**：只发布本次构建之后写出的产物，跳过 dist/ 里上次构建留下的旧二进制并告警；缺失的平台（如 Windows 上无法产出 Linux 产物）显式列出并提示去对应平台构建；发布完成后核对站点 check 接口 | P1 | 已完成 |
| REQ-REL-007 | **macOS 打包**（`scripts/package-macos.sh`，须在 macOS 上跑）：把 dist/ 里的裸二进制打成 `.app`（结构与自安装一致：`Info.plist` + `AppIcon.icns` + `sip/sips` URL scheme + `LSUIElement`），再打成 DMG（内含「应用程序」快捷方式，拖入即安装）。`--arch universal` 用 `lipo` 合并 amd64 + arm64 两份二进制并**重新 ad-hoc 签名**（lipo 会让每个切片的签名失效，Apple Silicon 上签名无效的二进制无法执行）；`.app` 再整体 ad-hoc 签名（失败只提示）。默认打无 UI 版，`--variant both` 同时出完整版 | P1 | 已完成 |
| REQ-REL-008 | **GitHub Actions 的 macOS 构建验证**（`.github/workflows/build.yml`）：macOS runner（Apple Silicon）上 `go vet ./...`（涵盖 darwin 专有文件）→ `./build.sh --target darwin`（一次出 amd64 + arm64 两个变体）→ 关键包单测 → `--version` 冒烟 → `package-macos.sh --arch universal --variant both` 出两个 DMG → 校验 `lipo -info` / `plutil -lint` 并上传 artifact（保留 14 天）。Windows/Linux 产物仍走各自的构建机 | P1 | 已完成 |

### 4.14 通信录（CONTACT）

> 本地联系人（号码 / 名称 / 备注 / 常用），供界面查询与通话联动；界面见 REQ-UI-032~037，网页侧见 REQ-WS-015 / REQ-SDK-006。

| 编号 | 需求 | 优先级 | 状态 |
| --- | --- | --- | --- |
| REQ-CONTACT-001 | **存储**：本地 SQLite（配置目录 `contacts.db`，纯 Go 驱动，与通话记录分开、损坏互不影响），主键为**规范化号码**；写入走单 worker 串行队列，去重判断与写入在同一事务（并发导入不会写重）。导入按号码合并：已存在的只覆盖号码/名称/备注、**常用标志只增不减**（本地 or 导入） | P1 | 已完成 |
| REQ-CONTACT-002 | **号码规范化**：`sip:`/`sips:` 前缀、尖括号、`;user=phone` 参数、`@host` 主机部分、空格与 `-()[]_./` 分隔符统一归一（`2999` / `sip:2999@10.168.4.40:5060` / `+86 138-0000-0000` 各自一致），作为去重键与匹配键；**已知限制**：不做国码归并（`+86138…` 与 `138…` 视为两个号码） | P1 | 已完成 |
| REQ-CONTACT-003 | **内存快照**：启动时载入全量联系人到内存（号码 → 条目 + 按号码排序的全量列表），界面逐行查找与 WS 事件负载都读内存（O(1) 且不阻塞）；每次写操作（增删改、批量设常用、导入、清空）在 core 内**串行**地"写存储 + 重建快照"，多写入方（界面 + 多个网页连接）不会互相覆盖快照 | P1 | 已完成 |
| REQ-CONTACT-004 | **网页一键导入导出的 HTTP 接口**（SDK 的默认路径）：`GET /api/contacts.csv`（导出，带 `Content-Disposition` 文件名与 `X-Contact-Count` 条数头）与 `POST /api/contacts/import`（请求体就是 CSV 文本，返回 `{added,updated,skipped,total}`，上限 8MB）。走 HTTP 而不是 WS 是因为**不受单条 WS 消息大小限制**，浏览器也能直接流式下载/上传；两个端点同样只接受回环来源。WS 的 `contact.export`/`contact.import` 仍保留给需要走 WS 的客户端 | P1 | 已完成 |
| REQ-CONTACT-005 | **通信录的 JSON REST 接口**：`GET /api/contacts` 返回 `{count, contacts:[{number,name,note,starred}]}`；`POST /api/contacts` 接收**裸数组或带 contacts 字段的对象**（导出→改→导入可直接回灌），返回 `{added,updated,skipped,total}`，JSON 错误返回 400。合并语义与 CSV 导入完全一致（按号码去重、只覆盖号码/名称/备注、**常用标志只增不减**）。给网页用：XHR/fetch 直接收发结构化数据，不用自己解析 CSV。同样只接受回环来源，请求体上限 8MB | P1 | 已完成 |

---

## 5. 技术栈与约束

> 2026-09-27 调研核实后拍板（详见调研结论）：

| 项 | 决策 | 说明 |
| --- | --- | --- |
| GUI 框架 | **Fyne v2.8.1** | 内置托盘/置顶/通知，fyne-cross 出四平台包；中文开箱可用（2.5+ 系统字体回退）；托盘单击唤出（无原生双击） |
| SIP 协议栈 | **emiago/sipgo v1.6.0** | BSD-2，活跃维护；REGISTER/INVITE/Digest(MD5+SHA-256)/UDP/TCP/TLS |
| RTP / SDP / RTCP | **pion**（rtp / sdp/v3 / rtcp） | MIT，纯 Go |
| G.711 编解码 | **zaf/g711 v1.4.0** | 纯 Go 零依赖 |
| Opus 编解码 | **libopus**（cgo 静态库） | 参考实现，`-tags audio`；库由 scripts/build-audio-libs.* 生成到 third_party/audio/<目标>，缺失则降级为无 Opus（SDP 不宣告） |
| 音频设备层 | **malgo v0.11.26**（miniaudio） | 唯一全双工+枚举成熟方案；需 CGO；`-tags noaudio` 可切空后端 |
| 交叉编译 | CGO + MinGW（本机）/ Docker（Linux arm64）/ llvm-mingw（win arm64） | **出包按现状（不做 CI 矩阵）**：发布用的最终产物统一在 **Linux 机器上跑 `build.sh` 交叉编译**（一次产出全部 5 个平台）；Windows 上的 `build.bat` 仅供本机开发自测 |
| WS 库 | **coder/websocket** | 已选，ISC，活跃维护 |
| sip:// 注册 | 自研：Windows HKCU 注册表（ProgID+Capabilities+UserChoice）/ Linux .desktop + mimeapps.list | 无现成库，已实现 |

## 6. 1.0.0 交付范围

> 定版口径：**实现 P0 需求**。

**纳入 1.0.0**：

- 账户注册（UDP / TCP + Digest），注册状态与自动续注册
- 呼叫：呼出、呼入、振铃、接听、拒接、挂断、静音、失败提示
- 媒体：PCMA / PCMU 全双工，麦克风与扬声器选择，SDP 协商，抖动缓冲
- 界面：托盘常驻、双击唤出主界面（拨号 + 配置）、来电置顶振铃窗口、通话置顶面板、中文界面
- WS 接口：拨号 / 接听 / 挂断 / 拒接控制，振铃 / 建立 / 挂断 / 注册状态事件，CORS
- sip:// 协议：注册协议、解析注册信息、写入配置并启动注册
- JS SDK + 测试页面：随发布物分发，网页拨号 / 接听 / 挂断演示
- 日志：分级写文件、SIP 信令记录、滚动、脱敏
- 构建：Windows / Linux × x86_64 / arm64

**排除项（后续版本）**：TLS(SIPS)、AEC/NS/AGC、SRTP、录音、长时间通话稳定性等 P1/P2 条目。

> 其中多数已在此后版本交付：视频（1.0.3）、Opus（1.0.4）、DTMF（1.0.6）、注册看护与未接来电通知（1.0.7）、通话记录（1.0.8）、通信录（1.0.9）、音量控制与自动更新自检（1.0.10）、多实例沙箱（1.0.11）、G.722 宽频与视频总开关（1.0.12）、**TLS(SIPS) 信令传输（1.0.13）**；WS 状态查询、多客户端广播、单实例、TS 类型声明自 1.0.0 起即已交付。1.0.14 交付了 AEC/NS/AGC（REQ-MEDIA-007）与 SRTP（REQ-MEDIA-009）——**当前仍待开发的只剩两项**：长时间通话稳定性（REQ-NFR-004，P1）与通话录音（REQ-MEDIA-010，P2）。

**架构约束**：虽然本期不实现，但 1.0.0 的代码结构不得妨碍后续引入：

- 编解码、音频前后处理需设计为可插拔
- 通话事件出口（WS 事件推送）需独立成层，便于后续扩展其他出口
- 配置模块需支持 sip:// 拉起的运行时写入

## 7. 待确认事项

1. ~~GUI 框架选型~~ —— 已决策：Fyne v2.8.1（见第 5 节；托盘/置顶/中文开箱可用，四平台产物已验证）。
2. ~~音频设备层选型与 CGO 取舍~~ —— 已决策：CGO + malgo（miniaudio），交叉编译方案与工具链见第 5 节与 CLAUDE.md。
3. ~~WS 服务端口约定与 token 获取方式~~ —— 已决策：固定端口 8765（配置文件可改）；控制台页面由软电话本地 HTTP 服务提供（开箱即用）。（原决策中的 token 方案后续已取消，见 REQ-WS-012；1.0.15 起可选「允许远程连接」放开到 0.0.0.0，见 REQ-WS-005 修订）
4. ~~控制台页面的部署方式~~ —— 已决策：内嵌进二进制，随发布物分发。

## 8. 变更记录

需求条目的增删改同步登记在 [changelog.md](../changelog.md)。
