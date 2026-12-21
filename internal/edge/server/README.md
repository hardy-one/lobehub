# edge/server — ConnectRPC 边缘服务装配（L4A-1 第一切片）

本目录提供 `lobe-core` 的边缘 ConnectRPC 服务装配包：把现有两个生成 ConnectRPC
handler（`identity.ResourcePermissionService` 与 `model.LLMGenerationTracingService`）
挂到可复用的 HTTP 服务上，并在请求进入 handler 前完成 `internal/edge/authn`
认证、`kernel.ActorContext` 注入，以及请求关联元数据/访问日志/panic 恢复/按 actor
限流/API key 逐路径 scope 授权（`internal/edge/middleware`）的完整边缘保护链。

当前切片**不修改** `cmd/lobe-core/main.go`，也不负责数据库连接、真实服务构造、
SPA/静态资源、`/api/v1`、OIDC Provider 路由、TLS 或外部可观测性 exporter。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `doc.go` | 包说明：authn 只读 HTTP 元数据、只注入已验证 actor、外层中间件链 |
| `server.go` | `Options` / `Server` / `New`、ConnectRPC 挂载、外层中间件装配、authn + 限流 + scope 授权、错误安全映射、`Handler`/`Mount`/`HTTPServer` |
| `middleware_integration_test.go` | 中间件端到端 httptest：请求头透传/生成、结构化日志与 Observer、panic 恢复（Connect/gRPC/纯 HTTP）、429 + `Retry-After`、scope 拒绝/放行、自定义规则与 `Mount` |
| `*_test.go` | 既有 authn / Connect / 装配离线 httptest 测试（无 DB、不 skip、全部带超时） |
| `../middleware/` | 可复用的 HTTP 中间件包；语义、默认值与单测见 `internal/edge/middleware/README.md` |

## 2. 装配与调用链

导出 API（`package server`，导入路径
`github.com/hardy-one/lobehub-native/internal/edge/server`）：

```go
type Authenticator interface {
    Authenticate(ctx context.Context, transport authn.Transport, req authn.Request, edge authn.EdgeInfo) (*authn.AuthOutcome, error)
}
type EdgeResolver interface {
    Resolve(ctx context.Context, req authn.Request, peerAddr string) (authn.EdgeInfo, error)
}
type ServiceFactory func(opts ...connect.HandlerOption) (string, http.Handler)

type Options struct {
    IdentityService identityapi.Service   // 必填；*app.ResourcePermissionService
    ModelService    modelapi.Service      // 必填；*tracing.TracingService
    Authenticator   Authenticator         // 必填；*authn.Authenticator 即默认适配
    Transport       authn.Transport       // 可选；空值默认 authn.TransportTRPC
    EdgeResolver    EdgeResolver          // 可选；*authn.EdgeResolver
    Services        []ServiceFactory      // 可选；未来增加服务
    HandlerOptions  []connect.HandlerOption
    MaxRequestBodyBytes int
    ReadHeaderTimeout time.Duration
    IdleTimeout       time.Duration
    MaxHeaderBytes    int
    Logger            *slog.Logger           // 可选；默认 slog.Default()
    Observer          middleware.Observer    // 可选；每请求一条 AccessRecord
    ScopeRules        *middleware.ScopeRules // 可选；默认 middleware.DefaultScopeRules()
    RateLimit         RateLimitOptions       // 可选；默认启用 50 req/s / burst 100
}

type RateLimitOptions struct {
    Disabled      bool
    RatePerSecond float64
    Burst         int
    Clock         func() time.Time
    KeyFunc       middleware.RateLimitKeyFunc
}

func New(opts Options) (*Server, error)
func (s *Server) Handler() http.Handler
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request)
func (s *Server) ServicePaths() []string
func (s *Server) Mount(mux *http.ServeMux)
func (s *Server) HTTPServer(addr string) *http.Server
```

构造与挂载：

1. `New` 校验 `IdentityService` / `ModelService` / `Authenticator` 非 nil（含 typed nil），
   任一缺失返回错误，不构造半成品。
2. 通过 `identityapi.NewResourcePermissionHandler(...).Handler(handlerOpts...)` 与
   `modelapi.NewLLMGenerationTracingHandler(...).Handler(handlerOpts...)` 取得与
   `gen/go` 生成代码一致的路径与 handler（`identity`:
   `/lobehub.v1.identity.ResourcePermissionService/`；`model`:
   `/lobehub.v1.model.LLMGenerationTracingService/`）。
3. 每条路由各自包裹 authn 中间件后注册到内部 `http.ServeMux`；`Services` 中的
   `ServiceFactory` 以相同 `connect.HandlerOption` 构造并获得同样的 authn 包装。
4. `Handler()` / `ServeHTTP` 暴露完整 handler（外层为 `RequestMeta → AccessLog →
   Recover` 中间件链）；`Mount(mux)` 把带完整中间件链 + authn 的各路由注册到调用方
   mux（保留调用方其它路由）；`HTTPServer(addr)` 返回带 `ReadHeaderTimeout` 等护栏的
   `*http.Server`；`ServicePaths()` 返回排序后的已挂载 ConnectRPC 服务路径副本，供
   scope 覆盖审计与装配自检使用。

单请求调用链：

```text
HTTP request
  → RequestMeta：透传/生成 X-Request-Id、traceparent、tracestate，写入 context 与响应头
  → AccessLog：记录 method/path/status/duration/request id，并通知可选 Observer
  → Recover：捕获 handler panic，记录结构化日志并写安全 500 / Connect Internal
  → 路由匹配（未匹配路径直接 404，不经过 authn）
  → withAuth：
      → buildAuthnRequest：复制 Method / URL.Path / Header / Query，Body 保持 nil
      → 可选 EdgeResolver.Resolve(ctx, authnReq, RemoteAddr) 得到 trusted EdgeInfo
      → Authenticator.Authenticate(ctx, Transport, authnReq, EdgeInfo)
          ├─ err（ErrMisconfigured / 其它）→ ErrorWriter 写安全 Connect 错误，结束
          ├─ 未认证 outcome（Actor == nil）→ 不注入 ActorContext，交给 handler → Unauthenticated
          └─ 已认证 outcome → kernel.WithActorContext(r.Context(), outcome.Actor)
      → RateLimiter.Allow(rateKey)：按 API key / 用户 / client 限流；超限 → 429 + Retry-After
      → ScopeRules.Authorize(outcome, path)：API key 缺 scope → 403/PermissionDenied；会话/OIDC 不受影响
  → Connect handler（请求体完整、原样交给 handler）
  → handler 从 kernel.ActorContextFrom(ctx) 读取身份并调用 domain service
```

### 认证输入与不可伪造边界

- `authn.Request` 只包含 HTTP `Method`、`Path`、`Header`、`Query`，**不读取也不传递
  请求体**（`Body` 恒为 nil）；Connect 的 protobuf/JSON body 原样留给 handler。
- 只有 `Authenticator` 返回的 `*authn.AuthOutcome.Actor` 会被
  `kernel.WithActorContext` 注入；请求体字段、`X-User-Id`、`X-Workspace-Id` 等头
  都不能自行生成 actor（`X-Workspace-Id` 由 `authn` 按各 surface 规则作为选择器处理，
  最终仍由 authn 产出 `ActorContext`，下游成员/权限规则继续校验）。
- 未认证（`outcome == nil` 或 `outcome.Actor == nil`）不注入 actor，由 domain handler
  的统一 `resolveActor` 返回 `CodeUnauthenticated`（`"authentication required"`）。
  handler 本身也会拒绝 `anonymous` / `webhook` / 无 `UserID` 的 actor。

## 3. authn 传输语义与默认选择

- 现有 `internal/edge/authn.Authenticator` 支持 `TransportTRPC`、
  `TransportRouteHandler`、`TransportOpenAPI`。ConnectRPC 是 tRPC 的替代面
  （`docs/development/native-backend-migration-spec.md` §6.1），因此默认使用
  **`authn.TransportTRPC`**：
  - 识别顺序：`X-API-Key`（失败不回落）→ `Oidc-Auth` → Browser Session Cookie；
  - 支持 scoped API key 与 workspace API key 的既有 tRPC 规则；
  - OIDC 只读 `Oidc-Auth`（不读 `Authorization` Bearer），浏览器会话读
    `better-auth.session_token`（可配置 Secure/Prefix）。
- `Options.Transport` 可显式覆盖，未来 `/api/v1` 或 route-handler 面可传
  `TransportOpenAPI` / `TransportRouteHandler`；`Options.Authenticator` 是接口，
  测试或未来 surface 可注入替身。
- `Options.EdgeResolver` 可选；为空时 authn 收到零值 `authn.EdgeInfo`。注入
  `*authn.EdgeResolver`（含 `TrustedProxyConfig` 与可选 `GeoResolver`）时，用
  `r.RemoteAddr` 解析可信客户端 IP/Geo 并传给 authn，最终经 `kernel.WithEdgeClientInfo`
  写入 actor 的 `ClientIP`/`ClientGeo`；不受信 peer 的转发头被忽略。
- 代码与测试均明确：`authn.Request.Body` 为空，authn 绝不从请求体取身份。

## 4. 错误码映射

| 条件 | 来源 | Connect code | 返回消息 |
| --- | --- | --- | --- |
| 未认证 outcome / 无 actor / anonymous / webhook | handler `resolveActor` | `Unauthenticated` | `"authentication required"` |
| `Authenticator.Authenticate` 返回 `authn.ErrMisconfigured`（含包装） | edge server | `Unavailable` | `"authentication unavailable"`（固定，不附带 cause/secret） |
| `Authenticator.Authenticate` 其它错误 | edge server | `Internal` | `"authentication failed"`（固定，不附带 cause/secret） |
| `EdgeResolver.Resolve` 失败 | edge server | `Internal` | `"authentication failed"`（固定，不附带 cause/secret） |
| 请求体超限（`WithReadMaxBytes`） | Connect handler | `ResourceExhausted` | Connect 标准消息 |
| identity 参数校验 / `InvalidArgument` | identity handler | `InvalidArgument` | handler 安全校验消息 |
| identity 未知/Internal 错误（含 SQL/store cause） | identity handler | `Internal` | `"internal error"`（不携带 cause/SQL/details） |
| model 参数校验 / `InvalidArgument` | model handler | `InvalidArgument` | handler 安全校验消息 |
| model `tracing.ErrorKindNotFound` | model handler | `NotFound` | `"tracing row not found"` |
| model `tracing.ErrorKindDBFailure` / 未知错误 | model handler | `Internal` | `"internal error"`（不携带 cause/SQL/details） |
| API key 缺少所需 scope / 命中 blocked 规则（仅 API key 认证） | edge server | `PermissionDenied`（HTTP 403） | `"API key is missing required scope"`（固定，不泄漏所需 scope 名） |
| 限流超限（`RateLimiter.Allow` 拒绝） | edge server | `ResourceExhausted`（HTTP 429） | `"rate limit exceeded"`；同时写 `Retry-After: <≥1 秒>` |
| handler panic（响应头未写出） | `middleware.Recover` | Connect `Internal` / gRPC status 13 / 纯 HTTP 500 | `"internal error"`（不携带 panic 值或 stack） |
| handler panic（响应头已写出） | `middleware.Recover` | 保持已写状态 | 不改写响应，仅记录结构化 panic 日志 |
| 未注册路径 / 未注册 procedure | net/http / 生成 handler | HTTP `404` | 标准 404 |

认证层错误通过 `connect.NewErrorWriter(handlerOpts...)` 按请求协议（Connect unary /
gRPC / gRPC-Web）写出，消息只含固定安全文案，不记录或返回原始错误、token、配置细节。
该认证层不改变两个既有 handler 的 `errors.go` 映射逻辑（直接透传 handler 返回的
`*connect.Error`）。Connect unary 的 HTTP 状态由 Connect 规范映射（403/429/500 等）；
gRPC / gRPC-Web 保持 HTTP 200 并在 trailers/响应头携带 grpc-status。`Retry-After`、
`X-Request-Id`、`traceparent` 在错误响应写出前设置，随错误响应一并返回。

## 5. 中间件链、可选配置与安全护栏

| 选项 | 默认 | 说明 |
| --- | --- | --- |
| `Transport` | `authn.TransportTRPC` | authn surface 语义 |
| `EdgeResolver` | 无 | 可信代理/Geo 解析；未注入时 `EdgeInfo` 为零值 |
| `Services` | 无 | 新增服务工厂；必须返回以 `/` 开头的唯一路径与非 nil handler |
| `HandlerOptions` | 无 | 透传给两个生成 handler 与 `ErrorWriter`；支持 interceptor / 编解码等 |
| `MaxRequestBodyBytes` | `4 MiB` | 通过 `connect.WithReadMaxBytes` 限制单条消息；负值退回 Connect 默认（不限）；`HandlerOptions` 中的 `WithReadMaxBytes` 因后应用而优先 |
| `ReadHeaderTimeout` | `10s` | `HTTPServer` 读头超时；负值关闭（零值） |
| `IdleTimeout` | `120s` | `HTTPServer` 空闲连接超时；负值关闭 |
| `MaxHeaderBytes` | `1 MiB` | `HTTPServer` 请求头大小上限；负值关闭 |
| `Logger` | `slog.Default()` | 访问日志与 panic 恢复日志的 `*slog.Logger` |
| `Observer` | 无 | 每请求回调一次 `middleware.AccessRecord`；用于指标/审计管线，应非阻塞 |
| `ScopeRules` | `middleware.DefaultScopeRules()` | 传入时深拷贝；未知路径/服务默认 blocked（fail closed） |
| `RateLimit.Disabled` | `false` | 为 `true` 时关闭限流，所有请求放行 |
| `RateLimit.RatePerSecond` | `50` | 每个 key 每秒补充令牌数；负值使 `New` 报错 |
| `RateLimit.Burst` | `100` | 每个 key 的令牌桶容量；负值使 `New` 报错 |
| `RateLimit.Clock` | `time.Now` | 可注入时钟，测试无需 sleep |
| `RateLimit.KeyFunc` | `middleware.DefaultRateLimitKey` | 限流 key 选择；默认 API key id → 用户 id → 受信 ClientIP → peer host |

中间件行为摘要（完整语义与默认值见 `internal/edge/middleware/README.md`）：

- **请求关联**：合法 `X-Request-Id` / `traceparent` 原样透传并回写响应头；缺失或非法时
  分别生成 UUID v4 / W3C traceparent（flags `01`）。`traceparent` 同时解析为 remote
  `trace.SpanContext` 注入 context。
- **访问日志**：每个完成请求写一条 `msg="edge request"` 结构化日志（request_id、trace_id、
  method、path、status、duration、bytes），不含请求体、header、API key 或 Actor 身份；
  `Observer` 收到同形 `AccessRecord`。
- **panic 恢复**：捕获 handler panic，记录 `msg="edge panic recovered"`（panic、stack、
  request id、method、path），Connect/gRPC 请求写安全 `Internal` 错误，其它路径回退
  HTTP 500 `internal error`；响应头已写出后不改写状态。
- **限流**：令牌桶在认证之后、scope 授权之前执行（已认证请求按验证过的 API key/用户
  key，未认证请求按受信 client 标识）；被拒请求不进入 scope 授权与 handler，返回
  `Retry-After`（向上取整秒）。桶数量上限 4096，进程内内存有界。
- **scope 授权**：仅对 `outcome.APIKey != nil` 生效，复用 `authn.RequireAPIKeyScopes`
  语义（写隐含读、full access = `nil`/`["*"]`、显式 scope 不被 full access 隐含）；
  会话/OIDC/内部主体与未认证请求不受影响，不新增旁路放行。默认映射对齐基线
  `packages/const/src/apiKeyScope.ts`（例如 `ResourcePermissionService` 与
  `LLMGenerationTracingService` 为 blocked；`AgentQuotaService` /
  `WorkspaceAuditService` 只读；`AgentService/TransferAgent(s)` 额外要求
  `agent:transfer`；`AgentService/SetAgentAccountCredential` 额外要求
  `agent:credential:write`；`WorkspaceService` member 写 / 邀请写 /
  workspaceTeam、`GoalService` share、`ConnectorToolService` 目录管理面按基线
  blocked；`DeviceService/ListDevices` 允许 `device:read`；未知服务 fail closed）。

`HTTPServer` 不设置 `ReadTimeout` / `WriteTimeout`（默认 0），以避免未来 Connect
server streaming 被截断；调用方可在返回的 `*http.Server` 上按部署需要补充。本切片
不负责 TLS/证书/部署参数。

## 6. 规格与基线出处

- `docs/development/native-backend-migration-spec.md` §5.1：五类认证主体与安全边界
  不变量（`ActorContext` 的 `actingAgentId`/`spendOrigin`/`heteroOperationCapabilities`/
  `clientIp`/`clientGeo` 不得从客户端请求参数读取，只能来自已验证上下文）。
- 同文档 §6.1：全业务接口迁移至 ConnectRPC（Protobuf v3），tRPC 传输语义映射到
  ConnectRPC 默认适配。
- 既有实现（未改动）：
  - `internal/edge/authn`：`Authenticator`、`Transport*`、`Request`、`EdgeInfo`、
    `EdgeResolver`、`TrustedProxyConfig`；五类主体原始语义来自基线
    `packages/trpc/src/lambda/context.ts`（freeze commit 见基线声明）。
  - `internal/domain/identity/api`：`ResourcePermissionService` handler 与
    `errors.go` 映射。
  - `internal/domain/model/api`：`LLMGenerationTracingService.RecordFeedback` handler 与
    `errors.go` 映射。
  - `internal/kernel`：`WithActorContext` / `ActorContextFrom` / `*ActorContext`。
  - `gen/go/lobehub/v1/{identity,model}/...v1connect`：生成的 Connect 路径与 client/handler。
- 未修改任何既有 proto、`gen/go` 生成物或业务 handler 文件。

## 7. 测试覆盖（离线 httptest，无 skip，带超时）

运行：

```bash
go test -timeout 300s -count=1 ./internal/edge/server ./internal/domain/identity/... ./internal/domain/model/... ./internal/kernel/... ./internal/edge/authn/...
go test -count=1 -race ./internal/edge/middleware ./internal/edge/server
go test -timeout 300s -count=1 ./internal/...
go vet ./internal/...
golangci-lint run ./internal/...
go build ./... && CGO_ENABLED=0 go build ./...
gofmt -l internal/edge/middleware internal/edge/server
make gen-check
```

`internal/edge/server` 测试覆盖：

- **真实生成 Connect client 端到端 unary 调用**：
  - identity `ResourcePermissionService.GetGeneralAccess` 与 model
    `LLMGenerationTracingService.RecordFeedback` 成功路径：fake service 收到
    authn actor 的 `UserID`/`WorkspaceID` 与请求参数（资源类型/ID、tracingId、
    signal/source/score/data），响应字段往返正常；
  - 未认证（无 outcome、failure outcome、空 outcome、匿名 actor）→ 两个服务均
    `CodeUnauthenticated`，service 不被调用；
  - 服务层错误映射保持不变：identity handler `InvalidArgument` 与 Internal 脱敏
    （不泄漏 SQL/secret/details）；model handler `InvalidArgument`、服务层
    `NotFound`（含真实 `tracing.TracingService` + fake repository 的 NotFound 链路）、
    DBFailure → Internal 脱敏；
  - 伪造 `X-User-Id` / `X-Workspace-Id` 头与请求体中的 `userId`/`workspaceId` 字段
    均不改变 actor：只信任 `Authenticator` 产出的 actor；
  - 认证器错误：`ErrMisconfigured` → `CodeUnavailable` `"authentication unavailable"`；
    其它错误/EdgeResolver 失败 → `CodeInternal` `"authentication failed"`；均不泄漏
    cause/secret、不触发 handler。
- **请求构造与 body 透传**：自定义注册服务读取完整 body，验证 authn 只收到
  Method/Path/Header/Query 且 `Body` 为空、Connect body 原样到达 handler；
  Connect 请求的二进制度量/字段完整传递。
- **鉴权边界**：`Options.Transport` 默认 `TransportTRPC`（API key / OIDC / session
  真实 `authn.Authenticator` 任一成功即注入 actor，失败/停用/过期/无凭证均不注入）；
  显式 transport 覆盖生效；真实 `Authenticator` 缺 store/validator 触发
  `ErrMisconfigured` → `Unavailable` 安全文案。
- **trusted-proxy 与 EdgeInfo**：真实 `authn.EdgeResolver` + `TrustedProxyConfig` 验证
  受信 loopback peer 的 `X-Forwarded-For` 进入 `ActorContext.ClientIP` 与 Geo，未受信
  peer 忽略转发头；Geo 解析失败返回安全 `Internal`。
- **并发 actor 隔离**：24 个并发请求各自携带不同 API key/workspace，验证 model
  service 收到的 actor 与请求一一对应，无串号。
- **装配/配置**：nil service/authenticator（含 typed nil）构造报错；`Services` 工厂
  扩展、非法/空/重复路径拒绝；`HandlerOptions` 拦截器透传；请求体超限
  `ResourceExhausted`；`Mount(mux)` 保留调用方其它路由并带 authn；未知路径 404；
  `ServicePaths()` 排序、返回副本且 nil receiver 安全；`HTTPServer` 默认与自定义
  超时/头大小及负值关闭；nil receiver / nil mux 不 panic。
- **中间件链（`middleware_integration_test.go`）**：
  - `X-Request-Id` / `traceparent` / `tracestate` 透传与响应头回写、缺失时生成并写入
    context（handler 读取 `RequestMetaFromContext` 与 `ActorContext`）；
  - 结构化访问日志（method/path/status/duration/request id）与 `Observer` 回调；
  - panic 恢复：Connect unary 返回 HTTP 500 + `"code":"internal"`，gRPC 返回 HTTP 200 +
    `Grpc-Status: 13`，非 Connect 路径回退 500 `internal error`；panic 值/stack 不泄漏，
    日志记录 `edge panic recovered`，后续请求正常；
  - 限流：注入时钟下前 2 次通过、第 3 次 HTTP 429 + `Retry-After: 1` +
    `resource_exhausted`，被拒请求不触达 service，不同 API key 独立桶，时钟前进后恢复；
    禁用开关放行全部请求；负速率/负 burst 使 `New` 报错；
  - scope：full access（`nil` / `["*"]`）通过 blocked 服务；受限 key 在
    `ResourcePermissionService` 得到 `PermissionDenied`（HTTP 403）且不触达 service；
    `knowledge:read` 允许读 RPC、拒绝写 RPC、`knowledge:write` 隐含读；
    `file:read` 不满足 `knowledge:*`；会话用户不受 scope 规则影响；
  - 自定义 `ScopeRules`（Open / service scopes / procedure override / 默认 blocked）与
    `Mount(mux)` 保留调用方路由及中间件链。
- **中间件包单测**：`internal/edge/middleware/*_test.go` 覆盖请求 ID/trace 透传与生成、
  structured log 字段、panic 恢复（含响应已写出）、令牌桶/`Retry-After`/key 选择/桶淘汰、
  scope 默认映射/Clone/full access/显式 scope/fail closed（详见该包 README）。
- **既有回归**：`go test -timeout 300s -count=1 ./internal/...` 覆盖
  identity/model API、kernel、edge/authn 等全部 internal 包（PG 测试按既有约定
  在可用环境运行；本包测试完全离线）。

## 8. 明确未做（后续任务）

- 不修改 `cmd/lobe-core/main.go`：真实进程启动时构造 `identityapi.Service` /
  `modelapi.Service`、读取配置并启动 HTTP 服务的依赖装配留给后续任务。
- 不做数据库连接、PG pool/migration、真实 `ResourcePermissionService` /
  `TracingService` 构造或真实 store/Redis 接线（测试只用 fake service）。
- 不挂载 SPA/静态资源、`/api/v1` OpenAPI/OpenResponses、`/oidc` / `/.well-known`、
  webhook、文件代理或其他 HTTP 协议面。
- 不实现外部 OTel exporter / OTLP 上报、Prometheus 指标服务或日志 sink；仅通过
  `slog.Logger` + `Observer` 回调暴露可观测性。
- 不做跨进程/分布式限流（Redis 等共享 bucket）或配额计费；当前令牌桶为单进程内存态。
- 不实现 workspace membership 路由守卫、CORS、请求重试/熔断或 gateway 转发。
- 不做 TLS 终止/证书、部署配置、优雅关闭信号处理、健康检查端点（`/healthz` 等）。
- 不修改既有 proto/gen 生成物或业务 handler 文件；未新增 proto 服务。
