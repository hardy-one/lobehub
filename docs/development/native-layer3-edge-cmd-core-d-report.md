> **历史快照**：本文记录 LOBE-763 装配当时的挂载清单；当前状态见 `internal/edge/assembly/README.md`；历史门禁证据与数字保持原样。

# L3 装配 D 交付报告：`cmd/lobe-core` 挂载 FileService 与 Connector OAuth/Tool/Scope（LOBE-763）

## 1. 基线与隔离

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 SHA：`739a9cd83f69a9c3be82839f9b7c5254f9d00a4a`（启动前确认，主线 worktree 干净）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-edge-cmd-core-d`
- 本任务分支：`refactor/native-layer3-edge-cmd-core-d`
- 实现提交 SHA：`fb5d374dd4ef4652fb9de239c0937625475dc2a5`（本报告随后续文档提交落库）
- 主 checkout `/home/hardy/Workspace/LobeHub/lobehub` 未改动；未 push。

本任务只改装配层、装配测试、README 与交付报告：在 LOBE-752 的 25 个已挂载
ConnectRPC 服务基础上，把 LOBE-753～757 中真实存在 handler 的 4 个新服务接入
`cmd/lobe-core`，累计挂载 29 个 edge ConnectRPC 服务。未改变任何业务域逻辑、
proto 或生成物。

## 2. 交付文件

- `internal/edge/assembly/runtime.go`：新增 4 个 ConnectRPC service 的
  `ServiceFactory` 注册与依赖注入。
- `internal/edge/assembly/assembly_pg_test.go`：新增 4 个服务路径的未认证 401
  路由注册 smoke；补充 API Key 认证闭环（`FileService`、`ConnectorOAuthService`、
  `ConnectorToolService`、`ConnectorScopeService`）与占位/内部服务保持 404 的断言。
- `cmd/lobe-core/e2e_pg_test.go`：真实 `run()` 端到端补充 4 个新服务路径 401
  与 API Key 认证 200；新增 `TestBinarySmokeNewServices` 编译后真实二进制 smoke
  （health 200、新服务 401、API Key 认证 200、SIGTERM 退出码 0、日志脱敏）。
- `internal/edge/assembly/README.md`：更新为 29 个已挂载服务清单与测试覆盖、补充
  FileService URL accessor / ConnectorOAuth cipher 环境说明、保留未挂载说明。
- `docs/development/native-layer3-edge-cmd-core-d-report.md`：本报告。

## 3. 新增挂载与注入

| ConnectRPC 服务 | Handler / 构造 | 装配注入 |
| --- | --- | --- |
| `lobehub.v1.knowledge.FileService` | `knowledge/api.NewFileServiceHandler` | `knowledge/api.WithFileServiceClock(now)`；URL accessor 由 handler 从环境读取并降级 |
| `lobehub.v1.integration.ConnectorOAuthService` | `integration/api.NewConnectorOAuthHandler` | `integrationOpts`（`WithClock(now)`、`WithSecretCipher(cipher)`） |
| `lobehub.v1.integration.ConnectorToolService` | `integration/api.NewConnectorToolHandler` | `integrationOpts`（`WithClock(now)`、`WithSecretCipher(cipher)`） |
| `lobehub.v1.integration.ConnectorScopeService` | `integration/api.NewConnectorScopeHandler` | `integrationOpts`（`WithClock(now)`、`WithSecretCipher(cipher)`） |

其余 753～757 交付为既有服务追加 RPC 或纯后端/worker 能力，无需新增工厂：

- LOBE-755 为既有 `ConversationService` 追加 TopicComment / TopicDocument RPC；
  `conversation/api.NewConversationHandler` 已组合对应 handler，随既有挂载自动生效。
- LOBE-753 / LOBE-754 对既有 `KnowledgeService` 的 Document 读权限与文件写入路径
  属于 handler/store 内部行为，无需新增服务工厂。
- LOBE-757 的 KB/file 关联 outbox 与 Elasticsearch FTS 客户端不暴露新的 edge
  ConnectRPC 服务，不新增 edge 挂载。

## 4. 已挂载 / 未挂载清单

### 4.1 已挂载（29 个）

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
11. `lobehub.v1.conversation.ConversationService`
12. `lobehub.v1.workspace.WorkspaceService`
13. `lobehub.v1.knowledge.KnowledgeService`
14. `lobehub.v1.knowledge.UserMemoryService`
15. `lobehub.v1.knowledge.ExpertiseService`
16. `lobehub.v1.knowledge.FileService`（LOBE-754，本任务新增）
17. `lobehub.v1.integration.DeviceService`
18. `lobehub.v1.integration.ConnectorService`
19. `lobehub.v1.integration.ConnectorOAuthService`（LOBE-756，本任务新增）
20. `lobehub.v1.integration.ConnectorToolService`（LOBE-756，本任务新增）
21. `lobehub.v1.integration.ConnectorScopeService`（LOBE-756，本任务新增）
22. `lobehub.v1.integration.InboundWebhookService`
23. `lobehub.v1.integration.AgentBotProviderService`
24. `lobehub.v1.integration.SystemBotProviderService`
25. `lobehub.v1.integration.MessengerInstallationService`
26. `lobehub.v1.integration.MessengerAccountLinkService`
27. `lobehub.v1.integration.AgentInboxService`
28. `lobehub.v1.integration.PluginService`
29. `lobehub.v1.integration.SkillService`

`ResourcePermissionService` 与 `LLMGenerationTracingService` 由 `edge/server.New`
必填参数挂载，其余由 `ServiceFactory` 经 `Options.Services` 挂载。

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
- `ENABLE_OIDC` / `JWKS_KEY` 仍显式拒绝。
- `knowledge.FileService` 的 URL accessor 默认读取 `LOBEHUB_URL` / `APP_URL` /
  `NODE_ENV` / `S3_*`，缺失时降级为代理模式或显式前提错误，不新增必填变量。
- `integration.ConnectorOAuthService` 复用已有 `KEY_VAULTS_SECRET` 构造的
  integration cipher 加解密 OAuth 账户凭据。

完整清单见 `internal/edge/assembly/README.md` §3。

## 6. 测试覆盖

- 真实 PG 临时库：`cmd/lobe-core` 使用
  `lobe_native_edge_cmdcore_<pid>_<token>_main`，`internal/edge/assembly` 使用
  `lobe_native_edge_assembly_<pid>_<token>_main`；均运行 Goose 全量迁移、结束
  `DROP DATABASE ... WITH (FORCE)` 并只检查本次 run 前缀残留，不触碰
  `lobechat_test_hl`。
- `internal/edge/assembly`：29 个已挂载服务路径全部验证非 404；其中 28 个需要
  认证的服务未认证返回 Connect `unauthenticated`（401），公开
  `OauthHandoffService` 无凭证 `OauthHandoffExists` 返回 200；占位/内部服务
  （`IntegrationService`、`ModelService`、`WorkerService`）返回 404；API Key
  认证闭环覆盖 `AgentService`、`NotificationService`、`PluginService` 与 4 个新增
  Knowledge/Integration 服务；health、ComfyUI 401、graceful shutdown、ExtraRoutes、
  不可达 DB 与 S3 配置失败路径继续通过。
- `cmd/lobe-core`：真实 `run()` 启动、解析监听地址、`/healthz` 200、16 个新增/既有
  服务路径 401（非 404）、公开 `OauthHandoffService` 200、API Key 认证访问
  `AgentService`、`NotificationService` 与 4 个新服务、未知路径 404、上下文取消后
  优雅停机；`TestBinarySmokeNewServices` 编译真实二进制并验证 health 200、4 个新
  服务未认证 401、API Key 认证 200、SIGTERM 退出码 0 与日志不泄漏 secret。
- 额外运行真实二进制 smoke 脚本，记录启动日志、curl 原始响应与清理结果（见 §7.4）。

## 7. 验证命令与原始输出

以下输出均来自实现提交 `fb5d374dd4ef4652fb9de239c0937625475dc2a5` 后的工作树；
本报告提交后工作树保持干净。

### 7.1 静态门禁、vet、lint、双构建、`make gen-check`

```text
$ golangci-lint run ./cmd/lobe-core/... ./internal/edge/...
0 issues.
golangci_lint_exit=0
$ go vet ./cmd/lobe-core/... ./internal/edge/...
go_vet_exit=0
$ go build ./...
go_build_exit=0
$ CGO_ENABLED=0 go build ./...
go_build_cgo0_exit=0
$ make gen-check
cd proto && buf generate
sqlc generate
make_gen_check_exit=0
```

### 7.2 验收测试（真实 PG、`-p 1`）

```text
$ go test -p 1 -count=1 ./cmd/lobe-core/... ./internal/edge/...
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	3.972s
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.035s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	1.958s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.789s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.778s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.176s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.524s
go_test_exit=0
```

### 7.3 路由注册 / 认证 focus（真实 PG）

```text
$ go test -v -p 1 -count=1 -run 'TestRuntimeRegistersAllDeliveredServices|TestRuntimeAuthenticatedAPIKeyRequest' ./internal/edge/assembly/...
--- PASS: TestRuntimeRegistersAllDeliveredServices (0.02s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/healthz
    --- PASS: ... (29 个挂载服务路径，含 knowledge.FileService、integration.ConnectorOAuthService、integration.ConnectorToolService、integration.ConnectorScopeService)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/public_OauthHandoffService_is_mounted_without_authentication
    --- PASS: TestRuntimeRegistersAllDeliveredServices/unknown_path_stays_404
    --- PASS: TestRuntimeRegistersAllDeliveredServices/placeholder_and_internal_services_stay_unmounted
    --- PASS: TestRuntimeRegistersAllDeliveredServices/comfyui_webapi_is_mounted_with_401_shape
    --- PASS: TestRuntimeRegistersAllDeliveredServices/startup_logs_redact_secrets
--- PASS: TestRuntimeAuthenticatedAPIKeyRequest (0.05s)
PASS
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	3.972s

$ go test -v -p 1 -count=1 -run 'TestRunServesHealthNewServicesAndGracefulShutdown|TestBinarySmokeNewServices' ./cmd/lobe-core/...
--- PASS: TestRunServesHealthNewServicesAndGracefulShutdown (0.06s)
    --- PASS: .../knowledge.FileService
    --- PASS: .../integration.ConnectorOAuthService
    --- PASS: .../integration.ConnectorToolService
    --- PASS: .../integration.ConnectorScopeService
    --- PASS: .../api_key_authenticated_new_knowledge_and_connector_services
    --- PASS: .../unknown_path_stays_404
--- PASS: TestBinarySmokeNewServices (1.90s)
    --- PASS: TestBinarySmokeNewServices/knowledge.FileService
    --- PASS: TestBinarySmokeNewServices/integration.ConnectorOAuthService
    --- PASS: TestBinarySmokeNewServices/integration.ConnectorToolService
    --- PASS: TestBinarySmokeNewServices/integration.ConnectorScopeService
    --- PASS: TestBinarySmokeNewServices/api_key_FileService.ListFiles
    --- PASS: TestBinarySmokeNewServices/api_key_ConnectorOAuthService.ListConnectorLinks
    --- PASS: TestBinarySmokeNewServices/api_key_ConnectorToolService.QueryConnectorTools
    --- PASS: TestBinarySmokeNewServices/api_key_ConnectorScopeService.ListConfigurableConnectors
PASS
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.065s
```

### 7.4 编译后真实二进制 smoke（原始输出）

```text
== create temp db ==
db_name=lobe_native_edge_smoke_2742068_85656cd7
== migrate ==
migrate_exit=0
== seed api key and connector ==
seeded_api_key=yes seeded_connector=00000000-0000-0000-0000-000000007633
== build ==
build_exit=0
== start ==
listening_addr=127.0.0.1:44029
health_status=200 body={"status":"ok"}
== unauthenticated probes (new services) ==
route=/lobehub.v1.knowledge.FileService/ListFiles status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.integration.ConnectorOAuthService/ListConnectorLinks status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.integration.ConnectorToolService/QueryConnectorTools status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.integration.ConnectorScopeService/ListConfigurableConnectors status=401 body={"code":"unauthenticated","message":"authentication required"}
== unauthenticated probes (existing services with appended RPCs) ==
route=/lobehub.v1.conversation.ConversationService/ListTopicCommentThreads status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.conversation.ConversationService/ListTopicDocuments status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.conversation.ConversationService/GetTopicComment status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.conversation.ConversationService/AssociateTopicDocument status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.knowledge.KnowledgeService/GetDocument status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.knowledge.KnowledgeService/QueryDocuments status=401 body={"code":"unauthenticated","message":"authentication required"}
== placeholder services must stay unmounted ==
route=/lobehub.v1.integration.IntegrationService/Ping status=404 body=404 page not found
route=/lobehub.v1.model.ModelService/Ping status=404 body=404 page not found
route=/lobehub.internal.v1.WorkerService/Ping status=404 body=404 page not found
route=/lobehub.v1.unknown.UnknownService/Ping status=404 body=404 page not found
== API Key authenticated probes (new services) ==
route=/lobehub.v1.knowledge.FileService/ListFiles status=200 body={}
route=/lobehub.v1.integration.ConnectorOAuthService/ListConnectorLinks status=200 body={}
route=/lobehub.v1.integration.ConnectorToolService/QueryConnectorTools status=200 body={}
route=/lobehub.v1.integration.ConnectorScopeService/ListConfigurableConnectors status=200 body={"items":[{"id":"00000000-0000-0000-0000-000000007633","identifier":"smoke-connector","sourceType":"CONNECTOR_SOURCE_TYPE_CUSTOM","status":"CONNECTOR_STATUS_DISCONNECTED","isEnabled":true,"createdAt":"2026-12-21T06:28:33.802594Z"}]}
== graceful shutdown ==
after_sigterm_exit=0
--- stderr ---
time=2026-12-21T14:28:35.759+08:00 level=INFO msg="lobe-core runtime assembled" addr=127.0.0.1:0 tracing_store=file authn=api_key browser_session=disabled oidc=disabled key_vaults=enabled comfyui_webapi=true extra_routes=0 shutdown_timeout=5s
time=2026-12-21T14:28:35.760+08:00 level=INFO msg="lobe-core listening" addr=127.0.0.1:44029
time=2026-12-21T14:28:36.026+08:00 level=INFO msg="lobe-core stopped"
secret_leak=no
shutdown_log=yes
== drop temp db ==
dropped=lobe_native_edge_smoke_2742068_85656cd7
leftover_lobe_native_edge_dbs:
lobechat_test_hl_present:
lobechat_test_hl
```

## 8. 缺口与未做

- `IntegrationService`、`ModelService` 仍是空占位 proto，保持不挂载；`WorkerService`
  属内部 gRPC 面，由 Rust `lobe-worker` 提供，不挂到 edge；
- 浏览器 Session / OIDC 登录认证仍未交付，`ENABLE_OIDC` / `JWKS_KEY` 继续显式拒绝；
- 不启动 Redis / River / Rust worker / 外部 Provider，不执行迁移，不实现 TLS / 容器部署；
- 未改任何 domain 业务逻辑、proto 或生成物。
