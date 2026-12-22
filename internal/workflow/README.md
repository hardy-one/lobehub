# internal/workflow — River 持久化工作流调度与契约（L4A-2）

本目录实现 spec §6.7 的持久化工作流：强类型 River Job、触发/幂等策略、
指数退避、租约/超时收割、孤儿扫描、Cron 互斥/幂等与死信记录。
业务执行通过可注入端口解耦——本层只定义契约与 fake 测试，真实 LLM/外部平台/
Agent 执行由 L4A-3（Step 执行器/Operation）与 L4A-4（Eval/Tier1 动作）接入。

## 1. 基线、计数口径与 15 → 14 核对

- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  `refactor/native-backend` HEAD `ac62162bbcece41dc91af195def6f13f3b5bdafc`。
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-l4a-river-workflows-at`，
  分支 `refactor/native-layer4-river-workflows-at`。
- **15 vs 14 核对结果**：冻结基线 `apps/server/src/router-hono/workflows/` 有 15 个目录，
  其中 `middlewares/` 只放 QStash 签名校验；`workflows/index.ts` 实际 `app.route()` 挂载
  **14 个工作流**，spec §6.7 表格枚举的也是 14 个名字。N-0.1 审计
  `docs/development/native-backend-migration-baseline-audit.md` §2.6 与基线裁定书
  `docs/development/native-backend-baseline-decisions.md` §4 已裁定“基线为 14 个挂载工作流，
  15 是含 middlewares 的目录数”。因此本包交付 **14 个挂载工作流的完整契约**（每个工作流
  覆盖其全部 legacy endpoint/action，共 48 个 action），并在
  `TestSpecsCoverageMatchesMountedBaseline` 中直接读取 legacy `index.ts` 断言 14 条挂载与
  `middlewares/` 目录，防止口径漂移。不存在被遗漏的“第 15 个工作流”。

## 2. 文件结构

| 文件 | 内容 |
| --- | --- |
| `spec.go` | 14 个 `WorkflowName` / `Kind*` / `TriggerKind` / `CronSpec` / `Spec` 注册表（触发方式、actions、幂等范围、`MaxAttempts`、指数退避、超时、死信、父子标记、Cron） |
| `args.go` | 14 个强类型 Job Args 结构（`UniqueKey` 为唯一 `river:"unique"` 字段）、48 个 action 常量、`Validate`、`ComputeKey`、`WithKey`、`DecodeArgs` |
| `ports.go` | 14 个业务执行端口接口 + `Ports` 聚合 |
| `engine.go` | `Engine`：`Enqueue`/`EnqueueTx`/`EnqueueChild`、`RegisterWorkers`、`PeriodicJobs`、`ReapExpiredLeases`、`ScanOrphans`、`RunCronSweep`、worker 分发与失败/死信处理 |
| `store.go` | PostgreSQL 状态存储：`workflow_runs`、`workflow_dead_letters`、`workflow_cron_ticks` 的 CRUD、租约 fencing、过期回收、孤儿扫描、Cron tick |
| `main_test.go` | 真实 PostgreSQL 17 临时库 harness（前缀 `lobe_native_workflow_test_`，`migrate.Up` 全链，结束 DROP + 残留检查） |
| `contract_test.go` | spec/legacy 映射、action 目录、参数校验、幂等键、指数退避、周期任务构造、缺失端口 |
| `engine_test.go` | 事务回滚/提交原子性、Unique 防抖、父子 run、14 工作流端口分发、入队校验 |
| `runtime_test.go` | 退避调度、重试耗尽死信、租约心跳/收割/fencing、孤儿扫描、Cron 互斥/幂等/失败重试 |
| `fakes_test.go` | 14 个工作流端口的可注入 fake（记录调用、注入错误） |

## 3. 14 个工作流契约映射

| 工作流 | legacy 路由（`/api/workflows/...`） | River Job Kind | Actions（arg `action`） | 触发 | 幂等键（`ComputeKey`） | 重试 / 退避 | 死信 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `memory-user-memory` | `/memory-user-memory/*`（8 个 pipeline） | `workflow_memory_user_memory` | `hourly`, `consolidation`, `persona-update`, `personality-update`, `process-users`, `process-user-topics`, `process-topics`, `process-topic` | 事务入队（对话/Operation 结束） | `process-topic` 按 `topic:<topic_id>`；其余 `memory:<action>:<user>:<workspace>:<batch>:<agent>:<cursor>` | max 5，1s→5m 指数 | 是 |
| `topic-auto-summary` | `/topic-auto-summary/{dispatch,execute}` | `workflow_topic_auto_summary` | `dispatch`, `execute` | 事务入队 | `execute` 按 `topic:<topic_id>` 防抖；`dispatch` 按 cursor | max 3，2s→2m 指数 | 是 |
| `agent-eval-run` | `/agent-eval-run/*`（8 workflow + 2 completion callback） | `workflow_agent_eval_run` | `run-benchmark`, `paginate-test-cases`, `execute-test-case`, `run-agent-trajectory`, `resume-agent-trajectory`, `run-thread-trajectory`, `resume-thread-trajectory`, `finalize-run`, `on-trajectory-complete`, `on-thread-complete` | 用户/调度器；多步骤扇出 | `agent-eval:<action>:<run_id>:<test_case_id>:<test_case_ids>:<execution_id>:<cursor>` | max 3，5s→15m 指数 | 是 |
| `agent-signal` | `/agent-signal/{run,paginate-nightly-review-users,execute-nightly-review-user,cron-hourly-nightly-self-review,prune-signals}` | `workflow_agent_signal` | `run`, `cron-hourly-nightly-self-review`, `prune-signals`, `paginate-nightly-review-users`, `execute-nightly-review-user` | 外部事件到达 | `DedupeKey` 优先；否则 `sourceType:sourceEventId`；否则 action+user+cursor | max 5，2s→10m 指数 | 是 |
| `inbound-webhook` | `/inbound-webhook/{sweep,wake}` | `workflow_inbound_webhook` | `sweep`, `wake` | 外部事件到达 | `wake` 按 `wake:<webhook_id>`；`sweep` 按 `sweep:<slot>` | max 5，1s→2m 指数 | 是 |
| `expertise-history` | `/expertise-history/{run,topic}` | `workflow_expertise_history` | `run`, `topic` | 领域变更事件 | `run` 按 `history:<user>:<workspace>:<agent>:<cursor>`；`topic` 按 `topic:<agent>:<topic_id>` | max 3，1s→5m 指数 | 是 |
| `expertise-rejection` | `/expertise-rejection/run` | `workflow_expertise_rejection` | `run` | 领域变更事件 | `rejection:<workspace或user>:<acceptance_id>:<verify_run_id>` | max 3，1s→5m 指数 | 是 |
| `onboarding-understanding` | `/onboarding/understanding/{process-providers,process-collected,process-detailed-persona}` | `workflow_onboarding_understanding` | `process-providers`, `process-collected`, `process-detailed-persona` | 新用户引导节点 | `onboarding-understanding:<user>:<action>:<fingerprint或session>`（单用户唯一） | max 3，1s→2m 指数 | 是 |
| `onboarding-task-recommendation` | `/onboarding/task-recommendations/process` | `workflow_onboarding_task_recommendation` | `process` | 新用户引导节点 | `onboarding-task-recommendation:<user>:<fingerprint或session>`（单用户唯一） | max 3，1s→2m 指数 | 是 |
| `goal` | `/goal/{advance,sweep}` | `workflow_goal` | `advance`, `sweep` | 用户/调度器；多步骤扇出 | `advance` 按 `goal:<goal_id>:<trigger>`；`sweep` 按 `sweep:<slot>` | max 3，2s→10m 指数 | 是 |
| `task` | `/task/*`（7 端点） | `workflow_task` | `on-topic-complete`, `on-creator-complete`, `heartbeat-tick`, `schedule-dispatch`, `schedule-execute`, `scheduled-topic-dispatch`, `watchdog` | 用户/调度器；多步骤扇出 | `task:<action>:<task_id>:<operation_id或tick_token或topic_id或slot>` | max 3，2s→10m 指数 | 是 |
| `verify` | `/verify/{on-evidence-complete,on-operation-complete,on-verifier-complete,sweep}` | `workflow_verify` | `on-evidence-complete`, `on-operation-complete`, `on-verifier-complete`, `sweep` | 用户/调度器；多步骤扇出 | callback 按 `verify:<action>:<parent_operation_id>:<operation_id>:<run_id>`；`sweep` 按 slot | max 3，2s→10m 指数 | 是 |
| `widget` | `/widget/{tick,run-widget}` | `workflow_widget` | `tick`, `run-widget` | River 原生 Cron（`* * * * *`，slot=1m） | `tick` 按 `widget:<slot>`（或 `widget:<widget_id>:<slot>`）；`run-widget` 按 `widget-run:<run_id>:<lease>` | max 3，1s→1m 指数 | 是 |
| `trash` | `/trash/purge` | `workflow_trash` | `purge` | River 原生 Cron（`0 * * * *`，slot=1h） | `purge:<slot>` | max 3，5s→5m 指数 | 是 |

- 所有 Job 使用 queue `workflows`、tag `workflow` / 工作流名 / action、`UniqueOpts{ByArgs:true}`
  （唯一字段为顶层 `uniqueKey`，由 `ComputeKey()` 填充）。Unique 防抖范围是 River 默认活动状态
  （available/pending/running/retryable/scheduled）：同一 key 在任务仍在队列/执行中时重复入队
  返回 `Duplicate=true` 与原 `JobID/RunID`，任务完成后允许新的触发再次入队。
- 退避：`workflowWorker.NextRetry` 使用各 `Spec.Backoff`（`queue.Backoff` 指数策略）；
  `Config.BackoffOverride` 可用于测试/运维统一覆盖。
- 死信：worker 第 `attempt >= maxAttempts` 次失败时，同一事务把 run 标记
  `dead_letter` 并写入 `workflow_dead_letters`（run_id 唯一，幂等 upsert）；
  `queue.JobCancel` 错误走 `cancelled` 状态且不写死信。
- 父子关系：`EnqueueChild(parentRunID, ...)` 写入 `workflow_runs.parent_run_id`；
  父 run 不存在时外键错误使整个入队事务（含 river_job）回滚。`Store.ListChildren`
  可按父 run 读取子任务状态。

## 4. 状态表（`db/migrations/00022_workflow_scheduler.sql`）

River 表仍由 `00020_river.sql` 提供（`river_job` 是调度/重试/状态的事实源）。
00022 只增加 workflow 层持久化：

- **`workflow_runs`**：`id`、`workflow`、`job_kind`、`action`、`parent_run_id`（自引用 FK）、
  `idempotency_key`、`status`（`queued/running/retryable/succeeded/failed/dead_letter/cancelled/orphaned`）、
  `payload jsonb`（入队 args 快照，供 requeue）、`attempts`、`max_attempts`、`river_job_id`、
  `lease_owner`、`lease_expires_at`、`scheduled_at`、`started_at`、`finished_at`、`last_error`。
- **`workflow_dead_letters`**：`run_id` 唯一、`workflow`、`job_kind`、`action`、
  `idempotency_key`、`river_job_id`、`attempts`、`payload`、`error`、`dead_lettered_at`、`redriven_at`。
- **`workflow_cron_ticks`**：主键 `(sweep, slot)`、`status`（`running/succeeded/failed`）、
  `started_at`、`finished_at`、`result jsonb`。

## 5. 调度行为与边界

- **事务入队原子性**：`Engine.EnqueueTx(ctx, tx, args, opts)` 在调用方事务中同时写
  `river_job` 与 `workflow_runs`；回滚时两者一起消失，提交时一起可见。`Enqueue` 自开事务。
- **租约 / 超时收割**：worker 开始处理时 `AcquireLease`（`status=running`、`attempts`、
  `lease_owner`、`lease_expires_at`）；`HeartbeatLease` 续租；`CompleteRun` / `RecordFailure`
  按 `lease_owner` fencing，旧 owner 在租约过期/回收后写入返回 `ErrLeaseLost`。
  `Engine.ReapExpiredLeases(ctx, now)` 回收 `lease_expires_at < now` 的 running run：
  未耗尽 attempts 的转为 `retryable` 并插入新的 River job（唯一键加 `#requeue:<attempts>`
  后缀以绕过旧 job 的 unique 窗口，并链接新 `river_job_id`）；耗尽的写死信并标
  `dead_letter`。River 侧另有 `Config.RescueStuckJobsAfter` 透传 leader rescuer 处理
  worker 崩溃遗留的 `running` River job。
- **孤儿扫描**：`Engine.ScanOrphans(ctx, now, grace)` 查找 `updated_at < now-grace` 且
  `status IN (queued, retryable, running)`、对应 `river_job_id` 不存在或已处于终态
  （completed/cancelled/discarded）的 run；有剩余尝试次数则 requeue，否则标
  `dead_letter` 并写死信（错误 `orphaned after max attempts`）。仍有活动 River job
  （available/pending/running/retryable/scheduled）的未过期 run 不受影响。
- **Cron 互斥与幂等**：`PeriodicJobs()` 为 `trash`（`0 * * * *`）与 `widget`（`* * * * *`）
  构造 River leader-elected periodic jobs，slot 按窗口截断写入唯一键。
  `RunCronSweep(ctx, sweep, slot, fn)` 先用 `queue.WithAdvisoryLock` 取 PostgreSQL
  session-level advisory lock（多实例仅一个进入），再以 `(sweep, slot)` 主键插入
  `workflow_cron_ticks`：并发实例返回 `Locked=false` 不执行；已成功 slot 返回
  `Duplicate=true` 跳过；失败 slot 可被后续实例重新认领。worker 执行 `trash` purge 与
  `widget` tick 时统一经过该守卫。
- **子任务/扇出**：`agent-eval-run`、`goal`、`task`、`verify`、`widget` 在 spec 中标注
  `ParentChild=true`；调用方可 `EnqueueChild(parentRunID, ...)` 建立父子 run 链。
- **事务内入队端口**：各域只需持有 `*workflow.Engine`（或上层封装）并在业务事务中调用
  `EnqueueTx`；本任务不修改既有领域 RPC 语义，也未接入 `cmd/lobe-core`（留待 L4A-3/4 装配）。

## 6. 业务执行端口（fake 注入，真实实现留给 L4A-3/4）

`Ports` 中每个工作流一个接口，方法统一为
`Execute(ctx context.Context, args <Workflow>Args) error`：

`MemoryUserMemoryPort`、`TopicAutoSummaryPort`、`AgentEvalRunPort`、`AgentSignalPort`、
`InboundWebhookPort`、`ExpertiseHistoryPort`、`ExpertiseRejectionPort`、
`OnboardingUnderstandingPort`、`OnboardingTaskRecommendationPort`、`GoalPort`、`TaskPort`、
`VerifyPort`、`WidgetPort`、`TrashPort`。

- 端口为 nil 时 worker 返回 `ErrPortNotConfigured`，按正常重试/死信策略处理（不会静默丢任务）。
- 测试用 `fakes_test.go` 的 14 个记录型 fake 验证分发、重试与失败注入；L4A-3/4 将实现真实
  端口并装配进 `cmd/lobe-core`。

## 7. 测试与门禁

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
go test -p 1 -count=1 ./internal/platform/queue/... ./internal/workflow/...
go vet ./internal/platform/queue/... ./internal/workflow/...
golangci-lint run ./internal/platform/queue/... ./internal/workflow/...
go build ./... && CGO_ENABLED=0 go build ./...
make gen-check
```

真实 PG 覆盖（`internal/workflow`）：

- `TestEnqueueTxRollbackAndCommitAtomicity`：业务行 + river_job + workflow_runs 同事务回滚/提交。
- `TestEnqueueUniqueKeyDebounce`：topic_id 防抖（不同 user/force 同 key 去重）、单用户 onboarding 唯一。
- `TestParentChildRunsAndRollbackOnMissingParent`：父子 run 关联、缺失父 run 回滚入队。
- `TestWorkerDispatchesEveryWorkflowPort`：14 个工作流经 River worker 分发到 14 个端口一次并成功收尾。
- `TestRetryBackoffSchedulesNextAttempt`：失败后 run `retryable`、River job `scheduled_at ≈ now + Base(1h)`。
- `TestDeadLetterRecordedAfterRetriesExhausted`：重试耗尽 → run `dead_letter` + `workflow_dead_letters` 行 +
  River job `discarded` + 缺失端口同样死信。
- `TestLeaseHeartbeatReapAndFencing`：租约心跳、未过期不收割、过期收割 requeue、旧 owner fencing、
  耗尽租约死信。
- `TestOrphanScanRecoversAndDeadLetters`：删除 River job 的悬空 run 被检出并按 attempts 分流，
  活动 job 不受影响。
- `TestCronSweepMutualExclusionAndIdempotency`：跨 Engine 并发跳过（advisory mutex）、同 slot 幂等跳过、
  不同 slot 执行、失败 slot 重试。

临时库使用前缀 `lobe_native_workflow_test_`（queue 为 `lobe_native_queue_test_`），TestMain 结束 DROP
并核对无残留，不触碰 `lobechat_test_hl`。

## 8. 未实现项 / 延后项

- 不实现真实 LLM/外部平台/Agent/Worker 业务逻辑；14 个端口均为契约 + fake，真实实现由 L4A-3
  （Step 执行器、Operation/Intervention、运行态/流产出）与 L4A-4（Agent/RAG Eval 执行闭环、
  Tier1 运行期动作）接入。
- 不启动真实 Cron 守护进程：`PeriodicJobs()` 只构造 River periodic job 定义；生产进程由
  后续装配调用 `queue.New(Config{PeriodicJobs: ...}).Start(ctx)`。
- 未把 workflow Engine 接入 `cmd/lobe-core` 或 edge 装配（无 proto/领域 RPC 变更）。
- 沙箱环境/复杂嵌套 payload（如 eval `environment`、agent signal `sourceEvent`）以
  `[]byte`/`json.RawMessage` 原样透传，具体 schema 校验留给 L4A-3/4 端口。
- 会话级 advisory lock 依赖连接不断开；Redis 端分布式锁/多租户隔离不在本层范围。
