# LLM Generation Tracing（`internal/domain/model/app/tracing`）

本包是 Layer 2B 的 `llm_generation_tracing` 应用层：纯函数（提示词/输入 hash、
inputHint）、载荷结构（`TracingPayload` / `TracingSummary`）、本地文件
store、类型化错误与 `TracingService`。PostgreSQL 持久化通过 `Repository`
端口注入，真实实现位于 `internal/domain/model/store`。

不包含：ConnectRPC/tRPC API、generateObject hook、S3 store、CLI/viewer（见文末
「未覆盖项」）。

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
func NewFileTracingStore(baseDir string) (*FileTracingStore, error)
func (*FileTracingStore) Save(ctx context.Context, payload TracingPayload) (*string, error)
func (*FileTracingStore) Root() string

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
   仍在 `.llm-generation-tracing` root 内（`ErrPathEscape`）。
8. **文件写入/latest 原子性**：基线先 `writeFile` 再 unlink/symlink；Go 使用同目录
   临时文件 + `os.Rename` 原子发布，并在互斥锁下用临时 symlink + rename 原子替换
   `latest.json`。
9. **返回形状**：基线 `record()` 返回 `{tracingId}` 或 `null`；Go 返回
   `*RecordResult`（含 `Recorded`、`StoreKey`、`StoreError`），store 关闭时匹配基线
   返回 `(nil, nil)`。
10. **文件 store 范围**：基线 `FileTracingStore` 的 `get/list/findByTracingId/getLatest`
    是 CLI/debug helper，本包只实现 `Save`；`TracingSummary` 保留为后续列表/CLI 契约。
11. **feedback 校验位置**：基线在 tRPC router 用 zod 校验；本包在 `RecordFeedback`
    入口校验以保持同样的拒绝语义。

## 6. 未覆盖项

- `S3TracingStore` 与 `ENABLE_LLM_GENERATION_TRACING_S3` 默认 store 选择
  （`apps/server/src/services/llmGenerationTracing/index.ts:261-282`）
- ConnectRPC/tRPC 端点与 proto（`apps/server/src/routers/lambda/llmGenerationTracing.ts`）
- `generateObject` / `onDecide*` hook、scenario registry 解析、`onPersisted` 回调
  （`apps/server/src/services/llmGenerationTracing/hook.ts`）
- CLI/viewer 与 `FileTracingStore` 的读取/列表/前缀查找辅助方法
- 将 `TracingService` 装配到模型运行时中间件（由后续集成任务完成）

## 7. 测试

```bash
go test -count=1 ./internal/domain/model/...
```

- `hash_test.go`：prompt/input hash 固定向量、nil/null/schema 边界、HTML 转义与键序、
  错误；inputHint 显式优先、首条 user 提取、非字符串 content、rune 截断。
- `types_test.go`：`TracingPayload` / `TracingSummary` JSON 字段与 `omitempty` 语义。
- `file_store_test.go`：目录布局/文件名/JSON、`latest.json` symlink、恶意 segment 与
  路径防逃逸、并发 Save、取消上下文与写入失败。
- `service_test.go`：无 store 跳过、record 成功/失败/store_error/吞错/取消、payload
  规则、真值哈希门控、feedback 校验/NotFound/DBFailure、Find/List 默认值与错误。
- `integration_test.go` + `main_test.go`：每个包创建唯一临时 PostgreSQL 17 数据库，
  Goose 全量迁移后执行真实 `store.TracingRepository` 与服务往返测试（含并发写入
  FileTracingStore），结束时 drop 并检查残留库；无 skip。
