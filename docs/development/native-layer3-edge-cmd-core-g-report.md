> **历史快照**：本文记录 LOBE-780 装配当时的挂载清单；当前状态见 `internal/edge/assembly/README.md`；历史门禁证据与数字保持原样。

# L3 装配 G 交付报告：`cmd/lobe-core` 挂载 Project Ops/AgentOperation/Channel/OauthServer 服务（LOBE-780）

## 1. 基线与隔离

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 启动前确认基线 SHA：`42dfcf782aae5b4d39f55f1675f9d02fd8ecd52b`
  （`🔀 merge(identity): integrate Layer 3 identity OAuth server D (LOBE-778)`）
  确认命令与原始输出：

  ```text
  $ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite rev-parse HEAD
  42dfcf782aae5b4d39f55f1675f9d02fd8ecd52b
  $ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite branch --show-current
  refactor/native-backend
  ```

- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-edge-cmd-core-g`
- 本任务分支：`refactor/native-layer3-edge-cmd-core-g`
- 实现提交 SHA：`02c5cd008eeb3a1c7c9d60eb393cf693496a3ebd`
- 主 checkout `/home/hardy/Workspace/LobeHub/lobehub` 未改动；未 push。

在 LOBE-773 的 47 服务装配基础上，把 LOBE-774～778 中已交付的 8 个新
ConnectRPC 服务接入 `cmd/lobe-core` / `internal/edge/assembly`，累计挂载
55 个 edge ConnectRPC 服务。未改变任何业务域逻辑、proto 或生成物。

## 2. 交付文件

- `internal/edge/assembly/runtime.go`：新增 8 个 ConnectRPC 服务的
  `ServiceFactory` 注册与依赖注入（4 个 Project Ops 服务共享同一
  `ProjectOpsHandler`；`OauthServerService` 注入 clock 与 KeyVaults hash secrets）。
- `internal/domain/workspace/api/project_ops_handler.go`：为既有
  `ProjectOpsHandler` 补充 `ReviewServiceHandler` / `SiteServiceHandler` /
  `AgentServiceHandler` / `ChatGroupServiceHandler` 四个单服务工厂方法
  （与 `ProjectHandler.WorkingDirectoryHandler` 同形，不改变业务行为）。
- `internal/edge/assembly/assembly_pg_test.go`：真实 PG 测试补充 8 个新服务
  路径的未认证 401 注册断言、API Key 认证 200 / 参数校验 400 闭环，占位与内部
  服务保持 404。
- `cmd/lobe-core/e2e_pg_test.go`：真实 `run()` 与编译后二进制 smoke 补充 8 个
  新服务 401、健康检查 200、API Key 认证 200 / 参数校验 400、占位/内部服务 404、
  graceful shutdown 与日志脱敏。
- `internal/edge/assembly/README.md`：服务总数/清单更新为 55，补充 LOBE-774～778
  新服务的依赖注入、环境变量与测试覆盖说明，占位/内部服务未挂载说明保持。
- `docs/development/native-layer3-edge-cmd-core-g-report.md`：本报告。

## 3. 新增挂载与依赖注入（8 个服务）

| ConnectRPC 服务 | 来源 | Handler / 装配注入 |
| --- | --- | --- |
| `lobehub.v1.workspace.ProjectReviewService` | LOBE-774 | `workspace/api.NewProjectOpsHandler(db, workspace/app.WithClock(now))` 的 `ReviewServiceHandler` |
| `lobehub.v1.workspace.ProjectSiteService` | LOBE-774 | 同一 `ProjectOpsHandler` 的 `SiteServiceHandler` |
| `lobehub.v1.workspace.ProjectAgentService` | LOBE-774 | 同一 `ProjectOpsHandler` 的 `AgentServiceHandler` |
| `lobehub.v1.workspace.ProjectChatGroupService` | LOBE-774 | 同一 `ProjectOpsHandler` 的 `ChatGroupServiceHandler` |
| `lobehub.v1.agent.OperationService` | LOBE-775 | `agent/api.NewOperationHandler(db, agent/api.WithClock(now))` |
| `lobehub.v1.agent.InterventionService` | LOBE-775 | `agent/api.NewInterventionHandler(db, agent/api.WithClock(now))` |
| `lobehub.v1.conversation.ChannelService` | LOBE-776 | `conversation/api.NewChannelHandler(db)` |
| `lobehub.v1.identity.OauthServerService` | LOBE-778 | `identity/api.NewOauthServerHandler(db, WithOAuthServerClock(now), WithOAuthServerHashSecrets(KEY_VAULTS_SECRET/FALLBACK))` |

核对说明：

- LOBE-774 在 `project_ops.proto` 新增四个独立 service
  （`ProjectReviewService` / `ProjectSiteService` / `ProjectAgentService` /
  `ProjectChatGroupService`），由同一 `ProjectOpsHandler` 实现，分别经四个
  `ServiceFactory` 挂载。
- LOBE-775 在 `agent_operation.proto` 新增两个独立 service
  （`OperationService` / `InterventionService`），逐一挂载并注入 clock。
- LOBE-776 在 `channel.proto` 新增 `ChannelService` 单一 service
  （Channels/Messages/Threads/Reactions/Pins/Favorites），由
  `NewChannelHandler` 完整挂载。
- LOBE-778 在 `oauth_server.proto` 新增 `OauthServerService` 单一 service
  （31 个 unary RPC），注入 clock 与 `WithOAuthServerHashSecrets`，
  复用已校验的 `KEY_VAULTS_SECRET` / `KEY_VAULTS_FALLBACK_SECRET`。
- LOBE-777 为 knowledge 入库管线接线，未新增 ConnectRPC service/proto；
  既有 `UploadService` / `FileService` / `KnowledgeService` 已在装配 F 挂载。
- LOBE-773 原有的 47 个服务继续保留；总挂载数 47 + 8 = 55。

## 4. 已挂载 / 未挂载清单

### 4.1 已挂载（55 个）

1. `lobehub.v1.identity.ResourcePermissionService`
2. `lobehub.v1.identity.IdentityService`
3. `lobehub.v1.identity.ApiKeyService`
4. `lobehub.v1.identity.AuthService`
5. `lobehub.v1.identity.NotificationService`
6. `lobehub.v1.identity.OauthAppService`
7. `lobehub.v1.identity.OauthHandoffService`（公开服务）
8. `lobehub.v1.identity.PushTokenService`
9. `lobehub.v1.identity.OauthServerService`（本任务新增，LOBE-778）
10. `lobehub.v1.model.LLMGenerationTracingService`
11. `lobehub.v1.agent.AgentService`
12. `lobehub.v1.agent.AgentDocumentService`
13. `lobehub.v1.agent.AgentShareService`
14. `lobehub.v1.agent.AgentLabelService`
15. `lobehub.v1.agent.AgentQuotaService`
16. `lobehub.v1.agent.AgentCronJobService`
17. `lobehub.v1.agent.AgentHistoryJobService`
18. `lobehub.v1.agent.OperationService`（本任务新增，LOBE-775）
19. `lobehub.v1.agent.InterventionService`（本任务新增，LOBE-775）
20. `lobehub.v1.conversation.ConversationService`
21. `lobehub.v1.conversation.TrashService`
22. `lobehub.v1.conversation.ChannelService`（本任务新增，LOBE-776）
23. `lobehub.v1.workspace.WorkspaceService`
24. `lobehub.v1.workspace.ProjectService`
25. `lobehub.v1.workspace.ProjectWorkingDirectoryService`
26. `lobehub.v1.workspace.ProjectReviewService`（本任务新增，LOBE-774）
27. `lobehub.v1.workspace.ProjectSiteService`（本任务新增，LOBE-774）
28. `lobehub.v1.workspace.ProjectAgentService`（本任务新增，LOBE-774）
29. `lobehub.v1.workspace.ProjectChatGroupService`（本任务新增，LOBE-774）
30. `lobehub.v1.workspace.TaskService`
31. `lobehub.v1.workspace.GoalService`
32. `lobehub.v1.workspace.WorkService`
33. `lobehub.v1.knowledge.KnowledgeService`
34. `lobehub.v1.knowledge.KnowledgeBaseOpsService`
35. `lobehub.v1.knowledge.DocumentCommentService`
36. `lobehub.v1.knowledge.DocumentLikeService`
37. `lobehub.v1.knowledge.DocumentShareService`
38. `lobehub.v1.knowledge.FileShareService`
39. `lobehub.v1.knowledge.UserMemoryService`
40. `lobehub.v1.knowledge.ExpertiseService`
41. `lobehub.v1.knowledge.FileService`
42. `lobehub.v1.knowledge.UploadService`
43. `lobehub.v1.integration.DeviceService`
44. `lobehub.v1.integration.ConnectorService`
45. `lobehub.v1.integration.ConnectorOAuthService`
46. `lobehub.v1.integration.ConnectorToolService`
47. `lobehub.v1.integration.ConnectorScopeService`
48. `lobehub.v1.integration.InboundWebhookService`
49. `lobehub.v1.integration.AgentBotProviderService`
50. `lobehub.v1.integration.SystemBotProviderService`
51. `lobehub.v1.integration.MessengerInstallationService`
52. `lobehub.v1.integration.MessengerAccountLinkService`
53. `lobehub.v1.integration.AgentInboxService`
54. `lobehub.v1.integration.PluginService`
55. `lobehub.v1.integration.SkillService`

`ResourcePermissionService` 与 `LLMGenerationTracingService` 由 `edge/server.New`
必填参数挂载，其余 53 个由 `ServiceFactory` 经 `Options.Services` 挂载。

认证属性：清单中除 `lobehub.v1.identity.OauthHandoffService` 为公开服务（无凭证
可调用，未认证验证 200）外，其余 54 个已挂载服务均要求 API Key 认证，未认证请求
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
- 本任务新增挂载的 8 个服务均只依赖 PostgreSQL、注入 clock 与既有 KeyVaults
  secret（`OauthServerService` 的授权码/令牌哈希复用 `KEY_VAULTS_SECRET` /
  `KEY_VAULTS_FALLBACK_SECRET`），不新增必填变量。

完整清单见 `internal/edge/assembly/README.md` §3。

## 6. 测试覆盖

- 真实 PG 临时库：`cmd/lobe-core` 使用
  `lobe_native_edge_cmdcore_<pid>_<token>_main`，`internal/edge/assembly` 使用
  `lobe_native_edge_assembly_<pid>_<token>_main`；均运行 Goose 全量迁移、结束
  `DROP DATABASE ... WITH (FORCE)` 并只检查本次 run 前缀残留，不触碰
  `lobechat_test_hl`。
- `internal/edge/assembly`：55 个已挂载服务路径全部验证非 404；其中 54 个需要认证
  的服务未认证返回 Connect `unauthenticated`（401），公开 `OauthHandoffService`
  无凭证 `OauthHandoffExists` 返回 200；占位/内部服务（`IntegrationService`、
  `ModelService`、`WorkerService`）保持 404；API Key 认证闭环覆盖既有服务、新增
  `OperationService` / `InterventionService` / `ChannelService` /
  `OauthServerService` 返回 200，以及 `ProjectReviewService` / `ProjectSiteService` /
  `ProjectAgentService` / `ProjectChatGroupService` 经认证后返回参数校验 400
  （`invalid_argument`，证明已通过认证进入 handler）；health、ComfyUI 401、
  graceful shutdown、ExtraRoutes、不可达 DB 与 S3 配置失败路径继续通过。
- `cmd/lobe-core`：真实 `run()` 启动、监听地址解析、`/healthz` 200、42 个
  新增/既有服务路径 401（非 404）、公开 `OauthHandoffService` 200、API Key 认证
  访问既有服务与新增服务（200 与参数校验 400）、占位/内部服务 404、未知路径 404、
  上下文取消后优雅停机；`TestBinarySmokeNewServices` 编译真实二进制并验证 health
  200、新增服务未认证 401、API Key 认证 200、参数校验 400、占位/内部服务 404、
  `SIGTERM` 退出码 0 与日志不泄漏 secret。

## 7. 验证命令与原始输出

以下输出来自实现提交 `02c5cd008eeb3a1c7c9d60eb393cf693496a3ebd` 后的工作树；
本报告与 README 在同一 `docs(edge)` 提交中，提交后工作树保持干净。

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

命令：
`go vet ./cmd/lobe-core/... ./internal/edge/...`、
`golangci-lint run ./cmd/lobe-core/... ./internal/edge/...`、
`go build ./...`、`CGO_ENABLED=0 go build ./...`、`make gen-check`。
`buf` / `sqlc` / `golangci-lint` 来自主线 worktree
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin`（通过 PATH 注入）；
`git diff --exit-code` 与 untracked 检查均通过（exit 0）。

### 7.2 验收测试（真实 PG、`-p 1`）

命令：`go test -timeout 10m -p 1 -count=1 ./cmd/lobe-core/... ./internal/edge/...`

```text
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.278s
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.040s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	2.080s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.770s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.654s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.041s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.307s
full_exit=0
```

### 7.3 路由注册 / 认证 focus（真实 PG）

```text
== focused assembly ==
[edge assembly test] created temporary database lobe_native_edge_assembly_3295602_d8e50b69_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
=== RUN   TestRuntimeRegistersAllDeliveredServices
=== RUN   TestRuntimeRegistersAllDeliveredServices/identity.OauthServerService
=== RUN   TestRuntimeRegistersAllDeliveredServices/conversation.ChannelService
=== RUN   TestRuntimeRegistersAllDeliveredServices/workspace.ProjectReviewService
=== RUN   TestRuntimeRegistersAllDeliveredServices/workspace.ProjectSiteService
=== RUN   TestRuntimeRegistersAllDeliveredServices/workspace.ProjectAgentService
=== RUN   TestRuntimeRegistersAllDeliveredServices/workspace.ProjectChatGroupService
=== RUN   TestRuntimeRegistersAllDeliveredServices/agent.OperationService
=== RUN   TestRuntimeRegistersAllDeliveredServices/agent.InterventionService
=== RUN   TestRuntimeRegistersAllDeliveredServices/placeholder_and_internal_services_stay_unmounted
--- PASS: TestRuntimeRegistersAllDeliveredServices (0.03s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.OauthServerService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/conversation.ChannelService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/workspace.ProjectReviewService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/workspace.ProjectSiteService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/workspace.ProjectAgentService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/workspace.ProjectChatGroupService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/agent.OperationService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/agent.InterventionService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/placeholder_and_internal_services_stay_unmounted (0.00s)
=== RUN   TestRuntimeAuthenticatedAPIKeyRequest
--- PASS: TestRuntimeAuthenticatedAPIKeyRequest (0.11s)
PASS
[edge assembly test] dropped temporary database lobe_native_edge_assembly_3295602_d8e50b69_main
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	1.993s
assembly_exit=0

== focused cmd ==
[lobe-core test] created temporary database lobe_native_edge_cmdcore_3295729_61fccc04_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
=== RUN   TestRunServesHealthNewServicesAndGracefulShutdown
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/healthz (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/identity.OauthServerService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/workspace.ProjectReviewService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/workspace.ProjectSiteService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/workspace.ProjectAgentService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/workspace.ProjectChatGroupService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/agent.OperationService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/agent.InterventionService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/conversation.ChannelService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/placeholder_and_internal_services_stay_404 (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/unknown_path_stays_404 (0.00s)
--- PASS: TestRunServesHealthNewServicesAndGracefulShutdown (0.10s)
--- PASS: TestBinarySmokeNewServices (2.33s)
    --- PASS: TestBinarySmokeNewServices/workspace.ProjectReviewService (0.00s)
    --- PASS: TestBinarySmokeNewServices/workspace.ProjectSiteService (0.00s)
    --- PASS: TestBinarySmokeNewServices/workspace.ProjectAgentService (0.00s)
    --- PASS: TestBinarySmokeNewServices/workspace.ProjectChatGroupService (0.00s)
    --- PASS: TestBinarySmokeNewServices/conversation.ChannelService (0.00s)
    --- PASS: TestBinarySmokeNewServices/agent.OperationService (0.00s)
    --- PASS: TestBinarySmokeNewServices/agent.InterventionService (0.00s)
    --- PASS: TestBinarySmokeNewServices/identity.OauthServerService (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_OperationService.ListOperations (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_InterventionService.ListInterventions (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_ChannelService.ListChannels (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_OauthServerService.ListGrants (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_validation_ProjectReviewService.ListProjectCompletionReviews (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_validation_ProjectSiteService.ListProjectSites (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_validation_ProjectAgentService.ListProjectAgents (0.00s)
    --- PASS: TestBinarySmokeNewServices/api_key_validation_ProjectChatGroupService.ListProjectChatGroups (0.00s)
    --- PASS: TestBinarySmokeNewServices/placeholder_and_internal_services_stay_404 (0.00s)
PASS
[lobe-core test] dropped temporary database lobe_native_edge_cmdcore_3295729_61fccc04_main
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.379s
cmd_exit=0
```

### 7.4 真实二进制 HTTP probe 原始输出

以下为编译后的 `/tmp/lobe-780-lobe-core` 二进制连接临时 PostgreSQL 库
`lobe_native_edge_accept_*`（已清理）后实际执行的健康检查、新服务未认证 401、
API Key 认证 200/参数校验 400、占位/未知路径 404 与 SIGTERM 优雅停机输出：

```text
== build lobe-core ==
build_exit=0
== listening addr = 127.0.0.1:45685 ==
health | GET /healthz -> HTTP 200 | body={"status":"ok"}
unauth | POST /lobehub.v1.workspace.ProjectReviewService/ListProjectCompletionReviews -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.workspace.ProjectSiteService/ListProjectSites -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.workspace.ProjectAgentService/ListProjectAgents -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.workspace.ProjectChatGroupService/ListProjectChatGroups -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.agent.OperationService/ListOperations -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.agent.InterventionService/ListInterventions -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.conversation.ChannelService/ListChannels -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.identity.OauthServerService/ListGrants -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
auth | POST /lobehub.v1.agent.OperationService/ListOperations -> HTTP 200 | body={}
auth | POST /lobehub.v1.agent.InterventionService/ListInterventions -> HTTP 200 | body={}
auth | POST /lobehub.v1.conversation.ChannelService/ListChannels -> HTTP 200 | body={}
auth | POST /lobehub.v1.identity.OauthServerService/ListGrants -> HTTP 200 | body={}
auth-validation | POST /lobehub.v1.workspace.ProjectReviewService/ListProjectCompletionReviews -> HTTP 400 | body={"code":"invalid_argument","message":"projectId is required"}
auth-validation | POST /lobehub.v1.workspace.ProjectSiteService/ListProjectSites -> HTTP 400 | body={"code":"invalid_argument","message":"projectId is required"}
auth-validation | POST /lobehub.v1.workspace.ProjectAgentService/ListProjectAgents -> HTTP 400 | body={"code":"invalid_argument","message":"projectId is required"}
auth-validation | POST /lobehub.v1.workspace.ProjectChatGroupService/ListProjectChatGroups -> HTTP 400 | body={"code":"invalid_argument","message":"projectId is required"}
placeholder/unknown | POST /lobehub.v1.integration.IntegrationService/Ping -> HTTP 404 | body=404 page not found
placeholder/unknown | POST /lobehub.v1.model.ModelService/Ping -> HTTP 404 | body=404 page not found
placeholder/unknown | POST /lobehub.internal.v1.WorkerService/Ping -> HTTP 404 | body=404 page not found
placeholder/unknown | POST /lobehub.v1.unknown.UnknownService/Ping -> HTTP 404 | body=404 page not found
== send SIGTERM ==
process_exit=0
== server log ==
time=2026-12-21T18:29:08.184+08:00 level=INFO msg="lobe-core runtime assembled" addr=127.0.0.1:0 tracing_store=file authn=api_key browser_session=disabled oidc=disabled key_vaults=enabled comfyui_webapi=true extra_routes=0 shutdown_timeout=5s
time=2026-12-21T18:29:08.184+08:00 level=INFO msg="lobe-core listening" addr=127.0.0.1:45685
time=2026-12-21T18:29:08.504+08:00 level=INFO msg="lobe-core stopped"
== db residue ==
0
lobechat_test_hl=lobechat_test_hl
```

### 7.5 临时库残留检查

```text
== db residue ==
0
lobechat_test_hl=lobechat_test_hl
```

`lobe_native_edge_*` 临时库无残留；`lobechat_test_hl` 未被触碰。

## 8. 缺口与未做

- `IntegrationService`、`ModelService` 仍是空占位 proto，保持不挂载；`WorkerService`
  属内部 gRPC 面，由 Rust `lobe-worker` 提供，不挂到 edge；
- 浏览器 Session / OIDC 登录认证仍未交付，`ENABLE_OIDC` / `JWKS_KEY` 继续显式拒绝；
  `OauthServerService` 仅提供授权服务持久化数据面，不实现 `/oidc/*` HTTP 端点；
- 不启动 Redis / River / Rust worker / 外部 Provider，不执行迁移，不实现 TLS / 容器部署；
- 未改任何 domain 业务逻辑、proto 或生成物。
