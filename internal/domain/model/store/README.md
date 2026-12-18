# Model Store（`internal/domain/model/store`）

本目录的 `llm_generation_tracing` 持久化层：sqlc 生成代码 + `TracingRepository`
适配器。

## 文件

- `db.go`、`models.go`、`llm_generation_tracing.sql.go`：`sqlc generate` 生成，
  **不要手改**。`sqlc.yaml` model 块使用 `schema: db/schema.sql`、
  `queries: db/queries/model`、`sql_package: pgx/v5`、
  `emit_pointers_for_null_types: true`、`rename: _id: AltID`（`ai_models` 同时有
  `id` 与 `_id` 列，若不重命名会生成重复字段）。
- `repository.go`：`TracingRepository`，实现 `tracing.Repository`。
- `doc.go`：包说明。

## SQL 查询 → 表列映射

SQL：`db/queries/model/llm_generation_tracing.sql`；表：`public.llm_generation_tracing`
（`db/schema.sql:3224-3258`）。

| 查询 | 作用 | 关键映射 |
| --- | --- | --- |
| `InsertTracing :one` | 插入摘要行并返回 `id, created_at` | 全部可写列；`metadata` 由适配器把 nil 写成 `{}`；`cost_usd` 用 `pgtype.Numeric`；`id` 为空时适配器生成 UUID |
| `UpdateTracingStorage :execrows` | 按 `id` 回写 `storage_key + metadata` | 与基线服务一致，不带 ownership 条件；nil `storage_key` 写 SQL NULL；nil metadata 写 `{}` |
| `UpdateTracingFeedback :execrows` | 按 `id + scope` 更新反馈 | `feedback_data` 为 `COALESCE($n::jsonb, feedback_data)`（nil 保留旧值）；`feedback_score` 为 nil 时写 NULL；`feedback_updated_at` 来自服务时钟 |
| `FindTracingByID :one` | 按 `id + scope` 读取整行 | `pgx.ErrNoRows` → `(nil, nil)`；UUID/numeric/jsonb/timestamptz 转换为领域类型 |
| `ListRecentTracing :many` | 按 `id + scope` 取最近行 | `ORDER BY created_at DESC LIMIT $limit`；limit ≤ 0 默认 50 |

Scope 谓词（`packages/database/src/utils/workspace.ts:142-157`）：

```sql
(($workspace::text IS NULL AND user_id = $user AND workspace_id IS NULL)
 OR ($workspace::text IS NOT NULL AND workspace_id = $workspace::text))
```

- 个人空间（workspace 空/空白）：`user_id = caller AND workspace_id IS NULL`
- 团队空间：`workspace_id = caller workspace`（表无 visibility 列，基线不再按
  `user_id` 过滤，任何同 workspace 成员可见/可回写）

## 类型与精度

- `uuid`：sqlc 生成 `pgtype.UUID`；适配器用 `github.com/google/uuid` 严格解析并转成
  规范小写字符串。`parent_tracing_id` 的 NULL 映射为 nil。
- `numeric(12,8)`（`cost_usd`）与 `numeric(3,2)`（`feedback_score`）：sqlc 生成
  `pgtype.Numeric`；领域/API 使用十进制字符串，不经过 `float64`。Postgres 按列 scale
  舍入，读取时保留数据库尺度（`0.001` → `0.00100000`，`1` → `1.00`）。
- `jsonb`：sqlc 生成 `[]byte`；适配器用 `encoding/json` 编解码 `map[string]any`。
  SQL NULL 解码为 nil map，`{}` 解码为非 nil 空 map。
- `timestamptz`：`pgtype.Timestamptz` ↔ `time.Time`（Postgres 微秒精度）。
- `integer`：`*int32`；`boolean`：`bool`；`text`：`string` / `*string`（由
  `emit_pointers_for_null_types` 生成）。

## 错误与并发

- 构造：`NewTracingRepository(db DBTX)`，`db` 可为 `*pgxpool.Pool`、`pgx.Tx` 或任意
  满足生成 `DBTX` 的执行器。未注入 DB 时所有方法返回 `ErrNilDB`。
- 所有底层错误原样 `%w` 包装，不吞错；`context` 取消/超时通过错误链保留
  （`errors.Is(err, context.Canceled)`）。
- repository 无状态，连接池/事务注入后天然并发安全；事务场景可直接传 `pgx.Tx`。

## 生成物校验与测试

```bash
sqlc generate
git diff --exit-code -- internal/domain/model/store
go test -count=1 ./internal/domain/model/...
```

`repository_test.go` + `main_test.go` 在真实 PostgreSQL 17 上为每个测试包创建唯一
临时库、执行全部 Goose 迁移，覆盖 insert/find 全字段往返、numeric scale 精度、
storage/metadata 更新、feedback 语义（data 保留、score 清空、团队 workspace 作用域、
个人 user 隔离）、list 排序/limit/作用域、nil DB 与 context 取消；结束时 drop 临时库
并断言无残留库（无 skip）。
