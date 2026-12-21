# agent/api — AgentService ConnectRPC

- `AgentHandler` 实现 `agentv1connect.AgentServiceHandler`（23 unary RPC）：
  - Agent（`agent_handler.go`）：`CreateAgent`、`GetAgent`、`ResolveAgentIdBySlug`、
    `ListAgents`、`CountAgents`、`UpdateAgent`、`UpdateAgentSlug`、
    `SetAgentVisibility`、`DeleteAgent`、`RestoreAgent`、`TransferAgent`、
    `TransferAgents`、`DuplicateAgent`、`DeleteAgents`、`PurgeAgent`、
    `PurgeAgents`、`EmptyAgentTrash`。
  - AgentAccount（`account_handler.go`）：`CreateAgentAccount`、`GetAgentAccount`、
    `ListAgentAccounts`、`UpdateAgentAccount`、`SetAgentAccountCredential`、
    `RevokeAgentAccount`。
- 构造 `NewAgentHandler(db, opts...)`，暴露 `Handler(opts...)` 与 `Mount(mux, opts...)`。
- Handler option：`WithClock(now func() time.Time)`、`WithSecretCipher(agent.SecretCipher)`。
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
- 缺口：未挂载到 `edge/server` / `edge/app`；未暴露 AgentAccount 的 provider
  provisioning、email/inbox RPC、凭证解密 RPC、runtime routing 查询。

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
