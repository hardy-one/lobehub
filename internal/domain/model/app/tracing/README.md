# LLM Generation Tracing（`internal/domain/model/app/tracing`）

本包是 Layer 2B 的 `llm_generation_tracing` 应用层：纯函数（提示词/输入 hash、
inputHint）、载荷结构（`TracingPayload` / `TracingSummary`）、本地文件 store
（写入 + 只读 helper）、S3 对象 store（zstd 压缩 + 规范 key）、默认 store 选择、
类型化错误与 `TracingService`。PostgreSQL 持久化通过 `Repository` 端口注入，
真实实现位于 `internal/domain/model/store`。

不包含：ConnectRPC/tRPC API、generateObject hook、真实 S3 网络集成测试、
CLI 命令与 viewer（见文末「未覆盖项」）。

## 1. 导出 API

```go
// hash / hint
func ComputePromptHash(systemPrompt string, schema any) (string, error)
func ComputeInputHash(input any) (string, error)
func ResolveInputHint(override *string, input any) *string
func ExtractInputHint(input any) *string

// 错误
var ErrNotFound, ErrDBFailure, ErrInvalidInput error
type Error struct{ Kind ErrorKind; Message string; ... }
func KindOf(err error) (ErrorKind, bool)
func IsNotFound/IsDBFailure/IsInvalidInput(err error) bool

// store 端口与本地实现
type TracingStore interface {
    Save(ctx context.Context, payload TracingPayload) (*string, error)
}
type ListOptions struct {
    Limit    int
    Scenario string
}
func NewFileTracingStore(baseDir string) (*FileTracingStore, error)
func (*FileTracingStore) Save(ctx context.Context, payload TracingPayload) (*string, error)
func (*FileTracingStore) Root() string
func (*FileTracingStore) Get(key string) *TracingPayload
func (*FileTracingStore) List(options *ListOptions) []TracingSummary
func (*FileTracingStore) FindByTracingID(prefix string) *TracingPayload
func (*FileTracingStore) GetLatest() *TracingPayload

// S3 store（zstd level 3；Content-Type application/zstd，无 Content-Encoding）
type S3ObjectClient interface {
    Put(ctx context.Context, key string, body io.Reader, opts storage.PutOptions) error
    Get(ctx context.Context, key string, opts storage.GetOptions) (io.ReadCloser, error)
}
func BuildTracingKey(payload TracingPayload) string
func NewS3TracingStore(client S3ObjectClient) (*S3TracingStore, error)
func NewS3TracingStoreFromEnv() (*S3TracingStore, error)
func (*S3TracingStore) Save(ctx context.Context, payload TracingPayload) (*string, error)
func (*S3TracingStore) Get(ctx context.Context, key string) *TracingPayload
func (*S3TracingStore) List(ctx context.Context, options *ListOptions) []TracingSummary

// 默认 store 选择（基线 createDefaultStore）
type StoreFactory func() (TracingStore, error)
type DefaultStoreDeps struct {
    Getenv       func(string) string
    NewS3Store   StoreFactory
    NewFileStore StoreFactory
}
func CreateDefaultStore(deps DefaultStoreDeps) TracingStore
func CreateDefaultStoreFromEnv() TracingStore

// 服务
func NewService(repository Repository, store TracingStore, logger *slog.Logger, opts ...ServiceOption) (*TracingService, error)
func (*TracingService) IsEnabled() bool
func (*TracingService) Record(ctx context.Context, params RecordParams) (*RecordResult, error)
func (*TracingService) RecordFeedback(ctx context.Context, userID, workspaceID, tracingID string, params FeedbackParams) error
func (*TracingService) FindByID(ctx context.Context, userID, workspaceID, tracingID string) (*Record, error)
func (*TracingService) ListRecent(ctx context.Context, userID, workspaceID string, limit int) ([]Record, error)
```

可注入项：`WithClock`、`WithUUIDGenerator`、`WithLogger`；`NewService` 的 repository
为必填，store 为 `nil` 时按基线 `isEnabled()` 关闭 tracing。

## 2. 基线 file:line 对照

基线 checkout：`/home/hardy/Workspace/LobeHub/lobehub`（项目冻结基线
`5270b46b30a`）。

| 主题 | 基线 | 本包 |
| --- | --- | --- |
| prompt hash | `packages/llm-generation-tracing/src/promptHash.ts:12-19` | `hash.go:ComputePromptHash` |
| input hash | `packages/llm-generation-tracing/src/promptHash.ts:25-29` | `hash.go:ComputeInputHash` |
| payload/summary 类型 | `packages/llm-generation-tracing/src/types.ts:3-50` | `types.go` |
| store 端口 | `packages/llm-generation-tracing/src/store/types.ts:3-20` | `types.go:TracingStore` |
| FileTracingStore 布局 | `packages/llm-generation-tracing/src/store/file-store.ts:8-42,122-145` | `file_store.go` |
| FileTracingStore 读取 helper | `packages/llm-generation-tracing/src/store/file-store.ts:44-120,147-175` | `file_store_read.go` |
| S3 key / 压缩 / get / list | `apps/server/src/modules/LLMGenerationTracing/S3TracingStore.ts:19-87` | `s3_store.go` |
| 默认 store 选择 | `apps/server/src/services/llmGenerationTracing/index.ts:261-282` | `default_store.go` |
| 服务 record | `apps/server/src/services/llmGenerationTracing/index.ts:82-198` | `service.go:Record` |
| 无 store 跳过 | `apps/server/src/services/llmGenerationTracing/index.ts:89-94` | `service.go:Record`、`IsEnabled` |
| 预分配 tracingId | `apps/server/src/services/llmGenerationTracing/index.ts:109` | `service.go:Record` |
| inputHash 真值门控 | `apps/server/src/services/llmGenerationTracing/index.ts:117` | `hash.go:isTruthy`、`service.go:Record` |
| inputHint 提取/截断 | `apps/server/src/services/llmGenerationTracing/index.ts:22,118,284-307` | `hash.go:ExtractInputHint`、`ResolveInputHint` |
| insert 吞错 | `apps/server/src/services/llmGenerationTracing/index.ts:141-146` | `service.go:Record` |
| payload 构造 | `apps/server/src/services/llmGenerationTracing/index.ts:148-171` | `service.go:Record` |
| store 失败/store_error/回写 | `apps/server/src/services/llmGenerationTracing/index.ts:173-197` | `service.go:Record` |
| feedback 服务与错误 | `apps/server/src/services/llmGenerationTracing/index.ts:200-259` | `service.go:RecordFeedback`、`errors.go` |
| feedback 入参校验 | `apps/server/src/routers/lambda/llmGenerationTracing.ts:24-42` | `service.go:validateFeedbackParams` |
| DB record 列/默认值 | `packages/database/src/models/llmGenerationTracing.ts:71-108` | `internal/domain/model/store/repository.go` |
| DB updateFeedback | `packages/database/src/models/llmGenerationTracing.ts:117-133` | `db/queries/model/llm_generation_tracing.sql` |
| DB findById | `packages/database/src/models/llmGenerationTracing.ts:135-142` | `repository.go:FindTracingByID` |
| DB listRecent | `packages/database/src/models/llmGenerationTracing.ts:144-150` | `repository.go:ListRecentTracing` |
| ownership 谓词 | `packages/database/src/utils/workspace.ts:136-177`；`models/llmGenerationTracing.ts:64-69` | SQL `Find/List/UpdateFeedback` 的 scope 条件 |
| 表结构 | `db/schema.sql:3224-3258`；`packages/database/src/schemas/llmGenerationTracing.ts:33-116` | `db/queries/model/llm_generation_tracing.sql` |

## 3. 行为对齐要点

### 3.1 `Record`

- **store 为 nil**：`isEnabled() === false`，不分配 UUID、不访问 DB，直接返回
  `(nil, nil)`，对应基线 `if (!this.store) return null`。
- **ID**：`params.TracingID != nil` 时直接使用（不调用生成器）；否则在 insert 前
  生成 UUID。insert 失败时仍把已分配的 `TracingID` 放进 `RecordResult`，
  `Recorded=false`。
- **input_hash**：仅在 `payload.input` 为 JS 真值时调用 `ComputeInputHash`；
  `nil`、`false`、`0`、`""`、JSON `null` 不写 `input_hash`，空数组/空对象为真值。
  字符串输入原样哈希，非字符串走 JSON 序列化。
- **input_hint**：显式 override 优先（`nil` 才回退，空字符串 `""` 也会保留并截断）；
  否则从 `payload.input` 自动提取第一条 `role === "user"` 消息的字符串
  `content`。若第一条 user 消息的 `content` 不是字符串或缺失，提取停止并返回
  `nil`，不会继续找下一条 user 消息。最终截断到 200 个字符。
- **insert 失败**：记 `ERROR` 日志后吞掉，`Recorded=false`、`err=nil`；仅当上下文
  已取消时返回 `ctx.Err()`。
- **payload**：在 insert 成功后按时钟构造，`created_at` 为 Unix 毫秒，
  `version` 固定 `"1.0"`。`success=false` 总是带 `error` 对象（即使 code/message
  缺省为 `{}`），`success=true` 时即使传了错误字段也不带 `error`。
  `validation_failed` 仅在调用方显式传入时出现（`false` 也会保留）；
  `raw_output` 仅在 `validation_failed == true` 时携带。`model_metadata` 始终存在
  （字段全空时为 `{}`）。
- **store 失败**：保留 DB 行，`storage_key` 为 NULL；`metadata` 在调用方 metadata
  的浅拷贝上写 `store_error`（不修改调用方 map）。store 返回 nil key（本地 store）
  时 `storage_key` 保持 NULL；成功时回写 key。
- **最终回写失败**：记 `WARN` 日志并忽略；行与已写 blob 保留。

### 3.2 `RecordFeedback`

- 入参校验在服务边界完成（对应基线 router 的 zod）：`signal` 必须是
  `positive/negative/neutral`，`source` 非空，`score` 若存在必须是 `[-1, 1]` 的
  十进制字符串，`tracingId` 必须是 UUID；否则返回类型化 `ErrInvalidInput`。
- `data == nil`（省略）时不覆盖已有 `feedback_data`（SQL `COALESCE($n, feedback_data)`，
  对齐 Drizzle 忽略 `undefined`）；显式空 map 写入 `{}`。
- `score == nil` 将 `feedback_score` 清为 NULL（对应 `params.score ?? null`）。
- `feedback_updated_at` 使用服务时钟，对应基线 `new Date()`。
- 未匹配行返回类型化 `ErrNotFound`；repository 出错返回类型化 `ErrDBFailure`。
  `Error()` 只返回安全的固定文案，内部 cause 通过 `Unwrap` 保留但不外泄。

### 3.3 作用域（`buildWorkspaceWhere` 对齐）

`packages/database/src/utils/workspace.ts:142-157` 对没有 `visibility` 列的表：

- 个人空间（workspace 为空/全空白）：`user_id = caller AND workspace_id IS NULL`
- 团队空间：`workspace_id = caller_workspace`（**不按 user_id 过滤**；基线
  `llm_generation_tracing` 没有 visibility 列，`buildScopeWhere` 直接返回
  `workspaceMatch`）

`FindByID`、`ListRecent`、`RecordFeedback` 的 UPDATE 都使用同一谓词。
`Record` 插入时把空白 workspace 归一化为 NULL（与 `normalizeWorkspaceId` 一致）。

`ListRecent` 按 `created_at DESC` 排序；非正 limit 使用默认 `50`（基线
`listRecent(limit = 50)`）。

### 3.4 `S3TracingStore` 与默认 store 选择

- **canonical key**（`s3_store.go:BuildTracingKey`）与基线 `buildTracingKey`
  （`S3TracingStore.ts:35-48`）逐段一致：
  `llm-generation-tracing/{scenario}/{promptVersion}-{promptHash}/{yyyy-mm-dd}/{tracingId}.json.zst`。
  每段非 `[A-Za-z0-9_.-]` 的连续字符折叠为单个 `_`，仅空结果回退 `unknown`；
  `.` / `..` 作为 S3 key 段原样保留（与文件 store 的路径安全规则不同）。日期为
  `created_at`（Unix 毫秒）的 UTC ISO 日期。
- **压缩**：Go `encoding/json` 序列化 payload 后用 zstd level 3（klauspost
  `EncoderLevelFromZstd(3)` = SpeedDefault）压缩；上传 Content-Type 为
  `application/zstd`，不设置 Content-Encoding（`storage.PutOptions` 也没有该字段），
  并设置 `ContentLength`（与压缩后字节数一致）。
- **`Get`**：读取对象、zstd 解压、JSON 解码；缺 key、后端出错、解压失败、非 JSON
  对象（含 `null`/数组/标量）一律返回 `nil`，对应基线 try/catch 吞错返回 null。
- **`List`**：忽略 options，始终返回非 nil 空切片 `[]TracingSummary{}`，对应基线
  `return []`；不触发对象存储请求。
- **注入**：`S3TracingStore` 只依赖最小 `S3ObjectClient` 接口
  （`*storage.Client` 已实现）；测试使用内存 fake，不访问真实 S3。
- **默认选择**（`default_store.go:CreateDefaultStore`）：`ENABLE_LLM_GENERATION_TRACING_S3`
  严格等于 `"1"` 时先尝试 S3 store，成功即返回（即使 `NODE_ENV=development`）；
  S3 构建失败/不可用时，若 `NODE_ENV` 严格等于 `"development"` 尝试本地文件 store，
  失败则回落到 `nil`；非 development 且无 S3 则直接 `nil`（tracing 关闭）。环境读取与
  两个 factory 都可注入，测试不修改进程全局 env；`CreateDefaultStoreFromEnv` 是读取
  真实环境与真实构造器的便捷入口。

### 3.5 `FileTracingStore` 读取 helper

只读 helper 在 `file_store_read.go`，不改动 `Save` 写入行为：

- **`Get(key)`**：相对 key 解析到 root 下，绝对 key 仅当规范/真实路径仍在 root 内才
  接受；用 `EvalSymlinks` + root 包含校验阻止 `..`、绝对路径以及符号链接逃逸。缺失、
  非普通文件、损坏 JSON、空文件、JSON `null`/数组/标量均返回 `nil`。
- **`List(options)`**：递归收集 `.json` 文件（排除顶层 `latest.json` 与符号链接），
  按文件名降序（最新在前）；`Limit` 缺省或非正为 20，`Scenario` 非空时按 payload
  scenario 过滤；损坏/逃逸文件跳过；汇总 `created_at/model/prompt_version/scenario/
  success(!error)/tracing_id/validation_failed`（不设置 `latency_ms`，与基线一致）；
  空结果返回非 nil 空切片。
- **`FindByTracingID(prefix)`**：按相同文件名降序遍历，返回第一个可读且
  `tracing_id` 以 prefix 开头（空 prefix 匹配全部）的 payload；损坏文件跳过；无匹配
  返回 `nil`。
- **`GetLatest()`**：先读 `latest.json`（跟随其符号链接，但必须落在 root 内）；缺失/
  损坏/逃逸时回退到文件名最新的文件；若该最新文件损坏则返回 `nil`（不继续扫描），
  与基线 fallback 一致。

## 4. SQL / 表映射（`internal/domain/model/store`）

生成链：`db/queries/model/llm_generation_tracing.sql` → `sqlc generate`
（`sqlc.yaml` 的 model 块：`sql_package: pgx/v5`、`emit_pointers_for_null_types: true`、
`rename: _id: AltID`）→ `internal/domain/model/store/{db.go,models.go,llm_generation_tracing.sql.go}`。
默认客户端类型：

- `id` / `parent_tracing_id`：`pgtype.UUID` ↔ 领域 `string` / `*string`
- `cost_usd numeric(12,8)`、`feedback_score numeric(3,2)`：`pgtype.Numeric` ↔ 十进制
  字符串（APIs 不经过 `float64`，避免精度丢失；Postgres 按列 scale 舍入）
- `metadata` / `feedback_data jsonb`：`[]byte` ↔ `map[string]any`；`Insert`/`UpdateStorage`
  的 nil metadata 写 `{}`，`UpdateFeedback` 的 nil data 写 SQL NULL 以保留旧值
- `created_at` / `feedback_updated_at`：`pgtype.Timestamptz` ↔ `time.Time`
- `latency_ms` / `input_tokens` / `output_tokens`：`*int32`

`insert_generation_tracing` 的列顺序与 `db/schema.sql:3224-3258` 实际列一致；
`UpdateTracingStorage` 按 `id` 回写 `storage_key + metadata`（与基线服务相同，
不带 ownership 条件）；`FindTracingByID` 的 `pgx.ErrNoRows` 映射为 `(nil, nil)`；
`UpdateTracingFeedback` 返回 rows affected 是否大于 0。

## 5. 与 JS 行为的差异（已测试固定向量）

1. **JSON 键顺序**：Go `encoding/json` 对 `map` 按键字典序输出，JS
   `JSON.stringify` 保留插入顺序。例：`map[string]any{"b": 2, "a": 1}` 在 Go 中序列化为
   `{"a":1,"b":2}`（`prompt` 前缀下 prompt hash 为 `8b690a`），JS 插入顺序
   `{"b":2,"a":1}` 会得到 `0e8203`。结构体字段按字段声明顺序输出。
2. **HTML/Unicode 转义**：Go 默认把 `<`、`>`、`&` 转为 `\u003c`/`\u003e`/`\u0026`
   （并转义 U+2028/U+2029）；JS 原样输出。固定向量：`prompt` + `{"note":"<tag>&"}`
   在 Go 中 prompt hash 为 `1472f7`，与 JS 不同。
3. **inputHint 截断**：Go 按 Unicode 码点（rune）截断并保证 UTF-8 合法；JS
   `.slice(0, 200)` 按 UTF-16 码元计数，可能截断代理对（例如 201 个 emoji 在 Go
   保留 200 个字符，在 JS 会保留 100 个 emoji）。
4. **时间精度**：`TracingPayload.created_at` 与文件名为毫秒（UnixMilli）；
   PostgreSQL `timestamptz` 存储到微秒；Go 时钟的纳秒部分由 Postgres 舍入/截断到
   微秒，JS `Date` 只有毫秒。
5. **numeric 精度**：Go API 传十进制字符串，不经过 JS `number`；读取时返回数据库
   文本尺度（`numeric(12,8)` 固定 8 位小数，如 `0.001` → `0.00100000`；
   `numeric(3,2)` 固定 2 位，如 `1` → `1.00`）。
6. **`undefined` vs `nil`**：`schema == nil` 对应 JS `undefined`（空串）；
   显式 JSON `null`（如 `json.RawMessage("null")`）序列化为 `null`。Go 的
   `nil` input 序列化为 `"null"`，但服务只在真值输入上调用 `ComputeInputHash`。
7. **FileTracingStore 路径安全**：基线 `safeSegment` 原样保留 `.`/`..` 且返回后
   不校验越界；Go 将精确的 `.`/`..` 段替换为 `unknown`，并在每次写入前验证路径
   仍在 `.llm-generation-tracing` root 内（`ErrPathEscape`）。读取 helper 同样限制在
   root 内（基线 `get` 对绝对 key 不校验 root；Go 拒绝 root 外的绝对路径、`..` 与
   逃逸符号链接），行为更严格，返回 `nil`。
8. **文件写入/latest 原子性**：基线先 `writeFile` 再 unlink/symlink；Go 使用同目录
   临时文件 + `os.Rename` 原子发布，并在互斥锁下用临时 symlink + rename 原子替换
   `latest.json`。
9. **返回形状**：基线 `record()` 返回 `{tracingId}` 或 `null`；Go 返回
   `*RecordResult`（含 `Recorded`、`StoreKey`、`StoreError`），store 关闭时匹配基线
   返回 `(nil, nil)`。
10. **文件 store 读取范围**：基线 `FileTracingStore` 的 `get/list/findByTracingId/getLatest`
    只读 helper 已补齐为 `Get/List/FindByTracingID/GetLatest`；Go 的 `List` 对
    `Limit <= 0` 统一用默认 20（基线显式传 `limit: 0` 会因循环条件立即返回空），
    且非对象 JSON 视为损坏返回 `nil`。
11. **feedback 校验位置**：基线在 tRPC router 用 zod 校验；本包在 `RecordFeedback`
    入口校验以保持同样的拒绝语义。
12. **S3 JSON 键序**：S3 blob 的 JSON 由 Go 结构体字段序 / map 键字典序序列化，
    与基线 `JSON.stringify` 的插入序可能不同；上传统一先压缩因此对象字节不保证
    JS 逐字节一致，解压后 JSON 语义与字段一致（已在测试中往返固定）。
13. **S3 默认选择**：基线通过 CommonJS `require` 在调用时捕获 S3 wiring 抛错；Go
    以 `NewS3TracingStoreFromEnv`（校验 S3_* 配置）返回 error 作为不可用信号，
    并用 `DefaultStoreDeps` 注入替代进程全局 env/require 缓存。

## 6. 未覆盖项

- ConnectRPC 端点与 proto 已由 LOBE-657/681 交付并由 `internal/edge/assembly/runtime.go` 挂载（见 `internal/domain/model/api/README.md`）；基线 tRPC 端点不属于原生范围
- `generateObject` / `onDecide*` hook、scenario registry 解析、`onPersisted` 回调
  （`apps/server/src/services/llmGenerationTracing/hook.ts`）
- CLI 命令/viewer 入口的进程级装配（helper 已提供，但未接命令行/HTTP UI）
- 真实 S3/R2 网络集成与凭证验收（仅通过 fake `S3ObjectClient` 固定 key/压缩/失败
  语义，验收不访问外网真实 S3）
- 将 `TracingService.Record` 接入模型运行时调用中间件（L4 运行时任务；查询/反馈 RPC 与 edge 挂载已完成）

## 7. 测试

```bash
go test -count=1 ./internal/domain/model/...
```

- `hash_test.go`：prompt/input hash 固定向量、nil/null/schema 边界、HTML 转义与键序、
  错误；inputHint 显式优先、首条 user 提取、非字符串 content、rune 截断。
- `types_test.go`：`TracingPayload` / `TracingSummary` JSON 字段与 `omitempty` 语义。
- `file_store_test.go`：目录布局/文件名/JSON、`latest.json` symlink、恶意 segment 与
  路径防逃逸、并发 Save、取消上下文与写入失败。
- `file_store_read_test.go`：`Get` 正常/缺失/损坏/非对象与 root 外绝对路径、`..`、
  符号链接逃逸；`List` 排序/limit/scenario/跳过损坏与逃逸文件/空 root；`FindByTracingID`
  前缀/最新优先/缺失；`GetLatest` 跟随 symlink、缺失/损坏/逃逸回退与损坏最新文件行为。
- `s3_store_test.go`：`BuildTracingKey` 固定向量（安全字符折叠、非 ASCII、空段、
  `.`/`..`、UTC 日界、epoch 前）；`Save` 的 key/Content-Type/level-3 zstd 解压往返与
  失败路径；`Get` 正常/缺失/后端错误/损坏 zstd/损坏 JSON；`List` 空切片且不访问后端。
- `default_store_test.go`：`CreateDefaultStore` 全部 env/factory 分支（S3 成功/失败、
  development 回退文件 store/失败回落 nil、非 development nil、flag 必须为 `"1"`）。
- `service_test.go`：无 store 跳过、record 成功/失败/store_error/吞错/取消、payload
  规则、真值哈希门控、feedback 校验/NotFound/DBFailure、Find/List 默认值与错误。
- `integration_test.go` + `main_test.go`：每个包创建唯一临时 PostgreSQL 17 数据库，
  Goose 全量迁移后执行真实 `store.TracingRepository` 与服务往返测试（含并发写入
  FileTracingStore），结束时 drop 并检查残留库；无 skip。
