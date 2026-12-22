# edge/assembly — `lobe-core` 可运行装配

本包把已交付的 `lobe-core` 边缘能力装配成可运行的进程入口：读取并校验配置、
建立唯一 PostgreSQL 连接池与派生 `*sql.DB`、构造 authn、构造 `internal/edge/server`
的 ConnectRPC 服务、挂载全部已交付 domain handler，并通过 `internal/edge/app`
组合 `/healthz`、ComfyUI webapi 与可选 ExtraRoutes；同时通过 `tools/wiring`
组合全部 36 个 Tier 1 builtin 工具注册表，经 `Runtime.ToolRegistry()` 提供给上层
AgentRuntime。

`cmd/lobe-core/main.go` 只负责读取环境变量、装配 `Runtime`、确认
`Runtime.ToolRegistry()` 可用、监听 TCP 与等待信号；全部依赖构造、HTTP composer
与 graceful shutdown 都在本包完成并可直接测试。

## 1. 文件

| 文件                  | 职责                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| --------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `doc.go`              | 包说明、装配范围与显式降级规则                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `config.go`           | 环境变量名常量、`Config`、`LoadConfig` / `LoadConfigFromEnv`、配置校验与脱敏展示                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `runtime.go`          | `Runtime`、`New`、`Option`（logger/clock/extra routes/authenticator/observer/rate limit/extra services/intervention hooks）、`ServicePaths`、`ToolRegistry`、`InternalVerifier`、`OperationLiveness`、authn/tracing/handler 装配、`Handler`、`HTTPServer`、`Serve`（graceful shutdown）、`Close`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `tools.go`            | ToolRegistry 组合根：调用 `tools/wiring` 首批 6 + 第二批 15 + 内容/交互 9 + UI/产物 6 的真实 PG 组合函数，校验 36 个 Tier 1 identifier 与 fail-closed 约束                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `config_test.go`      | 配置解析 / 校验、OIDC/S3 开关、地址 / 超时 / 代理、错误不泄漏 DSN/secret                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `tools_test.go`       | ToolRegistry 无 DB / 部分依赖缺失 fail-closed、nil Runtime provider 回归                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `tools_pg_test.go`    | 真实 PostgreSQL 17 临时库：Runtime.ToolRegistry() 36 工具、calculator / memory / work / notebook 执行、deferred UI 端口 unavailable、Tier 2/3 未注册                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `assembly_pg_test.go` | 真实 PostgreSQL 17 临时库 `lobe_native_edge_assembly_*`：health、71 个 ConnectRPC 服务路径注册（含 LOBE-753～764 新增 FileService、ConnectorOAuth/Tool/Scope、Project/ProjectWorkingDirectory/Task、AgentDocument/Share/Label、Upload、Trash 服务，LOBE-766～770 新增 Goal、Work、AgentQuota/CronJob/HistoryJob、KnowledgeBaseOps、DocumentComment/Like/Share、FileShare 服务，LOBE-774～778 新增 ProjectReview/Site/Agent/ChatGroup、Operation/Intervention、Channel、OauthServer 服务，LOBE-781～785 新增 WorkspaceAudit、AgentEval、ChannelOps、Favorite、ResourceTransferRequest 服务，LOBE-788～792 新增 Meeting、Contact、ContactRequest、ContactTag、EmojiPack、TaskComment、TaskActivity、AgentMail 服务，以及 LOBE-822 新增 ModelService、GenerationService、UsageService 服务）、未认证 401（公开 `OauthHandoffService` 例外）、ComfyUI 401、API Key 认证闭环、graceful shutdown、ExtraRoutes、占位服务 404、不可达 DB 与 S3 配置失败路径 |
| `assembly_edge_i_pg_test.go` | 真实 PostgreSQL 17 + HTTP 探针：LOBE-788～792 八个新服务的 Connect 路径互不冲突、未认证 / 伪造 `X-User-Id` / 伪造 `X-Workspace-Id` 返回 401、认证后八个服务可达、伪造 actor 头与请求体 actor 不改变归属、identity/model/conversation/workspace/integration/knowledge 既有代表服务回归、实时监听 graceful shutdown 与幂等 Close |
| `edge_traffic_matrix_pg_test.go` | 真实 PostgreSQL 17 临时库 + `assembly.New` + `httptest` 流量矩阵（LOBE-812）：API key 逐路径 scope 矩阵（identity/knowledge/conversation/workspace/integration/agent/edge 代表服务与本批新增 RPC）、会话/匿名主体不受 scope 限制、限流 429 + `Retry-After`（注入时钟）、`X-Request-Id`/`traceparent`/`tracestate` 与结构化访问日志/Observer、测试专用服务 panic recover、71 个已挂载服务的显式 scope 覆盖审计与 procedure override 校验 |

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

| 变量名                                                                                                                                                                                                                               | 缺省行为 / 说明                                                                                                  |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------- |
| `KEY_VAULTS_FALLBACK_SECRET`                                                                                                                                                                                                         | 可选轮换 secret；不配置则不启用 fallback                                                                         |
| `LOBE_CORE_ADDR`                                                                                                                                                                                                                     | 监听地址 `host:port`；缺省依次回退 `HOST`/`PORT`，再缺省 `:3010`                                                 |
| `HOST`                                                                                                                                                                                                                               | 仅作为 `LOBE_CORE_ADDR` 未配置时的 host 回退                                                                     |
| `PORT`                                                                                                                                                                                                                               | 仅作为 `LOBE_CORE_ADDR` 未配置时的 port 回退（默认 `3010`）                                                      |
| `LOBE_CORE_SHUTDOWN_TIMEOUT`                                                                                                                                                                                                         | Go duration，默认 `10s`；必须为正数                                                                              |
| `LOBE_CORE_TRUSTED_PROXIES`                                                                                                                                                                                                          | 逗号分隔的可信代理 IP/CIDR；未配置时忽略转发头，仅取 TCP peer IP                                                 |
| `LOBE_CORE_TRACING_DIR`                                                                                                                                                                                                              | 设置后启用本地文件 tracing payload store，值为根目录；未设置且 `NODE_ENV=development` 时也启用文件 store         |
| `NODE_ENV`                                                                                                                                                                                                                           | 仅当值为 `development` 且未启用 S3 tracing 时选择文件 tracing store                                              |
| `ENABLE_LLM_GENERATION_TRACING_S3`                                                                                                                                                                                                   | `1` 启用 S3 tracing store（需完整 `S3_*` 配置；配置缺失 / 非法启动即失败）；`0` 或空为关闭；其他值配置错误       |
| `S3_ACCESS_KEY_ID` / `S3_SECRET_ACCESS_KEY` / `S3_ENDPOINT` / `S3_INTERNAL_ENDPOINT` / `S3_REGION` / `S3_BUCKET` / `S3_ENABLE_PATH_STYLE` / `S3_SET_ACL` / `S3_PREVIEW_URL_EXPIRE_IN` / `S3_PUBLIC_DOMAIN` / `NEXT_PUBLIC_S3_DOMAIN` | 仅 S3 tracing 启用时由 `internal/platform/storage` 读取 / 校验                                                   |
| `COMFYUI_DEFAULT_URL`                                                                                                                                                                                                                | ComfyUI 客户端默认 base URL；请求内显式 `baseURL` 优先                                                           |
| `OIDC_ENABLE_API_SCOPES`                                                                                                                                                                                                             | 仅 `OauthAppService` 读取：值为 `1` 时允许 API Key scope 作为 OAuth client scope；未设置时仅允许 OIDC 内建 scope |
| `ENABLE_OIDC`                                                                                                                                                                                                                        | **当前显式拒绝**：OIDC 登录认证所需用户状态 / 浏览器 Session store 尚未交付；设为真值会以配置错误阻止启动        |
| `JWKS_KEY`                                                                                                                                                                                                                           | **当前显式拒绝**：同上；非空会以配置错误阻止启动                                                                 |

说明：浏览器 Session Cookie 认证当前也未接线（`SessionStore` 尚未交付）。
`internal/edge/authn.Authenticator` 注入 API Key verifier，并在配置
`LOBE_INTERNAL_JWKS` 时注入 `HeteroOperationVerifier`（tRPC/route-handler
表面识别 `Authorization: Bearer` operation token，`Method=internal_operation`），
同时通过 `Runtime.InternalVerifier()` 与 `Runtime.OperationLiveness()` 暴露
`HeteroOperationVerifier` 和 `OperationLivenessStore`（`agent_operations` 真实
PG 查询，仅允许 `running`）。`WithInterventionResolvedHook` /
`WithInterventionCancelledHook` 可把干预 resolution 续跑 hook 透传到
`InterventionHandler`。除有意公开的
`OauthHandoffService` 外，无凭证请求由各 handler 的 actor 校验返回 `Unauthenticated`，
不会静默当作匿名成功。`OauthAppService` 与 `OauthHandoffService` 的 ConnectRPC
数据面已挂载，但 OIDC 登录 / 授权 /token 交换仍不在本装配内。上述拒绝规则保证配置了
OIDC/JWKS 时不会 “看起来启动了但实际忽略认证开关”。

## 4. 已挂载服务

`edge/server.New` 必填 `ResourcePermissionService` 与 `LLMGenerationTracingService`，
其余通过 `ServiceFactory` 封装各 `api.New*Handler(db, opts...).Handler(...)`，
共挂载全部 71 个已实现 edge ConnectRPC 服务（在 LOBE-763 的 29 个基础上
接入 LOBE-759～764 的 8 个项目 / 任务 / Agent 资源 / 上传 / 回收站服务，接入
LOBE-766～770 的 10 个 Goal/Work/AgentQuota/AgentCronJob/AgentHistoryJob/
DocumentComment/DocumentLike/DocumentShare/FileShare/KnowledgeBaseOps 服务，
接入 LOBE-774～778 的 8 个 ProjectReview/ProjectSite/ProjectAgent/
ProjectChatGroup/Operation/Intervention/Channel/OauthServer 服务，
接入 LOBE-781～785 的 5 个 WorkspaceAudit/AgentEval/ChannelOps/Favorite/
ResourceTransferRequest 服务，接入 LOBE-788～792 的 8 个 Meeting/Contact/
ContactRequest/ContactTag/EmojiPack/TaskComment/TaskActivity/AgentMail 服务，
并接入 LOBE-822 的 3 个 ModelService/GenerationService/UsageService 服务）：

认证属性：除 `lobehub.v1.identity.OauthHandoffService` 为有意公开的合约（无凭证
可调用，单独验证 200）外，其余 70 个已挂载服务均要求 API Key 认证，未认证请求
返回 Connect `unauthenticated`（HTTP 401）；表格中该服务已标注为公开服务。

| ConnectRPC 服务                                       | 路径前缀                                                | 实现来源                                                                                                             |
| ----------------------------------------------------- | ------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| `lobehub.v1.identity.ResourcePermissionService`       | `/lobehub.v1.identity.ResourcePermissionService/`       | `identity/api.NewResourcePermissionHandler` + `identity/app.NewResourcePermissionService`                            |
| `lobehub.v1.identity.IdentityService`                 | `/lobehub.v1.identity.IdentityService/`                 | `identity/api.NewSessionHandler`                                                                                     |
| `lobehub.v1.identity.ApiKeyService`                   | `/lobehub.v1.identity.ApiKeyService/`                   | `identity/api.NewApiKeyHandlerWithService`（显式注入 hash secrets /gatekeeper/clock）                                |
| `lobehub.v1.identity.AuthService`                     | `/lobehub.v1.identity.AuthService/`                     | `identity/api.NewAuthHandlerWithService` + `identity/app.NewAuthService`（显式注入 clock）                           |
| `lobehub.v1.identity.NotificationService`             | `/lobehub.v1.identity.NotificationService/`             | `identity/api.NewNotificationHandler`（注入 `WithNotificationClock(now)`）                                           |
| `lobehub.v1.identity.OauthAppService`                 | `/lobehub.v1.identity.OauthAppService/`                 | `identity/api.NewOauthAppHandler`（注入 `WithOAuthAppClock(now)` 与 KeyVaults `WithOAuthAppGateKeeper(gateKeeper)`） |
| `lobehub.v1.identity.OauthHandoffService`             | `/lobehub.v1.identity.OauthHandoffService/`             | `identity/api.NewOauthHandoffHandler`（公开服务，注入 `WithOAuthHandoffClock(now)`）                                 |
| `lobehub.v1.identity.OauthServerService`              | `/lobehub.v1.identity.OauthServerService/`              | `identity/api.NewOauthServerHandler`（注入 `WithOAuthServerClock(now)` 与 `WithOAuthServerHashSecrets`）             |
| `lobehub.v1.identity.PushTokenService`                | `/lobehub.v1.identity.PushTokenService/`                | `identity/api.NewPushTokenHandler`（注入 `WithPushTokenClock(now)`）                                                 |
| `lobehub.v1.identity.FavoriteService`                 | `/lobehub.v1.identity.FavoriteService/`                 | `identity/api.NewFavoriteHandler`（注入 `identity/app.WithFavoriteClock(now)`）                                      |
| `lobehub.v1.identity.ResourceTransferRequestService`  | `/lobehub.v1.identity.ResourceTransferRequestService/`  | `identity/api.NewTransferRequestHandler`（注入 `identity/app.WithTransferRequestClock(now)`）                        |
| `lobehub.v1.model.LLMGenerationTracingService`        | `/lobehub.v1.model.LLMGenerationTracingService/`        | `model/api.NewLLMGenerationTracingHandler` + `model/app/tracing.NewService` + `model/store.NewTracingRepository`     |
| `lobehub.v1.model.ModelService`                       | `/lobehub.v1.model.ModelService/`                       | `model/api.NewModelHandler` + `model/app.NewCatalogService` + `model/store.NewProviderStore` / `NewModelStore`（注入 clock 与 KeyVaults gateKeeper） |
| `lobehub.v1.model.GenerationService`                  | `/lobehub.v1.model.GenerationService/`                  | `model/api.NewGenerationHandler` + `model/app.NewGenerationService` + `model/store.NewGenerationStore`（注入 clock）  |
| `lobehub.v1.model.UsageService`                       | `/lobehub.v1.model.UsageService/`                       | `model/api.NewUsageHandler` + `model/app.NewUsageService` + `model/store.NewUsageStore`（注入 clock）                  |
| `lobehub.v1.agent.AgentService`                       | `/lobehub.v1.agent.AgentService/`                       | `agent/api.NewAgentHandler`（Agent + AgentAccount，注入 clock 与 KeyVaults cipher）                                  |
| `lobehub.v1.agent.AgentDocumentService`               | `/lobehub.v1.agent.AgentDocumentService/`               | `agent/api.NewDocumentHandler`（注入 `agent/api.WithClock(now)`）                                                    |
| `lobehub.v1.agent.AgentShareService`                  | `/lobehub.v1.agent.AgentShareService/`                  | `agent/api.NewShareHandler`（注入 `agent/api.WithClock(now)`）                                                       |
| `lobehub.v1.agent.AgentLabelService`                  | `/lobehub.v1.agent.AgentLabelService/`                  | `agent/api.NewLabelHandler`（注入 `agent/api.WithClock(now)`）                                                       |
| `lobehub.v1.agent.AgentQuotaService`                  | `/lobehub.v1.agent.AgentQuotaService/`                  | `agent/api.NewQuotaHandler`（注入 `agent/api.WithClock(now)`）                                                       |
| `lobehub.v1.agent.AgentCronJobService`                | `/lobehub.v1.agent.AgentCronJobService/`                | `agent/api.NewCronJobHandler`（注入 `agent/api.WithClock(now)`）                                                     |
| `lobehub.v1.agent.AgentHistoryJobService`             | `/lobehub.v1.agent.AgentHistoryJobService/`             | `agent/api.NewHistoryJobHandler`（注入 `agent/api.WithClock(now)`）                                                  |
| `lobehub.v1.agent.OperationService`                   | `/lobehub.v1.agent.OperationService/`                   | `agent/api.NewOperationHandler`（注入 `agent/api.WithClock(now)`）                                                   |
| `lobehub.v1.agent.InterventionService`                | `/lobehub.v1.agent.InterventionService/`                | `agent/api.NewInterventionHandler`（注入 `agent/api.WithClock(now)`）                                                |
| `lobehub.v1.agent.AgentEvalService`                   | `/lobehub.v1.agent.AgentEvalService/`                   | `agent/api.NewAgentEvalHandler`（注入 `agent/api.WithClock(now)`）                                                   |
| `lobehub.v1.conversation.ConversationService`         | `/lobehub.v1.conversation.ConversationService/`         | `conversation/api.NewConversationHandler`（Topic + Message）                                                         |
| `lobehub.v1.conversation.TrashService`                | `/lobehub.v1.conversation.TrashService/`                | `conversation/api.NewTrashHandler`（统一回收站：conversation + agent/knowledge/channel ports；`SweepWorker` 可调用 tick）    |
| `lobehub.v1.conversation.ChannelService`              | `/lobehub.v1.conversation.ChannelService/`              | `conversation/api.NewChannelHandler`（Channels/Messages/Threads/Reactions/Pins/Favorites）                           |
| `lobehub.v1.conversation.ChannelOpsService`           | `/lobehub.v1.conversation.ChannelOpsService/`           | `conversation/api.NewChannelOpsHandler`（Sections/Files/Grants/Jobs/Audit）                                          |
| `lobehub.v1.conversation.MeetingService`              | `/lobehub.v1.conversation.MeetingService/`              | `conversation/api.NewMeetingHandler`（Meetings/Speakers/Segments/Minutes）                                           |
| `lobehub.v1.conversation.ContactService`              | `/lobehub.v1.conversation.ContactService/`              | `conversation/api.NewContactHandler`（Contacts）                                                                     |
| `lobehub.v1.conversation.ContactRequestService`       | `/lobehub.v1.conversation.ContactRequestService/`       | `conversation/api.NewContactRequestHandler`（ContactRequests）                                                       |
| `lobehub.v1.conversation.ContactTagService`           | `/lobehub.v1.conversation.ContactTagService/`           | `conversation/api.NewContactTagHandler`（ContactTags 与联系人标签关联）                                               |
| `lobehub.v1.conversation.EmojiPackService`            | `/lobehub.v1.conversation.EmojiPackService/`            | `conversation/api.NewEmojiPackHandler`（EmojiPacks 与用户表情包）                                                    |
| `lobehub.v1.workspace.WorkspaceService`               | `/lobehub.v1.workspace.WorkspaceService/`               | `workspace/api.NewWorkspaceHandler`（Workspace/Member/Team/Invitation/UserSettings）                                 |
| `lobehub.v1.workspace.WorkspaceAuditService`          | `/lobehub.v1.workspace.WorkspaceAuditService/`          | `workspace/api.NewAuditLogHandler`（注入 `workspace/app.WithClock(now)`）                                            |
| `lobehub.v1.workspace.ProjectService`                 | `/lobehub.v1.workspace.ProjectService/`                 | `workspace/api.NewProjectHandler`（注入 `workspace/app.WithClock(now)`）                                             |
| `lobehub.v1.workspace.ProjectWorkingDirectoryService` | `/lobehub.v1.workspace.ProjectWorkingDirectoryService/` | `workspace/api.NewProjectHandler` 的 `WorkingDirectoryHandler`（复用同一 ProjectService 与 clock）                   |
| `lobehub.v1.workspace.ProjectReviewService`           | `/lobehub.v1.workspace.ProjectReviewService/`           | `workspace/api.NewProjectOpsHandler` 的 `ReviewServiceHandler`（注入 `workspace/app.WithClock(now)`）                |
| `lobehub.v1.workspace.ProjectSiteService`             | `/lobehub.v1.workspace.ProjectSiteService/`             | `workspace/api.NewProjectOpsHandler` 的 `SiteServiceHandler`（复用同一 ProjectOpsService 与 clock）                  |
| `lobehub.v1.workspace.ProjectAgentService`            | `/lobehub.v1.workspace.ProjectAgentService/`            | `workspace/api.NewProjectOpsHandler` 的 `AgentServiceHandler`（复用同一 ProjectOpsService 与 clock）                 |
| `lobehub.v1.workspace.ProjectChatGroupService`        | `/lobehub.v1.workspace.ProjectChatGroupService/`        | `workspace/api.NewProjectOpsHandler` 的 `ChatGroupServiceHandler`（复用同一 ProjectOpsService 与 clock）             |
| `lobehub.v1.workspace.TaskService`                    | `/lobehub.v1.workspace.TaskService/`                    | `workspace/api.NewTaskHandler`（Task/Label/Dependency/ExternalLink/Document/Topic）                                  |
| `lobehub.v1.workspace.TaskCommentService`             | `/lobehub.v1.workspace.TaskCommentService/`             | `workspace/api.NewTaskCommentHandler`（注入 `workspace/app.WithTaskClock(now)`；TaskComments）                       |
| `lobehub.v1.workspace.TaskActivityService`            | `/lobehub.v1.workspace.TaskActivityService/`            | `workspace/api.NewTaskActivityHandler`（注入 `workspace/app.WithTaskClock(now)`；append-only TaskActivities）         |
| `lobehub.v1.knowledge.KnowledgeService`               | `/lobehub.v1.knowledge.KnowledgeService/`               | `knowledge/api.NewKnowledgeBaseHandler`（KB + Document/History/Query/Write）                                         |
| `lobehub.v1.workspace.GoalService`                    | `/lobehub.v1.workspace.GoalService/`                    | `workspace/api.NewGoalHandler`（Goal/Graph/Subscription/Share/Trace）                                                |
| `lobehub.v1.workspace.WorkService`                    | `/lobehub.v1.workspace.WorkService/`                    | `workspace/api.NewWorkHandler`（注入 `workspace/app.WithClock(now)`）                                                |
| `lobehub.v1.knowledge.UserMemoryService`              | `/lobehub.v1.knowledge.UserMemoryService/`              | `knowledge/api.NewUserMemoryHandler`                                                                                 |
| `lobehub.v1.knowledge.KnowledgeBaseOpsService`        | `/lobehub.v1.knowledge.KnowledgeBaseOpsService/`        | `knowledge/api.NewKnowledgeBaseHandler` 的 `OpsHandler`（复用同一 handler 与 store / 权限适配器）                    |
| `lobehub.v1.knowledge.DocumentCommentService`         | `/lobehub.v1.knowledge.DocumentCommentService/`         | `knowledge/api.NewDocumentCommentHandler`（注入 `WithSocialClock(now)`）                                             |
| `lobehub.v1.knowledge.DocumentLikeService`            | `/lobehub.v1.knowledge.DocumentLikeService/`            | `knowledge/api.NewDocumentLikeHandler`（注入 `WithSocialClock(now)`）                                                |
| `lobehub.v1.knowledge.DocumentShareService`           | `/lobehub.v1.knowledge.DocumentShareService/`           | `knowledge/api.NewDocumentShareHandler`（注入 `WithSocialClock(now)`）                                               |
| `lobehub.v1.knowledge.FileShareService`               | `/lobehub.v1.knowledge.FileShareService/`               | `knowledge/api.NewFileShareHandler`（注入 `WithSocialClock(now)`）                                                   |
| `lobehub.v1.knowledge.ExpertiseService`               | `/lobehub.v1.knowledge.ExpertiseService/`               | `knowledge/api.NewExpertiseHandler`                                                                                  |
| `lobehub.v1.integration.DeviceService`                | `/lobehub.v1.integration.DeviceService/`                | `integration/api.NewDeviceHandler`                                                                                   |
| `lobehub.v1.integration.ConnectorService`             | `/lobehub.v1.integration.ConnectorService/`             | `integration/api.NewConnectorHandler`（注入 KeyVaults cipher）                                                       |
| `lobehub.v1.integration.InboundWebhookService`        | `/lobehub.v1.integration.InboundWebhookService/`        | `integration/api.NewInboundWebhookHandler`（注入 KeyVaults cipher）                                                  |
| `lobehub.v1.integration.AgentBotProviderService`      | `/lobehub.v1.integration.AgentBotProviderService/`      | `integration/api.NewAgentBotProviderHandler`（注入 clock 与 KeyVaults cipher）                                       |
| `lobehub.v1.integration.SystemBotProviderService`     | `/lobehub.v1.integration.SystemBotProviderService/`     | `integration/api.NewSystemBotProviderHandler`（注入 clock 与 KeyVaults cipher）                                      |
| `lobehub.v1.integration.MessengerInstallationService` | `/lobehub.v1.integration.MessengerInstallationService/` | `integration/api.NewMessengerInstallationHandler`（注入 clock 与 KeyVaults cipher）                                  |
| `lobehub.v1.integration.MessengerAccountLinkService`  | `/lobehub.v1.integration.MessengerAccountLinkService/`  | `integration/api.NewMessengerAccountLinkHandler`（注入 clock 与 KeyVaults cipher）                                   |
| `lobehub.v1.integration.AgentInboxService`            | `/lobehub.v1.integration.AgentInboxService/`            | `integration/api.NewAgentInboxHandler`（注入 clock）                                                                 |
| `lobehub.v1.integration.PluginService`                | `/lobehub.v1.integration.PluginService/`                | `integration/api.NewPluginHandler`（注入 clock）                                                                     |
| `lobehub.v1.integration.SkillService`                 | `/lobehub.v1.integration.SkillService/`                 | `integration/api.NewSkillHandler`（注入 clock）                                                                      |
| `lobehub.v1.integration.AgentMailService`             | `/lobehub.v1.integration.AgentMailService/`             | `integration/api.NewAgentMailHandler`（复用 `integrationOpts`，注入 clock；AgentMails）                              |
| `lobehub.v1.knowledge.FileService`                    | `/lobehub.v1.knowledge.FileService/`                    | `knowledge/api.NewFileServiceHandler`（注入 `WithFileServiceClock(now)`；URL accessor 按环境降级）                   |
| `lobehub.v1.knowledge.UploadService`                  | `/lobehub.v1.knowledge.UploadService/`                  | `knowledge/api.NewUploadServiceHandler`（注入 `WithUploadServiceClock(now)`；对象存储按环境配置降级）                |
| `lobehub.v1.integration.ConnectorOAuthService`        | `/lobehub.v1.integration.ConnectorOAuthService/`        | `integration/api.NewConnectorOAuthHandler`（注入 clock 与 KeyVaults cipher）                                         |
| `lobehub.v1.integration.ConnectorToolService`         | `/lobehub.v1.integration.ConnectorToolService/`         | `integration/api.NewConnectorToolHandler`（注入 clock）                                                              |
| `lobehub.v1.integration.ConnectorScopeService`        | `/lobehub.v1.integration.ConnectorScopeService/`        | `integration/api.NewConnectorScopeHandler`（注入 clock）                                                             |

HTTP 路由：

- `GET /healthz`：由 `edge/app` 内置健康检查提供，返回 `200 {"status":"ok"}`；
- `POST /webapi/create-image/comfyui`：由真实 `createimagecomfyui.Handler` 提供，
  复用同一 authn/EdgeResolver，并按 KeyVaults secret 支持内部 Bearer；
- `ExtraRoutes`：通过 `assembly.WithExtraRoutes` 透传给 `edge/app`，当前生产装配不登记额外路由；
- 未知路径：落到 Connect handler 返回 404。

### 4.1 API key scope 覆盖审计（LOBE-812）

- 已挂载服务：**71** 个；proto 中已挂载 RPC：**1050** 个（含 LOBE-829 新增的
  `ModerateRemoveTopicComment`/`CreateTopicDocument` 与 LOBE-830 的 12 个 EmojiPack
  CRUD RPC）；显式 service 规则：
  **72** 个（另保留未挂载占位 `IntegrationService` 的 1 条规则）；
  procedure 级覆盖：**41** 条（含 LOBE-822 的 `UpdateGenerationTopic` /
  `SetGenerationTopicVisibility` 叠加 `file:write`）；无规则缺失；未知
  service/路径继续 fail closed。
- 审计对齐冻结基线 `packages/const/src/apiKeyScope.ts`，修复的语义不一致：
  - `AgentMailService`：`blocked` → `agent:read`/`agent:write`（基线
    `agentAccount.email` / `agentAccount.inbox`）；
  - `AuthService`：仅 profile RPC 继承基线 `user`（`GetUserProfile` 为
    `user:read`，`Ensure/Create/UpdateUserProfile` 为 `user:write`）；account /
    session / verification / passkey / 2FA 与 `DeleteUserProfile` 继续 blocked；
  - `DocumentShareService`：`knowledge:*` → `chat:*`（基线 `pageShare`）；
  - `AgentService/SetAgentAccountCredential`：追加
    `agent:credential:write`；
  - `UserMemoryService/RequestMemoryFromChatTopic`：追加 `model:invoke`；
  - `DeviceService/ListDevices`：允许 `device:read`（其余 device 面 blocked）；
  - `ConnectorToolService/CallConnectorTool`：按基线 `mcp.callTool` 允许
    `model:invoke` + `agent:write`（工具目录管理面继续 blocked）；
  - `GoalService` share RPC（含 `GetSharedGoal`）按基线 `goalShare` 对受限 key
    blocked；
  - `WorkspaceService` 的 member 写、邀请写、workspaceTeam 面按基线 blocked；
    `UpdateWorkspaceMemberProfile` 保留 `workspace:write`，读走 `workspace:read`；
  - `OauthHandoffService` 按有意公开的 handoff 合约改为 `Open`；
  - 读推断补充 `Has*`/`Rank*`/`Recent*`/`Summary`/`Rule*`（避免查询型 RPC 被误判为写）。
- 完整审计与门禁记录见 `docs/development/native-layer3-edge-traffic-matrix-report.md`。

## 5. 依赖与降级规则

- PostgreSQL：`postgres.NewPool` 建立并 Ping；再通过 `stdlib.OpenDBFromPool` 派生
  `*sql.DB` 供领域 handler 使用。关闭时先关 `*sql.DB` 再关 pgxpool。
- KeyVaults：启动时用 `KEY_VAULTS_SECRET` / 可选 fallback 构造
  `crypto.KeyVaultsGateKeeper`，同时注入 API Key verifier、API Key 签发服务、
  OAuthApp client secret 加密、integration cipher 与 ComfyUI handler。
- tracing payload store：
  - `ENABLE_LLM_GENERATION_TRACING_S3=1`：必须提供合法 S3 配置，否则 `New` 返回错误；
  - 未启用 S3 且 `LOBE_CORE_TRACING_DIR` 非空或 `NODE_ENV=development`：使用文件 store；
  - 否则 payload store 为 `nil`（`TracingService.IsEnabled()==false`），但 tracing 查询与
    feedback 更新仍通过 PostgreSQL repository 工作；启动日志会明确记录 `tracing_store=disabled`。
- 浏览器 Session / OIDC 登录：未交付 store，当前关闭；显式设置 `ENABLE_OIDC` 或
  `JWKS_KEY` 返回配置错误。`OauthAppService` / `OauthHandoffService` 仅提供 OIDC
  客户端配置和一次性 handoff 数据面，不提供登录 / 授权 /token 交换。
- Redis / Rust worker / 外部 Provider：启动阶段不连接；未挂载 / 占位服务见下一节，
  不伪造空实现。
- Knowledge FileService：`NewFileServiceHandler` 的 URL accessor 默认读取
  `LOBEHUB_URL` / `APP_URL` / `NODE_ENV` / `S3_*` 环境变量；缺失时降级为代理模式或
  显式前提错误，不新增必填配置。Integration `ConnectorOAuthService` 复用同一 KeyVaults
  integration cipher 加解密 OAuth 账户凭据。
- LOBE-759～764 新挂载服务：`Project` / `ProjectWorkingDirectory` / `Task` /
  `AgentDocument` / `AgentShare` / `AgentLabel` / `Trash` 仅依赖 PostgreSQL 与注入
  clock；`UploadService` 默认从环境读取 S3 对象存储与 URL accessor 配置，未配置时
  仅上传相关操作返回明确错误，不新增必填环境变量。
- LOBE-766～770 新挂载服务：`GoalService` / `WorkService` /
  `AgentQuotaService` / `AgentCronJobService` / `AgentHistoryJobService` /
  `DocumentCommentService` / `DocumentLikeService` / `DocumentShareService` /
  `FileShareService` / `KnowledgeBaseOpsService` 均仅依赖 PostgreSQL 与注入 clock
  （`GoalService` 使用 handler 默认 clock），不新增必填环境变量；
  `KnowledgeBaseOpsService` 与 `KnowledgeService` 复用同一 `KnowledgeBaseHandler`
  实例，经 `OpsHandler` 挂载。
- LOBE-774～778 新挂载服务：`ProjectReviewService` / `ProjectSiteService` /
  `ProjectAgentService` / `ProjectChatGroupService` 共享同一
  `workspace/api.NewProjectOpsHandler`（注入 `workspace/app.WithClock(now)`），
  经各自的 `*ServiceHandler` 工厂分别挂载；`OperationService` /
  `InterventionService` 注入 `agent/api.WithClock(now)`；`ChannelService` 仅依赖
  PostgreSQL；`OauthServerService` 注入 `WithOAuthServerClock(now)` 与
  `WithOAuthServerHashSecrets`（复用 `KEY_VAULTS_SECRET` /
  `KEY_VAULTS_FALLBACK_SECRET` 做授权码 / 令牌哈希）。均不新增必填环境变量。
- LOBE-781～785 新挂载服务：`WorkspaceAuditService` / `AgentEvalService` /
  `ChannelOpsService` / `FavoriteService` / `ResourceTransferRequestService`
  均只依赖 PostgreSQL 与注入 clock（`ChannelOpsService` 使用 handler 默认 clock），
  不新增必填环境变量；`WorkspaceAuditService` 与 `ResourceTransferRequestService`
  要求 workspace 作用域（个人 API Key 认证后分别返回 `failed_precondition` /
  `invalid_argument`），`FavoriteService` 始终按个人侧边栏作用域读写，
  `AgentEvalService` 与 `ChannelOpsService` 按 actor 的个人或 workspace 作用域读写。
- LOBE-788～792 新挂载服务：`MeetingService` / `ContactService` /
  `ContactRequestService` / `ContactTagService` / `EmojiPackService` 仅依赖
  PostgreSQL；`TaskCommentService` / `TaskActivityService` 通过
  `workspace/api.NewTaskCommentHandler` / `NewTaskActivityHandler` 注入
  `workspace/app.WithTaskClock(now)`；`AgentMailService` 复用
  `integrationOpts`（注入 clock；`AgentMailService` 仅使用 clock）。均不新增
  必填环境变量。LOBE-791 为对象存储写入删除闭环与 Document source 签名 URL，
  未新增 ConnectRPC 服务，既有 `FileService` / `UploadService` 保持挂载。
- LOBE-822 新挂载服务：`ModelService`（provider/model 目录与用户配置）、
  `GenerationService`（generation/batch/topic/async task）、`UsageService`（usage
  查询）仅依赖 PostgreSQL 与 `KEY_VAULTS_SECRET`（既有必填项）；不新增必填环境
  变量。`ModelService` 的 `GetProvider` 对受限 API Key 隐藏 `key_vaults`；
  `GenerationService` 的 asset/config URL 解析端口默认 identity（S3 签名/代理
  未接线，见 model 交付报告）。

### 5.1 明确未挂载服务

| 服务                                        | 原因                                                              |
| ------------------------------------------- | ----------------------------------------------------------------- |
| `lobehub.v1.integration.IntegrationService` | Layer 0 空占位 proto（无 RPC），尚无业务 handler                  |
| `lobehub.internal.v1.WorkerService`         | 内部 worker gRPC 服务，由 Rust `lobe-worker` 提供，不属于 edge 面 |

`lobe-core` 不挂载 SPA / 静态资源、`/api/v1`、OIDC/OAuth 回调、webhook 回调或
其它未交付的 `webapi/*` 路由；未知 ConnectRPC 路径返回 404。

### 5.2 装配扩展点与可观测性注入

- `WithLogger`：启动日志、访问日志与 panic 恢复日志统一注入 `*slog.Logger`（经
  `edgeserver.Options.Logger` 透传）。
- `WithObserver`：向 edge 中间件注入 `middleware.Observer`，捕获每请求
  `AccessRecord`（request id / trace id / method / path / status / duration / bytes）。
- `WithRateLimit`：透传 `edgeserver.RateLimitOptions`（速率、burst、时钟、key 选择、
  禁用开关），生产默认保持 50 req/s / burst 100。
- `WithAuthenticator`：高级覆盖点；未设置时仍由 `Config` 构造 API-key authenticator，
  测试用真实 `authn.Authenticator` 注入 session store 以验证会话主体不受 scope 限制。
- `WithServices`：追加测试/未来 ConnectRPC service factory；`edgeserver.New` 仍校验
  路径唯一与非 nil handler。
- `Runtime.ServicePaths()` / `(*edgeserver.Server).ServicePaths()`：返回排序后的已挂载
  ConnectRPC 服务路径副本，供 scope 覆盖审计与装配自检使用。
- `Runtime.ToolRegistry()`：返回与 Runtime 共享、可并发使用的 Tier 1 builtin
  `*tools.Registry`（36 个工具），供上层 AgentRuntime 在进程内获取；不新增 ConnectRPC。

### 5.3 ToolRegistry 装配（LOBE-833）

`assembly.New` 在构造 authn / edge server 前，使用同一个 `*sql.DB` 与注入 clock
调用现有 `tools/wiring` 组合函数：

1. `NewBuiltinDependencies(db, WithClock(now), WithUI())`：首批 6 工具的全部真实领域
   适配器、第三批 9 个内容/交互/验证真实适配器，以及第四批 6 个 UI/产物端口
   （Artboard / Canvas / Dashboard / Attachments 为真实 PG 适配器；A2UI / Computer
   Use 为既有 fail-closed deferred 端口）；
2. `NewSecondBatchDependencies(db, WithClock(now))`：第二批 15 工具（12 个工具包 +
   agent-signal 四种模式）的真实适配器；
3. 合并为 `tools.BuiltinDependencies` 后经 `tools.NewBuiltinRegistry` 一次性注册
   **36 个 Tier 1 canonical identifier**（`tools.BuiltinIdentifiers()` 30 +
   `tools.UIBuiltinIdentifiers()` 6），并保留 `lobe-goal`、`lobe-skills`、
   `lobe-dashboard` 等 legacy alias；随后用 `Registry.List()` 刷新真实
   `ActivatorAdapter` 的可发现工具目录，使 activator 覆盖全部 36 个工具。

Fail-closed 约定：

- `db == nil`、任一 `tools/wiring` 构造失败、UI 依赖缺失、`tools.NewBuiltinRegistry`
  返回错误、实际注册数不是 36 或缺少任一预期 Tier 1 identifier，`assembly.New`
  均返回错误，并在返回前关闭已创建的数据库 / Redis 资源；
- Tier 2/3 的 11 个工具（`Tier2Identifiers()`）当前**不注册**：真实 `RunnerPort` /
  `DeviceRelayPort` / `HTTPPort` / `SSRFGuard` 尚未交付；未注入 runner 时调用返回
  `unknown_tool`，不伪造执行成功；
- UI 批次的 A2UI 默认使用本地静态端口（`renderUI` 本地校验 + 内置组件文档，
  `createLiveSurface`/`repairLiveSurfaceScript` 无 `A2UISandbox` 时返回
  `unavailable`）；Computer Use 未注入 `AUVDispatcher` 时仍为 deferred `unavailable`；
- L4A-4 新增运行期装配选项（`runtime_tools.go`）：`WithAgentInvoker`（为
  `callAgent`/group dispatch 构造 `runtimebridge.Dispatcher`）、`WithMarketCatalog`
  （`LocalMarketCatalog` 同时提供工具/技能市场搜索与导入）、`WithSkillRunner`、
  `WithCredsOAuthConnector`、`WithA2UISandbox`、`WithAUVDispatcher`、
  `WithLiteXMLNodeEditor`、`WithLocalBlobDir`（artboard/canvas 本地文件 blob store）、
  `WithArtboardBlobStore`/`WithCanvasBlobStore`/`WithCanvasGuideSource`/
  `WithCanvasProjectValidator`。`buildToolRegistry` 会为 canvas 默认装配
  `BuiltinCanvasGuideSource` 与 `BasicCanvasProjectValidator`；未注入的端口保持
  fail-closed；
- 启动日志记录 `tier1_tools=36`；`cmd/lobe-core` 在监听前检查
  `Runtime.ToolRegistry() != nil` 并记录 `lobe-core tool registry ready`，随后才
  接受 HTTP 流量。

真实 PG 装配测试位于 `tools_pg_test.go`（沿用 `lobe_native_edge_assembly_*` 临时库，
退出 `DROP DATABASE ... WITH (FORCE)`，不触碰 `lobechat_test_hl`）：

- `TestRuntimeToolRegistryRealPG` 断言 `Runtime.ToolRegistry()` 精确注册 36 个 Tier 1
  identifier、无 Tier 2/3 工具、启动日志带 `tier1_tools=36`；
- 代表性工具经真实 PG 执行：`lobe-calculator`（无领域依赖）、`lobe-user-memory`
  `addContextMemory`、`lobe-work` `createWork`、`lobe-notebook` `createDocument`
  均返回成功并写入对应表；
- `lobe-a2ui` 默认本地端口拒绝空 operations（`invalid_arguments`）、合法静态卡片
  成功、live surface 无 sandbox 返回 `unavailable`；`lobe-web-browsing` 未注册返回
  `unknown_tool`；
- `runtime_tools_pg_test.go` 覆盖 `WithAgentInvoker` + `WithMarketCatalog` +
  `WithLocalBlobDir` 后 `callAgent`、`searchMarketTools`、`readCanvasGuide` 与
  `createCanvas` 通过 `Runtime.ToolRegistry()` 端到端成功。
- `tools_test.go` 覆盖 `buildToolRegistry(nil)`、空依赖、缺失单个第二批端口与
  nil `Runtime.ToolRegistry()` 的 fail-closed / nil 行为。

## 6. 测试

```bash
go test -timeout 10m -p 1 -count=1 ./cmd/lobe-core/... ./internal/edge/...
```

真实 PG 测试（`cmd/lobe-core` 与 `internal/edge/assembly` 各自的 `TestMain`）使用
`LOBE_NATIVE_TEST_POSTGRES_DSN`、`POSTGRES_PASSWORD` 或容器 `lobe-postgres` 发现连接
信息，分别创建唯一临时库 `lobe_native_edge_cmdcore_<pid>_<token>_main` 与
`lobe_native_edge_assembly_<pid>_<token>_main`，运行 Goose 全量迁移，结束
`DROP DATABASE ... WITH (FORCE)` 并只检查本次 run 前缀的残留；不会触碰
`lobechat_test_hl` 或其他已有数据库。测试监听 `127.0.0.1:0` / `httptest`，不使用固定端口。

- `internal/edge/assembly`：对 67 个需要认证的已挂载服务路径发送未认证请求，断言返回
  Connect `unauthenticated`（401）而非 404；对有意公开的 `OauthHandoffService`
  验证无凭证 `OauthHandoffExists` 返回 200 而非 404；覆盖 health、ComfyUI 401、
  API Key 认证闭环（`AgentService`、`NotificationService`、`PluginService`、
  `FileService`、`ConnectorOAuthService`、`ConnectorToolService`、
  `ConnectorScopeService`，LOBE-759～764 新增的 `ProjectService`、`TaskService`、
  `AgentDocumentService`、`AgentLabelService`、`UploadService`、`TrashService`，
  以及 LOBE-766～770 新增的 `GoalService`、`WorkService`、`AgentCronJobService`、
  `AgentHistoryJobService`、LOBE-774～778 新增的 `OperationService`、
  `InterventionService`、`ChannelService`、`OauthServerService`，以及
  LOBE-781～785 新增的 `FavoriteService`、`AgentEvalService`、`ChannelOpsService`，
  以及 LOBE-788～792 新增的 `MeetingService`、`ContactService`、
  `ContactRequestService`、`ContactTagService`、`EmojiPackService`、
  `TaskCommentService`、`TaskActivityService`、`AgentMailService` 返回 200；
  `ProjectWorkingDirectoryService`、
  `AgentShareService`、`AgentQuotaService`、`DocumentCommentService`、
  `DocumentLikeService`、`DocumentShareService`、`FileShareService`、
  `KnowledgeBaseOpsService` 以及 LOBE-774～778 的 `ProjectReviewService`、
  `ProjectSiteService`、`ProjectAgentService`、`ProjectChatGroupService`，
  以及 LOBE-781～785 的 `ResourceTransferRequestService`（`invalid_argument`）与
  `WorkspaceAuditService`（`failed_precondition`）经认证后返回参数校验 / 前置条件 400）、graceful shutdown、
  ExtraRoutes、占位服务 404、不可达 DB 与 S3 配置失败路径。
- `internal/edge/assembly`（`assembly_edge_i_pg_test.go`）：确认 8 个新服务的
  Connect 路径互不冲突；对 8 个服务验证无凭证 / 仅伪造 `X-User-Id` /
  `X-Workspace-Id` / 个人 API Key + 伪造 `X-Workspace-Id` 均返回 Connect
  `unauthenticated`（401）；用 API Key 访问 8 个新服务返回 200；验证伪造
  `X-User-Id` 不改写 `CreateContactTag` / `CreateTaskComment` /
  `AppendTaskActivity` / `RecordAgentMail` 的归属，请求体伪造 `actorUserId`
  返回 `permission_denied`（403）；验证 identity/model/conversation/workspace/
  integration/knowledge 代表服务仍返回 200；在真实监听上验证新服务可达、
  graceful shutdown 后停止接收请求且 `Close` 幂等。
- `internal/edge/assembly`（`edge_traffic_matrix_pg_test.go`）：
  - `TestEdgeTrafficMatrixScopeRules`：真实 PG + API key 逐路径矩阵；正确 scope /
    `restricted_all` 通过、缺失或错误 scope 返回 403 `permission_denied`、full access
    （NULL 与 `["*"]`）通过；覆盖 identity/knowledge/conversation/workspace/integration/
    agent/model 代表服务及本批新增 ConnectorTool MCP、Topic、Meeting、Contact、
    AgentMail、TaskComment、Goal share、Workspace member/team 等路径；
  - `TestEdgeTrafficMatrixSessionUserBypassesScopes`：注入真实
    `authn.Authenticator`（API key + session store），验证会话主体与匿名主体不受
    API key scope 规则限制，且 API key 存在时优先于 session cookie；
  - `TestEdgeTrafficMatrixRateLimit429`：注入时钟 + burst=1，验证真实请求触发 429、
    `Retry-After: 1`、Connect `resource_exhausted`、独立 key 桶与时钟推进恢复；
  - `TestEdgeTrafficMatrixRequestIDTraceAndAccessLog`：验证 `X-Request-Id` /
    `traceparent` / `tracestate` 响应头透传、缺失生成、Observer 记录与 JSON 访问日志
    字段（含 403 拒绝请求），并断言日志不含 API key/secret；
  - `TestEdgeTrafficMatrixPanicRecover`：经 `WithServices` 挂载测试专用 panic service，
    验证 500 + Connect `internal` 安全响应、panic/stack 仅进服务端日志、请求关联头
    保留、Observer 记录 500、panic 后真实服务继续可用；
  - `TestEdgeTrafficMatrixScopeCoverageAudit`：从 `Runtime.ServicePaths()` 枚举 71 个
    已挂载服务，断言每个服务有显式规则、41 条 procedure override 均指向真实已挂载
    RPC、未知路径 fail closed。
- `internal/edge/assembly`（`tools_test.go` / `tools_pg_test.go`）：覆盖 LOBE-833
  ToolRegistry 组合根、36 个 Tier 1 工具注册、真实 PG 代表性工具执行、deferred UI
  端口 `unavailable`、Tier 2/3 未注册 `unknown_tool`，以及 nil DB / 部分依赖缺失
  fail-closed。
- `cmd/lobe-core`：通过真实 `run()` 启动进程、解析监听地址、验证 `/healthz`、
  47 个新增 / 既有服务路径 401（非 404）、公开 `OauthHandoffService` 无凭证 200、
  API Key 认证访问 `AgentService/ListAgents`、`NotificationService/ListNotifications`
  与新增 Knowledge/Integration/Workspace/Agent 资源 / Upload/Trash/Goal/Work/
  AgentCronJob/AgentHistoryJob/Channel/Operation/Intervention/OauthServer/
  Favorite/AgentEval/ChannelOps 服务、`ResourceTransferRequestService` 参数校验 400、
  `WorkspaceAuditService` 前置条件 400、
  占位 / 内部服务 404、未知路径 404 与上下文取消后的优雅停机；另有编译后
  真实二进制 smoke（`TestBinarySmokeNewServices`）覆盖 health、新增服务 401、
  API Key 认证 200 与参数校验 400、占位 / 内部服务 404、`SIGTERM` 退出码 0 与日志脱敏；
  两条启动路径均断言启动日志包含 `tier1_tools=36`；并保留缺配置 / 非法 DSN 失败路径测试。

## 7. 明确未做

- 不启动 Redis、River worker、Rust `lobe-worker` 或外部模型 Provider；
- 不执行数据库迁移（启动流程只连接和 Ping；迁移由部署 / 运维命令执行）；
- 不实现浏览器 Session 认证、OIDC 登录 / 授权 /token 交换、OIDC HTTP 回调、Passkey/2FA；
- 不挂载 SPA / 静态资源、`/api/v1`、OIDC/OAuth HTTP 回调、webhook 回调或其它
  `webapi/*` 路由；
- 不注册 Tier 2/3 的 11 个工具，不实现真实 gateway / runner / 设备隧道 / 外部网络 /
  AgentRuntime；后续注入真实 `RunnerPort`、`DeviceRelayPort`、`HTTPPort` 与
  `SSRFGuard` 后再装配；
- 不实现 TLS 终止、容器编排或完整生产部署配置；
- 不修改任何既有工具 manifest 语义、业务域行为、proto 或生成物。
