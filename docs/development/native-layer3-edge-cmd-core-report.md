> **历史快照**：本文记录 LOBE-743 装配当时的已挂载/未挂载服务清单；当前 71 个服务已由 `internal/edge/assembly/runtime.go` 挂载（仅空占位 IntegrationService 未挂载），状态见 `internal/edge/assembly/README.md`；历史门禁证据与数字保持原样。

# L3 装配 A 交付报告：`cmd/lobe-core` 可运行入口与 Connect/Edge 服务挂载（LOBE-743）

## 1. 基线与隔离

- 基线主仓：`/home/hardy/Workspace/LobeHub/lobehub`（Node/TS 语义参照；仅只读）
- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 SHA：`6fca2da28edb95bc89bcf98ca4ced27b75566607`（启动前确认，worktree 干净）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-edge-cmd-core`
- 本任务分支：`refactor/native-layer3-edge-cmd-core`
- 实现提交 SHA：提交后记录在 LOBE-743 任务文档与交付评论中（Git 提交无法内嵌自身哈希）。

本任务只做入口与边缘装配：读取校验配置、建立 PostgreSQL 连接池、构造 authn 与
edge ConnectRPC server、挂载已交付 domain handler、组合 health/ComfyUI/ExtraRoutes
并实现 graceful shutdown；未修改业务域实现、proto 或生成物。

## 2. 交付文件

- `cmd/lobe-core/main.go`：读取环境变量、构造 `assembly.Runtime`、监听 TCP、处理
  `SIGINT`/`SIGTERM`、调用 `Runtime.Serve`。
- `cmd/lobe-core/main_test.go`：无配置 / 非法 DSN 失败路径与错误脱敏测试。
- `internal/edge/assembly/doc.go`：装配范围与降级规则。
- `internal/edge/assembly/config.go`：环境变量常量、`Config`、解析 / 校验、脱敏
  `String`/`GoString`/`LogValue`、`ConfigError`。
- `internal/edge/assembly/runtime.go`：`Runtime`、`New`、`Option`、
  `Handler`/`HTTPServer`/`Serve`/`Close`、authn/APIKey/tracing/integration/ComfyUI 接线。
- `internal/edge/assembly/config_test.go`：配置解析 / 校验、S3/OIDC 开关、地址 / 超时 /
  可信代理、错误不泄漏 DSN/secret。
- `internal/edge/assembly/assembly_pg_test.go`：真实 PostgreSQL 17 临时库
  `lobe_native_edge_assembly_*` 下的 health、12 个服务路由、未认证 401、ComfyUI 401、
  API Key 认证 + last\_used 更新、graceful shutdown、ExtraRoutes、不可达 DB 与 S3
  配置失败路径。
- `internal/edge/assembly/README.md`：启动方式、环境变量清单、已挂载 / 未挂载服务与缺口。

## 3. 装配结构

```text
main.go
  └─ assembly.LoadConfigFromEnv()
       └─ assembly.New(ctx, cfg)
            ├─ postgres.NewPool(DATABASE_URL)  (含启动 Ping)
            ├─ stdlib.OpenDBFromPool(pool)     (供领域 handler 的 *sql.DB)
            ├─ authn.Authenticator
            │    ├─ authn/store.NewAPIKeyStore(*sql.DB, WithHashSecrets, WithClock)
            │    ├─ authn/store.NewWorkspaceAccess(*sql.DB)
            │    └─ authn.APIKeyVerifier
            ├─ tracing.NewService(model/store.NewTracingRepository(pool), payloadStore)
            ├─ edge/server.New
            │    ├─ IdentityService: ResourcePermissionService
            │    ├─ ModelService: TracingService
            │    └─ Services: Session / ApiKey / Conversation / Workspace /
            │                 Knowledge / UserMemory / Expertise /
            │                 Device / Connector / InboundWebhook
            ├─ createimagecomfyui.New (共享 authn/EdgeResolver/KeyVaults)
            └─ edge/app.New
                 ├─ ConnectHandler (edge/server)
                 ├─ ComfyUIWebAPI (/webapi/create-image/comfyui)
                 ├─ ExtraRoutes (可选，透传)
                 └─ 内置 GET /healthz
```

`cmd/lobe-core` 收到 `SIGTERM`/`SIGINT` 后，`Runtime.Serve` 使用
`LOBE_CORE_SHUTDOWN_TIMEOUT` 执行 `http.Server.Shutdown`，随后关闭 `*sql.DB` 与
`pgxpool`。

## 4. 环境变量清单（仅名称，不含值）

必填：

- `DATABASE_URL`
- `KEY_VAULTS_SECRET`

可选 / 已有配置：

- `KEY_VAULTS_FALLBACK_SECRET`
- `LOBE_CORE_ADDR`（未设置时回退 `HOST` / `PORT`，再缺省 `:3010`）
- `HOST`
- `PORT`
- `LOBE_CORE_SHUTDOWN_TIMEOUT`（默认 `10s`）
- `LOBE_CORE_TRUSTED_PROXIES`
- `LOBE_CORE_TRACING_DIR`
- `NODE_ENV`
- `ENABLE_LLM_GENERATION_TRACING_S3`
- `S3_ACCESS_KEY_ID`、`S3_SECRET_ACCESS_KEY`、`S3_ENDPOINT`、`S3_INTERNAL_ENDPOINT`、
  `S3_REGION`、`S3_BUCKET`、`S3_ENABLE_PATH_STYLE`、`S3_SET_ACL`、
  `S3_PREVIEW_URL_EXPIRE_IN`、`S3_PUBLIC_DOMAIN`、`NEXT_PUBLIC_S3_DOMAIN`
- `COMFYUI_DEFAULT_URL`
- `ENABLE_OIDC`、`JWKS_KEY`（当前显式拒绝，避免静默忽略未交付的 OIDC 认证）

## 5. 已挂载服务

`edge/server` 必填服务与通过 `ServiceFactory` 注册的服务共 12 个：

1. `lobehub.v1.identity.ResourcePermissionService`
2. `lobehub.v1.identity.IdentityService`
3. `lobehub.v1.identity.ApiKeyService`
4. `lobehub.v1.model.LLMGenerationTracingService`
5. `lobehub.v1.conversation.ConversationService`
6. `lobehub.v1.workspace.WorkspaceService`
7. `lobehub.v1.knowledge.KnowledgeService`
8. `lobehub.v1.knowledge.UserMemoryService`
9. `lobehub.v1.knowledge.ExpertiseService`
10. `lobehub.v1.integration.DeviceService`
11. `lobehub.v1.integration.ConnectorService`
12. `lobehub.v1.integration.InboundWebhookService`

HTTP 面：

- `GET /healthz` → `200 {"status":"ok"}`
- `POST /webapi/create-image/comfyui` → 真实 `createimagecomfyui.Handler`
- `ExtraRoutes` 可注入（当前生产无额外路由）

## 6. 降级规则与已知缺口

1. **浏览器 Session / OIDC**：对应 store 尚未交付，当前 authn 只接入 API Key
   verifier；显式设置 `ENABLE_OIDC` / `JWKS_KEY` 会启动失败而非静默忽略。
2. **Redis / River / Rust worker / 外部模型**：启动时不连接、不要求启动；当前入口
   不启动这些组件。
3. **tracing payload store**：
   - `ENABLE_LLM_GENERATION_TRACING_S3=1` 时要求合法 S3 配置，否则失败；
   - 否则 `NODE_ENV=development` 或 `LOBE_CORE_TRACING_DIR` 非空时使用本地文件 store；
   - 否则 trace payload store 为 `disabled`（DB 行查询 /feedback 仍可用），启动日志显式记录。
4. **未挂载协议面（截至 LOBE-743）**：`AgentService`、`IntegrationService`、`ModelService`
   当时未挂载；`AgentService`、`AuthService` 与 Messenger/BotProvider/AgentInbox 已在
   LOBE-745（`docs/development/native-layer3-edge-cmd-core-b-report.md`）挂载，仍为占位的
   只有 `IntegrationService`、`ModelService`。不挂载 SPA / 静态资源、`/api/v1`、
   `/oidc/*`、`/.well-known/*`、OAuth 回调、webhook 回调或其它 `webapi/*`；不实现 TLS /
   容器部署 / 迁移执行器。
5. **测试数据库**：`TestMain` 创建 `lobe_native_edge_assembly_<pid>_<token>_*` 临时库，
   结束后 `DROP DATABASE ... WITH (FORCE)` 并只检查本 run 前缀；不删除
   `lobechat_test_hl` 或其他任务数据库。

## 7. 验证命令与原始输出

说明：以下输出来自实现提交前对同一工作树的验证；提交后工作树状态与最终 commit SHA
记录在 LOBE-743 任务文档 / 交付评论及验收证据中。

### 7.1 格式、vet、lint 与构建

```text
$ gofmt -l cmd/lobe-core internal/edge/assembly
exit=0
$ go vet ./cmd/lobe-core/... ./internal/edge/...
exit=0
$ PATH=<pinned tools> golangci-lint run ./cmd/lobe-core/... ./internal/edge/...
0 issues.
exit=0
$ go build ./cmd/lobe-core
exit=0
$ go build ./...
exit=0
$ CGO_ENABLED=0 go build ./...
exit=0
```

### 7.2 验收测试命令（真实 PG、`-p 1`）

```text
$ go test -timeout 10m -p 1 -count=1 ./cmd/lobe-core/... ./internal/edge/...
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.025s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	24.497s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.821s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	43.062s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.042s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.307s
exit=0
```

### 7.3 assembly 详细输出（真实 PG 临时库创建 / 清理与全部子用例）

```text
$ go test -timeout 5m -p 1 -count=1 -v ./internal/edge/assembly
[edge assembly test] created temporary database lobe_native_edge_assembly_1195658_7db08949_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
=== RUN   TestLoadConfigRequiresDatabaseAndKeyVaults
--- PASS: TestLoadConfigRequiresDatabaseAndKeyVaults (0.00s)
=== RUN   TestLoadConfigDefaults
--- PASS: TestLoadConfigDefaults (0.00s)
=== RUN   TestLoadConfigRejectsInvalidDatabaseDSNWithoutLeaking
--- PASS: TestLoadConfigRejectsInvalidDatabaseDSNWithoutLeaking (0.00s)
=== RUN   TestLoadConfigKeyVaultsValidation
--- PASS: TestLoadConfigKeyVaultsValidation (0.00s)
=== RUN   TestLoadConfigAddr
=== RUN   TestLoadConfigAddr/port_only
=== RUN   TestLoadConfigAddr/host_and_port
=== RUN   TestLoadConfigAddr/host_default_port
=== RUN   TestLoadConfigAddr/explicit_address_wins
=== RUN   TestLoadConfigAddr/invalid_explicit_address
=== RUN   TestLoadConfigAddr/port_out_of_range
=== RUN   TestLoadConfigAddr/non-numeric_fallback_port
--- PASS: TestLoadConfigAddr (0.00s)
    --- PASS: TestLoadConfigAddr/port_only (0.00s)
    --- PASS: TestLoadConfigAddr/host_and_port (0.00s)
    --- PASS: TestLoadConfigAddr/host_default_port (0.00s)
    --- PASS: TestLoadConfigAddr/explicit_address_wins (0.00s)
    --- PASS: TestLoadConfigAddr/invalid_explicit_address (0.00s)
    --- PASS: TestLoadConfigAddr/port_out_of_range (0.00s)
    --- PASS: TestLoadConfigAddr/non-numeric_fallback_port (0.00s)
=== RUN   TestLoadConfigShutdownAndProxies
--- PASS: TestLoadConfigShutdownAndProxies (0.00s)
=== RUN   TestLoadConfigTracingMode
--- PASS: TestLoadConfigTracingMode (0.00s)
=== RUN   TestLoadConfigRejectsOIDCUntilStoresAreDelivered
--- PASS: TestLoadConfigRejectsOIDCUntilStoresAreDelivered (0.00s)
=== RUN   TestConfigRedactsSecrets
--- PASS: TestConfigRedactsSecrets (0.00s)
=== RUN   TestNewRejectsZeroConfig
--- PASS: TestNewRejectsZeroConfig (0.00s)
=== RUN   TestRuntimeRegistersAllDeliveredServices
=== RUN   TestRuntimeRegistersAllDeliveredServices/healthz
=== RUN   TestRuntimeRegistersAllDeliveredServices/identity.ResourcePermissionService
=== RUN   TestRuntimeRegistersAllDeliveredServices/identity.IdentityService
=== RUN   TestRuntimeRegistersAllDeliveredServices/identity.ApiKeyService
=== RUN   TestRuntimeRegistersAllDeliveredServices/model.LLMGenerationTracingService
=== RUN   TestRuntimeRegistersAllDeliveredServices/conversation.ConversationService
=== RUN   TestRuntimeRegistersAllDeliveredServices/workspace.WorkspaceService
=== RUN   TestRuntimeRegistersAllDeliveredServices/knowledge.KnowledgeService
=== RUN   TestRuntimeRegistersAllDeliveredServices/knowledge.UserMemoryService
=== RUN   TestRuntimeRegistersAllDeliveredServices/knowledge.ExpertiseService
=== RUN   TestRuntimeRegistersAllDeliveredServices/integration.DeviceService
=== RUN   TestRuntimeRegistersAllDeliveredServices/integration.ConnectorService
=== RUN   TestRuntimeRegistersAllDeliveredServices/integration.InboundWebhookService
=== RUN   TestRuntimeRegistersAllDeliveredServices/unknown_path_stays_404
=== RUN   TestRuntimeRegistersAllDeliveredServices/comfyui_webapi_is_mounted_with_401_shape
=== RUN   TestRuntimeRegistersAllDeliveredServices/startup_logs_redact_secrets
--- PASS: TestRuntimeRegistersAllDeliveredServices (0.01s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/healthz (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.ResourcePermissionService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.IdentityService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.ApiKeyService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/model.LLMGenerationTracingService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/conversation.ConversationService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/workspace.WorkspaceService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/knowledge.KnowledgeService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/knowledge.UserMemoryService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/knowledge.ExpertiseService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.DeviceService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.ConnectorService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.InboundWebhookService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/unknown_path_stays_404 (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/comfyui_webapi_is_mounted_with_401_shape (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/startup_logs_redact_secrets (0.00s)
=== RUN   TestRuntimeAuthenticatedAPIKeyRequest
--- PASS: TestRuntimeAuthenticatedAPIKeyRequest (0.05s)
=== RUN   TestRuntimeServeGracefulShutdown
--- PASS: TestRuntimeServeGracefulShutdown (0.01s)
=== RUN   TestRuntimeMountsExtraRoute
--- PASS: TestRuntimeMountsExtraRoute (0.01s)
=== RUN   TestNewRejectsUnreachableDatabaseWithoutLeaking
--- PASS: TestNewRejectsUnreachableDatabaseWithoutLeaking (0.00s)
=== RUN   TestNewFailsWhenS3TracingIsEnabledButUnconfigured
--- PASS: TestNewFailsWhenS3TracingIsEnabledButUnconfigured (0.01s)
=== RUN   TestRuntimeTracingDisabledWhenNotConfigured
--- PASS: TestRuntimeTracingDisabledWhenNotConfigured (0.01s)
PASS
[edge assembly test] dropped temporary database lobe_native_edge_assembly_1195658_7db08949_main
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	4.607s
exit=0
```

### 7.4 `make gen-check`

```text
$ PATH=<pinned tools> make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

### 7.5 真实二进制启动 / 健康 / 未认证 / 优雅停机 smoke

```text
$ go build -o <tmp>/lobe-core ./cmd/lobe-core
exit=0
$ env -i <tmp>/lobe-core
exit=1
lobe-core: configuration: edge/assembly: invalid configuration: DATABASE_URL,KEY_VAULTS_SECRET: required environment variable(s) are not set
$ docker exec ... CREATE DATABASE lobe_native_edge_smoke_1196784_f6171074
$ DATABASE_URL=... KEY_VAULTS_SECRET=... LOBE_CORE_ADDR=127.0.0.1:0 LOBE_CORE_TRACING_DIR=<tmp> LOBE_CORE_SHUTDOWN_TIMEOUT=5s <tmp>/lobe-core
listening_addr=127.0.0.1:40151
health_status=200 health_body={"status":"ok"}
connect_unauth_status=401 connect_unauth_body={"code":"unauthenticated","message":"authentication required"}
after_sigterm_exit=0
--- stderr ---
time=2026-12-20T00:58:00.754+08:00 level=INFO msg="lobe-core runtime assembled" addr=127.0.0.1:0 tracing_store=file authn=api_key browser_session=disabled oidc=disabled key_vaults=enabled comfyui_webapi=true extra_routes=0 shutdown_timeout=5s
time=2026-12-20T00:58:00.754+08:00 level=INFO msg="lobe-core listening" addr=127.0.0.1:40151
time=2026-12-20T00:58:00.945+08:00 level=INFO msg="lobe-core stopped"
secret_leak=no
$ docker exec ... DROP DATABASE lobe_native_edge_smoke_1196784_f6171074 WITH (FORCE)
leftover_lobe_native_edge_dbs:
```

### 7.6 临时库清理与既有库保护

```text
$ docker exec lobe-postgres ... "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_edge_%' ORDER BY 1"
（空输出，无 lobe_native_edge_* 残留）
$ docker exec lobe-postgres ... "SELECT datname FROM pg_database WHERE datname IN ('lobechat_test_hl')"
lobechat_test_hl
```
