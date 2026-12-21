# internal/platform/queue — River 事务队列与 Outbox 底座

本目录是 native 后端的异步任务平台层（spec §2.1、§3.1、§6.7）：
对 River（PostgreSQL 事务队列）的薄封装 + FTS 搜索同步 Outbox 原语。
**本包不实现业务工作流**；15/14 个持久化工作流契约位于
[`internal/workflow`](../../workflow/README.md)（实际挂载 14 个工作流，
第 15 个目录是上游 `middlewares/`，见本页末尾「工作流计数口径」）。

## 1. L4A-2 盘点：既有能力（基线 `ac62162bbce`）

| 文件 | 能力 |
| --- | --- |
| `client.go` | `New` 构建 River 客户端（`Queues` / `Workers` / `PeriodicJobs` / `Logger` / `Observer` / `MaxAttempts` / `JobTimeout` / `SoftStopTimeout` / `LeaderElectionDisabled` / `RetryPolicy` / `ErrorHandler` / `Hooks` / `Schema`）；`Start`/`Stop`/`StopAndCancel`；`Enqueue` 与 `EnqueueTx`（事务内入队，与业务写入同事务提交/回滚）；`InsertOpts` 映射 `MaxAttempts`、`Priority`、`Queue`、`ScheduledAt`、`Tags`、`UniqueOpts`（`ByArgs`/`ByPeriod`/`ByQueue`/`ByState`/`ExcludeKind`） |
| `types.go` | `JobArgs`/`Job`/`Worker`/`WorkerDefaults`/`PeriodicSchedule`/`ClientRetryPolicy`/`ErrorHandler`/`JobRow`/`JobState` 别名，`JobCancel` 与状态常量 |
| `workers.go` | `Workers` 注册表、`AddWorker`（重复注册报错）与 `WorkerOptions.Timeout` 单 worker 超时覆盖 |
| `periodic.go` | `PeriodicJob`、`NewPeriodicJob`、`PeriodicInterval`、`CronSchedule`（robfig/cron 标准 5 段表达式）与 periodic job 校验（空 ID/空 schedule/空 constructor/重复 ID） |
| `observer.go` | `Observer` 任务生命周期回调（`JobStarted`/`JobFinished`）与 middleware 适配 |
| `outbox.go` / `outbox_sql.go` | 基于 `fts_search_sync_outbox` 的表级 Outbox：入队合并、`SKIP LOCKED` lease 抢占、lease 过期、退避/死信、`EnqueueSQLTx` |
| `client_test.go` / `periodic_test.go` / `outbox*_test.go` / `migration_test.go` | 真实 PG 测试：事务回滚/提交、Unique 防抖、重试耗尽、worker 超时、优雅停机、periodic RunOnStart、Outbox、00020 River 迁移与官方 migrator 等价 |

## 2. 冻结 Schema 盘点：River 表是否存在

- **存在**：`db/migrations/00020_river.sql`（version 20）由 River v0.51.3 官方
  migrator 1..8 导出，创建 `public.river_job`、`river_queue`、`river_leader`、
  `river_notification`、`river_migration` 及 `river_job_state` enum、
  `river_job_state_in_bitmask` 函数、序列与索引；2026-12-22 盘点时
  `internal/platform/queue/migration_test.go` 已证明 Goose 链与官方 migrator 对象级等价（8 个版本）。
- 因此调度器直接复用本地 PostgreSQL 中的 River 表，**不依赖外部 River 集群**，
  也无需在 River 之外自造调度表替代队列。
- L4A-2 新增 `db/migrations/00022_workflow_scheduler.sql` 仅补 workflow 层状态
  （`workflow_runs` / `workflow_dead_letters` / `workflow_cron_ticks`），
  不改 River 表、不改 00020/00021；`internal/platform/postgres/migrate` 测试同步
  更新为 274 public 表、goose 版本 1/2/20/21/22。

## 3. 各域现有异步任务表 / 端口映射

工作流 run/租约/死信是**调度状态**；各域既有异步任务与业务实体表保持不变：

| 既有表 | 所属域 / 用途 | 与 workflow 调度层的关系 |
| --- | --- | --- |
| `public.async_tasks` | knowledge/async 任务记录（`type`/`status`/`metadata`/`parent_id`） | 领域任务记录，由业务端口读写；workflow_runs 不替代它 |
| `public.agent_cron_jobs` | agent 域 Cron 配置与执行历史 | 业务配置；周期触发由外部事件/Cron 转成 workflow job |
| `public.agent_history_jobs`（+ `agent_history_job_{agents,groups,topics}`） | agent 历史整理任务 | 私有/历史任务记录，由业务端口消费 |
| `public.agent_operations` / `agent_interventions` / `agent_intervention_resolutions` | Agent 运行操作、人工干预与解决记录 | L4A-3 在 workflow Step 执行中读写；本层只记录 workflow run |
| `public.trash_items` | 统一回收站注册表 | `trash` workflow 的 `purge` action 通过 `TrashPort` 调用回收站清理 |
| `public.widgets`（及 widget 运行记录表） | workspace Widget 与调度状态 | `widget` workflow 的 `tick`/`run-widget` 通过 `WidgetPort` 读取/执行 |
| `public.inbound_webhooks`（及投递/信号记录） | integration 入站 Webhook 配置与投递 | `inbound-webhook` workflow `sweep`/`wake` 通过端口处理 |
| `public.user_memories` / `public.user_topics` 等 | knowledge 记忆与主题聚合 | `memory-user-memory` 端口写入领域表 |
| `public.expertise*` 系列表 | knowledge Expertise 域 | `expertise-history` / `expertise-rejection` 端口更新 |
| `public.goals` / `goal_*`、`public.tasks` / `task_*`、`public.verify*` | workspace 域目标/任务/验证 | `goal` / `task` / `verify` 端口读写；父子 run 关系由 `workflow_runs.parent_run_id` 追踪 |

## 4. L4A-2 新增能力

| 新增 | 说明 |
| --- | --- |
| `backoff.go` | `Backoff`：指数退避（`Base * Multiplier^(attempt-1)`，`Max` 封顶，可选确定性 `Jitter`，可注入 `Now`）；实现 River `ClientRetryPolicy`（`NextRetry` 使用 `len(job.Errors)+1` 作为 1-based 失败次数，与 River 默认策略口径一致）；`DelayForAttempt` 纯函数便于测试 |
| `lock.go` | `WithAdvisoryLock(ctx, pool, name, fn)`：在专用连接上执行 `pg_try_advisory_lock(hashtextextended(name, 0))`，跨语句/跨实例互斥，回调返回或连接断开后解锁；未抢到返回 `acquired=false` 且不调用回调 |
| `client.go` | `Config.RescueStuckJobsAfter` 透传给 River leader rescuer（worker 崩溃后 `running` 任务的租约/超时回收） |
| `types.go` | 补充 `JobCancelError` / `JobSnoozeError` 类型别名，供 workflow worker 识别永久取消 |

## 5. 使用方式

```go
// 入队（事务内，与业务写入同事务提交/回滚）
res, err := queueClient.EnqueueTx(ctx, tx, args, &queue.InsertOpts{
    MaxAttempts: 5,
    Queue:       "workflows",
    Unique:      &queue.UniqueOpts{ByArgs: true},
})

// 注册 worker（可带单 worker 超时）
workers := queue.NewWorkers()
_ = queue.AddWorker(workers, worker, queue.WorkerOptions{Timeout: 2 * time.Minute})

// 指数退避（client 级或 worker 级）
cfg := queue.Config{Pool: pool, RetryPolicy: queue.Backoff{Base: time.Second, Max: 5 * time.Minute, Multiplier: 2}}

// Cron 周期任务（leader 选举 + 标准 5 段 cron）
schedule, _ := queue.CronSchedule("0 * * * *")
job := queue.NewPeriodicJob("cleanup", schedule, func() (queue.JobArgs, *queue.InsertOpts) { ... }, false)

// 全局互斥锁
acquired, err := queue.WithAdvisoryLock(ctx, pool, "workflow:cron:trash", func(ctx context.Context) error { ... })
```

## 6. 测试

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
go test -p 1 -count=1 ./internal/platform/queue/...
go vet ./internal/platform/queue/...
golangci-lint run ./internal/platform/queue/...
```

- 测试使用真实 PostgreSQL 17 临时库前缀 `lobe_native_queue_test_`，`TestMain`
  结束后 `DROP DATABASE ... WITH (FORCE)` 并检查无残留，不触碰 `lobechat_test_hl`。
- L4A-2 新增测试：`backoff_test.go`（指数延迟/封顶/抖动/错误次数口径）、
  `scheduler_test.go`（advisory lock 跨连接互斥/异常释放、River `Backoff` 实际调度
  `retryable` + `scheduled_at ≈ now+1h`）。

## 7. 工作流计数口径（14 vs 15）

N-0.1 审计（`docs/development/native-backend-migration-baseline-audit.md` §2.6）与
基线裁定书（`docs/development/native-backend-baseline-decisions.md` §4）已裁定：
`apps/server/src/router-hono/workflows/` 下 **15 个目录含 `middlewares/`**，
实际 `app.route()` 挂载 **14 个工作流**；spec §6.7 表格枚举的也是 14 个名字。
`internal/workflow` 按 14 个挂载工作流交付契约，并在测试中断言 legacy index 的
14 条挂载与 `middlewares/` 目录现状。`middlewares/` 只做 QStash 签名校验，
迁到 River 后不再需要，不是第 15 个工作流。

## 8. 边界与未实现项

- 本包不包含 LLM/外部平台调用、真实 Cron 守护进程、HTTP 授权中间件或业务执行逻辑。
- Outbox 的领域消费（Rust `lobe-fts-sync` 接线）保持 L1/L3 现状，不在 L4A-2 改动。
- River Pro 特性、多数据库/多 schema 动态路由未启用；`Schema` 配置原样透传。
- 全局 Cron 互斥依赖 PostgreSQL session advisory lock，因此需要长连接型连接池
  （pgxpool 默认满足）；连接断开时 PostgreSQL 自动释放锁。
