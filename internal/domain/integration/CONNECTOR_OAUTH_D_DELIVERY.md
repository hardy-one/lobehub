> **历史快照**：本文记录 LOBE-756 交付当时的装配状态；当前 integration 域 14/15 个有 RPC 的服务（`ConnectorService`、`ConnectorOAuthService`、`ConnectorToolService`、`ConnectorScopeService` 等）均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/integration/api/README.md` 为准；历史门禁证据与数字保持原样。

# LOBE-756（L3 integration 域 D）交付报告

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-connector-d`
- 分支：`refactor/native-layer3-integration-connector-d`（未 push）
- 主线基线：
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支
  `refactor/native-backend`），基线 SHA
  `321af90f25b8e93e7a64a8478eba362706484077`
  - `git log --oneline -2`（创建时）：

    ```text
    321af90f25b 🔀 merge(integration): integrate Layer 3 integration plugin skill C (LOBE-750)
    1ddac59aa29 🔀 merge(identity): integrate Layer 3 identity notify OIDC C (LOBE-749)
    ```

- 交付实现 commit：
  `588a329153c1932b876a284b9e21c74726bea0d2`
  `✨ feat(integration): add connector OAuth tools and scope stores APIs (LOBE-756)`
- 本交付报告随后以 docs commit 落在同一分支；分支 HEAD 以 `git log -1` 为准。
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准 `5270b46b30a`）。

## 2. 范围与文件

- 新增独立 proto（不改既有 `connector.proto` 的 `ConnectorService` 行为）：
  - `proto/lobehub/v1/integration/connector_oauth.proto`：`ConnectorOAuthService`
    8 个 RPC（`ListConnectorLinks`、`GetConnectorLink`、`ApplyConnectorAuthorization`、
    `UpdateConnectorLinkCredentials`、`UpdateConnectorLinkStatus`、
    `RenameConnectorLink`、`RemoveConnectorLink`、`RevokeConnectorOAuth`）。
  - `proto/lobehub/v1/integration/connector_tool.proto`：`ConnectorToolService`
    7 个 RPC（`ListConnectorTools`、`QueryConnectorTools`、`GetConnectorTool`、
    `SyncConnectorTools`、`DeleteConnectorToolsNotIn`、
    `UpdateConnectorToolPermission`、`ResetConnectorToolPermissions`）。
  - `proto/lobehub/v1/integration/connector_scope.proto`：`ConnectorScopeService`
    9 个 RPC（`CountPrivateConnectorBindings`、`ListConnectorBaseHolders`、
    `MoveConnectorToBase`、`ChangeConnectorVisibility`、`ResolveConnectors`、
    `ResolveConnectorToolSets`、`ListConfigurableConnectors`、
    `UpdateConnectorMetadataIfContains`、`DeleteConnectorIfMetadataContains`）。
  - 生成物：`gen/go/lobehub/v1/integration/connector_{oauth,tool,scope}{,_grpc}.pb.go`、
    `gen/go/.../integrationv1connect/connector_{oauth,tool,scope}.connect.go`、
    `gen/ts/lobehub/v1/integration/connector_{oauth,tool,scope}_{pb,connect}.ts`、
    `gen/rust/lobehub/v1/integration/lobehub.v1.integration{,.tonic}.rs`。
- Core（无 I/O）：
  - `core/connector_scope.go` + `core/connector_scope_test.go`：OAuth/link/tool 字段校验、
    display name 派生/唯一命名、`baseIdentifierLockKey`、advisory lock key、tool-set
    排序优先级、`connectorToolIdentifier` 与 reserved identifier 冲突规避、configurable
    connectors 选择。
- Store（真实 PostgreSQL）：
  - `store/connector_link_store.go` + `connector_link_store_test.go`
  - `store/connector_tool_store.go` + `connector_tool_store_test.go`
  - `store/connector_scope_store.go` + `connector_scope_store_test.go`
  - `store/errors.go`（`ErrConnectorLinkNotFound` / `ErrConnectorLinkNameTaken` /
    `ErrConnectorToolConflict` / `ErrCipherUnavailable` 与
    `user_connector_tools_connector_tool_unique` / pkey 映射）
  - `store/fixtures_test.go`（清理 `user_connector_tools` / `topic_shares` /
    `chat_groups`）
- App：
  - `app/connector_link_service.go`、`app/connector_tool_service.go`、
    `app/connector_scope_service.go`、`app/connector_access.go`
  - `app/errors.go`（新增 sentinel 映射）、`app/app_test.go`
- API：
  - `api/connector_oauth_handler.go`、`api/connector_tool_handler.go`、
    `api/connector_scope_handler.go`、`api/connector_ext_mapping.go`
  - `api/connector_oauth_handler_test.go`、`api/connector_tool_handler_test.go`、
    `api/connector_scope_handler_test.go`
  - `api/support_test.go`（新 handler 挂载与客户端）、`api/fixtures_test.go`
- 文档：`internal/domain/integration/{README.md,store/README.md,api/README.md,app/README.md}`。
- 表：仅使用冻结 schema 的 `public.user_connectors`（`credentials` 加密 OAuth accounts、
  `token_expires_at`、`metadata`、`visibility`、`agent_id`）与
  `public.user_connector_tools`，并读取 `public.users` / `public.agents` /
  `public.topics` / `public.topic_shares` / `public.chat_groups` 做作用域/授权者展示；
  **不新建表/字段**。

## 3. 基线映射（file:line）

| 基线对象 | 基线位置 | 本实现 |
| --- | --- | --- |
| `ConnectorLinkModel`（加密 accounts、legacy `lnk_default`、`applyAuthorization`、`updateCredentials`、`updateStatus`、`rename`、`remove`、`listByConnectorIds`、`findById`） | `packages/database/src/models/connectorLink.ts:174,248,285,295,354,376,389,409`、`packages/types/src/connector.ts` | `store/connector_link_store.go:107-902`；`app/connector_link_service.go:108-366`；proto `connector_oauth.proto`；API `api/connector_oauth_handler.go:17-290` |
| `ConnectorToolModel`（findById、upsertMany、replaceCatalog、syncTools、deleteToolsNotIn、updatePermission、queryByConnector/Ids、queryAllByConnectorIds、findByToolName） | `packages/database/src/models/connectorTool.ts:52,150,167,173,176,286,294,301,322,343,363` | `store/connector_tool_store.go:159-691`；`app/connector_tool_service.go:64-320`；proto `connector_tool.proto`；API `api/connector_tool_handler.go:18-252` |
| `connectorAccessScope` / `connectorRunScope` / `connectorAgentConfigScope` | `packages/database/src/models/connectorScope.ts:17,131,183` | `store/connector_scope_store.go:75-219`（scope predicates）、`244-305`（`GetVisibleByID`/`UpdateVisibleStatus`）、`665-895`（resolve/configurable） |
| `countPrivateConnectorBindings` | `packages/database/src/models/connectorPrivateBindings.ts:14` | `store/connector_scope_store.go:235-333`；`app/connector_scope_service.go:62-89`；API `CountPrivateConnectorBindings` |
| `pickConnectorByPriority` / `pickConnectorToolSets` / `queryReservedToolIdentifiers` / `selectConnectorToolSets` / `pickConfigurableConnectors` / `listConfigurableConnectors` | `packages/database/src/models/connectorToolSets.ts:54,77,113,135,179,206`、`packages/types/src/connectorToolIdentifier.ts` | `core/connector_scope.go:249-419`；`store/connector_scope_store.go:665-895` |
| `baseIdentifierLockKey` / `sameBaseVisibility` / `claimBaseIdentifier` / `moveToBaseUnlessIdentifierHeld` / `changeBaseVisibilityUnlessHeld` | `packages/database/src/models/connectorIdentifierClaim.ts:35,51,134,167,205` | `core/connector_scope.go:186`（lock key）；`store/connector_scope_store.go:335-616`；API `ListConnectorBaseHolders` / `MoveConnectorToBase` / `ChangeConnectorVisibility` |
| `deleteIfMetadataContains` / `updateMetadataIfContains` | `packages/database/src/models/connectorMetadataGuard.ts:20,42` | `store/connector_scope_store.go:896-986`；API `UpdateConnectorMetadataIfContains` / `DeleteConnectorIfMetadataContains` |
| OAuth 账户路由（`accounts.ts`/`startOAuth`/`oauthResult`/`renameLink`/`deleteLink`/`run.ts` `listForRun`/`resolveForRun`/`getLocalCallToken`） | `apps/server/src/routers/lambda/connector/{accounts.ts,run.ts,procedures.ts,index.ts}` | 拆为域 D 的 `ConnectorOAuthService` / `ConnectorToolService` / `ConnectorScopeService` 独立 RPC；不修改既有 `ConnectorService` 6 个 RPC |

## 4. 关键行为与差异说明

- **OAuth 账户/令牌**：复用 `user_connectors.credentials` 加密 JSON
  `{type:'oauth2', accounts:[...]}`。写路径事务内 `SELECT ... FOR UPDATE` 锁 connector
  行、严格解密并整表重写；`idToken` 在入库前剥离；`token_expires_at` 写入所有账户
  `expiresAt`（epoch ms）最小值；响应 `ConnectorLink` 不含 credentials，`expired` 由注入
  时钟计算；删空账户清空 `credentials`/`token_expires_at` 并把 connector 置
  `disconnected`；静态 bearer/apikey/header 凭证读取为无账户且不会被 link 写路径破坏。
- **工具元数据**：`SyncConnectorTools` upsert 只覆盖 manifest 字段，保留用户字段
  （permission / is_work_artifact / work_artifact_config / limit_config）；
  `replace_catalog` 删除未列出普通 auto 行、给用户设置/审批 tombstone 打
  `{"unavailable":true}` 并同步 connector 为 `connected`；失败事务回滚。排序固定
  `(user_connector_id, tool_name)`。
- **私有绑定 / identifier claim / scope**：运行期解析实现 agent-owned > mounted > base、
  owner 的 workspace-private > personal > shared；私有 agent 的 owner 仅在 own direct
  topic（排除 group/channel/bot/agent_share/share visitor，且无 link share）才获得
  private + personal 行；私有/personal tool set 使用带 row id 后缀的 `toolIdentifier`，
  与字面 identifier 冲突时退化为完整 row id；base identifier 写路径通过
  `pg_advisory_xact_lock(hashtext(...))` 串行化；`CountPrivateConnectorBindings` 校验
  agent 在调用者作用域可用；metadata guard 以 `metadata @> match` 条件写入并排除
  `agentEval` 行/标记。
- **作用域/权限**：`personal` 为 `(user_id, workspace_id IS NULL)`；workspace 读要求活跃
  成员，写拒绝 viewer；private connector 行对非创建者（含 owner）隐藏；public 行按
  `CanMaintainConnector` 允许非 viewer 成员维护；`ChangeConnectorVisibility` 仅创建者。
- **身份/错误映射**：仅从 `kernel.ActorContext` 取 user/workspace；请求不携带 caller；
  新增 sentinel 映射：`ErrConnectorLinkNotFound` → `NotFound`、
  `ErrConnectorLinkNameTaken` → `AlreadyExists`、`ErrConnectorToolConflict` →
  `AlreadyExists`、`ErrCipherUnavailable` → `FailedPrecondition`；workspace 非成员/
  viewer 写 → `PermissionDenied`；非法枚举/字段/UUID → `InvalidArgument`。

## 5. 验收命令原始输出

以下命令均在 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-integration-connector-d`
上执行，退出码均为 0：

```text
$ go test -p 1 -count=1 ./internal/domain/integration/...
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	33.407s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	24.595s
EXIT=0

$ go vet ./internal/domain/integration/...
VET_EXIT=0

$ golangci-lint run ./internal/domain/integration/...
0 issues.
LINT_EXIT=0

$ go build ./...
GO_BUILD_EXIT=0

$ CGO_ENABLED=0 go build ./...
CGO0_BUILD_EXIT=0

$ make gen-check
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0

$ cd proto && buf lint && buf breaking --against buf.baseline.bin
(no output) exit 0

$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_integration_%' ORDER BY 1;"
(no rows) QUERY_EXIT=0
```

真实 PG 测试矩阵摘要：

- `connector_link_store_test.go`：base64 fake keyvault 密文不泄露 token、`idToken` 不入库、
  `token_expires_at` 最早值、legacy 单值读取/刷新、静态凭证原样保留、授权创建/去重/
  重授权/命名冲突/身份清除、删除最后一个账户清空凭据并置 disconnected、`RemoveAll`、
  personal/workspace/private/跨用户隔离、并发刷新保留所有轮换 token、nil DB/缺 cipher。
- `connector_tool_store_test.go`：upsert/replace catalog 用户字段保留、auto 删除与
  tombstone/恢复、disabled/unavailable 过滤、稳定排序、按 id/name 查询、权限更新/reset、
  prune、事务回滚与非法输入、personal/workspace/private/跨 workspace 隔离、`AgentRun`
  读 personal 工具而写仍严格。
- `connector_scope_store_test.go`：私有绑定计数、base holders 可见性、`ClaimBaseIdentifier`
  替换/删除、move-to-base 成功/冲突、visibility 变更冲突与并发只允许一人成功、metadata
  guard match/mismatch/agentEval、tool-set 前缀冲突/重复 shared 保留低 id/owner 私有
  topic 各种共享面排除、agent-owned/mounted 优先级、configurable connectors。
- API 测试（httptest/h2c + 真实 PG）：3 个新服务全部 RPC 的 missing actor/anonymous/nil DB；
  personal 与 workspace 生命周期、凭据不泄露（响应 JSON 与 DB 密文）、unique/visibility
  冲突、viewer/非成员/跨 workspace 隔离、缺 cipher `FailedPrecondition`。

临时库清理：`pgtest.Run` 创建 `lobe_native_integration_store_*` /
`lobe_native_integration_api_*`，运行结束 `DROP DATABASE ... WITH (FORCE)` 并检查同前缀
残留；上述查询无残留行；测试不触碰 `lobechat_test_hl`。

## 6. 差异与缺口

- 不实现真实 OAuth 授权/回调 HTTP 路由与外部 token exchange/refresh 调度；本交付的
  `ApplyConnectorAuthorization` / `UpdateConnectorLinkCredentials` 接收已完成授权的
  结果并持久化加密账户。
- 不实现外部 MCP manifest 拉取、MCP 远程连接、工具执行、Composio 账号/投影或后台
  同步 worker；工具接口只同步/查询/管理本地 `user_connector_tools` 元数据。
- 不实现 `connectorEval` 数据集隔离与 eval tool 模型（`connectorEval.ts` 不在本任务
  基线模型清单内）。
- 不实现 agent 绑定/挂载写路径（`bindAgent` / `copyToAgent` / `mountToAgent` 复制工具行、
  解绑、`syncOwnedVisibility` 等）；agent-owned/mounted 行仅参与只读运行期解析、
  私有绑定计数、`MoveConnectorToBase` 与 metadata guard。
- 既有 `ConnectorService` 6 个 RPC 行为保持不变（仍只覆盖 base 行）；未把其内部
  create/update 改为使用新的 identifier advisory lock（`ConnectorScopeService` 提供
  独立的 race-safe move/visibility RPC）。
- 不实现完整 cloud RBAC `PermissionEvaluator` 的 `admins_only` connector member policy、
  workspace audit log 或 agent `edit` 细粒度权限矩阵；当前沿用 workspace 角色 +
  creator/owner/public 行维护规则。
- 未挂载到 `edge/server` / `cmd/lobe-core`（由后续装配任务完成）；不修改 Node 源码、
  `packages/**` 或数据库迁移。
