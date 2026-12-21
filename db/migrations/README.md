# `db/migrations/` — 单一 Goose SQL 迁移链

本目录是全仓库唯一的 SQL 迁移源（spec §3.1）。迁移由 `github.com/pressly/goose/v3` 管理，
Go 侧运行器在 [`internal/platform/postgres/migrate`](../../internal/platform/postgres/migrate)，
通过 `db/migrations/embed.go` 的 `go:embed` 把本目录的 `*.sql` 编进二进制，运行时不读磁盘。

## 文件

| 文件 | 版本 | 内容 |
| --- | --- | --- |
| `00001_extensions.sql` | 1 | `vector`（必需）与 `pg_search`（可选，见下）扩展 |
| `00002_baseline.sql` | 2 | 由 N-0.4 交付的 `db/schema.sql` 清洗而来的完整 Schema（268 业务表） |
| `00020_river.sql` | 20 | River 队列运行表（`river_job` 等 5 张表） |
| `00021_workspace_audit_append_only.sql` | 21 | `workspace_audit_logs` 的 append-only 触发器；不改变冻结列，保留 workspace FK 级联 |
| `00022_workflow_scheduler.sql` | 22 | workflow 调度持久化状态：`workflow_runs`、`workflow_dead_letters`、`workflow_cron_ticks`（River 仍为 `00020_river.sql`） |
| `embed.go` | — | `//go:embed *.sql`，向运行器暴露 `migrations.FS` |

基线来源：`db/schema.sql`（N-0.4，24,017 行，sha256
`9b01a406630a12455fce08a987da3f0f6575c9a8a9945fbfeeafb7cebe78a9a8`），即冻结基线
`5270b46b30a` 上 250 条 upstream + 3 条 fork Drizzle 迁移在空 PostgreSQL 17 上的 `pg_dump` 快照
（`public` 266 表 + `hardy` 2 表 = 268 业务表）。

## 清洗规则（`00002_baseline.sql`）

1. **不含 drizzle 记账表**：`schema.sql` 已用 `--exclude-schema=drizzle` 导出，
   `drizzle.__drizzle_migrations` / `drizzle.__lobehub_fork_migrations` 不在基线内。
   存量库的历史记录由 Go 侧桥接逻辑读取（见「存量桥接」），不会写进基线。
2. **保留 `public` + `hardy` schema**：`CREATE SCHEMA hardy;` 与两张 fork 表保留；
   `nextauth_*` 等基线遗留表按 N-0.4 结论原样保留，删除留给后续独立迁移。
3. **去掉 pg_dump 噪声**：删除 `\restrict` / `\unrestrict` psql 元命令（N-0.4 导出时已移除）、
   会话级 `SET ...`、`SELECT pg_catalog.set_config('search_path', '', false)`、
   `SET default_tablespace` / `SET default_table_access_method`；`--no-owner --no-privileges`
   导出所以没有 `ALTER ... OWNER` / `GRANT` / `REVOKE`。
4. **扩展拆到 `00001_extensions.sql`**：
   - `vector`（pgvector，schema `public`）是必需扩展，直接创建；
   - `pg_search`（ParadeDB BM25，schema `paradedb`）按 spec §5.3 与 N-0.4 §8.8 是**可选**扩展。
     原 Drizzle 链（`0090` / `0093` / `0205`）在扩展可用时安装、不可用时跳过 BM25 索引；
     这里保持同一口径：`CREATE SCHEMA IF NOT EXISTS paradedb` + 仅在 `pg_available_extensions`
     列出 `pg_search` 时尝试安装，安装失败（`insufficient_privilege` / `feature_not_supported`）
     只 `RAISE NOTICE` 不中断。`paradedb` 是 `pg_search` 的宿主 schema（扩展控制文件要求它存在）。
5. **15 个 BM25 索引加扩展守卫**：`00002_baseline.sql` 里每个 `CREATE INDEX ... USING bm25 ...`
   都包在 `DO $$ ... IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_search') THEN
   EXECUTE $bm25$ ... $bm25$; END IF; END $$;` 中，语义与原 Drizzle 迁移一致，
   无 ParadeDB 的 PostgreSQL 17 也能跑通基线。
6. **Goose 注解**：文件以 `-- +goose Up` 开头；16 个语句（1 个 `CREATE FUNCTION` + 15 个
   BM25 `DO` 块）内部含行尾分号，goose 的解析器按行尾分号切分语句，因此按 goose 约定用
   `-- +goose StatementBegin` / `-- +goose StatementEnd` 包裹。单文件默认在事务中执行。

基线只做「快照重放」，不含任何历史顺序语义。后续 Schema 变更请在 `db/migrations/` 增加
版本号 ≥ 3 的新文件（`00003_xxx.sql`），不要编辑 `00001`/`00002`；`goose_db_version`
记录版本，重复 `Up` 不会重放已应用版本。

## 迁移运行器（Go）

`internal/platform/postgres/migrate` 提供：

```go
migrate.Up(ctx, db)                                  // 自动判定新库 / 存量库
migrate.UpWithOptions(ctx, db, migrate.Options{...}) // 显式开关 + 结果回执
```

`Options.LegacyBridge`：

| 模式 | 行为 |
| --- | --- |
| `LegacyBridgeAuto`（`Up` 默认） | 两张 Drizzle 记录表都不存在 → 视为新库，正常执行 00001/00002；都存在且校验通过 → 桥接（只 stamp，不跑 DDL）；只存在一张或记录不符 → 返回 `ErrLegacyBridge` |
| `LegacyBridgeDisabled` | 不做桥接检测，按普通 goose `Up` 执行 |
| `LegacyBridgeRequired` | 必须存在完整的 Drizzle 历史，否则在跑任何 DDL 前拒绝 |

### 存量桥接（`legacy.go`）

既有库跑过两条 Drizzle 链（upstream 250 条 → `drizzle.__drizzle_migrations`，fork 3 条 →
`drizzle.__lobehub_fork_migrations`），其 Schema 与基线快照等价。桥接流程：

1. 只读校验两表（不写库）：
   - 记录数必须为 pinned 值：upstream **250**、fork **3**（来自 `meta/_journal.json`，
     不使用目录 glob；磁盘上的孤立草稿 `0065_add_document_fields.sql` 不计入）；
   - 每条记录 `hash` 非空（Drizzle 写入的是迁移文件 sha256）；
   - 最新一条（`ORDER BY id DESC LIMIT 1`）的 hash 必须等于 pinned 链尾哈希：
     - upstream `dcc5d03882383b68216e93eec3348dda013f870421d9c194b1e1a775717208d9`
       （`0249_topic_analyses_add_review.sql`）
     - fork `593b13a5f36c4437ed23473991b5fddd1a4a396cb13ffc59dbf8e0be23aff7f5`
       （`0002_messages_personality_cursor_index.sql`）
2. 任一校验失败 → 返回包装了 `ErrLegacyBridge` 的明确错误（缺表、记录数不符、空 hash、
   链尾 hash 不符），**不创建 `goose_db_version`、不 stamp、不执行 DDL**。
3. 校验通过 → 在一个事务里用 goose 自己的 postgres store 创建 `goose_db_version`（若不存在，
   含 version 0 行）并插入 `BaselineVersions`（1、2），随后调用 `provider.Up(ctx)` 应用任何
   后续版本（当前没有，等效 no-op）。**绝不重放 baseline DDL**。
4. 再次 `Up`：goose 看到版本已应用 → no-op，`goose_db_version` 不新增行。

`goose_db_version` 位于 `public`（goose 默认表名），因此带记账表的库在 `public` 有 267 张表
（266 业务表 + 1 记账表）；统计业务表时按表名排除它。

## 00023_agent_runtime_execution.sql（version 23）

L4A-3 AgentRuntime 执行器所需持久化表（3 张，public schema）：

- `operation_leases`：`operation_id` 主键、`owner_id`、严格递增 `fencing_token`、
  `expires_at`；PG 原子抢占/过期接管，持有者以 `(owner_id, fencing_token)` 做写入 fencing。
- `operation_runtime_states`：`operation_id` 主键、`state jsonb`（完整 `AgentState`）、
  `step_count`、`status`、`wait_kind`/`wait_token`/`timeout_at`（`waiting_human` /
  `waiting_device` 挂起与超时收割）以及最近一次 lease owner/fencing token。
  Redis `AgentStateManager` 作为热缓存镜像该状态。
- `operation_messages`：`(operation_id, message_id)` 主键的 MessageStore 备份表。

应用 00023 后 business table 数为 **277 public**（266 基线 + 5 River + 3 workflow + 3
agent runtime）+ 2 hardy，goose 版本链 1/2/20/21/22/23。

## 测试

真实 PostgreSQL 17 集成测试（本机 Docker 容器 `lobe-postgres`，`paradedb/paradedb:latest-pg17`；
每个用例创建独立临时库 `lobe_native_mig_test_*`，`TestMain` 结束前核对并删除，不触碰其他库；
连接参数解析顺序与 L1-2 一致：`LOBE_NATIVE_TEST_POSTGRES_DSN` → 默认
`postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable` → `POSTGRES_PASSWORD` →
`docker inspect lobe-postgres` 的容器配置密码）。

```bash
# 全部迁移集成测试（约 5 秒）
go test ./internal/platform/postgres/migrate -v -count=1

# 只跑空库 / 存量桥接 / 拒绝用例
go test ./internal/platform/postgres/migrate -run TestUpFreshDatabase -v -count=1
go test ./internal/platform/postgres/migrate -run TestUpLegacyDrizzleBridge -v -count=1
go test ./internal/platform/postgres/migrate -run 'TestLegacyDrizzleBridgeRejectsIncompleteHistory|TestLegacyBridgeRequiredRejectsFreshDatabase' -v -count=1

# lint 与仓库门禁
golangci-lint run ./internal/platform/postgres/migrate/... ./db/migrations/...
make gen-check && make lint && make build
```

覆盖内容：

- `TestUpFreshDatabase`：空库 `Up` → 274 public 表（266 基线业务表 + 5 张 River 表 +
  3 张 workflow 调度表）与 2 张 hardy 表、24 张回收站表 `is_deleted` 可空且无默认、
  `goose_db_version` 记录版本 1/2/20/21/22、扩展与 15 个 BM25 索引、
  workspace audit append-only 触发器存在；再次 `Up` 无操作（关系 OID 与记录行不变）；
  `LegacyBridgeDisabled` 在已迁移库 no-op。
- `TestUpLegacyDrizzleBridge`：用 `scripts/native-db/drizzle_chain_sql.py` 在另一空库重放
  N-0.4 的 upstream + fork Drizzle 链（写入 `drizzle.*` 记录表）→ 桥接 → 断言
  `LegacyBridge=true`、`Stamped=[1,2]`、`Applied=[20,21,22]`、1,767 个既有关系 OID 完全不变
  （没有 DDL/对象重建）、274 public 表 + 2 hardy 表、goose 版本 1/2/20/21/22、Drizzle 记录
  保持 250/3；随后 `Up` 幂等。
- `TestLegacyDrizzleBridgeRejectsIncompleteHistory`：8 个拒绝场景（缺 fork 表、缺 upstream 表、
  两表为空、upstream 少 1 条、fork 少 1 条、hash 为空、upstream 链尾 hash 不符、fork 链尾
  hash 不符）均返回 `ErrLegacyBridge`，且不创建 `goose_db_version`、不产生任何 public 表。
- `TestLegacyBridgeRequiredRejectsFreshDatabase`：`LegacyBridgeRequired` 在空库拒绝。

## 已知边界

- 基线对应冻结 commit `5270b46b30a` 的 Drizzle 链；若后续上游增加 Drizzle 迁移，
  需重新导出 `db/schema.sql`、重算 pinned 哈希并同步更新 `legacy.go` 常量（测试会从
  `meta/_journal.json` 独立计算并校对）。
- N-0.4 §7 记录的基线事实（14 个 naive timestamp、`cost_usd numeric(12,8)`、三种 ID 类型、
  `nextauth_*` 遗留表）在基线中原样保留，规范化属于后续显式迁移。
