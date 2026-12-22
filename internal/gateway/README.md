# gateway — Resumable EventBus + Device Gateway + Bot Gateway + Collab Room

本目录实现规格 §6.6 中 `lobe-gateway` 的首批能力：可断线续传的 Redis Streams
事件总线、WebSocket/gRPC 设备隧道、设备注册与权限校验、Shell/PTY/Git/文件转发及
本地模型 LLM Relay。真实设备进程仍由 CLI/Desktop 客户端执行；本进程只维护连接、
认证、路由与持久化状态。

## 1. 包边界

| 包 | 职责 |
| --- | --- |
| `assembly` | 配置、PostgreSQL/Redis 初始化、authn/eventbus/device/relay 组合、HTTP+gRPC 服务与优雅停机 |
| `eventbus` | Redis Streams 消费循环、按 stream 扇出、历史补帧、心跳、慢消费者隔离、SSE/WS 输出 |
| `device` | 双向认证隧道（WS + gRPC）、在线 socket 注册/反注册、票据、通用 RPC 与设备控制 HTTP API |
| `auth` | 复用 `internal/edge/authn` 的 HTTP 认证接线、身份域 SQL 适配器、内部令牌与 Webhook 验签注册 |
| `llmrelay` | `/llm-relay/:callId/payload` 与 `/llm-relay/:callId/chunks` HTTP 处理器 |
| `bot` | 统一 `BotAdapter` 与 10 大平台适配器、Manager goroutine 托管、webhook HTTP 路由、SQL provider resolver、内部 gRPC sink/control service（L4B-2） |
| `collab` | Collab Room WS hub：在线房间/用户、Awareness 广播、增量二进制更新端口、定时持久化 ticker、WorkerService gRPC merger（L4B-2） |
| `mcpbridge` | MCP stdio/cloud/设备隧道桥接与远程工具握手（复用 L3 `mcp.Client`，L4B-2） |
| `tools` | Tier 2/3 的 Runner HTTP / DeviceRelay / HTTP+SSRF 真实端口、动态审批与 parked ticket 基础（L4B-2） |

相关 Redis 传输/业务存储位于：

- `internal/platform/redis/eventstream`：`INCR` 分配 `seq_id`，Stream entry ID 固定为
  `<seq_id>-0`，保留 `stream_id/seq_id/emitted_at/event_type/payload_json`；
- `internal/platform/redis/llmrelay`：基线兼容的 `llm_relay:*` keyspace、首客户端 claim、
  单调用字节上限、取消标记与有序 Stream；
- `internal/platform/redis/client.go`：`XADD/XRange/XRevRange/XReadBlock/Ping` 传输原语。

## 2. 事件总线契约

### 2.1 线协议

每个事件都序列化为 `lobehub.common.v1.StreamEnvelope` JSON（字段使用 protobuf
snake_case）：

```json
{
  "stream_id": "conversation:123",
  "seq_id": 42,
  "emitted_at": "2026-12-22T06:00:00Z",
  "event": {
    "type": "text_delta",
    "payload_json": "{\"text\":\"hello\"}"
  }
}
```

- 心跳使用同一 envelope 的 `heartbeat.last_seq_id`；
- 终止错误使用 `error.code` / `error.message`；
- 服务端新增通用 `StreamEvent` oneof field，业务 payload 保持不透明 JSON，避免共同层
  耦合到单个领域类型。

### 2.2 HTTP 面

| 方法与路径 | 说明 |
| --- | --- |
| `GET /events/{streamID}` | SSE；`last_seq_id=<uint64>` 或 `Last-Event-ID` 指定补帧起点 |
| `GET /events/{streamID}/ws` | WebSocket；查询参数 `last_seq_id` |
| `GET /events/ws?stream_id=...&last_seq_id=...` | WebSocket 的兼容入口 |

SSE 使用 `id: <seq_id>`、`event: stream`、`data: <StreamEnvelope JSON>`，并定时发送
`event: heartbeat`。客户端断线后携带最后收到的 `last_seq_id` 重连即可补齐缺失帧。

Hub 为每个活跃 stream 只启动一个 `XREAD BLOCK` reader，订阅者各自拥有有界队列。
某个队列满时只断开该订阅者（`SLOW_CONSUMER`），客户端从最后持久化 `seq_id` 重连，
不会阻塞其他订阅者或 Redis reader。订阅过程中先从当前 tail 启动 live reader，再读取
`ReadAfter(last_seq_id)`，因此补帧与实时事件之间无空洞；两段重叠由客户端按 `seq_id`
去重即可。

### 2.3 授权

`StreamAuthorizer` 只接受以下两类流：

- 个人流：`meta.owner_user_id == actor.user_id`；
- 工作区流：`actor.workspace_id == meta.workspace_id`，并通过
  `authn.WorkspaceAccessPort.HasActiveWorkspaceMembership` 再次校验活跃成员。

元数据缺失或作用域不匹配均返回 403。HTTP 认证由 `gateway/auth` 统一完成。

## 3. Device Gateway 契约

### 3.1 连接与认证

WS 端点为 `GET /ws?deviceId=...&userId=...&workspaceId=...&connectionId=...`。
连接后的第一帧必须是：

```json
{
  "type": "auth",
  "token": "<api-key|jwt|ticket>",
  "tokenType": "apiKey|jwt|ticket",
  "capabilities": {}
}
```

认证成功回复 `{"type":"auth_success"}`，失败回复
`{"type":"auth_failed","reason":"..."}` 并关闭连接。Token 不进入 URL。支持的凭证均
复用或组合既有能力：

- `apiKey`：`authn.APIKeyVerifier`；
- `jwt`：`authn.ManagedDeviceVerifier`、设备 purpose JWT（`workspace-device-connect` /
  `tunnel-access` / `device-exec` / `managed-device`）或 OIDC 用户令牌；
- `ticket`：`platform/redis/manageddeviceticket` 的一次性票据，绑定设备与个人/工作区主体。

连接参数与 token 主体必须一致；工作区连接不能冒充个人连接，设备 ID 必须匹配。连接注册后
可接收 `heartbeat` 并回复 `heartbeat_ack`，也支持通用 `rpc_request` / `rpc_response`。

gRPC 使用新增契约：

```proto
service DeviceGatewayService {
  rpc Tunnel(stream TunnelRequest) returns (stream TunnelResponse);
}
```

gRPC 第一帧 `payload` 是同一 JSON auth frame，并需带 `deviceId`、`connectionId` 与作用域
参数；后续帧 `payload` 与 WS JSON frame 完全一致。

### 3.2 在线注册、替换与反注册

`Registry` 按主体、`deviceId`、`connectionId` 管理连接：

- 同一 `connectionId` 重连时关闭旧连接并替换；
- 同一设备可同时存在 `desktop` / `cli` 等多个 channel；
- 查找按 `channel` / `clientKinds` 过滤，否则选择最新连接；
- 读循环结束、写队列溢出、认证失败、进程优雅停机都会触发反注册并清理 pending RPC。

### 3.3 设备控制 HTTP API

以下接口只接受已验证的调用者；用户与工作区身份来自认证上下文，不从请求体读取。
每次转发前复用 `integration/app.DeviceService.CheckDeviceExecAccess` 校验个人所有权、
工作区管理者或 `device_exec_grants` 有效授权。

| 方法与路径 | 转发方法 |
| --- | --- |
| `GET/POST /api/device/status` | 在线设备数/在线标记 |
| `GET/POST /api/device/devices` | 在线设备与 channel 列表 |
| `POST /api/device/tickets` | 签发 60 秒一次性设备票据 |
| `POST /api/device/exec` | `runCommand`（Shell） |
| `POST /api/device/pty` | `createTerminalSession` |
| `POST /api/device/pty/{id}/input` | `writeTerminal` |
| `POST /api/device/pty/{id}/resize` | `resizeTerminal` |
| `GET /api/device/pty/{id}?cursor=...` | `readTerminal` |
| `GET /api/device/pty/{id}/stream`（WS） | 轮询 `readTerminal` 流式输出并把输入转发给 `writeTerminal` |
| `DELETE /api/device/pty/{id}` | `closeTerminal` |
| `POST /api/device/git/read` | Git 只读方法白名单（branch/worktree/status/diff 等） |
| `POST /api/device/git/write` | Git 写入方法白名单（checkout/rename/pull/push/revert 等） |
| `POST /api/device/files` | 项目文件读/写方法白名单 |

未知方法、越界白名单或缺失参数返回 400；离线/断连返回 503；权限失败返回 403。

## 4. 本地模型 LLM Relay

| 方法与路径 | 说明 |
| --- | --- |
| `GET /llm-relay/{callId}/payload` | 使用 `x-llm-relay-lease` 验证调用所有权后返回请求体 |
| `POST /llm-relay/{callId}/chunks` | 校验 lease、首客户端 `SET NX` claim、总字节上限并写入 Stream |
| `GET/POST /api/agent/llm-relay/{callId}/payload|chunks` | 基线路径兼容入口 |

Redis key 与 Node 基线一致：`llm_relay:{open,payload,lease,bytes,cancel,stream}:<callId>`。
单批上限 256 KiB，单调用上限 16 MiB，Stream 保留约 5000 条，密钥在调用结束后额外保留
60 秒。关闭调用返回 410，重复 claim 返回 409，超限返回 413。

## 5. 认证、SQL 与 Webhook 接线

`internal/gateway/auth` 不重新实现校验算法：

- Browser Session：`SessionStore` 适配 `identity/store.AuthSessionStore.FindByToken`；
- OIDC 用户状态：`ActiveUsers` 适配 `identity/store.UserProfileStore`，ban 语义复用
  `authn.UserStatus.IsActive`；
- API Key：`authn/store.APIKeyStore` + `WorkspaceAccess`；
- OIDC JWT：`authn.OIDCVerifier` + `JWKSOIDCValidator`，仅在 `ENABLE_OIDC=1` 时启用；
- 内部令牌：`authn.InternalCallVerifier` + KeyVaults `X-lobe-chat-auth` 解密；
- Webhook：按平台装配既有 `authn` 验签器，未知平台默认拒绝。

HTTP 请求按凭证类型进入既有 `authn.Authenticator` 的 TRPC / RouteHandler / OpenAPI 通道；
管理 API 同时接受已配置的内部服务器调用令牌。

## 6. L4B-1 阶段未实现（L4B-2 已补 Bot/Collab/MCP/Tier2 端口，仍不实现真实外部平台）

以下能力不属于 L4B-1，其中 Bot/Collab/MCP 端口/外部工具端口已由 L4B-2 补齐（见 §7–§10），真实外部平台连接仍不实现：

- 真实外部平台连接；
- 真实设备 Shell/PTY/文件进程管理（由设备客户端负责；本仓库测试使用 fake WS/gRPC 设备）；
- 真实 TLS 证书终止、外部 OTel exporter、Prometheus 指标；
- 浏览器 Session/OIDC 的 HTTP 登录/授权/Token 交换路由（`lobe-core` 的登录面仍保持原状）。

## 7. Bot Gateway（L4B-2）

`internal/gateway/bot` 定义统一 `BotAdapter` 接口（`Platform` / `Connect` / `VerifyWebhook` / `ParseInbound` / `SendReply` / `StreamUpdate` / `Close`），
覆盖 spec §6.6 的 10 大平台：`discord`、`slack`、`telegram`、`feishu`、`dingtalk`、`wechat`、`wecom`、`qq`、`line`、`imessage`。

- **验签**：直接复用 `internal/edge/authn` 的既有平台验签器（Discord/Slack/Telegram/Feishu/DingTalk/WeCom/WeChat/QQ/Line），
  iMessage 使用 query `secret` 常量时间比较；无效签名一律返回 `ErrVerification`，由 HTTP 层映射 401。
- **入站解析**：各适配器解析平台原生 payload（交互/消息/事件包裹、飞书/钉钉/企微/QQ/微信/Line/BlueBubbles 等），
  统一映射为 `InboundMessage`（platform/application/tenant/message/chat/thread/user/text/isDirect/mentionsBot/attachments/raw）。
- **出站与流式更新**：`SendReply` / `StreamUpdate` 通过可覆盖 `APIBaseURL` 的平台 HTTP API 发送；支持编辑的平台（Discord/Slack/Telegram/Feishu）
  走编辑接口，不支持编辑的平台（DingTalk/WeChat/WeCom/QQ/Line/iMessage）按基线降级为新消息并返回 `Updated=false`。
- **本地 fake 平台**：测试用 `httptest.Server` 模拟每个平台的 API、验签头、消息请求/响应，不连接真实平台。
- **Goroutine 托管与优雅停机**：`Manager` 为每个 adapter 启动一个受控 goroutine，`Connect` 失败按 backoff 重试，
  `Close(ctx)` 取消上下文、等待全部 goroutine 退出并调用 `Close`；manager 关闭后 `Register` 返回 `ErrClosed`。
- **Webhook 路由**：`POST /api/agent/webhooks/{platform}/{appID}`（兼容 `POST /api/agent/webhooks/{platform}`），
  成功解析后经 `InboundSink` 投递；Slack `url_verification`、Feishu `challenge`、QQ `op=13`、Discord `type=1` 直接返回平台要求的 challenge/ping 响应。
- **SQL Resolver**：`bot.NewSQLResolver` 复用 integration 域新增的 runtime 查询
  （`FindEnabledRuntimeByPlatform*` / `FindRuntimeByTenant`），用 KeyVaults gatekeeper 解密 credentials 后构造 adapter 配置；
  未配置/未知 provider 返回 404，解密/DB 失败 fail closed。
- **内部 gRPC**：
  - `proto/lobehub/gateway/v1/gateway.proto` 新增 `BotInboundService.DeliverInbound`（由 lobe-core 实现，gateway 作为客户端投递入站消息，使用 `LOBE_GATEWAY_CORE_GRPC_ADDR` 配置）；
  - 新增 `BotGatewayService.SendReply` / `StreamUpdate`（由 gateway 实现，lobe-core 调用它按 adapter 路由回复/流式更新），并随 `RegisterGRPC` 挂载到 gateway gRPC server。

## 8. Collab Room WS（L4B-2）

`internal/gateway/collab` 提供 Collab Room WS 代理：

- **路由**：`GET /api/collab/ws/{documentID}`（兼容 `GET /ws/collab/{documentID}`），在线房间列表 `GET /api/collab/rooms`。
- **认证/授权**：WS 升级前调用 gateway HTTP 认证（API key/session/OIDC/internal）得到 actor，再由 `DocumentAuthorizer`
  复用 `knowledge/wiring.PageAccessResolver`（基线 `resolvePageAccess`）判定 `view`/`edit`；未认证 401、无权限 403、写权限只允许 `edit`。
- **协议**：
  - 文本 JSON：`welcome`（clientId/seq/users/baseUpdate）、`presence`、`awareness`（room 内广播给其他成员）、`update_ack`、`pong`、`error`；
  - 二进制帧：`[version=1][kind=1 update payload]` 客户端增量 Yjs 更新；服务端广播 `[1][1][merged update]` 给其他成员；
  - Room 维护在线用户、Awareness map、base state update/snapshot、seq，最后一个用户离开后销毁房间。
- **Merger 端口**：`Merger` 接口 + `WorkerMerger` 适配器，经 `internal/platform/workerclient` 调用现有 Rust `lobe-worker` gRPC
  `CreateCollabDocument`（首次空房间 bootstrap）与 `ApplyCollabUpdates`（增量合并）；gateway 不实现 yrs/CRDT。
- **定时持久化端口**：`Persister` 接口 + 定时 ticker（`PersistDirty` / `WithPersistInterval`）；测试用 fake 断言 snapshot
  （documentId/update/stateVector/users/timestamp）。真实 PG 投影留给后续装配。
- **生命周期**：`Hub.Close` 取消 ticker、关闭全部 WS 连接并等待 handler/persister goroutine 退出；测试覆盖在线/广播/增量/只读拒绝/合并失败/关闭。

## 9. MCP stdio/cloud/设备隧道桥接（L4B-2）

`internal/gateway/mcpbridge` 不重复实现 MCP 协议，复用 `internal/domain/integration/mcp` 的 `Client` / `Transport` / `NewStdioTransport` /
`NewStreamableHTTPTransport` / `NewSSETransport`：

- `DeviceTunnelRelay` 实现 L3 预留的 `mcp.DeviceStdioRelay`：经设备隧道 RPC `mcp.stdio.open/read/write/close` 提供双工 stdio 流；
  `RegistryCaller` 使用 L4B-1 `device.Registry.Find` + `Connection.Call`。测试用 fake device caller 跑完整 MCP stdio 握手。
- `Handshake` 支持 `http`（Streamable HTTP/SSE）、`cloud`（`CloudResolver` 解析 endpoint/header）、`stdio`（设备隧道）三种连接，
  统一走 MCP `Initialize` + `ListAllTools` 返回 era/protocol/serverInfo/capabilities/instructions/tools。
- HTTP/cloud 端点强制经过 `platform/ssrf` URL 校验与 SSRF-safe HTTP client；默认策略拒绝 loopback/private，测试用 `AllowPrivateIP`+`AllowPrefixes` 放行本地 fake MCP server。

## 10. Tier 2/3 工具真实端口（L4B-2）

`internal/gateway/tools` 基于 L3 `internal/domain/integration/tools` 的 11 个 Tier 2/3 工具契约装配真实端口（不改工具 manifest/schema）：

- **RunnerPort（HTTP）**：`HTTPRunner` 按 `RunnerEndpoint` 配置调用外部 runner `POST /run`、`/resume`、`/cancel`；
  无 endpoint 时 fail closed `ErrUnavailable`。响应 `parked`/`waiting` 时创建或更新 `Ticket`（含 scope/payload/expiry），并透传 `ParkedState`。
  可用 `LOBE_GATEWAY_RUNNER_URL` 配置默认 runner endpoint。
- **DeviceRelayPort**：`DeviceRelay` 通过 `DeviceCaller`/`RegistryDeviceCaller`（L4B-1设备隧道）路由 remote-device / local-system / browser；
  离线/断连返回 parked ticket（`Kind=device_call`），`Resume` 重新派发，`Cancel` 标记取消；`listOnlineDevices` 走 `device.Registry.List`。
- **HTTPPort + SSRFGuard**：`NewHTTPDeps` 复用 `platform/ssrf` 与 `tools.NewHTTPClientPortWithLimit`；web-browsing crawl 在发请求前校验 URL，
  SSRF 拒绝映射 `permission_denied` 且不触达目标。
- **动态审批**：`ApprovalResolver` 接口 + `Service.Execute`；静态 `InterventionPolicy` 需审批时执行动态 resolver：
  `approved` 放行、`denied` 返回 `intervention_required`、`pending` 创建 `Kind=approval` parked ticket；`Service.DecideApproval` 记录批准/拒绝并执行/取消原调用。
- **Parked ticket 基础**：`MemoryTicketStore`（TTL、scope 可见性、跨 scope 隐藏、过期返回 `timed_out`）；Runner/Device/Approval ticket 均可通过
  `Service.Resume` / `Service.Cancel` / `Service.DecideApproval` 驱动，所有未配置或未知依赖保持 fail-closed。

## 11. 配置与测试（L4B-2 补充）

新增环境变量：

| 变量 | 说明 |
| --- | --- |
| `LOBE_GATEWAY_CORE_GRPC_ADDR` | 可选的 lobe-core 内部 gRPC 地址；配置后 bot 入站消息经 `BotInboundService.DeliverInbound` 投递，未配置时入站投递 fail-closed |
| `LOBE_GATEWAY_RUNNER_URL` | 可选的 Tier 2/3 默认 HTTP runner 基地址；未配置时需在 `BundleConfig.Runner.Endpoints` 注入或调用 fail-closed |

本地测试（不依赖外网/真实平台/真实 yrs）：

```bash
go test -p 1 -count=1 ./internal/gateway/...
```

覆盖：10 平台验签/入站解析/回复/流式更新与自动探测；supervisor 重试与优雅停机；webhook challenge/路由与真实 gRPC sink/control；
Collab 房间在线/用户列表/Awareness 广播/二进制增量/merger 失败/只读拒绝/定时持久化/真实 WorkerService gRPC adapter；
MCP HTTP/cloud/SSRF/设备 stdio 握手与隧道方法；Tier2/3 runner parked/resume/cancel/expiry、动态审批 pending/decide/deny/approved、
device relay parked/resume/cancel、web-browsing HTTP/SSRF 拒绝与未配置 runner fail-closed。

### 仍未实现（L4B-2 范围外）

- 真实外部 IM 平台连接/Webhook 公网注册/OAuth/真实消息收发；所有测试使用本地 `httptest` fake 平台；
- WeCom/DingTalk/QQ/Line 等平台真实长连接（WS/Stream）客户端与重连；本任务仅提供 adapter 接口、payload 解析与 fake HTTP 平台路由；
- 真实 yrs/CRDT 合并与 Collab 房间 PG 落盘（已定义 gRPC merger 端口与持久化端口，测试用 fake；真实 PG 投影后续装配）；
- 真实 device PTY/stdio 进程管理（设备端负责；gateway 仅转发隧道 RPC）；
- 真实 MCP OAuth/云账户解析与交互式 UI（复用 L3 MCP client 与 SSRF-safe transport；CloudResolver 为注入端口）；
- 真实外部 Runner 容器/Playwright/云 sandbox 进程（gateway 只实现 HTTP runner 契约端口）；
- 部署管理员 RBAC / 跨进程 parked ticket 存储（当前为进程内 TTL store 与既有 ActorContext 认证门）。
