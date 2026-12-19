# conversation — conversation 限界上下文

当前交付：L3-32 `ConversationService` Topic ConnectRPC API（粗粒度）与 L3
conversation Message（真实 PG `MessageStore` + `MessageService` + ConnectRPC API，粗粒度），
基于主线 `a3f7da6488d`（已含 Topic store/API 与 Workspace/Identity/Knowledge 批次集成）。
详细 API/RPC 映射、错误码、测试矩阵与缺口见 [`api/README.md`](./api/README.md)；store 的
schema/基线 file:line、作用域/错误语义、测试矩阵与缺口见
[`store/README.md`](./store/README.md)。

## 当前结构

- `core/`：无 I/O 纯规则（`TopicStatus` / `TopicVisibility` 校验、`TopicQuerySortBy`
  归一化、`MergeTopicMetadata`；Message 角色校验、`SanitizeNullBytes`、
  `PrepareCreateMessageUsage`、`MergeMessageMetadata`、`MergeMessageMetadataWithUsage`、
  `ExtractMessageToolCallIDs`）。
- `store/`：`public.topics` 的 `TopicStore` 与 `public.messages` 的 `MessageStore`。
  Message 覆盖创建/批量创建、按 id/ids/clientId 读取、Query（topic/session/group/agent/
  thread 分支、parent/role/分组过滤、分页/Before/total）、session 查询、topic 消息树、
  children、递归 descendant、更新/UpdateMetadata、硬删/批量删/deleteAll（含工具伴随与树
  重挂）、软删/restore/findTrashed/purge，以及真实 PG 集成测试。
- `api/`：`ConversationService` 现含 21 个 Topic RPC（`TopicHandler`，行为不变）与
  19 个 Message RPC（`MessageHandler`），由 `ConversationHandler` 组合挂载；从
  `kernel.ActorContext` 取 actor 并构造 per-request scoped store，含 proto 映射、
  Connect 错误码翻译与真实 PG 测试。
- `app/`：`MessageService` + `MessageRepository` 端口编排 Message 写入纯规则归一化与
  存储调用；`ports.go` 保持顶层跨域占位。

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
- 主要缺口：message / thread / topicShare / topicDocument / topicGoal 等表与 API 未实现；
  基线 TopicService 其余 RPC（share/worktree/running operation/search/recent/clone/fork、
  batchMove、count/has/import 等）未实现；TrashService 的 `trash_items` 注册与
  cascade/文件/清理编排未实现；workspace 角色/RBAC/路由 guard 不在 store/API 内；列表排序
  使用 `topics.updated_at` 而非 message 最新时间，无 `agent_operations` live marker rank
  分支，无 `withDetails` 子查询；metadata 的 model/provider 副作用（清 `reasoningConfig`、
  `runStartedAt`、保留 ownedWorktrees 等）未复制。完整差异清单见 `api/README.md` §6 与
  `store/README.md` §4。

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

## 门禁

```bash
go test -p 1 -count=1 ./internal/domain/conversation/...
go vet ./internal/domain/conversation/...
golangci-lint run ./internal/domain/conversation/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```
