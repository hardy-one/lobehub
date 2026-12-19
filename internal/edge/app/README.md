# Edge HTTP app mux（`internal/edge/app`）

本包是 LOBE-693（L4A-5）交付的 `lobe-core` 边缘 HTTP 组合层：把调用方注入的
ConnectRPC handler（`*edge/server.Server.Handler()`）、可选的 ComfyUI webapi
handler（`internal/edge/webapi/createimagecomfyui`）以及内置 `/healthz` 组合到
单个 `http.Handler` / `*http.Server` 上。

本包是纯 mux 装配：

- **不构造** DB 连接、authn、domain service 或任何业务依赖，全部由调用方通过
  `Options` 注入；
- **不读取、不重写、不缓冲**请求体，各挂载处理器收到的 body / header / query /
  method / path 保持原样；
- **不添加**额外 authn、interceptor、panic recover 或响应包装；Connect handler 的
  authn → `ActorContext` 注入、ComfyUI handler 的内部 Bearer/route authn 与错误
  映射都保持各自语义。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `doc.go` | 包说明：纯 mux 组合、路由优先级、不读 body / 不构造依赖 |
| `app.go` | `Options` / `App` / `Route` / `New` / `NewHTTPServer`、配置校验、精确路径校验、`ConfigError` |
| `health.go` | 内置健康检查：仅 GET、固定 JSON 响应、非 GET 405 + `Allow: GET` |
| `app_test.go` | 配置错误矩阵、健康契约、路由优先级/路径边界/body 透传、`HTTPServer` 护栏、并发 |
| `integration_connect_test.go` | 真实 `edge/server` + 真实生成 Connect client 端到端、authn 注入、body 透传、并发隔离 |
| `integration_comfyui_test.go` | 真实 `createimagecomfyui.Handler` 组合：内/外认证、405/415/401、路径变体 404 |

## 2. 导出 API

导入路径：`github.com/hardy-one/lobehub-native/internal/edge/app`，包名 `app`。

```go
const (
    DefaultHealthPath = "/healthz"
    ComfyUIWebAPIPath = "/webapi/create-image/comfyui"

    DefaultReadHeaderTimeout = 10 * time.Second // 对齐 edge/server
    DefaultIdleTimeout       = 120 * time.Second
    DefaultMaxHeaderBytes    = 1 << 20

)

var ErrInvalidConfig = errors.New("edge/app: invalid configuration")

type ConfigError struct {
    Field  string // 例如 "ConnectHandler" / "HealthPath" / "ExtraRoutes[0].Pattern"
    Reason string
}
func (e *ConfigError) Error() string
func (e *ConfigError) Unwrap() error // errors.Is(err, ErrInvalidConfig)

type Route struct {
    Pattern string       // 精确路径，见 §4 约束
    Handler http.Handler // 必填（含 typed nil 拒绝）
}

type Options struct {
    ConnectHandler http.Handler // 必填；通常为 *server.Server.Handler()
    ComfyUIWebAPI  http.Handler // 可选；通常为 *createimagecomfyui.Handler
    HealthPath     string       // 可选；空 → DefaultHealthPath (/healthz)
    ExtraRoutes    []Route      // 可选；额外精确路径路由
}

type App struct { /* 不可变，仅持有 *http.ServeMux */ }

func New(opts Options) (*App, error)
func (a *App) Handler() http.Handler
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request)
func (a *App) HTTPServer(addr string) *http.Server
func NewHTTPServer(addr string, handler http.Handler) *http.Server
```

- `App` 构造后不可变：`Handler()` 返回内部只读 `*http.ServeMux`，并发安全；`New`
  返回后不修改路由表。
- nil receiver 或零值 `&App{}` 的 `Handler()` 返回 `http.NotFoundHandler()`；其
  `ServeHTTP` 也返回 404，不 panic。
- `Options.ComfyUIWebAPI` 为 nil 或 typed nil 时视为未挂载，路径落到 Connect
  fallback（真实 `edge/server` 返回 404）。
- `Options.ConnectHandler` 为 nil 或 typed nil 时 `New` 返回配置错误。
- `NewHTTPServer` / `App.HTTPServer` 返回带 `ReadHeaderTimeout` (10s)、
  `IdleTimeout` (120s)、`MaxHeaderBytes` (1 MiB) 的 `*http.Server`，`ReadTimeout` /
  `WriteTimeout` 保持 0 以不截断未来流式 Connect 响应；传入 nil / typed nil
  handler 时回落 `http.NotFoundHandler()`，避免意外暴露 `http.DefaultServeMux`。

## 3. 路由表与优先级

按 Go `http.ServeMux` 精确模式优先于根回退的规则，组合后的匹配优先级：

| 优先级 | 模式 | 挂载内容 | 说明 |
| --- | --- | --- | --- |
| 1 | `HealthPath`（默认 `/healthz`，可自定义） | 内置 `healthHandler` | 精确路径，仅 GET；不进入 Connect，也不调用其它 handler |
| 2 | `ComfyUIWebAPIPath` = `/webapi/create-image/comfyui` | `Options.ComfyUIWebAPI`（非 nil 时） | 精确路径，原样挂载 676 handler；方法/Content-Type/authn/405/415/401 等全部由该 handler 自己处理 |
| 3 | `ExtraRoutes[i].Pattern` | `ExtraRoutes[i].Handler` | 精确路径，按调用方提供顺序注册；优先于 Connect fallback |
| 4 | `/`（根） | `Options.ConnectHandler` | 根回退；Connect 服务路径（`/lobehub.v1...`）与未知路径都进入该 handler |

关键行为：

- 所有模式都是**精确路径**（无子树前缀匹配、无方法前缀、无 `{wildcard}`）。因此
  `/healthz/`、`/healthz/extra`、`/webapi/create-image/comfyui/`、
  `/webapi/create-image/comfyui/extra`、`/webapi/create-image/comfyui2` 均不会命中
  健康检查或 ComfyUI handler，而是落到 Connect fallback（真实 `edge/server` 返回
  404；若 ComfyUI 未挂载，精确路径本身也是 Connect fallback → 404）。
- `/healthz?verbose=1` 的路径仍是 `/healthz`，命中健康检查；query 不影响匹配。
- app 本身**不做**方法过滤，例如 GET `/webapi/create-image/comfyui` 仍到达 676
  handler，并得到其 405 `Allow: POST` 与 JSON 错误体。
- app 只作为 Connect 根回退，不改变 Connect 服务 handler 的路径匹配、authn 包裹或
  错误写出。Connect 对未知路径直接 404，不进入 authn。
- 未匹配任何显式路由的路径全部交给 `ConnectHandler`，这样 Connect 生成的服务路径
  不需要在 app 层重复登记。`ExtraRoutes` 若声明了 Connect 服务路径会遮蔽它，调用方
  必须避免（见 §4）。

## 4. 配置校验与 `ExtraRoutes` 约束

`New` 在任何路由注册前完成全部校验，失败返回 `*ConfigError`（`errors.Is(err,
ErrInvalidConfig)` 为 true），不返回半成品。错误只包含字段名、路径与原因，不格式化
handler、请求数据或任何 secret。

| 校验 | 规则 | `ConfigError.Field` |
| --- | --- | --- |
| Connect handler | 必填，拒绝 nil / typed nil | `ConnectHandler` |
| `HealthPath` | 空 → `/healthz`；否则必须是合法精确路径；不得等于保留的 ComfyUI 路径 `/webapi/create-image/comfyui` | `HealthPath` |
| `ExtraRoutes[i].Pattern` | 必须是合法精确路径；不得与健康路径、保留 ComfyUI 路径（即使 ComfyUI handler 为 nil 也保留）或更早的 ExtraRoute 重复 | `ExtraRoutes[i].Pattern` |
| `ExtraRoutes[i].Handler` | 必填，拒绝 nil / typed nil | `ExtraRoutes[i].Handler` |

合法精确路径的条件（`HealthPath` 与 `ExtraRoutes` 共用）：

- 以 `/` 开头，非空；
- 不是 `/`（根保留给 Connect fallback）；
- 不以 `/` 结尾；
- 不含空白、控制字符、`?`、`#`、`{`、`}`；
- 不含 `//`，且 `path.Clean(raw) == raw`；
- 不是方法前缀（如 `GET /foo` 会因不满足上述规则被拒）。

约束理由：

- 禁止尾部 `/` 与方法/通配符模式，避免与 Go 1.22+ `ServeMux` 的子树/模式语义产生
  隐藏优先级与冲突，使 app 的路由表始终是“精确路径 → 根回退”。
- 保留路径始终登记在所有权表中，即使当前 `ComfyUIWebAPI` 为 nil，防止未来挂载或
  额外路由错误遮蔽。
- `ExtraRoutes` 精确路径优先于 Connect 根回退；调用方不得使用与 Connect 生成服务
  路径相同的 pattern（例如 `/lobehub.v1.identity.ResourcePermissionService/`）——app
  不解析 Connect 内部路由，因此无法机械检测这类遮蔽，需要在装配时自行避免。

`ComfyUIWebAPIPath` 与 `createimagecomfyui.RoutePath` 的值由测试断言一致；app 生产
代码不导入 `createimagecomfyui`，保持纯 `http.Handler` 组合。

## 5. `/healthz` 契约

- 仅接受 `GET`；`HEAD` 也返回 `405`（不实现自动 HEAD 语义），并设置
  `Allow: GET`。
- `GET` 成功响应：

  ```http
  HTTP/1.1 200 OK
  Content-Type: application/json
  Content-Length: 16

  {"status":"ok"}
  ```

  实际写出固定字节 `{"status":"ok"}\n`（`Content-Length: 16`），字段与顺序稳定，
  不使用 `map` 编码；不读取环境变量、请求头/体/query，不泄漏任何配置或 secret。
- 非 GET（含 HEAD / POST / PUT / PATCH / DELETE / OPTIONS）：

  ```http
  HTTP/1.1 405 Method Not Allowed
  Allow: GET
  Content-Type: application/json

  {"error":"method not allowed"}
  ```

- 健康检查不经过任何 authn、不调用 Connect 或 ComfyUI handler、不读请求体；请求
  携带的 `Authorization` / body 被忽略且不会回显。
- 自定义 `HealthPath` 只移动健康端点，不保留默认 `/healthz`（默认路径会落到
  Connect fallback）。

## 6. 与基线及 `edge/server` / `edge/webapi` 的关系

| 组件 | 关系 |
| --- | --- |
| `internal/edge/server` | 调用方用 `server.New(...)` 构造后传 `srv.Handler()` 作为 `Options.ConnectHandler`。app 只把它挂在 `/` 回退，不改变其 ConnectRPC 路由、authn wrapper、错误映射、405/404 语义；未修改该包。`Default*` 超时常量数值与其一致，测试断言相等；app 不 import `edge/server` 生产依赖。 |
| `internal/edge/webapi/createimagecomfyui` | 调用方用 `createimagecomfyui.New(...)` 构造后传 `*Handler` 作为 `Options.ComfyUIWebAPI`。app 精确挂在 `/webapi/create-image/comfyui`，不改其方法/Content-Type 校验、内部 Bearer 优先于 route authn、错误 JSON 或脱敏；未修改该包。 |
| Node 基线健康检查 | 基线 `apps/server/src/router-hono/index.ts:43,63-69` 为 `GET /health` → `{"ok":true,"service":"@lobechat/server"}`。本任务按原生约定新增 `GET /healthz` → `{"status":"ok"}`（任务指令明确指定），不迁移 `/health`，也不暴露服务名等额外信息；两者路径与响应形状均不同。 |

## 7. 测试矩阵（离线 httptest，无 skip，带超时）

运行：

```bash
go test -timeout 300s -count=1 ./internal/edge/app
go test -race -timeout 300s -count=1 ./internal/edge/app
go test -timeout 300s -count=1 ./internal/edge/... ./internal/domain/model/app/comfyui ./internal/kernel/...
```

| 测试 | 覆盖 |
| --- | --- |
| `TestNewConfigValidation` | nil / typed nil Connect handler；非法 `HealthPath`（缺 `/`、根、尾斜杠、空白、query、通配符、与 ComfyUI 冲突）；非法 ExtraRoute 路径、nil / typed nil handler、与默认/自定义健康路径冲突、与保留 ComfyUI 路径冲突、重复 ExtraRoute；`errors.Is(ErrInvalidConfig)` / `errors.As(*ConfigError)`、字段名、原因非空、错误不泄漏 handler 类型 |
| `TestNewValidConfigurations` | 默认配置、typed nil 可选 ComfyUI 视为未挂载、自定义健康路径 + ExtraRoute 正常构造并服务 |
| `TestComfyUIWebAPIPathMatchesHandlerContract` | `ComfyUIWebAPIPath == createimagecomfyui.RoutePath`、`DefaultHealthPath == /healthz` |
| `TestNilAndZeroAppHandlersAre404` | nil `*App` / 零值 `App` 的 `Handler` 与 `ServeHTTP` 返回 404 |
| `TestHTTPServerHelpersUseEdgeDefaults` | `App.HTTPServer` / `NewHTTPServer` 超时与头大小对齐 `edge/server` 默认；`ReadTimeout`/`WriteTimeout` 为 0；nil handler 返回 404 handler |
| `TestHealthContractAndPathBoundaries` | GET 200 固定 JSON / Content-Type / Content-Length；带 query/body/敏感头仍不泄漏且不进 Connect；HEAD/POST/PUT/PATCH/DELETE/OPTIONS → 405 + `Allow: GET`；`/healthz/`、`/healthz/extra`、`/healthzfoo` 落 Connect；自定义 HealthPath 生效且旧路径落 Connect |
| `TestRoutingPriorityAndBodyPassThrough` | ComfyUI 精确路由收到 method/query/header/二进制 body 原样，GET 也进入 handler；`/comfyui/`、`/comfyui/extra`、`/comfyui2` 落 Connect；ExtraRoute 精确路由优先于 Connect 且 body 透传，前缀/尾斜杠变体落 Connect；未知路径与 `/` 落 Connect 且 body/method/query/header 完整 |
| `TestNilComfyUIWebAPIRouteFallsThroughToConnect` | 未挂载 ComfyUI 时路径落 Connect fallback，body 完整 |
| `TestAppServesConcurrentRequests` | 16 并发请求经 app mux 的 path/body 隔离（`-race` 覆盖） |
| `TestRealConnectServerThroughAppMux` | 真实 `edge/server` + 生成 Connect client：健康检查不调用 authn；匿名 RPC → `CodeUnauthenticated` 且不调用 service；已认证 identity/model RPC 成功且只采用 authn actor（伪造 `X-User-Id`/`X-Workspace-Id` 无效）；未知/`/webapi` 路径 404 不调用 authn；自定义 Connect 服务收到原始二进制 body；24 并发身份请求 + 12 并发健康请求下 actor/resource 不串号、authn 调用次数准确 |
| `TestRealComfyUIWebAPIThroughAppMux` | 真实 676 handler：内部 KeyVaults Bearer 绕过 route authn 且不触发 Connect authn；route-handler authn 收到 `TransportRouteHandler`、空 `Body`、metadata，注入 actor 并映射 JSON 到 service；未认证 401 基线形状 + `X-Auth-Required: true`；GET 405 `Allow: POST`；错误 Content-Type 415；路径变体 404 且不进入 ComfyUI authn/factory/service；健康检查不调用任一方 authn |
| `TestNilComfyUIWebAPIRouteUsesRealConnect404` | 真实 `edge/server` handler 作为 fallback、ComfyUI 为 nil 时，POST 路由返回 404 且不调用 Connect authn |

说明：测试全部离线运行，`httptest.Server` 与请求 context 均带超时并 `t.Cleanup`
回收，无 `t.Skip`。ComfyUI 端到端使用可注入的 `ServiceFactory` + fake
`ImageService`（676 已导出），因此能验证真实 handler 的完整认证/解析/响应链路；
真实 ComfyUI HTTP 后端链路由 676 的 E2E 测试覆盖，本包不重复。

## 8. 明确未做 / 已知差距

- **未修改 `cmd/lobe-core/main.go`**：不负责进程启动、读取配置、构造 identity/model
  service、DB/Redis 连接、真实 `edge/server` 或 ComfyUI handler。
- **未构造任何依赖**：本包只接收已构造的 `http.Handler`；不 import authn 做认证、
  不创建 DB pool/migration、不创建真实 ComfyUI client/KeyVaults。
- **不做 TLS/证书/部署参数**：`HTTPServer` 仅提供保守超时与头上限，TLS 终止与
  监听交给部署层。
- **不做优雅关闭 / 信号处理**：不持有 listener，不实现 `Shutdown` 编排。
- **不添加可观测中间件**：无 tracing/metrics/logging/panic recover/rate limit；
  handler panic 沿用 `net/http` 默认行为向上冒泡（不吞、不添加非基线 recover）。
- **不迁其它路由/协议面**：不挂 SPA/静态资源、`/api/v1`、OIDC、webhook、其它
  `webapi/*` 路由；基线 `/health` 未迁移（见 §6），仅提供 `/healthz`。
- **不解析 Connect 路由**：无法自动检测 `ExtraRoutes` 与 Connect 服务路径的遮蔽，
  由调用方遵守 §4 约束。
- **不修改既有域**：未修改 `internal/edge/server`、`internal/edge/webapi`、
  `internal/kernel`、`internal/edge/authn`、proto/gen 或其它业务实现。
