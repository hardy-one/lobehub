# L3 conversation 域 D：TopicComment + TopicDocument 交付报告（LOBE-755）

## 1. 基线与提交

- 主线基线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`，分支
  `refactor/native-backend`，启动基线 HEAD
  `321af90f25b8e93e7a64a8478eba362706484077`（`🔀 merge(integration): integrate Layer 3 integration plugin skill C (LOBE-750)`）。
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-conversation-comment-doc`，
  分支 `refactor/native-layer3-conversation-comment-doc`，从上述基线创建。
- 交付代码 commit：
  `77c1dd8ca0d3e4c6a041bc7290bbb11df1bbea60` — `✨ feat(conversation): add TopicComment and TopicDocument PG stores and APIs (LOBE-755)`。
- 未 push；本任务未直接改动 `/home/hardy/Workspace/LobeHub/lobehub` 基线 checkout。

## 2. 范围与实现摘要

在 `internal/domain/conversation` 既有分层内新增 TopicComment 与 TopicDocument 粗粒度能力：

- **proto**：`proto/lobehub/v1/conversation/conversation.proto` 的 `ConversationService`
  追加 8 个 TopicComment RPC（`GetTopicComment`、`ListTopicCommentThreads`、
  `ListTopicCommentReplies`、`CreateTopicComment`、`UpdateTopicComment`、
  `DeleteTopicComment`、`RestoreTopicComment`、`GetTopicCommentSummary`）与 5 个
  TopicDocument RPC（`AssociateTopicDocument`、`DisassociateTopicDocument`、
  `GetTopicDocument`、`ListTopicDocuments`、`ListDocumentTopics`），及相应消息/枚举；
  `gen/go`、`gen/rust`、`gen/ts` 生成物一并提交。
- **core**：`core/topic_comment.go`（content/clientId trim 与长度、editorData 128 KiB、
  surrogate-safe 200 UTF-16 截断、锚定摘录、mention 树提取）、
  `core/topic_document.go`（基线文件类型等价集）。
- **store**：`store/topic_comment_{records,scope,store,query}.go`（
  `public.topic_comments` + `public.topic_comment_mentions` 真实 PG；
  `tcm_<12>` id、workspace-only + topic visibility/live/visitor fence、幂等
  `(topic_id, author_user_id, client_id)`、单层回复/消息锚点、author-only 更新与混合删除
  （墓碑/GC）、30 天审核窗口与 moderator-only 恢复、稳定 keyset 分页与 summary）；
  `store/topic_document_store.go`（`public.topic_documents` junction + 联合 `public.documents`
  可见性/软删/`agentShare` 排除、幂等挂载、排序与文件类型等价过滤、反向 topic 列表、
  解挂/批量删除与 FK 级联）。
- **app**：`app/topic_comment_{ports,service}.go`、`app/topic_document_{ports,service}.go`
  做输入校验、mention 抽取、分页上限与 Repository 端口编排。
- **api**：`api/topic_comment_{handler,mapping,errors}.go`、
  `api/topic_document_{handler,mapping,errors}.go` 与组合
  `api/conversation_handler.go`；`ConversationService` 现挂载 65 个 RPC（既有 52 个
  行为不变）；错误全部映射为固定安全文案，不转发 SQL/绑定值/驱动消息；审核评论
  content/editorData 在 DTO 抹空且 proto 不暴露 `moderated_by_user_id`。
- **文档**：更新 `internal/domain/conversation/README.md`、`store/README.md` §8、
  `api/README.md` §9，记录 schema/基线 file:line、scope/错误语义、测试矩阵与缺口。

## 3. 门禁命令与原始输出

以下命令均在交付 worktree 内执行，退出码 0：

### 3.1 `go test -p 1 -count=1 ./internal/domain/conversation/...`

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	22.551s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	47.946s
```

新增真实 PG 覆盖（临时库 `lobe_native_conversation_store_*` / `lobe_native_conversation_api_*`，
TESTMAIN 结束 DROP 并检查残留，不触碰 `lobechat_test_hl`，`-p 1`）：

- `store/topic_comment_store_test.go`：CRUD/幂等/mention diff/锚定 preview/回复校验/
  scope 隔离/分页/汇总/墓碑与 GC/审核恢复/级联。
- `store/topic_document_store_test.go`：personal/workspace 挂载、幂等、文档与 topic
  scope/visibility/agentShare/trashed 过滤、排序与类型等价过滤、反向查询、解挂与级联。
- `api/topic_comment_handler_auth_test.go`、`api/topic_comment_handler_pg_test.go`：
  13 新 RPC auth/参数矩阵；评论 API 全链路、跨 scope、审核抹空/恢复、级联。
- `api/topic_document_handler_pg_test.go`：文档关联/列表/过滤/解挂/隔离/级联 API 全链路。
- `app/topic_document_service_test.go`、`core/topic_comment_test.go`：服务校验/mention/
  分页与纯规则单测。

### 3.2 `go vet ./internal/domain/conversation/...`

```text
（无输出，exit 0）
```

### 3.3 `golangci-lint run ./internal/domain/conversation/...`

```text
0 issues.
```

### 3.4 `go build ./...`

```text
（无输出，exit 0）
```

### 3.5 `CGO_ENABLED=0 go build ./...`

```text
（无输出，exit 0）
```

### 3.6 `make gen-check`（提交后工作区干净状态下）

```text
cd proto && buf generate
sqlc generate
```

exit 0；`gen/` 与 `internal/domain/identity/store` 无 diff/untracked 文件。

### 3.7 临时数据库残留检查

```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_conversation_%' ORDER BY 1"
（无输出）
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT count(*) FROM pg_database WHERE datname = 'lobechat_test_hl'"
1
```

无 `lobe_native_conversation_*` 临时库残留；`lobechat_test_hl` 未被删除或修改。

## 4. 基线与 schema 映射

- `public.topic_comments`：`db/schema.sql:4849-4871`；唯一
  `(topic_id, author_user_id, client_id)` `:15132-15135`；索引 `:15097-15156`；FK
  `:22630-22698`；基线 `packages/database/src/models/topicComment.ts`、
  `packages/database/src/schemas/topicComment.ts`、`apps/server/src/routers/lambda/topicComment.ts`。
- `public.topic_comment_mentions`：`db/schema.sql:4836-4844`；唯一
  `(comment_id, mentioned_user_id)` `:15076-15079`；FK `:22630-22650`。
- `public.topic_documents`：`db/schema.sql:4877-4884`；PK `(document_id, topic_id)`
  `:7997-8001`；索引 `:15160-15184`；FK `:22702-22730`。
- `public.documents` 只读投影：`db/schema.sql:2288-2316`；基线
  `packages/database/src/models/topicDocument.ts`、`apps/server/src/routers/lambda/notebook.ts`、
  `utils/workspace.ts`、`utils/documentVisibility.ts`、`packages/const/src/agentDocument.ts`。

完整 RPC/字段/语义映射见 `internal/domain/conversation/store/README.md` §8 与
`internal/domain/conversation/api/README.md` §9。

## 5. 差异与缺口

- **RBAC/owner 权限**：workspace 成员/RBAC 校验未接入；API 删除严格 author-only，未接
  owner 审核删除入口（`TopicCommentStore.ModerateRemove` 已实现但未挂 RPC）；
  `RestoreTopicComment` 采用“仅记录 moderator 本人可恢复”的保守规则替代基线
  restore 权限范围。
- **锚定摘录**：`anchor_preview.excerpt` 直接取锚定 message content 并做 200 UTF-16
  surrogate-safe 截断，未复制基线 assistant conversation-flow 最终可见文本语义选择。
- **mention**：已提取 `editorData` member mention、校验 active workspace_members 并维护
  `topic_comment_mentions`（创建/更新 diff/墓碑清空/级联），但 mention 通知投递与
  “mentions of me” 查询 RPC 不在本轮范围。
- **TopicDocument**：只读 `documents` 投影，未实现文档创建/更新/删除本体、
  `findVerbatimTwin` 去重创建、`agentShare` 访问作用域（shareId/visitorUserId/topicId）
  与文档列表分页（与基线 notebook.listDocuments 一致返回全量）。
- **不在范围**：TrashService 回收站编排、TopicAnalysis/TopicGoal/Workflow、实时编辑锁、
  edge 路由/中间件（含 `WatchEvents` 流式事件）、cmd/lobe-core 装配、push。
- **生成物范围**：仅重生成 `proto/lobehub/v1/conversation/conversation.proto` 对应的
  Go/Rust/TS 产物；未触碰其他域。
