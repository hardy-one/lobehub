> **历史快照**：本文记录 LOBE-787 装配当时的挂载清单；当前状态见 `internal/edge/assembly/README.md`；历史门禁证据与数字保持原样。

# L3 装配 H 交付报告：`cmd/lobe-core` 挂载 WorkspaceAudit/AgentEval/ChannelOps/Favorite/Transfer 服务（LOBE-787）

## 1. 基线与隔离

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`

- 基线分支：`refactor/native-backend`

- 启动前确认基线 SHA：`3ee1fea7016cea7c231fcff6da820e811d728eed`
  （`🔀 merge(identity): integrate Layer 3 favorite and transfer request APIs E (LOBE-785)`）

  ```text
  $ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite status --short --branch
  ## refactor/native-backend
  $ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite rev-parse HEAD
  3ee1fea7016cea7c231fcff6da820e811d728eed
  ```

- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-edge-cmd-core-h`

- 本任务分支：`refactor/native-layer3-edge-cmd-core-h`

- 实现提交 SHA：`f473bd0eef58f0e6dd97943b96e6eb5d08c223dc`
  （`✨ feat(edge): mount LOBE-781~785 services in lobe-core assembly (LOBE-787)`）

- 主 checkout `/home/hardy/Workspace/LobeHub/lobehub` 未改动；未 push。

在 LOBE-780 的 55 服务装配基础上，把 LOBE-781～785 中已交付的 5 个
ConnectRPC 服务接入 `cmd/lobe-core` / `internal/edge/assembly`，累计挂载
60 个 edge ConnectRPC 服务。未改变任何业务域逻辑、proto 或生成物。

## 2. 交付文件

- `internal/edge/assembly/runtime.go`：新增 5 个 ConnectRPC 服务的
  `ServiceFactory` 注册与依赖注入（Favorite / ResourceTransferRequest /
  ChannelOps / WorkspaceAudit / AgentEval）。
- `internal/domain/workspace/api/audit_log_handler.go`：为既有
  `AuditLogHandler` 补充 `Handler(opts ...connect.HandlerOption)` 单服务工厂方法
  （与其它 domain handler 同形，不改变业务行为）。
- `internal/edge/assembly/assembly_pg_test.go`：真实 PG 测试补充 5 个新服务
  路径的未认证 401 注册断言、API Key 认证闭环（Favorite / AgentEval /
  ChannelOps 200；Transfer `invalid_argument` 400；Audit `failed_precondition`
  400），占位与内部服务保持 404。
- `cmd/lobe-core/e2e_pg_test.go`：真实 `run()` 与编译后二进制 smoke 补充 5 个
  新服务 401、health 200、API Key 认证 200 / 400、占位 / 内部服务 404、
  graceful shutdown 与日志脱敏。
- `internal/edge/assembly/README.md`：服务总数 / 清单更新为 60，补充 LOBE-781～785
  新服务的依赖注入、环境变量与测试覆盖说明，占位 / 内部服务未挂载说明保持。
- `docs/development/native-layer3-edge-cmd-core-h-report.md`：本报告。

## 3. 新增挂载与依赖注入（5 个服务）

| ConnectRPC 服务                                      | 来源     | Handler / 装配注入                                                                                                                |
| ---------------------------------------------------- | -------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `lobehub.v1.workspace.WorkspaceAuditService`         | LOBE-781 | `workspace/api.NewAuditLogHandler(db, workspace/app.WithClock(now))`；只读 `ListAuditLogs` / `GetAuditLog`，要求 workspace 作用域 |
| `lobehub.v1.agent.AgentEvalService`                  | LOBE-782 | `agent/api.NewAgentEvalHandler(db, agent/api.WithClock(now))`；个人或 workspace 作用域由 actor 决定                               |
| `lobehub.v1.conversation.ChannelOpsService`          | LOBE-783 | `conversation/api.NewChannelOpsHandler(db)`；handler 默认 clock，个人或 workspace 作用域由 actor 决定                             |
| `lobehub.v1.identity.FavoriteService`                | LOBE-785 | `identity/api.NewFavoriteHandler(db, identity/app.WithFavoriteClock(now))`；个人侧边栏作用域                                      |
| `lobehub.v1.identity.ResourceTransferRequestService` | LOBE-785 | `identity/api.NewTransferRequestHandler(db, identity/app.WithTransferRequestClock(now))`；要求 workspace 作用域                   |

核对说明：

- LOBE-781 新增 `WorkspaceAuditService`（`workspace_audit.proto`），只有
  `ListAuditLogs` / `GetAuditLog` 两个只读 RPC；审计写入仍由内部 store 完成。
- LOBE-782 新增 `AgentEvalService`（`agent_eval.proto`），覆盖 benchmark /
  dataset /environment/experiment /run/test case /memory 数据管理。
- LOBE-783 新增 `ChannelOpsService`（`channel_ops.proto`），覆盖 sections /
  message files /grants/credential grants /jobs/audit。
- LOBE-784 为 knowledge 入库后的自动 embedding 接线，未新增 proto 或
  ConnectRPC service；既有 `KnowledgeService` / `UploadService` / `FileService`
  继续挂载。
- LOBE-785 在 `identity_resources.proto` 新增两个独立 service
  （`FavoriteService` / `ResourceTransferRequestService`），逐一挂载。
- LOBE-780 原有的 55 个服务继续保留；总挂载数 55 + 5 = 60。

## 4. 已挂载 / 未挂载清单

### 4.1 已挂载（60 个）

1. `lobehub.v1.identity.ResourcePermissionService`
2. `lobehub.v1.identity.IdentityService`
3. `lobehub.v1.identity.ApiKeyService`
4. `lobehub.v1.identity.AuthService`
5. `lobehub.v1.identity.NotificationService`
6. `lobehub.v1.identity.OauthAppService`
7. `lobehub.v1.identity.OauthHandoffService`（公开服务）
8. `lobehub.v1.identity.PushTokenService`
9. `lobehub.v1.identity.OauthServerService`
10. `lobehub.v1.identity.FavoriteService`（本任务新增，LOBE-785）
11. `lobehub.v1.identity.ResourceTransferRequestService`（本任务新增，LOBE-785）
12. `lobehub.v1.model.LLMGenerationTracingService`
13. `lobehub.v1.agent.AgentService`
14. `lobehub.v1.agent.AgentDocumentService`
15. `lobehub.v1.agent.AgentShareService`
16. `lobehub.v1.agent.AgentLabelService`
17. `lobehub.v1.agent.AgentQuotaService`
18. `lobehub.v1.agent.AgentCronJobService`
19. `lobehub.v1.agent.AgentHistoryJobService`
20. `lobehub.v1.agent.OperationService`
21. `lobehub.v1.agent.InterventionService`
22. `lobehub.v1.agent.AgentEvalService`（本任务新增，LOBE-782）
23. `lobehub.v1.conversation.ConversationService`
24. `lobehub.v1.conversation.TrashService`
25. `lobehub.v1.conversation.ChannelService`
26. `lobehub.v1.conversation.ChannelOpsService`（本任务新增，LOBE-783）
27. `lobehub.v1.workspace.WorkspaceService`
28. `lobehub.v1.workspace.WorkspaceAuditService`（本任务新增，LOBE-781）
29. `lobehub.v1.workspace.ProjectService`
30. `lobehub.v1.workspace.ProjectWorkingDirectoryService`
31. `lobehub.v1.workspace.ProjectReviewService`
32. `lobehub.v1.workspace.ProjectSiteService`
33. `lobehub.v1.workspace.ProjectAgentService`
34. `lobehub.v1.workspace.ProjectChatGroupService`
35. `lobehub.v1.workspace.TaskService`
36. `lobehub.v1.workspace.GoalService`
37. `lobehub.v1.workspace.WorkService`
38. `lobehub.v1.knowledge.KnowledgeService`
39. `lobehub.v1.knowledge.KnowledgeBaseOpsService`
40. `lobehub.v1.knowledge.DocumentCommentService`
41. `lobehub.v1.knowledge.DocumentLikeService`
42. `lobehub.v1.knowledge.DocumentShareService`
43. `lobehub.v1.knowledge.FileShareService`
44. `lobehub.v1.knowledge.UserMemoryService`
45. `lobehub.v1.knowledge.ExpertiseService`
46. `lobehub.v1.knowledge.FileService`
47. `lobehub.v1.knowledge.UploadService`
48. `lobehub.v1.integration.DeviceService`
49. `lobehub.v1.integration.ConnectorService`
50. `lobehub.v1.integration.ConnectorOAuthService`
51. `lobehub.v1.integration.ConnectorToolService`
52. `lobehub.v1.integration.ConnectorScopeService`
53. `lobehub.v1.integration.InboundWebhookService`
54. `lobehub.v1.integration.AgentBotProviderService`
55. `lobehub.v1.integration.SystemBotProviderService`
56. `lobehub.v1.integration.MessengerInstallationService`
57. `lobehub.v1.integration.MessengerAccountLinkService`
58. `lobehub.v1.integration.AgentInboxService`
59. `lobehub.v1.integration.PluginService`
60. `lobehub.v1.integration.SkillService`

`ResourcePermissionService` 与 `LLMGenerationTracingService` 由 `edge/server.New`
必填参数挂载，其余 58 个由 `ServiceFactory` 经 `Options.Services` 挂载。

认证属性：除 `lobehub.v1.identity.OauthHandoffService` 为公开服务（无凭证
可调用，单独验证 200）外，其余 59 个已挂载服务均要求 API Key 认证，未认证
请求返回 Connect `unauthenticated`（HTTP 401）。使用个人 API Key 时，
`FavoriteService` / `AgentEvalService` / `ChannelOpsService` 返回 200；
`WorkspaceAuditService` 与 `ResourceTransferRequestService` 因缺少 workspace
作用域，经认证后分别返回 `failed_precondition` / `invalid_argument`（400），
而非认证失败。

### 4.2 未挂载（占位 / 内部服务，保持 404）

| 服务                                        | 原因                                                              |
| ------------------------------------------- | ----------------------------------------------------------------- |
| `lobehub.v1.integration.IntegrationService` | Layer 0 空占位 proto（无 RPC），尚无业务 handler                  |
| `lobehub.v1.model.ModelService`             | Layer 0 空占位 proto（无 RPC），尚无业务 handler                  |
| `lobehub.internal.v1.WorkerService`         | 内部 worker gRPC 服务，由 Rust `lobe-worker` 提供，不属于 edge 面 |

## 5. 环境变量

本次装配不新增必填或可选环境变量。继续使用既有清单：

- 必填：`DATABASE_URL`、`KEY_VAULTS_SECRET`
- 可选：`KEY_VAULTS_FALLBACK_SECRET`、`LOBE_CORE_ADDR`、`HOST`、`PORT`、
  `LOBE_CORE_SHUTDOWN_TIMEOUT`、`LOBE_CORE_TRUSTED_PROXIES`、
  `LOBE_CORE_TRACING_DIR`、`NODE_ENV`、`ENABLE_LLM_GENERATION_TRACING_S3`、
  `S3_*`、`COMFYUI_DEFAULT_URL`、`OIDC_ENABLE_API_SCOPES`
- 显式拒绝：`ENABLE_OIDC`、`JWKS_KEY`（浏览器 Session / OIDC store 尚未交付）

## 6. 测试覆盖

- `internal/edge/assembly`（真实 PG 17，临时库 `lobe_native_edge_assembly_*`）：
  - 60 个已挂载服务注册：59 个非公开服务未认证返回 Connect `unauthenticated`
    （HTTP 401，非 404）；
  - 公开 `OauthHandoffService` 无凭证返回 200；
  - API Key 认证闭环：既有服务 + 新增 `FavoriteService`、`AgentEvalService`、
    `ChannelOpsService` 返回 200；`ResourceTransferRequestService` 返回 400
    `invalid_argument`，`WorkspaceAuditService` 返回 400 `failed_precondition`；
  - `GET /healthz` 200；ComfyUI webapi 401；占位 / 内部服务 404；未知路径 404；
    graceful shutdown；ExtraRoutes；不可达 DB 与 S3 配置失败路径。
- `cmd/lobe-core`：
  - 真实 `run()` 启动、监听地址解析、`/healthz` 200、47 个路径未认证 401、
    公开 `OauthHandoffService` 200、API Key 认证（含 5 个新增服务）200 / 400、
    占位 / 内部服务 404、未知路径 404、上下文取消后的优雅停机；
  - `TestBinarySmokeNewServices` 编译真实二进制并验证 health 200、35 个路径
    未认证 401、API Key 认证 200 / 400、占位 / 内部服务 404、`SIGTERM` 退出码 0
    与日志脱敏。
- 测试命令使用 `-p 1 -count=1`；临时库 `lobe_native_edge_*` 全部清理，
  `lobechat_test_hl` 未被触碰。

## 7. 验证命令与原始输出

以下输出来自实现提交 `f473bd0eef58f0e6dd97943b96e6eb5d08c223dc` 后的工作树；
本报告与 README 在同一 `docs(edge)` 提交中，提交后工作树保持干净。

### 7.1 静态门禁、vet、lint、双构建、`make gen-check`

命令：`go vet ./cmd/lobe-core/... ./internal/edge/... ./internal/domain/workspace/api/...`、
`golangci-lint run ./cmd/lobe-core/... ./internal/edge/... ./internal/domain/workspace/api/...`、
`go build ./...`、`CGO_ENABLED=0 go build ./...`、`make gen-check`。
`buf` / `sqlc` / `golangci-lint` 及 Rust/TS 生成插件来自主线 worktree
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/{bin,cargo/bin}` 与
`tools/ts/node_modules/.bin`（通过 PATH 注入）。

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

### 7.2 验收测试（真实 PG、`-p 1`）

命令：`go test -timeout 10m -p 1 -count=1 ./cmd/lobe-core/... ./internal/edge/...`

```text
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.754s
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.025s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	1.991s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.666s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.692s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.036s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.305s
full_exit=0
```

### 7.3 路由注册与认证 focus（真实 PG）

命令：`go test -timeout 10m -p 1 -count=1 -v -run 'TestRuntimeRegistersAllDeliveredServices|TestRuntimeAuthenticatedAPIKeyRequest' ./internal/edge/assembly`

```text
[edge assembly test] created temporary database lobe_native_edge_assembly_3435645_a5a493ad_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
=== RUN   TestRuntimeRegistersAllDeliveredServices
=== RUN   TestRuntimeRegistersAllDeliveredServices/healthz
=== RUN   TestRuntimeRegistersAllDeliveredServices/identity.FavoriteService
=== RUN   TestRuntimeRegistersAllDeliveredServices/identity.ResourceTransferRequestService
=== RUN   TestRuntimeRegistersAllDeliveredServices/conversation.ChannelOpsService
=== RUN   TestRuntimeRegistersAllDeliveredServices/workspace.WorkspaceAuditService
=== RUN   TestRuntimeRegistersAllDeliveredServices/agent.AgentEvalService
=== RUN   TestRuntimeRegistersAllDeliveredServices/public_OauthHandoffService_is_mounted_without_authentication
=== RUN   TestRuntimeRegistersAllDeliveredServices/unknown_path_stays_404
=== RUN   TestRuntimeRegistersAllDeliveredServices/placeholder_and_internal_services_stay_unmounted
=== RUN   TestRuntimeRegistersAllDeliveredServices/comfyui_webapi_is_mounted_with_401_shape
--- PASS: TestRuntimeRegistersAllDeliveredServices (0.03s)
=== RUN   TestRuntimeAuthenticatedAPIKeyRequest
--- PASS: TestRuntimeAuthenticatedAPIKeyRequest (0.12s)
PASS
[edge assembly test] dropped temporary database lobe_native_edge_assembly_3435645_a5a493ad_main
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	2.004s
exit=0
```

### 7.4 `cmd/lobe-core` 真实 `run()` 与二进制 smoke focus（真实 PG）

命令：`go test -timeout 10m -p 1 -count=1 -v -run 'TestRunServesHealthNewServicesAndGracefulShutdown|TestBinarySmokeNewServices' ./cmd/lobe-core`

```text
[lobe-core test] created temporary database lobe_native_edge_cmdcore_3435824_1900fadb_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
=== RUN   TestRunServesHealthNewServicesAndGracefulShutdown
=== RUN   TestRunServesHealthNewServicesAndGracefulShutdown/healthz
=== RUN   TestRunServesHealthNewServicesAndGracefulShutdown/identity.FavoriteService
=== RUN   TestRunServesHealthNewServicesAndGracefulShutdown/identity.ResourceTransferRequestService
=== RUN   TestRunServesHealthNewServicesAndGracefulShutdown/conversation.ChannelOpsService
=== RUN   TestRunServesHealthNewServicesAndGracefulShutdown/workspace.WorkspaceAuditService
=== RUN   TestRunServesHealthNewServicesAndGracefulShutdown/agent.AgentEvalService
=== RUN   TestRunServesHealthNewServicesAndGracefulShutdown/public_OauthHandoffService_is_mounted_without_authentication
=== RUN   TestRunServesHealthNewServicesAndGracefulShutdown/api_key_authenticated_new_knowledge_and_connector_services
=== RUN   TestRunServesHealthNewServicesAndGracefulShutdown/placeholder_and_internal_services_stay_404
--- PASS: TestRunServesHealthNewServicesAndGracefulShutdown (0.12s)
=== RUN   TestBinarySmokeNewServices
=== RUN   TestBinarySmokeNewServices/identity.FavoriteService
=== RUN   TestBinarySmokeNewServices/identity.ResourceTransferRequestService
=== RUN   TestBinarySmokeNewServices/workspace.WorkspaceAuditService
=== RUN   TestBinarySmokeNewServices/conversation.ChannelOpsService
=== RUN   TestBinarySmokeNewServices/agent.AgentEvalService
=== RUN   TestBinarySmokeNewServices/api_key_FavoriteService.ListFavorites
=== RUN   TestBinarySmokeNewServices/api_key_AgentEvalService.ListBenchmarks
=== RUN   TestBinarySmokeNewServices/api_key_ChannelOpsService.ListChannelSections
=== RUN   TestBinarySmokeNewServices/api_key_validation_ResourceTransferRequestService.ListTransferRequests
=== RUN   TestBinarySmokeNewServices/placeholder_and_internal_services_stay_404
--- PASS: TestBinarySmokeNewServices (2.47s)
PASS
[lobe-core test] dropped temporary database lobe_native_edge_cmdcore_3435824_1900fadb_main
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.405s
exit=0
```

### 7.5 真实二进制 HTTP probe 原始输出

编译 `./cmd/lobe-core` 后连接临时 PostgreSQL 库
`lobe_native_edge_accept_787_*`（已清理）并实际执行健康检查、5 个新服务
未认证 401、API Key 认证 200 / 400、占位 / 未知路径 404 与 SIGTERM 优雅停机：

```text
== create temporary database lobe_native_edge_accept_787_3440134 ==
CREATE DATABASE
== migrate and seed ==
migrated and seeded
== build lobe-core ==
build_exit=0
== listening addr = 127.0.0.1:41061 ==
health | GET /healthz -> HTTP 200 | body={"status":"ok"}
unauth | POST /lobehub.v1.workspace.WorkspaceAuditService/ListAuditLogs -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.agent.AgentEvalService/ListBenchmarks -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.conversation.ChannelOpsService/ListChannelSections -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.identity.FavoriteService/ListFavorites -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
unauth | POST /lobehub.v1.identity.ResourceTransferRequestService/ListTransferRequests -> HTTP 401 | body={"code":"unauthenticated","message":"authentication required"}
auth | POST /lobehub.v1.identity.FavoriteService/ListFavorites -> HTTP 200 | body={}
auth | POST /lobehub.v1.agent.AgentEvalService/ListBenchmarks -> HTTP 200 | body={}
auth | POST /lobehub.v1.conversation.ChannelOpsService/ListChannelSections -> HTTP 200 | body={}
auth-validation | POST /lobehub.v1.identity.ResourceTransferRequestService/ListTransferRequests -> HTTP 400 | body={"code":"invalid_argument","message":"Resource transfer requests only apply inside a workspace"}
auth-validation | POST /lobehub.v1.workspace.WorkspaceAuditService/ListAuditLogs -> HTTP 400 | body={"code":"failed_precondition","message":"workspace scope is required"}
placeholder | POST /lobehub.v1.integration.IntegrationService/Ping -> HTTP 404 | body=404 page not found
placeholder | POST /lobehub.v1.model.ModelService/Ping -> HTTP 404 | body=404 page not found
placeholder | POST /lobehub.internal.v1.WorkerService/Ping -> HTTP 404 | body=404 page not found
placeholder | POST /lobehub.v1.unknown.UnknownService/Ping -> HTTP 404 | body=404 page not found
== send SIGTERM ==
process_exit=0
== server log ==
time=2026-12-21T19:43:29.710+08:00 level=INFO msg="lobe-core runtime assembled" addr=127.0.0.1:0 tracing_store=file authn=api_key browser_session=disabled oidc=disabled key_vaults=enabled comfyui_webapi=true extra_routes=0 shutdown_timeout=5s
time=2026-12-21T19:43:29.710+08:00 level=INFO msg="lobe-core listening" addr=127.0.0.1:41061
time=2026-12-21T19:43:29.963+08:00 level=INFO msg="lobe-core stopped"
```

### 7.6 临时库残留检查

```text
== db residue ==
residue_count=0
lobechat_test_hl=lobechat_test_hl
```

`lobe_native_edge_*` 临时库无残留；`lobechat_test_hl` 未被触碰。

## 8. 缺口与未做

- `IntegrationService`、`ModelService` 仍是空占位 proto，保持不挂载；`WorkerService`
  属内部 gRPC 面，由 Rust `lobe-worker` 提供，不挂到 edge；
- `WorkspaceAuditService` / `ResourceTransferRequestService` 需要 workspace 作用域；
  本装配对未绑定 workspace 的个人 API Key 返回明确的 400 校验 / 前置条件错误，
  未新增跨域 workspace 切换或隐式作用域推断；
- 浏览器 Session / OIDC 登录认证仍未交付，`ENABLE_OIDC` / `JWKS_KEY` 继续显式拒绝；
  `OauthServerService` 仅提供授权服务持久化数据面，不实现 `/oidc/*` HTTP 端点；
- 不启动 Redis / River / Rust worker / 外部 Provider，不执行迁移，不实现 TLS / 容器部署；
- 未改任何 domain 业务逻辑、proto 或生成物。
