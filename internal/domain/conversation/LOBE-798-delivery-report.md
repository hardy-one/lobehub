# LOBE-798 交付报告 — L3 conversation Topic 剩余 RPC 与 TopicAnalysis 持久化

## 基线、分支与提交

- 任务：LOBE-798（父任务 LOBE-593 L3 conversation）
- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-conversation-topic-m`
- 分支：`refactor/native-layer3-conversation-topic-m`
- 基线：`b1258adbb883ad7c4c02cef0f00a926326dab012`（`refactor/native-backend`
  `📝 docs(integration): record Layer 3 batch 11 integration and gates (LOBE-793)`）
- 功能提交：`cd0acf5a6dfd75ff557105d61ce87d2708e561e7`
  （`✨ feat(conversation): add remaining Topic RPCs and TopicAnalysis persistence (LOBE-798)`）
- 交付报告提交：本文件所在提交（见 `git log -1`，仅文档）；未 push。
- 证据日志目录：`/home/hardy/Workspace/LobeHub/LOBE-798-evidence/`（01–10 原始输出）。
- 未触碰主线 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`；
  `lobechat_test_hl` 未触碰；`lobe_native_conversation_*` 临时库无残留。

## 实现摘要

- `proto/lobehub/v1/conversation/conversation.proto`：`ConversationService` 追加
  24 个 Topic 域 RPC 与消息（`CountTopics`/`HasTopics`/`HasTopicFiles`/
  `GetMaxTaskDuration`/`RankTopics`/`RecentTopics`/`SearchTopics`/
  `GetTopicTranscript`/`GetTopicContext`/`GetTopicTranscriptOperation`；`CloneTopic`/
  `ForkTopic`/`BranchTopicAtMessage`/`ImportTopic`；`UpdateTopicModel`/
  `BatchMoveTopics`/`CancelRateLimitContinuation`/`SettleRunningOperation`；
  `IssueWorktreeReceipt`/`DiscardOwnedWorktree`/`KeepOwnedWorktree`/
  `ClaimLocalWorktreeCleanups`/`ReportOwnedWorktreeCleanup`/`RestoreOwnedWorktree`）；
  通过 `make gen` 重新生成 Go/Rust/TS 生成物（未手改），`make gen-check` 通过。
  既有 65 个 `ConversationService` RPC 与 `TrashService`/Channel/Meeting/Contact
  服务行为不变。
- `internal/kernel` + `internal/edge/authn`：`ActorContext` 新增 `operationID`
  载体（`WithHeteroOperationID`/`HeteroOperationID`，仅 `PrincipalInternal` 可携带），
  `HeteroOperationVerifier.Verify` 注入已验证 operation ID，供
  `GetTopicTranscriptOperation` 校验；新增 kernel/authn 测试。
- store：
  - `store/topic_queries_extra.go`：`Count`、`HasTopicFiles`、`MaxTaskDuration`、`Rank`、
    `Recent`、`QueryByKeyword`（ParadeDB pg_search BM25）、`FindViewableTopic`、
    `QueryTopicMessagesForContext`、`QueryTopicTranscript`、`ResolveConversationContext`、
    `batchResolveSessionAgentIDs`、`FindAgentOperation`、`IsNamedInConversation`。
  - `store/topic_duplicate.go` / `topic_branch.go` / `topic_import.go` /
    `topic_derivation_records.go`：`DuplicateTopic`（clone/fork）、`BranchAtMessage`、
    `ImportTopic`、消息/插件/消息组复制与工具 id 重映射。
  - `store/topic_maintenance_extra.go`：`UpdateModelPin`、`BatchMoveToAgent`、
    `CancelRateLimitContinuation`、`SettleRunningOperation`。
  - `store/topic_worktree_store.go`：owned-worktree 行锁读写、pending/owner/in-use 查询；
    `store/topic_extra_records.go`：参数/结果类型与日期/jsTruthy 辅助。
  - `store/topic_analysis_store.go`：`public.topic_analyses` 全量持久化
    （`Save` upsert + snapshot fence、`SnapshotTopicUsage`、`FindByTopic`、
    `FindByTopicVersion`、`SetReview`、`ListReviewed`、`ListReviewedTopicAnalyses`、
    cursor 编解码）。
- app：`topic_read_{ports,service}.go`（transcript/context/operation 读取）、
  `topic_worktree_{ports,service}.go`（owned-worktree 状态机、attested token、
  HMAC-SHA256 回执）、`topic_analysis_{ports,service}.go`（`topic_analyses` 域 API，
  基线无对应 ConnectRPC，未新建 proto 服务）、`topic_errors.go`。
- core：`owned_worktree.go`（record 解析/回填/路径/状态/inbox 归一化）。
- api：`topic_extra_handler.go`、`topic_extra_mapping.go`、
  `topic_derivation_handler.go`、`topic_worktree_handler.go`、`errors.go` 扩展映射；
  `topic_handler_auth_test.go` 扩展未认证/匿名/nil DB 矩阵。
- 文档：更新 `internal/domain/conversation/README.md`、`api/README.md` §15、
  `store/README.md` §14。

## 基线过程 → 实现状态映射表

### 既有（基线已实现、本轮保持行为不变）

| 基线过程 / 模型 | 状态 | 备注 |
| --- | --- | --- |
| `getTopicDetail` / `TopicModel.findOwnTopicById` | 已实现（既有） | 本轮未改；回归覆盖 |
| `getTopics` / `TopicModel.query` | 已实现（既有） | 本轮未改 |
| `createTopic` / `batchCreateTopics` / `TopicRepository.create`/`batchCreate` | 已实现（既有） | 本轮未改；clone/import 复用内部工具 |
| `updateTopic` / `updateTopicMetadata` / `markTopicRead` | 已实现（既有） | 本轮未改 |
| `removeTopic` / `batchDelete` / `batchDeleteBy*` / `removeAllTopics` / `TopicModel.softDelete*`/`purge` / `TrashService` | 已实现（既有） | 本轮未改 |
| `enableSharing` / `disableSharing` / `getShareInfo` / `updateShareVisibility` / `TopicShareModel` | 已实现（既有） | 本轮未改 |
| `queryTopics` / `TopicModel.queryTopics`（管理页列表） | 部分（既有） | 既有 `GetTopics` 覆盖主路径；`withLastMessage` 子查询仍是既有缺口 |

### 本轮新增 Topic RPC

| 基线过程 | 状态 | 实现 / 差异 |
| --- | --- | --- |
| `countTopics` / `TopicModel.count` | 已实现 | `TopicStore.Count`；ownership + notShareVisitor + notChannelTopic；agent/container/startDate/endDate/range（RFC3339 或 date-only；date-only end 覆盖整日；非法日期忽略） |
| `hasTopics`（返回 `count === 0`） | 已实现 | `HasTopics` 返回 `no_topics` + `count`，保留基线语义 |
| `hasTopicFiles` / `FileModel.hasFilesByTopicIds` | 已实现 | `messages_files`→`messages`→`files`，caller user + files scope/visibility/live |
| `getMaxTaskDuration` / `AgentOperationModel.getMaxDurationSeconds` | 已实现 | agent_operations caller scope；started/completed 非空、created_at >= 一年前当日起点；`EXTRACT(EPOCH)` |
| `rankTopics` / `TopicModel.rank` | 已实现 | visible live 非 channel；按消息计数降序、仅 >0；默认 10 / API 上限 50；`topics.id` tie-break |
| `recentTopics` / `TopicModel.queryRecent` + router 装配 | 已实现 | 活动时间 `COALESCE(max message updated_at, topics.updated_at)`；agent/group/inbox、virtual 过滤；agent 元数据（inbox title/avatar 兜底）；group 标题与成员头像；legacy session→agent 解析；**未执行** `AgentMigrationRepo` 运行期回填 |
| `searchTopics` / `TopicModel.queryByKeyword` | 已实现 | ParadeDB `pg_search` BM25：title + 非 tool/非空白 message content；scope 优先级 group>agent>container（显式 null container 匹配无 session/group）；onlyMine；`sanitizeBm25Query`；**未移植**可选 FTS candidate prefilter / `pg_like` 回退 |
| `getTopicTranscript` / `readTopicTranscript` / `MessageModel.queryTopicTranscript` | 已实现 | workspace 未命中回退 personal；旧→新分页 + total；plugin tool_call_id/error 关联；usage 回退 metadata.usage；tools 仅数组；不按 thread 过滤（基线一致） |
| `getTopicContext` / `TopicReferenceService.getTopicContext` | 已实现 | summary 优先，否则最近 30 条非空主消息 `# Topic` 格式；未重复 workspace 资源权限/受限 KB 守卫（既有 conversation 域缺口） |
| `getTopicTranscriptOperation` / `topicOperationReadProcedure` + `TopicReferenceService` | 已实现（域内） | 校验 `PrincipalInternal` + `operationID` + `hetero:ingest`；operation 须 running 且 user/workspace 匹配；仅本会话或 user 主消息提及（bare / `\_`）可达；thread 消息不计；**未复验** OIDC active / workspace membership / `AI_MODEL_INVOKE` RBAC；internal token 认证链挂载留给 edge middleware |
| `cloneTopic` / `TopicRepository.duplicate` | 已实现 | 整 topic + messages + message_plugins 复制；usage/cost rollup 重置；凭据元数据剥离；metadata `copied:true`；工具 id 重映射；plugin clamp 255 |
| `forkTopic` / `TopicRepository.duplicate({upToMessageId})` | 已实现 | 仅复制祖先链前缀；消息缺失 → NotFound；复用 clone 语义 |
| `branchTopicAtMessage` / `TopicRepository.branchAtMessage` | 已实现 | 仅 user 边界；复制祖先链 + 链上 assistant 的 tool 子消息；保留 7 个 metadata key + `editedFrom`；复制并裁剪 message_groups + messages_files；替换边界 content/editor_data；**未复制** message_translates/tts/queries/query_chunks/chunks；group/tool id 使用 sha256 确定性前缀（基线 md5） |
| `importTopic` / `TopicImporterRepo.importTopic` | 已实现 | 支持消息数组与 ExportedTopic `{version,messages,title}`；过滤 system；字段/时间戳解析；无 parentId 信息时线性链；tool 消息写 message_plugins；apiName/identifier clamp 255 |
| `updateTopicModel` / `TopicModel.updateModelPin` | 已实现 | 行锁；丢弃旧 `reasoningConfig`；应用 heteroEffort/heteroSpeed/显式 reasoningConfig；写 model/provider/updated_at；**未移植** `translateLegacyReasoningConfig` 的 per-model legacy key 迁移 |
| `batchMoveTopics` / `TopicRepository.batchMoveToAgent` | 部分实现 | 目标 agent scope 校验；事务更新 topics（agent_id/session_id=NULL/updated_at）、messages、threads；`project_agents` on-conflict-do-nothing 加入；**明确延后** goal handoff（`moved_goal_ids` 恒空，属 goal 域） |
| `cancelRateLimitContinuation` / `TopicModel.cancelRateLimitContinuation` | 已实现 | 行锁；running/claimed→busy（API FailedPrecondition）；非 scheduled 或 kind != `resume_after_rate_limit`→unchanged；否则清 `scheduledRun`、status=failed、返回 metadata |
| `settleRunningOperation` / `TopicModel.settleRunningOperation` + router 属主检查 | 已实现 | 先查 agent_operations 属主→not_owner；行锁 root/child 匹配；in-flight 状态集合拒绝；root 清 marker + `lastSettledOperationId` 且仅 running 改状态；child 移除；`corrected`/`missing`/`conflict`；**未实现** AgentStateManager（Redis）未持久化标记兜底；`settleWaitingForHuman` 固定 false（同 router） |
| `issueWorktreeReceipt` / `issueWorktreeReceipt` | 已实现 | `KEY_VAULTS_SECRET` HMAC-SHA256 base64url，domain `lobehub:owned-worktree:v1:<userId>:<nonce>`；无 secret 返回空 receipt |
| `discardOwnedWorktree` / `WorktreeCleanupService.discard` | 已实现（持久化部分） | in-use 守卫；kept/keptDirty/failed/pending(discarded)/stale 可 claim；local 返回 attested entry；无 gateway 执行记录 unreachable→pending(deviceOffline)；**明确延后**设备 gateway/IPC 实际执行 |
| `keepOwnedWorktree` / `WorktreeCleanupService.keep` | 已实现 | 置 cleanup state=kept 并保留 trigger |
| `claimLocalWorktreeCleanups` / `WorktreeCleanupService.claimLocalCleanups` | 已实现（持久化部分） | 按 device/无 device 查询 pending/stale；in-use/非退役清理跳过；claim running 并返回 attested entry（仅 creator token）；**未实现** router 级 `assertTopic` RBAC/visitor 守卫（scope 由 trashScope 提供） |
| `reportOwnedWorktreeCleanup` / `WorktreeCleanupService.recordCleanupResult` | 已实现 | removed/dirty(+submoduleCommits)/locked/unreachable(outdated/offline)/failed 全状态与 branch 更新；**未实现**设备可操作/creator 守卫与 gateway 响应语义 |
| `restoreOwnedWorktree` / `WorktreeCleanupService.restore` | 已实现（持久化部分） | pending/running/stale 取消、keptDirty 清理、removed/failed 分支恢复判定、`needsLocal`/`branchMissing` 回退 source 元数据、`refused`；无 gateway 时 `unreachable`；**明确延后**真实设备 checkout |
| `importHeteroSessions` / `HeteroSessionImporterRepo.importSessions` | **明确延后** | 依赖 hetero session importer / AgentRuntime 运行时，不在本轮“无 LLM/AgentRuntime”范围 |
| `getHeteroSessionImportStatus` / `HeteroSessionImporterRepo.getImportStatus` | **明确延后** | 同上，依赖 hetero importer 运行态 |

### `topic_analyses` 模型

| 基线过程（`packages/database/src/models/topicAnalysis.ts`） | 状态 | 实现 / 说明 |
| --- | --- | --- |
| `save`（同 topic+version upsert + snapshot fence） | 已实现 | `TopicAnalysisStore.Save`；eligible assistant/user 非空且未软删消息；新消息/编辑后旧快照拒绝；新增 native topic 归属 fence；review 列不被重分析覆盖 |
| `snapshotTopicUsage` | 已实现 | `TopicAnalysisStore.SnapshotTopicUsage`（topic rollup + 未删消息 role 计数；NULL 语义保留） |
| `findByTopic` | 已实现 | user + workspace 作用域 |
| `findByTopicVersion`（静态无作用域） | 已实现 | `TopicAnalysisStore.FindByTopicVersion` |
| `setReview`（human/judge 合并/清除，updated_at 不动） | 已实现 | 单 SQL 合并/`NULLIF` 清除；非法 source/缺失行处理 |
| `listReviewed`（source 过滤、`reviewedAt`/id keyset、limit+1 cursor） | 已实现 | scoped `ListReviewed` + 无作用域 `ListReviewedTopicAnalyses`；非法 cursor 拒绝；source 过滤与 `greatest(human, judge)` 排序 |
| ConnectRPC | 明确不新增 | 基线无对应 RPC；以 `app.TopicAnalysisService` + store 提供清晰域内 API（未新建无关表） |

## 真实 PG 测试覆盖

全部使用 `lobe_native_conversation_store_*` / `lobe_native_conversation_api_*`
临时库（PG17 + Goose 全量迁移，结束 DROP 并查残留，不触碰 `lobechat_test_hl`，
`-p 1`）：

- `store/topic_remaining_store_test.go`：Count 过滤/日期、HasTopicFiles、MaxTaskDuration、
  Rank、Recent（agent/group/inbox/visitor/virtual/legacy session）、Search（BM25 title/
  content/scope/onlyMine/boolean-only 拒绝）、Transcript（分页/plugin/usage fallback/
  总数/线程行为）、Context 依赖查询、IsNamedInConversation、Clone/Fork/Branch/Import、
  UpdateModelPin、BatchMoveToAgent、CancelRateLimitContinuation、SettleRunningOperation。
- `store/topic_worktree_analysis_store_test.go`：HMAC 回执/attestation、Discard/Keep/
  ClaimLocalCleanups/RecordCleanupResult/Restore 全状态机与 in-use/stale 守卫；
  TopicAnalysis Save/upsert/fence/scope/review/ListReviewed/cursor/cascade。
- `api/topic_extra_handler_pg_test.go`：24 个新 RPC 的端到端往返（含真实 PG）、
  personal/workspace/跨用户作用域、NotFound/InvalidArgument/FailedPrecondition/
  PermissionDenied/Unauthenticated、旧 `GetTopicDetail` 回归、operation token 可达性。
- `api/topic_handler_auth_test.go`：新 RPC 的未认证/匿名/nil DB 矩阵；
  `app/topic_{read,analysis,worktree}_service_test.go` 与
  `core/owned_worktree_test.go` 覆盖格式化/校验/可达性/状态规则；
  `internal/kernel`、`internal/edge/authn` 测试覆盖 operation ID 注入。

## 门禁原始输出

### 01 `go test -p 1 -count=1 ./internal/domain/conversation/...`
```text
$ go test -p 1 -count=1 ./internal/domain/conversation/...
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	50.691s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	47.104s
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

### 06 `make gen-check`
```text
$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

### 07 `buf lint` / `buf breaking`
```text
$ bash -c 'cd proto && buf lint && buf breaking --against buf.baseline.bin'
exit=0
```

### 08 kernel/authn 回归
```text
$ go test -count=1 ./internal/kernel/... ./internal/edge/authn/...
ok  	github.com/hardy-one/lobehub-native/internal/kernel	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.743s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.681s
exit=0
```

### 09 临时库残留检查
```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select datname from pg_database where datname like 'lobe_native_conversation_%' order by 1"
exit=0
```
（无输出 = 无 `lobe_native_conversation_*` 临时库残留；未触碰 `lobechat_test_hl`。）

## 未实现 / 明确延后清单

- LLM/AgentRuntime/工作流：Topic 自动摘要/分析生成、`topicAutoSummary` 调度、
  `agentMigration` after-response 回填、runtime `AgentStateManager`（Redis）operation
  元数据兜底。
- Hetero：`importHeteroSessions`、`getHeteroSessionImportStatus`（hetero session importer
  运行时）。
- Goal handoff：`batchMoveTopics` 的 goal 转移（`moved_goal_ids` 恒空）。
- `SettleRunningOperation`：`settleWaitingForHuman` 选项（router 固定 false），
  Redis/实时状态。
- Operation token：`GetTopicTranscriptOperation` 仅做 DB operation 行校验，未复验
  OIDC user active、workspace membership、`AI_MODEL_INVOKE` RBAC；internal token 的
  edge authn 路由挂载由 edge middleware 装配任务负责。
- Owned worktree：设备 gateway (`cleanupOwnedWorktree`/`restoreOwnedWorktree`) 实际
  执行、desktop IPC 领取后的结果回传链路、router 级设备可操作/creator 守卫与
  workspace RBAC。
- `SearchTopics`：可选 `FtsSearchCandidateSource` 预筛与 `pg_like` 回退；直接依赖
  `pg_search` + 基线 BM25 索引。
- `UpdateTopicModel`：`translateLegacyReasoningConfig` 的 per-model legacy reasoning
  key 迁移。
- `Clone/Fork/Branch`：branch 只复制 messages/message_plugins/message_groups/
  messages_files，未复制 message_translates/message_tts/message_queries/
  message_query_chunks/message_chunks；分支 tool/group id 用 sha256 前缀（基线 md5）。
- `topic_analyses`：无 ConnectRPC（基线无）；以 `app.TopicAnalysisService` 暴露。
- Workspace RBAC / 成员角色 / agent-group 资源可见性与 restricted KB 守卫不在
  conversation 层；edge/`cmd/lobe-core` 新 RPC 装配与统一跨域 TrashService 不在本轮。

## 交付状态

- 工作区：commit 后干净（`git status --short` 为空）；未 push。
- 基线：`b1258adbb883ad7c4c02cef0f00a926326dab012`。
- 功能提交：`cd0acf5a6dfd75ff557105d61ce87d2708e561e7`。
