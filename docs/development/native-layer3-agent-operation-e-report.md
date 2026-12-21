# L3 agent 域 E：Operation / Intervention / Resolution 交付报告

## 基线与工作区

- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`，分支
  `refactor/native-backend`，启动 SHA
  `0b1bc558697ff14dd6e3df2fa148ee77d905a29c`。
- 冻结产品基线：`/home/hardy/Workspace/LobeHub/lobehub`，`5270b46b30a`。
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-agent-operation-e`。
- 本任务分支：`refactor/native-layer3-agent-operation-e`。
- 实现 commit：`67bd2e519f27c8a135991098c17098ed3cd3609c`
  （`✨ feat(agent): add operation and intervention persistence APIs`）。

## 交付内容

- `proto/lobehub/v1/agent/agent_operation.proto` 新增两个独立服务，共 11 个
  unary RPC，不修改既有 `AgentService`、`AgentQuotaService` 或资源服务 proto：
  - `OperationService`：`CreateOperation`、`GetOperation`、`ListOperations`、
    `UpdateOperationStatus`。
  - `InterventionService`：`CreateInterventionBatch`、`GetIntervention`、
    `ListInterventions`、`ResolveInterventionBatch`、`CancelIntervention`、
    `GetInterventionResolution`、`ListInterventionResolutions`。
- 生成物：`gen/go`（含 `agentv1connect`）、`gen/ts`、`gen/rust`。
- 纯规则：`core/operation.go` 定义 operation 状态机、intervention source/kind/
  surface/eligibility/approval mode/status、hash/JSON/action 与 sealed batch 校验。
- PostgreSQL store：
  - `store/agent_operation_store.go` + `agent_operation_validation.go`：
    `public.agent_operations` 全列 CRUD/状态/过滤/分页。
  - `store/agent_intervention_store.go` + `agent_intervention_types.go` +
    `agent_intervention_validation.go` + `agent_intervention_scan.go`：
    `public.agent_interventions` sealed batch、查询、列表、取消。
  - `store/agent_intervention_resolution_store.go`：
    `public.agent_intervention_resolutions` 原子解决、幂等重放、resolution 关联、
    查询与列表。
- 应用编排：`app/operation_service.go`、`app/intervention_service.go`；复用
  `contextScope`、分页默认 20/最大 100 与 `mapStoreError`。
- ConnectRPC：`api/operation_handler.go`、`api/operation_mapping.go`、
  `api/intervention_handler.go`、`api/intervention_mapping.go`。
- 真实 PG 测试：`store/agent_operation_store_test.go`、
  `store/agent_intervention_store_test.go`、`api/agent_operation_handler_test.go`、
  `api/agent_intervention_handler_test.go`、
  `api/agent_operation_workspace_handler_test.go`，共用 h2c `httptest` 与
  `internal/pgtest` 临时库。

## 基线映射

| 基线 | 新实现 |
| --- | --- |
| `packages/database/src/schemas/agentOperations.ts`、`agentIntervention.ts` | 冻结列全量映射到 proto record 与 Go record；`user_id`/`workspace_id` 由 `kernel.ActorContext` 与所属 operation 派生，请求不携带身份 |
| `packages/database/src/models/agentOperation.ts:179-390`（`recordStart`、`recordCompletion`、幂等/冲突） | `AgentOperationStore.Create`、`UpdateStatus`：显式 id 幂等、空 id 生成、idle→running、状态机、终态重放、stale expected status 与汇总字段 patch |
| `packages/database/src/models/agentOperation.ts` 的 `findById` / ownership | `AgentOperationStore.Get` + `operationScopeCondition`：personal `user_id + NULL workspace`；workspace 允许 creator 或同 workspace 可用 live agent |
| `packages/database/src/models/agentIntervention/creation.ts`、`types.ts` | `CreateBatch`、core sealed batch 校验、runtime `waiting_for_human` gate、batch identity 幂等/冲突与唯一约束映射 |
| `packages/database/src/models/agentIntervention/lookup.ts`、`repositories/agentIntervention/claim.ts` | `Get`/`List` 经 operation scope；`ResolveBatch` 单事务校验 sealed snapshot/expected versions/hashes/scope/allowed actions，插入 resolution 并关联/resolve 目标项 |
| `packages/database/src/models/agentIntervention/lookup.ts` 的 `markBatchTerminal` | `Cancel`：pending→cancelled、乐观 version、重复取消幂等、其他状态 FailedPrecondition |
| `packages/database/src/routers/lambda/aiAgent/intervention.ts`、`_schema/agentIntervention.ts`、`_helpers/agentInterventionError.ts` | ConnectRPC enum/optional/Struct/Value 映射与 InvalidArgument/NotFound/PermissionDenied/AlreadyExists/FailedPrecondition/Unauthenticated/Internal 映射 |
| `public.agent_operations` FK `ON DELETE CASCADE` → interventions → resolutions | 真实 PG 测试直接删除 operation，断言 interventions 与 resolutions 计数均为 0 |

## 作用域、归属与兼容策略

- 仅从 `kernel.ActorContext` 取 caller 与 workspace；匿名/缺失/非法主体一律
  `Unauthenticated`。
- operation 读取：personal 为 `user_id=caller AND workspace_id IS NULL`；
  workspace 为同 workspace 且 creator 本人或关联 agent 对该 caller 可见
  （public、本人 private/owner、未软删）。跨 user/workspace 返回 NotFound。
- workspace 写操作要求活跃非 viewer 成员；viewer 可读不可建/改/解决/取消；
  非成员 PermissionDenied。
- intervention/resolution 的 `user_id` 固定为 operation owner；resolution
  `actor_id` 固定为当前 caller，支持 workspace 协作解析。
- 创建 operation 时校验 agent/topic/thread/task/chat-group/parent-operation 均在
  当前可见 scope；创建 intervention 时操作必须可见且 runtime batch 的 operation
  必须处于 `waiting_for_human`。
- 重复 terminal operation 更新、重复 batch 创建、重复 resolution request 重放、
  重复 cancel 均幂等；同 id/request id 不同 payload 返回 AlreadyExists。
- stale `expected_status`、terminal→live、超过 expected version、已解决/非 pending
  目标、过期 deadline 返回 FailedPrecondition；格式、未知枚举、hash/action/
  batch invariant 错误返回 InvalidArgument。

## 与 Node 基线的差异与缺口

- **运行执行不在范围**：未实现 AgentRuntime 操作执行、tool/message/plugin 写入、
  user-settings allow-list/remember effects、argument edits、事件流/SSE、自动干预
  决策、通知推送、Eval/Signal、`edge`/`cmd/lobe-core` 装配。
- Resolution 采用原子持久化语义：一次 `ResolveInterventionBatch` 写入 resolution
  （`completed`）并同步将目标项置 `resolved`/`cancelled`；不实现 Node outbox 的
  `resolving→published→acknowledged/completed` 异步阶段、producer ACK、rollback
  或 continuation dispatch。`submit_custom` 仅持久化 action 与
  `custom_execution_state=pending`，不执行外部副作用。
- 不实现自动 timeout/reaper、`session_ended` 扫描、supersession、server-default
  relay、abandonment、stale redrive、child usage rollup 等运行辅助；过期 deadline
  在解决时拒绝。
- 未暴露 operation 硬删 RPC，保留审计记录；FK 级联只在 store/PG 层验证。
- `verify_status` / `verify_plan` / `verify_plan_confirmed_at` 按冻结 schema 保留
  读写，但基线已标 deprecated。
- 未接入细粒度 resource permission/RBAC；scope 使用已验证 actor + agent 可见性 +
  workspace 角色粗粒度规则。

## 验证命令与原始输出

每条日志同时保存在本轮 Acceptance 的 `assets/` 中。

```text
$ go test -p 1 -count=1 ./internal/domain/agent/...
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	40.175s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	20.253s
EXIT=0
```

```text
$ go vet ./...
EXIT=0
```

```text
$ golangci-lint run ./internal/domain/agent/...
0 issues.
EXIT=0
```

```text
$ go build ./...
EXIT=0

$ CGO_ENABLED=0 go build ./...
EXIT=0
```

```text
$ make gen-check
cd proto && buf generate
sqlc generate
EXIT=0
```

```text
$ git status --short
# empty
HEAD=67bd2e519f27c8a135991098c17098ed3cd3609c
BRANCH=refactor/native-layer3-agent-operation-e
```

```text
$ docker exec lobe-postgres psql -U postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_agent_%' ORDER BY datname"
# no rows
EXIT=0
```

真实 PG 测试由 `pgtest.Run` 创建 `lobe_native_agent_store_*` /
`lobe_native_agent_api_*` 临时库，退出时 `DROP DATABASE ... WITH (FORCE)` 并检查
本次前缀无残留；未触碰 `lobechat_test_hl`。
