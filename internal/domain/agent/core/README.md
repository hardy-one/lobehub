# agent/core — 纯规则（无 I/O）

- Agent：`AgentVisibility`（private/public + 遗留 owner），slug 规范化/正则/长度
  （`^[a-z0-9]+(?:-[a-z0-9]+)*$`，≤100），title/name（≤255）、description（≤1000）
  按 rune 计数，14 个内置 slug（`agent-builder` / `inbox` 等）与 `platform:` 平台
  slug 判定，`ApplyWorkspaceAgencyDefaults`（三项选择策略默认 `member`）。
- 权限：`IsActiveWorkspaceRole`、`CanWriteWorkspace`、`CanEditAgent`、
  `CanDeleteAgent`、`CanChangeAgentVisibility`（粗粒度：创建者或 workspace
  owner/admin；可见性仅创建者）。
- 软删判定：`IsTrashed`（`is_deleted` 仅回收站行 stamp true，live 行为 NULL）。
- 生命周期（`lifecycle.go`）：回收站资源类型与 30 天保留期（`TrashResourceType*`、
  `TrashExpiresAt`）；复制标题规则（显式新标题优先，其次 `<title> (Copy)`，否则
  `Copy`）与回收站展示标题（`name` 优先 `title`）；转移权限
  `CanTransferAgent`（创建者，或 workspace primary owner 对非 private/owner 共享行）；
  `CanManageTrash`（owner/admin）；群归属守卫 `IsOwnedGroupMembership`
  （supervisor 或 virtual，排除内置 slug）；批量 id 校验
  `ValidateTransferIDs`（1–100 个、trim、去重且保留请求顺序）。
- AgentAccount：kind（mail/wallet/service + 只读遗留 phone）、status
  provisioning/active/suspended/revoked、live 状态（active + provisioning）、
  credential 记录非空且键非空、hint 仅允许 masked/username/expiresAt（rotatedAt
  由服务端 stamp）。
- 错误：`ValidationError{Field, Reason}`，只含固定英文片段。

验证：`go test -count=1 ./internal/domain/agent/core/...`（含 `lifecycle_test.go`
的复制标题、回收站标题/保留期、转移权限、群归属与批量校验）。


## 域 C 资源规则（LOBE-761）

- `resources.go`：document policy 枚举校验（policy_load/position/format/rule）、
  access 5-bit 0..31、filename 单段/长度、templateId 长度、label name/color
  （hex 3/6/8 位）、share visibility/slug 格式与保留词/UUID 排除、默认 share config
  （与 `packages/const/src/agentShare.ts` 对齐）、`NormalizeAgentShareConfig`、
  document title 默认（去扩展名）、`DocumentStats`、metadata 去 `agentShare` 与
  description 派生、`NormalizeAgentDocumentPolicy` 归一化 context 默认与投影字段、
  share config patch 数值/布尔校验。
- 注意：store 层仍独立保留防御性校验，core 为 app/handler 提供错误映射一致的
  `ValidationError`。

## 域 D 配额与调度规则（LOBE-768）

- `quota.go`：`CanonicalizeQuotaResetAt`（reset 分钟对齐）、
  `QuotaWindowSecondsForLimitType`（weekly → 7d，其余 → 5h）、
  `ValidateQuotaWindow`（start = resets - window、window>0、utilization 0..100）、
  `ValidateQuotaSnapshot`、`ValidateQuotaCalibration`、`ValidateQuotaUsageLedger`、
  `QuotaWindowAccumulator`（peak 单调、first/last seen、最早 429）、
  `IsQuotaWindowContaminated`（peak≥3 且 ledger cost<$0.5）、
  `HasQuotaWindowRolledOver`、`CurrentQuotaUtilization`、
  `CalculateQuotaBudget`（纯容量/已用成本计算，不做模型定价与扣费）。
- `scheduling.go`：`ValidateCronPattern`（robfig/cron 五段标准表达式）、
  `ValidateCronTimezone`（IANA timezone）、`ValidateCronMaxExecutions`、
  `ValidateExecutionConditions`（activeDays 0..6、activeHours start/end 0..23、
  maxExecutionsPerDay≥0）；history job type/status 枚举、copy/transfer payload
  结构校验、completed/total 进度边界。
- 注意：core 无 DB/网络/模型依赖；store 层仍做防御性校验，app 层将 core
  `ValidationError` 映射为 InvalidArgument。

## 域 F AgentEval 规则（LOBE-782）

- `eval.go`：19 个冻结 eval mode 校验；run 状态机
  （`idle→pending/running/aborted`、`pending→running/failed/aborted`、
  `running→completed/failed/aborted/external`，终态仅可经 `pending` 重开）；
  run-topic 状态机（pending/running 进入终态、passed/failed 可互转重判、
  judge_error 可重判，其余终态不原地回退）；memory layer
  activity/context/identity/persona/preference 与 source agent/fixture；identifier/
  name/optional identifier 长度；embedding 必须为空或 1024 维有限数值；固定
  Lobe Bench metadata 判定；experiment benchmark id trim/去重/非空校验。
- 错误统一 `ValidationError`，无 DB/网络/模型依赖。

验证：`go test -count=1 ./internal/domain/agent/core/...`（`eval_test.go` 覆盖
run/run-topic 状态机与校验边界）。

## AgentRuntime 纯状态机与共享模型（LOBE-837 / L4A-1）

- `model/`：`Message`、`ToolCall`、`ToolManifest`、`SubAgentTask`、`BlobRef`、
  `Usage` 等纯值对象与深拷贝辅助，供 `core/runtime` 与 `agent/context` 共用。
- `runtime/`：0 I/O 的
  `Step(state AgentState, input StepInput) (AgentState, []Instruction, []DomainEvent)`
  状态机。覆盖规格 §6.3 的 9 类指令（`call_llm` / `call_tools_batch` /
  `compress_context` / `request_human_approve` / `request_human_prompt` /
  `request_human_select` / `exec_sub_agents` / `resolve_blocked_tools` / `finish`）、
  `maxSteps` + wall-clock 预算与 `forceFinish`（先完成在途工具，再剥离工具做总结）、
  取消/恢复/错误/非法状态转换、子 Agent 扇出、人工审批挂起与部分审批 re-park、
  工具批处理、上下文压缩与成本限制。`StepInput.Now` 是唯一时间源。
- `runtime/ports.go` 定义 9 个 `RuntimeTransports` 端口：`LLMTransport`、
  `ToolDispatcher`、`SubAgentDispatcher`、`ContextBuilder`（内嵌
  `CompressionTransport` + `BlobResolver`）、`OperationStore`（内嵌
  `MessageStore`）、`StreamSink`、`Clock`、`ApprovalTransport`、
  `BillingTransport`，覆盖规格 §6.3 全部 9 个能力。
- 上下文管线位于 `internal/domain/agent/context`：`SystemRole → AgentDocuments →
  MemoryRecall → KnowledgeRAG → HistoryWindow(注入 TokenCounter) →
  CompressionTrigger → ToolManifestInject → MultimodalBlobResolve`，均为纯处理器。
- 详细语义、golden 场景与未实现边界见 `runtime/README.md`、
  `internal/domain/agent/context/README.md` 与
  `docs/development/native-layer4a-runtime-core-report.md`。
