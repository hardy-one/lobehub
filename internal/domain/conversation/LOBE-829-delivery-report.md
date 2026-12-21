# LOBE-829 交付报告 — Topic 子表 /legacy 迁移与 TopicComment/TopicDocument 收尾

## 基线、工作区与提交

- 任务：LOBE-829（父任务 LOBE-593 L3 conversation Topic 子表 /legacy 迁移与
  TopicComment/TopicDocument 收尾）
- 基线：主线 `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`，分支
  `refactor/native-backend`，HEAD
  `8b89827fbdcf760490088e4784c95f523623efca`
  （`📝 docs(integration): record Layer 3 batch 16 integration and gates (LOBE-828)`）
- 任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-conversation-topic-subtables-al`
- 任务分支：`refactor/native-layer3-conversation-topic-subtables-al`
- 功能提交：`af46a0c1e5fa3a7b27db68f31b36d6a894367020`
  （`✨ feat(conversation): copy topic subtables and close TopicComment/TopicDocument gaps (LOBE-829)`）
- 交付报告提交：本文件所在文档提交（见 `git log -1`）；未 push。
- 审计依据：`docs/development/native-layer3-completion-audit.md` C-2/C-6；
  `internal/domain/conversation/LOBE-813-delivery-report.md` 未实现清单；
  `internal/domain/conversation/{README.md,api/README.md,store/README.md}`。
- 证据日志目录：`/home/hardy/Workspace/LobeHub/LOBE-829-evidence/`（01–10 原始输出）。
- 未修改主线 worktree；未触碰 `lobechat_test_hl`；本任务临时库由 `TestMain` 全部 DROP，
  无 `lobe_native_*` 残留。

---

## 1. 基线映射盘点

### 1.1 Topic / Message 子表与 Baseline 复制语义

| 表                            | 冻结 schema（`db/schema.sql`）                                                                                                                                                                           | 基线复制语义                                                                                                                                     | 原生实现 / 状态                                                                                                                                                                                     |
| ----------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `public.message_translates`   | `:3429-3440`：`id` PK（=message id）、`content`、`from`、`to`、`user_id`、`client_id`、`workspace_id`；唯一 `(client_id,user_id)` `:13321-13324`                                                         | `copyMessagesInDatabase.ts:317` 1:1 跟随 message：`id=new message id`、`clientId=null`、`userId/workspaceId` 改为目标作用域，内容 / 语言原样保留 | `topic_branch_child_tables.go:copyMessageChildTablesV2Tx` 同语义；Clone/Fork/Branch 共用；`topic_subtable_copy_store_test.go` 验证 `client_id NULL`、目标 user/workspace（含 workspace 跨成员源行） |
| `public.message_tts`          | `:3444-3455`：`id` PK、`content_md5`、`file_id`、`voice`、`user_id`、`client_id`、`workspace_id`；唯一 `(client_id,user_id)` `:13342-13345`                                                              | `:318` 1:1 跟随 message，`clientId=null`，引用 `file_id` 保持指向已有文件行                                                                      | 同语义；`topic_subtable_copy_store_test.go` 验证 `content_md5`/`file_id`/`voice` 与目标作用域                                                                                                       |
| `public.message_queries`      | `:3402-3411`：`id uuid` PK、`message_id`、`rewrite_query`、`user_query`、`embeddings_id`、`user_id`、`client_id`、`workspace_id`；唯一 `(client_id,user_id)` `:13258-13261`；`embeddings_id` FK `:21050` | `:323-330` 以 \`md5 (newMessageId                                                                                                                |                                                                                                                                                                                                     | source.id::text)::uuid`重映射`id`，`clientId=null`，引用 `embeddings\_id\` 保持                                   | 同语义（SQL \`md5 (map.new\_id                                                                                               |                       | source.id::text)::uuid`）；测试用 Go `md5`校验新 query UUID 与`message\_query\_chunks\` 一致       |
| `public.message_query_chunks` | `:3418-3425`：`id`（=message id）、`query_id uuid`、`chunk_id uuid`、`similarity`、`user_id`、`workspace_id`；PK `(chunk_id,id,query_id)` `:7373-7377`；`query_id` FK `:21098`                           | `:331-337` `id=newMessageId`、\`query\_id=md5(newMessageId                                                                                       |                                                                                                                                                                                                     | source.query\_id::text)::uuid`、`chunk\_id/similarity` 保留，`userId/workspaceId\` 改为目标作用域                 | 同语义；测试验证 `id=new msg`、\`query\_id=md5(new                                                                           |                       | source)\`、目标作用域                                                                              |
| `public.message_chunks`       | `:3346-3351`：`message_id`、`chunk_id`、`user_id`、`workspace_id`；PK `(chunk_id,message_id)` `:7341-7345`                                                                                               | `:338` 跟随 message，`chunk_id` 稳定引用已有 chunk 行                                                                                            | 同语义                                                                                                                                                                                              |
| `public.messages_files`       | `:3503-3508`：`file_id`、`message_id`、`user_id`、`workspace_id`；PK `(file_id,message_id)` `:7101-7105`                                                                                                 | `:326` 跟随 message（branch 的 `copyMessagesInDatabase`）；基线 `duplicateTopic` 未复制                                                          | 原生 Clone/Fork/Branch 统一复制；保留已有 `file_id` 引用；workspace 模式仅按 `workspace_id` 过滤源行                                                                                                |
| `public.message_groups`       | `:3358-3375`：`id varchar(255)` PK、`topic_id`、`parent_group_id`、`parent_message_id`、`content/editor_data/metadata` 等                                                                                | `copyMessagesInDatabase.ts` 以 `mg_`+\`substr(md5(newTopicId                                                                                     |                                                                                                                                                                                                     | sourceGroupId),1,20)` 生成 group id，`parent\_message\_id` 在消息插入后回填；`branchTopicAtMessage\` 删除未引用组 | Branch 已使用 `mg_`+20 位 md5、`toolu_`+24 位 md5（LOBE-823 已对齐，本任务移除残留未用 sha256 `hashPrefix` 并保留 md5 测试） |
| Branch 工具 id                | 工具 payload `tools[].id` / `message_plugins.tool_call_id`                                                                                                                                               | `copyMessagesInDatabase.ts:117` \`'toolu\_'                                                                                                      |                                                                                                                                                                                                     | substr(md5(newMessageId                                                                                           |                                                                                                                              | sourceToolId),1,24)\` | `topic_branch.go:deterministicToolID` 使用 `toolu_`+24 位 md5；`message_branch_store_test.go` 断言 |

**作用域语义**：基线 `childScope = buildWorkspaceWhere({userId, workspaceId}, childTable)`：
personal 模式 `user_id=userId AND workspace_id IS NULL`；workspace 模式仅
`workspace_id=workspaceId`（跨成员子行随 topic 一起复制）。原生
`messageChildScopeSQL` 修正为相同语义（此前只按 `user_id` 过滤，会漏掉 workspace 内其他
成员创建的 translate/tts/query/chunk/file 行）。

### 1.2 `UpdateTopicModel` legacy reasoning 规则

| 基线                                                                                                                                                                                                                                                                                                  | 原生实现                                                                                                                                                                                                                                                                                                                         |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `packages/database/src/models/topic/update.ts:81,287-309` `updateModelPin` + `withCurrentReasoningPin`：行锁读旧 metadata、丢弃旧 `reasoningConfig`、对输入 metadata 调用 `translateLegacyReasoningConfig(pin, {model, provider})`、再合并 effort/speed                                               | `topic_maintenance_extra.go:UpdateModelPin` 保持行锁 / 丢弃旧 pin / 合并 effort；新增对 `input.ReasoningRaw` 的迁移                                                                                                                                                                                                              |
| `packages/model-bank/src/types/legacyReasoningEffort.ts:189`：per-model key 由 `LEGACY_CARD_EFFORT_KEYS[provider/model]`（或唯一 bare id）决定；模型 key 的值优先且移到 `reasoningEffort`；无已知模型时单一 legacy key 迁移；冲突丢弃 legacy 并保留 generic `reasoningEffort`；无 legacy key 原样返回 | 复用 `internal/domain/model/core/reasoning_rules.go` 已移植的同一规则（248 条 `LEGACY_CARD_EFFORT_KEYS` 与 TS 逐项比对 0 差异），经 `internal/domain/model/reasoning.go` 顶层跨域入口暴露；`model/core` 单测 + conversation store/API PG 测试覆盖迁移、冲突、generic 保留、无 legacy 透传、幂等与省略 reasoningConfig 丢弃旧 pin |

### 1.3 TopicComment / TopicDocument 基线语义

| 基线对象                             | 基线语义                                                                                                                                                                                                                                                                                                                                 | 原生实现 / 状态                                                                                                                                                                                                                                                                                                                                                                            |
| ------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| TopicComment 创建 / 读取 / 更新      | `apps/server/src/routers/lambda/topicComment.ts`；`packages/database/src/models/topicComment.ts` `createWithMentions`/`update`/`findById`/`listThreads`/`listReplies`/`summary`；workspace-only、幂等 clientId、单层回复、锚定 preview、active workspace member mentions                                                                 | `TopicCommentStore`/`TopicCommentService`/`TopicCommentHandler` 已实现；README §8 记录                                                                                                                                                                                                                                                                                                     |
| TopicComment 删除 / 审核删除         | `topicComment.ts:482-537`：`TOPIC_COMMENT_DELETE` `:all`/`:owner`；作者走混合删除（有回复墓碑、无回复硬删 + GC），`:all` 且非作者走 `moderateRemove` 返回 `{comment, mode:'moderated'}`；模型 `moderateRemove` `:711` 排除本人并写 30 天窗口不改 `updated_at`                                                                            | `DeleteTopicComment` 现调用 `DeleteWithPermissions`：作者路径不变（`HARD`/`SOFT`），持有 `topic_comment:delete:all` 时对他人 active 评论调用 `ModerateRemove` 并返回 `TOPIC_COMMENT_DELETE_MODE_MODERATED` + 可空 `comment`；新增 `ModerateRemoveTopicComment` RPC 直接挂载 `ModerateRemove`（无权限 PermissionDenied；本人 / 缺失 / 已审核 NotFound）；`trash_items` 注册与窗口保持原实现 |
| TopicComment 恢复                    | `topicComment.ts:606`：仅 `TOPIC_COMMENT_RESTORE:all` 且 30 天窗口内可恢复；过期 `BAD_REQUEST`；恢复不改 `updated_at`                                                                                                                                                                                                                    | `RestoreTopicComment` 经 `RestoreModeratedWithOverride`：`topic_comment:restore:all` 可恢复任何人审核的评论，同时保留 “记录 moderator 本人可恢复” 的既有行为；过期返回固定 InvalidArgument；无权限 / 未审核 NotFound                                                                                                                                                                       |
| TopicComment RBAC 来源               | `getWorkspaceScopedPermissionMatches`：active workspace membership + 内置角色权限矩阵 + 全局 DB 授权，action `topic_comment:{delete,restore}` + `:all`                                                                                                                                                                                   | `conversation/wiring.TopicCommentPermissionGuard` 复用 `identity.ResolveWorkspacePermissionCodes` 与同一成员 /`rbac_*` 查询；无权限或非成员 fail-closed                                                                                                                                                                                                                                    |
| TopicDocument 关联 / 列表 / 反向查询 | `packages/database/src/models/topicDocument.ts` `associate`/`disassociate`/`findByTopicId`/`findByDocumentId`；join `documents` 可见性 + `is_deleted IS NOT TRUE` + `documentMatchesAccessScope`                                                                                                                                         | `TopicDocumentStore`/`TopicDocumentService`/`TopicDocumentHandler` 已实现；`ListTopicDocuments` 新增稳定 keyset 分页（`associated_at DESC, document_id ASC`，默认 50 / 上限 200，返回 `total` 与 `next_cursor`）；`FindByTopicID` 保留全量兼容                                                                                                                                             |
| TopicDocument 去重创建               | `TopicDocumentModel.findVerbatimTwin`（`:169`）：同 topic、title、content、等价 file type（`documentFileTypesOfKind`，`:50`）；`notebook.ts:72-117` 先查 twin 再创建文档并 associate，命中返回现有行                                                                                                                                     | `TopicDocumentStore.FindVerbatimTwin` + `Create` + `CreateTopicDocument` RPC：事务内锁 topic、查 twin、命中返回 `is_duplicate=true`；未命中插入 `documents`（`docs_<16>`、UTF-16 char count /baseline line count、visibility public、默认 source=notebook/sourceType=api）并写 junction；`documents`/`topic_documents` 同步事务                                                            |
| TopicDocument agentShare 作用域      | `packages/database/src/utils/documentVisibility.ts` + `packages/types/src/document/access.ts` + `packages/database/src/models/topicDocument.ts`：ordinary 排除 `metadata ? 'agentShare'`；agentShare 精确匹配 `metadata.agentShare.{shareId,visitorUserId,topicId}`；`DocumentModel` 创建时剥离调用方 provenance 并写入服务端 provenance | `TopicDocumentStoreOptions.AccessScope` 支持 ordinary/agentShare；agentShare 精确匹配 metadata 并锁定 visitor topic（允许 `sender_id IS NOT NULL` 父 topic）；`Create` 剥离伪造 `agentShare` 并按 scope 写入服务端 provenance；API 从 `ActorContext.SpendOrigin().AgentShare` + 请求 topicId 派生，请求体不可伪造；`ListDocumentTopics` 以可选 `topic_id` 绑定作用域                       |

---

## 2. 实现范围与文件

- **Proto**：`proto/lobehub/v1/conversation/conversation.proto`：
  - `ModerateRemoveTopicComment` RPC + `ModerateRemoveTopicCommentRequest/Response`；
  - `TOPIC_COMMENT_DELETE_MODE_MODERATED = 3`、`DeleteTopicCommentResponse.comment`；
  - `CreateTopicDocument` RPC + `CreateTopicDocumentRequest/Response`；
  - `ListTopicDocumentsRequest` 增加 `cursor/limit`，Response 增加 `next_cursor`；
  - `ListDocumentTopicsRequest` 增加可选 `topic_id`。
  - 全部由 `make gen` 重新生成 Go/Rust/TS（`gen/go`、`gen/rust`、`gen/ts`），未手改；
    `buf lint` / `buf breaking --against buf.baseline.bin` 通过；既有字段 / RPC 向后兼容。
- **Topic 子表复制 / 分支哈希**：
  - `internal/domain/conversation/store/topic_branch_child_tables.go`：修正
    `messageChildScopeSQL`（baseline workspace/personal 语义），覆盖
    `messages_files`/`message_translates`/`message_tts`/`message_queries`/
    `message_query_chunks`/`message_chunks`，query/query-chunk UUID 重映射；
  - `internal/domain/conversation/store/topic_duplicate.go`：Clone/Fork 调用同一复制原语；
  - `internal/domain/conversation/store/topic_branch.go`：保留 md5 group/tool 前缀，移除
    未使用的 sha256 `hashPrefix`。
- **legacy reasoning**：
  - `internal/domain/model/reasoning.go`：顶层跨域入口
    `TranslateLegacyReasoningConfig`（委托 `model/core`）；
  - `internal/domain/conversation/store/topic_maintenance_extra.go`：`UpdateModelPin`
    在写入前迁移。
- **TopicComment**：
  - `internal/domain/conversation/wiring/workspace_permissions.go`：共享
    membership/permission-code 加载 + `TopicCommentPermissionGuard`（
    `topic_comment:delete:all` / `topic_comment:restore:all`）；
  - `internal/domain/conversation/wiring/topic_access.go`：复用共享加载函数；
  - `internal/domain/conversation/store/topic_comment_store.go`、
    `topic_comment_trash.go`：`RestoreModeratedWithOverride`（保留默认 moderator 谓词）；
  - `internal/domain/conversation/app/topic_comment_{ports,service}.go`：
    `TopicCommentPermissions`、`DeleteWithPermissions`、`ModerateRemove`、`RestoreModerated`；
  - `internal/domain/conversation/api/topic_comment_{handler,mapping,errors}.go`：
    `ModerateRemoveTopicComment`、删除响应 `MODERATED`、错误映射与 personal scope 校验。
- **TopicDocument**：
  - `internal/domain/conversation/store/topic_document_store.go`：`AccessScope`、agentShare
    文档 /visitor-topic 围栏、`ListByTopic` keyset 分页与 `total`、scope topic 约束、trash
    查询共用 access scope；
  - `internal/domain/conversation/store/topic_document_create.go`：
    `FindVerbatimTwin`、`Create`、UTF-16 统计、metadata provenance 清洗 / 写入；
  - `internal/domain/conversation/app/topic_document_{ports,service}.go`：
    新仓储端口、Create/FindVerbatimTwin/ListByTopicPage 校验；
  - `internal/domain/conversation/api/topic_document_handler.go`：`CreateTopicDocument`、
    分页、从 `ActorContext.SpendOrigin.AgentShare` 派生 agentShare 作用域。
- **文档**：更新 `internal/domain/conversation/README.md`、
  `internal/domain/conversation/api/README.md`、
  `internal/domain/conversation/store/README.md`（含 LOBE-829 章节与 §14.1/§14.3 映射）。

---

## 3. 真实 PG / API 测试覆盖

全部使用 `lobe_native_conversation_{store,api}_*` 临时库（PostgreSQL 17 + Goose 全量迁移；
`TestMain` 结束 DROP 并检查残留；不触碰 `lobechat_test_hl`；`-p 1`）。

### 3.1 新增测试

- `internal/domain/conversation/store/topic_subtable_copy_store_test.go`
  - `TestDuplicateAndBranchCopyMessageSubtables`：Clone/Fork/Branch 复制六个消息子表；
    workspace 模式复制其他成员子行、过滤 personal/NULL workspace 源行；personal 模式过滤
    workspace 行；query UUID 与 query\_chunk.query\_id 重映射；Clone 全量 / Fork 前缀 / Branch
    祖先链；源行不变；个人 topic 保留个人子表（group/tool md5 分支 id 由既有
    `message_branch_store_test.go` 继续回归）。
- `internal/domain/conversation/store/topic_legacy_reasoning_store_test.go`
  - `TestUpdateModelPinMigratesLegacyReasoningKeys`：per-model key 优先、单 key、冲突、
    generic 保留、无 legacy 透传、幂等、省略 reasoningConfig 丢弃旧 pin。
- `internal/domain/conversation/store/topic_comment_moderation_override_test.go`
  - `TestTopicCommentStoreModerationOverride`：moderator 恢复、override true/false、过期
    窗口、moderated 读取谓词。
- `internal/domain/conversation/store/topic_document_create_scope_test.go`
  - `TestTopicDocumentStoreCreateTwinPaginationAndAgentShareScope`：twin 等价 / 区分 kind、
    去重复用、UTF-16 统计、metadata 清洗、keyset 分页 /total/ 同时间 tie-break、非法游标 /
    limit、agentShare share/visitor/topic 精确隔离与创建 provenance、反向查询。
- `internal/domain/conversation/api/topic_model_legacy_pg_test.go`
  - `TestUpdateTopicModelMigratesLegacyReasoningKeysAPI`：RPC 端 per-model 迁移与幂等。
- `internal/domain/conversation/api/topic_comment_moderation_pg_test.go`
  - `TestTopicCommentModerationRBACAndRestore`：无权限 PermissionDenied、全局 RBAC
    delete:all 成功、自审 / 重复 / 缺失 NotFound、trash 注册 /`updated_at` 不变、
    `DeleteTopicComment` owner 审核分支、普通成员删除他人 NotFound、作者 HARD、owner
    restore:all 恢复他人审核、记录 moderator 恢复、过期拒绝。
- `internal/domain/conversation/api/topic_document_create_scope_pg_test.go`
  - `TestTopicDocumentCreateDedupePaginationAndAgentShareScope`：API 去重创建、note/plan
    区分、UTF-16 统计 /provenance 清洗、分页游标 / 总数 / 类型过滤 / 非法游标、Agent Share actor
    （`SpendOrigin.AgentShare` + topicId）作用域隔离与共享创建 provenance、
    `ListDocumentTopics` topicId 绑定。

### 3.2 回归覆盖

- 既有 `go test -p 1 -count=1 ./internal/domain/conversation/...` 全量通过
  （`api`/`app`/`core`/`store`；含既有 TopicComment/TopicDocument 分页、审核、可见性、
  级联与 TopicClone/Fork/Branch 测试）。
- `api/topic_comment_handler_auth_test.go` 扩展至新 RPC（`ModerateRemoveTopicComment`、
  `CreateTopicDocument`）的未认证 / 匿名矩阵与空参数、分页 limit/cursor 校验。
- 应用层单元测试覆盖权限分支、`DeleteWithPermissions`、`RestoreModerated` 传参、
  `TopicDocumentService` 默认值 / 分页 / 错误传播。

---

## 4. 门禁原始输出

工具 PATH：
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin`

### 01 `go test -p 1 -count=1 ./internal/domain/conversation/...`

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	57.385s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.010s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	67.331s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
exit=0
```

### 02 `go vet`

```text
$ go vet ./internal/domain/conversation/... ./internal/domain/model/...
exit=0
```

### 03 `golangci-lint run`

```text
$ golangci-lint run ./internal/domain/conversation/... ./internal/domain/model/...
0 issues.
exit=0
```

### 04 `go build ./...`

```text
$ go build ./...
exit=0
```

### 05 `CGO_ENABLED=0 go build ./...`

```text
$ CGO_ENABLED=0 go build ./...
exit=0
```

### 06 `cd proto && buf lint && buf breaking --against buf.baseline.bin`

```text
$ cd proto && buf lint && buf breaking --against buf.baseline.bin
exit=0
```

### 07 `make gen-check`（功能提交后的干净树）

```text
$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

### 08 聚焦 LOBE-829 测试（`-v`）

```text
$ go test -p 1 -count=1 -v ./internal/domain/conversation/store ./internal/domain/conversation/api -run '<LOBE-829 tests>'
[conversation store test] created temporary database lobe_native_conversation_store_541521_ce638a65_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
[conversation store test] applied all Goose migrations to lobe_native_conversation_store_541521_ce638a65_main
=== RUN   TestTopicCommentStoreModerationOverride
--- PASS: TestTopicCommentStoreModerationOverride (0.51s)
=== RUN   TestTopicDocumentStoreCreateTwinPaginationAndAgentShareScope
--- PASS: TestTopicDocumentStoreCreateTwinPaginationAndAgentShareScope (0.49s)
=== RUN   TestUpdateModelPinMigratesLegacyReasoningKeys
--- PASS: TestUpdateModelPinMigratesLegacyReasoningKeys (0.43s)
=== RUN   TestDuplicateAndBranchCopyMessageSubtables
--- PASS: TestDuplicateAndBranchCopyMessageSubtables (0.50s)
PASS
[conversation store test] dropped temporary database lobe_native_conversation_store_541521_ce638a65_main
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	3.935s
[conversation api test] created temporary database lobe_native_conversation_api_541608_3c468d18_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
[conversation api test] applied all Goose migrations to lobe_native_conversation_api_541608_3c468d18_main
=== RUN   TestTopicCommentModerationRBACAndRestore
--- PASS: TestTopicCommentModerationRBACAndRestore (0.61s)
=== RUN   TestTopicDocumentCreateDedupePaginationAndAgentShareScope
--- PASS: TestTopicDocumentCreateDedupePaginationAndAgentShareScope (0.53s)
=== RUN   TestUpdateTopicModelMigratesLegacyReasoningKeysAPI
--- PASS: TestUpdateTopicModelMigratesLegacyReasoningKeysAPI (0.45s)
PASS
[conversation api test] dropped temporary database lobe_native_conversation_api_541608_3c468d18_main
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	5.548s
exit=0
```

### 09 临时库残留检查

```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select datname from pg_database where datname like 'lobe_native_%' order by 1"
（无输出）
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select count(*) from pg_database where datname='lobechat_test_hl'"
1
```

### 10 工作区状态

- 功能提交后 `git status --short` 为空（交付报告提交后再次确认）。
- 未 push；主线 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 未写。

---

## 5. 未实现 / 明确延后

- 通知投递：TopicComment mention 通知、moderation 通知、`WatchEvents` 实时流式事件与
  “mentions of me” 查询（任务明确不在本轮）。
- LLM 摘要 / 自动分析、AgentRuntime / 工作流、hetero session importer、真实设备 worktree
  gateway/IPC 执行（任务明确不在本轮）。
- TopicDocument 更新 / 删除本体与文档历史 / 锁 / 分享（由 knowledge/Notebook 服务承担）；
  `ListDocumentTopics` 仍为全量 topic id 列表（文档主列表 `ListTopicDocuments` 已分页）。
- `GetTopicComment` 仍保持既有可见性行为：owner/`restore:all` 不额外包含他人 moderated
  行（保留现有 moderator 行为；`ModerateRemoveTopicComment` 返回被审核行与过期时间）。
- edge/`cmd/lobe-core` 新增服务 / 路由装配不在本任务；新增 RPC 复用既有
  `ConversationService` 挂载。

## 6. 交付状态

- 工作区：最终提交后干净（`git status --short` 为空）；未 push。
- 基线：`8b89827fbdcf760490088e4784c95f523623efca`。
- 功能提交：`af46a0c1e5fa3a7b27db68f31b36d6a894367020`。
