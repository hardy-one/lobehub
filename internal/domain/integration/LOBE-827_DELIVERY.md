# LOBE-827（L3 integration 应用层收尾）交付报告

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-closure-ak`
- 分支：`refactor/native-layer3-integration-closure-ak`（未 push）
- 主线基线：
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支
  `refactor/native-backend`），基线 SHA
  `979b64ef489dd9f7bb8c9daeb4e29ead7c3c825b`
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准 `5270b46b30a`）
- 实现 commit：
  `4336815655dd77e4a8b10a5646e88f824a0be277`
  `✨ feat(integration): close integration application layer gaps (LOBE-827)`
- 本交付报告随后作为 docs commit 落在同一分支；最终 HEAD 以 `git log -1` 为准。
- 来源审计：`docs/development/native-layer3-completion-audit.md` §7.6 / G-1、G-3、G-6、
  G-8、G-10。

## 2. 范围与缺口映射（缺口 → 实现 / 延后 + 原因）

### 2.1 MCP Elicitation 持久化与远程交互（G-1）

| 缺口 | 状态 | 实现 / 延后说明与证据 |
| --- | --- | --- |
| PG/Redis `ElicitationStore` | 已实现（Redis） | 新增 `internal/platform/redis/mcpelicitation`：`mcp:elicitation:v1:<id>`（ScopeIntegrations）、版本 CAS Lua、24h TTL、opaque base64 payload、禁用/损坏 fail-closed；`app.NewRedisMCPElicitationStore` 把平台错误映射为 `mcp.ErrElicitationNotFound/Conflict`。测试：`mcpelicitation/store_test.go`。PG store 未做（任务允许 PG 或 Redis，Redis 已覆盖跨进程恢复，且不新增表）。 |
| 远程 MCP `input_required` 交互挂起/恢复/超时/取消 | 已实现 | `connector_tool.proto` 新增 `StartConnectorToolCall` / `GetConnectorToolCall` / `ResolveConnectorToolCall` / `CancelConnectorToolCall` 与公开投影 `ConnectorToolElicitation`（不含 `requestState`/答案）；`app/connector_mcp_elicitation.go` 接入 `mcp.Client.StartToolCall/ResumeToolCall`、首胜幂等、decline/cancel/timeout、caller+workspace+connector binding 哈希隔离（跨用户/跨 connector 返回 NotFound）；`mcp` 包新增 `CallOptions.Binding`、binding 校验与 `Get` 到期自动置 `timed_out`。测试：`api/connector_mcp_elicitation_test.go`（真实 PG + 本地 fake Streamable HTTP + 真实 Redis，覆盖跨 handler 恢复、重放不重发、跨用户拒绝、cancel/decline/timeout）。 |
| 与 LOBE-796/806 流程及 edge 装配 | 已实现 | 远程 `CallConnectorTool` 原行为保留；新增交互式 RPC 与默认内存/注入 Redis store；`internal/edge/assembly/runtime.go` 在 `REDIS_URL` 启用时创建 Redis Manager 并注入 `WithMCPElicitationService` / `WithMessaging...`（按配置启用），Runtime.Close 关闭 Manager。 |
| 分布式 Wait 唤醒 worker / gateway / cloud MCP / MCP Apps / Composio | 延后（L4+ / 外部） | 需要 Worker/gateway/外部平台与长连接；当前跨进程通过重新 Get/Resolve/Resume 恢复。README `mcp/README.md` 与集成 README 已说明。 |

### 2.2 Inbound webhook 应用层（G-6）

| 缺口 | 状态 | 实现 / 延后说明与证据 |
| --- | --- | --- |
| `deliveryTargets` 列表 | 已实现 | `ListInboundWebhookDeliveryTargets` RPC + `store.ListDeliveryTargets`：按个人/workspace scope、活跃 user member、active 未 muted agent member、active channel、active 未删 thread 过滤；排除 archived/muted/跨 scope。测试：`api/inbound_webhook_closure_handler_test.go`。 |
| `upsertRoute` / `removeRoute` | 已实现 | `UpsertInboundWebhookRoute` / `RemoveInboundWebhookRoute` RPC + `app/inbound_webhook_routes.go`：按 routeId 或 `(channelId,threadId)` upsert/remove，route id `rt_` 12 hex，20 条上限（rate-limited → ResourceExhausted），同目标冲突、creator 配置权限、workspace non-viewer、channel target 校验、config CAS。 |
| `expectedConfig` stale-edit 冲突 | 已实现 | `UpdateInboundWebhookRequest.expected_config` + `store.UpdateWithExpectedConfig`：JSONB config 相等 + visible status 条件；stale 返回 `ErrWebhookConfigConflict` → Connect AlreadyExists “Webhook configuration changed...”。测试：API stale/匹配 expected_config 双路径；store UpdateWithExpectedConfig。 |
| 维护状态写入 | 已实现 | `RecordInboundWebhookDelivery`（非 event 无操作；delivery 错误集恢复 active/清 last_error）、`RecordInboundWebhookRunStarted`（仅清 wake_cap/insufficient_budget，保留 auth 等）、`UpdateInboundWebhookIfStatus`（status 守卫、kind-aware state merge、maintenance 字段）；测试覆盖状态不匹配 updated=false、event/control、auth 保留。 |
| workspace audit 写入 | 已实现 | `store.AppendWorkspaceAudit` 写 `workspace_audit_logs`；create/update/delete/rotate、route upsert/remove 写 `webhook.created/updated/deleted` 与 direction/kind/action metadata。测试查 audit 行与 metadata。 |
| `listDeliveries` / `sendTest` / receiver / gateway 投递 / maintenance sweep / delivery log cleanup / MCP Events 远端握手 | 延后（L4+ / 外部） | 需要 HTTP receiver、gateway 投递/重试、维护调度与外部平台/远端 MCP；本轮仅交付应用层数据面与 CAS/审计。 |

### 2.3 Connector agent 写路径与 `admins_only` RBAC（G-3）

| 缺口 | 状态 | 实现 / 延后说明与证据 |
| --- | --- | --- |
| agent bind/unbind/copy/mount/unmount | 已实现 | `connector.proto` + `ConnectorService` 新增 5 个 RPC；`store/connector_agent_store.go` 实现 `GetVisibleAny` / `FindScopedByIdentifier` / `UpdateAgentBinding` / `CopyConnectorToAgent`（事务内复制 credentials 密文与 `user_connector_tools`、剥离 `mountedByAgentId`）/ `UpdateMountedByAgent` / `ClearMountedByAgent` / `AgentOwned`；app 层校验 agent 可编辑、私有 connector 仅 creator 的私有 agent、slot 冲突、agent-owned 不可 mount、mount 冲突；unbind 使用 base identifier lock 与冲突检测。测试：`api/connector_agent_closure_test.go`。 |
| `admins_only` member policy RBAC | 已实现 | `connector.proto` 新增 `GetConnectorManagePolicy` / `UpdateConnectorManagePolicy`；`workspaces.settings.connector.memberManage`（默认 all_members）进入 `CanMaintainConnectorWithPolicy` / `CanManageConnectorCredentialsWithPolicy` / `CanChangeConnectorVisibilityWithPolicy` / `CanManageWorkspaceConnectors`；新建 shared/公开写路径与维护/凭据/可见性/删除/状态更新均按 policy 判定，成员仍可创建/管理自己的 private 行；owner/admin 可改 policy 并写 workspace audit `security.policy_updated` metadata（previous/value）。测试覆盖 member/viewer/owner、policy 切换前后、私有行例外与 audit。 |
| 完整 `PermissionEvaluator` agent 编辑矩阵 / device binding 守卫 / Composio / `connectorEval` | 延后（L4+/外部） | agent `existsOwnedById` 语义与 workspace 角色 + creator/owner 规则已落地；更细 agent/resource permission 矩阵、真实 device binding `statPath`/gateway、Composio、eval 数据集隔离需 AgentRuntime/gateway/外部平台。 |

### 2.4 AgentInbox / Messenger（G-8）

| 缺口 | 状态 | 实现 / 延后说明与证据 |
| --- | --- | --- |
| AgentInbox `agent_mails` 内容 join | 已实现 | `agent_inbox.proto` 新增 `GetInboxEntry` / `ListInboxEntries` + `AgentInboxEntry`（正文、subject、to、messageId/providerMessageId、reply_to、attachments、codes）；`store/agent_inbox_runtime_store.go` LEFT JOIN `agent_mails`（仅 source_type=mail），沿用 scope/agent usable 过滤与 keyset 分页。测试：`api/agent_inbox_runtime_closure_test.go`（真实 PG，含跨用户 NotFound、join 字段与 cursor）。 |
| wake claim / release / markWoken / waitConsumedBy | 已实现 | `ClaimInboxWake`/`ReleaseInboxWake`/`MarkInboxWoken`/`MarkInboxWaitConsumed` RPC 与 store：10 分钟 lease 接管过期、read_at 不覆盖、topic 记录、wait_consumed_by JSONB 追加。测试覆盖首次/二次/释放/过期接管/已读拒绝/等待消费标记。 |
| digest claim | 已实现 | `ClaimInboxDigest` RPC/store：仅 `source_type='mail'` 且 `agent_mails.signal_id -> signal_decisions.outcome='defer'`、未读、未认领或 lease 过期、`received_at >= since`、`FOR UPDATE SKIP LOCKED` 分批 oldest-first，默认 limit 30 / lookback 72h；返回带 join 内容。测试覆盖分页与 wake/skip 排除。 |
| 投递/wake 配额 | 已实现 | `CheckInboxWakeQuota` RPC/app：按 `created_at` 窗口 1h 统计 account 与 sender，限额 30 / 5（与基线 `INBOUND_WAKE_LIMITS` 一致）；store `CountRecent` scope-aware。测试覆盖 6 sender 超限、其他 sender 正常、账户 31 超限。 |
| Messenger link token Redis 流程 | 已实现 | 新增 `internal/platform/redis/messengerlink`（AgentRuntime Redis 键 `messenger:link-token:*` / reuse / consumed，默认 TTL 1800s、consumed marker 24h、GETDEL 原子消费、复用 live token）；`messenger.proto` + `MessengerAccountLinkService` 新增 `Issue/Peek/Consume/PeekConsumedMessengerLinkToken` RPC；edge 装配 Redis 启用时注入。测试：`messengerlink/store_test.go` 与 API 测试（真实 Redis + PG，含复用/二次消费/marker/缺失 store FailedPrecondition）。 |
| 真实 IM 平台连接/binder 通知/link code/HTTP 回调/运行时上下文注入/wake 调度 | 延后（L4+ / 外部平台） | 需要 Discord/Telegram/Slack/微信/Lark 等平台连接、binder 回调、信号调度与 AgentRuntime；本轮交付 Redis token 流程与 inbox 数据面/API。 |
| AgentMail helper 查询（findText/secret/hasSent） | 延后（范围外） | 任务明确聚焦 AgentInbox join/wake/digest/quota 与 link token；AgentMail 查询 helper 未暴露 RPC，冻结 schema starred/archived/read 仍无列；README/store README 已记录。 |

### 2.5 Tier 1 工具修复（G-10）

| 缺口 | 状态 | 实现 / 延后说明与证据 |
| --- | --- | --- |
| `group-management.vote` | 已实现 | `tools/group_management.go` 新增 `GroupVoteInput` / `GroupManagementPort.Vote`，校验 question、options（1..20、id 唯一 ≤64、label 必填、description 可选）、voterAgentIds、requireReasoning 默认 true；`agent/wiring/tool_group_management.go` 实现 `GroupManagementAdapter.Vote`：校验 group/成员（缺省取 enabled 成员），在 `signals` 写 pending `source='group-management', type='vote'` 记录并返回 `voteId`。测试：tools 单测 + wiring 真实 PG。 |
| 跨 store 补偿 | 已实现 | `GroupAgentBuilderAdapter`：group/supervisor 创建失败硬删新建 agent/group；batchCreateAgents 失败回滚本批新建 agents；`NotebookAdapter.CreateDocument` 与 `PlanDocumentAdapter.CreatePlan`（新增 topic 归属校验与 `topic_documents` 关联）关联/更新/读取失败删除文档并清 topic/task 关联。测试：`tools/wiring/integration_closure_pg_test.go` 以 PG trigger 强制失败验证零残留（真实 PG）。 |
| 查询语义 / Work 引用 | 已实现 | `AgentDocumentStore.List` 新增 `MetadataTopicID` 条件，`currentTopic` 过滤下推 SQL（修复分页后过滤）；`WorkStore.IsReferenced` 增加 `agent_delivery_works` 引用；测试覆盖 currentTopic limit=1 新 agent 文档不吞页、被 delivery 引用的 Work 删除返回 conflict。 |
| `agent-documents` Lexical/LiteXML 快照与 modifyNodes | 延后（需 headless editor/runtime） | 现有 `LiteXMLNodeEditor` 端口 fail-closed；生成 editorData/LiteXML 需编辑器协议/worker，按原交付边界延后。 |
| 投票真实成员分发/tally、AgentRuntime/Workflow/市场/媒体/子 Agent/vent/sandbox 等 | 延后（L4+ / 外部） | 依赖 AgentRuntime、外部 runner、市场与沙箱；现保持显式端口 fail-closed，未伪造结果。 |

## 3. 新增/修改关键文件

- Proto 与生成物：`proto/lobehub/v1/integration/{connector_tool,connector,inbound_webhook,agent_inbox,messenger}.proto`
  与 `gen/go`、`gen/ts`、`gen/rust`（`make gen` 重新生成）。
- 平台 Redis：`internal/platform/redis/mcpelicitation/{store.go,store_test.go}`、
  `internal/platform/redis/messengerlink/{store.go,store_test.go}`。
- Integration core：`core/rules.go`（policy/RBAC/private target/binding helpers）。
- Integration store：`store/{connector_agent_store.go,agent_inbox_runtime_store.go,inbound_webhook_runtime_store.go,errors.go,inbound_webhook_store.go}`。
- Integration app：`app/{connector_agent_service.go,connector_mcp_elicitation.go,agent_inbox_runtime_service.go,inbound_webhook_routes.go,connector_service.go,connector_access.go,connector_mcp.go,connector_scope_service.go,connector_tool_service.go,inbound_webhook_service.go,messenger_account_link_service.go,errors.go}`。
- Integration API：`api/{connector_mcp_elicitation_mapping.go,connector_tool_handler.go,connector_handler.go,inbound_webhook_handler.go,agent_inbox_handler.go,messenger_handler.go,messenger_link_token_handler.go,messenger_mapping.go,support.go}`。
- MCP：`mcp/{client.go,tools.go,elicitation_service.go,elicitation_client.go}`。
- Tools / wiring：`tools/group_management.go`、`agent/wiring/tool_group_management.go`、`agent/wiring/tool_group_agent_builder.go`、`agent/store/agent_document_store.go`、`agent/wiring/tool_agent_documents.go`、`knowledge/wiring/{tool_content_documents.go,plan_document.go}`、`workspace/store/work_lookup.go`、`tools/wiring/lobe_agent_adapter.go`。
- Edge 装配：`internal/edge/assembly/runtime.go`（Redis Manager/Redis store 注入与关闭）。
- 测试：新增 `api/{connector_mcp_elicitation_test.go,connector_agent_closure_test.go,inbound_webhook_closure_handler_test.go,agent_inbox_runtime_closure_test.go}`、`tools/wiring/integration_closure_pg_test.go`；更新 `tools/group_management_test.go` 与 wiring 真实 PG 测试。
- 文档：`internal/domain/integration/{README.md,mcp/README.md,app/README.md,api/README.md,store/README.md,tools/README.md}` 与本报告。

## 4. 验收测试矩阵（真实 PG + 本地 fake HTTP/Redis）

- 新 PG 临时库前缀：`lobe_native_integration_{api,store,tools_wiring}_*`，测试结束 DROP 并校验无残留；未触碰 `lobechat_test_hl`。
- 本地 fake HTTP：`api/connector_mcp_elicitation_test.go` 启动 `httptest` fake Streamable HTTP MCP（modern `server/discover` + `input_required` 续跑），无外网。
- 真实 Redis：`redistest.NewEnv` 隔离前缀，覆盖 `mcpelicitation` 与 `messengerlink` store；API 交互 Elicitation/link token 测试注入真实 Redis store。
- 真实 PG 覆盖：
  - Connector agent bind/copy/mount/policy/RBAC/audit（`connector_agent_closure_test.go`）；
  - Inbound webhook targets/routes/expectedConfig/maintenance/audit（`inbound_webhook_closure_handler_test.go`）；
  - AgentInbox mail join/wake/digest/quota/wait-consumed + Messenger link token（`agent_inbox_runtime_closure_test.go`）；
  - Tier1 vote signal、group/notebook/plan 补偿、agent-documents 分页语义、Work 引用守卫（`tools/wiring` 真实 PG 测试）；
  - 原有 LOBE-796/806 远程 MCP、Connector、Webhook、Inbox、Mail、Plugin、Skill、Device 测试全部回归通过。

## 5. 门禁原始输出

在实现 commit `4336815655dd77e4a8b10a5646e88f824a0be277` 的干净 worktree 执行
（完整 PATH：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH`）：

```text
=== HEAD ===
4336815655dd77e4a8b10a5646e88f824a0be277
=== BASE ===
979b64ef489dd9f7bb8c9daeb4e29ead7c3c825b
=== LOAD ===
 04:09:21 up 6 days, 12:47,  4 users,  load average: 8.39, 15.85, 12.86
=== integration tests ===
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	55.185s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.005s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.094s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	26.009s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.050s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	33.806s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/wiring	[no test files]
TEST_EXIT=0
=== go vet ===
VET_EXIT=0
=== golangci-lint integration ===
0 issues.
LINT_EXIT=0
=== go build ===
BUILD_EXIT=0
=== CGO0 go build ===
BUILD_CGO0_EXIT=0
=== make gen-check ===
cd proto && buf generate
sqlc generate
GENCHECK_EXIT=0
=== proto lint/breaking ===
PROTO_EXIT=0
=== platform redis tests ===
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/mcpelicitation	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/messengerlink	0.051s
REDIS_TEST_EXIT=0
=== git status ===
（空）
=== residual integration DB ===
（无输出）
```

附加回归（实现过程中执行）：

```text
$ go test -count=1 ./internal/domain/knowledge/wiring ./internal/domain/agent/store ./internal/domain/workspace/store
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	36.998s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	36.697s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	32.452s
CROSS_TEST_EXIT=0
```

## 6. 未实现项 / 延后清单

- 真实 `lobe-gateway` 路由/设备隧道/Runner/云沙箱、真实外部 IM/邮件/OAuth 平台与网络调用：
  OAuth callback HTTP 路由/token refresh、Discord/Telegram/Slack/微信/Lark 连接与 binder 通知、SMTP/IMAP/Gmail/Outlook、真实 MCP Events 订阅握手/刷新、gateway 投递/重试/测试调用；
- 真实 MCP stdio/cloud/gateway 设备隧道、MCP Apps UI、Composio、分布式 Wait 唤醒 worker；
- Inbound webhook HTTP receiver、`sendTest`、delivery log 清理、maintenance sweep、真实投递到 Channel；
- PostgreSQL 版 `ElicitationStore`（Redis 已交付）；完整 cloud `PermissionEvaluator` 细粒度 agent/resource 编辑矩阵与 device binding `statPath` 守卫、`connectorEval`；
- AgentMail `findTextFromOtherSender` / `findSecretRepeatedFromOtherSender` / `hasSentInThreadTo` helper RPC；
- Tier1 工具投票成员分发/tally、AgentRuntime/工作流/市场/媒体/子 Agent/LiteXML 无头编辑器与 `agent-documents` Lexical/LiteXML 快照生成；
- 未新增表/迁移；新增/修改 proto 已全部 `make gen` 重生成。
