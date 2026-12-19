# edge/assembly — `lobe-core` 可运行装配

本包把已交付的 `lobe-core` 边缘能力装配成可运行的进程入口：读取并校验配置、
建立唯一 PostgreSQL 连接池与派生 `*sql.DB`、构造 authn、构造 `internal/edge/server`
的 ConnectRPC 服务、挂载全部已交付 domain handler，并通过 `internal/edge/app`
组合 `/healthz`、ComfyUI webapi 与可选 ExtraRoutes。

`cmd/lobe-core/main.go` 只负责读取环境变量、装配 `Runtime`、监听 TCP 与等待信号；
全部依赖构造、HTTP composer 与 graceful shutdown 都在本包完成并可直接测试。

## 1. 文件

| 文件                  | 职责                                                                                                                                                                                                    |
| --------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `doc.go`              | 包说明、装配范围与显式降级规则                                                                                                                                                                          |
| `config.go`           | 环境变量名常量、`Config`、`LoadConfig` / `LoadConfigFromEnv`、配置校验与脱敏展示                                                                                                                        |
| `runtime.go`          | `Runtime`、`New`、`Option`（logger/clock/extra routes）、authn/tracing/handler 装配、`Handler`、`HTTPServer`、`Serve`（graceful shutdown）、`Close`                                                     |
| `config_test.go`      | 配置解析 / 校验、OIDC/S3 开关、地址 / 超时 / 代理、错误不泄漏 DSN/secret                                                                                                                                |
| `assembly_pg_test.go` | 真实 PostgreSQL 17 临时库 `lobe_native_edge_assembly_*`：health、12 个 ConnectRPC 服务路径注册、未认证 401、ComfyUI 401、API Key 认证闭环、graceful shutdown、ExtraRoutes、不可达 DB 与 S3 配置失败路径 |

## 2. 启动方式

从仓库根目录：

```bash
go build ./cmd/lobe-core
DATABASE_URL='<postgres-dsn>' \
KEY_VAULTS_SECRET='<base64-16/24/32-byte-key>' \
LOBE_CORE_ADDR=127.0.0.1:3010 \
./lobe-core
```

`go build ./cmd/lobe-core` 产物位于当前目录的 `lobe-core`（也可用
`make build-go` 输出到 `dist/native/lobe-core`，`dist/` 由仓库忽略）。
启动时不连接 Redis、Rust worker 或外部模型 Provider；数据库连接会在启动时
Ping 一次，失败即退出并返回非零状态。

进程收到 `SIGINT` / `SIGTERM` 后：

1. 停止接受新 HTTP 连接（`http.Server.Shutdown`，超时由
   `LOBE_CORE_SHUTDOWN_TIMEOUT` 控制，默认 `10s`）；
2. 等待在途请求结束（超时后强制关闭连接）；
3. 依次关闭派生 `*sql.DB` 与底层 `pgxpool`；
4. 正常退出（退出码 0）；启动 / 监听 / 服务错误返回退出码 1。

## 3. 环境变量清单（仅名称）

### 3.1 必填

| 变量名              | 说明                                                                              |
| ------------------- | --------------------------------------------------------------------------------- |
| `DATABASE_URL`      | PostgreSQL DSN；启动时校验语法并建立 pgxpool + `database/sql` 句柄                |
| `KEY_VAULTS_SECRET` | KeyVaults AES-GCM 与 API Key HMAC 的 active secret（Base64 解码后 16/24/32 字节） |

### 3.2 可选

| 变量名                                                                                                                                                                                                                               | 缺省行为 / 说明                                                                                            |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------- |
| `KEY_VAULTS_FALLBACK_SECRET`                                                                                                                                                                                                         | 可选轮换 secret；不配置则不启用 fallback                                                                   |
| `LOBE_CORE_ADDR`                                                                                                                                                                                                                     | 监听地址 `host:port`；缺省依次回退 `HOST`/`PORT`，再缺省 `:3010`                                           |
| `HOST`                                                                                                                                                                                                                               | 仅作为 `LOBE_CORE_ADDR` 未配置时的 host 回退                                                               |
| `PORT`                                                                                                                                                                                                                               | 仅作为 `LOBE_CORE_ADDR` 未配置时的 port 回退（默认 `3010`）                                                |
| `LOBE_CORE_SHUTDOWN_TIMEOUT`                                                                                                                                                                                                         | Go duration，默认 `10s`；必须为正数                                                                        |
| `LOBE_CORE_TRUSTED_PROXIES`                                                                                                                                                                                                          | 逗号分隔的可信代理 IP/CIDR；未配置时忽略转发头，仅取 TCP peer IP                                           |
| `LOBE_CORE_TRACING_DIR`                                                                                                                                                                                                              | 设置后启用本地文件 tracing payload store，值为根目录；未设置且 `NODE_ENV=development` 时也启用文件 store   |
| `NODE_ENV`                                                                                                                                                                                                                           | 仅当值为 `development` 且未启用 S3 tracing 时选择文件 tracing store                                        |
| `ENABLE_LLM_GENERATION_TRACING_S3`                                                                                                                                                                                                   | `1` 启用 S3 tracing store（需完整 `S3_*` 配置；配置缺失 / 非法启动即失败）；`0` 或空为关闭；其他值配置错误 |
| `S3_ACCESS_KEY_ID` / `S3_SECRET_ACCESS_KEY` / `S3_ENDPOINT` / `S3_INTERNAL_ENDPOINT` / `S3_REGION` / `S3_BUCKET` / `S3_ENABLE_PATH_STYLE` / `S3_SET_ACL` / `S3_PREVIEW_URL_EXPIRE_IN` / `S3_PUBLIC_DOMAIN` / `NEXT_PUBLIC_S3_DOMAIN` | 仅 S3 tracing 启用时由 `internal/platform/storage` 读取 / 校验                                             |
| `COMFYUI_DEFAULT_URL`                                                                                                                                                                                                                | ComfyUI 客户端默认 base URL；请求内显式 `baseURL` 优先                                                     |
| `ENABLE_OIDC`                                                                                                                                                                                                                        | **当前显式拒绝**：OIDC / 用户状态 store 尚未交付；设为真值会以配置错误阻止启动                             |
| `JWKS_KEY`                                                                                                                                                                                                                           | **当前显式拒绝**：同上；非空会以配置错误阻止启动                                                           |

说明：浏览器 Session Cookie 认证当前也未接线（`SessionStore` 尚未交付）。
`internal/edge/authn.Authenticator` 只注入已交付的 API Key verifier；无凭证请求
统一落到 handler 的 `Unauthenticated`，不会静默当作匿名成功。上述拒绝规则保证
配置了 OIDC/JWKS 时不会 “看起来启动了但实际忽略认证开关”。

## 4. 已挂载服务

`edge/server.New` 必填 `ResourcePermissionService` 与 `LLMGenerationTracingService`，
其余通过 `ServiceFactory` 封装各 `api.New*Handler(db).Handler(...)`：

| ConnectRPC 服务                                 | 路径前缀                                          | 实现来源                                                                                                         |
| ----------------------------------------------- | ------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `lobehub.v1.identity.ResourcePermissionService` | `/lobehub.v1.identity.ResourcePermissionService/` | `identity/api.NewResourcePermissionHandler` + `identity/app.NewResourcePermissionService`                        |
| `lobehub.v1.identity.IdentityService`           | `/lobehub.v1.identity.IdentityService/`           | `identity/api.NewSessionHandler`                                                                                 |
| `lobehub.v1.identity.ApiKeyService`             | `/lobehub.v1.identity.ApiKeyService/`             | `identity/api.NewApiKeyHandlerWithService`（显式注入 hash secrets /gatekeeper/clock）                            |
| `lobehub.v1.model.LLMGenerationTracingService`  | `/lobehub.v1.model.LLMGenerationTracingService/`  | `model/api.NewLLMGenerationTracingHandler` + `model/app/tracing.NewService` + `model/store.NewTracingRepository` |
| `lobehub.v1.conversation.ConversationService`   | `/lobehub.v1.conversation.ConversationService/`   | `conversation/api.NewConversationHandler`（Topic + Message）                                                     |
| `lobehub.v1.workspace.WorkspaceService`         | `/lobehub.v1.workspace.WorkspaceService/`         | `workspace/api.NewWorkspaceHandler`（Workspace/Member/Team/Invitation/UserSettings）                             |
| `lobehub.v1.knowledge.KnowledgeService`         | `/lobehub.v1.knowledge.KnowledgeService/`         | `knowledge/api.NewKnowledgeBaseHandler`（KB + Document/History/Query/Write）                                     |
| `lobehub.v1.knowledge.UserMemoryService`        | `/lobehub.v1.knowledge.UserMemoryService/`        | `knowledge/api.NewUserMemoryHandler`                                                                             |
| `lobehub.v1.knowledge.ExpertiseService`         | `/lobehub.v1.knowledge.ExpertiseService/`         | `knowledge/api.NewExpertiseHandler`                                                                              |
| `lobehub.v1.integration.DeviceService`          | `/lobehub.v1.integration.DeviceService/`          | `integration/api.NewDeviceHandler`                                                                               |
| `lobehub.v1.integration.ConnectorService`       | `/lobehub.v1.integration.ConnectorService/`       | `integration/api.NewConnectorHandler`（注入 KeyVaults cipher）                                                   |
| `lobehub.v1.integration.InboundWebhookService`  | `/lobehub.v1.integration.InboundWebhookService/`  | `integration/api.NewInboundWebhookHandler`（注入 KeyVaults cipher）                                              |

HTTP 路由：

- `GET /healthz`：由 `edge/app` 内置健康检查提供，返回 `200 {"status":"ok"}`；
- `POST /webapi/create-image/comfyui`：由真实 `createimagecomfyui.Handler` 提供，
  复用同一 authn/EdgeResolver，并按 KeyVaults secret 支持内部 Bearer；
- `ExtraRoutes`：通过 `assembly.WithExtraRoutes` 透传给 `edge/app`，当前生产装配不登记额外路由；
- 未知路径：落到 Connect handler 返回 404。

## 5. 依赖与降级规则

- PostgreSQL：`postgres.NewPool` 建立并 Ping；再通过 `stdlib.OpenDBFromPool` 派生
  `*sql.DB` 供领域 handler 使用。关闭时先关 `*sql.DB` 再关 pgxpool。
- KeyVaults：启动时用 `KEY_VAULTS_SECRET` / 可选 fallback 构造
  `crypto.KeyVaultsGateKeeper`，同时注入 API Key verifier、API Key 签发服务、
  integration cipher 与 ComfyUI handler。
- tracing payload store：
  - `ENABLE_LLM_GENERATION_TRACING_S3=1`：必须提供合法 S3 配置，否则 `New` 返回错误；
  - 未启用 S3 且 `LOBE_CORE_TRACING_DIR` 非空或 `NODE_ENV=development`：使用文件 store；
  - 否则 payload store 为 `nil`（`TracingService.IsEnabled()==false`），但 tracing 查询与
    feedback 更新仍通过 PostgreSQL repository 工作；启动日志会明确记录 `tracing_store=disabled`。
- 浏览器 Session / OIDC：未交付 store，当前关闭；显式设置 `ENABLE_OIDC` 或 `JWKS_KEY`
  返回配置错误。
- Redis / Rust worker / 外部 Provider：启动阶段不连接；未挂载的
  `AgentService`、`IntegrationService`、`ModelService` 仍是空占位服务。

## 6. 测试

```bash
go test -timeout 300s -p 1 -count=1 ./cmd/lobe-core/... ./internal/edge/assembly/...
```

真实 PG 测试（`TestMain`）使用 `LOBE_NATIVE_TEST_POSTGRES_DSN`、`POSTGRES_PASSWORD`
或容器 `lobe-postgres` 发现连接信息，创建唯一临时库
`lobe_native_edge_assembly_<pid>_<token>_main`，运行 Goose 全量迁移，结束
`DROP DATABASE ... WITH (FORCE)` 并只检查本次 run 前缀的残留；不会触碰
`lobechat_test_hl` 或其他已有数据库。测试监听 `127.0.0.1:0` / `httptest`，不使用固定端口。

## 7. 明确未做

- 不启动 Redis、River worker、Rust `lobe-worker` 或外部模型 Provider；
- 不执行数据库迁移（启动流程只连接和 Ping；迁移由部署 / 运维命令执行）；
- 不实现浏览器 Session 认证、OIDC Provider / 回调、Passkey/2FA；
- 不挂载 SPA / 静态资源、`/api/v1`、OpenIDs/OAuth 回调、webhook 回调或其它
  `webapi/*` 路由；
- 不实现 TLS 终止、容器编排或完整生产部署配置；
- 不修改任何业务域行为、proto 或生成物。
