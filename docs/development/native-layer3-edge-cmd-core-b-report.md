> **历史快照**：本文记录 LOBE-745 装配当时的挂载清单；当前状态见 `internal/edge/assembly/README.md`；历史门禁证据与数字保持原样。

# L3 装配 B 交付报告：`cmd/lobe-core` 挂载新交付业务服务（LOBE-745）

## 1. 基线与隔离

- 基线主仓：`/home/hardy/Workspace/LobeHub/lobehub`（Node/TS 语义参照；仅只读）
- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 SHA：`2d31a0f26ad5fedc5074e122c8bdb5b3cf0d1ebc`（启动前确认，worktree 干净）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-edge-cmd-core-b`
- 本任务分支：`refactor/native-layer3-edge-cmd-core-b`
- 实现提交 SHA：提交后记录在 LOBE-745 任务文档与交付评论中（Git 提交无法内嵌自身哈希）。

本任务只改装配层、测试与文档：把 738～742 已交付且已有 handler 的 ConnectRPC 服务接入
`cmd/lobe-core` 的装配列表，补齐 `cmd/lobe-core` / `internal/edge/assembly` 测试与 README /
报告。未修改任何业务域行为、proto 或生成物。

## 2. 交付文件

- `internal/edge/assembly/runtime.go`：新增 7 个 ConnectRPC service 的 `ServiceFactory`
  注册与依赖注入（clock / KeyVaults cipher）；累计挂载 19 个已实现 edge 服务。
- `internal/edge/assembly/assembly_pg_test.go`：新增 7 个服务路径的未认证断言（401 且
  Connect code 为 `unauthenticated`，非 404），并新增 API Key 认证访问
  `AgentService/ListAgents` 的闭环断言。
- `cmd/lobe-core/e2e_pg_test.go`：新增真实 PG 临时库
  `lobe_native_edge_cmdcore_<pid>_<token>_main` 上的 `run()` 端到端测试：启动、`/healthz`、
  7 个新服务未认证 401、API Key 认证访问 `AgentService/ListAgents`、未知路径 404、
  上下文取消后的优雅停机与日志检查。
- `internal/edge/assembly/README.md`：更新已挂载 19 服务清单、明确未挂载服务、测试说明与
  环境变量/降级规则。
- `docs/development/native-layer3-edge-cmd-core-report.md`：更新 LOBE-743 的未挂载协议面
  说明并指向本报告。
- `docs/development/native-layer3-edge-cmd-core-b-report.md`：本报告。

## 3. 新增挂载与注入

| ConnectRPC 服务 | Handler | 装配注入 |
| --- | --- | --- |
| `lobehub.v1.identity.AuthService` | `identity/api.NewAuthHandlerWithService` | `identity/app.NewAuthService(db, WithAuthClock(now))` + `WithAuthHandlerClock(now)` |
| `lobehub.v1.agent.AgentService` | `agent/api.NewAgentHandler` | `WithClock(now)` + `WithSecretCipher(cipher)` |
| `lobehub.v1.integration.AgentBotProviderService` | `integration/api.NewAgentBotProviderHandler` | `WithClock(now)` + `WithSecretCipher(cipher)` |
| `lobehub.v1.integration.SystemBotProviderService` | `integration/api.NewSystemBotProviderHandler` | `WithClock(now)` + `WithSecretCipher(cipher)` |
| `lobehub.v1.integration.MessengerInstallationService` | `integration/api.NewMessengerInstallationHandler` | `WithClock(now)` + `WithSecretCipher(cipher)` |
| `lobehub.v1.integration.MessengerAccountLinkService` | `integration/api.NewMessengerAccountLinkHandler` | `WithClock(now)` + `WithSecretCipher(cipher)` |
| `lobehub.v1.integration.AgentInboxService` | `integration/api.NewAgentInboxHandler` | `WithClock(now)` |

所有既有 handler 都已暴露 `Handler(opts ...connect.HandlerOption) (string, http.Handler)`，
装配层复用既有 `serviceFactory`，无需额外薄适配器。

## 4. 已挂载 / 未挂载清单

### 4.1 已挂载（19 个）

1. `lobehub.v1.identity.ResourcePermissionService`
2. `lobehub.v1.identity.IdentityService`
3. `lobehub.v1.identity.ApiKeyService`
4. `lobehub.v1.identity.AuthService`（LOBE-739）
5. `lobehub.v1.model.LLMGenerationTracingService`
6. `lobehub.v1.agent.AgentService`（LOBE-738，含 AgentAccount）
7. `lobehub.v1.conversation.ConversationService`（Topic + Message）
8. `lobehub.v1.workspace.WorkspaceService`
9. `lobehub.v1.knowledge.KnowledgeService`
10. `lobehub.v1.knowledge.UserMemoryService`
11. `lobehub.v1.knowledge.ExpertiseService`
12. `lobehub.v1.integration.DeviceService`
13. `lobehub.v1.integration.ConnectorService`
14. `lobehub.v1.integration.InboundWebhookService`
15. `lobehub.v1.integration.AgentBotProviderService`（LOBE-742）
16. `lobehub.v1.integration.SystemBotProviderService`（LOBE-742）
17. `lobehub.v1.integration.MessengerInstallationService`（LOBE-742）
18. `lobehub.v1.integration.MessengerAccountLinkService`（LOBE-742）
19. `lobehub.v1.integration.AgentInboxService`（LOBE-742）

HTTP 路由保持 `GET /healthz`、`POST /webapi/create-image/comfyui` 与可选 `ExtraRoutes`。

### 4.2 未挂载（明确排除）

| 服务 | 原因 |
| --- | --- |
| `lobehub.v1.integration.IntegrationService` | Layer 0 空占位 proto（无 RPC），无 handler |
| `lobehub.v1.model.ModelService` | Layer 0 空占位 proto（无 RPC），无 handler |
| `lobehub.internal.v1.WorkerService` | 内部 worker gRPC 服务，由 Rust `lobe-worker` 提供，不属于 edge 面 |

不挂载 SPA / 静态资源、`/api/v1`、OIDC/OAuth 回调、webhook 回调或其它未交付 `webapi/*`；
未知 ConnectRPC 路径返回 404。未伪造任何空实现。

## 5. 环境变量

与 LOBE-743 保持一致，无新增环境变量：

- 必填：`DATABASE_URL`、`KEY_VAULTS_SECRET`
- 可选：`KEY_VAULTS_FALLBACK_SECRET`、`LOBE_CORE_ADDR`（回退 `HOST`/`PORT`）、
  `LOBE_CORE_SHUTDOWN_TIMEOUT`、`LOBE_CORE_TRUSTED_PROXIES`、`LOBE_CORE_TRACING_DIR`、
  `NODE_ENV`、`ENABLE_LLM_GENERATION_TRACING_S3`、`S3_*`、`COMFYUI_DEFAULT_URL`
- `ENABLE_OIDC` / `JWKS_KEY` 仍显式拒绝（浏览器 Session / OIDC store 未交付）。

完整清单见 `internal/edge/assembly/README.md` §3。

## 6. 测试

- 真实 PG 临时库：`cmd/lobe-core` 使用 `lobe_native_edge_cmdcore_<pid>_<token>_main`，
  `internal/edge/assembly` 使用 `lobe_native_edge_assembly_<pid>_<token>_main`；两者均运行
  Goose 全量迁移、结束 `DROP DATABASE ... WITH (FORCE)` 并只检查本次 run 前缀；不触碰
  `lobechat_test_hl`。
- `internal/edge/assembly`：19 个服务路径未认证均返回 401
  `{"code":"unauthenticated",...}`（非 404）；API Key 认证闭环同时覆盖
  `LLMGenerationTracingService` 与新增 `AgentService`；health、ComfyUI 401、graceful
  shutdown、ExtraRoutes、不可达 DB 与 S3 配置失败路径保持通过。
- `cmd/lobe-core`：通过真实 `run()` 启动、解析监听地址、`/healthz` 200、7 个新服务未认证
  401、API Key 认证访问 `AgentService/ListAgents` 200、未知路径 404、上下文取消后优雅停机
  且日志记录 `lobe-core stopped`；缺配置 / 非法 DSN 失败路径保持通过。

## 7. 验证命令与原始输出

以下输出来自实现提交前的最终工作树（基线
`2d31a0f26ad5fedc5074e122c8bdb5b3cf0d1ebc`）；提交后状态与 commit SHA 记录在 LOBE-745
任务文档 / 验收证据中。

### 7.1 gofmt / go vet / golangci-lint / 双构建

```text
$ test -z "$(gofmt -l cmd/lobe-core internal/edge/assembly)" && echo 'gofmt clean'
gofmt clean
$ go vet ./cmd/lobe-core/... ./internal/edge/...
vet_exit=0
$ /home/hardy/go/bin/golangci-lint run ./cmd/lobe-core/... ./internal/edge/...
0 issues.
lint_exit=0
$ go build ./...
build_exit=0
$ CGO_ENABLED=0 go build ./...
build_cgo0_exit=0
```

### 7.2 验收测试（真实 PG、`-p 1`）

```text
$ go test -p 1 -count=1 ./cmd/lobe-core/... ./internal/edge/...
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.551s
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.027s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	1.980s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.830s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.807s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.039s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.308s
exit=0
```

### 7.3 assembly 服务路由断言（详细输出摘录）

```text
$ go test -v -p 1 -count=1 ./internal/edge/assembly/...
[edge assembly test] created temporary database lobe_native_edge_assembly_2416232_a836dbe0_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
--- PASS: TestRuntimeRegistersAllDeliveredServices (0.02s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/healthz (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.ResourcePermissionService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.IdentityService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.ApiKeyService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.AuthService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/model.LLMGenerationTracingService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/agent.AgentService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/conversation.ConversationService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/workspace.WorkspaceService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/knowledge.KnowledgeService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/knowledge.UserMemoryService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/knowledge.ExpertiseService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.DeviceService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.ConnectorService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.InboundWebhookService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.AgentBotProviderService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.SystemBotProviderService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.MessengerInstallationService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.MessengerAccountLinkService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.AgentInboxService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/unknown_path_stays_404 (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/comfyui_webapi_is_mounted_with_401_shape (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/startup_logs_redact_secrets (0.00s)
--- PASS: TestRuntimeAuthenticatedAPIKeyRequest (0.05s)
--- PASS: TestRuntimeServeGracefulShutdown (0.01s)
--- PASS: TestRuntimeMountsExtraRoute (0.01s)
--- PASS: TestNewRejectsUnreachableDatabaseWithoutLeaking (0.00s)
--- PASS: TestNewFailsWhenS3TracingIsEnabledButUnconfigured (0.00s)
--- PASS: TestRuntimeTracingDisabledWhenNotConfigured (0.01s)
PASS
[edge assembly test] dropped temporary database lobe_native_edge_assembly_2416232_a836dbe0_main
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	5.940s
exit=0
```

### 7.4 `cmd/lobe-core` 端到端（详细输出摘录）

```text
$ go test -v -p 1 -count=1 ./cmd/lobe-core/...
[lobe-core test] created temporary database lobe_native_edge_cmdcore_2415824_1fcd5670_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
--- PASS: TestRunServesHealthNewServicesAndGracefulShutdown (0.04s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/healthz (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/identity.AuthService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/agent.AgentService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.AgentBotProviderService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.SystemBotProviderService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.MessengerInstallationService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.MessengerAccountLinkService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.AgentInboxService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/api_key_authenticated_AgentService (0.02s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/unknown_path_stays_404 (0.00s)
--- PASS: TestRunReportsMissingConfiguration (0.00s)
--- PASS: TestRunRejectsInvalidDatabaseDSNWithoutLeaking (0.00s)
PASS
[lobe-core test] dropped temporary database lobe_native_edge_cmdcore_2415824_1fcd5670_main
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	6.430s
exit=0
```

### 7.5 `make gen-check`

```text
$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

### 7.6 真实二进制 smoke（启动 / health / 新服务 401 / SIGTERM）

```text
== build ==
build_exit=0
== create temp db ==
db_name=lobe_native_edge_smoke_2412812_54f6f2bd
== start ==
listening_addr=127.0.0.1:35983
health_status=200 body={"status":"ok"}
route=/lobehub.v1.identity.AuthService/GetUserProfile status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.agent.AgentService/ListAgents status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.integration.AgentBotProviderService/ListBotProviders status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.integration.SystemBotProviderService/ListSystemBotProviders status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.integration.MessengerInstallationService/ListInstallations status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.integration.MessengerAccountLinkService/ListMessengerLinks status=401 body={"code":"unauthenticated","message":"authentication required"}
route=/lobehub.v1.integration.AgentInboxService/ListInboxMessages status=401 body={"code":"unauthenticated","message":"authentication required"}
unknown_route_status=404
== sigterm ==
after_sigterm_exit=0
--- stderr ---
time=2026-12-21T12:16:52.253+08:00 level=INFO msg="lobe-core runtime assembled" addr=127.0.0.1:0 tracing_store=file authn=api_key browser_session=disabled oidc=disabled key_vaults=enabled comfyui_webapi=true extra_routes=0 shutdown_timeout=5s
time=2026-12-21T12:16:52.253+08:00 level=INFO msg="lobe-core listening" addr=127.0.0.1:35983
time=2026-12-21T12:16:52.434+08:00 level=INFO msg="lobe-core stopped"
secret_leak=no
db_password_leak=no
shutdown_log=yes
== cleanup ==
dropped=lobe_native_edge_smoke_2412812_54f6f2bd
leftover_lobe_native_edge_dbs:
lobechat_test_hl_present:
lobechat_test_hl
```

## 8. 缺口与未做

- `IntegrationService`、`ModelService` 仍是空占位 proto，待后续契约 / handler 交付后再挂载；
- `WorkerService` 属内部 gRPC 面，由 Rust `lobe-worker` 提供，不挂到 edge；
- 浏览器 Session / OIDC store 未交付，`ENABLE_OIDC` / `JWKS_KEY` 仍显式拒绝；
- 不启动 Redis / River / Rust worker / 外部 Provider，不执行迁移，不实现 TLS / 容器部署；
- 未改任何 domain 业务逻辑、proto 或生成物。
