# agent/executor — Step Executor / Operation / Intervention 运行期

`internal/domain/agent/executor` 是 L4A-3 对 L4A-1 纯状态机
（`internal/domain/agent/core/runtime`）与 L4A-2 River 调度底座
（`internal/platform/queue` / `internal/workflow`）的运行期实现：每次 Step 由
River Worker 驱动，执行前抢占 PostgreSQL/Redis operation lease，执行
`AgentRuntime.Step` 及其指令，原子持久化新状态并入队下一步；同时负责挂起/
超时收割、Abort、Redis 运行态、Intervention 真实落库与流产出。

## 文件

| 文件 | 职责 |
| --- | --- |
| `jobs.go` | River Job 契约：`agent_operation_step`（`StepJobArgs`）与 `agent_operation_timeout`（`TimeoutJobArgs`，按 deadline 定时调度） |
| `store.go` | `PGOperationStore`（实现 `runtime.OperationStore`：LoadState/SaveState/AcquireLease/ReleaseLease/MessageStore）、`LeaseStore`（PG `operation_leases` + Lua/token fencing + Redis fast-path）、`CommitStep` 原子事务（lease fencing → state upsert（乐观 step_count）→ `agent_operations` 汇总/状态 → interventions → 终态清理 → 同事务 `queue.Client.EnqueueTx` 入队下一步/timeout）、`StartOperation`、`EnqueueStep`、`ListExpiredWaits` |
| `executor.go` | `StepExecutor`：River Worker 注册与 `ProcessStep`；Abort Pub/Sub 订阅与上游 `context.Cancel`；执行 9 类指令（`CallLLM`/`CallToolsBatch`/`CompressContext`/`RequestHumanApprove|Prompt|Select`/`ExecSubAgents`/`ResolveBlockedTools`/`Finish`）；`StreamSink` 事件/分片发布；`planContinuation` 决定下一步 job、等待悬挂与 timeout job |
| `approvals.go` | `PGApprovalTransport`（`runtime.ApprovalTransport`）与 `InterventionPlan`：把待审批工具/prompt/select 落库到 `agent_interventions`（sealed、batch/activity key、revision/review hash、deadline、allowed actions），与 Step 提交同事务；Resolve/Expire 更新终态 |
| `lifecycle.go` | `AbortOperation`（写 interrupted 状态 + `agent_operations` + 取消 pending interventions + Redis Pub/Sub `abort:<op>`）、`SuspendOperation`（`waiting_for_human`/`waiting_device`=`waiting_for_client`/`waiting_for_async_tool` + timeout job）、`ResumeOperation`、`ReapExpiredWaits`、`ReapExpiredLeases`、`HandleInterventionResolved` / `HandleInterventionCancelled`（把已提交的 resolution 转换成 `human_*_result` 下一步 job） |
| `tools.go` | `RegistryToolDispatcher`（`runtime.ToolDispatcher`）消费 `integration.ToolRegistry`：工具名/action 拆分、scope/权限/approval 映射、结果与错误（`tools.Error` 分类）映射为 `ToolExecutionResult`，上下文取消向上传播，`PartitionApprovalTools` 按 manifest `InterventionPolicy` 区分可执行与需审批工具 |
| `streamsink.go` | `RedisStreamSink`（`runtime.StreamSink`）：`StreamEvent`/`StreamChunk` 写入 `agentstream` Redis Streams，错误事件带 `common.v1.ErrorDetail` 负载 |

## 执行语义

1. River Worker 收到 `StepJobArgs` → 订阅 `abort:<operation_id>` → 以 owner +
   单调 fencing token 抢占 `operation_leases`（PG 优先，Redis fast-path 镜像；
   竞争失败返回 `JobSnooze` 让 River 重试）。
2. 读取持久化 `AgentState` 与运行态 meta（wait token/timeout）→ 调用纯
   `runtime.Step(state, input)`（唯一时钟源为注入的 StepInput.Now）。
3. 执行指令：LLM 流式 chunk 实时写入 Redis Streams；工具调用通过
   `Runtime.ToolRegistry()` 执行，工具失败映射为失败 `ToolExecutionResult`
   交回状态机（不中断事务）；需要审批的工具由 `PartitionApprovalTools` 归入
   `LLMResult.ApprovalTools`，状态机进入 `waiting_for_human` 并生成
   `agent_interventions`。
4. `CommitStep` 在一个 PG 事务内完成：校验 lease owner/fencing token 与过期
   时间、校验 `step_count` 乐观并发、写入新 state/status/usage 汇总、
   更新 `agent_operations`（totals/usage/error/interruption/completion_reason/
   timestamps）、写入 intervention 计划、终态时关闭 pending interventions，
   并用 `queue.EnqueueTx` 原子入队下一步 step job 或 timeout job。任一步失败
   整笔回滚（含 River job）。
5. 事务提交后镜像 `AgentState` 到 Redis `agentstate`（写失败仅告警，PG 为
   唯一真相；LoadState 在 Redis 缺失时回源 PG 并回填缓存），并发布
   `StepStarted`/`LLMResult`/`ToolResults`/`Done`/`Error` 等领域事件为
   `StreamEnvelope` Redis Streams 帧。
6. 挂起：`waiting_for_human` / `waiting_for_client`（设备）/`waiting_for_async_tool`
   记录 `wait_kind`/`wait_token`/`timeout_at` 并调度 timeout job；超时任务和
   `ReapExpiredWaits` 以 wait token fencing，将状态机推进到 `error`
   (`error.code=timeout`)，pending interventions 置 `timed_out`。
7. Abort：`AbortOperation` 幂等写入 `interrupted` 状态 + `agent_operations`
   + 取消 pending interventions，并向 Redis Pub/Sub `abort:<op>` 广播；持有该
   Step 的 Worker 立即 `cancel()` 上游 LLM/工具 context，再以
   `StepCancel` 落盘 `interrupted`。`ResumeOperation` 可重新入队 `resume`。
8. Intervention 真实执行：`InterventionService.ResolveBatch` 通过
   `app.WithInterventionResolvedHook` 在提交后触发
   `HandleInterventionResolved`，把 batch 决策转换为 `human_approve_result` /
   `human_prompt_result` / `human_select_result` 并清理 wait token；取消走
   `HandleInterventionCancelled`。审批通过的工具在
   `ToolDispatcher` 中以 `Approved=true` 执行。

## Operation row / usage rollup

`CommitStep` 每次将 `AgentState.Usage` 同步到 `agent_operations`：
`total_cost`（micro-USD/1e6 USD）、`total_input_tokens`、`total_output_tokens`、
`total_tokens`、`llm_calls`、`tool_calls`、`human_interventions`、`usage` JSON
（含 `costMicroUsd`/`cachedTokens`/`reasoningTokens`/`subAgentCalls`）。
工具/子 Agent 结果携带的 usage 由纯状态机 `Usage.Add` 累计（含子 Agent usage
rollup），下一次提交即反映到 operation 行与 Redis 运行态 metadata。`Billing`
端口在每次 LLM 前 `CheckQuota`、LLM/工具/子 Agent 后 `RecordUsage`；配额拒绝
变为 `cost_limit_exceeded` 的 `StepError` 下一步。

## 已知边界（不在本任务范围）

- 真实 LLM 网络调用、外部平台/设备 gateway、真实 worker 进程未实现；测试
  注入本地 fake LLM/Context/SubAgent/Billing 与真实 PG/Redis + 真实
  `integration.ToolRegistry`（测试内 fake tool）。
- `LLMResponse` 不包含真实 provider 解析细节；`ContextBuilder.Build` 与
  `SubAgentDispatcher` 为端口实现，真实编排由 L4A-4/L5 接线。
- `Runtime.ToolRegistry()` 当前只装配 36 个 Tier 1 工具；Tier 2/3 runner/
  device relay 端口仍由 L4B-2 提供。
