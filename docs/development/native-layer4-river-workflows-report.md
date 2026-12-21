# L4A-2 River 调度底座与持久化工作流契约交付报告（LOBE-838）

## 1. 基线与交付状态

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 主线基线 HEAD：`ac62162bbcece41dc91af195def6f13f3b5bdafc`
  （`📝 docs(integration): record Layer 3 batch 17 integration and gates (LOBE-835)`）
- 冻结产品基线：`/home/hardy/Workspace/LobeHub/lobehub`，commit `5270b46b30a`
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-l4a-river-workflows-at`
- 本任务分支：`refactor/native-layer4-river-workflows-at`
- 实现 commit（本报告父提交）：`51a4f60575a`
  （`✨ feat(workflow): add River scheduler and durable workflow contracts (LOBE-838)`）
- 本报告提交位于上述实现 commit 之上；**未 push**。
- 主线 worktree 与其他任务 worktree 未改动。

## 2. 盘点结果

### 2.1 `internal/platform/queue` 现有能力（基线 `ac62162bbce`）

| 文件 | 能力 |
| --- | --- |
| `client.go` | River v0.51.3 客户端封装：`New`/`Start`/`Stop`/`StopAndCancel`，`Enqueue`/`EnqueueTx`（`EnqueueTx` 走调用方 `pgx.Tx`，与业务写入同事务提交/回滚），`InsertOpts`（`MaxAttempts`/`Priority`/`Queue`/`ScheduledAt`/`Tags`/`UniqueOpts`），`Config`（`Queues`/`Workers`/`PeriodicJobs`/`JobTimeout`/`Logger`/`Observer`/`RetryPolicy`/`ErrorHandler`/`LeaderElectionDisabled`/`Schema` 等） |
| `types.go` | River 类型别名（`JobArgs`/`Job`/`Worker`/`WorkerDefaults`/`PeriodicSchedule`/`ClientRetryPolicy`/`JobRow`/`JobState`）、`JobCancel`、状态常量 |
| `workers.go` | `Workers` 注册表、`AddWorker`、`WorkerOptions.Timeout` 单 worker 超时覆盖 |
| `periodic.go` | `PeriodicJob`、`NewPeriodicJob`、`PeriodicInterval`、`CronSchedule`（5 段 cron）与构造校验 |
| `observer.go` | `Observer` 生命周期回调与 middleware |
| `outbox.go` / `outbox_sql.go` | `fts_search_sync_outbox` 表级 Outbox（合并/lease/退避/死信/`EnqueueSQLTx`） |
| 既有测试 | `client_test.go`、`periodic_test.go`、`outbox*_test.go`、`migration_test.go` 覆盖真实 PG 上事务回滚/提交、Unique 防抖、重试耗尽、worker 超时、优雅停机、periodic、Outbox、00020 River 迁移与官方 migrator 对象级等价 |

### 2.2 冻结 Schema：River 表存在

- **River 表已在冻结 schema 中**：`db/migrations/00020_river.sql`（version 20）由 River v0.51.3
  官方 migrator 1..8 导出，包含：
  `public.river_job`、`river_queue`、`river_leader`、`river_notification`、
  `river_migration`，以及 `river_job_state` enum、`river_job_state_in_bitmask` 函数、序列/索引。
- 因此**直接复用本地 PostgreSQL 中的 River 表**，不依赖外部 River 集群；
  `migration_test.go` 已断言 Goose 00020 与官方迁移器对象级一致（8 个版本）。
- 既有业务表（266 张 public + 2 张 hardy）与冻结列未改。
- L4A-2 新增 `db/migrations/00022_workflow_scheduler.sql`（version 22），仅添加 workflow 调度状态：
  - `workflow_runs`：`id`/`workflow`/`job_kind`/`action`/`parent_run_id`（自引用 FK）/
    `idempotency_key`/`status`/`payload`/`attempts`/`max_attempts`/`river_job_id`/
    `lease_owner`/`lease_expires_at`/`scheduled_at`/`started_at`/`finished_at`/`last_error`/时间戳；
  - `workflow_dead_letters`：`run_id` 唯一 FK、workflow/kind/action/key/river_job_id/attempts/
    payload/error/dead_lettered_at/redriven_at；
  - `workflow_cron_ticks`：主键 `(sweep, slot)`、status（running/succeeded/failed）、
    started_at/finished_at/result。
- `internal/platform/postgres/migrate` 测试与 `db/migrations/README.md` 同步更新：
  空库/桥接后 **274 public 表**（266 基线 + 5 River + 3 workflow）、2 hardy 表，
  goose 版本 1/2/20/21/22；旧 Drizzle 链桥接保留 1,767 个既有关系 OID 不变。

### 2.3 各域现有异步任务表 / 端口映射

| 既有表 | 用途 | 与 workflow 调度层关系 |
| --- | --- | --- |
| `public.async_tasks` | knowledge/async 任务记录（type/status/metadata/parent_id） | 领域任务记录由业务端口读写；不由 workflow_runs 替代 |
| `public.agent_cron_jobs` | agent Cron 配置与历史 | 业务配置；触发转成 workflow job，仍由端口读写 |
| `public.agent_history_jobs` + `agent_history_job_{agents,groups,topics}` | agent 历史任务 | 由业务端口消费 |
| `public.agent_operations` / `agent_interventions` / `agent_intervention_resolutions` | Agent 操作/干预/解决 | L4A-3 执行 Step 时读写；本层只记录 workflow run |
| `public.trash_items` | 统一回收站注册表 | `trash` workflow `purge` 经 `TrashPort` 调用 |
| `public.widgets` 及 widget 运行记录 | Widget 配置与调度状态 | `widget` workflow `tick`/`run-widget` 经 `WidgetPort` |
| `public.inbound_webhooks` 及投递/信号记录 | 入站 Webhook | `inbound-webhook` workflow `sweep`/`wake` 经端口 |
| `public.user_memories` / `user_topics` | knowledge 记忆与主题聚合 | `memory-user-memory` 经端口写入 |
| `public.expertise*` | knowledge Expertise | `expertise-history` / `expertise-rejection` 经端口更新 |
| `public.goals`/`goal_*`、`public.tasks`/`task_*`、`public.verify*` | workspace 目标/任务/验证 | `goal`/`task`/`verify` 经端口读写；父子 run 由 `workflow_runs.parent_run_id` 追踪 |

## 3. 工作流契约映射（15 → 14 核对）

### 3.1 计数口径裁定

冻结基线 `apps/server/src/router-hono/workflows/` 有 **15 个目录**，其中 `middlewares/`
仅含 QStash 签名校验代码；`workflows/index.ts` 实际 `app.route()` 挂载 **14 个工作流**，
spec §6.7 表格枚举的也是 14 个名字。N-0.1 审计
（`docs/development/native-backend-migration-baseline-audit.md` §2.6）与基线裁定书
（`docs/development/native-backend-baseline-decisions.md` §4）已裁定“基线为 14 个挂载工作流，
15 是含 middlewares 的目录数”。本任务据此交付 **14 个工作流的完整契约**，每个工作流覆盖其
全部 legacy endpoint/action（共 48 个 action）；`TestSpecsCoverageMatchesMountedBaseline`
直接读取 legacy `index.ts` 断言 14 条挂载与 `middlewares/` 目录存在。不存在遗漏的第 15 个工作流。

### 3.2 14 工作流 → River Job / 端口 / 触发与幂等

| 工作流 | River Job Kind | Actions | 触发 | 幂等 / 防抖 | 重试退避 | 端口 |
| --- | --- | --- | --- | --- | --- | --- |
| `memory-user-memory` | `workflow_memory_user_memory` | `hourly`, `consolidation`, `persona-update`, `personality-update`, `process-users`, `process-user-topics`, `process-topics`, `process-topic` | 事务入队（对话/Operation 结束） | `process-topic` → `topic:<topic_id>`；其余 action+user+workspace+batch+agent+cursor | max 5，1s→5m 指数 | `MemoryUserMemoryPort` |
| `topic-auto-summary` | `workflow_topic_auto_summary` | `dispatch`, `execute` | 事务入队 | `execute` → `topic:<topic_id>`；`dispatch` cursor | max 3，2s→2m 指数 | `TopicAutoSummaryPort` |
| `agent-eval-run` | `workflow_agent_eval_run` | `run-benchmark`, `paginate-test-cases`, `execute-test-case`, `run-agent-trajectory`, `resume-agent-trajectory`, `run-thread-trajectory`, `resume-thread-trajectory`, `finalize-run`, `on-trajectory-complete`, `on-thread-complete` | 用户/调度器，多步骤扇出 | action+run_id+test_case_id/test_case_ids+execution_id+cursor | max 3，5s→15m 指数 | `AgentEvalRunPort` |
| `agent-signal` | `workflow_agent_signal` | `run`, `cron-hourly-nightly-self-review`, `prune-signals`, `paginate-nightly-review-users`, `execute-nightly-review-user` | 外部事件到达 | `DedupeKey` → sourceType:sourceEventId → action+user+cursor | max 5，2s→10m 指数 | `AgentSignalPort` |
| `inbound-webhook` | `workflow_inbound_webhook` | `sweep`, `wake` | 外部事件到达 | `wake:<webhook_id>` / `sweep:<slot>` | max 5，1s→2m 指数 | `InboundWebhookPort` |
| `expertise-history` | `workflow_expertise_history` | `run`, `topic` | 领域变更事件 | history user+workspace+agent+cursor / topic agent+topic_id | max 3，1s→5m 指数 | `ExpertiseHistoryPort` |
| `expertise-rejection` | `workflow_expertise_rejection` | `run` | 领域变更事件 | workspace/user catalog + acceptance_id + verify_run_id | max 3，1s→5m 指数 | `ExpertiseRejectionPort` |
| `onboarding-understanding` | `workflow_onboarding_understanding` | `process-providers`, `process-collected`, `process-detailed-persona` | 新用户引导节点 | user+action+fingerprint/session（单用户唯一） | max 3，1s→2m 指数 | `OnboardingUnderstandingPort` |
| `onboarding-task-recommendation` | `workflow_onboarding_task_recommendation` | `process` | 新用户引导节点 | user+fingerprint/session（单用户唯一） | max 3，1s→2m 指数 | `OnboardingTaskRecommendationPort` |
| `goal` | `workflow_goal` | `advance`, `sweep` | 用户/调度器，多步骤扇出 | goal_id+trigger / sweep slot | max 3，2s→10m 指数 | `GoalPort` |
| `task` | `workflow_task` | `on-topic-complete`, `on-creator-complete`, `heartbeat-tick`, `schedule-dispatch`, `schedule-execute`, `scheduled-topic-dispatch`, `watchdog` | 用户/调度器，多步骤扇出 | action+task_id+operation_id/tick_token/topic_id/slot | max 3，2s→10m 指数 | `TaskPort` |
| `verify` | `workflow_verify` | `on-evidence-complete`, `on-operation-complete`, `on-verifier-complete`, `sweep` | 用户/调度器，多步骤扇出 | callback parent_operation_id/operation_id/run_id / sweep slot | max 3，2s→10m 指数 | `VerifyPort` |
| `widget` | `workflow_widget` | `tick`, `run-widget` | River 原生 Cron（`* * * * *`，slot 1m） | `tick` slot；`run-widget` run_id+lease | max 3，1s→1m 指数 | `WidgetPort` |
| `trash` | `workflow_trash` | `purge` | River 原生 Cron（`0 * * * *`，slot 1h） | `purge:<slot>` | max 3，5s→5m 指数 | `TrashPort` |

所有工作流默认写死信：runner 在 `attempt >= maxAttempts` 失败时同事务更新
`workflow_runs.status='dead_letter'` 并写入 `workflow_dead_letters`；`queue.JobCancel`
错误转为 `cancelled` 不写死信。缺失端口返回 `ErrPortNotConfigured` 并走正常重试/死信。

## 4. 调度底座能力交付

- **River 封装补齐**（`internal/platform/queue`）：
  - `backoff.go`：`Backoff` 指数退避（`Base * Multiplier^(attempt-1)`、`Max` 封顶、
    可选确定性 jitter、可注入时钟），实现 River `ClientRetryPolicy`，attempt 口径取
    `len(job.Errors)+1`（与 River 默认策略一致）；
  - `lock.go`：`WithAdvisoryLock`（PostgreSQL session advisory lock，专用连接、跨实例互斥、退出/异常自动释放）；
  - `client.go`：透传 `Config.RescueStuckJobsAfter` 给 River leader rescuer（worker 崩溃遗留
    `running` 任务的租约/超时回收）；
  - `types.go`：导出 `JobCancelError`/`JobSnoozeError` 供 worker 识别永久取消。
- **workflow 调度器**（`internal/workflow`）：
  - 强类型 Job 注册/入队：14 个 `Args` 类型、`Kind()`、`Validate()`、`ComputeKey()`、`WithKey()`；
    `Engine.EnqueueTx` 与业务写入共享事务（同时写 `river_job` 与 `workflow_runs`），
    `Enqueue` 自开事务；`EnqueueChild` 支持父子 run；
  - 幂等/Unique Key：顶层 `UniqueKey` 标记 `river:"unique"`，`UniqueOpts{ByArgs:true}`；
    topic_id 防抖、单用户唯一、事件去重键、Cron slot 唯一键；
  - 指数退避：`workflowWorker.NextRetry` 按每个 `Spec.Backoff`（或 `BackoffOverride`）调度；
  - 租约/超时收割：`AcquireLease`（记录 owner/expiry/attempt）、`HeartbeatLease`、
    `CompleteRun`/`CancelRun`/`RecordFailure` fencing（`ErrLeaseLost`）；
    `ReapExpiredLeases` 对过期 running run 按 attempts 分流 requeue（新 River job 唯一键加
    `#requeue:<attempts>` 后缀并更新 `river_job_id`）或 dead_letter + 死信；
  - 孤儿扫描：`ScanOrphans` 找出 `queued/retryable/running` 且无活动 backing `river_job`
    （缺失或已终态）的过期 run，按 attempts 分流 requeue / dead_letter；活动 job 不受影响；
  - Cron sweep：`PeriodicJobs()` 为 `trash`/`widget` 构造 River periodic job（5 段 cron）；
    `RunCronSweep` 先取全局 advisory lock 再以 `(sweep, slot)` 主键写 `workflow_cron_ticks`；
    并发执行返回 `Locked=false` 跳过，已成功 slot 返回 `Duplicate=true` 跳过，失败 slot 可重试；
  - 死信记录：`workflow_dead_letters`（run_id 唯一幂等 upsert），记录 payload/error/attempts/river_job_id；
  - 业务端口：14 个 `Port` 接口 + `Ports` 聚合，测试注入 fake；真实执行留待 L4A-3/4。
- **文档**：新增/更新 `internal/platform/queue/README.md`、`internal/workflow/README.md`、
  `db/migrations/README.md`。

## 5. 门禁原始输出

工作目录：`/home/hardy/Workspace/LobeHub/lobehub-native-l4a-river-workflows-at`
PATH：`export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"`

### 5.1 `go test -p 1 -count=1 -v ./internal/platform/queue/... ./internal/workflow/...`

```text
EXIT=0
=== RUN   TestBackoffDelayForAttempt
--- PASS: TestBackoffDelayForAttempt (0.00s)
=== RUN   TestBackoffNextRetryUsesErrorCount
--- PASS: TestBackoffNextRetryUsesErrorCount (0.00s)
=== RUN   TestBackoffZeroValueNextRetryIsNow
--- PASS: TestBackoffZeroValueNextRetryIsNow (0.00s)
=== RUN   TestRiverMigrationAndClientRuntime
--- PASS: TestRiverMigrationAndClientRuntime (0.09s)
=== RUN   TestRiverEnqueueTxRollbackAndCommit
--- PASS: TestRiverEnqueueTxRollbackAndCommit (0.03s)
=== RUN   TestRiverUniqueOptsDedup
--- PASS: TestRiverUniqueOptsDedup (0.02s)
=== RUN   TestRiverScheduledAtPriorityAndTags
--- PASS: TestRiverScheduledAtPriorityAndTags (0.02s)
=== RUN   TestRiverRetriesThenSucceeds
--- PASS: TestRiverRetriesThenSucceeds (0.65s)
=== RUN   TestRiverRetriesExhaustedDiscards
--- PASS: TestRiverRetriesExhaustedDiscards (0.57s)
=== RUN   TestRiverWorkerTimeout
--- PASS: TestRiverWorkerTimeout (0.38s)
=== RUN   TestRiverGracefulStop
--- PASS: TestRiverGracefulStop (0.40s)
=== RUN   TestRiverPeriodicJobRunOnStart
--- PASS: TestRiverPeriodicJobRunOnStart (2.33s)
=== RUN   TestRiverMigrationMatchesOfficialMigrator
--- PASS: TestRiverMigrationMatchesOfficialMigrator (1.15s)
=== RUN   TestEnqueueSQLTxCoalescesAndRollsBack
--- PASS: TestEnqueueSQLTxCoalescesAndRollsBack (0.03s)
=== RUN   TestOutboxSchemaMatchesBaseline
--- PASS: TestOutboxSchemaMatchesBaseline (0.00s)
=== RUN   TestOutboxConfigAndValidation
--- PASS: TestOutboxConfigAndValidation (0.00s)
=== RUN   TestOutboxEnqueueAndCoalesce
--- PASS: TestOutboxEnqueueAndCoalesce (0.01s)
=== RUN   TestOutboxEnqueueTxRollbackAndCommit
--- PASS: TestOutboxEnqueueTxRollbackAndCommit (0.01s)
=== RUN   TestOutboxClaimFencingAcknowledgeRelease
--- PASS: TestOutboxClaimFencingAcknowledgeRelease (0.03s)
=== RUN   TestOutboxLeaseExpiryRequeuesWithBackoff
--- PASS: TestOutboxLeaseExpiryRequeuesWithBackoff (1.10s)
=== RUN   TestOutboxFailRetryAndDeadLetter
--- PASS: TestOutboxFailRetryAndDeadLetter (1.07s)
=== RUN   TestOutboxConcurrentClaimNoOverlap
--- PASS: TestOutboxConcurrentClaimNoOverlap (0.03s)
=== RUN   TestPeriodicSchedules
--- PASS: TestPeriodicSchedules (0.00s)
=== RUN   TestPeriodicJobValidationAndConfig
--- PASS: TestPeriodicJobValidationAndConfig (0.00s)
=== RUN   TestWorkersAndTimeoutWrapper
--- PASS: TestWorkersAndTimeoutWrapper (0.00s)
=== RUN   TestInsertOptsToRiver
--- PASS: TestInsertOptsToRiver (0.00s)
=== RUN   TestWithAdvisoryLockMutualExclusion
--- PASS: TestWithAdvisoryLockMutualExclusion (0.00s)
=== RUN   TestRiverBackoffPolicySchedulesRetry
--- PASS: TestRiverBackoffPolicySchedulesRetry (0.09s)
PASS
ok  	github.com/hardy-one/lobehub-native/internal/platform/queue	9.520s
=== RUN   TestSpecsCoverageMatchesMountedBaseline
--- PASS: TestSpecsCoverageMatchesMountedBaseline (0.00s)
=== RUN   TestActionCatalog
--- PASS: TestActionCatalog (0.00s)
=== RUN   TestArgsValidationIdempotencyAndDecode
--- PASS: TestArgsValidationIdempotencyAndDecode (0.00s)
=== RUN   TestSpecBackoffExponential
--- PASS: TestSpecBackoffExponential (0.00s)
=== RUN   TestPeriodicJobsBuild
--- PASS: TestPeriodicJobsBuild (0.00s)
=== RUN   TestMissingPortReturnsError
--- PASS: TestMissingPortReturnsError (0.00s)
=== RUN   TestEnqueueTxRollbackAndCommitAtomicity
--- PASS: TestEnqueueTxRollbackAndCommitAtomicity (0.07s)
=== RUN   TestEnqueueUniqueKeyDebounce
--- PASS: TestEnqueueUniqueKeyDebounce (0.05s)
=== RUN   TestParentChildRunsAndRollbackOnMissingParent
--- PASS: TestParentChildRunsAndRollbackOnMissingParent (0.05s)
=== RUN   TestWorkerDispatchesEveryWorkflowPort
--- PASS: TestWorkerDispatchesEveryWorkflowPort (0.37s)
=== RUN   TestEnqueueValidationErrors
--- PASS: TestEnqueueValidationErrors (0.05s)
=== RUN   TestRetryBackoffSchedulesNextAttempt
--- PASS: TestRetryBackoffSchedulesNextAttempt (0.12s)
=== RUN   TestDeadLetterRecordedAfterRetriesExhausted
--- PASS: TestDeadLetterRecordedAfterRetriesExhausted (0.48s)
=== RUN   TestLeaseHeartbeatReapAndFencing
--- PASS: TestLeaseHeartbeatReapAndFencing (0.06s)
=== RUN   TestOrphanScanRecoversAndDeadLetters
--- PASS: TestOrphanScanRecoversAndDeadLetters (0.05s)
=== RUN   TestCronSweepMutualExclusionAndIdempotency
--- PASS: TestCronSweepMutualExclusionAndIdempotency (0.05s)
PASS
ok  	github.com/hardy-one/lobehub-native/internal/workflow	3.484s
```

关键测试日志（同次 `-v` 输出）：

```text
[atomicity] rolled-back tx left 0 business/job/run rows; committed tx left business=1 job=2 run=wfr_2
[unique] duplicate topic job debounced to job 1; distinct topic job 3; onboarding duplicate -> 4
[parent-child] parent=wfr_1 child=wfr_2 linked; missing parent rolled back job insert
[dispatch] all 14 workflow ports invoked once; 14 runs succeeded; trash cron tick succeeded
[backoff] job 1 scheduled retry at 2026-12-22T08:07:58+08:00 (~1h from now) after attempt 1; run status=retryable
[dead-letter] run wfr_1 dead-lettered after 2 attempts; river job discarded; tick status=failed
[lease] heartbeat extended lease; expiry requeued job 1 -> 2; stale owner fenced; exhausted run dead-lettered
[orphan] 2 dangling runs recovered (1 requeued -> job 4, 1 dead-lettered); active job left untouched
[cron] concurrent instance skipped by advisory mutex; duplicate slot skipped; failed slot reclaimed; total callback calls=4
```

### 5.2 `go vet ./...`

```text
EXIT=0
(无输出)
```

### 5.3 `golangci-lint run ./internal/platform/queue/... ./internal/workflow/...`

```text
EXIT=0
0 issues.
```

### 5.4 `go build ./...` 与 `CGO_ENABLED=0 go build ./...`

```text
EXIT=0 (go build ./...，无输出)
EXIT=0 (CGO_ENABLED=0 go build ./...，无输出)
```

### 5.5 `make gen-check`

```text
EXIT=0
cd proto && buf generate
sqlc generate
```

### 5.6 补充回归：`go test -p 1 -count=1 ./internal/platform/postgres/migrate/...`

```text
EXIT=0
ok  	github.com/hardy-one/lobehub-native/internal/platform/postgres/migrate	10.592s
```

## 6. 清理与残留检查

- 所有测试均使用临时库前缀 `lobe_native_queue_test_*` / `lobe_native_workflow_test_*`
  并在 `TestMain` 结束 DROP（`WITH (FORCE)`）与残留检查；migrate 测试使用
  `lobe_native_mig_test_*` 自清理。
- 测试结束后查询 `SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%'`
  无返回（无临时库残留）；**未触碰** `lobechat_test_hl`。
- 本任务未启动常驻进程/端口监听/Cron 守护进程；loose `/tmp` 仅保留命令执行日志，
  不承载工程产物。
- 未 push；worktree 最终 `git status --porcelain` 为空（仅本报告与实现 commit）。

## 7. 未实现项 / 延后项

1. **业务执行实现**：14 个 Port 仅提供接口与 fake 测试，不实现真实 LLM/外部平台/Agent/
   Worker 逻辑；真实端口由 L4A-3（Step 执行器、Operation/Intervention、运行态/流产出）与
   L4A-4（Agent/RAG Eval 执行闭环、Tier1 运行期动作）接入。
2. **真实 Cron 守护进程**：`PeriodicJobs()` 只构造 River periodic job 定义；生产装配
   （`queue.New(Config{PeriodicJobs: ...}).Start(ctx)`）留待 L4A-3/4 / cmd 装配。
3. **未接入 `cmd/lobe-core` / edge 装配**：本任务无 proto 变更、未改既有领域 RPC 语义，
   事务入队端口由后续任务按域接入。
4. **复杂嵌套 payload 校验**：eval `environment`、agent signal `sourceEvent` 等以
   `[]byte`/`json.RawMessage` 透传，具体 schema 校验留给业务端口。
5. **River 侧过期旧 job 处理**：租约过期/孤儿 requeue 会为同一 run 插入新 River job
   （新唯一键后缀），旧 job 行由 River leader rescuer 与 retention 清理；未在本层强行删除/取消旧 job。
6. **跨进程锁范围**：Cron 互斥使用 PostgreSQL session advisory lock，需要长连接型连接池
   （pgxpool 默认满足）；连接断开时 PostgreSQL 自动释放锁，未引入 Redis 分布式锁。
