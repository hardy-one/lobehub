# agent/app — 应用编排

- `actor.go`：`Actor{UserID, WorkspaceID}` 来自 `kernel.ActorContext`；
  `contextScope` 选择 personal/workspace，workspace 校验活跃成员并在写操作拒绝
  viewer。
- `errors.go`：`ErrorKind` + `mapStoreError`（store sentinel → app 错误，
  context canceled/deadline 原样传播，未知折叠为 `"internal error"`）。
- `agent_service.go`：`AgentService`（`WithClock` / `WithSecretCipher` /
  `WithObjectDeleter`，后者透传到 `AgentStore` 的 purge 对象删除端口）；
  Agent 创建（随机 `agt_` id / `xxx-xxxx-xxxx` slug、保留/平台 slug 剥离、
  workspace 策略默认值、长度与 visibility 校验）、读取、slug 解析、列表/计数
  （默认 limit 20 / max 100、offset 非负）、三态更新（委托 `agent_update.go`：
  JSON 深度合并、`params_delete_keys` 删除、受保护字段拒绝、legacy graph 迁移、
  API binding 清洗、platform 锁定字段剥离）、slug
  重命名结果（invalid/builtin/reserved/taken）、可见性切换（workspace only、
  创建者 only、builtin 拒绝、个人模式 InvalidArgument；public/private 同步
  `resource_permissions`）、软删（builtin 拒绝、创建者或 owner/admin）、恢复
  （trashed 权限校验）；workspace 写入叠加 RBAC 能力上限（`agent:create/update/
  delete/fork`）。
- `agent_lifecycle_service.go`：Agent 生命周期粗粒度编排：
  - `TransferAgent` / `TransferAgents`：批量 1–100、目标 scope 与源不同、目标
    workspace 需 active 非 viewer 成员；workspace 源仅创建者或 primary owner
    （非 private）可转移；传给 store `RejectForeignContent`（非 primary owner）
    以拒绝携带他人会话的转移；结果保留请求顺序。
  - `DuplicateAgent`：读取可见 live agent，生成新 `agt_` id/随机 slug，复制配置
    子集；workspace 清洗 agency config 并清 pin；验证复制标题长度。
  - `DeleteAgents`：批量校验 builtin 与 `CanDeleteAgent` 后原子进回收站；
    `RestoreAgent` / `PurgeAgent` / `PurgeAgents`：仅 trashed 可见行，并按
    `trash_items.deleted_by_user_id` 守卫（workspace 非 manager 只能管理自己删除
    的根，owner/admin 管理可见 public 根，private 根由 visibility 作用域隔离；
    无 registry 的遗留根退回 creator-or-manager）；
    `EmptyAgentTrash`：workspace 非 manager 仅清自己删除的根，owner/admin 清全部
    可见根；purge 的 worktree cleanup 阻断与对象删除失败分别映射
    `FailedPrecondition`（`ErrAgentWorktreeCleanupPending` /
    `ErrAgentFileObjectCleanup`）。
- `account_service.go`：`AgentService` 的账号方法：创建（capabilities 必填、初始
  active、所属 agent 可见且可编辑）、读取/列表（分页、kind 校验、账户作用域）、
  更新（仅非密文字段、capabilities/metadata/settings 不可为空对象占位）、
  `SetAgentAccountCredential`（keyvault cipher 必填、credentials 非空字符串映射、
  hint 白名单、`rotatedAt` 按 UTC `2006-01-02T15:04:05.000Z` stamp、永不回传明文）、
  撤销（默认 purge、可保留密文、所属 agent 编辑权限）。
- `keyvault_cipher.go`：`KeyVaultCipher` 包装 `platform/crypto.KeyVaultsGateKeeper`
  （与 Node KeyVaultsEncrypt 字节兼容），`KeyVaultCipherFromEnv()` 读取
  `KEY_VAULTS_SECRET` / `KEY_VAULTS_FALLBACK_SECRET`。
- `ids.go`：`agt_` + 12 位 base36 agent id 与 3×4 位 slug 生成（crypto/rand 拒绝
  采样）。

验证：`go test -count=1 ./internal/domain/agent/app/...`（纯规则 + cipher round-trip +
error mapping，含新增 transfer/copy/trash/purge sentinel 映射）。


## 域 C 资源应用服务（LOBE-761）

- `resource_common.go`：`ResourceServiceOption` / `WithResourceClock`、
  limit 默认 20/最大 100/offset 校验、trim 辅助。
- `document_service.go`：`DocumentService`（创建/关联输入校验与 policy 归一化、
  先查可见 agent 区分 NotFound、Get/List/Update/Delete/Restore 作用域写权限与
  字段校验、更新三态映射）。
- `share_service.go`：`ShareService`（创建/管理要求 `CanEditAgent`；resolve
  by share_id/agent_id；visibility/config/slug 校验；grant/revoke/list；
  `CheckAccess` 的 owner/link/card_grant/card_denied/private 隐藏规则）。
- `label_service.go`：`LabelService`（label CRUD/校验/分页过滤；Set/Toggle 分配
  与 agent/label 错误消息映射；ListAssignments 分页；写入要求非 viewer）。
- 未添加额外单元测试文件，逻辑由 store/api 真实 PG 测试覆盖；`errors.go` 增加
  新 sentinel → AlreadyExists/NotFound/FailedPrecondition 映射。

## 域 D 配额与调度应用服务（LOBE-768）

- `quota_service.go`：`QuotaService`（复用 `ResourceServiceOption` /
  `WithResourceClock`）；personal/workspace `contextScope`（读需 active 成员、写
  拒绝 viewer）；window/snapshot/calibration/ledger 输入校验、分页默认 20/最大 100、
  ledger `occurred_at` 默认 clock、`mapQuotaError` 将引用缺失映射 NotFound、
  idempotent/conflict sentinel 映射 AlreadyExists；不调用模型、不扣费。
- `cron_job_service.go`：`CronJobService`；创建时生成 `cron_` + 12 位 base36 id，
  校验 cron pattern/timezone/content/max/execution_conditions；Get/List/Update/
  Pause/Resume/Delete 统一作用域与错误映射（agent/group 缺失 → NotFound、job 缺失
  → NotFound、耗尽 → FailedPrecondition）。
- `history_job_service.go`：`HistoryJobService`；创建时生成 `ahj_` id，source 固定
  为 actor scope，target user 必须是 caller（空默认 caller），target workspace 与
  source 不同时校验 active 非 viewer 成员，transfer 同 scope 拒绝；topic 缺失
  activity_at 补 clock；List 过滤 status/type 校验；状态/进度/优先/删除统一作用域。
- `ids.go` 新增 `generateCronJobID` / `generateHistoryJobID`；`errors.go` 新增
  quota window/ledger conflict、cron exhausted、history association conflict 与
  invalid state 映射。

## 域 E Operation / Intervention 应用服务（LOBE-775）

- `operation_service.go`：`OperationService` 复用 `ResourceServiceOption` /
  `contextScope`；创建/状态更新要求 workspace 非 viewer，读取允许活跃 viewer；
  list 统一默认 limit 20 / max 100 与 offset 非负；store 错误映射保留
  NotFound/PermissionDenied/AlreadyExists/FailedPrecondition/InvalidArgument。
- `intervention_service.go`：`InterventionService` 覆盖 batch 创建（deadline 必须
  晚于注入 clock）、Get/List、原子 ResolveBatch、Cancel、resolution Get/List；
  所有写操作要求非 viewer，所有读要求活跃成员，personal/workspace 由 actor 派生。
- `errors.go` 新增 operation/intervention 冲突和不可迁移状态映射：冲突 →
  AlreadyExists，非法状态/陈旧 version → FailedPrecondition。

## 域 F AgentEval 应用服务（LOBE-782）

- `eval_service_common.go`：`AgentEvalService` / `NewAgentEvalService`，复用
  `contextScope`、`ResourceServiceOption`/`WithResourceClock`、`normalizeResourceListLimit`
  （默认 20/最大 100）；`mapEvalStoreError` 将 eval ID/identifier/association 冲突
  映射 AlreadyExists，状态机/固定 dataset 映射 FailedPrecondition，其余复用
  store sentinel 映射与 context 透传。
- `eval_ids.go`：`evb_` / `ds_` / `exp_` / `run_` / `case_` + 12 位 base36 生成。
- `eval_service_benchmark.go`：benchmark/dataset CRUD、keyword/include_system
  列表、identifier/name/evalMode 校验、optional 引用归一化、dataset 详情附带
  活跃 test cases；写操作要求非 viewer。
- `eval_service_environment.go`：environment CRUD（config 必填、identifier 可选）
  与 test case 单条/批量创建（content 必填、environment/evalMode 校验、固定
  dataset 规则由 store 强制）、列表分页、三态更新。
- `eval_service_experiment.go`：experiment 创建（benchmark id 去重、至少一个、
  显式 id 幂等）、详情（benchmarks/datasets/runs）、列表分页、benchmark 替换/
  add/remove、删除 detach 或 delete-runs。
- `eval_service_run.go`：run 创建/更新/状态机（stale expected、重复状态幂等、
  running 时 started_at 单调推进）、结果查询、run-topic 创建/列表/更新/删除；
  所有读写先经 actor scope，禁止越权 dataset/agent/experiment/topic/case。
- `eval_service_memory.go`：memory 创建（run/attempt/layer/source/payload/
  1024 维 embedding 校验）、列表过滤分页、更新与删除；removed 过滤由 store 执行。
- `access.go`（LOBE-817）：复用 `identity.PermissionEvaluator`，读取
  `workspace_members` / primary owner / 全局 RBAC codes / `resource_permissions`
  general access 与 collaborator grant；`requireCapability` 提供 workspace RBAC
  能力上限。
- `agent_management_service.go`（LOBE-817）：`GetBuiltinAgent`（自动建行/legacy
  inbox 迁移/chatConfig 刷新/inbox 身份归一化）、`CreateAgentOnly`（group ACL +
  事务入群 + 默认权限）、`AddPlatformAgent`/`ListPlatformAgents`（可注入目录，
  默认空）、`UpdateAgentPinned`（public team pin 需 `agent:update:all`）、
  `RankAgents`、`GetAgentDeleteImpact`（delete/manage 权限判定 + creatorName）、
  `GetGroupMembershipImpact`、`QueryAgentsBoundToDevice`、
  `RequestAgentOwnershipTransfer` / `TransferAgentOwnership`（pending request +
  原子 handover，含 recipient/authority 重校验）。
- 未新增独立纯单测；逻辑由 core `eval_test.go`、store 与 api 真实 PG 测试覆盖。
