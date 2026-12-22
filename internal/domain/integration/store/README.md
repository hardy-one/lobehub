# integration/store — 持久化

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
- `connector_link_store.go`：`public.user_connectors.credentials` 内的加密 OAuth 账户
  （`{type:'oauth2', accounts:[...]}`）
  - 所有变更在事务内 `SELECT ... FOR UPDATE` 锁 connector 行，严格解密并重写整份账户
    列表；单值 legacy `oauth2` 读取为 `lnk_default/Default`，静态凭证读取为无账户且保持
    原样；
  - `ApplyAuthorization` 按 `externalAccountId` 去重、按 target new/existing 创建或重新
    授权、派生/沿用唯一名称（≤64 字符）并剥离 `idToken`；`UpdateCredentials` 替换 token
    与状态；`UpdateStatus` 仅在变化时写入；`Rename` 校验 1–64 字符与同 connector 唯一名；
    `Remove` 删除单个账户，删空时清空 `credentials` / `token_expires_at` 并把 connector
    置 `disconnected`；`RemoveAll` 一次性撤销全部 OAuth 账户；
  - `token_expires_at` 始终写为所有账户 `credentials.expiresAt`（epoch ms）最小值；
    `ConnectorLinkRecord` 不含 credentials，仅暴露 `TokenExpiresAt`/状态/profile/授权者
    展示字段；`ListByConnectorIDs` 批量读取并按输入 connector 顺序 + `createdAt` 排序，
    从 `users` 补 `authorizedByName`（`COALESCE(full_name, username)`）与 avatar；
  - 缺少 `SecretCodec` 返回 `ErrCipherUnavailable`；损坏密文读取时返回空账户、写入变更
    严格失败以防覆盖不可读凭据。
- `connector_tool_store.go`：`public.user_connector_tools`
  - 作用域 = 工具行 personal/workspace 归属 + 所属 connector 的 visibility-aware
    `connectorAccessScope`（隐藏 agentEval 行）；`AgentRun` 读模型额外允许读取调用者自己
    personal connector 的工具；
  - `ListByConnector`（`queryByConnector` 语义，含 disabled、可选 unavailable tombstone）、
    `QueryByConnectorIDs`（default 排除 disabled 与 unavailable）、`FindByID`、
    `FindByToolName`、`UpsertMany`、`ReplaceCatalog`、`DeleteToolsNotIn`、
    `UpdatePermission`、`ResetPermissions`；
  - `syncTools` 事务内 `SELECT ... FOR UPDATE` 锁 connector 行；upsert 覆盖 manifest 列并
    保留 permission / is_work_artifact / work_artifact_config / limit_config；replace 删除
    未列出的 auto 普通行、给剩余未列出行写 `{"unavailable":true}` tombstone；
    失败整体回滚；排序固定 `(user_connector_id, tool_name)`。
- `connector_scope_store.go`：connector 作用域谓词、运行期解析与 identifier claim
  - `ConnectorAccessScope`（personal / workspace visibility-aware + 排除 agentEval）、
    `ConnectorRunScope`（shared；owner 私有 agent 仅在其 own direct topic 且无
    channel/bot/agent-share/visitor/link-share 时可达 private + personal）、
    `ConnectorAgentConfigScope` 与 agent 归属/挂载 narrowing；
  - `CountPrivateConnectorBindings`（workspace private，`agent_id` 或
    `metadata.mountedByAgentId` 命中）、`ValidateAgentUsable`；
  - `QueryBaseHolders`、`ClaimBaseIdentifier`、`MoveToBaseUnlessIdentifierHeld`、
    `ChangeBaseVisibilityUnlessHeld`：同类操作统一通过
    `pg_advisory_xact_lock(hashtext(baseIdentifierLockKey))` 串行化，base holder 按
    visibility + scope 判定，锁内 `FOR UPDATE`；
  - `ResolveToolSets` / `ResolveByIdentifiers` / `QueryAvailableForAgent`：按
    agent binding > mounted > base 与 owner workspace-private > personal > shared 排序；
    reserved identifier 检测避免 tool prefix 与字面 identifier 冲突，重复 shared 行按
    prefix 去重保留最低 id；
  - `DeleteIfMetadataContains` / `UpdateMetadataIfContains`：`metadata @> match` 条件写入，
    update 排除 agentEval 行并剥离 `agentEval` 标记；`GetVisibleByID` /
    `UpdateVisibleStatus` 供新服务复用。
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
- `agent_scope.go`：agent 可用性谓词与引用校验（`agents` / `topics` /
  `agent_accounts`），严格按 personal/workspace 与 visibility 过滤。
- `bot_provider_store.go`：
  - `AgentBotProviderStore`：`public.agent_bot_providers` 的 create/list/get/
    update/mark-active/delete；作用域为 personal 或 workspace + agent 可用性；
    `(platform, application_id)` 唯一冲突映射为
    `ErrBotProviderApplicationConflict`；`MarkActive` 只改 `last_active_at`。
  - `SystemBotProviderStore`：`public.system_bot_providers` 的
    upsert/get/list/update/set-enabled/delete；`Upsert` 按 platform 覆盖并返回
    `(record, created)`，保留 id/created_at；credentials 永不出现在投影。
  - 普通投影使用 `(credentials IS NOT NULL AND credentials <> '') AS
    has_credentials`，`GetCredentialsCiphertext` 是 agent provider 的唯一密文
    读取入口。
- `messenger_installation_store.go`：`public.messenger_installations`
  - 全操作按 `installed_by_user_id` 作用域；`Upsert` 以
    `(platform, application_id, tenant_id)` 冲突更新，重装清空 `revoked_at`、
    保留 id/created_at，若既有行属于其他用户返回
    `ErrInstallationOwnedByOther`；
  - `ListActive` 过滤 `revoked_at IS NULL`；`Revoke` 幂等写入 `revoked_at`；
    `RotateCredentials` 仅允许活跃行，已撤销返回 `ErrInstallationRevoked`；
  - 投影不选择 credentials，只返回 `has_credentials`。
- `messenger_account_link_store.go`：`public.messenger_account_links`
  - 按 `user_id` 隔离；`UpsertForPlatform` 按基线顺序处理
    `(user_id, platform, tenant_id)` 插入冲突、IM identity 冲突、user/platform/
    tenant 重新绑定冲突与 partial application-id 唯一冲突；
  - `GetByPlatform` / `GetByID` / `List` / `SetActiveAgent` /
    `DeleteByPlatform` / `DeleteByID`；`workspace_id` 仅由 active agent
    作用域派生；
  - 投影不选择 credentials，仅 `has_credentials`。
- `agent_inbox_store.go`：`public.agent_inbox_messages`
  - 作用域为 personal 或 workspace + agent 可用性；`Create` 校验 source uuid、
    agent、可选 `agent_accounts` / `topics` 引用，`(source_type, source_id)`
    唯一冲突映射为 `ErrInboxSourceConflict`；
  - `FindBySource` / `GetByID` 按作用域；`List` 支持 `(received_at, id)` keyset
    游标与 agent/account/thread/unread/received 时间窗/sender/subject/full-text
    contains 过滤，倒序 `received_at DESC, id DESC`；
  - `Update` 支持可空 display/thread/topic/read_at patch 并校验 topic；
    `Delete` 硬删除；`MarkRead`（≤200 ids，越界/非法 id 报错）与 `MarkAllRead`
    写 `read_at`；`CountUnread` 返回 int64 计数；
  - `wait_consumed_by` 默认 `[]` 并投影为字符串数组。
- `agent_mail_store.go`：`public.agent_mails`
  - 作用域为 personal `(user_id, workspace_id IS NULL)` 或 workspace +
    agent 可用性；`Record` 校验 agent/account/signal 作用域；
  - `(account_id, provider_message_id)` 幂等：重复返回已有行与 `created=false`，
    跨作用域冲突返回 `ErrAgentMailConflict`；`from_address` trim+lowercase，
    `to`/`cc`/`reply_to`/`attachments` 保持基线 camelCase JSON 形状；
  - `GetByID` / `FindByProviderMessage` 按作用域；`List` 支持 `(delivered_at, id)`
    keyset 倒序与 agent/account/direction/provider/thread/时间窗/from/subject/
    full-text contains 过滤；`ListThread` 同 account+thread_key 正序；
  - `ListMailboxes` 由 `agent_accounts(kind='mail')` LEFT JOIN 派生 message/thread
    计数与最后投递时间，不选择账号密文字段；
  - `MarkRead` 以服务时钟 touch `accessed_at`/`updated_at` 作为已读回执；`Delete`
    硬删并依赖既有 FK 级联（agent/account/user/workspace 删除级联，signal 删除置 NULL）。
- `plugin_store.go`：`public.user_installed_plugins`
  - personal `(user_id, workspace_id IS NULL)` / workspace `workspace_id = ws`；
    所有查询排除 `source = 'agent-eval'` 行；workspace 读取跨成员所有行，`Get` 按
    `(user_id = caller) DESC, created_at ASC, user_id ASC` 优先调用者行；
  - `List` 支持 type/source/identifier-or-manifest 不区分大小写查询与
    limit/offset 分页（默认 50，负数报错）+ 未分页 total，顺序
    `created_at DESC, identifier ASC, user_id ASC`；
  - `Install` 在事务中先把同 `(user_id, identifier)` 的 legacy `agent-eval` 行重命名为
    `agent-eval:<uuid>`，再按 PK upsert（更新 type/manifest/settings/custom_params/
    source/workspace_id/updated_at，保留 created/accessed），返回 `(record, created)`；
  - `Update` 支持 manifest/settings/custom_params 三态 patch（可清 SQL NULL 并刷新
    `updated_at`）并限定 `ownerUserID + identifier + scope`；`Delete` 可指定单行 owner
    或删除作用域内该 identifier 的全部可见行。
- `skill_store.go` / `skill_version_store.go` / `skill_binding_store.go`：
  `public.agent_skills` / `agent_skill_versions` / `agent_skill_bindings`
  - 作用域：personal `(user_id = caller, workspace_id IS NULL)`；workspace
    `workspace_id = ws` + visibility-aware（public 或自己的 private）；全部排除
    `is_deleted IS TRUE`；agent 自有行要求 owning agent 可用
    （`agents` 未删 + personal/workspace 与 visibility 谓词）。
  - `SkillStore.GetByID` / `GetByIdentifier` / `GetByName` / `List`：`GetByName` 无
    agent 上下文优先库技能，`preferAgentID` 时先该 agent 自有技能再库技能；`List`
    无 `AgentID` 仅库技能，有 `AgentID` 为库 + 该 agent 自有（`OwnedOnly` 仅自有）；
    支持 source 与 name/description 不区分大小写查询、limit/offset（默认 50）与
    total，顺序 `updated_at DESC, id ASC`。
  - `Create`：单事务插入技能行；`InitialVersion` 存在时写初始版本 1 并设
    `latest_version = 1`；agent 自有技能校验 owning agent 可用性并令 visibility 镜像
    agent（缺省 public）。
  - `Update`：库/agent 技能字段三态 patch（manifest 不可清空，content/editor_data/
    resources/zip hash/upstream 可清空），刷新 `updated_at`；`Delete` 硬删并级联版本
    与绑定。
  - `PublishVersion`：事务锁 `SELECT ... FOR UPDATE` 读取 `latest_version`（NULL 视为
    0），`baseVersion` 缺省取当前值，不匹配返回 `ErrSkillVersionStale`；插入下一
    不可变版本并同步技能行 content/manifest/resources/zip hash/latest_version/
    updated_at，description 仅在提供时更新；`ListVersions`/`GetVersion` 按可见技能
    join 过滤。
  - `BindAgentSkill`：校验 agent 可用、技能为可见库技能（`owner_agent_id IS NULL`）；
    `pinned` 要求正数版本且该版本存在；`(agent_id, skill_id)` 冲突仅在调用者 ownership
    作用域内原地更新 policy/pinned/updated_at，跨作用域已有行映射
    `ErrSkillBindingConflict`；`UnbindAgentSkill` / `ListAgentSkillBindings` 校验 agent
    可用并按 ownership 作用域过滤。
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
| `ConnectorLinkStore` 全部方法 | `ConnectorLinkModel`（`connectorLink.ts`：applyAuthorization / updateCredentials / updateStatus / rename / remove / listByConnectorIds / findById） |
| `ConnectorToolStore` 全部方法 | `ConnectorToolModel`（`connectorTool.ts`：findById / upsertMany / replaceCatalog / deleteToolsNotIn / updatePermission / queryByConnector / queryByConnectorIds / queryAllByConnectorIds / findByToolName） |
| `ConnectorScopeStore` 全部方法 | `connectorScope.ts`（connectorAccessScope / connectorRunScope / connectorAgentConfigScope）、`connectorToolSets.ts`、`connectorPrivateBindings.ts`、`connectorIdentifierClaim.ts`、`connectorMetadataGuard.ts` |
| `InboundWebhookStore.Create` / `Query` / `FindByID` / `Update` / `Delete` / `RotateSecret` | `InboundWebhookModel` 同名方法 |
| `AgentBotProviderStore` 方法 | `AgentBotProviderModel`（create/query/findById/update/delete/markActive） |
| `SystemBotProviderStore` 方法 | `SystemBotProviderModel`（findById/listAll/upsertByPlatform/update/setEnabled/delete） |
| `MessengerInstallationStore` 方法 | `MessengerInstallationModel`（findById/listByInstallerUserId/upsert/markRevoked/updateRotatedToken） |
| `MessengerAccountLinkStore` 方法 | `MessengerAccountLinkModel`（upsertForPlatform/findByPlatform/findById/list/setActiveAgent/delete/deleteByPlatform） |
| `AgentInboxStore` 方法 | `AgentInboxModel`（deliver、findById、list/listSummaries、markRead/markAllRead/unreadCount 的行/分页/过滤部分） |
| `PluginStore.Get` / `Install` / `Update` / `Delete` / `List` | `PluginModel`（findById/findOwnedById/create/update/delete/deleteOwned/query 的行与契约；Composio forClient/镜像清理留给运行期装配） |
| `SkillStore.Create` / `Update` / `Delete` / `List` / 查询 | `AgentSkillModel`（ownership/visibility/draft/version 列） |
| `SkillStore` 代理自有技能 + `PublishVersion` / `ListVersions` / `GetVersion` / bindings | `AgentSkillRegistryModel`（createOwned/publishVersion/findVersion/listVersions/bind/unbind/listBindings；未实现同一 operation 原地修订） |

## 错误映射

- `23505` / `23P01` → `ErrConflict`（`devices_*` → `ErrDeviceConflict`；
  `user_connectors_pkey` → `ErrConnectorConflict`；
  `inbound_webhooks_user_kind_dedupe_unique` → `ErrWebhookDedupeConflict`；
  `agent_bot_providers_platform_app_id_unique` →
  `ErrBotProviderApplicationConflict`；
  `system_bot_providers_platform_unique` → `ErrSystemBotProviderConflict`；
  `messenger_account_links_platform_tenant_user_unique` →
  `ErrLinkIdentityConflict`；
  `messenger_account_links_user_platform_tenant_unique` →
  `ErrLinkRelinkRequired`；
  `messenger_account_links_platform_tenant_application_unique` →
  `ErrLinkApplicationConflict`；
  `agent_inbox_messages_source_unique` → `ErrInboxSourceConflict`；
  `user_installed_plugins_user_id_identifier_pk` → `ErrPluginConflict`；
  `user_connector_tools_connector_tool_unique` / `user_connector_tools_pkey` →
  `ErrConnectorToolConflict`；`user_connector_tools` 外键 → `ErrReferenceViolation`；
  `agent_skills_pkey` → `ErrSkillIDConflict`；
  `agent_skills_{user_id,workspace_id,owner_agent_id}_name_unique` →
  `ErrSkillNameConflict`；
  `agent_skill_versions_skill_id_version_unique` / `agent_skill_versions_pkey` →
  `ErrSkillVersionConflict`；
  `agent_skill_bindings_agent_id_skill_id_unique` / `agent_skill_bindings_pkey` →
  `ErrSkillBindingConflict`）；另 `ErrSkillVersionStale` 为应用层并发发布冲突。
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
- `bot_provider_store_test.go`：agent provider 生命周期/唯一冲突/agent 作用域/
  workspace public/private 隔离/密文 round-trip/`markActive` 不改
  `updated_at`；system provider upsert 插入与覆盖、list/update/enable/delete。
- `messenger_store_test.go`：installation upsert/重装/撤销/重新激活/轮换、
  installer 跨用户隔离；account link 生命周期、三种唯一冲突、清空与缺省更新、
  跨用户隔离。
- `agent_inbox_store_test.go`：投递幂等/unique source、分页与全部过滤、
  account/topic 引用、update/read/delete、workspace 可见性与跨作用域隔离。
- `agent_mail_store_test.go`：幂等记录/地址规范化/JSON 字段往返、分页游标与全部过滤、
  thread 顺序、mailbox 计数、MarkRead 时间戳、删除、跨用户/跨 workspace/private 隔离、
  viewer 与引用校验（agent/account/signal）、account/signal/agent 级联与 nil DB。
- `plugin_store_test.go`：personal install/reinstall/legacy `agent-eval` 隔离/Update
  三态与清空/Delete/Get/List 过滤分页/校验与数据库隔离；workspace 跨成员 list、
  Get 优先自有、owner/target 行更新与单行/全量删除、跨 workspace 隔离、personal 与
  workspace 同 identifier 迁移及 nil DB/canceled。
- `skill_store_test.go`：库技能 CRUD/名称与 ID 唯一冲突/查询与分页/三态 patch/清空/
  级联；workspace public/private 可见性隔离；agent 自有技能初始版本/agent 可用性与
  visibility 镜像/库列表排除/带 agent 列表与 owned-only；版本发布/递增/陈旧冲突/
  description 保留/跨用户隐藏；绑定 latest↔pinned/版本校验/agent-owned 拒绝/跨域
  冲突/解绑幂等/workspace 共享绑定与删除级联。
- `connector_link_store_test.go`：加密存储（fake keyvault base64 密文不泄露 token、
  `idToken` 不落盘）、`token_expires_at` 最早过期、legacy 单值读取/刷新、静态凭证不改写、
  apply/去重/重授权/冲突命名/身份清除/重命名冲突、删除最后一个账户清空凭证并置
  disconnected、`RemoveAll`、跨用户/跨 workspace/private 隔离、并发刷新保留所有轮换
  token、nil DB/缺 cipher。
- `connector_tool_store_test.go`：upsert/replace catalog 与用户字段保留、auto 删除与
  tombstone/恢复、disabled/unavailable 过滤、稳定排序、按 id/名称查询、权限更新与 reset、
  deleteToolsNotIn、事务回滚与非法输入、personal/workspace/private 隔离、`AgentRun`
  读 personal 工具但写/按 id 读仍严格、跨 workspace 隔离、nil DB。
- `connector_scope_store_test.go`：私有绑定计数（owned/mounted/public/personal）、base
  holders 可见性、`ClaimBaseIdentifier` canReplace 删除、move-to-base 成功/冲突/已 base、
  visibility 变更阻塞与两成员并发仅一人成功、metadata guard match/mismatch/agentEval、
  tool-set 解析排序/工具前缀冲突/重复 shared 保留低 id/owner 私有 topic 限制（group/
  channel/bot/agent-share/visitor/link-share）、agent-owned/mounted 解析与优先级、
  configurable connectors 变更标记与跨成员隔离。

## 缺口

- 未实现 `DeviceModel` 的 fixed agent binding 查询、managed device 事件回调、
  sharedFrom/workingDirs 锁内合并与 `markSeen` 批量更新。
- `ConnectorLinkStore` 不实现 OAuth HTTP 回调、真实 token exchange/refresh 与后台刷新
  调度，仅存储已完成授权/刷新结果并维护本地过期元数据。
- `ConnectorToolStore` 不实现外部 MCP manifest 拉取、Composio 投影、工具执行与
  `ConnectorToolModel` 的 eval dataset 作用域；仅交付本地元数据同步/查询/权限。
- `ConnectorScopeStore` 不实现 agent 绑定/挂载写路径（`bindAgent` / `copyToAgent` /
  `mountToAgent` 的复制工具行与解绑）、Composio account holder 查询与
  `getDeviceMcpManifest` 等运行期设备能力；`connectorEval` 数据集隔离未实现。
- inbound webhook 配额/限额、wake 计数、state merge、route/target 查询、maintenance
  状态写入与 workspace audit 写入已由既有批次与 LOBE-827 交付；未实现 maintenance sweep、
  delivery 记录与 per-kind JSON schema 校验。
- `AgentBotProvider` 未实现按 platform/applicationId 的全局 runtime lookup
  （由后续 gateway/装配层补齐）；`SystemBotProvider` 无部署管理员权限层；
  `MessengerInstallation` 未实现 `listExpiringSoon` 调度与服务器端
  `findByTenant` runtime lookup。
- `MessengerAccountLink` 未暴露 `findByPlatformUser` /
  `findAllByPlatformWithCredentials` 等 server-only runtime 查询；RPC 只覆盖
  用户自有 link。
- `AgentInbox` 的 `agent_mails` 内容 join、wake claim/release/markWoken、digest claim、
  `markWaitConsumed`、`waitConsumedBy` 写入与每小时配额计数已由 LOBE-827 交付；完整 RBAC
  仍留待后续。

- `AgentMail` 未实现 starred/archived/read 标志（schema 只有 `accessed_at`）；未实现
  `findTextFromOtherSender` / `findSecretRepeatedFromOtherSender` / `codes` 提取与
  `hasSentInThreadTo`；`AgentInbox` mail join 已由 LOBE-827 交付。
- 未实现 `plugins` / `plugins_tags` 目录与标签持久化：冻结 schema 无这两张表（历史迁移
  已删除），store 不新建绕过上游链的表；目录/标签留给外部 MarketService。
- `PluginStore` 不实现 `PluginModel` 的 Composio 投影删除（`deleteComposioProjection*` /
  `deleteAll` 运行期清理）与 `queryComposioMirrors`；`Get`/`List` 不执行 forClient
  的 teammate private connector 过滤（仅 `SanitizePluginCustomParams` 在 API 层脱敏）。
- `SkillStore` 不实现 `AgentSkillModel` 的 `findGitHubInstalls` / `findImportMatches` /
  `withImportLock` / `replaceImportedSkill` / `listResources`，也不实现
  `UserSkillModel` 的 `documents`/`files` 用户技能库；不实现 `AgentSkillModel.update`
  的行锁 manifest merge（直接 patch）。
- `SkillStore.PublishVersion` 不实现 `AgentSkillRegistryModel.revisesPublishedVersion`
  的同 operation 原地修订；每次发布追加新版本。
- skill agent-owned 写权限只做作用域与 agent 可用性校验，未实现 agent `edit`
  resource-permission 矩阵；`syncOwnedVisibility` / `promoteToLibrary` / `deleteOwned`
  的跨域级联未暴露。

## 第十八批残余查询（LOBE-842）

- `bot_provider_store.go::FindEnabledByPlatformAndApplication/FindEnabledRuntimeByPlatformAndApplication/ListEnabledByPlatform`、
  `SystemBotProviderStore::FindEnabledByPlatform/FindEnabledRuntimeByPlatform`：server-wide runtime lookup，runtime 方法返回密文凭证供 gateway 解密，safe 方法永不返回凭证。
- `messenger_installation_store.go::FindByTenant/FindRuntimeByTenant/ListExpiringSoon`：全局 active（未撤销）安装查询与 30m 提前刷新窗口查询。
- `messenger_account_link_store.go::FindByPlatformUser/FindByPlatformUserWithCredentials/FindAllByPlatformWithCredentials/FindByUserIDs`：
  按平台身份与用户集合查询；safe projection 不含凭证，runtime 方法返回密文。
- `agent_mail_store.go::HasSentInThreadTo/FindTextFromOtherSender/ListCodesFromOtherSenders/FindSecretRepeatedFromOtherSender`：
  复刻 `packages/database/src/models/agentMail.ts` 的 SQL 语义（`jsonb_array_elements_text`、`regexp_replace`、`regexp_matches`），
  scoped 方法沿用 `scopeConditions`（personal/workspace + agent 可用性），`HasSentInThreadTo` 按基线保持 unscoped。
