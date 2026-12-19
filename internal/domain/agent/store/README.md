# agent/store — Agent / AgentAccount 持久化

## 实现范围

- `agent_store.go`：`public.agents`
  - `Create`：显式写入所有可写列，tags 默认 `[]`、params 默认 `{}`、
    opening_questions 经 `jsonb_array_elements_text` 写成 text[]；未提供列保持 NULL；
    时间列由注入 clock 写入。
  - `GetByID` / `GetTrashedByID` / `ResolveIDBySlug`：作用域 + `is_deleted IS NOT TRUE`
    （trashed 版本仅 `is_deleted = true` 且 includeTrashed 作用域）。
  - `List` / `Count`：关键字 `title/name/description ILIKE`、tag JSONB `@>`、
    `include_inbox`/`include_virtual` 过滤；`updated_at DESC, id ASC` 排序；
    `LIMIT`/`OFFSET` 分页并返回总数。
  - `Update`：三态 patch；字符串/JSON/JSON 数组可清为 SQL NULL（opening_questions
    空列表写空数组）；无字段返回 `ErrInvalidInput`。
  - `RenameSlug`：唯一索引冲突映射 `ErrAgentSlugConflict`。
  - `SetVisibility` / `SoftDelete` / `Restore`：作用域内更新，restore 前需匹配
    `is_deleted = true`。
- `agent_account_store.go`：`public.agent_accounts`
  - 作用域 = 账号自身 personal/workspace 作用域 + `EXISTS` 所属 agents 可见且未软删
    谓词（personal 按双方 user + workspace_id IS NULL；workspace 按账号
    workspace_id 与 agent workspace_id + visibility-aware）。
  - `CreateAccount` / `GetAccount` / `ListAccounts` / `UpdateAccount` /
    `SetCredential` / `RevokeAccount` / `GetCredentialCiphertext`。
  - 投影显式选择 `(credentials IS NOT NULL) AS has_credential`，从不返回密文列；
    `GetCredentialCiphertext` 是唯一读取入口。
  - `ListAccounts` 支持 agent_id/kind/provider/live_only 过滤与分页；
    `live_only` 仅保留 `status IN ('active','provisioning')` 且
    `kind IN ('mail','wallet','service')`（排除遗留 phone）。
  - `RevokeAccount` 置 `status='revoked'`、stamp `revoked_at`/`updated_at`，默认清空
    `credentials` 与 `credential_hint`；partial unique 索引释放 routing key。
  - `UpdateAccount` 的 SET 列不带别名前缀（Postgres 语法），WHERE/RETURNING 使用
    `AS a` 别名。
- `db.go`：`Optional` 三态 patch、`queryBuilder`、时钟/JSON/字符串/时间辅助、
  `MembershipStore.ActiveRole` / `IsActiveMember`（活跃 `workspace_members`）。
- `records.go`：store options、输入/输出记录与 `AgentUpdate.Empty` /
  `AgentAccountUpdate.Empty`。

## 基线映射

| Store 方法 | 基线模型/路由 |
| --- | --- |
| `AgentStore.Create` | `packages/database/src/models/agent/create.ts:21-68`（`stripReservedSlug`/`create`） |
| `AgentStore.List` / `Count` | `packages/database/src/models/agent/list.ts:159-300`（`buildQueryAgentsWhere`/`queryAgents`/`countAgents`） |
| `AgentStore.GetByID` / `ResolveIDBySlug` | `agent/index.ts:166-186`、`agent/find.ts:318` |
| `AgentStore.Update` | `agent/update.ts:136-153`（`update`，粗粒度替换 JSON） |
| `AgentStore.SetVisibility` | `agent/update.ts:244-292`（`setVisibility` 的 SQL 写侧） |
| `AgentStore.RenameSlug` | `agent/update.ts:582-616`（`updateSlug` 的 SQL 写侧） |
| `AgentStore.SoftDelete` / `Restore` | `agent/trash.ts:19-61`（`softDelete`/`restore`） |
| `AgentAccountStore.CreateAccount` | `models/agentAccount.ts:183-209` + `services/agentIdentity/index.ts:167-215` |
| `AgentAccountStore.UpdateAccount` | `models/agentAccount.ts:211-223`（`update`） |
| `AgentAccountStore.SetCredential` | `models/agentAccount.ts:225-245`（`setCredential`） |
| `AgentAccountStore.RevokeAccount` | `models/agentAccount.ts:247-267`（`revoke`） |
| `AgentAccountStore.ListAccounts` | `models/agentAccount.ts:269-315`（`query` + `findById`） |
| `AgentAccountStore.GetCredentialCiphertext` | `models/agentAccount.ts:317-340`（`getCredential` 的密文读取部分） |
| 作用域谓词 | `utils/workspace.ts:88-206`、`utils/agent-access.ts:15-70` |

## 错误映射

- `23505` / `23P01` → `ErrConflict` + 具体 sentinel：
  - `agents_pkey` → `ErrAgentIDConflict`；
  - `agents_slug_user_id_unique` / `agents_slug_workspace_id_unique` → `ErrAgentSlugConflict`；
  - `agent_accounts_provider_identifier_unique` → `ErrAccountRoutingConflict`；
  - `agent_accounts_agent_kind_provider_identifier_unique` → `ErrAccountAgentConflict`。
- `23503` → `ErrReferenceViolation`；`23502/23514/22001/22003/22P02/...` → `ErrInvalidInput`。
- 作用域查询无行 → `ErrNotFound`；无活跃成员 → `ErrNotMember`；缺 workspace →
  `ErrScopeMismatch`；未提供可选 JSON 字段集合/空 patch → `ErrInvalidInput`。
- `Error.Error()` 只包含操作、分类、SQLSTATE 与 constraint 名，不包含 SQL 文本、
  绑定值或原始驱动消息。

## 测试矩阵（真实 PG）

- `agent_store_test.go`：personal 创建/读取/更新/清空/重命名/软删/恢复、跨用户隔离、
  slug 与主键冲突、workspace visibility 隔离、跨 workspace 隔离、发布/私有切换、
  trash 可见性、list keyword/tag/inbox/virtual/分页/总数、nil DB/空用户/取消上下文。
- `agent_account_store_test.go`：personal 生命周期、默认状态/默认 JSON、跨用户隔离、
  更新/清空、credential 密文读写与 hint、保留/清除撤销、唯一冲突与撤销后 routing key
  复用、workspace public/private agent 可见性与废弃 agent 隐藏、list 过滤与
  live_only（排除 revoked/suspended/phone）、分页、错误与 nil DB。
