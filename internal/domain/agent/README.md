# agent — Agent / AgentAccount（L3 agent 域 A+B，粗粒度）

本目录交付 native agent 限界上下文两批基础能力：

- **A（LOBE-738）**：`public.agents` 与 `public.agent_accounts` 的 PostgreSQL store、
  纯规则 core、应用编排 app、AgentService ConnectRPC handler 与真实 PG 测试。
- **B（LOBE-747）**：Agent transfer（单/批）、copy/duplicate、批量软删、restore、
  purge（单/批）、empty trash 与作用域守卫，`trash_items` 注册及真实 PG store/API 测试。
- **C（LOBE-761）**：`public.agent_documents`（联表 `documents` 元数据）、
  `public.agent_shares`/`public.agent_share_grants`、`public.agent_labels`/
  `public.agent_label_assignments` 的真实 PG store、权限/app、ConnectRPC
  `AgentDocumentService` / `AgentShareService` / `AgentLabelService` 与真实 PG 测试。

## 基线与范围

- A 基线：主线 `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  （`refactor/native-backend`）`6fca2da28edb95bc89bcf98ca4ced27b75566607`。
- B 基线：`2d31a0f26ad5fedc5074e122c8bdb5b3cf0d1ebc`（当前主干
  `refactor/native-backend`）。
- C 基线：`739a9cd83f69a9c3be82839f9b7c5254f9d00a4a`（当前主线
  `refactor/native-backend` 任务启动 SHA；worktree
  `/home/hardy/Workspace/LobeHub/lobehub-native-agent-resources-c`，分支
  `refactor/native-layer3-agent-resources-c`）。
- C 表：`public.agent_documents`（`db/schema.sql:506-534`）、
  `public.agent_labels`（`:922-934`）、`public.agent_label_assignments`
  （`:906-917`）、`public.agent_shares`（`:1193-1206`）、
  `public.agent_share_grants`（`:1179-1188`），背靠 `public.documents`
  （`:2288-2319`）与 `public.agents`。
- C 关键唯一索引：`agent_documents_agent_document_user_unique`
  （`(agent_id, document_id, user_id)`，`:9048`）、`agent_shares_agent_id_unique`
  （`:10100`）、`agent_share_grants_share_user_unique`（`:10086`）、
  `agent_labels_user_id_name_unique` / `agent_labels_workspace_id_name_unique`
  （active name partial unique，`:9722`/`:9736`）、
  `agent_label_assignments_label_id_agent_id_unique`（`:9694`）。
- C 对照模型/路由：`packages/database/src/models/agentDocuments/**`、
  `packages/database/src/models/agentShare/{index,personGrants}.ts`、
  `packages/database/src/models/agentLabel.ts`；
  `apps/server/src/routers/lambda/{agentDocument/**,share.ts,agentLabel.ts}`。
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准 `5270b46b30a`）。
- 表：`public.agents`（`db/schema.sql:1278-1321`）、`public.agent_accounts`
  （`db/schema.sql:354-373`）。
- 关键唯一索引：
  - `agents_slug_user_id_unique`（`db/schema.sql:10328`，personal slug 唯一）；
  - `agents_slug_workspace_id_unique`（`:10335`，workspace slug 唯一）；
  - `agent_accounts_agent_kind_provider_identifier_unique`（`:8806`，
    `WHERE status <> 'revoked'`）；
  - `agent_accounts_provider_identifier_unique`（`:8813`，`WHERE status <> 'revoked'`）。
- 对照模型/路由：
  - `packages/database/src/models/agent/{create,update,list,find,trash,transfer,transferOwnership,groupMembership,context,index}.ts`、
    `packages/database/src/models/agentAccount.ts`；
  - `packages/database/src/repositories/agentTransfer/index.ts`；
  - `packages/database/src/utils/{workspace,agent-access,agencyConfigDevices}.ts`；
  - `packages/database/src/schemas/{agent,agentAccount}.ts`；
  - `apps/server/src/routers/lambda/agent/{lifecycle,config,visibility,routing}.ts`、
    `apps/server/src/routers/lambda/agent/transfer.ts`、`apps/server/src/routers/lambda/agentAccount.ts`、
    `apps/server/src/routers/lambda/trash.ts`；
  - `apps/server/src/services/trash/{index.ts,handlers/agent.ts}`；
  - `apps/server/src/services/agentIdentity/index.ts`。
## 基线 file:line 映射摘要

| 基线 | 语义 | 本层实现 |
| --- | --- | --- |
| `packages/database/src/models/agent/create.ts:21-68` | `stripReservedSlug` / `create` | `app.CreateAgent` + `store.AgentStore.Create` |
| `packages/database/src/models/agent/update.ts:136-153` | `update` | `app.UpdateAgent` + `store.AgentStore.Update` |
| `packages/database/src/models/agent/update.ts:244-292` | `setVisibility` 写侧 | `app.SetAgentVisibility` + `store.AgentStore.SetVisibility` |
| `packages/database/src/models/agent/update.ts:582-616` | `updateSlug` 结果契约 | `app.UpdateAgentSlug` + `store.AgentStore.RenameSlug` |
| `packages/database/src/models/agent/list.ts:159-300` | `queryAgents` / `countAgents` | `store.AgentStore.List/Count` + `app.ListAgents/CountAgents` |
| `packages/database/src/models/agent/index.ts:166-186`、`find.ts:318-330` | `getAgentConfig*` / `resolveIdBySlug` | `app.GetAgent` / `ResolveAgentIdBySlug` |
| `packages/database/src/models/agent/trash.ts:19-61` | `softDelete` / `restore` | `app.DeleteAgent/RestoreAgent` + `store.SoftDelete/GetTrashedByID/Restore` |
| `packages/database/src/repositories/agentTransfer/index.ts`、`models/agent/transfer.ts` | 跨 scope transfer cascade/guards | `app.TransferAgent(s)` + `store.AgentStore.TransferAgents` |
| `apps/server/src/services/trash/{index.ts,handlers/agent.ts}`、`models/agent/trash.ts` | agent 软删/恢复/purge/empty trash | `app.DeleteAgents/PurgeAgent(s)/EmptyAgentTrash` + `store.TrashAgents/RestoreAgents/PurgeAgents/EmptyTrash` |
| `packages/database/src/models/agent/create.ts:115-180`、`utils/agencyConfigDevices.ts` | duplicate 与 workspace device 清洗 | `app.DuplicateAgent` + `store.SanitizeAgencyConfig` |
| `packages/database/src/utils/workspace.ts:88-206`、`agent-access.ts:15-70` | workspace 作用域与 agent usable 谓词 | `store` scopeConditions / accountScopeConditions |
| `packages/database/src/models/agentAccount.ts:128-340` | `create` / `update` / `setCredential` / `revoke` / `query` / `findById` / `getCredential` | `store.AgentAccountStore` + `app/account_service.go` + `api/account_handler.go`（解密仅密文读取） |
| `packages/database/src/schemas/agent.ts:37-136`、`agentAccount.ts:37-114`、`db/schema.sql:354-373,1278-1321,8806,8813,10328,10335` | 表列与 partial unique indexes | `store/agent_store.go`、`store/agent_account_store.go`、`store/errors.go` |

完整对照与验证输出见 `docs/development/native-layer3-agent-core-report.md`
（A）与 `docs/development/native-layer3-agent-lifecycle-b-report.md`（B）。


## 目录结构

| 层 | 内容 |
| --- | --- |
| `core/` | 无 I/O 纯规则：agent 可见性/长度/opening 与 slug 规则、内置/平台 slug、workspace 选择策略默认值、粗粒度编辑/删除/可见性/转移权限、群归属/回收站/复制标题规则、账号 kind/status/状态机、credential 记录与 hint 校验。 |
| `store/` | 真实 PostgreSQL 存储：`AgentStore`、`AgentAccountStore`、`MembershipStore`；作用域谓词、分页/过滤、soft delete/restore、transfer cascade、duplicate 支援清洗、trash_items 注册/purge/empty、账号投影与密文读写、错误分类。 |
| `app/` | 应用服务：`AgentService`；actor/scope、默认值、slug 生成、生命周期编排（transfer/copy/trash/purge）、密码学端口接线（`KeyVaultCipher`）、校验与错误映射。 |
| `api/` | ConnectRPC handler：`AgentHandler`；仅从 `kernel.ActorContext` 取 user/workspace，proto 映射与错误码转换。 |
| `ports.go` | 跨域端口：`agent.SecretCipher`（`Encrypt` / `Decrypt`）。 |
| `internal/pgtest/` | 测试专用临时 PG 数据库工具，数据库名前缀 `lobe_native_agent_*`，退出时删除并检查残留。 |

## Proto / RPC

`proto/lobehub/v1/agent/agent.proto` 定义 `AgentService` 共 23 个 unary RPC：

### Agent 核心与生命周期（17）

`CreateAgent`、`GetAgent`、`ResolveAgentIdBySlug`、`ListAgents`、`CountAgents`、
`UpdateAgent`、`UpdateAgentSlug`、`SetAgentVisibility`、`DeleteAgent`（软删进入
回收站）、`RestoreAgent`、`TransferAgent`、`TransferAgents`、`DuplicateAgent`、
`DeleteAgents`、`PurgeAgent`、`PurgeAgents`、`EmptyAgentTrash`。

### AgentAccount 关联/生命周期（6）

`CreateAgentAccount`、`GetAgentAccount`、`ListAgentAccounts`、`UpdateAgentAccount`、
`SetAgentAccountCredential`、`RevokeAgentAccount`。


### 域 C 资源服务（23，独立 proto）

`proto/lobehub/v1/agent/agent_resources.proto` 定义三个独立服务（不修改
`agent.proto` 既有 `AgentService`）：

- `AgentDocumentService`（6）：`CreateAgentDocument`（新建 backing document 或
  `document_id` 幂等关联）、`GetAgentDocument`、`ListAgentDocuments`、
  `UpdateAgentDocument`、`DeleteAgentDocument`（软删）、`RestoreAgentDocument`。
- `AgentShareService`（9）：`CreateAgentShare`、`GetAgentShare`、
  `UpdateAgentShare`、`UpdateAgentShareSlug`、`DeleteAgentShare`、
  `GrantAgentShare`、`ListAgentShareGrants`、`RevokeAgentShareGrant`、
  `CheckAgentShareAccess`。
- `AgentLabelService`（8）：`CreateAgentLabel`、`GetAgentLabel`、
  `ListAgentLabels`、`UpdateAgentLabel`、`DeleteAgentLabel`、`SetAgentLabels`
  （整体替换）、`ToggleAgentLabel`（单标签增量）、`ListAgentLabelAssignments`。

生成物：`gen/go`（含 `agentv1connect` 三个服务 handler）、`gen/ts`、`gen/rust`
（`lobehub.v1.agent.rs` / `.tonic.rs`）一并提交；`make gen-check` 验证不漂移。
生成物：`gen/go`（含 `agentv1connect`）、`gen/ts`、`gen/rust` 一并提交；
`make gen-check` 验证不漂移。

## 作用域与访问规则

- **身份来源**：仅从 edge authn 注入的 `kernel.ActorContext` 读取 user id 与
  workspace id；请求消息不携带调用者身份。缺失、匿名或非法主体一律
  `Unauthenticated("authentication required")`。
- **personal / workspace**：actor 带 workspace 时进入 workspace 模式，要求
  `workspace_members` 中存在活跃成员行（缺成员 → `PermissionDenied`），写操作拒绝
  `viewer`；actor 不带 workspace 时进入 personal 模式，按
  `user_id = caller AND workspace_id IS NULL` 隔离。
- **Agents 读**：workspace 模式下可见 `visibility IS NULL OR visibility = 'public'`
  或调用者自己的 `private`/遗留 `owner` 行；personal 模式按 user + `workspace_id IS NULL`。
  普通读写都不返回软删行（`is_deleted IS NOT TRUE`）；`GetTrashedByID` 仅用于恢复前
  的权限检查，仍遵守 visibility/workspace 作用域。
- **Agents 写（粗粒度）**：创建/更新/软删/恢复/改 slug/账号写要求写权限成员；编辑
  权限 = 创建者，或 workspace `owner`/`admin`（仅对可见行；他人 private 行在 store
  层即 `NotFound`）。普通 `member` 不能编辑其他成员的行。
- **可见性**：`SetAgentVisibility` 仅 workspace 模式；仅创建者可调用
  （`CanChangeAgentVisibility`）；内置 slug（`inbox` 等 14 个）禁止改可见性、删除、
  改 slug；个人模式返回 `InvalidArgument`。
- **软删/恢复**：`DeleteAgent` / `DeleteAgents` 在同一事务内 stamp agent、
  agent 名下 live topics 与 topicless messages，并在 `trash_items` 注册根
  （`meta` 含 avatar/backgroundColor/childCount，workspace 额外记 `private`；
  30 天 `expires_at`）与 topic/message children。`RestoreAgent` /
  `RestoreAgents` 恢复 agent 与登记的 children 并删 registry 行。pending
  transfer/copy job 阻断软删。
- **Transfer**：单/批（1–100）在一个事务内迁移 agent 与核心 conversation/
  association 行（sessions、topics、messages 及 child tables、threads、
  agents_files/knowledge_bases、cron/bot providers、tasks/children/briefs），
  目标 scope slug 冲突自动 `-1..-99`；跨 workspace 清洗设备绑定并清 pinned/
  session_group。源 workspace 仅创建者或 primary owner（非 private）可转移；
  目标 workspace 需 active 非 viewer 成员；pending job、share、owned group 与
  非 owner 携带他人会话均拒绝；目标 public 写入 `resource_permissions` edit。
- **Duplicate**：复制可见 live agent 的配置子集到调用者名下，新 `agt_` id 与随机
  slug；标题规则显式 `new_title` → `<title> (Copy)` → `Copy`；workspace 清 team
  pin 并清洗设备绑定，个人 scope 保留 pin/设备配置。
- **Purge / Empty trash**：`PurgeAgent` / `PurgeAgents` 仅永久删除 trashed 可见
  agent，解绑存活 topic 下的 messages/threads，删除 agent、registry、源
  `resource_permissions` 与空 session shell；`EmptyAgentTrash` 清空当前回收站，
  workspace member 只清自己删除的根，owner/admin 清全部可见根。
- **slug**：创建时省略/空/内置/`platform:` 前缀会被替换为随机 slug；重命名按
  `^[a-z0-9]+(?:-[a-z0-9]+)*$` 校验并小写化，返回
  `invalid` / `builtin` / `reserved` / `taken` / 成功结果；唯一冲突映射
  `AlreadyExists`。
- **workspace 策略默认值**：workspace 创建的 `agency_config` 补齐
  `executionTargetSelectionPolicy` / `modelSelectionPolicy` / `topicSharePolicy = "member"`
  （基线 `DEFAULT_WORKSPACE_AGENT_SELECTION_POLICIES`）。
- **AgentAccounts 作用域**：账号读取同时套用账号作用域（personal:
  `user_id = caller AND workspace_id IS NULL`；workspace: `workspace_id = ws`）与
  所属 agent 的可见性/未软删谓词（基线 `agentUsableBy`）；他人 private agent 的账号
  一律 `NotFound`，跨 workspace 不可见。账号写还要求对所属 agent 的粗粒度编辑权限。
- **AgentAccounts 生命周期**：创建必填 `capabilities`（无 provider registry 接线），
  初始 `status = active`；`UpdateAgentAccount` 只允许
  `display_name`/`capabilities`/`metadata`/`settings`，不支持改 `status`/credentials；
  `SetAgentAccountCredential` 要求注入 cipher（未注入返回 `FailedPrecondition`），
  将 `map<string,string>` 序列化后经 keyvault 加密，仅写入密文列与
  `credential_hint`（camelCase JSON 键，服务端 stamp `rotatedAt`），响应只暴露
  `has_credential` 与 hint；`RevokeAgentAccount` 置 `status = revoked`、stamp
  `revoked_at`，默认清除 credentials 与 hint（`purge_credential=false` 可保留），
  撤销后 partial unique 索引释放 routing key，可被新账号复用。
- **唯一/冲突**：slug 冲突 → `AlreadyExists("agent slug already exists in this scope")`；
  账号同 agent+kind+provider+identifier 或全局 provider+identifier（live 行）冲突 →
  `AlreadyExists`（routing-key 冲突消息 `agent account routing key already exists`）。

### 域 C 资源实现（LOBE-761）

- **AgentDocument（`agent_documents` + `documents` 元数据）**：
  - 作用域：binding 按 personal `user_id=caller AND workspace_id IS NULL` /
    workspace `workspace_id=ws`；backing document 按 personal 同用户或 workspace
    可见性（public 或本人 private/owner）；所属 agent 必须可见、未软删且属于 caller
    作用域。读取要求活跃成员；创建/更新/删除/恢复要求 workspace 非 viewer（personal
    即所有者）。
  - 创建：优先校验可见 agent；传 `document_id` 时幂等关联（唯一冲突返回既有 binding，
    `created=false`），否则生成 `docs_` id 写入 `documents`（默认
    `file_type=agent/document`、`source_type=agent`、
    `source=agent-document://<agent>/<escaped filename>`、标题为去扩展名 filename、
    统计字符/行数、metadata 去 `agentShare` 并派生 description）并插入 binding。
  - 字段：access 5-bit 0..31、policy_load
    `always|progressive|disabled`、policy_load_position/format/rule 校验；新建绑定
    默认 `policy_load=progressive`、`access_self=31`、position=`before-first-user`、
    format=`raw`、rule=`always`，policy JSON 归一化 context 默认值。
  - 列表：`agent_id` / `document_id` / `template_id` / `policy_load` /
    `source_type`（`all|file(非web)|web`）/ `keyword`（title/filename/description
    ILIKE）+ `include_deleted`/`deleted_only` + limit 默认 20 最大 100 / offset，
    返回 total；排序 `updated_at DESC, id ASC`。
  - 更新：binding 设置与 backing document 元数据同事务 patch；三态 wrapper 清空可空列；
    content 更新重算统计，metadata 更新派生 description；无字段/
    `policy_load` 等非空列被清空/非法 uuid/非法枚举 → InvalidArgument。
  - 软删/恢复：软删保留 backing `documents` 行，binding stamp
    `deleted_at`/`deleted_by_user_id`、`delete_reason`、`policy_load=disabled`；
    恢复清软删元数据并置 `policy_load=progressive`；唯一冲突
    `agent_documents_agent_document_user_unique` 映射 store
    `ErrDocumentBindingConflict` → `AlreadyExists`。
  - 级联：agent/document/user/workspace FK `ON DELETE CASCADE`（deleted_by 为
    `SET NULL`），label/share 等表同理由 schema 级联。
- **AgentShare / Grant（`agent_shares` + `agent_share_grants`）**：
  - 作用域：所有读写要求 agent 在 caller 作用域可见且未软删；写操作
    （创建 share、改 visibility/config/slug、删除、grant/revoke/list grants）要求
    workspace 非 viewer 且 `CanEditAgent`（创建者或 owner/admin）；`GetAgentShare`
    对 workspace 活跃成员可读；`CheckAgentShareAccess` 以 caller 为单位不要求成员。
  - 创建：每个 agent 幂等一行（`ON CONFLICT (agent_id) DO NOTHING`，冲突返回既有
    行且 `created=false` 不改写）；默认 `visibility=private`，默认 config
    （`maxMessagesPerVisitor=100`、`monthlySpendLimit=10`、
    `maxFileStorage=512MiB`、`tipsEnabled=true`、`deviceAccess=none`、
    `seedDefaultGrants=true` 等）；新行按 agent slug 种子自定义 slug（校验
    3–64 小写字母数字连字符、排除 UUID 形状与保留词，advisory lock + 跨 share 全局
    唯一冲突）。
  - 更新：visibility `private|link|card`；config patch 顶层 jsonb 合并并剥离
    `slug` 键；`UpdateAgentShareSlug` 用三态 wrapper 设置/清除 slug，冲突/保留/格式 →
    InvalidArgument/AlreadyExists；`DeleteAgentShare` 硬删 share 并 FK 级联 grants。
  - Grant：`GrantAgentShare` 锁住所属 agent 行，`ON CONFLICT (share_id,user_id)`
    仅恢复 revoked 行（live grant 保留原 source 不重复返回），source 默认
    `{type:"direct", grantedBy: actor}`；重复 live grant 幂等；未知用户 FK 冲突 →
    NotFound；`ListAgentShareGrants` 支持 `include_revoked` 与分页；`RevokeAgentShareGrant`
    stamp `revoked_at` 保留行（旧卡不可恢复，仅后续 grant 可恢复）。
  - 访问判定：owner 恒允许（reason `owner`）；`link` 允许（`link`）；`card`
    仅 live grant 允许（`card_grant` / `card_denied`）；`private` 对非 owner 返回
    NotFound（隐藏存在性）；可按 share_id 或 `slug_or_id`（UUID 视作 id，否则
    lowercase slug）解析；agent 软删后隐藏。
- **AgentLabel / Assignment（`agent_labels` + `agent_label_assignments`）**：
  - 作用域：personal 按 user+workspace NULL；workspace 标签/分配按 `workspace_id`
    共享给全部成员；读取要求活跃成员，写操作要求非 viewer（viewer 拒绝，非成员
    PermissionDenied）。label 名称必填、color 校验
    `^#(3|6|8位hex)$`；active 名称按 scope partial unique，重复（含 unarchive 冲突）
    → `ErrLabelNameConflict` → AlreadyExists；archived 标签不占名称，可复用名称。
  - CRUD/筛选：`CreateAgentLabel`/`GetAgentLabel`/`ListAgentLabels`
    （`query` 对 name/description ILIKE、`archived` 三态过滤、limit/offset 与
    total、按 name asc 排序并计算 `usage_count`——只统计当前 scope 可见 live
    listed agents，排除非 inbox 虚拟 agent）/`UpdateAgentLabel`（name/description/
    color/archived 三态 patch，无字段/blank/非法 color InvalidArgument）/
    `DeleteAgentLabel`（硬删并由 FK 级联 assignments；跨 scope 返回 deleted=false）。
  - 分配：`SetAgentLabels` 整体替换（要求 agent 在 scope 且为 listed live agent；
    任何未知/跨 scope label 返回 NotFound 且事务回滚不丢现有分配；archived 标签
    不可新增但已存在可保留；去重保序；空数组清空）；`ToggleAgentLabel` 单标签增量
    （archived 抛 FailedPrecondition；非 inbox 虚拟 agent/隐藏 private agent →
    NotFound）；`ListAgentLabelAssignments` 支持 agent_id/label_id 过滤与分页；
    删除 agent/label 由 FK 级联 assignment。
  - 越权：workspace member 可给可见 public agent 打标签（列表组织，粗粒度允许），
    但他人 private agent 与跨 workspace/跨用户 agent 不可见/不可操作；跨 workspace
    标签与分配不可见。

## 验证命令

```bash
go test -p 1 -count=1 ./internal/domain/agent/...
go vet ./internal/domain/agent/...
golangci-lint run ./internal/domain/agent/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

真实 PG 测试临时库前缀 `lobe_native_agent_store_*` / `lobe_native_agent_api_*`，
TestMain 结束 `DROP DATABASE ... WITH (FORCE)` 并检查无本次运行残留；不会触碰
`lobechat_test_hl`。

## 差异与未实现范围

- **域 C AgentDocument**：只覆盖 binding + backing `documents` 元数据 CRUD；不实现
  VFS 目录树/重命名移动、模板初始化、clone/copy 全量流程、文件解析/上传/历史/
  chunk/embedding、headless editor 修复与 agent space/knowledge 挂载；`UpdateAgentDocument`
  的 `policy` 为粗粒度 JSON 替换（不做基线 normalizePolicy 合并之外的 loadRules
  深度合成）；关联既有 document 采用幂等返回既有 binding（即使已软删）；access
  5-bit 列只存储与校验范围，不实现按 channel/public 的动态读取矩阵与共享文档 scope。
- **域 C AgentShare/Grant**：不接入访问者会话/消息配额/计费/存储限额执行、设备
  allowlist/contacts 解析、featured works/profile、授权观察者通知与渠道 card/
  request 自动授予；只提供 direct grant 与统一 access 判定，不暴露计费字段执行；
  `UpdateAgentShare` 同时改 visibility 与 config 时顺序执行两次写（未合并单事务）；
  `DeleteAgentShare` 为硬删（基线产品路径的暂停用 visibility=private 保留 id/slug）；
  未实现 workspace share 审计列表/管理员 force-disable 与 view counter 自增 RPC。
- **域 C AgentLabel**：未接 `agent_label:*` / `agent:update` 细粒度 RBAC 与自定义角色，
  仅按 workspace 非 viewer 粗粒度控制；未提供按 label id 批量筛选 agent 列表的专用
  RPC（可通过 `ListAgentLabelAssignments` 过滤）；`usage_count` 每次列表实时子查询，
  未做物化缓存；标签排序固定 name asc（不支持自定义顺序）。

- 不实现 AgentRuntime / 会话执行 / 消息编排 / Cron / Transfer Job / workflow；
  不接 LLM、工具、MCP；不接 edge 路由与 `cmd` 装配。
- 不实现 `transferAgentOwnership`（同 workspace 成员 handover / pending transfer
  request）、`CreateAgentOnly`、`AddPlatformAgent`/`ListPlatformAgents`、
  `GetBuiltinAgent` 自动建行、知识库/files 挂载、排序 `RankAgents`、设备绑定查询
  `queryBoundToDevice`、`GetDeleteImpact`、`GetGroupMembershipImpact`、编辑锁。
- `UpdateAgent` 为粗粒度替换：JSON 字段直接替换而非基线 `updateConfig` 的深度
  merge；不实现 params 的 undefined 删除语义、legacy chatConfig graph 迁移、
  AgentBuilder 受保护字段拒绝、inbox 异构模型清理、设备绑定/固定执行目标校验、
  `updateAgentPinned`、rename 通知/渠道 direct channel。
- 权限为粗粒度规则而非资源 ACL：除 transfer 的 public 目标行外，未接
  `resource_permissions` / `agent:update` / `agent:fork` 等 workspace 权限码；
  未实现 admin 覆盖删除的双重确认、删除他人会话影响拦截、
  `acknowledgeForeignContent`、team pin 释放与 `pinned` 更新、可见性切换时
  session group visibility 重挂。
- `ListAgents` 返回完整 Agent 行（基线 `queryAgents` 返回精简投影并做 inbox
  normalization/heteroType/isInbox）；不支持 createdAt range 过滤与 `rankAgents`；
  `include_virtual=true` 时当前实现不再按 inbox 单独过滤。
- Transfer 同步重写迁移行（无异步 history backfill job，也不返回 transferJobId；
  pending job 仅作守卫）。未迁移 expertise/documents/VFS/spaces/connectors/
  knowledge mounts/quota bindings；topic/task document links 直接清理，task
  checkpoint config 不 remap；不投递 transfer 通知/失效 resource transfer request。
- Trash/purge 仅覆盖 agent + topics/topicless messages + registry；不清理
  agent documents/uploads/storage objects、connectors/webhooks、agent spaces、
  worktree cleanup、share visitor 等外部副作用；不提供回收站 list/count/restore-by-id
  RPC、project/visibility side filter 或按 `deleted_by_user_id` 的逐项
  restore/purge 守卫（`EmptyAgentTrash` 对 member 做了 deleted-by 过滤）。
- Duplicate 只复制 agent 配置，不复制会话历史（无 async copy job）；不执行
  `agent:fork` RBAC 能力检查，仅要求当前 scope 写权限。
- AgentAccount 不实现 provider 注册表 `provision`（不会拒绝 managed provider /
  自动推断 capabilities）；不实现 managed provider 的 metadata 写保护、wake
  settings zod schema 校验；不实现 email/inbox RPC、provider send/release 调用、
  inbound 路由无作用域查询（`findByRoutingKey` / `isRoutingKeyHeld` /
  `findByIdUnscoped` / `findForInboundVerification`）；不暴露 `getCredential` 解密
  API（store 仅保留 scoped `GetCredentialCiphertext` 供内部/测试）。
- 未修改既有 Node 源码、`packages/**` 或数据库迁移。
