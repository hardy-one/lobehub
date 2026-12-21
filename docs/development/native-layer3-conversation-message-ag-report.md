# LOBE-823 Conversation MessageService 剩余契约与关系装配交付报告

- Worktree: `/home/hardy/Workspace/LobeHub/lobehub-native-conversation-message-ag`
- Branch: `refactor/native-layer3-conversation-message-ag`
- 基线: `979b64ef489dd9f7bb8c9daeb4e29ead7c3c825b`（`refactor/native-backend`）
- 实现提交（含生成物与 README）: `4fa852485834157a5809651a5b6c712a9761f7af`
- 未 push。最终 HEAD 以任务评论为准（本报告作为后续 docs 提交）。

## 1. 盘点与映射

基线盘点：`apps/server/src/routers/lambda/message.ts`（45 个过程）、
`packages/database/src/models/message/{relations,plugin,tool,annotation,query,queryWithWhere,
queryByIds,cursorWindow,analytics,search,groupNodes,delete}.ts`、压缩仓库
`packages/database/src/repositories/compression/index.ts`、`copyMessagesInDatabase.ts`、
冻结 `db/schema.sql` 的消息相关子表，以及
`internal/domain/conversation/api/README.md` §7.3 / `store/README.md` §6.3。

注意：`message_query_chunks.id` 是 Drizzle 的 `messageId` 列（schema 无 `message_id` 列），
关系查询、删除级联与分支复制均按该映射处理。

### 新增 39 个 Message RPC（proto: `conversation.proto`，`make gen` 生成；ConversationService 90→129）

| 分组 | RPC | 实现 / 映射 |
| --- | --- | --- |
| 关系投影 | `Message.relations`（新增字段 34） | `store.MessageStore.Relations` 批量装配 `plugin`/`files`/`message_group`/`translate`/`tts`/`rag_queries`/`rag_chunks`/`task_detail`；既有及新增读取 RPC 附加；子表同时受 user/workspace 作用域与可见父消息 JOIN 约束，不可见文件输出 `inaccessible` 墓碑；RAG chunk 仅保留 caller-visible 文件 |
| 文件关联 | `AddFilesToMessage` | 校验消息/文件作用域，`messages_files` 按 `(file_id,message_id)` 幂等，重复调用返回当前 files 关系；跨用户/缺失消息 NotFound |
| 批量变更 | `BatchMutate` | 1..200 项 createMessage/updateMessage/updateToolMessage 逐项独立执行；每项 success/error，envelope success=全成功；清理 server-owned metadata；固定安全错误文案 |
| 插件/工具写入 | `UpdateMessagePlugin`、`UpdatePluginState`、`UpdatePluginError`、`UpdateToolMessage`、`UpdateToolArguments` | 插件与父消息作用域；api_name/identifier clamp 255；state 顶层合并 `coalesce(state,'{}')||patch`；tool message 单事务 content(NUL 清洗)/metadata 深合并/pluginState/pluginError/heterogeneous snapshot 乐观序号（过期 applied=false）；tool arguments 同事务更新 plugin 与父 assistant `messages.tools[].arguments` |
| 群组/删除 | `UpdateMessageGroupMetadata`、`RemoveMessageQuery`、`RemoveMessagesByAssistant`、`RemoveMessagesByGroup` | 行锁 metadata 合并+updated_at；query uuid 删除；按基线 `deleteMessagesBySession` agent/session 分支与 group/topic 过滤硬删，投递 FTS outbox 并清理 trash registry |
| 压缩组 | `CreateCompressionGroup`、`FinalizeCompression`、`CancelCompression`、`GetCompressedGroupMembers` | topic/thread 作用域与 source group 成员校验；group dated 最新成员时间；finalize 迁移成员并删 source groups；cancel 清 `message_group_id` 并删组；成员向前 keyset 页（300 上限、首条 user 对齐） |
| 游标/列表 | `GetMessagesByCursor`、`ListAll` | round-boundary backward/forward cursor（mainline、非分组行）；analytics 过滤分页 + total |
| 统计 | `Count`、`CountByTopic`、`CountWords`、`TopicStats`、`RankModels`、`GetHeatmaps`、`GetTokenHeatmaps` | `approximate=true` 仍精确；`RankModels`/token heatmap 排除 `metadata.copied=true`；近一年逐日点与 level 0..4 |
| 负载/来源 | `GetReasonings`、`GetMessageOrigin`、`GetToolResultPayload(s)`、`GetInterventionSnapshot` | visible 过滤、reasoning map、payload content+plugin state、revision=`count|max(updated_at)|argsHash`；缺失返回 found=false/空结果 |
| 搜索 | `SearchInTopic`、`SearchMessages`、`SearchByKeyword` | 可移植 ILIKE 子串（转义 `\ % _`），exact 走 POSIX 全词 `~`；SearchInTopic 仅 mainline 且排除 tool；SearchByKeyword 返回 title/snippet/content_length/hasMore 并默认过滤自动化 topic user prompt；不依赖 pg_search |
| 分支复制 | `TopicStore.BranchAtMessage` | 补齐 `message_translates`/`message_tts`/`message_queries`/`message_query_chunks`/`message_chunks` 复制（query id 与 query_chunks.query_id 用 `md5(newMessageID||sourceQueryId)::uuid`）；group id `mg_`+md5 前 20、tool id `toolu_`+md5 前 24，对齐基线 |

### 明确 fail-closed 的外部依赖项

`app.ExternalMessagePort` 定义外部服务端口，默认 `FailClosedExternalMessagePort` 返回
`store.ErrExternalServiceUnavailable`，Connect 映射 `Unimplemented`（固定文案
`operation requires an external service and is deferred`），不伪装实现：

- `UpdateMessageRAG`：embedding/vector retrieval 写入依赖外部 embedding/RAG 服务。
- `UpdateTranslate`：翻译生成依赖模型服务。
- `UpdateTTS`：语音合成依赖 TTS 模型服务。
- `AssertToolDispatch`：依赖 agent runtime context replay。
- `DiagnoseTopic` / `RepairTopic`：依赖尚未移植的 topic doctor 规划器。
- `GetTopicPreviews`：依赖特性开关运行时与 conversation-flow tail parser。

## 2. 新增测试

- `core/message_relations_test.go`：server-owned metadata 清理、topic/keyword snippet、统计分位数与
  histogram、heatmap level、exact 全词正则、NUL JSON 清洗。
- `store/message_extra_store_test.go`：Relations 全关系装配、文件墓碑、AddFiles 幂等/越权、
  plugin/tool 更新、snapshot 过期、tool arguments、group metadata、query 删除。
- `store/message_compression_store_test.go`：压缩组创建/最终化/取消、scope 拒绝、成员分页、
  跨用户不可见。
- `store/message_query_extra_store_test.go`：backward/forward round cursor、hasMore/nextCursor。
- `store/message_analytics_store_test.go`：Count/CountByTopic/CountWords/TopicStats/RankModels/
  heatmaps/token heatmaps/ListAll/SearchInTopic/SearchMessages/SearchByKeyword/exact/负载/
  intervention/origin/remove by assistant/group 与跨用户隔离。
- `store/message_branch_store_test.go`：分支复制 translate/tts/queries/query_chunks/chunks、
  md5 group/tool id。
- `api/message_extra_auth_test.go`：39 个新增 RPC 缺失 actor 全部 Unauthenticated（真实 Connect
  JSON 请求）；7 个外部依赖 RPC 认证后 Unimplemented/fail-closed。
- `api/message_extra_handler_pg_test.go`：真实 PG + Connect 覆盖关系装配、AddFiles 幂等与
  NotFound、plugin/tool 更新、snapshot、BatchMutate 混合成功/失败与 metadata 清理、群组、
  压缩组、cursor/analytics/search/payload/intervention/origin/remove query 及跨用户作用域。
- 既有 19 Message RPC 测试全部保留并回归通过。

## 3. 门禁原始输出

完整 PATH:
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH`

### 3.1 `go test -p 1 -count=1 ./internal/domain/conversation/...`

```text
?   github.com/hardy-one/lobehub-native/internal/domain/conversation [no test files]
ok  github.com/hardy-one/lobehub-native/internal/domain/conversation/api 41.018s
ok  github.com/hardy-one/lobehub-native/internal/domain/conversation/app 0.008s
ok  github.com/hardy-one/lobehub-native/internal/domain/conversation/core 0.004s
ok  github.com/hardy-one/lobehub-native/internal/domain/conversation/store 69.454s
?   github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring [no test files]
```

### 3.2 `go vet ./internal/domain/conversation/...` 与 `golangci-lint run ./internal/domain/conversation/...`

```text
vet:0
lint:0
0 issues.
```

### 3.3 `go build ./...` 与 `CGO_ENABLED=0 go build ./...`

```text
build:0
build_cgo0:0
```

### 3.4 `make gen-check`（实现提交后执行，生成物已提交）

```text
gen-check:0
cd proto && buf generate
sqlc generate
```

### 3.5 `cd proto && buf lint && buf breaking --against buf.baseline.bin`

```text
lint:0
breaking:0
```

## 4. 未实现 / 延后 / 差异

- 依赖外部服务的 translate/TTS/RAG 实际生成与写入（含 `UpdateTranslate`/`UpdateTTS`/`UpdateMessageRAG`）、模型摘要调用未实现，按上述端口 fail-closed；IM 渠道消息由已有 Channel 独立 store/API 承担，不并入 MessageService；Work summaries/artifacts 投影需 AgentRuntime/Work 状态。
- `GetTopicPreviews` 特性开关 + conversation-flow tail parser 未移植；`DiagnoseTopic`/`RepairTopic` topic doctor 未移植；`AssertToolDispatch` context replay 未移植。
- group node 虚拟合成（compressedGroup/compareGroup 节点）未实现；仅返回原始 message_groups 关系与压缩成员分页，`GetMessages` 返回 Message 行 + relations 而非旧 UIChatMessage 形状。
- 搜索使用可移植 ILIKE 子串（exact 用 POSIX 全词 `~`）而非 pg_search BM25/rank；`Count(approximate=true)` 返回精确计数；`ListAll` 的 `agent_id` 为列过滤，cursor 的 `agent_id/session_id` 仅保留契约字段，按基线 mainline/topic 语义处理。
- workspace 成员/角色 RBAC 与 topic/agent target guard 仍由 edge/authn 与上层保证；store 严格执行 caller user/workspace + visibility + live/no-share-visitor 作用域。
- topic usage 重算、分支快照（branchSnapshots）与 TrashService 回收站注册编排不在本任务。
