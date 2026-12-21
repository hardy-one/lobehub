# agent/core/runtime — AgentRuntime 纯状态机（0 I/O）

`internal/domain/agent/core/runtime` 交付 LOBE-837 / 规格 §6.3 的纯逻辑内核：
`AgentRuntime` 状态机、9 类指令、9 个 `RuntimeTransports` 端口接口，以及可确定性
回放的 golden 测试。本包不调用 LLM、工具、数据库、Redis、网络、文件系统或
`time.Now`。

## 分层

| 包 | 职责 |
| --- | --- |
| `internal/domain/agent/core/model` | 共享纯值对象：`Message`、`ToolCall`、`ToolManifest`、`SubAgentTask`、`BlobRef`、`Usage` 及深拷贝辅助 |
| `internal/domain/agent/context` | 纯 `ContextEngine` 处理器管线（见该目录 README） |
| `internal/domain/agent/core/runtime` | `Step` 状态机、9 类指令/事件、9 个 `RuntimeTransports` 端口 |

`runtime` 只依赖 `model` 与纯 `context`；`domain-core-pure` depguard 规则覆盖
`core/**`，禁止 store / pgx / Redis / River / `net/http` / `database/sql` 导入。

## Step 契约

```go
func Step(state AgentState, input StepInput) (AgentState, []Instruction, []DomainEvent)
```

- **纯函数**：不修改 `state` 与 `input`，所有切片/映射/嵌套元数据均深拷贝；相同输入
  永远产生逐字节一致的输出。
- **时钟注入**：唯一时间源是 `StepInput.Now`（UTC）。零值时间返回 `invalid_input`
  错误事件，不隐式读取 `time.Now`。
- **无 I/O**：只计算下一状态、指令与领域事件；实际执行由 L4A-3 的 Step executor
  通过 `RuntimeTransports` 完成。
- **确定性顺序**：指令、事件、消息、工具批处理均保留输入顺序；不使用 map 迭代顺序
  构造输出（`ExistingToolMessageIDs` 等 map 由 `encoding/json` 排序键序列化）。

### 状态机

状态值与 `internal/domain/agent/core/operation.go` 对齐：
`idle` / `running` / `waiting_for_human` / `waiting_for_async_tool` /
`waiting_for_client` / `done` / `error` / `interrupted`。

- `idle` 只接受 `init` / `user_input`；进入 `running`。
- `running` 接受 `user_input`、`prompt_request`、`select_request`、`llm_result`、
  `tools_batch_result`、`compression_required`、`compression_result`、
  `sub_agent_result`。
- `waiting_for_human` 只接受与当前挂起项匹配的 `human_approve_result` /
  `human_prompt_result` / `human_select_result`。
- `waiting_for_async_tool` 只接受 `tools_batch_result` / `sub_agent_result`。
- `waiting_for_client` 只接受 `resume`（以及 `cancel` / `error`）。
- `done` / `error` 不再接受普通推进；`interrupted` 只接受 `resume`。
- 非法状态/载荷返回 `EventError`（`invalid_state_transition` /
  `invalid_input`），状态保持不变。

### 预算与 forceFinish

每次进入正常 Step 先递增 `StepCount`，再按 TS 基线顺序检查：

1. `MaxSteps > 0 && StepCount > MaxSteps` → `forceFinish=true`,
   `forceFinishReason=step_limit`；
2. 否则 `TimeLimit` 非空且 `now >= deadline` → `forceFinish=true`,
   `forceFinishReason=time_limit`。

- **先完成在途工作**：当 Step 入口状态是 `waiting_for_async_tool` 且本步消费
  `tools_batch_result` / `sub_agent_result` 时，先落盘工具/子 Agent 结果、清空
  pending，再设置 `forceFinish`（规格 §6.3）。
- **剥离工具做总结**：`forceFinish=true` 后的下一次 `CallLLM` 指令带
  `StripTools=true`、`ForceFinish=true`、`ForceFinishReason` 与
  `SummaryPrompt`；若模型仍返回工具调用，不再执行并直接结束。
- **结束原因**：`step_limit` → `Finish(max_steps_completed)`；`time_limit` →
  `Finish(timeout)`（与 `GeneralChatAgent.forceFinishReason` 对齐）。
- 任何产生 `Finish` 指令的 Step 不增加 `StepCount`（TS `runtime.step` 的
  `hasFinishInstruction` 语义）。

### 9 类指令

| 指令 | 触发路径 | 关键载荷 |
| --- | --- | --- |
| `call_llm` | `init` / `user_input` / `resume` / 工具、子 Agent、压缩、人工响应之后 | `messages`、`parentMessageId`、`assistantMessageId`、`stripTools`、`forceFinish`、`summaryPrompt`、`compressionBudget` |
| `call_tools_batch` | `llm_result` 产出的可执行工具（单个工具也用 1 元素批处理） | `toolsCalling`、`parentMessageId`、`existingToolMessageIds` |
| `compress_context` | `compression_required`（上下文构建判定超阈值） | `messages`、`currentTokenCount`、`threshold`、`existingSummary`、`keepRecentTokens`、`cheapModelOnly` |
| `request_human_approve` | `llm_result` 的 `approvalTools`（非 headless） | `parentMessageId`、`pendingToolsCalling`、`existingToolMessageIds`、`reason`、`supersedes` |
| `request_human_prompt` | `prompt_request` | `prompt`、`reason`、`metadata` |
| `request_human_select` | `select_request` | `prompt`、`multi`、`options`、`metadata` |
| `exec_sub_agents` | `llm_result` 的 `subAgentTasks`（或工具结果携带的子 Agent 任务） | `parentMessageId`、`tasks` |
| `resolve_blocked_tools` | `llm_result` 的 `blockedTools`、headless 审批、未解析工具名、取消/强制结束 | `toolsCalling`、`blockedContent` / `blockedContentByCallId`、`blockedReason`、`unresolvedToolNames` |
| `finish` | 无工具完成、强制结束、取消、错误恢复、成本超限、不可恢复工具名 | `reason`、`reasonDetail` |

### 交互与异常分支

- **工具批处理**：`llm_result` 先按 `blockedTools` / `approvalTools` 分类；可执行工具
  按顺序批处理。结果支持 `deferred`（只完成部分工具时保留剩余 pending）、
  `stop`、队列消息打断、`subAgentTasks`。
- **人工审批**：可执行工具与需审批工具同轮时，先执行安全工具再挂起审批
  （`DeferredHumanApproval`）；支持部分审批：已批准工具先执行，剩余调用通过
  `deferredHumanApproval` 重新挂起并带 `supersedes`；`stop` 会把该批全部 pending
  工具按原顺序结算为 blocked；headless 模式直接 `resolve_blocked_tools`。
- **Prompt / Select**：通过 `prompt_request` / `select_request` 挂起，响应后追加以
  用户消息并继续 `call_llm`。
- **子 Agent 扇出**：`exec_sub_agents` 挂起为 `waiting_for_async_tool`；部分结果
  保留剩余 pending；整批完成后追加每个子 Agent 的工具结果，批大小 > 1 时注入
  TS 同款汇总 user 提示。
- **上下文压缩**：`compression_required` 发出 `compress_context`；完成后替换消息、
  记录 `CompressionState`，下一次 `call_llm` 抑制一次 compressionBudget
  （避免紧邻重复触发），后续轮次恢复预算并携带 `existingSummary`；跳过或失败时
  仍继续模型调用并记录事件/错误。
- **取消**：`cancel`（不增加 StepCount）置 `interrupted`、记录
  `Interruption{reason, interruptedAt, canResume}`，对待决工具发出
  `resolve_blocked_tools` 后 `finish(user_aborted)`；`resume` 仅对可恢复的
  `interrupted` 或 `waiting_for_client` 生效。
- **错误**：`error` 置 `error`、累加错误携带的 `Usage`、清理挂起状态，发出
  `error` 事件与 `finish(error_recovery)`；不增加 StepCount。
- **成本/配额**：`CostLimit` 支持 `stop` / `interrupt` / `warn` 三种 `onExceeded`；
  `warn` 每个 Step 只发一次 `budget_exceeded`。

## 9 个 RuntimeTransports 端口

`RuntimeTransports` 聚合 9 个接口，覆盖规格 §6.3 的全部 9 个能力：

| # | 端口接口 | 规格 §6.3 覆盖 | 作用 |
| --- | --- | --- | --- |
| 1 | `LLMTransport` | `LLMTransport` | 模型调用/流式 chunk、usage |
| 2 | `ToolDispatcher` | `ToolDispatcher` | 工具批处理、blocked 工具结果落盘 |
| 3 | `SubAgentDispatcher` | `SubAgentDispatcher` | 子 Agent 派发与结果回收 |
| 4 | `ContextBuilder` | `ContextBuilder` + `CompressionTransport` + `BlobResolver` | 组合纯 `ContextEngine`、压缩、blob 解析（内嵌 `CompressionTransport` / `BlobResolver`） |
| 5 | `OperationStore` | `OperationStore` + `MessageStore` | 状态读写、租约、消息持久化（内嵌 `MessageStore`） |
| 6 | `StreamSink` | `StreamSink` | 领域事件/增量流发布 |
| 7 | `Clock` | 注入时钟 | 与 `internal/kernel.Clock` 结构一致，无隐式 `time.Now` |
| 8 | `ApprovalTransport` | 人工审批/干预生命周期（规格 §6.3 人工交互语义） | 挂起、解决、过期 |
| 9 | `BillingTransport` | 计费/配额（规格 §6.3 / Billing/Quota） | 配额检查、usage 记账 |

`RuntimeTransports.Validate()` 会在 L4A-3 装配时一次性报告全部缺失端口。

## 测试

```bash
go test -count=1 ./internal/domain/agent/core/model/...
go test -count=1 ./internal/domain/agent/context/...
go test -count=1 ./internal/domain/agent/core/runtime/...
```

覆盖内容：

- 9 类指令全覆盖（`TestStepAllNineInstructionTypes`）；
- 多步序列/工具批处理/人工审批（含部分审批、re-park、headless、stop）/
  prompt/select/子 Agent 扇出与部分结果/压缩生命周期；
- `maxSteps` 与 wall-clock 截断、在途工具先完成、forceFinish 剥离工具、结束原因；
- 取消/恢复、不可恢复取消、运行错误、非法状态/载荷/重复 ID/未知审批决策；
- 成本限制 `stop` / `interrupt` / `warn`；
- 纯函数确定性、输入不可变（深拷贝）与 9 个端口装配校验；
- `testdata/golden/*.json` 10 个 golden 场景：全工具流、maxSteps、wall-clock、
  取消+恢复、错误+非法转换、子 Agent 扇出、人工审批、部分审批、prompt/select、
  压缩流程。`go test ./internal/domain/agent/core/runtime -update` 可重生成 golden。

## 不在本层范围

- 不实现真实 LLM / 工具 / 子 Agent / 数据库 / Redis / S3 调用（L4A-3 / L4A-4）。
- 不实现 River 调度、Operation lease 抢占、持久化单步执行与 Redis Streams
  发布（L4A-2 / L4A-3）；本包只定义状态机、端口与确定性语义。
- 不实现 Agent/RAG Eval 执行闭环、配额扣费策略与真实模型定价（L4A-4）。
- 不新增 proto / RPC，不修改既有 agent 域 ConnectRPC 语义。
