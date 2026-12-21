# conversation — conversation 限界上下文

当前交付：L3-32 `ConversationService` Topic ConnectRPC API（粗粒度）、L3 conversation
Message（`MessageStore` + `MessageService` + ConnectRPC API，粗粒度）、L3 conversation
域 B Thread + TopicShare、L3 conversation 域 D TopicComment + TopicDocument（含 LOBE-829
审核删除/去重创建/agentShare 作用域/分页收尾），以及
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
  58 个 Message RPC（`MessageHandler`，LOBE-823 新增 39 个）、6 个 Thread RPC（`ThreadHandler`）、6 个
  TopicShare RPC（`TopicShareHandler`）、9 个 TopicComment RPC（`TopicCommentHandler`，
  LOBE-829 新增 `ModerateRemoveTopicComment`）与 6 个 TopicDocument RPC
  （`TopicDocumentHandler`，LOBE-829 新增 `CreateTopicDocument`），由
  `ConversationHandler` 组合挂载；新增独立 `TrashService` 6 个 RPC（`TrashHandler`：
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
- 主要缺口：`topicGoal` 等表与 API 未实现；`topicAnalysis` 已在 LOBE-798 交付 `topic_analysis_store.go` 与 `app/topic_analysis` 域 API（无基线 ConnectRPC）。基线 TopicService 其余 RPC（worktree/running operation/search/recent/clone/fork、batchMove、count/has/import 等）已在 LOBE-798/813 交付，剩余 `ImportHeteroSessions`/`GetHeteroSessionImportStatus`（依赖 hetero session runtime）未实现。统一跨域 TrashService 已由 LOBE-824 交付并由 `internal/edge/assembly/runtime.go` 挂载，conversation 域 9/9 服务均已挂载；`TrashService` 现支持 workspace owner/admin 跨成员管理（`public` roots、`meta.private` 快照）、agent/knowledge/document/file/knowledgeBase 跨域 roots 与 channel/channelThread（LOBE-830）。`GetTopics` 排序仍使用 `topics.updated_at` 而非 message 最新时间、无 `withDetails` 子查询（`QueryTopics` 已在 LOBE-813 提供 withLastMessage/parentVisibility/runStartedAt）；metadata 的 model/provider 副作用（清 `reasoningConfig`、`runStartedAt`、保留 ownedWorktrees 等）未复制。完整差异清单见 `api/README.md` §6 与 `store/README.md` §4。

## Message 交付（L3 conversation Message 粗粒度）

- 本轮新增 `core/message.go`、`store/message_{records,scope,store,query,update,delete}.go`、
  `app/message_{ports,service}.go`、`api/message_{handler,mapping,errors}.go` 与
  `api/conversation_handler.go`；`proto/lobehub/v1/conversation/conversation.proto` 的
  `ConversationService` 追加 58 个 Message RPC（其中 LOBE-823 追加 39 个）（GetMessageDetail/GetMessagesByIds/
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
- 本交付当时未在范围（后续已交付）：TopicComment/TopicDocument（域 D 章节）、TopicAnalysis（LOBE-798）、trash 编排（域 E/LOBE-824）、worktree 投影（LOBE-798）；当前仍延后：TopicShare 公开访问 HTTP 路由、TopicGoal、实时编辑锁。conversation 域 9/9 服务均已由 `internal/edge/assembly/runtime.go` 挂载。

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
- LOBE-829 在此基础上追加 `ModerateRemoveTopicComment` 与 `CreateTopicDocument`（当前
  9 / 6 个 RPC）：`DeleteTopicComment` 增加 owner/RBAC `topic_comment:delete:all` 审核
  分支（返回 `MODERATED`），`RestoreTopicComment` 支持 `topic_comment:restore:all` 并
  保留记录 moderator 本人恢复；文档创建使用 `findVerbatimTwin` 去重（同 topic/标题/
  正文/等价 kind），支持 `DocumentAccessScope`（ordinary 与 agentShare
  shareId/visitorUserId/topicId）与 `ListTopicDocuments` keyset 分页（默认 50、上限 200）。
- 范围、基线映射、差异与未实现清单见 `store/README.md` §8 与 `api/README.md` §9；真实
  PG 覆盖位于 `store/topic_comment_*_test.go`、`store/topic_document_store_test.go`、
  `api/topic_comment_*_test.go`、`api/topic_document_handler_pg_test.go`；LOBE-829 新增
  `store/topic_comment_moderation_override_test.go`、
  `store/topic_document_create_scope_test.go`、
  `api/topic_comment_moderation_pg_test.go`、
  `api/topic_document_create_scope_pg_test.go`。
- 本交付当时未在范围（后续已交付）：TrashService 回收站编排（域 E/LOBE-824）、
  TopicAnalysis（LOBE-798）、统一跨域 TrashService 与 edge/cmd 挂载、LOBE-829 的
  RBAC 审核删除/恢复入口、文档去重创建与 agentShare 访问作用域；当前仍延后：实时编辑锁、
  mention 通知投递、TopicComment `WatchEvents` 流式事件、TopicGoal/Workflow、
  文档更新/删除本体（由 knowledge/Notebook 服务承担）。conversation 域 9/9 服务均已由
  `internal/edge/assembly/runtime.go` 挂载。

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
  或空结果，不泄露存在性。本交付当时无 workspace owner/admin 跨成员管理（ActorContext 无角色）；LOBE-824 已为统一 TrashService 补齐 owner/admin public root 管理与 `meta.private` 快照。
- 作用域/差异/缺口见 `store/README.md` §9 与 `api/README.md` §10；真实 PG 覆盖位于
  `store/trash_store_test.go`、`api/trash_handler_{pg,auth}_test.go`、`app/trash_service_test.go`。
- 本交付当时未在范围（后续 LOBE-824 已补齐）：统一跨域 TrashService（agent/knowledge 域 handler、共享 service）与 edge/cmd 挂载新 `TrashService`；当前仍延后：后台定时过期清理 worker、S3/文件清理、workspace 角色细粒度 RBAC（`TrashService` 已接入 owner/admin public root 管理）、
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

## ChannelService 交付（L3 conversation 域 F，LOBE-776）

- 本轮新增独立 `proto/lobehub/v1/conversation/channel.proto`，定义
  `ChannelService` 31 个 unary RPC 与 `Channel`/`ChannelMember`/`ChannelMessage`/
  `ChannelThread`/`ChannelMessageReaction`/`ChannelMessagePin`/`ChannelMessageFavorite`
  等消息与枚举；Go/Rust/TS 生成物（`gen/go`、`gen/rust`、`gen/ts`）随提交，
  `make gen-check` 零差异。既有 `ConversationService`（65 RPC）与 `TrashService`（6 RPC）
  行为不变。
- 新增 `core/channel.go`（状态/可见性/成员 actor/role/status、消息 kind/routing、
  thread 状态校验、pin 上限 5）；`store/channel_{records,scope,errors,store,message_store,
  thread_store,favorite_store}.go` 覆盖 7 张冻结 schema 表；`app/channel_{ports,service}.go`
  提供 `ChannelRepository` 端口与 `ChannelService` 编排入口；`api/channel_{handler,mapping,
  errors}.go` 实现全部 ConnectRPC 适配、参数校验、actor→scoped store 构造与错误码映射。
- 作用域：actor 仅来自已验证 `kernel.ActorContext`；personal 为 `workspace_id IS NULL`，
  workspace 为 `workspace_id = actor.workspace_id`；每个操作再要求 caller 为该频道
  `channel_members` 中 `actor_type='user'` 且 `status='active'` 的成员（非成员/跨域统一
  NotFound，不泄露存在性），角色不足返回 PermissionDenied。
- 权限规则：频道更新/删除/恢复/彻底删除、成员管理需 owner/admin（仅 owner 可授予/
  修改 owner 角色；owner 行仅允许本人退出，最后 active owner 不可退出/降级/被移除）；成员个人字段
  （nickname/remark/pinned/hidden/section/read position/metadata）可自助更新；消息
  编辑/删除与 thread 更新/软删需作者/创建者或 owner/admin；reaction/pin/favorite 需
  活跃成员；favorites 永远按 `user_id=caller` 隔离且快照留存。
- 唯一/状态/级联/软删：channel 支持 `is_deleted/deleted_at` 软删与恢复、owner 硬删
  purge；channel_messages 无软删列，硬删根消息时同事务清理 rooted threads 与其消息
  （reactions/pins 由 FK CASCADE，favorites `message_id` SET NULL）；channel_threads
  软删后可重建同 root 的 live thread；pin 每频道最多 5 条且每消息唯一；消息 sequence
  在 channel 行锁下递增；request_key/成员 user 唯一冲突映射 AlreadyExists。
- 真实 PG 测试（`lobe_native_conversation_store_*` / `..._api_*`，结束 DROP 查残留，
  不触碰 `lobechat_test_hl`，`-p 1`）位于 `store/channel_store_test.go`、
  `store/channel_message_store_test.go`、`api/channel_handler_auth_test.go`、
  `api/channel_handler_pg_test.go`。映射、差异与缺口详见 `store/README.md` §10 与
  `api/README.md` §11。
- 本交付当时未在范围（后续已交付）：`channel_jobs`/`channel_sections`/`channel_message_files`/`channel_*_grants`/`channel_audit`（LOBE-783 ChannelOpsService）、实时 WebSocket/SSE 推送、gateway 连接、消息附件/mentions 通知、AgentRuntime；当前 `ChannelService`/`ChannelOpsService` 已由 `internal/edge/assembly/runtime.go` 挂载，统一跨域 TrashService 的 `channel`/`channelThread` roots 注册已由 LOBE-830 补齐（见 LOBE-830 小节）。

## ChannelOpsService 交付（L3 conversation 域 G，LOBE-783）

- 基线 `42dfcf782aae5b4d39f55f1675f9d02fd8ecd52b`；新增独立
  `proto/lobehub/v1/conversation/channel_ops.proto`（不改既有 `channel.proto`），定义
  `ChannelOpsService` 31 个 unary RPC，覆盖 `channel_sections`、
  `channel_message_files`、`channel_member_grants`、`channel_agent_grants`、
  `channel_credential_grants`、`channel_jobs`、`channel_audit` 七张冻结 schema 表；
  Go/Rust/TS 生成物随提交，`make gen-check` 零差异。既有 `ConversationService`（65 RPC）、
  `TrashService`（6 RPC）与 `ChannelService`（31 RPC）行为不变（仅内部 `Purge` 增加清理
  新子表以修复 `channel_jobs_thread_fk` 等 FK 顺序）。
- 新增 `core/channel_ops.go`（grant 状态/撤销理由、credential grant scope/失败原因、
  job 状态/阻塞码枚举、终态与合法状态迁移）；`store/channel_section_store.go`、
  `store/channel_file_store.go`、`store/channel_grant_store.go`、
  `store/channel_credential_grant_store.go`、`store/channel_job_store.go`、
  `store/channel_audit_store.go`、`store/channel_ops_records.go` 实现真实 PG 持久化；
  `app/channel_ops_{ports,service}.go` 提供 `ChannelOpsRepository` 端口与
  `ChannelOpsService`；`api/channel_ops_{handler,mapping,errors}.go` 实现全部 ConnectRPC
  适配、参数校验、actor→scoped store 构造与 Connect 错误映射。
- 权限/作用域：actor 仅来自已验证 `kernel.ActorContext`，personal/workspace 边界沿用
  `ChannelStore`（`workspace_id IS NULL` / `workspace_id = actor.workspace_id`）；频道内
  操作要求 active user 成员，非成员/跨域统一 NotFound。sections 仅本人 scope 可见且
  `(user_id, workspace_id)` 内名称唯一，重排要求提交完整且无重复 id 集合并事务赋 `sort=index`；
  message files 仅消息作者或 owner/admin 可挂解，文件必须属于 caller scope 且未软删，列表
  联 `files` 返回类型/大小/URL/metadata；member grants 由活跃成员发起、仅 device owner
  审批/撤销且 device owner 必须是同频道活跃 user 成员；agent grants 从 agent 归属派生
  owner、仅 owner 审批/撤销，live `(member,grantee,thread)` 租约唯一；credential grants
  由 caller 作为 grantor 创建，按 scope 校验 channel/thread/agent 约束与过期时间，仅 grantor
  或频道活跃成员可 resolve，撤销/过期拒绝 resolve，live scope 唯一（排除 revoked/once）；
  jobs 目标必须是同频道 agent 成员，创建/状态变更/取消不执行 worker，requester 或
  owner/admin 可管理，终态不可迁移且取消设置 `publication_revoked`；audit 仅 owner/admin
  追加、活跃成员可查，只追加无更新/删除入口。
- 真实 PG 测试（`lobe_native_conversation_store_*` / `..._api_*`，结束 DROP 并查残留，
  不触碰 `lobechat_test_hl`，`-p 1`）位于 `store/channel_section_file_store_test.go`、
  `store/channel_grant_job_audit_store_test.go`、`api/channel_ops_handler_auth_test.go`、
  `api/channel_ops_sections_files_grants_pg_test.go`、
  `api/channel_ops_jobs_audit_pg_test.go`。
- 差异与缺口：sections/message files 列表分页（`current/page_size` + `total`）、Channel
  workspace RBAC 与统一跨域 TrashService 的 `channel`/`channelThread` 注册已由 LOBE-830
  补齐（见 LOBE-830 小节；其余 grants/jobs/audit 列表保持既有分页过滤）；未实现 job
  真实执行/worker/claim 租约或 AgentRuntime，
  无实时 WebSocket/SSE 推送、gateway 连接、文件对象存储/解析、Webhook 回调、审计外部导出；
  member/agent grant schema 本身不带过期列（过期语义只在 credential grants），
  `once` grant 依 schema check 不允许 `expires_at`；当前 `ChannelOpsService` 已由
  `internal/edge/assembly/runtime.go` 挂载；详情见 `store/README.md` §11 与
  `api/README.md` §12。

## MeetingService 交付（L3 conversation 域 H，LOBE-788）

- 基线 `3ee1fea7016cea7c231fcff6da820e811d728eed`（`refactor/native-backend`）；新增独立
  `proto/lobehub/v1/conversation/meeting.proto`（不改既有 `conversation.proto` /
  `channel.proto` / `channel_ops.proto`），定义 `MeetingService` 33 个 unary RPC 及 Meeting /
  MeetingSpeaker / MeetingSegment / MeetingMinutes / MeetingDetail / MeetingError 消息与枚举；
  Go/Rust/TS 生成物随提交，`make gen-check` 零差异。既有 ConversationService（65 RPC）、
  TrashService（6 RPC）、ChannelService（31 RPC）、ChannelOpsService（31 RPC）行为不变。
- 新增 `core/meeting.go`（Meeting 状态/平台/实时与精炼 provider/语言/可见性/转写源/错误码
  与阶段/action item 状态枚举，状态迁移规则、preferred segment source、标题/时间轴/转写
  片段/speaker label/错误 payload/minutes chapters/decisions/action items 校验）；
  `store/meeting_{records,scope,errors,store,speaker_store,segment_store,minutes_store}.go`
  实现 `public.meetings`、`public.meeting_speakers`、`public.meeting_segments`、
  `public.meeting_minutes` 的真实 PG 持久化与 FK 级联；
  `app/meeting_{ports,service}.go` 提供 `MeetingRepository` 端口与 `MeetingService`；
  `api/meeting_{handler,mapping,errors}.go` 实现全部 ConnectRPC 适配、请求校验、actor→scoped
  store 构造与 Connect 错误映射；`api/doc` 测试辅助与真实 PG/鉴权测试随提交。
- 作用域与权限：actor 仅来自已验证 `kernel.ActorContext`。personal 模式
  `user_id=caller AND workspace_id IS NULL`；workspace 模式沿用 `buildWorkspaceWhere` 可见性
  （public 可读、private/owner 仅创建者），并叠加 `workspace_members.deleted_at IS NULL` 的
  活跃成员围栏；非成员读返回空/NotFound，非成员或 viewer 写返回 PermissionDenied。所有
  meeting 写入仅创建者可执行（readable + user_id=caller），speaker/segment/minutes 子资源
  必须经可见/可管理的 meeting 到达；`local_audio_path` 仅创建者可见（其他可读成员读到时
  脱敏为 nil）。创建/生命周期/语音附件/转写与纪要沿用基线状态机：`recording ⇄ paused →
  uploading → transcribing → summarizing → ready`，失败态/精炼重跑/纪要重跑按基线守卫；
  附件音频文件必须位于 caller scope 且为音频类型（audio/* 或 video/webm）。
- 数据语义：speaker `(meeting_id,label)` 唯一；segment `(meeting_id,source,seq)` 唯一，append
  按 key upsert（批内后写覆盖、重试不重复）并首次使用 label 自动建 speaker，时间轴
  `0 <= start_ms <= end_ms <= 24h`，`end_ms >= start_ms`；删除 speaker 由 FK 置空
  `meeting_segments.speaker_id`；minutes `meeting_id` 唯一，Save/patch 省略字段保留、
  显式 null 清 NULL、列表 wrapper 替换整表；Save 在 meeting=summarizing 时推进 ready；
  Update 支持以 `expected_updated_at` 做乐观并发（冲突 Aborted）；chapters/decisions/
  action_items 引用的 segment id 必须属于同一 meeting；document_id 必须为 caller scope 内
  可见未软删且非 agentShare 的 documents 行。删除 meeting 由 FK CASCADE 清理 speakers/
  segments/minutes。
- 真实 PG 测试（`lobe_native_conversation_store_*` / `..._api_*`，结束 DROP 并查残留，
  不触碰 `lobechat_test_hl`，`-p 1`）位于
  `store/meeting_store_test.go`、`store/meeting_speakers_segments_minutes_store_test.go`、
  `api/meeting_handler_auth_test.go`、`api/meeting_handler_pg_test.go`、
  `api/meeting_entities_handler_pg_test.go`，以及 `core/meeting_test.go`、
  `app/meeting_service_test.go`。
- 差异与缺口：未接真实音视频采集/转写/AI 纪要生成、外部会议平台集成、实时推送、日历邀请、
  文件对象存储、统一跨域 TrashService 支持（meeting 类型暂未纳入）；`MeetingService` 已由 `internal/edge/assembly/runtime.go` 挂载；未实现基线 detail 的
  audio URL/文件元数据拼装与 restricted knowledge base 守卫（仅做 file 可见性与类型校验）；
  minutes 引用 segment 归属与文档可见性为原生加固（基线未校验）；完整 RPC/错误/测试矩阵见
  `store/README.md` §12 与 `api/README.md` §13。

## Contacts / ContactRequests / Tags / EmojiPacks 交付（L3 conversation 域 I，LOBE-792）

- 基线 `3ee1fea7016cea7c231fcff6da820e811d728eed`；新增独立
  `proto/lobehub/v1/conversation/contact.proto`，定义 `ContactService`（5 RPC）、
  `ContactRequestService`（6 RPC）、`ContactTagService`（9 RPC）、`EmojiPackService`
  （5 RPC）共 25 个 unary RPC；Go/Rust/TS 生成物随提交，`make gen-check` 零差异。
  不改既有 `conversation.proto`/`channel.proto`/`channel_ops.proto` 与既有 Channel/
  Meeting/Topic RPC 行为。
- 新增 `core/contact.go`（联系人类型/请求状态/emoji pack 枚举与长度限制归一化）、
  `store/contact_{records,store,request_store,tag_store,errors}.go` 与
  `store/emoji_pack_store.go` 覆盖冻结 schema `user_contacts`、`user_contact_requests`、
  `user_contact_tags`、`user_contact_tag_assignments`、`user_emoji_packs`（并只读联表
  `emoji_packs`/`custom_emojis` 元数据）；`app/contact_{ports,service}.go`、
  `app/emoji_pack_service.go` 提供端口与编排；`api/contact_{handler,request_handler,
  tag_handler,mapping,errors}.go`、`api/emoji_pack_handler.go` 实现全部 ConnectRPC 适配、
  actor→scoped store 构造、参数校验与 Connect 错误映射。
- 作用域/规则：actor 仅来自已验证 `kernel.ActorContext`，请求体不含 caller user/workspace；
  personal/workspace 严格边界（`workspace_id IS NULL` / `= actor.workspace_id`），联系人
  归属 caller、请求仅当事人可见、tag 为 caller 私有 personal 资产、assignment 需双方归属
  且联系人处于当前 scope；请求状态机 `pending → accepted | declined | cancelled`，接受事务
  内写双向联系人，重复 pending 幂等、反向 pending 自动接受；标签 `(user,name)` 唯一、
  assignment `(tag,contact)` 唯一；emoji pack 按 caller picker 表读写并校验 pack
  私有/当前 workspace/公共可访问，removed pack 默认隐藏，`GetEmojiPack` 返回 pack 与 live
  custom emoji 元数据（不存不传图片大文件）；删除 tag/contact/pack/workspace/user 依赖 FK
  级联清理子表，冲突/状态/越权映射稳定 Connect 码且不泄露 SQL/cause。
- 真实 PG 覆盖：`store/contact_store_test.go`、`store/emoji_pack_store_test.go`、
  `api/contact_api_test.go`、`core/contact_test.go`；使用
  `lobe_native_conversation_{store,api}_*` 临时库，结束 DROP 并查残留，不触碰
  `lobechat_test_hl`，`-p 1`。
- 差异与缺口：未复制基线 workspace member/external 角色与 `openTo`/`removeExternal`/
  `listExternalWorkspaces`、`search`/`relationTo`/`listPeople`、联系人 profile 聚合与
  agent share link 解析；`CreateContact` 为单条低层 CRUD（接受请求才写双向），
  `DeleteContact` 仅删本人记录（基线删双向）；workspace 邀请因 strict scope 在请求所属
  workspace 回答；未实现通知/推送/实时好友状态/外部 IM 同步、图片上传/对象存储/头像处理、
  联系人 workspace RBAC、统一跨域 TrashService 对联系人/emoji 类型的支持；emoji pack 与
  custom emoji CRUD 已由 LOBE-830 补齐（见 LOBE-830 小节）；P0 服务均已由
  `internal/edge/assembly/runtime.go` 挂载。详情见 `store/README.md` §13、`api/README.md` §14 与
  `LOBE-792-delivery-report.md`。

## Topic 剩余 RPC 与 TopicAnalysis 交付（L3 conversation Topic M，LOBE-798）

- 基线 `b1258adbb883ad7c4c02cef0f00a926326dab012`（`refactor/native-backend`）；
  `conversation.proto` 的 `ConversationService` 新增 24 个 Topic 域 RPC（Go/Rust/TS
  生成物随提交，`make gen-check` 零差异）：`CountTopics`、`HasTopics`、`HasTopicFiles`、
  `GetMaxTaskDuration`、`RankTopics`、`RecentTopics`、`SearchTopics`、
  `GetTopicTranscript`、`GetTopicContext`、`GetTopicTranscriptOperation`；
  `CloneTopic`、`ForkTopic`、`BranchTopicAtMessage`、`ImportTopic`；
  `UpdateTopicModel`、`BatchMoveTopics`、`CancelRateLimitContinuation`、
  `SettleRunningOperation`；`IssueWorktreeReceipt`、`DiscardOwnedWorktree`、
  `KeepOwnedWorktree`、`ClaimLocalWorktreeCleanups`、`ReportOwnedWorktreeCleanup`、
  `RestoreOwnedWorktree`。既有 65 个 `ConversationService` RPC、`TrashService` 6 RPC 与
  Channel/Meeting/Contact 服务行为不变。
- 新增 store：`topic_queries_extra.go`（Count/HasTopicFiles/MaxTaskDuration/Rank/
  Recent/QueryByKeyword/FindViewableTopic/QueryTopicTranscript/ResolveConversationContext/
  FindAgentOperation/IsNamedInConversation）、`topic_derivations.go`（Duplicate/
  BranchAtMessage/ImportTopic）、`topic_maintenance_extra.go`（UpdateModelPin/
  BatchMoveToAgent/CancelRateLimitContinuation/SettleRunningOperation）、
  `topic_worktree_store.go`（owned-worktree 行锁状态与路径查询）与
  `topic_analysis_store.go`（`public.topic_analyses` 持久化与查询）。
- 新增 app：`app/topic_read_{ports,service}.go`（transcript/context/operation 读取编排）、
  `app/topic_worktree_{ports,service}.go`（owned-worktree 状态机、attested token 与
  HMAC 回执）与 `app/topic_analysis_{ports,service}.go`（`topic_analyses` 域 API）；
  新增 api：`api/topic_extra_{handler,mapping}.go`、`api/topic_derivation_handler.go`、
  `api/topic_worktree_handler.go`；内核为 internal operation token 增加 `ActorContext`
  的 `operationID` 载体（`WithHeteroOperationID`/`HeteroOperationID`）并由
  `authn.HeteroOperationVerifier` 注入，`GetTopicTranscriptOperation` 据此校验
  `PrincipalInternal` + `hetero:ingest`。
- 真实 PG 覆盖：`store/topic_remaining_store_test.go`、
  `store/topic_worktree_analysis_store_test.go`、
  `api/topic_extra_handler_pg_test.go`、`api/topic_handler_auth_test.go` 新增 RPC
  未认证/匿名/nil DB 矩阵；app/core 单元位于
  `app/topic_{read,analysis,worktree}_service_test.go`、`core/owned_worktree_test.go`；
  沿用 `lobe_native_conversation_{store,api}_*` 临时库，结束 DROP 查残留，不触碰
  `lobechat_test_hl`，`-p 1`。
- 明确延后：`importHeteroSessions`/`getHeteroSessionImportStatus`（依赖
  hetero session import 运行时）；`BatchMoveTopics` 的 goal handoff；真实
  AgentRuntime/Redis live marker 与 `agentMigration` 运行期回填；设备 gateway 实际执行
  worktree cleanup/restore；workspace RBAC/member 角色守卫与 operation liveness 的
  OIDC/RBAC 复验；`topic_analyses` 无基线 ConnectRPC，以域内 app 服务暴露。
  基线映射与门禁见 [`LOBE-798-delivery-report.md`](./LOBE-798-delivery-report.md)，
  store 细节见 [`store/README.md`](./store/README.md) §14，
  API 细节见 [`api/README.md`](./api/README.md) §15。


## Topic 收尾：查询缺口与权限守卫（L3 conversation Topic 收尾，LOBE-813）

- 基线 `c00222018c004d63433e8b76f6635ab235ab3723`（`refactor/native-backend`）；
  `conversation.proto` 的 `ConversationService` 新增 `QueryTopics` RPC 与
  `QueryTopicsRequest`/`QueryTopicsResponse`/`QueryTopicsItem` 消息（Go/Rust/TS 生成物
  随提交，`make gen-check` 零差异；既有 RPC 行为不变）。
- `QueryTopics` / `store.QueryTopicFeed`：补齐基线 `topic.queryTopics` /
  `TopicModel.queryTopics` 的 `withLastMessage` 子查询缺口（`left(content, 2001)`，
  跳过空 assistant/tool 消息，超过 2000 字符截断并追加 `…`），同时返回
  `parentVisibility`（agent/group visibility，隐藏不可见父级）、`runStartedAt`
  （running 状态 operation/stamp 与 active live marker）、`botCreator` 元数据投影、
  状态过滤、分页（默认 200，API 上限 500）与软删/visitor/channel 排除。
- `GetTopicContext` 权限守卫：`app.TopicAccessGuard` 端口由
  `conversation/wiring.TopicAccessGuard` 实现。workspace topic 按基线 `canViewTopic`
  语义判定（topic private/public 可见性，否则 agent/agentGroup 资源 `view` 权限；
  agent 虚拟父组与 legacy session→agent 解析；复用 `identity.PermissionEvaluator` +
  成员/RBAC/General Access/协作者授权数据，活跃成员与私有资源不绕过）；被拒绝时按基线
  返回 `Topic not found`。同时收集 `topic_documents` 与 `messages_files` 引用的
  document/file id，复用 `knowledge/wiring.KnowledgeBaseAccess` 的 restricted KB
  守卫（`AssertContentsNotInRestrictedKnowledgeBaseForScope`），受限内容返回
  PermissionDenied。
- `SearchTopics` 评估与回退：基线 topic 搜索直接依赖 ParadeDB `pg_search` `@@@`，
  没有 `pg_like` 回退；可选 `FtsSearchCandidateSource` 仅在非 pg_search FTS provider
  注入时启用。原生保留 BM25 直查并在 `pg_search` 缺失（SQLSTATE 42883/42704/58P01
  或 `@@@` 不可用）时回退到 `TopicStore.QueryByKeywordLike`（ILIKE、多词 AND、通配符
  转义、相同 scope/onlyMine/排序语义）；candidate prefilter 仍延后（依赖外部 FTS
  仓储/ES）。
- `BatchMoveTopics` goal handoff：在同一事务内锁定绑定到已移动 topic 的未终态 goals，
  校验 owner/admin 行管理权限（`ErrPermissionDenied` → PermissionDenied）、goal owner
  对目标 agent 的可用性与 public goal/private agent 兼容性，更新 goal agent、丢弃失效的
  planning/task model override、将无 dedicated executor 的未完成 goal task 迁移到目标
  agent 并写入目标 agent model 快照，并在 managerState 已消费时在目标 agent 重建
  `goal_supervision` 管理会话、记录 `previousTopicIds`；`moved_goal_ids` 返回随迁 goal。
- 真实 PG 测试：`store/topic_closure_store_test.go`（feed/last message/truncate/
  parentVisibility/runStartedAt/botCreator、pg_like 回退、content ids、goal handoff
  及 workspace 守卫）与 `api/topic_closure_handler_pg_test.go`（QueryTopics 往返、
  GetTopicContext workspace 权限与 restricted KB 拒绝、BatchMoveTopics moved_goal_ids）；
  沿用 `lobe_native_conversation_{store,api}_*` 临时库，结束 DROP 查残留，不触碰
  `lobechat_test_hl`，`-p 1`。
- 未实现/延后（LOBE-829 已补齐其中 `UpdateTopicModel` legacy reasoning 迁移与
  Clone/Fork/Branch message 子表复制/md5 口径；其余仍延后）：hetero session importer、真实设备 worktree gateway 执行、
  AgentStateManager Redis 兜底、LLM 摘要/AgentRuntime、FTS candidate prefilter
  （非 pg_search provider 外部仓储）。详见
  [`LOBE-813-delivery-report.md`](./LOBE-813-delivery-report.md)、
  [`store/README.md`](./store/README.md) §15 与 [`api/README.md`](./api/README.md) §16。

## Topic 子表/legacy 迁移与 TopicComment/TopicDocument 收尾（LOBE-829）

- 基线 `8b89827fbdcf760490088e4784c95f523623efca`（`refactor/native-backend`）。
- **Topic/Message 子表复制**：`DuplicateTopic`（Clone/Fork）与 `BranchAtMessage` 统一经
  `copyMessageChildTablesV2Tx` 复制 `messages_files`、`message_translates`、`message_tts`、
  `message_queries`（query id = `md5(new_message_id || source_query_id)` UUID，
  `query_chunks.query_id` 同步重映射）、`message_query_chunks`、`message_chunks`；源行按
  基线 `buildWorkspaceWhere` 语义过滤（personal：`user_id=caller AND workspace_id IS NULL`；
  workspace：`workspace_id=ws`，包含其他成员创建的子行），目标行写 caller user 与当前
  workspace，`client_id` 清空。消息子表事务内复制，源行不变。
  `BranchAtMessage` 的 group id（`mg_`+20 位 md5）与 tool id（`toolu_`+24 位 md5）继续
  对齐基线；既有分支数据/测试使用 md5 规则，已移除未使用的 sha256 辅助函数。
- **UpdateTopicModel legacy reasoning**：`TopicStore.UpdateModelPin` 在写入前复用
  `model/core.TranslateLegacyReasoningConfig`（经 `internal/domain/model/reasoning.go`
  顶层跨域入口），按模型卡 legacy effort key 优先、未知模型单 key 迁移、冲突丢弃并保留
  generic `reasoningEffort` 的基线规则迁移 `metadata.reasoningConfig`；重复调用幂等，
  未传 reasoningConfig 时仍丢弃旧 pin。
- **TopicComment 审核收尾**：新增 `ModerateRemoveTopicComment` RPC；`DeleteTopicComment`
  在 `topic_comment:delete:all` 下对非作者评论执行可恢复审核删除（`MODE_MODERATED` +
  comment，作者删除仍为 `HARD`/`SOFT`）；`RestoreTopicComment` 允许
  `topic_comment:restore:all` 或记录 moderator 本人恢复。RBAC 由
  `conversation/wiring.TopicCommentPermissionGuard` 基于 active membership、内置角色矩阵
  与全局 DB grants 解析，无权限审核返回 PermissionDenied，个人 scope 仍 InvalidArgument。
- **TopicDocument 收尾**：新增 `CreateTopicDocument`（`findVerbatimTwin` 去重，等价
  plain 文档 kind 命中已有行、labelled/structured kind 严格区分，UTF-16 char/line 统计），
  `ListTopicDocuments` 支持 `(associated_at DESC, document_id ASC)` keyset 分页
  （default 50/max 200，返回 `next_cursor` 与总数），`ListDocumentTopics` 增加可选
  `topic_id`。`TopicDocumentStoreOptions.AccessScope` 支持 ordinary 与 agentShare
  （metadata.agentShare shareId/visitorUserId/topicId 精确匹配；AgentShare actor 由
  `ActorContext.SpendOrigin.AgentShare` + topic 绑定，创建时写入服务端 provenance 并剥离
  调用方伪造值）。
- 真实 PG + API 测试：`store/topic_subtable_copy_store_test.go`、
  `store/topic_legacy_reasoning_store_test.go`、
  `store/topic_comment_moderation_override_test.go`、
  `store/topic_document_create_scope_test.go`、
  `api/topic_model_legacy_pg_test.go`、`api/topic_comment_moderation_pg_test.go`、
  `api/topic_document_create_scope_pg_test.go`；沿用 `lobe_native_conversation_*` 临时库并
  DROP 查残留，不触碰 `lobechat_test_hl`。
- 未实现/延后：TopicComment `WatchEvents` 流式事件与 mention 通知投递、TopicGoal/
  TopicAnalysis ConnectRPC、文档更新/删除本体、真实设备 gateway、hetero importer、LLM
  摘要；无新增 edge/cmd 服务（复用已挂载的 `ConversationService`）。完整映射与门禁见
  [`LOBE-829-delivery-report.md`](./LOBE-829-delivery-report.md)。


## Contacts 关系聚合与 workspace external 收尾（L3 conversation 域 I 收尾，LOBE-818）

- 基线：`2466f136fd2a4405d9f758618c5897960b7c7a5e`；分支
  `refactor/native-layer3-conversation-contact-close-ac`；新增 `ContactService` 10 个 unary RPC
  （`GetContactScopeRole`/`ListAddressBook`/`SearchContacts`/`GetContactRelation`/`ListPeople`/
  `GetContactProfile`/`ResolveAgentShare`/`ListExternalWorkspaces`/`OpenToExternal`/
  `RemoveExternal`）以及 `ContactScopeRole`/`ContactRelation` 枚举、`ContactUserProfile`/
  `ContactAgentProfile`/`ContactWorkspace`/`AddressBookItem`/`ContactSearchResult` 消息；
  `Contact` 增加 additive profile/available 字段，`CreateContactRequest` 增加 `agent_share`。
  Go/Rust/TS 生成物由 `make gen` 重新生成，既有 RPC 保持向后兼容。
- 角色与作用域：workspace scope 先解析 `workspace_members` 活跃成员（`member`/`admin`/
  `owner`/`viewer` 原始角色），否则以本人在该 workspace 的 `user_contacts` 用户行判定
  `external`，两者都不是返回 PermissionDenied。成员看 workspace 外部联系人聚合（含
  `openedToMe`）与共享 Agent；外部联系人只看已配对的活跃成员、看不到 Agent、search 为空、
  请求列表为空；`listExternalWorkspaces` 不依赖当前 scope。
- 外部联系人/邀请：`OpenToExternal` 要求 member 及以上并双向 `ON CONFLICT DO NOTHING`；
  `RemoveExternal` 要求 admin/owner，事务内删除该外部联系人的全部 workspace 配对并取消
  addressed-to 其的 pending workspace 邀请。workspace 邀请（`user_contact_requests.workspace_id`）
  由 addressee 在个人空间通过 id 读取/接受/拒绝/取消，接受时校验 requester 仍为活跃成员、
  addressee 不是成员，并按请求所属 workspace 写入双向联系人；不再受调用方 strict scope
  错误归属。
- 只读聚合：`SearchContacts` 解析 `@handle`/`/a/<slug>`/share id 精确查用户与 link share；
  `GetContactRelation` 输出 self/member/contact/request_sent/request_received/none；
  `ListPeople` 成员返回其他成员 + 已向本人打开的 external，外部联系人返回已配对成员；
  `GetContactProfile` 聚合公开 profile、relation 与 link-shared Agents；
  `ResolveAgentShare` 只解析 `visibility='link'` 且未软删的 Agent；`ListAddressBook` 输出
  基线 ContactItem 聚合（user/agent profile、`available` 按 link 或 card live grant、
  `external`/`openedToMe`、remark）。`Contact`/`ListContacts` 同步附带只读 profile 聚合字段。
- 写语义：`CreateContact` 的 user 条目在 caller 当前 scope 写双向行（调用方保留
  remark/description/phones/metadata，反向行默认值），拒绝 self/重复/workspace 成员目标/
  非成员或 external 调用；agent 条目支持 `agent_share` 或 `agent_id` 传入 link share
  id/slug/粘贴链接解析他人 Agent，拒绝自己的 Agent。`DeleteContact` 对 user 条目删除当前
  scope 双向行（tag assignments 级联），对 agent 条目按 scope 删除共享 workspace 行；
  重复删除已删除 id 幂等返回 deleted=0，存在但跨用户/跨 scope 的行返回 NotFound。
- 真实 PG 测试：`store/contact_relationship_store_test.go` 与
  `api/contact_relationship_api_test.go` 覆盖角色/权限、聚合、搜索/关系/people/profile、
  share 解析、openTo/removeExternal/listExternalWorkspaces、双向 create/delete、workspace
  邀请从个人空间回答及失败路径；复用 `lobe_native_conversation_{store,api}_*` 临时库，
  结束 DROP 并查残留，不触碰 `lobechat_test_hl`，`-p 1`。
- 差异与延后（不在本轮范围）：通知/推送发送、实时好友状态、外部 IM 同步、
  `openContactConversation`、contact card 分享/Channel card 校验与 agent card grant 写入、
  图片上传/对象存储；emoji pack/custom emoji CRUD 已由 LOBE-830 补齐（见 LOBE-830 小节）；
  当前仍延后联系人 workspace RBAC 新体系、统一跨域 TrashService 对联系人/emoji 类型的支持。
  conversation 域 9/9 服务已由 `internal/edge/assembly/runtime.go` 挂载。详见
  [`LOBE-818-delivery-report.md`](./LOBE-818-delivery-report.md)、
  [`store/README.md`](./store/README.md) §16 与 [`api/README.md`](./api/README.md) §17。

## 统一跨域 TrashService 交付（LOBE-824）

- `core/trash.go`：在既有 conversation 5 类 roots 之外新增跨域类型常量
  `agent`、`document`、`file`、`knowledgeBase`，提供 `UnifiedTrashResourceTypes` /
  `NormalizeUnifiedTrashResourceType` 与 `public`/`private` 可见性常量；既有
  `ConversationTrashResourceTypes` / `NormalizeTrashResourceType` 保持 conversation 语义。
- `ports.go`：新增依赖无关的 `TrashDomainPort` / `TrashPortFactory` 与
  `TrashResourceRef`/`TrashRoot`/`TrashChild`、`ErrTrashParentTrashed`/`ErrTrashNotFound`/
  `ErrTrashResourceInvalid`/`ErrTrashPurgeBlocked`。agent、knowledge 等域通过 ports 接入
  统一 service，不反向依赖 conversation 内部包。
- `store/`：`TrashStoreOptions` 增加 `WorkspaceRole`、`SupportedTypes`；`trash_visibility.go`
  提供 `meta.private` 快照回退（live 检查 + 源/项目缺失 fail-closed）、personal/workspace
  `public`/`private`/own 过滤与 owner/admin 管理作用域；`trash_unified.go` 提供跨域 root
  查找/私有集合/子项读取/registry 删除、empty 候选与全局 `ListExpiredTrashRoots` /
  `PruneOrphanTrashRoots`；`ResolveWorkspaceRole` 要求 active workspace member。
- `app/trash_service.go`：统一 `List`/`CountByType`/`Restore`/`Purge`/`Empty`/
  `TrashResources`。无 port 时沿用 conversation 5 类根的原子 legacy 路径；有 port 时跨域
  逐根处理、依赖多轮重试与 `TrashFailure{notFound,permissionDenied,parentTrashed,blocked,
  invalidInput,internal}` 部分失败语义。`app/trash_sweep.go` 提供可注入时钟/limit/时间预算
  的 `TrashSweepWorker.Tick`，不接 River/cron。
- `api/trash_handler.go`：`NewTrashHandler(db, WithTrashPortFactory(...))` 装配跨域端口；
  解析 proto `visibility`、返回 `failures`，并暴露 `SweepWorker(opts...)`。`trash_mapping.go`
  新增 4 类资源枚举与 visibility/failure 映射；`trash_errors.go` 新增 PermissionDenied。
- `edge/assembly/runtime.go` 为实际运行入口挂载 agent + knowledge port（knowledge 可选
  S3 object storage）。既有 `conversation.TrashService` 6 个 RPC 与 conversation 5 类 roots
  行为保持兼容。
- 支持矩阵：**已支持** `topic`/`message`/`thread`/`topicComment`/`topicDocument`、`agent`、
  `document`、`file`、`knowledgeBase`、`channel`/`channelThread`（LOBE-830）；**延后**
  `task`/`widget`/`dashboard`（需补齐各域 CAS/子表与独立权限，见
  `docs/development/native-layer3-unified-trash-report.md`）及 `project`/`goal`/`work`/
  `generation*`/`user_memory`/`agent_skill`/`agent_cron_job` 等。
- 真实 PG 测试：`store/trash_visibility_test.go`（private 快照/半区/owner/admin/member/
  NotFound）、`api/unified_trash_pg_test.go`（三域注册/列表/恢复/purge、跨用户/workspace、
  RBAC、对象与 chunk/镜像文档/global_files/子表清理、部分失败重试、sweep tick、agent
  purge 清理 conversation 子项 registry）、`app/trash_unified_test.go`（部分失败/依赖重试/
  Empty/sweep 排序/预算/失败）。

## EmojiPack CRUD / Channel RBAC+Trash / ChannelOps 分页（LOBE-830）

- 基于主线 `8b89827fbdcf760490088e4784c95f523623efca`，按 LOBE-820 审计 C-5/C-7a 补齐：
  - **EmojiPack**：`contact.proto` 的 `EmojiPackService` 由 5 RPC 扩展为 17 RPC
    （`CreateEmojiPack`/`RenameEmojiPack`/`DeleteEmojiPack`/`UpdateEmojiPackVisibility`/
    `ListAccessibleEmojiPacks`/`CreateCustomEmoji`/`CreateCustomEmojiBatch`/
    `UpdateCustomEmoji`/`DeleteCustomEmoji`/`SaveCustomEmoji`/`ListFavoriteEmojis`/
    `ResolveCustomEmojis`），新增 store 文件 `store/emoji_pack_crud_store.go` 与 core
    规则 `core/emoji_pack.go`。`emoji_packs`/`custom_emojis`/`global_files` 写入仅处理
    元数据行（`files` 引用或显式 hash/type/size/url 写入 `global_files`），不做真实
    图片处理、缩略图或对象存储；favorites 隐式 pack 首次写入/读取时自动创建；pack
    删除与 emoji 删除均为 `removed_at` 软删（favorites pack 受保护），历史 emoji token
    仍可 `ResolveCustomEmojis`；`GetEmojiPack` 支持可选分页与 `url`/`file_type` 元数据。
  - **Channel**：workspace scope 的读取路径统一叠加 active `workspace_members` 围栏
    （`channelBoundarySQL` / sections / credential grants），写路径要求 workspace 角色
    `member/admin/owner`（viewer 拒绝），`AddChannelMember` 的目标用户必须为 active
    workspace 成员；personal scope 语义不变。
  - **统一 Trash**：`TrashResourceType` 新增 `CHANNEL`/`CHANNEL_THREAD`；
    `ChannelStore.SoftDelete`/`SoftDeleteThread` 事务内写 `trash_items`（channel 根 +
    channelThread 子项，含 `meta.private` 快照），`Restore`/`Purge` 清理 registry；
    `wiring/channel_trash_port.go` 实现 LOBE-824 `TrashDomainPort`
    （`Supports(channel|channelThread)`），并在 `edge/assembly/runtime.go` 注入
    `NewChannelTrashPortFactory(db)`；`TrashStore` 私有侧判定与 orphan prune 覆盖
    channel/channelThread。
  - **ChannelOps**：`ListChannelSections` 与 `ListChannelMessageFiles` 追加向后兼容
    `current/page_size` 与 `total`，store 新增 `QuerySectionsPage` /
    `QueryMessageFilesPage`（默认 50、显式 1..100）。`credential_grants.expires_at`
    沿用冻结 schema 语义（once 禁止 expiry、未来时间校验、resolve 过期拒绝、列表默认
    排除过期）；member/agent grant 冻结 schema 无 expiry 列，不新增迁移。
- 真实 PG 测试：`store/emoji_pack_crud_store_test.go`、
  `store/channel_rbac_trash_store_test.go`、`api/emoji_pack_crud_api_test.go`、
  `api/channel_rbac_pagination_api_test.go`、`api/unified_trash_channel_pg_test.go`；
  既有 channel/emoji/trash 测试补 workspace 成员夹具后全部回归通过。
- 详细映射、语义、门禁原始输出与未实现项见
  [`LOBE-830-delivery-report.md`](./LOBE-830-delivery-report.md)。
