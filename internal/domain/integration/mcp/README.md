# integration/mcp — Go 原生 MCP Client 与 Elicitation（LOBE-796）

本包在 integration 限界上下文内交付 Go 原生 MCP（Model Context Protocol）
JSON-RPC 2.0 客户端与 Elicitation 挂起/恢复状态机，供后续 AgentRuntime 与
工具执行层调用。算法与字段语义对照基线冻结版本（`5270b46b30a`）中的
`packages/mcp-elicitation`、`apps/server/src/services/mcp/elicitation` 与
`src/libs/mcp/client.ts`；协议线格式对照基线使用的
`@modelcontextprotocol/client` 2.x（2025 旧版 `initialize` 与 2026-07-28
`server/discover` 新世代的差异均已覆盖）。

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `core/` | 无 I/O 纯规则：JSON-RPC 2.0 封包编解码、协议版本常量与协商、MCP 工具/内容类型、`tools/call` 结果内容映射（text / image / audio / embedded resource / resource_link + SEP-2106 fallback）、Elicitation 新旧请求形态解析与表单 schema / URL / 响应校验（拒绝收集密码/密钥类字段）。 |
| `transport.go` | `Transport`（`Send` / `Receive` / `Close`）抽象；`ModernNegotiationTransport`、协议版本头注入与敏感值提供接口。 |
| `transport_streamable_http.go` | 基于 `net/http` 的 Streamable HTTP：单一 POST endpoint，响应支持 `application/json` 与 `text/event-stream`；透传 `Mcp-Session-Id`、`MCP-Protocol-Version` 与自定义 Header；SSE 响应流内可承载 server→client 请求。 |
| `transport_sse.go` | 基于 `net/http` 的旧版 HTTP+SSE：GET 建立事件流，`endpoint` 事件解析 POST 地址（强制同源、拒绝 URL 凭据），`message` 事件回传 JSON-RPC，POST 返回 2xx 处理。 |
| `transport_stdio.go`、`stdio_relay.go` | 换行分隔 JSON-RPC 的 stdio 帧传输；预留 `DeviceStdioRelay` 接口（仅接口，不实现设备隧道或进程管理）。 |
| `jsonrpc_client.go` | 并发 JSON-RPC 2.0 客户端：请求 id 关联、通知、server→client 请求分发、`notifications/cancelled`、批处理与错误归一化。 |
| `client.go` | `Client`：协议握手（自动/旧版/新版）、`server/discover` 与 `initialize` 协商、每请求 `_meta` envelope、能力上报与生命周期。 |
| `tools.go` | `ListTools` / `ListAllTools`（分页与重复 cursor 防护）、`CallTool` / `StartToolCall` / `ResumeToolCall`，支持阻塞交互与非阻塞挂起。 |
| `elicitation_client.go` | 旧版 server→client `elicitation/create` 请求处理：挂起原 `tools/call`、等待用户决策后回填 `ElicitResult`。 |
| `elicitation_service.go`、`elicitation_store.go` | Elicitation 状态机、公共投影与私有记录、可注入 `ElicitationStore` 与内存实现。 |
| `errors.go`、`redact.go` | 稳定错误分类与脱敏：不把上游错误串、URL、token、凭据或内部 cause 暴露给调用方/序列化。 |

## 协议握手与版本协商

- 新版（2026-07-28 世代）：HTTP 传输默认 `NegotiationAuto` 先发送
  `server/discover`，请求 `_meta` 携带
  `io.modelcontextprotocol/protocolVersion`、`clientInfo`、
  `clientCapabilities`。成功且 `supportedVersions` 与本客户端支持列表
  （`2026-07-28`）有交集时进入 `modern`，不发送 `initialize` /
  `notifications/initialized`。之后每个请求与通知自动补全相同的 `_meta`
  envelope（调用方已提供的同名 `_meta` 键优先）。
- 旧版（2025 世代）：`initialize` 发送首选项 `2025-11-25`，校验服务器返回版本
  必须位于支持列表（`2025-11-25` / `2025-06-18` / `2025-03-26` /
  `2024-11-05` / `2024-10-07`），随后发送 `notifications/initialized`；
  HTTP 传输在 `initialize` 响应后为后续请求附加 `MCP-Protocol-Version`。
- `NegotiationAuto` 在 `server/discover` 返回 JSON-RPC 错误、非 401/403/5xx 的
  HTTP 错误、非法 discover 结果或版本无交集时回退 `initialize`；401/403、5xx、
  超时与网络错误不回退。`NegotiationLegacy` 直接 `initialize`；
  `NegotiationModern` 要求新版发现成功。
- 支持 `tools/list`（含 `nextCursor` 分页与 `ListAllTools` 防循环）与
  `tools/call`（完整结果经 `core.DecodeToolCallResult` 映射为 Go 结构）。

## Elicitation 新旧形态

### 请求解析与校验（`core`）

- 旧版（`legacy`）：`elicitation/create` params 直接作为 2025 形态解析；URL
  模式必须提供 `elicitationId`。accept/decline/cancel 与正式 JSON Schema
  表单子集校验（boolean / number / integer / string / enum / oneOf / 多选数组、
  `minLength`/`maxLength`/`minimum`/`maximum`/`minItems`/`maxItems`、
  `email`/`uri`/`date`/`date-time`、`required`、禁止额外字段、禁止类型强转）。
- 新版（`modern`，2026-07-28）：URL 模式省略 `elicitationId`；`input_required`
  结果中 `inputRequests` 的每项须为 `{method:"elicitation/create", params}`；
  同时支持仅提供 `requestState` 的 state-only 等待。
- 稀疏/危险 schema 拒绝：属性超过 100 个、不支持字段类型、未知 format、非
  object schema、数组缺少选项、密码/凭据类字段名或标题（对照基线
  `validateMcpElicitationRequest`）；URL 仅允许 `https` 或 localhost 的
  `http`，拒绝 userinfo、非 http(s) scheme 与空 host。
- `-32042`（`URLElicitationRequired`）协议错误的 `data.elicitations` 按旧版
  URL 形态解析并转为挂起项。

### 挂起 / 等待 / 恢复状态机（`ElicitationService` + `Client`）

状态集合：`pending` → `resolving` → `resolved`；终止分支 `declined` /
`canceled` / `timed_out`。另用 `SupersededBy` 拒绝已被新一轮替换的旧请求。

- 新版 `input_required`：`StartToolCall` 解析并校验 `inputRequests` 与私有
  `requestState`，写入 `ElicitationStore` 后返回公共 `PendingElicitation`；
  用户调用 `Resolve` 提交答案后，`ResumeToolCall` 以原调用参数 +
  `inputResponses` + 原样 `requestState` 重发 `tools/call`。多轮继续受
  `MaxRounds`（默认 10）限制。`CallTool(Interactive:true)` 自动执行
 挂起 → 等待 → 恢复循环；非交互 `CallTool` 返回 `InputRequiredError`。
- state-only `input_required`：公共投影 `ContinuationOnly=true`、`Requests` 为空；
  用户提交 `{ "$continuation": { action: "accept" } }`（本地控制键，不发送到服务端），
  恢复时发送 `inputResponses: {}` 与原样 `requestState`。
- 旧版 server→client `elicitation/create`：客户端在读循环中把请求交给
  状态机，原 `tools/call` 保持挂起；用户 `Resolve` 后回填
  `ElicitResult`（accept 带表单内容，decline / cancel 无内容）。超时或取消时
  向服务端返回 `{action:"cancel"}`。
- `-32042` URL 要求：挂起后仅 accept 才重试原 `tools/call`（且不附带
  `inputResponses` / `requestState`）；decline/cancel、超时均不重试。
- 超时：`CallOptions.Deadline` 优先，其次调用方 context deadline，最后
  `ElicitationServiceOptions.DefaultTimeout`（默认 5 分钟）。到期置
  `timed_out` 并返回 `ErrorKindTimeout`。
- 取消：`ElicitationService.Cancel`、`Wait`/`CallTool` 的 context 取消、
  以及用户 `action:"cancel"` 置 `canceled` 并返回 `ErrorKindCanceled`。
- 用户拒绝：`action:"decline"` 置 `declined` 并返回 `ErrorKindUserDeclined`。
- 首胜与幂等：`Resolve` 以 `resolutionRequestID` + 响应哈希实现首个提交生效；
  同一 id 同一答案幂等返回，同一 id 不同答案返回冲突，不同 id 再次提交被拒绝；
  存储层以版本号 CAS 保证并发安全。
- 禁止自动填答：`Secret` 类字段不进入表单；状态机不会使用 schema `default`
  或任何默认值代答，也不会在无用户输入时自动恢复调用。

### 隐私与存储

- `requestState` 为包内未导出类型（`requestState`），只存在于私有
  `elicitationCheckpoint` / `elicitationRecord` 中；不在 `PendingElicitation`、
  `InputRequiredError`、`CallOptions`、错误消息、JSON 序列化或日志中公开。
  用户提交的表单答案同样只在私有记录与恢复请求中出现。
- `ElicitationStore` 为可注入接口，接收不透明 `[]byte` 载荷与 CAS 版本：

  ```go
  type ElicitationStore interface {
      Create(ctx context.Context, id string, payload []byte) error
      Get(ctx context.Context, id string) (payload []byte, version uint64, err error)
      Update(ctx context.Context, id string, expectedVersion uint64, payload []byte) (version uint64, err error)
      Delete(ctx context.Context, id string) error
  }
  ```

  本包提供 `MemoryElicitationStore` 用于测试与单进程使用；LOBE-827 新增
  `internal/platform/redis/mcpelicitation.Store`（版本 CAS、TTL、opaque payload）
  与 `app.NewRedisMCPElicitationStore` 适配器，并由 `ConnectorToolService` 的
  `StartConnectorToolCall`/`GetConnectorToolCall`/`ResolveConnectorToolCall`/
  `CancelConnectorToolCall` RPC 接入远程 `input_required` 交互恢复（含 caller binding
  哈希校验）。edge 装配在 `REDIS_URL` 启用时注入该 store；不直接耦合外部服务。

## 错误分类与脱敏

`ErrorKind` 至少区分：

- `protocol`：JSON-RPC 错误、非法结果结构、HTTP 4xx/5xx（非鉴权）。
- `network`：连接失败、流关闭、IO 错误。
- `timeout`：请求或等待超时（`errors.Is(err, context.DeadlineExceeded)` 为真）。
- `canceled`：调用方/会话取消或 MCP `cancel`（`errors.Is(err, context.Canceled)` 为真）。
- `user_declined`：用户明确拒绝（`action:"decline"`）。

另有 `auth`（401/403）、`invalid_argument`、`not_found`、`conflict`、
`failed_precondition`、`unsupported`、`internal`。`Error` 仅含
`Kind` / `Message` / `Code` / `Op`，不保存原始 cause；上游 JSON-RPC
`error.message`、HTTP 响应体与底层网络错误串一律不进入错误消息或日志。
`Redactor` 额外屏蔽配置的敏感 Header/query 值、URL userinfo、Bearer/Basic
Token、JWT 与 `token=` / `api_key=` / `password=` 等键值形态。

## 测试

测试不访问外网，也不依赖 PostgreSQL：

- `core/*_test.go`：版本协商、JSON-RPC 封包、`tools/list` / `tools/call`
  结果映射、表单/URL 新旧形态解析与非法 schema/响应拒绝。
- `client_test.go`：旧版/新版/自动回退握手、请求 `_meta` envelope、分页、
  内容映射、错误分类与脱敏。
- `transport_streamable_http_test.go`：真实 `httptest` 服务上的 JSON/SSE
  响应、`Mcp-Session-Id` / `MCP-Protocol-Version` / Header、SSE 内双向
  server→client 请求、HTTP 错误与超时。
- `transport_sse_test.go`：旧版 SSE 端点发现、POST 消息与 SSE 回包、跨源
  端点拒绝、HTTP 错误脱敏、断流失败。
- `transport_stdio_test.go`：`net.Pipe` 换行帧、经 `DeviceStdioRelay` 预留
  接口取得流的旧版会话与 Elicitation。
- `elicitation_test.go` / `elicitation_store_test.go`：现代挂起/恢复、多轮、
  state-only、旧版 server 请求、`-32042` URL、超时/取消/拒绝、首胜并发、
  隐私投影、存储注入与跨实例恢复。

```bash
go test -p 1 -count=1 ./internal/domain/integration/mcp/...
```

## 未实现项（范围外）

- 真实 OAuth/OIDC 授权回调与 token 刷新；真实 Connector RPC 语义未改动。
- 真实 `lobe-gateway` 路由、设备隧道与远程设备 Stdio 进程管理（仅保留
  `DeviceStdioRelay` 接口与基于任意 `io.ReadWriteCloser` 的 stdio 帧传输）。
- 真实 MCP Apps UI 渲染、Composio 工具/账号执行、Prompts/Resources/Sampling
  业务调用与完整 MCP 生态方法集。
- PostgreSQL 版 `ElicitationStore`（Redis 版已交付并以 store 注入 edge 装配）；
  分布式 Wait 唤醒 worker 仍延后：跨进程 `Wait` 需由外部存储变更唤醒或重新
  调用 `Get`/`Wait`（当前状态与幂等答案在 Redis 中可跨实例恢复）。
