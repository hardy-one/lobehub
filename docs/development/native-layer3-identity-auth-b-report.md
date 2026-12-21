> **历史快照**：本文记录 LOBE-739 交付当时的实现与状态；当前 identity 域 11/11 服务均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/identity/api/README.md` 与 `internal/edge/assembly/README.md` 为准；历史门禁证据与数字保持原样。

# L3 identity Auth B 交付报告（LOBE-739，粗粒度）

## 1. 基线与范围

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 主线基线 SHA：`6fca2da28edb95bc89bcf98ca4ced27b75566607`（`6fca2da28ed`）
- 任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-identity-auth-b`
- 任务分支：`refactor/native-layer3-identity-auth-b`
- 本任务基线：上述主线 SHA；Node/TS 参照 `packages/database/src/{schemas,models}`、`apps/server/src/routers/lambda/user*`，Schema 参照 `db/schema.sql`（N-0.4 自冻结基线 `5270b46b30a` 导出）及 `packages/database/migrations/{0004_add_next_auth,0049_better_auth,0054_better_auth_two_factor,0055_rename_phone_number_to_phone,0065_add_passkey}.sql`。
- 实现提交 SHA：提交后记录在 LOBE-739 任务文档与交付评论中（Git 提交无法内嵌自身哈希）。

范围：新增独立 `proto/lobehub/v1/identity/auth.proto`（不改 `identity.proto` / `api_key.proto` / `resource_permission.proto`）；`public.users`、`public.accounts`、`public.auth_sessions`、`public.verifications`、`public.passkey`、`public.two_factor` 的 PostgreSQL store、纯规则 core、app port 编排、ConnectRPC handler/映射与真实 PG 测试。不改变既有 Session/SessionGroup/ResourcePermission/ApiKey 行为。

## 2. 交付文件

- `proto/lobehub/v1/identity/auth.proto`：`lobehub.v1.identity.AuthService`，31 个 unary RPC；独立 message（`UserAuthProfile`/`UserAccount`/`AuthSession`/`UserVerification`/`Passkey`/`TwoFactor` 及三态 patch）。
- `gen/go/lobehub/v1/identity/auth.pb.go`、`auth_grpc.pb.go`、`identityv1connect/auth.connect.go`；`gen/ts/lobehub/v1/identity/auth_{pb,connect}.ts`；`gen/rust/lobehub/v1/identity/lobehub.v1.identity{.rs, .tonic.rs}`（同 package 合并）。
- `internal/domain/identity/core/auth.go` + `auth_test.go`：username/fullName/interests 校验、用户活跃/ban、session/verification 过期、2FA flag、verification 归属规则。
- `internal/domain/identity/store/auth_errors.go`、`auth_records.go`、`auth_support.go`、`user_profile_store.go`、`account_store.go`、`auth_session_store.go`、`verification_store.go`、`passkey_store.go`、`two_factor_store.go` + 6 组真实 PG 测试（`auth_fixtures_test.go`、`user_profile_store_test.go`、`account_store_test.go`、`auth_session_store_test.go`、`verification_store_test.go`、`passkey_store_test.go`、`two_factor_store_test.go`）。
- `internal/domain/identity/app/auth_ports.go`、`auth_service.go`、`auth_credentials.go` + `auth_service_test.go`、`auth_service_pg_test.go`；`app/errors.go` 新增 `ErrorKindAlreadyExists`。
- `internal/domain/identity/api/auth_handler.go`、`auth_mapping.go` + `auth_test_support_test.go`、`auth_handler_auth_test.go`、`auth_handler_pg_test.go`；`api/errors.go` 增加 `ALREADY_EXISTS → CodeAlreadyExists` 映射。
- 文档：`internal/domain/identity/{store,app,api,core}/README.md` 增补章节。

## 3. 表 → Store → RPC 映射

| 表 | 列/基线实际能力 | Store | ConnectRPC |
| --- | --- | --- | --- |
| `public.users` | id/username/email/avatar/phone/first_name/last_name/full_name/is_onboarded/clerk_created_at/preference/created_at/updated_at/email_verified_at/accessed_at/email_verified/role/banned/ban_reason/ban_expires/two_factor_enabled/phone_number_verified/normalized_email/last_active_at/interests/onboarding/agent_onboarding | `UserProfileStore`（Get/Ensure/Create/Update/Delete + FindByEmail/Username/Phone/NormalizedEmail） | Get/Ensure/Create/Update/DeleteUserProfile |
| `public.accounts` | id/user_id/account_id/provider_id/scope/access_token/refresh_token/id_token/password/expires | `AccountStore`（List/Get/Create/Update/Delete；secret 只写，record 只输出 `Has*`） | List/Get/Create/Update/DeleteUserAccount |
| `public.auth_sessions` | id/token/user_id/expires_at/created_at/updated_at/ip_address/user_agent/impersonated_by | `AuthSessionStore`（List/Get/Create/Update/Delete/DeleteAll/DeleteExpired + token 查询） | List/Get/Create/Update/Revoke/RevokeAll/PurgeExpiredAuthSessions |
| `public.verifications` | id/identifier/value/expires_at/created_at/updated_at | `VerificationStore`（List/Get/FindByIdentifier/Create/Update/Delete/DeleteExpired/Consume） | List/Get/Create/Update/Delete/ConsumeUserVerification |
| `public.passkey` | id/userId/credentialID/publicKey/counter/deviceType/backedUp/transports/aaguid/name/createdAt | `PasskeyStore`（List/Get/CredentialExists/Create/Update/Delete） | List/Get/Create/Update/DeletePasskey |
| `public.two_factor` + `users.two_factor_enabled` | id/user_id/secret/backup_codes + flag | `TwoFactorStore`（Get/Set/Delete；Set/Delete 同事务同步 flag） | Get/Set/DeleteTwoFactor |

## 4. 行为差异、边界与缺口

1. **不在范围**：完整 OAuth/OIDC 授权服务器、WebAuthn 密码学验证/挑战生命周期、登录/注册/回调 HTTP 路由、邮件/短信发送、通知/推送、用户头像文件存储；`auth.proto` 不发明 challenge/RP/redirect 字段。
2. **未挂载**：新增 `AuthHandler` 提供 `Handler`/`Mount`，未加入 `internal/edge/server` 默认路由与 `cmd/lobe-core` 装配；请求需由既有 edge authn 中间件注入已验证 `kernel.ActorContext`。
3. **表无 workspace 列**：六张表均为 user-global；所有 store 固定 `user_id = actor.UserID`，actor 的 `WorkspaceID` 不参与查询、不跨用户放大。`users` 全局唯一查询/`FindByToken`/`CredentialExists` 仅供预检与验证器使用。
4. **敏感字段不回读**：accounts 的 provider tokens 与 Better Auth credential hash、auth_sessions token、verifications value、two_factor secret/backup codes 均写入基线列但不进入返回 message/record/session snapshot；响应只给出 `has_*` 或 `expired/configured/enabled`。
5. **verifications 归属**：`public.verifications` 无 `user_id`/`workspace_id`，无法像其他表直接用列隔离。本实现由 `core.VerificationOwnedBy` 基于基线 identifier/value 形态判定（value=userID、identifier 含 userID/email、JSON value.email=email），store SQL 预筛 + app 复核；`Consume` 在事务锁内执行 guard，非本人不删行。该规则为启发式；未认证的 sign-in/email-OTP 等登录流程不在本轮，接入时需由 auth 流程直接使用全局 store，而不是通过 owner API 暴露。
6. **2FA schema 差异**：基线 `public.two_factor` 没有 Better Auth `verified` 列；以 `users.two_factor_enabled` 表达启用状态，`SetTwoFactor` 替换行并置 true、`DeleteTwoFactor` 清除并置 false；secret/backup_codes 按不透明字符串存基线列（未实现 Better Auth `symmetricEncrypt` 密钥逻辑）。
7. **accounts 唯一性**：`public.accounts` 仅有主键，无 `(provider_id, account_id)` 唯一索引；本层不新增 schema 约束，只映射主键冲突与必填校验。
8. **users 写权限**：profile RPC 仅允许用户可编辑字段（username/email/phone/avatar/name/is_onboarded/preference/onboarding/agent_onboarding/interests），`email_verified/role/banned/ban_expires/two_factor_enabled` 等由专用流程维护且不能通过 profile RPC 自写；`normalized_email` 在 RPC 只读、未自动随 email 归一。
9. **用户删除**：`DeleteUserProfile` 删除 `users` 行并依赖 schema 级联（accounts/auth_sessions/passkey/two_factor）；不复刻基线 `UserModel.deleteUser` 的 share-visitor topic/channel/pending-transfer 等业务清理（留待用户生命周期装配）。`verifications` 无 FK，按全局表独立清理。
10. **验证清理**：`FindByIdentifier` 不隐式删除过期行（避免读路径全局副作用）；`Consume`/`DeleteExpired` 显式处理；API 未暴露全局 `DeleteExpired`。`last_active_at` 不随读取自动推进。
11. **错误与脱敏**：store 错误只保留 op/kind/SQLSTATE/constraint；API 对 Internal 固定返回 `"internal error"`，不泄漏 SQL/绑定值/token/secret。

## 5. 验证

执行命令（真实 PG17；临时库前缀 `lobe_native_identity_{store,app,api}_*`，结束 `DROP DATABASE ... WITH (FORCE)` 并核对无残留；不触碰 `lobechat_test_hl`）：

```bash
go test -p 1 -count=1 ./internal/domain/identity/...
go vet ./internal/domain/identity/...
golangci-lint run ./internal/domain/identity/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

结果：上述命令全部 exit 0（`golangci-lint` 0 issues）；`make gen-check` 在提交生成物后通过。原始输出与提交 SHA 见 LOBE-739 任务文档与交付评论。
