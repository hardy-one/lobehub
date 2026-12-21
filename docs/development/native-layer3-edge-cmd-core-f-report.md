> **历史快照**：本文记录 LOBE-773 装配当时的挂载清单；当前状态见 `internal/edge/assembly/README.md`；历史门禁证据与数字保持原样。

# L3 装配 F 交付报告：`cmd/lobe-core` 挂载 Goal/Work/AgentQuota/DocSocial/KB Ops 服务（LOBE-773）

## 1. 基线与隔离

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 启动前确认基线 SHA：`0b1bc558697ff14dd6e3df2fa148ee77d905a29c`
  （`🔀 merge(edge): integrate Layer 3 cmd/lobe-core assembly E (LOBE-771)`）
  确认命令与原始输出：

  ```text
  $ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite rev-parse HEAD
  0b1bc558697ff14dd6e3df2fa148ee77d905a29c
  ```
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-edge-cmd-core-f`
- 本任务分支：`refactor/native-layer3-edge-cmd-core-f`
- 实现提交 SHA：`3661a5aff3f4fb7aac4f8abd017d0e053346b31b`
- 主 checkout `/home/hardy/Workspace/LobeHub/lobehub` 未改动；未 push。

在 LOBE-771 的 37 服务装配基础上，把 LOBE-766～770 中已交付的 10 个新
ConnectRPC 服务接入 `cmd/lobe-core` / `internal/edge/assembly`，累计挂载
47 个 edge ConnectRPC 服务。未改变任何业务域逻辑、proto 或生成物。

## 2. 交付文件

- `internal/edge/assembly/runtime.go`：新增 10 个 ConnectRPC 服务的
  `ServiceFactory` 注册与依赖注入（`KnowledgeBaseOpsService` 复用
  `KnowledgeBaseHandler` 实例，经 `OpsHandler` 挂载）。
- `internal/edge/assembly/assembly_pg_test.go`：真实 PG 测试补充 10 个新服务
  路径的未认证 401 注册断言、API Key 认证 200 / 参数校验 400 闭环，占位与内部
  服务保持 404。
- `cmd/lobe-core/e2e_pg_test.go`：真实 `run()` 与编译后二进制 smoke 补充 10 个
  新服务 401、健康检查 200、API Key 认证 200/参数校验 400、graceful shutdown
  与日志脱敏。
- `internal/edge/assembly/README.md`：服务总数/清单更新为 47，补充 LOBE-766～770
  新服务的依赖注入、环境变量与测试覆盖说明，占位/内部服务未挂载说明保持。
- `docs/development/native-layer3-edge-cmd-core-f-report.md`：本报告。

## 3. 新增挂载与依赖注入（10 个服务）

| ConnectRPC 服务 | 来源 | Handler / 装配注入 |
| --- | --- | --- |
| `lobehub.v1.workspace.GoalService` | LOBE-766 | `workspace/api.NewGoalHandler(db)`（Goal/Graph/Subscription/Share/Trace） |
| `lobehub.v1.workspace.WorkService` | LOBE-767 | `workspace/api.NewWorkHandler(db, workspace/app.WithClock(now))` |
| `lobehub.v1.agent.AgentQuotaService` | LOBE-768 | `agent/api.NewQuotaHandler(db, agent/api.WithClock(now))` |
| `lobehub.v1.agent.AgentCronJobService` | LOBE-768 | `agent/api.NewCronJobHandler(db, agent/api.WithClock(now))` |
| `lobehub.v1.agent.AgentHistoryJobService` | LOBE-768 | `agent/api.NewHistoryJobHandler(db, agent/api.WithClock(now))` |
| `lobehub.v1.knowledge.KnowledgeBaseOpsService` | LOBE-770 | 同一 `knowledge/api.NewKnowledgeBaseHandler(db)` 的 `OpsHandler` |
| `lobehub.v1.knowledge.DocumentCommentService` | LOBE-769 | `knowledge/api.NewDocumentCommentHandler(db, knowledge/api.WithSocialClock(now))` |
| `lobehub.v1.knowledge.DocumentLikeService` | LOBE-769 | `knowledge/api.NewDocumentLikeHandler(db, knowledge/api.WithSocialClock(now))` |
| `lobehub.v1.knowledge.DocumentShareService` | LOBE-769 | `knowledge/api.NewDocumentShareHandler(db, knowledge/api.WithSocialClock(now))` |
| `lobehub.v1.knowledge.FileShareService` | LOBE-769 | `knowledge/api.NewFileShareHandler(db, knowledge/api.WithSocialClock(now))` |

核对说明：

- LOBE-766 交付 `workspace.GoalService` 单一 service（包含 Goal 聚合以及
  Graph / Subscription / Share / Trace RPC），由 `NewGoalHandler` 完整挂载。
- LOBE-767 交付 `workspace.WorkService` 单一 service（Work/Version、
  ProjectWork、ProjectKnowledgeBase RPC），由 `NewWorkHandler` 挂载并注入 clock。
- LOBE-768 在 `agent_quota.proto` 新增三个独立 service
  （`AgentQuotaService` / `AgentCronJobService` / `AgentHistoryJobService`），
  逐一挂载并注入 clock。
- LOBE-769 在 `document_social.proto` 新增四个独立 service
  （`DocumentCommentService` / `DocumentLikeService` / `DocumentShareService` /
  `FileShareService`），逐一挂载并注入 social clock。
- LOBE-770 新增独立 `knowledge_base_ops.proto` 的 `KnowledgeBaseOpsService`
  （8 个 RPC），与 `KnowledgeService` 共享 `KnowledgeBaseHandler` 实例，经
  `OpsHandler` 挂载。
- LOBE-771 原有的 37 个服务继续保留；总挂载数 37 + 10 = 47。

## 4. 已挂载 / 未挂载清单

### 4.1 已挂载（47 个）

1. `lobehub.v1.identity.ResourcePermissionService`
2. `lobehub.v1.identity.IdentityService`
3. `lobehub.v1.identity.ApiKeyService`
4. `lobehub.v1.identity.AuthService`
5. `lobehub.v1.identity.NotificationService`
6. `lobehub.v1.identity.OauthAppService`
7. `lobehub.v1.identity.OauthHandoffService`（公开服务）
8. `lobehub.v1.identity.PushTokenService`
9. `lobehub.v1.model.LLMGenerationTracingService`
10. `lobehub.v1.agent.AgentService`
11. `lobehub.v1.agent.AgentDocumentService`
12. `lobehub.v1.agent.AgentShareService`
13. `lobehub.v1.agent.AgentLabelService`
14. `lobehub.v1.agent.AgentQuotaService`（本任务新增，LOBE-768）
15. `lobehub.v1.agent.AgentCronJobService`（本任务新增，LOBE-768）
16. `lobehub.v1.agent.AgentHistoryJobService`（本任务新增，LOBE-768）
17. `lobehub.v1.conversation.ConversationService`
18. `lobehub.v1.conversation.TrashService`
19. `lobehub.v1.workspace.WorkspaceService`
20. `lobehub.v1.workspace.ProjectService`
21. `lobehub.v1.workspace.ProjectWorkingDirectoryService`
22. `lobehub.v1.workspace.TaskService`
23. `lobehub.v1.workspace.GoalService`（本任务新增，LOBE-766）
24. `lobehub.v1.workspace.WorkService`（本任务新增，LOBE-767）
25. `lobehub.v1.knowledge.KnowledgeService`
26. `lobehub.v1.knowledge.KnowledgeBaseOpsService`（本任务新增，LOBE-770）
27. `lobehub.v1.knowledge.DocumentCommentService`（本任务新增，LOBE-769）
28. `lobehub.v1.knowledge.DocumentLikeService`（本任务新增，LOBE-769）
29. `lobehub.v1.knowledge.DocumentShareService`（本任务新增，LOBE-769）
30. `lobehub.v1.knowledge.FileShareService`（本任务新增，LOBE-769）
31. `lobehub.v1.knowledge.UserMemoryService`
32. `lobehub.v1.knowledge.ExpertiseService`
33. `lobehub.v1.knowledge.FileService`
34. `lobehub.v1.knowledge.UploadService`
35. `lobehub.v1.integration.DeviceService`
36. `lobehub.v1.integration.ConnectorService`
37. `lobehub.v1.integration.ConnectorOAuthService`
38. `lobehub.v1.integration.ConnectorToolService`
39. `lobehub.v1.integration.ConnectorScopeService`
40. `lobehub.v1.integration.InboundWebhookService`
41. `lobehub.v1.integration.AgentBotProviderService`
42. `lobehub.v1.integration.SystemBotProviderService`
43. `lobehub.v1.integration.MessengerInstallationService`
44. `lobehub.v1.integration.MessengerAccountLinkService`
45. `lobehub.v1.integration.AgentInboxService`
46. `lobehub.v1.integration.PluginService`
47. `lobehub.v1.integration.SkillService`

`ResourcePermissionService` 与 `LLMGenerationTracingService` 由 `edge/server.New`
必填参数挂载，其余 45 个由 `ServiceFactory` 经 `Options.Services` 挂载。

认证属性：清单中除 `lobehub.v1.identity.OauthHandoffService` 为公开服务（无凭证
可调用，未认证验证 200）外，其余 46 个已挂载服务均要求 API Key 认证，未认证请求
返回 HTTP 401 Connect `unauthenticated`。

### 4.2 明确未挂载

| 服务 | 原因 |
| --- | --- |
| `lobehub.v1.integration.IntegrationService` | Layer 0 空占位 proto（无 RPC），尚无业务 handler |
| `lobehub.v1.model.ModelService` | Layer 0 空占位 proto（无 RPC），尚无业务 handler |
| `lobehub.internal.v1.WorkerService` | 内部 worker gRPC 服务，由 Rust `lobe-worker` 提供，不属于 edge 面 |

## 5. 环境变量

没有新增必填环境变量。

- 必填：`DATABASE_URL`、`KEY_VAULTS_SECRET`
- 可选：`KEY_VAULTS_FALLBACK_SECRET`、`LOBE_CORE_ADDR`（回退 `HOST`/`PORT`）、
  `LOBE_CORE_SHUTDOWN_TIMEOUT`、`LOBE_CORE_TRUSTED_PROXIES`、
  `LOBE_CORE_TRACING_DIR`、`NODE_ENV`、`ENABLE_LLM_GENERATION_TRACING_S3`、`S3_*`、
  `COMFYUI_DEFAULT_URL`、`OIDC_ENABLE_API_SCOPES`
- `ENABLE_OIDC` / `JWKS_KEY` 继续显式拒绝。
- 本任务新增挂载的 10 个服务均只依赖 PostgreSQL 与注入 clock（`GoalService`
  使用 handler 默认 clock），不新增必填变量；`KnowledgeBaseOpsService` 与
  `KnowledgeService` 复用同一 `KnowledgeBaseHandler` 实例。

完整清单见 `internal/edge/assembly/README.md` §3。

## 6. 测试覆盖

- 真实 PG 临时库：`cmd/lobe-core` 使用
  `lobe_native_edge_cmdcore_<pid>_<token>_main`，`internal/edge/assembly` 使用
  `lobe_native_edge_assembly_<pid>_<token>_main`；均运行 Goose 全量迁移、结束
  `DROP DATABASE ... WITH (FORCE)` 并只检查本次 run 前缀残留，不触碰
  `lobechat_test_hl`。
- `internal/edge/assembly`：47 个已挂载服务路径全部验证非 404；其中 46 个需要认证
  的服务未认证返回 Connect `unauthenticated`（401），公开 `OauthHandoffService`
  无凭证 `OauthHandoffExists` 返回 200；占位/内部服务（`IntegrationService`、
  `ModelService`、`WorkerService`）保持 404；API Key 认证闭环覆盖既有服务、新增
  `GoalService` / `WorkService` / `AgentCronJobService` / `AgentHistoryJobService`
  返回 200，以及 `AgentQuotaService` / `DocumentCommentService` /
  `DocumentLikeService` / `DocumentShareService` / `FileShareService` /
  `KnowledgeBaseOpsService` 经认证后返回参数校验 400（`invalid_argument`，证明
  已通过认证进入 handler）；health、ComfyUI 401、graceful shutdown、ExtraRoutes、
  不可达 DB 与 S3 配置失败路径继续通过。
- `cmd/lobe-core`：真实 `run()` 启动、监听地址解析、`/healthz` 200、34 个
  新增/既有服务路径 401（非 404）、公开 `OauthHandoffService` 200、API Key 认证
  访问既有服务与新增服务（200 与参数校验 400）、未知路径 404、上下文取消后优雅
  停机；`TestBinarySmokeNewServices` 编译真实二进制并验证 health 200、10 个新服务
  未认证 401、API Key 认证 200、参数校验 400、`SIGTERM` 退出码 0 与日志不泄漏
  secret。

## 7. 验证命令与原始输出

以下输出来自实现提交 `3661a5aff3f4fb7aac4f8abd017d0e053346b31b` 后的工作树；
本报告提交后工作树保持干净。

### 7.1 静态门禁、vet、lint、双构建、`make gen-check`

```text
== go vet ==
exit=0
== golangci-lint ==
0 issues.
exit=0
== go build ==
exit=0
== cgo0 build ==
exit=0
== gen-check ==
cd proto && buf generate
sqlc generate
exit=0
```

说明：`go vet` / `golangci-lint` 作用域为 `./cmd/lobe-core/... ./internal/edge/...`；
`make gen-check` 使用的 `buf` / `sqlc` 等固定版本工具来自
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/{bin,cargo/bin}`
与 `tools/ts/node_modules/.bin`，通过 PATH 注入。`git diff --exit-code` 与
untracked 检查均通过（exit 0）。

### 7.2 验收测试（真实 PG、`-p 1`）

```text
== go test ==
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.231s
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.039s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	2.094s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.628s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.785s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.041s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.307s
exit=0
```

命令：`go test -timeout 10m -p 1 -count=1 ./cmd/lobe-core/... ./internal/edge/...`

### 7.3 路由注册 / 认证 focus（真实 PG）

```text
== assembly focused ==
--- PASS: TestRuntimeRegistersAllDeliveredServices (0.03s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/workspace.GoalService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/workspace.WorkService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/agent.AgentQuotaService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/agent.AgentCronJobService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/agent.AgentHistoryJobService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/knowledge.KnowledgeBaseOpsService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/knowledge.DocumentCommentService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/knowledge.DocumentLikeService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/knowledge.DocumentShareService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/knowledge.FileShareService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/placeholder_and_internal_services_stay_unmounted (0.00s)
--- PASS: TestRuntimeAuthenticatedAPIKeyRequest (0.09s)
--- PASS: TestRuntimeServeGracefulShutdown (0.01s)
PASS
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	1.967s
assembly_exit=0

== cmd focused ==
--- PASS: TestRunServesHealthNewServicesAndGracefulShutdown (0.08s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/workspace.GoalService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/workspace.WorkService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/agent.AgentQuotaService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/agent.AgentCronJobService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/agent.AgentHistoryJobService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/knowledge.KnowledgeBaseOpsService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/knowledge.DocumentCommentService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/knowledge.DocumentLikeService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/knowledge.DocumentShareService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/knowledge.FileShareService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/api_key_authenticated_new_knowledge_and_connector_services (0.05s)
--- PASS: TestBinarySmokeNewServices (2.18s)
    --- PASS: TestBinarySmokeNewServices/workspace.GoalService (0.00s)
    --- PASS: TestBinarySmokeNewServices/workspace.WorkService (0.00s)
    --- PASS: TestBinarySmokeNewServices/agent.AgentQuotaService (0.00s)
    --- PASS: TestBinarySmokeNewServices/agent.AgentCronJobService (0.00s)
    --- PASS: TestBinarySmokeNewServices/agent.AgentHistoryJobService (0.00s)
    --- PASS: TestBinarySmokeNewServices/knowledge.KnowledgeBaseOpsService (0.00s)
    --- PASS: TestBinarySmokeNewServices/knowledge.DocumentCommentService (0.00s)
    --- PASS: TestBinarySmokeNewServices/knowledge.DocumentLikeService (0.00s)
    --- PASS: TestBinarySmokeNewServices/knowledge.DocumentShareService (0.00s)
    --- PASS: TestBinarySmokeNewServices/knowledge.FileShareService (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_GoalService.ListGoals (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_WorkService.ListWorks (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_AgentCronJobService.ListAgentCronJobs (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_AgentHistoryJobService.ListAgentHistoryJobs (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_validation_AgentQuotaService.ListQuotaWindows (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_validation_KnowledgeBaseOpsService.GetKnowledgeTreeHealth (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_validation_DocumentCommentService.Summary (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_validation_DocumentLikeService.Summary (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_validation_DocumentShareService.GetDocumentShare (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_validation_FileShareService.GetShareSettings (0.00s)
PASS
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.190s
cmd_exit=0
```

### 7.4 真实二进制 HTTP probe 原始输出

以下为编译后的 `lobe-core` 二进制连接临时 PostgreSQL 库
`lobe_native_edge_accept_*`（已清理）后实际执行的健康检查、新服务未认证 401、
API Key 认证 200/参数校验 400、占位/未知路径 404 与 SIGTERM 优雅停机输出：

```text
== build lobe-core ==
build_exit=0
== listening addr = 127.0.0.1:39869 ==
== health / unauthenticated / authenticated / placeholder probes ==
health | GET /healthz -> HTTP 200 | body={"status":"ok"}
unauth | POST /lobehub.v1.workspace.GoalService/ListGoals -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.workspace.WorkService/ListWorks -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.agent.AgentQuotaService/ListQuotaWindows -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.agent.AgentCronJobService/ListAgentCronJobs -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.agent.AgentHistoryJobService/ListAgentHistoryJobs -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.knowledge.KnowledgeBaseOpsService/GetKnowledgeTreeHealth -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.knowledge.DocumentCommentService/Summary -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.knowledge.DocumentLikeService/Summary -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.knowledge.DocumentShareService/GetDocumentShare -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.knowledge.FileShareService/GetShareSettings -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
auth | POST /lobehub.v1.workspace.GoalService/ListGoals -> HTTP 200 | body={}
auth | POST /lobehub.v1.workspace.WorkService/ListWorks -> HTTP 200 | body={}
auth | POST /lobehub.v1.agent.AgentCronJobService/ListAgentCronJobs -> HTTP 200 | body={}
auth | POST /lobehub.v1.agent.AgentHistoryJobService/ListAgentHistoryJobs -> HTTP 200 | body={}
auth-validation | POST /lobehub.v1.agent.AgentQuotaService/ListQuotaWindows -> HTTP 400 | body={"code":"invalid_argument","message":"account id is required"}
auth-validation | POST /lobehub.v1.knowledge.KnowledgeBaseOpsService/GetKnowledgeTreeHealth -> HTTP 400 | body={"code":"invalid_argument","message":"knowledgeBaseId is required"}
auth-validation | POST /lobehub.v1.knowledge.DocumentCommentService/Summary -> HTTP 400 | body={"code":"invalid_argument","message":"workspace scope is required"}
auth-validation | POST /lobehub.v1.knowledge.DocumentLikeService/Summary -> HTTP 400 | body={"code":"invalid_argument","message":"workspace scope is required"}
auth-validation | POST /lobehub.v1.knowledge.DocumentShareService/GetDocumentShare -> HTTP 400 | body={"code":"invalid_argument","message":"documentId is required"}
auth-validation | POST /lobehub.v1.knowledge.FileShareService/GetShareSettings -> HTTP 400 | body={"code":"invalid_argument","message":"fileId is required"}
placeholder | POST /lobehub.v1.integration.IntegrationService/Ping -> HTTP 404 | body=404 page not found
placeholder | POST /lobehub.v1.model.ModelService/Ping -> HTTP 404 | body=404 page not found
placeholder | POST /lobehub.internal.v1.WorkerService/Ping -> HTTP 404 | body=404 page not found
unknown | POST /lobehub.v1.unknown.UnknownService/Ping -> HTTP 404 | body=404 page not found
== send SIGTERM ==
process_exit=0
== server log ==
time=2026-12-21T17:05:17.506+08:00 level=INFO msg="lobe-core runtime assembled" addr=127.0.0.1:0 tracing_store=file authn=api_key browser_session=disabled oidc=disabled key_vaults=enabled comfyui_webapi=true extra_routes=0 shutdown_timeout=5s
time=2026-12-21T17:05:17.506+08:00 level=INFO msg="lobe-core listening" addr=127.0.0.1:39869
time=2026-12-21T17:05:17.782+08:00 level=INFO msg="lobe-core stopped"
== db residue ==
edge_db_count=0
lobechat_test_hl=lobechat_test_hl
```

### 7.5 临时库残留检查

```text
== db residue ==
edge_count=0
== lobechat_test_hl ==
lobechat_test_hl
```

`lobe_native_edge_*` 临时库无残留；`lobechat_test_hl` 未被触碰。

## 8. 缺口与未做

- `IntegrationService`、`ModelService` 仍是空占位 proto，保持不挂载；`WorkerService`
  属内部 gRPC 面，由 Rust `lobe-worker` 提供，不挂到 edge；
- 浏览器 Session / OIDC 登录认证仍未交付，`ENABLE_OIDC` / `JWKS_KEY` 继续显式拒绝；
- 不启动 Redis / River / Rust worker / 外部 Provider，不执行迁移，不实现 TLS / 容器部署；
- 未改任何 domain 业务逻辑、proto 或生成物。
