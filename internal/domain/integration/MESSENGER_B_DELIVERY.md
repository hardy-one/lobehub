# LOBE-742（L3 integration 域 B）交付报告

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-messenger-b`
- 分支：`refactor/native-layer3-integration-messenger-b`（从主线 `refactor/native-backend` 创建，未 push）
- 主线基线 SHA：`6fca2da28edb95bc89bcf98ca4ced27b75566607`
  - 主线 `git log --oneline -6` 已确认该基线包含 integration 域 A 与前序批次：

    ```text
    6fca2da28ed Merge branch 'refactor/native-layer3-integration-core-a' into refactor/native-backend
    90cd3bbbdf1 Merge branch 'refactor/native-layer3-knowledge-expertise' into refactor/native-backend
    1974f120686 Merge branch 'refactor/native-layer3-knowledge-user-memory' into refactor/native-backend
    fe27562041a Merge branch 'refactor/native-layer3-identity-api-key' into refactor/native-backend
    29418303ed6 Merge branch 'refactor/native-layer3-workspace-api-b' into refactor/native-backend
    59cfd269520 Merge branch 'refactor/native-layer3-conversation-message' into refactor/native-backend
    ```

- 交付（实现 + 测试 + proto/生成物 + README）commit：
  `e75bb4f1409c985dd34313023c6c2686d2902d6e`
  `✨ feat(integration): add messenger, bot provider and agent inbox stores and APIs (LOBE-742)`
- 本交付报告作为后续 docs 提交落在同一分支；分支 HEAD 以 `git log -1` 为准。
- 范围：
  - 新增 3 个独立 proto：`bot_provider.proto`（`AgentBotProviderService` 6 RPC +
    `SystemBotProviderService` 6 RPC）、`messenger.proto`（`MessengerInstallationService`
    5 RPC + `MessengerAccountLinkService` 5 RPC）、`agent_inbox.proto`（`AgentInboxService`
    8 RPC），不改既有 integration proto 中已合入服务；
  - 新增 `internal/domain/integration/{core,store,app,api}` 批次 B 实现与真实 PG 测试；
  - 覆盖表：`agent_bot_providers`、`system_bot_providers`、`messenger_installations`、
    `messenger_account_links`、`agent_inbox_messages`，并校验直接关联的 `agents` /
    `agent_accounts` / `topics` / `workspace_members` / `users` / `workspaces`；
  - 更新 `internal/domain/integration/README.md` 与 `{core,store,app,api}/README.md`。

## 2. 新增/修改文件

- Proto 与生成物：
  - `proto/lobehub/v1/integration/bot_provider.proto`
  - `proto/lobehub/v1/integration/messenger.proto`
  - `proto/lobehub/v1/integration/agent_inbox.proto`
  - `gen/go/lobehub/v1/integration/{bot_provider,messenger,agent_inbox}{,_grpc}.pb.go`
  - `gen/go/lobehub/v1/integration/integrationv1connect/{bot_provider,messenger,agent_inbox}.connect.go`
  - `gen/ts/lobehub/v1/integration/{bot_provider,messenger,agent_inbox}_{pb,connect}.ts`
  - `gen/rust/lobehub/v1/integration/lobehub.v1.integration{,.tonic}.rs`
- Core：
  - `internal/domain/integration/core/messenger_rules.go`（bot provider / messenger /
    inbox 字段校验、分页上限、workspace 行管理、installer/agent 权限谓词）
  - `internal/domain/integration/core/messenger_rules_test.go`
- Store：
  - `store/agent_scope.go`（agent 可用性 / topic / account 引用校验）
  - `store/messenger_records.go`
  - `store/bot_provider_store.go`（AgentBotProviderStore、SystemBotProviderStore）
  - `store/messenger_installation_store.go`
  - `store/messenger_account_link_store.go`
  - `store/agent_inbox_store.go`
  - `store/{bot_provider_store_test,messenger_store_test,agent_inbox_store_test}.go`
  - `store/errors.go`（新增唯一/状态 sentinels）、`store/fixtures_test.go`
- App：
  - `app/secret_object.go`（credentials 对象 JSON + KeyVault 加密）
  - `app/bot_provider_service.go`、`app/messenger_installation_service.go`、
    `app/messenger_account_link_service.go`、`app/agent_inbox_service.go`
  - `app/errors.go`（新增 sentinel 映射）、`app/messenger_test.go`
- API：
  - `api/bot_provider_handler.go`、`api/messenger_handler.go`、
    `api/agent_inbox_handler.go`、`api/messenger_mapping.go`
  - `api/bot_provider_handler_test.go`、`api/messenger_handler_test.go`、
    `api/agent_inbox_handler_test.go`、`api/messenger_auth_test.go`
  - `api/support_test.go`（新 handler 挂载）、`api/fixtures_test.go`
- 文档：`internal/domain/integration/README.md` 与 `{core,store,app,api}/README.md`。

## 3. 基线 file:line 映射

基线 checkout：`/home/hardy/Workspace/LobeHub/lobehub`（冻结 `5270b46b30a`）。

| 基线对象 | 基线 file:line | 本实现 |
| --- | --- | --- |
| `agent_bot_providers` schema | `packages/database/src/schemas/agentBotProvider.ts:26-78`；迁移 `0088_fix_benchmark_add_bot_provider.sql:1-24`、`0094_agent_bot_providers_add_settings.sql:1`、`0106/0107/0108` workspace 列/索引、`0232_bot_provider_last_active_at.sql:1`；native `db/schema.sql:380-393`、唯一索引 `:8841` | `store/bot_provider_store.go:29-40,79-400`；proto `bot_provider.proto:21-41`；API `api/bot_provider_handler.go:18-230` |
| `AgentBotProviderModel` | `packages/database/src/models/agentBotProvider.ts:19-400`（create `:37`、delete `:66`、query `:98`、findById `:117`、update `:139`、markActive `:369`） | `store/bot_provider_store.go:97-398`；`app/bot_provider_service.go:57-320` |
| `agentBotProviderRouter` | `apps/server/src/routers/lambda/agentBotProvider.ts:183-760`（create `:208`、delete `:280`、getByAgentId `:329`、list `:433`、update `:710`） | `proto/.../bot_provider.proto:21-41` + `api/bot_provider_handler.go:54-230` + `app/bot_provider_service.go:101-320` |
| `system_bot_providers` schema | `packages/database/src/schemas/systemBotProvider.ts:31-75`；迁移 `0101_add_messenger_tables.sql:31-41,56`；native `db/schema.sql:4548-4560`、唯一索引 `:14554` | `store/bot_provider_store.go:41-44,446-697`；proto `bot_provider.proto:45-65`；API `api/bot_provider_handler.go:234-451` |
| `SystemBotProviderModel` | `packages/database/src/models/systemBotProvider.ts:47-195`（findByPlatform `:66`、findById `:81`、listAll `:96`、upsertByPlatform `:111`、update `:149`、setEnabled `:174`、delete `:187`） | `store/bot_provider_store.go:446-697`；`app/bot_provider_service.go:337-522` |
| `messenger_installations` schema | `packages/database/src/schemas/messengerInstallation.ts:15-91`；迁移 `0101_add_messenger_tables.sql:14-29,48-49,53-55`；native `db/schema.sql:3536-3553`、唯一索引 `:13560` | `store/messenger_installation_store.go:15-379`；proto `messenger.proto:17-35`；API `api/messenger_handler.go:16-213` |
| `MessengerInstallationModel` | `packages/database/src/models/messengerInstallation.ts:45-206`（findByTenant `:48`、findById `:74`、listByInstallerUserId `:89`、upsert `:113`、markRevoked `:158`、updateRotatedToken `:170`、listExpiringSoon `:194`） | `store/messenger_installation_store.go:96-378`；`app/messenger_installation_service.go:52-213` |
| `messenger_account_links` schema | `packages/database/src/schemas/messengerAccountLink.ts:23-127`；迁移 `0101_add_messenger_tables.sql:1-12,45-46,50-52`、`0106/0107/0108`、`0123_resource_permissions_and_messenger_credentials.sql:13-14,22`；native `db/schema.sql:3515-3532`、唯一索引 `:13532/13539/13546` | `store/messenger_account_link_store.go:15-560`；proto `messenger.proto:44-62`；API `api/messenger_handler.go:215-400` |
| `MessengerAccountLinkModel` | `packages/database/src/models/messengerAccountLink.ts:82-440`（upsertForPlatform `:151`、delete `:278`、deleteByPlatform `:284`、list `:292`、findByPlatform `:302`、findById `:319`、setActiveAgent `:359`） | `store/messenger_account_link_store.go:135-559`；`app/messenger_account_link_service.go:51-320` |
| messenger tRPC routers | `apps/server/src/routers/lambda/messenger/installations.ts:63,140`；`links.ts:28,34,42,75`；`linkToken.ts:148` | `proto/.../messenger.proto:17-62` + `api/messenger_handler.go:57-400` + app 两 service |
| `agent_inbox_messages` schema | `packages/database/src/schemas/agentInboxMessage.ts:34-119`；迁移 `0183_project_order_and_agent_signals.sql:1-28,72-99,141-147`；native `db/schema.sql:781-798`、唯一索引 `:9585` | `store/agent_inbox_store.go:15-668`；proto `agent_inbox.proto:20-46`；API `api/agent_inbox_handler.go:18-321` |
| `AgentInboxModel` | `packages/database/src/models/agentInbox.ts:145-730`（deliver `:182`、findEntry `:223`、claimWake `:270`、markRead `:444`、markAllRead `:471`、list `:491`、findById `:559`、listSummaries `:576`、unreadCount `:628`、countForAccount `:719`） | `store/agent_inbox_store.go:96-667`（不含 wake/digest）；`app/agent_inbox_service.go:27-258` |
| agent inbox tRPC | `apps/server/src/routers/lambda/agentAccount.ts:189-410`（list `:189`、unreadCount `:210`、search `:230`、get `:391`、markRead `:399`、markAllRead `:405`） | `proto/.../agent_inbox.proto:20-46` + `api/agent_inbox_handler.go:49-321` + `app/agent_inbox_service.go:70-258` |

## 4. 验收命令原始输出

### 4.1 `go test -p 1 -count=1 ./internal/domain/integration/...`（exit 0）

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	9.726s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.002s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	13.598s
TEST_EXIT=0
```

完整日志：`LOBE-742-evidence/01-go-test.log`。verbose 真实 PG 运行见
`LOBE-742-evidence/11-go-test-verbose.log`（含 PostgreSQL 17.11 临时库创建/迁移/删除与
逐用例 PASS，`VERBOSE_TEST_EXIT=0`）。

### 4.2 `go vet`（exit 0）

```text
$ go vet ./internal/domain/integration/...
VET_DOMAIN_EXIT=0
$ go vet ./...
VET_ALL_EXIT=0
```

日志：`LOBE-742-evidence/02-go-vet-domain.log`、`04-go-vet-all.log`。

### 4.3 `golangci-lint run ./internal/domain/integration/...`（exit 0）

```text
0 issues.
LINT_EXIT=0
```

日志：`LOBE-742-evidence/03-golangci-lint.log`。

### 4.4 双构建（exit 0）

```text
$ go build ./...
BUILD_EXIT=0
$ CGO_ENABLED=0 go build ./...
CGO0_BUILD_EXIT=0
```

日志：`LOBE-742-evidence/05-go-build.log`、`06-go-build-cgo0.log`。

### 4.5 `make gen-check`（exit 0）

执行环境 PATH 复用主线相邻 worktree 已安装的固定版本工具（`buf` / `protoc-gen-*` /
`sqlc` / `protoc-gen-es` / `protoc-gen-connect-es`）。

```text
$ make gen-check
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
```

日志：`LOBE-742-evidence/10-make-gen-check.log`。`buf lint` 与
`buf breaking --against buf.baseline.bin` 均 exit 0（`07-buf-lint.log`、
`08-buf-breaking.log`）；既有 `device.proto` / `connector.proto` /
`inbound_webhook.proto` / `integration.proto` diff 为空
（`09-existing-proto-diff.log`）。

### 4.6 临时库清理与基线库保留

```text
$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_integration_%' ORDER BY 1"
INTEGRATION_LEFTOVER_EXIT=0
$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
LOBECHAT_TEST_HL_EXIT=0
```

日志：`LOBE-742-evidence/12-db-check.log`（`lobe_native_integration_*` 查询输出为空）。

## 5. 真实 PG 测试覆盖

- `store/bot_provider_store_test.go`
  - `TestAgentBotProviderStoreLifecycleAndScope`：personal CRUD、settings、密文列
    round-trip、`(platform, application_id)` 跨用户全局唯一冲突、agent 可用性、workspace
    public/private provider 可见性、其他 workspace 隔离、`MarkActive` 不改
    `updated_at`、删除/NotFound/nil DB。
  - `TestSystemBotProviderStoreLifecycle`：按 platform upsert 的 created 标志、覆盖保留
    id/created_at、list/update/setEnabled/delete、settings/connection_mode。
- `store/messenger_store_test.go`
  - `TestMessengerInstallationStoreLifecycleAndScope`：installer-scoped 读写、跨用户
    隐藏/拒绝覆盖、reinstall 保留 id/created_at 并清 `revoked_at`、token 轮换、撤销幂等、
    已撤销不可轮换、重新激活、平台过滤。
  - `TestMessengerAccountLinkStoreLifecycleAndConflicts`：user-scoped CRUD、跨用户隔离、
    identity/user-platform-tenant/application 三种唯一冲突、relink 冲突、缺省更新与
    clear、`SetActiveAgent`、删除/NotFound、非法 UUID/nil DB。
- `store/agent_inbox_store_test.go`
  - `TestAgentInboxStoreLifecyclePaginationAndFilters`：幂等 source 投递/unique
    冲突、account/topic/agent 作用域校验、`(received_at, id)` keyset
    分页、全部过滤、update/clear topic/read_at、markRead/markAllRead/countUnread、删除、
    nil DB。
  - `TestAgentInboxStoreWorkspaceVisibility`：workspace public/private agent 可见性、
    private agent 跨成员隐藏与写拒绝、跨 workspace 隔离、member 向 public agent 投递。
- `api/bot_provider_handler_test.go`：真实 PG + ConnectRPC h2c/httptest；personal/workspace
  provider 生命周期、agent/window scope、creator/owner 管理、viewer 拒绝、唯一冲突、
  credentials 加解密与响应不泄露、无 cipher `FailedPrecondition`、`markActive`；
  system provider upsert/update/enable/delete、凭据不泄露。
- `api/messenger_handler_test.go`：installation upsert/reinstall/revoke/reactivate/
  rotate、跨 installer 隔离、已撤销不可轮换、凭据密文；account link upsert/get/list/
  set active/unlink、agent 作用域授权、viewer 写拒绝、三种唯一冲突。
- `api/agent_inbox_handler_test.go`：幂等投递、跨作用域 source 冲突、keyset 分页与
  next cursor、全部过滤、update/topic 校验、markRead/markAllRead/countUnread、删除、
  workspace 可见性、viewer 读侧允许/写拒绝、非法参数。
- `api/messenger_auth_test.go`：5 个新 service 共 30 RPC 在 missing actor / anonymous
  下返回 `Unauthenticated`，nil DB 返回固定 `Internal "internal error"`。
- `core/messenger_rules_test.go` / `app/messenger_test.go`：纯规则矩阵、secret JSON
  加密与 sentinel 错误映射。

## 6. 差异与缺口

- 不在范围（未实现）：真实 Discord/Telegram/Slack/微信/Lark 平台连接与消息投递、
  webhook HTTP receiver、OAuth 回调、bot 运行/连接状态探测、Slack `auth.test`
  reconcile、WeChat/Linq QR/session、push window、`/api/v1/agent/inbox` HTTP 入口、
  link token Redis 流程、IM binder 通知、`GatewayService`/router 失效副作用、
  edge/cmd 装配。
- `SystemBotProviderService` 当前仅要求已认证 actor；部署管理员 RBAC 需在
  edge/develop-center 装配层补齐（`ActorContext` 尚无部署管理员标志）。
- `AgentBotProvider` 未实现跨 scope reclaim/delete（严格按当前 scope 删除）、平台
  credential mask/格式校验/feature access/owner binding/runtime lookup；`SystemBotProvider`
  未实现 runtime enabled-platform lookup；`MessengerInstallation` 未实现
  `listExpiringSoon` 与 server-only `findByTenant` lookup。
- `MessengerAccountLink` 未暴露 server-only `findByPlatformUserWithCredentials` /
  `findAllByPlatformWithCredentials` 等运行时查询；RPC 仅面向用户自有权属操作。
- `AgentInbox` 未实现 `agent_mails` 正文/附件/codes join、wake claim/release/digest、
  `markWaitConsumed` / `waitConsumedBy` 更新、配额与运行期上下文注入；`agent_accounts`
  与 `topics` 仅做直接引用与作用域校验，未交付完整 agent 域 store/API。
- 未接入完整 cloud RBAC `PermissionEvaluator`；域内按 workspace 角色、agent 可用性、
  creator/owner 与 installer 规则判定。
- 协议差异：`GetMessengerLink` 缺失返回 `NotFound`（基线 tRPC `getMyLink` 返回
  `null`）；`UpsertMessengerLink.active_agent_id` 使用三态 `NullableString` 明确区分
  “保留/清空/设置”；`AgentInbox.ListInboxMessages` 默认 20、最大 100，并返回
  `InboxCursor{id, received_at}`。
- 实现差异：`SystemBotProviderStore.Upsert` 通过 `RETURNING (xmax = 0)` 返回 created；
  `AgentBotProviderStore` 全部读路径额外 JOIN/EXISTS agent 可用性，比基线模型更严格；
  `MessengerInstallationStore.Upsert` 保护跨用户 installer 行，避免覆盖他人安装。

## 7. 交付卫生

- 基线主线 `lobehub-native-rewrite` 保持 `6fca2da28ed`，工作区干净。
- 实现 commit：`e75bb4f1409c985dd34313023c6c2686d2902d6e`（gitmoji 前缀）。
- 本报告作为 docs commit 落在同一分支；最终 `git state` 证据记录在
  `LOBE-742-evidence/13-git-state.log`。
- 分支未 push（无 upstream；`origin/refactor/native-layer3-integration-messenger-b`
  不存在），未修改主线 worktree。
- 测试临时库 `lobe_native_integration_*` 均在测试结束时 DROP 并复查无残留；
  `lobechat_test_hl` 保留。
