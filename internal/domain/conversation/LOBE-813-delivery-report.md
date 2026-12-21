# LOBE-813 交付报告 — L3 conversation Topic 收尾：查询缺口与权限守卫

## 基线、分支与提交

- 任务：LOBE-813（父任务 LOBE-593 L3 conversation Topic 收尾）
- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-conversation-topic-closure-y`
- 分支：`refactor/native-layer3-conversation-topic-closure-y`
- 基线：`c00222018c004d63433e8b76f6635ab235ab3723`（主线
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 的 `refactor/native-backend`
  `📝 docs(integration): record Layer 3 batch 13 integration and gates (LOBE-807)`）
- 功能提交：`d1f834efffbf79bd9d936f43d2577f5315a6270a`
  （`✨ feat(conversation): close Topic feed, context guards and goal handoff gaps (LOBE-813)`）
- 交付报告提交：本文件所在文档提交（见 `git log -1`，仅文档）；未 push。
- 证据日志目录：`/home/hardy/Workspace/LobeHub/LOBE-813-evidence/`（01–07 原始输出）。
- 未触碰主线 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`；
  `lobechat_test_hl` 未触碰；本任务 `lobe_native_conversation_*` 临时库无残留
  （并行任务的活动临时库未触碰）。

## 实现摘要

- `proto/lobehub/v1/conversation/conversation.proto`：`ConversationService` 新增
  `QueryTopics` RPC 与 `QueryTopicsRequest` / `QueryTopicsResponse` / `QueryTopicsItem`
  消息；`make gen` 重新生成 Go/Rust/TS 生成物（未手改），`make gen-check` 通过；
  `buf lint` / `buf breaking` 通过。既有 RPC 行为不变。
- store：
  - `topic_feed.go`：`QueryTopicFeed`（`DefaultTopicFeedPageSize=200`、
    `MaxTopicFeedPageSize=500`、`LastMessagePreviewLength=2000`）实现基线
    `TopicModel.queryTopics`：ownership + notShareVisitor + notChannel + visibleParentWhere +
    statuses，`updated_at DESC, id ASC`，`withLastMessage` 相关子查询（最近非空 assistant
    消息，`left(content, 2001)` 后截断 2000 + `…`），`parentVisibility`，`runStartedAt`
    （running operation / metadata.runStartedAt / active live marker），`botCreator` 投影。
  - `topic_queries_extra.go`：新增 `IsPgSearchUnavailable`、`QueryByKeywordLike`
    （pg_like 回退，ILIKE + 多词 AND + 通配符转义，scope/onlyMine/排序与 BM25 一致）、
    `QueryTopicContentIDs`（`topic_documents.document_id` ∪ `messages_files.file_id`）。
  - `topic_goal_handoff.go` + `topic_maintenance_extra.go`：新增
    `BatchMoveTopics` / `BatchMoveTopicsResult`（保留 `BatchMoveToAgent` 兼容签名）；
    同事务锁定绑定到已移动 topic 的非终态 goals，owner/admin 行管理权限
    （`ErrPermissionDenied`），goal owner 目标 agent 可用性与 public goal/private agent
    兼容性，更新 goal agent、清理 stale model override、未完成 goal tasks 跟随目标
    agent 并写入 model 快照、重建 `goal_supervision` 管理会话并记录
    `previousTopicIds`，返回 `moved_goal_ids`。
- app：
  - `TopicReadOptions.AccessGuard` / `TopicAccessGuard` / `TopicContentIDReader` 端口；
    `GetTopicContext` 在找到 topic 后执行 `CanViewTopic`（拒绝按基线返回 Topic not found），
    再收集引用 document/file id 执行 restricted KB 守卫。
  - 新增 `ErrTopicContentForbidden` + `TopicContentForbiddenError`。
- wiring：
  - `conversation/wiring/topic_access.go`：`TopicAccessGuard` 复用
    `identity.PermissionEvaluator` 与成员/RBAC/General Access/协作者授权数据实现
    `canViewTopic`（topic 自身 visibility、agent/agentGroup、虚拟 agent 父组、legacy
    session→agent）；restricted KB 复用 `knowledge/wiring.KnowledgeBaseAccess` 的
    `AssertContentsNotInRestrictedKnowledgeBaseForScope`。
  - `knowledge/wiring/knowledge_base_access.go` 新增 primitive 参数桥接方法
    `AssertContentsNotInRestrictedKnowledgeBaseForScope` 与 `IsForbiddenError`
    （跨域 depguard 只允许 conversation 导入 knowledge 顶层 ports/wiring，不绕过权限）。
- api：
  - `topic_extra_handler.go`：新增 `QueryTopics` handler；`SearchTopics` 在
    `IsPgSearchUnavailable` 时自动回退 `QueryByKeywordLike`；`readService` 注入
    `TopicAccessGuard`。
  - `topic_extra_mapping.go`：`QueryTopicsItem` 映射。
  - `topic_derivation_handler.go`：`BatchMoveTopics` 返回真实 `moved_goal_ids`。
  - `errors.go`：`store.ErrPermissionDenied` / `app.ErrTopicContentForbidden` 映射
    PermissionDenied（保留 caller-safe 文案）。
- 文档：更新 `internal/domain/conversation/README.md`、`api/README.md` §15/§16、
  `store/README.md` §14/§15、`knowledge/wiring/README.md`。

## 基线过程 → 实现状态映射表（逐项对账 LOBE-798 报告）

### 本轮明确范围项

| 基线过程 / 缺口（LOBE-798 报告） | 状态 | 实现 / 差异 |
| --- | --- | --- |
| `queryTopics` / `TopicModel.queryTopics` 的 `withLastMessage` 子查询 | **已实现** | 新增 `QueryTopics` RPC + `TopicStore.QueryTopicFeed`；last non-empty assistant 预览、2000 截断、parentVisibility、runStartedAt、botCreator、statuses/分页；`GetTopics` 既有行为保持不变 |
| `getTopicContext` / `TopicReferenceService.getTopicContext` 的 workspace 资源权限与 restricted KB 守卫 | **已实现** | `conversation/wiring.TopicAccessGuard`：topic visibility + agent/agentGroup `view` 权限（identity PermissionEvaluator + 活跃成员/RBAC/General Access/协作者授权 + 虚拟父组 + legacy session 解析）；restricted KB 复用 knowledge/wiring（`topic_documents` + `messages_files` 引用检查）；拒绝/不存在按基线 `Topic not found`，受限内容 PermissionDenied |
| `searchTopics` / `TopicModel.queryByKeyword` 的可选 `pg_like` 回退 | **已实现（回退路径）** | 基线 topic 搜索本身只有 `pg_search` `@@@`（无 pg_like 回退）；原生保留 BM25 直查，新增 `QueryByKeywordLike`，在 `pg_search` 缺失（SQLSTATE 42883/42704/58P01 或 `@@@` 不可用）时自动回退；ILIKE + 多词 AND + 通配符转义，scope/onlyMine/排序一致 |
| `searchTopics` 的可选 FTS candidate prefilter（`FtsSearchCandidateSource`） | **明确延后** | 基线仅在注入非 `pg_search` FTS provider（如 Elasticsearch 仓储）时启用；conversation 域无该外部仓储端口，未复制 |
| `batchMoveTopics` 的 goal handoff（`moved_goal_ids` 等） | **已实现（核心 handoff）** | 同事务锁定非终态 topic-bound goals；owner/admin 权限、goal owner agent 可用性、public/private 兼容性；更新 goal agent、清 planning/task model override、未完成 tasks 跟随并写 model 快照、重建 `goal_supervision` 管理会话与 `previousTopicIds`；返回 `moved_goal_ids`。差异：未复制 `assertGoalModelRunnable` 模型可用性校验、未写 goal/task 审计事件、无 `settleInFlight` 在途 turn 阻断（本层无 AgentRuntime 状态） |
| `updateTopicModel` 的 `translateLegacyReasoningConfig` per-model legacy key 迁移 | **延后** | 纯映射但依赖 model-bank legacy key 表；本轮未移植，现有 `UpdateModelPin` 行为不变 |
| `cloneTopic`/`forkTopic`/`branchTopicAtMessage` 未复制的 message_translates/tts/queries/query_chunks/chunks | **延后** | 仍只复制 messages/message_plugins（branch 额外 message_groups/messages_files），未复制其余消息子表 |
| `branchTopicAtMessage` group/tool id 哈希口径（sha256 vs 基线 md5） | **保持差异** | 既有实现用 sha256 确定性前缀，未改 |
| `recentTopics` 的 `AgentMigrationRepo.migrateAgentId` after-response 回填 | **延后** | 依赖 AgentRuntime/运行期 migration，非无运行时收尾项 |
| `settleRunningOperation` 的 AgentStateManager（Redis）未持久化标记兜底 | **延后** | 依赖运行态；`settleWaitingForHuman` 维持 router 固定 false |
| `getTopicTranscriptOperation` 的 OIDC active/workspace membership/`AI_MODEL_INVOKE` RBAC 复验与 internal token 路由挂载 | **延后** | 仍只做 DB operation 行校验；认证链由 edge middleware 装配 |
| owned worktree 设备 gateway 执行（cleanup/restore/IPC 结果回传）与 router 级设备/creator/workspace RBAC | **延后** | 依赖设备 gateway/运行态；保持持久化部分 |
| `importHeteroSessions` / `getHeteroSessionImportStatus` | **明确延后** | 依赖 hetero session importer/AgentRuntime 运行时 |
| `topic_analyses` ConnectRPC | **不新增** | 基线无对应 RPC；保持 `app.TopicAnalysisService` + store |
| workspace RBAC / restricted KB 守卫在 conversation 其它 RPC | **部分（本轮限定 GetTopicContext）** | 本轮只在 `GetTopicContext` 叠加守卫；其余读取/写入 RPC 保持既有 scoped-store 行为，避免改动既有 RPC 行为 |
| `GetTopics` 的 `withDetails` / 最新消息活动排序 / agent_operations live marker status rank | **未改动（既有差异）** | 不在本轮“withLastMessage”缺口内；`QueryTopics` 新 RPC 已覆盖管理 feed 的 last message 等 |

## 真实 PG 测试覆盖

全部使用 `lobe_native_conversation_store_*` / `lobe_native_conversation_api_*`
临时库（PG17 + Goose 全量迁移，结束 DROP 并查残留，不触碰 `lobechat_test_hl`，
`-p 1`）：

- `store/topic_closure_store_test.go`
  - `TestTopicFeedLastMessageParentVisibilityAndRunStart`：personal/workspace feed；
    最后非空 assistant（跳过空/tool）、2000 截断与恰好 2000 不截断；parentVisibility
    public/private；channel/visitor/软删/不可见父级排除；botCreator；running operation
    与 metadata.runStartedAt；status 过滤；pageSize 默认/0/2。
  - `TestQueryByKeywordLikeFallbackWithRealPG`：大小写不敏感 title/content、agent/group
    scope、通配符转义、多词同条 AND、boolean-only 拒绝、跨用户隔离。
  - `TestQueryTopicContentIDs`：topic_documents 与 messages_files 合并去重。
  - `TestBatchMoveTopicsGoalHandoffWithRealPG`：goal agent 迁移、planning/task override
    清理、未完成 task 跟随与目标 model 快照、completed task 不动、dedicated executor
    task 不动、终态/已在目标 goal 不动、managerState 管理会话重建与 previousTopicIds。
  - `TestBatchMoveTopicsGoalHandoffWorkspaceGuards`：workspace 普通成员移动他人 goal →
    ErrPermissionDenied；public goal → private agent → ErrInvalidInput；owner 成功。
- `api/topic_closure_handler_pg_test.go`
  - `TestQueryTopicsFeedRPCWithRealPG`：QueryTopics 排序/默认分页/parentVisibility/
    withLastMessage/截断/statuses/pageSize 0/越界/非法状态。
  - `TestGetTopicContextWorkspacePermissionGuardsWithRealPG`：私有 agent topic 对成员
    隐藏、public topic 可见性放行、public agent 成员可读、非成员拒绝、创建者可读。
  - `TestGetTopicContextRestrictedKnowledgeBaseGuardWithRealPG`：restricted document 与
    file 引用均 PermissionDenied；creator 可读。
  - `TestBatchMoveTopicsGoalHandoffRPCWithRealPG`：moved_goal_ids 与 goal agent 更新。
- `api/topic_handler_auth_test.go`：`validTopicRPCCalls` 增加 `QueryTopics` 未认证/
  匿名/nil DB 矩阵。
- 既有 `go test -p 1 -count=1 ./internal/domain/conversation/...` 全量回归通过。

## 门禁原始输出

### 01 `go test -p 1 -count=1 ./internal/domain/conversation/...`
```text
$ go test -p 1 -count=1 ./internal/domain/conversation/...
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	35.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	86.823s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
exit=0
```

### 02 `go vet ./internal/domain/conversation/...`
```text
$ go vet ./internal/domain/conversation/...
exit=0
```

### 03 `golangci-lint run ./internal/domain/conversation/...`
```text
$ golangci-lint run ./internal/domain/conversation/...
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
$ env CGO_ENABLED=0 go build ./...
exit=0
```

### 06 `buf lint` / `buf breaking`
```text
$ bash -c 'cd proto && buf lint && buf breaking --against buf.baseline.bin'
exit=0
```

### 07 `make gen-check`（功能提交后）
```text
$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

### 08 临时库残留检查
```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select datname from pg_database where datname like 'lobe_native_conversation_%' order by 1"
exit=0
```
（无输出 = 本任务 `lobe_native_conversation_*` 临时库无残留；`lobechat_test_hl` 未触碰。
检查时另有并行任务的活动 `lobe_native_*` 临时库，不属于本任务，未删除。）

## 未实现 / 明确延后清单

- hetero session importer：`importHeteroSessions` / `getHeteroSessionImportStatus`。
- 真实设备 worktree gateway/IPC 执行与 router 级设备可操作/creator/workspace RBAC。
- `SettleRunningOperation` 的 AgentStateManager（Redis/runtime）未持久化标记兜底、
  实时推送/Redis 运行态。
- LLM 摘要/自动分析、AgentRuntime 工作流、`agentMigration` after-response 回填。
- FTS candidate prefilter（依赖非 `pg_search` provider 的外部 FTS 仓储/Elasticsearch）。
- `UpdateTopicModel` 的 `translateLegacyReasoningConfig` per-model legacy key 迁移。
- `Clone/Fork/Branch` 的 message_translates/message_tts/message_queries/
  message_query_chunks/message_chunks 复制；branch id 仍用 sha256 前缀（基线 md5）。
- `GetTopicTranscriptOperation` 的 OIDC active / workspace membership /
  `AI_MODEL_INVOKE` RBAC 复验与 internal token edge 路由挂载。
- Goal handoff 的 `assertGoalModelRunnable` 模型可用性校验、goal/task 审计事件、
  在途 planning turn 的 `settleInFlight` 阻断。
- `GetTopicContext` 之外的 conversation RPC 未叠加 workspace RBAC / restricted KB 守卫
  （保持既有 RPC 行为不变）。
- `GetTopics` 的 `withDetails` / 最新消息活动排序 / live marker status rank 未改动。
- `topic_analyses` 无 ConnectRPC（基线无）。

## 交付状态

- 工作区：commit 后干净（`git status --short` 为空）；未 push。
- 基线：`c00222018c004d63433e8b76f6635ab235ab3723`。
- 功能提交：`d1f834efffbf79bd9d936f43d2577f5315a6270a`。
