# N-0.4 数据库 Schema 基线（Drizzle 全量迁移 → `db/schema.sql`）

- 任务：LOBE-597（N-0.4）
- 冻结基线：`5270b46b30a`（v2.3.9，`hardy-one/lobehub` 的 `next`）
- 交付分支：`refactor/native-db-schema`（独立 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-db-schema`）
- 结论：冻结基线的两条 Drizzle 迁移链在空 PostgreSQL 17 上完整跑通（upstream 250 条 + fork 3 条），已导出可独立还原的 `db/schema.sql`；脚本连续两次从空库重跑产物字节一致（sha256 `9b01a406630a12455fce08a987da3f0f6575c9a8a9945fbfeeafb7cebe78a9a8`）。

## 1. 交付物

| 文件 | 作用 |
| --- | --- |
| `db/schema.sql` | 权威 Schema 快照（24,017 行；`public` + `hardy`；不含 Drizzle 记录表） |
| `scripts/native-db/export-schema.sh` | 一键「删建空库 → 应用两条迁移链 → `pg_dump` → 校验记录/哈希 → 输出摘要」 |
| `scripts/native-db/drizzle_chain_sql.py` | 按 Drizzle `PgDialect.migrate()` 语义把一条迁移链渲染为可回放 SQL（journal 驱动、sha256 哈希、`created_at = journal.when`） |
| `scripts/native-db/audit-schema.sql` | 只读核对查询（表/扩展/对象计数、TRASH_AWARE、时间与 numeric 列、ID 结构、Drizzle 元数据表） |

## 2. 环境与版本

- 数据库：本机 Docker 容器 `lobe-postgres`（镜像 `paradedb/paradedb:latest-pg17`），PostgreSQL **17.11** (Debian 17.11-1.pgdg13+2)，端口 5432；临时库 `lobe_native_schema`（每次运行前重建，不触碰容器内其他库）。
- 扩展：`vector` **0.8.6**（schema `public`）、`pg_search` **0.26.6**（schema `paradedb`，由扩展自身创建）。
- 客户端：容器内 `pg_dump` 17.11；宿主机 `python3` 3.14.10 仅作 SQL 渲染与摘要。
- Drizzle 语义对照：仓库依赖 `drizzle-orm` 0.45.4（`PgDialect.migrate()`）：记录表 `drizzle.<table>` 结构 `id serial pk, hash text not null, created_at bigint`；按 `meta/_journal.json` 顺序读取文件；`hash = sha256(file bytes)`；`created_at = journal entry.when`；待执行链在一个事务内执行；按 `--> statement-breakpoint` 切分语句块。仓库现有 `packages/database/tests/forkMigrations.test.ts` 使用同样两条链与表名（`__drizzle_migrations` / `__lobehub_fork_migrations`）。

## 3. 复现步骤与实测输出

```bash
# 独立 worktree（未改动 lobehub 主 checkout 与 lobehub-native-rewrite）
git -C /home/hardy/Workspace/LobeHub/lobehub worktree add \
  -b refactor/native-db-schema \
  /home/hardy/Workspace/LobeHub/lobehub-native-db-schema 5270b46b30a

cd /home/hardy/Workspace/LobeHub/lobehub-native-db-schema

# 一键：空库 → upstream + fork 迁移 → db/schema.sql → 自检
./scripts/native-db/export-schema.sh

# 核对（只读）
docker exec -i lobe-postgres psql -X -v ON_ERROR_STOP=1 -U postgres \
  -d lobe_native_schema < scripts/native-db/audit-schema.sql
```

可覆盖环境变量：`PG_CONTAINER`（默认 `lobe-postgres`）、`PG_USER`（`postgres`）、`PG_DATABASE`（`lobe_native_schema`，会被重建）、`SCHEMA_FILE`、`DROP_DATABASE_AFTER=1`（结束时删临时库）。

实测摘要（两次连续重跑，退出码均为 0，输出一致）：

```text
[export-schema] recreating empty database lobe_native_schema on lobe-postgres (PostgreSQL 170011)
[export-schema] applying upstream chain (.../packages/database/migrations -> drizzle.__drizzle_migrations)
[export-schema]   250 migrations recorded, latest 0249_topic_analyses_add_review
[export-schema] applying fork chain (.../packages/database/migrations-fork -> drizzle.__lobehub_fork_migrations)
[export-schema]   3 migrations recorded, latest 0002_messages_personality_cursor_index
[export-schema] dumping schema (public + hardy) to .../db/schema.sql
[export-schema] summary
       item       |              value
------------------+----------------------------------
 tables           | 266 public / 2 hardy / 2 drizzle
 extensions       | pg_search 0.26.6, vector 0.8.6
 upstream records | 250
 fork records     | 3
[export-schema] wrote 24017 lines, sha256 9b01a406630a12455fce08a987da3f0f6575c9a8a9945fbfeeafb7cebe78a9a8
```

`pg_dump` 17.11 会在首尾写入随机令牌 `\restrict …` / `\unrestrict …`；脚本只删除这两行 psql 元命令，使提交快照可重复（sha256 两次一致）。导出使用 `--schema-only --no-owner --no-privileges --exclude-schema=drizzle`。

补充验证：
- **可独立还原**：把 `db/schema.sql` 灌入另一个空库 `lobe_native_schema_restore` 成功（exit 0）；还原库与原库对象计数一致：268 表、1498 索引、881 外键、59 CHECK。再次 `pg_dump` 与 `db/schema.sql` 仅差 1 处谓词 deparse 规范化（`messages_user_id_created_at_id_idx` 的 `WHERE role IN (...)` 改为等价的 `ANY (ARRAY[...])`），无语义差异。
- **还原命令**（宿主机无 psql，走容器；需要目标实例可用 `vector` 与 `pg_search`，见 §6）：
  `docker exec lobe-postgres createdb -U postgres -T template0 lobe_native_schema_restore && docker exec -i lobe-postgres psql -X -v ON_ERROR_STOP=1 -U postgres -d lobe_native_schema_restore < db/schema.sql`

## 4. 表数与口径

| 口径 | 数量 | 说明 |
| --- | --- | --- |
| `public` 业务表 | 266 | `information_schema.tables` `BASE TABLE` |
| `hardy` fork 表 | 2 | `user_personality_profiles`、`user_personality_profile_histories` |
| **业务表合计（`public` + `hardy`）** | **268** | 与同 commit 的 `docs/development/database-schema.dbml` 精确一致：DBML 268 张，差集双向为空 |
| `drizzle` 迁移记录表 | 2 | `__drizzle_migrations`、`__lobehub_fork_migrations`；**不写入** `db/schema.sql` |
| `paradedb` 扩展表 | 1 | `paradedb._typmod_cache`，`pg_search` 扩展成员，pg_dump 由 `CREATE EXTENSION` 覆盖 |

对象计数（`public` + `hardy`）：索引 **1498**（btree 1467 / bm25 15 / hnsw 12 / gin 4）；主键 268；外键 881；唯一约束 28；CHECK 约束 59；PostgreSQL 枚举类型 **0**（状态类字段均为 text + CHECK）。

**与 spec 的差异**：spec §1.1/§5.3 写「~267 张 PG 表」。实测精确值为 **268 张业务表**（+1，spec 本身是近似值）；同 commit 的 DBML 快照也是 268，未发现多出或缺失的表。

## 5. 迁移链与 `hardy` schema

- upstream 链：磁盘上 **251** 个 `*.sql`，但 `meta/_journal.json` 只有 **250** 条，实际应用 250 条。多出的 `0065_add_document_fields.sql` 不在 journal 中（同号还有 `0065_add_passkey.sql`，journal idx 65 为 `0065_add_passkey`，idx 66 才以 `0066_add_document_fields` 生效）；Drizzle 只认 journal，因此该孤立文件未执行。`0066` 与其内容基本一致，区别是把外键改成带存在性判断的 `ON DELETE set null`（`0065` 草稿为 `ON DELETE cascade`）。
- fork 链：3 个 SQL / 3 条 journal，严格在 upstream 之后执行：
  - `0000_fork_schema.sql`：`CREATE SCHEMA IF NOT EXISTS "hardy"`；
  - `0001_personality_tables.sql`：建 `hardy.user_personality_profiles`（10 列，PK `id varchar(255)`）与 `hardy.user_personality_profile_histories`（16 列，PK `id varchar(255)`）；`hardy` 共 5 个约束（2 PK + 3 FK），其中 2 个外键指向 `public.users(id)`、1 个指向 `hardy.user_personality_profiles(id)`；
  - `0002_messages_personality_cursor_index.sql`：在 `public.messages` 上建部分索引 `messages_user_id_created_at_id_idx (user_id, created_at, id) WHERE role IN ('user','assistant')`。
- `hardy` 两张表合计在 `db/schema.sql` 内（`CREATE SCHEMA hardy;` 保留）；upstream 的 `drizzle.config.ts` 不扫描 `hardy.ts` 与 `personality.ts`，fork 配置 `drizzle.fork.config.ts` 只扫描这两个文件（边界未被破坏）。

## 6. 核心不变量核对

1. **24 张回收站表（`TRASH_AWARE_TABLES`）**：24/24 全部存在，`is_deleted` 均为 `boolean`、可空、无默认值（活跃行是 `NULL`，不是 `false`），且同表都有 `deleted_at timestamptz` 可空列；`TRASH_AWARE_TABLES` 之外不存在任何 `is_deleted` 列（0 张）。清单与 `packages/database/src/utils/workspace.ts` 一致。
2. **3 张 `deleted_at` 墓碑表**：`agent_documents`、`topic_comments`、`workspace_members` 均为 `deleted_at timestamptz` 可空，且都不含 `is_deleted` 列。
3. **时间列**：`timestamptz` 812 列；`timestamp without time zone` **14 列**（见 §7 差异 3）。
4. **金额/数值列**：`numeric(20,6)` 13 列：`agent_deliveries.total_cost`、`agent_operations.total_cost`、`agent_quota_calibrations.capacity_usd`、`agent_quota_calibrations.confidence`、`agent_quota_usage_ledger.cost_usd`、`agent_quota_windows.estimated_capacity_usd`、`agent_quota_windows.observed_cost_usd`、`goal_traces.total_cost`、`goals.max_total_cost`、`metric_points.value`、`topic_analyses.total_cost`、`topics.total_cost`、`work_versions.cumulative_cost`。另 18 列不是 `numeric(20,6)`（见 §7 差异 4）。
5. **ID 结构**：不是统一的「带前缀 text NanoID」，而是三种并存：
   - `uuid`：149 张表，`DEFAULT gen_random_uuid()`；
   - `text`：68 张表，无默认值（应用层生成；前缀表见 `packages/database/src/utils/idGenerator.ts`，如 `agt_`、`tpc_`、`msg_`、`ssn_`、`sg_`、`thd_`、`file_`、`docs_`、`kb_`、`ws_`、`prj_`、`task_`、`goal_`、`wk_`、`skl_`、`mem_`、`gen_`、`gb_`、`gt_`、`chn_`、`cht_`、`cg_`、`user_`、`art_`、`cron_`、`brf_`、`cmt_`、`lnk_` 等）；
   - `varchar`：27 张表（25 张 `varchar(255)`，含 hardy 2 张、memory/oidc/document_history 等；`ai_models.id` `varchar(150)`；`ai_providers.id` `varchar(64)`）；
   - 24 张表没有 `id` 列：21 张复合主键 + 3 张单列非 `id` 主键（`global_files.hash_id`、`goal_traces.goal_id`、`nextauth_sessions.sessionToken`）。前缀格式不是数据库约束，只在应用层保证。
6. **Drizzle 元数据表**：`drizzle.__drizzle_migrations`（250 行）与 `drizzle.__lobehub_fork_migrations`（3 行），结构均为 `(id integer serial PK, hash text NOT NULL, created_at bigint)`。它们属于迁移器记账、不属于业务 Schema，故 `db/schema.sql` 通过 `--exclude-schema=drizzle` 排除；脚本同时断言记录数、最新 `created_at` 与最新文件 sha256 与 journal 一致。
7. **扩展**：`vector 0.8.6` 在 `public`；`pg_search 0.26.6` 实际装在 `paradedb` schema。`db/schema.sql` 保留 `CREATE SCHEMA hardy;`、`CREATE SCHEMA paradedb;`、`CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;`、`CREATE EXTENSION IF NOT EXISTS pg_search WITH SCHEMA paradedb;`。

## 7. 与 spec 的差异逐条说明

1. **表数**：spec「~267」vs 实测 268（266 public + 2 hardy）。精确值可由 DBML 快照复核，无缺失/多余。另有 2 张 Drizzle 记录表与 1 张 `paradedb` 扩展表属不同口径，不计入业务表。
2. **迁移文件数量口径**：任务描述写 252 个 upstream SQL；磁盘实际 251 个，journal 250 条，应用 250 条。原因是 1 个不属于迁移链的孤立草稿文件 `0065_add_document_fields.sql`（与生效的 `0066_add_document_fields.sql` 并存）。若需要「干净的可迁移源」，建议在 Layer 1 删除该孤立文件或明确忽略。
3. **时间列不全是 `timestamptz`**：spec §5.3 要求所有时间列 `timestamptz`；基线存在 14 列 `timestamp without time zone`：`accounts.access_token_expires_at/created_at/refresh_token_expires_at/updated_at`、`auth_sessions.created_at/expires_at/updated_at`、`verifications.created_at/expires_at/updated_at`、`passkey.createdAt`（better-auth）、`nextauth_sessions.expires`、`nextauth_verificationtokens.expires`（NextAuth 遗留）、`agent_cron_jobs.last_executed_at`。Go 侧若按 spec 全部当 `timestamptz` 读会类型不匹配；需在 Layer 1 决定「原样保留兼容」或在新迁移链中规范化。
4. **金额/用量列不全是 `numeric(20,6)`**：`llm_generation_tracing.cost_usd` 为 `numeric(12,8)`（金额语义但不符规范）；其余非 `(20,6)` 列为评分/置信/相似度（`verify_*confidence`、`feedback_score` `numeric(3,2)`、`goal_nodes.confidence` `numeric(4,3)`、`message_query_chunks.similarity` `numeric(6,5)`）与 11 列无精度约束 `numeric`（`expertise_domain_snapshots.*`、`user_memories_contexts.*`、`user_memories_preferences.score_priority`）。13 列金额/用量已合规（清单见 §6.4）。
5. **ID 结构混合**：spec 描述的是前缀 NanoID 体系，但基线 149 张表是 `uuid DEFAULT gen_random_uuid()`，27 张是 `varchar`，24 张无 `id`（含 21 张复合主键）。Go/sqlc 必须按表映射真实列类型，不能统一假设 `text` 主键或字符串 ID。
6. **`nextauth_*` 历史遗留表仍在**：`nextauth_accounts/authenticators/sessions/verificationtokens` 4 张表存在于基线（spec §4 identity 规划「删除 `nextauth.ts` 历史遗留表」属后续 Layer 3 范围）。Layer 1 建基线时应保留以维持兼容，删除需单独迁移。
7. **枚举**：PostgreSQL 枚举类型 0 个；状态字段用 `text`/`varchar` + CHECK（59 个 CHECK）。spec 未要求 PG enum，这里仅记录口径。
8. **`pg_search` schema 与可选性**：`pg_search` 安装在 `paradedb` schema（不是 `public`）。迁移链本身可移植：`0090` 在扩展不可用时只 RAISE NOTICE 跳过，`0093`/`0205` 的 BM25 索引均包在 `IF EXISTS (SELECT 1 FROM pg_extension WHERE extname='pg_search') THEN EXECUTE ...` 守卫中；但 `db/schema.sql` 是含 BM25 索引与 `paradedb` schema 的快照，还原时必须具备 `pg_search` 二进制。`vector` 是必需扩展（`0005_pgvector.sql` 无守卫）。
9. **TRASH_AWARE 24 表与 3 张 `deleted_at` 表**：与 spec §5.3 完全一致，无差异。

## 8. 「现有迁移 SQL 能否直接作为 Go 侧迁移源」结论与风险

**结论**：可以把现有 250 + 3 条 SQL 作为 Go 侧迁移的**权威内容与顺序来源**（纯 PostgreSQL DDL，已在空 PG17 上验证无错、幂等风格为主、扩展创建已守卫），但**不能不做处理地原样交给 Goose/Atlas 当文件集**。需要处理以下 6 点：

1. **顺序与权威清单**：顺序固定为 upstream（`__drizzle_migrations` 的 250 条）→ fork（`__lobehub_fork_migrations` 的 3 条，先 `CREATE SCHEMA hardy`）。权威清单是 `meta/_journal.json`，不要用目录 glob（会踩孤立 `0065_add_document_fields.sql`）。Go 侧建立单一迁移目录时应按此顺序重编号并删除孤立草稿。
2. **语句切分**：文件用 `--> statement-breakpoint` 分块，块内含 `DO $$ … $$`、多语句、美元引用与注释；不能用字符串 `split(';')`。若 Go 迁移器按整文件执行（pgx simple protocol / psql `-f`）可直接跑；若按单语句执行需支持 dollar-quote 解析（Goose 支持，但需实测）。
3. **事务语义**：Drizzle 会先 `BEGIN` 再执行整条链；但基线 `0017_add_user_id_to_tables.sql` 自带 `BEGIN; … COMMIT;`，会把外层事务提前提交，之后的上游迁移实际在自动提交下执行（本次运行结尾出现 `WARNING: there is no transaction in progress`，Drizzle 同样会出现）。Go 侧不要假设「整条链失败可整体回滚」；建议每个迁移文件独立事务/记录，并接受 0017 这一历史行为（或在新基线里去掉文件内 `BEGIN/COMMIT`，但那会改变既有链文件的哈希/历史）。
4. **存量库记录表衔接**：线上既有库已有 `drizzle.__drizzle_migrations` / `drizzle.__lobehub_fork_migrations` 记录。切到 Goose/Atlas（`goose_db_version` / `atlas_schema_revisions`）时必须提供 baseline/stamp 桥接（例如把已有链标记为已应用），否则会把已执行迁移重跑；虽然大量语句写了 `IF NOT EXISTS`，但不是全部（如 `CREATE TABLE IF NOT EXISTS` 为主、部分 `ALTER TABLE ADD CONSTRAINT` 需依赖守卫），不能赌全链可重复执行。
5. **新库基线 vs 旧链**：Layer 1 若要「单一路径」，建议对全新安装用 `db/schema.sql` 生成一个压缩 baseline 迁移（已验证可在空库独立还原，对象计数一致），对存量库保留/桥接旧链；不要同时维护两份会漂移的 DDL。`schema.sql` 是快照，不含迁移历史与 `drizzle` 记录，且依赖 `pg_search` 以包含 BM25 索引；非 ParadeDB 环境需要走迁移链（0090/0093 守卫会自动跳过 BM25）。
6. **Schema 现状风险**：上述 14 个 naive timestamp、`cost_usd numeric(12,8)`、`uuid`/`varchar`/`text` 三种 ID、`nextauth_*` 遗留表都是基线事实，Go 的 sqlc/映射必须以实测 `db/schema.sql` 为准生成，而不是按 spec 的理想模型手写；若要修正，应作为 Layer 1 的显式规范化迁移并配兼容测试。

## 9. 复跑与清理

- 两次完整重跑均成功且 `db/schema.sql` sha256 相同；最后一次用 `DROP_DATABASE_AFTER=1 ./scripts/native-db/export-schema.sh` 复验（exit 0，sha256 同上）并删除了临时库 `lobe_native_schema`；还原测试库 `lobe_native_schema_restore` 也已删除。容器内其他数据库与既有容器均未触碰。
