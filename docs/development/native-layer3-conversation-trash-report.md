> **历史快照**：本文记录 LOBE-764 交付当时的 TrashService 编排与装配状态；后续 LOBE-824 已交付统一跨域 TrashService，conversation 域 9/9 服务均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/conversation/README.md` 与 `internal/domain/conversation/api/README.md` 为准；历史门禁证据与数字保持原样。

# L3 conversation 域 E：TrashService 回收站编排交付报告（LOBE-764）

## 1. 基线与提交

- 主线基线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`，分支
  `refactor/native-backend`，启动基线 HEAD
  `739a9cd83f69a9c3be82839f9b7c5254f9d00a4a`（`🔀 merge(knowledge): integrate Layer 3
  knowledge FTS sync B (LOBE-757)`）。
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-conversation-trash-e`，
  分支 `refactor/native-layer3-conversation-trash-e`，从上述基线创建。
- 交付实现 commit：
  `fed1522677483d25d1e2d14023e818451703815e` — `✨ feat(conversation): add TrashService
  recycle bin orchestration (LOBE-764)`。
- 本报告以独立 `📝 docs(conversation)` 提交追加；未 push，未修改主线 worktree
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 与基线 checkout
  `/home/hardy/Workspace/LobeHub/lobehub`。

## 2. 范围与实现摘要

- **proto**：`proto/lobehub/v1/conversation/conversation.proto` 新增独立
  `service TrashService`（6 RPC：`ListTrashItems`、`CountTrashByType`、
  `RestoreTrashItems`、`PurgeTrashItems`、`EmptyTrash`、`TrashResources`）与
  `TrashItem`/`TrashCursor`/`TrashResource`/`TrashResourceType` 等消息枚举；
  `gen/go`（pb+grpc+connect）、`gen/rust`（prost+tonic）、`gen/ts`（pb+connect）生成物
  随实现提交。既有 `ConversationService` 65 个 RPC 对外行为不变，仅内部联动
  `trash_items` 注册/清理。
- **core**：`core/trash.go` — 5 类 conversation trash 资源常量、30 天保留期
  `TrashExpiresAt`、标题 trim/runes 截断、`topicId:documentId` 复合键编解码。
- **store**：新增 `trash_records.go`、`trash_store.go`、`trash_restore.go`、
  `trash_purge.go`、`trash_resources.go`（`public.trash_items` root 注册/冲突去重/归属
  过滤/keyset 列表/按类型计数/依赖多轮原子恢复/批量 purge/过期或批量 empty/批次入 bin）；
  新增 `thread_trash.go`，并在 `topic_delete.go`、`message_delete.go`、
  `topic_comment_store.go`、`topic_document_store.go` / `topic_document_trash.go` 中把
  Topic/Message/Thread/TopicComment/TopicDocument 的软删、恢复、硬删与 purge 路径放进
  同一事务联动。
- **app**：新增 `app/trash_ports.go` / `app/trash_service.go`（`TrashService` +
  `TrashRepository` 端口），校验资源类型、批量 1..200、limit 0..200/0..1000、去重保序。
- **api**：新增 `api/trash_handler.go` / `trash_mapping.go` / `trash_errors.go`，
  实现 `TrashServiceHandler`，从 `kernel.ActorContext` 派生 actor/workspace，固定安全错误
  文案；`NewTrashHandler(db).Mount(mux)` 挂载
  `/lobehub.v1.conversation.TrashService/*`。
- **文档**：更新 `internal/domain/conversation/README.md`、`store/README.md` §9、
  `api/README.md` §10。

## 3. 软删/恢复/purge 与 `trash_items` 联动映射

| 资源 | 软删/入 bin 事务联动 | 恢复（同事务） | 彻底删除 / 硬删（同事务） | 级联 / 关联表一致性 |
| --- | --- | --- | --- | --- |
| `topic` | `TopicStore.SoftDelete*` 事务内 `UPDATE topics` stamp 后对每条返回行 `registerTrashRootTx`（`ON CONFLICT` 刷新可重试、root_id=NULL、保留首次 project_id） | `TrashStore.Restore` 校验 root 归属与 agent/group 父是否 trashed；`TopicStore.restoreTx` 清双列并 `removeTrashRowsForResourcesTx` 删除 registry root | `Purge` 仅删 `is_deleted IS TRUE`；`cleanupTrashUnderTopicsTx` 先收集并清理 messages/threads/topic_comments/topic_document 的 registry 行，再删 topic 由 FK 级联 | topic 软删时 messages/threads/comments/topic_documents 由父可见性隐藏、不逐个注册；恢复后重新可见；purge/硬删后子表与 registry 均清理 |
| `message` | `MessageStore.SoftDelete` 在既有重挂子节点/stamp 事务末尾注册每个请求 message 为 root，tool-result companion 作为 child（`root_id`，meta 含 `messageTree{parentId,childIds}`、`role`、`parentTitle`、`ownerId`） | 校验 parent message/topic 不 trashed（同批多轮重试）；连同 child companions 一并恢复，按 `childIds` 回挂；删除 root+child registry | root 连同 companions 一并删除；`Delete`/`DeleteMany`/`DeleteAll` 硬删后清理对应 registry，未同时删除的 children 提升为 root | message 软删不丢 tool companion 关系；restore 后 `m_child` 回挂；purge 后 parent 保持已重挂到的祖先 |
| `thread` | 新 `ThreadStore.SoftDelete` 事务内 stamp 后注册 root（title/content 摘要、meta `topicId/type/parentThreadId`、project 取自 topic） | `ThreadStore.restoreTx` 清双列并移除 registry；TrashStore 校验父 topic/parent thread 不在 bin | `ThreadStore.Purge` 仅删 trashed 行并清理 registry；现有 `Delete`/`DeleteAll` 硬删清理 registry | 父 topic 级联隐藏；topic purge/硬删时 `cleanupTrashUnderTopicsTx` 清 thread registry |
| `topicComment` | `TopicCommentStore.ModerateRemove` 事务内写 30d 审核窗口并注册 `topicComment` root（meta `topicId/parentCommentId/messageId`） | `restoreModeratedTx` 校验 moderator 与窗口、清 moderated 三列并移除 registry；TrashStore 校验父 topic live/可见 | `TrashStore.Purge` 仅删 moderated/deleted 且无回复评论，有回复返回 `ErrTrashPurgeBlocked`；`Delete` 墓碑/硬删/GC 清理 registry | 评论删除仍保持既有墓碑语义（内容抹空不可恢复）；仅 moderation 路径可恢复；topic purge 清理 comment registry 与行 |
| `topicDocument` | junction 无软删列：`TopicDocumentStore.trashAssociationTx` 同事务锁行、删 `topic_documents` 并注册 `topicDocument` root（`resource_id=<topic>:<document>`，meta 存 topic/document/user/workspace/createdAt） | `restoreAssociationTx` 校验 topic/文档 live 可见后按原始字段重建 junction 并移除 registry | `TrashStore.Purge` 无源行可删，仅移除 registry；旧 `Disassociate`/`DeleteByTopicID`/`DeleteByDocumentID` 同事务清理对应 registry | topic 软删时 junction 由 topic fence 隐藏、恢复后重现；topic purge FK 级联删 junction 并清理 topicDocument 暂存 registry；`Associate` 重建时清理陈旧 stash registry |

共同约束：

- **幂等**：root upsert `ON CONFLICT (resource_type, resource_id) DO UPDATE` 且 `WHERE`
  限定 user/workspace 相同（不跨 scope 抢占）；child `ON CONFLICT DO NOTHING`；重复
  `SoftDelete` 只匹配 live 行返回 0 且不重 stamp；`TrashResources` 对已由 caller 入 bin
  的资源返回原 root；`ListTrashItems` 只列 `root_id IS NULL`，children 不单独列出。
- **失败回滚**：所有软删/注册、恢复、purge、empty、批次入 bin 均在同一 `BeginTx` 事务；
  `TestTrashStoreRegistrationFailureRollsBackSourceMutation` 通过 `trash_items` 触发器强制
  失败，验证 topic/message/thread 无 stamp、topic_document junction 保留、registry 0 行。
- **归属/权限**：`trashItemScopeSQL` 强制
  `COALESCE(deleted_by_user_id,user_id)=caller` + personal `user_id=caller AND workspace_id
  IS NULL` / workspace `workspace_id=ws`；越域 registry id 返回 `ErrTrashItemNotFound`
  （API NotFound），越域源资源返回 `ErrReferenceViolation`（API NotFound），列表/计数
  仅涵盖 caller 可管理 roots。无统一跨域 TrashService 与 workspace owner/admin RBAC。
- **级联**：`cleanupTrashUnderTopicsTx` 在 topic 被硬删/purge 前清理子资源 registry；
  `Purge`/`Empty` 对 message root 连同 child companions 一起删除；`Empty` 支持
  `expired_only` + `limit` + `has_more` 分批清空。

## 4. 差异与缺口

- **跨域 TrashService 缺口**：agent 域现有 `TrashAgents` 直接写同一 `trash_items`
  （agent root + topic/message child）；本域 `TrashService` 只识别 conversation 5 类
  roots，不列出/操作 agent/widget/task 等类型，也未实现统一跨域 handler interface。
  agent 软删级联下的 thread/comment/topicDocument 新子类型不会被 agent purge 清理。
- **RBAC/角色缺口**：`kernel.ActorContext` 不带 workspace role，本实现统一“仅本人按下
  删除的 roots 可列/恢复/purge”，未复制基线 owner/admin 跨成员管理、public/private
  side 列表与 `meta.private` 快照；workspace 共享 public 资源删除仍采用既有模型层
  workspace 可见性规则（RBAC 校验由上层路由/后续任务接入）。
- **Topic 子表策略**：与基线一致，topic 软删不逐个 stamp/register messages/threads/
  comments/topic_documents，仅通过父可见性隐藏与 purge FK 级联 + registry 清理；
  未实现 `removeFiles`、worktree 清理、inbound webhook 清理等外部副作用。
- **TopicComment**：`DeleteTopicComment` 的墓碑语义保持不可恢复（内容已抹空）；只有
  moderation 路径进入 `trash_items`；无 owner/RBAC 审核删除 RPC。
- **TopicDocument**：以暂存 junction 行实现独立入 bin/恢复（非基线 junction 行为）；
  knowledge 域文档删除导致 junction 级联时，不会主动清理本域暂存的 topicDocument
  registry 行（需后续 prune/共享服务）。
- **定时清理**：`EmptyTrash(expired_only=true)` 已实现，但无后台 sweep worker 与时间预算。
- **装配**：未改 `cmd/lobe-core`/edge，新增 `TrashService` 已提供 `Handler`/`Mount` 但
  尚未挂载到运行入口（任务明确 edge/cmd 装配不在范围）。
- **未实现**：S3/文件清理、agent/knowledge 跨域 TrashService、RBAC、后台定时任务。

## 5. 真实 PG 测试与原始输出

临时库 harness 位于 `store/main_test.go` 与 `api/main_test.go`：前缀
`lobe_native_conversation_store_` / `lobe_native_conversation_api_`，创建
`lobe_native_conversation_*_<pid>_<token>_main`，执行 Goose 全量迁移，测试后
`DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留，不触碰 `lobechat_test_hl`，使用
`-p 1` 串行。

新增测试矩阵：

- `store/trash_store_test.go`（真实 PG）：
  - `TestTrashStoreTopicAndMessageRegistrationRestoreIdempotence`
  - `TestTrashStoreCascadeAndAssociatedTableConsistency`
  - `TestTrashStoreThreadCommentDocumentAndParentGuard`
  - `TestTrashStoreExpiryEmptyAndAtomicBatchRollback`
  - `TestTrashStoreRegistrationFailureRollsBackSourceMutation`
  - `TestTrashStoreWorkspaceIsolationAndOwnership`
- `api/trash_handler_pg_test.go`（真实 PG ConnectRPC）：Topic/Message 列表/计数/分页/
  跨用户隔离/恢复/purge/Empty；Thread/TopicComment/TopicDocument 批量入 bin、逆序恢复、
  关联重建、parentTrashed 回滚、多轮依赖恢复、topic purge 级联。
- `api/trash_handler_auth_test.go`：6 RPC 缺失 actor/anonymous/nil DB，19 项非法参数，
  缺失 UUID NotFound。
- `app/trash_service_test.go`：nil repo、list/count/batch/empty/TrashResources 校验与
  去重透传。

### 5.1 新用例 verbose 输出（`go test -p 1 -count=1 -v ... -run TestTrash*`）

```text
=== RUN   TestTrashStoreTopicAndMessageRegistrationRestoreIdempotence
--- PASS: TestTrashStoreTopicAndMessageRegistrationRestoreIdempotence (0.53s)
=== RUN   TestTrashStoreCascadeAndAssociatedTableConsistency
--- PASS: TestTrashStoreCascadeAndAssociatedTableConsistency (0.52s)
=== RUN   TestTrashStoreThreadCommentDocumentAndParentGuard
--- PASS: TestTrashStoreThreadCommentDocumentAndParentGuard (0.49s)
=== RUN   TestTrashStoreExpiryEmptyAndAtomicBatchRollback
--- PASS: TestTrashStoreExpiryEmptyAndAtomicBatchRollback (0.51s)
=== RUN   TestTrashStoreRegistrationFailureRollsBackSourceMutation
--- PASS: TestTrashStoreRegistrationFailureRollsBackSourceMutation (0.45s)
=== RUN   TestTrashStoreWorkspaceIsolationAndOwnership
--- PASS: TestTrashStoreWorkspaceIsolationAndOwnership (0.45s)
PASS
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	5.890s
exit=0

--- PASS: TestTrashHandlerUnauthenticatedAnonymousAndNilDB (0.01s)
--- PASS: TestTrashHandlerInvalidArgumentsAndNotFound (0.46s)
--- PASS: TestTrashHandlerTopicMessageListRestorePurgeAndEmpty (0.50s)
--- PASS: TestTrashHandlerThreadCommentDocumentCascadeAndParentGuard (0.59s)
PASS
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	3.600s
exit=0

--- PASS: TestTrashServiceNilRepository (0.00s)
--- PASS: TestTrashServiceListAndCountValidation (0.00s)
--- PASS: TestTrashServiceBatchValidationAndPassThrough (0.00s)
PASS
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.003s
exit=0
```

### 5.2 全量 conversation 域测试

```text
$ go test -p 1 -count=1 ./internal/domain/conversation/...
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	15.718s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	28.323s
exit=0
```

## 6. 门禁命令原始输出

```text
$ go vet ./...
exit=0
（无输出）

$ golangci-lint run ./internal/domain/conversation/...
0 issues.
exit=0

$ go build ./...
exit=0
（无输出）

$ CGO_ENABLED=0 go build ./...
exit=0
（无输出）

$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

临时库残留检查：

```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_conversation_%' ORDER BY 1"
（无输出）
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT count(*) FROM pg_database WHERE datname = 'lobechat_test_hl'"
1
```

无 `lobe_native_conversation_*` 残留，`lobechat_test_hl` 保持存在。

## 7. 交付状态

- 分支：`refactor/native-layer3-conversation-trash-e`；实现提交
  `fed1522677483d25d1e2d14023e818451703815e`；未 push。
- 工作区：实现提交后 `git status --porcelain` 为空；本报告与文档随独立
  `📝 docs(conversation)` 提交追加，提交后工作区同样干净。
- 主线 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 未被写入。
