# integration/store — Device / Connector / InboundWebhook 持久化

## 实现范围

- `device_store.go`：`public.devices`
  - `RegisterPersonal`：`(user_id, device_id) WHERE workspace_id IS NULL` upsert；
    仅刷新 machine-reported 字段、`last_seen_at`，metadata 以
    `coalesce(metadata,'{}') || excluded` 合并；用户自有字段与 `first_seen_at`
    保留；命中 `managed-cloud-device` 时返回 `ErrManagedDeviceConflict`。
  - `RegisterWorkspace`：`(workspace_id, device_id)` upsert；先检查跨成员 private
    冲突（`ErrPrivateDeviceConflict`），保留首个注册者与已存 visibility（显式
    `public` 可发布），metadata 合并，managed 设备不可覆盖。
  - `ListPersonal` / `GetPersonal` / `UpdatePersonal` / `DeletePersonal`；
    `ListWorkspace` / `GetWorkspace` / `UpdateWorkspace` /
    `SetWorkspaceVisibility` / `DeleteWorkspace`（visibility-aware：public +
    自己的 private）。
- `device_exec_grant_store.go`：`public.device_exec_grants`
  - 全部操作按 `workspace_id` 作用域；`Grant` 在事务内先撤销同设备同 grantee
    的活跃 grant 再插入新行；`Revoke` 仅 stamp `revoked_at/revoked_by`；
    `FindActive` / `ListActive` 过滤 `revoked_at IS NULL AND (expires_at IS NULL OR
    expires_at > now)`；`Touch` 更新 `last_used_at`；
    `ListActiveWithContext` join `devices` + `users` 返回设备与成员展示上下文
    （设备离开 workspace 时自动丢弃）。
- `connector_store.go`：`public.user_connectors` 的 base 行（`agent_id IS NULL`）
  - personal：`user_id = caller AND workspace_id IS NULL`；
  - workspace：`workspace_id = ws` 且 visibility-aware（public + 自己的
    private）；
  - 投影使用 `(credentials IS NOT NULL) AS has_credentials`，不选择密文列；
    `GetCredentialsCiphertext` 是唯一显式读取入口，供未来运行期/回调使用。
- `inbound_webhook_store.go`：`public.inbound_webhooks`
  - personal：`user_id = caller AND workspace_id IS NULL`；workspace：
    `workspace_id = ws`；
  - `Create` / `Query` / `FindByID` / `Update` / `Delete` / `RotateSecret` /
    `GetSecretCiphertext`；投影使用
    `(secret IS NOT NULL AND secret <> '') AS has_secret`，不选择 secret 列；
  - 创建/更新引用前校验 agent / topic / connector 位于调用者作用域（personal
    或 workspace + visibility），不满足返回 `ErrReferenceViolation`；
  - `Query` 默认仅返回 `active/error/terminated/paused`，`IncludeHidden` 可包含
    `pending/deleting`；`RotateSecret` 排除 `status = 'deleting'`。
- `db.go`：`Optional` 三态 patch、`MembershipStore.ActiveRole` /
  `IsActiveMember`（读取活跃 `workspace_members`）、JSON/时间/字符串辅助函数。

## 与基线的映射

| Store 方法 | 基线模型 / 路由 |
| --- | --- |
| `DeviceStore.RegisterPersonal` | `DeviceModel.register` |
| `DeviceStore.RegisterWorkspace` | `DeviceModel.registerWorkspaceDevice` + `assertNoCrossUserPrivateConflict` |
| `DeviceStore.ListWorkspace` / `GetWorkspace` | `DeviceModel.queryWorkspaceDevices` / `findWorkspaceDeviceById` |
| `DeviceStore.SetWorkspaceVisibility` | `DeviceModel.setWorkspaceDeviceVisibility` |
| `DeviceExecGrantStore.Grant` / `Revoke` / `FindActive` / `ListActive` / `Touch` | `DeviceExecGrantModel` 同名方法 |
| `DeviceExecGrantStore.ListActiveWithContext` | `DeviceExecGrantModel.listActiveWithContext` |
| `ConnectorStore.Create` / `GetByID` / `List` / `Update` / `UpdateStatus` / `Delete` | `ConnectorModel` base scope（`ownership` / `baseScope`，无 `agentId`） |
| `InboundWebhookStore.Create` / `Query` / `FindByID` / `Update` / `Delete` / `RotateSecret` | `InboundWebhookModel` 同名方法 |

## 错误映射

- `23505` / `23P01` → `ErrConflict`（`devices_*` → `ErrDeviceConflict`；
  `user_connectors_pkey` → `ErrConnectorConflict`；
  `inbound_webhooks_user_kind_dedupe_unique` → `ErrWebhookDedupeConflict`）。
- `23503` → `ErrReferenceViolation`。
- `23502` / `23514` / `22001` / `22003` / `22P02` / `22007` / `22008` / `22012`
  → `ErrInvalidInput`。
- 作用域查询无行 → `ErrNotFound`；workspace 专属操作缺少 workspace →
  `ErrScopeMismatch`；无活跃成员 → `ErrNotMember`。
- `Error.Error()` 仅包含操作、分类、SQLSTATE 与 constraint 名，不包含 SQL 文本、
  绑定值或驱动消息。

## 测试矩阵（真实 PG）

- `device_store_test.go`：personal upsert/合并/保留用户字段、跨用户隔离、
  workspace upsert/visibility/跨成员 private 冲突、managed 冲突、workspace 隔离、
  personal/workspace 同 deviceId 共存、删除与 not found、scope/nil DB。
- `device_exec_grant_store_test.go`：授权/重授权撤销旧行、过期判定、撤销幂等、
  `Touch`、`ListActiveWithContext` 设备/用户上下文、workspace 隔离、引用失败、
  设备离开 workspace 后上下文列表丢弃。
- `connector_store_test.go`：personal 生命周期、密文 round-trip（密文列不进入普通
  记录）、metadata/OIDC/MCP 更新与清除、状态更新、workspace 可见性隔离、
  identifier 查找、引用/非法 UUID/nil DB。
- `inbound_webhook_store_test.go`：创建/查询/过滤/更新/删除/轮换 secret、默认隐藏
  `pending`、dedupe 唯一冲突、密文列不入普通记录、personal/workspace 隔离、
  agent/topic/connector 作用域校验、`deleting` 不可轮换、非法 UUID/nil DB。

## 缺口

- 未实现 `DeviceModel` 的 fixed agent binding 查询、managed device 事件回调、
  sharedFrom/workingDirs 锁内合并与 `markSeen` 批量更新。
- 未实现 connector tool 表、OAuth links/accounts、Composio metadata、`agent_id`
  范围绑定与运行期解析优先级。
- 未实现 inbound webhook 配额/限额、wake 计数原子更新、maintenance 扫描、
  delivery 记录与 per-kind JSON schema 校验。
