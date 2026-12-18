# model API — `LLMGenerationTracingService` ConnectRPC handler

本目录把 `lobehub.v1.model.LLMGenerationTracingService` 的 `RecordFeedback` RPC
接通到 Layer 2B app 层 `internal/domain/model/app/tracing` 的
`TracingService.RecordFeedback`。业务规则（校验、作用域谓词、错误语义、DB
更新）在 `../app/tracing` 与 `../store`，本层只做协议适配：生成接口实现、请求
校验与映射、响应映射、错误码翻译、actor 注入消费。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `llm_generation_tracing_handler.go` | `LLMGenerationTracingHandler`：实现生成的 ConnectRPC handler 接口、`NewLLMGenerationTracingHandler(service)`、`Handler`/`Mount` 挂载辅助、`RecordFeedback` 与 actor 解析 |
| `service.go` | 本层消费的 `Service` 接口（`*tracing.TracingService` 满足）；协议测试可用 fake 替换 |
| `mapping.go` | `FeedbackSignal` 枚举映射、optional `double score` → 十进制字符串（校验 `[-1, 1]` 与 NaN/Inf） |
| `errors.go` | `tracing` 类型化错误 → `connect.Code` 映射；Internal/未知错误固定通用消息，不泄漏 cause |
| `doc.go` | 包注释 |

## 2. Proto 契约与 RPC 映射

`proto/lobehub/v1/model/llm_generation_tracing.proto`（`package lobehub.v1.model`）：

- service `LLMGenerationTracingService`
  - `rpc RecordFeedback(RecordFeedbackRequest) returns (RecordFeedbackResponse)`
- `RecordFeedbackRequest`：
  - `tracing_id`（string，UUID；对应基线 `tracingId: z.string().uuid()`）
  - `signal`（enum `FeedbackSignal`：`UNSPECIFIED=0` / `POSITIVE=1` / `NEGATIVE=2` /
    `NEUTRAL=3`，对应基线 `'positive' | 'negative' | 'neutral'`）
  - `source`（string，非空；对应基线 `source: z.string().min(1)`）
  - `optional double score`（存在性保留：未设置 → service `Score == nil` 清空
    DB 列为 NULL；设置 → 校验并在 `[-1,1]` 内转十进制字符串）
  - `google.protobuf.Struct data`（message 字段天然带存在性：未设置 → service
    `Data == nil`，SQL `COALESCE` 保留旧 `feedback_data`；显式空对象 → 非 nil 空
    map，写入 `{}`）
- `RecordFeedbackResponse{ bool ok = 1; }`，成功恒为 `ok=true`。
- 请求不包含任何 `user_id`/`workspace_id` 字段；actor 与 workspace 只从
  `kernel.ActorContextFrom(ctx)` 派生，请求体与 `X-User-Id` / `X-Workspace-Id`
  等头均不影响身份与作用域。

调用链：

| Proto RPC | 请求 → service | 调用 | 响应 |
| --- | --- | --- | --- |
| `RecordFeedback` | `tracing_id` 原样、`signal`→`FeedbackSignal`、`source`、`score`→`*string`、`data`→`map[string]any` | `RecordFeedback(ctx, actor.UserID(), actor.WorkspaceID(), tracingID, tracing.FeedbackParams)` | `RecordFeedbackResponse{ok: true}` |

`tracing.Service.RecordFeedback` 内部继续做基线等价的入参校验与 UUID 归一化；
`kernel.ActorContext.WorkspaceID()` 原样传入，由 service 的 `newScope` 消费者按
基线 `normalizeWorkspaceId` 归一化（空/全空白 → personal `workspace_id IS NULL`）。

## 3. 基线 file:line 对照

基线 checkout：`/home/hardy/Workspace/LobeHub/lobehub`（LOBE-608 冻结 commit）。

| 主题 | 基线 | 本层 / 依赖层 |
| --- | --- | --- |
| tRPC `recordFeedback` procedure | `apps/server/src/routers/lambda/llmGenerationTracing.ts:23-69` | `llm_generation_tracing_handler.go:RecordFeedback` |
| 入参 zod 校验 | `apps/server/src/routers/lambda/llmGenerationTracing.ts:26-42` | handler 校验 + `tracing/service.go:validateFeedbackParams`、`:RecordFeedback` UUID 校验 |
| 身份/workspace 来自 ctx | `apps/server/src/routers/lambda/llmGenerationTracing.ts:46-56` | `kernel.ActorContextFrom(ctx)` |
| 成功返回 `{ok:true}` | `apps/server/src/routers/lambda/llmGenerationTracing.ts:67` | `RecordFeedbackResponse{Ok: true}` |
| tRPC 错误翻译 | `apps/server/src/routers/lambda/llmGenerationTracing.ts:57-66` | `errors.go:mapServiceError` |
| 服务 `recordFeedback` | `apps/server/src/services/llmGenerationTracing/index.ts:200-243` | `app/tracing/service.go:RecordFeedback` |
| `LLMGenerationFeedbackError` | `apps/server/src/services/llmGenerationTracing/index.ts:246-259` | `app/tracing/errors.go:Error` / `Kind` |
| DB `updateFeedback` | `packages/database/src/models/llmGenerationTracing.ts:117-133` | `store/repository.go:UpdateTracingFeedback` + `db/queries/model/llm_generation_tracing.sql` |
| ownership 谓词 | `packages/database/src/models/llmGenerationTracing.ts:64-69`、`packages/database/src/utils/workspace.ts:136-177` | `tracing/service.go:newScope`、SQL scope 条件 |
| 表结构 | `packages/database/src/schemas/llmGenerationTracing.ts:33-116`；`db/schema.sql:3224-3258` | `db/schema.sql` / `store` |
| 基线 router 行为测试 | `apps/server/src/routers/lambda/__tests__/llmGenerationTracing.test.ts` | `llm_generation_tracing_handler_test.go`、`llm_generation_tracing_pg_test.go` |

## 4. Actor 来源与中间件接线

- `kernel.WithActorContext(ctx, actor)` 把认证层产出的不可伪造 `*kernel.ActorContext`
  注入请求 context；`kernel.ActorContextFrom(ctx)` 供 handler 读取。context key 为未导出类型，
  外部不能用字符串 key 伪造。
- Handler 每个 RPC 先 `resolveActor(ctx)`：
  - context 无 actor、actor 为 `anonymous`（无 UserID）或 `webhook`（无 UserID）或
    principal 非法/缺 UserID → `CodeUnauthenticated`（不调用 service）；
  - 否则直接取 `actor.UserID()` 与 `actor.WorkspaceID()` 调用 service。
- 本服务不做 workspace membership/RBAC 解析；基线 `recordFeedback` 只按
  `userId`/`workspaceId` 构造 ownership 谓词（团队空间按 `workspace_id` 匹配、不按
  `user_id` 过滤；个人空间 `user_id = caller AND workspace_id IS NULL`），与
  `app/tracing` 实现一致。若后续需要成员资格校验，由 edge 中间件或后续任务补充。
- 当前 edge 路由尚未挂载本服务；后续在 Hono/Connect 边缘路由为请求运行
  `authn.Authenticator.Authenticate` 后，把 `AuthOutcome.Actor` 通过
  `kernel.WithActorContext(r.Context(), outcome.Actor)` 注入即可：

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

API key scope 校验等授权维度属于未来 edge 中间件，handler 当前不读 `APIKeyScopes`。

## 5. 错误码映射

| 条件 | 来源 | ConnectRPC code | 消息 |
| --- | --- | --- | --- |
| 缺 actor / 匿名 / webhook / 无 UserID / 非法 principal | handler `resolveActor` | `CodeUnauthenticated` | `"authentication required"` |
| 请求为空；缺/非法 UUID `tracing_id`；`signal` unspecified/未知；`source` 空；`score` 缺失？否（可选）；`score` 越界或 NaN/Inf | handler 前置校验 | `CodeInvalidArgument` | 安全校验消息（如 `"tracingId must be a valid UUID"`、`"signal is required"`、`"source must not be empty"`、`"score must be a decimal number between -1 and 1"`） |
| service `ErrInvalidInput`（例如 UUID 形式/service 二次校验失败） | `tracing.ErrorKindInvalidInput` | `CodeInvalidArgument` | `err.Error()`（service 固定安全文案） |
| 不存在 / 不属于当前 actor 的 user/workspace 作用域 | `tracing.ErrorKindNotFound` | `CodeNotFound` | `"tracing row not found"`（service 安全文案） |
| DB 故障（`ErrDBFailure`，含连接/查询/上下文取消失败） | `tracing.ErrorKindDBFailure` | `CodeInternal` | 固定 `"internal error"`，不携带 cause/SQL/元数据 details |
| 非 `*tracing.Error` / 未知错误 | — | `CodeInternal` | 固定 `"internal error"` |
| 成功（row 实际匹配并更新） | service 返回 nil | OK | `RecordFeedbackResponse{ok: true}` |

handler 产生的错误同样只用 `connect.NewError(code, errors.New(message))`，不附加
任何 cause 或 metadata details。

## 6. 生成与工具固定版本

- `proto/buf.gen.yaml` 已包含 `protoc-gen-go`、`protoc-gen-go-grpc`、
  `protoc-gen-connect-go`、`protoc-gen-es`、`protoc-gen-connect-es`、
  `protoc-gen-prost`、`protoc-gen-tonic`；新增 proto 由 `make gen` 一次生成
  `gen/go`（protobuf + gRPC + ConnectRPC，`gen/go/lobehub/v1/model/modelv1connect/llm_generation_tracing.connect.go`）、
  `gen/ts`、`gen/rust`。
- 工具版本固定在 `Makefile`（`buf v1.76.0`、`protoc-gen-connect-go v1.21.1` 等）；
  `make gen-check` 校验生成物与提交内容零差异。
- `buf lint`（STANDARD，除已声明的 `PACKAGE_VERSION_SUFFIX`）与
  `buf breaking --against buf.baseline.bin` 通过；新增文件不破坏 Layer 0 基线。

## 7. 测试

- `llm_generation_tracing_handler_test.go`（无 DB，不 skip）：真实
  `LLMGenerationTracingHandler` + Connect Go client 经 `httptest`/h2c 覆盖：
  - 成功路径参数透传（userId/workspaceId/tracingId/signal/source/score/data）、
    三种 signal、score 边界 `-1`/`1`、personal 空 workspace；
  - `data` 未提供 vs 显式空对象 vs 填充对象，`score` 未提供 vs 提供；
  - 伪造 `X-User-Id`/`X-Workspace-Id` 头不能覆盖 actor 身份；
  - protojson 字段名（camelCase）与响应 `{"ok":true}` 往返；
  - 未认证矩阵（无 actor、anonymous、webhook）不调用 service；
  - 校验矩阵（缺/非法 UUID、unspecified/未知 signal、空 source、score 越界/
    NaN/±Inf）全部 `InvalidArgument` 且不调用 service；
  - service 返回 NotFound/InvalidInput/DBFailure/未知错误 → Connect code 映射，
    Internal 消息固定且不泄漏 cause/SQL；
  - nil request / nil service / nil handler 不 panic。
- `llm_generation_tracing_pg_test.go` + `main_test.go`（真实 PG17，不 skip）：测试前
  创建唯一临时库 `lobe_native_model_api_<pid>_<token>_main`，经
  `internal/platform/postgres/migrate.Up` 应用全量迁移，测试后
  `DROP DATABASE ... WITH (FORCE)` 并检查无残留（不触碰既有库）。通过真实
  `kernel.ActorContext` HTTP 中间件 → handler → `tracing.Service` → `store` 全链路验证：
  - 成功写入 feedback（signal/source/score/data/updated_at）、重复更新语义
    （省略 data 保留旧 JSON、省略 score 清 NULL、显式空对象覆盖为 `{}`）；
  - 团队空间按 workspace 共享（同 workspace 另一用户可更新）、跨 workspace
    `NotFound`、个人空间按 user + `workspace_id IS NULL` 隔离、未知 UUID
    `NotFound`、失败尝试不篡改行；
  - 伪造请求头不能跨作用域；
  - 非法输入不篡改 DB；
  - 可控 DB 故障（nil repository）→ `Internal` 固定 `"internal error"` 且不泄漏
    `nil database`/SQL/pgx 细节。

运行：

```bash
go test -timeout 300s -count=1 ./internal/domain/model/... ./internal/kernel/...
go vet ./internal/domain/model/...
golangci-lint run ./internal/domain/model/...
go build ./...
make gen && make gen-check
```

## 8. 限制 / 不在本任务范围

- 只暴露基线 tRPC 唯一的 tracing 公开 API `recordFeedback`；`FindByID` /
  `ListRecent` 仍是 app 层内部能力，尚未定义 proto/ConnectRPC。
- `Record`、generateObject hook、S3 store 默认选择、CLI/viewer 等不在本层范围；
  `TracingService` 装配进模型运行时中间件由后续任务完成。
- edge authn 接线与 HTTP 路由注册（Hono/Connect 边缘路由挂载本 handler）由后续
  任务负责；本任务只提供可 `Mount` 的 handler 与测试。
- 当前 `tracing` 表没有 `visibility` 列，团队作用域是 workspace 级（与基线
  `buildWorkspaceWhere` 一致），不额外校验调用者是否为 workspace 成员；成员资格
  路由守卫属于未来 edge/identity 集成。
- `score` 在 proto 为 `double`，服务/DB 使用十进制字符串与 PostgreSQL
  `numeric(3,2)`；本层按 `strconv.FormatFloat(..., 'f', -1, 64)` 转最短十进制表示，
  最终以 DB 列 scale（2 位小数）舍入为准，与基线 Drizzle 数值写入语义一致。
- handler 在前置校验中拒绝 `score` 的 NaN/Inf（基线 JSON 无法表达）；`data`
  中的非有限数字若通过二进制 protobuf 传入会在 JSON 编码阶段失败并映射为
  `Internal`。
