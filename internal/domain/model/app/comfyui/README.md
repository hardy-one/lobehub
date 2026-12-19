# ComfyUI 核心 A + 服务层 B + 接线 C（`internal/domain/model/app/comfyui`）

本包包含 Layer 2B 的 ComfyUI 两个切片；接线 C（LOBE-674）在包外
`internal/domain/model/app/image_override_comfyui.go` 中把本包接入
`ImageGenerator`：

- **核心 A（LOBE-665）**：纯配置 / 注册表 / 工作流图构建 / 工具，只依赖 Go 标准库
  与 `ModelResolver` 端口，不发起网络请求、不读写存储。
- **服务层 B（LOBE-669）**：`AuthService`、`Client`、`ConnectionService`、`ErrorHandler`、
  `ModelResolverService`、`ImageService`、`TTLCacheManager`、`ImageResizer`，以及
  `WorkflowBuilderService` 与 A 的 builder registry 对接。
- **接线 C（LOBE-674，`app/image_override_comfyui.go`）**：`ImageGenerator` 的
  `comfyui` 分发、keyVaults/凭证解析、参数与响应映射、错误映射、SSRF/追踪与
  端到端 `httptest` 测试；不再经过基线内部 `/webapi/create-image/comfyui`。

服务层 B 通过 `internal/platform/ssrf` 发起受保护 HTTP（不使用 `http.DefaultClient` /
`http.Get` / `http.Post`），不读取任意本地路径。HTTP/Connect 路由、`cmd/lobe-core`
装配与 UI/DB/异步任务仍不在本包范围（见 §12）。

基线来源：`/home/hardy/Workspace/LobeHub/lobehub`
（冻结基线 `e1535651fc60d23ce9a7b228a90ee39d54792797`，
`apps/server/src/services/comfyui/`）。

## 1. 模块结构

| 文件                                    | 职责                                                                                                            |
| --------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| `doc.go`                                | 包说明                                                                                                          |
| `errors.go`                             | `ComfyUIError` / `ConfigError` / `WorkflowError` 与基线 reason 常量                                             |
| `types.go`                              | `WorkflowBuildParams`、`WorkflowContext`、`ModelResolver`、`ComponentInfo`                                      |
| `constants.go`                          | 默认值、文件名前缀、workflow 默认值、负面提示词、组件节点映射                                                   |
| `model_registry.go`                     | `ModelConfig`、dtype、合并注册表、`ModelIDVariantMap`                                                           |
| `flux_model_registry.go`                | FLUX 模型条目（130 条，保留基线顺序）                                                                           |
| `sd_model_registry.go`                  | SD3/SD1/SDXL 模型条目（92 条，保留基线顺序）                                                                    |
| `system_components.go`                  | 系统组件注册表（39 条）、筛选、最优组件选择                                                                     |
| `prompt_tool_const.go`                  | 风格关键词、同义词、复合风格、形容词正则与辅助函数                                                              |
| `prompt_splitter.go`                    | FLUX 双 CLIP 提示词拆分                                                                                         |
| `static_model_lookup.go`                | 模型查询、变体排序、`ResolveModel`                                                                              |
| `weight_dtype.go`                       | `SelectOptimalWeightDtype`                                                                                      |
| `workflow_detector.go`                  | 模型 → architecture/variant/isSupported 检测                                                                    |
| `workflow_utils.go`                     | 输出文件名前缀计算                                                                                              |
| `component_info.go`                     | 组件展示名、目录、节点类型与系统组件判定                                                                        |
| `prompt_builder.go`                     | 等价 `@saintno/comfyui-sdk` 的 `PromptBuilder` 与 graph 结构                                                    |
| `seed.go`                               | 31 位种子生成（`MaxSeed = 2^31-1`）                                                                             |
| `workflow_registry.go`                  | variant /architecture → builder 路由表                                                                          |
| `workflow_builder_service.go`           | `WorkflowBuilderService` 路由（对应基线 core 层）                                                               |
| `workflows_simple_sd.go`                | `BuildSimpleSDWorkflow`（SD1/SDXL/SD3 inclclip / 自定义 SD）                                                    |
| `workflows_sd35.go`                     | `BuildSD35Workflow`（Triple / Dual / T5-only 编码器）                                                           |
| `workflows_flux_dev.go`                 | `BuildFluxDevWorkflow`（14 节点，FluxGuidance + SamplerCustomAdvanced）                                         |
| `workflows_flux_schnell.go`             | `BuildFluxSchnellWorkflow`（8 节点，KSampler）                                                                  |
| `workflows_flux_kontext.go`             | `BuildFluxKontextWorkflow`（t2i /i2i，GetImageSize 动态尺寸）                                                   |
| `workflows_flux_common.go`              | FLUX 公共组件解析与 loader 节点构造                                                                             |
| `auth_service.go`                       | `AuthService`：none/basic/bearer/custom、Basic/token headers、`MergeHeaders`、凭据脱敏                          |
| `cache_manager.go`                      | `TTLCacheManager`：TTL + 可选 LRU 容量、并发安全、`CacheGet`/`CacheGetContext`                                  |
| `http_transport.go`                     | `NormalizeBaseURL` 与 SSRF 安全 `requestExecutor`（逐跳重定向 / 跨源脱敏 / 大小上限 / 超时）                    |
| `connection_service.go`                 | `ConnectionService`：GET `/system_stats`、5 分钟验证 TTL、状态 /invalidate                                      |
| `error_handler.go` / `error_helpers.go` | `ErrorHandler`：错误分类、ComfyUI 响应体 / 节点错误 / 历史错误解析、内容策略、缺文件指引、脱敏                  |
| `client.go`                             | `Client`：baseURL 规范化、各 ComfyUI 端点、缓存、上传、view/protected fetch、裸 `FetchAPI`                      |
| `client_workflow.go`                    | `Client.ExecuteWorkflow`：POST `/prompt` → 轮询 `/history/{id}` → 输出节点映射 / 进度 / 超时 / 取消             |
| `model_resolver_service.go`             | `ModelResolverService`：模型文件解析、static registry 合并、组件 / VAE 探测、60s 缓存                           |
| `image_codec.go`                        | `DecodeImageInfo` / `ResizeImage`（标准库 PNG/JPEG/GIF、双线性缩放）                                            |
| `image_resizer.go`                      | `ImageResizer`：FLUX/SD1/SD3/SDXL 尺寸 / 比例 / 32px step 规则                                                  |
| `image_service.go`                      | `ImageService`：端到端生成服务（校验→连接→解析→参考图→workflow→queue/poll→输出读取 / 尺寸 / 格式 /usage/ 错误） |
| `*_test.go`                             | 离线单测、集成测试与基线 golden 对比                                                                            |
| `testdata/baseline_graphs.json`         | 基线 TS builder 生成的真实 graph 快照（11 个场景）                                                              |
| `testdata/baseline_prompt_split.json`   | 基线 TS `splitPromptForDualCLIP` 输出快照（17 条提示词）                                                        |

## 2. 导出 API

### 2.1 配置与注册表

```go
var ComfyUIDefaults ComfyUIDefaultsConfig
var FluxModelConfig, SDModelConfig ModelFilenameConfig
var WorkflowDefaults WorkflowDefaultsConfig
const DefaultNegativePrompt string
var SupportedModelFormats []string
var CustomSDConfig CustomSDModelConfig
var ComponentNodeMappings map[string]ComponentNodeMapping

type ModelConfig struct {
    Variant          string
    ModelFamily      string
    Priority         int
    RecommendedDtype RecommendedDtype
}
var FluxModelRegistry, SDModelRegistry, ModelRegistry map[string]ModelConfig
var ModelIDVariantMap map[string]string

type ComponentConfig struct {
    CompatibleVariants []string
    ControlnetType     string
    ModelFamily        string
    Priority           int
    Type               string
}
var SystemComponents map[string]ComponentConfig
func GetAllComponentsWithNames(filter *ComponentFilter) []ComponentWithName
func GetOptimalComponent(componentType, modelFamily string) (string, error)
```

### 2.2 模型与组件工具

```go
func GetModelConfig(modelName string, options *ModelLookupOptions) *ModelConfig
func GetModelsByVariant(variant string) []string
func GetAllModelNames() []string
func ResolveModel(modelName string) *ModelConfig
func SelectOptimalWeightDtype(modelName string) string

func DetectModelType(modelID string) WorkflowDetectionResult
func (WorkflowDetector) DetectModelType(modelID string) WorkflowDetectionResult
func GetWorkflowFilenamePrefix(workflowName, variant string) string

func GetComponentDisplayName(componentType string) string
func GetComponentFolderPath(componentType string) string
func GetComponentInfo(fileName string) *ComponentInfo
func IsSystemComponent(fileName string) bool

func GetAllStyleKeywords() []string
func GetCompoundStyles() []string
func NormalizeStyleTerm(term string) string
func IsStyleAdjective(word string) bool
func ExtractStyleAdjectives(words []string) []string
func SplitPromptForDualCLIP(prompt string) DualCLIPPrompt
```

### 2.3 Graph 与 PromptBuilder

```go
type NodeMeta struct{ Title string }
type Node struct {
    Meta      NodeMeta       // json:"_meta"
    ClassType string         // json:"class_type"
    Inputs    map[string]any // json:"inputs"
}
type Graph map[string]*Node
func (g Graph) Clone() Graph
func MarshalGraph(graph Graph) ([]byte, error)
func ParseGraph(data []byte) (Graph, error)

func NewPromptBuilder(graph Graph, inputKeys, outputKeys []string) *PromptBuilder
func (b *PromptBuilder) SetInputNode(inputKey, path string) *PromptBuilder
func (b *PromptBuilder) AppendInputNode(inputKey string, paths ...string) *PromptBuilder
func (b *PromptBuilder) SetOutputNode(outputKey, nodeID string) *PromptBuilder
func (b *PromptBuilder) OutputNode(outputKey string) (string, bool)
func (b *PromptBuilder) OutputNodes() map[string]string
func (b *PromptBuilder) InputPaths(inputKey string) ([]string, bool)
func (b *PromptBuilder) BypassNodes() []string
func (b *PromptBuilder) Input(key string, value any) *PromptBuilder
func (b *PromptBuilder) InputRaw(path string, value any) *PromptBuilder
func (b *PromptBuilder) Bypass(nodeIDs ...string) *PromptBuilder
func (b *PromptBuilder) Reinstate(nodeIDs ...string) *PromptBuilder
func (b *PromptBuilder) Clone() *PromptBuilder
func (b *PromptBuilder) Workflow() Graph
func (b *PromptBuilder) Build() (Graph, error)
func (b *PromptBuilder) MustBuild() Graph
func (b *PromptBuilder) Err() error
func (b *PromptBuilder) MarshalJSON() ([]byte, error)
```

`Node` 的 JSON 形状与 `@saintno/comfyui-sdk` `PromptBuilder(...).workflow`
一致：`_meta.title`、`class_type`、`inputs`；连线为 `["<node-id>", <output>]`。
`Build` / `MarshalJSON` 输出深拷贝，调用方不可回写 builder 内部状态。

### 2.4 工作流构建

```go
type ModelResolver interface {
    GetOptimalComponent(componentType, modelFamily string) (string, error)
    GetAvailableVAEFiles() ([]string, error)
}

type WorkflowContext struct {
    ModelResolver ModelResolver
    Variant       string
    SeedGenerator func() int64
}

type WorkflowBuilder func(modelFileName string, params *WorkflowBuildParams, ctx *WorkflowContext) (*PromptBuilder, error)

func BuildSimpleSDWorkflow(...)
func BuildSD35Workflow(...)
func BuildFluxDevWorkflow(...)
func BuildFluxSchnellWorkflow(...)
func BuildFluxKontextWorkflow(...)
func GetWorkflowBuilder(architecture Architecture, variant string) WorkflowBuilder

type WorkflowBuilderService struct { ... }
func NewWorkflowBuilderService(ctx WorkflowContext) *WorkflowBuilderService
func (s *WorkflowBuilderService) BuildWorkflow(
    modelID string,
    detectionResult WorkflowDetectionResult,
    modelFileName string,
    params *WorkflowBuildParams,
) (*PromptBuilder, error)
```

`WorkflowBuildParams` 覆盖：
`prompt`、`negativePrompt`、`model`、`cfg`、`cfgScale`（`cfg` 为空时回退）、
`steps`、`width`、`height`、`seed`、`imageUrl`、`imageUrls`、`inputImage`、
`strength`、`denoise`、`samplerName`、`scheduler`、`aspectRatio`。
所有可选数值使用指针：未设置时 graph 中省略该键，等价于 JavaScript
`undefined` 经 `JSON.stringify` 丢弃（`TestPromptBuilderGraphShapeMatchesSDK`、
`TestBaselineGraphGolden` 覆盖）。

### 2.5 服务层 B 导出 API

#### 错误与认证

```go
type ComfyUIError struct { Name, Message, Reason string; Details map[string]any; Cause error }
type ConfigError struct{ ... }
type WorkflowError struct{ ... }
type ServicesError struct{ ... }
type UtilsError struct{ ... }
type ModelResolverError struct{ ... }

func AsConfigError(err error) (*ConfigError, bool)
func AsWorkflowError(err error) (*WorkflowError, bool)
func AsServicesError(err error) (*ServicesError, bool)
func AsUtilsError(err error) (*UtilsError, bool)
func AsModelResolverError(err error) (*ModelResolverError, bool)

type AuthType string // none / basic / bearer / custom
type AuthOptions struct {
    APIKey, BaseURL, Password, Username string
    AuthType AuthType
    CustomHeaders map[string]string
}
type AuthCredentials struct {
    Type, Username string
    Password, Token string
    Headers map[string]string
}
type AuthService struct{ ... }

func NewAuthService(options AuthOptions) (*AuthService, error)
func BasicAuthHeader(username, password string) string
func (s *AuthService) GetCredentials() *AuthCredentials
func (s *AuthService) GetAuthHeaders() map[string]string
func (s *AuthService) MergeHeaders(extra map[string]string) map[string]string
func (s *AuthService) ApplyToHTTPHeader(dst http.Header)
func (s *AuthService) RedactText(text string) string
func (s *AuthService) RedactBytes(data []byte) []byte
```

#### 缓存、缩放与编码

```go
type TTLCacheManager struct{ ... }
type CacheOption func(*TTLCacheManager)

func NewTTLCacheManager(ttl time.Duration, options ...CacheOption) *TTLCacheManager
func WithCacheClock(now func() time.Time) CacheOption
func WithCacheMaxEntries(max int) CacheOption
func (c *TTLCacheManager) Get(key string, fetcher func() (any, error)) (any, error)
func (c *TTLCacheManager) GetContext(
    ctx context.Context,
    key string,
    fetcher func(context.Context) (any, error),
) (any, error)
func (c *TTLCacheManager) Invalidate(key string)
func (c *TTLCacheManager) InvalidateAll()
func (c *TTLCacheManager) Size() int
func (c *TTLCacheManager) Has(key string) bool
func (c *TTLCacheManager) IsValid(key string) bool
func CacheGet[T any](cache *TTLCacheManager, key string, fetcher func() (T, error)) (T, error)
func CacheGetContext[T any](
    cache *TTLCacheManager,
    ctx context.Context,
    key string,
    fetcher func(context.Context) (T, error),
) (T, error)

type ImageResizeLimits struct {
    Max, Min, Optimal, Step int
    RatioMin, RatioMax float64
    HasRatio bool
}
type ResizeResult struct { Width, Height int; NeedsResize bool }
type ImageResizer struct{ ... }

func NewImageResizer() *ImageResizer
func (r *ImageResizer) GetModelLimits(architecture Architecture) (ImageResizeLimits, bool)
func (r *ImageResizer) CalculateTargetDimensions(
    width, height int,
    architecture Architecture,
) (ResizeResult, error)
func CalculateTargetDimensions(width, height int, architecture Architecture) (ResizeResult, error)

type DecodedImageInfo struct { Width, Height int; Format, MimeType string }
func DecodeImageInfo(data []byte) (DecodedImageInfo, error)
func ResizeImage(data []byte, width, height int) ([]byte, error)
```

#### 连接、错误处理器与 Client

```go
type ConnectionStatus struct {
    IsValidated bool
    LastValidationTime *time.Time
    TimeUntilExpiry *time.Duration
}
type ConnectionServiceOptions struct {
    ValidationTTL time.Duration
    Now func() time.Time
    SSRFClient *ssrf.Client
    HTTPClient *http.Client
    RequestTimeout time.Duration
    MaxResponseBytes int64
    MaxRedirects int
}
type ConnectionService struct{ ... }

func NewConnectionService(options ...ConnectionServiceOptions) *ConnectionService
func (s *ConnectionService) IsValidated() bool
func (s *ConnectionService) MarkAsValidated()
func (s *ConnectionService) Invalidate()
func (s *ConnectionService) GetStatus() ConnectionStatus
func (s *ConnectionService) ValidateConnection(
    ctx context.Context,
    baseURL string,
    authHeaders ...map[string]string,
) (bool, error)

type RuntimeErrorType string
const (
    RuntimeErrorTypeComfyUIBizError                RuntimeErrorType = "ComfyUIBizError"
    RuntimeErrorTypeComfyUIServiceUnavailable      RuntimeErrorType = "ComfyUIServiceUnavailable"
    RuntimeErrorTypeComfyUIEmptyResult             RuntimeErrorType = "ComfyUIEmptyResult"
    RuntimeErrorTypeComfyUIUploadFailed            RuntimeErrorType = "ComfyUIUploadFailed"
    RuntimeErrorTypeComfyUIWorkflowError           RuntimeErrorType = "ComfyUIWorkflowError"
    RuntimeErrorTypeComfyUIModelError              RuntimeErrorType = "ComfyUIModelError"
    RuntimeErrorTypeInvalidComfyUIArgs             RuntimeErrorType = "InvalidComfyUIArgs"
    RuntimeErrorTypeInvalidProviderAPIKey          RuntimeErrorType = "InvalidProviderAPIKey"
    RuntimeErrorTypePermissionDenied               RuntimeErrorType = "PermissionDenied"
    RuntimeErrorTypeModelNotFound                  RuntimeErrorType = "ModelNotFound"
    RuntimeErrorTypeProviderContentPolicyViolation RuntimeErrorType = "ProviderContentPolicyViolation"
)
type ComfyUIErrorInfo struct {
    Code string
    Details map[string]any
    Message string
    MissingFileName, MissingFileType string
    Status int
    Type, UserGuidance string
    ContentPolicy bool
    NodeErrors map[string]NodeErrorInfo
    NodeID, NodeType string
    ExceptionType, ExceptionMessage string
    Traceback []string
    OriginalErrorType, OriginalReason, Timestamp string
}
type NodeErrorInfo struct { ClassType string; Errors []NodeValidationFailure }
type NodeValidationFailure struct {
    Type, Message, Details string
    ExtraInfo map[string]any
}
type ParsedError struct { Error ComfyUIErrorInfo; ErrorType RuntimeErrorType }
type RuntimeError struct {
    ErrorType RuntimeErrorType
    Provider string
    ErrorInfo *ComfyUIErrorInfo
    Cause error
}
type ErrorHandler struct{ ... }

func NewErrorHandler(secrets ...string) *ErrorHandler
func (h *ErrorHandler) WithSecrets(secrets ...string) *ErrorHandler
func (h *ErrorHandler) HandleError(err error) *RuntimeError
func (h *ErrorHandler) ParseResponse(status int, statusText string, body []byte, secrets ...string) *RuntimeError
func (h *ErrorHandler) ParsePromptError(status int, body []byte, secrets ...string) *RuntimeError
func (h *ErrorHandler) ParseImageError(status int, body []byte, secrets ...string) *RuntimeError
func (h *ErrorHandler) ParsePayload(payload any, secrets ...string) *RuntimeError
func (h *ErrorHandler) ParseHistoryEntry(entry map[string]any) *RuntimeError
func CleanErrorMessage(message string) string
func ExtractMissingFileInfo(message string) (fileName, fileType string, ok bool)
func GenerateUserGuidance(fileName, fileType string) string

type ClientOptions struct {
    Auth AuthOptions
    AuthService *AuthService
    BaseURL string
    SSRFClient *ssrf.Client
    HTTPClient *http.Client
    RequestTimeout, CacheTTL time.Duration
    MaxResponseBytes int64
    MaxRedirects int
    PollInterval, PollTimeout time.Duration
    ClientID string
    Now func() time.Time
    ErrorHandler *ErrorHandler
}
type Client struct{ ... }

func NewClient(options ClientOptions) (*Client, error)
func NormalizeBaseURL(raw string) (string, error)
func (c *Client) BaseURL() string
func (c *Client) ClientID() string
func (c *Client) ResolveURL(route string) string
func (c *Client) GetAuthService() *AuthService
func (c *Client) GetConnectionService() *ConnectionService
func (c *Client) GetAuthHeaders() map[string]string
func (c *Client) GetConnectionStatus() ConnectionStatus
func (c *Client) ValidateConnection(ctx context.Context) (bool, error)
func (c *Client) FetchAPI(ctx context.Context, route string, options *FetchOptions) (*FetchResponse, error)
func (c *Client) PollStatus(ctx context.Context) (map[string]any, error)
func (c *Client) GetQueue(ctx context.Context) (*QueueResponse, error)
func (c *Client) GetSystemStats(ctx context.Context) (map[string]any, error)
func (c *Client) GetNodeDefs(ctx context.Context, nodeName string) (map[string]any, error)
func (c *Client) GetCheckpoints(ctx context.Context) ([]string, error)
func (c *Client) GetLoras(ctx context.Context) ([]string, error)
func (c *Client) GetSamplerInfo(ctx context.Context) (*SamplerInfo, error)
func (c *Client) QueuePrompt(
    ctx context.Context,
    workflow Graph,
    options ...QueuePromptOptions,
) (*PromptResponse, error)
func (c *Client) UploadImage(
    ctx context.Context,
    data []byte,
    fileName string,
    options *UploadImageOptions,
) (*UploadImageResult, error)
func (c *Client) GetPathImage(info ImageOutput) string
func (c *Client) FetchImage(ctx context.Context, info ImageOutput) ([]byte, string, error)
func (c *Client) FetchProtected(ctx context.Context, rawURL string, maxBytes int64) ([]byte, string, error)
func (c *Client) GetHistory(ctx context.Context, promptID string) (*HistoryEntry, error)
func (c *Client) GetHistories(ctx context.Context, maxItems int) (map[string]*HistoryEntry, error)
func (c *Client) ExecuteWorkflow(
    ctx context.Context,
    workflow *PromptBuilder,
    onProgress ProgressCallback,
) (*WorkflowResult, error)
```

Client 相关数据结构：`FetchOptions`、`FetchResponse`、`UploadImageOptions`、
`UploadImageResult`、`SamplerInfo`、`QueueResponse`、`PromptResponse`、
`QueuePromptOptions`、`ImageOutput`、`HistoryEntry`、`HistoryStatus`、
`ProgressInfo`、`ProgressCallback`、`WorkflowResult`。

#### ModelResolverService 与 ImageService

```go
type ModelValidationResult struct { ActualFileName string; Exists bool }
type ModelResolverOptions struct { CacheTTL time.Duration; Now func() time.Time }
type ModelResolverService struct{ ... }

func NewModelResolverService(client *Client, options ...ModelResolverOptions) *ModelResolverService
func (s *ModelResolverService) ResolveModelFileName(ctx context.Context, modelID string) (string, error)
func (s *ModelResolverService) GetAvailableModelFiles(ctx context.Context) ([]string, error)
func (s *ModelResolverService) GetAvailableVAEFiles() ([]string, error)
func (s *ModelResolverService) GetAvailableVAEFilesContext(ctx context.Context) ([]string, error)
func (s *ModelResolverService) GetAvailableComponentFiles(
    ctx context.Context,
    loaderNode, inputKey string,
) ([]string, error)
func (s *ModelResolverService) GetOptimalComponent(componentType, modelFamily string) (string, error)
func (s *ModelResolverService) GetOptimalComponentContext(
    ctx context.Context,
    componentType, modelFamily string,
) (string, error)
func (s *ModelResolverService) ValidateModel(
    ctx context.Context,
    modelID string,
) (*ModelValidationResult, error)

type CreateImagePayload struct {
    Model string
    Params WorkflowBuildParams
}
type ImageLayer struct { ImageURL string }
type ModelUsage struct {
    InputCharacters, InputTextTokens, OutputImageTokens, TotalTokens *int64
    Cost *float64
}
type ImageUsage struct { PromptID string; OutputCount int }
type CreateImageResponse struct {
    ImageURL string
    Width, Height int
    ModelUsage *ModelUsage
    Layers []ImageLayer
    ImageData []byte
    MimeType, Format, PromptID string
    Usage *ImageUsage
}
type ImageClient interface{ ... }
type ImageModelResolver interface{ ... }
type ImageWorkflowBuilder interface{ ... }
type ImageServiceOptions struct {
    ErrorHandler *ErrorHandler
    MaxReferenceBytes, MaxOutputBytes int64
    Now func() time.Time
    IDGenerator func() string
    OnProgress func(ProgressInfo)
}
type ImageService struct{ ... }

func NewImageService(
    client ImageClient,
    resolver ImageModelResolver,
    builder ImageWorkflowBuilder,
    options ...ImageServiceOptions,
) *ImageService
func (s *ImageService) CreateImage(
    ctx context.Context,
    payload CreateImagePayload,
) (*CreateImageResponse, error)
```

## 3. 配置源与条目数

以下数据由脚本从基线 TS 源逐条抽取并做字段级比对（全部一致）：

| 数据                                          | 基线来源                            | 条目数                                                                                 |
| --------------------------------------------- | ----------------------------------- | -------------------------------------------------------------------------------------- |
| `FluxModelRegistry`                           | `config/fluxModelRegistry.ts:7-841` | 130（dev 67 / schnell 26 / krea 19 / kontext 18）                                      |
| `SDModelRegistry`                             | `config/sdModelRegistry.ts:7-506`   | 92（sd15-t2i 38 / sdxl-t2i 35 / sdxl-i2i 12 / sd35 4 / custom-sd 2 / sd35-inclclip 1） |
| `ModelRegistry`                               | `config/modelRegistry.ts:19-23`     | 222（FLUX + SD，无重复键）                                                             |
| `ModelIDVariantMap`                           | `config/modelRegistry.ts:29-45`     | 11                                                                                     |
| `SystemComponents`                            | `config/systemComponents.ts:47-340` | 39（lora 23 / vae 6 / t5 5 / controlnet 3 / clip 2）                                   |
| `StyleKeywords`                               | `config/promptToolConst.ts:11-380`  | 8 类 / 352 个关键词                                                                    |
| `StyleSynonyms`                               | `config/promptToolConst.ts:401-444` | 22 组                                                                                  |
| `CompoundStyles`                              | `config/promptToolConst.ts:447-518` | 69                                                                                     |
| `StyleAdjectivePatterns`                      | `config/promptToolConst.ts:540-569` | 8 组正则                                                                               |
| `WorkflowDefaultType` / `VariantTypeOverride` | `utils/workflowUtils.ts:10-37`      | 5 / 10                                                                                 |

`ModelRegistry` 与 `GetAllModelNames` / `GetModelsByVariant` / `ResolveModel`
保留基线对象插入顺序（FLUX 在前、SD 在后）；同优先级排序稳定。

## 4. 工作流图映射与基线对照

| 能力              | 基线                                                                  | 本包                          | 节点 / 连线要点                                                                                                                                                                                                                                                                                                                                     |
| ----------------- | --------------------------------------------------------------------- | ----------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Simple SD t2i/i2i | `workflows/simple-sd.ts:80-271`                                       | `workflows_simple_sd.go`      | `1` CheckpointLoaderSimple → `2/3` CLIPTextEncode → `5` KSampler → `6` VAEDecode → `7` SaveImage；t2i 用 `4` EmptyLatentImage，i2i 用 `8` LoadImage + `9` VAEEncode；外部 VAE 为 `VAE_LOADER`（`VAELoader`），否则 `["1",2]`；SD3 不挂外部 VAE；自定义 SD 优先 `custom_sd_vae_lobe.safetensors`                                                     |
| SD3.5             | `workflows/sd35.ts:67-225`                                            | `workflows_sd35.go`           | `2` 按可用编码器为 `TripleCLIPLoader` / `DualCLIPLoader` / `CLIPLoader(type=t5)`；`5` EmptySD3LatentImage；`12` ModelSamplingSD3(shift=3) → KSampler `6`；`7` VAEDecode → `8` SaveImage；无编码器抛 `MISSING_ENCODER`                                                                                                                               |
| FLUX Dev / Krea   | `workflows/flux-dev.ts:20-231`                                        | `workflows_flux_dev.go`       | `1` DualCLIPLoader(t5+clip) → `2` UNETLoader(weight\_dtype) → `3` VAELoader；`4` ModelSamplingFlux(0.5/1.15)；`5` CLIPTextEncodeFlux (拆分的 clip\_l/t5xxl) → `6` FluxGuidance；`7` EmptySD3LatentImage；`8` KSamplerSelect → `9` BasicScheduler；`10` SamplerCustomAdvanced ← `13` RandomNoise + `14` BasicGuider；`11` VAEDecode → `12` SaveImage |
| FLUX Schnell      | `workflows/flux-schnell.ts:20-167`                                    | `workflows_flux_schnell.go`   | `1` DualCLIPLoader、`2` UNETLoader、`3` VAELoader、`4` CLIPTextEncodeFlux、`5` EmptySD3LatentImage、`6` KSampler（positive/negative 都连 `4`）、`7` VAEDecode、`8` SaveImage                                                                                                                                                                        |
| FLUX Kontext      | `workflows/flux-kontext.ts:20-306`                                    | `workflows_flux_kontext.go`   | t2i：`4` ModelSamplingFlux + `7` EmptySD3LatentImage；i2i：`img_load`(LoadImage) → `img_size`(GetImageSize) → `img_encode`(VAEEncode)，`4` 的 width/height 连 `img_size` 0/1，`10` latent\_image 连 `img_encode`；`8` KSamplerSelect(euler)、`9` BasicScheduler(simple)、`13` RandomNoise、`14` BasicGuider、`11` VAEDecode、`12` SaveImage         |
| 变体 / 架构路由   | `config/workflowRegistry.ts:22-68`                                    | `workflow_registry.go`        | variant 优先（`dev/schnell/kontext/krea/sd35/sd35-inclclip/sd15-t2i/sdxl-t2i/sdxl-i2i/custom-sd`），否则 architecture 默认（FLUX→Dev、SD3→SD35、SD1/SDXL→SimpleSD）                                                                                                                                                                                 |
| 构建服务          | `core/workflowBuilderService.ts:31-79`                                | `workflow_builder_service.go` | 不支持模型 / 无 builder 抛 `WorkflowError`（`UNSUPPORTED_MODEL`）；将 detection variant 写入 context 影响输出文件名前缀                                                                                                                                                                                                                             |
| PromptBuilder     | `@saintno/comfyui-sdk@0.2.53` `PromptBuilder`（`build/index.esm.js`） | `prompt_builder.go`           | 图克隆、`setInputNode`/`setOutputNode`、路径写入、`undefined` 省略、link 数组、JSON 序列化                                                                                                                                                                                                                                                          |
| 检测              | `utils/workflowDetector.ts:19-59`                                     | `workflow_detector.go`        | 剥离一次 `comfyui/`；自定义 SD 硬编码 SDXL/custom-sd；其他走 `ResolveModel`                                                                                                                                                                                                                                                                         |
| 文件名前缀        | `utils/workflowUtils.ts:46-71`                                        | `workflow_utils.go`           | variant override → workflow 默认 → FLUX/SD 前缀 → Unknown                                                                                                                                                                                                                                                                                           |
| 组件解析          | `utils/componentInfo.ts:18-85`                                        | `component_info.go`           | displayName、folderPath、nodeType、system 判定                                                                                                                                                                                                                                                                                                      |
| 模型查询          | `utils/staticModelLookup.ts:28-128`                                   | `static_model_lookup.go`      | 精确、忽略大小写、ID→variant、后缀回退（均保持插入顺序）                                                                                                                                                                                                                                                                                            |
| 权重类型          | `utils/weightDType.ts:11-16`                                          | `weight_dtype.go`             | 已知模型取 `recommendedDtype`，否则 `default`                                                                                                                                                                                                                                                                                                       |
| Prompt 拆分       | `utils/promptSplitter.ts:12-131`                                      | `prompt_splitter.go`          | 复合风格优先 → 关键词 / 同义词 → 形容词 → 去重；无风格回退原 prompt                                                                                                                                                                                                                                                                                 |

### 与基线的等价性验证

- **Graph golden**：`testdata/baseline_graphs.json` 由基线 TS builder
  在 Bun 中通过真实 `@saintno/comfyui-sdk` `PromptBuilder` 生成（11 个场景：
  SimpleSD SDXL t2i/i2i、SD3 inclclip、自定义 SD、SD35 triple/dual、
  Flux Dev 默认与 fp8、Flux Schnell、Flux Kontext t2i/i2i）。
  `TestBaselineGraphGolden` 将 Go 输出 JSON 解析后逐节点 / 字段深比较，全部一致。
- **Prompt splitter golden**：`testdata/baseline_prompt_split.json` 由基线 TS
  `splitPromptForDualCLIP` 生成 17 条边界提示词；`TestPromptSplitterMatchesBaseline`
  逐条比较 `clipLPrompt` / `t5xxlPrompt`，全部一致。
- **注册表 / 工具**：开发期用 Bun 直接运行基线 `WorkflowDetector`、
  `selectOptimalWeightDtype`、`getWorkflowFilenamePrefix`、`componentInfo`、
  `staticModelLookup`（覆盖全部 222 个模型名、11 个模型 ID、全部组件与前缀组合），
  与 Go 输出逐项比对一致。

## 5. 测试覆盖

- `config_test.go`：常量数值、注册表条目数与字段、dtype/family/ 优先级约束、
  组件筛选与 `getOptimalComponent`（含 `ConfigError`）、风格常量。
- `utils_test.go`：prompt 拆分、workflow 检测（含全部注册模型路由）、
  `ComponentInfo`、模型查询 / 解析、`SelectOptimalWeightDtype`、文件名前缀、
  错误传播、返回副本隔离。
- `prompt_builder_test.go`：graph/JSON 形状、`_meta`/`class_type`/`inputs`/
  link 数组、`undefined` 省略语义、未知 key 报错、路径映射、clone/bypass、
  构建隔离与 `MarshalJSON`。
- `workflows_test.go`：五个 builder 的逐节点断言；t2i/i2i、`imageUrls`、
  `inputImage` 兼容、自定义 / 外部 / 内置 VAE、SD35 三种编码器与缺失错误、
  FLUX token 拆分与 weight\_dtype、Kontext 动态尺寸、Seed 生成与显式 0。
- `workflow_builder_service_test.go`：全模型路由、architecture 回退、
  `UNSUPPORTED_MODEL` 错误、variant 文件名前缀。
- `integration_test.go`：默认 / 边界参数、`cfgScale` 别名与优先级、
  `aspectRatio` 不注入、`negativePrompt` 行为、全部 222 个注册模型逐一构建、
  seed 范围 / 唯一性、Flux Dev 序列化形状。
- `workflow_golden_test.go` / `prompt_splitter_golden_test.go`：基线 TS
  输出 golden 对比。

## 6. 与基线的已知差异 / 设计说明

1. **错误消息参数顺序**：基线 `workflowBuilderService.ts:56-66` 将
   `WorkflowError.Reasons.UNSUPPORTED_MODEL` 作为第一个构造参数（`message`）、
   描述字符串作为第二个（`reason`）。Go 侧暴露正确的
   `Message="Unsupported model architecture: ..."` 与
   `Reason="UNSUPPORTED_MODEL"`，不复制该缺陷。
2. **种子随机源**：基线用 `Date.now()` 初始化 Xoroshiro128+；Go 用
   `math/rand/v2` PCG 生成 `[0, 2^31-1]` 范围内的唯一种子。范围与唯一性契约一致；
   `WorkflowContext.SeedGenerator` 可注入以实现确定性测试。
3. **`negativePrompt`**：基线 SimpleSD/SD35 忽略入参并始终使用
   `DEFAULT_NEGATIVE_PROMPT`；Go 保留字段接收但行为保持一致。
4. **`aspectRatio`**：基线 workflow builder 不做宽高转换；Go 接受字段但不注入 graph。
5. **`cfgScale`**：基线 `types/index.ts` 的 `WorkflowBuildParams` 声明 `cfgScale`，
   而 workflow builder 实际读取 `cfg`；Go 两者都接受，`cfg` 优先。
6. **`denoise` / `strength`**：SimpleSD i2i 基线读取 `strength`；Kontext t2i
   强制 `denoise = 1`、i2i 使用 `strength`；均按基线保留。
7. **`WorkflowContext`**：图构建阶段不访问 ComfyUI HTTP client，因此
   `WorkflowContext` 只暴露 `ModelResolver`、`Variant`、`SeedGenerator`。
8. **空组件名**：基线用 `undefined` 表示未解析到组件，JSON 自动省略；Go 用空字符串
   表示未解析，写图时省略对应字段，序列化结果与基线一致。
9. **JSON 对象键顺序**：Go `encoding/json` 对 map 键排序；ComfyUI 只按语义解析 JSON，
   golden 测试以解析后的结构深比较。

## 7. 服务层 B：基线对照与调用流

### 7.1 逐文件基线对照

| 能力                      | 基线 file:line                                                                                                 | Go 实现                                                                                                                                                  |
| ------------------------- | -------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 认证                      | `apps/server/src/services/comfyui/core/comfyUIAuthService.ts:1-145`                                            | `auth_service.go`（`AuthService`、`AuthOptions`、`AuthCredentials`、`BasicAuthHeader`、`MergeHeaders`）                                                  |
| HTTP Client               | `apps/server/src/services/comfyui/core/comfyUIClientService.ts:1-357`                                          | `client.go`、`http_transport.go`（`baseURL` 规范化、端点、headers/body、超时 / 取消、重定向上限与跨源脱敏、响应大小上限、注入 transport）                |
| 工作流执行                | `@saintno/comfyui-sdk@0.2.53` `build/index.esm.js` 中的 `ComfyApi` + `CallWrapper`                             | `client_workflow.go`（POST `/prompt`、GET `/history/{id}`、`/queue`、状态 / 错误 / 输出映射）                                                            |
| 连接判断                  | `apps/server/src/services/comfyui/core/comfyUIConnectionService.ts:1-139`                                      | `connection_service.go`（`ConnectionService`、GET `/system_stats`、5 分钟 TTL、`Invalidate`/`GetStatus`）                                                |
| 错误归一化                | `apps/server/src/services/comfyui/core/errorHandlerService.ts:1-536`                                           | `error_handler.go`、`error_helpers.go`（`ErrorHandler`、`RuntimeError`、`ComfyUIErrorInfo`、`ParsePromptError`、`ParseImageError`、`ParseHistoryEntry`） |
| 错误类型 / 消息清洗       | `packages/model-runtime/src/utils/comfyuiErrorParser.ts:1-292`、`apps/server/src/services/comfyui/errors/*.ts` | `errors.go`、`error_handler.go`（`ServicesError`/`UtilsError`/`ModelResolverError`、`CleanErrorMessage`、缺失文件指引）                                  |
| 图片服务                  | `apps/server/src/services/comfyui/core/imageService.ts:1-274`                                                  | `image_service.go`、`image_codec.go`（端到端生成、参考图抓取 / 缩放 / 上传、输出图读取 / 尺寸 / 格式、`ModelUsage`/`ImageUsage`）                        |
| 模型解析                  | `apps/server/src/services/comfyui/core/modelResolverService.ts:1-290`                                          | `model_resolver_service.go`（`ModelResolverService`、static lookup/registry 合并、服务器探测、60s 缓存）                                                 |
| WorkflowBuilder 对接      | `apps/server/src/services/comfyui/core/workflowBuilderService.ts:1-79`                                         | `workflow_builder_service.go`（保留 A 的路由 API，由 `ModelResolverService` 实现 `ModelResolver` 端口）                                                  |
| TTL 缓存                  | `apps/server/src/services/comfyui/utils/cacheManager.ts:1-92`                                                  | `cache_manager.go`（`TTLCacheManager`，兼容基线 TTL 语义并增加可选 LRU 与 mutex）                                                                        |
| 图片缩放                  | `apps/server/src/services/comfyui/utils/imageResizer.ts:1-173`                                                 | `image_resizer.go`、`image_codec.go`（`ImageResizer`、标准库编解码、双线性缩放）                                                                         |
| 图片 Runtime 入口 | `packages/model-runtime/src/providers/comfyui/index.ts:15-145` | 接线 C：`internal/domain/model/app/image_override_comfyui.go`（`ImageGenerator` 的 `comfyui` 分支调用 `ImageService.CreateImage`，见 §11）                                      |

### 7.2 `ImageService.CreateImage` 调用流

1. 校验 `model`（`payload.Model`，为空时回退 `params.Model`）与 `prompt`（非空）；
   复制 `params` 并深拷贝 `imageUrls` 切片，不修改调用方入参。
2. `Client.ValidateConnection` → `ConnectionService` 经 SSRF 安全 HTTP 请求
   `GET /system_stats`，成功后缓存 5 分钟。
3. `ModelResolverService.ValidateModel`：
   - 归一变体 ID（`ModelIDVariantMap`）并按 `GetModelsByVariant` 优先级匹配服务器 checkpoint；
   - custom SD 强制 `CustomSDConfig.ModelFilename` 并要求服务器存在；
   - 直接 registry 文件名（`ModelRegistry[cleanID]`）直接接受；
   - 其他文件名格式必须出现在 `/object_info/CheckpointLoaderSimple` 的 checkpoint 列表；
   - 未找到返回 `ModelResolverError`（`MODEL_NOT_FOUND`，含 `expectedFiles`/`modelId`/`variant`）。
4. `DetectModelType(modelFileName)` → `WorkflowDetectionResult{Architecture, Variant, IsSupported}`。
5. 参考图处理 `processImageFetch`：
   - 读取 `imageUrl`（否则 `imageUrls[0]`）；`data:` 走内存 base64 解码；不含
     `://` 的字符串视为已存在的 ComfyUI 文件名，不抓取也不上传；HTTP (S) 经
     `Client.FetchProtected`（SSRF 校验 + 20 MiB 默认上限 + 不转发 ComfyUI 凭据）；
     `file://` 等非 http (s) 协议被 SSRF 拒绝，不读本地路径。
   - `DecodeImageInfo` 读取原始宽高；仅在 `params.Width`/`Height` 未设置时回填原始尺寸。
   - 按检测 architecture 调用 `ImageResizer.CalculateTargetDimensions`；需要缩放时
     `ResizeImage` 转为 PNG。
   - 文件名 `LobeChat_img2img_<unix_ms>_<4 位随机>.png`，`Client.UploadImage` →
     `POST /upload/image`（multipart：`image`/`subfolder`/`overwrite`）；成功后把
     `params.ImageURL` 与 `params.ImageURLs[0]` 替换为服务器返回的 `name`。
6. `WorkflowBuilderService.BuildWorkflow` 基于检测结果调用 A 的 builder registry，
   返回 `PromptBuilder`；不支持模型返回 `ServicesError MODEL_NOT_FOUND`。
7. `Client.ExecuteWorkflow`：
   - `POST /prompt` 发送 `{client_id, prompt: graph}`，解析 `prompt_id`；
     非 2xx 或 200 响应含 `error`/`node_errors` 时经 `ErrorHandler.ParsePromptError` 映射。
   - 轮询 `GET /history/{prompt_id}`（默认间隔 500ms、总超时 5m，可配置并受
     `ctx` 取消 / 截止时间约束）；`/history` 404 / 空对象视为仍在排队；非 2xx 立即失败。
   - `status.status_str == "error"` 或 `status.messages` 中 `execution_error` /
     `execution_interrupted` 经 `ErrorHandler.ParseHistoryEntry` 解析为 `RuntimeError`。
   - `status.completed == true` 时按 `PromptBuilder.OutputNodes` 的节点顺序映射
     `WorkflowResult.Outputs`/`Raw`，并展平 `images` 数组到 `WorkflowResult.Images`。
8. 取首张输出图：`GetPathImage` 生成 `/view?filename=...&type=...&subfolder=...` URL；
   `FetchImage` 携带 ComfyUI auth 并经 SSRF 下载输出字节；`DecodeImageInfo` 读取
   宽高 / 格式 / MIME。
9. 返回 `CreateImageResponse`：`ImageURL`、`Width`、`Height`、`ImageData`、`MimeType`、
   `Format`、`PromptID`、`Usage{PromptID, OutputCount}`；`ModelUsage` 保持 `nil`
   （ComfyUI 无 token / 费用回报，与基线一致）。
10. 任一步骤错误统一经 `ErrorHandler.HandleError` 转为 `RuntimeError`（保留
    `Provider="comfyui"`、`ErrorType`、状态码、结构化 details 与脱敏后的 cause）。

### 7.3 错误映射表

#### 内部错误 → `RuntimeErrorType`

| 错误来源                            | reason                                                                                                                                                            | RuntimeErrorType             |
| ----------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------- |
| `ConfigError`                       | 任意                                                                                                                                                              | `ComfyUIBizError`            |
| `WorkflowError`                     | `INVALID_CONFIG` / `INVALID_PARAMS`                                                                                                                               | `ComfyUIWorkflowError`       |
| `WorkflowError`                     | `MISSING_COMPONENT` / `MISSING_ENCODER`                                                                                                                           | `ComfyUIModelError`          |
| `WorkflowError`                     | `UNSUPPORTED_MODEL`                                                                                                                                               | `ModelNotFound`              |
| `ServicesError`                     | `INVALID_ARGS` / `INVALID_CONFIG`                                                                                                                                 | `InvalidComfyUIArgs`         |
| `ServicesError`                     | `INVALID_AUTH` / `CONNECTION_FAILED`                                                                                                                              | `InvalidProviderAPIKey`      |
| `ServicesError`                     | `EXECUTION_FAILED` / `WORKFLOW_BUILD_FAILED`                                                                                                                      | `ComfyUIWorkflowError`       |
| `ServicesError`                     | `MODEL_NOT_FOUND` / `MODEL_VALIDATION_FAILED`                                                                                                                     | `ModelNotFound`              |
| `ServicesError`                     | `UPLOAD_FAILED` / `EMPTY_RESULT` / `IMAGE_FETCH_FAILED` / `IMAGE_TOO_LARGE` / `UNSUPPORTED_PROTOCOL` / `RESPONSE_TOO_LARGE` / `INVALID_RESPONSE` / `SSRF_BLOCKED` | `ComfyUIBizError`            |
| `ServicesError`                     | `TIMEOUT`（native 扩展）                                                                                                                                          | `ComfyUIServiceUnavailable`  |
| `ServicesError`                     | `details.errorType` 为已知字符串                                                                                                                                  | 直接采用该值（基线覆盖语义） |
| `UtilsError` / `ModelResolverError` | `CONNECTION_ERROR` / `SERVICE_UNAVAILABLE`                                                                                                                        | `ComfyUIServiceUnavailable`  |
| `UtilsError` / `ModelResolverError` | `INVALID_API_KEY`                                                                                                                                                 | `InvalidProviderAPIKey`      |
| `UtilsError` / `ModelResolverError` | `MODEL_NOT_FOUND`                                                                                                                                                 | `ModelNotFound`              |
| `UtilsError` / `ModelResolverError` | `NO_BUILDER_FOUND` / `ROUTING_FAILED`                                                                                                                             | `ComfyUIWorkflowError`       |
| `UtilsError` / `ModelResolverError` | `PERMISSION_DENIED`                                                                                                                                               | `PermissionDenied`           |
| `UtilsError` / `ModelResolverError` | 其他（含 `DETECTION_FAILED` / `INVALID_MODEL_FORMAT`）                                                                                                            | `ComfyUIBizError`            |

#### ComfyUI HTTP 状态码与响应体

| 输入                                                                                                                                                                                                                                          | 解析 / 映射                                                                                                                                                                                     |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| HTTP `400` / `401` / `404`                                                                                                                                                                                                                    | `InvalidProviderAPIKey`（`ErrorInfo.Status` 保留状态码）                                                                                                                                        |
| HTTP `403`                                                                                                                                                                                                                                    | `PermissionDenied`                                                                                                                                                                              |
| HTTP `>=500`                                                                                                                                                                                                                                  | `ComfyUIServiceUnavailable`                                                                                                                                                                     |
| HTTP 2xx 但非 JSON                                                                                                                                                                                                                            | `InvalidProviderAPIKey`，消息 `Service is not ComfyUI - received non-JSON response`，`Type="SyntaxError"`，并附带 baseURL 排查指引                                                              |
| `exception_message`（顶层）                                                                                                                                                                                                                   | 最高优先级消息来源                                                                                                                                                                              |
| `error.exception_message` / `error.error` / `message` / `error.message` / `data.message` / `body.message` / `body.error.message` / `response.data.message` / `response.data.error.message` / `response.text` / `response.body` / `statusText` | 按基线优先级抽取错误消息；均为空时回退首个节点错误消息或 `Unknown error occurred`                                                                                                               |
| `error: {type, message, details, extra_info}`                                                                                                                                                                                                 | `ErrorInfo.Type`、`Details["errorType"]`、`Details["errorDetails"]`、`Details["extraInfo"]`                                                                                                     |
| `error.type == "prompt_outputs_failed_validation"` 或非空 `node_errors`                                                                                                                                                                       | 默认 `ComfyUIWorkflowError`；消息 / 详情含模型文件名（`.safetensors`/`.ckpt`/`.pt`/`.pth`/`ckpt_name`）时 `ModelNotFound`                                                                       |
| `node_errors{nodeId: {class_type, errors:[{type,message,details,extra_info}]}}`                                                                                                                                                               | 解析到 `ComfyUIErrorInfo.NodeErrors` 与 `Details["nodeErrors"]`；设置 `NodeID`/`NodeType`；主消息缺失时使用首个节点错误消息                                                                     |
| `status.messages` 中 `["execution_error", {...}]`                                                                                                                                                                                             | 抽取 `exception_message`/`exception_type`/`node_id`/`node_type`/`traceback` 到 `Exception*`、`Node*`、`Details["execution"]`；消息优先 `exception_message`，带节点信息时 `ComfyUIWorkflowError` |
| `["execution_interrupted", {...}]` / `status_str="interrupted"`                                                                                                                                                                               | `ComfyUIWorkflowError`，消息 `ComfyUI workflow execution was interrupted`                                                                                                                       |
| 网络类错误（`fetch failed`、`ECONNREFUSED`/`ENOTFOUND`/`ETIMEDOUT`、`connection refused`、`i/o timeout`、`context deadline exceeded`、`url.Error`、`net.Error`）                                                                              | `ComfyUIServiceUnavailable`                                                                                                                                                                     |
| SDK 自定义错误名 / 模式（`CallWrapperError`、`WentMissingError`、`sdk error:`、`execution interrupted` 等）                                                                                                                                   | 保持 `ComfyUIBizError`（先于 workflow/model 启发式）                                                                                                                                            |
| 模型缺失（`model not found`、`checkpoint not found`、`ckpt_name`、`safetensors`、`.ckpt`/`.pt`/`.pth`、`MODEL_NOT_FOUND`、提取到缺失文件）                                                                                                    | `ModelNotFound`；设置 `MissingFileName`、`MissingFileType`（`SystemComponents` 命中为 `component`，否则 `model`）与 `UserGuidance`                                                              |
| 内容策略（`content policy`、`content_policy`、`content_filter`、`policy violation`、`safety filter`、`nsfw`、`inappropriate content`、`prohibited content`、`moderation`）                                                                    | `ProviderContentPolicyViolation` + `ContentPolicy=true`（401/403 仍保留鉴权 / 权限分类）                                                                                                        |
| `ParsePromptError` / `ParseImageError`                                                                                                                                                                                                        | 复用 `ParseResponse`，分别作为 `/prompt` 与 `/view` 错误入口                                                                                                                                    |
| `ParseHistoryEntry`                                                                                                                                                                                                                           | 直接解析 `/history/{prompt_id}` 的 `status.messages`；成功 / 未完成返回 `nil`                                                                                                                   |

#### 脱敏

- `AuthService` 的 Basic password/Basic `Authorization` 值、Bearer token/`Authorization`
  值、Custom header 值加入 `ErrorHandler` 的 secret 列表；`RedactText`/`RedactBytes`
  以及 `ErrorHandler.WithSecrets` 把首尾匹配的敏感值替换为 `[REDACTED]`。
- `Authorization: <value>`、`x-api-key`/`api_key`/`token`/`secret` 的 `key=value` 或
  `key: "value"` 形式在解析消息与 `Details` 时额外脱敏。
- `AuthService`/`AuthCredentials` 的 `String()`/`GoString()` 不输出凭据；校验错误消息
  只描述缺失字段，不包含传入的 password/API key。
- `RuntimeError.Cause` 通过 `sanitizedCauseError` 保留错误链（`errors.Is`/`errors.As` 可用），
  但其 `Error()` 文本已脱敏，且错误路径不写 auth headers。

## 8. 安全、缓存、超时与 SSRF 策略

### 8.1 SSRF 与 HTTP 传输

- `Client`、`ConnectionService`、`ImageService` 的网络请求统一经 `http_transport.go`
  的 `requestExecutor`；默认通过 `internal/platform/ssrf` 的 `ssrf.New` 构建（环境变量
  `SSRF_ALLOW_PRIVATE_IP_ADDRESS` / `SSRF_ALLOW_IP_ADDRESS_LIST` /
  `SSRF_DENY_IP_ADDRESS_LIST` 与 TS 基线一致）。可通过 `ClientOptions.SSRFClient`
  或 `HTTPClient` 注入自定义实现（测试使用 loopback allowlist 或自定义 transport）。
- 不直接调用 `http.DefaultClient`、`http.Get`、`http.Post`；默认 transport 由
  `ssrf.Client.HTTPClient()` 提供（连接固定到校验后的 IP、禁用环境代理、dial 时再次校验）。
- `NormalizeBaseURL` 拒绝非 `http`/`https`、缺 host、URL userinfo、query/fragment 及
  控制字符；`Client` 未显式传 `BaseURL` 时依次回退 `COMFYUI_DEFAULT_URL` 与
  `ComfyUIDefaults.BaseURL`。
- 默认每个请求 30s（`DefaultRequestTimeout`，对应基线 `ConnectionTimeoutMs`）；
  调用方 `context.Context` 的取消与更早截止时间始终优先。
- 响应体大小：`DefaultMaxResponseBytes = 64 MiB`（可经 `MaxResponseBytes` 覆盖），
  用 `LimitReader(limit+1)` 实际截断，不信任 `Content-Length`；reference image 默认
  20 MiB（`DefaultMaxReferenceImageBytes`），超出分别映射 `RESPONSE_TOO_LARGE` /
  `IMAGE_TOO_LARGE`。

### 8.2 重定向安全策略（`comfyuiClient.redirect.test` 语义）

- `requestExecutor` 将底层 `http.Client.CheckRedirect` 设为 `http.ErrUseLastResponse`
  并手动跟随重定向，每一跳先经 `ssrf.Client.ValidateURL` 校验（初始 URL 与所有
  `Location` hop）。
- 默认最多跟随 5 次重定向（`DefaultMaxRedirects`，可配置）；超过即返回
  `comfyui request stopped after N redirects`，不请求目标地址。
- 重定向方法语义对齐浏览器 fetch：`303` 转 `GET`（`HEAD` 除外）、`301`/`302` 的
  `POST` 转 `GET`、`307`/`308` 保留方法与 body；转为无 body 请求时移除
  `Content-Type`/`Content-Length`。
- 跨 origin（scheme/hostname/port 任一变化）重定向仅保留允许的安全头
  （`Accept`、`Accept-Language`、`Content-Type`、`Range`、`User-Agent`），
  `Authorization` 及自定义 `X-API-Key` 等敏感头全部剥离；同 origin 重定向保留凭据。
- 指向 `169.254.169.254`、loopback、RFC1918、link-local 等地址的重定向 hop 被
  `ssrf.Client.ValidateURL` 拦截，返回包含 `SSRF blocked` 且 `errors.Is(err, ssrf.ErrBlocked)`
  的错误，且不发出目标请求。

### 8.3 缓存与超时

| 对象                                                  | 默认 TTL / 超时                                                        | 说明                                                                                  |
| ----------------------------------------------------- | ---------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| `Client` `checkpoints` / `loras` / `nodeDefs` 缓存    | 60s（`DefaultCacheTTL`）                                               | `TTLCacheManager`；时间戳在 fetcher 开始前取得，错误不缓存                            |
| `ModelResolverService` 模型文件名缓存（`model:<id>`） | 60s（可配置 `ModelResolverOptions.CacheTTL`）                          | 缓存 “解析结果”，包括未找到（空字符串），与基线一致                                   |
| `ConnectionService` 验证状态                          | 5m（`DefaultConnectionValidationTTL`）                                 | 精确 TTL 仍有效，超过 TTL 后 `IsValidated` 清除；并发调用不共享 in-flight（基线语义） |
| 单请求超时                                            | 30s（`DefaultRequestTimeout`）                                         | `context.WithTimeout` 包裹；覆盖请求与响应体读取                                      |
| Workflow 轮询                                         | 500ms 间隔（`DefaultPollInterval`）/ 5m 总超时（`DefaultPollTimeout`） | 可由 `ClientOptions` 覆盖；受调用方 ctx 截止时间 / 取消约束                           |
| 失败                                                  | 首张输出图读取、模型解析、连接校验失败                                 | 不缓存失败结果；解析空结果沿用 `EMPTY_RESULT` 错误映射                                |

`TTLCacheManager` 额外提供 mutex 并发保护与可选 LRU（`WithCacheMaxEntries`）：
命中时刷新 LRU 顺序，超容量时淘汰最久未使用的未过期条目；`Has` 反映键存在性
（无论是否过期），`IsValid` 反映未过期状态，均与基线语义一致。

### 8.4 本地路径安全与凭据

- `ImageService` 的参考图输入仅支持 HTTP (S) URL（经 SSRF）、`data:` 内存解码或
  ComfyUI 文件名；不调用 `os.ReadFile`/`os.Open`/`ioutil.ReadFile`，`file://` 与
  绝对本地路径不会被读取。
- 输出图片经 ComfyUI `/view` 端点下载，不经本地文件系统；`ImageData` 保存在内存响应中。
- `AuthService` 校验 Basic 需要 username+password、Bearer 需要 `apiKey`、
  Custom 需要非空 headers；自定义 header 值拒绝 CR/LF/NUL 注入。header 读取返回副本，
  `MergeHeaders` 中认证头大小写不敏感优先于调用方额外头，避免覆盖凭据。

## 9. 测试覆盖

### 9.1 服务层 B

- `auth_service_test.go`：none/unknown、basic/bearer/custom、Basic header、
  `MergeHeaders`、`ApplyToHTTPHeader`、输入副本隔离、各类校验错误、凭据脱敏与
  `String`/`GoString` 不泄漏。
- `cache_manager_test.go`：TTL 命中 / 过期边界（严格 `<`）、错误不缓存、
  `Has`/`IsValid`/`Invalidate`/`InvalidateAll`、零 / 负 TTL、LRU 淘汰与访问刷新、
  并发读写 / 失效、泛型 `CacheGet`/`CacheGetContext` 及取消。
- `image_resizer_test.go`：FLUX/SD1/SD3/SDXL 范围内不缩放、超限 / 过小缩放、
  精确边界、FLUX 32px step、比例保持、未知架构 / 非法尺寸错误；`image_codec` 的
  PNG/JPEG/GIF 解码、尺寸读取、缩放与损坏数据错误。
- `connection_service_test.go`：初始状态、GET `/system_stats` 与 headers、
  5m 缓存 / 过期、HTTP 错误 / 非法 JSON/null/ 标量 / 网络错误、SSRF 地址拒绝、
  `MarkAsValidated`/`Invalidate`/`GetStatus`、并发不共享 in-flight。
- `error_handler_test.go`：全部内部错误 reason 映射、`details.errorType` 覆盖、
  cause 链保留、preformatted/nil/string/map payload、状态码映射、消息提取优先级、
  `node_errors` 与模型 / 组件缺失指引、历史 `execution_error`/interrupted、
  非 JSON 2xx/502、网络 / SDK/workflow/model 启发式、内容策略、脱敏、
  `CleanErrorMessage`、`ParseImageError`。
- `model_resolver_service_test.go`：变体优先级、priority 回退、直接 registry
  文件名、服务器文件格式检查、custom SD 固定文件名、`ValidateModel` 错误详情、
  60s 解析缓存、VAE / 组件文件边界、`GetOptimalComponent` 优先级 / 缺失与
  在 `WorkflowBuilderService` 中的真实接线。
- `client_test.go`：`NormalizeBaseURL`、默认值与错误构造、all read endpoints
  （`PollStatus`/`GetQueue`/`GetSystemStats`/`GetNodeDefs`/`GetCheckpoints`/
  `GetLoras`/`GetSamplerInfo`）、缓存 TTL、`QueuePrompt` 请求 body/headers/
  `front`/`number`、`GetHistory`/`GetHistories`、multipart `UploadImage`
  （成功 / 选项 / 401 / 畸形 / 缺字段 / 空数据）、`GetPathImage`/`FetchImage`、裸
  `FetchAPI`、畸形响应。
- `client_workflow_test.go`：`ExecuteWorkflow` 轮询到完成、输出节点优先顺序与
  `Outputs`/`Raw`/`Images` 映射、进度回调、`execution_error`/interrupted、
  轮询超时（`context.DeadlineExceeded`）、父 context 取消、队列失败、缺失
  `prompt_id`、历史 500 快速失败、nil workflow 与 `PromptBuilder` 构建错误。
- `client_security_test.go`：每种端点的 SSRF 地址拒绝、到元数据地址重定向拦截、
  重定向次数上限、跨 origin 剥离 Authorization / 自定义 header 而保留安全头、
  同 origin 保留 auth、请求超时与取消、响应大小上限（精确值成功 / 超限失败）、
  错误脱敏、`FetchProtected` 的 SSRF / 重定向 / 404 / 超限 / 空 body / 不转发凭据。
- `image_service_test.go`：基于真实 `Client` + `ModelResolverService` +
  `WorkflowBuilderService` + `httptest` 的端到端 harness：t2i 成功（输出图像
  尺寸 / 格式 / MIME/URL/PromptID/Usage、进度回调）、参考图抓取 + FLUX 缩放 + 上传、
  已有 ComfyUI 文件名、data URI、多 `imageUrls` 保留、轮询超时、执行失败、
  空结果、输出图读取 / 非法图 / 大小上限、连接失败、模型未找到、不支持模型类型、
  builder 缺编码器错误、上传失败、参数校验、SSRF/`file://` 本地路径拒绝。

### 9.2 核心 A 回归

既有 A 测试全部保留并通过：`config_test.go`、`utils_test.go`、
`prompt_builder_test.go`、`workflows_test.go`、`workflow_builder_service_test.go`、
`integration_test.go`、`workflow_golden_test.go`、`prompt_splitter_golden_test.go`。

全部测试均为离线 `httptest`/loopback 或注入 transport，不使用 skip、不访问外网，
并有超时配置防止挂起。

## 10. 与基线的已知差异（服务层 B）

1. **WebSocket → HTTP 轮询**：基线 `ClientService.executeWorkflow` 通过
   `@saintno/comfyui-sdk` 的 WebSocket 事件 + 轮询兜底执行工作流；Go 版通过
   `POST /prompt` + `GET /history/{id}` 轮询，支持进度回调（来自 history 状态），
   不提供实时 preview / 事件流 / 自动重连。队列、完成、失败、中断与取消语义保持一致。
2. **输出图读取与响应扩展**：基线的 `ImageService.createImage` 只返回
   `{imageUrl}`；Go 版额外经 `/view` 读取输出字节并返回 `ImageData`、`MimeType`、
   `Format`、`Width`、`Height`、`PromptID`、`Usage`。`ModelUsage` 仍为 nil（ComfyUI
   无 token / 费用回报）。
3. **图片编解码与缩放**：基线用 `sharp`（libvips）读取元数据 / 缩放，支持更多格式并
   使用 Lanczos3；Go 版仅使用标准库 PNG/JPEG/GIF 与双线性插值，不新增依赖。
   需要缩放但格式非标准库可解码时返回 `IMAGE_FETCH_FAILED`。
4. **参考图 data URI 与上限**：Go 版支持 `data:...;base64,` 内存解码，并设置默认
   20 MiB 单图上限；基线将不含 `://` 的字符串都视为 ComfyUI 文件名（包括 data URI）。
   普通 ComfyUI 文件名行为保持一致。
5. **URL 与安全加固**：`NormalizeBaseURL` 去除尾部斜杠并拒绝 userinfo/query/fragment；
   `/view` query 使用 `url.QueryEscape` 而非基线原始插值；默认启用响应体 64 MiB 上限；
   自定义 header 拒绝 CR/LF/NUL；这些是 native 安全加固，对常规输入结果与基线一致。
6. **错误映射增强**：基线将所有 400 错误（含 `/prompt` validation）统一映射为
   `InvalidProviderAPIKey`，且未解析 `node_errors`/`execution_error`；Go 版对
   `prompt_outputs_failed_validation`/ 非空 `node_errors` 映射为
   `ComfyUIWorkflowError`（消息含模型文件时为 `ModelNotFound`），并新增内容策略
   （`ProviderContentPolicyViolation`）分类。其余状态码、reason 映射与消息优先级
   对齐基线。
7. **上传非 2xx 分类**：基线 SDK 捕获上传失败并统一抛 `UPLOAD_FAILED`；Go 版保留
   服务端状态码分类（401→`InvalidProviderAPIKey`、403→`PermissionDenied`、
   5xx→`ComfyUIServiceUnavailable`），并解析响应体。
8. **参数校验**：Go `CreateImage` 要求 `model` 非空与 `prompt` 去空白后非空；
   基线 core 层不校验（由上层 router 校验 prompt）。`ImageResizer` 对未知架构或
   `<=0` 尺寸返回明确误差，而不是基线的 NaN/Infinity。
9. **轮询超时默认值**：Go 默认 5 分钟总超时并可配置；基线 SDK 由 WebSocket 连接
   生命周期决定，没有固定的 history 轮询总超时。
10. **`WorkflowContext`**：保持 A 的纯图构建上下文（`ModelResolver`/`Variant`/
    `SeedGenerator`），不把 HTTP Client 放进 builder；执行阶段由 `Client` 负责。

## 11. 接线 C（LOBE-674）：ImageGenerator dispatch

`internal/domain/model/app/image_override_comfyui.go` 在
`dispatchImageOverride` 中注册 `comfyui` 分支，先于 adapter/protocol 门禁执行；
`ImageGenerator` 已移除 `imageOverrideGapProviders`（没有剩余图像 override 缺口），
`comfyui` 不再返回 `ErrorKindImageUnsupported`。

### 11.1 调用流与并发策略

`createComfyUIImage` → `resolveCredentialValues` → 自定义头/SSRF 校验 →
`comfyui.NewClient`（透传 `g.ssrfClient`、`g.httpClient`、`g.maxResponseBytes`、
`g.polling.InitialInterval`、带全部秘密的 `ErrorHandler`）→
`NewModelResolverService` → `NewWorkflowBuilderService` → `NewImageService` →
`ImageService.CreateImage`，直接调用 B 层而非基线内部
`/webapi/create-image/comfyui`。每次请求构造独立服务（无共享可变状态，天然并发安全）；
代价是每请求执行一次 `GET /system_stats` 与 `/object_info`，B 的 5 分钟连接缓存 /
60 秒模型解析缓存仅在该请求内有效。后续可按规范化配置 + 凭证指纹实现有界客户端缓存
（当前未实现）。

B 层为接线 C 增加的最小扩展：`ClientOptions.ExtraHeaders`（`FetchAPI` 在 auth 之后
应用，`/system_stats` 经 `ConnectionService.validateConnection` 同样透传；
`FetchProtected` 不携带，避免向参考图主机泄漏凭据）与
`http_transport.go` 中请求上下文取消从 `do()` 的 `defer` 改为响应 body `Close` 时触发
（修复大响应体在 `do()` 返回后被 `context.Canceled` 截断）。

### 11.2 凭证 / baseURL 解析

`model.Credential` 新增 `AuthType`、`Username`、`Password`、`CustomHeaders`；
`resolveCredentialValues` 从解密后的 keyVaults 读取 `authType`、`username`、
`password`、`customHeaders`（仅接受 `map[string]any` 中的字符串值），
inline `Credentials` 逐字段覆盖（非空字符串 / 非空 map）。其余 provider 解析语义不变。

baseURL 优先级：manifest model override → keyVaults/inline `BaseURL` →
`COMFYUI_DEFAULT_URL` → manifest `default_base_url`（`http://localhost:8188`）→
`ComfyUIDefaults.BaseURL`；经 `comfyui.NormalizeBaseURL` 与 `g.ssrfClient.ValidateURL`
校验后使用。

| authType | 必填 | 发出的头 |
| --- | --- | --- |
| `none`/空/未知 | — | 无 |
| `basic` | `username` + `password` | `Authorization: Basic base64(user:password)` |
| `bearer` | `apiKey` | `Authorization: Bearer <apiKey>` |
| `custom` | 非空 `customHeaders` | 自定义头（大小写/CRLF/NUL 校验；≤64 个、≤16 KiB） |

缺失 basic/bearer 凭据 → `credentials_missing`（`ErrorType=invalid_api_key`）；
custom 头为空/非法/超限 → `invalid_input`。`ComfyUIAuthHeaders` 暴露与基线
`getAuthHeaders()` 等价的纯解析（无网络 I/O），供下载返回的 `/view` URL 使用。
`ExtraHeaders`（校验同其他 override）与 `traceparent` 在 auth 之后应用于
`/system_stats`、`/prompt`、`/history`、`/view` 与上传；参考图下载不携带。

### 11.3 参数 / 响应映射

`ImageParams` → `comfyui.WorkflowBuildParams`：`Prompt`、`NegativePrompt`
（接收；基线 SD builder 忽略）、`Width`/`Height`、`Steps`、`CFG`、`Seed`、
`Strength`、`ImageURL`/`ImageURLs`（首张有效参考图经 B 抓取/缩放/上传并替换为
ComfyUI 文件名）、`SamplerName`、`Scheduler`、`AspectRatio`（接收但不注入，与基线
builder 一致），以及仅 B 支持的 `cfgScale`/`denoise`/`inputImage`（经
`Params.Extra`）。`Model` 原样作为 `CreateImagePayload.Model`（B 去除一次
`comfyui/` 前缀）；`RequestModel`/`ModelIDMapping` 不应用（基线 ComfyUI 无
modelIdMapping）。`Size`/`Quality`/`OutputFormat`/`N`/`ResponseFormat`/
`InputFidelity` 等未映射字段按基线忽略。参考图 20 MiB / 输出与响应 64 MiB 默认沿用
`g.limits` 与 `g.maxResponseBytes`；取消/超时贯穿 B 传输与轮询循环。

响应映射：`CreateImageResponse.ImageURL` 取 B 的 `{baseURL}/view?...`；若 B 只有
`ImageData` 无 URL 则转为受 `maxResponseBytes` 限制的 data URI；
`Width`/`Height` 取解码后的输出尺寸；`ModelUsage`/`Layers` 按 B 值转换（ComfyUI
通常为 nil/空）；B 的内部 `PromptID`/`Usage` 不在基线 `CreateImageResponse` 形状内。

### 11.4 错误映射

| `comfyui.RuntimeErrorType` | `app.ErrorKind` | `providers.ErrorType` |
| --- | --- | --- |
| `InvalidProviderAPIKey`（有 status） | `upstream_http` | `invalid_api_key` |
| `PermissionDenied`（有 status） | `upstream_http` | `permission_denied` |
| `ModelNotFound` / `ComfyUIModelError` | `upstream_biz` | `model_not_found` |
| `InvalidComfyUIArgs` | `invalid_input` | `provider_biz_error` |
| `ProviderContentPolicyViolation` | `upstream_biz` | `provider_content_policy_violation` |
| `ComfyUIServiceUnavailable`（网络） | `upstream_network` | `provider_network_error` |
| `ComfyUIServiceUnavailable`（HTTP ≥500） | `upstream_http` | `provider_biz_error` |
| `ComfyUIWorkflowError` / `ComfyUIUploadFailed` / `ComfyUIBizError`（HTTP） | `upstream_http` | `provider_biz_error` |
| `EMPTY_RESULT` / `IMAGE_TOO_LARGE` / `RESPONSE_TOO_LARGE` / 输出图 `INVALID_RESPONSE` | `image_response_invalid` | `provider_biz_error` |
| 其余 `ComfyUIBizError`/工作流/上传错误 | `upstream_biz` | `provider_biz_error` |
| 参考图直连 URL 被 SSRF 拒绝 | `image_reference_blocked` | `provider_biz_error` |
| baseURL/重定向被 SSRF 拒绝 | `ssrf_blocked` | `provider_biz_error` |
| 参考图抓取/解码失败 | `image_reference_failed` | `provider_biz_error` |
| `context.Canceled`/`DeadlineExceeded` | `canceled` | — |

保留 `StatusCode`/`Code`/`Message`/`UpstreamType`（`error.type`）、`ProviderReason`
（精确 `ComfyUI…` 类型）与 `ReasonCode`（B 内部 reason，如 `EMPTY_RESULT`/
`MODEL_NOT_FOUND`），全部脱敏。取消/超时优先；其后为 SSRF/参考图分类；再按 B 类型。
基线行为说明：`ConnectionService` 对 `/system_stats` 非 2xx 统一产生
`CONNECTION_FAILED` → `InvalidProviderAPIKey`（403/500 亦然）；`/prompt`、
`/history`、`/view` 响应体走 `ParseResponse` 状态分类（403 → `PermissionDenied`，
5xx → `ComfyUIServiceUnavailable`）。API key、password、custom header 值、
Basic/Bearer 头值以及 baseURL/参考图 URL/host 均加入脱敏列表，错误消息、cause 与
`model.image.generate` span 均不泄漏；baseURL/参考图先于客户端构造做 SSRF 校验，
B 层对每跳请求/重定向再次校验。span 额外记录 `protocol=adapter`、`comfyui.auth_type`，
`traceparent` 传播到全部 ComfyUI 请求。

基线对照：`packages/model-runtime/src/providers/comfyui/index.ts:15-67,71-145`、
`packages/model-runtime/src/utils/comfyuiErrorParser.ts:1-292`、
`apps/server/src/routers/lambda/comfyui.ts:29-66`、
`apps/server/src/services/comfyui/core/imageService.ts:42-160`、
`packages/types/src/user/settings/keyVaults.ts:52-59`、
`apps/server/src/services/comfyui/core/comfyUIAuthService.ts:27-145`、
`apps/server/src/services/comfyui/core/comfyUIClientService.ts:98-199`。

### 11.5 测试

`internal/domain/model/app/image_override_comfyui*_test.go`（全部离线 `httptest`，
无 skip、带超时）：e2e t2i（`/system_stats`→`/object_info`→`/prompt`→
`/history` 轮询→`/view` 解码）、参数/Extra 映射、参考图抓取/上传（`imageUrl`/
`imageUrls`/已有文件名、多 `imageUrls`、上传不泄漏凭据/extra header）、
none/basic/bearer/custom/未知 auth、额外头、缺失/非法/超限凭据、keyVaults
basic/custom/baseURL 与 inline 覆盖、注入 `CredentialResolver`/`HTTPClient`/
`Tracer`/Polling、并发请求、错误映射（不可达/401/403/500/非 JSON/校验错误/
模型缺失/工作流/空输出/输出非法/输出超限/上传）、SSRF（私网 baseURL、私网参考图、
`file://`、重定向到 metadata）、取消/超时、错误与 span 脱敏、traceparent 与 span 属性、
`ComfyUIAuthHeaders` 与“无剩余 gap/未知 provider 仍为类型化错误”的回归。

## 12. 明确未做

以下职责**不在本任务范围**，未移植、未接线：

- **HTTP/Connect 路由 / API**：未新增 `webapi/create-image/comfyui` 等价路由、tRPC /
  ConnectRPC handler、proto / 生成代码或 auth middleware。
- **`cmd/lobe-core` 装配**：未把 `ImageGenerator` 的 `comfyui` 分支挂到可执行入口。
- **UI / DB / 异步任务**：未接入任何前端 UI、数据库表 / 仓储、generation 存储、
  async task 队列、计费或任务回执。
- **WebSocket 实时事件**：未实现 SDK 的 WebSocket preview/progress/reconnect；
  工作流执行使用 HTTP 轮询。
- **model-bank / i18n**：未新增参数 schema、模型清单或文案 key。
- **外部图片格式依赖**：未引入 `sharp`/libvips/WebP 解码库，也未改变 `go.mod`。

## 13. 验证命令

```bash
go test -timeout 300s -count=1 ./internal/domain/model/... ./internal/kernel/...
gofmt -l internal/domain/model/app/comfyui internal/domain/model/app
go vet ./internal/domain/model/... ./internal/kernel/...
golangci-lint run ./internal/domain/model/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
CGO_ENABLED=0 go build ./...
```

`golangci-lint` 覆盖仓库 `.golangci.yml` 的 depguard 规则；本包依赖标准库、
`internal/platform/ssrf` 与既有模块依赖，不新增 `go.mod` 条目。
