> **历史快照**：本文记录 LOBE-778 交付当时的实现与状态；当前 identity 域 11/11 服务均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/identity/api/README.md` 与 `internal/edge/assembly/README.md` 为准；历史门禁证据与数字保持原样。

# L3 identity 域 D 交付报告（LOBE-778，OAuth/OIDC 授权服务持久化）

## 1. 基线与范围

- 基线主 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支 `refactor/native-backend`）
- 启动前确认基线 SHA：`0b1bc558697ff14dd6e3df2fa148ee77d905a29c`（`0b1bc558697`）
- 任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-identity-oauth-d`
- 任务分支：`refactor/native-layer3-identity-oauth-d`
- 实现提交 SHA：`0a4479145a6421af68847bd5394a4035db6a7f29`（`✨ feat(identity): add OAuth/OIDC authorization server stores and APIs (LOBE-778)`）；报告文档提交 SHA 见 LOBE-778 任务文档/交付评论（未 push，worktree 干净）

范围：新增独立 `proto/lobehub/v1/identity/oauth_server.proto`（不改既有 `oidc.proto`/`oauth_handoff` RPC 语义与既有 identity 服务行为），实现冻结 schema 八张 OAuth/OIDC 授权服务表的 `core`/`store`/`app`/`api` 四层持久化与 ConnectRPC 管理 API：

- `oidc_authorization_codes`：授权码创建（一次性明文返回）/ 原子消费 / 过期 / 重放撤销 grant artifacts。
- `oidc_access_tokens`：access token 发放 / 校验（active + 记录，无明文）/ 撤销 / 过期。
- `oidc_refresh_tokens`：refresh token 发放 / 校验 / 轮换 / grace / reuse 检测与 family 撤销 / 撤销 / 过期。
- `oidc_grants`：grant upsert（冲突不覆盖他人行）/ 查询 / 列表 / 撤销并级联 artifacts。
- `oidc_consents`：consent 授予/更新 / 查询 / 列表 / 撤销（`text[] scopes`）。
- `oidc_interactions`：interaction capability 创建/读取/更新/删除与过期。
- `oidc_sessions`：provider session capability 创建/读取/更新/列表/删除与过期（user scope）。
- `oidc_device_codes`：device code/user code 创建 / 轮询状态派生 / 批准 / 拒绝 / 消费 / 过期 / reuse 撤销。

不在范围（未实现）：OAuth/OIDC HTTP 授权、令牌、设备端点与回调路由；JWT/签名密钥轮换；外部 IdP 联邦；企业 SSO；favorite/trash/resource transfer；限流/tracing；`internal/edge/server` 与 `cmd/lobe-core` 装配（仅提供 `Mount`）；不发明 WebAuthn/密码流程；不改既有 OIDC client/oauth handoff RPC 语义。

## 2. 交付文件

- proto：`proto/lobehub/v1/identity/oauth_server.proto`（`OauthServerService` 31 个 unary RPC，含八张表记录消息与 `OauthDeviceCodeStatus` 枚举）。
- 生成物：`gen/go/lobehub/v1/identity/{oauth_server.pb.go,oauth_server_grpc.pb.go,identityv1connect/oauth_server.connect.go}`；`gen/ts/lobehub/v1/identity/{oauth_server_pb.ts,oauth_server_connect.ts}`；`gen/rust/lobehub/v1/identity/lobehub.v1.identity{.rs,.tonic.rs}`。
- core：`internal/domain/identity/core/oauth_server.go`（前缀/长度上限/180s grace/过期边界/device code 状态推导/校验与 scopes 归一化，无 I/O）、`oauth_server_test.go`。
- store：`internal/domain/identity/store/{oauth_server_errors.go,oauth_server_store.go,oauth_server_codes.go,oauth_server_grants.go,oauth_server_flow.go}`、`oauth_server_store_test.go`。
- app：`internal/domain/identity/app/{oauth_server_service.go,oauth_server_flow_service.go}`、`oauth_server_service_test.go`。
- api：`internal/domain/identity/api/{oauth_server_handler.go,oauth_server_flow_handler.go,oauth_server_mapping.go}`、`oauth_server_test_support_test.go`、`oauth_server_handler_pg_test.go`、`oauth_server_grants_pg_test.go`、`oauth_server_flow_pg_test.go`、`oauth_server_handler_auth_test.go`。
- 文档：更新 `internal/domain/identity/{core,store,app,api}/README.md`；本报告 `docs/development/native-layer3-identity-oauth-d-report.md`。
- 测试 fixture：`internal/domain/identity/{store,app,api}/fixtures_test.go` 的 `resetDatabase` 追加 `oidc_interactions`、`oidc_sessions` 清理（不触碰 `lobechat_test_hl`）。

## 3. 表 → Store → App → ConnectRPC 映射

| 表 | Store | App 方法 | ConnectRPC |
| --- | --- | --- | --- |
| `oidc_authorization_codes` | `CreateAuthorizationCode` / `ConsumeAuthorizationCode` | `CreateAuthorizationCode` / `ConsumeAuthorizationCode` | 同名 2 RPC |
| `oidc_access_tokens` | `IssueAccessToken` / `ValidateAccessToken` / `RevokeAccessToken` | 同名 3 方法 | `IssueAccessToken` / `ValidateAccessToken` / `RevokeAccessToken` |
| `oidc_refresh_tokens` | `IssueRefreshToken` / `ValidateRefreshToken` / `RotateRefreshToken` / `RevokeRefreshToken` | 同名 4 方法 | `IssueRefreshToken` / `ValidateRefreshToken` / `RotateRefreshToken` / `RevokeRefreshToken` |
| `oidc_grants` | `UpsertGrant` / `GetGrant` / `ListGrants` / `RevokeGrant` | 同名 4 方法 | `UpsertGrant` / `GetGrant` / `ListGrants` / `RevokeGrant` |
| `oidc_consents` | `GrantConsent` / `GetConsent` / `ListConsents` / `RevokeConsent` | 同名 4 方法 | `GrantConsent` / `GetConsent` / `ListConsents` / `RevokeConsent` |
| `oidc_interactions` | `CreateInteraction` / `GetInteraction` / `UpdateInteraction` / `DeleteInteraction` | 同名 4 方法 | 同名 4 RPC |
| `oidc_sessions` | `CreateOAuthSession` / `GetOAuthSession` / `UpdateOAuthSession` / `ListOAuthSessions` / `DeleteOAuthSession` | 同名 5 方法 | `CreateOauthSession` / `GetOauthSession` / `UpdateOauthSession` / `ListOauthSessions` / `DeleteOauthSession` |
| `oidc_device_codes` | `CreateDeviceCode` / `PollDeviceCode` / `ApproveDeviceCode` / `DenyDeviceCode` / `ConsumeDeviceCode` | 同名 5 方法 | `CreateDeviceCode` / `PollDeviceCode` / `ApproveDeviceCode` / `DenyDeviceCode` / `ConsumeDeviceCode` |

## 4. 规则、哈希、scope 与错误映射

### 4.1 哈希存储与一次性明文

- 生成不透明值（authorization code `lob_ac_`、access token `lob_at_`、refresh token `lob_rt_`、device code `lob_dc_`、user code `XXXX-XXXX`（8 位无歧义字母数字）、interaction `lob_int_`、session `lob_ses_`、grant id `lob_gr_`）：CSPRNG 32 字节 base64url（user code 8 字节 32 字母表）。
- 仅存 **HMAC-SHA-256 lowercase hex**（`id` / `user_code` 列，64 字符），密钥取 `store.HashSecrets` 或环境 `KEY_VAULTS_SECRET` / `KEY_VAULTS_FALLBACK_SECRET`（复用 `api_key_hash.go` 的 `APIKeyHashWithSecret` 规则）；查询按 active + fallback 候选哈希实现密钥轮换兼容；缺 secret 返回 `ErrMissingKeyVaultsSecret`（app 映射固定 INTERNAL）。
- 明文仅在 CreateAuthorizationCode（`code`）、IssueAccessToken（`access_token`）、IssueRefreshToken（`refresh_token`）、RotateRefreshToken（新 `refresh_token`）、CreateInteraction（`interaction_id`）、CreateOauthSession（`session_id`）、CreateDeviceCode（`device_code` + `user_code`）响应出现一次；Consume/Validate/Poll/Approve/Deny/Get/List 响应与 DB `data` jsonb 均不含生成明文；`OauthDeviceCode` 记录不含 user_code 明文或哈希。
- grant id 不是 bearer token，明文存 `oidc_grants.id`（`lob_gr_` 前缀）。

### 4.2 Actor、user/client/workspace scope

- 所有 31 RPC 先 `resolveDataActor`：无 `kernel.ActorContext` / 匿名 actor / 空 user → `Unauthenticated "authentication required"`；请求消息不携带 caller user/workspace。
- app 层 `normalizeDataActor` + `requireActiveWorkspaceMembership`：workspace 模式要求活跃成员，否则 `PermissionDenied "workspace membership required"`。
- 客户端 scope：personal（actor 无 workspace）要求 `workspace_id IS NULL AND (user_id = actor OR is_first_party = true)`；workspace 模式要求 `workspace_id = actor.WorkspaceID`。缺 client / 越界 / confidential 客户端（`token_endpoint_auth_method LIKE 'client_secret%'`）未签发 secret → `ErrOAuthClientUnavailable`（NotFound）；`enabled IS FALSE` → `ErrOAuthClientDisabled`（FailedPrecondition）。
- 所有 artifact 查询/更新/删除额外带 `user_id = actor` + `EXISTS (SELECT 1 FROM oidc_clients c WHERE c.id = client_id AND <client scope>)`（授权码、access token、refresh token、grant、consent、device code 等同）；跨 user、跨 client、跨 workspace 返回 NotFound 且不消费/不修改；consents/grants 同样受 client scope 过滤。sessions 固定 `user_id = actor`（无 workspace/client 列）；interactions 无 user 列，隔离依赖高熵 capability（`id = HMAC(interaction_id)`），app 仍要求认证 actor。

### 4.3 生命周期、一次性与重用检测

- 过期统一 `expires_at <= now`（`IsOAuthExpired`/`oauthExpired`）。
- 授权码：`ConsumeAuthorizationCode` 事务 `SELECT ... FOR UPDATE`；缺失/错误 user/client 不消费；过期 → `ErrOAuthArtifactExpired`；已消费重放 → 事务内按 `grant_id` 删除 access/refresh/authorization code/device code artifacts（并提交）后返回 `ErrOAuthCodeReused`。
- access token：`ValidateAccessToken` 返回记录 + `active = 未过期 && consumed_at IS NULL`；`RevokeAccessToken` 为 scoped DELETE，重复/越权返回 `revoked=false`。
- refresh token：`RotateRefreshToken` 事务锁定；首次消费写 `consumed_at` 且重试不移动；180s grace 内校验 active、允许轮换重试；超 grace 重放触发 grant artifacts 撤销并返回 `ErrOAuthRefreshTokenReused`；新 token 继承 user/client/grant/data，可指定新 `expires_at`（缺省沿用旧过期）。
- device code：`user_id NULL` 表 pending；approve 绑定 actor（`user_id`）；deny 写 `consumed_at` 且 `user_id` 保持 NULL；consume 要求 approved + 未过期 + `user_id = actor` + client 匹配，重放触发 grant artifacts 撤销并返回 `ErrOAuthDeviceCodeReused`；状态由 `core.DeriveOAuthDeviceCodeStatus` 从真实列推导（过期优先 > consumed/denied > approved > pending），无新增列。
- grants：`UpsertGrant` 以 id 冲突更新仅限同 user/client（`ON CONFLICT ... WHERE`），冲突越权返回 `ErrDataConflict`（AlreadyExists）不覆盖；`RevokeGrant` 事务删除 grant 行 + 依赖 artifacts（含 `user_id IS NULL` 的 pending device codes）；列表 `created_at DESC, id DESC`。
- consents：`(user_id, client_id)` upsert，保留 `created_at/accessed_at`，更新 `scopes/expires_at/updated_at`；scopes trim、拒绝空白项、去重、保序；`expires_at` 可选。

### 4.4 错误映射与脱敏

| 条件 | Connect code | 消息 |
| --- | --- | --- |
| 无 actor / anonymous | `Unauthenticated` | `"authentication required"` |
| 非法输入 / 缺必填 / 非法时间戳 / 非未来 expires_at / 空 scopes / 超长 id | `InvalidArgument` | 具体安全校验消息 |
| workspace 非活跃成员 | `PermissionDenied` | `"workspace membership required"` |
| client 不存在/越界/confidential 无 secret | `NotFound` | `"oauth client not found"` |
| client disabled | `FailedPrecondition` | `"oauth client is disabled"` |
| artifact 缺失/跨 user/client/workspace | `NotFound` | `"<resource> not found"` |
| 过期 | `FailedPrecondition` | `"<resource> expired"` |
| 授权码重放 / refresh reuse / device pending/denied/already approved/reuse | `FailedPrecondition` | `"authorization code already consumed"` / `"refresh token reuse detected"` / `"device code has not been approved"` / `"device code was denied"` / `"device code already approved"` / `"device code already consumed"` |
| grant/consent id 冲突 | `AlreadyExists` | `"resource already exists"` |
| 外键缺失 | `FailedPrecondition` | `"referenced resource does not exist"` |
| nil DB / 缺 `KEY_VAULTS_SECRET` / SQL/store 未知故障 | `Internal` | 固定 `"internal error"`（cause 仅保留，不携带 SQL/hash/secret/token） |
| context canceled / deadline | `Canceled` / `DeadlineExceeded` | `"request canceled"` / `"request deadline exceeded"` |

## 5. 与基线差异及缺口（如实记录）

1. **HTTP/provider 装配**：仅提供持久化 store/app/API handler 与 `Mount`/`NewOauthServerHandler(WithService)`；未接入 `internal/edge/server` 默认路由或 `cmd/lobe-core`，未实现 `/oidc/*` 授权/令牌/设备端点、PKCE、动态注册或 token introspection HTTP 路由。
2. **refresh grace 差异**：保留基线 180 秒 grace 校验/轮换重试语义，但 store 不保存 successor 明文；grace 内重试会签发一个新的 refresh token（原 token `consumed_at` 不移动），而非返回首次轮换的同一明文。超 grace/reuse 触发 grant family 撤销。
3. **interactions/sessions scope**：`oidc_interactions` 无 user/client 列，隔离仅依赖高熵 capability（hash 存储）；`oidc_sessions` 固定 user 隔离但 schema 无 workspace/client 列，无法按 workspace 过滤；`ListOauthSessions` 包含已过期行并返回 `expires_at`（`Get` 对过期返回 NotFound）。
4. **device code 建模**：未新增 status 列；pending/approved/denied/consumed/expired 由 `user_id`/`consumed_at`/`expires_at` 推导；`user_code` 列存 HMAC 哈希而非明文（基线 DB 直接存 user_code 明文），CSV schema 列未改。
5. **grant id**：`lob_gr_` 随机明文 id（非秘密）；`UpsertGrant` 支持调用方传入 id，但跨 user/client 复用返回 AlreadyExists 不覆盖；`oidc_grants` 与 artifacts 无 FK，由 store 事务按 `grant_id` 清理。
6. **access token 校验**：`ValidateAccessToken` 仅校验存储行未过期/未消费且 user/client/scope 匹配，不回查 client enabled；发放/交换/审批/consent 才要求可用 client（disabled/confidential 无 secret 拒绝）。
7. **无过期数据清理 RPC**：未提供 cleanup/cron；过期在读取/校验/消费时判定，interaction/session 过期 Get 返回 NotFound，过期行保留（session 列表可见）。
8. **未实现**：JWT 签名密钥轮换、外部 IdP 联邦、企业 SSO、favorite/trash/resource transfer、限流/tracing、workspace 审计日志、`withScopedPermission`/API key scope 守卫、WebAuthn/密码流程。无生产前端页面（纯后端持久化/API）。

## 6. 验证命令与原始输出

### 6.1 真实 PG 测试（`-p 1 -count=1`）

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-identity-oauth-d
go test -p 1 -count=1 ./internal/domain/identity/...
```

退出码 `0`，原始输出：

```text
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/api	14.968s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/app	11.217s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/core	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/store	23.003s
```

真实 PG17 各包临时库统一前缀 `lobe_native_identity_store_*` / `lobe_native_identity_app_*` / `lobe_native_identity_api_*`；TestMain 迁移全部 Goose、结束 `DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留；不触碰 `lobechat_test_hl`。测试均未使用 `t.Skip`。

临时库残留探测（任务结束后查询 `pg_database WHERE datname LIKE 'lobe_native_identity_%'`，退出码 `0`）：

```text
NO_TEMP_DATABASES
```

### 6.2 静态检查、lint 与构建

```bash
go vet ./internal/domain/identity/...
go vet ./...
golangci-lint run ./internal/domain/identity/...
go build ./...
CGO_ENABLED=0 go build ./...
```

原始输出：`go vet`（identity 域与 `./...`）退出码 `0`、无输出；`golangci-lint` 退出码 `0`、输出 `0 issues.`；两个 `go build` 退出码 `0`、无输出。

### 6.3 生成物校验

```bash
make gen-check
```

`make gen`（`cd proto && buf generate` + `sqlc generate`）退出码 `0`；实现提交后在干净工作区执行 `make gen-check` 退出码 `0`（生成物无 diff/untracked，`internal/domain/identity/store` 无 sqlc 变更）。

## 7. 结论

八张冻结 OAuth/OIDC 授权服务表的 core 规则、HMAC 哈希存储、严格 user/client/workspace 作用域、一次性码/过期/撤销/重用检测、snapshot/事务持久化、app 编排、31 个 ConnectRPC 管理接口与真实 PG17/离线测试均已交付；既有 OIDC client/oauth handoff/其他 identity 服务未被修改。验收门禁全部通过；缺口与基线差异已逐条列明。
