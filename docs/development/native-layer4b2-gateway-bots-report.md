# LOBE-842（L4B-2）交付报告：Bot Gateway + Collab Room WS + 外部工具端口

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-l4b-gateway-bots-ax`
- 分支：`refactor/native-layer4-gateway-bots-ax`（未 push）
- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  （`refactor/native-backend`），基线 HEAD `ac62162bbcece41dc91af195def6f13f3b5bdafc`
- 前置依赖合并（均已交付，未复制接口）：
  - `d07944decf1 🔀 merge(gateway): integrate L4B-1 event bus and device gateway prerequisite`（merge `64e85dc1ae7`）
  - `2aa53552e35 🔀 merge(agent): integrate L4A-3 step executor and stream envelopes prerequisite`（merge `84407fc6a45`）
- 实现 commit：`4fa7212e573 ✨ feat(gateway): add bot gateway, collab room ws, mcp bridge and tier2 tool ports (LOBE-842)`
- 交付 HEAD：以 `git log -1 --oneline` 为准（实现 commit + 本报告 docs commit）
- 规格依据：`docs/development/native-backend-migration-spec.md` §6.5 / §6.6；
  `docs/development/native-completion-audit`（LOBE-836 审计 §7 L4B-2）

## 2. 范围映射

### 2.1 Bot Gateway（spec §6.6 第 3 项）

| 要求 | 实现 |
| --- | --- |
| 统一 `BotAdapter` 接口 | `internal/gateway/bot/types.go`：`Platform` / `Connect` / `VerifyWebhook` / `ParseInbound` / `SendReply` / `StreamUpdate` / `Close` |
| 10 大平台适配器 | `discord`、`slack`、`telegram`（`adapters_discord_slack_telegram.go`）；`feishu`、`dingtalk`、`wecom`（`adapters_feishu_dingtalk_wecom.go`）；`wechat`、`qq`、`line`、`imessage`（`adapters_wechat_qq_line_imessage.go`） |
| 回调验签 | 复用 `internal/edge/authn` 既有平台 verifier（Discord Ed25519、Slack v0、Telegram secret token、Feishu token/decrypt、DingTalk timestamp/sign、WeCom 转发签名、WeChat bearer/derived token、QQ Ed25519、Line HMAC、iMessage query secret 常量时间比较）；无效请求 fail closed |
| 消息入站解析 | 各平台原生 payload 解析为统一 `InboundMessage`（含 chat/thread/user/text/isDirect/mentionsBot/attachments/replyToken） |
| 回复/流式更新路由 | 平台 HTTP API 发送；Discord/Slack/Telegram/Feishu 支持编辑更新，其余平台按基线降级为新消息（`Updated=false`） |
| Goroutine 托管与优雅停机 | `Manager` 每 adapter 一个受控 goroutine，失败按 backoff 重试；`Close(ctx)` 取消、等待并关闭；关闭后注册返回 `ErrClosed` |
| 收到消息后通过内部 gRPC 投递给 lobe-core | 新增 `proto/lobehub/gateway/v1/gateway.proto` `BotInboundService.DeliverInbound`；gateway 侧 `GRPCInboundSink`（配置 `LOBE_GATEWAY_CORE_GRPC_ADDR`，未配置 fail closed）；同时新增 `BotGatewayService.SendReply/StreamUpdate` 供 core 调用 gateway 回复路由 |
| 本地 fake 平台测试 | `adapters_test.go`（10 平台验签/入站/回复/编辑/无效签名/Connect probe）；`manager_test.go`（webhook 路由、Slack/Feishu/QQ/Discord challenge、非法签名 401、未知 bot 404、真实 gRPC fake core sink + control service、supervisor 重试/优雅停机） |
| SQL provider resolver | `resolver.go`：复用 integration 新增 runtime 查询（system/agent bot provider/messenger installation）并经 KeyVaults gatekeeper 解密 credentials，未注册/解密失败 fail closed |

### 2.2 Collab Room WS 代理（spec §6.6 第 4 项）

| 要求 | 实现 |
| --- | --- |
| 在线房间/用户管理 | `internal/gateway/collab/hub.go` + `ws.go`：`GET /api/collab/ws/{documentID}`、`GET /ws/collab/{documentID}`、`GET /api/collab/rooms`；房间/用户在线列表、join/leave、最后成员离开销毁房间 |
| 认证与授权 | WS 升级前走 gateway HTTP authn 注入的 `Authenticator`；`DocumentAuthorizer` 复用 `knowledge/wiring.PageAccessResolver`（view/edit），未认证 401、无权限 403、read-only 写拒绝 |
| Awareness 广播 | 文本 JSON `awareness` 广播给房间其他成员；`presence`/`welcome`/`update_ack`/`pong`/`error` 控制帧 |
| 增量二进制更新流 | 客户端二进制帧 `[version=1][kind=1][payload]`；服务端广播 `[1][1][merged update]`；`edit` 权限校验 |
| 经内部 gRPC 交 Rust lobe-collab | `types.go` 定义 `Merger` 端口；`WorkerMerger` 通过 `internal/platform/workerclient` 新增的 `CreateCollabDocument`/`ApplyCollabUpdates` 方法调用既有 `WorkerService` gRPC（不实现 yrs/CRDT） |
| 定时落盘端口 | `Persister` 端口 + hub ticker（`PersistDirty`/`WithPersistInterval`），测试 fake 断言 snapshot；真实 PG 投影未装配（见 §5） |
| 本地 fake/WS/gRPC 测试 | `hub_test.go`：WS 在线/welcome/presence/awareness/二进制更新/只读拒绝/合并失败/401/403/关闭；真实 loopback WorkerService gRPC fake 覆盖 WorkerMerger bootstrap + apply |

### 2.3 MCP stdio/cloud/设备隧道与远程工具握手（spec §6.5 MCP Client）

| 要求 | 实现 |
| --- | --- |
| 复用 L3 MCP client/connector，不重复实现协议 | `internal/gateway/mcpbridge/handshake.go` 直接使用 `mcp.Client`、`NewStreamableHTTPTransport`、`NewSSETransport`、`NewStdioTransport` |
| stdio/设备隧道 | `relay.go`：`DeviceTunnelRelay` 实现 L3 预留 `mcp.DeviceStdioRelay`，经设备隧道 RPC `mcp.stdio.open/read/write/close` 提供双工流；`RegistryCaller` 适配 L4B-1 device Registry |
| cloud | `CloudResolver` 注入解析云 MCP endpoint/headers，再走同一 MCP client + SSRF-safe HTTP transport |
| 远程工具握手 | `Handshake` 完成 `Initialize` + `ListAllTools`，返回 era/protocol/serverInfo/capabilities/instructions/tools；HTTP/cloud 强制 `platform/ssrf` 校验 |
| 本地 fake 测试 | `bridge_test.go`：本地 httptest MCP server（HTTP、cloud resolver）、默认 SSRF 拒绝 loopback 且不触达、fake device caller 跑完整 stdio 握手与隧道 RPC |

### 2.4 Tier 2/3 11 个外部工具端口（spec §6.5）

| 要求 | 实现 |
| --- | --- |
| 复用 L3 tools 契约 | `internal/gateway/tools` 只实现 L3 `RunnerPort`/`DeviceRelayPort`/`HTTPPort`/`SSRFGuard` 与 registry 装配，不改 manifest/schema |
| Runner 真实端口 | `HTTPRunner`：按 `RunnerEndpoint` POST `/run` `/resume` `/cancel`；默认可由 `LOBE_GATEWAY_RUNNER_URL` 配置；缺 endpoint fail closed `ErrUnavailable` |
| DeviceRelay 真实端口 | `DeviceRelay`：`DeviceCaller`/`RegistryDeviceCaller` 经 L4B-1 设备隧道路由 remote-device / local-system / browser；离线返回 parked ticket 可 Resume/Cancel |
| HTTP + SSRF | `NewHTTPDeps` 复用 `platform/ssrf` + `tools.NewHTTPClientPortWithLimit`；web-browsing crawl 前置校验，SSRF 拒绝映射 permission_denied 且不触达 |
| 动态审批 | `ApprovalResolver` -> approved/denied/pending；`Service.Execute` 先于静态 registry gate 处理动态审批，pending 创建 `Kind=approval` parked ticket，`Service.DecideApproval` 批准后执行原调用、拒绝返回 canceled |
| parked ticket 基础 | `MemoryTicketStore`（TTL/scope 可见性/跨 scope 隐藏/过期 timed_out）；所有 11 个工具经 `NewTier2BuiltinRegistry` 注册 |
| 本地 fake 测试 | `bundle_test.go`：runner parked/resume/cancel、跨 scope NotFound、过期 timed_out；动态审批 pending/decide approve/reject/denied/approved；device relay 离线 parked/上线 resume/browser cancel/缺 device 校验；web-browsing 本地 HTTP 成功、默认 SSRF 拒绝不触达、未配置 runner fail closed |

### 2.5 L3.x Messenger/AgentMail 残余查询（integration README 映射）

| 查询 | 实现 |
| --- | --- |
| `AgentBotProvider` runtime lookup | `FindEnabledByPlatformAndApplication`、`FindEnabledRuntimeByPlatformAndApplication`（含密文）、`ListEnabledByPlatform` |
| `SystemBotProvider` runtime lookup | `FindEnabledByPlatform`、`FindEnabledRuntimeByPlatform`（含密文） |
| `MessengerInstallation` | `FindByTenant`、`FindRuntimeByTenant`（含密文）、`ListExpiringSoon(within)`（排除 revoked 与 >24h 过期） |
| `MessengerAccountLink` | `FindByPlatformUser`（safe）、`FindByPlatformUserWithCredentials`、`FindAllByPlatformWithCredentials`、`FindByUserIDs` |
| `AgentMail` | `HasSentInThreadTo`（unscoped，To/Cc）、`FindTextFromOtherSender`、`ListCodesFromOtherSenders`、`FindSecretRepeatedFromOtherSender`（沿用 owner scope + agent 可用性，复刻基线 SQL 正则/JSONB 语义） |
| 测试 | `internal/domain/integration/store/runtime_queries_store_test.go`（真实 PG，含跨用户隔离、recipient 排除、outbound 不命中、安装过期/撤销、runtime 密文） |

### 2.6 其它必要集成

- 合并 L4B-1 与 L4A-3 时发现 `internal/platform/redis/client.go` 双方各自新增 StreamEntry/XAdd/XRange 导致重复定义；已统一为支持 entryID/maxLen/count 的版本，并调整 `internal/platform/redis/agentstream/store.go` 使用同一 API（保持 L4A-3 与 L4B-1 行为）。
- `internal/platform/workerclient/client.go` 新增 `CreateCollabDocument` / `ApplyCollabUpdates` / `CompressCollabUpdates` 客户端方法（复用既有生成 gRPC 契约）。
- `internal/gateway/assembly` 装配 Bot Manager/Collab Hub/MCP relay/Tier2 bundle，挂载 HTTP routes，并在 `RegisterGRPC` 注册 Device + Bot gateway gRPC 服务；新增 `BotManager()`/`CollabHub()`/`MCPRelay()`/`Tier2Tools()` 访问器；优雅停机关闭 manager/hub/worker client。

## 3. 变更文件概览

- Proto/生成物：`proto/lobehub/gateway/v1/gateway.proto` 新增 `BotGatewayService`、`BotInboundService` 及消息；`make gen` 重新生成 `gen/go`、`gen/ts`、`gen/rust`。
- Gateway 新包：`internal/gateway/{bot,collab,mcpbridge,tools}`；装配更新 `internal/gateway/assembly/{config,runtime}.go`、`cmd/lobe-gateway/README.md`、`internal/gateway/README.md`。
- Integration：`internal/domain/integration/store/{agent_mail_store,bot_provider_store,messenger_account_link_store,messenger_installation_store,messenger_records}.go` 与测试；相关 README 更新。
- Platform：`internal/platform/workerclient/client.go`、`internal/platform/redis/{client.go,agentstream/store.go}`。

## 4. 门禁原始输出

完整 PATH：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 4.1 指定测试 + gateway 测试（exit 0）

```text
$ go test -p 1 -count=1 ./cmd/lobe-gateway/... ./internal/domain/integration/... ./internal/edge/...
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-gateway	0.006s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	24.775s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.089s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	25.720s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.052s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	20.794s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.043s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	3.170s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.604s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	7.025s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.057s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.311s
TEST_EXIT=0

$ go test -p 1 -count=1 ./internal/gateway/...
ok  	github.com/hardy-one/lobehub-native/internal/gateway/assembly	1.868s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/auth	1.859s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/bot	0.136s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/collab	0.037s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/device	0.230s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/eventbus	0.094s
?   	github.com/hardy-one/lobehub-native/internal/gateway/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/gateway/llmrelay	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/mcpbridge	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/tools	0.013s
GW_TEST_EXIT=0
```

### 4.2 vet / golangci-lint / build

```text
$ go vet ./...
VET_EXIT=0

$ golangci-lint run ./internal/gateway/... ./internal/domain/integration/... ./internal/edge/...
0 issues.
LINT_EXIT=0

$ go build ./...
BUILD_EXIT=0

$ CGO_ENABLED=0 go build ./...
CGO0_EXIT=0
```

### 4.3 生成物与 proto

```text
$ make gen-check
cd proto && buf generate
sqlc generate
GEN_EXIT=0

$ cd proto && buf lint && buf breaking --against buf.baseline.bin
BUF_EXIT=0
```

### 4.4 清理与卫生

```text
$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1"
(empty)

$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl

$ git status --porcelain
(clean after implementation commit; docs commit follows)
```

- 所有 PG 测试使用 `lobe_native_*` 临时库并在 `TestMain` 清理；未删除 `lobechat_test_hl`。
- 未 push；未修改 Node/packages；未手改生成物（`make gen` 生成）。
- 无残留 `lobe-gateway`/`lobe-core`/`go test` 进程。

## 5. 明确未实现 / 范围外

- 真实外部平台连接与公网 webhook 注册、真实 IM 投递/SMTP/IMAP、真实 OAuth 回调；所有适配器测试使用本地 fake HTTP 平台。
- WeCom/DingTalk/QQ/Line 的真实长连接（WebSocket/Stream）客户端；本任务交付 adapter 接口、验签、payload 解析、回复/更新路由与 fake 平台路由，WeCom/DingTalk 远程长连接协议留待实际平台接入。
- 真实 yrs/CRDT 合并与 Collab 房间 PG 定时落盘：已定义清晰 `Merger`（真实 `WorkerService` gRPC adapter）与 `Persister` 端口，测试使用 fake；真实 PG 投影未接。
- 真实 device PTY/stdio 进程管理与 MCP 设备端进程（gateway 只做隧道转发；测试 fake device caller）。
- 真实 MCP OAuth/云账户解析、MCP Apps UI；`CloudResolver` 为注入端口。
- 真实外部 Runner（容器/Playwright/云 sandbox/图片视频 provider）；只实现 HTTP runner 契约与 parked/resume/cancel。
- parked ticket 跨进程持久化（当前 `MemoryTicketStore`，TTL/scope 检查）与部署管理员 RBAC（依赖后续 ActorContext 扩展）。
