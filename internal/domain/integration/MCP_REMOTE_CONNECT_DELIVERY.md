> **历史快照**：本文记录 LOBE-806 交付当时的实现与装配状态；当前 `ConnectorToolService` 已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/integration/api/README.md` 为准；历史门禁证据与数字保持原样。

# LOBE-806（L3 integration MCP 远程连接与工具调用接线）交付报告

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-mcp-connect-s`
- 分支：`refactor/native-layer3-integration-mcp-connect-s`（未 push）
- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  （`refactor/native-backend`），基线 SHA
  `6d2a5822be9d8ad0f34bced2b966c527311fdfc8`
  （`git merge-base --is-ancestor 6d2a582... HEAD` exit 0）
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准 `5270b46b30a`）
- 交付实现 commit：
  `9cf9b7229ae1e476c50c80e6bd71b35ee6bfc010`
  `✨ feat(integration): wire remote MCP connector sync and tool calls (LOBE-806)`
- 本交付报告随后以 docs commit 落在同一分支；最终分支 HEAD 以
  `git rev-parse HEAD` / 任务评论为准（不编造）。
- 范围：在现有 `ConnectorToolService` 上接入 LOBE-796 的 Go 原生 `mcp` 包与
  integration 域 Connector 持久化，交付远程 HTTP/SSE MCP 的：
  URL/连接配置校验、`platform/ssrf` 防护、KeyVault 凭据解密（静态凭据与 OAuth
  accounts）、`tools/list` 同步 `user_connector_tools`、按已同步工具执行
  `tools/call` 并映射 MCP 结果/错误、作用域/权限判定与错误脱敏；新增 2 个
  ConnectRPC 方法并重新生成 Go/Rust/TS。未新增表字段、未修改既有 Connector /
  ConnectorOAuth / AgentMail 等 RPC 语义。

## 2. 新增/修改文件

- `proto/lobehub/v1/integration/connector_tool.proto`：扩展 `ConnectorToolService`
  - `SyncRemoteConnectorTools(SyncRemoteConnectorToolsRequest) returns
    (SyncRemoteConnectorToolsResponse)`
  - `CallConnectorTool(CallConnectorToolRequest) returns (CallConnectorToolResponse)`
  - 新增消息：`SyncRemoteConnectorToolsRequest` / `Response`、
    `CallConnectorToolRequest` / `Response`、`ConnectorToolCallResult`、
    `ConnectorToolCallContent`、`ConnectorToolResourceContent`。
- `gen/go`、`gen/ts`、`gen/rust`：`make gen` 重新生成（未手改）。
- `internal/domain/integration/app/connector_mcp.go`：
  `ConnectorToolService` 的远程 MCP 实现：
  - `SyncRemoteConnectorTools` / `CallConnectorTool`；
  - `resolveManagedConnector` / `resolveRunConnector`：严格 user/workspace/agent/topic
    作用域与维护权限；
  - `resolveConnectorMCPTarget`：连接类型/URL 校验、`core.ValidateConnectorMCPURL`、
    `platform/ssrf` 预检与 SSRF-safe HTTP client；
  - `resolveConnectorMCPCredentials`：静态 bearer/apikey/header、legacy oauth2、
    `{type:'oauth2', accounts:[...]}`、`link_id` 账户选择、`metadata.customHeaders`、
    缺失/过期/error/reconnect_required/cipher 缺失失败；
  - `newConnectorMCPClient`：`/sse` 走旧版 SSE（legacy 协商），其余走 Streamable
    HTTP（auto 协商）；Headers/Secrets 注入 MCP client；
  - `buildRemoteSyncInputs` / `mapMCPToolCallResult` / `mapMCPError` /
    `markConnectorError`。
- `internal/domain/integration/app/connector_tool_service.go`：新增
  `WithConnectorToolSecretCipher` / `WithConnectorToolSSRFConfig` /
  `WithConnectorToolMCPTimeout` 选项字段；抽取 `syncToolCatalog` 复用现有
  `SyncConnectorTools` 的校验、upsert/replace、状态更新与列表逻辑。
- `internal/domain/integration/app/connector_mcp_test.go`：OAuth 账户选择、静态与
  OAuth 凭据/过期/重连校验、MCP 工具→同步输入映射、结果映射、错误分类脱敏单测。
- `internal/domain/integration/store/connector_scope_store.go`：新增
  `GetRunVisibleByID`（复用 `connectorRunScopeConditions` +
  `connectorAgentNarrowingConditions`）与 `GetVisibleCredentialsCiphertext`
  （唯一密文读取入口，不进入响应投影）。
- `internal/domain/integration/core/connector_scope.go` /
  `connector_scope_test.go`：新增 `InferConnectorToolCRUDType`（对照基线
  `src/libs/mcp/utils.ts:66`）及测试。
- `internal/domain/integration/api/connector_tool_handler.go`、
  `connector_mcp_mapping.go`、`support.go`：新增两个 RPC handler、proto 结果映射；
  新增 `WithMCPSSRFConfig` / `WithMCPTimeout` HandlerOption；将 `WithSecretCipher`
  注入 `NewConnectorToolHandler`。
- `internal/domain/integration/api/connector_mcp_handler_test.go` +
  `mcp_fake_test.go`：本地 fake Streamable HTTP / 旧版 SSE MCP server + 真实 PG
  临时库端到端测试。
- `internal/domain/integration/README.md`：更新能力说明、基线、目录、proto 列表、
  作用域规则、验证说明与未实现项。

## 3. 基线 file:line 契约与表映射

| 基线对象 | 基线 file:line | 本实现 |
| --- | --- | --- |
| `buildConnectorMcpParams` / `buildHttpAuthFromCredentials` | `apps/server/src/services/connector/sync.ts:85,140` | `app/connector_mcp.go` `resolveConnectorMCPTarget` / `resolveConnectorMCPCredentials`：HTTP/SSE 端点、bearer/apikey/header、legacy oauth2 与 accounts 解密、`metadata.customHeaders` 合并；stdio/cloud 显式拒绝；SSRF-safe client 注入 transport |
| `listConnectorToolSyncInputs` / `syncConnectorToolsById` | `apps/server/src/services/connector/sync.ts:293,428` | `SyncRemoteConnectorTools`：`ListAllTools`（分页上限 100）、工具名→`connector_tools` 映射、`InferConnectorToolCRUDType`、保留 `mandatoryApproval`、成功置 connected / 远端失败置 error |
| `callConnectorToolById` / `runConnectorTool` | `apps/server/src/services/connector/exec.ts:361,655` | `CallConnectorTool`：仅已同步且可用工具可调用；disabled 拒绝；`unattended` 拒绝 needs_approval/mandatory；`tools/call` 非交互执行；`isError` 作为结果返回；超时/取消/远端错误分类脱敏 |
| `resolveConnectorAccount` / `resolveLinkedCall` | `apps/server/src/services/connector/links.ts:99,134` | `selectOAuthMCPCredentials`：无 `link_id` 选首个 connected（否则首个），显式 `link_id` 不存在返回 NotFound；legacy 单值 oauth2 读取为 `lnk_default`；账户 error/过期/重连标记 fail closed |
| `inferCrudType` | `src/libs/mcp/utils.ts:66` | `core/connector_scope.go` `InferConnectorToolCRUDType`（delete > update > read > write 前缀匹配） |
| `ConnectorToolModel.replaceCatalog` / `syncTools` | `packages/database/src/models/connectorTool.ts:173,176` | 复用 `ConnectorToolStore.ReplaceCatalog` / `UpsertMany`（经 `syncToolCatalog`）：manifest 字段覆盖、用户 permission/审批/limit 保留、`replace_catalog` 删除普通 auto 工具并 tombstone 带设置工具 |
| `ConnectorLinkModel` 解密/账户结构 | `packages/database/src/models/connectorLink.ts:190,248,295` | 复用 `integration.SecretCipher`（`KeyVaultCipher`）解密 `user_connectors.credentials`；OAuth `{type:'oauth2', accounts:[...]}` 只读选择，不写明文、不改账户写入语义 |
| `connector.syncTools` / `connector.callTool` tRPC 入口 | `apps/server/src/routers/lambda/connector/index.ts:758` 及以上 `run.ts` | `ConnectorToolService` 新增 `SyncRemoteConnectorTools` / `CallConnectorTool` RPC，经 `ConnectorToolHandler` 暴露；不改既有 `SyncConnectorTools` 等 RPC 语义 |
| `MCPClient` HTTP/SSRF/auth headers | `src/libs/mcp/client.ts:311-321` | `newConnectorMCPClient` 使用 `mcp.NewStreamableHTTPTransport` / `mcp.NewSSETransport` + `ssrf.Client.HTTPClient()`；`mcp.ClientOptions.Secrets` 含解密出的 token/header 值 |
| 冻结表 | `db/schema.sql` | 只使用既有 `public.user_connectors`（`mcp_server_url`、`mcp_connection_type`、`credentials`、`oidc_config`、`metadata`、`is_enabled`、`status`、作用域列）与 `public.user_connector_tools`；作用域校验 `agents`/`topics`/`topic_shares`/`workspace_members`；无新迁移/无新字段 |

## 4. 验收门禁原始输出

命令均在 worktree 根目录执行，PATH 固定为：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 4.1 `go test -p 1 -count=1 ./internal/domain/integration/...`（exit 0）

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	19.371s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.093s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	22.940s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.014s
```

### 4.2 `go vet ./internal/domain/integration/...`（exit 0）

```text
(no output)
VET_EXIT=0
```

### 4.3 `golangci-lint run ./internal/domain/integration/...`（exit 0）

```text
0 issues.
```

### 4.4 `go build ./...`（exit 0）

```text
(no output)
BUILD_EXIT=0
```

### 4.5 `CGO_ENABLED=0 go build ./...`（exit 0）

```text
(no output)
CGO0_BUILD_EXIT=0
```

### 4.6 `make gen-check`（exit 0）

```text
cd proto && buf generate
sqlc generate
```

### 4.7 附加 proto 校验 `cd proto && buf lint` / `buf breaking --against buf.baseline.bin`（exit 0）

```text
BUF_LINT_EXIT=0
BUF_BREAKING_EXIT=0
```

### 4.8 临时库与基线库检查

```text
$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1"
(empty)
$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

说明：integration api/store 测试创建的 `lobe_native_integration_*` 临时库已由
`pgtest` 退出清理，无残留；未触碰/删除 `lobechat_test_hl`。本交付未新增/删除迁移，
未在测试外连接外部网络。

### 4.9 Git 卫生检查（实现 commit 后）

```text
$ git rev-parse HEAD
9cf9b7229ae1e476c50c80e6bd71b35ee6bfc010
$ git merge-base --is-ancestor 6d2a5822be9d8ad0f34bced2b966c527311fdfc8 HEAD; echo $?
0
$ git branch --show-current
refactor/native-layer3-integration-mcp-connect-s
$ git ls-remote --heads origin refactor/native-layer3-integration-mcp-connect-s
(empty — 未 push)
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite status --short
(empty — 主线 worktree 未写入)
```

本报告作为紧随其后的 docs commit 提交后，worktree 保持干净；最终 HEAD 以任务
评论中的 `git rev-parse HEAD` 为准。

## 5. 测试覆盖摘要

- `api/connector_mcp_handler_test.go`（真实 PG 临时库 + ConnectRPC h2c + 本地 fake
  MCP HTTP/SSE）：
  - Streamable HTTP：静态 bearer 凭据经 cipher 解密后用于远程鉴权；tools/list 同步
    3 个工具及 description/inputSchema/outputSchema/crud 映射；tools/call 文本+
    structuredContent 结果与 `isError` 结果映射；disabled/未同步工具在本地拒绝且不
    触达远端；远端 JSON-RPC 错误脱敏并映射 Unavailable；远端 401 映射
    FailedPrecondition 且 connector status 变 error；恢复 token 后重连成功；停用
    connector 本地拒绝。
  - 旧版 HTTP+SSE：OAuth 账户缺少凭据时 fail closed 且无网络请求；Apply
    ConnectorAuthorization 后 SSE 同步/调用携带解密 accessToken；UpdateLinkCredentials
    后新 token 生效；未知 linkId NotFound；`replace_catalog` 刷新保留
    needs_approval 权限、更新 description/schema、删除 auto 行、tombstone 带审批
    工具；重复同步幂等；过期 OAuth token 不触达远端；无 cipher 时 fail closed。
  - 作用域/权限/边界：workspace public 连接由非 viewer 成员同步/调用成功；viewer
    被拒绝且不触达远端；private workspace / personal 对他人 NotFound；private
    agent 的 private 连接仅 owner 在 own direct topic 可调用；agent-owned 连接需
    匹配可用 agent；缺 agent 或他人 agent 不泄露；SSRF 拒绝 metadata 地址与
    loopback（默认策略）；无 URL/stdio 配置错误；Caller timeout 映射
    DeadlineExceeded；cancel 映射 Canceled。
- `app/connector_mcp_test.go`：OAuth 账户选择（connected/显式/legacy/empty/error）、
  apikey/header 凭据与非法 header、OAuth 过期/reconnect_required 与 secret 列表、
  MCP Tool→SyncConnectorToolInput 映射（CRUD/mandatoryApproval/outputSchema）、
  ToolCallResult 全字段映射、MCP error 分类脱敏。
- `core/connector_scope_test.go`：`InferConnectorToolCRUDType` 前缀优先级与大小写。
- 既有 integration api/app/store/mcp/tools 测试全部通过。

## 6. 差异与未实现项

- 不实现真实 OAuth/OIDC 授权回调、token exchange/自动 refresh 调度或后台工具列表
  刷新 worker；远程调用只按需同步执行 `tools/list`/`tools/call`，OAuth 凭据缺失/
  过期/账户 error/`reconnect_required` 一律 fail closed；不汇总多账户工具目录
  （`refreshCatalog` 多账户合并未做）。
- 不实现 stdio / cloud MCP、`lobe-gateway` 设备隧道/远程设备进程管理、MCP Apps UI
  渲染或 Composio 账号/工具执行；仅支持 `mcp_server_url` 指向的 HTTP（含旧版
  `/sse`）远程连接。
- 不实现交互式 Elicitation 或 `input_required` 恢复；远程 `tools/call` 非交互，
  `input_required` 返回 FailedPrecondition，未引入 Redis/PG Elicitation 持久化。
- 不实现 `tools/list` 之外的 MCP Prompts/Resources/Sampling 业务调用、工具结果中的
  image/audio 上传对象存储处理、Market telemetry/tool-call 报表、自动后台 stale
  刷新、metadata `capabilities.events` 更新或 marketplace tool policy 映射。
- 不修改既有 `ConnectorService` / `ConnectorOAuthService` / `ConnectorToolService`
  原有 RPC 语义；不新增数据库迁移/表/字段；未接 `cmd/lobe-core` 之外的 gateway/worker
  逻辑（`ConnectorToolHandler` 已在现有 edge 装配中自动获得新 RPC）。
