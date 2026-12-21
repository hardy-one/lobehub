# agent/app — 应用编排

- `actor.go`：`Actor{UserID, WorkspaceID}` 来自 `kernel.ActorContext`；
  `contextScope` 选择 personal/workspace，workspace 校验活跃成员并在写操作拒绝
  viewer。
- `errors.go`：`ErrorKind` + `mapStoreError`（store sentinel → app 错误，
  context canceled/deadline 原样传播，未知折叠为 `"internal error"`）。
- `agent_service.go`：`AgentService`（`WithClock` / `WithSecretCipher`）；
  Agent 创建（随机 `agt_` id / `xxx-xxxx-xxxx` slug、保留/平台 slug 剥离、
  workspace 策略默认值、长度与 visibility 校验）、读取、slug 解析、列表/计数
  （默认 limit 20 / max 100、offset 非负）、三态更新（粗粒度替换 JSON）、slug
  重命名结果（invalid/builtin/reserved/taken）、可见性切换（workspace only、
  创建者 only、builtin 拒绝、个人模式 InvalidArgument）、软删（builtin 拒绝、创建者或
  owner/admin）、恢复（trashed 权限校验）。
- `agent_lifecycle_service.go`：Agent 生命周期粗粒度编排：
  - `TransferAgent` / `TransferAgents`：批量 1–100、目标 scope 与源不同、目标
    workspace 需 active 非 viewer 成员；workspace 源仅创建者或 primary owner
    （非 private）可转移；传给 store `RejectForeignContent`（非 primary owner）
    以拒绝携带他人会话的转移；结果保留请求顺序。
  - `DuplicateAgent`：读取可见 live agent，生成新 `agt_` id/随机 slug，复制配置
    子集；workspace 清洗 agency config 并清 pin；验证复制标题长度。
  - `DeleteAgents`：批量校验 builtin 与 `CanDeleteAgent` 后原子进回收站；
    `PurgeAgent` / `PurgeAgents`：仅 trashed 可见行且需 `CanEditAgent`；
    `EmptyAgentTrash`：workspace 非 manager 仅清自己删除的根，owner/admin 清全部
    可见根。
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
