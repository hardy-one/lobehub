# L1-0.5 基线口径裁定书（N-0.1 审计对账 + 269→268 表数纠正）

- **任务**：LOBE-608（L1-0.5；父任务 LOBE-593）
- **冻结基线**：`5270b46b30a5f292569709f82eb5d4a1cdc14bda`（v2.3.9）
- **裁定分支 / 工作树**：`refactor/native-baseline-rulings` @ `/home/hardy/Workspace/LobeHub/lobehub-native-rulings`；基线父提交 `d481aae6750`（`refactor/native-backend`）
- **输入基线**：
  - N-0.1 审计：`docs/development/native-backend-migration-baseline-audit.md`（`refactor/native-baseline-audit` @ `0839bc821a3`）
  - N-0.3 契约盘点：`docs/development/native-migration-contract-map.md`（`refactor/native-contract-map` @ `712d56bef87`）
  - N-0.4 Schema 基线：`docs/development/native-migration-db-schema-baseline.md` + `db/schema.sql`（`refactor/native-db-schema` @ `50d5ca501a1`）+ `docs/development/database-schema.dbml`
  - 审计资产：`docs/development/native-migration-assets/`
- **复核环境与边界**：设备 Venus（Linux x64，16 逻辑核 / 30 GiB）；只读静态清点与既有清点脚本重跑，未构建、未运行应用、未执行 DB 迁移、未改动其他 worktree（`lobehub/`、`lobehub-native-rewrite`、`lobehub-native-audit` 等只读）。
- **使用范围**：本文件冻结静态基线口径，供 Layer 1–6 验收引用；不等价于运行时等价性、性能或数据迁移可执行性验收。

## 0. 先核实纠正：表数 269 → 268（`betterauth_user` 是注释行）

**裁定：冻结基线业务表数 = 268 张（266 张 `public` + 2 张 `hardy`），以 `db/schema.sql` 与 `docs/development/database-schema.dbml` 为准。** N-0.1 审计的 269 张多计了 `public.betterauth_user`；该表只存在于注释行中。审计分支原文件不改；本裁定作为 269→268 的权威说明。

### 证据

1. **集合差只有 `betterauth_user`**：`database-schema-inventory.json` 的 `tables` 为 269 条（`database-schema-inventory.json:1246` 有 `"name": "betterauth_user"`），`db/schema.sql` 的 `CREATE TABLE` 为 268 张；差集 `inventory - schema = ['betterauth_user']`，反向差集为空。

   ```bash
   cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
   python3 - <<'PY'
   import json, re
   inv = {t['name'] for t in json.load(open('docs/development/native-migration-assets/database-schema-inventory.json'))['tables']}
   sql = {m.group(1).split('.')[-1].strip('"') for m in re.finditer(
       r'^CREATE TABLE\s+([^\s(]+)\s+\(', open('/home/hardy/Workspace/LobeHub/lobehub-native-db-schema/db/schema.sql').read(), re.M)}
   print(len(inv), len(sql), sorted(inv - sql), sorted(sql - inv))
   PY
   # 269 268 ['betterauth_user'] []
   ```

2. **`betterAuth.ts:14` 是被注释掉的声明**：

   ```bash
   cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
   sed -n '14p' packages/database/src/schemas/betterAuth.ts
   # // export const user = pgTable('betterauth_user', {
   ```

   该文件实际生效的 `pgTable` 只有 5 张：`auth_sessions`（`:27`）、`accounts`（`:47`）、`verifications`（`:71`）、`two_factor`（`:87`）、`passkey`（`:103`）；没有 `betterauth_user`。

3. **审计统计脚本没有剥离注释**：`docs/development/native-migration-assets/scripts/verify_baseline.py:75` 的正则 `(pgTable|hardySchema\.table)\s*\(\s*[`'"]\(\[A-Za-z0-9\_]+)\[`'"]` 直接对原始文本执行 `finditer`（`:80-82`），不区分注释；因此 `betterAuth.ts:14` 被计为 `line: 14` 的 `betterauth_user` 表（inventory 条目字段 `file: "packages/database/src/schemas/betterAuth.ts", line: 14`）。

4. **生效定义、`schema.sql`、DBML 三者一致为 268**：

   ```bash
   cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
   # 仅排除注释行后重新统计 schema 源定义
   # actual defs 268 Counter({'public': 266, 'hardy': 2})；betterauth_user in actual? []

   cd /home/hardy/Workspace/LobeHub/lobehub-native-rulings
   grep -c '^CREATE TABLE ' db/schema.sql              # 268（266 public + 2 hardy）
   grep -c '^table ' docs/development/database-schema.dbml  # 268
   grep -n '^table hardy' docs/development/database-schema.dbml
   # 6023:table hardy.user_personality_profile_histories {
   # 6047:table hardy.user_personality_profiles {
   grep -ni 'betterauth_user' docs/development/database-schema.dbml db/schema.sql
   # 无输出：schema.sql 与 DBML 均不含 betterauth_user
   ```

**纠正范围**：`public` 表 267→266，总表数 269→268；`schemas/index.ts` 导出模块仍为 91（`betterAuth.ts` 模块仍存在）；`nextauth_*` 4 表仍然包含在 268 内。下游如需要机器可读的修订清单，应另用新文件名，不得回写审计分支的 `database-schema-inventory.json`；本裁定不另存 JSON。

---

## 1. 数字口径原则（含行数口径）

**裁定：**

- 迁移范围与验收以实测可枚举资产（inventory / 源码 / `schema.sql` / DBML）为准；spec 中无法在 `5270b46b30a` 复现的数字只作量级说明，不凑数（不反向挑选口径去贴合 spec）。
- **行数口径固定**：统计 `*.ts` / `*.tsx` / `*.mts`，按文件名排除 `.test.` 与 `.spec.`；`__tests__/` 目录下不带 `.test.`/`.spec.` marker 的 helper、mock、fixture **仍计入**。
- 据此冻结：`apps/server/src` = **2,439 文件 / 449,123 行**；`packages/**`（`git ls-files`）= **5,532 文件 / 832,618 行**。

**依据（实测）：**

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
find apps/server/src -type f \( -name '*.ts' -o -name '*.tsx' -o -name '*.mts' \) \
  ! -name '*.test.*' ! -name '*.spec.*' | wc -l                       # 2439
find apps/server/src -type f \( -name '*.ts' -o -name '*.tsx' -o -name '*.mts' \) \
  ! -name '*.test.*' ! -name '*.spec.*' -print0 | xargs -0 cat | wc -l # 449123

git ls-files packages | grep -E '\.(ts|tsx|mts)$' | grep -vE '\.(test|spec)\.' | wc -l
# 5532
git ls-files packages | grep -E '\.(ts|tsx|mts)$' | grep -vE '\.(test|spec)\.' \
  | tr '\n' '\0' | xargs -0 cat | wc -l
# 832618
```

参考对照（**不采纳**，仅说明差异）：若再排除任意 `__tests__/` 路径，`apps/server/src` 为 2,415 文件 / 446,572 行（少 24 个无 marker helper），`packages` 为 5,501 文件 / 828,502 行（少 31 个）。这与 “spec 数值可复现的唯一口径” 之差即这些 helper 文件。

## 2. 包数

**裁定：workspace 真实包为 137 个**（含 `packages/achaos/*` 7 个；排除 `packages/*/test/fixtures/*` 下 2 个 fixture `package.json`）；**不用 132**。

**依据（实测）：**

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
find packages -name package.json -not -path '*/node_modules/*' | wc -l
# 139
find packages -name package.json -not -path '*/node_modules/*' -not -path '*/test/fixtures/*' | wc -l
# 137
find packages -name package.json -not -path '*/node_modules/*' | grep 'test/fixtures'
# packages/style-equivalence/test/fixtures/mini-repo/package.json
# packages/style-equivalence/test/fixtures/shape-repo/package.json
ls -d packages/achaos/*/ | wc -l  # 7（@achaos/{core,database,process,runner,runtime,testing,tracing}）
```

`132` 只等于一级目录 `packages/*` 126 个 + `packages/business/*` 6 个（目录计数，未计 `packages/achaos/*` 的 `package.json`）。`pnpm-workspace.yaml` 写 `packages/**`，故以含 `achaos`、排除 fixture 的 137 冻结。

## 3. tRPC procedure

**裁定：基线 = 1,695 个去重挂载 procedure**：`lambda` 1,653 / `async` 9 / `mobile` 新增 4 / `tools` 29。`lambda` 根 router 顶层 key 138（含 `healthcheck`）。**不计** dead/unreachable 模板（`apps/server/src/routers/lambda/_template.ts` 5 个、`apps/server/src/routers/lambda/taskTemplate.ts` 3 个）。`mobile` 暴露面含复用共 **823**，单独记录，不并入 1,695。

**依据（实测命令输出）：**

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
node docs/development/native-migration-assets/scripts/count_trpc.cjs | python3 -c \
  'import json,sys; d=json.load(sys.stdin); print(d["groupCounts"]); print("duplicatesInLambda", d["duplicatesInLambda"])'
# {'lambda': 1653, 'async': 9, 'mobileNew': 4, 'tools': 29, 'uniqueTotal': 1695,
#  'mobileExposedIncludingReused': 823,
#  'deadUnreachableExcluded': {'apps/server/src/routers/lambda/_template.ts': 5,
#                              'apps/server/src/routers/lambda/taskTemplate.ts': 3}}
# duplicatesInLambda 0
```

说明：N-0.3 契约盘点给的是 Layer 3 行级映射表，按暴露面记录 2,492 条（含 `mobile` 镜像 783），不属于本条的 “去重挂载” 计数口径；Layer 3 的 procedure→service/RPC 映射以 N-0.3 行级 JSON 为准，数量验收引用本条 1,695。

## 4. Workflow

**裁定：基线为 14 个挂载工作流**（`workflows/index.ts` 实际 `app.route()` 14 条）；**15** 是含 `middlewares/` 的目录数，不是工作流数。

**依据：**

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
find apps/server/src/router-hono/workflows -mindepth 1 -maxdepth 1 -type d | wc -l
# 15
find apps/server/src/router-hono/workflows -mindepth 1 -maxdepth 1 -type d ! -name middlewares | wc -l
# 14
grep -c "app.route('" apps/server/src/router-hono/workflows/index.ts
# 14（挂载行 25-38；middlewares/ 只有 qstashAuth.ts 等）
```

N-0.3 §7 同口径：14 families / 15 directories / 52 endpoints。

## 5. Provider 与行数范围

**裁定：Provider 为 92 家**（`providers/` 下 93 个目录含共享 `utils/`，非厂商）；**57,429 行**对应 `packages/model-runtime/src` 非测试 TS；`providers/` 非测试 TS 为 **26,019 行**。不使用 “93 家 Provider”。

**依据（实测）：**

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
ls -d packages/model-runtime/src/providers/*/ | wc -l                    # 93
ls -d packages/model-runtime/src/providers/*/ | grep -v '/utils/$' | wc -l  # 92
grep -c '^  [A-Za-z0-9_]*:' packages/model-runtime/src/runtimeMap.ts     # 92（providerRuntimeMap @ :93）
find packages/model-runtime/src -type f \( -name '*.ts' -o -name '*.tsx' -o -name '*.mts' \) \
  ! -name '*.test.*' ! -name '*.spec.*' -print0 | xargs -0 cat | wc -l    # 57429
find packages/model-runtime/src/providers -type f \( -name '*.ts' -o -name '*.tsx' -o -name '*.mts' \) \
  ! -name '*.test.*' ! -name '*.spec.*' -print0 | xargs -0 cat | wc -l    # 26019
```

补充核对：`packages/model-runtime/src/core/RouterRuntime/baseRuntimeMap.ts:43` 另有 `vertexai: LobeVertexAI`（`:18` import），`utils/` 内是 `modelsDev.ts` / `opencodeGateway.ts` / `resolveProviderRouteModels.ts`（非厂商）。

## 6. Builtin Tools

**裁定：现有 `builtin-tool-*` 包 = 44 个**。spec §6.5 的 49 个工具名不作为基线；其中 5 个在基线无对应包：`topic-reference`（已移除，见注释）、`web-onboarding`（是内置 Agent slug，不是工具包）、`lobe-delivery-checker`、`agent-account`、`channel`。超出 44 个现有包的新工具，必须另立显式 Task，不得以 spec 的 49 名当作已存在基线。

**依据（实测）：**

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
ls -d packages/builtin-tool-*/ | wc -l   # 44
for n in topic-reference lobe-delivery-checker web-onboarding agent-account channel; do
  printf "%s pkg=" "$n"; ls -d packages/builtin-tool-$n 2>/dev/null | wc -l
done
# 5 行均为 0
sed -n '70p' apps/server/src/routers/lambda/topic/queries.ts
#  * @deprecated The `lobe-topic-reference` tool was removed; agents read topics with
sed -n '22p' packages/builtin-agents/src/types.ts
#  webOnboarding: 'web-onboarding',
```

`artboard` 与 `canvas` 两个包都存在，其余 44 个 spec 名与 44 个包逐一对应（明细见 `provider-tool-platform-inventory.json`）。

## 7. Redis 业务域

**裁定：Redis 业务域 = 38 个导出域**（`redisService` 键）。37 是 import 语句数，不是域数 ——`managedCredentialCommand` 与 `managedCredentialRun` 共用同一 import（`apps/server/src/services/redis/index.ts:24`）。`client.ts`、`cache.ts` 等共享传输 / 缓存模块不单列为业务域（非 index、非测试模块文件共 44 个）。

**依据（实测）：**

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
  --spec /home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md \
  | python3 -c "import json,sys; d=json.load(sys.stdin)['redis']; print(d['serviceKeyCount'], d['importStatementCount'], d['moduleFilesExcludingIndexAndTests'])"
# 38 37 44
sed -n '24p' apps/server/src/services/redis/index.ts
# import { managedCredentialCommand, managedCredentialRun } from './managedCredentialCommand';
```

38 个导出键清单见 `docs/development/native-migration-assets/redis-domain-inventory.json`；spec §5.4 高并发 15 域全部在 38 键中。

## 8. `src/services`

**裁定：`src/services` 冻结为 188 个非测试 `.ts/.tsx` 文件、1,270 个非测试 tRPC 客户端调用点**（含测试为 1,567）；`169 / 1,911` 无法在基线复现，**不用**。总文件 300（`.ts` 297 + `.tsx` 1 + `.json` 2）；其中 110 个非测试文件含至少 1 处客户端调用。

**依据（实测）：**

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
  --spec /home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md \
  | python3 -c "import json,sys; print(json.load(sys.stdin)['frontendServices'])"
# {'allFiles': 300, 'tsFiles': 297, 'tsxFiles': 1, 'allTsTsxFiles': 298,
#  'nonTestTsTsxFiles': 188, 'filesWithClientCallNonTest': 110,
#  'clientCallSitesNonTest': 1270, 'clientCallSitesIncludingTests': 1567, ...}
```

调用点口径：正则 `\b(lambdaClient|asyncClient|toolsClient|mobileClient|trpcClient)\.[A-Za-z0-9_]+`；测试判定含 `.test.` / `.spec.` / `__tests__` / `__mocks__`。逐文件明细见 `frontend-services-inventory.json`。

## 9. 墓碑语义（`deleted_at`）

**裁定：基线共有 5 张 `deleted_at` 墓碑语义表，纳入 Layer 1 不变量**：

| 表                    | `deleted_at` 语义与依据（`5270b46b30a`）                                                                                                                                               |
| :-------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `agent_documents`     | `packages/database/src/schemas/agentDocuments.ts:53` 定义表，`:137` `deletedAt: timestamptz('deleted_at')`；注释 `:134-136` “Soft delete timestamp. Non-null means logically deleted.” |
| `topic_comments`      | `packages/database/src/schemas/topicComment.ts:80` 定义表，`:130` `deletedAt`；注释 `:122-129` “Tombstone-with-replies marker…”                                                        |
| `workspace_members`   | `packages/database/src/schemas/workspace.ts:58` 定义表，`:76` `deletedAt`；活跃成员以 `deleted_at IS NULL` 判定（`models/workspaceMember.ts:81`）                                      |
| `document_comments`   | `packages/database/src/schemas/documentComment.ts:16` 定义表，`:53` `deletedAt`；注释 `:52` “Tombstone retained only while a deleted root still has replies.”                          |
| `acceptance_comments` | `packages/database/src/schemas/acceptanceComment.ts:38` 定义表，`:136` `deletedAt`；注释 `:135` 同上                                                                                   |

**`trash_items.deleted_at` 仅表示进入回收站 / 回收记录时间**（`packages/database/src/schemas/trash.ts:35` 定义表，`:71` `deletedAt: timestamptz('deleted_at').notNull().defaultNow()`，`:73` `expiresAt`），不是行级墓碑，不参与 `is_deleted` 读取过滤。

**依据汇总**：全库带 `deleted_at` 列的表为 6 张（`verify_baseline.py` 的 `deletedAtTables`: `acceptance_comments`, `agent_documents`, `document_comments`, `topic_comments`, `trash_items`, `workspace_members`）；其中 5 张墓碑 + `trash_items` 回收时间。Layer 1 读活跃行统一 `deleted_at IS NULL`，不要与 24 张回收站表的 `is_deleted IS NOT TRUE` 混用。

## 10. 表数 / `hardy` / `nextauth`

**裁定：**

- 基线业务表 **268 张** = 266 `public` + 2 `hardy`（`hardy.user_personality_profiles`、`hardy.user_personality_profile_histories`），以 `db/schema.sql` 与 `database-schema.dbml` 为准（见 §0）。
- `hardy` 2 表与 fork 迁移链（`packages/database/migrations-fork/` 3 个 SQL：`0000_fork_schema.sql`、`0001_personality_tables.sql`、`0002_messages_personality_cursor_index.sql`）**纳入唯一迁移链**（Layer 1 将 upstream 250 条 journaled + fork 3 条按序合并，不保留第二套独立管理链）。
- `nextauth_*` 4 表（`nextauth_accounts`、`nextauth_authenticators`、`nextauth_sessions`、`nextauth_verificationtokens`）**Layer 1 保留**；删除属于 Layer 3 显式迁移，不改变本条基线 268。

**依据：**

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-rulings
grep -c '^CREATE TABLE ' db/schema.sql                       # 268
grep '^CREATE TABLE ' db/schema.sql | sed -E 's/^CREATE TABLE ([^ (]+) .*/\1/' \
  | sed -E 's/^"(.*)"/\1/' | awk -F. '{print $1}' | sort | uniq -c  # 266 public, 2 hardy
grep -n '^CREATE TABLE hardy\.' db/schema.sql
# 88:CREATE TABLE hardy.user_personality_profile_histories (
# 112:CREATE TABLE hardy.user_personality_profiles (
grep -c '^CREATE TABLE public\.nextauth_' db/schema.sql      # 4
grep -n '^CREATE TABLE public\.nextauth_' db/schema.sql
# 3601 nextauth_accounts / 3620 nextauth_authenticators / 3636 nextauth_sessions / 3647 nextauth_verificationtokens

cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
grep -n "pgTable(" packages/database/src/schemas/nextauth.ts
# 15, 46, 64, 82（nextauth.ts 4 表）
ls packages/database/migrations-fork/   # 0000_fork_schema.sql 0001_personality_tables.sql 0002_messages_personality_cursor_index.sql
python3 -c "import json; print(len(json.load(open('packages/database/migrations-fork/meta/_journal.json'))['entries']))"  # 3
```

补充：`db/schema.sql` 不含 `drizzle` 记录表（导出时 `--exclude-schema=drizzle`），不含 `betterauth_user`；DBML 268 表（`docs/development/database-schema.dbml`，其中 `table hardy.*` 在 `:6023`、`:6047`）。

## 11. Workspace / 权限语义

**裁定：以实际 SQL 语义为准，Go 侧按下列规则实现，不得按 spec 的简化式 `(visibility != 'private' OR user_id = $user)`：**

- **个人空间**（`workspaceId` 为空）：`workspace_id IS NULL AND user_id = $userId`（`packages/database/src/utils/workspace.ts:152-154`）。
- **团队空间可见性**：`visibility IS NULL OR visibility = 'public' OR (visibility IN ('private','owner') AND user_id = $userId)`（`workspace.ts:171-177`）。
- **public-agent 收紧分支保留**：当 `ctx.callerAgentVisibility === 'public'` 时，仅允许 `visibility IS NULL OR visibility = 'public'`（`workspace.ts:159-165`），不得命中创建者私有行。
- **`hasActiveWorkspaceMembership`**：Go 侧新建端口与 helper，语义为 `workspace_members` 的活跃行（`deleted_at IS NULL`，参考 `packages/database/src/models/workspaceMember.ts:77-83`，该查询 `isNull(workspaceMembers.deletedAt)` 在 `:81`）。

**核实更正（重要）**：N-0.1 报告称 `hasActiveWorkspaceMembership` 不是现有生产符号（只有测试 mock），这与 `5270b46b30a` 不符。复核发现 TS 基线存在同名生产 helper：`packages/database/src/models/workspace.ts:68` `hasActiveWorkspaceMembership`，经 `getActiveWorkspaceMembershipRole`（`:20-41`，查询 `workspace_members` join `workspaces`，条件含 `isNull(workspaceMembers.deletedAt)` 于 `:32`）得到结果；生产调用见 `packages/trpc/src/lambda/context.ts:14`（import）与 `:324`（调用）、`apps/server/src/services/heterogeneousAgent/operationPrincipal.ts:109`、`apps/server/src/services/mcp/elicitation/deviceGrant.ts:36`、`apps/server/src/services/workRegistration/agentWork.ts:134`。因此裁定为：**TS 侧语义有现成参照片段；Go 侧仍是新建端口与 helper（不复用 TS 实现），按上述活跃行语义与可见性过滤复刻**。N-0.1 的该项表述予以勘误（疑为仅检索了 `apps/server/src` 范围）。

## 12. 未归属 router 与 join 表

**裁定：以 N-0.3 契约盘点为准补全；N-0.3 的 `ROUTER_CONTEXT`（`scripts/native-inventory/context-map.mjs`）已为全部 26 个 lambda router 给出上下文归属，`unmapped = 0`。** 3 张 join 表按 “读主表域” 归属：`agents_to_sessions → agent`、`files_to_sessions → knowledge`、`file_chunks → knowledge`。

### 12.1 26 个原未归属 router（N-0.3 补全）

> 依据均来自 N-0.3 `scripts/native-inventory/context-map.mjs` 的 `ROUTER_CONTEXT` 行（下表 `map:行号`），procedure 数来自 N-0.3 `contract-procedures.json`（`0` 者即 N-0.3 §8.1 列出的 OSS 0-procedure 空壳，cloud 覆盖后同路径）；主表列为基线代码 / 表名核对。

| Router              | N-0.3 归属     | procedures | 依据 / 主表与说明                                                                                                                                                 |
| :------------------ | :------------- | ---------: | :---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `artifactShare`     | `workspace`    |          1 | `map:41`；`packages/business-server/src/lambda-routers/artifactShare.ts`（stub）；workspace 分享                                                                  |
| `fileShare`         | `knowledge`    |          3 | `map:67`；`packages/business-server/src/lambda-routers/fileShare.ts`；主表 `file_shares` / `files`                                                                |
| `pageShare`         | `knowledge`    |          3 | `map:99`；`packages/business-server/src/lambda-routers/pageShare.ts`；主表 `document_shares` / `documents`                                                        |
| `followUpAction`    | `conversation` |          1 | `map:68`；`apps/server/src/routers/lambda/followUpAction.ts`（`FollowUpActionService`，消息后续动作）                                                             |
| `group`             | `conversation` |         23 | `map:74`；`apps/server/src/routers/lambda/agentGroup/*`（`ChatGroupModel` / `AgentModel` / `ResourcePermissionModel`）；主表 `chat_groups` / `chat_groups_agents` |
| `taskTemplate`      | `workspace`    |          6 | `map:123`；`apps/server/src/routers/lambda/taskTemplate.ts`（`TaskTemplateService`）                                                                              |
| `userSkill`         | `agent`        |          2 | `map:135`；`apps/server/src/routers/lambda/userSkill.ts`（`UserSkillService`，用户级 skill 库）                                                                   |
| `workspace`         | `identity`     |          9 | `map:143`；`packages/business-server/src/lambda-routers/workspace.ts`；主表 `workspaces`                                                                          |
| `workspaceAuditLog` | `identity`     |          1 | `map:144`；`packages/business-server/src/lambda-routers/workspaceAuditLog.ts`；主表 `workspace_audit_logs`                                                        |
| `workspaceMember`   | `identity`     |          7 | `map:148`；`packages/business-server/src/lambda-routers/workspaceMember.ts`；主表 `workspace_members` / `workspace_invitations`                                   |
| `workspaceUsage`    | `identity`     |          1 | `map:150`；`packages/business-server/src/lambda-routers/workspaceUsage.ts`（用量 / 订阅汇总）                                                                     |
| `agentShare`        | `agent`        |          0 | `map:29`；OSS 空壳；主表 `agent_shares`                                                                                                                           |
| `channel`           | `conversation` |          0 | `map:48`；OSS 空壳；主表 `channels`                                                                                                                               |
| `contact`           | `conversation` |          0 | `map:54`；OSS 空壳；主表 `user_contacts`                                                                                                                          |
| `shareChat`         | `conversation` |          0 | `map:117`；OSS 空壳；聊天分享状态                                                                                                                                 |
| `accountDeletion`   | `identity`     |          0 | `map:15`；OSS 空壳；账号身份域                                                                                                                                    |
| `referral`          | `identity`     |          0 | `map:108`；OSS 空壳                                                                                                                                               |
| `spend`             | `identity`     |          0 | `map:118`；OSS 空壳；计费 / 身份运营域                                                                                                                            |
| `storageOverage`    | `identity`     |          0 | `map:119`；OSS 空壳；计费运营域                                                                                                                                   |
| `subscription`      | `identity`     |          0 | `map:120`；OSS 空壳；订阅运营域                                                                                                                                   |
| `topUp`             | `identity`     |          0 | `map:128`；OSS 空壳；充值运营域                                                                                                                                   |
| `waitlist`          | `identity`     |          0 | `map:139`；OSS 空壳                                                                                                                                               |
| `workspaceCredits`  | `identity`     |          0 | `map:146`；OSS 空壳；workspace 计费运营域                                                                                                                         |
| `workspaceCreds`    | `identity`     |          0 | `map:145`；OSS 空壳；workspace 凭据域                                                                                                                             |
| `workspaceData`     | `identity`     |          0 | `map:147`；OSS 空壳；workspace 数据运营域                                                                                                                         |
| `workspaceTeam`     | `identity`     |          0 | `map:149`；OSS 空壳；主表 `workspace_teams` / `workspace_team_members`                                                                                            |

**规则核对说明**：N-0.3 对全部 26 个 router 均已显式归属（0 个未归属），其中 11 个有 procedure 记录（共 57 条），15 个为 OSS 0-procedure 空壳。任务口径中的 “router 按读写主表归属，无主表的归 `integration`” 与 N-0.3 现状有一处差别：N-0.3 将无独立主表的运营 / 账号类 router（如 `accountDeletion`、`referral`、`spend`、`storageOverage`、`subscription`、`topUp`、`waitlist`、`workspaceCredits`、`workspaceCreds`、`workspaceData`，以及仅返回空值的 `workspaceUsage` 等）归入 `identity`（或按域归 `conversation`/`agent`），并未归 `integration`。因本裁定明确 “以 N-0.3 契约盘点为准”，当前冻结 N-0.3 映射；若主管要求严格执行 “无主表→integration”，应在 Layer 3 调整 `context-map.mjs` 并重跑 `enumerate-contracts.mjs --check`，不在本裁定中绕开契约清单改挂。

### 12.2 3 张 join 表（归读主表域）

| join 表              | 归属上下文  | 读主表 / 依据                                                                                                                                                                                                                                                                       |
| :------------------- | :---------- | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `agents_to_sessions` | `agent`     | 定义 `packages/database/src/schemas/relations.ts:29`（FK `agent_id → agents.id`）；生产读取集中在 `models/agent/context.ts:126-127`、`models/agent/index.ts:244-245`、`models/agent/delete.ts:84-99`、`models/message/delete.ts:245-257`；主表为 `agents`（N-0.3 `agent: 'agent'`） |
| `files_to_sessions`  | `knowledge` | 定义 `relations.ts:52`；读主表 `files` / `topics`：`models/file.ts:622-625`、`:676-681`、`utils/fileReferences.ts:40`（N-0.3 `file: 'knowledge'` `map:66`）                                                                                                                         |
| `file_chunks`        | `knowledge` | 定义 `relations.ts:75`；读主表 `files` / `chunks`：`models/chunk.ts:78-160`、`models/file.ts` 删除级联；N-0.3 `chunk: 'knowledge'`（`map:49`）                                                                                                                                      |

`relations.ts` 的 3 张 join 表不属于独立业务域；按上述读主表归属后，原 “3 张 join 表未归属” 关闭。

## 13. `response-compliance`

**裁定：基线仓库没有 OpenResponses 合规测试套件的源码**；仅在 `.agents/skills/response-compliance/SKILL.md` 有使用说明，并存在包装脚本 `packages/openapi/scripts/compliance-test.sh`（`packages/openapi/package.json:10` `test:response-compliance`）。该脚本运行时从外部仓库 `https://github.com/openresponses/openresponses.git` 的 `main` 分支克隆到 `packages/openapi/scripts/openresponses-compliance/`（gitignored），**没有 commit/tag pin**。因此：

- Layer 6 的协议合规验收**先用自建等价测试**（按 OpenResponses 契约自建覆盖）；不得把未固定版本的外部套件当作冻结基线内测试。
- 引入外部 `openresponses/openresponses` 套件必须**另立显式 Task**，并给出固定 commit SHA/pin 与运行环境；在此之前该项不构成 Layer 6 的阻塞依赖。

**依据：**

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
find . -path ./node_modules -prune -o \( -path '*response-compliance*' -o -path '*compliance-test*' \) -print
# ./.agents/skills/response-compliance
# ./.agents/skills/response-compliance/SKILL.md
# ./packages/openapi/scripts/compliance-test.sh
# 无测试套件源码目录
nl -ba packages/openapi/scripts/compliance-test.sh | sed -n '18,31p'
# 19 REPO_URL="https://github.com/openresponses/openresponses.git"
# 21 BRANCH="main"
# 30 git clone --depth 1 --branch "$BRANCH" "$REPO_URL" "$CACHE_DIR" --quiet
cat packages/openapi/scripts/.gitignore   # openresponses-compliance/
```

spec:422 引用的 `response-compliance` 即上述外部来源；spec 中无 pin 记录。

## 14. `agentGroup` 名称

**裁定：实际 router 名是 `group`**，不是 `agentGroup`。`apps/server/src/routers/lambda/index.ts:205` 为 `group: agentGroupRouter,`；对外 tRPC key 为 `lambda.group.*`（变量名 `agentGroupRouter` 是内部标识，不构成 router 名）。spec §4 的 `agentGroup` 一律按 `group` 理解；N-0.3 `context-map.mjs:74` 也是 `group: 'conversation'`。

**依据：**

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-audit
grep -n "group: agentGroupRouter" apps/server/src/routers/lambda/index.ts
# 205:  group: agentGroupRouter,
```

---

## 附 A. 与 N-0.1 审计报告的差异 / 勘误（本裁定生效后以本文件为准）

1. **表数**：N-0.1 的 269（267 public + 2 hardy）→ 本裁定 **268**（266 public + 2 hardy）。多出的 `public.betterauth_user` 是 `packages/database/src/schemas/betterAuth.ts:14` 注释行被 `verify_baseline.py:75` 正则误匹配；修正证据见 §0。
2. **`hasActiveWorkspaceMembership`**：N-0.1 称 “非现有符号、仅测试 mock”；实际在 `5270b46b30a` 的 `packages/database/src/models/workspace.ts:68` 有生产实现，并在 `packages/trpc/src/lambda/context.ts:14,324`、`apps/server/src/services/heterogeneousAgent/operationPrincipal.ts:109` 等调用；语义为 `workspace_members` 活跃行（`deleted_at IS NULL`）。Go 侧仍新建等价端口 /helper（见 §11）。
3. **未归属 router**：N-0.1 §2.13 相对 spec §4 列 26 个未归属；N-0.3 契约盘点（晚于 N-0.1）已在 `context-map.mjs` 全量归属（0 未归属），本裁定按 N-0.3 冻结（见 §12.1）。其中 “无主表→integration” 的简化说法与 N-0.3 将运营空壳归 `identity` 的现状不同，已在 §12.1 标注。
4. **N-0.3 暴露面 vs N-0.1 去重**：N-0.3 的 2,492 条是四组暴露面（含 mobile 镜像），不是去重挂载基线；计数基线仍为 §3 的 1,695。

---

## 附 B. 后续 Layer 验收引用口径（一页表）

| 维度                           | 冻结口径（`5270b46b30a`）                                                                                                                                                           | 依据                                                                | 适用 Layer         |
| :----------------------------- | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :------------------------------------------------------------------ | :----------------- |
| 行数统计规则                   | `.ts/.tsx/.mts`，按文件名排除 `.test.`/`.spec.`；`__tests__` 下无 marker helper 计入                                                                                                | §1 命令输出（`find` / `git ls-files`）                              | 全 Layer / 报告    |
| `apps/server/src`              | 2,439 文件 / 449,123 行                                                                                                                                                             | §1                                                                  | 全 Layer           |
| `packages/**`                  | 5,532 文件 / 832,618 行                                                                                                                                                             | §1                                                                  | 全 Layer           |
| 包数                           | **137**（含 `achaos` 7；排 fixture 2）                                                                                                                                              | §2、`package.json` 计数                                             | Layer 0/1          |
| Schema 模块                    | 91 个导出模块                                                                                                                                                                       | `schemas/index.ts`；N-0.1 §2.3                                      | Layer 1            |
| 业务表数                       | **268** = 266 `public` + 2 `hardy`（`betterauth_user` 不计）                                                                                                                        | §0、`db/schema.sql`、`database-schema.dbml`                         | Layer 1 / 迁移验收 |
| tRPC procedure                 | **1,695** 去重挂载（lambda 1,653 /async 9 /mobile 新增 4 /tools 29）；mobile 暴露 823 另记；dead template 不计                                                                      | §3、`count_trpc.cjs`                                                | Layer 3/5          |
| 文件路由                       | 37 个 `route.ts`                                                                                                                                                                    | N-0.1 §2.5（审计一致）                                              | Layer 5            |
| Workflow                       | **14** 个挂载工作流（15 目录含 `middlewares`）                                                                                                                                      | §4、`workflows/index.ts:25-38`                                      | Layer 1/4          |
| Provider                       | **92** 家（93 目录含 `utils`）；`model-runtime/src` 非测试 57,429 行；`providers/` 非测试 26,019 行                                                                                 | §5                                                                  | Layer 2B/4         |
| Builtin Tools                  | 现有 **44** 个包；49 名清单不作基线；5 个缺包名另案                                                                                                                                 | §6                                                                  | Layer 2B/3         |
| IM 平台                        | 10 大平台（7 `chat-adapter-*` + 3 `@chat-adapter/*`）                                                                                                                               | N-0.1 §2.9（审计一致）                                              | Layer 4B           |
| Redis 业务域                   | **38** 个导出域（37 条 import 语句；共享模块不单列）                                                                                                                                | §7、`redis-domain-inventory.json`                                   | Layer 1/3          |
| `src/services`                 | **188** 非测试文件 / **1,270** 非测试 tRPC 调用（含测试 1,567）                                                                                                                     | §8、`frontend-services-inventory.json`                              | Layer 5/6          |
| 墓碑表                         | **5** 张：`agent_documents`、`topic_comments`、`workspace_members`、`document_comments`、`acceptance_comments`；`trash_items` 仅回收时间                                            | §9、schema 行号                                                     | Layer 1 不变量     |
| 回收站表                       | 24 张 `TRASH_AWARE_TABLES`；活跃行 `is_deleted IS NULL`，读用 `IS NOT TRUE`                                                                                                         | N-0.1 §2.12a（审计一致）                                            | Layer 1 不变量     |
| `hardy` / 迁移链               | 2 张 `hardy` 表 + fork 3 SQL 并入单一迁移链（upstream 250 journaled → fork 3）                                                                                                      | §10、`migrations-fork/meta/_journal.json`                           | Layer 1（L1-4）    |
| `nextauth_*`                   | 4 表 L1 保留；删除为 Layer 3 显式迁移                                                                                                                                               | §10、`nextauth.ts:15/46/64/82`                                      | Layer 1 / Layer 3  |
| Workspace 可见性               | 个人 `workspace_id IS NULL AND user_id=$user`；团队 `visibility IS NULL OR visibility='public' OR (visibility IN ('private','owner') AND user_id=$user)`；public-agent 收紧分支保留 | §11、`utils/workspace.ts:152-177`                                   | Layer 1/3          |
| `hasActiveWorkspaceMembership` | Go 新建端口与 helper：`workspace_members` 活跃行（`deleted_at IS NULL`）；TS 基线已有同名生产 helper 可参照                                                                         | §11、`models/workspace.ts:20-41,68`、`models/workspaceMember.ts:81` | Layer 1/3          |
| Router 与 join 归属            | N-0.3 `ROUTER_CONTEXT` 26 个 router 全部归属（0 未归属）；3 join 表归读主表域：`agents_to_sessions→agent`、`files_to_sessions→knowledge`、`file_chunks→knowledge`                   | §12、`context-map.mjs`、`relations.ts:29/52/75`                     | Layer 3            |
| `response-compliance`          | 仓库无套件源码；仅 skill + 外部克隆脚本（`main` 分支，无 pin）；L6 先用自建等价测试，外部套件另立 Task 并给 pin                                                                     | §13、`compliance-test.sh:19-30`                                     | Layer 6            |
| `agentGroup` 名称              | router 实际 key 为 `group`（`lambda/index.ts:205`），非 `agentGroup`                                                                                                                | §14                                                                 | Layer 3/4          |

---

## 附 C. 复核命令索引（本次实跑，只读）

以下命令在对应工作树执行，退出码 0（除查无结果用 `grep`/`diff` 判空）：

```bash
# 在 /home/hardy/Workspace/LobeHub/lobehub-native-audit
python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
  --spec /home/hardy/Workspace/LobeHub/lobehub-native-rewrite/docs/development/native-backend-migration-spec.md
# exit 0；关键字段：packages.packageJsonExclTestFixtures=137, database.publicPgTable=267,
# database.hardySchemaTables=2, database.totalTables=269（误计 betterauth_user）,
# modelRuntime.providerDirs=93/providerDirsExcludingUtils=92/providersDirTsLinesNonTest=26019/
# packageSrcTsLinesNonTest=57429, frontendServices.nonTestTsTsxFiles=188/
# clientCallSitesNonTest=1270/clientCallSitesIncludingTests=1567,
# redis.serviceKeyCount=38/importStatementCount=37

node docs/development/native-migration-assets/scripts/count_trpc.cjs
# groupCounts: lambda 1653, async 9, mobileNew 4, tools 29, uniqueTotal 1695,
# mobileExposedIncludingReused 823, duplicatesInLambda 0

# 表数差集（inventory 269 vs schema.sql 268）与 betterauth_user 注释命中
# 详见 §0 命令块

# 在 /home/hardy/Workspace/LobeHub/lobehub-native-rulings
grep -c '^CREATE TABLE ' db/schema.sql                       # 268
grep -c '^table ' docs/development/database-schema.dbml      # 268
grep -c '^CREATE TABLE public\.nextauth_' db/schema.sql      # 4

# 在 /home/hardy/Workspace/LobeHub/lobehub-native-contract-map
grep -n "^\s\+\(accountDeletion\|...\|workspaceUsage\):" scripts/native-inventory/context-map.mjs
# 26 个 router 全部命中；详见 §12
```

**复核局限**：本裁定基于静态检索与既有清点脚本；未启动 PostgreSQL 重放迁移、未运行应用 / 测试、未做 Go 实现验证。`db/schema.sql` 的 268 计数来自已提交快照（N-0.4 已记录空库重放与还原验证），本任务不重跑数据库。后续 Layer 验收如发现 schema 快照更新，必须先复核本表并更新裁定版本。
