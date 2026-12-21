# L3 Identity 生命周期收尾报告（LOBE-825）

## 1. 基线、工作区与提交

- **任务**：LOBE-825 L3 Identity 转移/收藏/用户生命周期收尾
- **主线基线 worktree**：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- **主线基线分支 / HEAD**：`refactor/native-backend` @ `979b64ef489dd9f7bb8c9daeb4e29ead7c3c825b`
- **任务 worktree**：`/home/hardy/Workspace/LobeHub/lobehub-native-identity-lifecycle-ai`
- **任务分支**：`refactor/native-layer3-identity-lifecycle-ai`
- **实现提交 SHA**：`48768428128902247f003830a4bc9297460a0146`（`✨ feat(identity): complete transfer, favorite, deletion and OIDC lifecycle (LOBE-825)`）
- **报告提交**：仅新增本报告；最终 HEAD 见任务评论（未 push）
- **冻结 schema**：`db/schema.sql`（未修改 schema / 迁移；未改既有 Node 源码与 packages）
- **生成物**：修改 `proto/lobehub/v1/identity/{auth,identity_resources,oauth_server,oidc}.proto` 后执行 `make gen` 全量重生成 Go/TS/Rust/Connect 产物；`make gen-check` 通过。

## 2. 基线盘点与契约映射

### 2.1 基线 Node/tRPC 入口与模型

| 基线文件（`apps/server/src/routers/lambda/`、`packages/database/src/`） | 原生映射 | 说明 |
| --- | --- | --- |
| `lambda/favorite.ts` + `models/favorite.ts` | `proto/lobehub/v1/identity/identity_resources.proto` `FavoriteService`（8 RPC）；`internal/domain/identity/{store/favorite_store.go,app/favorite_service.go,api/favorite_handler.go}` | 基线 `add/list/remove/removeByTarget/reorder/update`；本次补齐 `ReorderFavorites` / `UpdateFavorite` |
| `lambda/resourceTransferRequest.ts` + `models/resourceTransferRequest.ts` + `services/resourceTransferRequest/index.ts` + `business-server/src/resource-transfer/notify.ts` | `ResourceTransferRequestService`（6 RPC）；`store/{transfer_request_store.go,transfer_request_approve.go,transfer_request_notifications.go}` + `app/transfer_request_service.go` + `api/transfer_request_handler.go` | 基线 `create/findById/listMine/accept/decline/cancel/getPendingByResource/getTransferManifest` 中本域已交付的 6 RPC；`accept` 对齐 `executeAcceptedTransfer` 迁移与通知 settle；`notifyResourceTransfer` 基线为空实现，仅持久化通知 settle |
| `lambda/user/*.ts`（`profile.ts` 等）+ `models/user.ts` `deleteUser` | `AuthService.DeleteUserProfile` + `store/user_profile_store.go` / `store/user_profile_delete.go` + `app/auth_service.go` | 基线用户删除清理与级联 |
| `lambda/oauthApp.ts` + `models/oidcClient.ts` | `OauthAppService`（`oidc.proto`）+ `store/oidc_store.go` + `app/oauth_app_service.go` + `api/oauth_app_handler.go` | 客户端 CRUD/secret/启停；`DeleteOauthApp` 补齐 `oidc_authorization_codes` 级联 |
| `lambda/oauthDeviceFlow.ts`、`lambda/market/oidc.ts`、`src/libs/oidc-provider/adapter.ts`、`packages/database/src/schemas/oidc.ts` | `OauthServerService`（`oauth_server.proto`，32 RPC）+ `store/oauth_server_*.go` + `app/oauth_server_*_service.go` + `api/oauth_server_*_handler.go` | 授权码/令牌/设备码/consent；新增过期 artifact 清理 RPC |
| `routeHandlers/oidc/*`、`src/libs/oidc-provider/*` | 仅覆盖持久化/清理切片；HTTP `/oidc/*` 端点仍属 Layer 5 | 见 §5 未实现项 |

> 基线 `apps/server/src/routers/lambda/` 下不存在 `oidc*` 文件；OIDC 相关 lambda 入口为 `oauthApp.ts` / `oauthDeviceFlow.ts`，provider 持久化在 `src/libs/oidc-provider/adapter.ts` 与 `oidcClient.ts`，已按上表映射。

### 2.2 冻结 schema 表与使用点

- 转移/收藏：`user_favorites`、`resource_transfer_requests`、`notifications`、`agents`、`chat_groups`、`chat_groups_agents`、`agent_shares`、`agent_cron_jobs`、`agent_bot_providers`、`agent_account_bindings`、`agent_provider_accounts`、`agent_label_assignments`、`agent_labels`、`agents_knowledge_bases`、`agents_files`、`agent_documents`、`knowledge_bases`、`projects`、`project_agents`、`tasks`、`agent_history_jobs(_agents/_groups)`（guard）。
- 用户删除清理/级联：`users`（级联 `accounts`、`auth_sessions`、`passkey`、`two_factor`、`user_favorites`、`notifications`、`api_keys`、OIDC 用户行等）、`goals`、`topics`/`messages`、`channels`/`channel_messages`、`agent_account_pools`、`task_labels`、`projects`/`environments`/`project_environments`/`environment_instances`、`verifications`（无 FK，按启发式归属清理）、`oidc_clients` 及各 OIDC artifact 表、`agent_history_jobs`（pending transfer guard）。
- OIDC：`oidc_clients`、`oidc_authorization_codes`、`oidc_access_tokens`、`oidc_refresh_tokens`、`oidc_grants`、`oidc_consents`、`oidc_interactions`、`oidc_sessions`、`oidc_device_codes`。

### 2.3 新增/变更 RPC

- `FavoriteService`：新增 `ReorderFavorites(ReorderFavoritesRequest)`、`UpdateFavorite(UpdateFavoriteRequest) returns (UpdateFavoriteResponse)`；新增 `FavoriteStringPatch` 三态 patch（`icon` 可清空）。
- `OauthServerService`：新增 `CleanupExpiredOAuthArtifacts(CleanupExpiredOAuthArtifactsRequest) returns (CleanupExpiredOAuthArtifactsResponse)`，返回各表删除计数与 `total_deleted`。
- `AuthService.DeleteUserProfile` / `OauthAppService.DeleteOauthApp` / `ResourceTransferRequestService` 仅更新 proto 注释与实现语义，不破坏既有 wire 契约。
- 生成物由 `make gen` 产出，未手改；`buf lint`、`buf breaking --against buf.baseline.bin`、`make gen-check` 通过。

## 3. 实现明细

### 3.1 ApproveTransferRequest 实际迁移与通知 settle

- `store/transfer_request_approve.go`：`TransferRequestStore.Approve` 单事务执行：
  1. `SELECT ... FOR UPDATE` 锁请求行，校验 recipient/状态/过期（过期提交 expired + settle 通知）。
  2. 锁定 recipient 的活跃 `workspace_members` 行并拒绝 removed/viewer（请求保持 pending）。
  3. 在同一事务内复核并锁定资源行（`agents` / `chat_groups`，校验 workspace、未软删、owner == `previous_owner_id`）；stale 时条件取消请求、settle 通知并提交，返回 `ErrTransferRequestStale`；代转请求（previous_owner != initiator）通过新增 `store.LoadPermissionContextTx` 在事务内重跑 initiator transfer 权限，失败取消并返回 `ErrTransferInitiatorStale`。
  4. Guard：`agent_shares` 存在阻断（`ErrTransferSharedBlocked`，回滚、请求保留 pending）；`agent_history_jobs` pending transfer/copy job 阻断；单 agent 属于 owned group 阻断；group 存在不可见 referenced private member 阻断；均在任何写入前失败并回滚。
  5. 迁移：
     - agent：`agents.user_id` 改为 recipient、`client_id` 清空；`agent_cron_jobs`/`agent_bot_providers` 禁用并重归属；`agent_account_bindings`/`agent_label_assignments`/`agents_knowledge_bases`/`agents_files`/`agent_documents`/`knowledge_bases`（agent space）重归属；独占 provider account/label 重归属；private/owner agent 解除他人 group/project 链接并清空他人 task assignee。
     - agentGroup：group owner 迁移、`chat_groups_agents` 全量重归属、owned member agents（supervisor 或 virtual 且非 builtin slug）重归属并执行上述 agent 辅助行迁移；referenced agent 保持原 owner；private owned agents 解除他人 project/task 关联。
  6. 请求置 `accepted`、写 `resolved_at`，按 `notifications.metadata.transfer.requestId` 将未读关联通知 `is_read=true`（同事务提交）。
- `store/transfer_request_notifications.go`：统一通知 settle 与超时批量 expiry；`Create` 超时清理、`applyLazyExpiry`、`ListForUser`、`Reject`/`Cancel`（`transition`）、`InvalidateRequest`、`InvalidateForResources` 均在事务内 settle 关联通知。
- app 层新增 sentinel 映射到安全 `FAILED_PRECONDITION`/`BAD_REQUEST` 消息；未知存储错误固定 `INTERNAL "internal error"`。

### 3.2 Favorite reorder / update

- `store/favorite_store.go`：`Reorder` 复刻基线顺序（未列出的收藏按当前顺序排在前面，列出 id 按请求顺序；越权/不存在 id 忽略；最多 1000 个 uuid；不更新 `updated_at`）；`Update` 支持 `path/title/icon` 局部更新（icon 三态；保留 `sort_order`/`created_at`；跨用户/缺失返回 `ErrDataNotFound`；空 patch/非法值报 `ErrDataInvalidArgument`）。
- `app/favorite_service.go` + `api/favorite_handler.go`：`ReorderFavorites` / `UpdateFavorite`，校验规则与 Add 一致（path 站内绝对路径、title trim+512 截断、icon ≤2048、uuid），错误码映射 `NotFound` / `InvalidArgument`。

### 3.3 DeleteUserProfile 清理与级联

- `store/user_profile_delete.go` 单事务（`SELECT ... FOR UPDATE` 锁 users 行）：
  - pending agent transfer job（`agent_history_jobs.status='pending' AND type='transfer'` 且 source/target 为该用户）→ `ErrAuthPendingTransfer` → API `FailedPrecondition "account deletion is blocked by a pending transfer"`，不删任何数据。
  - 删除 `goals`（按 user_id）、share-visitor `topics`（`topics.sender_id`）、个人/agent `channels`（`workspace_id IS NULL OR agent_id IS NOT NULL`）、该用户的 digest `channel_messages`、个人 `agent_account_pools`、个人 `task_labels`。
  - 释放/清理 project environments：他人项目内的环境转交项目 owner；无 `environment_instances` 的未构建环境先删 `project_environments` 链接再删 `environments`（保留有实例的环境以触发基线 RESTRICT 语义）。
  - 清理用户 `oidc_clients` 下所有 client-scoped artifacts（含未绑定 pending device codes）、`oidc_sessions`；按既有 `core.VerificationOwnedBy` 启发式清理 `verifications`（不触碰他人行）。
  - 删除 `users` 行，触发 accounts/auth_sessions/passkey/two_factor/favorites/notifications/api_keys/OIDC 用户行等 schema 级联。
- `store/oidc_store.go`：`OIDCClientStore.Delete` 级联列表补入 `oidc_authorization_codes`。

### 3.4 OIDC 过期/级联清理

- 新增 `store/oauth_server_cleanup.go` `OAuthServerStore.CleanupExpired`：单事务内按 actor user scope 删除过期 `oidc_authorization_codes`/`access_tokens`/`refresh_tokens`/`grants`/`consents`（expires_at 非空且到期）/`sessions`/`device_codes`（未绑定 device code 仅当 client 在当前 workspace/personal scope 内）；`oidc_interactions` 无 owner 列，仅删除 `expires_at <= now` 的已过期行；返回分表计数与 total。
- `app/oauth_server_flow_service.go` + `api/oauth_server_flow_handler.go` 暴露 `CleanupExpiredOAuthArtifacts`，沿用 actor/workspace 成员校验与脱敏错误映射。

## 4. 测试覆盖

真实 PG17（临时库前缀 `lobe_native_identity_store_*` / `lobe_native_identity_app_*` / `lobe_native_identity_api_*`，TestMain 结束 `DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留；未触碰 `lobechat_test_hl`）：

- **store**
  - `transfer_request_store_test.go`：原有状态机测试更新 Approve 后 agent owner 迁移。
  - `transfer_approve_test.go`：agent 迁移（owner/client_id/cron/bot、notification settle）；share 阻断回滚（请求 pending、owner 不变、通知未读）；stale 取消并 settle；触发器强制 final transition 失败的事务回滚（agent owner/请求状态/通知均回滚）；agentGroup 迁移（group、rosters、owned agent 迁移、referenced agent 保留、通知 settle）与 hidden referenced private member 阻断。
  - `favorite_lifecycle_extra_test.go`：reorder 顺序/越权忽略/不更新 updated_at；update 三态 icon、保留 sort_order/created_at、跨用户/缺失 NotFound、空 patch/非法值。
- **app**
  - `auth_delete_profile_pg_test.go`：pending transfer job 阻断；share-visitor topic/message、personal/agent channel、digest、personal pool/label、goals、environment 归还/删除、verifications 启发式、OIDC artifacts/sessions/clients 级联。
- **api**
  - `favorite_update_reorder_pg_test.go`：Reorder/Update RPC、跨用户隔离、参数校验。
  - `transfer_request_handler_pg_test.go`：更新 Approve 后 owner 迁移、notification settle、recipient/old owner 权限复核。
  - `transfer_request_lifecycle_pg_test.go`：API 触发器失败回滚 + agentGroup 迁移/通知 settle。
  - `oauth_server_cleanup_pg_test.go`：过期 artifact 分表计数/保留未过期/跨用户隔离。
  - `oauth_app_handler_pg_test.go`：DeleteOauthApp 级联 authorization codes + consents。
  - `oauth_server_handler_auth_test.go`、`identity_resources_handler_auth_test.go`：新增 RPC 的离线认证/参数/nil DB 脱敏覆盖。

## 5. 门禁原始输出

执行目录：`/home/hardy/Workspace/LobeHub/lobehub-native-identity-lifecycle-ai`；完整 `PATH` 指向改写仓库 `.tools/bin`、`.tools/cargo/bin`、`tools/ts/node_modules/.bin`。

```text
=== go test ===
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/api	20.854s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/app	13.479s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/core	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/store	27.173s
TEST_EXIT=0
=== go vet ===
VET_EXIT=0
=== golangci-lint ===
0 issues.
LINT_EXIT=0
=== go build ===
BUILD_EXIT=0
=== CGO_ENABLED=0 go build ===
CGO_BUILD_EXIT=0
=== make gen-check ===
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
=== buf lint ===
BUF_LINT_EXIT=0
=== buf breaking ===
BUF_BREAKING_EXIT=0
```

临时库残留核对（仅核对本任务前缀；并发任务的其它 `lobe_native_agent_*` / `lobe_native_workspace_*` 临时库未触碰）：

```text
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_identity_%' ORDER BY 1"
（空输出）
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname='lobechat_test_hl'"
lobechat_test_hl
```

## 6. 未实现项 / 明确延后

1. **真实邮件/短信/推送发送**：`notifyResourceTransfer` 基线为空实现；本次只在同事务 settle `notifications` 状态，不触发外部投递。
2. **Transfer 深度跨域迁移**：agent 迁移未复刻 `AgentTransferJob`/`AgentCopyJob` 异步 history backfill（当前仅做同步 owner/辅助行迁移与 pending job guard）；未实现连接器(user_connectors/user_connector_tools)解绑/重归属、expertise 域重归属、dedicated documents backing 行与 document_histories 重归属、全量 VFS/topic/task document 重映射；document/file/knowledgeBase 转移类型仍按基线创建期拒绝；无后台过期清理 worker（沿用 lazy expiry）。
3. **DeleteUserProfile**：未实现基线 `deleteUserInBatches` 大批量分批删除（单事务清理，超大数据量可能受语句/事务时长限制）；pending transfer 语义覆盖 `agent_history_jobs` 阻断；`resource_transfer_requests` 仍依赖 FK `ON DELETE SET NULL`（与基线一致），不主动取消 orphan pending 行；verifications 归属继续使用既有启发式（表无 user_id）。
4. **OIDC**：未实现 `/oidc/*` HTTP 授权/令牌/设备端点、PKCE、回调路由、外部 IdP 联邦、JWT 签名密钥轮换；`oidc_interactions` 冻结 schema 无 user/workspace 列，过期清理只能删除已过期行（不区分调用者）；无后台定时清理任务，清理通过显式 RPC 触发；refresh grace 重试仍按既有实现签发新 refresh token。
5. **通话/审计/限流**：未接入 workspace audit log、API key scope 守卫、限流/tracing；已由 `internal/edge/assembly/runtime.go` 挂载的 identity 服务未改动装配。
