# model API — ConnectRPC handlers

本目录同时承载两组 ConnectRPC handler：

- §1–§8：既有 `LLMGenerationTracingService`（3 RPC）。
- §9：LOBE-822 补齐的 `ModelService`（22 RPC，provider/model 目录与配置）、
  `GenerationService`（9 RPC，generation / batch / topic / async task 查询与
  topic 写侧）与 `UsageService`（4 RPC，usage 记录查询）。

本目录把 `lobehub.v1.model.LLMGenerationTracingService` 的 RPC 接通到 Layer 2B
app 层 `internal/domain/model/app/tracing`：

- `RecordFeedback` → `TracingService.RecordFeedback`（基线 tRPC
  `llmGenerationTracing.recordFeedback`）
- `GetTracing` → `TracingService.FindByID`（基线模型
  `LlmGenerationTracingModel.findById`）
- `ListRecentTracings` → `TracingService.ListRecent`（基线模型
  `LlmGenerationTracingModel.listRecent`）

业务规则（校验、作用域谓词、错误语义、DB 读写、limit 归一化）在
`../app/tracing` 与 `../store`；本层只做协议适配：生成接口实现、请求校验与映射、
响应映射、错误码翻译、actor 注入消费。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `llm_generation_tracing_handler.go` | `LLMGenerationTracingHandler`：实现生成的 ConnectRPC handler 接口、`NewLLMGenerationTracingHandler(service)`、`Handler`/`Mount` 挂载辅助、`RecordFeedback` / `GetTracing` / `ListRecentTracings` 与 actor 解析 |
| `service.go` | 本层消费的 `Service` 接口（`RecordFeedback`、`FindByID`、`ListRecent`；`*tracing.TracingService` 满足，带编译期断言）；协议测试可用 fake 替换 |
| `mapping.go` | `FeedbackSignal` 枚举映射、optional `double score` → 十进制字符串；`tracing.Record` → `LlmGenerationTracing`（optional 指针、`Struct` / `Timestamp` 存在性映射） |
| `errors.go` | `tracing` 类型化错误 → `connect.Code` 映射；Internal/未知错误固定通用消息，不泄漏 cause |
| `doc.go` | 包注释 |
| `llm_generation_tracing_handler_test.go` | `RecordFeedback` 单元/Connect 端到端测试（无 DB）与共享 harness/fake |
| `llm_generation_tracing_query_handler_test.go` | `GetTracing` / `ListRecentTracings` 单元/Connect 端到端测试（无 DB） |
| `llm_generation_tracing_pg_test.go`、`llm_generation_tracing_query_pg_test.go` | 真实 PostgreSQL 17 全链路测试（临时库 + 全量 Goose 迁移） |
| `main_test.go` | PG 临时库生命周期 harness（创建、迁移、DROP、残留检查） |

## 2. Proto 契约与 RPC 映射

`proto/lobehub/v1/model/llm_generation_tracing.proto`
（`package lobehub.v1.model`，`go_package` → `gen/go/lobehub/v1/model`）：

```protobuf
service LLMGenerationTracingService {
  rpc RecordFeedback(RecordFeedbackRequest) returns (RecordFeedbackResponse);
  rpc GetTracing(GetTracingRequest) returns (GetTracingResponse);
  rpc ListRecentTracings(ListRecentTracingsRequest) returns (ListRecentTracingsResponse);
}
```

### 2.1 请求 / 响应

| RPC | 请求 | 响应 |
| --- | --- | --- |
| `RecordFeedback` | `RecordFeedbackRequest`（见 2.2） | `RecordFeedbackResponse{ok: true}` |
| `GetTracing` | `GetTracingRequest{ string tracing_id = 1; }` | `GetTracingResponse{ LlmGenerationTracing tracing = 1; }` |
| `ListRecentTracings` | `ListRecentTracingsRequest{ optional int32 limit = 1; }` | `ListRecentTracingsResponse{ repeated LlmGenerationTracing tracings = 1; }` |

- 三个请求都**不携带** `user_id` / `workspace_id`；actor 与 workspace 只从
  `kernel.ActorContextFrom(ctx)` 派生，请求体与 `X-User-Id` / `X-Workspace-Id`
  等头均不影响身份与作用域。
- `GetTracing`：`tracing_id` 缺失/非 UUID → `InvalidArgument`；未命中或跨
  user/workspace 作用域 → `NotFound`（service 返回 `nil, nil` 时 handler 也转
  `NotFound`）；成功返回完整 `LlmGenerationTracing`。
- `ListRecentTracings`：`limit` 未设置（nil）或 `<= 0` 原样传给 service，
  service 归一化为 `DefaultListLimit = 50`（对齐
  `LlmGenerationTracingModel.listRecent(limit = 50)`）；正值原样传递；`int32`
  上限（`MaxInt32`）由 service 保持，不额外裁剪。结果按 `created_at DESC`
  返回（SQL `ORDER BY created_at DESC LIMIT`），空结果编码为空 repeated
  （service 将 nil 列表归一化为空切片，handler 也构造非 nil 切片）。
- scope 语义与 `RecordFeedback` 相同：个人空间 `user_id = caller AND
  workspace_id IS NULL`；团队空间按 `workspace_id = caller workspace` 匹配
  （表无 `visibility` 列，同 workspace 成员共享，不按 `user_id` 过滤）。
- `RecordFeedbackRequest`（保持 657 契约不变）：
  - `tracing_id`（string，UUID；对应基线 `tracingId: z.string().uuid()`）
  - `signal`（enum `FeedbackSignal`：`UNSPECIFIED=0` / `POSITIVE=1` /
    `NEGATIVE=2` / `NEUTRAL=3`）
  - `source`（string，非空）
  - `optional double score`（未设置 → service 清空 DB 列为 NULL；设置 → 校验
    `[-1,1]` 并转十进制字符串）
  - `google.protobuf.Struct data`（未设置 → 保留旧 `feedback_data`；显式空对象
    → 写入 `{}`）

### 2.2 `LlmGenerationTracing` 字段表与存在性语义

`LlmGenerationTracing` 覆盖 `tracing.Record` 的全部 33 个字段：

| # | 字段 | proto 类型 | `tracing.Record` | 语义 / 存在性 |
| --- | --- | --- | --- | --- |
| 1 | `id` | `string` | `ID string` | 主键 UUID（规范小写字符串） |
| 2 | `scenario` | `string` | `Scenario string` | 必填 |
| 3 | `prompt_version` | `string` | `PromptVersion string` | 必填 |
| 4 | `prompt_hash` | `string` | `PromptHash string` | 必填 |
| 5 | `schema_name` | `optional string` | `SchemaName *string` | SQL NULL ⇔ unset |
| 6 | `user_id` | `string` | `UserID string` | 必填 |
| 7 | `agent_id` | `optional string` | `AgentID *string` | SQL NULL ⇔ unset |
| 8 | `topic_id` | `optional string` | `TopicID *string` | SQL NULL ⇔ unset |
| 9 | `trigger` | `optional string` | `Trigger *string` | SQL NULL ⇔ unset |
| 10 | `parent_tracing_id` | `optional string` | `ParentTracingID *string` | UUID string；SQL NULL ⇔ unset |
| 11 | `provider` | `optional string` | `Provider *string` | SQL NULL ⇔ unset |
| 12 | `model` | `optional string` | `Model *string` | SQL NULL ⇔ unset |
| 13 | `success` | `bool` | `Success bool` | 必填；`false` 是真实值 |
| 14 | `error_code` | `optional string` | `ErrorCode *string` | SQL NULL ⇔ unset |
| 15 | `error_detail` | `optional string` | `ErrorDetail *string` | SQL NULL ⇔ unset |
| 16 | `validation_failed` | `bool` | `ValidationFailed bool` | 必填；`false` 是真实值 |
| 17 | `input_hash` | `optional string` | `InputHash *string` | SQL NULL ⇔ unset |
| 18 | `input_hint` | `optional string` | `InputHint *string` | SQL NULL ⇔ unset；显式空串仍保留存在性 |
| 19 | `latency_ms` | `optional int32` | `LatencyMs *int32` | SQL NULL ⇔ unset；显式 0 保留存在性 |
| 20 | `input_tokens` | `optional int32` | `InputTokens *int32` | 同上 |
| 21 | `output_tokens` | `optional int32` | `OutputTokens *int32` | 同上 |
| 22 | `cost_usd` | `optional string` | `CostUSD *string` | **十进制字符串**，保留 `numeric(12,8)` 精度（如 `"0.00123456"`）；不转 double |
| 23 | `storage_key` | `optional string` | `StorageKey *string` | SQL NULL ⇔ unset |
| 24 | `feedback_signal` | `optional string` | `FeedbackSignal *string` | 保留原样字符串（如 `positive`）；SQL NULL ⇔ unset |
| 25 | `feedback_score` | `optional string` | `FeedbackScore *string` | **十进制字符串**，保留 `numeric(3,2)` scale（如 `"0.75"`、`"1.00"`） |
| 26 | `feedback_source` | `optional string` | `FeedbackSource *string` | SQL NULL ⇔ unset |
| 27 | `feedback_data` | `google.protobuf.Struct` | `FeedbackData map[string]any` | `nil` map ⇔ unset；非 nil 空 map ⇔ 存在但零字段的 `Struct`（`{}`）；非空 map 逐字段映射 |
| 28 | `feedback_updated_at` | `google.protobuf.Timestamp` | `FeedbackUpdatedAt *time.Time` | SQL NULL / nil 指针 ⇔ unset；否则保留纳秒精度 |
| 29 | `trace_id` | `optional string` | `TraceID *string` | SQL NULL ⇔ unset |
| 30 | `span_id` | `optional string` | `SpanID *string` | SQL NULL ⇔ unset |
| 31 | `metadata` | `google.protobuf.Struct` | `Metadata map[string]any` | `nil` map ⇔ unset（直接 SQL NULL 时）；非 nil 空 map ⇔ 存在但零字段的 `Struct`（`{}`）；DB 默认 `{}` 经 store 回读为非 nil 空 map |
| 32 | `created_at` | `google.protobuf.Timestamp` | `CreatedAt time.Time` | 始终存在（列为 NOT NULL）；零值 Go time 编码为 `0001-01-01T00:00:00Z` |
| 33 | `workspace_id` | `optional string` | `WorkspaceID *string` | SQL NULL（个人空间）⇔ unset；团队空间为 workspace id |

约定：

- 可空标量一律 `optional`；proto3 optional 保留字段存在性，因此 SQL NULL
  与空字符串/0 可区分。
- `Struct` 字段的「未设置」与「显式 `{}`」在二进制与 protojson 中均可区分：
  unset 时字段缺失/为 nil 指针，`{}` 时为存在但 `Fields` 为空。
- `Timestamp` 由 `timestamppb.New` 构造，保留秒与纳秒；`feedback_updated_at`
  仅在 `Record.FeedbackUpdatedAt != nil` 时设置。
- 请求不包含任何 `user_id` / `workspace_id`。

调用链：

| Proto RPC | 请求 → service | 调用 | 响应 |
| --- | --- | --- | --- |
| `RecordFeedback` | `tracing_id` 原样、`signal`→`FeedbackSignal`、`source`、`score`→`*string`、`data`→`map[string]any` | `RecordFeedback(ctx, actor.UserID(), actor.WorkspaceID(), tracingID, tracing.FeedbackParams)` | `RecordFeedbackResponse{ok: true}` |
| `GetTracing` | `tracing_id` 校验（非空 + UUID）后原样 | `FindByID(ctx, actor.UserID(), actor.WorkspaceID(), tracingID)` | `GetTracingResponse{tracing: mapTracingRecord(*record)}` |
| `ListRecentTracings` | `optional limit` → `int`（未设传 0，负值原样） | `ListRecent(ctx, actor.UserID(), actor.WorkspaceID(), limit)` | `ListRecentTracingsResponse{tracings: [...]}` |

`tracing.Service.FindByID` / `ListRecent` 内部继续做 UUID 归一化、scope 归一化
（空白 workspace → personal）、limit 归一化（`<=0` → 50，`>MaxInt32` →
`MaxInt32`）、`created_at DESC` 排序；handler 不重复实现业务规则。

## 3. 基线 file:line 对照

基线 checkout：`/home/hardy/Workspace/LobeHub/lobehub`（项目冻结基线
`5270b46b30a`；LOBE-608 裁定）。

| 主题 | 基线 | 本层 / 依赖层 |
| --- | --- | --- |
| tRPC `recordFeedback` procedure | `apps/server/src/routers/lambda/llmGenerationTracing.ts:23-69` | `llm_generation_tracing_handler.go:RecordFeedback`（:47） |
| 入参 zod 校验 | `apps/server/src/routers/lambda/llmGenerationTracing.ts:26-42` | handler 校验 + `tracing/service.go:validateFeedbackParams`、`:RecordFeedback`（:265） |
| 身份/workspace 来自 ctx | `apps/server/src/routers/lambda/llmGenerationTracing.ts:46-56` | `kernel.ActorContextFrom(ctx)` |
| 成功返回 `{ok:true}` | `apps/server/src/routers/lambda/llmGenerationTracing.ts:67` | `RecordFeedbackResponse{Ok: true}` |
| tRPC 错误翻译 | `apps/server/src/routers/lambda/llmGenerationTracing.ts:57-66` | `errors.go:mapServiceError` |
| 服务 `recordFeedback` | `apps/server/src/services/llmGenerationTracing/index.ts:200-243` | `app/tracing/service.go:RecordFeedback`（:265） |
| `LLMGenerationFeedbackError` | `apps/server/src/services/llmGenerationTracing/index.ts:246-259` | `app/tracing/errors.go:Error` / `Kind` |
| DB `updateFeedback` | `packages/database/src/models/llmGenerationTracing.ts:117-133` | `store/repository.go:UpdateTracingFeedback` + `db/queries/model/llm_generation_tracing.sql` |
| DB `findById` | `packages/database/src/models/llmGenerationTracing.ts:135-142` | `app/tracing/service.go:FindByID`（:304）→ `store/repository.go:FindTracingByID`（:194）→ SQL `FindTracingByID` |
| DB `listRecent(limit = 50)` | `packages/database/src/models/llmGenerationTracing.ts:144-150` | `app/tracing/service.go:ListRecent`（:326）→ `store/repository.go:ListRecentTracing`（:228）→ SQL `ListRecentTracing`（`ORDER BY created_at DESC LIMIT`） |
| ownership 谓词 | `packages/database/src/models/llmGenerationTracing.ts:64-69`、`packages/database/src/utils/workspace.ts:136-177` | `tracing/service.go:newScope`、SQL scope 条件 |
| 表结构 | `packages/database/src/schemas/llmGenerationTracing.ts:33-116`；`db/schema.sql:3224-3258` | `db/schema.sql` / `store` |
| 基线 router 行为测试 | `apps/server/src/routers/lambda/__tests__/llmGenerationTracing.test.ts` | `llm_generation_tracing_handler_test.go`、`llm_generation_tracing_query_handler_test.go`、`llm_generation_tracing_pg_test.go`、`llm_generation_tracing_query_pg_test.go` |

说明：基线 tRPC router 只暴露 `recordFeedback`；`findById` / `listRecent`
是 `LlmGenerationTracingModel` 的方法（649/657 已在本仓库 app 层实现并测试），
本任务为其补齐原生 proto/ConnectRPC 查询契约，命名与字段按上述映射。

## 4. Actor 来源与中间件接线

- `kernel.WithActorContext(ctx, actor)` 把认证层产出的不可伪造
  `*kernel.ActorContext` 注入请求 context；`kernel.ActorContextFrom(ctx)` 供
  handler 读取。context key 为未导出类型，外部不能用字符串 key 伪造。
- Handler 每个 RPC（含新增查询 RPC）先 `resolveActor(ctx)`：
  - context 无 actor、actor 为 `anonymous`（无 UserID）或 `webhook`（无 UserID）
    或 principal 非法/缺 UserID → `CodeUnauthenticated`（不调用 service）；
  - 否则直接取 `actor.UserID()` 与 `actor.WorkspaceID()` 调用 service。
- 本服务不做 workspace membership/RBAC 解析；基线 `recordFeedback` / model
  查询只按 `userId`/`workspaceId` 构造 ownership 谓词（团队空间按
  `workspace_id` 匹配、不按 `user_id` 过滤；个人空间 `user_id = caller AND
  workspace_id IS NULL`），与 `app/tracing` 实现一致。若后续需要成员资格校验，
  由 edge 中间件或后续任务补充。
- 本服务已由 `internal/edge/assembly/runtime.go` 挂载：`buildEdgeServer`
  构造 `tracing.NewService` 并作为 `edgeserver.Options.ModelService` 传入，
  edge authn 中间件为每个请求运行 `authn.Authenticator.Authenticate` 后，把
  `AuthOutcome.Actor` 通过 `kernel.WithActorContext(r.Context(), outcome.Actor)`
  注入。下文保留最初的最小接线示意：

```go
mux := http.NewServeMux()
api.NewLLMGenerationTracingHandler(tracingService).Mount(mux)

// Future edge middleware (sketch):
next := func(w http.ResponseWriter, r *http.Request) {
    if outcome := authenticate(r); outcome.Authenticated() {
        r = r.WithContext(kernel.WithActorContext(r.Context(), outcome.Actor))
    }
    mux.ServeHTTP(w, r)
}
```

API key scope 校验等授权维度属于未来 edge 中间件，handler 当前不读
`APIKeyScopes`。

## 5. 错误码映射

| 条件 | 来源 | ConnectRPC code | 消息 |
| --- | --- | --- | --- |
| 缺 actor / 匿名 / webhook / 无 UserID / 非法 principal | handler `resolveActor`（三个 RPC 共用） | `CodeUnauthenticated` | `"authentication required"` |
| 请求为空（nil request/msg） | handler 前置校验 | `CodeInvalidArgument` | `"request is required"` |
| `RecordFeedback`：缺/非法 UUID `tracing_id`；`signal` unspecified/未知；`source` 空；`score` 越界或 NaN/Inf | handler 前置校验 | `CodeInvalidArgument` | 安全校验消息（如 `"tracingId must be a valid UUID"`、`"signal is required"`、`"source must not be empty"`、`"score must be a decimal number between -1 and 1"`） |
| `GetTracing`：`tracing_id` 空 / 非 UUID | handler 前置校验（同 657 模式） | `CodeInvalidArgument` | `"tracingId is required"` / `"tracingId must be a valid UUID"` |
| service `ErrInvalidInput`（例如 UUID 形式/service 二次校验失败） | `tracing.ErrorKindInvalidInput` | `CodeInvalidArgument` | `err.Error()`（service 固定安全文案） |
| 不存在 / 不属于当前 actor 的 user/workspace 作用域（`RecordFeedback` 未命中、`GetTracing` 未命中或返回 nil） | handler `notFoundError` / `tracing.ErrorKindNotFound` | `CodeNotFound` | `"tracing row not found"`（service 安全文案） |
| DB 故障（`ErrDBFailure`，含连接/查询/上下文取消失败） | `tracing.ErrorKindDBFailure` | `CodeInternal` | 固定 `"internal error"`，不携带 cause/SQL/元数据 details |
| 响应映射失败（`Struct` 含无法转为 JSON 的值，例如函数/NaN） | `mapTracingRecord` | `CodeInternal` | 固定 `"internal error"` |
| 非 `*tracing.Error` / 未知错误 | — | `CodeInternal` | 固定 `"internal error"` |
| `ListRecentTracings`：未设/`<=0` 的 limit | 不是错误；service 归一化为 50 | OK | 返回最多 50 行（或全部） |
| `ListRecentTracings` 空结果 | service 返回空切片 | OK | `tracings` 为空 repeated（不是 NotFound） |
| 成功（`RecordFeedback` row 实际匹配并更新） | service 返回 nil | OK | `RecordFeedbackResponse{ok: true}` |

handler 产生的错误同样只用 `connect.NewError(code, errors.New(message))`，不附加
任何 cause 或 metadata details。

## 6. 生成与工具固定版本

- `proto/buf.gen.yaml` 已包含 `protoc-gen-go`、`protoc-gen-go-grpc`、
  `protoc-gen-connect-go`、`protoc-gen-es`、`protoc-gen-connect-es`、
  `protoc-gen-prost`、`protoc-gen-tonic`；新增 proto 由 `make gen` 一次生成
  `gen/go`（protobuf + gRPC + ConnectRPC，`gen/go/lobehub/v1/model/modelv1connect/llm_generation_tracing.connect.go`）、
  `gen/ts`、`gen/rust`。
- 本次生成物清单：
  - `gen/go/lobehub/v1/model/llm_generation_tracing.pb.go`
  - `gen/go/lobehub/v1/model/llm_generation_tracing_grpc.pb.go`
  - `gen/go/lobehub/v1/model/modelv1connect/llm_generation_tracing.connect.go`
  - `gen/rust/lobehub/v1/model/lobehub.v1.model.rs`
  - `gen/rust/lobehub/v1/model/lobehub.v1.model.tonic.rs`
  - `gen/ts/lobehub/v1/model/llm_generation_tracing_pb.ts`
  - `gen/ts/lobehub/v1/model/llm_generation_tracing_connect.ts`
  - （`sqlc generate` 无变化）
- 工具版本固定在 `Makefile`（`buf v1.76.0`、`protoc-gen-connect-go v1.21.1` 等）；
  `make gen-check` 校验生成物与提交内容零差异。
- `buf lint`（STANDARD，除已声明的 `PACKAGE_VERSION_SUFFIX`）与
  `buf breaking --against buf.baseline.bin` 通过；仅新增 RPC/message/field，
  不改现有字段号、Signal 枚举与 `RecordFeedback` 语义。

## 7. 测试矩阵

- `llm_generation_tracing_handler_test.go`（无 DB，不 skip）：真实
  `LLMGenerationTracingHandler` + Connect Go client 经 `httptest`/h2c 覆盖
  `RecordFeedback`（成功参数透传、signal/score 边界、data/score 存在性、伪造头、
  protojson 往返、未认证矩阵、校验矩阵、错误码映射、nil 安全）。
- `llm_generation_tracing_query_handler_test.go`（无 DB，不 skip）：
  - `GetTracing` 成功映射全部 33 字段（含 optional、`Struct`、`Timestamp` 纳秒、
    `cost_usd` 字符串精度）与公开寻址参数（actor user/workspace/tracingId）；
  - nil / 显式空值 / 空 map / SQL NULL 语义（`feedback_data` `{}` vs unset、
    `metadata`、optional 空串与零值、零 `created_at`、unset `feedback_updated_at`）；
  - `ListRecentTracings` 响应映射、顺序、nil repository 列表 → 空 repeated；
  - limit 矩阵（unset / 0 / 负 / 正 / MaxInt32）既验证 handler 透传，也验证真实
    `tracing.Service` 归一化为 50 / 原值 / MaxInt32；
  - 未认证矩阵（无 actor、anonymous、webhook）两个查询 RPC 均不调用 service；
  - Get 校验（空 / 非 UUID / 空白 id）→ `InvalidArgument` 且不调用 service；
  - service NotFound / InvalidInput / DBFailure / 未知错误 → Connect code 映射，
    Internal 固定消息不含 cause/SQL；
  - 真实 service DB 失败、不可转 `Struct` 值、nil request / nil service / nil
    handler 不 panic；
  - protojson 往返（`costUsd` 字符串、显式 `feedbackData:{}`、metadata、字段名）。
- `llm_generation_tracing_pg_test.go`、`llm_generation_tracing_query_pg_test.go`
  + `main_test.go`（真实 PG17，不 skip）：测试前创建唯一临时库
  `lobe_native_model_api_<pid>_<token>_main`，经
  `internal/platform/postgres/migrate.Up` 应用全量迁移，测试后
  `DROP DATABASE ... WITH (FORCE)` 并检查无残留（不触碰既有库）。通过真实
  `kernel.ActorContext` HTTP 中间件 → handler → `tracing.Service` → `store` 全链路：
  - 既有 `RecordFeedback` 生命周期/作用域/非法输入不篡改/DB 错误（保留）；
  - 查询生命周期：多用户 / 多 workspace / 多 `created_at` 行；Get 本人团队行、
    同 workspace 成员共享、跨 workspace / 跨 user 个人行 / team-on-personal →
    `NotFound`、个人空间归属、未知 UUID；全部字段回读（`cost_usd` 精度、
    feedback signal/score/source/data/updated_at、metadata、可选列 NULL）；
  - `feedback_data` SQL NULL（unset）→ 空 `Struct`（`{}`）转换；metadata 直接
    SQL NULL → unset、DB 默认 `{}` → 存在空 `Struct`；
  - 伪造请求头不能跨作用域；非法 UUID → `InvalidArgument`；可控 DB 故障（nil
    repository）→ `Internal` 固定 `"internal error"` 不泄漏细节；
  - List：55 条个人行 + 3 条 workspace 行；默认/0/负 limit 返回 50 条且
    `created_at DESC`；`limit=3` 截断；`MaxInt32` 返回全部 55 条；个人空间只
    返回本人 + `workspace_id IS NULL`；团队空间成员共享且排除个人/其他
    workspace；空结果为空 repeated；列表字段回读。

运行：

```bash
go test -timeout 300s -count=1 ./internal/domain/model/... ./internal/kernel/...
go vet ./internal/domain/model/...
golangci-lint run ./internal/domain/model/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen && make gen-check
```

## 8. 限制 / 不在本任务范围

- 查询 RPC 已暴露（`GetTracing` / `ListRecentTracings`），但未在基线 tRPC
  router 中存在对应 procedure；这是按任务要求为 649 模型查询能力补齐的原生
  ConnectRPC 契约。
- `Record`、generateObject hook、S3 store 默认选择、CLI/viewer 等不在本层范围；
- `Record`、generateObject hook、S3 store 默认选择、CLI/viewer 等不在本层范围；
  模型运行时调用实际写入 `TracingService.Record`（tracing 中间件持久化调用记录）仍由后续
  L4 运行时任务完成；本服务的 edge 挂载与查询/反馈 RPC 已交付。
- edge authn 接线与 HTTP 路由注册已完成：`internal/edge/assembly/runtime.go`
  挂载本 handler；`scope.go` 保持 `llmGenerationTracing` 对受限 API Key 的
  blocked 语义。
- 当前 `tracing` 表没有 `visibility` 列，团队作用域是 workspace 级（与基线
  `buildWorkspaceWhere` 一致），不额外校验调用者是否为 workspace 成员；成员资格
  路由守卫属于未来 edge/identity 集成。
- `score` 在 proto 为 `double`，服务/DB 使用十进制字符串与 PostgreSQL
  `numeric(3,2)`；本层按 `strconv.FormatFloat(..., 'f', -1, 64)` 转最短十进制表示，
  最终以 DB 列 scale（2 位小数）舍入为准，与基线 Drizzle 数值写入语义一致。
  `cost_usd` / `feedback_score` 在查询响应中始终以十进制字符串返回，不经过
  float64。
- handler 在前置校验中拒绝 `score` 的 NaN/Inf（基线 JSON 无法表达）；`data`
  中的非有限数字若通过二进制 protobuf 传入会在 JSON 编码阶段失败并映射为
  `Internal`；同理响应 `Struct` 含无法转 JSON 的 Go 值时映射为 `Internal`。
- 未做游标分页：`ListRecentTracings` 只暴露基线 `listRecent(limit)` 的
  `created_at DESC LIMIT` 语义，没有 offset/cursor。

## 9. 业务 API（LOBE-822）

### 9.1 文件与 RPC

| 文件 | 职责 |
| --- | --- |
| `model_handler.go` / `model_mapping.go` | `ModelService`（22 RPC）：provider 目录与用户配置（8）、model 目录与能力/配置（14，含 reasoning config） |
| `generation_handler.go` / `generation_mapping.go` | `GenerationService`（9 RPC）：generation 状态、batch 列表/游标分页、topic 列表/创建/改名/可见性、async task 查询 |
| `usage_handler.go` / `usage_mapping.go` | `UsageService`（4 RPC）：日期区间/按月/按日分组 usage 查询 |
| `business_service.go` | 三个 handler 消费的 app 接口（编译期断言 `*app.CatalogService` / `*app.GenerationService` / `*app.UsageService` 满足） |
| `actor_helpers.go` | 统一 actor 解析与受限 API Key 的 keyVaults 读取判定 |
| `business_errors.go` | `app.ServiceError` → Connect code 映射 |
| `business_contract_test.go` | 无 DB 契约测试：认证矩阵、请求/响应映射、presence 语义、错误码与内部错误脱敏 |
| `business_pg_test.go` | 真实 PG17 全链路测试（临时库 `lobe_native_model_api_*`）：catalog、generation、usage |

`ModelService` 的 provider/model RPC 把 N-0.3 contract map 中原本拆分的
`AiProviderService` / `AiModelService` 收敛为单一顶层聚合契约，消除 Layer 0
空占位；RPC 名称与基线 procedure 语义一一对应。

### 9.2 关键语义

- **Actor/scope**：请求不携带 `user_id` / `workspace_id`；个人空间
  `user_id = caller AND workspace_id IS NULL`，团队空间按 `workspace_id` 匹配
  （topic 额外叠加 `visibility`：public/NULL 全员可见，private/owner 仅创建者）。
- **keyVaults 加密**：`CreateProvider` / `UpdateProviderConfig` 使用
  `platform/crypto.KeyVaultsGateKeeper` AES-GCM 加密写入；`GetProvider` /
  `UpdateProvider` 解密返回；受限 API Key（非 nil 且不含 `*` 的 scopes）不返回
  `key_vaults`。未配置 gateKeeper 时写路径 fail-closed
  （`failed_precondition`），读路径按基线回落空 map。
- **provider 自动初始化**：`GetProvider` 对内置 provider（`providers` 嵌入
  清单命中）在缺行时插入最小 builtin 行（基线 `getAiProviderById`）。
- **model 写语义**：`CreateModel` 对 preference-only 壳（仅 `config.chatConfig`）
  走提升而非冲突；重复普通模型返回 `already_exists`。`UpdateModel` 对 `config`
  做 `COALESCE(config,'{}') || excluded.config` 浅合并。`BatchUpdateModels` 复刻
  基线去重（`:image`/`:decision` 生成模型保留最后一个）与 builtin 保护 CASE；
  `ClearRemoteModels` 先把带 `chatConfig` 的 remote 行降级为 preference-only 壳
  再删其余 remote 行。
- **reasoning config**：`Get/UpdateModelReasoningConfig` 固定个人作用域
  （`workspace_id IS NULL`，跨 workspace 共享）；`UpdateModelReasoningConfig`
  先按 `model/core` 移植的 `translateLegacyReasoningConfig` 把旧 effort key 迁移为
  `reasoningEffort`，仅持久化 `reasoningEffort` / `reasoningMode`，并在写入
  `reasoningEffort` 时从既有 `chatConfig` 剔除 legacy keys。
- **generation 状态**：`GetGenerationStatus` 先执行 298s timeout 检查，再读
  async task；`success` 时返回 transform 后的 generation（asset/config URL 经
  `app.FileURLResolver`，默认 identity；组装层当前未配置 S3 签名/代理，见 §9.3），
  `error` 时返回 task error；`requestedModelId` / `previousGenerationId` 从
  task metadata 读取。
- **cursor**：`ListRecentGenerationBatches` 使用 opaque base64url
  `(created_at 毫秒, id)` keyset；未设置/0 limit 默认 30，范围 1..100。
- **usage**：`FindUsageRecordsByDateRange` / `FindByMonth` 从 `messages`
  派生（`role='assistant'`、排除 copied 与回收站父 topic）；date-only 结束日期
  按基线推进一天。`FindAndGroupByDay` 补齐当月每一天（含最后一天，修正基线
  `isBefore(endOfMonth date-only)` 漏掉月末的 off-by-one）。
- **topic 写侧守卫**：`UpdateGenerationTopic` 在 workspace 模式仅创建者或
  workspace primary owner 可改；`SetGenerationTopicVisibility` 仅创建者可调且
  必须在 workspace 上下文（个人模式 `failed_precondition`），已是目标可见性时
  幂等返回成功。

### 9.3 明确未实现 / 延后（详见交付报告）

- `checkProviderConnectivity`：需要真实外部 provider 网络调用（L4）。
- `getAiProviderRuntimeState` / `getProviderBindingRuntime`：依赖内置 model card
  目录合并、hidden-model/redirect 业务过滤与 heterogeneous binding 探测。
- `getAiProviderModelList` 的内置 model card 合并：Go 构建只嵌入 provider 清单，
  未嵌入 `model-bank` 模型卡片目录；`ListModels` 返回持久化行。
- `providerCardDeclaresEffort` 完整卡片判定：仅保留基线特例
  `providerId == "lobehub"`，其余按“卡片未声明 effort”迁移 legacy key。
- generation 删除（`deleteGeneration` / `deleteGenerationBatch` / `deleteTopic`）、
  `updateTopicCover`：依赖对象存储删除 / 封面上传（S3）。
- `getVideoAvgLatencies`：依赖视频运行时延迟缓存（Redis/运行时）。
- usage 的 `getAgentUsageStats` / `getAgentProfileStats`：依赖 agent 域
  `agent_operations` 聚合、heterogeneous billing 分类与成本对账。
- `ListGenerationBatches` 的 `type` 参数按基线只影响视频延迟补充；当前校验后
  忽略。
