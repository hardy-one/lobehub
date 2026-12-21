> **历史快照**：本文记录 LOBE-747 交付当时的装配状态；当前 agent 域 10/10 服务均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/agent/README.md` 与 `internal/domain/agent/api/README.md` 为准；历史门禁证据与数字保持原样。

# L3 agent 域 B 交付报告（LOBE-747，粗粒度）

## 1. 基线与交付提交

- 行为基线主仓：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准
  `5270b46b30a`，Node/TS 语义参照）。
- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 分支：`refactor/native-backend`（`upstream/canary` 为上游开发分支）
- 基线 SHA：`2d31a0f26ad5fedc5074e122c8bdb5b3cf0d1ebc`
  （`git rev-parse HEAD` 于任务开始时确认）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-agent-lifecycle-b`
- 本任务分支：`refactor/native-layer3-agent-lifecycle-b`
- 功能交付提交 SHA：`933b9600d71ed3e250dd4e39d0c43d61c07bf988`
  （`✨ feat(agent): add transfer, duplicate, trash and purge lifecycle (LOBE-747)`，
  gitmoji，未 push）
- 报告提交：本文件由后续 docs-only gitmoji 提交加入，功能代码与上述 SHA 一致。

本任务在 LOBE-738 的 Agent / AgentAccount 基础上补齐 Agent 域第二批粗粒度能力：
单/批 transfer、duplicate、批量软删、restore、purge（单/批）、empty trash，
`trash_items` 注册与 cascade，以及相应的 workspace/personal 作用域与数据守卫。
不修改既有 Node/TS 源码、`packages/**` 或数据库迁移。

## 2. 交付范围

### Proto / RPC（16 → 23 unary）

`proto/lobehub/v1/agent/agent.proto` 在既有 16 个 RPC 上新增并保持兼容：

- `TransferAgent` / `TransferAgents`
- `DuplicateAgent`
- `DeleteAgents`
- `PurgeAgent` / `PurgeAgents`
- `EmptyAgentTrash`

新增消息：`TransferAgentRequest`/`Response`、`TransferredAgent`、
`TransferAgentsRequest`/`Response`、`DuplicateAgentRequest`/`Response`、
`DeleteAgentsRequest`/`Response`、`DeletedAgent`、`PurgeAgentRequest`/`Response`、
`PurgeAgentsRequest`/`Response`、`EmptyAgentTrashRequest`/`Response`。
生成物覆盖 Go（含 `agentv1connect`）、TypeScript、Rust（prost/tonic）。

### 代码

- `internal/domain/agent/core/lifecycle.go`、`lifecycle_test.go`
- `internal/domain/agent/store/agent_transfer_store.go`
- `internal/domain/agent/store/agent_trash_store.go`
- `internal/domain/agent/store/agent_agency_config.go`
- `internal/domain/agent/store/agent_lifecycle_helpers.go`
- `internal/domain/agent/store/agent_lifecycle_store_test.go`
- `internal/domain/agent/store/agent_store.go`（`SoftDelete` / `Restore` 委托 cascade）
- `internal/domain/agent/store/errors.go`
- `internal/domain/agent/app/agent_lifecycle_service.go`
- `internal/domain/agent/app/errors.go`、`app_test.go`
- `internal/domain/agent/api/agent_handler.go`
- `internal/domain/agent/api/agent_lifecycle_handler_test.go`
- `internal/domain/agent/api/agent_handler_test.go`（23 RPC 认证/nil DB 覆盖）
- 各层 README 更新

## 3. 基线 file:line 映射

| 基线路径/语义 | 本层实现 |
| --- | --- |
| `packages/database/src/repositories/agentTransfer/index.ts`（`transferAgents` 事务/cascade/guards） | `store.AgentStore.TransferAgents` + `app.TransferAgent(s)` |
| `packages/database/src/models/agent/transfer.ts`（`transferHasForeignRows`、session held 检测、topic comment cleanup） | `transferHasForeignRows`、`moveTransferSessions`、`moveTransferTopics`（含 comment/mention 同步）等 |
| `packages/database/src/models/agent/transferOwnership.ts`（同 workspace 成员 handover） | 不在本范围（不实现成员 handover request） |
| `packages/database/src/utils/agencyConfigDevices.ts:46-130`（workspace 设备绑定清洗与 fixed target 降级） | `store/agent_agency_config.go`（transfer/duplicate 共用，按目标 owner 过滤 private 设备） |
| `packages/database/src/models/agent/create.ts:115-180`（`duplicate`） | `app.DuplicateAgent`（字段子集 + fresh id/slug + workspace pin/device 处理） |
| `apps/server/src/routers/lambda/agent/transfer.ts`（权限、目标 workspace 访问、foreign content、错误映射） | `app.TransferAgents` + `api.AgentHandler.TransferAgent(s)` + `app.mapStoreError` |
| `apps/server/src/routers/lambda/agent/lifecycle.ts:203-230`（`duplicateAgent`）、`:360-430`（`removeAgent`） | `app.DuplicateAgent`、`app.DeleteAgent(s)` + `store.TrashAgents` |
| `apps/server/src/services/trash/index.ts`、`handlers/agent.ts`（`trashAgent`、restore、purge、emptyTrash） | `store.TrashAgents` / `RestoreAgents` / `PurgeAgents` / `EmptyTrash` + `app.PurgeAgent(s)` / `EmptyAgentTrash` |
| `packages/database/src/models/agent/trash.ts`（softDelete/restore/lock/purge） | `store/agent_trash_store.go`（含 `FOR UPDATE` 与存活 topic 解绑） |
| `packages/database/src/models/trash.ts`（`trash_items` 注册、30 天 TTL、root/children、private meta） | `store.TrashAgents` 的 registry 写入与 `trashRootScopeConditions` |
| `apps/server/src/routers/lambda/trash.ts`（deleted_by/user 与 manager/empty 规则） | `app.EmptyAgentTrash` 的 member/manager 过滤；逐项 restore/purge 保持粗粒度 `CanEditAgent` |
| `packages/database/src/utils/workspace.ts:88-206`、`agent-access.ts:15-70` | `scopeConditionsOn`、`trashRootScopeConditions` 与 `scopeConditions` |
| `db/schema.sql`：`agents`、`agents_to_sessions`、`sessions`、`topics`、`messages` 及 child tables、`threads`、`tasks` + children、`briefs`、`agent_history_jobs`、`agent_shares`、`chat_groups_agents`、`resource_permissions`、`trash_items`、`devices`、`session_groups`、`projects` | 存储查询、cascade 更新、guard 与真实 PG 测试均以现有 schema 为准，不新增列/迁移 |

## 4. 实现摘要

- **Transfer**：1–100 个 id 去重保序，单事务 `FOR UPDATE` 锁定可见 live agent；
  目标 workspace 必须为调用者 active 非 viewer 成员，目标与源 scope 相同拒绝；
  源 workspace 仅创建者或 primary owner 可转移他人非 private 共享行。
  pending history job（agent junction / copy source payload / transfer remap
  payload）、share、owned group、非 primary owner 携带他人会话均拒绝。
  目标 workspace 清洗 agency device 绑定（只保留 public 或目标 owner 自己的设备，
  fixed device 不可解析时降级 `member`），解析 slug 冲突（`-1..-99`），清
  `pinned`/`session_group_id`，单事务迁移 sessions/agents_to_sessions、
  topics/comments/mentions、messages + message child tables、threads、files/KB
  associations、cron/bot providers、tasks/children/briefs 与 plan links；
  held session 中的其他成员/无 agent 行保留并在 moved rows 上解绑 `session_id`；
  删除源 workspace `resource_permissions`，目标 public 时写入 `edit` 权限行。
- **Duplicate**：读取可见 live agent，生成新 `agt_` id 与随机 slug；复制
  title/description/tags/avatar/backgroundColor/plugins/chatConfig/fewShots/
  model/params/provider/systemRole/TTS/openingMessage/openingQuestions/pinned/
  sessionGroupId/agencyConfig/visibility 等配置子集；标题按
  `new_title → <title> (Copy) → Copy`；workspace 清 pin 并按目标 owner 清洗
  device 绑定；验证复制标题 ≤255。不复制 name/clientId/marketIdentifier/
  editorData/metadata/profile/societyId/virtual。
- **Trash**：`DeleteAgent` / `DeleteAgents` 通过 `TrashAgents` 单事务 stamp
  agents、live topics（排除 share visitor `sender_id`）与 topicless messages，
  写 `trash_items` root（title name→title、meta avatar/backgroundColor/childCount、
  workspace private、30 天 expires_at）与 topic/message children；pending transfer/copy
  job 阻断。
- **Restore**：`RestoreAgent` / `RestoreAgents` 清 agents 与已登记 children 的
  `deleted_at`/`is_deleted` 并删除 registry root（FK 级联 children）；保留 738
  既有 creator/owner/admin 编辑权限校验。
- **Purge / Empty**：`PurgeAgent(s)` 仅允许 trashed 可见行且 `CanEditAgent`，删除
  agent、registry（root/children）、源 `resource_permissions` 与空 session shell；
  删除前解绑存活 topic 下 moved agent 的 messages/threads 的 `agent_id`，避免 FK
  级联误删。`EmptyAgentTrash` 在 workspace member 仅清 `deleted_by_user_id` 为
  自己（或 root user 为自己）的根，owner/admin 清全部可见根。
- **API / 错误映射**：空白 `target_workspace_id` 归一化为 personal；
  `target_visibility` UNSPECIFIED 保留源行可见性；新增 store sentinels 映射为
  `AlreadyExists` / `FailedPrecondition` / `PermissionDenied`，`context` 取消/超时
  透传；所有错误信息保持 caller-safe。

## 5. 差异与缺口

1. **Transfer job / 异步 backfill**：本层在一个事务中同步重写 cascade 行，不创建
   `agent_history_jobs`、不返回 `transferJobId`、不启动 job runner；仅读取 pending
   jobs 做守卫。
2. **Transfer 未覆盖聚合**：未迁移 expertise domains/bindings、agent documents/VFS、
   agent spaces、connectors、knowledge mounts、quota bindings、agent skills 等；
   topic/task document links 直接清理而非按文档归属重挂；task checkpoint config
   不 remap；不投递通知、不 invalidate resource transfer request、不实现
   `transferAgentOwnership` 成员 handover。
3. **权限模型**：粗粒度规则为主，未接完整 workspace RBAC/`resource_permissions`
   `agent:update`/`agent:fork`/`agent:delete` 能力矩阵；admin 覆盖删除无需
   `acknowledgeOtherCreator`/`acknowledgeForeignContent`；transfer 目标 public
   `resource_permissions` 固定 `edit`，未支持 `targetAccessLevel` 兼容参数。
4. **Duplicate 范围**：只复制 agent 配置，不复制会话/消息历史、不创建 async copy
   job、不复制/映射 source attachment/session；不校验 `agent:fork` 独立能力码，
   仅要求 scope 写权限。
5. **Trash / Purge 外副作用**：未清理 agent documents/uploads/storage objects、
   inbound webhook、connectors、agent spaces、worktree cleanup schedule、share
   visitor rows；未提供 recycle-bin list/count、按 registry id restore/purge、
   project/visibility side filter；逐项 restore/purge 未加 trash router 的
   `deleted_by_user_id` 逐项守卫（仅 `EmptyAgentTrash` 对 member 过滤）。
6. **既有 LOBE-738 缺口保留**：`UpdateAgent` 仍为粗粒度 JSON 替换（无 deep merge/
   legacy graph/设备策略校验）、`ListAgents` 返回完整行、AgentAccount 不实现
   provider provision/email/inbox/credential 解密 API、未挂载 edge 路由与 cmd 装配、
   未实现 AgentRuntime/Cron/工具/MCP/LLM。
7. **数据库**：未新增迁移或改动既有 Node 源码；测试临时库前缀
   `lobe_native_agent_store_*` / `lobe_native_agent_api_*`，TestMain `DROP DATABASE
   ... WITH (FORCE)` 并检查本 run 无残留，不触碰 `lobechat_test_hl`。

## 6. 验证命令与原始输出

在功能提交 `933b9600d71ed3e250dd4e39d0c43d61c07bf988` 上执行（未 push）：

```text
$ go test -p 1 -count=1 ./internal/domain/agent/...
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	24.575s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.019s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.030s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	14.099s

[exit code: 0]

$ go vet ./internal/domain/agent/...

[exit code: 0]

$ PATH="$PWD/.tools/bin:$PATH" golangci-lint run ./internal/domain/agent/...
0 issues.

[exit code: 0]

$ go build ./...

[exit code: 0]

$ CGO_ENABLED=0 go build ./...

[exit code: 0]

$ make gen-check
cd proto && buf generate
sqlc generate

[exit code: 0]
```

临时库残留核对（`lobe_native_agent_*`）：

```text
$ docker exec lobe-postgres psql -U postgres -Atc \
    "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_agent_%' ORDER BY 1"
(无输出，0 行)
```

最终工作区清理：删除验证期使用的未跟踪 `.tools` 符号链接；docs-only 提交后
`git status --short` 无输出，HEAD 为该报告提交，未 push。
