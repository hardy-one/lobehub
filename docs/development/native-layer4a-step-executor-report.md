# L4A-3 Step 执行器、Operation/Intervention 与运行态/流产出交付报告（LOBE-839）

## 1. 基线与交付状态

- 任务：LOBE-839（L4A-3）Step 执行器、Operation/Intervention 与运行态/流产出。
- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`，分支
  `refactor/native-backend`，任务启动 HEAD
  `ac62162bbcece41dc91af195def6f13f3b5bdafc`
  （`📝 docs(integration): record Layer 3 batch 17 integration and gates (LOBE-835)`）。
- 冻结产品基线：`/home/hardy/Workspace/LobeHub/lobehub`，`5270b46b30a`。
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-l4a-step-executor-au`
- 本任务分支：`refactor/native-layer4-step-executor-au`
- 依赖前置（均已完成并在本分支合并为前置提交）：
  - L4A-1 `refactor/native-layer4-runtime-core-as`（`9068b32ee4d` / 报告
    `0ab9e54ab08`）→ 本分支 merge commit `00650d62975`；
  - L4A-2 `refactor/native-layer4-river-workflows-at`（`51a4f60575a` / 报告
    `c28c6c64fe2`）→ 本分支 merge commit `269c849175b`。
- 实现 commit：`de8257e5241`
  （`✨ feat(agent): add step executor, operation lease, intervention runtime and stream envelopes (LOBE-839)`）。
- 交付 HEAD：本报告提交之后的 `refactor/native-layer4-step-executor-au` HEAD；**未 push**。
- 未修改主线 worktree、冻结产品基线或既有 Node/packages 代码；proto 未新增/变更
  契约（复用 `proto/lobehub/common/v1/common.proto` 现有 `StreamEnvelope`）。

## 2. 交付范围与规格映射

按 `docs/development/native-backend-migration-spec.md` §6.3/§6.1 与 LOBE-836
审计 §7 L4A-3：

| 任务项 | 实现 | 说明 |
| --- | --- | --- |
| Operation lease（PG/Redis 抢占与 fencing） | `internal/domain/agent/executor/store.go` `LeaseStore` + `db/migrations/00023_agent_runtime_execution.sql` `operation_leases` + `internal/platform/redis/agentlease` | PG 为权威：`(operation_id, owner_id, fencing_token, expires_at)`，过期接管单调递增 fencing token；每次状态提交在事务内 `SELECT ... FOR UPDATE` 校验 owner/token/expiry；Redis fast-path `SET NX PX` + compare-and-delete Lua（按 owner+fencing token），PG 成功后失败则回滚 PG lease。`RenewLease` 同时校验 PG/Redis，旧 token 返回 `ErrLeaseLost`。 |
| River 驱动单步执行、原子入队下一步 | `executor.go` `StepExecutor.RegisterWorkers` / `ProcessStep`、`jobs.go` `StepJobArgs`/`TimeoutJobArgs`、`store.go` `CommitStep` | 注册 `agent_operation_step` 与 `agent_operation_timeout` River worker；`ProcessStep` 调用纯 `runtime.Step`，执行指令后 `CommitStep` 在一个 PG 事务内持久化 runtime state + `agent_operations` + interventions，并用 `queue.Client.EnqueueTx` 同事务入队下一 step job（或 timeout scheduled job）。失败整笔回滚（含 river_job），lease 竞争返回 `queue.JobSnooze`。 |
| `waiting_human`/`waiting_device` 挂起与超时收割 | `executor.go` `planContinuation`、`lifecycle.go` `SuspendOperation`/`ResumeOperation`/`ReapExpiredWaits`、`store.go` `ListExpiredWaits` | `waiting_for_human` / `waiting_device`（映射运行态 `waiting_for_client`）/`waiting_for_async_tool` 持久化 `wait_kind`、`wait_token`、`timeout_at` 并调度 deadline scheduled timeout job；`ProcessTimeout` 与 `ReapExpiredWaits` 以 wait token fencing，推进 `StepError(code=timeout)`，pending interventions 置 `timed_out`。`ResumeOperation` 原子清 wait token 并入队 `resume`。 |
| Abort（写状态 + Redis Pub/Sub 中断上游连接） | `lifecycle.go` `AbortOperation`、`executor.go` abort 订阅、`internal/platform/redis/agentabort` | `AbortOperation` 幂等写 `interrupted` 状态（`StepCancel` + `agent_operations.status/completion_reason/interruption`，取消 pending interventions）并向 `abort:<operation_id>` 广播；Worker 订阅后立即 `cancel()` 上游 LLM/工具 `context`，再以 `StepCancel` 落盘并发布 interrupted 流事件。测试注入阻塞 LLM，验证上游 context 被取消。 |
| AgentStateManager Redis 运行态 | `internal/platform/redis/agentstate` + `store.go` `mirrorState`/`LoadState` | key 对齐 Node：`agent_runtime_state:<op>`、`agent_runtime_meta:<op>`、`agent_runtime_interrupt:<op>`、`agent_runtime_queued_messages:<op>`（默认 2h TTL）；状态提交后镜像，Redis 缺失时从 PG 回源并回填，PG 为唯一真相。 |
| Operation/Intervention 真实执行、子用量 rollup | `store.go` `syncOperationRowTx`、`approvals.go` `PGApprovalTransport`/`InterventionPlan`、`executor.go` usage/billing、`app/intervention_service.go` + `api/*` hook | 审批/提问/选择落库真实 `agent_interventions`（sealed、batch/activity key、revision/review hash、deadline、allowed actions、与 Step 提交同事务）；`InterventionService.ResolveBatch`/`Cancel` 支持 resolution/cancel hook，将决策转换为 `human_approve_result`/`human_prompt_result`/`human_select_result` 下一步 job；`CommitStep` 把 `AgentState.Usage` 同步为 `agent_operations.total_cost/total_*_tokens/llm_calls/tool_calls/human_interventions/usage`（含工具/子 Agent usage rollup），`BillingTransport` 走 `CheckQuota`/`RecordUsage`。 |
| `StreamEnvelope`（`stream_id`/`seq_id`/`emitted_at`）写入 Redis Streams | `internal/platform/redis/agentstream` + `executor/streamsink.go` | 复用 `common.v1.StreamEnvelope`（不重复定义）：Lua 原子 `INCR` seq、构建 proto3 JSON envelope、`XADD` 一条 entry（`type/event/operation_id/step_index/data/envelope`），TTL 2h；`Replay(streamID, afterSeq, limit)` 按 seq 重放，`LastSeq` 查询；LLM chunk 通过 `stream_chunk` 事件实时写入。 |
| `ToolDispatcher` 消费 `Runtime.ToolRegistry()` | `executor/tools.go` `RegistryToolDispatcher` + `PartitionApprovalTools` | 使用 `integration.ToolRegistry.Execute`；工具名/action 解析、scope/权限/approval 映射；未知工具/非法参数/权限拒绝/工具错误映射为失败 `ToolExecutionResult` 交回状态机（不 fatal），上下文取消传播；需审批工具按 manifest `InterventionPolicy` 归入 `LLMResult.ApprovalTools`，审批后以 `Approved=true` 执行。 |
| 补齐 `HeteroOperationVerifier`/内部令牌认证装配 | `edge/authn/authenticate.go` + `edge/authn/store/operation_liveness.go` + `edge/assembly/config.go`/`runtime.go` | `Authenticator.Internal` 注入 `HeteroOperationVerifier`；新增 `AuthenticateOperationToken` 并在 `TransportTRPC`/`TransportRouteHandler` 识别 Bearer operation token（`Method=internal_operation`，校验 `X-Workspace-Id` 绑定）；`OperationLivenessStore` 以真实 PG 查询 `agent_operations`（仅 `running`）实现 `OperationLivenessPort`；`edge/assembly` 通过可选 `LOBE_INTERNAL_JWKS` 解析 RS256 JWKS 并装配，`Runtime.InternalVerifier()`/`OperationLiveness()` 暴露；`InterventionHandler` 的 resolution/cancel hook 由 assembly 透传。`JWKS_KEY`/`ENABLE_OIDC` 继续显式拒绝。 |
| 文档 | `internal/domain/agent/README.md`、`internal/domain/agent/executor/README.md`、`internal/edge/assembly/README.md`、`internal/edge/authn/README.md`、`internal/platform/redis/README.md`、`db/migrations/README.md` | 记录运行期、表结构、Redis keys/channels/StreamEnvelope、内部令牌装配与迁移表数（277 public + 2 hardy）。 |

## 3. 新增/变更数据库与契约

- 新增迁移 `db/migrations/00023_agent_runtime_execution.sql`（version 23）：
  `operation_leases`、`operation_runtime_states`、`operation_messages` 三张 public 表
  + 索引；`internal/platform/postgres/migrate` 测试同步断言 277 public + 2 hardy、
  goose 版本 1/2/20/21/22/23、legacy bridge 保留 1767 个既有关系 OID 且只额外
  增加 river/workflow/operation_* 关系。
- Proto 无变更（复用 `StreamEnvelope`），`make gen-check` 无生成物差异，
  `buf lint` / `buf breaking --against buf.baseline.bin` 通过。
- 既有 RPC 语义未变；`InterventionService` 仅在配置 hook 时在提交后调用续跑回调。

## 4. 测试覆盖（真实 PG + 真实 Redis + 本地 fake）

| 覆盖项 | 测试 |
| --- | --- |
| lease 抢占/过期/续约/fencing/回滚；PG+Redis 锁 | `internal/domain/agent/executor/lease_test.go`、`internal/platform/redis/agentlease/store_test.go`、`executor_test.go::TestStepExecutorAtomicCommitRollbackOnEnqueueFailure` |
| Step 流程、River worker 端到端、原子入队、usage rollup | `executor_test.go::TestStepExecutorFlowAtomicEnqueueUsageAndStreamEnvelope`、`TestStepExecutorRiverWorkerEndToEnd`、`TestStepExecutorSubAgentUsageRollup` |
| 挂起/审批 resolution 续跑（真实 `agent_interventions` + app service hook） | `TestStepExecutorWaitingHumanApprovalResolveAndContinue`、`TestStepExecutorWaitingPromptResolveAndContinue` |
| 挂起超时收割（human / device） | `TestStepExecutorWaitingHumanTimeoutHarvest`、`TestStepExecutorDeviceSuspendResumeAndTimeoutReaper` |
| Abort（写状态 + Redis Pub/Sub 取消上游 LLM context） | `TestStepExecutorAbortCancelsUpstreamAndPersistsInterrupted`、`internal/platform/redis/agentabort/store_test.go` |
| 状态恢复（PG ↔ Redis AgentStateManager） | `TestStepExecutorStateRecoveryFromRedisAndPG`、`internal/platform/redis/agentstate/store_test.go` |
| StreamEnvelope seq 递增/重放/错误 payload | `internal/platform/redis/agentstream/store_test.go`、flow 测试末尾 StreamEnvelope 断言 |
| ToolDispatcher 错误映射/取消/审批分区 | `executor/tools_test.go`、`TestStepExecutorToolErrorMappedBackToStateMachine`、`TestStepExecutorBillingDeniedMapsToErrorStep` |
| HeteroOperationVerifier / 内部令牌 / liveness / assembly | `internal/edge/authn/operation_auth_test.go`、`internal/edge/authn/store/operation_liveness_test.go`、`internal/edge/assembly/config_test.go`、`assembly_pg_test.go::TestRuntimeInternalOperationAuthAssembly` |
| 迁移链与表数 | `internal/platform/postgres/migrate` 全量测试（276→277 public 表、legacy bridge 保留关系、reject 用例） |

所有临时 PG 数据库前缀为 `lobe_native_*`，测试结束自动 DROP 并检查残留；
`lobechat_test_hl` 未被触碰。最终检查 `pg_database` 中 `lobe_native_%` 为 0 行、
`lobechat_test_hl` 保留。

## 5. 门禁原始输出

工作目录：`/home/hardy/Workspace/LobeHub/lobehub-native-l4a-step-executor-au`
PATH：`export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"`

### 5.1 指定测试门禁

```text
$ go test -p 1 -count=1 ./internal/domain/agent/... ./internal/platform/redis/... ./internal/edge/... ./cmd/...
ok   github.com/hardy-one/lobehub-native/internal/domain/agent/api            25.0s
ok   github.com/hardy-one/lobehub-native/internal/domain/agent/app             0.004s
ok   github.com/hardy-one/lobehub-native/internal/domain/agent/context         0.004s
ok   github.com/hardy-one/lobehub-native/internal/domain/agent/core            0.003s
ok   github.com/hardy-one/lobehub-native/internal/domain/agent/core/model      0.002s
ok   github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime    0.010s
ok   github.com/hardy-one/lobehub-native/internal/domain/agent/executor        3.355s
ok   github.com/hardy-one/lobehub-native/internal/domain/agent/store          30.3s
ok   github.com/hardy-one/lobehub-native/internal/platform/redis               0.216s
ok   github.com/hardy-one/lobehub-native/internal/platform/redis/agentabort    0.059s
ok   github.com/hardy-one/lobehub-native/internal/platform/redis/agentlease    0.110s
ok   github.com/hardy-one/lobehub-native/internal/platform/redis/agentstate    0.009s
ok   github.com/hardy-one/lobehub-native/internal/platform/redis/agentstream   0.007s
... (其余 38 个既有 redis domain 测试全部 ok)
ok   github.com/hardy-one/lobehub-native/internal/edge/app                     0.044s
ok   github.com/hardy-one/lobehub-native/internal/edge/assembly                3.190s
ok   github.com/hardy-one/lobehub-native/internal/edge/authn                   0.618s
ok   github.com/hardy-one/lobehub-native/internal/edge/authn/store             7.169s
ok   github.com/hardy-one/lobehub-native/internal/edge/middleware              0.008s
ok   github.com/hardy-one/lobehub-native/internal/edge/server                  0.057s
ok   github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui 0.310s
ok   github.com/hardy-one/lobehub-native/cmd/lobe-core                         7.313s
?    github.com/hardy-one/lobehub-native/cmd/lobe-gateway                       [no test files]
TEST_EXIT=0
```

原始输出保存：`/tmp/lobe839-test-final.log`。

### 5.2 go vet / golangci-lint / build / gen / proto

```text
$ go vet ./internal/domain/agent/... ./internal/platform/redis/... ./internal/edge/... ./cmd/...
VET_EXIT=0

$ golangci-lint run ./internal/domain/agent/... ./internal/platform/redis/... ./internal/edge/... ./cmd/...
0 issues.
LINT_EXIT=0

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

补充测试：

```text
$ go test -count=1 ./internal/platform/postgres/migrate
ok  github.com/hardy-one/lobehub-native/internal/platform/postgres/migrate  11.915s
MIGRATE_EXIT=0

$ go test -count=1 ./internal/platform/queue/... ./internal/workflow/...
ok  github.com/hardy-one/lobehub-native/internal/platform/queue  9.736s
ok  github.com/hardy-one/lobehub-native/internal/workflow        4.461s
QUEUE_EXIT=0
```

### 5.3 工作区与临时库检查

```text
$ git status --porcelain
（提交后为空）

$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1;
   SELECT datname FROM pg_database WHERE datname='lobechat_test_hl';"
lobechat_test_hl
```

`lobe_native_%` 残留 0；`lobechat_test_hl` 保留；未 push。

## 6. 未实现项与边界

- 不实现真实 LLM 网络调用、真实 provider 协议执行、真实 SubAgent 子运行、
  真实 ContextBuilder 知识/记忆检索、真实 Billing 计费存储；测试使用本地
  fake LLM/Context/SubAgent/Billing + 真实 PG/Redis + 真实 `ToolRegistry`。
  真实装配留给 L4A-4 / L5。
- `Runtime.ToolRegistry()` 仅包含 36 个 Tier 1 工具；Tier 2/3 的 device relay /
  runner 端口仍由 L4B-2 提供，未在本任务伪造。
- `waiting_device` 复用既有运行态 `waiting_for_client` 状态并记录
  `wait_kind=device`；未新增 proto/状态枚举（保持既有 RPC 兼容）。
- `PGApprovalTransport.Resolve/Expire` 只更新 `agent_interventions` 终态，
  不构造 `agent_intervention_resolutions` 快照；真实 resolution 快照仍由既有
  `AgentInterventionStore.ResolveBatch`（ConnectRPC）产生，并通过 hook 续跑。
- `Authenticator` 未接线 Browser Session/OIDC SQL adapter 与 `/oidc/*` 端点；
  `ENABLE_OIDC` / `JWKS_KEY` 继续显式拒绝。内部 operation token 使用独立可选
  环境变量 `LOBE_INTERNAL_JWKS`。
- 未实现 `lobe-gateway` Resumable EventBus / SSE 扇出 / 设备/机器人网关，
  仅提供 `StreamEnvelope` Redis Streams 生产端与 `abort` Pub/Sub 通道。
- `operation_messages` 为运行期 MessageStore 备份表；与既有 `messages` 表的
  领域消息镜像留待 L4A-4/L5 与 Conversation/AgentRuntime 真实消息写入接线。
