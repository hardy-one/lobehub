# Layer 3 文档漂移清理交付报告（LOBE-834）

## 1. 基线与隔离

- 任务：LOBE-834（L3 文档漂移清理：更新过期 README 与交付报告表述）
- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支 `refactor/native-backend`）
- 基线 HEAD：`8b89827fbdcf760490088e4784c95f523623efca`
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-docs-drift-cleanup-aq`
- 本任务分支：`refactor/native-layer3-docs-drift-cleanup-aq`
- 范围：仅修改 `.md` 文档；不改 Go/proto/生成物/迁移；不写主线 worktree；未 push。

## 2. 当前事实基准

- 服务挂载：`internal/edge/assembly/runtime.go` / `internal/edge/assembly/README.md` §4，当前挂载 **71** 个有 RPC 的 ConnectRPC 服务；`lobehub.v1.integration.IntegrationService` 为空占位未挂载。
- Proto 统计（`proto/lobehub/v1/**/*.proto`）：72 个 service、**1036** 个 RPC；已挂载服务合计 1036 个 RPC。
- API key scope：`internal/edge/middleware/scope.go` 的 `DefaultScopeRules()` 当前为 **72** 条 service 规则（含 `IntegrationService` 占位 1 条）与 **41** 条 procedure override。
- 各域挂载数：identity 11/11；conversation 9/9；model 4/4（含 ModelService/GenerationService/UsageService/LLMGenerationTracingService）；knowledge 10/10（含 FileService/UploadService）；agent 10/10；workspace 13/13；integration 14/15（空占位 IntegrationService 除外）。

> LOBE-820 审计报告记录的是审计时（HEAD `2466f136fd2a`）的 68 挂载服务 / 887 RPC 口径；本任务按当前 HEAD 更新文档，不改写审计报告本身。

## 3. 逐文件改动与依据

### 3.1 identity

- `internal/domain/identity/api/README.md`：将“edge 路由尚未挂载本服务 / 未来中间件”改为已由 `runtime.go` 挂载、`internal/edge/middleware` 执行 API key scope；§9.3 改为当前挂载状态（11/11 服务已挂载，`ApiKeyService` 经 `NewApiKeyHandlerWithService` 装配，OpenAPI `/api/v1` 仍属 L5，workspace API key 限制/审计未实现）。依据：LOBE-820 I-7、`runtime.go`、`scope.go`。
- `docs/development/native-layer3-identity-{auth-b,notify-oidc-c,oauth-d,favorite-e}-report.md`：开头加“历史快照”注记，指向当前 identity README / edge assembly README；保留历史门禁数字。

### 3.2 conversation

- `internal/domain/conversation/README.md`：顶部摘要更新 `topicAnalysis` 已交付 store/app（无基线 ConnectRPC）、`topicGoal` 未实现、Topic 其余 RPC 已由 LOBE-798/813 交付（仅 hetero import 两个 RPC 仍缺）、统一跨域 TrashService 已由 LOBE-824 交付并挂载；各交付段落更新过期的 edge/cmd 挂载表述，保留真实延后项。
- `internal/domain/conversation/api/README.md`：§3 挂载方式改为当前已挂载；§6 更新已交付资源/RPC/回收站状态，移除 TopicDocument/TopicComment/TopicAnalysis 未实现及未挂载 edge 等过期表述；§9/§10/§11/§12/§13/§14/§15/§16/§17 更新“未挂载 edge/cmd”为已挂载，并保留细粒度 RBAC、通知/SSE、device gateway 等真实缺口。
- `internal/domain/conversation/store/README.md`：顶部说明后续已交付持久化能力；§4 加注并更新“其它表与 API”“TrashService 编排”过期项；§7/§8/§9/§11/§12 更新挂载与 TrashService 状态。
- `docs/development/native-layer3-conversation-trash-report.md`、`internal/domain/conversation/LOBE-792-delivery-report.md`、`LOBE-818-delivery-report.md`：添加历史快照注记，说明后续 LOBE-824 统一 TrashService 与 9/9 服务挂载；保留原文证据与数字。依据：LOBE-820 C-9。

### 3.3 model

- `internal/domain/model/api/README.md`：§8 澄清 edge 挂载与查询/反馈 RPC 已交付，仅模型运行时调用写入 `TracingService.Record` 属后续 L4 运行时任务。
- `internal/domain/model/app/tracing/README.md`：更新未覆盖项，ConnectRPC 端点已由 LOBE-657/681 交付并挂载。依据：LOBE-820 M-4、LOBE-822、`runtime.go`。


### 3.4 knowledge

- `internal/domain/knowledge/api/README.md`：§3 改为已由 `runtime.go` 挂载（10/10 服务含 FileService/UploadService）并更新 scope 中间件表述；§6 #14/#15、§7.3、§9.3.6、§10/§13 更新 FileService/UploadService/UserMemoryService 挂载与 edge authn 状态；§6 #3/#20/#24/#25 将“未接 edge withScopedPermission / API-key scope 中间件”改为 OSS 基线 no-op + 全局 edge scope 中间件已执行。依据：LOBE-820 K-9、`runtime.go`。
- `internal/domain/knowledge/wiring/README.md`：更新评论/分享交付与 knowledge 服务挂载状态，保留 Redis Manager 生命周期真实缺口。
- `internal/domain/knowledge/{DOC_WRITE,EXPERTISE,INGEST_C}_DELIVERY.md`：加历史快照注记或当前状态说明。
- `docs/development/native-layer3-knowledge-{fts-sync,file-b,cleanup-d,doc-social-d}-report.md`：开头加历史快照注记；FTS 报告注明 LOBE-757 已补 KB/file 触发器、LOBE-819 已补 messages/topics/user_memories 触发器。依据：LOBE-820 K-9、LOBE-819。

### 3.5 agent

- `internal/domain/agent/api/README.md`：§1 将未挂载改为当前已由 `runtime.go` 挂载（10/10 服务）。
- `internal/domain/agent/README.md`：各域差异段更新 edge/cmd 装配为已挂载，保留 AgentRuntime/Cron/Eval 执行等真实延迟项。依据：LOBE-820 A-5。
- `docs/development/native-layer3-agent-{lifecycle-b,quota-d,resources-c}-report.md`：添加历史快照注记。

### 3.6 workspace

- `internal/domain/workspace/api/README.md`：更新 WorkspaceService/Project/Task/Goal/Work/ProjectOps/WorkspaceAudit/TaskComment/TaskActivity 的挂载与中间件说明为 13/13 已由 `runtime.go` 挂载，保留功能缺口。
- `internal/domain/workspace/TASK_REPORT.md`：§7 更新 TaskService 已由 `runtime.go` 挂载（LOBE-763）。
- `internal/domain/workspace/store/README.md`：更新 Task/Work/Project Ops/WorkspaceAudit 挂载状态。
- `docs/development/native-layer3-workspace-project-{e,i}-report.md`：添加历史快照注记。依据：LOBE-820 W-9。


### 3.7 integration

- `internal/domain/integration/api/README.md`：更新为当前 14/15 个有 RPC 服务已挂载（空占位 IntegrationService 未挂载）；移除域 D/AgentMail 未挂载过期描述，保留 HTTP 回调/真实平台缺口。
- `internal/domain/integration/README.md`：更新 AgentMail 与域级挂载表述；明确 `tools/wiring` 尚未接入 `cmd/lobe-core`/AgentRuntime（当前基线一致）。
- `internal/domain/integration/tools/README.md`：顶部新增当前状态：五批 47 canonical identifier 已注册；Tier 1 36 个工具已由 LOBE-805/808/809/810 接入真实领域/PG 适配器；Tier 2/3 11 个仍为端口契约/fake；`tools/wiring` 尚未接入 cmd/AgentRuntime。
- `docs/development/native-layer3-batch-13-integration-report.md`：添加历史快照注记，说明第 14 批已合并 808/809/810 适配器，保留历史门禁数据。
- `internal/domain/integration/{MCP_CLIENT_ELICITATION,MCP_REMOTE_CONNECT,CONNECTOR_OAUTH_D,INBOUND_WEBHOOK_RULES,PLUGIN_SKILL_C,AGENT_MAIL_F,BUILTIN_TOOLS_WIRING}_DELIVERY.md`：添加历史快照注记，说明相关 ConnectRPC 已挂载（MCP 包作为领域库使用）与 tools/wiring 后续装配边界。依据：LOBE-820 G-12。

### 3.8 edge / 横切

- `internal/edge/assembly/README.md`：§4.1 更新 RPC 数 918 → **1036**，procedure override 39 → **41**（服务数 71 不变）。
- `docs/development/native-layer3-edge-traffic-matrix-report.md`：开头加“当前状态注记”，保留 68/883/70/39 历史审计口径，注明当前 71 服务/1036 RPC/72 service 规则/41 procedure override。
- `docs/development/native-layer3-edge-cmd-core-{report,b,c,d,e,f,g,h}-report.md` 与 `native-layer3-edge-assembly-i-report.md`：添加历史快照注记。


## 4. 门禁结果

环境：worktree 内，PATH 指向 `lobehub-native-rewrite/.tools/{bin,cargo/bin}` 与 `tools/ts/node_modules/.bin`，`GOMAXPROCS=4`、`nice -n 10` 串行执行（开跑时 load1 ≈ 15.22 / 16 核，available ≈ 21Gi）。

```text
=== go build ./... ===
BUILD_EXIT=0
=== go vet ./... ===
VET_EXIT=0
=== golangci-lint run ./... ===
0 issues.
LINT_EXIT=0
=== make gen-check ===
cd proto && buf generate
sqlc generate
GENCHECK_EXIT=0
```

文档范围核对：

```text
$ git diff --name-only | grep -v '\.md$'
(无输出，全部改动均为 .md 文件)
```

## 5. 备注

- 历史交付报告仅添加开头注记，未修改历史门禁原始输出、数字与证据。
- 未触碰主线 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`；未 push。
