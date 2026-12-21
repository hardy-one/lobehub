# agent/store — Agent / AgentAccount / 生命周期持久化

## 实现范围

- `agent_store.go`：`public.agents`
  - `Create`：显式写入所有可写列，tags 默认 `[]`、params 默认 `{}`、
    opening_questions 经 `jsonb_array_elements_text` 写成 text[]；未提供列保持 NULL；
    时间列由注入 clock 写入。
  - `GetByID` / `GetBySlug` / `GetTrashedByID` / `ResolveIDBySlug`：作用域 + `is_deleted IS NOT TRUE`
    （trashed 版本仅 `is_deleted = true` 且 includeTrashed 作用域）。
  - `List` / `Count`：关键字 `title/name/description ILIKE`、tag JSONB `@>`、
    `include_inbox`/`include_virtual` 过滤；`updated_at DESC, id ASC` 排序；
    `LIMIT`/`OFFSET` 分页并返回总数。
  - `Update`：三态 patch（含 `Pinned`）；字符串/JSON/JSON 数组可清为 SQL NULL
    （opening_questions 空列表写空数组）；无字段返回 `ErrInvalidInput`。
  - `RenameSlug`：唯一索引冲突映射 `ErrAgentSlugConflict`。
  - `SetVisibility` / `SoftDelete` / `Restore`：作用域内更新，restore 前需匹配
    `is_deleted = true`；`SoftDelete`/`Restore` 委托生命周期批量实现，级联 topics /
    topicless messages 与 `trash_items` 注册。
- `agent_transfer_store.go`：`AgentStore.TransferAgents`
  - 单事务 `FOR UPDATE` 装载可见 live agents；守卫 pending history job（junction /
    copy payload / transfer remap payload）、share、owned group、可选 foreign-content
    （session/topic/comment/message/thread/task 作者非调用者）。
  - 目标 scope slug 冲突按 `-1..-99` 解析；目标 workspace 清洗 `agency_config`
    设备绑定（仅允许 public 或目标 owner 自己的设备，非法 fixed device 降级
    `member`）；写回 `user_id`/`workspace_id`/visibility，清 `pinned` 与
    `session_group_id`。
  - 迁移 sessions/agents_to_sessions（保留仍承载其他行的 shell 并解绑）、topics
    （message/comment/mention、held session 解绑）、messages 及 message child
    tables、threads（跳过留在存活 topic 的线程）、agents_files/knowledge_bases、
    cron/bot providers、tasks + children + briefs、label/group links 清理；保留
    `updated_at` 语义；按目标身份清理/写入 `resource_permissions`；同事务调用
    `agent_rehome.go` 完成 quota/connector/expertise/document/space/topic-task
    document junction 跨域 rehome。
- `agent_rehome.go`：跨域 rehome 事务辅助。
  - `TransferAgents`：expertise bindings 迁移 + 独占域/insights/runs 迁移；
    connector 凭据剥离与 agent-owned row/tool 迁移、mounted base row 解挂；
    `agent_documents` dedicated provenance（agent-document/skill-management 模板，
    无外部 agent/topic/task 消费者）连同 documents/history/文档树迁移，associated
    解绑，duplicate binding 合并，slug 冲突置空，topic/task document junction 按
    文档是否迁移分裂；agent space 迁移并解绑未迁移文档；quota binding 与目标用户
    独占 provider account 迁移。
  - `AcceptOwnershipTransfer`：quota binding/独占 account、label assignment/独占
    label、agent space、knowledge/file mount（detach 不可见 + 保留项重归属/合并）、
    connector（凭据剥离/解挂）、expertise（独占域重归属/共享域解绑）、documents
    （dedicated + history 重归属，associated 可见性判定/合并）全部在同事务内完成。
- `agent_trash_cleanup.go`：trash/purge 外部副作用。
  - `TrashAgents` 写入 `ownedWorktrees.cleanup={state:'pending',trigger:'trashed'}`
    （running/waitingForHuman/`runningOperation` hold 除外），删除
    `inbound_webhooks`；`RestoreAgents` 取消本次 trash 写入的 pending cleanup。
  - `PurgeAgents` 在 worktree cleanup 仍等待设备（<30 天）时返回
    `ErrAgentWorktreeCleanupPending`；清理 agent_documents + 无其他 binding 的
    documents、share visitor 上传、unreferenced tool-result 图片与
    agent-document 文件（chunks/embeddings/mirror documents/async tasks/
    global_files），删除 agent spaces、解挂其他成员 mounted connector，并经
    `FileObjectDeleter` 删除释放对象；对象删除失败回滚为
    `*FileObjectCleanupError`（`ErrAgentFileObjectCleanup`）供重试。
- `agent_trash_store.go`：`TrashAgents`/`RestoreAgents`/`PurgeAgents`/`EmptyTrash`/
  `GetTrashedByIDs`/`ListTrashRoots`/`TrashRootDeletedBy`
  - `TrashAgents` 单事务先做 pending job 守卫，stamp agents、live topics（排除
    share visitor）与 topicless messages，写 `trash_items` 根（meta
    avatar/backgroundColor/childCount[/private]、title name→title、30 天
    expires_at）及 topic/message children；同时记录 worktree cleanup 并删除
    inbound webhooks。
  - `RestoreAgents` 清 agents 与登记 children 的软删列、删除根（FK 级联 children）
    并取消本次 trash 写入的 pending worktree cleanup。
  - `PurgeAgents` 锁定 trashed rows 后执行 `agent_trash_cleanup.go` 的全部外部副
    作用清理，再删除 agent、registry、源 permissions 与空 session shell；先解绑
    存活 topic 下他人 messages/threads 的 `agent_id`，避免 FK 级联误删。
  - `EmptyTrash` 按 scope；`deletedByUserID` 非空时只清该成员删除的根（workspace
    member），空值清全部可见根（owner/admin）。
  - `TrashRootDeletedBy` 读取 `trash_items` 根（`COALESCE(deleted_by_user_id,
    user_id)`）供 app 层 `deleted_by_user_id` 守卫使用。
- `agent_agency_config.go`：workspace device-binding 清洗（镜像
  `utils/agencyConfigDevices.ts`），供 transfer/duplicate 复用。
- `agent_lifecycle_helpers.go`：事务、批量 id、scope 谓词、`rowExists`、
  `queryStringColumn` 等内部辅助。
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
| `AgentStore.TransferAgents` / `agent_rehome.go` | `repositories/agentTransfer/index.ts`、`models/agent/transfer.ts`、`transferOwnership.ts`、`utils/agent{Connectors,DocumentsOwnership,Expertise,KnowledgeMounts,LabelsOwnership,QuotaBindings,SpaceOwnership}.ts` |
| `AgentStore.TrashAgents` / `RestoreAgents` / `PurgeAgents` / `EmptyTrash` / `agent_trash_cleanup.go` | `apps/server/src/services/trash/{index.ts,handlers/agent.ts}`、`models/agent/trash.ts`、`models/trash.ts`、`repositories/agentStorageRelease/index.ts`、`repositories/agentDocument/index.ts`、`repositories/fileDeletion/**`、`services/worktreeCleanup/index.ts`、`utils/agentSpaceOwnership.ts` |
| `AgentStore.SanitizeAgencyConfig` | `utils/agencyConfigDevices.ts:46-130`、`models/agent/create.ts:134-145` |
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
  - 生命周期 sentinel（非 SQL 冲突）：`ErrAgentTransferInProgress` /
    `ErrAgentCopyInProgress` / `ErrAgentOwnedGroup`、`ErrAgentSharedTransfer`、
    `ErrAgentForeignContent`、`ErrAgentWorktreeCleanupPending`、
    `ErrAgentFileObjectCleanup`（`*FileObjectCleanupError`）。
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
- `agent_lifecycle_store_test.go`：真实 PG 覆盖 personal↔workspace transfer
  cascade（slug 冲突、session/topic/message/thread/task/brief/cron/bot provider、
  held session 解绑、device 清洗、目标 permission）、workspace→personal 清理
  permission/topic comments、pending transfer/copy/remap、share、owned group、
  foreign content 与批量回滚、trash 注册 meta/children/30 天过期、restore 清理、
  purge 级联并解绑存活 topic、member vs owner empty-trash、private 可见性隔离。
- `agent_rehome_store_test.go`：跨 scope transfer 的 quota/label/space/knowledge
  mount/connector/expertise/document/junction 迁移与 slug 冲突、备用 scope 不变、
  trigger 故障回滚与重试；同 workspace handover 的 quota/label/space/mount
  detach+merge/connector/expertise/document rehome 与回滚重试。
- `agent_trash_cleanup_store_test.go`：trash 注入 worktree pending cleanup、删
  inbound webhooks、restore 取消 cleanup；purge 对 agent document/shared
  document/tool-result/share visitor/agent space/connector 的清理、30 天 worktree
  阻断、对象 deleter 失败回滚与健康重试、共享资源保留、NotFound 幂等；以及
  `TrashRootDeletedBy`/`ListTrashRoots` scope 隔离与 EmptyTrash 分侧。


## 域 C 资源 Store（LOBE-761）

- `agent_document_store.go`：`AgentDocumentStore` 操作 `public.agent_documents`
  JOIN `public.documents`；`Create`（新建 backing document + binding 或
  `document_id` 幂等关联）、`GetByID`、`List`（agent/document/template/policy/
  source_type/keyword/deleted 过滤 + 分页 + total）、`Update`（同事务双表 patch，
  先单独 builder 避免跨语句 placeholder 复用）、`SoftDelete`/`Restore`；作用域
  同时校验 binding、document 可见性、agent 可见/未删。
- `agent_share_store.go`：`AgentShareStore` 操作 `public.agent_shares` /
  `public.agent_share_grants`；创建幂等（`ON CONFLICT (agent_id) DO NOTHING`、
  advisory lock 种子 slug）、visibility/config/slug 更新（slug 全局唯一与保留词）、
  `DeleteShare`、`GrantDirect`（agent 行锁 + 仅恢复 revoked）、`ListGrants` 分页/
  revoked、`RevokeGrant`；访问解析 `GetShareForAccessByID`/`BySlugOrID`（忽略
  caller scope、拒绝 deleted agent）与 `HasLiveGrant`。
- `agent_label_store.go`：`AgentLabelStore` 操作 `public.agent_labels` /
  `public.agent_label_assignments`；CRUD + 名称唯一冲突映射、`ListLabels`
  按 scope/query/archived/分页与相关性 usage_count（可见 listed agents 子查询）、
  `SetAgentLabels`（事务校验全部 label 存在再替换、archived 新分配过滤、保留既有）、
  `ToggleAgentLabel`、`ListAssignments` 过滤/分页。
- 冲突/错误新增 sentinel：`ErrDocumentBindingConflict`、`ErrLabelNameConflict`、
  `ErrLabelNotFound`、`ErrLabelArchived`、`ErrShareSlugConflict`，分别由
  `mapDBError` 的约束名映射与 app 层语义映射；Postgres UPDATE 的 SET 列不带表别名。

测试：`agent_document_store_test.go`、`agent_share_store_test.go`、
`agent_label_store_test.go` 覆盖 personal/workspace 作用域、CRUD/分页/过滤、
跨用户/跨 workspace/隐藏 private agent、唯一冲突/保留 slug/archived 复用、
幂等关联、软删/恢复、share grant 恢复/revoked/级联、label 分配替换/toggle/
archived/usage 可见性/删除级联与 nil DB/canceled context。

## 域 D 配额与调度 Store（LOBE-768）

- `agent_quota_store.go`：`AgentQuotaStore` 操作 `agent_quota_windows` /
  `agent_quota_snapshots`；provider account 可见性校验（personal user+NULL；
  workspace workspace + public/own private）；window 自然键 upsert
  （`GREATEST(peak)`、`COALESCE(rate_limited_at)`、保留 `created_at/accessed_at`）、
  list 过滤/分页/总数；snapshot append、时间序列列表与 `DISTINCT ON` latest bucket；
  device 归属校验；numeric/bigint 以 `::double precision`/`sql.NullInt64` 扫描。
- `agent_quota_ledger_store.go`：`AgentQuotaStore` 的 calibration/ledger/summary；
  calibration 创建/latest（无行返回 nil）/分页列表；ledger 幂等 insert
  （`ON CONFLICT (external_event_id) WHERE external_event_id IS NOT NULL DO NOTHING`），
  同 scope replay 返回既有行、跨 scope 冲突 `ErrQuotaLedgerEventConflict`；
  provenance 链接通过可见性标量子查询保留或写 NULL；list/summary 额外加
  `ledgerAccountVisibilityCondition`（workspace 隐藏他人 private account 与未归属
  他人行）；summary 仅聚合已上报 cost/token。
- `agent_cron_job_store.go`：`AgentCronJobStore` 操作 `agent_cron_jobs`；创建校验
  agent/group 可见且 live、cron/timezone/conditions、remaining=max；读取/列表 JOIN
  `agents` 套用可见性/live 谓词；更新三态 patch、pattern/timezone 变化清
  `last_executed_at`、max 变化重置 remaining；Pause/Resume（耗尽 →
  `ErrCronJobExhausted`，reset 归零并重算 remaining）；Delete 软删并禁用；
  agent/group 删除 FK 级联。
- `agent_history_job_store.go`：`AgentHistoryJobStore` 操作
  `agent_history_jobs` + `agent_history_job_{agents,groups,topics}`；创建单事务
  校验 target scope 的 agent/group/topic/session、去重/计数/payload，插入 job 与
  junctions，回滚原子；Get/List 按 source/target user+workspace 双作用域并批量加载
  关联；`UpdateStatus` 行锁 + pending→completed/进度单调/`completed_at`；
  `PrioritizeTopic` 仅 pending；Delete 级联 association，agent/group/topic 删除仅
  级联 junction 保留 job 历史。
- `db.go` 新增 `scopedRowCondition` / `scopedVisibilityCondition` /
  `scopedLiveCondition` 与 nullable int/int64/float64/JSON 辅助；`errors.go` 新增
  `ErrQuotaWindowConflict` / `ErrQuotaLedgerEventConflict` / `ErrCronJobExhausted` /
  `ErrHistoryJobAssociationConflict` / `ErrHistoryJobInvalidState` 与约束名映射、
  `conflictError`/`stateError` 辅助。

测试：`agent_quota_store_test.go`、`agent_cron_job_store_test.go`、
`agent_history_job_store_test.go` 覆盖窗口/快照/校准/ledger/summary、幂等与冲突、
跨 user/workspace/private account/agent 隔离、时间窗口/状态约束、cron 启停与
耗尽重置、history 状态机/关联/优先/删除与 FK 级联、账户删除 SET NULL/CASCADE。

## 域 E Operation / Intervention / Resolution Store（LOBE-775）

- `agent_operation_store.go` / `agent_operation_validation.go`：`AgentOperationStore`
  操作 `public.agent_operations` 全列；显式 id 幂等创建、空 id 生成 `op_<uuid>`、
  idle→running 初始化与身份冲突；读取按 personal user+NULL workspace 或 workspace
  同 workspace 的 creator / 可见 live agent；创建校验 agent/topic/thread/task/
  chat-group/parent-operation 引用。`UpdateStatus` 行锁实现 live/terminal 状态机、
  stale `expected_status`、终态默认 reason/time、重复终态幂等、错误终态 payload
  冲突与汇总字段 patch；`List` 支持状态、关联 id、trigger/model/provider、四组
  时间范围与 limit/offset/total。
- `agent_intervention_store.go` / `agent_intervention_validation.go`：完整 sealed
  batch 创建、source/kind/surface/eligibility/approval-mode、64 hex revision/
  review-token hash、allowed actions、sanitized request、safe_single_binary 与
  heterogeneous provider 校验；runtime batch 仅挂在 `waiting_for_human` operation；
  batch identity 幂等/冲突；Get/List 经 operation 作用域过滤并提供 status/source/
  kind/tool/resolution/time 过滤；`Cancel` 行锁 + 乐观 version，pending→cancelled
  幂等，其他状态拒绝。
- `agent_intervention_resolution_store.go` / `agent_intervention_scan.go`：
  `ResolveBatch` 单事务锁定可见 operation 与 batch，校验 sealed snapshot、完整
  expected versions/hashes、single/selected/all、pending/deadline 与逐项 action；
  以 request id 幂等重放或冲突，插入 resolution 全列（owner 与 actor 分离），更新
  目标项 `resolved`/`cancelled`、resolution 关联、时间与 version。分辨率支持
  Get by id/request id 与 List 过滤分页。
- `errors.go` 新增 `ErrOperationConflict` / `ErrOperationInvalidState` /
  `ErrInterventionIdentityConflict` / `ErrInterventionInvalidState` /
  `ErrInterventionResolutionConflict`，映射 operations pkey、intervention 四个
  唯一键与 resolution request unique。

测试：`agent_operation_store_test.go`、`agent_intervention_store_test.go` 覆盖
personal/workspace 隔离、幂等/冲突/状态机、过滤分页、跨 scope 引用、batch 解析/
选择/action/version/deadline、resolution 关联与 owner/actor、取消、workspace
协作、操作删除 FK 级联与取消上下文。

## 域 F AgentEval Store（LOBE-782）

- `agent_eval_types.go` / `agent_eval_scope.go`：`AgentEvalStore` 全实体输入/记录；
  personal/workspace scope + global system 读谓词、mutable 写谓词；agent/topic/
  thread/test-case/environment/experiment/run 可见性引用校验；fixed Lobe Bench
  dataset 检测；JSON 编码（1 MiB 上限）与 pgvector 文本编解码。
- `agent_eval_benchmark_store.go`：`agent_eval_benchmarks` / `agent_eval_datasets`
  全列 CRUD、keyword/benchmark/source_experiment/include_system 列表与 total；
  scoped identifier partial unique；system/固定 Lobe Bench 行写保护；固定
  benchmark 删除前 active-run 守卫与 dataset detach，regular benchmark 依 FK
  级联；dataset 引用校验与固定配置守卫。
- `agent_eval_environment_store.go`：`agent_eval_environments` CRUD/过滤/分页；
  `agent_eval_test_cases` 单条/批量事务、指定 dataset 可写性、environment 可见性、
  sort_order 自动补号、retired 过滤、JSONB content 浅合并、固定 dataset 规则与
  FK 级联删除。
- `agent_eval_experiment_store.go`：`agent_eval_experiments` +
  `agent_eval_experiment_benchmarks` 事务创建/幂等、benchmark 可见性校验、关联
  替换/add/remove、详情加载 benchmarks/datasets/runs、删除 detach 或
  `delete_runs`（active 守卫 + runs 级联）。
- `agent_eval_run_store.go`：`agent_eval_runs` 创建/父 run fork 继承/显式 id
  幂等（canonical JSON 比较）、filters/分页、idle-only identity patch、run 状态机
  （stale expected、幂等、started_at 单调）、删除 FK 级联；`agent_eval_run_topics`
  复合主键关联、按 run/case/topic/status 过滤、test case 必须属于 run dataset、
  状态机、结果查询（按 test case sort_order）。
- `agent_eval_memory_store.go`：`agent_eval_memories` UUID CRUD、run/topic/thread
  可见性、attempt/layer/source/keyword/include_removed 过滤分页、tags/payload/
  metadata JSON、embedding vector(1024) 写入/读取、removed_reason 更新与 run FK 级联。
- `errors.go`：新增 `ErrEvalIDConflict`、`ErrEvalIdentifierConflict`、
  `ErrEvalAssociationConflict`、`ErrEvalInvalidState`、`ErrEvalFixedDataset`，并映射
  eval 主键、scoped identifier unique 与 junction/run-topic 复合主键。

测试：`agent_eval_store_test.go`、`agent_eval_run_memory_store_test.go` 覆盖九表
CRUD/过滤/分页、system/固定 dataset、identifier/ID 冲突、experiment-run-case 关联
与状态机、fork、memory 向量与 removed 过滤、跨 user/workspace/agent/topic 隔离、
唯一/复合主键冲突、benchmark/dataset/experiment/run/testcase FK 级联与空结果。

## 域 G 管理收尾存储（LOBE-817）

- `agent_manage_store.go`：`UpsertGeneralAccess` / `RemoveResourcePermissions`；
  `CreateIfAbsent`（builtin/platform 幂等插入）；`MigrateLegacyInboxAgent`；
  `RankAgents`；`GetDeleteImpact`；`GetGroupMembershipImpact`（隐藏群隐藏身份但
  计入守卫）；`QueryAgentsBoundToDevice`；`CreateAgentOnly`（单事务创建 + 入群 +
  默认权限）。
- `agent_ownership_store.go`：`GetOwnershipTransferRequest`、
  `CreateOwnershipTransferRequest`（过期旧 pending、7 天 TTL、唯一冲突映射
  `ErrTransferRequestPending`）、`AcceptOwnershipTransfer`（锁请求/agent/recipient
  成员，过期/已解决/陈旧 owner 分类，pending job/share/owned group 守卫，private
  agent group/project/task 解绑，设备绑定清洗，cron/bot 重归属+禁用，请求置
  accepted）；`TrashAgents` 与跨 scope `TransferAgents` 同步取消 pending handover。
- 测试：`agent_management_store_test.go` 覆盖 rank/delete impact/group impact/
  pinned/device query/create only/builtin/legacy inbox/ownership request + handover
  的成功、越权、冲突、过期、陈旧与跨作用域路径。

## 域 G（续）FTS Sync Outbox Hooks（LOBE-819）

`agent/store` 通过 `fts_outbox.go` 复用 `internal/platform/ftsoutbox`，在
`TransferAgents` 与 `PurgeAgents`/`EmptyTrash` 的现有事务内补齐 conversation 实体的
FTS outbox 入队，不改变任何 RPC/应用层语义：

- `moveTransferTopics` / `moveTransferMessages`：先以 `FOR UPDATE` 读取旧搜索快照，按
  基线规则比较 `user_id`/`workspace_id`（变化 0）、`session_id`、`agent_id` 等搜索列
  （变化 10）以及消息可搜索性；同一 `(entity, id)` 只保留最低 priority。
- `purgeAgentsTx`：`UPDATE messages SET agent_id = NULL` 用 `RETURNING` 捕获实际行，
  可搜索消息入队 10（tool/空白排除）；`DELETE FROM agents` 前用
  `ftsoutbox.CollectCascadeTx` 展开 agents → topics/threads/message_groups → messages
  的 FK 级联，删除后同事务入队 topics/messages 0。
- `TrashAgents` / `RestoreAgents` 仅更新 `deleted_at`、`is_deleted`、`updated_at`，
  v2 基线消息/主题触发器列不含这些列，因此与基线一致不入队。
- 真实 PG `fts_outbox_test.go` 覆盖 purge（含 detach 10、cascade 0、tool 排除）、
  transfer（ownership 0、tool 排除）以及故障触发器下 purge/transfer 全量回滚。

### 跨域 Trash 端口与 purge 清理（LOBE-824）

- `internal/domain/agent/wiring/trash_port.go` 实现 `conversation.TrashDomainPort`
  （`Supports("agent")`）：`TrashResources` 调 `AgentStore.TrashAgents`（已入 bin 重试
  经 `GetTrashedByIDs` 幂等收敛）、`RestoreRoot` 调 `RestoreAgents`、`PurgeRoot` 调
  `PurgeAgents`；`agent/store` 错误映射为 `conversation.ErrTrashNotFound` /
  `ErrTrashResourceInvalid` / `ErrTrashPurgeBlocked`。
- `purgeAgentsTx` 在既有 agent/topic/message registry 清理之外，补齐 agent 名下 topics
  关联的 `trash_items` 行清理：`thread`（`agent_id` 或 topic）、`topicComment`
  （topic_comments.topic_id）、`topicDocument`（`meta->>'topicId'`），避免独立入 bin
  的 conversation 子项在 agent purge 后残留为孤儿 root；FK 级联仍删除源表行。
- 真实 PG 覆盖：`conversation/api/unified_trash_pg_test.go`
  `TestUnifiedTrashAgentPurgeCleansCrossDomainRegistry`（agent 源行、topic/thread/
  topic_comment/topic_document、resource_permissions 与全部跨域 registry 行归零）。
