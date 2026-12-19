# ComfyUI 核心 A（`internal/domain/model/app/comfyui`）

本包是 Layer 2B 的 ComfyUI **纯配置 / 注册表 / 工作流图构建 / 工具** 切片。
它只依赖 Go 标准库与 `ModelResolver` 端口，不发起网络请求、不读写存储，
也不接线 `ImageGenerator` 或现有 image runtime。

基线来源：`/home/hardy/Workspace/LobeHub/lobehub`
（冻结基线 `e1535651fc60d23ce9a7b228a90ee39d54792797`，
`apps/server/src/services/comfyui/`）。

## 1. 模块结构

| 文件 | 职责 |
| --- | --- |
| `doc.go` | 包说明 |
| `errors.go` | `ComfyUIError` / `ConfigError` / `WorkflowError` 与基线 reason 常量 |
| `types.go` | `WorkflowBuildParams`、`WorkflowContext`、`ModelResolver`、`ComponentInfo` |
| `constants.go` | 默认值、文件名前缀、workflow 默认值、负面提示词、组件节点映射 |
| `model_registry.go` | `ModelConfig`、dtype、合并注册表、`ModelIDVariantMap` |
| `flux_model_registry.go` | FLUX 模型条目（130 条，保留基线顺序） |
| `sd_model_registry.go` | SD3/SD1/SDXL 模型条目（92 条，保留基线顺序） |
| `system_components.go` | 系统组件注册表（39 条）、筛选、最优组件选择 |
| `prompt_tool_const.go` | 风格关键词、同义词、复合风格、形容词正则与辅助函数 |
| `prompt_splitter.go` | FLUX 双 CLIP 提示词拆分 |
| `static_model_lookup.go` | 模型查询、变体排序、`ResolveModel` |
| `weight_dtype.go` | `SelectOptimalWeightDtype` |
| `workflow_detector.go` | 模型 → architecture/variant/isSupported 检测 |
| `workflow_utils.go` | 输出文件名前缀计算 |
| `component_info.go` | 组件展示名、目录、节点类型与系统组件判定 |
| `prompt_builder.go` | 等价 `@saintno/comfyui-sdk` 的 `PromptBuilder` 与 graph 结构 |
| `seed.go` | 31 位种子生成（`MaxSeed = 2^31-1`） |
| `workflow_registry.go` | variant / architecture → builder 路由表 |
| `workflow_builder_service.go` | `WorkflowBuilderService` 路由（对应基线 core 层） |
| `workflows_simple_sd.go` | `BuildSimpleSDWorkflow`（SD1/SDXL/SD3 inclclip/自定义 SD） |
| `workflows_sd35.go` | `BuildSD35Workflow`（Triple / Dual / T5-only 编码器） |
| `workflows_flux_dev.go` | `BuildFluxDevWorkflow`（14 节点，FluxGuidance + SamplerCustomAdvanced） |
| `workflows_flux_schnell.go` | `BuildFluxSchnellWorkflow`（8 节点，KSampler） |
| `workflows_flux_kontext.go` | `BuildFluxKontextWorkflow`（t2i / i2i，GetImageSize 动态尺寸） |
| `workflows_flux_common.go` | FLUX 公共组件解析与 loader 节点构造 |
| `*_test.go` | 离线单测、集成测试与基线 golden 对比 |
| `testdata/baseline_graphs.json` | 基线 TS builder 生成的真实 graph 快照（11 个场景） |
| `testdata/baseline_prompt_split.json` | 基线 TS `splitPromptForDualCLIP` 输出快照（17 条提示词） |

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

## 3. 配置源与条目数

以下数据由脚本从基线 TS 源逐条抽取并做字段级比对（全部一致）：

| 数据 | 基线来源 | 条目数 |
| --- | --- | --- |
| `FluxModelRegistry` | `config/fluxModelRegistry.ts:7-841` | 130（dev 67 / schnell 26 / krea 19 / kontext 18） |
| `SDModelRegistry` | `config/sdModelRegistry.ts:7-506` | 92（sd15-t2i 38 / sdxl-t2i 35 / sdxl-i2i 12 / sd35 4 / custom-sd 2 / sd35-inclclip 1） |
| `ModelRegistry` | `config/modelRegistry.ts:19-23` | 222（FLUX + SD，无重复键） |
| `ModelIDVariantMap` | `config/modelRegistry.ts:29-45` | 11 |
| `SystemComponents` | `config/systemComponents.ts:47-340` | 39（lora 23 / vae 6 / t5 5 / controlnet 3 / clip 2） |
| `StyleKeywords` | `config/promptToolConst.ts:11-380` | 8 类 / 352 个关键词 |
| `StyleSynonyms` | `config/promptToolConst.ts:401-444` | 22 组 |
| `CompoundStyles` | `config/promptToolConst.ts:447-518` | 69 |
| `StyleAdjectivePatterns` | `config/promptToolConst.ts:540-569` | 8 组正则 |
| `WorkflowDefaultType` / `VariantTypeOverride` | `utils/workflowUtils.ts:10-37` | 5 / 10 |

`ModelRegistry` 与 `GetAllModelNames` / `GetModelsByVariant` / `ResolveModel`
保留基线对象插入顺序（FLUX 在前、SD 在后）；同优先级排序稳定。

## 4. 工作流图映射与基线对照

| 能力 | 基线 | 本包 | 节点/连线要点 |
| --- | --- | --- | --- |
| Simple SD t2i/i2i | `workflows/simple-sd.ts:80-271` | `workflows_simple_sd.go` | `1` CheckpointLoaderSimple → `2/3` CLIPTextEncode → `5` KSampler → `6` VAEDecode → `7` SaveImage；t2i 用 `4` EmptyLatentImage，i2i 用 `8` LoadImage + `9` VAEEncode；外部 VAE 为 `VAE_LOADER`（`VAELoader`），否则 `["1",2]`；SD3 不挂外部 VAE；自定义 SD 优先 `custom_sd_vae_lobe.safetensors` |
| SD3.5 | `workflows/sd35.ts:67-225` | `workflows_sd35.go` | `2` 按可用编码器为 `TripleCLIPLoader` / `DualCLIPLoader` / `CLIPLoader(type=t5)`；`5` EmptySD3LatentImage；`12` ModelSamplingSD3(shift=3) → KSampler `6`；`7` VAEDecode → `8` SaveImage；无编码器抛 `MISSING_ENCODER` |
| FLUX Dev / Krea | `workflows/flux-dev.ts:20-231` | `workflows_flux_dev.go` | `1` DualCLIPLoader(t5+clip) → `2` UNETLoader(weight_dtype) → `3` VAELoader；`4` ModelSamplingFlux(0.5/1.15)；`5` CLIPTextEncodeFlux(拆分的 clip_l/t5xxl) → `6` FluxGuidance；`7` EmptySD3LatentImage；`8` KSamplerSelect → `9` BasicScheduler；`10` SamplerCustomAdvanced ← `13` RandomNoise + `14` BasicGuider；`11` VAEDecode → `12` SaveImage |
| FLUX Schnell | `workflows/flux-schnell.ts:20-167` | `workflows_flux_schnell.go` | `1` DualCLIPLoader、`2` UNETLoader、`3` VAELoader、`4` CLIPTextEncodeFlux、`5` EmptySD3LatentImage、`6` KSampler（positive/negative 都连 `4`）、`7` VAEDecode、`8` SaveImage |
| FLUX Kontext | `workflows/flux-kontext.ts:20-306` | `workflows_flux_kontext.go` | t2i：`4` ModelSamplingFlux + `7` EmptySD3LatentImage；i2i：`img_load`(LoadImage) → `img_size`(GetImageSize) → `img_encode`(VAEEncode)，`4` 的 width/height 连 `img_size` 0/1，`10` latent_image 连 `img_encode`；`8` KSamplerSelect(euler)、`9` BasicScheduler(simple)、`13` RandomNoise、`14` BasicGuider、`11` VAEDecode、`12` SaveImage |
| 变体/架构路由 | `config/workflowRegistry.ts:22-68` | `workflow_registry.go` | variant 优先（`dev/schnell/kontext/krea/sd35/sd35-inclclip/sd15-t2i/sdxl-t2i/sdxl-i2i/custom-sd`），否则 architecture 默认（FLUX→Dev、SD3→SD35、SD1/SDXL→SimpleSD） |
| 构建服务 | `core/workflowBuilderService.ts:31-79` | `workflow_builder_service.go` | 不支持模型 / 无 builder 抛 `WorkflowError`（`UNSUPPORTED_MODEL`）；将 detection variant 写入 context 影响输出文件名前缀 |
| PromptBuilder | `@saintno/comfyui-sdk@0.2.53` `PromptBuilder`（`build/index.esm.js`） | `prompt_builder.go` | 图克隆、`setInputNode`/`setOutputNode`、路径写入、`undefined` 省略、link 数组、JSON 序列化 |
| 检测 | `utils/workflowDetector.ts:19-59` | `workflow_detector.go` | 剥离一次 `comfyui/`；自定义 SD 硬编码 SDXL/custom-sd；其他走 `ResolveModel` |
| 文件名前缀 | `utils/workflowUtils.ts:46-71` | `workflow_utils.go` | variant override → workflow 默认 → FLUX/SD 前缀 → Unknown |
| 组件解析 | `utils/componentInfo.ts:18-85` | `component_info.go` | displayName、folderPath、nodeType、system 判定 |
| 模型查询 | `utils/staticModelLookup.ts:28-128` | `static_model_lookup.go` | 精确、忽略大小写、ID→variant、后缀回退（均保持插入顺序） |
| 权重类型 | `utils/weightDType.ts:11-16` | `weight_dtype.go` | 已知模型取 `recommendedDtype`，否则 `default` |
| Prompt 拆分 | `utils/promptSplitter.ts:12-131` | `prompt_splitter.go` | 复合风格优先 → 关键词/同义词 → 形容词 → 去重；无风格回退原 prompt |

### 与基线的等价性验证

- **Graph golden**：`testdata/baseline_graphs.json` 由基线 TS builder
  在 Bun 中通过真实 `@saintno/comfyui-sdk` `PromptBuilder` 生成（11 个场景：
  SimpleSD SDXL t2i/i2i、SD3 inclclip、自定义 SD、SD35 triple/dual、
  Flux Dev 默认与 fp8、Flux Schnell、Flux Kontext t2i/i2i）。
  `TestBaselineGraphGolden` 将 Go 输出 JSON 解析后逐节点/字段深比较，全部一致。
- **Prompt splitter golden**：`testdata/baseline_prompt_split.json` 由基线 TS
  `splitPromptForDualCLIP` 生成 17 条边界提示词；`TestPromptSplitterMatchesBaseline`
  逐条比较 `clipLPrompt` / `t5xxlPrompt`，全部一致。
- **注册表/工具**：开发期用 Bun 直接运行基线 `WorkflowDetector`、
  `selectOptimalWeightDtype`、`getWorkflowFilenamePrefix`、`componentInfo`、
  `staticModelLookup`（覆盖全部 222 个模型名、11 个模型 ID、全部组件与前缀组合），
  与 Go 输出逐项比对一致。

## 5. 测试覆盖

- `config_test.go`：常量数值、注册表条目数与字段、dtype/family/优先级约束、
  组件筛选与 `getOptimalComponent`（含 `ConfigError`）、风格常量。
- `utils_test.go`：prompt 拆分、workflow 检测（含全部注册模型路由）、
  `ComponentInfo`、模型查询/解析、`SelectOptimalWeightDtype`、文件名前缀、
  错误传播、返回副本隔离。
- `prompt_builder_test.go`：graph/JSON 形状、`_meta`/`class_type`/`inputs`/
  link 数组、`undefined` 省略语义、未知 key 报错、路径映射、clone/bypass、
  构建隔离与 `MarshalJSON`。
- `workflows_test.go`：五个 builder 的逐节点断言；t2i/i2i、`imageUrls`、
  `inputImage` 兼容、自定义/外部/内置 VAE、SD35 三种编码器与缺失错误、
  FLUX token 拆分与 weight_dtype、Kontext 动态尺寸、Seed 生成与显式 0。
- `workflow_builder_service_test.go`：全模型路由、architecture 回退、
  `UNSUPPORTED_MODEL` 错误、variant 文件名前缀。
- `integration_test.go`：默认/边界参数、`cfgScale` 别名与优先级、
  `aspectRatio` 不注入、`negativePrompt` 行为、全部 222 个注册模型逐一构建、
  seed 范围/唯一性、Flux Dev 序列化形状。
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

## 7. 明确未包含

以下基线文件/职责**不在本任务范围**，未移植、未接线：

- `core/comfyUIAuthService.ts`（认证）
- `core/comfyUIClientService.ts`（HTTP/WebSocket 客户端、连接、上传、执行队列）
- `core/comfyUIConnectionService.ts`（连接管理）
- `core/errorHandlerService.ts`（外部错误归一化）
- `core/imageService.ts`（图片抓取、上传、执行编排）
- `core/modelResolverService.ts` 的实际服务器文件探测/缓存请求（本包仅定义 `ModelResolver` 端口）
- `utils/cacheManager.ts`（TTL 缓存）
- `utils/imageResizer.ts`（sharp 图片缩放）
- 真实模型解析服务、`errors/` 中除 `ConfigError`/`WorkflowError` 之外的服务层错误
- image runtime adapter / `ImageGenerator` dispatch / 任何运行时接线
- API/route、proto、ConnectRPC、UI、model-bank、i18n

## 8. 验证命令

```bash
go test -timeout 300s -count=1 ./internal/domain/model/... ./internal/kernel/...
go vet ./internal/domain/model/...
golangci-lint run ./internal/domain/model/...
go build ./...
gofmt -l internal/domain/model/app/comfyui
```

`golangci-lint` 覆盖仓库 `.golangci.yml` 的 depguard 规则（本包仅 import 标准库）。

## 9. 下一任务建议（ComfyUI 核心 B）

1. 实现 HTTP `ClientService`（`/object_info`、`/prompt`、`/history`、`/view`、`/upload/image`）
   与连接/认证、错误归一化（`ServicesError` 等）。
2. 实现带缓存的 `ModelResolverService`（适配 `ModelResolver` 端口），复用
   `GetOptimalComponent` 的组件优先级和文件可用性检查。
3. 实现 `ImageService`：SSRF 安全下载、`ImageResizer`、上传、调用
   `WorkflowBuilderService` 执行并解析结果。
4. 在 `internal/domain/model/app` 的 image runtime 中接入 ComfyUI provider
   dispatch（独立任务，避免与 Image overrides 并行冲突）。
5. 可选：把 `GenerateUniqueSeeds` 对齐到与 `@lobechat/utils` 完全一致的
   Xoroshiro128+ 序列（当前仅保证范围、唯一性契约）。
