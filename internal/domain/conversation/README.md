# conversation — conversation 限界上下文

当前交付：L3-32 `ConversationService` Topic ConnectRPC API（粗粒度）、L3 conversation
Message（`MessageStore` + `MessageService` + ConnectRPC API，粗粒度）、L3 conversation
域 B Thread + TopicShare、L3 conversation 域 D TopicComment + TopicDocument，以及
L3 conversation 域 E `TrashService` 回收站注册/恢复/彻底删除编排（`TrashStore` +
`TrashService` + 独立 `TrashService` ConnectRPC API，粗粒度）。
本轮基于主线 `321af90f25b`（已含前序 Topic/Message/Thread/TopicShare 与多域集成）。
详细 API/RPC 映射、错误码、测试矩阵与缺口见 [`api/README.md`](./api/README.md)；store 的
schema/基线 file:line、作用域/错误语义、测试矩阵与缺口见
[`store/README.md`](./store/README.md)。

## 当前结构

- `core/`：无 I/O 纯规则（`TopicStatus` / `TopicVisibility` 校验、`TopicQuerySortBy`
  归一化、`MergeTopicMetadata`；Message 角色校验、`SanitizeNullBytes`、
  `PrepareCreateMessageUsage`、`MergeMessageMetadata`、`MergeMessageMetadataWithUsage`、
  `ExtractMessageToolCallIDs`；Thread 类型/状态校验与默认 active；TopicShare 可见性
  校验、默认 private 与 `CanAccessTopicShare` 访问规则；TopicComment 内容/clientId/
  editorData 校验与 trim、surrogate-safe 截断、锚定摘录、mention 树提取；TopicDocument
  文件类型等价集；Trash 资源类型、30 天保留期/过期时间、标题截断与
  `topicId:documentId` 复合键）。
- `store/`：`public.topics` 的 `TopicStore`、`public.messages` 的 `MessageStore`、
  `public.threads` 的 `ThreadStore`、`public.topic_shares` 的 `TopicShareStore`、
  `public.topic_comments`（含 mention 行）的 `TopicCommentStore` 与
  `public.topic_documents`（联合 `documents`）的 `TopicDocumentStore`；本轮新增
  `public.trash_items` 的 `TrashStore`，并把 Topic/Message/Thread/TopicComment/
  TopicDocument 的软删、恢复、硬删/purge 路径与注册表事务化联动，以及真实 PG 集成测试。
- `api/`：`ConversationService` 现含 21 个 Topic RPC（`TopicHandler`，行为不变）、
  19 个 Message RPC（`MessageHandler`）、6 个 Thread RPC（`ThreadHandler`）、6 个
  TopicShare RPC（`TopicShareHandler`）、8 个 TopicComment RPC（`TopicCommentHandler`）
  与 5 个 TopicDocument RPC（`TopicDocumentHandler`），由 `ConversationHandler` 组合挂载
  （共 65 RPC，行为不变）；新增独立 `TrashService` 6 个 RPC（`TrashHandler`：
  `ListTrashItems`/`CountTrashByType`/`RestoreTrashItems`/`PurgeTrashItems`/`EmptyTrash`/
  `TrashResources`）；从 `kernel.ActorContext` 取 actor 并构造 per-request scoped store，
  含 proto 映射、Connect 错误码翻译与真实 PG 测试。
- `app/`：`MessageService`、`ThreadService`、`TopicShareService`、
  `TopicCommentService`、`TopicDocumentService` 及各自 Repository 端口编排校验/默认值、
  访问权限与存储调用；新增 `TrashService` 及 `TrashRepository` 端口；`ports.go` 保持
  顶层跨域占位。

## 基线与范围摘要

- 表：`db/schema.sql:4907-4943` `public.topics`（PK `:8013-8017`、FK `:22761-22810`、
  索引 `:15212-15336`；`topics` 属于 `TRASH_AWARE_TABLES`，活行 `is_deleted IS NOT TRUE`，
  软删同步写 `deleted_at` + `is_deleted=true`，restore 清成 NULL）。
- 基线模型：`packages/database/src/models/topic/`（`create.ts`、`find.ts`、`list.ts`、
  `update.ts`、`delete.ts`、`trash.ts`、`context.ts`、`index.ts`）；工具
  `utils/workspace.ts`、`utils/softDelete.ts`、`utils/topicVisibility.ts`、
  `utils/shareVisitor.ts`；类型 `types/src/topic/topic.ts`；路由
  `apps/server/src/routers/lambda/topic/`；回收站编排
  `apps/server/src/services/trash/index.ts`。
- 作用域与基线 `buildWorkspaceWhere` + `TopicModelContext` 一致：personal 为
  `user_id=caller AND workspace_id IS NULL`；workspace 为 `workspace_id=ws` 叠加
  `visibility` 过滤（NULL 视作 public，private/owner 仅创建者）；默认排除
  `sender_id IS NOT NULL` 的 share visitor 行（`IncludeShareVisitor` 可 opt-in）。
  不可见 / 不存在 / 已软删行在读 / 更新路径返回 `(nil, nil)`，API 映射为 `NotFound`。
- 写入对 `session_id` / `agent_id` / `group_id` 做最小范围存在校验；`project_id` /
  `project_working_directory_id` 依赖 FK；错误映射为 `ErrNilDB`、`ErrInvalidInput`、
  `ErrConflict`（含 `ErrClientIDConflict`、`ErrTopicIDConflict`）、
  `ErrReferenceViolation`、`ErrDatabase`，不泄露 SQL/绑定值。
- Proto：`proto/lobehub/v1/conversation/conversation.proto` 的 `ConversationService`
  已扩展为 21 个 Topic RPC（列表/获取/创建/批量创建/更新/metadata 合并/MarkRead/硬删/
  批量删/全部删/按父级删/软删/恢复/回收站读取/purge），Go/Rust/TS 生成物随提交。
- 主要缺口：topicGoal / topicAnalysis 等表与 API 未实现；基线 TopicService 其余 RPC
  （worktree/running operation/search/recent/clone/fork、batchMove、count/has/import 等）
  未实现；本轮已实现 conversation 域 `TrashService` 的 `trash_items` 注册/恢复/purge/
  empty 编排，但统一跨域 TrashService（agent/knowledge 等共享 handler 与 edge/cmd 装配）
  仍缺；workspace 角色/RBAC/路由 guard 不在 store/API 内（TrashService 仅允许本人删除的
  条目，无 owner/admin 跨成员管理）；列表排序使用 `topics.updated_at` 而非 message
  最新时间，无 `agent_operations` live marker rank 分支，无 `withDetails` 子查询；metadata
  的 model/provider 副作用（清 `reasoningConfig`、`runStartedAt`、保留 ownedWorktrees 等）
  未复制。完整差异清单见 `api/README.md` §6 与 `store/README.md` §4。

## Message 交付（L3 conversation Message 粗粒度）

- 本轮新增 `core/message.go`、`store/message_{records,scope,store,query,update,delete}.go`、
  `app/message_{ports,service}.go`、`api/message_{handler,mapping,errors}.go` 与
  `api/conversation_handler.go`；`proto/lobehub/v1/conversation/conversation.proto` 的
  `ConversationService` 追加 19 个 Message RPC（GetMessageDetail/GetMessagesByIds/
  GetMessages/GetMessagesBySessionId/GetMessageByClientId/GetTopicMessageTree/
  GetMessageChildren/CheckMessageDescendant/CreateMessage/BatchCreateMessages/UpdateMessage/
  UpdateMessageMetadata/DeleteMessage/DeleteMessages/DeleteAllMessages/SoftDeleteMessages/
  RestoreMessages/ListTrashedMessages/PurgeMessages），Go/Rust/TS 生成物随提交。
- 范围、基线映射、差异与未实现清单见 `store/README.md` §6 与 `api/README.md` §7；
  未实现（不在本轮范围）：LLM 消息生成/AgentRuntime/工作流、topic auto-summary、
  export/import/share、IM 渠道消息、branch snapshot、message_plugins/files/translates/tts
  写入与关系装配、message_groups 压缩/并行编排、topic usage 重算、TrashService 编排等。
- 真实 PG 修复/新增测试位于 `store/message_*_test.go`、`api/message_*_test.go`，复用既有
  `lobe_native_conversation_*` 临时库 harness（结束 DROP 并检查残留）。

## Thread + TopicShare 交付（L3 conversation 域 B）

- 基线 `2d31a0f26ad`；新增 `core/thread.go`、`core/topic_share.go`、
  `store/thread_{records,scope,query,store}.go`、`store/topic_share_{records,store}.go`、
  `app/thread_{ports,service}.go`、`app/topic_share_{ports,service}.go`、
  `api/thread_{handler,mapping,errors}.go` 与 `api/topic_share_{handler,mapping,errors}.go`。
- `ConversationService` 追加 6 个 Thread RPC（GetThread/ListThreads/CreateThread/
  UpdateThread/DeleteThread/DeleteAllThreads）与 6 个 TopicShare RPC（EnableTopicShare/
  DisableTopicShare/GetTopicShare/UpdateTopicShareVisibility/GetTopicShareAccess/
  RecordTopicShareView），Go/Rust/TS 生成物随提交；Topic/Message RPC 行为不变。
- 真实 PG 覆盖位于 `store/thread_*_test.go`、`store/topic_share_*_test.go`、
  `api/thread_*_test.go`、`api/topic_share_*_test.go`；基线映射、schema/作用域/错误、
  差异与缺口见 `store/README.md` §7 与 `api/README.md` §8。
- 未在范围：TopicShare 公开访问 HTTP 路由、TopicComment/TopicDocument/TopicGoal/
  TopicAnalysis、trash 编排、worktree 投影、实时编辑锁、edge 路由/中间件、cmd 装配。

## TopicComment + TopicDocument 交付（L3 conversation 域 D）

- 基线 `321af90f25b`；新增 `core/topic_comment.go`、`core/topic_document.go`、
  `store/topic_comment_{records,scope,store,query}.go`、`store/topic_document_store.go`、
  `app/topic_comment_{ports,service}.go`、`app/topic_document_{ports,service}.go`、
  `api/topic_comment_{handler,mapping,errors}.go` 与
  `api/topic_document_{handler,mapping,errors}.go`。
- `ConversationService` 追加 8 个 TopicComment RPC（GetTopicComment/
  ListTopicCommentThreads/ListTopicCommentReplies/CreateTopicComment/UpdateTopicComment/
  DeleteTopicComment/RestoreTopicComment/GetTopicCommentSummary）与 5 个 TopicDocument
  RPC（AssociateTopicDocument/DisassociateTopicDocument/GetTopicDocument/
  ListTopicDocuments/ListDocumentTopics），Go/Rust/TS 生成物随提交；既有 RPC 行为不变。
- 范围、基线映射、差异与未实现清单见 `store/README.md` §8 与 `api/README.md` §9；真实
  PG 覆盖位于 `store/topic_comment_*_test.go`、`store/topic_document_store_test.go`、
  `api/topic_comment_*_test.go`、`api/topic_document_handler_pg_test.go`。
- 未在范围：TrashService 回收站编排、TopicAnalysis/TopicGoal/Workflow、实时编辑锁、
  mention 通知投递、文档去重创建/agentShare 访问作用域、RBAC owner 审核删除入口、edge
  路由/中间件、cmd 装配。

## TrashService 交付（L3 conversation 域 E）

- 本轮新增 `core/trash.go`、`store/trash_{records,store,restore,purge,resources}.go`、
  `store/{thread_trash,topic_comment_trash,topic_document_trash}.go`、
  `app/trash_{ports,service}.go`、`api/trash_{handler,mapping,errors}.go`；修改 Topic/
  Message/Thread/TopicComment/TopicDocument 既有删除/恢复路径，使其在事务内联动
  `public.trash_items`（无 schema 变更）。
- `conversation.proto` 新增独立 `TrashService` 6 个 RPC（列表/计数/恢复/彻底删除/
  清空/批次软删），Go/Rust/TS 生成物随提交；既有 `ConversationService` 65 个 RPC 行为
  不变（仅内部注册/清理联动）。
- 支持类型：`topic`、`message`（tool-result companion 注册为 child）、`thread`、
  `topicComment`（owner moderation 的可恢复路径）、`topicDocument`（junction 无软删列，
  以 `topicId:documentId` 键在 `trash_items.meta` 暂存并在恢复时重建关联）。
- 权限：personal 仅本人 rows；workspace 仅 workspace 内本人按下删除的 roots
  （`deleted_by_user_id` 匹配 caller）；跨用户/workspace/可见性/private 统一 NotFound
  或空结果，不泄露存在性。无 workspace owner/admin 跨成员管理（ActorContext 无角色）。
- 作用域/差异/缺口见 `store/README.md` §9 与 `api/README.md` §10；真实 PG 覆盖位于
  `store/trash_store_test.go`、`api/trash_handler_{pg,auth}_test.go`、`app/trash_service_test.go`。
- 未在范围：统一跨域 TrashService（agent/knowledge 域 handler、共享 service）、edge/cmd
  挂载新 `TrashService`、后台定时过期清理 worker、S3/文件清理、workspace 角色 RBAC、
  agent 软删级联下 conversation 新增子类型（thread/comment/document）的跨域清理。

## 门禁

```bash
go test -p 1 -count=1 ./internal/domain/conversation/...
go vet ./internal/domain/conversation/...
golangci-lint run ./internal/domain/conversation/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```
