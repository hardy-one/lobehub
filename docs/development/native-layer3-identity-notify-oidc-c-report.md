> **历史快照**：本文记录 LOBE-749 交付当时的实现与状态；当前 identity 域 11/11 服务均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/identity/api/README.md` 与 `internal/edge/assembly/README.md` 为准；历史门禁证据与数字保持原样。

# L3 identity 域 C 交付报告（LOBE-749，粗粒度）

## 1. 基线与范围

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 本任务基线 SHA（启动前已确认）：`2d31a0f26ad5fedc5074e122c8bdb5b3cf0d1ebc`（`2d31a0f26ad`）
- 任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-identity-notify-oidc-c`
- 任务分支：`refactor/native-layer3-identity-notify-oidc-c`
- 实现提交 SHA：提交后记录在 LOBE-749 任务文档与交付评论中（Git 提交无法内嵌自身哈希）

范围：新增独立 `proto/lobehub/v1/identity/{oidc,notification,push_token}.proto`（不改既有 identity/auth/api_key/resource_permission proto 与服务生成行为），实现：

- `public.oidc_clients`：OIDC 客户端创建/列表/详情/局部更新/启用禁用/secret 轮换/级联删除；KeyVaults AES-GCM 加密落库，plaintext secret 仅返回一次，读路径只暴露 `has_secret`。
- `public.oauth_handoffs`：一次性 handoff 创建（同 `(id,client)` 幂等、同 id 异 client 冲突）、原子 fetch-and-consume、存在性检查、5 分钟过期清理。
- `public.notifications` / `public.notification_deliveries`：创建（dedupe 幂等）、列表/过滤/复合 cursor 分页、分类计数、未读计数、批量/全部已读、归档/全部归档、删除；delivery 创建/状态三态更新/按父通知列出。
- `public.push_tokens`：按 `(user_id, device_id)` upsert 注册与注销；唯一索引约束、响应不含 token 列。
- core 纯规则、app 编排/端口/错误映射、ConnectRPC handler/mapping、四层真实 PG 测试与文档。

不在范围（未实现）：完整 OIDC/OAuth 授权服务器、授权/回调/token 交换/设备授权路由、动态注册 token、APNs/FCM/Resend 等真实发送、notification 实时流/retention worker、Live Activity 业务注册表、edge 路由与 `cmd/lobe-core` 装配。

## 2. 交付文件

- proto：`proto/lobehub/v1/identity/oidc.proto`（`OauthAppService` 7 RPC、`OauthHandoffService` 4 RPC）、`notification.proto`（`NotificationService` 16 RPC）、`push_token.proto`（`PushTokenService` 2 RPC）。
- 生成物：`gen/go/lobehub/v1/identity/{oidc,notification,push_token}_{pb,grpc.pb}.go`、`identityv1connect/{oidc,notification,push_token}.connect.go`；`gen/ts/lobehub/v1/identity/{oidc,notification,push_token}_{pb,connect}.ts`；`gen/rust/lobehub/v1/identity/lobehub.v1.identity{.rs,.tonic.rs}`（同 package 合并）。
- core：`internal/domain/identity/core/{oauth_app,oauth_handoff,notification,push_token}.go` + 对应 `*_test.go`。
- store：`internal/domain/identity/store/{oidc_store,oauth_handoff_store,notification_store,push_token_store,workspace_access,data_errors,data_support}.go` + 真实 PG 测试 `{oidc_store,oauth_handoff_store,notification_store,push_token_store}_test.go`。
- app：`internal/domain/identity/app/{data_access,oauth_app_service,oauth_handoff_service,notification_service,push_token_service}.go`。
- api：`internal/domain/identity/api/{data_mapping,oauth_app_handler,oauth_handoff_handler,notification_handler,push_token_handler}.go` + 真实 PG 测试 `{oauth_app,oauth_handoff,notification,push_token}_handler_pg_test.go` 与 `data_test_support_test.go`。
- 文档：`internal/domain/identity/{core,store,app,api}/README.md` 增补 LOBE-749 章节。

## 3. 数据表 → Store → App → ConnectRPC 映射

| 表 | Store | App 服务/规则 | ConnectRPC |
| --- | --- | --- | --- |
| `public.oidc_clients` | `OIDCClientStore`：Create/List/FindByID/Update/SetEnabled/RotateSecret/Delete；`client_secret` 永不 SELECT，只计算 `has_secret` | `OAuthAppService`：actor/workspace 成员与 admin 守卫、类型/名称/描述/logo/redirect/scopes 校验与默认值、secret 一次性返回、machine client creator guard | `OauthAppService`：CreateOauthApp/ListOauthApps/GetOauthAppById/UpdateOauthApp/SetOauthAppEnabled/RotateOauthAppSecret/DeleteOauthApp |
| `public.oauth_handoffs` | `OAuthHandoffStore`：Create/FetchAndConsume/Exists/CleanupExpired | `OAuthHandoffService`：公开服务、`(id,client)` 校验、幂等/冲突/NotFound 映射 | `OauthHandoffService`：CreateOauthHandoff/FetchAndConsumeOauthHandoff/OauthHandoffExists/CleanupExpiredOauthHandoffs |
| `public.notifications` | `NotificationStore`：Create/List/GetNavigationCounts/GetUnreadCount/MarkAsRead/MarkAllAsRead/Archive/ArchiveAll/Delete | `NotificationService`：actor/workspace 成员守卫、参数校验、dedupe/cursor/delivery/错误映射 | `NotificationService`：CreateNotification/ListNotifications/GetNotificationNavigationCounts/GetNotificationUnreadCount/MarkNotificationsAsRead/MarkAllNotificationsAsRead/ArchiveNotification/ArchiveAllNotifications/DeleteNotification |
| `public.notification_deliveries` | `NotificationStore`：CreateDelivery/UpdateDeliveryStatus/ListDeliveries（均经父 notification scope 校验） | 同上 | CreateNotificationDelivery/UpdateNotificationDeliveryStatus/ListNotificationDeliveries |
| `public.push_tokens` | `PushTokenStore`：Register（upsert）/Unregister；记录不含 expo/live-activity token | `PushTokenService`：actor 校验、`ValidatePushTokenRegister`、幂等 unregister | `PushTokenService`：RegisterPushToken/UnregisterPushToken |
| `workspace_members` + `workspaces` | `ActiveWorkspaceRole`（只读活跃成员角色） | workspace 读取要求活跃成员；OIDC 写要求 owner/admin | —（由 app 守卫消费） |

## 4. 差异、边界与缺口

1. **作用域**：OIDC personal 为 `user_id=caller AND workspace_id IS NULL`；workspace 为 `workspace_id=ws`，按基线契约每个活跃成员可读、仅活跃 owner/admin 可写。Notification 始终以 `user_id=caller` 固定，再按 `workspace_id IS NULL` 或指定 workspace 过滤（两模式不会互泄）。PushToken 表无 workspace 列，固定 user scope。
2. **OIDC secret**：web/confidential 客户端创建默认 `issue_secret=true`，生成 32 字节 CSPRNG `lcs_<base64url>` 并用 `internal/platform/crypto.KeyVaultsGateKeeper` 加密写入 `client_secret`；plaintext 仅在 Create（一次）与 Rotate 响应出现。device/public 客户端无 secret，Rotate 返回 NotFound。读路径不返回 secret 或密文，仅 `has_secret`。`issue_secret=false` 的 web 客户端可延迟轮换首个 secret。
3. **OIDC 规则**：device 模式下 redirect-URI patch 被忽略；web 创建时允许暂空 redirect URI（便于后续配置），更新时显式空列表拒绝；`*` 永不作为 OAuth scope，API scope 受 `OIDC_ENABLE_API_SCOPES` 控制。`client_credentials` 客户端仅创建者可重新启用或轮换 secret，其他 admin 可按基线禁用/删除。
4. **OIDC 删除级联**：按 `OidcClientModel.delete` 删除 `oidc_grants`、`oidc_refresh_tokens`、`oidc_access_tokens`、`oidc_device_codes`、`oidc_consents`，不删除 `oidc_authorization_codes`/`oidc_sessions`（保持与基线一致；完整 OIDC provider 装配时再补充）。
5. **OAuth handoff**：服务公开（无 session），隔离依赖不可猜 `(id,client)` + 5 分钟 TTL；同 `(id,client)` 重建幂等且保留首个 payload，同 id 异 client 返回 AlreadyExists；`FetchAndConsume` 用单条 `DELETE ... RETURNING` 原子消费；`created_at == now-5m` 视为过期（fetch 要求 `>`），cleanup 仅删除严格 `< cutoff` 的行。Payload 仅 FetchAndConsume 返回。
6. **Notification**：列表排除 archived；cursor 先在 caller scope 内查行，找不到/跨用户则忽略并返回首页（基线行为）；dedupe `(user_id,dedupe_key)` 冲突返回 `created=false` 且不覆盖旧行，NULL dedupe 允许重复；delivery 创建/更新/列表对不可见父通知返回 NotFound；删除父通知依赖 FK 级联删除 deliveries。未实现 `countLinkedToTransfers`、retention 清理、实时事件与真实发送。
7. **PushToken**：按 `idx_push_tokens_user_device` upsert，重注册刷新 token/元数据/`last_seen_at` 并保留 id/`created_at`；响应结构与记录不含 `expo_token`/`live_activity_push_to_start_token`；注销在提供 token 时必须匹配（防止旧 token 误删新行），未命中仍幂等返回 success。未实现 APNs/FCM 投递、Live Activity 注册表、公开未认证注销路径。
8. **路由/装配缺口**：4 个 handler 均提供 `Handler`/`Mount`，但未加入 `internal/edge/server` 默认路由或 `cmd/lobe-core`；调用方需由 edge authn 注入 `kernel.ActorContext` 后再挂载。
9. **权限/审计缺口**：本切片未接入 `withScopedPermission` / `oauth_app:read|write` API key scope 守卫、workspace audit log、动态注册 `openPlatform` RPC；workspace 成员/管理员通过 `ActiveWorkspaceRole` 直接查询 `workspace_members` 判定。
10. **错误与脱敏**：store 错误只携带 operation/kind/SQLSTATE/constraint；app/API 对 Internal 统一输出固定 `"internal error"`，不转发 SQL、绑定值、secret/token/payload。所有 SQL 参数化；查询中不存在 secret/token 列泄漏到 proto 响应的路径。

## 5. 验证（真实 PG17）

临时库前缀：`lobe_native_identity_store_*` / `lobe_native_identity_app_*` / `lobe_native_identity_api_*`；测试结束 `DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留，不触碰 `lobechat_test_hl`。

```bash
go test -p 1 -count=1 ./internal/domain/identity/...
```

原始输出（退出码 0）：

```text
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/api	30.894s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/app	20.826s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/core	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/store	22.065s
```

```bash
go vet ./internal/domain/identity/...
.tools/bin/golangci-lint run ./internal/domain/identity/...
go build ./...
CGO_ENABLED=0 go build ./...
```

原始输出（退出码 0）：`go vet` / 两个 `go build` 无输出；`golangci-lint` 输出 `0 issues.`。

```bash
make gen-check
```

提交后在工作区干净状态下执行并通过（退出码 0；生成物与 `internal/domain/identity/store` 无 diff/untracked）。最终实现 commit SHA、`make gen-check` 原始输出与数据库残留检查记录见 LOBE-749 任务文档与交付评论。
