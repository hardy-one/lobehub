# agent/eval — Agent/RAG Eval 执行闭环（L4A-4）

`internal/domain/agent/eval` 在 L3 的 AgentEval 持久化层（`store.AgentEvalStore`，
LOBE-782）与 L4A-2 River 工作流（`internal/workflow`）之上实现 eval 执行闭环：
实验调度、用例执行、确定性评分、外部分值适配器、benchmark 导入与 memory 抽取。

## 基线

- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  `refactor/native-backend` HEAD `ac62162bbcece41dc91af195def6f13f3b5bdafc`。
- 依赖：L4A-1 `refactor/native-layer4a-runtime-core-as`（经 L4A-3 合并）、
  L4A-2 `refactor/native-layer4a-river-workflows-at`、L4A-3
  `refactor/native-layer4a-step-executor-au`（`84407fc6a45`）；本 worktree 通过一次
  prerequisite merge（`f9913302112`）引入。
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-l4a-eval-tools-av`，
  分支 `refactor/native-layer4-eval-tools-av`；不 push。

## 文件

| 文件 | 职责 |
| --- | --- |
| `types.go` | `Store` 端口、`CaseExecutor`、`TopicProvisioner`、`JudgePort`、`ExternalEvalAdapter` 与导入 payload 类型 |
| `pg.go` | `NewPGStoreFactory`（真实 `store.AgentEvalStore` 作用域）与 `PGTopicProvisioner`（幂等创建 attempt topic） |
| `parse.go` | 解析 `run.config`（`k` / `executionMode` / `caseSelection` / `passThreshold` / judge 模型）、dataset/case/benchmark 映射 |
| `score.go` | 确定性 matcher（`equals`/`contains`/`starts-with`/`ends-with`/`regex`/`any-of`/`numeric`/`levenshtein`/`similar`/`json-schema`）、权重与阈值、LLM judge 与 `rule-checklist` gate、fail-closed judge 错误 |
| `aggregate.go` | k 线程/多 attempt 分组聚合、pass@k/pass\^k、run 终态判定 |
| `runner.go` | `workflow.AgentEvalRunPort` 实现：`run-benchmark` / `paginate-test-cases` / `execute-test-case` 与调度 |
| `runner_trajectory.go` | `run-agent-trajectory` / `run-thread-trajectory` / `resume-*` / `on-*-complete` / `finalize-run` / 取消 / 外部分值 |
| `external.go` | `ExternalEvalAdapter` 契约 + 无网络 `LocalExternalEvalAdapter`（Submit 挂起、Poll 确定性评分；可模拟失败） |
| `importer.go` | `ImportPackage`：校验 benchmark/dataset/environments/cases；按 scope 生成稳定 ID；幂等/替换导入 |
| `memory.go` | fixture（activities/contexts/identities/preferences/persona）与 agent 写入的 memory 抽取，确定性 UUID、可重试 |
| `scheduler.go` | `Scheduler.StartRun` / `ResumeRun`，通过 `workflow.Engine` 入队 |

## 工作流动作与幂等

`Runner` 实现 L4A-2 的 10 个 `agent-eval-run` action：

1. `run-benchmark`：读取 run/dataset/cases，按 `config.caseSelection` 过滤；dry-run 只写
   指标不改状态；`executionMode=external` 直接置 `external`；否则 `idle/pending → running`
   并入队 `paginate-test-cases`；无待执行 attempt 时直接入队 `finalize-run`。
2. `paginate-test-cases`：对稳定待办列表按 `PageSize` 分页，每个 attempt 入队
   `execute-test-case`，最后一页停止（`run-benchmark` 把待办列表编码进 `TestCaseIDs`，
   避免“边执行边缩小待办”导致漏跑）。
3. `execute-test-case`：按 `(runId, testCaseId, generation, attempt)` 派生确定性
   topic id，幂等创建 topic + `agent_eval_run_topics(pending)`；终态 attempt 只补投
   completion action；否则入队 `run-agent-trajectory` / `run-thread-trajectory`。
4. `run-agent-trajectory` / `run-thread-trajectory`：调用 `CaseExecutor`（受
   `config.timeout` 约束），检查运行期 Abort；失败/超时/空回答分别落
   `error`/`timeout`/`failed`；否则评分、写 run-topic、抽取 memory、入队 completion。
5. `on-trajectory-complete` / `on-thread-complete`：待办清空后入队 `finalize-run`；
   completion key 带 phase 与终态计数，避免 River unique 周期吞掉外部恢复后的收尾。
6. `finalize-run`：聚合并写 `metrics`；`external` > 0 → `external`；全部
   `error+timeout` → `failed`；否则 `completed`。外部恢复时通过
   `terminal → pending → running → completed` 合法迁移；`aborted` 永不覆盖。
7. `resume-agent-trajectory` / `resume-thread-trajectory`：对外部挂起 run-topic 调用
   `ExternalEvalAdapter.Poll`；`pending` 保持、`completed` 把 external 行替换为
   `passed/failed`、`failed` 落 `error`。

其他幂等/安全约束：

- 已 `aborted` 的 run 在每个 action 入口直接返回；执行中被 abort 时 attempt 记录
  `evalResult.cancelled=true`，不投 completion、不覆盖 run 状态；
- `PGTopicProvisioner` 以 `ON CONFLICT DO NOTHING` 创建 topic；`TopLevel`/作用域始终来自
  workflow args（`userId` / `workspaceId`），不从工具参数或测试用例读取；
- run 状态迁移完全经 `store.UpdateRunStatus` 的 L3 状态机；topic 终态重判
  （external→passed/failed）通过删除+重建同键 run-topic 完成，满足 L3 迁移约束。

## 评分语义

- rubric 解析顺序：`testCase.evalMode` > `dataset.evalMode`；`evalConfig` 为
  dataset 与 case 合并（case 覆盖）；无 `evalMode` 时使用 benchmark `rubrics`，
  仍为空且有 `expected` 时退化为默认 `contains`，既无 rubric 也无 `expected`
  返回 `judge_error`（fail-closed）。
- `judgePrompt` 作为 `criteria` 回退（对齐基线 `buildEvalModeRubric`）。
- 加权平均分 + `passThreshold`（默认 0.6）；`rule-checklist` 为 gate：
  任一规则非 `satisfied` 即失败，score 仍为满足比例；verdict 数量不匹配/非法值
  记为 `judge_error`。
- LLM rubric/checklist 依赖注入的 `JudgePort`；未注入或返回错误均为
  `judge_error`，不会伪装通过。`Scorer` 本身不做任何网络 I/O。
- `external` eval mode 先执行 agent，再把 actual 交给 `ExternalEvalAdapter`；
  submit/poll 期间的 run/topic 状态为 `external`。

## Benchmark 导入与 memory 抽取

- `Importer.ImportPackage(ctx, scope, raw, replace)` 在写入前完整校验 schema：
  benchmark/dataset 必填、cases 非空、每条 case 的 `content.input` 必填、
  `evalMode` 合法、caseId 不重复、env 引用必须存在。稳定 ID 由
  scope + identifier 派生（环境 ID 为 UUID，供 `agent_eval_environments` 使用），
  因此同一 scope 重复导入幂等、跨 scope 不冲突。
- `replace=false` 仅创建缺失项；`replace=true` 更新 benchmark/dataset/env/case 并追加
  新 case；`fixed Lobe Bench dataset` 仍由 L3 store 守卫拒绝改写。
- `ExtractAttemptMemories` 把 `environment.memory` fixture 与 `CaseExecutionResult.Memories`
  写入 `agent_eval_memories`：`source=fixture/agent`、`fixtureHash`、确定性 SHA1 UUID；
  重试先读取已有 memory 并跳过，快照写入 `evalResult.memory`。

## 测试

- `score_test.go`：确定性 matcher、加权阈值、judge 缺失/失败 fail-closed、
  checklist gate 与 verdict 校验（纯单测）。
- `runner_pg_test.go` / `importer_pg_test.go`（真实 PG 17 + Goose 迁移 + River
  worker，临时库前缀 `lobe_native_agent_eval_`，退出 DROP 并检查残留）：
  - 端到端执行/评分/finalize/指标/usage/cost、复触发幂等、dry-run；
  - 分页（`PageSize=1`）、fixture + agent memory 抽取；
  - 全 error/timeout 失败路径；judge 失败落 `judge_error`；
  - 启动前 abort 与执行中 abort（停在 1 次执行、run 保持 `aborted`）；
  - `k=2` 线程 pass@k/pass\^k；
  - external eval 闭环（先 `external`，`ResumeRun` 后 `completed`）与外部失败；
  - benchmark 导入幂等/替换/跨 scope/非法包拒绝，并执行导入产物；
  - workspace 作用域执行与 personal 作用域不可见。

## 未实现项 / 边界

- 不实现真实 LLM/provider 网络、真实 judge 模型、真实外部 eval 平台；分别由
  `CaseExecutor`、`JudgePort`、`ExternalEvalAdapter` 注入（测试用 fake / 本地
  `LocalExternalEvalAdapter`）。
- 未实现 eval 结果可视化、conversation topic 清理（run 删除仍保留 topics）与
  `agent_eval_experiments.status`（冻结 schema 无该列）。
- `ResumeRun` 需要调用方（外部评分完成后的调度或 `resume-*` 入口）触发；当前未在
  `cmd/lobe-core` 启动常驻 River worker 或自动定时轮询外部评测。
- 未在 `internal/edge/assembly` 中装配 `Runner`/`Scheduler`（`executor`/River worker
  启动属于后续 `lobe-core` 运行装配）；装配时可直接复用 `NewPGStoreFactory`、
  `NewPGTopicProvisioner`、`runtimebridge.NewEvalCaseExecutor` 与 `NewScheduler`。
