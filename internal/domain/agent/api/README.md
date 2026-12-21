# agent/api — AgentService ConnectRPC

- `AgentHandler` 实现 `agentv1connect.AgentServiceHandler`（33 unary RPC）：
  - Agent（`agent_handler.go`）：`CreateAgent`、`GetAgent`、`ResolveAgentIdBySlug`、
    `ListAgents`、`CountAgents`、`UpdateAgent`、`UpdateAgentSlug`、
    `SetAgentVisibility`、`DeleteAgent`、`RestoreAgent`、`TransferAgent`、
    `TransferAgents`、`DuplicateAgent`、`DeleteAgents`、`PurgeAgent`、
    `PurgeAgents`、`EmptyAgentTrash`、`GetBuiltinAgent`、`CreateAgentOnly`、
    `AddPlatformAgent`、`ListPlatformAgents`、`UpdateAgentPinned`、`RankAgents`、
    `GetAgentDeleteImpact`、`GetGroupMembershipImpact`、
    `QueryAgentsBoundToDevice`、`TransferAgentOwnership`。
  - AgentAccount（`account_handler.go`）：`CreateAgentAccount`、`GetAgentAccount`、
    `ListAgentAccounts`、`UpdateAgentAccount`、`SetAgentAccountCredential`、
    `RevokeAgentAccount`。
- 构造 `NewAgentHandler(db, opts...)`，暴露 `Handler(opts...)` 与 `Mount(mux, opts...)`。
- Handler option：`WithClock(now func() time.Time)`、`WithSecretCipher(agent.SecretCipher)`、
  `WithObjectDeleter(store.FileObjectDeleter)`（purge 释放存储对象；缺省 DB-only）、
  `WithPlatformAgentCatalog(app.PlatformAgentCatalog)`（默认空目录）。
- `support.go`：`resolveActor` 仅接受 `kernel.ActorContext`；缺失/无 user id/非法主体类型/
  anonymous → `Unauthenticated("authentication required")`；请求消息从不携带 caller
  user id。三态 wrapper 映射、Struct/Value 与时间戳映射。
- `errors.go`：app ErrorKind → Connect code（BadRequest→InvalidArgument、
  Unauthenticated→Unauthenticated、Forbidden→PermissionDenied、NotFound→NotFound、
  Conflict→AlreadyExists、FailedPrecondition→FailedPrecondition、Unavailable→Unavailable、
  Internal/未知→Internal + `"internal error"`；Canceled/DeadlineExceeded 保留）。
- `mapping.go`：Agent 全列映射（可选列用 proto3 optional、JSON 列用
  `google.protobuf.Value`、opening_questions/tags repeated、时间戳、软删字段）；
  AgentAccount 安全投影映射（credentials 列永不存在，只输出 `has_credential` 与
  `credential_hint`；capabilities 映射四个布尔键，login/sign optional；metadata/settings
  为 Struct）；credentials 输入只接受 Struct 的字符串值，非字符串返回
  `InvalidArgument("credentials values must be strings")`；hint 请求忽略调用方
  `rotatedAt`。
- `enums.go`：AgentVisibility（legacy `owner` 读作 PRIVATE）、AgentAccountKind
  （UNSPECIFIED→空表示 list 不过滤，PHONE 可读不可建）、AgentAccountStatus、
  slug 更新原因 enum 映射。
- 新生命周期映射：`TransferAgent`/`TransferAgents` 返回 `TransferredAgent`
  （agent_id/slug/agent）；`DuplicateAgent` 返回新 agent_id + 行；
  `DeleteAgents` 返回每个 `deleted_at`；`PurgeAgent(s)` 返回删除 id；
  `EmptyAgentTrash` 返回 id 列表与 purged 计数；空白 `target_workspace_id` 归一化为
  personal scope，`target_visibility` UNSPECIFIED 保留源可见性。
- 挂载：全部 agent 服务已由 `internal/edge/assembly/runtime.go` 装配到
  `edge/server` / `cmd/lobe-core`（agent 域 10/10 服务）；统一回收站
  list/count/restore-by-id/purge 由
  `conversation.TrashService` 暴露并经 `agent/wiring/trash_port.go` 接入 agent
  类型。`RestoreAgent` / `PurgeAgent` / `PurgeAgents` 应用
  `deleted_by_user_id` 守卫（workspace 非 manager 成员仅管理自己删除的根，
  owner/admin 管理可见 public 根）。
- 缺口：未暴露 AgentAccount 的 provider provisioning、email/inbox RPC、凭证解密
  RPC、runtime routing 查询；agent 管理收尾 RPC（见下）已补齐，但编辑锁、知识库/
  文件挂载、plugin mode、async transfer job、marketplace/fork 查询、session
  resolve/default config 合成与设备目标 override 合成仍未暴露。

### 域 G Agent 管理收尾（LOBE-817）

- `UpdateAgent` 新增 `params_delete_keys` 与 `replace_working_dir_device_ids`，
  服务端实现深度合并、params 删除、受保护字段拒绝、API binding 清洗、inbox 清理、
  legacy chatConfig graph 迁移与 platform 定义锁定字段剥离。
- 新 RPC：`GetBuiltinAgent`（found + row，自动建行/legacy inbox 迁移）、
  `CreateAgentOnly`（group_id + config，事务创建 + 入群 + 默认权限）、
  `AddPlatformAgent`（agent_id + created）、`ListPlatformAgents`（catalog 卡片）、
  `UpdateAgentPinned`、`RankAgents`（optional limit）、`GetAgentDeleteImpact`、
  `GetGroupMembershipImpact`（blocked/leaving + groupVisible）、
  `QueryAgentsBoundToDevice`（extra_agent_ids）、`TransferAgentOwnership`
  （request_id → 交接后的 Agent）。
- `TransferAgent` 兼容扩展：`target_member_id` 发起 pending handover，响应
  `request_id` / `request_status`；不传时保持既有跨 scope transfer 行为。
- 测试矩阵补充：`agent_management_handler_test.go` / `agent_management_flow_test.go`
  （真实 PG + httptest/h2c）覆盖新 RPC 的 missing actor/anonymous/nil DB、UpdateAgent
  合并/删除/迁移/保护/清洗、pinned 权限、builtin 自动建行与 legacy inbox、group-only
  创建与 ACL/回滚、platform 目录注入与幂等、rank、delete/group impact、bound-to-device
  作用域、ownership pending request / accept / stale / expired / share guard /
  primary owner 重校验，以及 visibility 与 resource_permissions 同步。

## 测试矩阵（真实 PG + httptest/h2c）

- `agent_handler_test.go`：
  - 23 个 RPC 的 missing actor / anonymous / nil DB 通用错误；
  - personal 创建（全字段、默认 public、保留/平台 slug 剥离、slug 冲突、长度/JSON/
    visibility 校验）、读取、跨用户 NotFound、slug 解析、列表 keyword/tag/inbox/
    virtual/分页/总数、计数、更新（清空 nullable、替换 JSON、空 patch/长度校验）、
    slug 重命名（invalid/reserved/taken/success/builtin）、builtin 删除保护、个人
    可见性拒绝、软删/恢复/重复恢复、显式 private；
  - workspace 非成员拒绝、viewer 写拒绝但可读、private/public 可见性、agency
    默认策略、成员/管理员编辑权限、creator-only 可见性、builtin 保护、owner/admin
    删除、恢复权限与跨 workspace 隔离、同 slug 跨 workspace 独立、成员不能为他人
    public agent 建账号。
- `agent_lifecycle_handler_test.go`（真实 PG + httptest/h2c）：
  - personal 完整复制（复制字段/默认清空/自定义标题/长度校验/跨用户 NotFound）、
    personal→workspace transfer（slug 冲突、team pin/session group 清理、public
    permission 写入、跨 workspace 拒绝、同 scope InvalidArgument、无效 visibility）、
    personal 回迁与 source permission 清理、批量 transfer 顺序/原子失败、批量
    delete / 逐项 purge / batch purge / 空回收站；
  - workspace duplicate（member 可 fork 他人 public agent、viewer 拒绝、跨 workspace
    NotFound、agency device 按目标 owner 清洗并 downgrade fixed、team pin 清空）、
    transfer 越权与 primary owner 例外、foreign-content 拒绝、share
    FailedPrecondition、pending copy conflict、batch delete 权限与原子性、
    member vs owner EmptyAgentTrash 作用域、purge 越权拒绝。
- `agent_rehome_api_test.go`（真实 PG + httptest/h2c）：`deleted_by_user_id` 守卫
  （admin 删除 vs 自删、请求 NotFound、EmptyAgentTrash 分侧）；RPC 路径的跨 scope
  transfer / same-workspace handover 跨域行迁移；`WithObjectDeleter` 成功/失败回滚
  （FailedPrecondition）与重试。
- `account_handler_test.go`：
  - personal 创建/校验（capabilities/kind/PROVIDER/identifier/displayName/scope）、
    列表过滤与分页、跨用户隔离、更新/清空/非法更新、credential 加密写入（响应不
    泄漏明文、DB 密文可解密、hint rotatedAt、空/非字符串 credentials 拒绝、无
    cipher FailedPrecondition 但读/元数据更新可用）、撤销保留与默认 purge、live_only
    过滤、唯一冲突与撤销后 routing-key 复用；
  - workspace 可见性/权限（public agent 账号可读、private agent 账号隐藏、
    outsider 拒绝、viewer 拒绝写、member 对他人账号拒绝写、admin/owner 允许、
    跨 workspace NotFound、trash agent 后账号隐藏/恢复后可见）。
- `main_test.go` 通过 `internal/pgtest` 创建并清理 `lobe_native_agent_api_*` 临时库。


## 域 C 资源 Handler（LOBE-761）

- `document_handler.go`：`DocumentHandler` 实现 `AgentDocumentService`（6 RPC），
  `NewDocumentHandler(db, opts...)`、`Handler`/`Mount`；请求映射 `AgentDocument`
  （含联表 documents 元数据、时间戳、JSON、可选 wrapper）；`ResourceNullableString`/
  `ResourceNullableValue` 三态 patch 映射与对象类型校验。
- `share_handler.go`：`ShareHandler` 实现 `AgentShareService`（9 RPC），
  share config Struct、grant source Struct、access 判定结果（owner/link/card_grant/
  card_denied；私有对非 owner 返回 NotFound）。
- `label_handler.go`：`LabelHandler` 实现 `AgentLabelService`（8 RPC），
  label/assignment 映射与 name 清空校验。
- `resources_mapping.go`：三态 wrapper 映射、resource record → proto 映射。

测试矩阵（真实 PG + httptest/h2c，`document_handler_test.go`、
`share_handler_test.go`、`label_handler_test.go`）：

- Document：personal 新建/关联幂等/全字段映射/默认值/时间戳、列表演示
  keyword/source_type/template/policy/分页/total、更新清空/JSON/校验/跨用户
  NotFound、软删/deleted_only/include_deleted/restore、backing documents 行保留；
  workspace owner/member 可写可见 public agent、viewer 只读/写拒绝、非成员拒绝、
  他人 private agent 隐藏、跨 workspace/跨 scope NotFound；missing/anonymous/
  nil DB 错误映射。
- Share：创建幂等/默认 config/slug 种子/全局 slug 冲突/保留词与格式校验、config
  合并剥离 slug、visibility 切换、grant/重复 grant/revoke/恢复/分页/未知用户
  FK→NotFound、share 删除级联 grants；access owner/link/card_grant/card_denied/
  private 隐藏/slug_or_id、agent 软删隐藏；workspace member 仅视 agent 创建者/
  admin 可管理，viewer/非成员 PermissionDenied，跨 workspace NotFound。
- Label：CRUD/颜色与空白校验/重复名称与 unarchive 冲突/archived 名称复用/
  query/archived/分页/total/usage_count/删除级联 assignment；Set 整体替换、
  Toggle 增量、未知/跨 scope label 回滚、archived 新分配过滤与既有保留、
  Toggle archived→FailedPrecondition、虚拟 agent 拒绝/inbox 允许、跨用户窗口；
  workspace 共享标签、viewer/非成员拒绝、member 可标注可见 public agent、
  private agent 隐藏与 usage_count 可见性差异、assignment 隔离与 agent 删除级联；
  missing/anonymous/nil DB 错误映射。

## 域 D 配额与调度 Handler（LOBE-768）

- `quota_handler.go`：`QuotaHandler` 实现 `AgentQuotaService`（11 RPC）：
  window upsert/list、snapshot create/list/latest、calibration create/latest/list、
  ledger create/list、usage summary；映射 `QuotaWindow`、`QuotaSnapshot`、
  `QuotaCalibration`、`QuotaUsageLedger` 与 `google.protobuf.Value`/`Struct`、
  可选时间戳/数值；`GetLatestQuotaCalibration` 用 `found` 区分无校准。
- `cron_job_handler.go`：`CronJobHandler` 实现 `AgentCronJobService`（7 RPC）：
  CRUD、列表过滤/分页、Pause/Resume（含 `reset_executions` / `max_executions`）、
  软删响应；`QuotaNullableString`/`QuotaNullableInt32`/`QuotaNullableValue`
  三态 wrapper，execution_conditions 强制 JSON 对象。
- `history_job_handler.go`：`HistoryJobHandler` 实现 `AgentHistoryJobService`（6 RPC）：
  创建（含 topic activity_at 缺失时由 app 补 now）、读取/列表（附 agents/groups/topics
  junction）、状态/进度更新、topic 优先、删除；source user/workspace 一律来自
  `kernel.ActorContext`，target workspace 由请求指定并交 app 校验成员权限。
- `agent_quota_support_test.go`：三种服务共用的 httptest/h2c 客户端装配。

测试矩阵（真实 PG + httptest/h2c）：

- `quota_handler_test.go`：personal upsert（peak 单调/最早 429）、window 过滤与分页、
  snapshot 时间序列/latest bucket、calibration latest/列表、ledger 幂等（同 scope
  created=false、跨 scope AlreadyExists）、越权链接写 NULL、summary 聚合、跨用户/
  跨 workspace/private account 隐藏、viewer 读写权限、非成员拒绝、无效参数及
  missing/anonymous/nil DB 映射。
- `cron_job_handler_test.go`：personal CRUD、cron/timezone/conditions 校验、
  更新重置 last_executed_at / remaining_executions、Pause/Resume 与耗尽
  FailedPrecondition、reset 恢复、软删幂等、跨用户 NotFound；workspace public/
  private agent 可见性、viewer 只读、非成员拒绝、跨 workspace/跨 group 拒绝、
  missing/anonymous/nil DB 映射。
- `history_job_handler_test.go`：personal→workspace copy（agent/group/session/topic
  关联与 topic 优先级排序）、personal copy、workspace→workspace transfer、
  同 scope transfer FailedPrecondition、目标 workspace 成员/非成员/viewer 校验、
  private target 隐藏、Get/List 过滤与分页、状态机 pending→completed/进度单调/
  不可回退、topic 优先、删除级联、无效 payload/状态/topic 与 missing/anonymous/
  nil DB 映射。

## 域 E Operation / Intervention Handler（LOBE-775）

- `operation_handler.go` / `operation_mapping.go`：`OperationHandler` 实现
  `OperationService` 4 RPC；全列 `AgentOperation` 映射、optional enum/status/
  completion reason、timestamp/Struct/Value，全部请求转换在调用 app 前拒绝
  absent/unspecified 必填值；`WithClock` 注入 app 持久化时钟。
- `intervention_handler.go` / `intervention_mapping.go`：`InterventionHandler`
  实现 `InterventionService` 7 RPC；batch/单条、resolution 全列映射、
  `GetIntervention` 附带关联 resolution、owner/actor/source/scope/action 与
  expected maps 映射；request id/id 查询二选一校验。
- 测试装配 `agent_operation_support_test.go` 使用 h2c `httptest` 同进程真实 PG：
  - `agent_operation_handler_test.go`：Create/Get/List/UpdateStatus、全字段与
    optional 映射、幂等/冲突/终态不可回退、过滤分页/filter 校验、跨用户 NotFound、
    anonymous/nil DB 错误映射。
  - `agent_intervention_handler_test.go`：batch 创建幂等/冲突、deadline 校验、
    查询/过滤/分页、原子 resolution、resolution 查询与关联、request 重放/复用
    冲突、stale version、remaining resolve、cancel 幂等/非法状态、action 与
    expected maps 校验。
  - `agent_operation_workspace_handler_test.go`：workspace 成员/public agent 可读、
    viewer 只读、非成员 PermissionDenied、private/no-agent op 隐藏、跨 workspace
    NotFound、成员解析 resolution 时 owner/actor 分离、成员写状态与 viewer 写拒绝。

## 域 F AgentEval Handler（LOBE-782）

- `eval_handler.go`：`AgentEvalHandler` 实现 `AgentEvalService` 43 个 unary RPC；
  `NewAgentEvalHandler(db, opts...)`、`Handler`/`Mount`，`WithClock` 注入 app 时钟。
- `eval_benchmark_handler.go` / `eval_environment_handler.go` /
  `eval_experiment_handler.go` / `eval_run_handler.go` / `eval_memory_handler.go`：
  benchmark/dataset/environment CRUD 与分页、experiment 创建/关联/解绑、run
  创建/更新/状态机/结果查询、test case 单条/批量、run-topic 状态与结果、
  memory CRUD/过滤/软移除视图。
- `eval_mapping.go`：全列 schema record → proto mapper；run/run-topic 状态与
  memory layer/source enum 双向映射；`EvalNullable*` 三态 wrapper；JSON
  `google.protobuf.Value`（含 tags 数组与 1024 维 embedding）和 timestamp 映射。
- `eval_request_helpers.go`：必填/可选 enum、JSON object/string-list 校验、
  include_system 默认值，避免请求携带 user_id/workspace_id。

测试矩阵（真实 PG + httptest/h2c）：

- `eval_benchmark_handler_test.go`：benchmark/dataset/environment/test-case CRUD、
  全字段与清空 patch、list keyword/include_system/include_retired/分页、唯一冲突、
  system 只读、无权限/NotFound/InvalidArgument/AlreadyExists、environment 删除
  置空 test case 引用、dataset/benchmark 删除。
- `eval_run_memory_handler_test.go`：experiment 创建幂等/跨 scope ID 冲突/关联/
  解绑/列表分页；run 创建幂等与参数冲突、跨用户隔离、状态机（含非法迁移、
  stale expected、terminal→pending 重开、idempotent）、结果查询、run-topic
  关联/重复冲突/重判与非法回退；memory 1024 维向量/标签/payload/过滤/移除/
  更新/删除；experiment delete-runs 守卫与级联、dataset/run 删除级联、空结果。
- `eval_workspace_handler_test.go`：workspace scope 读写、个人/workspace identifier
  独立、viewer 读允许/写 PermissionDenied、非成员 PermissionDenied、跨 scope
  NotFound/空列表、workspace run/run-topic/memory 关联。
- `eval_support_test.go`：共用 h2c 客户端、thread fixture 与 JSON 断言辅助。
