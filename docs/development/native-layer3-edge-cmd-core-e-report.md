> **历史快照**：本文记录 LOBE-771 装配当时的挂载清单；当前状态见 `internal/edge/assembly/README.md`；历史门禁证据与数字保持原样。

# L3 装配 E 交付报告：`cmd/lobe-core` 挂载 Project/Task/Agent 资源/Upload/Trash 服务（LOBE-771）

## 1. 基线与隔离

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 启动前确认基线 SHA：`d523dfe9798a0b5a797371e51f097ccce78cbcbf`
  （`🔀 merge(conversation): integrate Layer 3 conversation TrashService E (LOBE-764)`）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-edge-cmd-core-e`
- 本任务分支：`refactor/native-layer3-edge-cmd-core-e`
- 实现提交 SHA：`406b141d81dd02c837fdb38c4c950f87462c3324`
- 主 checkout `/home/hardy/Workspace/LobeHub/lobehub` 未改动；未 push。

在 LOBE-763 的 29 个已挂载 ConnectRPC 服务基础上，把 LOBE-759～764 中真实存在
handler 的 8 个新服务接入 `cmd/lobe-core` / `internal/edge/assembly`，累计挂载
37 个 edge ConnectRPC 服务。未改变任何业务域逻辑、proto 或生成物。

## 2. 交付文件

- `internal/edge/assembly/runtime.go`：新增 8 个 ConnectRPC 服务的
  `ServiceFactory` 注册与依赖注入（含 `ProjectWorkingDirectoryService` 复用同一
  `ProjectHandler` 的 `WorkingDirectoryHandler`）。
- `internal/edge/assembly/assembly_pg_test.go`：真实 PG 测试补充 8 个新服务路径的
  未认证 401 注册断言、API Key 认证 200/参数校验 400 闭环、占位/内部服务 404 维持。
- `cmd/lobe-core/e2e_pg_test.go`：真实 `run()` 与编译后二进制 smoke 补充 8 个新服务
  401、健康检查 200、API Key 认证 200、参数校验 400、graceful shutdown 与日志脱敏。
- `internal/edge/assembly/README.md`：服务总数/清单更新为 37、补充新服务依赖注入与
  Upload 对象存储降级说明、更新测试覆盖与占位服务清单。
- `docs/development/native-layer3-edge-cmd-core-e-report.md`：本报告。

## 3. 新增挂载与依赖注入（8 个服务）

| ConnectRPC 服务 | 来源 | Handler / 装配注入 |
| --- | --- | --- |
| `lobehub.v1.workspace.ProjectService` | LOBE-759 | `workspace/api.NewProjectHandler(db, workspace/app.WithClock(now))` 的 `Handler` |
| `lobehub.v1.workspace.ProjectWorkingDirectoryService` | LOBE-759 | 同一 `ProjectHandler` 的 `WorkingDirectoryHandler` |
| `lobehub.v1.workspace.TaskService` | LOBE-760 | `workspace/api.NewTaskHandler(db)`（覆盖 Task/Label/依赖/外链/文档/主题 RPC） |
| `lobehub.v1.agent.AgentDocumentService` | LOBE-761 | `agent/api.NewDocumentHandler(db, agent/api.WithClock(now))` |
| `lobehub.v1.agent.AgentShareService` | LOBE-761 | `agent/api.NewShareHandler(db, agent/api.WithClock(now))` |
| `lobehub.v1.agent.AgentLabelService` | LOBE-761 | `agent/api.NewLabelHandler(db, agent/api.WithClock(now))` |
| `lobehub.v1.knowledge.UploadService` | LOBE-762 | `knowledge/api.NewUploadServiceHandler(db, knowledge/api.WithUploadServiceClock(now))` |
| `lobehub.v1.conversation.TrashService` | LOBE-764 | `conversation/api.NewTrashHandler(db)` |

核对说明：

- LOBE-759 的 `project.proto` 定义 `ProjectService` 与
  `ProjectWorkingDirectoryService` 两个 service，二者由同一 `ProjectHandler` 实现，
  分别经 `Handler` / `WorkingDirectoryHandler` 挂载，避免漏挂工作目录服务。
- LOBE-760 的 `TaskService` 是单一 service（29 个 RPC，含 label/依赖/外链/文档/主题
  子资源），一个 `NewTaskHandler` 即完整挂载。
- LOBE-761 在 `agent_resources.proto` 新增三个独立 service
  （`AgentDocumentService` / `AgentShareService` / `AgentLabelService`），逐一挂载。
- LOBE-762 新增 `knowledge.UploadService`，LOBE-764 新增 `conversation.TrashService`。
- LOBE-763 自身只装配 753～757 的既有服务，本任务无需再次改动其工厂。

## 4. 已挂载 / 未挂载清单

### 4.1 已挂载（37 个）

1. `lobehub.v1.identity.ResourcePermissionService`
2. `lobehub.v1.identity.IdentityService`
3. `lobehub.v1.identity.ApiKeyService`
4. `lobehub.v1.identity.AuthService`
5. `lobehub.v1.identity.NotificationService`
6. `lobehub.v1.identity.OauthAppService`
7. `lobehub.v1.identity.OauthHandoffService`
8. `lobehub.v1.identity.PushTokenService`
9. `lobehub.v1.model.LLMGenerationTracingService`
10. `lobehub.v1.agent.AgentService`
11. `lobehub.v1.agent.AgentDocumentService`（本任务新增，LOBE-761）
12. `lobehub.v1.agent.AgentShareService`（本任务新增，LOBE-761）
13. `lobehub.v1.agent.AgentLabelService`（本任务新增，LOBE-761）
14. `lobehub.v1.conversation.ConversationService`
15. `lobehub.v1.conversation.TrashService`（本任务新增，LOBE-764）
16. `lobehub.v1.workspace.WorkspaceService`
17. `lobehub.v1.workspace.ProjectService`（本任务新增，LOBE-759）
18. `lobehub.v1.workspace.ProjectWorkingDirectoryService`（本任务新增，LOBE-759）
19. `lobehub.v1.workspace.TaskService`（本任务新增，LOBE-760）
20. `lobehub.v1.knowledge.KnowledgeService`
21. `lobehub.v1.knowledge.UserMemoryService`
22. `lobehub.v1.knowledge.ExpertiseService`
23. `lobehub.v1.knowledge.FileService`
24. `lobehub.v1.knowledge.UploadService`（本任务新增，LOBE-762）
25. `lobehub.v1.integration.DeviceService`
26. `lobehub.v1.integration.ConnectorService`
27. `lobehub.v1.integration.ConnectorOAuthService`
28. `lobehub.v1.integration.ConnectorToolService`
29. `lobehub.v1.integration.ConnectorScopeService`
30. `lobehub.v1.integration.InboundWebhookService`
31. `lobehub.v1.integration.AgentBotProviderService`
32. `lobehub.v1.integration.SystemBotProviderService`
33. `lobehub.v1.integration.MessengerInstallationService`
34. `lobehub.v1.integration.MessengerAccountLinkService`
35. `lobehub.v1.integration.AgentInboxService`
36. `lobehub.v1.integration.PluginService`
37. `lobehub.v1.integration.SkillService`

`ResourcePermissionService` 与 `LLMGenerationTracingService` 由 `edge/server.New`
必填参数挂载，其余 35 个由 `ServiceFactory` 经 `Options.Services` 挂载。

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
- 本任务新增挂载的 8 个服务中，`Project` / `ProjectWorkingDirectory` / `Task` /
  `AgentDocument` / `AgentShare` / `AgentLabel` / `Trash` 仅依赖 PostgreSQL 与注入
  clock；`knowledge.UploadService` 默认从环境读取 S3 对象存储与 URL accessor 配置，
  未配置时仅上传相关操作返回明确错误，不新增必填变量。

完整清单见 `internal/edge/assembly/README.md` §3。

## 6. 测试覆盖

- 真实 PG 临时库：`cmd/lobe-core` 使用
  `lobe_native_edge_cmdcore_<pid>_<token>_main`，`internal/edge/assembly` 使用
  `lobe_native_edge_assembly_<pid>_<token>_main`；均运行 Goose 全量迁移、结束
  `DROP DATABASE ... WITH (FORCE)` 并只检查本次 run 前缀残留，不触碰
  `lobechat_test_hl`。
- `internal/edge/assembly`：37 个已挂载服务路径全部验证非 404；其中 36 个需要认证的
  服务未认证返回 Connect `unauthenticated`（401），公开 `OauthHandoffService` 无凭证
  `OauthHandoffExists` 返回 200；占位/内部服务（`IntegrationService`、`ModelService`、
  `WorkerService`）保持 404；API Key 认证闭环覆盖既有服务与新增 `ProjectService`、
  `TaskService`、`AgentDocumentService`、`AgentLabelService`、`UploadService`、
  `TrashService` 返回 200，`ProjectWorkingDirectoryService`、`AgentShareService`
  经认证后返回参数校验 400（`invalid_argument`，证明已通过认证进入 handler）；
  health、ComfyUI 401、graceful shutdown、ExtraRoutes、不可达 DB 与 S3 配置失败路径
  继续通过。
- `cmd/lobe-core`：真实 `run()` 启动、监听地址解析、`/healthz` 200、24 个新增/既有
  服务路径 401（非 404）、公开 `OauthHandoffService` 200、API Key 认证访问既有服务
  与 8 个新服务（6 个 200 + 2 个参数校验 400）、未知路径 404、上下文取消后优雅停机；
  `TestBinarySmokeNewServices` 编译真实二进制并验证 health 200、8 个新服务未认证
  401、API Key 认证 200、参数校验 400、`SIGTERM` 退出码 0 与日志不泄漏 secret。

## 7. 验证命令与原始输出

以下输出来自实现提交 `406b141d81dd02c837fdb38c4c950f87462c3324` 后的工作树；
本报告提交后工作树保持干净。

### 7.1 静态门禁、vet、lint、双构建、`make gen-check`

```text
== golangci-lint ==
0 issues.
exit=0
== go vet ==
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

```text
== go test ==
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	3.987s
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.040s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	2.016s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.655s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.710s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.038s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.308s
exit=0
```

### 7.3 路由注册 / 认证 focus（真实 PG）

```text
== assembly focused ==
--- PASS: TestRuntimeRegistersAllDeliveredServices (0.03s)
    --- PASS: .../agent.AgentDocumentService
    --- PASS: .../agent.AgentShareService
    --- PASS: .../agent.AgentLabelService
    --- PASS: .../conversation.TrashService
    --- PASS: .../workspace.ProjectService
    --- PASS: .../workspace.ProjectWorkingDirectoryService
    --- PASS: .../workspace.TaskService
    --- PASS: .../knowledge.UploadService
    --- PASS: TestRuntimeRegistersAllDeliveredServices/placeholder_and_internal_services_stay_unmounted
--- PASS: TestRuntimeAuthenticatedAPIKeyRequest (0.07s)
--- PASS: TestRuntimeServeGracefulShutdown (0.01s)
PASS
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	1.912s

== cmd focused ==
--- PASS: TestRunServesHealthNewServicesAndGracefulShutdown (0.08s)
    --- PASS: .../workspace.ProjectService
    --- PASS: .../workspace.ProjectWorkingDirectoryService
    --- PASS: .../workspace.TaskService
    --- PASS: .../agent.AgentDocumentService
    --- PASS: .../agent.AgentShareService
    --- PASS: .../agent.AgentLabelService
    --- PASS: .../knowledge.UploadService
    --- PASS: .../conversation.TrashService
    --- PASS: .../api_key_authenticated_new_knowledge_and_connector_services
--- PASS: TestBinarySmokeNewServices (2.00s)
    --- PASS: .../workspace.ProjectService
    --- PASS: .../workspace.ProjectWorkingDirectoryService
    --- PASS: .../workspace.TaskService
    --- PASS: .../agent.AgentDocumentService
    --- PASS: .../agent.AgentShareService
    --- PASS: .../agent.AgentLabelService
    --- PASS: .../knowledge.UploadService
    --- PASS: .../conversation.TrashService
    --- PASS: .../api_key_ProjectService.ListProjects
    --- PASS: .../api_key_TaskService.ListTasks
    --- PASS: .../api_key_AgentDocumentService.ListAgentDocuments
    --- PASS: .../api_key_AgentLabelService.ListAgentLabels
    --- PASS: .../api_key_UploadService.ListUploads
    --- PASS: .../api_key_TrashService.ListTrashItems
    --- PASS: .../api_key_validation_ProjectWorkingDirectoryService.ListProjectWorkingDirectories
    --- PASS: .../api_key_validation_AgentShareService.ListAgentShareGrants
PASS
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.004s
```

### 7.4 临时库残留检查

```text
== db residue ==
（空：无 lobe_native_edge_* 临时库残留）
== lobechat_test_hl ==
lobechat_test_hl
```

## 8. 缺口与未做

- `IntegrationService`、`ModelService` 仍是空占位 proto，保持不挂载；`WorkerService`
  属内部 gRPC 面，由 Rust `lobe-worker` 提供，不挂到 edge；
- 浏览器 Session / OIDC 登录认证仍未交付，`ENABLE_OIDC` / `JWKS_KEY` 继续显式拒绝；
- 不启动 Redis / River / Rust worker / 外部 Provider，不执行迁移，不实现 TLS / 容器部署；
- 未改任何 domain 业务逻辑、proto 或生成物。
