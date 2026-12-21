> **历史快照**：本文记录 LOBE-805 交付当时「首批六工具」的真实领域适配器范围；此后 LOBE-808/809/810 已补齐第二、三、四批 Tier 1 真实适配器，LOBE-833 已通过 `internal/edge/assembly` 将 `tools/wiring` 的 36 个 Tier 1 工具接入 `cmd/lobe-core` 的 `Runtime.ToolRegistry()`；当前 integration `tools/wiring` 状态见 `internal/domain/integration/README.md` 与 `internal/domain/integration/tools/README.md`。历史门禁证据与数字保持原样。

# LOBE-805 交付报告：首批 Builtin Tools 真实领域适配器与 Registry 装配

## 基线与提交

- 主线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 基线 HEAD：`6d2a5822be9d8ad0f34bced2b966c527311fdfc8`
  （`📝 docs(integration): record Layer 3 batch 12 integration and gates (LOBE-800)`）
- 行为冻结基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-wiring-r`
- 交付分支：`refactor/native-layer3-integration-tools-wiring-r`
- 实现 commit：`1cc2e1f41253c091b752901ccbe227442e3487f4`
  （`✨ feat(integration): wire real domain adapters for first builtin tools (LOBE-805)`）
- 文档与报告随后以 docs commit 落在同一分支；最终 HEAD 以 `git log -1` 为准。
- 未 push。交付时 `git status --porcelain` 为空。

## 交付范围

### 1. 真实领域/PG 适配器

适配器放在各自限界上下文的 `wiring` 子包，避免 `integration` 直接导入其他域的
`store`/`app`（遵守 `depguard` 跨域边界）：

| Port | 适配器路径 | 复用领域能力 |
| --- | --- | --- |
| `tools.KnowledgeBasePort` | `internal/domain/knowledge/wiring/tool_knowledge_base.go` (`NewKnowledgeBaseAdapter`) | `KnowledgeBaseStore`、`FileStore`/`FileWriteStore`、`DocumentStore`、`DocumentWriteContext`（`CreateDocumentFromInput`/`UpdateDocumentFromInput`）、`KnowledgeBaseAccess`（`AssertKnowledgeBaseBrowsable`、`AssertContentsNotInRestrictedKnowledgeBase`、`RestrictedKnowledgeBaseIDs`、`AssertWorkspaceScopedPermission`）、`KnowledgeBaseSearchService`（`SemanticSearchForChat`/`GetFileContents`） |
| `tools.MemoryPort` | `internal/domain/knowledge/wiring/tool_memory.go` + `tool_memory_write.go` (`NewMemoryAdapter`) | `UserMemoryStore`（`QueryMemories`、`CreateContextMemory`/`CreateActivityMemory`/`CreateIdentityMemory`/`CreatePreferenceMemory`、`FindMemoryDetail`、`UpdateMemory`/`UpdateIdentity`、`DeleteIdentity`）；按 `user_id` 绑定作用域，沿用 store 可见状态/分页/约束 |
| `tools.MessagePort` | `internal/domain/conversation/wiring/tool_message.go` (`NewMessageAdapter`) | `ChannelStore`（`FindByID`/`Query`/`FindMessage`/`QueryMessages`/`CreateMessage`/`UpdateMessage`/`DeleteMessage`、`QueryReactions`/`AddReaction`、`PinMessage`/`UnpinMessage`/`QueryPins`、`CreateThread`/`FindThread`/`QueryThreads`）；沿用活跃成员、作者/owner 权限、thread/pin 状态与归档规则 |
| `tools.TaskPort` | `internal/domain/workspace/wiring/tool_task.go` (`NewTaskAdapter`) | `TaskStore`（含新增可选 `LabelIDs` 过滤与 `FindCommentByID` 辅助）、`TaskLabelStore`、`TaskCommentStore`、`WorkspaceMemberStore`；沿用 workspace/personal、成员/角色、project、可见性、评论作者/管理员规则 |
| `tools.GoalPort` | `internal/domain/workspace/wiring/tool_goal.go` (`NewGoalAdapter`) | `GoalStore.Create`（goal + 根 `problem` 节点 + created 事件）、workspace/personal 作用域与 editor 权限；调用者 agent 可用性校验复用 workspace 作用域规则 |

小范围、向后兼容的领域补充（真实适配器暴露所需）：

- `knowledge/store.DocumentStore.QueryDocuments` 新增可选 `KnowledgeBaseIDs []string` 过滤，便于
  `viewKnowledgeBase` 在 SQL 内分页；既有返回投影与行为不变。
- `workspace/store.TaskStore.TaskListParams` 新增可选 `LabelIDs []string`，实现基线
  “标签/标签组任一匹配”过滤；既有调用不传时行为不变。
- `workspace/store.TaskCommentStore.FindCommentByID` 新增按 comment id 解析可见评论并按
  task 作用域校验的辅助，供 `updateTaskComment`/`deleteTaskComment` 使用。
- `workspace/store.GoalStore` 将 `max_total_cost` 校验由 `> 0` 放宽为非负，允许首批 goal 工具
  传入 `0`（与工具 manifest/基线语义兼容；负值仍拒绝）。
- `tools.KnowledgeFileContent` 新增 additive `content` 字段承载 `readKnowledge` 的限长窗口
  内容，保留原 `preview` 与所有既有字段/动作语义。

### 2. 可复用组合根

新增 `internal/domain/integration/tools/wiring`：

- `NewBuiltinDependencies(db, options...)`：构造五个真实适配器；`db == nil` 返回错误（fail closed）。
- `NewBuiltinTools(db, options...)`：把真实依赖注入既有 `tools.NewBuiltinTools`。
- `NewRegistry(db, options...)`：把真实依赖注入既有 `tools.NewBuiltinRegistry`，注册
  `builtin-goal`、`lobe-calculator`、`lobe-knowledge-base`、`lobe-message`、`lobe-task`、
  `lobe-user-memory` 六个工具；缺任一依赖不注册不可用工具。
- `WithClock(now)`：统一注入各领域 store 时钟。
- `WithKnowledgeEmbedding(provider)`：为知识库向量检索注入 embedding provider；未注入时
  FTS（pg_like）路径仍可用。

### 3. 真实 PG 集成测试

新增 `internal/domain/integration/tools/wiring` 测试：

- `main_test.go` 使用 `internal/domain/integration/internal/pgtest`，临时库名前缀
  `lobe_native_integration_tools_wiring_`，Goose 全量迁移，结束 `DROP DATABASE ... WITH (FORCE)`
  并校验同前缀无残留；不触碰 `lobechat_test_hl`。
- `TestNewRegistryFailClosedAndRegistersSixTools`：nil DB fail closed、六工具注册、calculator
  无领域端口执行。
- `TestKnowledgeBasePortRealPG`：真实 PG 下文件列表/详情、KB 列表/查看、KB 创建/删除、
  文件关联增删、文档创建/更新/读取窗口、FTS 搜索、受限知识库权限、viewer 写拒绝、缺失
  资源 NotFound、重复关联 conflict、参数校验。
- `TestMemoryPortRealPG`：context/activity/identity/preference 创建、搜索与 taxonomy、
  identity 更新（含 metadata 合并）、删除、跨用户隔离 NotFound、缺失 actor 权限拒绝、
  日期/策略/limit/layer 参数校验与错误分类。
- `TestMessagePortRealPG`：消息发送/读取/搜索/编辑、reaction 聚合与重复 conflict、pin/unpin、
  thread 创建/列表/回复与根消息删除级联、非成员/非作者/跨 workspace/平台不匹配/无效时间
  校验、Registry 发起 sendMessage。
- `TestTaskPortRealPG`：任务创建/父子/标签（含标签组过滤）/列表/查看/成员列表、评论增改删
  及非作者拒绝、editTask（字段、模型配置、标签增删、依赖、清空 parent/model）、状态更新、
  删除、viewer/个人作用域/非法参数/缺失父任务/未知标签/重复依赖 conflict。
- `TestGoalPortRealPG`：goal + problem 节点落库、requirement/config 校验、审批门、viewer/
  非成员/跨 workspace agent/缺 agent/空名称/空 criteria/非法 deadline 校验与错误分类。

## 差异与缺口（相对基线/完整目标）

- 未接 `cmd/lobe-core` 装配；未新增 ConnectRPC proto/handler；未接 gateway/外部 Runner/
  真实网络。
- KnowledgeBase 搜索的向量路径依赖注入 embedding provider；默认真实组合保证 FTS 路径。
  文件列表会合并文档表（跳过 `source_type=file` 的镜像文档），文档分页在适配器内按
  `updated_at` 合并排序。
- Memory 搜索使用 `UserMemoryStore` 的词法/过滤能力，未接向量 embedding 与完整
  `timeIntent` 相对日期递归形态；`experience` 层不由首批工具暴露。
- Message 适配器将 `platform`、`attachments`、`embeds`、`botId`、
  `messengerInstallationId` 等路由信息持久化到 `channels.metadata`/`channel_messages.metadata`；
  不调用外部 Discord/Slack/Telegram/企业 IM API，平台连接与真实发送仍属 gateway/外部 Runner。
- Task 的 `model`/`provider` 写入 `tasks.config`（与基线任务模型一致）；成员目录只提供
  user id/nickname/role，未 join 用户邮箱/IM 别名；`TaskListParams.LabelIDs` 为新增可选
  SQL 过滤；评论更新/删除按 comment id 反查 task，复用 store 可见性/管理权限。
- Goal 适配器只创建 goal 聚合与根 `problem` 节点；coordinator 分解、首轮 Work Task 调度与
  `GoalCreateResult.TaskID` 仍由 AgentRuntime/工作流装配负责（当前 `TaskID` 为空）。
- 未实现首批工具 manifest 中本就未列出的动作；未改变既有动作语义。

## 门禁原始输出

完整 PATH：
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH`

```text
$ git rev-parse HEAD
1cc2e1f41253c091b752901ccbe227442e3487f4
$ go test -p 1 -count=1 ./internal/domain/integration/...
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	16.834s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.091s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	22.341s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.014s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	5.222s
$ go vet ./internal/domain/integration/...
$ golangci-lint run ./internal/domain/integration/...
0 issues.
$ go build ./...
$ CGO_ENABLED=0 go build ./...
$ make gen-check
cd proto && buf generate
sqlc generate
ALL_GATES_EXIT=0
```

补充验证（真实 PG 临时库）：

```text
$ go test -p 1 -count=1 ./internal/domain/integration/tools/... ./internal/domain/workspace/store/... ./internal/domain/knowledge/store/...
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.012s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	5.218s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	5.074s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	97.841s

$ go test -p 1 -count=1 ./internal/domain/integration/tools/wiring/... ./internal/domain/knowledge/wiring/...
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	9.983s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	23.744s
```

临时库检查（输出为空）：

```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1;"
(no rows)
```

`make gen-check` 未产生任何 `gen/` 或 `internal/domain/identity/store` 变更；临时库均由
`pgtest.Run` 在退出时 DROP 并校验同前缀无残留，未触碰 `lobechat_test_hl`。

## 工作区状态

- 分支 `refactor/native-layer3-integration-tools-wiring-r`，基线
  `6d2a5822be9d8ad0f34bced2b966c527311fdfc8`。
- 实现提交：`1cc2e1f41253c091b752901ccbe227442e3487f4`。
- 未 push；文档/报告提交后工作区保持干净；无 `lobe_native_*` 临时库残留。
