# L4B-1 交付报告：`lobe-gateway` Resumable EventBus + Device Gateway

## 1. 基线与隔离

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 SHA：`ac62162bbcece41dc91af195def6f13f3b5bdafc`
  （`📝 docs(integration): record Layer 3 batch 17 integration and gates (LOBE-835)`）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-l4b-gateway-eventbus-aw`
- 本任务分支：`refactor/native-layer4-gateway-eventbus-aw`
- 实现提交 SHA：`98d2b493d386560d86838e3bc23ca4eb982da231`
  （`✨ feat(gateway): add resumable event bus and device gateway (LOBE-841)`）
- 主 checkout `/home/hardy/Workspace/LobeHub/lobehub` 未改动；未 push。

## 2. 交付范围

### 2.1 可运行装配

- `cmd/lobe-gateway`：配置加载、结构化日志、HTTP/gRPC 双监听、`SIGINT`/`SIGTERM`
  优雅停机；
- `internal/gateway/assembly`：
  - 必填 `DATABASE_URL` / `REDIS_URL` / `KEY_VAULTS_SECRET`；
  - HTTP 默认 `:8788`，gRPC 默认 `:8789`；
  - `/healthz` 存活检查、`/readyz` PostgreSQL + Redis 就绪检查；
  - 停机时先关闭事件 hub 与所有设备连接，再在超时内停止 HTTP/gRPC，最后释放
    PostgreSQL/Redis。

### 2.2 Resumable EventBus

- `proto/lobehub/common/v1/common.proto` 扩展 `StreamEnvelope`，增加通用
  `StreamEvent { type, payload_json }` oneof；
- `internal/platform/redis/eventstream`：
  - `INCR` 分配单调 `seq_id`；
  - Redis Stream entry ID 固定为 `<seq_id>-0`；
  - 保存 `stream_id/seq_id/emitted_at/event_type/payload_json` 与流归属元数据；
- `internal/gateway/eventbus`：
  - Redis Streams `XREAD BLOCK` reader + 每 stream 一个 fan-out hub；
  - 每个订阅者有界队列，队列满只断开该订阅者（`SLOW_CONSUMER`），其他订阅者不受影响；
  - 订阅先启动当前 tail reader，再执行 `ReadAfter(last_seq_id)`，补帧与实时流无空洞；
  - 支持 SSE 与 WS、`last_seq_id` / `Last-Event-ID`、心跳、断线重连补帧；
  - 个人流按 owner 校验，工作区流按 workspace 与
    `authn.WorkspaceAccessPort` 活跃成员校验。

### 2.3 Device Gateway

- WS `GET /ws` 与 gRPC
  `lobehub.gateway.v1.DeviceGatewayService/Tunnel` 共用同一 JSON 消息核心；
- 第一帧 `auth` 支持 API Key、Managed Device JWT、设备 purpose JWT、OIDC 用户令牌与
  一次性设备票据；连接参数与 token 主体必须一致；
- `Registry` 维护在线 socket，支持同 `connectionId` 替换、同设备多 channel、
  channel/clientKinds 路由、断连/停机反注册与 pending RPC 唤醒；
- 设备控制 API（调用者身份全部来自验证后的认证上下文）：
  - `GET/POST /api/device/status`
  - `GET/POST /api/device/devices`
  - `POST /api/device/tickets`
  - `POST /api/device/exec`
  - `POST /api/device/pty`、`.../input`、`.../resize`、`GET ...`、`GET .../stream`、`DELETE ...`
  - `POST /api/device/git/read`、`POST /api/device/git/write`
  - `POST /api/device/files`
- 每次设备操作复用
  `integration/app.DeviceService.CheckDeviceExecAccess` 做个人所有权、workspace 管理者与
  `device_exec_grants` 授权判断；
- 本地模型 LLM Relay：
  - `GET /llm-relay/{callId}/payload`
  - `POST /llm-relay/{callId}/chunks`
  - 兼容基线 `/api/agent/llm-relay/{callId}/{payload|chunks}`；
  - 复用 `authn.LLMRelayLeaseVerifier`，保持基线 `llm_relay:*` keyspace、首客户端 claim、
    256 KiB batch / 16 MiB call 上限、取消标记与 5000 条 Stream 保留。

### 2.4 认证 / SQL / Webhook 接线

`internal/gateway/auth` 只做适配与组合，不重复实现规则：

- Browser Session：复用 `identity/store.AuthSessionStore.FindByToken`；
- OIDC 用户状态：复用 `identity/store.UserProfileStore` + `authn.UserStatus.IsActive`；
- API Key / workspace：复用 `authn/store.APIKeyStore` 与 `WorkspaceAccess`；
- OIDC JWT：`authn.OIDCVerifier` + `JWKSOIDCValidator`，仅 `ENABLE_OIDC=1` 时启用；
- 内部令牌：`authn.InternalCallVerifier` + KeyVaults `X-lobe-chat-auth` 解密；
- Webhook：按平台注册既有 `authn` 验签器，未配置平台默认拒绝；`Runtime.VerifyWebhook`
  作为后续 Bot Gateway 的接线入口。

## 3. 契约与端口映射

| 协议 / 路径 | 映射 |
| --- | --- |
| `GET /events/{streamID}` | SSE `StreamEnvelope`（事件/心跳/错误），支持 `last_seq_id`、`Last-Event-ID` |
| `GET /events/{streamID}/ws`、`GET /events/ws` | WS `StreamEnvelope` + 心跳与续传 |
| `GET /ws` | Device WS；第一帧 `auth`，之后 `heartbeat` / `rpc_request` / `rpc_response` |
| gRPC `DeviceGatewayService/Tunnel` | 双向 `TunnelRequest` / `TunnelResponse`，payload 为同一 JSON frame |
| `GET /llm-relay/{callId}/payload` | lease 校验 + 返回本地模型请求体 |
| `POST /llm-relay/{callId}/chunks` | claim / 限流 / 写入 relay Stream |
| `POST /api/device/exec` | `runCommand` |
| PTY API | `createTerminalSession` / `writeTerminal` / `readTerminal` / `resizeTerminal` / `closeTerminal` |
| `POST /api/device/git/{read,write}` | Git 方法白名单转发 |
| `POST /api/device/files` | 项目文件方法白名单转发 |

端口：

- HTTP：`:8788`（`LOBE_GATEWAY_ADDR`）
- gRPC：`:8789`（`LOBE_GATEWAY_GRPC_ADDR`）

Redis：

- EventBus：`<REDIS_PREFIX>:lobechat:gateway:event:<stream>` 及 `:seq` / `:meta`；
- LLM Relay：`llm_relay:{open,payload,lease,bytes,cancel,stream}:<callId>`；
- Device Ticket：`<REDIS_PREFIX>:agentRun:gateway:device-ticket:<digest>`。

## 4. 测试覆盖与清理

- `internal/platform/redis/eventstream`、`llmrelay`：真实 Redis，覆盖序号、补帧、阻塞读、
  metadata、claim、取消、Stream 内容与关闭错误；
- `internal/gateway/eventbus`：fake store + httptest，覆盖补帧、心跳、WS 重连续传、慢消费者隔离、
  workspace 权限；
- `internal/gateway/device`：fake WS/gRPC 设备，覆盖认证、心跳、RPC、断连反注册、同连接替换、
  ticket、Shell/PTY 流/Git/文件路由；
- `internal/gateway/auth`：真实 PostgreSQL 临时库，覆盖 Browser Session / OIDC 用户状态适配、
  内部 token + KeyVaults chat auth、Webhook 验签；
- `internal/gateway/assembly`：真实 PostgreSQL + Redis，覆盖 `/healthz`、`/readyz`、API Key 认证、
  WS 设备连接与双监听优雅停机；
- 临时数据库前缀：`lobe_native_gateway_auth_*`、`lobe_native_gateway_assembly_*`；
  `TestMain` 退出时执行 `DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留。

清理检查：

```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_gateway_%' ORDER BY 1;"
（无输出）

$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl';"
lobechat_test_hl
```

## 5. 门禁原始输出

命令在完整 PATH
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin`
下执行。测试范围是规格指定集合的超集，额外包含 `./internal/gateway/...`。

```text
=== go test -p 1 -count=1 ./cmd/lobe-gateway/... ./internal/gateway/... ./internal/edge/... ./internal/platform/redis/... ===
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-gateway	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/assembly	1.861s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/auth	2.012s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/device	0.299s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/eventbus	0.091s
?   	github.com/hardy-one/lobehub-native/internal/gateway/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/gateway/llmrelay	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.037s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	3.095s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.535s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	8.753s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.057s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.308s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis	0.215s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentavailability	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentdocumentindex	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentidentity	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentruncontext	0.045s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentrunslots	0.045s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentsignal	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentstats	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agenttoolresults	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/botdeferred	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/botreply	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/botwake	0.290s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/channelwatch	0.022s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/connectoroauth	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/contextreplay	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/devicesysteminfo	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/edgeconfig	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/editlock	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/ephemeralsandbox	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream	0.030s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/githubrefs	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/heterocallertools	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/heterocontrol	0.021s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/heterotracelog	0.020s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/inboundwebhook	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/linear	0.042s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/llmrelay	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/managedcredentialcommand	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/managedcredentialrun	0.040s
?   	github.com/hardy-one/lobehub-native/internal/platform/redis/manageddeviceticket	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/mcpdevicerelay	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/mcpelicitation	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/messengerlink	0.089s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/openapi	0.042s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/ownerbinding	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/pagecollab	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/qqpassive	0.008s
?   	github.com/hardy-one/lobehub-native/internal/platform/redis/redistest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/sandboxcontext	0.041s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/skillindex	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/skilltools	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/steerqueue	0.014s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/taskrundelivery	0.042s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/threadstartfence	0.025s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/tweets	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/workspacerescan	0.041s
=== go vet ./... ===
=== golangci-lint run gateway/edge/redis ===
0 issues.
=== go build ./... ===
=== CGO_ENABLED=0 go build ./... ===
=== make gen-check ===
cd proto && buf generate
sqlc generate
=== proto lint + breaking ===
=== ALL_GATES_EXIT=0 ===
```

补充并发检查：

```text
go test -race -count=1 ./internal/gateway/eventbus ./internal/gateway/device ./internal/gateway/llmrelay \
  ./internal/platform/redis/eventstream ./internal/platform/redis/llmrelay
ok  	github.com/hardy-one/lobehub-native/internal/gateway/eventbus
ok  	github.com/hardy-one/lobehub-native/internal/gateway/device
ok  	github.com/hardy-one/lobehub-native/internal/gateway/llmrelay
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/llmrelay
```

## 6. 未实现 / 后续

- Bot Gateway 与 10 个真实外部平台适配器、Collab Room Proxy（L4B-2）；
- 真实设备端 Shell/PTY/文件进程执行由 CLI/Desktop 承担，本仓库仅以 fake WS/gRPC 设备测试；
- 真实 TLS 证书终止 / mTLS 证书管理、外部 OTel exporter、Prometheus；
- 浏览器登录/OIDC 授权/Token 交换 HTTP 路由；本任务只交付认证 SQL 适配与 gateway 接线；
- 真实外部平台 Webhook 业务分发；本次交付验签注册与 `Runtime.VerifyWebhook` 接线入口。
