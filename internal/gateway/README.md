# gateway — L4B-1 Resumable EventBus + Device Gateway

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

## 6. 明确未实现

以下能力不属于 L4B-1，后续任务继续实现：

- Bot Gateway 10 平台适配器与真实外部平台连接；
- Collab Room WS / Awareness 与 Rust `lobe-collab` 代理；
- 真实设备 Shell/PTY/文件进程管理（由设备客户端负责；本仓库测试使用 fake WS/gRPC 设备）；
- 真实 TLS 证书终止、外部 OTel exporter、Prometheus 指标；
- 浏览器 Session/OIDC 的 HTTP 登录/授权/Token 交换路由（`lobe-core` 的登录面仍保持原状）。
