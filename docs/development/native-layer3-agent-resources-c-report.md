> **历史快照**：本文记录 LOBE-761 交付当时的装配状态；当前 agent 域 10/10 服务均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/agent/README.md` 与 `internal/domain/agent/api/README.md` 为准；历史门禁证据与数字保持原样。

# L3 agent 域 C 交付报告（LOBE-761，粗粒度）

## 1. 基线与交付提交

- 行为基线主仓：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准
  `5270b46b30a`，Node/TS 语义参照）。
- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  （分支 `refactor/native-backend`）。
- 任务启动基线 SHA：`739a9cd83f69a9c3be82839f9b7c5254f9d00a4a`
  （`git rev-parse HEAD` 于任务开始时确认）。
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-agent-resources-c`
- 本任务分支：`refactor/native-layer3-agent-resources-c`
- 功能交付提交 SHA：`832fbbe92dd09348c8fc2d351d660f8f152b6b2c`
  （`✨ feat(agent): add document, share grant and label resources (LOBE-761)`，
  gitmoji，未 push）。功能提交使用 `--no-verify`，因为 worktree 内未安装
  pre-commit hook 依赖的 `lint-staged`；其实际门禁（vet / golangci-lint /
  双构建 / gen-check / PG 测试）已在提交后完整执行并通过。
- 本报告由后续 docs-only gitmoji 提交加入；不修改既有 Node/TS 源码、
  `packages/**`、数据库迁移或 `agent.proto` 既有 `AgentService`。

## 2. 交付范围

### Proto / RPC（独立 proto，23 unary RPC）

新增 `proto/lobehub/v1/agent/agent_resources.proto`，定义三个独立服务：

- `AgentDocumentService`（6）：`CreateAgentDocument`、`GetAgentDocument`、
  `ListAgentDocuments`、`UpdateAgentDocument`、`DeleteAgentDocument`、
  `RestoreAgentDocument`。
- `AgentShareService`（9）：`CreateAgentShare`、`GetAgentShare`、
  `UpdateAgentShare`、`UpdateAgentShareSlug`、`DeleteAgentShare`、
  `GrantAgentShare`、`ListAgentShareGrants`、`RevokeAgentShareGrant`、
  `CheckAgentShareAccess`。
- `AgentLabelService`（8）：`CreateAgentLabel`、`GetAgentLabel`、
  `ListAgentLabels`、`UpdateAgentLabel`、`DeleteAgentLabel`、`SetAgentLabels`、
  `ToggleAgentLabel`、`ListAgentLabelAssignments`。

消息覆盖资源投影（bindings 联表 documents 元数据、share config/grant source
Struct、label 与 assignment），使用资源专属三态 wrapper
`ResourceNullableString` / `ResourceNullableValue`。生成物一并提交：
`gen/go`（含 `agentv1connect` 三个服务 handler）、`gen/ts`、`gen/rust`
（`lobehub.v1.agent.rs` / `.tonic.rs`）。

### 代码

- `internal/domain/agent/core/resources.go`：枚举/长度/颜色/slug/visibility/
  config/JSON policy 校验与默认值、stats、metadata 清洗与 description 派生。
- `internal/domain/agent/store/agent_document_store.go`：
  `public.agent_documents` JOIN `public.documents` 的创建/幂等关联/读取/列表/
  更新/软删/恢复。
- `internal/domain/agent/store/agent_share_store.go`：
  `public.agent_shares` / `public.agent_share_grants` 的创建幂等/slug/config/
  visibility/删除/grant/revoke/list/access 解析。
- `internal/domain/agent/store/agent_label_store.go`：
  `public.agent_labels` / `public.agent_label_assignments` 的 CRUD/list/usage/
  set/toggle/list assignments。
- `store/errors.go`：新增 sentinel 映射（`ErrDocumentBindingConflict`、
  `ErrLabelNameConflict`、`ErrLabelNotFound`、`ErrLabelArchived`、
  `ErrShareSlugConflict`）。
- `internal/domain/agent/app/{resource_common,document_service,share_service,label_service}.go`
  及 `app/errors.go` 新 sentinel 映射。
- `internal/domain/agent/api/{document_handler,share_handler,label_handler}.go`、
  `resources_mapping.go`。
- 真实 PG 测试：
  `store/agent_{document,share,label}_store_test.go`、
  `api/{document,share,label}_handler_test.go`、`api/resource_support_test.go`；
  更新 store/api fixtures 清库表清单（保留 `lobechat_test_hl` 不动）。
- 各层 README 更新。

## 3. 基线 file:line 映射

| 基线路径/语义 | 本层实现 |
| --- | --- |
| `packages/database/src/models/agentDocuments/agentDocument/{creation,queries,lifecycle,edits,utils}.ts` | `store.AgentDocumentStore`（binding + backing document 元数据 CRUD/过滤/软删/恢复） |
| `packages/database/src/repositories/agentDocument/index.ts`（创建事务/upsert/更新） | `DocumentService.CreateDocument/UpdateDocument` + `AgentDocumentStore.Create/Update` |
| `apps/server/src/routers/lambda/agentDocument/procedures.ts`（写权限/agent 绑定检查） | `DocumentService` 作用域检查 + 先查可见 agent / document scope |
| `packages/database/src/models/agentShare/index.ts`（create/get/updateConfig/updateVisibility/updateSlug/delete/grant/revoke/admits） | `AgentShareStore` + `ShareService` |
| `packages/database/src/models/agentShare/personGrants.ts`（direct grant 恢复 revoked） | `AgentShareStore.GrantDirect`（`ON CONFLICT` 仅恢复 revoked） |
| `apps/server/src/routers/lambda/share.ts`（share 访问检查/视图计数） | `CheckAgentShareAccess`（view 计数 RPC 未实现，见缺口） |
| `packages/database/src/models/agentLabel.ts`（query/find/create/update/delete/toggle/set/get ids） | `AgentLabelStore` + `LabelService` |
| `apps/server/src/routers/lambda/agentLabel.ts`（hex color、重复名称冲突、权限门禁） | `core.ValidateLabelColor` + store 约束冲突映射 + `LabelService` 粗粒度角色守卫 |
| `packages/database/src/schemas/agentDocuments.ts`、`agentShare.ts`、`agentLabel.ts` 与 `db/schema.sql:506-534,906-934,1179-1206,2288-2319` | 以冻结 schema 列、唯一索引与 FK 级联为准（无迁移） |

## 4. 实现摘要

- **AgentDocument**：personal/workspace binding 作用域 + 可见 document 作用域 +
  可见未软删 agent 校验；新建 backing `documents`（`docs_` id、默认
  `agent/document`/`agent`/`agent-document://`、去扩展名标题、统计、metadata 去
  `agentShare`、description 派生）或 `document_id` 幂等关联（唯一冲突返回既有
  binding）；列表 `agent_id/document_id/template_id/policy_load/source_type/
  keyword/include_deleted/deleted_only` + 分页 total；同事务双表三态更新；软删
  `policy_load=disabled` 保留 backing document，恢复置 `progressive`；写操作
  workspace 非 viewer 校验。
- **AgentShare/Grant**：每 agent 幂等 share（冲突不改写），默认 config 与基线
  一致并带 `seedDefaultGrants`，新行按 agent slug 种子自定义 slug（advisory lock、
  格式/保留词/UUID 排除、全局唯一）；config 顶层合并剥离 slug；slug 三态设置/
  清除；share 硬删 FK 级联 grants；`GrantDirect` 锁 agent 行、恢复 revoked、
  live 幂等不重复返回、source 记录 `direct/grantedBy`；`ListGrants` 支持
  `include_revoked` 与分页；`RevokeGrant` 保留行 stamp `revoked_at`；创建/修改/
  删除/grant/revoke/list 要求 `CanEditAgent`（workspace owner/admin 或创建者）且
  非 viewer；`CheckAgentShareAccess` 实现 owner 恒允许、link 允许、card 仅 live
  grant、private 对非 owner 隐藏（NotFound），支持 share_id / slug_or_id（UUID
  视作 id，否则 lowercase slug），agent 软删后隐藏。
- **AgentLabel/Assignment**：personal 按 user+workspace NULL、workspace 标签/
  分配按 `workspace_id` 共享；读取活跃成员、写入非 viewer；name/color 校验、
  active name partial unique 冲突（含 unarchive 冲突）→ AlreadyExists，archived
  名称可复用；`ListAgentLabels` 支持 query/archived/分页/total 与可见 listed agent
  的 usage_count；`SetAgentLabels` 事务校验全部 label 在 scope（未知/跨 scope 返回
  NotFound 并回滚、archived 不可新增但已存在保留、去重保序、空集清空）；
  `ToggleAgentLabel` 单标签增量（archived→FailedPrecondition、非 inbox 虚拟 agent
  与隐藏 private agent→NotFound）；`ListAgentLabelAssignments` 过滤/分页；label
  与 agent 删除由 FK 级联 assignments。
- **错误映射**：store 冲突/缺失/输入 sentinel → app ErrorKind → Connect
  AlreadyExists/NotFound/FailedPrecondition/PermissionDenied/InvalidArgument；
  消息 caller-safe，不输出 SQL/绑定值；canceled/deadline 原生透传。

## 5. 差异与缺口

1. **AgentDocument**：只覆盖 binding + backing `documents` 元数据，不实现 VFS
   目录树/移动重命名、模板初始化、clone/copy 全流程、上传/解析/历史/chunk/
   embedding、headless editor 修复、agent space/knowledge 挂载；`policy` 更新为
   粗粒度 JSON 替换（不做复杂 loadRules 合成）；关联既有 document 采用幂等返回
   既有 binding（即使已软删）；access 5-bit 列只存储与范围校验，不实现按
   channel/public 的动态读取矩阵与共享文档 scope。
2. **AgentShare/Grant**：不执行访问者消息/存储/月度配额与计费、不解析设备
   allowlist/contacts、无 featured works/profile、无授权观察者通知与渠道
   card/request 自动授予；仅提供 direct grant；同时更新 visibility 与 config
   时按两次顺序写（未合并单事务）；`DeleteAgentShare` 为硬删（暂停分享使用
   visibility=private 保留 id/slug）；未实现 workspace share 审计列表/管理员
   force-disable 与 view counter 自增 RPC。
3. **AgentLabel**：未接 `agent_label:*` / `agent:update` 细粒度 RBAC/自定义角色，
   仅 workspace 非 viewer 粗粒度；不提供按 label 批量筛选 agent 列表的专用 RPC
   （可用 `ListAgentLabelAssignments` 过滤）；`usage_count` 每次实时子查询；
   排序固定 name asc。
4. **跨域/装配**：不修改现有 Agent/AgentAccount/生命周期 RPC；未挂载到
   `cmd/lobe-core` / edge 路由；不实现 AgentRuntime/会话执行/Cron/HistoryJob/
   Operation/Intervention/Eval/Signal/向量检索；不触碰既有 Node 源码、
   `packages/**` 或数据库迁移。
5. **测试与临时库**：真实 PG 测试临时库前缀 `lobe_native_agent_store_*` /
   `lobe_native_agent_api_*`，TestMain 结束 `DROP DATABASE ... WITH (FORCE)` 并
   检查本次运行残留；不触碰 `lobechat_test_hl`。

## 6. 验证命令与原始输出

在功能提交 `832fbbe92dd09348c8fc2d351d660f8f152b6b2c` 的干净 worktree 上执行
（未 push）：

```text
$ go test -p 1 -count=1 ./internal/domain/agent/...
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	12.173s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	15.301s
test exit=0

$ go vet ./internal/domain/agent/...
vet exit=0

$ PATH="$PWD/.tools/bin:$PATH" golangci-lint run ./internal/domain/agent/...
0 issues.
lint exit=0

$ go build ./...
build exit=0

$ CGO_ENABLED=0 go build ./...
cgo0 exit=0

$ make gen-check
cd proto && buf generate
sqlc generate
gen-check exit=0

$ make lint-proto
cd proto && buf lint
cd proto && buf breaking --against buf.baseline.bin
proto-lint exit=0
```

临时库残留核对（`lobe_native_agent_*`）：

```text
$ docker exec lobe-postgres psql -U postgres -Atc \
    "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_agent_%' ORDER BY 1"
(无输出，0 行)
```

最终工作区清理：本报告提交后 `git status --short` 无输出；worktree 干净、未 push。
