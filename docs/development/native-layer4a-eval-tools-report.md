# L4A-4 Agent/RAG Eval 执行闭环 + Tier 1 运行期动作交付报告（LOBE-840）

## 1. 基线与工作区

- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  `refactor/native-backend` HEAD `ac62162bbcece41dc91af195def6f13f3b5bdafc`
  （`📝 docs(integration): record Layer 3 batch 17 integration and gates (LOBE-835)`）。
- 依赖交付（L4A-1/2/3，任务均已 completed）：
  - L4A-1 `refactor/native-layer4a-runtime-core-as`（`0ab9e54ab08`）；
  - L4A-2 `refactor/native-layer4a-river-workflows-at`（`c28c6c64fe2`）；
  - L4A-3 `refactor/native-layer4-step-executor-au`（`84407fc6a45`，已合并 L4A-1/2）。
- 本任务通过 prerequisite merge `f9913302112`
  （`🔀 merge(agent): integrate L4A-1/2/3 runtime and workflow prerequisites`）
  引入上述契约（未复制接口）。
- 实现 commit：`e20e7f9d008`
  （`✨ feat(agent): add eval closed loop, billing and tier1 runtime actions (LOBE-840)`）。
- 报告 commit：当前分支 `refactor/native-layer4-eval-tools-av` HEAD。
- worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-l4a-eval-tools-av`；
  未 push；未改动主线 worktree；未改动既有 Node 源码/packages；无 proto/schema 变更。

## 2. 交付内容

### 2.1 Agent/RAG Eval 执行闭环（`internal/domain/agent/eval`）

- 新增 `eval` 包实现 `workflow.AgentEvalRunPort` 的 10 个动作：
  `run-benchmark`、`paginate-test-cases`、`execute-test-case`、
  `run-agent-trajectory`、`run-thread-trajectory`、`resume-agent-trajectory`、
  `resume-thread-trajectory`、`finalize-run`、`on-trajectory-complete`、
  `on-thread-complete`；`Scheduler.StartRun` / `ResumeRun` 经 `workflow.Engine` 入队。
- 真实持久化复用 L3 `store.AgentEvalStore`；`PGTopicProvisioner` 幂等创建 attempt
  topic；`attemptTopicID` 由 `(runId, caseId, generation, attempt)` 派生，
  重投递/重试幂等；待办列表通过 `TestCaseIDs` 稳定传递，修复翻页期间待办缩小漏跑。
- 评分：确定性 matcher（equals/contains/starts-with/ends-with/regex/any-of/numeric/
  levenshtein/similar/json-schema）、权重/阈值、`rule-checklist` gate、`llm-rubric`
  与 `answer-relevance` 经 `JudgePort`；未注入 judge 或 judge 失败一律 `judge_error`
  （fail-closed，不伪造通过）；`judgePrompt` 回退为 `criteria`。
- 外部 eval：`ExternalEvalAdapter`（Submit/Poll）与无网络 `LocalExternalEvalAdapter`；
  `evalMode=external` 先运行 agent 再提交 external，run/topic 进入 `external`；
  `ResumeRun` 轮询后把 `external` topic 替换为 `passed/failed` 或 `error`，
  run 经合法状态机迁移到 `completed`/`failed`；`externalSimulateFailure` 覆盖失败。
- 失败/取消：case 执行错误/超时/空回答分别落 `error`/`timeout`/`failed`；
  全 `error+timeout` 的 run 置 `failed`；启动前与执行中 Abort 不会被覆盖，
  执行中 Abort 记录 `cancelled=true` 并停止后续调度。
- k 线程：`k>1` 每个 attempt 独立 run-topic，聚合 pass@k / pass^k 与平均分。
- Benchmark 导入：`Importer.ImportPackage` 校验 package（schemaVersion、identifier、
  name、cases 非空、input 必填、evalMode 合法、caseId 唯一、环境引用存在），
  按 scope 派生稳定 ID（环境 ID 为 UUID），`replace=false` 幂等跳过、`replace=true`
  更新并追加；跨 scope 不冲突。
- Memory 抽取：`ExtractAttemptMemories` 从 `environment.memory` fixture（activities/
  contexts/identities/preferences/persona + `seededAt`）与 agent 写入抽取，写
  `agent_eval_memories`（source/fixtureHash/确定性 UUID），重试跳过已存在项，
  快照写入 `evalResult.memory`。
- 测试：`score_test.go` 单测 + `runner_pg_test.go` / `importer_pg_test.go`
  真实 PG + River worker（临时库前缀 `lobe_native_agent_eval_`）覆盖
  执行/评分/指标/成本、dry-run、分页、fixture+agent memory、全失败、judge_error、
  启动前/执行中 abort、k=2 pass@k、external 成功/失败、benchmark 导入幂等/替换/
  非法包/跨 scope/执行导入产物、workspace 作用域隔离。

### 2.2 Agent quota/usage/pricing 消费（`internal/domain/agent/billing`）

- 新增 `billing.Adapter` 实现 L4A-1 `runtime.BillingTransport`：
  - `CheckQuota`：operation `cost_limit`（`maxTotalCost` / `maxTotalCostUsd` /
    `maxTotalCostMicroUsd`）+ 可见 `agent_provider_accounts` 的活跃
    `agent_quota_windows`/`agent_quota_calibrations`；处理 rate limit、
    utilization 100、容量耗尽与剩余额度；无配额记录不拒绝；scope 不匹配返回
    `ErrScopeMismatch`。
  - `RecordUsage`：按 `ai_models.pricing`（新 `units` fixed 与 legacy 字段）计算成本，
    provider 上报 `CostMicroUSD` 时标记 `reported`；以 `external_event_id` 幂等写
    `agent_quota_usage_ledger`（`ON CONFLICT DO NOTHING`），并把成本/token 累加到
    活跃 quota window（重复事件不重复累加）。
- L4A-3 `executor` 的 LLM / tools / subagents 三处 `UsageRecord` 补充
  `IdempotencyKey`（`<opId>:step:<n>:llm|tools|subagents`），不改变既有端口语义。
- 测试：`adapter_pg_test.go` / `pricing_test.go`（真实 PG 17，前缀
  `lobe_native_agent_billing_`）覆盖 pricing 新旧格式、cost limit、quota 允许/超限/
  rate limit/利用率/calibration、public/private 可见性、ledger 计算成本/幂等重放/
  reported 优先/未知模型、scope 不匹配。

### 2.3 Tier 1 运行期动作与装配

新增 `internal/domain/agent/runtimebridge`：

- `Invoker` 端口 + `StepExecutorInvoker`（包装 L4A-3 `executor.StepExecutor`：
  `StartOperation` 入队，`Invoke` 轮询持久化 `AgentState` 至终态并映射
  content/usage/steps/status/error；`OperationSource` 可 fake 测试）。
- `Dispatcher`：
  - `callAgent`：校验 agent 可见性/作用域、读取 model/provider、创建 topic；
    `runInBackground` 走 `Start`，同步走 `Invoke`，返回 receipt；
  - group dispatch：`speak`/`broadcast`/`executeAgentTask`/`executeAgentTasks`
    复核 `ChatGroupStore` 群组与 enabled 成员，为成员创建带 `group_id` 的 topic
    并启动 operation；
  - 未注入 invoker、非成员、禁用成员、缺失群组、空参数均 fail-closed。
- `EvalCaseExecutor`（`eval.CaseExecutor`）：确定性 `op_eval_*` operation id，
  携带 eval 元数据，执行结果映射回 `eval.CaseExecutionResult`。

新增 Tier 1 本地/可注入端口：

| 动作 | 本轮结果 |
| --- | --- |
| `searchMarketTools`（agent-builder / agent-management / group-agent-builder） | `integration/wiring.LocalMarketCatalog`（本地 JSON/内存目录，无网络）；经 `WithAgentMarketToolSearcher` 或 assembly `WithMarketCatalog` 注入 |
| `callAgent` | `runtimebridge.Dispatcher`，assembly `WithAgentInvoker` 自动装配 |
| group `speak`/`broadcast`/`executeAgentTask(s)` | 同一 `Dispatcher`，assembly `WithAgentInvoker` 自动装配 |
| `lobe-skill-store.searchSkill/importFromMarket/importSkill` | `LocalMarketCatalog` 实现 `SkillMarket`；import 持久化真实 `agent_skills`（幂等 `already_installed`）；URL import 仅允许本地目录已登记 `sourceUrl`，不发网络 |
| `lobe-creds.initiateOAuthConnect` | `agent/wiring.LocalOAuthConnector`：`user_connectors` 连接状态（scope/visibility）+ 生成带 `state` 的 authorize URL；`WithCredsOAuthConnector` / assembly 注入 |
| `lobe-a2ui.renderUI` / `readCardDocs` | 默认 `NewLocalA2UIPort(nil)`：A2UI 1.0 消息序列本地校验（createSurface/updateComponents/updateDataModel）+ 内置组件文档；显式 deferred reason 仍可禁用 |
| `lobe-a2ui.createLiveSurface` / `repairLiveSurfaceScript` | 需注入 `A2UISandbox`（`WithA2UISandbox`），否则 `unavailable` |
| `lobe-computer-use.runCommand` | `DeviceAUVPort` + `WithAUVDispatcher` / assembly `WithAUVDispatcher`；未注入仍 deferred `unavailable` |
| `builtin-canvas.readCanvasGuide/createCanvas/updateCanvas` | 默认 `BuiltinCanvasGuideSource`（`topics.metadata.canvasGuideRead`）+ `BasicCanvasProjectValidator`（index.html、相对路径、体积、JSON、禁远程资源/网络调用）；`WithLocalBlobDir` 提供本地文件 blob store |
| `builtin-artboard` 文件读写 | 同一 `LocalFileBlobStore`（hash key + 原子写）经 `WithLocalBlobDir` / `WithArtboardBlobStore` 接入 |
| `builtin-dashboard.requestPublish` | 既有真实 PG 实现保持不变（审批 + dry-run + 首跑），回归通过 |
| `builtin-skills` 命令/导出 | 保持注入 `SkillRunner`（assembly `WithSkillRunner`），无 sandbox 仍 `unavailable` |
| `lobe-agent-documents.modifyNodes`、`lobe-agent` 运行期动作、fileRefs、Tier2/3 | 保持可注入端口；未注入 fail-closed |

Assembly 扩展点（`internal/edge/assembly/runtime_tools.go`）：
`WithAgentInvoker`、`WithMarketCatalog`（含单独 `WithAgentMarketToolSearcher`/
`WithSkillMarket`）、`WithSkillRunner`、`WithCredsOAuthConnector`、`WithA2UISandbox`、
`WithAUVDispatcher`、`WithLiteXMLNodeEditor`、`WithLocalBlobDir`、
`WithArtboardBlobStore`、`WithCanvasBlobStore`、`WithCanvasGuideSource`、
`WithCanvasProjectValidator`；`Runtime.AgentInvoker()` 返回注入的 invoker。
`buildToolRegistry` 增加 `toolRuntimeOptions`，默认仍注册 36 个 Tier 1 工具，
不注册 Tier 2/3。

权限/审批/作用域/脱敏边界：

- 工具权限仍由 `ToolRegistry` 按 manifest 校验；`callAgent` / group dispatch 再次校验
  agent 可见性（个人/workspace visibility、`is_deleted`）与群组成员关系；
  `vote` 等审批门保持原状；`requestPublish`/`import*`/AUV 仍需 `Approved`。
- 评估 topic 与 run/workflow 身份均来自已验证 scope/workflow args，不从请求体读取；
  memory/topic 写入受 user/workspace 作用域约束。
- 外部 eval、LLM judge、工具/市场/凭证均无真实外网调用；本地 fake/目录端口覆盖
  成功与失败路径。

## 3. 逐项依赖与差异

- 未新增/变更 proto 与数据库 schema：`make gen-check` 无生成物差异，
  `buf lint` / `buf breaking --against buf.baseline.bin` 通过；既有 RPC 完全兼容。
- `store.AgentEvalStore` / RPC 行为未改；eval 执行、导入、memory 抽取是新包能力。
- `runtime.UsageRecord` 新增 additive `IdempotencyKey` 字段，`executor` 已填充；
  既有测试通过。
- 未实现：
  - 真实 LLM/provider/judge/外部 eval 平台网络（由端口注入，测试用 fake/local adapter）；
  - 真实 sandbox `SkillRunner`、LiteXML/Lexical `modifyNodes`、`lobe-agent` 媒体理解/
    用户提问/子 Agent/vent、Canvas/Artboard `fileRef` 解析、Composio market/
    `injectCredsToSandbox`/`ListCredKeys`/`CheckDeviceCredential`；
  - 真实 device gateway、Tier 2/3 工具、真实 S3/ES/Redis Streams 外部消费；
  - `cmd/lobe-core` 内 River worker 常驻启动、eval 调度自动触发/定时轮询、结果可视化；
  - eval 删除 run 时清理 conversation topics（沿用 L3 行为）。

## 4. 门禁与原始输出

完整 PATH：
`export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"`

### 4.1 Go tests（要求的三域全量包）

```text
$ go test -p 1 -count=1 ./internal/domain/agent/... ./internal/domain/integration/... ./internal/domain/model/...
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/billing	4.021s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/context	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.040s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core/model	0.002s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime	0.010s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/eval	16.169s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/executor	3.258s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/runtimebridge	3.489s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	31.249s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	24.603s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.092s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	25.107s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.050s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	23.372s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/model	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/api	2.486s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app	8.716s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/auth	0.127s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui	0.270s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/router	0.033s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing	2.057s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/core	0.002s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/anthropic	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/bedrock	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/gemini	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/ollama	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openaichat	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openairesponses	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/providers	0.034s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/store	2.362s
TEST_EXIT=0
```

补充 edge/cmd 回归（装配改动）：

```text
$ go test -p 1 -count=1 ./internal/edge/... ./cmd/lobe-core/...
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.040s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	3.220s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.812s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	7.474s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.058s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.309s
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	7.471s
EDGE_EXIT=0
```

### 4.2 vet / lint / build / gen / proto

```text
$ go vet ./internal/domain/agent/... ./internal/domain/integration/... ./internal/domain/model/... ./internal/domain/workspace/... ./internal/edge/assembly/...
VET_EXIT=0

$ golangci-lint run ./internal/domain/agent/... ./internal/domain/integration/... ./internal/domain/model/... ./internal/domain/workspace/wiring/... ./internal/edge/assembly/...
0 issues.

$ go build ./...
BUILD_EXIT=0

$ CGO_ENABLED=0 go build ./...
CGO0_EXIT=0

$ make gen-check
cd proto && buf generate
sqlc generate
GENCHECK_EXIT=0

$ cd proto && buf lint
BUFLINT_EXIT=0

$ cd proto && buf breaking --against buf.baseline.bin
BUFBREAKING_EXIT=0
```

### 4.3 临时库与工作区检查

```text
$ docker exec lobe-postgres psql -U postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1;
   SELECT 'KEEP:' || datname FROM pg_database WHERE datname='lobechat_test_hl';"
KEEP:lobechat_test_hl
```

`lobe_native_%` 残留 0；`lobechat_test_hl` 保留未删除。所有测试临时库前缀
（`lobe_native_agent_eval_` / `lobe_native_agent_billing_` /
`lobe_native_agent_runtimebridge_` / `lobe_native_integration_tools_wiring_` /
`lobe_native_edge_assembly_`）均在 TestMain 退出时 DROP 并校验本次前缀无残留。

## 5. 测试文件索引

- `internal/domain/agent/eval/score_test.go`
- `internal/domain/agent/eval/runner_pg_test.go`
- `internal/domain/agent/eval/importer_pg_test.go`
- `internal/domain/agent/eval/main_test.go`
- `internal/domain/agent/billing/pricing_test.go`
- `internal/domain/agent/billing/adapter_pg_test.go`
- `internal/domain/agent/runtimebridge/bridge_pg_test.go`
- `internal/domain/integration/tools/wiring/runtime_tier1_pg_test.go`
- `internal/domain/integration/tools/wiring/ui_deferred_pg_test.go`（更新默认 A2UI 语义）
- `internal/edge/assembly/runtime_tools_pg_test.go`
- `internal/edge/assembly/tools_pg_test.go` / `tools_test.go`（更新装配断言）
