# conversation/api — `ConversationService` Topic ConnectRPC handler（L3-32）

本目录把 `proto/lobehub/v1/conversation/conversation.proto` 的 `ConversationService`
Topic 面（21 个 unary RPC）接到 L3-31 合入的 `store.TopicStore`（真实
`public.topics`）。本层只做协议适配：生成接口实现、actor→scoped store 构造、请求校验与
映射、响应映射、Connect 错误码翻译。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `topic_handler.go` | `TopicHandler`：实现生成的 `ConversationServiceHandler` 接口、`NewTopicHandler(db)`、`Handler`/`Mount`、21 个 Topic RPC、`resolveActor`、按请求构造 scoped `TopicStore` |
| `mapping.go` | proto ↔ `TopicStore` 映射：`Topic`/`TopicCreateInput`/`TopicUpdateValue`/Query 参数 → store 入参；`TopicRecord` → proto；状态/可见性/排序/批量 scope 枚举、`Struct`/`Value`/`Timestamp`、tri-state nullable patch |
| `errors.go` | store 错误 → ConnectRPC code；Internal/未知错误固定通用消息，不转发 SQL/绑定值/驱动消息 |
| `topic_handler_auth_test.go` | 全部 21 RPC：缺失 actor / anonymous → `Unauthenticated`；nil DB → 固定 `Internal "internal error"`；参数/枚举/时间戳/分页 → `InvalidArgument` |
| `topic_handler_pg_test.go` | 真实 PG：CRUD 全字段往返、批量创建、metadata 合并、MarkRead、硬删、错误映射（client_id/id 冲突、缺失引用、跨用户 NotFound）、列表过滤/排序/分页/openedByAgentIds 三态 |
| `topic_handler_delete_pg_test.go` | 真实 PG：软删/列出回收站/恢复/purge、空批输入、硬删/批删/全部删、按 session/group/agent 的软删与硬删 own/workspace scope、nil session 分支 |
| `topic_handler_scope_pg_test.go` | 真实 PG：personal / workspace 隔离、private/public/null/legacy owner 可见性、跨用户/跨 workspace NotFound、share visitor 默认隐藏、`X-User-Id`/`X-Workspace-Id` 伪造头无效 |
| `topic_test_support_test.go` | h2c/httptest 服务启动、ActorContext 构造、Connect 错误断言、proto fixture helper |
| `main_test.go` / `fixtures_test.go` | 临时 PG17 库 harness（`lobe_native_conversation_api_<pid>_<token>_main`，测试后 `DROP DATABASE ... WITH (FORCE)` 并检查残留，不触碰 `lobechat_test_hl`）与 SQL fixture |

## 2. Proto / RPC ↔ 基线映射

`proto/lobehub/v1/conversation/conversation.proto` 的 `ConversationService` 从 Layer 0
空占位扩展为 21 个 Topic unary RPC；生成物 `gen/go`（pb + grpc + connect）、`gen/rust`
（prost + tonic）、`gen/ts`（pb + connect）全部随任务提交，`make gen && make gen-check`
零差异。基线依据：只读 `/home/hardy/Workspace/LobeHub/lobehub` 的
`packages/database/src/models/topic/*`、`apps/server/src/routers/lambda/topic/*`、
`packages/types/src/topic/topic.ts`、`apps/server/src/services/trash/index.ts`，以及
`internal/domain/conversation/store/README.md`。

| Proto RPC | 请求 → `TopicStore` | 基线来源 | 行为 / 差异 |
| --- | --- | --- | --- |
| `GetTopicDetail` | `id` → `FindByID` | `topic.getTopicDetail` / `TopicModel.findById` / `findOwnTopicById` | 不可见/不存在/已软删 → `NotFound`；返回整行 |
| `GetTopics` | filters/排序/分页 → `Query` | `topic.getTopics` / `TopicModel.query` | 支持 `openedByTopicId > groupId > agentId > containerId` 分支、`openedByAgentIds` 三态（消息缺失 vs present-empty）、trigger/status/favorite/onlyMine 过滤、`updatedAt`/`status` 排序、total；`pageSize` 上限 100（API 层，匹配基线 zod max(100)） |
| `GetTopicsByIds` | `ids` → `FindByIDs` | `TopicModel.findByIds`（原生扩展） | 按首次出现顺序去重，缺失/不可见 id 省略 |
| `CreateTopic` | `TopicCreateInput` → `Create` | `topic.createTopic` / `TopicModel.create` | 服务端生成 `tpc_<12>`（或可选显式 `id`）；session/agent/group 必须位于 actor 作用域；冲突 → `AlreadyExists`，缺失引用 → `NotFound` |
| `BatchCreateTopics` | `inputs` → `BatchCreate` | `topic.batchCreateTopics` / `TopicModel.batchInsert` | 单事务按输入顺序创建；任一失败整体回滚；比基线 `batchInsert` 写更多列/校验 |
| `UpdateTopic` | `id` + tri-state `value` → `Update` | `topic.updateTopic` / `TopicModel.update` | 空 patch 也推进 `updated_at`；tri-state 支持显式清 NULL；不可见 → `NotFound` |
| `UpdateTopicMetadata` | `id` + `metadata` → `UpdateMetadata` | `topic.updateTopicMetadata` / `TopicModel.updateMetadata` | `SELECT … FOR UPDATE` 行锁合并，`onboardingSession` 浅合并，不推进 `updated_at`；不可见 → `NotFound` |
| `MarkTopicRead` | `id` → `MarkRead`（miss 时 `FindByID` 区分） | `topic.markTopicRead` / `TopicModel.markRead` | 仅 `unread → active` 时 `cleared=true`；可见但非 unread → `cleared=false`；不可见/不存在 → `NotFound` |
| `DeleteTopic` | `id` → `Delete` | `TopicModel.deleteTopic`（硬删） | 只删可见 live 行（排除 trashed/visitor）；影响 0 → `NotFound`；FK 级联由 PG 执行 |
| `BatchDeleteTopics` | `ids` → `BatchDelete` | `TopicModel.batchDelete`（硬删） | 只删可见 live 行；越权/缺失/已删跳过，返回影响行数（幂等，不报 NotFound） |
| `DeleteAllTopics` | — → `DeleteAll` | `TopicModel.deleteAll` | 硬删调用者本人（`mine`）live 行，排除队友/visitor/trashed |
| `BatchDeleteTopicsBySessionId` | `session_id` + `scope` → `BatchDeleteBySessionID` | `TopicModel.batchDeleteBySessionId` | `session_id` 缺省匹配 `session_id IS NULL`；`scope` 默认/OWN 只删本人，WORKSPACE 扩到可见行 |
| `BatchDeleteTopicsByGroupId` | `group_id` + `scope` → `BatchDeleteByGroupID` | `TopicModel.batchDeleteByGroupId` | 同上；`group_id` 缺省匹配 `group_id IS NULL` |
| `BatchDeleteTopicsByAgentId` | `agent_id` + `scope` → `BatchDeleteByAgentID` | `TopicModel.batchDeleteByAgentId` | 仅 `agent_id = $`（无 inbox/legacy/session 分支）；空 agent_id → `InvalidArgument` |
| `SoftDeleteTopics` | `ids` + `scope` → `SoftDelete` | `topic.removeTopic` / `topic.batchDelete` 回收站语义 → `TopicModel.softDelete` | 写 `deleted_at` + `is_deleted=true` 并返回更新行；只匹配 live 行，已 trashed 不重 stamp；`scope` 默认 OWN（比 store 默认更保守） |
| `SoftDeleteAllTopics` | — → `SoftDeleteAll` | `topic.removeAllTopics` 模型部分 → `TopicModel.softDeleteAll` | 软删调用者本人 live 行（`mine`），不删队友/visitor |
| `SoftDeleteTopicsBySessionId` | `session_id` + `scope` → `SoftDeleteBySessionID` | `topic.batchDeleteBySessionId` 回收站语义 → `TopicModel.softDeleteBySessionId` | 同上 scope 语义 |
| `SoftDeleteTopicsByGroupId` | `group_id` + `scope` → `SoftDeleteByGroupID` | `topic.batchDeleteByGroupId` 回收站语义 → `TopicModel.softDeleteByGroupId` | 同上 scope 语义 |
| `RestoreTopics` | `ids` → `Restore` | 回收站 restore / `TopicModel.restore` | 只恢复 trashScope 内 `is_deleted IS TRUE` 的行，清 `deleted_at`/`is_deleted` 为 NULL；live 行不动 |
| `ListTrashedTopics` | `ids` → `FindTrashedByIDs` | 回收站 find → `TopicModel.findTrashedByIds`（原生扩展） | 按输入顺序去重，仅返回 trashScope 内已软删行 |
| `PurgeTopics` | `ids` → `Purge` | 回收站 purge / `TopicModel.purge` | 仅硬删 trashScope 内 `is_deleted IS TRUE` 的行并返回被删 id；live 行不动，FK 级联 |

`Topic` 消息覆盖 `TopicStore.TopicRecord` 全列：可空列用 proto3 `optional` 保留 SQL NULL
（`favorite`/`status`/`visibility`/`is_deleted` 的三值也随之保留）；`metadata`/`cost`/
`usage` 映射为 `google.protobuf.Struct`（`nil` = SQL NULL 或非对象 JSON；非 nil 空 map =
present 空对象）；`editor_data` 映射为 `google.protobuf.Value`。

枚举：`TopicStatus` 对应基线 `TOPIC_STATUSES` 8 个值；`TopicVisibility` 对应
`private`/`public`，另含只读 legacy 值 `owner`（读取映射、写入拒绝）；`TopicQuerySortBy`
对应 `updatedAt`/`status`（`UNSPECIFIED` 默认 `updatedAt`）；`TopicBulkScope` 对应基线
`own`/`workspace`（`UNSPECIFIED`/`OWN` → `restrict_to_creator=true`，`WORKSPACE` →
`false`）。`TopicCreateInput` 不接受 `sender_id`（server-owned share visitor 标记），
`created_at`/`updated_at`/`accessed_at`/`deleted_at`/`is_deleted`/`user_id`/`workspace_id`
不可由请求写入；`UpdateTopic` 覆盖 `TopicStore.TopicUpdate` 的可写列（tri-state wrapper
`NullableString`/`NullableBool`/`NullableInt64`/`NullableDouble`/`NullableTimestamp`/
`NullableStruct`/`NullableValue`/`NullableTopicStatus`/`NullableTopicVisibility`）。

## 3. Actor 来源、scope 与挂载

- `kernel.WithActorContext(ctx, actor)` 由认证层注入；每个 RPC 先 `resolveActor(ctx)`：
  缺失 actor、anonymous、无 UserID 或非法 principal → `CodeUnauthenticated`（不触达
  store）。
- **请求体不包含 caller user id 或 workspace id**。每请求按 actor 构造
  `TopicStoreOptions{UserID: actor.UserID(), WorkspaceID: actor.WorkspaceID()}`：
  actor 无 workspace 时 personal 模式（`user_id=caller AND workspace_id IS NULL`）；
  actor 带 workspace 时 workspace 模式（`workspace_id=ws` + visibility/creator 过滤）。
  `IncludeShareVisitor` 不暴露，始终 false。
- 实测 `X-User-Id` / `X-Workspace-Id` 请求头对 handler 无影响；跨用户/跨 workspace
  访问统一 `NotFound` 或空结果，不泄露存在性。
- 当前已由 `internal/edge/assembly/runtime.go` 挂载到 edge ConnectRPC 路由；独立挂载方式示例：

```go
mux := http.NewServeMux()
api.NewTopicHandler(db).Mount(mux) // 挂载 /lobehub.v1.conversation.ConversationService/*
```

## 4. 错误码映射

| store 错误 | ConnectRPC code | 消息 |
| --- | --- | --- |
| `ErrClientIDConflict` | `AlreadyExists` | `topic client id already exists for user` |
| `ErrTopicIDConflict` | `AlreadyExists` | `topic id already exists` |
| `ErrConflict` | `AlreadyExists` | `topic already exists` |
| `ErrReferenceViolation` | `NotFound` | `referenced record not found` |
| `ErrInvalidInput` | `InvalidArgument` | `invalid topic input` |
| `context.Canceled` / `context.DeadlineExceeded` | `Canceled` / `DeadlineExceeded` | 固定文案 |
| `ErrNilDB`、`ErrDatabase`、未知/non-store 错误 | `Internal` | 固定 `"internal error"` |

handler 自身校验错误（缺 id/input/title/metadata/agent_id、负分页、pageSize>100、未知
枚举、非法时间戳）使用安全固定文案 `InvalidArgument`；`connect.NewError` 只包装
`errors.New(message)`，不附加 store `Error.Cause()` 或 metadata details，不泄露 SQL/
绑定值/驱动消息。单资源 RPC（`GetTopicDetail`/`UpdateTopic`/`UpdateTopicMetadata`/
`MarkTopicRead`/`DeleteTopic`）不可见或不存在统一 `NotFound`；批量/清理 RPC 保持 store
幂等计数/空结果语义（`GetTopicsByIds` 省略不可见 id，`SoftDeleteTopics`/`RestoreTopics`/
`PurgeTopics` 返回实际影响行）。

## 5. 真实 PG 测试与门禁

真实 PG17 临时库 harness 在 `TestMain` 创建 `lobe_native_conversation_api_<pid>_<token>_main`，
执行 Goose 全量迁移，测试后 `DROP DATABASE ... WITH (FORCE)` 并检查同 prefix 无残留，不触碰
`lobechat_test_hl`；遇到 `SQLSTATE 53200` 用 `-p 1` 串行复跑。

覆盖矩阵：

| 测试 | 覆盖 |
| --- | --- |
| `TestTopicHandlerUnauthenticatedAndAnonymous`、`TestTopicHandlerNilDBReturnsGenericInternal`、`TestTopicHandlerInvalidArguments` | 全部 21 RPC 的缺失 actor/anonymous、nil DB → 固定 Internal、参数/枚举/时间戳/分页 → InvalidArgument 且消息不泄露 SQL |
| `TestTopicHandlerCRUDRoundTrip` | 全字段创建（含 project/uuid、JSONB、时间戳）、默认值、GetTopicDetail、GetTopicsByIds 顺序去重、全字段更新与显式清 NULL、UpdateTopicMetadata 合并且不推进 updated_at、BatchCreateTopics、MarkRead unread→active/重复 no-op、硬删、client_id/id 冲突 AlreadyExists、缺失 session/agent/group 引用 NotFound、跨用户 Update/Metadata/MarkRead/Delete/Get NotFound |
| `TestTopicHandlerGetTopicsFiltersSortPagination` | containerless/session/group/agent/inbox+legacy 分支、openedByTopicId（含 detached 排除）、openedByAgentIds 缺失/空/列表三态、trigger/status/excludeStatuses/favorite 过滤、updatedAt/status 排序、分页/越界/pageSize=0 默认、total |
| `TestTopicHandlerSoftDeleteRestorePurge` | 软删两列同步、列表/读取/更新隐藏、重复软删不重 stamp、ListTrashedTopics 顺序去重、Restore 清 NULL、live 行 no-op、Purge 仅删 trashed、SoftDeleteAll + Restore |
| `TestTopicHandlerHardDeleteAndBatchDelete` | DeleteTopic、BatchDeleteTopics、DeleteAllTopics、空批输入 no-op |
| `TestTopicHandlerSweepsByParentAndScope` | 按 session/group/agent 的软删与硬删、`scope` 默认 OWN 与显式 WORKSPACE 差异、nil session 分支、workspace 下 SoftDeleteAll/DeleteAll 仅本人 |
| `TestTopicHandlerScopeIsolationPersonalWorkspace` | personal/workspace 互不可见、private/public/null/legacy owner 可见性、跨用户/跨 workspace Update/Delete/MarkRead/SoftDelete/BatchDelete、share visitor 默认隐藏、伪造 header 无效 |

门禁命令（交付前全部通过；`SQLSTATE 53200` 时串行 `-p 1`）：

```bash
go test -p 1 -count=1 ./internal/domain/conversation/...
go vet ./internal/domain/conversation/...
golangci-lint run ./internal/domain/conversation/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

## 6. 差异与缺口（不在 L3-32 范围）

- **其它 conversation 资源**：Message（§7）、Thread 与 TopicShare（§8）、TopicComment 与 TopicDocument（§9）、TrashService（§10 与 §18）、Channel/ChannelOps/Meeting/Contact 系列（§11–§17）均已交付并挂载；`TopicGoal` 仍未实现，`TopicAnalysis` 已交付 store/app（无基线 ConnectRPC）。
- **基线 TopicService RPC（后续已交付）**：`BatchMoveTopics`、`CloneTopic`、`ForkTopic`、`BranchTopicAtMessage`、`CountTopics`、`HasTopicFiles`、`HasTopics`、`ImportTopic`、`GetMaxTaskDuration`、`SearchTopics`、`QueryTopics`、`RecentTopics`、`RankTopics`、`SettleRunningOperation`、`UpdateTopicModel`、`CancelRateLimitContinuation`、worktree 相关 RPC 与 `GetTopicContext`/`GetTopicTranscript` 已在 LOBE-798/813 交付（见 §15/§16）；仅 `ImportHeteroSessions` / `GetHeteroSessionImportStatus`（依赖 hetero session runtime）尚未实现。
- **回收站编排**：LOBE-764 引入 conversation `TrashService` 与 `trash_items` 注册/恢复/purge，LOBE-824 已补齐统一跨域 TrashService（agent/knowledge/document/file/knowledgeBase）与 workspace owner/admin RBAC、meta.private 快照（见 §18），LOBE-830 追加 channel/channelThread（见 §19）；仍缺后台定时过期清理 worker/时间预算、S3 文件清理。`SoftDeleteByAgentID` 的 inbox/legacy 分支与 `SoftDeleteByParents` 仍未实现。
- **权限层缺口**：ConversationService 多数 RPC 仍不校验 workspace 成员资格/RBAC/角色（LOBE-813 已为 `GetTopicContext` 增加 workspace 资源权限与 restricted KB 守卫）；`TopicBulkScope=WORKSPACE`
  依赖上层 owner-role guard（基线 `shouldRestrictBulkDeleteToCreator` /
  `assertWorkspaceRowManageable`），当前无该角色数据时显式传入即可扩大范围，默认 OWN 为安全保守值。workspace 行删除/更新对队友 public 行的 `ownership` 语义沿用 store/基线模型层，
  路由层角色限制未复制。share visitor 永远排除，无 `IncludeShareVisitor` opt-in。
- **写入差异**：`CreateTopic`/`UpdateTopic` 直接接受 store 支撑的字段，不执行基线
  `resolveContextWithAgentId` 的 agent/session 双向解析、`assertCanUseConversationTargets`/
  `assertCreatorMessageTargets`/`assertCreatorTopicTargets`、messages 重挂到 topic、
  `projectWorkingDirectoryId` 解析（只按 FK 存 uuid）、`projectId` 可见性检查、
  `joinTopicAgentsToProjects` 关联写入；session/agent/group 仅做 store 最小作用域存在校验
  （缺失/越域 → `NotFound`），`project_id`/`project_working_directory_id` 仅依赖 FK。
  `sender_id`、`user_id`、`workspace_id`、时间戳、软删列不可写。
- **元数据副作用缺口**：`UpdateTopic` 不复制基线 model/provider 变化清 `reasoningConfig`、
  `status='running'` 写 `runStartedAt`、保留 `ownedWorktrees`/`lastSettledOperationId`、
  丢弃 `conversationMode`；`UpdateTopicMetadata` 只做通用 key 合并 + `onboardingSession`
  浅合并，不支持 `onlyIf`/`status:'running'` 选项或 ownedWorktree claim 迁移。
- **列表差异**：排序/过滤沿用 `TopicStore.Query`：activity 用 `topics.updated_at`（不取
  最新 message.updated_at），无 `agent_operations` live marker rank 提升，无 `withDetails`
  （firstUserMessage/messageCount/description/cost/tokenUsage），无 keyword/BM25/rank/recent
  查询，`openedByTopicId` 不做父 topic 可读性/子 agent 可读性过滤（基线 router 的
  `assertCanViewTopicTargets`/`viewableAgentIds` 未复制）；返回整行而非 slim projection；
  `id ASC` tie-breaker 与 `Favorite`/`Statuses` 正向过滤为原生扩展；PageSize 上限 100
  仅在 API 层强制（store 允许更大）。
- **枚举严格映射**：读取到库中不在 `TopicStatus`/`TopicVisibility` 已知集合内的值时响应映射
  失败 → 通用 `Internal`；写入枚举由 handler 与 store 双重校验。
- **已挂载 edge**：本服务已由 `internal/edge/assembly/runtime.go` 挂载，API key scope、限流与 tracing 中间件由 `internal/edge/middleware` 与 assembly 统一执行。


## 7. Message ConnectRPC（L3 conversation Message 粗粒度）

### 7.1 文件与挂载

- `message_handler.go` + `message_*_handler.go`：`MessageHandler` 实现 58 个 Message unary RPC（原 19 + LOBE-823 新增 39），经 `app.MessageService`
  调用 per-request scoped `store.MessageStore`；`resolveActor` 只接受已验证
  `kernel.ActorContext`（缺失/匿名/非法 principal → Unauthenticated）。
- `message_mapping.go`：proto ↔ store 映射（Message 全列、MessageCreateInput、
  tri-state MessageUpdateValue、MessageCursor/Before、MessageTreeNode、SoftDeletedMessage、
  RestoreMessageEntry；timestamp 校验、JSONB Struct/Value 映射、pageSize clamp 1..1000）。
- `message_errors.go`：store 错误 → Connect 码，固定安全文案，不转发存储错误/原因。
- `conversation_handler.go`：`ConversationHandler` 组合 `TopicHandler` + `MessageHandler`
  满足生成的 `ConversationServiceHandler`；`NewConversationHandler(db)` 提供完整挂载。
  既有 `NewTopicHandler(db).Mount(mux)` 继续挂载完整服务（Topic RPC 行为不变，额外暴露
  Message RPC）；`NewMessageHandler(db)` 可单独构造 Message half。

RPC 与基线映射：

| RPC | 请求 → store | 说明 |
| --- | --- | --- |
| `GetMessageDetail` | `id` → `FindByID` | 不可见/不存在/已软删 → NotFound |
| `GetMessagesByIds` | `ids` → `FindByIDs` | 首见顺序去重，缺失/不可见省略 |
| `GetMessages` | filters/before/current/pageSize → `Query` | topic/session/group/agent/thread 分支、parent/role/messageGroup 过滤、分页与 total；pageSize 现出时 clamp 1..1000，current<0/非法游标 → InvalidArgument |
| `GetMessagesBySessionId` | `session_id` → `QueryBySessionID` | 仅按 session 匹配（`inbox`/空等同 NULL），oldest first |
| `GetMessageByClientId` | `client_id` → `FindByClientID` | 缺失/越权 → NotFound |
| `GetTopicMessageTree` | `topic_id` + `thread_id` → `QueryTopicMessageTree` | 轻量 id/parent/messageGroup 节点，含分组行 |
| `GetMessageChildren` | `parent_id` → `Children` | live 直接子消息，oldest first |
| `CheckMessageDescendant` | `topic_id/ancestor_id/descendant_id` → `IsDescendantOf` | 递归 CTE 判定 |
| `CreateMessage` | `MessageCreateInput` → `Create` | 服务端 id/ownership/timestamps；角色/引用/JSON 校验；冲突 AlreadyExists，缺失引用 NotFound |
| `BatchCreateMessages` | `inputs` → `BatchCreate` | 单事务，失败整体回滚 |
| `UpdateMessage` | `id` + tri-state value → `Update` | 不推进 updated_at；空 value 返回当前行；不可见 → NotFound |
| `UpdateMessageMetadata` | `id` + metadata → `UpdateMetadata` | 行锁合并 + usage 提升，不推进 updated_at |
| `DeleteMessage` | `id` → `Delete` | 含工具伴随与子消息重挂；affected 0 → NotFound |
| `DeleteMessages` | `ids` → `DeleteMany` | 可见 live 行重挂后删除，返回影响数 |
| `DeleteAllMessages` | — → `DeleteAll` | ownership 范围 live 行硬删 |
| `SoftDeleteMessages` | `ids` → `SoftDelete` | 返回 SoftDeletedMessage（含 companion/childIds/projectId） |
| `RestoreMessages` | entries(id,child_ids) → `Restore` | 清两列并重挂 child_ids 返回恢复行 |
| `ListTrashedMessages` | `ids` → `FindTrashedByIDs` | 输入顺序去重的 trashed 行 |
| `PurgeMessages` | `ids` → `Purge` | 仅删 trashed 行，返回 removed_ids |

### 7.2 错误码

沿用 Topic handler 约定：`ErrMessageClientIDConflict` → AlreadyExists
"message client id already exists for user"；`ErrMessageIDConflict` → AlreadyExists
"message id already exists"；`ErrConflict` → AlreadyExists "message already exists"；
`ErrReferenceViolation` → NotFound "referenced record not found"；`ErrMessageNotFound`/`ErrMessagePluginNotFound`/`ErrMessageGroupNotFound`/`ErrToolCallNotFound` → NotFound 固定文案；`ErrMessageGroupScope` → InvalidArgument "message group scope mismatch"；`ErrExternalServiceUnavailable` → Unimplemented "operation requires an external service and is deferred"；`ErrInvalidInput` →
InvalidArgument "invalid message input"；context canceled/deadline → Canceled/
DeadlineExceeded；`ErrNilDB`/`ErrDatabase`/未知 → Internal "internal error"。handler 参数
错误固定安全文案；不附加 store cause/SQL。

### 7.3 测试与缺口

原 19 RPC 测试保留。新增 `message_extra_auth_test.go`（新增 39 RPC 缺失 actor 全量
Unauthenticated；7 个外部依赖 RPC 认证后 fail-closed Unimplemented）与
`message_extra_handler_pg_test.go`（真实 PG + Connect：relations 装配、AddFiles 幂等与
越权、plugin/tool 更新、BatchMutate 混合成功/失败、群组元数据、压缩组生命周期、
cursor/analytics/search/payload/intervention/origin/remove query）。逐项映射与门禁见
`docs/development/native-layer3-conversation-message-ag-report.md`。

LOBE-823 新增 39 RPC：关系读取投影（plugin/files/message_group/translate/tts/rag_queries/
rag_chunks/task_detail）、AddFilesToMessage、BatchMutate、插件与 tool 消息更新、
UpdateMessageGroupMetadata、RemoveMessageQuery/RemoveMessagesByAssistant/RemoveMessagesByGroup、
压缩组 Create/Finalize/Cancel/GetCompressedGroupMembers、GetMessagesByCursor、ListAll、
Count/CountByTopic/CountWords/TopicStats/RankModels/GetHeatmaps/GetTokenHeatmaps、
GetReasonings/GetMessageOrigin/GetToolResultPayload(s)/GetInterventionSnapshot、
SearchInTopic/SearchMessages/SearchByKeyword。

明确 fail-closed（`ExternalMessagePort` 默认 `FailClosedExternalMessagePort` →
`ErrExternalServiceUnavailable` → Unimplemented，延后至 Layer 4/5）：UpdateMessageRAG、
UpdateTranslate、UpdateTTS、AssertToolDispatch、DiagnoseTopic、RepairTopic、GetTopicPreviews。

仍延后/未覆盖：外部模型/RAG/TTS 生成与写入、IM 渠道消息（Channel 独立 store/API）、
Work summaries/artifacts 投影、group node 虚拟合成（compressedGroup/compareGroup）、
workspace 成员/角色 RBAC 与 topic/agent target guard、topic usage 重算/TrashService 注册；
SearchMessages/SearchByKeyword 用可移植 ILIKE 而非 pg_search BM25；Count(approximate=true) 仍精确；
GetMessages 返回 Message 行 + relations 而非旧 UIChatMessage 形状。

## 8. Thread + TopicShare ConnectRPC（L3 conversation 域 B 粗粒度）

### 8.1 文件与挂载

- `thread_handler.go`：`ThreadHandler` 实现 6 个 Thread RPC，`resolveActor` 从
  `kernel.ActorContext` 取已验证 actor，每请求构造 `ThreadStore`（只看 actor 的
  UserID/WorkspaceID，`IncludeShareVisitor` 固定 false）。
- `thread_mapping.go` / `thread_errors.go`：Thread proto ↔ store 映射（全列、
  `ThreadCreateInput`、tri-state `ThreadUpdateValue`、NullableThreadType/Status、
  `google.protobuf.Value`/`Struct`/`Timestamp`）；错误映射固定安全文案。
- `topic_share_handler.go`：`TopicShareHandler` 实现 6 个 TopicShare RPC，每请求构造
  scoped `TopicShareStore`；`topic_share_mapping.go` / `topic_share_errors.go`：proto ↔
  store 映射与 Connect 错误码翻译。
- `conversation_handler.go`：`ConversationHandler` 由 Topic + Message + Thread +
  TopicShare 四个 handler 组合，`NewConversationHandler(db)`/`Mount` 暴露全部 52 个 RPC；
  `NewTopicHandler(db)` 仍挂载完整 `ConversationService`，Topic/Message 已有 RPC 行为不变。

| RPC | 请求 → store | 基线 / 行为 |
| --- | --- | --- |
| `GetThread` | `id` → `FindByID` | `ThreadModel.findById`；缺失/软删/不可见 → NotFound |
| `ListThreads` | filters/pagination → `Query` | `ThreadModel.query` 扩展；topic/parent/agent/group 三态（present 空串匹配 NULL）、types/statuses、`updated_at DESC, id ASC`、default 100、present >100 或负值/未知枚举 → InvalidArgument |
| `CreateThread` | `ThreadCreateInput` → `Create` | `ThreadModel.create`；`thd_<16>` 或显式 id、默认 status active、引用同作用域校验；冲突 AlreadyExists、缺失引用 NotFound |
| `UpdateThread` | `id` + value → `Update` | `ThreadModel.update`；tri-state 清 NULL（type 不可清）、空 value 推进 updated_at；不可见 → NotFound |
| `DeleteThread` | `id` → `Delete` | `ThreadModel.delete`；硬删，affected 0 → NotFound |
| `DeleteAllThreads` | — → `DeleteAll` | `ThreadModel.deleteAll`/`mine`；仅删调用者创建的 live 线程 |
| `EnableTopicShare` | `topic_id` + optional visibility → `Enable` | `TopicShareModel.create`；默认 private，owner 保持 topic 创建者，幂等返回已有 share，缺失/不可见 topic → NotFound |
| `DisableTopicShare` | `topic_id` → `DeleteByTopicID` | `TopicShareModel.deleteByTopicId`；先校验 topic 可见性，缺失/不可见 → NotFound，可见无 share → deleted=0 |
| `GetTopicShare` | `topic_id` → `GetByTopicID` | `TopicShareModel.getByTopicId`；无 share/不可见 → NotFound |
| `UpdateTopicShareVisibility` | `topic_id` + visibility → `UpdateVisibility` | `TopicShareModel.updateVisibility`；显式 private/link，缺失/不可见 → NotFound |
| `GetTopicShareAccess` | `share_id` → `FindByShareID` + `ResolveAccess` | `TopicShareModel.findByShareIdWithAccessCheck`；join live non-trashed topic；private 非 owner → PermissionDenied，missing/trashed → NotFound |
| `RecordTopicShareView` | `share_id` → `ResolveAccess` + `IncrementPageView` | `TopicShareModel.incrementPageViewCount`；先访问校验再 +1，返回更新后 share |

### 8.2 Produced proto 与错误码

`proto/lobehub/v1/conversation/conversation.proto` 追加 `Thread`/`ThreadCreateInput`/
`ThreadUpdateValue`/`ListThreadsRequest/Response`、`TopicShare`/
`TopicShareAccessMetadata` 等消息与 `ThreadType`/`ThreadStatus`/`TopicShareVisibility`
枚举（含 `NullableThreadType`/`NullableThreadStatus` 三态包装）；Go/Rust/TS 生成物随提交
并纳入 `make gen-check`。

错误映射沿用 handler 安全文案约定：

- `ErrThreadIDConflict` → AlreadyExists `"thread id already exists"`；
  `ErrThreadClientIDConflict` → AlreadyExists
  `"thread client id already exists for user"`；`ErrConflict` → AlreadyExists。
- `ErrTopicShareIDConflict`/`ErrTopicShareTopicConflict` → AlreadyExists；`ErrTopicNotFound`
  → NotFound `"topic not found"`。
- `ErrReferenceViolation` → NotFound `"referenced record not found"`；`ErrInvalidInput` →
  InvalidArgument（Thread `"invalid thread input"`，TopicShare `"invalid topic share input"`）。
- `app.ErrTopicShareForbidden` → PermissionDenied `"topic share is private"`。
- `context.Canceled`/`DeadlineExceeded` → Canceled/DeadlineExceeded；`ErrNilDB`/`ErrDatabase`/
  未知 → Internal `"internal error"`。不附加 store cause/SQL/绑定值。

### 8.3 Actor、作用域与测试

- 所有 12 个 RPC 缺失 actor、anonymous 或非法 principal → Unauthenticated
  `"authentication required"`；请求体无 user/workspace 字段，作用域只来自 actor；
  `X-User-Id`/`X-Workspace-Id` 伪造头无效；nil DB → 通用 Internal。
- 参数校验在 handler：空 id/topicId/shareId、unknown/unspecified 枚举、负 current、
  负 pageSize、pageSize>100、`NullableThreadType` present without value、`NullableThreadStatus`
  present without value 清 NULL 等 → InvalidArgument 固定安全文案。
- 真实 PG 测试（`lobe_native_conversation_api_*` 临时库，结束 DROP 并查残留）：
  `thread_topic_share_handler_auth_test.go`（全部 12 RPC 的 auth/anonymous/nil DB/非法参数）、
  `thread_handler_pg_test.go`（CRUD 全字段/默认/清 NULL/空 patch、自引用/clear type 校验、
  引用缺失或跨 scope、id/clientId 冲突、删除/DeleteAll、列表过滤/排序/分页/total、
  personal/workspace/private topic/visitor/trashed/软删线程隔离、队友 public 更新、
  伪造头无效）、`topic_share_handler_pg_test.go`（默认 private/link、幂等 enable、owner
  保持 topic 创建者、workspace/private/visitor/trashed 隔离、get/update/disable、公开
  link/private 访问元数据与 PermissionDenied、record view 计数、伪造头无效）。
- 缺口（不在本轮范围）：TopicShare 公开访问 HTTP 路由/中间件与未认证匿名访问端点
  （当前 RPC 需已验证 actor；app 层 `CanAccessTopicShare` 支持空 caller）、
  `findByShareId` 的 agent/group 头像名称与成员装配、审计日志、agent publish 限制、
  workspace 成员/角色 RBAC、Thread `queryByTopicId` subagent metrics / onboarding /
  `agent_operations` 过滤、CAS 运行状态方法、实时编辑锁；trash/worktree 已由 LOBE-798/824 补齐，edge 装配已由 `internal/edge/assembly/runtime.go` 完成。


## 9. TopicComment + TopicDocument ConnectRPC（L3 conversation 域 D 粗粒度）

### 9.1 文件与挂载

- `topic_comment_handler.go`：`TopicCommentHandler` 实现 9 个 TopicComment unary RPC
  （LOBE-829 新增 `ModerateRemoveTopicComment`），经 `app.TopicCommentService` 调用
  per-request `store.TopicCommentStore`（actor 的 UserID + WorkspaceID）与
  `conversation/wiring.TopicCommentPermissionGuard`（`topic_comment:delete:all` /
  `topic_comment:restore:all`）；`resolveActor` 复用已验证 `kernel.ActorContext`。
- `topic_comment_mapping.go` / `topic_comment_errors.go`：`TopicComment` 全列（除
  audit-only `moderated_by_user_id`，proto 不暴露）映射、`google.protobuf.Value/Struct/
  Timestamp`、删除模式枚举；错误固定安全文案。审核行的 content/editorData 在响应中统一
  抹空。
- `topic_document_handler.go`：`TopicDocumentHandler` 实现 6 个 TopicDocument RPC
  （LOBE-829 新增 `CreateTopicDocument`），经 `app.TopicDocumentService` 调用
  `store.TopicDocumentStore`；`topic_document_mapping.go` / `topic_document_errors.go`
  映射关联行与文档列表投影、错误码。Agent Share 文档作用域从服务端注入的
  `ActorContext.SpendOrigin().AgentShare`（shareId/visitorUserId）加请求 topicId 派生，
  请求体不能伪造 provenance。
- `conversation_handler.go`：`ConversationHandler` 现组合 Topic + Message + Thread +
  TopicShare + TopicComment + TopicDocument 六个 handler；`NewConversationHandler(db)` /
  `ConversationHandler.Mount` 暴露 `ConversationService` 全部 RPC（当前 131 个；其中
  TopicComment 9、TopicDocument 6），既有 RPC 保持向后兼容。

| RPC | 请求 → store | 基线 / 行为 |
| --- | --- | --- |
| `GetTopicComment` | `id` → `FindByID` | 缺失/不可见/审核隐藏 → NotFound；审核行内容抹空 |
| `ListTopicCommentThreads` | `topic_id` + optional `message_id/cursor/limit` → `ListThreads` | 最新优先根线程 + live reply_count；limit 默认 20、present 须 1..50；消息过滤 present 非空；cursor 为不透明 keyset；缺失/不可见 topic → NotFound |
| `ListTopicCommentReplies` | `root_comment_id` + optional `cursor/limit` → `ListReplies` | 最旧优先回复；limit 默认 50、present 须 1..50；首页给 total；根评论缺失/隐藏 → NotFound |
| `CreateTopicComment` | `topic_id/client_id/content/editor_data/message_id/parent_comment_id` → `Create` | trim/长度/128KiB 校验；幂等返回 `is_duplicate=true`；回复锚点/第二层回复 → InvalidArgument；topic/message/parent 缺失或跨 scope → NotFound；mention 从 editorData 提取并校验 active member |
| `UpdateTopicComment` | `id` + optional `content/editor_data` → `Update` | 至少一个更新字段；author-only 活跃未审核行；空字段/非法内容 → InvalidArgument；不可见/非作者/墓碑/审核 → NotFound；清 editorData 时同步清 mentions |
| `DeleteTopicComment` | `id` → `DeleteWithPermissions` | 作者混合删除：`HARD` 硬删/`SOFT` 墓碑（有回复）；持有 `topic_comment:delete:all` 时删除他人 active 评论转为审核删除（`MODERATED` + comment）；普通成员删他人/缺失/已删 → NotFound |
| `ModerateRemoveTopicComment` | `id` → `ModerateRemove` | 仅 `topic_comment:delete:all`；对他人 active 评论写 30 天可恢复审核窗口并返回 comment + `moderation_expires_at`；无权限 → PermissionDenied；本人/缺失/已审核 → NotFound |
| `RestoreTopicComment` | `id` → `RestoreModeratedWithOverride` | 记录 moderator 或 `topic_comment:restore:all` 在 30 天窗口内恢复；过期 → InvalidArgument 固定文案；无权限/未审核 → NotFound |
| `GetTopicCommentSummary` | `topic_id` → `Summary` | 返回 live total + `count_by_message`（含被 live 回复保活的锚定墓碑）；不可见 topic → NotFound |
| `AssociateTopicDocument` | `topic_id/document_id` → `Associate` | 幂等返回 association（workspace_id 为 nil 或调用者 ws）；topic 缺失/不可见 → NotFound `"topic not found"`；文档缺失/隐藏/trashed/普通作用域下 agentShare → NotFound `"document not found"`；Agent Share scope 仅匹配同 share/visitor/topic 文档 |
| `CreateTopicDocument` | `topic_id/title/content/description/type/metadata/source/source_type` → `Create` | `findVerbatimTwin` 去重（同 topic/标题/正文/等价 kind；plain 文档种类互通、note/report/agent/plan 严格区分）；默认 type=`markdown`、source=`notebook`、source_type=`api`；返回 document + association + `is_duplicate`；普通作用域剥离伪造 `metadata.agentShare`，Agent Share scope 写入服务端 provenance |
| `DisassociateTopicDocument` | `topic_id/document_id` → `Disassociate` | 返回实际删除关联数（缺失/隐藏/跨 scope 幂等返回 0） |
| `GetTopicDocument` | `topic_id/document_id` → `GetAssociation` | 可见关联返回 association；缺失/隐藏 → NotFound |
| `ListTopicDocuments` | `topic_id` + optional `type/cursor/limit` → `ListByTopic` | 按 `(associated_at DESC, document_id ASC)` keyset 分页；limit 默认 50、present 须 1..200；返回 items、total（匹配总数）与 `next_cursor`；type 采用基线文件类型等价集；不可见 topic → NotFound；空 type/非法 cursor → InvalidArgument |
| `ListDocumentTopics` | `document_id` + optional `topic_id` → `FindTopicIDsByDocumentID` | 返回可见文档关联的 topic_id 升序列表；缺失/隐藏 → 空列表；Agent Share actor 必须携带 topicId 以绑定作用域（否则 InvalidArgument），普通调用者忽略该字段 |

### 9.2 错误码与 scope

- `ErrTopicNotFound` → NotFound `"topic not found"`；`ErrDocumentNotFound` → NotFound
  `"document not found"`；`ErrReferenceViolation` → NotFound
  `"referenced record not found"`；`ErrModerationExpired` → InvalidArgument
  `"topic comment moderation window has expired"`；`ErrConflict` → AlreadyExists（固定
  文案）；`ErrInvalidInput` → InvalidArgument（`"invalid topic comment input"` /
  `"invalid topic document input"`）；`ErrNilDB`/`ErrDatabase`/未知 → Internal
  `"internal error"`；context canceled/deadline → Canceled/DeadlineExceeded。不附加 store
  cause/SQL/绑定值。
- 请求体无 user/workspace 字段；scope 仅由 actor 决定，`X-User-Id`/`X-Workspace-Id`
  伪造头无效。TopicComment 强制 workspace 模式（personal actor 返回 InvalidArgument）；
  TopicDocument 支持 personal/workspace 两种作用域并严格按文档可见性过滤；携带
  `SpendOrigin.AgentShare` 时按 `metadata.agentShare` 的 shareId/visitorUserId/topicId
  精确隔离，普通作用域排除所有 agentShare 文档。
- handler 参数校验：空 id/topic/doc/root、空 cursor、空 messageId/type、limit present
  不在 1..50（评论）/1..200（文档）、create/update 缺失字段、超长 content/editorData、
  Agent Share 缺少 topicId 等 → InvalidArgument 固定安全文案。

### 9.3 真实 PG 测试与缺口

- `topic_comment_handler_auth_test.go`：两套 15 RPC（含 `ModerateRemoveTopicComment`/
  `CreateTopicDocument`）的缺失 actor/anonymous Unauthenticated、
  非法参数矩阵（含个人 actor 调 workspace-only 评论 API）。
- `topic_comment_handler_pg_test.go`：创建/幂等/mention 行/锚定 preview/回复校验、
  跨主题与隐藏消息 NotFound、private/visitor/personal/cross-workspace/forged header
  隔离、Get/Update（含清 editorData 与 mention diff）/非法更新、Delete HARD/SOFT/GC/
  非作者、列表游标与 message 过滤、回复列表 total、Summary 计数、store 审核后 API
  抹空/仅 moderator Restore/过期 InvalidArgument、删除 message 保留 anchor_preview、
  删除 topic 级联。
- `topic_document_handler_pg_test.go`：personal 往返与字段投影、workspace 幂等关联、
  缺失/隐藏/trashed/agentShare/跨 workspace/private/visitor 过滤、文档翻 private 从
  队友列表消失、类型等价过滤（markdown/note/report/plan）、反向 topic 列表、解挂幂等
  与隐藏文档返回 0、topic/document 删除级联、伪造头无效。
- `topic_comment_moderation_pg_test.go`（LOBE-829）：`ModerateRemoveTopicComment` 无权限
  PermissionDenied、全局 RBAC `topic_comment:delete:all` 成功、自审/重复/缺失 NotFound、
  trash 注册与 `updated_at` 不变、`DeleteTopicComment` owner 审核分支（`MODERATED`）、
  普通成员删除他人 NotFound、作者 `HARD` 删除、owner `restore:all` 恢复他人审核、
  记录 moderator 恢复与过期窗口拒绝。
- `topic_document_create_scope_pg_test.go`（LOBE-829）：`CreateTopicDocument` 等价 kind
  去重、note/plan 区分、UTF-16 统计与 metadata 清洗、`ListTopicDocuments` cursor/limit/
  total/filter、非法 cursor 拒绝、Agent Share actor 精确作用域隔离、共享作用域创建
  provenance、`ListDocumentTopics` 绑定 topicId。
- `topic_model_legacy_pg_test.go`（LOBE-829）：`UpdateTopicModel` per-model legacy
  reasoning key 迁移、幂等、冲突丢弃与 generic 保留、未传 reasoningConfig 丢弃旧 pin。
- 缺口：`internal/edge/assembly/runtime.go` 已挂载 `ConversationService`；现有
  `GetTopicComment` 仍不对 `restore:all` 暴露他人 moderated 行（保留既有 moderator/作者
  可见行为）；未实现 `WatchEvents` 流式事件、mention 通知投递、文档更新/删除本体（由
  knowledge/Notebook 服务承担）。RBAC 审核、`findVerbatimTwin` 去重创建、agentShare
  作用域与文档列表分页已由 LOBE-829 补齐。

## 10. TrashService ConnectRPC（L3 conversation 域 E）

### 10.1 文件与挂载

- `proto/lobehub/v1/conversation/conversation.proto` 新增独立 `service TrashService`
  （6 个 RPC）及 `TrashItem`/`TrashCursor`/`TrashResource`/`TrashResourceType` 等消息枚举；
  `gen/go`（pb+grpc+connect）、`gen/rust`（prost+tonic）、`gen/ts`（pb+connect）生成物随
  提交，`make gen-check` 零差异。既有 `ConversationService` 65 个 RPC 行为不变。
- `trash_handler.go`：`TrashHandler` 实现 `TrashServiceHandler`，`NewTrashHandler(db)`、
  `Handler`、`Mount`（挂载 `/lobehub.v1.conversation.TrashService/*`）；每请求从
  `kernel.ActorContext` 构造 `store.TrashStore` 并经 `app.TrashService` 调用。
- `trash_mapping.go` / `trash_errors.go`：`TrashItem` 全列映射（`meta` → `Struct`、
  时间戳、resource type 枚举双向、cursor 类型化 `(deleted_at,id)`）；错误固定安全文案。

| RPC | 请求 → service/store | 行为 |
| --- | --- | --- |
| `ListTrashItems` | optional `resource_types`/`before`/`limit` → `List` | 仅 caller 可管理的 roots，`(deleted_at DESC,id DESC)` keyset 分页；limit 缺省 20、present 须 0..200；返回 `items/next_cursor/total` |
| `CountTrashByType` | optional `resource_types` → `CountByType` | 按规范资源类型字面量（`topic`/`message`/`thread`/`topicComment`/`topicDocument`）聚合 roots，返回 `counts` 与 `total` |
| `RestoreTrashItems` | `ids` → `Restore` | 原子批量恢复（去重保序，1..200）；越域/缺失 → NotFound；父资源仍在 bin → FailedPrecondition `"parent resource is in the recycle bin"` 并整批回滚；评论窗口过期 → FailedPrecondition |
| `PurgeTrashItems` | `ids` → `Purge` | 原子批量彻底删除 roots 及级联（1..200）；越域/缺失 → NotFound 回滚；返回 `removed_item_ids`/`removed_resource_ids` |
| `EmptyTrash` | optional `resource_types`/`expired_only`/`limit` → `Empty` | 原子清空至多 `limit`（缺省 200、0..1000）个匹配 roots，按最旧优先；`expired_only` 仅 `expires_at <= now`；返回 `removed_item_ids`/`purged_count`/`has_more` |
| `TrashResources` | `resources[{resource_type,resource_id}]` → `TrashResources` | 原子批量软删并登记（去重保序，1..200）；支持 5 类资源；已由 caller 入 bin 幂等返回原 root；缺失/不可见/他人已删 → NotFound 整批回滚 |

`topicDocument` 的 `resource_id` 约定为 `<topic_id>:<document_id>`；`TrashItem.meta` 暴露
底层去规范化元数据（message `role/messageTree/parentTitle/ownerId`、thread
`topicId/type/parentThreadId`、comment `topicId/parentCommentId/messageId`、
topicDocument `topicId/documentId/userId/workspaceId/createdAt`）。

### 10.2 Actor、作用域与错误

- 6 个 RPC 均先 `resolveActor`：缺失 actor、anonymous、无 UserID 或非法 principal →
  Unauthenticated `"authentication required"`；nil DB → Internal `"internal error"`。
  请求体无 user/workspace 字段，`X-User-Id`/`X-Workspace-Id` 伪造头无效。
- personal scope 仅本人 personal roots；workspace scope 仅该 workspace 内由 caller
  按下删除的 roots（`deleted_by_user_id` 匹配 caller）；队友/其它 workspace/personal
  访问一律 NotFound 或空结果，不泄露存在性。本交付当时无 workspace owner/admin 跨成员管理；LOBE-824 已为统一 TrashService 补齐 owner/admin public root 管理与 `meta.private` 快照。
- 错误映射：`ErrTrashItemNotFound` → NotFound `"trash item not found"`；
  `ErrTrashParentTrashed` → FailedPrecondition `"parent resource is in the recycle bin"`；
  `ErrTrashPurgeBlocked` → FailedPrecondition `"trash item cannot be purged yet"`；
  `ErrModerationExpired` → FailedPrecondition；`ErrReferenceViolation` → NotFound
  `"referenced record not found"`；`ErrTopicNotFound`/`ErrDocumentNotFound` → NotFound；
  `ErrConflict` → AlreadyExists；`ErrInvalidInput` → InvalidArgument
  `"invalid trash input"`；`ErrNilDB`/`ErrDatabase`/未知 → Internal `"internal error"`；
  context canceled/deadline → Canceled/DeadlineExceeded。不附加 store cause/SQL/绑定值。
- handler 校验：nil request、未知/UNSPECIFIED 枚举、limit 越界、cursor 缺 timestamp/id、
  空 ids/resources、>200 批量、非法 UUID/topicDocument 复合键 → InvalidArgument。

### 10.3 真实 PG 测试与缺口

- `trash_handler_auth_test.go`：6 RPC 缺失 actor/anonymous → Unauthenticated；nil DB →
  通用 Internal；19 项非法参数矩阵（limit/cursor/enum/ids/uuid/复合键）→ InvalidArgument
  且不泄露 SQL；缺失 UUID → NotFound。
- `trash_handler_pg_test.go`：Topic/Message 软删经既有 ConversationService 触发后
  TrashService 列表/计数/分页/跨用户隔离/恢复/幂等 TrashResources/purge/Empty 批量；
  Thread/TopicComment/TopicDocument 批量入 bin、ConversationService 读取隐藏、逆序恢复、
  关联重建、同批 children+topic 的 FailedPrecondition 回滚与多轮依赖恢复、topic purge
  级联。
- 缺口：服务已由 `internal/edge/assembly/runtime.go` 挂载；统一跨域 TrashService 与 workspace owner/admin RBAC、`meta.private` 快照已由 LOBE-824 补齐（见 §18）；仍无后台定时过期清理 worker/S3 清理；TopicComment 仅 moderation 路径可恢复；TopicDocument 采用暂存行实现（非基线 junction 行为）。

## 11. ChannelService ConnectRPC（L3 conversation 域 F，LOBE-776）

### 11.1 文件与挂载

- `proto/lobehub/v1/conversation/channel.proto` 定义独立 `ChannelService`（31 个 unary
  RPC）与 Channel 域消息/枚举；`gen/go`（pb+grpc+connect）、`gen/rust`（prost+tonic）、
  `gen/ts`（pb+connect）生成物随提交，`make gen-check` 零差异。既有
  `ConversationService` 65 RPC 与 `TrashService` 6 RPC 行为不变。
- `channel_handler.go`：`ChannelHandler` 实现生成的 `ChannelServiceHandler`，
  `NewChannelHandler(db)`、`Handler`/`Mount` 挂载
  `/lobehub.v1.conversation.ChannelService/*`；每请求从 `kernel.ActorContext` 构造
  scoped `store.ChannelStore` 并经 `app.ChannelService` 调用。
- `channel_mapping.go`：proto ↔ store 映射（Channel/Member/Message/Thread/Reaction/
  Pin/Favorite 全列、创建输入、tri-state patch、query 参数、JSONB Struct/JSON array、
  timestamp 校验、分页/limit 限额与枚举双向转换）。
- `channel_errors.go`：store sentinel → Connect 码（固定安全文案，不转发 SQL/绑定值/
  cause）。

| RPC 组 | RPC | 行为 / 说明 |
| --- | --- | --- |
| channel | `CreateChannel`/`GetChannel`/`ListChannels`/`UpdateChannel`/`DeleteChannel`/`RestoreChannel`/`PurgeChannel` | 创建自动写 caller owner 成员；列表支持 visibility/status/project/agent/memberRole 过滤与 current/pageSize（max 100）；更新/软删/恢复/purge 需 owner/admin 或 owner；direct 频道强制 private；缺失引用 NotFound，唯一冲突 AlreadyExists，非成员/跨域 NotFound，角色不足 PermissionDenied |
| member | `AddChannelMember`/`GetChannelMember`/`ListChannelMembers`/`UpdateChannelMember`/`RemoveChannelMember` | 增/改/删需 owner/admin（仅 owner 可授 owner）；个人字段可自助；成员过滤 actorType/role/status + 分页；移除/重激活保留成员行；last active owner 守卫 |
| message | `CreateChannelMessage`/`GetChannelMessage`/`ListChannelMessages`/`UpdateChannelMessage`/`DeleteChannelMessage` | 发送方固定为 actor（user）；sequence 在 channel 行锁下递增；requestKey 冲突 AlreadyExists；列表支持 thread 三态/kind/userId/agentId/routingStatus/beforeSequence/limit（1..200）；编辑/删除需作者或 owner/admin；archived 频道发送 FailedPrecondition；删除根消息级联 thread/thread 消息/reaction/pin 且 favorite SET NULL |
| thread | `CreateChannelThread`/`GetChannelThread`/`ListChannelThreads`/`UpdateChannelThread`/`DeleteChannelThread` | root 必须属于同频道消息且 live thread 每 root 唯一；归档 thread 拒绝回复 FailedPrecondition；更新/软删需创建者或 owner/admin |
| reaction | `AddChannelMessageReaction`/`RemoveChannelMessageReaction`/`ListChannelMessageReactions` | 以 caller 活跃成员身份写入/删除 emoji；重复 reaction AlreadyExists；移除不存在/越域 NotFound |
| pin | `PinChannelMessage`/`UnpinChannelMessage`/`ListChannelMessagePins` | 仅主时间线消息可 pin；每频道上限 5（FailedPrecondition），重复 pin AlreadyExists；列表按 pinned_at 升序 |
| favorite | `FavoriteChannelMessage`/`DeleteChannelMessageFavorite`/`ListChannelMessageFavorites` | 服务端生成消息快照（channelTitle/content/kind/sequence/metadata 等）；按 user_id 隔离；重复 favorite AlreadyExists；删除/列表仅本人可见；频道 purge 后仍可读快照 |

### 11.2 Actor、作用域与错误码

- 31 个 RPC 先 `resolveActor`：缺失 actor、anonymous、无 UserID 或非法 principal →
  Unauthenticated `"authentication required"`；nil DB → Internal `"internal error"`。
  请求体不包含 caller user/workspace；`X-User-Id`/`X-Workspace-Id` 伪造头无效。
- personal actor 仅访问 `workspace_id IS NULL` 的频道，workspace actor 仅访问同
  workspace 频道；每个频道操作还要求 active user 成员。非成员/跨域/隐藏统一 NotFound；
  成员存在但角色不足 PermissionDenied；archived channel/thread、pin 超限
  FailedPrecondition；唯一冲突 AlreadyExists；缺失引用/成员/thread/reply NotFound；
  参数/枚举/分页/limit/清空 NOT NULL 字段等 InvalidArgument。
- 映射：Channel 全列；ChannelMember 全列（含 config/metadata/pinned/hidden/section/
  lastReadSequence/version/remark/nickname）；ChannelMessage 全列（mentions/
  recipientMemberIds/requestKey/routing*/metadata/version）；ChannelThread 全列
  （followerMemberIds/metadata/isDeleted/status/version/createdByUserId）；Reaction/Pin/
  Favorite 全列（favorite snapshot → Struct）。未知存储枚举/非法 timestamp 映射失败返回
  通用 Internal。
- Handler 参数校验：nil request/input/value、空 id/channelId/memberId/messageId/
  threadId、空 title/content/emoji、未知/UNSPECIFIED 枚举、current<0、pageSize 不在
  1..100、limit 不在 1..200、Nullable 清空 NOT NULL 字段（status/visibility/kind/
  description/pinned/hidden）等 → InvalidArgument 固定安全文案，不泄露 SQL/store cause。

### 11.3 真实 PG 测试与缺口

- `channel_handler_auth_test.go`：31 RPC 缺失 actor/匿名 → Unauthenticated；nil DB →
  通用 Internal；48 项非法参数矩阵 → InvalidArgument 且不泄露内部细节。
- `channel_handler_pg_test.go`：真实 PG 全流程（频道 CRUD/过滤/分页/归档/软删/恢复/
  purge、owner/admin/member 权限、成员加入/提升/退出/再激活/过滤、伪造头无效、
  personal/workspace 隔离、direct 约束与缺失引用、消息 sequence/requestKey 冲突/编辑
  归属/删除、thread 创建/归档拦截/软删、reaction、pin 上限 5、favorite 快照/用户隔离、
  删除 root 级联与 purge 后 favorite 保留）。
- 缺口（不在本轮范围）：`ChannelService` 已由 `internal/edge/assembly/runtime.go` 挂载；
  无实时 WebSocket/SSE 推送、gateway 连接、`channel_jobs` 路由执行、消息附件/mentions
  通知、AgentRuntime、Agent 身份发消息/回复；workspace 成员/RBAC 校验与统一跨域
  TrashService 的 channel/channelThread 注册已由 LOBE-830 补齐（见 §19）。

## 12. ChannelOpsService ConnectRPC（L3 conversation 域 G，LOBE-783）

### 12.1 文件与挂载

- `proto/lobehub/v1/conversation/channel_ops.proto` 定义独立 `ChannelOpsService` 31 个
  unary RPC 及 Section/MessageFile/MemberGrant/AgentGrant/CredentialGrant/Job/Audit 消息与
  枚举；Go/Rust/TS 生成物随提交，`make gen-check` 零差异。既有 `ConversationService`、
  `TrashService` 与 `ChannelService` 契约与行为不变。
- `channel_ops_handler.go`：`ChannelOpsHandler` 实现生成的 `ChannelOpsServiceHandler`，
  `NewChannelOpsHandler(db)`、`Handler`/`Mount` 挂载
  `/lobehub.v1.conversation.ChannelOpsService/*`；每请求从 `kernel.ActorContext` 构造
  scoped `store.ChannelStore` 并经 `app.ChannelOpsService` 调用。
- `channel_ops_mapping.go`：proto ↔ store 全字段映射（7 张表所有列、Struct/metadata、
  可选 timestamp、枚举双向转换、expiry 计算、分页/limit 校验）。
- `channel_ops_errors.go`：store sentinel 与错误分类 → 固定安全 Connect 码（NotFound /
  AlreadyExists / PermissionDenied / FailedPrecondition / InvalidArgument / Canceled /
  DeadlineExceeded / Internal），不转发 SQL/cause/绑定值。

| RPC 组 | RPC | 行为 / 说明 |
| --- | --- | --- |
| section | `CreateChannelSection`/`GetChannelSection`/`ListChannelSections`/`UpdateChannelSection`/`DeleteChannelSection`/`ReorderChannelSections` | 仅本人 personal/workspace 边界；名称 scope 内唯一（AlreadyExists）；重排需完整唯一 id 集合并按 index 写 sort；缺失/越界 NotFound；删除清 member.section_id |
| file | `AttachChannelMessageFile`/`DetachChannelMessageFile`/`ListChannelMessageFiles` | 消息作者或 owner/admin 才可挂/解（否则 PermissionDenied）；files 需 caller scope 未软删（否则 NotFound）；重复挂载 AlreadyExists；列表返回 files 名称/类型/大小/URL/metadata |
| member grant | `CreateChannelMemberGrant`/`GetChannelMemberGrant`/`ListChannelMemberGrants`/`DecideChannelMemberGrant`/`RevokeChannelMemberGrant` | 活跃成员可发起；device owner（同频道活跃 user）决定/撤销；member 唯一冲突 AlreadyExists；非 pending 决定/不可撤销 FailedPrecondition；已撤销撤销幂等；列表状态过滤+分页(1..100) |
| agent grant | `CreateChannelAgentGrant`/`GetChannelAgentGrant`/`ListChannelAgentGrants`/`DecideChannelAgentGrant`/`RevokeChannelAgentGrant` | 目标必须 agent 成员，owner 从 agent 派生；仅 owner 决定/撤销；live scope 冲突 AlreadyExists；revoked 释放 scope；grantee/thread 越域 NotFound |
| credential grant | `CreateChannelCredentialGrant`/`GetChannelCredentialGrant`/`ListChannelCredentialGrants`/`RevokeChannelCredentialGrant`/`ResolveChannelCredentialGrant` | grantor=caller；scope 约束与未来 expiresAt 校验；live scope 冲突 AlreadyExists；grantor 专属读写撤销，resolve 允许 grantor 或绑定频道活跃成员；revoked/expired FailedPrecondition；使用计数/最后使用元数据；列表 key/agent/scope/channel/includeRevoked/includeExpired 过滤分页 |
| job | `CreateChannelJob`/`GetChannelJob`/`ListChannelJobs`/`UpdateChannelJobStatus`/`CancelChannelJob` | 仅持久化 queued 不执行；目标 agent 成员与 message/thread/requester 同频道；delivery 冲突 AlreadyExists；状态机不足 InvalidArgument、终态 FailedPrecondition；取消设置 publicationRevoked；requester 或 owner/admin 可管理；列表状态/member/requester 过滤分页 |
| audit | `AppendChannelAudit`/`ListChannelAudit` | 仅 owner/admin 追加（否则 PermissionDenied），空 event/targetId InvalidArgument；活跃成员按 event/targetId 过滤分页查询；无更新/删除 RPC |

### 12.2 Actor、作用域与错误码

- 31 个 RPC 先 `resolveActor`：缺失 actor、anonymous、无 UserID 或非法 principal →
  Unauthenticated `"authentication required"`；nil DB → 通用 Internal `"internal error"`，
  请求体无 caller user/workspace 字段，伪造头无效。
- personal/workspace 边界与频道成员守卫同 ChannelService：非成员/跨域 NotFound；
  角色或所有权不足 PermissionDenied；唯一约束 AlreadyExists；终态/不可决定/撤销或过期
  resolve/归档 FailedPrecondition；参数/枚举/分页越界/空必填 InvalidArgument。
- 分页 `current>=0`、`page_size` 显式时 1..100（缺省 50）；sections/files 列表按基数
  全量返回；jobs/audit/grants 列表均支持分页与对应过滤。

### 12.3 真实 PG 测试与缺口

- `channel_ops_handler_auth_test.go`：31 RPC 缺失 actor/匿名 → Unauthenticated；nil DB →
  通用 Internal；非法参数矩阵（空名称/id、负分页、0/101 pageSize、无效枚举/理由、非法
  timestamp、空必填）→ InvalidArgument 且不泄露 SQL/store cause。
- `channel_ops_sections_files_grants_pg_test.go`：真实 PG 驱动 sections CRUD/重排/唯一/
  workspace 隔离；message files 挂载/元数据/权限/重复/软删引用/解除/级联；member grant
  创建/冲突/decide/revoke/权限/过滤；agent grant 创建/冲突/owner 守卫/revoke 后重建；
  credential grant scope 约束、resolve 计数、频道成员 resolve、撤销后拒绝与重建、
  过期 Get/Resolve/列表过滤、workspace 隔离。
- `channel_ops_jobs_audit_pg_test.go`：真实 PG 驱动 job 创建/引用校验/delivery 冲突/
  列表过滤分页/状态迁移与终态/权限/取消幂等；audit 追加权限/默认 details/过滤分页/
  非成员隔离。
- 缺口（不在本轮范围）：`ChannelOpsService` 已由 `internal/edge/assembly/runtime.go`
  挂载；无 job 真实执行/worker/claim 调度、实时推送、文件对象存储/解析、Webhook 回调、
  审计外部导出、AgentRuntime；sections/message files 分页与统一跨域 TrashService 的
  channel/channelThread 注册已由 LOBE-830 补齐（见 §19）；member/agent grant 冻结
  schema 无 expiry 列，仅 credential grant 按 schema `expires_at` 过期
  （`once` 禁止 expiry）。

## 13. MeetingService ConnectRPC（L3 conversation 域 H，LOBE-788）

### 13.1 文件与挂载

- `proto/lobehub/v1/conversation/meeting.proto` 定义独立 `MeetingService` 33 个 unary RPC 及
  Meeting/MeetingCreateInput/MeetingSpeaker/MeetingSegment/MeetingMinutes/MeetingDetail/
  MeetingError/MeetingMinutesPatch/MeetingSegmentDraft 消息与枚举；Go/Rust/TS 生成物随提交，
  `make gen-check` 零差异。既有 ConversationService/TrashService/ChannelService/
  ChannelOpsService 契约不变。
- `meeting_handler.go`：`MeetingHandler` 实现生成的 `MeetingServiceHandler`，
  `NewMeetingHandler(db)`、`Handler`/`Mount` 挂载 `/lobehub.v1.conversation.MeetingService/*`；
  每请求从 `kernel.ActorContext` 构造 scoped `store.MeetingStore` 并经
  `app.MeetingService` 调用。
- `meeting_mapping.go`：全部枚举双向转换、proto↔store 全字段映射（nullable timestamp/
  string/Struct JSONB error）、minutes patch 三态（nullable 字段 + list wrapper 保留
  absent/present-empty 区别）、分页/limit 校验与 timestamp 校验。
- `meeting_errors.go`：store sentinel 与错误分类 → 固定安全 Connect 码（NotFound /
  AlreadyExists / PermissionDenied / FailedPrecondition / Aborted / InvalidArgument /
  Canceled / DeadlineExceeded / Internal），不转发 SQL/cause/绑定值。

| RPC 组 | RPC | 行为 / 说明 |
| --- | --- | --- |
| meetings | `CreateMeeting`/`GetMeeting`/`GetMeetingDetail`/`ListMeetings`/`UpdateMeeting`/`DeleteMeeting` | CRUD + detail（speakers/segments/minutes/source 默认 refine 或 realtime）+ 最新优先分页过滤（status/platform/visibility，limit 1..100 offset>=0）；creator-only 更新/删除；跨域 NotFound；非创建者 local_audio_path 脱敏；删除级联子表 |
| lifecycle | `PauseMeeting`/`ResumeMeeting`/`FinishMeeting`/`AttachMeetingAudio`/`CompleteMeetingRefinement`/`StartMeetingRefine`/`CompleteMeetingRefine`/`FailMeetingRefine`/`StartMeetingMinutes`/`CompleteMeetingMinutes`/`FailMeetingMinutes` | 状态机同 store；非法迁移 FailedPrecondition；attach 恰一位置且音频文件可见/类型校验；completeRefine 带 draft 列表与 next_status；completeMinutes 保存 minutes 并 ready |
| speakers | `CreateMeetingSpeaker`/`GetMeetingSpeaker`/`ListMeetingSpeakers`/`UpdateMeetingSpeaker`/`DeleteMeetingSpeaker` | creator-only 写；readable meeting 读；`(meeting,label)` 冲突 AlreadyExists；display_name 可 set/clear；删除 FK 置空 segment.speaker_id；分页 1..500 |
| segments | `CreateMeetingSegment`/`AppendMeetingSegments`/`GetMeetingSegment`/`ListMeetingSegments`/`UpdateMeetingSegment`/`DeleteMeetingSegment` | 时间轴/seq/text/source 校验；speaker_id 或 label 二选一且归属同 meeting；append 按 (source,seq) upsert、批内后写覆盖、返回输入顺序；列表 source/speaker 过滤分页 1..1000；更新可清 speaker；跨域 NotFound |
| minutes | `GetMeetingMinutes`/`ListMeetingMinutes`/`SaveMeetingMinutes`/`UpdateMeetingMinutes`/`DeleteMeetingMinutes` | Save upsert/局部 patch；Update 支持 expected_updated_at 版本 CAS，陈旧 Aborted；文档与 cited segment 越域 NotFound；列表 meeting/document 过滤分页 1..100；删除行保留 meeting |

### 13.2 Actor、作用域与错误码

- 33 个 RPC 先 `resolveActor`：缺失 actor、anonymous、无 UserID 或非法 principal →
  Unauthenticated `"authentication required"`；nil DB → 通用 Internal `"internal error"`；
  请求体无 caller user/workspace 字段，伪造 `X-User-Id`/`X-Workspace-Id` 头无效。
- personal/workspace 边界与 owner/role 守卫同 store：viewer/non-member 写
  PermissionDenied；非创建者写或跨域读 NotFound；唯一冲突 AlreadyExists；状态/非法迁移
  FailedPrecondition；minutes 版本陈旧 Aborted；参数/枚举/分页越界/空必填/时间轴
  InvalidArgument。
- 分页显式 limit 必须 1..上限（meetings 100、speakers 500、segments 1000、minutes 100），
  offset>=0；缺省分别 20/100/200/20。

### 13.3 真实 PG 测试与缺口

- `meeting_handler_auth_test.go`：33 RPC 缺失 actor/匿名 → Unauthenticated；nil DB →
  通用 Internal（全部 RPC 使用合法请求体到达 store）。
- `meeting_handler_pg_test.go`：真实 PG 驱动个人/workspace 创建/读取/列表过滤分页/更新/
  删除、scope 隔离与伪造头、viewer/non-member 权限、伪造跨用户更新/删除 NotFound、
  local_audio_path 脱敏、音频附件校验、完整生命周期（pause/resume/finish/attach/refine
  替换与失败重试/summarizing/minutes 完成/保存/版本更新/删除）、detail source 切换、
  minutes 与 meeting 删除级联。
- `meeting_entities_handler_pg_test.go`：speakers CRUD/冲突/清空/分页/权限；segments 创建
  校验/自动 speaker/append 幂等与批内覆盖/列表过滤分页/更新清 speaker/越域 speaker/删除
  speaker FK SET NULL/删除 segment；minutes 校验/文档与 cited segment 越域/Save 局部 patch/
  清空字段/Update CAS 与 Aborted/列表过滤分页/Delete 幂等。
- 缺口（不在本轮范围）：`MeetingService` 已由 `internal/edge/assembly/runtime.go` 挂载；无真实音视频采集/
  转写/AI 纪要生成、外部会议平台集成、实时推送、日历邀请、音频对象存储/URL 与文件清理、
  restricted knowledge base 守卫；minutes 引用 segment 归属与 document 可见性为原生加固；
  未接入统一跨域 TrashService。

## 14. Contact / ContactRequest / ContactTag / EmojiPack ConnectRPC（L3 conversation 域 I，LOBE-792）

### 14.1 文件与挂载

- `proto/lobehub/v1/conversation/contact.proto` 新增 4 个独立服务共 25 个 unary RPC：
  `ContactService`（5）、`ContactRequestService`（6）、`ContactTagService`（9）、
  `EmojiPackService`（5），以及 Contact/ContactRequest/ContactTag/ContactTagAssignment/
  EmojiPack/CustomEmoji/UserEmojiPack 消息与 ContactType/ContactRequestStatus/
  ContactRequestDirection/EmojiPackScope/EmojiPackKind/EmojiPackVisibility 枚举；
  Go/Rust/TS 生成物（`gen/go/lobehub/v1/conversation/contact*.go` + connect、
  `gen/ts/lobehub/v1/conversation/contact_*`、`gen/rust/.../lobehub.v1.conversation.*`）
  随提交，`make buf lint` 与 `make gen-check` 零差异。既有 `ConversationService`/
  `TrashService`/`ChannelService`/`ChannelOpsService` 契约与行为不变。
- `contact_handler.go`：`ContactHandler`（`ContactServiceHandler`）、
  `NewContactHandler(db)`、`Handler`/`Mount` 挂载 `/lobehub.v1.conversation.ContactService/*`；
  共享 `resolveContactActor` 与 `contactServiceFor`（actor→scoped `store.ContactStore`→
  `app.ContactService`）。
- `contact_request_handler.go`：`ContactRequestHandler` 挂载 `ContactRequestService`。
- `contact_tag_handler.go`：`ContactTagHandler` 挂载 `ContactTagService`。
- `emoji_pack_handler.go`：`EmojiPackHandler` 挂载 `EmojiPackService`（actor→
  `store.EmojiPackStore`→`app.EmojiPackService`）。
- `contact_mapping.go`：proto ↔ store 全字段映射（nullable tri-state 包装器、phones
  `ContactStringList`、metadata/source Struct、JSONB phones、枚举双向、timestamp、
  EmojiPack/CustomEmoji/UserEmojiPack、分页 1..100 校验）。
- `contact_errors.go`：store sentinel/分类 → Connect 码固定安全文案。

### 14.2 RPC 映射与错误语义

| 服务 | RPC | 行为 / 说明 |
| --- | --- | --- |
| ContactService | `CreateContact`/`GetContact`/`ListContacts`/`UpdateContact`/`DeleteContact` | caller 当前 scope 地址簿 CRUD；创建 user 联系人需存在且非自己、agent 联系人需 scope 可见 agent；`ListContacts` 支持 type/tagId/query/current/pageSize(1..100) 分页过滤；`UpdateContact` 支持 tri-state remark/description/phones/metadata（`ContactNullableString`/`ContactStringList`/`ContactNullableStruct`）；跨用户/跨 scope/不存在统一 NotFound；重复 user/agent 唯一冲突 AlreadyExists；删除影响 0 行→NotFound；tag assignments 级联 |
| ContactRequestService | `SendContactRequest`/`GetContactRequest`/`ListContactRequests`/`AcceptContactRequest`/`DeclineContactRequest`/`CancelContactRequest` | `SendContactRequest` 同 scope 发送：己方 pending 幂等返回，对方 pending 自动接受；已是联系人→AlreadyExists；message trim 上限 200；`Accept` 仅 addressee 且 pending，事务内写双向联系人；`Decline` 仅 addressee、`Cancel` 仅 requester；非 pending→FailedPrecondition；非当事人/跨 scope→NotFound；列表支持 direction/status/分页 |
| ContactTagService | `CreateContactTag`/`GetContactTag`/`ListContactTags`/`UpdateContactTag`/`DeleteContactTag`/`AssignContactTag`/`UnassignContactTag`/`ListContactTagsForContact`/`ListTagContacts` | tag 仅 caller 私有，名称 trim 非空上限 64 且 `(user, name)` 唯一→AlreadyExists；更新支持 nullable name/color/sortOrder；跨用户 tag→NotFound；分配需 tag 属 caller 且 contact 在 caller 当前 scope，重复→AlreadyExists，越权→NotFound；解除不存在 assignment 返回 deleted=0；按联系人/按标签查询双向 scope 过滤；删除 tag/contact 级联 |
| EmojiPackService | `ListEmojiPacks`/`GetEmojiPack`/`AddUserEmojiPack`/`UpdateUserEmojiPack`/`RemoveUserEmojiPack`（LOBE-830 扩展见 §19） | 仅管理 caller 的 `user_emoji_packs` picker 条目并读取 pack/emoji 元数据；pack 需 `removed_at IS NULL` 且为 caller 私有/当前 workspace/公共可见，跨 scope 私有 pack→NotFound；重复添加→AlreadyExists；列表支持 scope/kind/includeRemoved/分页，按 sort_order+created_at 排序；`GetEmojiPack` 返回 pack 元数据、live custom emoji 元数据（含 file_hash/keywords/bound_emojis/animated/width/height/sort_order，不返回文件字节）、`in_user_packs/sort_order`；更新/删除缺失 picker entry→NotFound |

错误码：`ErrContactNotFound`/`ErrContactRequestNotFound`/`ErrContactTagNotFound`/
`ErrEmojiPackNotFound`/`ErrEmojiPackEntryNotFound` → NotFound；`ErrContactAlreadyExists`/
`ErrContactUserConflict`/`ErrContactAgentConflict`/`ErrContactRequestPendingConflict`/
`ErrContactTagNameConflict`/`ErrContactTagAssignmentConflict`/`ErrEmojiPackConflict` →
AlreadyExists；`ErrContactRequestNotPending` → FailedPrecondition；`ErrInvalidInput`/
handler 校验（空必填、非法枚举、负 current、pageSize 0/101、空 nullable 必填）→
InvalidArgument；nil DB/未知错误 → 固定 Internal `"internal error"`；不转发 SQL/绑定值/cause。

### 14.3 真实 PG 测试与缺口

- `contact_api_test.go` 启动 h2c httptest 同时挂载 4 个服务，按真实 `kernel.ActorContext`
  注入并验证：
  - `TestContactAndRequestHandlersPGRoundTripScopeAndStateMachine`：ContactService CRUD/
    list 过滤/分页校验/agent 联系人/自增冲突/缺失引用；workspace 跨 scope 与跨用户隔离；
    ContactRequestService 发送/幂等/交叉接受并创建双向联系人/接受/拒绝/取消状态机/
    FailedPrecondition/AlreadyExists/列表 direction 过滤/workspace request 严格 scope。
  - `TestContactTagHandlersPGUniqueAssignmentAndCascade`：tag CRUD/唯一名称冲突/排序/更新
    nullable 字段/跨用户隔离；assignment 唯一/归属/跨 scope/跨用户校验；按联系人/按标签/
    QueryContacts tag 过滤/workspace 隔离；解除幂等；删除 tag/contact 后 assignment 级联。
  - `TestEmojiPackHandlersPGListMetadataAccessAndCascade`：List 初始空/排序/分页校验；
    Get 元数据与 custom emoji 字段/排除 removed/`in_user_packs/sort_order`；Add 公开可加、
    私有越权/removed/缺失 NotFound、重复 AlreadyExists；List scope 非法 InvalidArgument；
    Update/Remove picker 条目及跨用户 NotFound；workspace pack 跨 workspace 隔离列表与
    Get/Add；删除 pack 后 picker 条目级联。
  - `TestContactHandlersAuthInvalidAndNilDB`：4 个服务缺失 actor→Unauthenticated；
    nil DB→通用 Internal；空 id/非法枚举/空 name/非法 nullable 参数→InvalidArgument；
    伪造 `X-User-Id`/`X-Workspace-Id` 头无效。
- 真实 PG 临时库沿用 `lobe_native_conversation_api_*` harness，结束 DROP 并查残留，
  不触碰 `lobechat_test_hl`，`-p 1` 运行。
- 缺口（不在本轮范围）：conversation 域 9/9 服务已由
  `internal/edge/assembly/runtime.go` 挂载；无通知/推送/实时好友状态/外部 IM 同步、无
  `openContactConversation` 触发、无 workspace RBAC/external 角色聚合、无
  ContactUserProfile/ContactAgentProfile 扩展视图、无 agent share link 解析、无图片上传/
  对象存储/头像处理、`listPeople`/`search`/`relationTo`/card 分享 RPC；emoji pack/custom
  emoji CRUD、favorites 隐式 pack、`global_files` 元数据行、发现分享列表已由 LOBE-830
  补齐（见 §19）。

## 15. Topic 剩余 RPC 与 Operation Transcript 读取（LOBE-798）

### 15.1 文件

- `topic_extra_handler.go`：`CountTopics`/`HasTopics`/`HasTopicFiles`/
  `GetMaxTaskDuration`/`RankTopics`/`RecentTopics`/`SearchTopics`/
  `GetTopicTranscript`/`GetTopicContext`/`GetTopicTranscriptOperation`，通过
  `app.TopicReadService` + scoped `store.TopicStore`。
- `topic_derivation_handler.go`：`CloneTopic`/`ForkTopic`/`BranchTopicAtMessage`/
  `ImportTopic`/`UpdateTopicModel`/`BatchMoveTopics`/`CancelRateLimitContinuation`/
  `SettleRunningOperation`（scoped `TopicStore` 直连，与既有 Topic RPC 一致）。
- `topic_worktree_handler.go`：`IssueWorktreeReceipt`/`DiscardOwnedWorktree`/
  `KeepOwnedWorktree`/`ClaimLocalWorktreeCleanups`/`ReportOwnedWorktreeCleanup`/
  `RestoreOwnedWorktree`，通过 `app.TopicWorktreeService`。
- `topic_extra_mapping.go`：Rank/Recent/Transcript/OwnedWorktree/Receipt/Restore 映射；
  `topic_handler_auth_test.go` 的 `validTopicRPCCalls` 扩展 24 个新 RPC 的未认证/
  匿名/nil DB 矩阵（`GetTopicTranscriptOperation` 单独校验 token 合约）。

### 15.2 RPC、校验与错误语义

| RPC | 请求/行为 | 主要错误 |
| --- | --- | --- |
| `CountTopics` | 可选 `agent_id/container_id/start_date/end_date/range`；`range` 仅允许空或 2 项；返回 `count` | 非法 range/非法输入→InvalidArgument；nil DB/未知→Internal |
| `HasTopics` | 返回 `no_topics = count==0` 与 `count`（保留基线 `hasTopics` 语义） | 同上 |
| `HasTopicFiles` | `ids` 必填至少 1 项；返回 `has_files` | 空 ids→InvalidArgument |
| `GetMaxTaskDuration` | 返回一年内 caller scope 最长 completed operation 秒数 | 同上 |
| `RankTopics` | `limit` 省略=10，允许 1..50；返回 `TopicRankItem{id,title,agent_id,count}` | 越界→InvalidArgument |
| `RecentTopics` | `limit` 省略=12，允许 1..50；返回 agent/group 摘要与活动时间 | 越界→InvalidArgument；映射失败→Internal |
| `SearchTopics` | `keywords` + 可选 `agent_id/group_id/session_id/only_mine`；用 `ResolveConversationContext`；legacy session 同时搜索 agent scope 与 container scope 并按 id 去重（只补 `agent_id IS NULL` 行）；boolean-only 查询拒绝；pg_search 缺失时回退 pg_like | agent/session 缺失→NotFound；group/multi-agent session→InvalidArgument；空 sanitized→InvalidArgument |
| `GetTopicTranscript` | `topic_id` + 可选 `include_messages`(默认 true)/`limit`(默认 50，1..500)/`offset`(>=0)；返回 topic、items、total（无消息时 total 空） | 空 topicId/非法分页→InvalidArgument；不可见→NotFound |
| `GetTopicContext` | 返回 `{content, success}`；空 topicId 与不可见 topic 按基线返回内容字符串（非错误）；summary 优先，否则最近 30 条非空消息；workspace 资源权限（canViewTopic）与 restricted KB 守卫（LOBE-813） | 不可见→`Topic not found`（success=false）；受限 KB 内容→PermissionDenied |
| `GetTopicTranscriptOperation` | 需 `PrincipalInternal` + `HeteroOperationID` + `hetero:ingest`；operation 必须 running 且 user/workspace 匹配；仅操作所属会话或 user 主消息提及的 topic 可达 | 缺 actor/token→Unauthenticated；缺 capability/未达→PermissionDenied；op 缺失→NotFound；非 owner→PermissionDenied；inactive→FailedPrecondition |
| `CloneTopic`/`ForkTopic` | `id` + 可选 `new_title`；fork 需 `message_id` | topic/消息缺失/越权→NotFound；空 id/messageId→InvalidArgument |
| `BranchTopicAtMessage` | `topic_id/message_id/content` + 可选 `editor_data/title`；仅 user 边界 | 非 user/缺失→NotFound；空必填→InvalidArgument |
| `ImportTopic` | `agent_id/data/group_id?`；JSON 数组或 ExportedTopic；无有效非 system 消息拒绝 | agent/group 越权→NotFound；非法 JSON/无有效消息→InvalidArgument |
| `UpdateTopicModel` | `id/model/provider` + 可选 `metadata{heteroEffort,heteroSpeed,reasoningConfig}`；类型错误/缺字段→InvalidArgument | 不可见/缺失→NotFound |
| `BatchMoveTopics` | `target_agent_id/topic_ids`；目标 agent 必须在 caller scope；同事务执行 goal handoff 并返回 `moved_goal_ids`（LOBE-813） | 越权/缺失目标→NotFound；空 target/非法 goal→InvalidArgument；goal 行权限/owner 不可用→PermissionDenied |
| `CancelRateLimitContinuation` | `id`；cancelled 返回 metadata，unchanged 返回 `cancelled=false`，busy→FailedPrecondition | busy 文案与基线一致 |
| `SettleRunningOperation` | `id/operation_id/status?`；返回 `outcome`（missing/settled/corrected/conflict/in_flight/not_owner）与 assistant/thread/orchestration/hooks | 非法 status→InvalidArgument；缺字段→InvalidArgument |
| `IssueWorktreeReceipt` | 返回 HMAC receipt；无 `KEY_VAULTS_SECRET` 时 receipt 为空 | nil DB→Internal |
| `DiscardOwnedWorktree`/`KeepOwnedWorktree` | `topic_id/path`（discard 含 `local`）；返回 entry 或空 | 空必填→InvalidArgument；nil DB→Internal |
| `ClaimLocalWorktreeCleanups` | 可选 `device_id`；返回 `LocalWorktreeCleanup[]`（attested token） | nil DB/映射→Internal |
| `ReportOwnedWorktreeCleanup` | `topic_id/path/trigger/result`；trigger 限 archived/discarded/trashed，outcome 限 dirty/error/locked/refused/removed/unreachable | 非法枚举/缺 result→InvalidArgument |
| `RestoreOwnedWorktree` | `topic_id/path/local/result?`；result.outcome 限 branchMissing/error/refused/restored；返回完整 restore outcome（含 busy/needsLocal/unreachable） | 非法 result→InvalidArgument；未知 topic/path 返回 `refused` 响应 |

错误映射（`api/errors.go`）：`app.ErrTopicNotFound`/`store.ErrTopicNotFound` → NotFound；
`app.ErrOperationNotFound` → NotFound；`app.ErrOperationInactive` →
FailedPrecondition；`app.ErrOperationNotOwner`/`ErrOperationForbidden` →
PermissionDenied；`store.ErrConversationContextNotFound`/`ErrTopicMessageNotFound` →
NotFound；`ErrConversationContextInvalid`/`ErrImportNoValidMessages` → InvalidArgument；
既有 conflict/reference/invalid/nil DB 映射保持不变；所有消息不转发 SQL/绑定值/cause。

### 15.3 真实 PG 测试与缺口

- `topic_extra_handler_pg_test.go`（h2c httptest + 真实 PG，`lobe_native_conversation_api_*`）：
  - `TestTopicExtraHandlersQueryRoundTripAndScope`：Count/HasTopics/HasTopicFiles/
    GetMaxTaskDuration/Rank/Recent/Search/Transcript/Context 端到端；bob 跨用户隔离、
    非法 range/limit/keywords/裁切、NotFound/InvalidArgument 映射。
  - `TestTopicExtraHandlersCloneForkBranchImportAndMaintenance`：clone/fork/branch/import
    往返与缺失边界；UpdateTopicModel；BatchMoveTopics + 旧 `GetTopicDetail` 回归；
    CancelRateLimitContinuation cancelled/unchanged/FailedPrecondition；
    SettleRunningOperation not_owner/settled/missing。
  - `TestTopicExtraHandlersWorktreeAndOperationTranscript`：receipt（`t.Setenv` secret）/
    discard local attested/keep/claim/report/restore/unknown refused/跨用户无泄漏；
    operation token：own 与 named 成功、unnamed PermissionDenied、browser actor
    Unauthenticated、缺 operationId Unauthenticated、缺 capability PermissionDenied。
  - `TestTopicHandlerUnauthenticatedAndAnonymous` / `TestTopicHandlerNilDBReturnsGenericInternal`
    已覆盖新增 RPC（`IssueWorktreeReceipt` 在 nil DB 下保持通用 Internal；`GetTopicTranscriptOperation`
    单独在 operation 测试覆盖）。
- 缺口：服务已由 `internal/edge/assembly/runtime.go` 挂载；`GetTopicTranscriptOperation` 的 internal token
  认证链由 edge middleware 装配（当前 runtime.go 尚未接入 `HeteroOperationVerifier`）；workspace RBAC/agent 可见性与 restricted KB 守卫由 LOBE-813 为 `GetTopicContext` 补齐；
  worktree 设备 gateway 执行未接入（同 store §14.3）；`topic_analyses` 无 ConnectRPC。


## 16. Topic 收尾：QueryTopics、Context 权限守卫与 Goal Handoff（LOBE-813）

### 16.1 文件与 RPC

- `topic_extra_handler.go`：新增 `QueryTopics`（`store.QueryTopicFeed`），支持
  `page_size`（默认 200，上限 500）、`statuses`、`with_last_message`；返回
  `QueryTopicsItem{topic,last_assistant_message,parent_visibility,run_started_at}`。
  `SearchTopics` 增加 pg_search 不可用时的 `QueryByKeywordLike` 回退。
- `topic_extra_mapping.go`：`QueryTopicsItem` 映射（含 run_started_at 校验）。
- `topic_extra_handler.go` 的 `readService` 为 `GetTopicContext` 注入
  `conversation/wiring.TopicAccessGuard`：workspace topic 资源权限（identity
  PermissionEvaluator + 成员/RBAC/General Access/协作者授权）与 topic 引用
  document/file 的 restricted KB 守卫（复用 knowledge/wiring）。
- `topic_derivation_handler.go`：`BatchMoveTopics` 改用 `TopicStore.BatchMoveTopics`，
  返回真实 `moved_goal_ids`。
- `topic_handler_auth_test.go`：`validTopicRPCCalls` 增加 `QueryTopics` 的未认证/匿名/
  nil DB 矩阵。

### 16.2 语义与错误

- `QueryTopics`：按 `topics.updated_at DESC, topics.id ASC` 排序；排除 channel、
  share visitor、软删行与不可见父级（group/agent workspace 可见性）；`withLastMessage`
  取最近一条非空 assistant 消息（跳过 tool/空 content），`left(content, 2001)` 后按
  2000 字符截断并追加 `…`；`parentVisibility` 为 `COALESCE(chat_groups.visibility,
  agents.visibility)`；`runStartedAt` 对齐基线 running operation / metadata.runStartedAt /
  active live marker 规则；`bot` metadata 附加 `botCreator`。
- `GetTopicContext`：workspace topic 的 private 可见性仅创建者；public 可见性放行；
  未设置可见性时按 agent/agentGroup（及虚拟 agent 父组、legacy session→agent）执行
  `view` 权限判定；被拒绝与不存在同样返回 `{content:"Topic not found: <id>",
  success:false}`。topic 关联文档或消息附件落在 caller 的 restricted KB 时返回
  PermissionDenied（消息保留 knowledge 守卫的 caller-safe 文案）。personal topic 与
  personal scope 行为不变。
- `BatchMoveTopics`：事务内更新 topics/messages/threads/project_agents 后处理 goals：
  锁定 `subject_type='topic'` 且非终态 goals；workspace 中非 creator 需要 owner/admin；
  goal owner 必须能使用目标 agent；public goal 不能交给 private agent；更新
  `goals.agent_id`，删除失效 `model/provider`（无 dedicated `taskAgentId` 时同时删除
  `taskModel/taskProvider`），未完成 goal task 跟随并写入目标 agent model 快照，已消费
  `managerState` 在目标 agent 重建 `goal_supervision` 管理会话并记录旧 topic id；
  `moved_goal_ids` 只含实际随迁 goal。
- 错误映射：`store.ErrPermissionDenied` → PermissionDenied；
  `app.ErrTopicContentForbidden`（携带 knowledge 守卫文案）→ PermissionDenied。

### 16.3 真实 PG 测试

- `api/topic_closure_handler_pg_test.go`：
  `TestQueryTopicsFeedRPCWithRealPG`（默认分页/排序、parent visibility、withLastMessage
  取最后非空与截断、状态过滤、pageSize 0/越界/非法状态）；
  `TestGetTopicContextWorkspacePermissionGuardsWithRealPG`（私有 agent 隐藏、public
  topic 放行、public agent 成员可读、非成员拒绝）；
  `TestGetTopicContextRestrictedKnowledgeBaseGuardWithRealPG`（restricted document 与
  file 引用均 PermissionDenied，creator 可读）；
  `TestBatchMoveTopicsGoalHandoffRPCWithRealPG`（moved_goal_ids 与 goal agent 更新）。
- store 测试见 `store/README.md` §15.4。
- 缺口：服务已由 `internal/edge/assembly/runtime.go` 挂载；统一权限中间件仅在 edge scope/限流层，业务 RPC 细粒度权限仍待补齐；`GetTopicTranscript`
  仍保持既有 scoped-store 行为（本轮只对 `GetTopicContext` 增加守卫）；FTS 外部仓储回退仍延后。


## 17. Contacts 关系聚合与 workspace external ConnectRPC（LOBE-818）

### 17.1 文件与 RPC

- `contact_handler.go` 新增 `ContactService` 10 个 RPC 实现：
  `GetContactScopeRole`、`ListAddressBook`、`SearchContacts`、`GetContactRelation`、
  `ListPeople`、`GetContactProfile`、`ResolveAgentShare`、`ListExternalWorkspaces`、
  `OpenToExternal`、`RemoveExternal`；`CreateContact` 透传 `agent_share`。
- `contact_mapping.go` 新增 profile/workspace/AddressBookItem/ContactSearchResult/枚举映射，
  并在 `Contact` 映射中附带 `user_profile`/`agent_profile`/`agent_available`/
  `external_opened_to_me`；`contact_errors.go` 将 `ErrContactForbidden`/`ErrPermissionDenied`
  映射 PermissionDenied，`ErrContactUserNotFound`/`ErrContactShareNotFound` 映射 NotFound，
  `ErrContactMemberConflict` 映射 AlreadyExists（`already a member of this workspace`）。
- `app/contact_ports.go`、`app/contact_service.go` 扩展端口/服务转发；store 新文件
  `contact_relationship_store.go` 提供聚合与角色逻辑。

### 17.2 行为与错误语义

| RPC | 行为 | 主要错误 |
| --- | --- | --- |
| `GetContactScopeRole` | 返回 personal/member/external 与原始 workspace member role | 非成员且非 external→PermissionDenied；nil DB→Internal |
| `ListAddressBook` | 成员看外部联系人聚合 + workspace 共享 Agent；external 只看已配对成员；personal 看本人条目 | 同 scope role；映射错误→Internal |
| `SearchContacts` | 精确匹配 `@username` 与 link share（id/slug/`/a/<slug>` URL）；external 返回空 | 空/超长 query→InvalidArgument；scope 非法→PermissionDenied |
| `GetContactRelation` | self/member/contact/request_sent/request_received/none | 空 user_id→InvalidArgument；scope 非法→PermissionDenied |
| `ListPeople` | 成员：其他活跃成员 + 已打开 external；external：已配对活跃成员；query 过滤与 limit 1..100/has_more | 越界 limit→InvalidArgument |
| `GetContactProfile` | 用户 profile + relation + 本人 link shares | 空 user_id→InvalidArgument；缺失用户→NotFound |
| `ResolveAgentShare` | 解析 link share 并返回 profile/relation | 空/超长→InvalidArgument；缺失/非 link→NotFound |
| `ListExternalWorkspaces` | 不依赖当前 scope 列出 caller 作为 external 的 workspace | 仅认证校验；nil DB→Internal |
| `OpenToExternal` | member 及以上双向打开自己给 external；幂等 | 非 member/权限不足→PermissionDenied；目标非 external/self→NotFound |
| `RemoveExternal` | admin/owner 删除全部配对并取消 pending workspace 邀请 | 非 manager→PermissionDenied；目标非 external→NotFound |
| `CreateContact` | user 双向写入（调用方 notes + 反向默认）；agent 支持 `agent_share` link 解析；workspace 成员目标拒绝 | 重复→AlreadyExists；成员目标→AlreadyExists；share 缺失→NotFound；自己 Agent/非法输入→InvalidArgument |
| `DeleteContact` | user 删除 scope 内双向行；agent 删除 scope 共享行；重复删除已删除 id 幂等返回 deleted=0 | 存在但跨用户/跨 scope→NotFound |

`Contact`/`ListContacts`/`GetContact` 额外返回 profile 聚合字段；既有 RPC 字段与语义保持
向后兼容。workspace 邀请由 addressee 从个人空间 `GetContactRequest`/
`ListContactRequests`/`AcceptContactRequest`/`DeclineContactRequest` 回答，接受后联系人
写入请求所属 workspace；requester 仍可从任意 scope 按 id 取消。API 仅从已验证
`kernel.ActorContext` 取 actor/workspace，不读取请求体或伪造头。

### 17.3 真实 PG 测试与缺口

- `contact_relationship_api_test.go`：`TestContactRelationshipHandlersPGRolesProfilesSearchAndExternal`
  覆盖新增 10 个 RPC 与 `CreateContact`/`DeleteContact`/请求/联系人聚合端到端、双向写入与
  删除、workspace 邀请从个人空间接受、external 隔离、Agent share 解析、错误码与
  Unauthenticated/Internal 路径；`contact_api_test.go` 既有测试适配 workspace 成员与
  双向语义后回归通过。
- 缺口（不在本轮范围）：服务已由 `internal/edge/assembly/runtime.go` 挂载；未实现通知/推送/
  实时好友状态/外部 IM 同步/`openContactConversation`/contact card 与 Channel card 校验、
  联系人 workspace RBAC 新体系、图片上传/对象存储、统一跨域 TrashService 对联系人/emoji
  类型的支持；emoji pack/custom emoji CRUD 已由 LOBE-830 补齐（见 §19）。

## 18. 统一跨域 TrashService ConnectRPC（LOBE-824）

### 18.1 Proto 与 Handler 扩展（向后兼容）

- `conversation.proto` 的既有 `TrashService` 6 个 RPC 与字段号不变；`TrashResourceType`
  追加 `AGENT`/`DOCUMENT`/`FILE`/`KNOWLEDGE_BASE`；新增 `TrashVisibility`
  (`PUBLIC`/`PRIVATE`) 与 `TrashFailure{item_id,code,message}`。
- 向后兼容新增字段：`ListTrashItemsRequest.visibility = 4`、
  `CountTrashByTypeRequest.visibility = 2`、`EmptyTrashRequest.visibility = 4`、
  `RestoreTrashItemsResponse.failures = 2`、`PurgeTrashItemsResponse.failures = 3`、
  `EmptyTrashResponse.failures = 4`、`TrashResourcesResponse.failures = 2`。
  `make gen` 已重新生成 Go/Rust/TS，`make gen-check` 零差异。
- `NewTrashHandler(db, WithTrashPortFactory(...))`：无 factory 时保持 conversation 5 类
  legacy 行为；`edge/assembly/runtime.go` 注入 agent 与 knowledge（含可选 S3 object
  storage）factory。资源/列表/计数/空批校验基于实际注入的端口集合；新增 visiblity 映射、
  `TrashFailure` 映射与 `PermissionDenied` 错误映射。`Handler.SweepWorker(opts...)`
  暴露可调用 `Tick` 的 sweep worker（不注册 River/cron）。

### 18.2 语义

- 列表/计数：personal 仅本人 personal roots；workspace 无 visibility 仅本人删除；
  `public` 列所有 public-side roots（任意成员）；`private` 仅本人 private-side roots。
- 恢复/purge：本人删除 roots 可操作；workspace owner/admin 可操作他人 public roots；
  private roots 仅删除者本人可操作；非 manager 操作他人 public root → PermissionDenied；
  越域/缺失 → NotFound。跨域批量处理按 root 独立，`failures` 明确返回
  `notFound`/`permissionDenied`/`parentTrashed`/`blocked`/`invalidInput`/`internal`；
  单 id 且全失败时映射为对应 ConnectRPC 错误码，部分成功时返回成功项 + failures。
- 注册：conversation 与 knowledge 各域在自身事务内 stamp + 登记 `trash_items`；agent
  复用 `AgentStore.TrashAgents`；重复 `TrashResources` 幂等返回原 root。knowledge
  `document` 支持文件夹子树登记（根 + child registry）、`file` 支持 `trash_items` 根、
  `knowledgeBase` 支持 independent root。
- purge 清理复用各域能力：conversation 复用既有 topic/message/thread/comment/
  topicDocument 事务级联与 registry prune；agent 复用 `PurgeAgents` 并在同事务清理
  其 topics 下的 thread/topicComment/topicDocument registry 行与 phone-like 关联；
  knowledge 复用 `DocumentStore.PurgeSubtree`、`FileWriteStore.HardDeleteFiles`、
  `KnowledgeBaseStore.Purge`（chunks/mirror documents/async tasks/global_files/对象）
  并清理对应 registry rows。

### 18.3 真实 PG 测试与缺口

- `api/unified_trash_pg_test.go`：跨三域注册/幂等/列表/计数/顺序恢复/purge 对象与子表
  清理；workspace private 快照与 public/private/own 侧、owner/admin/member/out-of-workspace/
  非成员 RBAC；部分失败（object 删除失败回滚并重试、未知 id + 有效 root 部分恢复）；
  document 文件夹子树与 anchored file 清理；sweep tick 分批/时间预算/孤儿 prune；
  agent purge 清理其 topics 下独立入 bin 的 thread/comment/topicDocument registry。
- `app/trash_unified_test.go`：无 port legacy 路径、SupportedTypes 过滤、跨域依赖重试、
  permission/parent/blocked failures、TrashResources 分流、Empty 与 sweep 排序/limit/
  budget/prune 错误。
- 缺口/延后：未支持 `task`/`widget`/`dashboard` 等 roots；`channel`/`channelThread`
  已由 LOBE-830 通过独立 `TrashDomainPort` 接入（见 §19）；不接 River/cron 周期调度、
  真实对象存储/前端、不改变既有 knowledge DeleteDocument/DeleteFile/
  DeleteKnowledgeBase RPC 的 live-only/硬删语义。

## 19. EmojiPack CRUD、Channel RBAC+Trash 与 ChannelOps 分页（LOBE-830）

### 19.1 Proto 与生成物

- `contact.proto` 的 `EmojiPackService` 向后兼容扩展 12 个 unary RPC（总 17）：新增
  `CreateEmojiPack`/`RenameEmojiPack`/`DeleteEmojiPack`/`UpdateEmojiPackVisibility`/
  `ListAccessibleEmojiPacks`/`CreateCustomEmoji`/`CreateCustomEmojiBatch`/
  `UpdateCustomEmoji`/`DeleteCustomEmoji`/`SaveCustomEmoji`/`ListFavoriteEmojis`/
  `ResolveCustomEmojis`；`CustomEmoji` 追加 `url`/`file_type` 字段（标签 16/17），
  `GetEmojiPackRequest` 追加可选 `current`/`page_size`，新增 `EmojiStringList`、
  `EmojiPackCollection`、批量结果消息。
- `channel_ops.proto`：`ListChannelSectionsRequest` 追加 `current`/`page_size`；
  `ListChannelMessageFilesRequest` 追加 `current`/`page_size`，响应追加 `total`。
- `conversation.proto`：`TrashResourceType` 追加 `CHANNEL=10`、`CHANNEL_THREAD=11`。
- `make gen` 重新生成 Go/Rust/TS；既有 RPC/字段号不变。

### 19.2 EmojiPack RPC 映射

| RPC | store / app / 行为 | 错误语义 |
| --- | --- | --- |
| `CreateEmojiPack`/`RenameEmojiPack`/`UpdateEmojiPackVisibility` | `store/emoji_pack_crud_store.go`：caller user-owned `kind=pack`，id `epk_<12>`；title trim 1..64；rename/visibility 仅 live 且可写 pack | 空/超长/非法 visibility→InvalidArgument；缺失/非本人→NotFound |
| `DeleteEmojiPack` | `removed_at` 软删；favorites pack 受保护；重复删除返回 deleted=0 | favorites→FailedPrecondition；缺失→NotFound |
| `ListAccessibleEmojiPacks` | 可访问 live pack（own/current workspace/public）+ live emoji 元数据（含 url/file_type）、`owned`/`in_user_packs`/`sort_order`；filter scope/kind/visibility/query/ownedOnly/inUserPacksOnly + current/pageSize(1..100) | 非法枚举/分页→InvalidArgument |
| `GetEmojiPack` | 兼容全量列表；可选 current/pageSize 分页并返回真实 `total_emojis`；emoji 元数据 LEFT JOIN `global_files` 返回 url/file_type | 非法分页→InvalidArgument；不可见→NotFound |
| `CreateCustomEmoji`/`CreateCustomEmojiBatch` | 目标 pack 缺省为 caller 隐式 favorites（自动创建）；`file_id` 解析 caller scope live `files` 行并写入缺失 `global_files` 元数据行，或显式 hash/type/size/url 创建元数据行；name 缺省由文件名派生；同一 caller 相同 `file_hash` 去重返回 `created=false`；批量 1..120 按项返回 `created/emoji/error_code/error_message`，单项失败不影响其他项 | 缺失 files/不可见→NotFound；pack 不可写→NotFound；重名→AlreadyExists；空白/非法短码/缺 hash/坏参数→InvalidArgument |
| `UpdateCustomEmoji`/`DeleteCustomEmoji` | 仅可写 pack 内 emoji；更新 name/keywords/bound_emojis（`EmojiStringList` 支持清空）/sort_order；删除为 `removed_at` 软删且幂等；更新/删除 removed emoji 语义见测试 | 缺失/越权→NotFound；重名→AlreadyExists；非法 name/list→InvalidArgument |
| `SaveCustomEmoji`/`ListFavoriteEmojis`/`ResolveCustomEmojis` | Save 复制可访问 live emoji 到 favorites 并按 file_hash 去重；ListFavorite 自动确保隐式 favorites pack；Resolve 按输入顺序返回可访问 emoji（忽略 pack/emoji 的 `removed_at`，保留历史 token 渲染），未知 id 忽略 | 空 id/非法→InvalidArgument；不可访问→NotFound/忽略 |

`global_files` 仅写元数据行（hash_id/file_type/size/url/metadata/creator），不做图片
处理、缩略图或对象存储上传；`files` 行本身仍由上传/测试夹具写入。

### 19.3 Channel RBAC、Trash 与 ChannelOps 分页

- **workspace 围栏**：`ChannelStore` workspace 模式所有查询/加载叠加 active
  `workspace_members`（`deleted_at IS NULL`）EXISTS；写操作（channel/member/message/
  thread/reaction/pin/favorite/section/file/grant/job/audit/trash）要求 workspace 角色
  `member|admin|owner`，`viewer` 与缺失成员返回 `ErrChannelForbidden`/对应 NotFound
  隐藏语义；sections 与 `credential_grants` 的 scope SQL 同样叠加围栏；
  `AddChannelMember` 目标 user 必须为 active workspace 成员（否则 NotFound）。
- **Trash**：`SoftDelete` 事务内 stamp channel + live threads，写 `trash_items` channel
  root（title/status/avatar/project 元数据 + `meta.private` 快照）与 channelThread
  children；`SoftDeleteThread` 写 channelThread root；`Restore` 清 stamp、恢复 registry
  children 并删 registry；`Purge` 清理 channel/thread registry；新增
  `TrashChannel`/`TrashChannelThread`/`RestoreChannelFromTrash`/
  `PurgeChannelFromTrash`/`RestoreChannelThreadFromTrash`/`PurgeChannelThreadFromTrash`
  端口原语（creator 或 owner/admin；parent channel 在回收站时恢复 thread 返回
  `parentTrashed`）。`internal/domain/conversation/wiring/channel_trash_port.go`
  实现 `TrashDomainPort`，runtime 注入 `NewChannelTrashPortFactory`；`trash_items` 列表/
  计数/恢复/purge/空批/私有侧/orphan prune 覆盖 `channel` 与 `channelThread`。
- **分页**：`ListChannelSections` / `ListChannelMessageFiles` 默认 50，显式
  current>=0、pageSize 1..100，响应带 `total`；空/越界返回 InvalidArgument；store
  对应 `QuerySectionsPage` / `QueryMessageFilesPage`。
- **Grant expiry（冻结 schema）**：`channel_credential_grants.expires_at` 继续按
  schema 校验（未来时间、once 禁止 expiry、resolve 拒绝过期、列表默认过滤过期并支持
  includeExpired/Get 计算 expired）；`channel_member_grants` / `channel_agent_grants`
  冻结 schema 无 expiry 列，不新增迁移/伪列。

### 19.4 真实 PG 测试

- `store/emoji_pack_crud_store_test.go`：pack CRUD/重命名/可见性/软删、favorites 自动
  创建与保护、`global_files` 元数据写入、files 派生/缺 hash/越权、hash 去重、名称冲突、
  批量/显式元数据、emoji 更新/清空列表/软删/幂等、Save 去重、Resolve 顺序与 removed
  token、`GetEmojiPackPage` 分页、可访问 pack 过滤/分页/跨用户隔离。
- `store/channel_rbac_trash_store_test.go`：workspace 非成员/ viewer / member 读写矩阵、
  AddChannelMember workspace 成员校验、软删成员立即失效；channel/thread trash 注册 root/
  child、幂等重试、混合 workspace 私有快照、Restore/Purge registry 清理、standalone
  thread 恢复/彻底删除、parentTrashed、owner/creator 权限。
- `api/emoji_pack_crud_api_test.go`：ConnectRPC CRUD/批量结果/分页校验/错误码/发现过滤/
  favorites 保护/历史 token resolve/未认证与 nil DB。
- `api/channel_rbac_pagination_api_test.go`：Channel 与 ChannelOps workspace RBAC、
  ChannelOps sections/files 分页与参数校验、credential grant workspace 围栏。
- `api/unified_trash_channel_pg_test.go`：ChannelService 软删自动登记、TrashService
  channel/channelThread 注册-幂等-列表-恢复-彻底删除、非 owner 权限拒绝、workspace
  public/private 侧与 owner/member 恢复/purge 权限、重复 purge NotFound。
