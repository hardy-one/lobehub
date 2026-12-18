# N-0.1 基线核验审计报告：spec ↔ `5270b46b30a` 对账

- 任务：LOBE-594（父任务 LOBE-593）
- 被审计基线：`5270b46b30a5f292569709f82eb5d4a1cdc14bda`（`v2.3.9`，冻结 commit）
- 被审规格：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md`（未提交到基线，sha256 `e30414baa6e316d7746ba2d0affdcf794734581b32e25b330d66db3f26326e18`，447 行）
- 审计工作树：`/home/hardy/Workspace/LobeHub/lobehub-native-audit`（分支 `refactor/native-baseline-audit`，基于 `5270b46b30a`）
- 审计方式：只读核验，未改动 spec 与源码；全部实测命令均可在该工作树重跑。
- 结论口径：**一致 / 不一致 / 口径不明**（口径不明指数字只能依赖未写明的统计边界，或存在多种合理统计结果；后文均给出全部候选值与证据）。

## 0. 交付物与复跑入口

| 产物 | 说明 |
| :--- | :--- |
| `docs/development/native-backend-migration-baseline-audit.md` | 本报告 |
| `docs/development/native-migration-assets/database-schema-inventory.json` | 91 个 index 导出、269 张表（267 public + 2 hardy）逐表清单、§4 归属对账 |
| `docs/development/native-migration-assets/trpc-procedure-inventory.json` | 4 组根路由的 procedure 全清单与分组计数、各根 router key 列表 |
| `docs/development/native-migration-assets/route-workflow-inventory.json` | 37 个 `route.ts` 清单、15 个 workflows 目录/14 个挂载端点、§4 路由覆盖对账 |
| `docs/development/native-migration-assets/provider-tool-platform-inventory.json` | Provider 93 目录明细、44 个 builtin-tool 包、IM 适配器与 bot 平台目录 |
| `docs/development/native-migration-assets/redis-domain-inventory.json` | `redisService` 导出键（38）与 import 语句（37）清单 |
| `docs/development/native-migration-assets/frontend-services-inventory.json` | `src/services` 文件/调用统计与逐文件 tRPC 调用数 |
| `docs/development/native-migration-assets/static-facts.json` | ID 前缀、软删除、KeyVaults、认证主体、不变量行号等静态事实 |
| `docs/development/native-migration-assets/scripts/verify_baseline.py` | 一键复跑除 tRPC AST 外的全部指标 |
| `docs/development/native-migration-assets/scripts/count_trpc.cjs` | 可重跑的 tRPC procedure AST 统计脚本 |

复跑命令（工作树根目录）：

```bash
python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
  --spec /home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md
node docs/development/native-migration-assets/scripts/count_trpc.cjs
```

> `count_trpc.cjs` 需要 `typescript` 模块；默认先 `require('typescript')`，再回退到 `../lobehub/node_modules/typescript`，可用 `TS_MODULE` 指定。

## 1. 总结论

**结论：本次基线审计不建议直接按 spec 当前定量口径冻结进入 Layer 1；需先修订下列不一致项与口径项。**

可复现且一致的硬数字：`apps/server/src` 非测试 TS 文件数/行数（2,439 / 449,123）、`packages` 非测试 TS 文件数/行数（5,532 / 832,618）、`schemas/index.ts` 导出模块数（91）、`route.ts` 数量（37）、IM 平台 10 家（另加 1 个通用 webhook 目录）、`TRASH_AWARE_TABLES` 24 张及名单。

需修订的主要偏差：PG 表应含 hardy schema 2 张（267 → **269**）；tRPC procedure 实测 **1,695**（非 ~1,739）；工作流是 **14 个挂载端点**（15 个目录含 `middlewares`）；内置工具包 **44 个**（非 49）；Redis 域导出 **38 个**（37 只是 import 语句数）；`src/services` 非测试文件 **188**、tRPC 调用点 **1,270**（非 169 / 1,911）；`deleted_at` 墓碑语义表至少 **5 张**（非 3 张）。

### 逐项结论表

| # | spec 声明 | 实测值（基线 `5270b46b30a`） | 结论 |
| :--- | :--- | :--- | :--- |
| 1 | `apps/server/src` ~2,439 文件 / ~44.9 万行 TS（spec:17） | 2,439 / 449,123（口径见 §2.1） | 一致 |
| 2a | `packages/*` ~5,532 文件 / ~83.3 万行 TS（spec:18） | 5,532 / 832,618（同口径） | 一致 |
| 2b | `packages/*` 132 个包（spec:18） | `packages/*` 目录 126 + `packages/business/*` 6 = 132；按 `package.json` 实测 137（排除 test fixtures）/ 139 | 口径不明 |
| 3a | Schema 模块 91 个（spec:19） | `schemas/index.ts` 91 条 `export *` | 一致 |
| 3b | ~267 张 PG 表（spec:19、217） | public `pgTable` 267 + `hardySchema.table` 2 = **269** | **不一致（少 2 张）** |
| 4 | 4 组 tRPC，~1,739 个 procedure；`lambda` 155+（spec:20） | 挂载点去重合计 **1,695**：lambda 1,653 / async 9 / mobile 新增 4 / tools 29；lambda 根 router key 138 | **不一致** |
| 5 | 37 个 `route.ts`（spec:21） | 37 个 | 一致 |
| 6 | 15 个 Workflow 端点（spec:23、175、335） | 目录 15 个（含 `middlewares`）；workflow 目录 **14** 个、挂载 route **14** 个 | **不一致** |
| 7 | 93 家 Provider / ~5.7 万行（spec:24） | `providers/` 93 目录含 `utils`；实际 provider 目录 92，`providerRuntimeMap` 92 key；`model-runtime/src` 非测试 57,429 行（`providers/` 非测试仅 26,019 行，含测试 85,106 行） | 口径不明（93 是目录数非厂商数） |
| 8 | 49 个 `builtin-tool-*` 包（spec:25、35） | **44 个包**；§6.5 列举 49 个工具名，其中 5 个无对应包 | **不一致** |
| 9 | 10 大 IM 平台（spec:26、332） | 7 个本地 `chat-adapter-*` + `@chat-adapter/{discord,slack,telegram}` = 10；服务端 `bot/platforms/` 另有第 11 个 `webhook` 通用目录 | 一致（附注） |
| 10 | 37 个 Redis 业务域（spec:27、234） | `redisService` 导出键 **38** 个（来自 37 条 import 语句） | **不一致** |
| 11 | `src/services` 169 文件 / ~1,911 处 tRPC 调用（spec:28、354） | 总文件 300（ts/tsx 298）；非测试 ts/tsx **188**；客户端调用点非测试 **1,270**（含测试 1,567） | **不一致** |
| 12a | `TRASH_AWARE_TABLES` 24 张且名单一致（spec:220） | 24 张，名单逐项一致；`softDeleteColumns()` 使用表亦为 24 | 一致 |
| 12b | 另有 3 张 `deleted_at` 墓碑语义表（spec:222） | 称得上墓碑语义的至少 **5 张**（另 `trash_items.deleted_at` 为入回收站时间） | **不一致（不全）** |
| 13 | §4 收编 91 Schema / 4 组 tRPC / 37 文件路由 / 15 工作流（spec:175） | Schema 覆盖有 2 个导出未归属 + 1 个别名项；Router 26 个未归属 + `agentGroup` 名称不符；工作流 14/14 全覆盖；文件路由 35/37（缺 `api/v1`、`api/version`；另缺 `/api/dev/*`） | **不完整，需修订** |
| 14 | 相对路径引用存在性（spec 全文） | 12/12 Markdown 相对链接全部存在；inline 路径全部存在（设计新目录除外）；`response-compliance` 不是仓库根目录测试套件 | 基本一致（1 项待确认） |
| 15 | ID 前缀、TRASH helper、KeyVaults、5 类认证主体等（spec §5） | ID 前缀 25/25 存在；TRASH helper 存在；KeyVaults 格式/长度/回退一致；5 类认证主体均有代码依据；`hasActiveWorkspaceMembership` 生产符号不存在；inbox 路径写法不符 | 部分一致（见 §2.15） |

---

## 2. 逐项核验

### 2.1 项 1：`apps/server/src/` 文件数与 TS 行数

**spec 声明**：~2,439 文件 / ~44.9 万行 TS（spec:17）。

**统计口径（与 spec 数值吻合的唯一实测口径）**：`*.ts` / `*.tsx` / `*.mts`，排除路径中含 `.test.` 或 `.spec.` 的文件；行数按换行符数统计（`wc -l`）。该口径**仍包含** `__tests__/` 下不以 `.test.` 命名的 24 个 helper/mocks/fixtures 文件（如 `AgentRuntime/__tests__/mocks/messageModelMock.ts`）；这是 spec 数字与“严格非测试源码”口径的差别来源。

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
find apps/server/src -type f \( -name '*.ts' -o -name '*.tsx' -o -name '*.mts' \) \
  ! -name '*.test.*' ! -name '*.spec.*' | wc -l
# 2439
find apps/server/src -type f \( -name '*.ts' -o -name '*.tsx' -o -name '*.mts' \) \
  ! -name '*.test.*' ! -name '*.spec.*' -print0 | xargs -0 cat | wc -l
# 449123
find apps/server/src -type f | wc -l
# 4531
find apps/server/src -type f -name '*.ts' -print0 | xargs -0 cat | wc -l
# 1000215（含测试）
```

**结论**：**一致**（按上述口径，2,439 ≈ ~2,439，449,123 ≈ 44.9 万）。附加口径值：若再排除所有 `__tests__` 目录则为 2,415 文件 / 446,572 行（见 §4 裁定项 1）。

### 2.2 项 2：`packages/*` 包数、文件、行数

**spec 声明**：132 个包 / ~5,532 文件 / ~83.3 万行 TS（spec:18）。

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
git ls-files packages | grep -E '\.(ts|tsx|mts)$' | grep -vE '\.(test|spec)\.' | wc -l
# 5532
git ls-files packages | grep -E '\.(ts|tsx|mts)$' | grep -vE '\.(test|spec)\.' \
  | tr '\n' '\0' | xargs -0 cat | wc -l
# 832618
ls -d packages/*/ | wc -l
# 126
ls -d packages/business/*/ | wc -l
# 6
find packages -name package.json -not -path '*/node_modules/*' | wc -l
# 139
find packages -name package.json -not -path '*/node_modules/*' -not -path '*/test/fixtures/*' | wc -l
# 137
```

**实测说明**：
- 文件/行数与项 1 同口径（`.ts/.tsx/.mts`，排除 `.test.`/`.spec.`，重跑命令使用 `git ls-files`）。**一致**（5,532、832,618 ≈ 83.3 万）。
- 包数：`packages/*` 一级目录 126 个，其中 `achaos`、`business` 本身无 `package.json`；`packages/business/*` 有 6 个真实包，126+6=132 是唯一得到 132 的常见口径。但实际 `package.json` 清单为 139（去掉 `test/fixtures` 2 个 fixture 后为 137），其中 `packages/achaos/*` 有 7 个真实包（`@achaos/{core,database,process,runner,runtime,testing,tracing}`）。另外 `pnpm-workspace.yaml` 写的是 `packages/**`，逻辑上还涵盖 achaos 子包与 fixture。**结论：口径不明**（132 未说明是否排除 achaos 7 包、是否含 fixture；若按真实包清单应至少为 137）。

### 2.3 项 3：Schema 模块数 91 与 PG 表数 ~267

**spec 声明**：91 个 Schema 模块 / ~267 张 PG 表（spec:19、175、217）。

**判定方式**：
1) `packages/database/src/schemas/index.ts` 的 `export * from './<module>';` 行数 = 91。
2) 遍历 `packages/database/src/schemas/**/*.ts`（排除 `__tests__`），正则匹配 `(pgTable|hardySchema.table)(<name>)`，按每个定义切分 body 统计列特征。正则同时覆盖反引号表名（`nextauth.ts` 4 张表）和 `hardySchema.table`（`userMemories/personality.ts` 2 张表）。
3) 去重校验：269 个表名唯一，无重名。

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
  --spec /home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md \
  | python3 -c "import json,sys; d=json.load(sys.stdin)['database']; print({k:d[k] for k in ['indexExportModules','publicPgTable','hardySchemaTables','totalTables','uniqueTableNames']})"
# {'indexExportModules': 91, 'publicPgTable': 267, 'hardySchemaTables': 2, 'totalTables': 269, 'uniqueTableNames': 269}
```

逐表清单（含 schema、module、file、line、softDeleteColumns、deletedAt、trashAware、specContext）见 `docs/development/native-migration-assets/database-schema-inventory.json`，共 269 条目。

**关键证据**：
- `packages/database/src/schemas/index.ts:1-91` 共 91 条 `export *`（含 `relations`、`nextauth`）。
- public `pgTable` 267 张：含 `nextauth.ts:15/46/64/82` 4 张（spec §4 注明迁移时删除）和 `relations.ts:29/52/75` 3 张 join 表（`agents_to_sessions`、`files_to_sessions`、`file_chunks`）。
- `hardySchema.table` 2 张：`packages/database/src/schemas/userMemories/personality.ts:9` `user_personality_profiles`、`:42` `user_personality_profile_histories`；`hardy.ts` 仅定义 `pgSchema('hardy')`（9 行，无表），通过 `userMemories/index.ts` 的 `export * from './personality'` 随 index 导出。
- fork 独立迁移链实际存在：`drizzle.fork.config.ts:6-9` 扫描 `hardy.ts` + `userMemories/personality.ts`，输出 `packages/database/migrations-fork/`；该目录有 3 个 SQL（`0000_fork_schema.sql`、`0001_personality_tables.sql`、`0002_messages_personality_cursor_index.sql`），其中 `0001` 显式 `CREATE TABLE IF NOT EXISTS "hardy"."user_personality_..."`。主 `drizzle.config.ts` 明确排除 `hardy`、`index`、`personality`。

**结论**：91 模块 **一致**；PG 表 **不一致**——只计 public 是 267，计入 `hardy` schema 后全量 PG 表是 **269**，且 fork 表有独立迁移链。若 spec 想限定 public，需要改写口径并说明 fork schema 的迁移范围。

### 2.4 项 4：tRPC procedure 数（四组路由）

**spec 声明**：4 组路由（lambda 155+ / async / mobile / tools），~1,739 个 procedure；表注 `apps/server/src/routers/lambda/index.ts`（spec:20）。

**统计方法**（完整实现见 `scripts/count_trpc.cjs`）：
- 从 4 个根入口（`apps/server/src/routers/{lambda,async,mobile,tools}/index.ts`）递归解析本地/别名 import（`@/`、`@/business/server/`、`@lobechat/`），仅保留 `apps/server/src/routers/` 与 `packages/business-server/src/` 下模块；排除 `__tests__`、`.test.ts`、`.spec.ts`。
- 用 TypeScript Compiler API 统计 `ObjectLiteralExpression` 内的 `PropertyAssignment`，其 initializer 最外层调用链以 `.query` / `.mutation` / `.subscription` 结尾（避免 `messageModel.query()` 等 DB/模型方法误计）。
- 补计 3 个“松散导出 procedure 变量”作为 router 属性使用的情形（`importDatasetPackageProcedure`、`legacyCreateEnvironment`、`legacyRemoveEnvironment`）。
- `mobile` 组只计“相对其他三组新增”的 procedure（mobile 复用大量 lambda 路由）；另报 mobile 暴露含复用的总数。
- 未挂载文件排除：`lambda/_template.ts`（5 个，未 import）、`lambda/taskTemplate.ts`（3 个，lambda 根路由引用的是 business stub，仅 mobile 引用真实实现）。

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
node docs/development/native-migration-assets/scripts/count_trpc.cjs
```

原始输出摘要（已核对 `duplicatesInLambda=0`）：

```json
{
  "groupCounts": {
    "lambda": 1653,
    "async": 9,
    "mobileNew": 4,
    "tools": 29,
    "uniqueTotal": 1695,
    "mobileExposedIncludingReused": 823,
    "deadUnreachableExcluded": {
      "apps/server/src/routers/lambda/_template.ts": 5,
      "apps/server/src/routers/lambda/taskTemplate.ts": 3
    }
  },
  "mobileNewProcedures": [
    {"file": "apps/server/src/routers/lambda/taskTemplate.ts", "line": 23, "key": "dismiss", "kind": "mutation"},
    {"file": "apps/server/src/routers/lambda/taskTemplate.ts", "line": 25, "key": "listDailyRecommend", "kind": "query"},
    {"file": "apps/server/src/routers/lambda/taskTemplate.ts", "line": 46, "key": "recordCreated", "kind": "mutation"},
    {"file": "apps/server/src/routers/mobile/index.ts", "line": 54, "key": "healthcheck", "kind": "query"}
  ],
  "rootRouterKeyCounts": {"lambda": 138, "async": 9, "mobile": 31, "tools": 5}
}
```

**逐组结果**：lambda **1,653**（lambda 可达 AST 1,622（apps）+ 28（`packages/business-server/src/lambda-routers`）= 1,650，另加 3 个 loose 变量 = 1,653；`business-server` 中大量 router 为 0 过程的空壳）；async **9**；tools **29**；mobile 新增 **4**（3 个 taskTemplate + 1 个 healthcheck）；去重合计 **1,695**。完整 procedure 列表见 `trpc-procedure-inventory.json`（每项含 file/line/key/kind/groups/可达根）。

**对照说明**：
- 若把 mobile 复用的 procedure 重复计入，四组“暴露面”之和为 1,653+9+29+823 = 2,514；若按朴素正则（误含 `model.query(` 等）约为 1,751；均非 1,739。不同口径都无法复现 1,739。
- `lambda` 根 router 顶层 key 为 138（含 `healthcheck`），不是“155+ 个 subrouters”；`155+` 若指 procedure 或 subrouter 均无对应口径。

**结论**：**不一致**。正确去重实测为 **1,695 个挂载 procedure**；需在 spec 中写明口径并更新数字（或由主管确认要采用“根路由暴露口径 2,514”等其他口径）。

### 2.5 项 5：`routeHandlers` 下 37 个 `route.ts`

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
find apps/server/src/routeHandlers -name 'route.ts' | wc -l
# 37
```

37 个文件完整清单见 `route-workflow-inventory.json` 的 `routeHandlers.items`（如 `api/auth/[...all]/route.ts`、`api/v1/[[...route]]/route.ts`、`api/version/route.ts`、`artboard-files/[token]/[...path]/route.ts`、`f/[id]/route.ts`、11 个 `oidc/*`、5 个 `market/*`、`oauth/connector/*`、`webapi/*`、`well-known/*`）。

**结论**：**一致**（37 个）。

### 2.6 项 6：`router-hono/workflows` “15 个 workflow”

**spec 声明**：15 个 Upstash Workflow 端点 / “持久化工作流 15 个”（spec:23、335、337、175）。

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
find apps/server/src/router-hono/workflows -mindepth 1 -maxdepth 1 -type d | wc -l
# 15
find apps/server/src/router-hono/workflows -mindepth 1 -maxdepth 1 -type d ! -name middlewares | wc -l
# 14
grep -c "app.route('" apps/server/src/router-hono/workflows/index.ts
# 14
```

`workflows/` 下目录：`agent-eval-run`、`agent-signal`、`expertise-history`、`expertise-rejection`、`goal`、`inbound-webhook`、`memory-user-memory`、`middlewares`、`onboarding-task-recommendation`、`onboarding-understanding`、`task`、`topic-auto-summary`、`trash`、`verify`、`widget`。`workflows/index.ts` 实际 `app.route()` 挂载 14 个；`middlewares/` 只有 `qstashAuth.ts` 与测试。spec §4（每个域 Workflow 列表）与 §6.7 表格枚举的也是 14 个名字（`memory-user-memory`、`topic-auto-summary`、`agent-eval-run`、`verify`、`goal`、`task`、`agent-signal`、`inbound-webhook`、`expertise-history`、`expertise-rejection`、`onboarding-understanding`、`onboarding-task-recommendation`、`trash`、`widget`）。

**结论**：**不一致**。15 是含 `middlewares` 的目录数；实际工作流目录与挂载端点为 **14**。应改为 14，或明确区分“15 目录（含中间件）”与“14 端点”。

### 2.7 项 7：`model-runtime` 下 93 家 Provider

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
ls -d packages/model-runtime/src/providers/*/ | wc -l
# 93
test -d packages/model-runtime/src/providers/utils && echo "utils dir exists"
# utils dir exists
python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
  --spec /home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md \
  | python3 -c "import json,sys; print(json.load(sys.stdin)['modelRuntime'])"
# {'providerDirs': 93, 'containsUtilsDir': True, 'providerDirsExcludingUtils': 92,
#  'providerRuntimeMapKeys': 92, 'providersDirTsLinesAll': 85106,
#  'providersDirTsLinesNonTest': 26019, 'packageSrcTsLinesNonTest': 57429}
```

- `providers/` 下 93 个目录，其中 `utils/` 为共享工具（`modelsDev.ts`、`opencodeGateway.ts`、`resolveProviderRouteModels.ts` 及测试），非模型厂商；实际 provider 目录 **92**。
- `packages/model-runtime/src/runtimeMap.ts` 的 `providerRuntimeMap` 有 92 个 key（含 `router` 别名指向 `LobeNewAPIAI`；`vertexai` 另注册于 `core/RouterRuntime/baseRuntimeMap.ts:43`）。
- spec “~5.7 万行”覆盖的是整个 `packages/model-runtime/src` 非测试 TS（57,429 行）；若指 `providers/` 目录则只有 26,019 行（含测试 85,106 行）。

**结论**：**口径不明**。按“目录数”是 93，但“厂商数”应为 92（93 含 utils）；“~5.7 万行”只有把范围落到整个 `model-runtime/src` 才成立。建议改为“92 家 Provider（providers/ 93 目录含 utils）+ model-runtime/src 约 5.7 万行非测试 TS”。

### 2.8 项 8：`builtin-tool-*` 包 49 个

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
ls -d packages/builtin-tool-*/ | wc -l
# 44
ls -d packages/builtin-*/ | wc -l
# 47  (44 builtin-tool-* + builtin-tools + builtin-agents + builtin-skills)
```

44 个包清单（JSON `provider-tool-platform-inventory.json`）：`a2ui, acceptance-evidence, activator, agent-builder, agent-documents, agent-email, agent-management, agent-signal, artboard, attachments, auv, brief, browser, calculator, canvas, claude-code, cloud-sandbox, creds, dashboard, goal, group-agent-builder, group-management, image-generation, knowledge-base, lobe-agent, local-system, mcp-events, memory, message, notebook, page-agent, project, remote-device, self-iteration, skill-maintainer, skill-store, skills, task, user-interaction, verify, video-generation, web-browsing, webhook, work`。

对账 spec §6.5（spec:317-330）：Tier1 领域操作 33 + 工具/网络 4 + Tier2 6 + Tier3 6 个包名（`artboard`/`canvas` 拆开计为 2）= 49 个名字；其中 **5 个无对应 `builtin-tool-*` 包**：`topic-reference`、`lobe-delivery-checker`、`web-onboarding`、`agent-account`、`channel`（前两者/三者全库检索不到同名工具包；`topic-reference` 在 `apps/server/src/routers/lambda/topic/queries.ts:70` 注释明确已废弃移除；`web-onboarding` 是 `packages/builtin-agents/src/types.ts:22` 的内置 Agent slug，不是工具包）。`artboard` 与 `canvas` 两个包都存在；其余 44 个名字与 44 个包逐一对应。

**结论**：**不一致**。`builtin-tool-*` 包为 **44 个**；spec 的 49 把 5 个不存在的包名算了进去，且 §6.5 Tier1 写“~38 个”但实际列出 37 个名字。需修订数字并区分“现有包”与“目标工具清单”。

### 2.9 项 9：IM 平台 10 大平台

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
ls -d packages/chat-adapter-*/ | wc -l
# 7  (dingtalk, feishu, imessage, line, qq, wechat, wecom)
grep -n '"@chat-adapter' package.json
# 210: "@chat-adapter/discord", 211: "@chat-adapter/slack",
# 212: "@chat-adapter/state-ioredis", 213: "@chat-adapter/telegram"
ls -d apps/server/src/services/bot/platforms/*/ | wc -l
# 12（含 __tests__）；排除 __tests__ 后 11：dingtalk discord feishu imessage line qq slack telegram webhook wechat wecom
```

- 10 个命名 IM 平台（spec:26、332）：7 个本地包（dingtalk、feishu、imessage、line、qq、wechat、wecom）+ 3 个外部 `@chat-adapter/*` 平台包（discord、slack、telegram）= 10；`@chat-adapter/state-ioredis` 是状态存储依赖，不是第 11 个平台。
- 服务端 `services/bot/platforms/` 另有 `webhook/` 通用回调适配器，为第 11 个目录；不计入 10 大 IM 平台。

**结论**：**一致**（附注：另存在通用 `webhook` 平台目录；若按平台目录计是 11 个）。

### 2.10 项 10：`apps/server/src/services/redis/index.ts` 中 37 个 Redis 业务域

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
  --spec /home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md \
  | python3 -c "import json,sys; d=json.load(sys.stdin)['redis']; print(d['serviceKeyCount'], d['importStatementCount'], d['moduleFilesExcludingIndexAndTests'])"
# 38 37 44
```

`redisService` 导出的 38 个键（按字母序）：`agentAvailability`, `agentDocumentIndex`, `agentIdentity`, `agentRunContext`, `agentRunSlots`, `agentToolResults`, `agentSignal`, `agentStats`, `botDeferred`, `botReply`, `botWake`, `channelWatch`, `connectorOAuth`, `contextReplay`, `deviceSystemInfo`, `edgeConfig`, `ephemeralSandbox`, `gitHubRefs`, `heteroCallerTools`, `heteroControl`, `heteroTraceLog`, `inboundWebhook`, `linear`, `managedCredentialCommand`, `managedCredentialRun`, `mcpDeviceRelay`, `openapi`, `ownerBinding`, `pageCollab`, `qqPassive`, `sandboxContext`, `skillIndex`, `skillTools`, `steerQueue`, `taskRunDelivery`, `threadStartFence`, `tweets`, `workspaceRescan`。

- 38 个键来自 **37 条 import 语句**：`managedCredentialCommand` 与 `managedCredentialRun` 共用一条 import（`import { managedCredentialCommand, managedCredentialRun } from './managedCredentialCommand';`），这解释了 37 的来源。`apps/server/src/services/redis/` 下非测试、非 index 的模块文件为 44 个（含 `client.ts`、`cache.ts` 等共享文件）。
- spec §5.4 列出的高并发关键域 15 个（`agentRunSlots`, `agentRunContext`, `agentToolResults`, `steerQueue`, `threadStartFence`, `deviceSystemInfo`, `mcpDeviceRelay`, `ephemeralSandbox`, `managedCredentialRun`, `heteroControl`, `botWake`, `botDeferred`, `pageCollab`, `connectorOAuth`, `inboundWebhook`）在 38 个键中**全部存在**。

**结论**：**不一致**。业务域实测 **38 个**（37 是 import 语句数而非领域数）；需将 spec:27、234、388 的“37 域/37 个领域模块”改为 38，或明确按 import 语句计为 37 的口径。

### 2.11 项 11：`src/services` 文件 169 个与 ~1,911 处 tRPC 调用

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
  --spec /home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md \
  | python3 -c "import json,sys; print(json.load(sys.stdin)['frontendServices'])"
# {'allFiles': 300, 'tsFiles': 297, 'tsxFiles': 1, 'allTsTsxFiles': 298,
#  'nonTestTsTsxFiles': 188, 'filesWithClientCallNonTest': 110,
#  'clientCallSitesNonTest': 1270, 'clientCallSitesIncludingTests': 1567, ...}
```

统计规则：`src/services/**` 全量文件；调用点正则 `\b(lambdaClient|asyncClient|toolsClient|mobileClient|trpcClient)\.[A-Za-z0-9_]+`；测试判定含 `.test.` / `.spec.` / `__tests__` / `__mocks__`。

**实测**：
- 文件：总 300（`.ts` 297、`.tsx` 1、`.json` 2）；非测试 `.ts/.tsx` **188**；其中 110 个文件至少 1 处客户端调用。
- 调用点：非测试 **1,270**；含测试 **1,567**。
- `169 / 1,911` 在基线上找不到可复现口径：按全部文件为 300，按去掉测试的 ts/tsx 为 188；即使改变测试排除边界或按目录/文件类型放宽，也未复现 1,911/169。疑似来自较早提交或不同过滤规则。
- 逐文件调用点统计见 `frontend-services-inventory.json`；调用最多：`verify.ts` 66、`task.ts` 56、`agentEval.ts` 54、`expertise.ts` 44、`discover.ts` 41。

**结论**：**不一致**。当前基线为 188 个非测试服务文件、1,270 处非测试 tRPC 调用（含测试 1,567）；spec 的 169 / 1,911 需给出历史 commit 或重新测量更新。

### 2.12 项 12：软删除不变量

#### 12a. `TRASH_AWARE_TABLES` 24 张及名单

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
  --spec /home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md \
  | python3 -c "import json,sys; d=json.load(sys.stdin)['database']; print(d['trashAwareTableCount'], d['trashAwareTables'], d['softDeleteColumnsTables'])"
# 24 ['agent_cron_jobs','agent_skills','agents','channel_threads','channels','chat_groups','dashboards','documents','files','generation_batches','generation_topics','generations','goals','knowledge_bases','messages','metrics','projects','session_groups','tasks','threads','topics','user_memories','widgets','works'] 24
```

- `packages/database/src/utils/workspace.ts:20-45` 的 `TRASH_AWARE_TABLES` 为 24 项，与 spec:220 列举的 24 个名字**逐项一致**（顺序无关）。
- 使用 `_helpers.ts:36-39` `softDeleteColumns()` 的表也正好 24 张（与名单一致）；`softDeleteColumns` 声明 `deletedAt: timestamptz('deleted_at')`、`isDeleted: boolean('is_deleted')`（nullable、无默认值）；`packages/database/migrations/**/*.sql` 中 `is_deleted` 列含 `DEFAULT` 的迁移语句数为 0，与“活跃行 NULL、trashed 才写 true”口径相符（写侧 `trashStamp`/`restoreStamp` 见 `softDelete.ts:29,35`；读侧 `notTrashed = IS NOT TRUE` 见 `softDelete.ts:20`，`buildWorkspaceWhere` 在 `workspace.ts:118-121` 应用）。
- `TRASH_AWARE_TABLES` 判定逻辑 `isTrashFlag` 见 `workspace.ts:47-50`。

**结论**：**一致**（24 张且名单完全一致）。

#### 12b. 3 张 `deleted_at` 墓碑语义表

```bash
python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
  --spec /home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md \
  | python3 -c "import json,sys; print(json.load(sys.stdin)['database']['deletedAtTables'])"
# ['acceptance_comments', 'agent_documents', 'document_comments', 'topic_comments', 'trash_items', 'workspace_members']
```

全量扫描结果：带 `deleted_at` 列的表共 **6 张**。
- **墓碑语义（5 张）**：`agent_documents`（`agentDocuments.ts:137`，删除保留可恢复）、`topic_comments`（`topicComment.ts:130`，deleted root 保留占位）、`workspace_members`（`workspace.ts:76`，成员删除墓碑并用于唯一活跃 owner 索引 `workspace.ts:92`）、`document_comments`（`documentComment.ts:53`，注释明写 “Tombstone retained only while a deleted root still has replies”）、`acceptance_comments`（`acceptanceComment.ts:136`，同注释语义）。
- 第 6 张 `trash_items`（`trash.ts:71`）的 `deleted_at` 是“进入回收站/回收记录时间”，不是行级墓碑删除语义，且其不参与 `is_deleted` 读取过滤。
- spec:222 只列 3 张（`agent_documents`、`topic_comments`、`workspace_members`），漏掉两个评论表的 tombstone 语义；`workspace.ts:16-18` 的注释也只列这 3 张，但 schema 事实是 5 张墓碑表。

**结论**：**不一致（不全）**。应改为“至少 5 张 `deleted_at` 墓碑语义表”，并单独标注 `trash_items.deleted_at` 的不同语义。

### 2.13 项 13：spec §4 覆盖性对账

**spec 声明**（spec:175）：§4 矩阵把 **91 个 Schema 模块、4 组 tRPC、37 个文件路由、15 个工作流** 全部收编，无遗漏、无孤儿。

#### 13.1 Schema 模块覆盖

解析 §4 表 7 个上下文“归属 Schema 模块”列得到 90 个唯一 token（`userMemories/*` 归一为 `userMemories`），与 `schemas/index.ts` 的 91 个导出比对（脚本输出来自 `database-schema-inventory.json`）：

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
python3 - <<'PY'
import json
d=json.load(open('docs/development/native-migration-assets/database-schema-inventory.json'))
print(d['contextCoverage'])
PY
# {'specListedModules': 90, 'listedNotExported': ['heterogeneousAgentIntervention'],
#  'exportedNotListed': ['nextauth', 'relations'], 'duplicatesAcrossContexts': [],
#  'orphanTableModules': ['nextauth', 'relations'],
#  'tablesByContext': {'6. workspace': 68, '1. identity': 38, '5. agent': 49,
#  '7. integration': 12, 'null': 7, '3. model': 8, '2. conversation': 45,
#  '4. knowledge': 42}}
```

发现：
- **重复归属**：无（90 个模块 token 无跨上下文重复，91 个导出也未被重复计入）。
- **列出但不在 index 导出**：`heterogeneousAgentIntervention`（`packages/database/src/schemas/heterogeneousAgentIntervention.ts` 仅 `@deprecated` 别名导出 `agentInterventions`，从 `./agentIntervention` 重导出，**未被 `index.ts` 导出**；不是独立 schema 模块，不应列为独立模块）。
- **导出但未归属**：`nextauth`（4 张表，spec:179 说明迁移时删除，但未列入任何上下文的“归属 Schema 模块”列）、`relations`（`relations.ts` 内含 3 张 join 表 `agents_to_sessions`、`files_to_sessions`、`file_chunks`，不是只有 Drizzle relations；未被任何上下文收编）。合计 **7 张表**（4 nextauth + 3 relations）没有 §4 上下文归属。
- `hardy` schema 的 2 张表虽通过 `userMemories` 模块随 `knowledge` 域覆盖，但 §4 的 `hardy.ts` 注（spec:188）没有明确说明这 2 张 fork 表与 `drizzle.fork.config.ts`/`migrations-fork` 的关系；`hardy.ts` 本身无表。

#### 13.2 tRPC Router 覆盖

将 §4 各上下文列出的 router token（含 `async/{...}`、`tools/{...}` 展开）与实际 4 组根路由非 `healthcheck` 的 149 个（lambda 137 + async 8 + tools 4）比对；结果见 `route-workflow-inventory.json`：

```bash
python3 - <<'PY'
import json
d=json.load(open('docs/development/native-migration-assets/route-workflow-inventory.json'))
print(json.dumps(d['specSection4RouterCoverage'], ensure_ascii=False, indent=1))
PY
# actualNonHealthcheckRootRouters: 149, assignedRouterTokens: 124
# assignedButNotActual: ["lambda:agentGroup"]
# actualNotAssigned: [26 items see below]
```

- **列了但实际不存在**：`lambda:agentGroup`；实际 lambda 根 key 是 `group: agentGroupRouter`（`apps/server/src/routers/lambda/index.ts:205`），tRPC 对外路径为 `lambda.group`，不是 `agentGroup`。
- **实际存在但未被 §4 任何上下文收编（26 个）**：
  `accountDeletion`, `agentShare`, `artifactShare`, `channel`, `contact`, `fileShare`, `followUpAction`, `group`, `pageShare`, `referral`, `shareChat`, `spend`, `storageOverage`, `subscription`, `taskTemplate`, `topUp`, `userSkill`, `waitlist`, `workspace`, `workspaceAuditLog`, `workspaceCredits`, `workspaceCreds`, `workspaceData`, `workspaceMember`, `workspaceTeam`, `workspaceUsage`（均为 lambda 组）。
  其中 `channel`、`contact` 可能属 conversation，`workspace*` 系列属 identity/workspace，`share*`/`referral`/`spend`/`subscription` 等属 identity/integration，需主管裁定归属。
- 无重复归属。

#### 13.3 Workflow 覆盖

§4 各域列出的 workflow 合计 14 个，与 `workflows/index.ts` 实际挂载 14 个**完全一致**（名单与 §2.6 相同；无漏、无重复）。但 spec:175 仍写 15 个工作流，与 §4 自身列出的 14 个冲突（见修订项）。

#### 13.4 文件路由覆盖（补充核对）

§4 的路径模式覆盖 37 个 `route.ts` 中的 35 个：`/api/auth/*`、`/oidc/*`、`/.well-known/*`、`webapi/auth/*`、`webapi/chat/[provider]`、`webapi/models/[provider]/*`、`webapi/create-image/comfyui`、`webapi/trace`、`/f/[id]`、`webapi/document/events`、`webapi/topic-comment/events`、`/artboard-files/*`、`/oauth/connector/*`、`/market/*`、`webapi/user/avatar/*`。

未被 §4 覆盖的 route.ts（2 个）：
- `apps/server/src/routeHandlers/api/v1/[[...route]]/route.ts`（OpenAPI/OpenResponses 统一入口，spec §6.1 的 `/api/v1/*` 没有进入 §4 归属矩阵）；
- `apps/server/src/routeHandlers/api/version/route.ts`。

此外 `apps/server/src/router-hono/index.ts` 挂载的 `/api/dev/*`（devtools）在 §4 也没有映射（§1.1 只列了 Hono 子路由名 Devtools）；`/api/workflows/*` 由 14 个工作流入口覆盖，`/api/webhooks/*`、`/api/composio/*`、`/api/device/managed/*`、`/api/agent/*`、`/api/acceptance-review/*` 在 §4 有列出。

**项 13 结论**：**不完整，需修订**。schema 无重复但存在 2 个未归属导出模块（含 7 张表）与 1 个不存在的别名 token；router 有 26 个未归属 + 1 个名称错误；workflow 覆盖完整但总数口径冲突；文件路由缺 2 个 route.ts 与 `/api/dev/*`。

### 2.14 项 14：spec 中所有相对路径引用

**方法**：提取 Markdown 链接 `[...](...)`（跳过 http/#），从 `docs/development/` 解析 `../../...` 到基线工作树根；另对 inline 的仓库路径式引用（`apps/...`、`packages/...`、`src/...` 等）逐项检查。

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
  --spec /home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md \
  | python3 -c "import json,sys; print([(x['target'], x['existsInBaseline']) for x in json.load(sys.stdin)['specRelativeLinks']])"
```

结果：**12 个 Markdown 相对链接全部存在（0 个失效）**：

| spec 中的链接 | 基线路径 | 存在 |
| :--- | :--- | :--- |
| `../../packages/database/src/schemas/index.ts` | 同 | 是 |
| `../../apps/server/src/routers/lambda/index.ts` | 同 | 是 |
| `../../apps/server/src/router-hono/index.ts` | 同 | 是 |
| `../../apps/server/src/services/redis/index.ts` | 同 | 是 |
| `../../packages/trpc/src/lambda/context.ts` | 同 | 是 |
| `../../apps/server/src/modules/KeyVaultsEncrypt/index.ts` | 同 | 是 |
| `../../packages/database/src/schemas/_helpers.ts` | 同 | 是 |
| `../../packages/database/src/utils/workspace.ts` | 同 | 是 |
| `../../packages/database/src/utils/idGenerator.ts` | 同 | 是 |
| `../../apps/server/src/services/redis/index.ts` | 同 | 是（重复链接） |
| `../../packages/agent-runtime/src/core/runtime.ts` | 同 | 是 |
| `../../packages/agent-runtime/src/transport/host.ts` | 同 | 是 |

Inline 引用核对：`apps/server/src/`、`packages/*`、`packages/database/src/schemas/index.ts`、`apps/server/src/routers/lambda/index.ts`、`apps/server/src/routeHandlers/`、`apps/server/src/router-hono/index.ts`、`apps/server/src/router-hono/workflows/`、`packages/model-runtime/src/providers/`、`packages/builtin-tool-*`、`packages/chat-adapter-*`、`apps/server/src/services/redis/index.ts`、`src/services/`、`apps/server/src/router-hono/spa/`、`apps/cli`、`apps/desktop`、`e2e/`、`packages/trpc/src/lambda/context.ts`、`packages/database/src/utils/idGenerator.ts`、`hardy.ts`、`nextauth.ts` 全部存在。指向新工程目录的路径（`proto/`、`gen/`、`internal/...`、`workers/`、`cmd/...`、`db/...` 等）为设计目标，不在基线，不按失效处理。

**唯一非路径项**：spec:422 的 `response-compliance` 在仓库根目录不存在；全仓只在 `.agents/skills/response-compliance/SKILL.md` 找到同名 skill 文档，未见测试套件目录（`e2e/` 存在）。**结论：间接材料/外部仓库口径不明，其余相对引用 12/12 一致。**

### 2.15 项 15：其它可直接从代码验证的硬事实（逐条 file:line）

> 全部行号基于 `5270b46b30a`；详细条目也写入 `static-facts.json`。

| 事实 | 验证结果与 `文件:行号` |
| :--- | :--- |
| ID 前缀表（spec:229 的 25 个关键前缀） | `packages/database/src/utils/idGenerator.ts:8-60` 共用 51 个前缀；spec 列出的 25 个（`agt_, tpc_, msg_, ssn_, sg_, thd_, file_, docs_, kb_, ws_, prj_, task_, goal_, wk_, skl_, mem_, gen_, gb_, gt_, chn_, cht_, cg_, user_, art_, cron_`）全部存在，逐项行号见 `static-facts.json`；`idGenerator.ts:5-6` 字母表 `0-9a-zA-Z` 长度 62，`:62-68` 生成 `${prefix}_${hash()}` 默认 size 12（`createNanoId` 默认 8 仅特定场景用）。特例：`idGenerator.ts:83` `inboxSessionId(ssn_inbox_<userId>)`，`:78-79` `generateShareToken` 16 字节 CSPRNG base64url。 |
| 软删除 helper 与读取漏斗 | `schemas/_helpers.ts:36-39` `softDeleteColumns()`；`utils/softDelete.ts:20` `notTrashed`（`IS NOT TRUE`）、`:23` `isTrashed`、`:29` `trashStamp`、`:35` `restoreStamp`；`utils/workspace.ts:20-45` `TRASH_AWARE_TABLES`（24）、`:47-50` `isTrashFlag`、`:88` `buildWorkspaceWhere`、`:118-121` 应用 `notTrashed`。与 spec §5.3 的读取铁律一致（唯一偏差是 `deleted_at` 墓碑表数量，见 §2.12）。 |
| KeyVaults 字节兼容格式 | `apps/server/src/modules/KeyVaultsEncrypt/index.ts`：`:8-18` Base64 解码后长度必须 16/24/32（`:16` 错误消息）；`:74` 12 字节 IV；`:87` 取末 16 字节 authTag；`:90` 输出 `${ivHex}:${authTagHex}:${ciphertextHex}`；`:93-115` 解析 3 段并拼接 `ciphertext || tag` 解密；`:119-148` 先 active 后 fallback，加密只用 active（`:73-90`）。与 spec §5.2 一致。 |
| 5 类认证主体的代码依据（spec §5.1） | ① Browser Session Cookie：`packages/trpc/src/lambda/context.ts:439` `auth.api.getSession`（非 OIDC 路径）；② OIDC Bearer：Header 常量 `packages/env/src/auth.ts:369` `LOBE_CHAT_OIDC_AUTH_HEADER='Oidc-Auth'`，读取 `packages/trpc/src/lambda/context.ts:370-378`；③ Scoped API Key：`context.ts:34` `X-API-Key`，`:42-69` 校验格式/启用/过期/agent inbox scope，`:276-359` 解析并回填 scopes，`:53` 含 agent-inbox scope 的 key 在 tRPC 入口返回 null；④ 内部能力令牌：`packages/trpc/src/utils/internalJwt.ts:27-28`（aud/purpose `hetero-operation`），`packages/trpc/src/lambda/middleware/heteroOperationAuth.ts:11-20`，`context.ts:118` `heteroOperationCapabilities`；⑤ 外部 Webhook 签名：通用 `apps/server/src/services/bot/platforms/webhook/signature.ts:10,46`（HMAC-SHA256 + timingSafeEqual）、GitHub `apps/server/src/router-hono/webhooks/handlers/github.ts:53`（`x-hub-signature-256`）、Slack `.../platforms/slack/gateway.ts:305`、Telegram `.../platforms/telegram/helpers.ts:36`。 |
| 禁止从请求参数读取的 ActorContext 字段（spec:207） | `context.ts:98` `actingAgentId`、`:147` `spendOrigin`、`:118` `heteroOperationCapabilities`、`:109-110` `clientGeo/clientIp`；安全注释 `:92-97`（`actingAgentId`）、`:105-108`（`clientGeo`）、`:170-183`（`createCaller` 服务端注入字段）。存在且方向与 spec 一致。 |
| `hasActiveWorkspaceMembership`（spec:225） | **生产代码中无此符号**。全库检索仅命中测试 mock `apps/server/src/routers/lambda/__tests__/auth.getScope.test.ts:32`。实际活跃成员资格通过 `isNull(workspaceMembers.deletedAt)` 内联查询实现，例如 `packages/database/src/models/workspaceMember.ts:77-81`、`apps/server/src/routeHandlers/webapi/_utils/workspace.ts:27`、`apps/server/src/router-hono/acceptance-review/extension.ts:49`。需修订 spec 的引用名。 |
| Agent Inbox Scope 限制路径（spec:202） | 实际路径 `/api/v1/agent/inbox`：`packages/openapi/src/middleware/auth.ts:22` `AGENT_INBOX_PATH`，`:24-31` 同时允许 `MCP_PATH='/mcp'`；tRPC 拒绝 inbox key 在 `context.ts:53`；常量注释 `packages/const/src/apiKeyScope.ts:288-296`。spec 写的 `/api/v1/inbox/*` 不准确。 |
| `visibility` 过滤的真实语义（spec:226） | `packages/database/src/utils/workspace.ts` `buildScopeWhere`：个人空间 `workspaceId IS NULL AND user_id = userId`（`:154-157`）；团队空间 `visibilityFilter` 为 `visibility IS NULL OR visibility='public' OR (visibility IN ('private','owner') AND user_id=userId)`（代码段 `:176-186`）；`callerAgentVisibility='public'` 另有收紧分支 `:166-171`。spec 简写 `(visibility != 'private' OR user_id = $user_id)` 未覆盖 `NULL` 与 `owner` 语义，Layer 1 实现应按实际 SQL 复刻。 |
| fork 迁移链 | `drizzle.fork.config.ts:6-9` 与 `packages/database/migrations-fork/0000-0002` 实际存在；`drizzle.config.ts:20-25` 明确排除 `hardy.ts` 与 `userMemories/personality.ts`。spec:188 的“无需单独维护两套迁移链”需在迁移方案里给出明确收敛计划。 |
| `nextauth.ts` 遗留表 | `packages/database/src/schemas/nextauth.ts:15,46,64,82` 共 4 张 `nextauth_*` 表，被 `schemas/index.ts:60` 导出；spec:179 计划删除属实。 |
| `hardy.ts` | `packages/database/src/schemas/hardy.ts:9` 仅 `export const hardySchema = pgSchema('hardy')`（9 行），不定义表；fork 表在 `userMemories/personality.ts:9,42`。spec:188 称“`hardy.ts` 等 fork 扩展表”需修正指代。 |

**项 15 结论**：**部分一致**。ID 前缀、TRASH helper、KeyVaults 算法/格式、5 类认证主体、禁止字段均在基线有代码依据；但 `hasActiveWorkspaceMembership` 名称不存在、`/api/v1/inbox/*` 路径不准确、`visibility` 语义被简化、`hardy.ts` 不含表。

---

## 3. 需修订 spec 的条目清单（①）

| 优先级 | spec 位置 | 当前声明 | 修订建议（附证据） |
| :--- | :--- | :--- | :--- |
| P0 | spec:19、217 | 91 Schema 模块 / ~267 张 PG 表 | 改为 91 导出模块 / **269 张表**（267 public + 2 `hardy` schema，`userMemories/personality.ts:9,42`），并把 `migrations-fork` 纳入迁移范围；若只统计 public 需明写。 |
| P0 | spec:20、175 | 四组 ~1,739 个 procedure；`lambda 155+` | 改为按 `count_trpc.cjs` 口径 **1,695 个挂载去重 procedure**（lambda 1,653 / async 9 / mobile 新增 4 / tools 29）；lambda 根 key 138。若需区分“暴露面”另注明 mobile 复用后 823。 |
| P0 | spec:23、175、335、337、47、402 | 15 个 Workflow 端点 | 改为 **14 个挂载端点/工作流目录**；15 仅是含 `middlewares` 的目录数。 |
| P0 | spec:25、35、398 | 49 个 `builtin-tool-*` 包 | 改为 **44 个现有包**；删除或标注 5 个无包名（`topic-reference` 已移除、`web-onboarding` 是 Agent slug、`lobe-delivery-checker`/`agent-account`/`channel` 无包）；§6.5 的 49 名字需重新与包清单对齐。 |
| P0 | spec:27、234、388 | 37 个 Redis 域 | 改为 **38 个导出业务域**（37 是 import 语句数，`managedCredentialCommand` 与 `managedCredentialRun` 共用一条 import）；同步 `redis-domain-inventory.json` 清单。 |
| P0 | spec:28、354 | `src/services` 169 文件 / ~1,911 调用 | 改为 **300 总文件 / 188 非测试 ts+tsx；1,270 非测试调用点（含测试 1,567）**，并注明测量日期与口径；若要保留 169/1,911 必须给出来源 commit/命令。 |
| P0 | spec:222 | 另有 3 张 `deleted_at` 墓碑表 | 改为 **5 张墓碑语义表**：`agent_documents`、`topic_comments`、`workspace_members`、`document_comments`、`acceptance_comments`；单列 `trash_items.deleted_at` 为回收时间语义。补文件行号（见 §2.12b）。 |
| P0 | spec:175、179-188 | §4 声称 91 Schema / 4 组 tRPC / 37 路由 / 15 工作流无遗漏 | 修订 §4 矩阵：① router `agentGroup` → `group`（`lambda/index.ts:205`）；补 26 个未归属 router（清单见 §2.13.2）；② Schema 列表删除/标注 `heterogeneousAgentIntervention` 别名，明确 `nextauth`（删除）、`relations`（3 张 join 表）及 `hardy` 2 表的归属；③ 补 `api/v1/[[...route]]`、`api/version` 与 `/api/dev/*` 的归属；④ 把 15 改为 14。 |
| P0 | spec:225 | `hasActiveWorkspaceMembership` | 该生产符号不存在；改为实际实现描述（`isNull(workspace_members.deleted_at)`，如 `models/workspaceMember.ts:77-81`），或要求 Layer 1 新建同名 helper 并标注。 |
| P1 | spec:202 | Agent inbox scope 仅限 `/api/v1/inbox/*` | 改为实际 `/api/v1/agent/inbox`（`packages/openapi/src/middleware/auth.ts:22`），并补充 MCP `/mcp` 例外：`:24-31` 与 `auth.test.ts:288-295` 明确 `/mcp` 也接受该 key；tRPC 拒绝见 `context.ts:53`。 |
| P1 | spec:226 | visibility 过滤为 `(visibility != 'private' OR user_id = $user_id)` | 改为实际 SQL 语义：`visibility IS NULL OR visibility='public' OR (visibility IN ('private','owner') AND user_id=ctx.userId)`，并保留 public-agent 收紧分支（`workspace.ts:166-186`）。 |
| P1 | spec:188 | “`hardy.ts` 等 fork 扩展表按实际业务归属并入…无需单独维护两套迁移链” | 事实修正：`hardy.ts` 无表，fork 表在 `userMemories/personality.ts`；基线有 `drizzle.fork.config.ts` → `migrations-fork` 独立 3 个 SQL。请在目标方案明确“合并为单一迁移链”的步骤与 2 张表归属。 |
| P1 | spec:24、286、393 | 93 家 Provider（~5.7 万行） | 改为 **92 个 Provider 目录**（`providers/` 93 目录含 `utils`；`providerRuntimeMap` 92 key，`vertexai` 在 `baseRuntimeMap`）；“~5.7 万行”限定为 `packages/model-runtime/src` 非测试 TS（57,429 行），`providers/` 非测试为 26,019 行。 |
| P1 | spec:422 | `response-compliance` 仓库 | 说明外部来源/路径；基线仓库根目录无此目录（仅 `.agents/skills/response-compliance/SKILL.md`），无法作为冻结仓库内测试套件直接引用。 |
| P2 | spec:20、175 | `lambda 155+` | 若指根 router key 应为 138（含 healthcheck，137 路由）；若指其他口径请写明或删掉“155+”。 |
| P2 | spec:18、175 | `packages/*` 132 个包 | 132 只等于 `packages/*` 一级目录 126 + `packages/business/*` 6；`packages/achaos/*` 另有 7 个真实包、`test/fixtures` 另有 2 个 fixture `package.json`，按 `package.json` 为 139（去 fixture 137）。请在 spec 固定口径并改数。 |

## 4. 口径不明需主管裁定的条目清单（②）

1. **`apps/server/src` 与 `packages` 的“非测试”边界**：当前与 spec 数值吻合的口径只按文件名剔除 `.test.`/`.spec.`，仍包含 `__tests__/` 下未带 marker 的 helper/mocks（apps/server/src 24 个，packages 31 个，使 2,439/449,123 与 5,532/832,618 成立）。是否应把所有 `__tests__/`/`/test/` 目录也排除（若再排除任何 `__tests__/` 目录，实测为 apps/server/src 2,415 文件 / 446,572 行、packages 5,501 文件 / 828,502 行；需主管确认最终统计规则并统一 spec 与 CI）。详见 `verify_baseline.py` 与 `count_trpc.cjs` 的说明。
2. **132 个包的口径**：是“顶层 `packages/*` + `business/*` 目录数（132）”，还是“实际 `package.json` 包数（137，含 achaos 7；含 fixture 139）”？建议明确 workspace 真实包口径为 137（或声明排除 achaos/fixture 后为 132）。
3. **tRPC procedure 统计口径**：去重挂载为 1,695；若按各根路由“暴露面”相加（mobile 复用重复计）为 2,514；是否计 `business-server` lambda routers、是否计 dead 文件（`_template.ts` 5 个、`lambda/taskTemplate.ts` 3 个）、是否计 `healthcheck`？需主管确定迁移契约基线数字，建议冻结为 1,695（附 mobile 暴露 823 说明）。
4. **Workflow 计数**：端点/工作流 14 vs 目录 15（含 `middlewares`）；请确认 spec 统一使用“14 个挂载工作流”，并将 `middlewares` 不计入。
5. **Provider 计数与行数范围**：目录 93 含 `utils`，厂商 92；~5.7 万行仅对整个 `model-runtime/src` 非测试成立；请确认“Provider 数=92”及行数统计范围（是否含 `providers/` 测试）。
6. **Builtin Tool 清单**：现有包 44 vs spec 的 49 个名字；5 个无包名中哪些是目标新增/外部工具、哪些应删除（`topic-reference` 代码已注明移除；`web-onboarding` 是内置 Agent）？需冻结“现有工具包”与“目标工具清单”两个集合。
7. **Redis 域计数**：38 个导出业务域 vs 37 条 import 语句；请确认口径为 38，并决定 `client.ts`/`cache.ts` 等共享模块是否单列（域目录 44 模块文件）。
8. **`src/services` 169 / 1,911 的来源**：当前基线无法复现；请确认是旧 commit 数据还是需要重测（实测 188 非测试文件 / 1,270 非测试调用；含测试 1,567）。另：`__tests__` 和非 `.test.` 测试辅助文件是否排除也需统一口径。
9. **`deleted_at` 墓碑表范围**：5 张墓碑语义表（含 `document_comments`、`acceptance_comments`）是否全部纳入 Layer 1 不变量与测试矩阵？`trash_items.deleted_at` 是否单独列为回收时间字段？
10. **hardy schema / fork 表纳入范围**：是否将 2 张 `hardy` 表计入 269 基线并在 Layer 1 合并迁移链（现基线实际有 `migrations-fork` 3 个 SQL）；`nextauth` 4 表迁移时删除后基线数字是否仍计 269？请主管裁定对账基线和迁移后目标（269 → 265？）的计数口径。
11. **`relations.ts` 的 3 张 join 表归属**（`agents_to_sessions`、`files_to_sessions`、`file_chunks`）以及 26 个未归属 router（尤其是 `shareChat`/`referral`/`spend`/`subscription`/`workspace*`）归入 7 大上下文的边界；这直接影响 Layer 1 的 Domain 归属。
12. **`response-compliance`**：是否为外部独立仓库（需给出 pin/commit），还是属于 `.agents/skills` 文档引用；Layer 6 协议合规验收依赖它，需明确入口。
13. **`hasActiveWorkspaceMembership`**：是作为历史概念名保留，还是改为实际代码的 `isNull(workspace_members.deleted_at)` 检查并在 Go 侧定义同名端口？Layer 1 测试矩阵需以哪一种为准。

---

## 5. 已核实事实与待确认事项

### 已核实事实（均有命令/行号证据）
- `5270b46b30a` 上 `apps/server/src`：2,439 个非测试 TS 家族文件、449,123 行；`packages`：5,532 文件、832,618 行（同口径）；`schemas/index.ts` 91 导出；public `pgTable` 267 张 + `hardy` 2 张 = 269 张唯一表。
- 37 个 `route.ts`；14 个实际挂载 workflow（15 目录含 `middlewares`）；44 个 `builtin-tool-*` 包；7 个本地 chat-adapter + 3 个外部 `@chat-adapter` 平台；38 个 Redis 导出域（37 import 语句）；`src/services` 188 个非测试文件、1,270 个非测试客户端调用点。
- `TRASH_AWARE_TABLES` 24 张与 spec 名单逐项一致；`softDeleteColumns` 表 24 张；`deleted_at` 列共 6 张表（5 张墓碑语义 + `trash_items` 回收时间）。
- `idGenerator.ts` 51 个前缀，spec 25 个关键前缀全部命中；KeyVaults 的 key 长度/IV 12 字节/16 字节 tag/三段格式/active-first fallback 与代码逐行吻合。
- 5 类认证主体均有代码入口；`actingAgentId`/`spendOrigin`/`heteroOperationCapabilities`/`clientIp`/`clientGeo` 为服务端注入字段并有安全注释。
- 12/12 Markdown 相对链接与所有 inline 基线路径存在；`nextauth.ts` 4 张表存在；`hardy.ts` 无表，fork 表位于 `userMemories/personality.ts`，独立 fork 迁移链存在。

### 待确认事项
- spec 中 `response-compliance` 的仓库来源/测试入口（基线根目录不存在）。
- 132 包、93 Provider、169 services/1,911 calls、1,739 procedures 等口径（见 §4 裁定清单）的最终采纳值。
- `hardy` schema/fork 迁移链与 `nextauth` 删除后的目标表数口径（基线 269 vs 迁移后 265）。
- §4 26 个未归属 router 与 3 张 join 表的最终域归属。
- `visibility` 实际 SQL 语义（含 NULL、`owner` 与 public-agent gate）在 Go `PermissionEvaluator`/store 中如何复刻，需在 Layer 1 设计确认。

## 6. 覆盖范围与限制

- **覆盖**：冻结 commit `5270b46b30a` 的 `apps/server/src`、`packages/*`、`src/services` 与 spec 引用的源码文件；逐项检查 spec §1.1、§4、§5、§6.5、§6.7 的定量/引用声明；只读静态核验 + TypeScript AST 解析 + 脚本重跑。
- **未覆盖**：未运行应用、测试、构建或数据库迁移（本任务为只读基线清点，不评估运行时等价性、性能或迁移可执行性）；未逐一核对 `packages/*` 内部每个源文件的内容；未检查 `spec` 中纯设计目标（如 6 协议内核、3 可执行体、TOML 声明式改造）的可行性；未对 `apps/server/src` 行数以外的大型设计文档/注释做语义审查。
- **运行时/集成结论**：本报告仅给出基线静态对账，不等价于 Layer 0/1 验收通过，也不代表 Go/Rust 迁移方案已通过等价性或性能验收。
