# agent/runtimebridge — Tier1 运行期动作与 Eval Case 执行桥（L4A-4）

`internal/domain/agent/runtimebridge` 把依赖 AgentRuntime 的 Tier 1 工具动作与 eval
attempt 执行桥接到可注入的运行期端口，默认保持 fail-closed，无需真实 LLM/外部平台。

## 端口与实现

- `Invoker`（`Start` / `Invoke`）：启动/等待一次持久化 Agent operation。
  - `StepExecutorInvoker`：包装 `executor.StepExecutor`（`NewStepExecutorSource` +
    `NewStepExecutorInvoker`），`Start` 调用 `StepExecutor.StartOperation` 入队 init job，
    由 River worker 推进；`Invoke` 轮询 `PGOperationStore.LoadState` 至终态
    （`done→completed`、`error`、`interrupted→error`），读取最后一条 assistant 内容、
    usage、steps 与耗时。`OperationSource` 可注入 fake 做单测。
- `Dispatcher`（实现 `agentwiring.AgentCallRuntime` 与 `agentwiring.GroupDispatchRuntime`）：
  - `CallAgent`：校验调用者作用域/目标 agent 在个人或 workspace 可见性内的可见性
    （`agents` 查询 `is_deleted`/`visibility`）、读取目标 model/provider、幂等创建
    topic，`runInBackground` 走 `Start`，否则走同步 `Invoke`；返回 receipt（`mode`
    `background`/`sync`，`taskId` 为 operation id）。
  - `Speak` / `Broadcast` / `ExecuteAgentTask` / `ExecuteAgentTasks`：通过真实
    `ChatGroupStore` 复核群组存在、成员存在且 enabled（工具层已校验一次，这里是
    defense-in-depth），为每个成员创建带 `group_id` 的 topic 并启动 operation，返回
    `status=started`、`deferred=true` 的 receipt；不实现 K=N barrier/tally。
- `EvalCaseExecutor`（实现 `eval.CaseExecutor`）：以 `(runId, caseId, attempt)` 派生
  确定性 `op_eval_*` operation id，携带 eval 元数据（run/case/attempt/topic/envPrompt）
  调用 `Invoker.Invoke`，把结果映射回 `eval.CaseExecutionResult`（context deadline →
  `timeout`，运行期错误 → `error`）。

## 权限与脱敏

- 所有入口要求 `scope.UserID`；agent 不可见/跨用户隐藏返回 `tools.ErrPermissionDenied`，
  instruction/agentId/title 为空返回 `tools.ErrInvalidInput`，群组/成员缺失返回
  `tools.ErrNotFound`，禁用成员返回 `tools.ErrFailedPrecondition`。
- 不读取工具参数中的身份字段；`userId`/`workspaceId`/`groupId` 均来自已验证 `Scope`。
- 未注入 `Invoker` 时 `NewDispatcher` 直接失败；工具适配层保持既有 fail-closed 路径。

## 装配

`internal/edge/assembly` 提供 `assembly.WithAgentInvoker(invoker)`：传入后
`buildToolRegistry` 自动构造 `Dispatcher` 并注入 `callAgent`/group dispatch 端口
（`Runtime.AgentInvoker()` 可查询）。不传入时两项动作仍返回 `unavailable`。

## 测试

`bridge_pg_test.go`（真实 PG 17，前缀 `lobe_native_agent_runtimebridge_`）：

- `callAgent` 同步/后台成功、topic 落库、跨用户与隐藏 agent 拒绝、空 instruction、
  nil invoker 构造失败；
- group `speak`/`broadcast`/`executeAgentTask(s)` 成功与 group_id topic 落库、非成员/
  禁用成员/缺失群组/缺失 group scope/空 title 失败、invoker 错误传播；
- `EvalCaseExecutor` 结果/usage 映射、operation id 前缀、metadata、运行期失败映射；
- `StepExecutorInvoker` 启动参数（UserMessage/TimeLimit）、轮询到 `done` 的结果映射、
  缺少 userId 失败、context deadline 超时。

## 未实现项

- `ChatGroupStore` 群体广播的 K=N 聚合、supervisor 恢复、vote tally 仍属后续
  AgentRuntime/工作流能力；
- `StepExecutorInvoker` 本身不创建 HTTP/Redis/gRPC 连接，需要调用方提供已装配
  `StepExecutor`（含 River worker 与 fake/真实 LLM 端口）；
- 未接入 `cmd/lobe-core` 的 River worker 生命周期（保持 L4A-3 边界）。
