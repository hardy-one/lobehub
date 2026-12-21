> **历史快照**：本文记录 LOBE-752 装配当时的挂载清单；当前状态见 `internal/edge/assembly/README.md`；历史门禁证据与数字保持原样。

# L3 装配 C 交付报告：`cmd/lobe-core` 挂载 746～750 新服务（LOBE-752）

## 1. 基线与隔离

- 基线主仓：`/home/hardy/Workspace/LobeHub/lobehub`（Node/TS 语义参照；仅只读）
- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 SHA：`321af90f25b8e93e7a64a8478eba362706484077`（启动前确认，主线 worktree 干净）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-edge-cmd-core-c`
- 本任务分支：`refactor/native-layer3-edge-cmd-core-c`
- 实现提交 SHA：`cb9cc2d2dd1a4df77221e7a5d43fabe7f013e0fb`（本报告随后续文档提交落库）

本任务只改装配层、测试、README 与交付报告：在 LOBE-745 的 19 个已挂载服务基础上，
把 LOBE-746～750 已交付且当前存在 handler 的 6 个 ConnectRPC 服务接入 `cmd/lobe-core`，
累计挂载 25 个服务。未修改任何业务域行为、proto 或生成物，未 push。

## 2. 交付文件

- `internal/edge/assembly/runtime.go`：新增 6 个 ConnectRPC service 的
  `ServiceFactory` 注册与默认依赖注入（clock / KeyVaults gatekeeper）。
- `internal/edge/assembly/assembly_pg_test.go`：新增 6 个服务路径的路由注册 smoke
  （5 个需要认证的服务未认证 401 非 404；公开 `OauthHandoffService` 无凭证 200 非
  404），并新增 API Key 认证访问 `NotificationService` 与 `PluginService` 的闭环断言。
- `cmd/lobe-core/e2e_pg_test.go`：在真实 PG 临时库上补充 6 个新服务路径的 `run()`
  端到端断言、公开 `OauthHandoffService` 无凭证可达、API Key 认证访问
  `NotificationService`、未知路径 404 与优雅停机。
- `internal/edge/assembly/README.md`：更新 25 个已挂载服务清单、注入方式、环境变量、
  公开 handoff 例外、未挂载占位服务与缺口。
- `internal/edge/assembly/doc.go`：补充 OAuth client/handoff 数据面已挂载、OIDC 登录
  认证仍关闭的边界说明。
- `docs/development/native-layer3-edge-cmd-core-c-report.md`：本报告。

## 3. 新增挂载与注入

| ConnectRPC 服务 | Handler / 构造 | 装配注入 |
| --- | --- | --- |
| `lobehub.v1.identity.NotificationService` | `identity/api.NewNotificationHandler` | `identity/app.WithNotificationClock(now)` |
| `lobehub.v1.identity.OauthAppService` | `identity/api.NewOauthAppHandler` | `identity/app.WithOAuthAppClock(now)`、`identity/app.WithOAuthAppGateKeeper(gateKeeper)` |
| `lobehub.v1.identity.OauthHandoffService` | `identity/api.NewOauthHandoffHandler` | `identity/app.WithOAuthHandoffClock(now)`；按 proto 契约为公开服务 |
| `lobehub.v1.identity.PushTokenService` | `identity/api.NewPushTokenHandler` | `identity/app.WithPushTokenClock(now)` |
| `lobehub.v1.integration.PluginService` | `integration/api.NewPluginHandler` | `integrationOpts`（`WithClock(now)`；handler 自身消费 clock） |
| `lobehub.v1.integration.SkillService` | `integration/api.NewSkillHandler` | `integrationOpts`（`WithClock(now)`；handler 自身消费 clock） |

LOBE-746（Thread/TopicShare）、LOBE-747（Agent lifecycle）、LOBE-748（Workspace
invitation/leave/remove）扩展的是既有 `ConversationService`、`AgentService`、
`WorkspaceService` handler，不新增独立 service，无需额外工厂。

## 4. 已挂载 / 未挂载清单

### 4.1 已挂载（25 个）

1. `lobehub.v1.identity.ResourcePermissionService`
2. `lobehub.v1.identity.IdentityService`
3. `lobehub.v1.identity.ApiKeyService`
4. `lobehub.v1.identity.AuthService`
5. `lobehub.v1.identity.NotificationService`（LOBE-749）
6. `lobehub.v1.identity.OauthAppService`（LOBE-749）
7. `lobehub.v1.identity.OauthHandoffService`（LOBE-749）
8. `lobehub.v1.identity.PushTokenService`（LOBE-749）
9. `lobehub.v1.model.LLMGenerationTracingService`
10. `lobehub.v1.agent.AgentService`
11. `lobehub.v1.conversation.ConversationService`
12. `lobehub.v1.workspace.WorkspaceService`
13. `lobehub.v1.knowledge.KnowledgeService`
14. `lobehub.v1.knowledge.UserMemoryService`
15. `lobehub.v1.knowledge.ExpertiseService`
16. `lobehub.v1.integration.DeviceService`
17. `lobehub.v1.integration.ConnectorService`
18. `lobehub.v1.integration.InboundWebhookService`
19. `lobehub.v1.integration.AgentBotProviderService`
20. `lobehub.v1.integration.SystemBotProviderService`
21. `lobehub.v1.integration.MessengerInstallationService`
22. `lobehub.v1.integration.MessengerAccountLinkService`
23. `lobehub.v1.integration.AgentInboxService`
24. `lobehub.v1.integration.PluginService`（LOBE-750）
25. `lobehub.v1.integration.SkillService`（LOBE-750）

HTTP 路由保持 `GET /healthz`、`POST /webapi/create-image/comfyui` 与可选 `ExtraRoutes`。

### 4.2 明确未挂载

| 服务 | 原因 |
| --- | --- |
| `lobehub.v1.integration.IntegrationService` | Layer 0 空占位 proto（无 RPC），无业务 handler |
| `lobehub.v1.model.ModelService` | Layer 0 空占位 proto（无 RPC），无业务 handler |
| `lobehub.internal.v1.WorkerService` | 内部 worker gRPC 服务，由 Rust `lobe-worker` 提供，不属于 edge 面 |

### 4.3 `OauthHandoffService` 公开契约说明

`proto/lobehub/v1/identity/oidc.proto` 与 `internal/domain/identity/app/README.md`
明确将该服务定义为公开服务：desktop poller 在登录前运行，browser callback 也没有
session；隔离依赖不可猜的 `(id, client)` + 5 分钟 TTL + 一次性消费。因此该服务路径
未认证时不会返回 401，而是按 handler 参数校验/业务结果返回；若强行在 edge 层要求
401 会破坏既有 OAuth handoff 契约。本任务以“路径已挂载、非 404、无凭证可到达”
进行验证（200），其余 5 个新增服务均严格验证未认证 401。

## 5. 环境变量

没有新增必填环境变量。`KEY_VAULTS_SECRET` 除 API Key HMAC / integration cipher /
ComfyUI 外，现同时注入 `OAuthAppService` 的 client secret 加密 gatekeeper。

- 必填：`DATABASE_URL`、`KEY_VAULTS_SECRET`
- 可选：`KEY_VAULTS_FALLBACK_SECRET`、`LOBE_CORE_ADDR`（回退 `HOST`/`PORT`）、
  `LOBE_CORE_SHUTDOWN_TIMEOUT`、`LOBE_CORE_TRUSTED_PROXIES`、
  `LOBE_CORE_TRACING_DIR`、`NODE_ENV`、`ENABLE_LLM_GENERATION_TRACING_S3`、`S3_*`、
  `COMFYUI_DEFAULT_URL`、`OIDC_ENABLE_API_SCOPES`（`OauthAppService` 允许 API Key
  scope 的开关，仅值为 `1` 时开启）
- `ENABLE_OIDC` / `JWKS_KEY` 仍显式拒绝：OIDC 登录认证所需用户状态 / 浏览器 Session
  store 尚未交付；已挂载的 `OauthAppService` / `OauthHandoffService` 只提供 OIDC
  client 配置和一次性 handoff 数据面，不提供登录/授权/token 交换。

完整清单见 `internal/edge/assembly/README.md` §3。

## 6. 测试覆盖

- 真实 PG 临时库：`cmd/lobe-core` 使用
  `lobe_native_edge_cmdcore_<pid>_<token>_main`，`internal/edge/assembly` 使用
  `lobe_native_edge_assembly_<pid>_<token>_main`；均运行 Goose 全量迁移、结束
  `DROP DATABASE ... WITH (FORCE)` 并只检查本次 run 前缀残留，不触碰
  `lobechat_test_hl`。
- `internal/edge/assembly`：25 个已挂载服务路径全部验证非 404；其中 24 个需要认证的
  服务未认证返回 Connect `unauthenticated`（401），公开 `OauthHandoffService` 无凭证
  调用 `OauthHandoffExists` 返回 200；API Key 认证闭环覆盖既有 `AgentService` 与新增
  `NotificationService`、`PluginService`；health、ComfyUI 401、graceful shutdown、
  ExtraRoutes、不可达 DB 与 S3 配置失败路径继续通过。
- `cmd/lobe-core`：真实 `run()` 启动、解析监听地址、`/healthz` 200、12 个新增/既有
  服务路径未认证 401（非 404）、公开 `OauthHandoffService` 无凭证 200、API Key 认证
  访问 `AgentService/ListAgents` 与 `NotificationService/ListNotifications`、未知路径
  404、上下文取消后优雅停机且日志记录 `lobe-core stopped`；缺配置 / 非法 DSN 失败
  路径继续通过。
- 编译后二进制 smoke：真实 `lobe-core` 监听随机端口，验证 health、新增服务 401/公开
  handoff 200、API Key 认证 200、未知路径 404、SIGTERM 退出码 0 与日志脱敏；临时库
  清理后无 `lobe_native_edge_*` 残留，`lobechat_test_hl` 保留。

## 7. 验证命令与原始输出

以下输出来自实现提交前的工作树（基线
`321af90f25b8e93e7a64a8478eba362706484077`）。实现提交 SHA 回填后，工作树应保持干净。

### 7.1 格式、vet、lint、双构建、`make gen-check`

```text
$ gofmt -l cmd/lobe-core internal/edge/assembly
gofmt_exit=0
$ git diff --check
diff_check_exit=0
$ go vet ./...
vet_exit=0
$ /home/hardy/go/bin/golangci-lint run ./cmd/lobe-core/... ./internal/edge/...
0 issues.
lint_exit=0
$ go build ./...
build_exit=0
$ CGO_ENABLED=0 go build ./...
build_cgo0_exit=0
$ PATH=<mainline .tools/bin:.tools/cargo/bin:tools/ts/node_modules/.bin>:$PATH make gen-check
cd proto && buf generate
sqlc generate
gen_check_exit=0
```

### 7.2 验收测试（真实 PG、`-p 1`）

```text
$ go test -p 1 -count=1 ./cmd/lobe-core/... ./internal/edge/...
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	2.051s
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.040s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	2.083s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.658s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.839s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.035s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.306s
exit=0
```

### 7.3 路由注册与 API Key 认证 focus 输出

```text
$ go test -v -p 1 -count=1 -run TestRuntimeRegistersAllDeliveredServices ./internal/edge/assembly/...
--- PASS: TestRuntimeRegistersAllDeliveredServices (0.02s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/healthz (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.ResourcePermissionService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.IdentityService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.ApiKeyService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.AuthService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.NotificationService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.OauthAppService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/identity.PushTokenService (0.00s)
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
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.PluginService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/integration.SkillService (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/public_OauthHandoffService_is_mounted_without_authentication (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/unknown_path_stays_404 (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/comfyui_webapi_is_mounted_with_401_shape (0.00s)
    --- PASS: TestRuntimeRegistersAllDeliveredServices/startup_logs_redact_secrets (0.00s)
PASS
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	23.933s

$ go test -v -p 1 -count=1 -run TestRuntimeAuthenticatedAPIKeyRequest ./internal/edge/assembly/...
=== RUN   TestRuntimeAuthenticatedAPIKeyRequest
--- PASS: TestRuntimeAuthenticatedAPIKeyRequest (0.05s)
PASS
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	5.265s

$ go test -v -p 1 -count=1 -run TestRunServesHealthNewServicesAndGracefulShutdown ./cmd/lobe-core/...
--- PASS: TestRunServesHealthNewServicesAndGracefulShutdown (0.06s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/healthz (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/identity.AuthService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/agent.AgentService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.AgentBotProviderService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.SystemBotProviderService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.MessengerInstallationService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.MessengerAccountLinkService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.AgentInboxService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/identity.NotificationService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/identity.OauthAppService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/identity.PushTokenService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.PluginService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/integration.SkillService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/public_OauthHandoffService_is_mounted_without_authentication (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/api_key_authenticated_AgentService (0.01s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/api_key_authenticated_NotificationService (0.00s)
    --- PASS: TestRunServesHealthNewServicesAndGracefulShutdown/unknown_path_stays_404 (0.00s)
PASS
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.019s
```

### 7.4 编译后真实二进制 smoke

```text
== create temp db ==
db_name=lobe_native_edge_smoke_2578651_ebbb52b7
== migrate ==
migrate_exit=0
== seed api key ==
seeded_api_key_rows=1
== build ==
build_exit=0
== start ==
listening_addr=127.0.0.1:34369
health_status=200 health_body={"status":"ok"}
route=identity.NotificationService/ListNotifications status=401 body={"code":"unauthenticated","message":"authentication required"}
route=identity.OauthAppService/ListOauthApps status=401 body={"code":"unauthenticated","message":"authentication required"}
route=identity.PushTokenService/UnregisterPushToken status=401 body={"code":"unauthenticated","message":"authentication required"}
route=integration.PluginService/ListInstalledPlugins status=401 body={"code":"unauthenticated","message":"authentication required"}
route=integration.SkillService/ListSkills status=401 body={"code":"unauthenticated","message":"authentication required"}
route=identity.OauthHandoffService/OauthHandoffExists status=200 body={}
route=identity.NotificationService/ListNotifications_apikey status=200 body={}
route=integration.PluginService/ListInstalledPlugins_apikey status=200 body={"limit":50}
route=unknown status=404 body=404 page not found
== sigterm ==
after_sigterm_exit=0
--- stderr ---
time=2026-12-21T13:17:17.352+08:00 level=INFO msg="lobe-core runtime assembled" addr=127.0.0.1:0 tracing_store=file authn=api_key browser_session=disabled oidc=disabled key_vaults=enabled comfyui_webapi=true extra_routes=0 shutdown_timeout=5s
time=2026-12-21T13:17:17.352+08:00 level=INFO msg="lobe-core listening" addr=127.0.0.1:34369
time=2026-12-21T13:17:17.556+08:00 level=INFO msg="lobe-core stopped"
secret_leak=no
shutdown_log=yes
== cleanup ==
dropped=lobe_native_edge_smoke_2578651_ebbb52b7
leftover_lobe_native_edge_dbs:
lobechat_test_hl_present:
lobechat_test_hl
```

## 8. 缺口与未做

- `IntegrationService`、`ModelService` 仍是空占位 proto，保持不挂载；
- `WorkerService` 属内部 gRPC 面，由 Rust `lobe-worker` 提供，不挂到 edge；
- 浏览器 Session / OIDC 登录认证仍未交付，`ENABLE_OIDC` / `JWKS_KEY` 继续显式拒绝；
- 不启动 Redis / River / Rust worker / 外部 Provider，不执行迁移，不实现 TLS / 容器部署；
- `OauthHandoffService` 按既有 proto 契约保持公开；未为了统一 401 而改变其业务语义；
- 未改任何 domain 业务逻辑、proto 或生成物。
