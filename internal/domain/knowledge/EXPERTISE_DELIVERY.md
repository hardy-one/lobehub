> **历史快照**：本文记录 LOBE-735 交付当时的实现与装配状态；当前 knowledge 域 10/10 服务均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/knowledge/api/README.md` 为准；历史门禁证据与数字保持原样。

# LOBE-735（L3 knowledge Expertise）交付报告

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-expertise`
- 分支：`refactor/native-layer3-knowledge-expertise`（基于主线 `refactor/native-backend`，未 push）
- 主线基线 SHA：`a3f7da6488d6f4853836bf25dbd6989232e1709d`
  - 主线 `git log -8 --oneline` 已确认包含 LOBE-730 的 727→728→729 三个 merge：

    ```text
    a3f7da6488d 🔀 merge(native): wire KnowledgeBaseSearchService to PostgreSQL stores (LOBE-729)
    74c85220394 🔀 merge(native): add team, user settings and invitation PostgreSQL stores (LOBE-728)
    1ffb5d4c850 🔀 merge(native): add Topic ConnectRPC API with PG tests (LOBE-727)
    9d44f0ac51d ✨ feat(knowledge): wire KnowledgeBaseSearchService to PostgreSQL stores (LOBE-729)
    ed8708c6403 ✨ feat(workspace): add team, user settings and invitation PostgreSQL stores (LOBE-728)
    a0689f7b01d ✨ feat(conversation): add Topic ConnectRPC API with PG tests
    ```

- 交付（实现 + 测试 + proto/生成物 + README）提交：
  `fa97adbe61ab9ead302b86e8cb5522e99c9f2794`
  `✨ feat(knowledge): add expertise PostgreSQL store and ConnectRPC API (LOBE-735)`
- 本交付报告作为后续 docs 提交落在同一分支；分支 HEAD 以 `git log -1` 为准。
- 工作区：`git status --short` 为空（`STATUS_LINES=0`）。
- 范围：
  - 新建 `proto/lobehub/v1/knowledge/expertise.proto`（`ExpertiseService`，28 unary RPC），
    不修改 `proto/lobehub/v1/knowledge/knowledge.proto`；
  - 新增 `internal/domain/knowledge/{core,store,app,api}/expertise*`，实现 domains / bindings /
    lessons / revisions / runs / hits / snapshots / insights 的真实 PostgreSQL store、
    纯逻辑 core、app 端口编排与 ConnectRPC handler；
  - 真实 PG 测试（临时库 `lobe_native_knowledge_*`，测试后 `DROP ... WITH (FORCE)` 并校验残留；
    不触碰 `lobechat_test_hl`）；
  - 更新 `store/README.md`、`app/README.md`、`api/README.md`。

## 2. 新增/修改文件

- Proto 与生成物：
  - `proto/lobehub/v1/knowledge/expertise.proto`
  - `gen/go/lobehub/v1/knowledge/expertise.pb.go`、`expertise_grpc.pb.go`、
    `knowledgev1connect/expertise.connect.go`
  - `gen/rust/lobehub/v1/knowledge/lobehub.v1.knowledge.rs`、`lobehub.v1.knowledge.tonic.rs`（同 package 新增 ExpertiseService 生成内容）
  - `gen/ts/lobehub/v1/knowledge/expertise_pb.ts`、`expertise_connect.ts`
- Core：
  - `internal/domain/knowledge/core/expertise.go`（slug、anchor candidate、P-nn 编号、
    sections/title 规则、`ApplyExpertiseRuleUpdate`、tier cut、reach key、lineage、
    maturity 投影）
  - `internal/domain/knowledge/core/expertise_test.go`
- Store：
  - `internal/domain/knowledge/store/expertise_records.go`（scope/record/input/scan/校验）
  - `expertise_domain_store.go`（domains / bindings / insights）
  - `expertise_lesson_store.go`（lesson 读、teach/revise/revision 链、restore/retire、sources）
  - `expertise_rule_write_store.go`（create/update/reorder/move/merge、material run/hit、commitDistilled）
  - `expertise_rules_store.go`（listRules、backlog）
  - `expertise_metrics_store.go`（runs/hits/snapshots/统计/setHitDecision）
  - `expertise_portrait_store.go`（listLessonsWithRecent）
  - `expertise_store_test.go`、`expertise_lesson_store_test.go`（真实 PG）
- App：
  - `internal/domain/knowledge/app/expertise_ports.go`（三个端口接口 + 编译期满足断言）
  - `expertise_service.go`（编排、校验、结果→NotFound 映射）
  - `expertise_types.go`
- API：
  - `internal/domain/knowledge/api/expertise_handler.go`（28 RPC handler / actor / 校验）
  - `expertise_mapping.go`（record/proto 映射、JSONB→`google.protobuf.Value`）
  - `errors.go`（`mapStoreError` 增加通用 `store.ErrNotFound -> NotFound`）
  - `expertise_handler_pg_test.go`（ConnectRPC client + 真实 PG）
- README：`store/README.md` §9、`app/README.md` Expertise 节、`api/README.md` ExpertiseService 节。

## 3. 基线 file:line 映射

基线 checkout：`/home/hardy/Workspace/LobeHub/lobehub`（冻结 `5270b46b30a`）。

| 基线对象 | 基线 file:line | 本实现 |
| --- | --- | --- |
| 8 张 expertise 表 schema | `packages/database/src/schemas/expertise.ts:123-835`（domains `:123`、bindings `:259`、lessons `:320`、revisions `:469`、runs `:528`、hits `:605`、snapshots `:698`、insights `:793`）；迁移 `packages/database/migrations/0142_expertise_domain_tables.sql:1-322`、`0165`、`0171`、`0172`；native `db/schema.sql:2414-2630` | `store/expertise_records.go` 列常量/record/scan；`store/expertise_*_store.go` |
| domain scope | `packages/database/src/models/expertise/context.ts:27-28` | `store/expertise_domain_store.go` `domainPredicate` |
| `listDomainsBoundTo` / `listDomainsForAgent|Project|Owner` | `models/expertise/domains.ts:41-109`；`models/expertise/index.ts:65-96` | `store/expertise_domain_store.go` `listDomainsBoundToQuery`、`ListDomainsForAgent/Project/Owner` |
| `findDomain` / `createDomain` / `deleteDomain` | `models/expertise/domains.ts:111-224` | `FindDomain` / `createDomainTx`（domain+binding 同事务）/ `DeleteDomain`（FK 级联） |
| `createRuleGroup` / `updateRuleGroup` | `models/expertise/domains.ts:230-269` | `CreateRuleGroup` / `createRuleGroupTx` / `UpdateDomain` |
| `reachOf` / `sameReach` | `models/expertise/domains.ts:99-107` | `core.ExpertiseReachKey` + `sameReachTx` |
| `findLesson` / `teachLesson` / `reviseLesson` / `listLessonRevisions` / `restoreLesson` / `retireLesson` | `models/expertise/lessons.ts:11-214` | `store/expertise_lesson_store.go` 同名方法 |
| `createRule` / `insertMaterialRun` / `insertMaterialHit` / `reorderRule` / `moveRule` | `models/expertise/filing.ts:42-277` | `insertRuleTx` / `InsertMaterialRun` / `InsertMaterialHit` / `ReorderRule` / `MoveRule` |
| `listRules` / `countUndistilledRejectionRounds` | `models/expertise/rules.ts:43-259` | `store/expertise_rules_store.go` |
| `listLessonSources` / `countLineageRuns` | `models/expertise/lineage.ts:29-230` | `ListLessonSources` / `resolveLessonLineages` / `MergeRules` 内 hitRunCount |
| `updateRule` / `commitDistilled` / `mergeRules` | `packages/database/src/repositories/expertiseRules/index.ts:72-261` | `UpdateRule`（core.ApplyExpertiseRuleUpdate）/ `CommitDistilled` / `MergeRules` |
| `ExpertiseModel` 指标/portrait/insights | `models/expertise/index.ts`（`latestSnapshots` / `seriesForDomains` / `reliabilitySeries` / `listLessonsWithRecent` / `lessonStats` / `layerCounts` / `canonAnchorCounts` / `setHitDecision` / `listInsights` / `dismissInsight`） | `expertise_metrics_store.go` / `expertise_portrait_store.go` / `expertise_domain_store.go` |
| tRPC `expertiseRouter` | `apps/server/src/routers/lambda/expertise.ts:115-605`（listByAgent `:121`、getDomain `:188`、listLessons `:230`、getLesson `:248`、listRules `:262`、ruleSources `:271`、ruleRevisions `:276`、commitDistilledRules `:314`、createRule `:358`、updateRule `:375`、reorderRule `:402`、moveRule `:411`、mergeRules `:418`、restoreLesson `:425`、createRuleGroup `:430`、updateRuleGroup `:441`、createDomain `:468`、deleteDomain `:473`、teachLesson `:513`、reviseLesson `:520`、setHitDecision `:531`、retireLesson `:545`、dismissInsight `:600`） | `proto/.../expertise.proto` `ExpertiseService` + `api/expertise_handler.go` + `app/expertise_service.go` |

## 4. 验收命令原始输出

### 4.1 `go test -p 1 -count=1 ./internal/domain/knowledge/...`（exit 0）

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	33.677s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.075s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	73.571s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	22.179s
```

完整日志：`LOBE-735-evidence/02-go-test-final.log`（含真实 PG 临时库创建/迁移/删除的 harness 日志见
`/home/hardy/Workspace/LobeHub/LOBE-735-evidence/02-go-test.log` 与 `store` 测试输出）。

### 4.2 `go vet`（exit 0）

```text
$ go vet ./internal/domain/knowledge/...
VET_EXIT=0
$ go vet ./...
VET_ALL_EXIT=0
```

### 4.3 `golangci-lint run ./internal/domain/knowledge/...`（exit 0）

```text
$ golangci-lint run ./internal/domain/knowledge/...
0 issues.
LINT_EXIT=0
```

### 4.4 双构建（exit 0）

```text
$ go build ./...
BUILD_EXIT=0
$ CGO_ENABLED=0 go build ./...
CGO0_BUILD_EXIT=0
```

### 4.5 `make gen-check`（exit 0）

执行环境 PATH 复用主线 worktree 已安装的固定版本工具（`buf` / `protoc-gen-*` / `sqlc` /
`protoc-gen-es` / `protoc-gen-connect-es`）。

```text
$ make gen-check
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
$ git status --short
（空）
```

`buf lint` 亦通过：

```text
$ cd proto && buf lint
BUF_LINT_OK
```

`knowledge.proto` 未被修改：

```text
$ git diff refactor/native-backend -- proto/lobehub/v1/knowledge/knowledge.proto | wc -l
0
```

### 4.6 隔离与数据库残留

```text
$ git log -8 --oneline（交付提交后）
fa97adbe61a ✨ feat(knowledge): add expertise PostgreSQL store and ConnectRPC API (LOBE-735)
a3f7da6488d 🔀 merge(native): wire KnowledgeBaseSearchService to PostgreSQL stores (LOBE-729)
74c85220394 🔀 merge(native): add team, user settings and invitation PostgreSQL stores (LOBE-728)
1ffb5d4c850 🔀 merge(native): add Topic ConnectRPC API with PG tests (LOBE-727)
9d44f0ac51d ✨ feat(knowledge): wire KnowledgeBaseSearchService to PostgreSQL stores (LOBE-729)
ed8708c6403 ✨ feat(workspace): add team, user settings and invitation PostgreSQL stores (LOBE-728)
a0689f7b01d ✨ feat(conversation): add Topic ConnectRPC API with PG tests
c95004a08d3 🔀 merge(native): add conversation topic store (LOBE-725)

$ git status --short
STATUS_LINES=0
$ git branch -vv
* refactor/native-layer3-knowledge-expertise fa97adbe61a ✨ feat(knowledge): add expertise PostgreSQL store and ConnectRPC API (LOBE-735)
（无 upstream tracking，未 push）

$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_knowledge_%' ORDER BY 1"
（空输出，exit 0）
```

主线 worktree `lobehub-native-rewrite` 仍为 `a3f7da6488d`、无本批改动混入。

## 5. 真实 PG 测试覆盖

- `internal/domain/knowledge/store/expertise_store_test.go`
  - `TestExpertiseDomainStoreCreateScopeBindingsAndInsights`：domain 创建（agent carrier /
    slug / anchor candidate / seeded）、personal 与 workspace 作用域隔离、private→public
    可见性、`ListDomainsForAgent/Owner`、`ListBindings`、binding CRUD（project/agent carrier、
    contribution mode/enabled/sort、跨 scope 拒绝、FK 引用校验、删除幂等）、rule group 重名
    复用与更新（含 out_of_scope 清除）、slug 唯一冲突、非法参数、nil DB、ctx 取消、
    insights 创建/confidence 排序/跨 scope 隐藏/dismiss 幂等、domain 删除级联清空
    bindings/lessons/runs/hits/snapshots/insights。
  - `TestExpertiseMetricsStoreRunsHitsSnapshotsAndPortrait`：run 自动 run_index / 显式 index /
    重复冲突 / 跨 scope；hit pass/violation、非法 outcome、缺失 lesson FK、跨 scope；
    `SetHitDecision` agree/clear/非法值/跨 scope；ListRuns/CountRuns/RunHumanFlags/LessonStats/
    LayerCounts/CanonAnchorCounts；snapshot 创建/重复冲突/List/Latest/Series、fit 回填、
    跨 scope、空 patch、缺失；`ReliabilitySeries` 排除 material run；`ListLessonsWithRecent`
    recent limit 与 topic title 左连接、跨 scope。
- `internal/domain/knowledge/store/expertise_lesson_store_test.go`
  - `TestExpertiseLessonStoreRulesRevisionsMoveMergeAndDistill`：teach 长文本标题截断、
    revise 追加 limits + revision 编号 + `ListLessonRevisions`；rule 创建（P-nn、默认
    taste/reviewer、sortOrder）、updateRule（title/section wording versioned、switch 不
    versioned、清 section、空 section patch、非法枚举、跨 scope）、reorder（sort_order 持久化、
    末尾/不存在 lesson）、retire/restore、ListLessons tier/排序/layer/search 过滤、move
    （零 hit 直接迁移、同/跨 reach 守卫、有 hit 重建 `salvaged_from_id`、原行 rejected
    moved-to、revision 链跟随后仍可读、lineage source）、merge（计数汇总、generalize
    revision、generalized_from_ids、hitRunCount 跨 lineage distinct run、merged-into
    不可 restore、retired 可 restore）、ListRules owner/scope/rule view/lineage source count、
    undistilled rejection backlog（verify fixture + acceptance reflection_key 清除）、
    CommitDistilled（create/merge/new group 复用、material run/hit、origin_run/hit、
    exampleCount、source material type、new group 域、空 items、非法 material/kind）、
    nil DB 与 ctx 取消。
- `internal/domain/knowledge/api/expertise_handler_pg_test.go`
  - `TestExpertiseServicePGConnectLifecycle`：经 ConnectRPC client + h2c httptest 驱动真实
    handler：Create/GetDomain、workspace private 隔离、伪造 `X-User-Id`/`X-Workspace-Id`
    无效、CreateRuleGroup 去重、UpdateRuleGroup、CreateRule/ListLessons/GetLesson/UpdateRule/
    RuleRevisions、TeachLesson/ReviseLesson、bindings 4 RPC、seed 真实 runs/hits/snapshots 后
    ListByAgent 与 GetDomain（series/reliability/maturity/tail）、GetLesson hits、
    SetHitDecision agree/clear/跨用户、RuleSources、Reorder/Move/Merge/Restore/Retire、
    ListRules backlog、CommitDistilledRules、insights List/Dismiss、DeleteDomain 级联与
    删除后 ListByAgent。
  - `TestExpertiseHandlerUnauthenticatedValidationAndNilDB`：28 RPC 缺失 actor / anonymous →
    Unauthenticated；nil DB → 固定 `Internal "internal error"`；参数/枚举/互斥/负 limit →
    InvalidArgument；缺失引用 / 缺失 domain/lesson → NotFound。
- `internal/domain/knowledge/core/expertise_test.go`：core 纯规则全覆盖（slug、P-nn、anchor
  candidate、sections/title 截断、updateRule 计划全分支、tier、reach、lineage 环保护、maturity
  各分支）。

## 6. 差异与缺口

- **不在范围（未实现）**：真实 LLM 经验抽取 / 拒绝 / 历史生成后台 workflow（`DraftDomain`、
  `DraftRule`、`DraftRuleGroup`、`DistillRules`、`JudgeRuleDirections`、`CountHistory`、
  `ListHistoryTopics`、`IngestHistory`、`expertise-history` / `expertise-rejection` River
  workflow）；定时 `retireStaleLessons` 与 `fillLessonDirections`；verify criterion 编译
  （`compiled_criterion_id`）连接；River 任务。`CommitDistilledRules` 只提供无 LLM 的落库半段。
- **协议差异**：
  - `expertise.proto` 未定义上述 LLM/后台 RPC（28 个 RPC 覆盖基线非 LLM 流程 + binding CRUD）。
  - JSONB 列映射为 `google.protobuf.Value`；`SetHitDecision` 用 `decision enum + clear bool`
    表达基线 `enum|null`；`UpdateRule.sections` 空字符串清空 section；`tags` 为 repeated string，
    SQL NULL 与空数组在协议层不可区分。
  - `ListByAgent` 的 series 点额外填充 `learned_total` / `compiled_count`，`had_human_in_loop`
    恒 false（基线 L0 列表不返回该字段）。
- **实现差异**：
  - `NormalizeExpertiseDomainSlug` / `ExpertiseLessonTitleFromText` 按 Go rune 截断（JS 为
    UTF-16 code unit；ASCII 一致，代理对字符可能长度差 1）。
  - `teachLesson` 统一对 domain 行加锁（基线未锁），避免并发 P-nn 编号冲突。
  - `DismissInsight` 对已 dismissed 行再次调用仍返回 true（幂等更新，与基线 update 无 returning 一致）。
  - `UpdateDomain` 无字段 patch 时仍刷新 `updated_at`（基线同样更新）。
  - store 中的 `FindLesson` / `ListLessons` / `ListRules` 等附加 domain scope join；基线模型部分方法
    依赖 route 层先校验 scope，本层在 store 内直接强制。
- **未接**：edge 路由 / `wsCompatProcedure` / RBAC `withScopedPermission` 中间件由后续集成任务
  接入（本层 handler 仅消费已验证 `kernel.ActorContext`；edge authn 已在其他任务提供）。
