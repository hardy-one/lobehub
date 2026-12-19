# L3 User Memory 交付报告（LOBE-734，粗粒度）

## 1. 基线与范围

- 基线主仓：`/home/hardy/Workspace/LobeHub/lobehub`（Node/TS 语义参照）。
- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 SHA：`a3f7da6488d6f4853836bf25dbd6989232e1709d`（`a3f7da6488d`，含 LOBE-727/728/729 三笔 merge）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-user-memory`
- 本任务分支：`refactor/native-layer3-knowledge-user-memory`
- 实现提交 SHA：提交后记录在 LOBE-734 任务文档与交付评论中（Git 提交无法内嵌自身哈希）。

本任务只涉及 knowledge 域 User Memory：独立 `user_memory.proto`、真实 PostgreSQL store、纯规则 core、app port 编排、ConnectRPC handler 与真实 PG 测试；不修改既有 `knowledge.proto`、Document/Search API 或 Node 源码。

## 2. 交付文件

- `proto/lobehub/v1/knowledge/user_memory.proto`：37 个 unary RPC 的 `UserMemoryService`。
- `gen/go/lobehub/v1/knowledge/user_memory*.go`、`gen/go/lobehub/v1/knowledge/knowledgev1connect/user_memory.connect.go`。
- `gen/rust/lobehub/v1/knowledge/lobehub.v1.knowledge.rs`、`lobehub.v1.knowledge.tonic.rs`（同 package 合并）。
- `gen/ts/lobehub/v1/knowledge/user_memory_*.ts`。
- `internal/domain/knowledge/core/user_memory.go`、`user_memory_test.go`。
- `internal/domain/knowledge/store/user_memory_{records,columns,store,query,children,persona,story}.go`、`user_memory_{store,persona_story}_test.go`、`async_task_store.go`（新增 `FindActiveTaskByType`）。
- `internal/domain/knowledge/app/user_memory_service.go`、`errors.go`（新增 `ErrorKindUnimplemented`）。
- `internal/domain/knowledge/api/user_memory_{handler,child_handler,persona_handler,mapping}.go`、`user_memory_{api,child_api,persona_api}_test.go`、`errors.go`。
- `internal/domain/knowledge/{api,store,app,core}/README.md`：基线映射、差异与缺口。

## 3. 基线 file:line 映射摘要

| 基线路径 | 语义 | 本层实现 |
| --- | --- | --- |
| `apps/server/src/routers/lambda/userMemory.ts:98-458` | 22 个 UserMemory tRPC procedure | `api/user_memory_*_handler.go`（保留同名 RPC 并追加粗粒度主表/child CRUD/查询） |
| `apps/server/src/routers/lambda/userMemories/query.ts:22-151` | `getMemoryDetail` / `queryMemories` 分页过滤排序 | `api/user_memory_*_handler.go` → `app/user_memory_service.go` → `store/user_memory_query.go` |
| `apps/server/src/routers/lambda/userMemories/toolWrite.ts:60-290` | activity/context/identity/preference 创建/删除/identity 更新 | `store/user_memory_children.go` 的事务创建与 cascade 删除 |
| `packages/database/src/models/userMemory/where.ts:1-60` | 用户隔离 + live parent + 软删/状态可见性 | `store/user_memory_store.go` `userMemoryVisibilitySQL` / `userMemoryChildParentSQL` |
| `packages/database/src/models/userMemory/model/create.ts:27-171` | 父 memory + child 单事务创建 | `CreateMemory` / `Create*Memory` |
| `packages/database/src/models/userMemory/model/detail.ts:20-285` | child detail + source 解析 | `FindMemoryDetail` / `findDetailSource` |
| `packages/database/src/models/userMemory/model/queryMemories.ts:19-560` | layer 查询、过滤、排序、分页 | `QueryMemories` |
| `packages/database/src/models/userMemory/model/search.ts:71-225` | recent activity/context/preference | `ListActivities/ListContexts/ListPreferences` |
| `packages/database/src/models/userMemory/model/identities.ts:50-294` | identity 创建/更新/归一/列表 | `CreateIdentityMemory` / `UpdateIdentity` / `ListIdentities` |
| `packages/database/src/models/userMemory/model/remove.ts:1-75` | 单条删除 / deleteAll | `Delete*` / `DeleteAllMemories` |
| `packages/database/src/models/userMemory/model/contextStory.ts:40-205` | consolidated story + dossier + evidence | `store/user_memory_story.go` |
| `packages/database/src/models/userMemory/persona.ts:67-302` | persona upsert/version/restore/delete | `store/user_memory_persona.go` |
| `packages/database/migrations/0037_add_user_memory.sql`、`0070_add_user_memory_activities.sql`、`0075_add_user_memory_persona.sql` 及后续 `0193/0195/0196` | 表结构与软删/状态/原文/活动/persona 列 | `db/schema.sql` 对齐，store 直连现有 schema，无新迁移 |

## 4. 行为差异与已知缺口

1. 不接入 LLM 抽取/合并、River/后台 workflow、personality 流水线；`RequestMemoryFromChatTopic` 仅校验日期并返回 `Unimplemented`。
2. 不写向量列、不接外部向量/图数据库；`q` 使用文本子串匹配，且未实现 `userMemories` 的 search/reEmbed/retrieve/tool search。
3. 主表、直接子表和 persona 表本身没有 `workspace_id`/`agent_id`，只按 `user_id` 隔离；dossiers 的 workspace/agent scope 在 context story 读取时严格过滤。
4. experiences 按基线 deprecated 兼容表实现 CRUD；dossiers/entities/edges/operations/context_projects/entity_names 仅只读或留作后续。
5. persona 只暴露基线 Get/List/Restore/Delete RPC；`UpsertPersona` 为 store 原语，personality 表未接入。
6. `GetMemoryDetail` 缺失/越权返回 `NotFound`；`GetContextStory` 缺失返回空 story；`UpdateMemory` 允许恢复 rejected/superseded 且未软删的行；`DeleteMemory` 可清理已软删自有行。
7. identity `labels` 写入 identity metadata（基线 router 实际忽略）；`RequestMemoryFromChatTopic` 与 edge server 挂载不在本任务范围。

## 5. 验证命令

```bash
go test -p 1 -count=1 ./internal/domain/knowledge/...
go vet ./...
.tools/bin/golangci-lint run ./internal/domain/knowledge/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

真实 PG 测试临时库均使用 `lobe_native_knowledge_store_*` / `lobe_native_knowledge_api_*` 前缀，TestMain 结束 `DROP DATABASE ... WITH (FORCE)` 并校验无本 run 残留；原始输出与提交 SHA 见 LOBE-734 任务文档。
