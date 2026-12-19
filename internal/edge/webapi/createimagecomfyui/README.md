# ComfyUI WebAPI 路由（`internal/edge/webapi/createimagecomfyui`）

本包是 LOBE-676（L4A-2）交付的 Go 版本基线路由
`POST /webapi/create-image/comfyui`，来源为 Node 基线
`apps/server/src/routeHandlers/webapi/create-image/comfyui/route.ts:76-87`。
它使用标准 `net/http`（不是 ConnectRPC），直接调用
`internal/domain/model/app/comfyui` 的服务层，不经过 tRPC，也不修改
`cmd/lobe-core` 或 `ImageGenerator`。

## 1. 文件

| 文件         | 职责                                                                                              |
| ------------ | ------------------------------------------------------------------------------------------------- |
| `doc.go`     | 包说明：路由、认证顺序、并发安全                                                                  |
| `handler.go` | `Options` / `Handler` / `New` / `Mount` / `ServeHTTP`、认证、响应写出、日志                       |
| `request.go` | Content-Type、请求体上限、JSON 解析与字段校验、`params`/`options` 映射                            |
| `service.go` | 默认 `ServiceFactory`：构造真实 `comfyui` 客户端 / 解析器 / 工作流构建器 / ImageService；秘密集合 |
| `errors.go`  | `RuntimeError` → HTTP 状态、AgentRuntimeError 兼容 JSON、超时 / 取消、深度脱敏                    |
| `*_test.go`  | 离线 `httptest` 认证 / 校验 / 端到端 / 错误 / 并发矩阵（无 skip、均带超时）                       |

## 2. 导出 API

导入路径：`github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui`。

```go
const (
    RoutePath = "/webapi/create-image/comfyui"
    DefaultMaxRequestBodyBytes int64 = 4 << 20
    InternalServiceUserID = "INTERNAL_SERVICE"
)

type Authenticator interface {
    Authenticate(ctx context.Context, transport authn.Transport,
        req authn.Request, edge authn.EdgeInfo) (*authn.AuthOutcome, error)
}
type EdgeResolver interface {
    Resolve(ctx context.Context, req authn.Request, peerAddr string) (authn.EdgeInfo, error)
}
type ImageService interface {
    CreateImage(ctx context.Context, payload comfyui.CreateImagePayload) (*comfyui.CreateImageResponse, error)
}

type ServiceRequest struct {
    Model  string
    Params comfyui.WorkflowBuildParams
    Auth   comfyui.AuthOptions
}
type ServiceFactory func(ctx context.Context, req ServiceRequest) (ImageService, error)

type Options struct {
    Authenticator       Authenticator        // 必填
    EdgeResolver        EdgeResolver         // 可选
    KeyVaultsSecrets    *crypto.KeyVaultsSecrets // 可选；nil 时读环境变量
    MaxRequestBodyBytes int64                // 0/负值 → 4 MiB
    Timeout             time.Duration        // 0 → 不设置处理器级超时
    ServiceFactory      ServiceFactory       // nil → 默认真实服务栈

    SSRFClient        *ssrf.Client
    HTTPClient        *http.Client
    RequestTimeout    time.Duration
    MaxResponseBytes  int64
    MaxReferenceBytes int64
    PollInterval      time.Duration
    PollTimeout       time.Duration
    Now               func() time.Time
    ExtraHeaders      http.Header
    Logger            *slog.Logger
}

func New(opts Options) (*Handler, error)
func (h *Handler) Mount(mux *http.ServeMux)
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request)
```

`New` 拒绝 `nil` / typed-nil `Authenticator`，克隆 `KeyVaultsSecrets` 与
`ExtraHeaders`，默认 `MaxRequestBodyBytes = 4 MiB`、`Logger = slog.Default()`。
`Handler` 构造后不可变，可按请求并发使用；每个请求独立构造 ComfyUI 服务，
不共享可变客户端 / 缓存 / 身份状态。`Mount` 把处理器注册到 `RoutePath`；
直接作为根 handler 使用时也会校验 `r.URL.Path == RoutePath`。

## 3. 路由契约

### 3.1 方法与路径

| 条件                                      | 结果                                                                            |
| ----------------------------------------- | ------------------------------------------------------------------------------- |
| `POST /webapi/create-image/comfyui`       | 进入认证与处理                                                                  |
| 其它方法（GET/PUT/DELETE/PATCH/OPTIONS…） | `405 Method Not Allowed` + `Allow: POST`，JSON `{"error":"method not allowed"}` |
| 其它路径                                  | `404 Not Found`，JSON `{"error":"not found"}`                                   |

### 3.2 请求头与大小

- `Content-Type` 必须能解析为 `application/json`（允许 `; charset=utf-8` 等参数）；
  缺失或错误返回 `415 Unsupported Media Type`，JSON `{"error":"content type must be application/json"}`。
- 请求体上限由 `Options.MaxRequestBodyBytes` 配置，默认 **4 MiB**；用
  `http.MaxBytesReader` 在读取时强制。超限返回 `413 Request Entity Too Large`，
  不读入超限部分。
- 认证先于 Content-Type / 请求体解析执行，与基线 `checkAuth` 包裹 handler 的顺序一致。

### 3.3 请求体 Schema

```json
{
  "model": "flux-dev",
  "options": {
    "baseURL": "http://127.0.0.1:8188",
    "authType": "bearer",
    "apiKey": "…"
  },
  "params": {
    "prompt": "a red fox in snow",
    "negativePrompt": "blurry",
    "width": 1024,
    "height": 1024,
    "steps": 20,
    "cfg": 3.5,
    "seed": 12345,
    "samplerName": "euler",
    "scheduler": "simple",
    "aspectRatio": "16:9"
  }
}
```

校验规则（对齐基线 `route.ts:11-12`、`routers/lambda/comfyui.ts:15-36`、
`packages/types/src/user/settings/keyVaults.ts:52-59`）：

| 字段                                                                                | 规则                                                                              | 非法时 |
| ----------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- | ------ |
| 顶层                                                                                | 必须是 JSON 对象；尾随垃圾数据拒绝                                                | 400    |
| `model`                                                                             | 必填、JSON 字符串；`strings.TrimSpace` 后非空（原值透传）                         | 400    |
| `params`                                                                            | 必填、JSON 对象                                                                   | 400    |
| `params.prompt`                                                                     | 必填、JSON 字符串（空字符串由 `ImageService` 以 `InvalidComfyUIArgs` 拒绝 → 400） | 400    |
| `params.negativePrompt/model/imageUrl/inputImage/samplerName/scheduler/aspectRatio` | 可选字符串或 `null`；`null` 视为未设置                                            | 400    |
| `params.cfg/cfgScale/strength/denoise`                                              | 可选 JSON 数字或 `null`                                                           | 400    |
| `params.steps/width/height`                                                         | 可选整数（接受 `512.0` 这类整值数字）或 `null`                                    | 400    |
| `params.seed`                                                                       | 可选 int64 整数或 `null`                                                          | 400    |
| `params.imageUrls`                                                                  | 可选字符串数组或 `null`                                                           | 400    |
| `options`                                                                           | 可选 JSON 对象或 `null`；`null` 等价于 `{}`                                       | 400    |
| `options.baseURL/authType/apiKey/username/password`                                 | 可选字符串或 `null`                                                               | 400    |
| `options.customHeaders`                                                             | 可选对象，值必须为字符串或 `null` 之外的值；`null` 视为未设置                     | 400    |

未知字段处理（对照基线 zod）：

- 顶层未知字段：忽略（基线 `z.object({...})` 默认 strip）。
- `options` 未知字段：忽略（基线 `z.custom<ComfyUIKeyVault>()` 不做运行时校验，
  下游只读取上面列出的字段）。
- `params` 未知字段：忽略。基线 `ComfyUIParamsSchema` 使用 `.passthrough()`
  保留未知键，但 ComfyUI 的 `ImageService` / 工作流 builder 只读取已知字段，
  因此不会进入 `/prompt` 图；本实现只映射下表列出的 `WorkflowBuildParams` 字段。

`params` → `comfyui.WorkflowBuildParams` 映射：

| 请求 `params`      | `WorkflowBuildParams` | 说明                                                   |
| ------------------ | --------------------- | ------------------------------------------------------ |
| `prompt`           | `Prompt`              | 必填                                                   |
| `negativePrompt`   | `NegativePrompt`      | 基线 SD builder 实际仍使用固定负面提示词，仅接收       |
| `model`            | `Model`               | 顶层 `model` 优先决定服务调用模型                      |
| `cfg`              | `CFG`                 | 若存在优先于 `cfgScale`（`CFGValue()`）                |
| `cfgScale`         | `CFGScale`            | 兼容基线字段                                           |
| `steps`            | `Steps`               | 整数                                                   |
| `width` / `height` | `Width` / `Height`    | 整数；参考图流程可能按架构重写                         |
| `seed`             | `Seed`                | nil 时由 builder 生成 31 位随机种子                    |
| `imageUrl`         | `ImageURL`            | 参考图；经 SSRF 校验后抓取 / 缩放 / 上传               |
| `imageUrls`        | `ImageURLs`           | 首张有效；`ImageURL` 为空时使用 `imageUrls[0]`         |
| `inputImage`       | `InputImage`          | 兼容保留；builder 只按 `imageUrl/imageUrls` 识别图生图 |
| `strength`         | `Strength`            | 图生图 denoise                                         |
| `denoise`          | `Denoise`             | 兼容保留；builder 读取 `Strength`                      |
| `samplerName`      | `SamplerName`         | 可空                                                   |
| `scheduler`        | `Scheduler`           | 可空                                                   |
| `aspectRatio`      | `AspectRatio`         | 兼容保留；基线 builder 不换算宽高                      |

`options` → `comfyui.AuthOptions` 映射：`baseURL` → `BaseURL`，`authType` →
`AuthType`（原样传递；空 / 未知值与基线一致视为 `none`），`apiKey` → `APIKey`，
`username` → `Username`，`password` → `Password`，`customHeaders` →
`CustomHeaders`。`baseURL` 为空时沿用 ComfyUI 客户端默认优先级：
`COMFYUI_DEFAULT_URL` → `http://localhost:8188`。

### 3.4 成功响应

`200 OK`，`Content-Type: application/json`，形状兼容基线
`CreateImageResponse`（`packages/model-runtime/src/types/image.ts:23-50`）：

```json
{
  "format": "png",
  "height": 512,
  "imageUrl": "http://127.0.0.1:8188/view?filename=out.png&type=output&subfolder=",
  "mimeType": "image/png",
  "promptId": "prompt-1",
  "usage": { "promptId": "prompt-1", "outputCount": 1 },
  "width": 512
}
```

`imageUrl` 必有；`width`/`height`/`modelUsage`/`layers`/`mimeType`/`format`/
`promptId`/`usage` 为可选字段。`comfyui.CreateImageResponse.ImageData` 带
`json:"-"`，不会把二进制写进 JSON。

## 4. 认证

认证顺序严格对齐基线 `route.ts:76-87` 与 `checkAuth`（
`apps/server/src/routeHandlers/middleware/auth/index.ts:64-171`）：

1. **内部 KeyVaults Bearer**（优先）：读取 `Authorization`，调用
   `crypto.IsKeyVaultsSecretBearerTokenForSecrets(authorization, active, fallback)`
   （`internal/platform/crypto/keyvaults.go:100`，常量时间比较；语义与基线
   `KeyVaultsEncrypt/index.ts:36-43` 一致：active 为空 / 空白时禁用，fallback 仅在
   active 非空且与 active 不同时生效）。匹配时构造
   `kernel.NewInternalPrincipal("INTERNAL_SERVICE", "")` actor 注入请求上下文并
   **跳过**常规 authn。密钥来源：`Options.KeyVaultsSecrets` 非 nil 时使用该值
   （构造时拷贝），否则读取环境变量 `KEY_VAULTS_SECRET` /
   `KEY_VAULTS_FALLBACK_SECRET`。
2. **常规 route-handler 认证**：构造只含 HTTP 元数据的 `authn.Request`
   （Method/Path/Header/Query，**不读取 body**）；若注入 `EdgeResolver`，用
   `r.RemoteAddr` 解析可信 `EdgeInfo`；然后调用
   `Authenticator.Authenticate(ctx, authn.TransportRouteHandler, req, edge)`。
   - 成功（OIDC `Oidc-Auth` 或浏览器 Better Auth session cookie）时把
     `outcome.Actor` 注入请求上下文后继续。

   - 该 surface **不接受 API Key**：不读取 `X-API-Key`，也不把普通
     `Authorization: Bearer` 当 API Key（与基线 route handler 一致）。
     `authn.Authenticator` 明确使用 `TransportRouteHandler`（
     `internal/edge/authn/authenticate.go:156`）。

   - `outcome == nil` / `Actor == nil` / 非 OIDC、非 BrowserSession 主体 → 401，
     形状对齐基线 `checkAuth` + `createErrorResponse`：

     ```http
     HTTP/1.1 401 Unauthorized
     Content-Type: application/json
     X-Auth-Required: true

     {"body":{"error":{"errorType":401},"provider":"comfyui"},"errorType":401}
     ```

   - `authn.ErrMisconfigured`（含包装）→ `503 Service Unavailable`，固定安全消息
     `"authentication unavailable"`，`errorType: "ServiceUnavailable"`。

   - 其它 authn/EdgeResolver 错误 → `500 Internal Server Error`，固定安全消息
     `"authentication failed"`，不返回原始 cause。

仅有 `Authorization: Bearer <KEY_VAULTS_SECRET>` 或 fallback 会走内部服务通道；
错误 secret、缺失、非 Bearer 形式都会回落常规 authn。secret 不写入响应与日志。

## 5. 服务构造与依赖注入

默认 `ServiceFactory`（`service.go`）按请求构造完整真实链路：

```text
secrets = KeyVaults active/fallback + options 凭据 + baseURL/host + 参考图 URL/host
errorHandler = comfyui.NewErrorHandler(secrets...)
client = comfyui.NewClient(comfyui.ClientOptions{
    Auth: req.Auth, BaseURL: req.Auth.BaseURL,
    ExtraHeaders: h.extraHeaders, SSRFClient: h.ssrfClient,
    HTTPClient: h.httpClient, RequestTimeout: h.requestTimeout,
    MaxResponseBytes: h.maxResponse, PollInterval: h.pollInterval,
    PollTimeout: h.pollTimeout, Now: h.now, ErrorHandler: errorHandler,
})
resolver = comfyui.NewModelResolverService(client, comfyui.ModelResolverOptions{Now: h.now})
builder  = comfyui.NewWorkflowBuilderService(comfyui.WorkflowContext{ModelResolver: resolver})
service  = comfyui.NewImageService(client, resolver, builder, comfyui.ImageServiceOptions{
    ErrorHandler: errorHandler, MaxReferenceBytes: h.maxReference,
    MaxOutputBytes: h.maxResponse, Now: h.now,
})
```

`ImageService.CreateImage` 复用 B 层的连接校验、模型解析、工作流检测 / 构建、
参考图抓取 / 缩放 / 上传、`/prompt` + `/history` 轮询、`/view` 输出读取、尺寸解码、
SSRF / 响应体上限与错误分类；本包不自行实现 ComfyUI HTTP 或 SSRF 逻辑。
`ServiceFactory` 可替换整个服务构造（测试用于捕获映射 / 注入 stub 错误）。

配置与默认值：

| `Options` 字段        | 默认                             | 说明                                                         |
| --------------------- | -------------------------------- | ------------------------------------------------------------ |
| `Authenticator`       | 必填                             | 常规 route-handler 认证器；`*authn.Authenticator` 可直接使用 |
| `EdgeResolver`        | nil                              | 未注入时 authn 收到零值 `EdgeInfo`                           |
| `KeyVaultsSecrets`    | nil → 环境变量                   | 内部 Bearer 的 active/fallback                               |
| `MaxRequestBodyBytes` | 4 MiB                            | 请求体上限；`<=0` 使用默认                                   |
| `Timeout`             | 0（无）                          | 拦截器级总超时，到期返回 502                                 |
| `ServiceFactory`      | 默认真实栈                       | 可注入 fake / 自定义服务                                     |
| `SSRFClient`          | nil → comfyui 从 env 构造        | 透传至 `comfyui.Client`                                      |
| `HTTPClient`          | nil → SSRF client 的 HTTP client | 透传至 `comfyui.Client`                                      |
| `RequestTimeout`      | 0 → `comfyui` 默认 30s           | 单个 ComfyUI HTTP 请求超时                                   |
| `MaxResponseBytes`    | 0 → `comfyui` 默认 64 MiB        | 上游响应与输出图上限                                         |
| `MaxReferenceBytes`   | 0 → `comfyui` 默认 20 MiB        | 单张参考图上限                                               |
| `PollInterval`        | 0 → `comfyui` 默认 500ms         | `/history` 轮询间隔                                          |
| `PollTimeout`         | 0 → `comfyui` 默认 5m            | 工作流轮询总超时（对齐基线 `maxDuration = 300`）             |
| `Now`                 | nil → `time.Now`                 | 缓存 / 时间依赖注入                                          |
| `ExtraHeaders`        | nil                              | 附加到 ComfyUI API 请求（参考图下载不携带）                  |
| `Logger`              | `slog.Default()`                 | 只记录安全字段，见 §7                                        |

## 6. 错误映射

所有结构化错误统一为基线 `AgentRuntimeError.createImage` 形状
（`packages/model-runtime/src/utils/createError.ts:9-16`、
`packages/model-runtime/src/utils/comfyuiErrorParser.ts:4-18`）：

```json
{
  "error": {
    "message": "Model not found: …",
    "code": "optional",
    "details": {},
    "missingFileName": "optional",
    "missingFileType": "model",
    "status": 404,
    "type": "optional",
    "userGuidance": "optional"
  },
  "errorType": "ModelNotFound",
  "provider": "comfyui"
}
```

响应始终强制 `provider = "comfyui"`；`errorType` 为空时回落
`ComfyUIBizError`；`error.message` 为空时回落 `"ComfyUI request failed"`。
`ComfyUIErrorInfo` 还可携带 `nodeErrors`、`nodeId`、`nodeType`、
`exceptionType`、`exceptionMessage`、`traceback`、`originalErrorType`、
`originalReason`、`timestamp`（B 层扩展，保持兼容）。

| 条件 / `RuntimeErrorType`                                                                                              | HTTP 状态 | `errorType`                      | 说明                                                                            |
| ---------------------------------------------------------------------------------------------------------------------- | --------- | -------------------------------- | ------------------------------------------------------------------------------- |
| JSON 校验失败 / `InvalidComfyUIArgs`                                                                                   | `400`     | `InvalidComfyUIArgs`             | 非法 JSON、缺字段、错误类型、空 prompt（由 ImageService 拒绝）                  |
| `InvalidProviderAPIKey` 或 `"401"`                                                                                     | `401`     | `InvalidProviderAPIKey`          | 含上游 400/401/404 映射；`/system_stats` 非 2xx 的 `CONNECTION_FAILED` 也归此类 |
| `PermissionDenied` 或 `"403"`                                                                                          | `403`     | `PermissionDenied`               | 上游 403                                                                        |
| `ModelNotFound` 或 `"404"`                                                                                             | `404`     | `ModelNotFound`                  | 模型解析缺失                                                                    |
| `ComfyUIServiceUnavailable` 或 `"503"`                                                                                 | `503`     | `ComfyUIServiceUnavailable`      | 网络失败、上游 ≥500、`TIMEOUT`                                                  |
| `ProviderContentPolicyViolation`                                                                                       | `500`     | `ProviderContentPolicyViolation` | 基线路由 default 分支                                                           |
| `ComfyUIWorkflowError` / `ComfyUIModelError` / `ComfyUIEmptyResult` / `ComfyUIUploadFailed` / `ComfyUIBizError` 等其余 | `500`     | 保留原值                         | 基线路由 default 分支；SSRF 拦截为 `ComfyUIBizError`                            |
| 请求上下文 / `Options.Timeout` / ComfyUI 请求或轮询超时（`context.DeadlineExceeded`）                                  | `502`     | `ComfyUIServiceUnavailable`      | 本实现选择 502 Bad Gateway；消息固定 / 脱敏为 `ComfyUI request timed out…`      |
| 客户端取消（请求 context `Canceled`）                                                                                  | 不写响应  | —                                | 中止返回，不 panic；ComfyUI 传输随 context 取消                                 |
| authn `ErrMisconfigured`                                                                                               | `503`     | `ServiceUnavailable`             | 固定消息 `authentication unavailable`                                           |
| authn / EdgeResolver 其它错误                                                                                          | `500`     | `InternalServerError`            | 固定消息 `authentication failed`                                                |
| 未认证（含非 OIDC/session 主体）                                                                                       | `401`     | `401`（基线形状）                | `X-Auth-Required: true`，见 §4                                                  |
| 非 POST                                                                                                                | `405`     | —                                | `Allow: POST`，`{"error":"method not allowed"}`                                 |
| Content-Type 非 JSON                                                                                                   | `415`     | —                                | `{"error":"content type must be application/json"}`                             |
| 请求体超限                                                                                                             | `413`     | —                                | `{"error":"request body too large"}`                                            |
| 路径不匹配                                                                                                             | `404`     | —                                | `{"error":"not found"}`                                                         |

与基线 `route.ts:38-72` 的差异（均为本任务验收要求或有意的安全收敛）：

- 基线 route 的 default 分支对 `InvalidComfyUIArgs` 返回 500；native 映射为 400。
- 基线 `req.json()` 解析失败会被 try/catch 收敛成 500 fallback；native 返回 400。
- 基线没有显式超时映射；native 将 deadline 统一映射为 502。
- 基线会记录原始 error；native 只记录安全字段并深度脱敏。
- 其余状态码与 AgentRuntimeError 形状一致。

## 7. 脱敏与日志

- 每个请求构造脱敏 secret 列表：KeyVaults active/fallback；`options.apiKey`、
  `options.password`、Basic `Authorization` 值、Bearer
  `Authorization` 值、全部 `customHeaders` 值；生效 `baseURL` 与其 host；参考图
  URL 与其 host（`data:` URI 除外）。列表按长度降序替换为 `[REDACTED]`。
- `comfyui.NewErrorHandler(secrets...)` 在 B 层解析阶段执行脱敏；本包
  `redactRuntimeError` 对 `RuntimeError.ErrorInfo` 的全部字符串字段、`Details`、
  `NodeErrors`、`Traceback` 再做一次深度脱敏（防御注入的 fake/RuntimeError）。
- 日志只包含 `status`、`errorType`、`method`、`path`；不记录请求头、请求体、
  query、选项、错误 cause、堆栈或 ComfyUI URL。SSRF / 网络 / 模型错误的原始消息只
  出现在经过脱敏的错误 JSON 中。
- `authn` 内部错误不回显；`ErrMisconfigured` 与未知错误都使用固定消息。

## 8. 基线对照

| 基线位置                                                                   | 内容                                                                   | Native 对应                                                 |
| -------------------------------------------------------------------------- | ---------------------------------------------------------------------- | ----------------------------------------------------------- |
| `apps/server/src/routeHandlers/webapi/create-image/comfyui/route.ts:9-73`  | handler、服务调用、错误状态映射                                        | `handler.go:179`、`errors.go:14`                            |
| `apps/server/src/routeHandlers/webapi/create-image/comfyui/route.ts:76-87` | POST、内部 Bearer、`checkAuth` 回退                                    | `handler.go:268`                                            |
| `apps/server/src/routeHandlers/middleware/auth/index.ts:64-171`            | 常规 route handler 认证（OIDC/session、无 API Key）                    | `internal/edge/authn/authenticate.go:156`、`handler.go:268` |
| `apps/server/src/modules/KeyVaultsEncrypt/index.ts:36-43`                  | `isKeyVaultsSecretBearerToken`                                         | `internal/platform/crypto/keyvaults.go:100`                 |
| `src/utils/errorResponse.ts:45-76`                                         | `createErrorResponse`、`X-Auth-Required`                               | `handler.go:writeUnauthorized`                              |
| `packages/types/src/user/settings/keyVaults.ts:52-59`                      | `ComfyUIKeyVault`                                                      | `request.go:parseAuthOptions`、`comfyui.AuthOptions`        |
| `packages/model-runtime/src/utils/createError.ts:9-16`                     | `AgentRuntimeError.createImage` 形状                                   | `errors.go` 输出 `comfyui.RuntimeError`                     |
| `packages/model-runtime/src/utils/comfyuiErrorParser.ts:4-18`              | ComfyUI error 字段集合                                                 | `comfyui.ComfyUIErrorInfo`                                  |
| `packages/model-runtime/src/providers/comfyui/index.ts:71-145`             | 调用方请求体与错误解析                                                 | `request.go`（请求形状）、`errors.go`（响应形状）           |
| `packages/model-runtime/src/types/image.ts:23-50`                          | `CreateImageResponse`                                                  | `comfyui.CreateImageResponse`                               |
| `apps/server/src/routers/lambda/comfyui.ts:15-36`                          | `params.prompt` zod passthrough、`withScopedPermission('file:upload')` | `request.go:parseWorkflowParams`；权限见 §10 缺口           |

## 9. 测试矩阵（离线 `httptest`，无 skip，带超时）

| 测试                                               | 覆盖                                                                                                                                                                   |
| -------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestInternalBearerBypassesRouteAuth`              | active/fallback Bearer 绕过 authn、注入 `INTERNAL_SERVICE` 内部 actor                                                                                                  |
| `TestNonInternalAuthorizationFallsBackToRouteAuth` | 缺失 / 错误 secret / 非 Bearer 回落、401 基线形状、`X-Auth-Required`、不泄漏 secret                                                                                    |
| `TestRealAuthenticatorSessionSuccess`              | 真实 `authn.Authenticator` + SessionStore stub，session cookie 成功；忽略 `X-API-Key`                                                                                  |
| `TestRouteHandlerAuthRejectsAPIKeyHeader`          | route handler 仅 `X-API-Key`/ 普通 Authorization 时返回 401                                                                                                            |
| `TestRealAuthenticatorOIDCSuccess`                 | 真实 `authn.Authenticator` + OIDC stub，`Oidc-Auth` 成功                                                                                                               |
| `TestAuthMisconfiguredAndInternalErrorsAreSafe`    | `ErrMisconfigured` → 503；内部错误 → 500；响应 / 日志不含 cause/secret                                                                                                 |
| `TestEdgeResolverPassedToAuthenticator`            | `EdgeResolver` 解析结果传入 authn                                                                                                                                      |
| `TestNewRequiresAuthenticator`                     | nil /typed-nil Authenticator 被 `New` 拒绝                                                                                                                             |
| `TestMethodAndPathValidation`                      | 非 POST → 405 + `Allow: POST`；错误路径 → 404                                                                                                                          |
| `TestContentTypeValidation`                        | 缺失 / 错误 Content-Type → 415；JSON / `charset` 通过                                                                                                                  |
| `TestRequestBodyLimit`                             | 超出 `MaxRequestBodyBytes` → 413，未调用服务，不回显 body                                                                                                              |
| `TestRequestBodyValidation`                        | 空 / 坏 JSON / 数组 /null/ 尾随数据 / 缺字段 / 类型错误 /options 非法 → 400 AgentRuntimeError                                                                          |
| `TestOptionsMapping`                               | `baseURL/authType/apiKey/username/password/customHeaders` 映射；忽略未知字段                                                                                           |
| `TestParamsMapping`                                | `WorkflowBuildParams` 全字段映射；未知参数忽略                                                                                                                         |
| `TestNullOptionalParamsAreOmitted`                 | `null` 可选字段与 `options: null`                                                                                                                                      |
| `TestJSONShapeOfSuccessResponse`                   | `CreateImageResponse` JSON 字段 / 命名 / Content-Type                                                                                                                  |
| `TestEndToEndSuccessWithFakeComfyUI`               | 真实 `comfyui` Client/Resolver/Builder/ImageService 全链路，fake `/system_stats`→`/object_info`→`/prompt`→`/history`→`/view`；params 进入工作流图；auth 头到达每个端点 |
| `TestEmptyPromptReturnsBadRequest`                 | 空 prompt 由 `ImageService` 拒绝 `InvalidComfyUIArgs` → 400                                                                                                            |
| `TestEndToEndOptionsAuthHeaders`                   | none/basic/bearer/custom 认证头到达 `/system_stats`、`/prompt`、`/view`                                                                                                |
| `TestEndToEndReferenceImageUpload`                 | 参考图经 SSRF 允许的回环下载、上传至 fake ComfyUI，下载不泄漏 ComfyUI 凭据                                                                                             |
| `TestEndToEndErrorMatrix`                          | 服务不可用 503、`/system_stats` 401→401、模型缺失 404、工作流错误 500、空输出 500、内容策略 500、上游 401→401、输出非图片 500；形状与脱敏                              |
| `TestTimeoutMapsToBadGateway`                      | handler `Timeout` 与请求 context deadline → 502                                                                                                                        |
| `TestPollTimeoutMapsToBadGateway`                  | `/history` 持续 pending → `PollTimeout` → 502                                                                                                                          |
| `TestCancellationAbortsWithoutPanic`               | 请求取消后中止、无 panic、无响应体                                                                                                                                     |
| `TestSSRFBlockedBaseURLAndReferenceImage`          | metadata baseURL / 非法 scheme / 参考图 SSRF 拦截、不回显目标 URL                                                                                                      |
| `TestSecretsRedactedFromErrorsAndLogs`             | 上游错误回显 Authorization/baseURL 时响应与日志均脱敏                                                                                                                  |
| `TestCustomServiceFactoryErrorsAreRedacted`        | 注入 RuntimeError 的 message/details 深度脱敏、provider 强制 comfyui                                                                                                   |
| `TestConcurrentRequestsIsolateIdentityAndParams`   | 32 并发请求身份 / 参数不串                                                                                                                                             |
| `TestConcurrentDefaultStackDoesNotCrossConfig`     | 20 并发请求在 2 个 fake ComfyUI 间不串 baseURL/apiKey                                                                                                                  |

所有用例离线运行，`httptest.Server` 用 `t.Cleanup` 回收；处理器 / E2E 设置
`Timeout`/`RequestTimeout`/`PollTimeout`，取消与阻塞 server handler 监听
`r.Context().Done()`，不会挂起。

## 10. 未做 / 已知差距

- **`cmd/lobe-core` 装配**：未修改 `cmd/lobe-core`，未把本 handler 挂到任何可执行
  入口的 mux/HTTP server。调用方可用 `handler.Mount(mux)` 或直接作为
  `http.Handler` 使用。
- **其它 webapi 路由**：本包只实现 `/webapi/create-image/comfyui`；未迁移其它
  `webapi/*` 路由。
- **前端调用切换**：未修改前端或 `packages/model-runtime/src/providers/comfyui`
  调用方；基线与 `ImageGenerator`（LOBE-674）路径不在本任务改动范围。
- **DB/RBAC 权限**：基线 tRPC `createImage` 使用
  `withScopedPermission('file:upload')`（`apps/server/src/routers/lambda/comfyui.ts:30`）。
  Native 本路由**未实现**等价 DB/RBAC 的 `file:upload` 权限校验，只做认证；
  这是明确缺口，不应视为已具备。
- **审计 / 计费 / 用量存储**：未接入 audit、billing、generation 落库或 usage 记账；
  `CreateImageResponse.Usage` 仅来自 ComfyUI 输出元数据。
- **开发态绕过头**：未移植基线的 `lobe-auth-dev-backend-api` /
  `ENABLE_MOCK_DEV_USER` / `NODE_ENV=development` 调试绕过（安全上默认关闭）。
- **跨请求缓存**：每个请求构造独立 ComfyUI client/resolver（与基线 tRPC 每次调用
  构造服务一致），不共享 5 分钟连接 / 60 秒模型缓存；后续可按规范化配置 + 凭据指纹
  做有界缓存。
- **trace 传播 /span**：本 handler 未读取或注入 `traceparent`，未创建
  OpenTelemetry span（B 层支持 `ExtraHeaders`，调用方可自行注入）。
- **结构化日志埋点**：只记录安全请求失败字段；没有按基线记录 OIDC 失败 debug
  信息。
- **流式 / WebSocket 进度**：使用 B 层 HTTP 轮询，不提供实时 progress 流。

## 11. 验证命令

```bash
go test -timeout 300s -count=1 ./internal/edge/... ./internal/domain/model/... ./internal/kernel/...
go test -race -timeout 300s -count=1 ./internal/edge/webapi/createimagecomfyui
gofmt -l internal/edge/webapi/createimagecomfyui
go vet ./internal/...
golangci-lint run ./internal/...
go build ./... && CGO_ENABLED=0 go build ./...
make gen-check
```
