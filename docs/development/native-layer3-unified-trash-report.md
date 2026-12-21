# LOBE-824 统一跨域 TrashService 与跨域清理交付报告

## 1. 基线与提交

| 项目 | 值 |
| --- | --- |
| 主线 worktree（只读） | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`，未写入） |
| 启动基线 HEAD | `979b64ef489dd9f7bb8c9daeb4e29ead7c3c825b`（`📝 docs(integration): record Layer 3 batch 15 integration and gates (LOBE-821)`） |
| 只读冻结参照 | `/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-unified-trash-ah` |
| 本任务分支 | `refactor/native-layer3-unified-trash-ah` |
| 实现提交 | `10ad37ad12f2b151f1c9c242a260b9d80c1f364c` — `✨ feat(trash): unify cross-domain TrashService and sweep port (LOBE-824)` |
| 状态 | 未 push；未改动主线 worktree 与只读基线；无新增 migration/schema 变更 |

## 2. 范围与设计摘要

将既有 `conversation.TrashService` 泛化为跨域统一回收站入口，保持既有 6 个 Trash RPC 与
conversation 5 类 roots 行为兼容：

- **proto**：`conversation.proto` 的 `TrashResourceType` 追加 `AGENT`/`DOCUMENT`/`FILE`/
  `KNOWLEDGE_BASE`；新增 `TrashVisibility`、`TrashFailure`；向后兼容追加 visibility
  （List/Count/Empty）与 failures（Restore/Purge/Empty/TrashResources）字段。`make gen`
  重新生成 Go/Rust/TS；既有 RPC/字段号不改。
- **core/ports**：`core/trash.go` 新增统一类型集合与 visibility 常量并保留 conversation
  专属校验；`conversation/ports.go` 定义依赖无关的 `TrashDomainPort` / `TrashPortFactory`
  / `TrashRoot` / `TrashChild` 与跨域错误。
- **统一 registry store**：`conversation/store/trash_visibility.go` 实现
  `meta.private` 快照（无快照回退 live 检查；源行/项目缺失 fail-closed）、workspace
  `public`/`private`/own 侧过滤、owner/admin 管理作用域与 active membership 校验；
  `trash_unified.go` 提供跨域 root/private/children 查询、registry 删除、Empty 候选、
  全局过期 root 列表与 orphan prune。`TrashStoreOptions` 新增 `WorkspaceRole` /
  `SupportedTypes`（缺省仍为 conversation 5 类）。
- **统一 app service**：`app/trash_service.go` 对无 port 的 conversation-only 调用保留原
  原子批量语义；有 port 时逐根跨域分发，支持依赖多轮重试、幂等与明确部分失败
  （`notFound`/`permissionDenied`/`parentTrashed`/`blocked`/`invalidInput`/`internal`）。
  `app/trash_sweep.go` 提供可调用 `Tick` 的 `TrashSweepWorker`（注入时钟、limit、时间预算），
  仅暴露端口，不接 River/cron。
- **跨域适配器**：
  - `agent/wiring/trash_port.go`：复用 `AgentStore.TrashAgents` / `RestoreAgents` /
    `PurgeAgents`；`purgeAgentsTx` 补齐清理 agent 名下 topics 关联的 `thread`/`topicComment`/
    `topicDocument` registry 行。
  - `knowledge/store/trash.go` + `knowledge/wiring/trash_port.go`：新增 document
    subtree/file/knowledgeBase 的 trash/restore/purge 原语；注册/恢复原子化，purge 复用
    `DocumentStore.PurgeSubtree`、`FileWriteStore.HardDeleteFiles`（chunks/镜像文档/
    async_tasks/global_files + 注入 ObjectDeleter）与 `KnowledgeBaseStore.Purge`
    （exclusive files + 文档解绑 + 对象清理），并清理对应 registry rows。
- **装配**：`internal/edge/assembly/runtime.go` 为 `NewTrashHandler` 注入 agent 与
  knowledge port（knowledge 复用环境 S3 object storage 若可用）。
- **测试**：真实 PG 跨域注册/列表/计数/恢复/purge、跨用户/跨 workspace、owner/admin/
  member RBAC、private 快照、对象与子表级联清理、部分失败重试、NotFound/幂等、sweep
  tick 与孤儿 prune；app 层 fake 端口/仓储单元测试；store 层 visibility/RBAC 测试。

## 3. 支持 / 延后矩阵

基线依据：`packages/types/src/trash.ts` 的 `TRASH_RESOURCE_TYPES`（8 类）、
`packages/database/src/models/trash.ts` `ROOT_TABLES`（8 类）、
`docs/development/soft-delete-recycle-bin-design.md` 与 `db/schema.sql`
（24 张 `TRASH_AWARE_TABLES`）。本任务实现范围按“conversation + agent + knowledge，
并扩展可复用现有无外部依赖清理能力的 roots”裁定：

| 资源类型 | 来源（基线/schema） | 状态 | 实现 / 说明 |
| --- | --- | --- | --- |
| `topic` | 基线 types + conversation store | **支持** | 既有 SoftDelete/Restore/Purge/TrashResources 保持；topic purge 清理 messages/threads/comments/topic_documents registry |
| `message` | 基线 types + conversation store | **支持** | 既有 root + tool companion child / `messageTree` 恢复、purge 保持；agent purge 级联清理 |
| `thread` | conversation 扩展（schema 软删列） | **支持** | 既有线程 trash/restore/purge；agent purge 清理其 registry |
| `topicComment` | conversation 扩展 | **支持** | 既有 moderation 可恢复路径；agent purge 清理其 registry |
| `topicDocument` | conversation 扩展（junction 暂存） | **支持** | 既有 `<topic>:<doc>` 暂存/恢复；agent purge 与 document purge 清理 registry |
| `agent` | 基线 types + agent store | **支持** | 复用 `TrashAgents`/`RestoreAgents`/`PurgeAgents`；purge 新增跨域子项 registry 清理 |
| `document` | knowledge schema 软删列（`documents`） | **支持** | 新增 subtree stamp/登记、parent 守卫恢复、`PurgeSubtree` 清理 chunks/镜像文档/文件/global/对象 |
| `file` | knowledge schema 软删列（`files`） | **支持** | 新增登记/恢复/`HardDeleteFiles` purge（含 chunks/镜像文档/async task/global_files/对象） |
| `knowledgeBase` | knowledge schema 软删列（`knowledge_bases`） | **支持** | 新增登记/恢复/`Purge`（exclusive files + 文档解绑 + 对象）与 orphan registry 清理 |
| `widget` | 基线 types + `widgets` 软删列 | **延后** | workspace `DashboardStore` 尚无 delete/restore/purge 生命周期（版本/运行/调度/看板挂接清理与 RBAC 需独立实现） |
| `dashboard` | 基线 types + `dashboards` 软删列 | **延后** | 同上；`dashboard_items` 与 widget purge 语义需成套落地 |
| `task` | 基线 types + `tasks` 软删列 | **延后** | 需补齐 TaskStore soft-delete 状态 CAS、子任务/关联 topics child 注册、artboard/worktree 清理与 workspace RBAC |
| `channel` / `channelThread` | 基线 types + `channels`/`channel_threads` 软删列 | **延后** | Channel 已有独立 owner/member 权限与生命周期；`channelThread` 缺 restore/purge，且其权限模型与 workspace owner/admin 不同，需单独收编 |
| `project` / `goal` / `work` | schema 软删列 / design doc phase 2 | **延后** | 存在复杂级联（tasks SET NULL、coordinator agent、goal graph 等）；`work` 虽有 store 原语，仍待与 project/task 统一 root 语义后接入 |
| `generationTopic` / `generationBatch` / `generation` | `TRASH_AWARE_TABLES` | **延后** | model 生成域生命周期与外部资产清理归后续任务，当前不在统一 proto 枚举 |
| `user_memories` / `agent_skills` / `agent_cron_jobs` / `chat_groups` / `session_groups` / `metrics` | `TRASH_AWARE_TABLES` | **延后** | 各自域语义（memory 提取、skill/cron 调度、group 成员与虚拟 agent、metrics/TTL）不同，需域内清理能力就绪 |

## 4. 统一语义

### 4.1 RBAC / scope / `meta.private`

- **personal scope**：仅 `user_id=caller AND workspace_id IS NULL AND
  COALESCE(deleted_by_user_id,user_id)=caller` roots；visibility 被忽略。
- **workspace scope**（要求 active `workspace_members` 行，缺失返回 PermissionDenied）：
  - 未指定 visibility：仅本人删除的 roots（两侧合并）；
  - `PUBLIC`：本 workspace 全部 public-side roots（任意成员可列表/计数）；
  - `PRIVATE`：本人删除且 private-side roots。
- **owner/admin**：可恢复/purge 他人 public roots、可 EmptyTrash(public)；private roots
  始终仅删除者本人可管理；非 manager 操作他人 public root 返回 PermissionDenied。
- **private 判定**：root 注册时在 workspace 写入 `meta.private` 快照（conversation 由
  store 私有表达式回写；agent 由既有 `TrashAgents` 写；knowledge 按自身/父 KB visibility
  写）；无快照时按 live 资源/父 agent/group/project/KB visibility 回退；源行或 project
  缺失 fail-closed 为 private；后续父资源变 public 不移动已入 bin root。
- 越域/缺失 id：conversation-only 路径返回 NotFound；统一路径在批量中记录
  `notFound` failure，单 id 全失败时映射 NotFound。

### 4.2 幂等 / 部分失败

- 注册：conversation 复用既有 `ON CONFLICT` upsert（已入 bin 返回原 root）；agent 对
  `TrashAgents` 的 ErrNotFound 经 `GetTrashedByIDs` 确认已入 bin 后幂等收敛；knowledge
  对已 trashed root re-register 或同事务幂等更新；File/KB 批量按输入去重。
- 恢复：跨域批量按 root 独立处理并多轮重试 `parentTrashed` 依赖；成功 root 从 bin 移除，
  失败 root 保留并返回 `TrashFailure`；全失败（如单 id 缺失/权限）映射对应 Connect 错误
  码；conversation-only service 保持原整批回滚语义。
- purge：复用各域清理能力；单 root 失败（如对象删除 `ObjectCleanupError`）回滚该域 DB
  事务并保留 registry root，不阻塞同批其它 root；健康重试后成功；成功后再删 registry
  root（失败残留由 prune/sweep 清理）。重复 purge/restore 已移除 root 返回 NotFound。
- 错误分类：`notFound`、`permissionDenied`、`parentTrashed`、`blocked`、`invalidInput`、
  `internal`，响应不泄露 SQL/绑定值。

### 4.3 跨域 purge 清理矩阵

| Root | 复用清理 | Registry prune |
| --- | --- | --- |
| conversation topic | `TopicStore.Purge` + FK 级联 messages/threads/comments/topic_documents | 同事务清理所有子资源 roots + topic root |
| conversation message | `MessageStore.Purge`（含 companion） | root + child companions |
| conversation thread/comment/topicDocument | 既有 thread/comment 硬删或 junction 暂存移除 | root 行与 topic 级联清理 |
| agent | `AgentStore.PurgeAgents`（topics/messages/threads、会话壳、permissions、FTS outbox） | agent/topic/message + 新增 thread/topicComment/topicDocument registry 行 |
| document | `DocumentStore.PurgeSubtree`（子文档、`file_id`/文件夹 anchored files、chunks、镜像文档、async tasks、global_files、对象） | document 子树 roots/children + 已删 file roots |
| file | `FileWriteStore.HardDeleteFiles`（chunks、镜像文档、async tasks、global_files、对象） | file root |
| knowledgeBase | `KnowledgeBaseStore.Purge`（exclusive linked files、对象、文档 `knowledge_base_id` 解绑、FTS outbox） | KB root + 缺失文件 orphan roots |

### 4.4 Sweep worker 端口

`app.NewTrashSweepWorker(repo, factory, WithSweepClock/WithSweepLimit/WithSweepTimeBudget/
WithSweepResourceTypes)` 提供 `Tick(ctx)`：按 `expires_at` 跨用户/workspace 取过期 roots，
逐 root 构建 owner/deleter 作用域 service 执行 purge，已至少成功一个后按时间预算停止，
失败计数并留待下一 tick，最后调用 `PruneOrphanTrashRoots` 清理孤儿 registry。
`api.TrashHandler.SweepWorker(opts...)` 暴露可调用入口；未接 River/cron 调度。

## 5. 真实 PG 测试矩阵

复用既有临时库 harness（`lobe_native_conversation_store_*` / `lobe_native_conversation_api_*`，
Goose 全量迁移，测试结束 `DROP DATABASE ... WITH (FORCE)` 并检查前缀残留，`-p 1`，不触碰
`lobechat_test_hl`）：

| 测试 | 覆盖 |
| --- | --- |
| `store/trash_visibility_test.go` `TestTrashStoreWorkspaceVisibilitySidesAndManagerRBAC` | private 快照（父 agent 后续变 public 仍留 private 侧）、public/private/own 列表与计数、`FindPrivateRootIDs`、owner 恢复他人 public root、owner 拒绝他人 private root、member purge 他人 public root 拒绝、owner purge 成功、member public Empty 拒绝 |
| `api/unified_trash_pg_test.go` `TestUnifiedTrashHandlerCrossDomainLifecycle` | 真实 ConnectRPC：topic/agent/document/file/knowledgeBase 批量注册、幂等重复返回原 root、列表/过滤/计数、跨用户 NotFound、乱序恢复、file purge 清 chunks/mirror/async/global/object、KB purge 清 exclusive file/global/object、重复 purge NotFound |
| `api/unified_trash_pg_test.go` `TestUnifiedTrashWorkspaceRBACAndPrivateSides` | workspace public/private/own 侧、meta.private 快照、owner/admin/member/out-of-workspace/非成员 RBAC、owner 恢复/清空他人 public、非 manager 拒绝、private 仅 deleter、跨 workspace 隔离 |
| `api/unified_trash_pg_test.go` `TestUnifiedTrashPartialFailureDocumentCleanupAndSweep` | 对象删除失败 → 文件 purge blocked 且 DB 回滚/root 保留、健康重试成功、重复 NotFound；document folder 子树 + anchored file/chunks/global/object/registry 清理；未知 id + 有效 root 部分恢复失败；sweep limit/budget/多 tick、过期 root purge、orphan prune |
| `api/unified_trash_pg_test.go` `TestUnifiedTrashAgentPurgeCleansCrossDomainRegistry` | agent purge 清除 agent/topic/thread/topic_comment/topic_document/resource_permissions 与独立入 bin 的 conversation 子项 registry 行 |
| `app/trash_unified_test.go` | SupportedTypes 过滤、跨域依赖多轮重试、permission/parent/blocked failures、TrashResources 分流、Empty、sweep limit/时间预算/失败/prune 错误 |

### 5.1 `go test -p 1 -count=1` 原始输出

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	36.210s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	69.591s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	44.525s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	30.172s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	43.126s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.014s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.316s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	166.035s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	34.030s
```

## 6. 门禁原始输出

```text
$ go vet ./internal/domain/conversation/... ./internal/domain/agent/... ./internal/domain/knowledge/... ./internal/edge/assembly/...
exit=0 (无输出)

$ golangci-lint run ./internal/domain/conversation/... ./internal/domain/agent/... ./internal/domain/knowledge/... ./internal/edge/assembly/...
0 issues.
exit=0

$ go build ./...
exit=0

$ CGO_ENABLED=0 go build ./...
exit=0

$ make gen-check
cd proto && buf generate
sqlc generate
exit=0

$ cd proto && buf lint
exit=0

$ cd proto && buf breaking --against buf.baseline.bin
exit=0
```

临时库清理检查（本任务 harness 运行的库均在测试结束 DROP；运行结束检查时若存在的是其它并行
worktree 的活跃临时库，本任务不删除他人在用库，也不触碰 `lobechat_test_hl`）：

```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1"
（本任务无残留）
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

## 7. 未实现 / 延后项

- 未支持 `widget`/`dashboard`/`task`/`channel`/`channelThread` 及 `project`/`goal`/`work`/
  generation/user memory/agent skill/cron 等 roots（见 §3 矩阵；需各域生命周期、
  状态 CAS、子表清理与独立权限模型）。
- 未接真实 S3/对象存储集群（测试用 in-memory ObjectStorage/Deleter）；知识 purge 已复用
  `FileDeleter` 端口，注入真实存储时沿用现有失败回滚/重试语义。
- 未接 River/cron/后台守护进程；仅提供可调用 `Tick` 的 `TrashSweepWorker` 端口。
- 未修改前端/SPA；未改变 knowledge 既有 `DeleteDocument`/`DeleteFile`/`DeleteKnowledgeBase`
  RPC 的 live-only/硬删/软删语义；未实现 knowledge transfer/agentShare 回收站作用域。
- 未增加 `trash_items` 新列/索引或 migration；复用冻结 schema。
