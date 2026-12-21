# L3 knowledge FTS outbox 触发器覆盖交付报告（LOBE-819）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 语义基线（只读） | `/home/hardy/Workspace/LobeHub/lobehub`（`next`，上游冻结 `5270b46b30a`；`captureInfrastructure.ts` 当前 `CURRENT_CAPTURE_VERSION=2`） |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`） |
| 主线基线 SHA | `2466f136fd2a4405d9f758618c5897960b7c7a5e` |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-fts-outbox-ad` |
| 本任务分支 | `refactor/native-layer3-knowledge-fts-outbox-ad` |
| 实现提交 | `07a69e360a37ad71ef326ef137cf1e856a4da41a` |
| 文档提交 | 本报告所在的 `📝 docs(knowledge)` 提交；不 push |

主线与只读基线 worktree 未写入；本分支从 `2466f136fd2a4405d9f758618c5897960b7c7a5e` 创建，未 push。

## 2. 交付范围

- 盘点冻结 schema 与基线 `packages/database/src/repositories/ftsSearchSyncOutbox/`
  （`captureInfrastructure.ts`、`captureHistory.json`）及 `ftsSearch` 的实体清单：
  `documents` / `files` / `knowledgeBases` 已由 LOBE-741/757 覆盖；`messages` /
  `topics` / `userMemories` 及其 fanout / child / persona 触发器和跨域级联仍为缺口。
- 在 `internal/platform/ftsoutbox` 抽取共享的 outbox 入队（复用
  `queue.EnqueueSQLTx`）、消息/主题触发器判定与 FK 级联删除集合展开，供
  conversation / knowledge / agent / workspace store 复用。
- 为 `messages`、`topics`、`userMemories`（含 memory fanout、5 个 memory child 表、
  `personaDocuments`）的全部 Go 写路径补同事务 outbox 入队；不改变对外 RPC 语义。
- 真实 PostgreSQL 17 临时库测试覆盖入队内容/优先级/实体 id、回滚、重复写/删除与级联；
  更新 knowledge store/wiring 与 conversation/agent/workspace store README。
- 不实现 Rust `lobe-fts-sync` drain、Elasticsearch 索引迁移/重建 CLI、后台周期 worker、
  dead-letter 运维或 edge/cmd 装配。

## 3. 基线触发器映射

基线事实来自 `/home/hardy/Workspace/LobeHub/lobehub`（冻结 `5270b46b30a`）：

| 基线位置 | 语义 | 本层实现 |
| --- | --- | --- |
| `packages/database/src/repositories/ftsSearchSyncOutbox/captureInfrastructure.ts:47-107` | `capture_fts_search_sync_change`：INSERT 10、DELETE 0；UPDATE 仅在搜索列实际变化时入队，ownership 列（messages `user_id,workspace_id`；topics `user_id,workspace_id`；userMemories `user_id`）变化 → 0 | `internal/platform/ftsoutbox/triggers.go` 的 `MessageUpdateItem` / `TopicUpdateItem`；userMemories 在知识 store `UpdateMemory`/`TrashMemory`/`RestoreMemory` 入队 parent |
| `captureInfrastructure.ts:59-78`、`packages/database/src/utils/searchableText.ts:2` | messages 额外过滤：`role <> 'tool'` 且 content 或 summary 至少含一个非空白（POSIX `[:space:]` + 显式 Unicode 空白 + U+FEFF）；UPDATE 时旧/新均不可搜索则不入队；DELETE 不做该过滤 | `internal/platform/ftsoutbox/triggers.go` 的 `HasSearchableText` / `MessageSearchable` / `MessageUpdateItem`；`MessageStore` 各写路径严格按旧/新快照判定 |
| `captureInfrastructure.ts:110-125`、`:260-380` | topics / messages 触发器列（v2，均不含 `updated_at`）；user_memories 触发器含 `updated_at`，fanout 触发器不含 `updated_at` | `internal/domain/conversation/store/fts_outbox.go`、`internal/domain/knowledge/store/fts_outbox.go`；soft-delete/restore 等 v2 未列列变更不入队 |
| `captureInfrastructure.ts:129-190` | `capture_fts_search_sync_memory_fanout`：user_memories 变更时按 `user_memory_ids @> [memory_id]` 与 `user_memory_id` 展开 memoryContexts/Preferences/Activities/Identities/Experiences | `internal/domain/knowledge/store/fts_outbox.go` 的 `memoryFanoutItemsTx` |
| `captureInfrastructure.ts:191-205` | `knowledge_base_files` fanout 已在 LOBE-757 覆盖 | 复用既有 `enqueueKnowledgeBaseFilesFanoutTx`，本次未改语义 |
| `db/schema.sql` FK | `messages.topic_id/thread_id/agent_id`、`topics.agent_id`、`threads.topic_id`、`message_groups.*`、`user_memories_*` 均 `ON DELETE CASCADE` | `internal/platform/ftsoutbox/cascade.go` 的 `CollectCascadeTx` 在删除前展开；`user_memory_*` fanout 在删除前采集 |

## 4. 实体覆盖表

| 实体 | 覆盖状态 | 本层写入路径（同事务入队） |
| --- | --- | --- |
| `documents` / `files` / `knowledgeBases` | 已有（LOBE-741/757） | `DocumentStore`、`FileWriteStore`、`KnowledgeBaseStore`（未改语义） |
| `messages` | **本任务补齐** | `MessageStore.Create` / `BatchCreate`（搜索过滤 10）；`MessageStore.Update`（Role/Content/Summary，搜索字段实际变化 10、ownership 0）；`Delete` / `DeleteMany` / `DeleteAll` / `Purge` 与 topic/thread/agent/workspace 级联（0）；`BatchMoveTopics`（10）；agent transfer（0/10） |
| `topics` | **本任务补齐** | `Create` / `BatchCreate`、`BranchAtMessage`、`DuplicateTopic`、`ImportTopic`、goal handoff（`insertTopic`）→ 10；`Update`（搜索列实际变化 10、ownership 0）；`MarkRead` / `CancelRateLimitContinuation` / `SettleRunningOperation`（status 变化 10）；`BatchMoveTopics`；`Delete` / `BatchDelete` / `DeleteAll` / `Purge` 与 agent purge / workspace delete 级联（0） |
| `userMemories` | **本任务补齐** | `CreateMemory`（10 + fanout）；`UpdateMemory`（parent 10，fanout 列被 patch 时 fanout 10）；`TrashMemory` / `RestoreMemory`（parent 10，fanout 不触发）；`DeleteMemory`（parent 0 + fanout 0）；`DeleteAllMemories`（全部 parent 0 + fanout 0 + persona 0） |
| `memoryContexts` / `memoryPreferences` / `memoryActivities` / `memoryIdentities` / `memoryExperiences` | **本任务补齐** | `Create*Memory`（10）、`Update*`（10）、`Delete*` / `DeleteContext`（0）、父 memory 删除的 fanout（0） |
| `personaDocuments` | **本任务补齐** | `UpsertPersona` / `RestorePersonaVersion`（10）、`DeletePersona` / `DeleteAllMemories`（0） |
| `agents` / `chatGroups` | 未覆盖（本任务 scope 外） | 记录为剩余缺口；其自身 trigger 未入队 |

软删/恢复语义说明（按 v2 基线触发器列）：

- `messages` / `topics` 的 soft-delete/restore 只改 `deleted_at` / `is_deleted` / `updated_at`
  （messages 的 re-parent 只改 `parent_id`），v2 触发器列不含这些列，因此与基线一致**不入队**；
  硬删、ownership 变化与 status 变化仍按上面覆盖。
- `user_memories` 的 v2 触发器包含 `updated_at`，因此 `TrashMemory` / `RestoreMemory` 与
  `UpdateMemory`（始终追加 `updated_at`）都会入队 parent 10；但 fanout 触发器不含
  `updated_at`，故 trash/restore 不触发 fanout。
- `agent/store` 的 `TrashAgents` / `RestoreAgents` 只改 `deleted_at` / `is_deleted` /
  `updated_at`，与基线一致不入队。

## 5. 实现说明

### 5.1 共享层 `internal/platform/ftsoutbox`

- `EnqueueItemsTx` / `EnqueueIDsTx`：对一次调用内的 `(entity, document_id)` 去重并保留
  最低 priority，按稳定顺序调用 `queue.EnqueueSQLTx`；后者沿用基线
  `ON CONFLICT (entity, document_id)` upsert（priority LEAST、attempts/lease/dead/
  last_error 重置、revision `nextval`），因此重复写/删除幂等、可重试。
- `MessageInsertItem` / `MessageUpdateItem` / `TopicUpdateItem`：复刻
  `capture_fts_search_sync_change` 的搜索列变化判定、messages 可搜索性、ownership
  优先级（0）与 `updated_at` 不触发的语义。
- `CollectCascadeTx`：在 DELETE 前对 `messages`/`topics`/`threads`/`agents`/
  `message_groups`/`workspaces`/`users` 种子做迭代闭包查询，展开 PostgreSQL
  `ON DELETE CASCADE` 链（topic → thread/message_group → message、agent/workspace/user
  → agent/topic/thread/group/message），保证级联删除的 message 也能入队 0。

### 5.2 conversation store

- `fts_outbox.go`：消息/主题快照装载与入队封装。
- `message_store.go`：`insertMessage` 改为接收 `*sql.Tx` 并在插入后按可搜索性入队。
- `message_update.go`：`Update` 在 Role/Content/Summary 被 patch 时先 `FOR UPDATE`
  读取旧快照，更新后以旧/新快照判定；metadata/usage 分支保持原有锁定与合并语义。
- `message_delete.go`：`Delete` / `DeleteMany` / `DeleteAll` / `Purge` 用
  `CollectCascadeTx` 收集实际/级联删除的 message 并入队 0；`DeleteAll` 先
  `SELECT ... FOR UPDATE` 再删除以保留闭包信息。
- `topic_update.go` / `topic_maintenance_extra.go` / `topic_store.go` /
  `topic_branch.go` / `topic_duplicate.go` / `topic_import.go`：
  创建/复制/导入/handoff/更新/MarkRead/Cancel/Settle/BatchMove 全路径入队。
- `topic_delete.go`：硬删/批量/全删/purge 入队 topics 0 并展开级联 messages 0。
- `thread_query.go` / `thread_trash.go`：线程硬删/purge 级联 messages 入队 0。

### 5.3 agent store

- `agent_transfer_store.go`：`moveTransferTopics` / `moveTransferMessages` 先读取旧
  快照，按 ownership（0）、`session_id`/`agent_id` 等搜索列（10）与消息可搜索性入队；
  同一消息的 ownership 与 session 变化合并为一条（取最低 priority）。
- `agent_trash_store.go`：`purgeAgentsTx` 的 `UPDATE messages SET agent_id = NULL`
  改为 `RETURNING` 并按可搜索性入队 10；`DELETE FROM agents` 前用
  `CollectCascadeTx` 展开 topics/messages，删除后入队 0。
- `TrashAgents` / `RestoreAgents` 不触发（理由见 §4）。

### 5.4 knowledge store

- `user_memory_store.go`：`CreateMemory` / `UpdateMemory` / `TrashMemory` /
  `RestoreMemory` / `DeleteMemory` / `DeleteAllMemories` 事务化并接入 parent/fanout/
  persona 入队；`UpdateMemory` 的 fanout 仅在 fanout 列被 patch 时触发。
- `user_memory_children.go`：5 个 child 表的 create/update/delete 与 `DeleteContext`、
  `deleteChildParentMemory` 同事务入队，删除 fanout 在删除 parent 前采集。
- `user_memory_persona.go`：`upsertPersonaTx` 在真正写文档时入队 10；`DeletePersona`
  事务化并入队 0；未变化的 `UpsertPersona` 不写库也不入队。

### 5.5 workspace store

- `workspace_store.go`：`Delete` 通过 `CollectCascadeTx`（`WorkspaceIDs`）展开
  workspace → agents/topics/threads/message_groups → messages，删除后同事务入队
  topics/messages 0；非 owner、未命中与 pending transfer 守卫路径不写 outbox。

## 6. 测试矩阵（真实 PostgreSQL 17）

新增测试均使用各域现有 `lobe_native_*` 临时库基础设施（Goose 全量迁移，
`DROP DATABASE ... WITH (FORCE)` 清理并检查同前缀残留，不触碰 `lobechat_test_hl`）：

| 文件 | 覆盖 |
| --- | --- |
| `internal/domain/conversation/store/fts_outbox_test.go` | `TestMessageFtsOutboxLifecycleWithRealPG`：create/update 内容 revision 递增、同值与非投影列不递增、软删/恢复不入队、硬删 0、重复删除幂等；`TestMessageFtsOutboxSearchableEligibilityWithRealPG`：tool 插入/更新不入队、role→assistant 入队、空白/NBSP 不可搜索、可搜索性双向转换；`TestTopicFtsOutboxLifecycleWithRealPG`：create/update 同值/非投影列/MarkRead/软删/恢复/硬删与 user+tool message 级联；`TestTopicBatchMoveAndThreadDeleteFtsOutboxWithRealPG`：BatchMoveTopics 与 thread 级联删除；`TestConversationFtsOutboxRollsBackOnEnqueueFailure`：故障触发器下 message/topic create/update/delete 全部回滚 |
| `internal/domain/agent/store/fts_outbox_test.go` | `TestAgentPurgeFtsOutboxWithRealPG`：TrashAgents 不入队、PurgeAgents detach 可搜索消息 10、tool detach 不入队、级联 topics/messages 0；`TestAgentTransferFtsOutboxWithRealPG`：TransferAgents ownership 0、tool message 排除；`TestAgentFtsOutboxRollsBackOnEnqueueFailure`：purge/transfer 失败全量回滚 |
| `internal/domain/knowledge/store/user_memory_fts_outbox_test.go` | `TestUserMemoryFtsOutboxParentAndFanoutWithRealPG`：create/update/trash/restore/delete、fanout 10、state-only 不 fanout、delete 0；`TestUserMemoryFtsOutboxChildLifecycleWithRealPG`：activity 创建/更新/删除；`TestUserMemoryFtsOutboxDeleteContextAndAllWithRealPG`：DeleteContext 与 DeleteAllMemories（含 persona）；`TestUserMemoryFtsOutboxPersonaDeleteWithRealPG`：persona 未变化不写、删除 0；`TestUserMemoryFtsOutboxRollsBackOnEnqueueFailure`：create/context/update/delete 回滚 |
| `internal/domain/workspace/store/fts_outbox_test.go` | `TestWorkspaceDeleteFtsOutboxWithRealPG`：workspace 删除级联 topics + 可搜索/tool messages 均入队 0，且无多余行 |

## 7. 门禁原始输出

以下命令在 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-fts-outbox-ad`
（实现提交 `07a69e360a3`）执行，PATH 使用任务指定的
`lobehub-native-rewrite/.tools/bin`、`.tools/cargo/bin`、`tools/ts/node_modules/.bin`。

### 7.1 领域全量真实 PG 测试

```text
$ go test -p 1 -count=1 ./internal/domain/knowledge/... ./internal/domain/conversation/... ./internal/domain/agent/... ./internal/domain/workspace/...
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	40.421s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.012s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.122s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	195.691s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	46.123s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	53.168s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	84.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	20.712s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	28.810s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	29.159s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.020s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	16.725s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring	[no test files]
exit=0
```

### 7.2 vet / golangci-lint

```text
$ go vet ./internal/platform/ftsoutbox/... ./internal/domain/knowledge/... ./internal/domain/conversation/... ./internal/domain/agent/... ./internal/domain/workspace/...
exit=0

$ golangci-lint run ./internal/platform/ftsoutbox/... ./internal/domain/knowledge/... ./internal/domain/conversation/... ./internal/domain/agent/... ./internal/domain/workspace/...
0 issues.
exit=0
```

### 7.3 构建与生成物检查

```text
$ go build ./...
exit=0

$ CGO_ENABLED=0 go build ./...
exit=0

$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

## 8. 临时库 / worktree / 未实现项

- 临时库：本次新增及全量测试使用各域既有 `lobe_native_*` 前缀（如
  `lobe_native_conversation_store_`、`lobe_native_agent_store_`、
  `lobe_native_knowledge_store_`、`lobe_native_workspace_store_`），测试入口在退出时执行
  `DROP DATABASE ... WITH (FORCE)` 并检查同 run 前缀残留；全部门禁结束后查询确认无
  `lobe_native_*` 残留，`lobechat_test_hl` 保持存在：

```text
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1"
(no rows)

$ docker exec lobe-postgres psql -U postgres -Atc "SELECT count(*) FROM pg_database WHERE datname = 'lobechat_test_hl'"
1
```

  查询期间若同机存在其它并发任务正在运行的 `lobe_native_*` 测试库，本任务不删除其它
  任务正在使用的库。
- 工作区：实现提交 `07a69e360a3` 与本报告提交均在
  `/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-fts-outbox-ad`，分支
  `refactor/native-layer3-knowledge-fts-outbox-ad`，基线
  `2466f136fd2a4405d9f758618c5897960b7c7a5e`；未 push；提交后 `git status --porcelain`
  为空。
- 未实现项：Rust `lobe-fts-sync` drain、真实 Elasticsearch 集群/索引迁移与重建 CLI、
  后台周期 worker、dead-letter 运维、edge/cmd 装配（任务明确范围外）；`agents` /
  `chatGroups` 等其它实体的基线触发器；identity 域 session/user 删除级联
  （跨域 scope 明确列出的 conversation/knowledge/agent/workspace 之外，记录为剩余缺口）；
  `FileWriteStore` 软删除（基线硬删除触发器路径不同）。
