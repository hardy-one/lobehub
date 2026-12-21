> **历史快照**：本文记录 LOBE-796 交付当时的 MCP 包与装配状态；当前 `ConnectorToolService`（含远程 MCP 同步/调用 RPC）已由 `internal/edge/assembly/runtime.go` 挂载，MCP 包本身仍作为领域库使用。当前 integration 14/15 服务已挂载（空占位 `IntegrationService` 除外），见 `internal/domain/integration/api/README.md` 与 `internal/edge/assembly/README.md`；历史门禁证据与数字保持原样。

# LOBE-796（L3 integration MCP Client 与 Elicitation）交付报告

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-mcp-k`
- 分支：`refactor/native-layer3-integration-mcp-k`（未 push）
- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  （`refactor/native-backend`），基线 SHA
  `b1258adbb883ad7c4c02cef0f00a926326dab012`
  （`git merge-base --is-ancestor b1258ad... HEAD` exit 0）
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结 `5270b46b30a`）
- 交付实现 commit：
  `61e8e04dc4e51b714b089021d4756b5eecb15dbc`
  `✨ feat(integration): add native MCP client and elicitation flow (LOBE-796)`
- 本交付报告随后以 docs commit 落在同一分支；最终分支 HEAD 以
  `git rev-parse HEAD` / 任务评论为准（不得编造）。
- 范围：在 integration 域新增 `internal/domain/integration/mcp`（含无 I/O
  `mcp/core`），实现 Go 原生 MCP JSON-RPC 2.0 客户端、协议版本初始化/协商、
  `tools/list`、`tools/call` 与结果内容映射、Streamable HTTP / 旧版 SSE /
  stdio 帧传输抽象与 `DeviceStdioRelay` 预留接口，以及 Elicitation
  挂起/恢复状态机和可注入状态存储；含 fake transport 与 `httptest`
  HTTP/SSE 测试，不依赖外网或 PostgreSQL。
- 未修改既有 Node 源码、`packages/**`、既有 Connector RPC 语义、proto /
  `gen/` 或数据库迁移（因此无新增 proto，`make gen-check` 无生成物漂移）。

## 2. 新增/修改文件

- 新包 `internal/domain/integration/mcp/`：
  - `core/`：`doc.go`、`jsonrpc.go`、`protocol.go`、`content.go`、
    `form.go`、`elicitation.go` 与对应 `*_test.go`。
  - `doc.go`、`types.go`、`errors.go`、`redact.go`。
  - `transport.go`、`transport_streamable_http.go`、`transport_sse.go`、
    `transport_stdio.go`、`stdio_relay.go`、`sse.go`。
  - `jsonrpc_client.go`、`client.go`、`input_required.go`、`tools.go`、
    `elicitation_client.go`。
  - `elicitation_store.go`、`elicitation_service.go`。
  - 测试：`fake_test.go`、`client_test.go`、
    `transport_streamable_http_test.go`、`transport_sse_test.go`、
    `transport_stdio_test.go`、`elicitation_test.go`、
    `elicitation_store_test.go`。
  - `README.md`（包契约、状态机、隐私、测试、未实现项）。
- 文档更新：`internal/domain/integration/README.md`（新增 MCP 包说明、目录行、
  验证说明与缺口）。
- 交付报告：本文件 `internal/domain/integration/MCP_CLIENT_ELICITATION_DELIVERY.md`。

## 3. 基线 file:line 契约映射

| 基线对象 | 基线 file:line | 本实现 |
| --- | --- | --- |
| `parseMcpElicitationRequest`（新版 wrapper / 旧版直解析） | `packages/mcp-elicitation/src/index.ts:27` | `mcp/core/elicitation.go` `ParseElicitRequest(raw, modern)`；现代 URL 可省略 `elicitationId`，旧版 URL 必填并校验；`mcp/input_required.go` 从 `input_required.inputRequests` 解出现代请求；`-32042` `data.elicitations` 按旧版 URL 形态解析 |
| `validateMcpElicitationRequest` / 表单选项 / 密码类字段拒绝 / URL 信任边界 | `packages/mcp-elicitation/src/form.ts:14,35,46,64` | `mcp/core/form.go` `ValidateElicitationURL`、`ParseFormSchema`、`ValidateFormSchema`，以及 enum / oneOf / items.enum / items.anyOf 选项解析与存在/取值/格式/上下界校验、超过 100 属性与凭据类字段名/标题拒绝 |
| `validateMcpElicitationResponse` | `packages/mcp-elicitation/src/form.ts:99` | `mcp/core/elicitation.go` `ValidateElicitResult` + `core/form.go` `ValidateFormContent`（required、额外字段、类型不强制转换、enum/oneOf/array/min/max/format；decline/cancel/URL 不接受内容） |
| `McpElicitationCheckpoint` / `McpElicitationContinuation` / `McpElicitationHost` / `McpInputRequiredError` / `MCP_CONTINUATION_CONTROL` | `packages/mcp-elicitation/src/types.ts:12,18,22,30,69` | `mcp/elicitation_service.go` 私有 `elicitationCheckpoint` / `elicitationRecord`（`requestState` 为未导出类型，公开投影仅 `PendingElicitation`）；`mcp/input_required.go` 私有 `inputRequiredCheckpoint`；`core.ContinuationControlKey = "$continuation"`；`mcp/tools.go` `InputRequiredError`（仅暴露公共 `PendingElicitation`） |
| `McpElicitationClient`（能力注册、单 host 串行、交互调用/多轮） | `packages/mcp-elicitation/src/index.ts:89,146,217` | `mcp/client.go` `Initialize` 仅按 `ElicitationEnabled` 声明 `elicitation:{form:{},url:{}}`；`mcp/tools.go` `CallTool(Interactive)` / `StartToolCall` / `ResumeToolCall`；legacy 交互调用由 `legacyMu` 串行并绑定 active host；现代/传统轮次均以 10 轮上限保护 |
| `McpElicitationService.open` / legacy host / `claim` / `loadContinuation` / continuation | `apps/server/src/services/mcp/elicitation/McpElicitationService.ts:207,321,392,458,488` | `mcp/elicitation_service.go` 私有 `suspend` / `complete` / `supersede`，`Resolve`（首胜 + 幂等哈希 + 过期/stale 检查）、`Get`、`Wait`；`mcp/elicitation_client.go` legacy server→client `elicitation/create` 挂起并回填 |
| `resumeMcpElicitation` / `scheduleMcpElicitationResume` / `executeMcpElicitationResume` | `apps/server/src/services/mcp/elicitation/resume.ts:37`、`queue.ts:9,48` | `mcp/tools.go` `ResumeToolCall`（校验原调用指纹、仅按已保存私有状态恢复原 `tools/call`；URI 要求与 state-only 分别构造 continuation）；无真实队列，改由可注入 `ElicitationStore` 持久化 |
| `expireMcpElicitation` / 超时终态 | `apps/server/src/services/mcp/elicitation/expire.ts:7` | `mcp/elicitation_service.go` `Wait` 定时器与 `expireIfPending` / `transition(timed_out)`；`ErrorKindTimeout`，不重复发送原调用 |
| `clientStep` 客户端步骤（取消、代答控制） | `apps/server/src/services/mcp/elicitation/clientStep.ts:200` | `mcp/elicitation_service.go` `Cancel` / `cancelIfPending` / 请求 ctx 取消；`CallOptions.MaxRounds` 与 `ResumeToolCall` 的 supersede 防重复副作用 |
| `MCPClient` 版本协商/能力/@modelcontextprotocol 客户端 | `src/libs/mcp/client.ts:220,358,450,742`、`packages/device-mcp/src/client.ts:228`、`@modelcontextprotocol/client` 2.x `server/discover` 2026-07-28 与 `input_required` 线格式 | `mcp/client.go` `NegotiationMode`（auto/legacy/modern）、`server/discover` `_meta` envelope、`2026-07-28` 与 `2025-11-25` / `2025-06-18` / `2025-03-26` / `2024-11-05` / `2024-10-07` 协商；`core/protocol.go`；`mcp/tools.go` 每请求 `_meta` envelope 与 `inputResponses`/`requestState` 原样回显 |
| `MCPClient.callTool` 结果内容映射（text/image/audio/resource/resource_link + structuredContent） | `src/libs/mcp/client.ts:742` 与 SDK `CallToolResultSchema` | `mcp/core/content.go` `DecodeToolCallResult` / `decodeContentBlock`：类型化 `ContentBlock`、`ResourceContents`、`isError`、SEP-2106 非 object `structuredContent` 文本 fallback |
| `StreamableHTTPClientTransport` / SSE 客户端行为 | 基线 `src/libs/mcp/client.ts` 与 `packages/device-mcp/src/client.ts` | `mcp/transport_streamable_http.go`（POST JSON/SSE、`Mcp-Session-Id`、`MCP-Protocol-Version`、自定义 Header、SSE 内 server→client 请求）与 `mcp/transport_sse.go`（GET `endpoint` 同源校验 + POST 202 + `message` 事件回传） |
| 错误与密钥脱敏（基线 `MCPError` / 不泄露 OAuth/凭据/内部 cause） | 基线 `src/libs/mcp/{types,utils,ssrf}.ts`、`packages/mcp-elicitation` 错误路径 | `mcp/errors.go` + `mcp/redact.go`：`ErrorKind` 区分 `protocol` / `network` / `timeout` / `canceled` / `user_declined` / `auth` / `invalid_argument` / `not_found` / `conflict` / `failed_precondition` / `unsupported` / `internal`；`Error` 不含原始 cause，上游错误消息/HTTP body 被丢弃，`Redactor` 脱敏 URL userinfo、Bearer/Basic、JWT、`token=`/`api_key=` 与配置的敏感 Header/query 值 |

## 4. 验收门禁原始输出

命令均在 worktree 根目录执行，PATH 固定为：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 4.1 `go test -p 1 -count=1 ./internal/domain/integration/...`（exit 0）

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	17.187s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.002s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.091s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	22.722s
GO_TEST_EXIT=0
```

（新增 `mcp`/`mcp/core` 测试不依赖 PostgreSQL 或外网；既有 api/store 真实 PG 测试仍全部通过。）

### 4.2 `go vet ./internal/domain/integration/...`（exit 0）

```text
VET_EXIT=0
```

### 4.3 `golangci-lint run ./internal/domain/integration/...`（exit 0）

```text
0 issues.
LINT_EXIT=0
```

### 4.4 `go build ./...`（exit 0）

```text
BUILD_EXIT=0
```

### 4.5 `CGO_ENABLED=0 go build ./...`（exit 0）

```text
CGO0_BUILD_EXIT=0
```

### 4.6 `make gen-check`（exit 0）

```text
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
```

### 4.7 附加 proto 校验 `cd proto && buf lint`（exit 0）

```text
BUF_LINT_EXIT=0
```

### 4.8 临时库与基线库检查

```text
$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1"
lobe_native_conversation_store_3723311_ff71a4fd_main
TEMP_DB_COUNT_ABOVE
$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

说明：本任务 `mcp` 包测试仅使用内存存储/fake transport/`httptest`，未创建任何
PostgreSQL 临时库；integration api/store 测试创建的 `lobe_native_integration_*`
临时库已按 `pgtest` 退出清理流程全部删除。采集时唯一可见的
`lobe_native_conversation_store_3723311_ff71a4fd_main` 属于并发中的相邻任务
（LOBE-798 conversation 测试，进程 PID 3714983）且非本任务创建，未触碰、未删除；
`lobechat_test_hl` 保留。

### 4.9 Git 卫生检查（实现 commit 后）

```text
$ git status --porcelain
(empty)
$ git branch --show-current
refactor/native-layer3-integration-mcp-k
$ git rev-parse HEAD
61e8e04dc4e51b714b089021d4756b5eecb15dbc
$ git merge-base --is-ancestor b1258adbb883ad7c4c02cef0f00a926326dab012 HEAD; echo $?
0
$ git ls-remote --heads origin refactor/native-layer3-integration-mcp-k
(empty — 未 push)
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite status --short
(empty — 主线 worktree 未写入)
```

本报告作为紧随其后的 docs commit 提交后，worktree 仍保持干净；最终 HEAD 以任务
评论中的 `git rev-parse HEAD` 为准。

## 5. 测试覆盖摘要

- `core/protocol_test.go`：`2024-10-07..2025-11-25` / `2026-07-28` 协商；
  JSON-RPC 请求/通知/响应/错误/批处理解析；discover / initialize /
  tools-list 结果校验；text/image/audio/resource/resource_link 内容映射、
  `structuredContent`（含非 object/null）SEP-2106 fallback、`isError`、异常
  content 拒绝。
- `core/elicitation_test.go`：表单/URL 新旧请求形态（旧版 URL 必须
  `elicitationId`、新版可省略）、URL 信任边界（https/http localhost/凭据/非法
  scheme）、密码类字段名/标题拒绝、>100 属性拒绝、enum/oneOf/多选数组/
  required/类型不强制转换/格式与上下界；`decoded content: null` 与空对象的
  语义区分；decline/cancel 携带内容拒绝。
- `client_test.go`：legacy/modern/auto 握手（包括 JSON-RPC 错误回退、401 不回退、
  版本不兼容由 modern 模式报错）、请求 `_meta` envelope 与用户 `_meta` 优先、
  tools/list 分页与重复 cursor 拒绝、tools/call 内容映射、`isError`、
  协议/网络/超时/取消错误分类、服务端消息/HTTP body/底层错误串脱敏。
- `transport_streamable_http_test.go`：`httptest` 真实 HTTP 服务上的 JSON 响应、
  `Mcp-Session-Id` / `MCP-Protocol-Version` / Authorization 头、SSE 响应内
  server→client `elicitation/create` 双向往返、401/500/畸形 JSON/超时/JSON-RPC
  错误、SSE 解析器。
- `transport_sse_test.go`：GET `endpoint` 延迟就绪、POST 授权/协议头、
  `event: message` 往返、跨源 endpoint 拒绝、GET 401 脱敏、SSE 断流触发 network；
- `transport_stdio_test.go`：`net.Pipe` 换行帧、经 `DeviceStdioRelay` 预留接口
  获取流并完成 legacy 会话与 Elicitation（无进程管理）。
- `elicitation_test.go`：现代 `input_required` 挂起/恢复（表单 + state-only）、
  多轮与旧轮 stale 拒绝、10 轮/自定义 MaxRounds 上限、首胜并发提交、
  `resolutionRequestID` 幂等/冲突、decline/cancel/timeout（过期 deadline、
  定时器、caller ctx cancel/deadline）、`-32042` legacy URL（accept 重试不带
  continuation、decline 不重试、非法旧形态拒绝）、legacy server→client
  `elicitation/create`（accept/decline/非法 schema/超时并返回 cancel）、
  非交互 `InputRequiredError`、公共投影/错误不含 `requestState`、`requestState`
  与答案不泄露、无自动填答（挂起期间不自动恢复）。
- `elicitation_store_test.go`：存储接口注入与跨 service 实例恢复、CAS/复制/
  not found 行为、存储错误脱敏；`-race` 运行通过。

## 6. 差异与未实现项

- 不实现真实 OAuth/OIDC 授权、token 刷新、真实 Connector RPC 语义修改、
  真实 `lobe-gateway` 路由/设备隧道或远程设备 Stdio 进程管理：
  `DeviceStdioRelay` 仅为预留接口，`NewStdioTransport` 仅实现换行 JSON-RPC 帧。
- 不实现 MCP Apps UI 渲染、Composio 工具/账号执行、Prompts/Resources/
  Sampling 的业务调用；仅保留通用通知回调与 `notifications/cancelled` 处理。
- 不实现 Redis/PostgreSQL 版 `ElicitationStore`（仅接口与内存实现），不接
  edge/cmd 装配；跨进程 `Wait` 需由外部存储变更唤醒或重新调用 `Get`/`Wait`
  （幂等答案与私有状态可跨实例读取/恢复）。
- 不实现真实 `McpElicitationService` 基线中的 durable outbox/队列、intervention
  batch revision/outbox、连接绑定 HMAC、MCP App 事件扩展与真实网关回调；
  本任务只交付协议客户端、传输与可注入存储的 Elicitation 状态机。
- 基线中 `clientStep` 的客户端工具重放/归档策略不迁移到本层（留给后续
  AgentRuntime/工具层）；本层通过 10 轮上限、原调用指纹绑定与私有状态
  supersede 防止重复副作用。
