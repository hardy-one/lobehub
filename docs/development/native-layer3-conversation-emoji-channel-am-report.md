# LOBE-830 交付报告 — L3 conversation EmojiPack CRUD 与 Channel RBAC/Trash 细节

## 1. 基线、分支与提交

- 任务：LOBE-830（父任务 LOBE-593）
- 基线：`8b89827fbdcf760490088e4784c95f523623efca`（主线 `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 的 `refactor/native-backend` HEAD，启动前确认）
- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-conversation-emoji-channel-am`
- 分支：`refactor/native-layer3-conversation-emoji-channel-am`
- 实现提交：`45044c31937ced22078c63302ee3ed5a37cdabfd`
  （`✨ feat(conversation): complete emoji pack CRUD and channel RBAC/trash details (LOBE-830)`）
- 交付报告提交：本文件所在提交（见 `git log -1`）；未 push。
- 只读基线参照：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）；未修改主线 worktree 与只读基线。
- 证据日志目录：`/home/hardy/Workspace/LobeHub/LOBE-830-evidence/`（01~04 原始输出）。

## 2. 基线盘点与映射

基线仓库只读盘点：

- 冻结 schema：`db/schema.sql`（本仓库）中 `emoji_packs` / `custom_emojis` /
  `user_emoji_packs` / `global_files` / `files` / `channels` / `channel_members` /
  `channel_messages` / `channel_threads` / `channel_sections` /
  `channel_message_files` / `channel_member_grants` / `channel_agent_grants` /
  `channel_credential_grants` / `channel_jobs` / `channel_audit` / `trash_items` /
  `workspace_members`；未新增迁移。
- 基线 Drizzle/类型/契约来源：`packages/database/src/schemas/emoji.ts`、
  `packages/types/src/emoji.ts`、`packages/database/migrations/0230_custom_emoji_and_reactions.sql`、
  `apps/cli/src/api/emoji.ts`（`channel.emoji.*` procedure 契约：create/createBatch/
  createPack/favorites/packs/remove/renamePack/resolve/save/update）、
  `packages/types/src/trash.ts`（`TRASH_RESOURCE_TYPES` 含 `channel`、`channelThread`）、
  `packages/database/src/models/trash.ts`（`privateChannel`：channel visibility=private 或
  agent/project private）、`packages/database/src/models/file.ts`（`global_files` 去重/
  onConflictDoNothing 语义）。基线 OSS 源码中无服务端 emoji/channel 路由实现文件，
  因此按冻结 schema + CLI procedure 契约 + 现有 LOBE-792/776/783 原生实现落地。
- 基线 `channel_member_grants` / `channel_agent_grants` 表无 expiry 列；仅
  `channel_credential_grants` 有 `expires_at`（`once` scope CHECK 禁止 expiry）。

| 基线契约/表 | 原生落地 | 说明 |
| --- | --- | --- |
| `emoji.createPack` / `emoji.renamePack` / pack 删除与分享可见性 | `EmojiPackService.CreateEmojiPack/RenameEmojiPack/DeleteEmojiPack/UpdateEmojiPackVisibility` + `store/emoji_pack_crud_store.go` | user-owned `kind=pack`，`removed_at` 软删，favorites pack 保护 |
| `emoji.create` / `emoji.createBatch` | `CreateCustomEmoji` / `CreateCustomEmojiBatch` | `file_id` 解析 `files` 行并写 `global_files` 元数据行，或显式 hash/type/size/url；按 file_hash 去重 |
| `emoji.update` / `emoji.remove` / `emoji.save` | `UpdateCustomEmoji` / `DeleteCustomEmoji` / `SaveCustomEmoji` | 更新/软删/保存到 favorites；`removed_at` 后历史 token 仍可 resolve |
| `emoji.favorites` / `emoji.packs` / `emoji.resolve` | `ListFavoriteEmojis` / `ListAccessibleEmojiPacks` / `ResolveCustomEmojis` + 既有 `ListEmojiPacks`/`GetEmojiPack` | favorites 隐式 pack 自动创建；发现/分享列表过滤分页；Get 支持可选分页 |
| `packages/types/src/trash.ts` channel/channelThread | `TrashResourceType` 追加 `CHANNEL=10`/`CHANNEL_THREAD=11`；`wiring/channel_trash_port.go` | channel soft delete/thread soft delete 注册 `trash_items`，接入 LOBE-824 TrashDomainPort |
| `channel_sections` / `channel_message_files` | `QuerySectionsPage` / `QueryMessageFilesPage` + proto current/page_size/total | 向后兼容分页，默认 50、显式 1..100 |
| `workspace_members` + channel 角色 | `channelBoundarySQL` 围栏 + `requireWorkspaceWriteAccess` + 目标 workspace 成员校验 | workspace 读写 RBAC：active member 可读，member+ 可写，viewer 写拒绝 |
| `channel_credential_grants.expires_at` | 既有实现 + 复核/回归 | 冻结 schema 只有该 grant 表有 expiry；member/agent grant 无 expiry 列 |

## 3. 交付内容

### 3.1 Proto 与生成物（向后兼容）

- `proto/lobehub/v1/conversation/contact.proto`：`EmojiPackService` 5 → 17 RPC（新增
  `CreateEmojiPack`/`RenameEmojiPack`/`DeleteEmojiPack`/`UpdateEmojiPackVisibility`/
  `ListAccessibleEmojiPacks`/`CreateCustomEmoji`/`CreateCustomEmojiBatch`/
  `UpdateCustomEmoji`/`DeleteCustomEmoji`/`SaveCustomEmoji`/`ListFavoriteEmojis`/
  `ResolveCustomEmojis`）；`CustomEmoji` 追加 `url=16`/`file_type=17`；`GetEmojiPackRequest`
  追加 `current=2`/`page_size=3`；新增 `EmojiStringList`/`EmojiPackCollection` 等消息。
- `proto/lobehub/v1/conversation/channel_ops.proto`：`ListChannelSectionsRequest` 追加
  `current=1`/`page_size=2`；`ListChannelMessageFilesRequest` 追加 `current=3`/`page_size=4`，
  `ListChannelMessageFilesResponse` 追加 `total=2`。
- `proto/lobehub/v1/conversation/conversation.proto`：`TrashResourceType` 追加
  `TRASH_RESOURCE_TYPE_CHANNEL=10`、`TRASH_RESOURCE_TYPE_CHANNEL_THREAD=11`。
- `make gen` 重新生成 Go/Rust/TS，`make gen-check` 零差异；既有 RPC/字段号未变。

### 3.2 EmojiPack

- 新增 `core/emoji_pack.go`（title/name/keywords/bound_emojis/batch 限额与校验）与
  `store/emoji_pack_crud_store.go`（pack CRUD/可见性/发现列表、隐式 favorites pack、
  custom emoji 创建/批量/更新/软删/保存/解析、`global_files` 元数据行、`GetEmojiPackPage`）。
- `global_files`：仅元数据行写入（`hash_id/file_type/size/url/metadata/creator`），不处理
  图片字节、缩略图或对象存储；`files` 行仍由上传/夹具提供。
- `store/emoji_pack_store.go` 扩展 `GetEmojiPackPage` 分页与 `global_files` 元数据联表。
- `app/emoji_pack_service.go`/`app/contact_ports.go`/`api/emoji_pack_handler.go` 完整接线
  与错误映射（NotFound/AlreadyExists/FailedPrecondition/InvalidArgument）。

### 3.3 Channel RBAC 与统一 Trash

- `store/channel_scope.go`：workspace 边界叠加 active `workspace_members` EXISTS 围栏；
  `requireWorkspaceWriteAccess` 要求 workspace 角色 member/admin/owner（viewer 拒绝）；
  `validateWorkspaceMemberReference` 校验 AddMember 目标为 active workspace 成员。
- 所有 Channel/ChannelOps 写路径接入 workspace role 校验；sections 与
  `channel_credential_grants` 查询 SQL 叠加成员围栏；既有 personal 语义保持。
- `store/channel_trash.go`：channel/channelThread 入 bin 注册（root + child、TTL、私有快照、
  idempotent）、恢复、彻底删除、parentTrashed、creator/owner 权限；`SoftDelete`/
  `SoftDeleteThread`/`Restore`/`Purge` 与 `trash_items` 事务联动。
- `store/trash_visibility.go`/`trash_unified.go`/`trash_records.go`：channel/channelThread
  私有侧与 orphan prune 支持；`wiring/channel_trash_port.go` 实现 LOBE-824
  `TrashDomainPort`；`internal/edge/assembly/runtime.go` 注入 `ChannelTrashPortFactory`。

### 3.4 ChannelOps 分页与 Grant expiry

- `store/channel_ops_records.go`、`channel_section_store.go`、`channel_file_store.go`、
  `app/channel_ops_{ports,service}.go`、`api/channel_ops_handler.go`：sections 与 message
  files 分页（store 返回 Items+Total，API 默认 50、显式 1..100、current>=0）。
- Grant expiry 按冻结 schema：仅 `channel_credential_grants.expires_at` 支持并
  保持既有校验/过滤/解析行为（once 禁止 expiry、未来时间校验、resolve 过期拒绝、列表
  默认排除过期/includeExpired、Get 计算 expired）；member/agent grant 表无 expiry 列，
  不新增迁移或伪列。

## 4. 真实 PG / API 测试

新增测试：

- `store/emoji_pack_crud_store_test.go`：`TestEmojiPackStoreCRUDFavoritesGlobalFilesAndDiscovery`
- `store/channel_rbac_trash_store_test.go`：`TestChannelStoreWorkspaceMemberAndRoleGuards`、
  `TestChannelStoreTrashRegistrationRestorePurgeAndPrivateSnapshot`
- `api/emoji_pack_crud_api_test.go`：`TestEmojiPackHandlersPGCrudFavoritesDiscoveryAndGlobalFiles`、
  `TestEmojiPackHandlersNewRPCsAuthAndNilDB`
- `api/channel_rbac_pagination_api_test.go`：`TestChannelHandlersWorkspaceMemberRoleGuards`、
  `TestChannelOpsHandlersSectionsAndMessageFilesPagination`
- `api/unified_trash_channel_pg_test.go`：`TestUnifiedTrashChannelAndThreadLifecycle`、
  `TestUnifiedTrashChannelWorkspaceSidesAndRBAC`

既有 channel/emoji/trash 测试更新 workspace 成员夹具后回归通过。测试复用
`lobe_native_conversation_{store,api}_*` 临时库，结束 DROP 并查残留，不触碰
`lobechat_test_hl`；`-p 1` 运行。

## 5. 门禁原始输出

### 01 `go test -p 1 -count=1 ./internal/domain/conversation/...`
```text
$ go test -p 1 -count=1 ./internal/domain/conversation/...
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	65.738s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.010s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	73.082s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
exit=0
```

### 02 `go vet` / `golangci-lint run` / `go build ./...` / `CGO_ENABLED=0 go build ./...`
```text
$ go vet ./internal/domain/conversation/...
exit=0
$ golangci-lint run ./internal/domain/conversation/...
0 issues.
exit=0
$ go build ./...
exit=0
$ CGO_ENABLED=0 go build ./...
exit=0
```

### 03 `cd proto && buf lint && buf breaking --against buf.baseline.bin`
```text
$ cd proto && buf lint
exit=0
$ cd proto && buf breaking --against buf.baseline.bin
exit=0
```

### 04 `make gen-check`
```text
$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

### 05 临时库残留检查
```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select datname from pg_database where datname like 'lobe_native_%' order by 1"
exit=0
(no rows above means no retained temporary databases)
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select datname from pg_database where datname = 'lobechat_test_hl'"
lobechat_test_hl
exit=0
```

## 6. 差异与未实现项

- **EmojiPack 未实现（明确不在范围）**：真实图片处理/缩略图/尺寸探测/动画转码、对象存储
  上传/删除、`files` 上传流程、pack/emoji 的恢复（`removed_at` 撤销恢复）RPC、workspace-scope
  pack 创建/管理 RPC、通知/日志统计/外部分享链接；`CreateCustomEmoji` 仅接受已有的
  `files` 行或显式 file 元数据，不接收文件字节。
- **Channel/ChannelOps 未实现（明确不在范围）**：真实 WebSocket/SSE 推送、Agent 身份发
  消息/回复与 routing 决策、ChannelOps job 执行/claim/租约 worker/调度、Webhook、文件对象
  存储/解析、网关实时连接、AgentRuntime；`channel_member_grants`/`channel_agent_grants`
  冻结 schema 无 expiry 列，未新增迁移；`credential` 值本身不入库。
- **Channel Trash 边界**：channel/channelThread 通过 `TrashDomainPort` 支持统一回收站
  注册/列表/恢复/purge/空批/私有侧/prune；channel purge 依赖既有 FK 顺序清理（jobs/
  grants/thread messages/threads/messages/channel），不清理外部对象存储（无对象）。
- **未 push**；worktree 干净；`lobechat_test_hl` 保留未动；无 `lobe_native_*` 临时库残留。
