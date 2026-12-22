# agent/billing — Agent quota/usage/pricing 扣费消费（L4A-4）

`internal/domain/agent/billing` 实现 L4A-1/L4A-3 的
`runtime.BillingTransport`（`CheckQuota` / `RecordUsage`），把 Agent 运行期观测到的
模型用量落到 L3 的 `agent_quota_*` 表，并用 `ai_models.pricing` 计算成本。

## 文件

- `adapter.go`：`Adapter` 实现 `runtime.BillingTransport`。
  - `CheckQuota`：读取 `agent_operations.cost_limit`（`maxTotalCost` /
    `maxTotalCostUsd` / `maxTotalCostMicroUsd`）并与当前 `total_cost + 预估成本`
    比较；再查询调用作用域可见的 `agent_provider_accounts` + 活跃
    `agent_quota_windows` + `agent_quota_calibrations`，处理
    `rate_limited_at`、`last_utilization/peak_utilization >= 100` 与容量耗尽；
    无配额记录不拒绝，存储错误直接返回（由运行期作为 billing error 处理）。
  - `RecordUsage`：写 `agent_quota_usage_ledger`（`external_event_id` 幂等，冲突即跳过），
    并把成本/token 累加到匹配账号的活跃 quota window。
- `pricing.go`：解析 `ai_models.pricing`（新 `units` 的 fixed `textInput`/`textOutput`/
  `textInput_cacheRead`/`textInput_cacheWrite`，以及 legacy `input`/`output`/
  `cachedInput`/`writeCacheInput`），按每百万 token USD 计算成本。

## 运行期接线

- L4A-3 `executor.StepExecutor` 已在 LLM/tool/子 Agent 三种 usage 记录上填充
  `runtime.UsageRecord.IdempotencyKey`（`<opId>:step:<n>:llm|tools|subagents`），
  重试不会重复记账。
- 未提供 `Billing` 端口时 `executor` 仍可运行（保持 L4A-3 兼容）；在生产装配
  `StepExecutor` 时传入 `billing.NewAdapter(pgtest.DB)` 即可强制配额/记账。
- 本适配器不做任何 provider 网络请求，也不直接修改 `agent_operations`（operation
  汇总仍由 `executor.CommitStep` 负责），避免重复计费。

## 测试

`adapter_pg_test.go` / `pricing_test.go`（真实 PG 17，临时库前缀
`lobe_native_agent_billing_`）：

- pricing 新旧两种格式与 token 成本计算；
- 无限制放行、operation cost limit 拒绝与剩余额度；
- 配额窗口允许/超限、rate limit、utilization 100、calibration 覆盖估算容量；
- workspace 可见性（public 共享账号可见、他人 private 账号不可见）；
- usage ledger 计算成本、幂等重放（不重复写行/不重复累加窗口）、provider 上报成本
  优先（`cost_source=reported`）、未知模型 `cost_source=unknown` 且成本为 NULL；
- scope 不匹配返回 `ErrScopeMismatch`。

## 边界

- 不实现真实 provider 账单对账、账号负载均衡/登录同步、真实余额扣减或模型定价抓取；
  仅消费运行期已观测的 usage 与本地定价表。
- `agent_quota_snapshots` 不在此适配器写入（由 L3 API 维护）。
