# integration — Device / Connector / InboundWebhook + BotProvider / Messenger / AgentInbox + Plugin / Skill + Connector OAuth / Tools / Scope + AgentMail + Builtin Tools + Remote MCP（L3 integration 域 A/B/C/D/F + ToolRegistry + 多批 Tier 1 / Tier 2/3 工具 + 真实适配器 + MCP 远程接线）

本目录交付 native integration 限界上下文的十七批基础能力（第十七批为 LOBE-827 应用层收尾；第六批为工具注册与首批 Tier 1 工具，
第七批为 agent/skill/project/work 领域第二批 Tier 1 工具，第八批为内容/交互/验证 Tier 1 工具，
第九批为 UI/产物协议 Tier 1 工具，第十批为 Tier 2/3 与网络工具 Runner/Relay 契约，
第十一批为首批六工具的真实领域适配器与组合根，第十二批为远程 MCP 连接/工具调用，
第十三批为第二批工具的真实领域/PG 适配器与组合根，第十四批为第三批内容/交互/验证工具的
真实领域/PG 适配器与组合根，第十五批为第四批 UI/产物协议工具的真实领域/PG 适配器与组合根，
第十六批为 inbound webhook 运行期规则补齐）：

- 第一批（域 A）：`Device` / `DeviceExecGrant`、`Connector`、`InboundWebhook`。
- 第二批（域 B）：`AgentBotProvider` / `SystemBotProvider`、`MessengerInstallation`、
  `MessengerAccountLink`、`AgentInbox`。
- 第三批（域 C）：`PluginService`（legacy `user_installed_plugins` 元数据/安装/启停/卸载）与
  `SkillService`（`agent_skills` / `agent_skill_versions` / `agent_skill_bindings` 库、
  agent 自有技能、不可变版本与绑定）。
- 第四批（域 D）：`ConnectorOAuthService`（`user_connectors.credentials` 内加密 OAuth 账户、
  令牌更新/撤销/过期与账户重命名）、`ConnectorToolService`（`user_connector_tools` 工具元数据
  同步/查询/权限）、`ConnectorScopeService`（私有绑定计数、base identifier claim、运行期
  connector/tool-set 解析、configurable connectors 与 metadata guard）。
- 第五批（域 F）：`AgentMailService`（`agent_mails` 的幂等记录、查询/分页过滤、thread、
  mailbox 计数、accessed_at 已读回执与硬删；依赖 `agent_accounts` / `signals` 作用域校验）。
- 独立 MCP 包（LOBE-796）：`internal/domain/integration/mcp`（含无 I/O `mcp/core`）交付
  Go 原生 MCP JSON-RPC 2.0 客户端（协议版本协商、`tools/list`、`tools/call` 与结果内容
  映射）、Streamable HTTP / 旧版 SSE / stdio 帧传输抽象与 `DeviceStdioRelay` 预留接口，
  以及 Elicitation 挂起/恢复状态机（现代 `input_required`、旧版 `elicitation/create`、
  `-32042` URL）、可注入 `ElicitationStore` + 内存实现、统一错误分类与脱敏。不改既有
  Connector RPC / proto / `gen/` / 数据库迁移；详见 `mcp/README.md`。
- 第六批（ToolRegistry + 首批 Tier 1 工具，LOBE-797）：`internal/domain/integration/tools`
  实现统一 `ToolRegistry`（Manifest / JSON Schema 校验 / 权限 / InterventionPolicy /
  错误分类脱敏 / actor·workspace scope 透传）与 `lobe-calculator`、
  `lobe-knowledge-base`、`lobe-user-memory`、`lobe-message`、`lobe-task`、
  `builtin-goal`（alias `lobe-goal`）六个进程内 Go 工具；执行器只依赖本包定义并注入的
  领域端口，不直接访问 store，未新增 proto/ConnectRPC 服务。详见 `tools/README.md` 与
  `BUILTIN_TOOLS_L_DELIVERY.md`。
- 第七批（第二批 Tier 1 工具，LOBE-801）：`internal/domain/integration/tools` 增加
  `lobe-work`、`lobe-agent-builder`、`lobe-agent-documents`、`lobe-agent-management`、
  Agent Signal 四模式（`agent-signal-review` / `agent-signal-reflection` /
  `agent-signal-feedback-intent` / `agent-signal-skill-management`）、
  `lobe-group-agent-builder`、`lobe-group-management`、`lobe-agent`、
  `builtin-skills`（alias `lobe-skills`）、`lobe-skill-store`、
  `lobe-skill-maintainer`、`builtin-project`；所有执行器仍只依赖本包定义的注入端口，
  `NewBuiltinTools` / `NewBuiltinRegistry` 在缺少任何必需端口时失败。详见
  `tools/README.md` 与 `BUILTIN_TOOLS_AGENT_N_DELIVERY.md`。
- 第八批（内容/交互/验证 Tier 1 工具，LOBE-802）：在 `internal/domain/integration/tools`
  现有 ToolRegistry/Manifest/Schema/权限/InterventionPolicy/错误脱敏/Scope 透传体系上新增
  `lobe-notebook`、`lobe-page-agent`、`lobe-brief`、`lobe-verify`、
  `lobe-acceptance-evidence`、`lobe-self-feedback-intent`、`lobe-activator`、`lobe-creds`、
  `lobe-user-interaction` 九个进程内 Go 工具；每个工具通过独立领域端口注入，不跨域访问
  store，注册进 `NewBuiltinTools`/`NewBuiltinRegistry`（`BuiltinDependencies.ContentInteraction`），
  敏感能力带显式权限/审批策略与脱敏；详见 `tools/README.md` 与
  `CONTENT_INTERACTION_TOOLS_O_DELIVERY.md`。
- 第九批（UI / 产物协议 Tier 1 工具，LOBE-803）：在既有 `tools` 包新增
  `lobe-a2ui`、`builtin-artboard`、`lobe-canvas`、`builtin-dashboard`（alias
  `lobe-dashboard`）、`lobe-attachments`、`lobe-computer-use` 六个 manifest + 执行器 +
  端口契约 + 测试，通过 `BuiltinUIDependencies` 可选注入并注册到
  `NewBuiltinTools` / `NewBuiltinRegistry`；不注册空壳、不伪造执行结果，React
  Inspector/Render 留在 SPA。详见 `tools/README.md` 与 `BUILTIN_TOOLS_UI_DELIVERY.md`。
- 第十批（Tier 2/3 与网络工具 Runner/Relay 契约，LOBE-804）：`internal/domain/integration/tools`
  新增可注入 `RunnerPort` / `DeviceRelayPort` / `HTTPPort` / `SSRFGuard` 与统一
  parked/waiting/timed_out/canceled 结果契约、`AsyncTool.Resume/Cancel`，注册 11 个工具：
  `lobe-remote-device`、`lobe-local-system`、`claude-code`、`builtin-agent-mail`、
  `lobe-mcp-events`、`lobe-cloud-sandbox`、`lobe-browser`、`lobe-image-generation`、
  `lobe-video-generation`、`lobe-web-browsing`、`lobe-webhook`；不实现真实 gateway/设备
  隧道/外部 runner/真实网络，详见 `tools/README.md` 与 `BUILTIN_TOOLS_RUNNER_Q_DELIVERY.md`。
- 第十一批（真实领域适配器与组合根，LOBE-805）：已补齐首批六工具的真实领域/PG
  适配器与 `tools/wiring` 组合根：知识库/记忆适配器位于 `knowledge/wiring`，消息适配器
  位于 `conversation/wiring`，任务/目标适配器位于 `workspace/wiring`，由
  `integration/tools/wiring.NewRegistry` / `NewBuiltinTools` 装配并 fail closed。详见
  `tools/README.md`、`BUILTIN_TOOLS_L_DELIVERY.md` 与 `BUILTIN_TOOLS_WIRING_DELIVERY.md`。
- 第十二批（远程 MCP 接线，LOBE-806）：扩展现有 `ConnectorToolService`，新增
  `SyncRemoteConnectorTools` 与 `CallConnectorTool` 两个 RPC，基于冻结表
  `user_connectors` / `user_connector_tools`（含加密 OAuth accounts）与
  LOBE-796 `mcp` 包完成远程 HTTP/SSE MCP 的 URL/SSRF 校验、KeyVault 凭据解密、
  `tools/list` 同步与 `tools/call` 结果/错误映射；不新增表或字段。详见
  `MCP_REMOTE_CONNECT_DELIVERY.md`。
- 第十三批（第二批工具真实领域/PG 适配器，LOBE-808）：在 `workspace/wiring`、
  `agent/wiring`、`conversation/wiring`、`knowledge/wiring`、`model/wiring` 与
  `integration/wiring` 补齐 `work`、`agent-builder`、`agent-documents`、
  `agent-management`、`agent-signal` 四模式、`group-agent-builder`、`group-management`、
  `lobe-agent`、`skills`、`skill-store`、`skill-maintainer`、`project` 的真实适配器；
  `integration/tools/wiring` 新增 `SecondBatchDependencies`、
  `NewSecondBatchDependencies`/`NewSecondBatchBuiltinTools`/`NewSecondBatchRegistry` 与
  `NewAllBuiltinTools`/`NewAllRegistry`，保留既有首批六工具构造器行为并在依赖缺失时
  fail closed。AgentRuntime/工作流/市场/sandbox/媒体/问答/子 Agent/vent/LiteXML 编辑器
  通过显式端口延后。详见 `tools/README.md` 与
  `BUILTIN_TOOLS_WIRING_AGENT_T_DELIVERY.md`。
- 第十四批（第三批内容/交互/验证工具真实领域/PG 适配器与组合根，LOBE-809）：在
  `knowledge/wiring`、`workspace/wiring` 与新增的 `agent/wiring` 补齐 `notebook`、
  `page-agent`、`brief`、`verify`、`acceptance-evidence`、`self-iteration`、`activator`、
  `creds`、`user-interaction` 的真实领域/PG 适配器；`integration/tools/wiring` 新增
  `NewContentInteractionDependencies`/`NewContentInteractionTools`/
  `NewContentInteractionRegistry` 与 `NewCombinedRegistry`，`NewBuiltinDependencies`
  同时填充 `ContentInteraction`，保留首批六工具构造器行为。详见 `tools/README.md` 与
  `BUILTIN_TOOLS_WIRING_CONTENT_U_DELIVERY.md`。
- 第十五批（第四批 UI/产物协议工具真实领域/PG 适配器与组合根，LOBE-810）：第四批六个工具从
  fake ports 推进到真实领域/PG 适配器：`attachments` 位于 `knowledge/wiring`（解析缓存 + 权限），
  `artboard`/`canvas`/`dashboard` 位于 `workspace/wiring`（新增 `ArtboardStore`、
  `CanvasStore`、`DashboardStore`，复用 `WorkStore`/任务/项目作用域与权限规则）；
  `a2ui`/`computer-use` 以明确端口 + 默认 fail-closed 延迟实现接入，依赖前端协议/sandbox
  runner/gateway 的部分不伪造结果。`tools/wiring` 新增 `WithUI()`、`NewUIBuiltinDependencies`、
  `NewUIBuiltinTools`、`NewUIRegistry` 及可组合选项，默认仍保持首批六工具行为。详见
  `tools/README.md` 与 `BUILTIN_TOOLS_UI_WIRING_DELIVERY.md`。
- 第十六批（inbound webhook 运行期规则补齐，LOBE-811）：补齐 `InboundWebhookService`
  的 per-kind config/state/verification schema 校验、generic identifier 生成/唯一化与
  长度约束、channel delivery/route 作用域与权限校验、create limit（creator/topic/
  workspace 按活跃成员）、wake 配额原子预留/释放与 state merge（含 CAS 缺失 vs 显式
  null）；新增 3 个向后兼容 RPC（`MergeInboundWebhookState`、
  `ReserveInboundWebhookWake`、`ReleaseInboundWebhookWake`）并重生成 Go/Rust/TS
  生成物。不新增表/迁移，不实现 HTTP receiver/gateway 投递。详见
  `INBOUND_WEBHOOK_RULES_DELIVERY.md`。
- 第十七批（应用层收尾，LOBE-827）：
  - MCP Elicitation 持久化：新增 `internal/platform/redis/mcpelicitation`（SHA/版本 CAS、
    24h TTL、opaque payload）与 `app.NewRedisMCPElicitationStore` 适配器；远程 MCP
    `input_required` 通过 `ConnectorToolService` 新增
    `StartConnectorToolCall` / `GetConnectorToolCall` / `ResolveConnectorToolCall` /
    `CancelConnectorToolCall` RPC 支持交互式挂起、跨进程恢复、decline/cancel/timeout
    与首胜幂等；caller/connector binding 哈希校验防止跨作用域读取/操作，公开投影不暴露
    `requestState`/答案。edge 装配在 `REDIS_URL` 启用时注入 Redis store，否则保留内存
    store。同步更新 `connector_tool.proto` 并 `make gen` 重生成三端生成物。
  - Inbound webhook 应用层：新增 `ListInboundWebhookDeliveryTargets`、
    `UpsertInboundWebhookRoute`、`RemoveInboundWebhookRoute`、`RecordInboundWebhookDelivery`、
    `RecordInboundWebhookRunStarted`、`UpdateInboundWebhookIfStatus` RPC；
    `UpdateInboundWebhook.expected_config` 提供 config compare-and-set stale-edit 冲突
    （`CONFLICT`/AlreadyExists）；create/update/delete/rotate/route 写入 workspace audit log；
    route 按 id 或 `(channelId,threadId)` upsert/remove、20 条上限、同目标冲突与 expected
    config CAS。不新增表/迁移。
  - Connector agent 写路径：新增 `BindConnectorAgent` / `UnbindConnectorAgent` /
    `CopyConnectorToAgent` / `MountConnectorToAgent` / `UnmountConnectorFromAgent` 与
    `GetConnectorManagePolicy` / `UpdateConnectorManagePolicy` RPC；copy 复制密文与
    tool catalog、剥离 `mountedByAgentId`；bind/copy/mount 校验 agent 可编辑/私有目标与
    占用槽位；`workspaces.settings.connector.memberManage`（`all_members` / `admins_only`）
    接入所有 connector 维护/凭据/可见性/新建写路径，policy 更新写 workspace audit。
  - AgentInbox / Messenger：实现 `agent_mails` join（`GetInboxEntry`/`ListInboxEntries`）、
    wake claim/release/markWoken（10 分钟 lease）、digest claim（`FOR UPDATE SKIP LOCKED`，
    仅 `signal_decisions.outcome='defer'` 且未读未认领条目）、等待消费标记与 30/小时账户 +
    5/小时发送者配额；新增 `internal/platform/redis/messengerlink` 与
    `Issue/Peek/Consume/PeekConsumedMessengerLinkToken` RPC（token 复用、GETDEL 消费、
    24h consumed marker），edge 装配在 Redis 启用时注入。
  - Tier 1 工具：`lobe-group-management.vote` 改为校验 options/voters 并持久化 pending
    `signals` 记录（返回 `voteId`），tally/member dispatch 留待运行期；group 创建/批量
    创建、notebook 创建、plan/topic_documents 关联失败加入跨 store 补偿；`lobe-agent-documents`
    `currentTopic` 过滤下推 SQL 修复分页语义；Work 删除引用检查覆盖
    `agent_delivery_works`。

## 基线与范围

- 第二批工具真实适配器 worktree：
  `/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-wiring-agent-t`，
  分支 `refactor/native-layer3-integration-tools-wiring-agent-t`，从主线
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`）
  基线 SHA `c00222018c004d63433e8b76f6635ab235ab3723` 创建；未 push。交付报告见
  `BUILTIN_TOOLS_WIRING_AGENT_T_DELIVERY.md`。
- 本次 inbound webhook 规则 worktree：
  `/home/hardy/Workspace/LobeHub/lobehub-native-integration-webhook-rules-w`，分支
  `refactor/native-layer3-integration-webhook-rules-w`，从主线
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`）
  基线 SHA `c00222018c004d63433e8b76f6635ab235ab3723` 创建；未 push。交付报告见
  `INBOUND_WEBHOOK_RULES_DELIVERY.md`。
- 远程 MCP 接线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-mcp-connect-s`，
  分支 `refactor/native-layer3-integration-mcp-connect-s`，从主线
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`）
  基线 SHA `6d2a5822be9d8ad0f34bced2b966c527311fdfc8` 创建；未 push。交付报告见
  `MCP_REMOTE_CONNECT_DELIVERY.md`。

- 域 F worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-agentmail-f`，
  分支 `refactor/native-layer3-integration-agentmail-f`，从主线 `refactor/native-backend`
  基线 SHA `3ee1fea7016cea7c231fcff6da820e811d728eed` 创建；未 push。交付报告见
  `AGENT_MAIL_F_DELIVERY.md`。
- 域 F 对照：`packages/database/src/models/agentMail.ts`、
  `packages/database/src/schemas/agentMail.ts`、`packages/types/src/agentMail.ts`、
  `apps/server/src/services/agentIdentity/**` 与 `db/schema.sql` 的 `public.agent_mails`
  （及其唯一索引 `agent_mails_account_provider_message_unique`）。
- 工具交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-l`，
  分支 `refactor/native-layer3-integration-tools-l`，从主线 `refactor/native-backend`
  基线 SHA `b1258adbb883ad7c4c02cef0f00a926326dab012` 创建；未 push。交付报告见
  `BUILTIN_TOOLS_L_DELIVERY.md`。对照
  `packages/builtin-tool-{calculator,knowledge-base,memory,message,task,goal}`。
- 第二批工具交付 worktree：
  `/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-agent-n`，分支
  `refactor/native-layer3-integration-tools-agent-n`，从主线 `refactor/native-backend`
  基线 SHA `6d2a5822be9d8ad0f34bced2b966c527311fdfc8` 创建；未 push。交付报告见
  `BUILTIN_TOOLS_AGENT_N_DELIVERY.md`。对照
  `packages/builtin-tool-{work,agent-builder,agent-documents,agent-management,agent-signal,group-agent-builder,group-management,lobe-agent,skills,skill-store,skill-maintainer,project}`
  与 `apps/server/src/services/toolExecution/serverRuntimes/` 对应 runtime。
- UI 工具交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-ui-p`，
  分支 `refactor/native-layer3-integration-tools-ui-p`，从主线 `refactor/native-backend`
  基线 SHA `6d2a5822be9d8ad0f34bced2b966c527311fdfc8` 创建；未 push。交付报告见
  `BUILTIN_TOOLS_UI_DELIVERY.md`。对照
  `packages/builtin-tool-{a2ui,artboard,canvas,dashboard,attachments,auv}` 及
  `packages/prompts/src/textWindow`。
- 工具真实适配器交付 worktree：
  `/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-wiring-r`，分支
  `refactor/native-layer3-integration-tools-wiring-r`，从主线
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`）
  基线 SHA `6d2a5822be9d8ad0f34bced2b966c527311fdfc8` 创建；未 push。交付报告见
  `BUILTIN_TOOLS_WIRING_DELIVERY.md`。
- 第四批 UI/产物协议真实适配器交付 worktree：
  `/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-wiring-ui-v`，
  分支 `refactor/native-layer3-integration-tools-wiring-ui-v`，从主线
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`）
  HEAD `c00222018c004d63433e8b76f6635ab235ab3723` 创建；未 push。交付报告见
  `BUILTIN_TOOLS_UI_WIRING_DELIVERY.md`。
- 本次交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-messenger-b`，
  分支 `refactor/native-layer3-integration-messenger-b`，从主线
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`）
  基线 SHA `6fca2da28edb95bc89bcf98ca4ced27b75566607` 创建；未 push。
- 第三批工具交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-content-o`，
  分支 `refactor/native-layer3-integration-tools-content-o`，从主线
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`）
  HEAD `6d2a5822be9d8ad0f34bced2b966c527311fdfc8` 创建；未 push。交付报告见
  `CONTENT_INTERACTION_TOOLS_O_DELIVERY.md`。对照
  `packages/builtin-tool-{notebook,page-agent,brief,verify,acceptance-evidence,self-iteration,activator,creds,user-interaction}`。
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准 `5270b46b30a`）。
- Tier 2/3 工具交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-runner-q`，
  分支 `refactor/native-layer3-integration-tools-runner-q`，从主线 `refactor/native-backend`
  基线 SHA `6d2a5822be9d8ad0f34bced2b966c527311fdfc8` 创建；未 push。交付报告见
  `BUILTIN_TOOLS_RUNNER_Q_DELIVERY.md`。对照
  `packages/builtin-tool-{remote-device,local-system,claude-code,agent-email,mcp-events,
  cloud-sandbox,browser,image-generation,video-generation,web-browsing,webhook}`。
- 域 A 对照：`packages/database/src/models/{device.ts,deviceExecGrant.ts,connector.ts,inboundWebhook.ts}`、
  `apps/server/src/routers/lambda/{device/**,inboundWebhook.ts,connector/**}`、
  `packages/types/src/{inboundWebhook.ts,managedDevice.ts}`、`db/schema.sql`。
- 域 C worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-plugin-skill-c`，
  分支 `refactor/native-layer3-integration-plugin-skill-c`，从主线 `refactor/native-backend`
  基线 SHA `2d31a0f26ad5fedc5074e122c8bdb5b3cf0d1ebc` 创建；未 push。交付报告见
  `PLUGIN_SKILL_C_DELIVERY.md`。
- 域 C 对照：
  `packages/database/src/models/{plugin.ts,agentSkill.ts,agentSkillRegistry.ts,userSkill.ts}`、
  `apps/server/src/routers/lambda/{plugin.ts,agentSkills.ts,agentSkillRegistry.ts}`、
  `apps/server/src/routers/lambda/_helpers/{assertWorkspaceRowManageable.ts,composioProjection.ts}`、
  `packages/types/src/skill/index.ts`、`packages/database/src/schemas/agentSkill.ts`、
  `db/schema.sql`（`user_installed_plugins` / `agent_skills` / `agent_skill_versions` /
  `agent_skill_bindings`）。历史 `public.plugins` / `public.plugins_tags` 不在冻结 schema 中，
  目录/标签不造本地表，留给外部 MarketService。
- 域 D worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-connector-d`，
  分支 `refactor/native-layer3-integration-connector-d`，从主线 `refactor/native-backend`
  基线 SHA `321af90f25b8e93e7a64a8478eba362706484077` 创建；未 push。交付报告见
  `CONNECTOR_OAUTH_D_DELIVERY.md`。
- 域 D 对照：
  `packages/database/src/models/{connectorLink.ts,connectorPrivateBindings.ts,connectorScope.ts,connectorToolSets.ts,connectorTool.ts,connectorIdentifierClaim.ts,connectorMetadataGuard.ts}`、
  `packages/types/src/{connector.ts,connectorToolIdentifier.ts}`、`packages/database/src/schemas/connector.ts`、
  `apps/server/src/routers/lambda/connector/{accounts.ts,run.ts,procedures.ts,index.ts}`、`db/schema.sql`
  （`user_connectors` 的 `credentials` / `token_expires_at` / `metadata` / `visibility` 与
  `user_connector_tools`）。OAuth 账户复用 `user_connectors.credentials` 加密 JSON
  `{type:'oauth2', accounts:[...]}`，工具集元数据复用现有两表；不新建表/字段。
- 域 B 对照：
  `packages/database/src/models/{agentBotProvider.ts,systemBotProvider.ts,messengerInstallation.ts,messengerAccountLink.ts,agentInbox.ts}`、
  `apps/server/src/routers/lambda/{agentBotProvider.ts,messenger/**,agentInbox.ts,agentAccount.ts}`、
  `apps/server/src/services/messenger/**`、`packages/database/migrations/{0101_add_messenger_tables.sql,0106_add_workspace_id_columns.sql,0123_resource_permissions_and_messenger_credentials.sql,0183_project_order_and_agent_signals.sql,0232_bot_provider_last_active_at.sql}`、
  `db/schema.sql`。
- 表：
  - `public.devices`、`public.device_exec_grants`、`public.user_connectors`、`public.inbound_webhooks`；
  - `public.agent_bot_providers`、`public.system_bot_providers`、`public.messenger_installations`、
    `public.messenger_account_links`、`public.agent_inbox_messages`；
  - 域 B 直接校验的关联表：`public.agents`、`public.agent_accounts`、`public.topics`、
    `public.workspace_members`、`public.users`、`public.workspaces`；
  - 域 C 表：`public.user_installed_plugins`、`public.agent_skills`、
    `public.agent_skill_versions`、`public.agent_skill_bindings`，并校验 `public.agents`、
    `public.users`、`public.workspaces`。
  - 域 D 表：`public.user_connectors`（OAuth accounts + base identifier claim/visibility）、
    `public.user_connector_tools`（工具元数据/权限）、`public.users`（授权者展示）、
    `public.agents` / `public.topics` / `public.topic_shares` / `public.chat_groups`
    （agent/topic 运行期作用域）。
  - 远程 MCP 接线（LOBE-806）复用上述 `public.user_connectors`（`mcp_server_url` /
    `mcp_connection_type` / `credentials` / `oidc_config` / `metadata` / `is_enabled` /
    `status` / 作用域列）与 `public.user_connector_tools`（同步工具元数据与权限）；
    并校验 `public.agents` / `public.topics` / `public.topic_shares` / `public.workspace_members`
    以复用 agent/topic 作用域。
  - 域 F 表：`public.agent_mails`，并校验/关联 `public.agent_accounts`、`public.signals`、
    `public.agents`、`public.workspace_members`、`public.users`、`public.workspaces`。

## 目录结构

| 层 | 内容 |
| --- | --- |
| `core/` | 无 I/O 纯规则：device / connector / webhook / bot provider / messenger / agent inbox 的字段校验、可见性、管理权限与 inbox 分页上限；inbound webhook per-kind config/state/verification schema（strict 未知字段拒绝、nested deliveryStatus 未知字段剥离、ISO refreshBefore）、generic/mcp payload 纯解析（content-type/body/header 过滤/query/thread key/idempotency、MCP control/occurrence/verification 与错误状态语义）、generic identifier 从名称生成/48 字符上限/冲突后缀唯一化、delivery/route 形状与路由上限及 route id/target 去重；plugin 目录/安装元数据校验与 Composio 参数归属/脱敏；skill 名称、来源、可见性、版本策略校验；域 D 的 OAuth 凭据/link 名称/工具字段校验、`deriveLinkDisplayName`/`allocateLinkName`、base identifier advisory-lock key、tool-set 排序/偏好与 `toolIdentifier` 冲突规避；`InferConnectorToolCRUDType`（远程 MCP 工具名 → read/write/update/delete）；域 F 的 agent mail 必填字段、方向枚举、分页上限与 thread 选择器校验。 |
| `store/` | 真实 PostgreSQL 存储：`DeviceStore`、`DeviceExecGrantStore`、`ConnectorStore`、`InboundWebhookStore`（含 per-kind 校验、`CreateWithLimits` 父行锁配额与 identifier 事务内唯一化、`MergeState/MergeStateIf` JSONB `||` 合并与 CAS、`ReserveWake/ReleaseWake` 原子计数、channel delivery 目标成员/线程校验）、`AgentBotProviderStore`、`SystemBotProviderStore`、`MessengerInstallationStore`、`MessengerAccountLinkStore`、`AgentInboxStore`、`PluginStore`、`SkillStore`（含版本与绑定方法）、`ConnectorLinkStore`、`ConnectorToolStore`、`ConnectorScopeStore`、`AgentMailStore`、`MembershipStore`；远程 MCP 复用的 `ConnectorScopeStore.GetRunVisibleByID` / `GetVisibleCredentialsCiphertext`；作用域谓词与错误分类。 |
| `app/` | 应用服务：`DeviceService`、`ConnectorService`、`ConnectorLinkService`、`ConnectorToolService`、`ConnectorScopeService`、`InboundWebhookService`（per-kind 默认值/schema、generic identifier 与 pinned topic、channel delivery、MCP 仅允许改名、create limit `ResourceExhausted`、state merge CAS、wake reserve/release）、`AgentBotProviderService`、`SystemBotProviderService`、`MessengerInstallationService`、`MessengerAccountLinkService`、`AgentInboxService`、`PluginService`、`SkillService`、`AgentMailService`；`ConnectorToolService` 同时承载远程 MCP `tools/list` 同步与 `tools/call`（SSRF 校验、KeyVault 解密、HTTP/SSE 传输选择、结果与错误脱敏）；成员角色加载、权限判定、默认值、KeyVault 加解密端口接线与错误映射（含 `RateLimited` → Connect `ResourceExhausted`）。 |
| `api/` | ConnectRPC handler：`DeviceHandler`、`ConnectorHandler`、`ConnectorOAuthHandler`、`ConnectorToolHandler`、`ConnectorScopeHandler`、`InboundWebhookHandler`、`AgentBotProviderHandler`、`SystemBotProviderHandler`、`MessengerInstallationHandler`、`MessengerAccountLinkHandler`、`AgentInboxHandler`、`PluginHandler`、`SkillHandler`、`AgentMailHandler`；只从 `kernel.ActorContext` 取 user/workspace，proto 映射与错误码转换。 |
| `ports.go` | 跨域端口：`integration.SecretCipher`、`integration.TokenGenerator`。 |
| `mcp/`、`mcp/core/` | Go 原生 MCP Client 与 Elicitation：`Transport` 抽象与 `net/http` Streamable HTTP / SSE 实现、stdio 帧与 `DeviceStdioRelay` 接口预留；`server/discover`（2026-07-28）与 `initialize`（2025 世代）协商；`tools/list` / `tools/call` 结果映射；Elicitation 状态机、可注入存储与错误脱敏。 |
| `tools/` | spec §6.5 `ToolRegistry`、Tier 1 工具与 Tier 2/3+网络工具契约：manifest/schema/权限/intervention/错误分类、领域 ports、`RunnerPort`/`DeviceRelayPort`/`HTTPPort`/`SSRFGuard`、parked/Resume/Cancel；首批 6 个工具（calculator / knowledge-base / memory / message / task / goal），第二批 15 个 identifier（work / agent-builder / agent-documents / agent-management / 四个 agent-signal 模式 / group-agent-builder / group-management / lobe-agent / skills / skill-store / skill-maintainer / project），第三批 9 个（notebook / page-agent / brief / verify / acceptance-evidence / self-feedback-intent / activator / creds / user-interaction），第四批 6 个 UI/产物协议工具（a2ui / artboard / canvas / dashboard / attachments / auv），以及第五批 11 个 Tier 2/3 与网络工具（remote-device / local-system / claude-code / agent-email / mcp-events / cloud-sandbox / browser / image-generation / video-generation / web-browsing / webhook）；共 47 个 canonical identifier（30 必选、6 UI 可选、11 Tier2 可选）。 |
| `tools/wiring/` | 可复用组合根：`NewBuiltinDependencies` / `NewBuiltinTools` / `NewRegistry` 将知识库、记忆、消息、任务、目标真实领域/PG 适配器注入首批六个工具；nil DB fail closed，选项支持统一时钟与知识库 embedding。 |
| `internal/pgtest/` | 测试专用临时 PG 数据库工具，数据库名前缀 `lobe_native_integration_*`，退出时删除并检查残留。 |

## Proto / RPC

- `proto/lobehub/v1/integration/integration.proto`：包声明与通用三态 patch
  wrapper（`NullableString` / `NullableBool` / `NullableStruct` /
  `NullableValue` / `NullableTimestamp`）。
- 域 A：
  - `device.proto`：`DeviceService` 12 个 RPC。
  - `connector.proto`：`ConnectorService` 6 个 RPC。
  - `inbound_webhook.proto`：`InboundWebhookService` 9 个 RPC（既有 6 个 + LOBE-811 新增 `MergeInboundWebhookState`、`ReserveInboundWebhookWake`、`ReleaseInboundWebhookWake`；`InboundWebhook.identifier` 为向后兼容新增字段）。
- 域 B：
  - `bot_provider.proto`：
    - `AgentBotProviderService`：`CreateBotProvider`、`GetBotProvider`、
      `ListBotProviders`、`UpdateBotProvider`、`DeleteBotProvider`、
      `MarkBotProviderActive`。
    - `SystemBotProviderService`：`UpsertSystemBotProvider`、
      `GetSystemBotProvider`、`ListSystemBotProviders`、
      `UpdateSystemBotProvider`、`SetSystemBotProviderEnabled`、
      `DeleteSystemBotProvider`。
  - `messenger.proto`：
    - `MessengerInstallationService`：`UpsertInstallation`、
      `GetInstallation`、`ListInstallations`、`RevokeInstallation`、
      `RotateInstallationCredentials`。
    - `MessengerAccountLinkService`：`UpsertMessengerLink`、
      `GetMessengerLink`、`ListMessengerLinks`、
      `SetMessengerLinkActiveAgent`、`UnlinkMessenger`。
  - `agent_inbox.proto`：
    - `AgentInboxService`：`DeliverInboxMessage`、`GetInboxMessage`、
      `ListInboxMessages`、`UpdateInboxMessage`、`DeleteInboxMessage`、
      `MarkInboxMessagesRead`、`MarkAgentInboxRead`、
      `CountUnreadInboxMessages`。
- 域 C：
  - `plugin.proto`：`PluginService` 6 个 RPC（`ListInstalledPlugins`、
    `GetInstalledPlugin`、`InstallPlugin`、`UpdateInstalledPlugin`、
    `SetInstalledPluginEnabled`、`UninstallPlugin`）。proto 注释说明历史
    `plugins` / `plugins_tags` 表已在 0010 删除，目录/标签为外部 MarketService 关注点。
  - `skill.proto`：`SkillService` 11 个 RPC（`CreateSkill`、`GetSkill`、`ListSkills`、
    `UpdateSkill`、`DeleteSkill`、`PublishSkillVersion`、`ListSkillVersions`、
    `GetSkillVersion`、`BindAgentSkill`、`UnbindAgentSkill`、
    `ListAgentSkillBindings`）。
- 域 D（新增独立 proto，未修改既有 `connector.proto` 的 `ConnectorService` 行为）：
  - `connector_oauth.proto`：`ConnectorOAuthService` 8 个 RPC（`ListConnectorLinks`、
    `GetConnectorLink`、`ApplyConnectorAuthorization`、`UpdateConnectorLinkCredentials`、
    `UpdateConnectorLinkStatus`、`RenameConnectorLink`、`RemoveConnectorLink`、
    `RevokeConnectorOAuth`）。
  - `connector_tool.proto`：`ConnectorToolService` 9 个 RPC（`ListConnectorTools`、
    `QueryConnectorTools`、`GetConnectorTool`、`SyncConnectorTools`、
    `DeleteConnectorToolsNotIn`、`UpdateConnectorToolPermission`、
    `ResetConnectorToolPermissions`，以及 LOBE-806 新增的 `SyncRemoteConnectorTools`、
    `CallConnectorTool`；后两者复用 `SyncRemoteConnectorToolsResponse` /
    `ConnectorToolCallResult` 等增量消息，不修改既有 RPC 语义）。
  - `connector_scope.proto`：`ConnectorScopeService` 9 个 RPC（`CountPrivateConnectorBindings`、
    `ListConnectorBaseHolders`、`MoveConnectorToBase`、`ChangeConnectorVisibility`、
    `ResolveConnectors`、`ResolveConnectorToolSets`、`ListConfigurableConnectors`、
    `UpdateConnectorMetadataIfContains`、`DeleteConnectorIfMetadataContains`）。
- 域 F（新增独立 proto，不改既有 Agent/Inbox/Messenger RPC）：
  - `agent_mail.proto`：`AgentMailService` 7 个 RPC（`RecordAgentMail`、
    `GetAgentMail`、`ListAgentMails`、`ListAgentMailThread`、`ListAgentMailboxes`、
    `MarkAgentMailRead`、`DeleteAgentMail`）。proto 注释明确冻结 schema 无 starred/
    archived/read 列：已读以 `accessed_at` 回执表示，星标/归档不暴露以免发明字段。
- 生成物：`gen/go`、`gen/ts`、`gen/rust` 一并提交；`make gen-check` 验证不漂移。

## 作用域与访问规则

- **身份来源**：仅从 edge authn 注入的 `kernel.ActorContext` 读取 user id 与
  workspace id；请求消息不携带调用者身份。匿名 / 无 user id / webhook 主体一律
  拒绝为 `Unauthenticated`。
- **personal / workspace**：workspace 模式要求调用者在 `workspace_members` 中
  有活跃成员行；`viewer` 可读但写操作返回 `PermissionDenied`（inbox 的
  mark-read 属于读侧动作，允许 viewer）。personal 模式按 `user_id` +
  `workspace_id IS NULL` 隔离。
- **Agent 可用性**：`agents` 必须未软删；personal agent 要求 owner = caller 且
  `workspace_id IS NULL`；workspace agent 要求同一 workspace 且
  `visibility IS NULL/public` 或 `user_id = caller`。私有的他人 agent 及其绑定
  按 `NotFound` 隐藏。
- **Devices**：personal 按 `(user_id, device_id)`；workspace 按
  `(workspace_id, device_id)`，读路径仅返回 public 设备与调用者自己的 private
  设备。编辑权限 = owner / 注册者 / admin（仅 public 设备）；操作（exec）权限 =
  public 且非 viewer，或编辑权限。跨成员 private 注册冲突返回 `AlreadyExists`；
  managed cloud device（`identity-source = managed-cloud-device`）不可被客户端
  覆盖。
- **DeviceExecGrant**：仅 workspace 设备；创建/撤销/列表要求设备编辑权限。
  grantee 必须是活跃非 viewer 成员；`expires_at` 必须晚于服务时钟；再次授权会
  撤销旧的活跃 grant 保留审计行；`CheckDeviceExecAccess` 对管理者直接放行，对
  其他成员验证存在未撤销且未过期的 grant。
- **Connectors**：仅 base 行（`agent_id IS NULL`）。workspace 读可见 public +
  自己的 private；默认成员策略（`all_members`）下 public 行可由非 viewer 成员
  共同维护元数据；凭据 / 端点 / OIDC 修改与可见性变更仅限创建者或 owner；
  admin 不能修改他成员 private 行或凭据。credentials 经 keyvault 加密入库，
  所有响应只返回 `has_credentials`；`oidc_config` 返回前移除 `clientSecret` /
  `client_secret`。
- **ConnectorOAuth（域 D）**：账户以 `{type:'oauth2', accounts:[...]}` 加密存于
  `user_connectors.credentials`；单值 legacy `oauth2` 读取为 `lnk_default/Default`，
  静态 bearer/apikey/header 凭证读取为无账户且不被 link 写路径改动。所有变更在事务内
  `SELECT ... FOR UPDATE` 锁行、严格解密并整表重写；响应仅含账户元数据、授权者展示
  字段与从 `credentials.expiresAt` 推导的 `token_expires_at`/`expired`，永不返回 token
  或密文。`ApplyConnectorAuthorization` 按 external account identity 去重、支持指定
  existing link 重新授权、沿用/派生唯一显示名并剥离 `idToken`；删除最后一个账户时清空
  `credentials`/`token_expires_at` 且把 connector 置为 `disconnected`；`RevokeConnectorOAuth`
  一次性清空全部 OAuth 账户。workspace 视图仍只对创建者显示 private 行；写操作要求
  非 viewer 成员且 creator/owner/admin 可维护（与既有 connector 策略一致）。
- **ConnectorTool（域 D）**：工具按所属 connector 的 visibility/用户/workspace 作用域隔离；
  写操作使用严格作用域，`AgentRun` 读模型额外允许读取调用者自己的 personal connector
  工具。`SyncConnectorTools` 对 manifest 字段 upsert 并保留用户字段（permission /
  is_work_artifact / work_artifact_config / limit_config）；`replace_catalog` 删除未列出的
  `auto` 普通工具、把带用户设置/审批标记的未列出工具标记为 `unavailable` tombstone，
  并同步 connector 状态为 `connected`。查询默认隐藏 unavailable；`QueryConnectorTools`
  默认隐藏 disabled。所有写操作在事务内锁 connector 行，失败回滚完整目录。
- **Connector MCP 远程同步/调用（LOBE-806）**：`SyncRemoteConnectorTools` 与
  `CallConnectorTool` 复用 `ConnectorToolService`。同步属于维护写操作：要求活跃
  workspace 非 viewer 成员（personal 仅创建者）且有 connector 维护权限，并在无 agent
  上下文时校验 agent-owned 行的归属 agent 可用；调用属于写侧执行：workspace viewer
  拒绝，按运行期作用域解析（无 agent 仅共享 base 行；带 `agent_id`/`topic_id` 时
  私有 agent 仅 owner 在 own direct topic 可达），agent-owned 行需匹配可用 agent。
  远程连接仅支持 `mcp_server_url` 指向的 HTTP/SSE 端点（`/sse` 走旧版 HTTP+SSE，
  其余走 Streamable HTTP 并自动协商 `server/discover` / `initialize`）；`stdio` /
  `cloud` 在服务端运行时拒绝。URL 经 `core.ValidateConnectorMCPURL` 与
  `platform/ssrf` 预检并以 SSRF-safe HTTP client 发出全部请求（DNS pin、逐跳重定向
  校验、拒绝 loopback/private/link-local/metadata 与 URL userinfo）。凭据只在服务
  端经 `integration.SecretCipher` 解密：支持 bearer / apikey / header、legacy oauth2
  与 `{type:'oauth2', accounts:[...]}`（可选 `link_id`，默认首个 connected 账户），
  合并 `metadata.customHeaders`；OAuth 缺失/过期/`reconnect_required`/账户 error 与
  需加密但 cipher 未注入一律 fail closed；无 OAuth 配置且无凭据的公开 MCP 允许
  无认证连接。同步把 MCP 工具映射为 `connector_tools`（工具名、description、
  input/output schema、`InferConnectorToolCRUDType`、保留 `mandatoryApproval`），
  保留用户 permission/审批标记并按 `replace_catalog` 删除普通 auto 工具或标记
  unavailable tombstone；成功置 connector connected，远端失败置 error（调用方取消
  除外）。`tools/call` 只允许已同步且可用、非 disabled 工具（`unattended` 拒绝
  needs_approval/mandatory 工具），将 MCP content（text/image/audio/resource/
  resource_link）、`structuredContent`、`isError` 原样映射为 proto；远端 JSON-RPC/
  HTTP/网络错误统一脱敏，401/403 映射 `FailedPrecondition`（不映射 LobeHub
  `Unauthenticated`），超时/取消映射 Connect `DeadlineExceeded`/`Canceled`；
  Elicitation/`input_required` 返回 `FailedPrecondition`。
- **ConnectorScope（域 D）**：`ResolveConnectorToolSets`/`ResolveConnectors` 实现
  personal/workspace/agent 运行期作用域：workspace 仅共享行为基线；私有 agent 的 owner
  在其 own direct topic（非 group/channel/bot/agent-share/share-visitor、无链路分享）才
  额外看到自己的 private + personal 行；agent-owned > mounted > free base，owner 的
  workspace private > personal > shared；私有/personal tool set 使用带 row id 后缀的
  `toolIdentifier`，与字面 identifier 冲突时退化为完整 row id。base identifier 操作通过
  `pg_advisory_xact_lock(hashtext(lockKey))` 串行化 `ClaimBaseIdentifier`/
  `MoveToBaseUnlessIdentifierHeld`/`ChangeBaseVisibilityUnlessHeld`；`ChangeConnectorVisibility`
  仅创建者可改可见性。`CountPrivateConnectorBindings` 校验 agent 在调用者作用域可用；
  metadata guard 仅当 `metadata @> match` 时更新/删除，更新还排除 `agentEval` 行与
  `agentEval` 标记。
- **InboundWebhook**：personal 按创建者隔离；workspace 成员可读整个 workspace
  的行。修改“运行内容”（name / instructions / config / topic）与轮换 secret 仅限
  创建者；暂停/状态更新与删除允许创建者或 workspace owner/admin。secret 只出现
  在 Create / Rotate 响应中一次，Get / List / Update 永不返回明文或密文。
  - **per-kind schema / payload**：`generic` payload 解析（JSON/form/text/multipart 415、
    thread key ≤200、敏感/infra header 过滤、保留 query 剔除 `thread`/`key`、idempotency
    header 或 sha256 截断）与 `mcp_events` envelope（verification challenge、pending 503、
    terminated 410、未知 control 200 ignore、control/occurrence 校验、eventName 不匹配
    410）在 `core` 中按基线语义实现；`generic` config 严格校验 `autoApprove`/`topicMode`
    (new|reuse)/optional `delivery`/`routes`(≤20、instruction ≤4000、id ≤64)/`identifier`/
    `topicId`；`mcp_events` config 严格校验 `arguments`（对象）/`eventName`/optional
    `delivery`/`linkId`；state 按 kind 校验（generic 必须空对象；mcp 校验
    `cursor`/`deliveryStatus`/`refreshBefore` ISO/`remoteSubscriptionId`/`truncated`，
    nested `deliveryStatus` 未知字段剥离）；verification 分别为
    `bearer_token` / `standard_webhooks`。Create 缺省补 baseline 默认值
    (`autoApprove=false`/`topicMode=new`/`arguments={}`/kind 对应 scheme)；Update
    generic 替换完整 config 并 preserve 固定 identifier，MCP Events 只允许改名
    （清空回落到 eventName）；`RotateInboundWebhookSecret` 仅 generic。
  - **identifier**：generic 从 name 经 NFKD/去掉 combining marks/小写/非字母数字转
    `-` 生成（≤48，CJK/空回落 `webhook`），在 create 事务父行锁下查询同 agent 全部
    generic 行，已占用则追加 `-2`,`-3`…（总长 ≤48），显式 identifier 同样校验
    pattern 并参与唯一化；旧行无 identifier 读取时回落 `webhook-<id 前 8 位>`。
  - **channel delivery**：config `delivery` 与每条 `routes` 目标均必须落在同一
    personal/workspace scope，channel 未软删且 `status='active'`，创建者为 active
    user member，agent 为该 channel active 且未 muted 的 agent member（或 channel
    绑定的 direct `agent_id`）；thread 必须属于该 channel 且 active/未删；失败统一
    `InvalidArgument("channel delivery target is unavailable")`，不泄露跨作用域存在性。
  - **create limits**：`Create` 在事务内锁 users/workspaces/topics 父行，配额默认
    per-creator 50（同 personal 或 workspace scope）、per-topic 10、workspace
    perMember(50) × 活跃 workspace member 数（至少 1）；所有 kind 与
    pending/deleting 行都计入；超限映射 Connect `ResourceExhausted`。
  - **state merge**：`MergeInboundWebhookState` 按 kind 校验，JSONB `||` 仅合并提交
    的键（并发不丢其他键），`expect` 支持 CAS 比较且区分 JSON 键缺失（SQL NULL）与
    显式 `null`（`jsonb 'null'`）；`updated=false` 表示条件不再成立。
  - **wake quota**：`ReserveInboundWebhookWake` 原子更新 `wake_count`/
    `wake_window_started_at`，默认 30 次 / 10 分钟窗口（支持 limit/window_ms），窗口
    过期重置；返回 `wake_window` 作为 fence，`ReleaseInboundWebhookWake` 仅在窗口匹配
    时 `GREATEST(0, wake_count-1)` 释放；workspace viewer 与非成员拒绝写侧运行期规则。
- **AgentBotProvider**：personal 按 `user_id + workspace_id IS NULL`；workspace
  按 workspace + agent 可用性。`(platform, application_id)` 全局唯一，重复返回
  `AlreadyExists`（不泄露持有者身份）。workspace 写要求非 viewer，且只有创建者
  或 workspace owner 能修改/删除/标记活跃（admin 不能管理他人绑定）。凭据经
  keyvault 加密，响应仅含 `has_credentials`；`MarkBotProviderActive` 只更新
  `last_active_at`，不改 `updated_at`。
- **SystemBotProvider**：部署级 `(platform)` 单例，无 user/workspace 列。当前
  `ActorContext` 未携带部署管理员权限，只要求已认证调用者；admin RBAC 见缺口。
  credentials 经 keyvault 加密且永不返回，响应仅含 `has_credentials`。
  `UpsertSystemBotProvider` 按 platform 覆盖并保留 id/created_at；响应
  `created` 区分插入/更新。
- **MessengerInstallation**：系统级安装行，按 `installed_by_user_id = caller`
  隔离读写；`Upsert` 以 `(platform, application_id, tenant_id)` 为唯一键，
  重装保留 id/created_at 并清空 `revoked_at`，不得覆盖其他用户安装的行
  （`AlreadyExists`）。`ListInstallations` 只列出活跃（未撤销）行；
  `RevokeInstallation` 幂等写入 `revoked_at`；`RotateInstallationCredentials`
  仅允许活跃行并原子更新密文与 `token_expires_at`，已撤销返回
  `FailedPrecondition`。credentials 永不返回，仅 `has_credentials`。
- **MessengerAccountLink**：身份按 `user_id` 隔离；`workspace_id` 是由
  `active_agent_id` 推导的路由作用域，不是所有权边界。唯一约束覆盖
  `(platform, tenant_id, platform_user_id)`、`(user_id, platform, tenant_id)`
  与部分索引 `(platform, tenant_id, application_id)`；冲突分别映射为
  `AlreadyExists`，不会泄露现有 owner。`Confirm/Upsert` 与切换 active agent
  会重新校验 agent 作用域（personal owner / workspace 非 viewer + 可用性）；
  显式清空 active agent 同时清空 `workspace_id`。workspace viewer 可读与
  confirm 个人绑定，但 `UnlinkMessenger` 按写权限拒绝 viewer。link credentials
  经 keyvault 加密，永不返回明文或密文。
- **Plugin（user_installed_plugins）**：personal 读写
  `(user_id = caller, workspace_id IS NULL)`；workspace 读跨成员同 workspace 行，写要求
  非 viewer，且非 owner 只能管理自己创建的行（`CanManageInstalledPlugin`）。`Get` 优先
  调用者自己的行；`Install` 按 `(user_id, identifier)` upsert 并保留 created/accessed，
  安装非 `agent-eval` 前把同键 legacy `agent-eval` 行隔离重命名为
  `agent-eval:<uuid>`；`source = 'agent-eval'` 行对所有普通读取隐藏。
  `settings.enabled` 是启停状态（无独立列），缺省 true。`custom_params.composio` 为
  服务端写入块：客户端输入不会覆盖/创建，已存块在更新与清空中保留；workspace 读取时
  非 `linkedByUserId` 的调用者收不到 `redirectUrl`（`SanitizePluginCustomParams`）。
  `Uninstall` owner 删除该 workspace 全部可见行，其他调用者经行管理权限后只删自己的行，
  缺失返回 `deleted=false`。不拉取/校验/执行插件代码。
- **Skill（agent_skills / versions / bindings）**：
  - personal：`user_id = caller AND workspace_id IS NULL`；workspace：
    同 workspace 且 visibility-aware（public + 自己的 private）；所有查询排除
    `is_deleted` 行，并要求 `owner_agent_id IS NULL` 或 owning agent 在当前作用域可用
    （personal 归属、workspace public/自有、未软删）。无 agent 上下文的 `ListSkills`
    只列库技能；带 `agent_id` 列库技能 + 该 agent 自有技能，`owned_only` 只列后者。
    `GetSkill` 按 id/identifier/name 三选一；按 name 时无 agent 上下文优先库技能，
    带 `agent_id` 优先该 agent 自有技能。
  - `CreateSkill`：库技能校验非空 name/description，identifier 缺省生成
    `user.<nanoid>`；agent 自有技能校验 `validateSkillName` 模式（小写/数字/单连字符
    ≤80），identifier 缺省 `agent-skills:<name>`，visibility 跟随 owning agent（public
    或 private），并在同一事务写初始版本 1。id 缺省生成 `skl_<nanoid>`；name/id 唯一冲突
    映射 `AlreadyExists`。
  - `UpdateSkill` / `DeleteSkill`：workspace 行仅创建者或 owner 可写，viewer 一律拒绝；
    库技能可 patch 名称/描述/identifier/source/manifest/可空 content/editor_data/
    resources/zip hash/upstream/visibility，manifest 不可清空；agent 自有技能 visibility
    不可单独改。删除硬删并级联版本/绑定。
  - 版本：`PublishSkillVersion` 锁行校验 `base_version == latest_version`（旧版本返回
    `FailedPrecondition`），插入下一不可变版本并把 content/manifest/resources/zip hash
    同步回技能行、递增 `latest_version`（description 显式提供时才更新）。`ListSkillVersions`
    新版本优先；`GetSkillVersion` 只读可见技能的版本包。首次发布对 `latest_version IS NULL`
    的 legacy 行按 base 0 计算。
  - 绑定：仅允许可见库技能（`owner_agent_id IS NULL`）绑定到可用 agent；
    `(agent_id, skill_id)` 唯一，同作用域重绑原地更新 policy/pinned version；
    `pinned` 必须提供正数版本且该版本存在（否则 `InvalidArgument` / `NotFound`）；
    `latest` 忽略 pinned version。跨作用域已有绑定冲突映射 `AlreadyExists` 且不泄露
    持有者；`List/Unbind` 要求 agent 在调用者作用域可用。
- **AgentMail**：作用域为 personal `(user_id, workspace_id IS NULL)` 或 workspace +
  agent 可用性（workspace 不按单 user_id 隐藏公开 agent 的邮件）。`RecordAgentMail`
  按 `(account_id, provider_message_id)` 幂等，重复返回已有行与 `created=false`；跨作用域
  键冲突返回 `AlreadyExists` 且不泄露行。写入要求非 viewer，viewer 可读/列表/thread/
  mailbox/`MarkAgentMailRead`；`DeleteAgentMail` 与 `RecordAgentMail` 拒绝 viewer。
  `RecordAgentMail` 校验 `agent_accounts` 属于同一 agent 与个人/workspace 作用域，
  可选 `signal_id` 必须同作用域且（若填了 agent/account）与邮件一致，`from_address`
  按基线 trim + lowercase；`to`/`cc`/`reply_to`/`attachments` jsonb 保持基线
  `camelCase` 键。`ListAgentMails` 支持 `(delivered_at, id)` keyset 游标（默认 20、
  1..100）、agent/account/direction/provider/thread、时间窗、from/subject/query 过滤；
  `ListAgentMailThread` 旧到新；`ListAgentMailboxes` 由 `agent_accounts(kind='mail')`
  LEFT JOIN 派生 message/thread 计数，不读取加密账号字段；`MarkAgentMailRead` 使用
  服务时钟 touch `accessed_at`/`updated_at`。删除硬删并依赖 schema 级联：删
  `agent_accounts`/`agents`/`users`/`workspaces` 级联邮件，删 `signals` 把
  `signal_id` 置 NULL。
- **AgentInbox**：作用域为 personal `(user_id, workspace_id IS NULL)` 或
  workspace + agent 可用性；workspace 行不按单个 user_id 隐藏公开 agent 的
  inbox。`DeliverInboxMessage` 按 `(source_type, source_id)` 幂等，重复投递返回
  已有行与 `created=false`；跨作用域 source 冲突返回 `AlreadyExists`。创建/
  更新/删除要求非 viewer；`MarkInboxMessagesRead` / `MarkAgentInboxRead` /
  `CountUnreadInboxMessages` 是读侧动作，允许 viewer。列表支持
  `(received_at, id)` keyset 游标、limit 1..100（默认 20）、unread / 时间区间 /
  thread / account / sender / subject / 全字段查询过滤；创建与更新会校验
  `agent_accounts` 与 `topics` 位于同一 agent 与个人/workspace 作用域。

## KeyVaults 接线

- 端口：`integration.SecretCipher`（`Encrypt` / `Decrypt`）。
- 适配器：`app.KeyVaultCipher` 包装 `internal/platform/crypto.KeyVaultsGateKeeper`
  （与 Node `KeyVaultsEncrypt` 字节兼容的 AES-GCM）。`app.KeyVaultCipherFromEnv()`
  从 `KEY_VAULTS_SECRET` / `KEY_VAULTS_FALLBACK_SECRET` 构建。
- handler 通过 `api.WithSecretCipher(cipher)` 注入；未注入时，需要加密的写操作
  （带 credentials 的 connector / bot provider / installation / account link 写，
  system provider 写，webhook create/rotate secret）返回 `FailedPrecondition`，
  不把任何 secret 明文写入数据库。

## 第三批真实适配器与组合根（LOBE-809）

在 `internal/domain/integration/tools/wiring` 扩展第三批内容/交互/验证工具的领域/PG 组合根，
复用既有领域 store/写流并保持 805 首批六工具行为：

- `knowledge/wiring`：`NewNotebookAdapter`（文档写流 + topic/task 关联 + 受限 KB 守卫）、
  `NewPageAgentAdapter`（`DocumentStore` + Markdown snapshot，H1 提标题）。
- `workspace/wiring`：`NewBriefAdapter`（`TaskStore` 校验/暂停 + `briefs` 持久化 + decision
  metadata）。
- `agent/wiring`（新增）：`NewVerifyAdapter`、`NewAcceptanceEvidenceAdapter`、
  `NewSelfIterationAdapter`、`NewActivatorAdapter`、`NewCredsAdapter`、
  `NewUserInteractionAdapter`；operation、verify/evidence、signals 与 operation metadata
  均带 user/workspace scope 校验。
- 组合根：`NewContentInteractionDependencies` / `NewContentInteractionTools` /
  `NewContentInteractionRegistry` / `NewCombinedRegistry`（6+9），`NewBuiltinDependencies`
  同时填充 `ContentInteraction`，`NewBuiltinTools` / `NewRegistry` 仍只注册首批六工具。
- 敏感边界：creds 只落非明文审批引用，Market/Composio/OAuth/sandbox 依赖动作 fail closed
  `unavailable`；user-interaction 保持 `always` 审批并按 operation 隔离生命周期；verify/
  acceptance 校验 operation/plan/文档/文件作用域，`invalid_criterion` 仲裁延后（不伪造裁决）；
  activator 保持 `required` 审批，skill fallback/outcome 上报延后；self-iteration 仅入
  `signals` 队列且限额/幂等，不写 memory/skill。不新增表/迁移/ConnectRPC，不接 gateway
  或外部网络；详见 `tools/README.md` 与 `BUILTIN_TOOLS_WIRING_CONTENT_U_DELIVERY.md`。

## 验证命令

```bash
go test -p 1 -count=1 ./internal/domain/integration/...
go vet ./internal/domain/integration/...
golangci-lint run ./internal/domain/integration/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

测试使用真实 PostgreSQL 17+，自动创建 `lobe_native_integration_store_*` /
`lobe_native_integration_api_*` 临时库并迁移全部 Goose migrations，结束后删除并
检查残留；不会触碰 `lobechat_test_hl`。

MCP 包（`./internal/domain/integration/mcp/...`）只使用 fake transport 与本地
`httptest` HTTP/SSE 服务，不依赖外网或 PostgreSQL。远程 MCP 接线测试
（`internal/domain/integration/api/connector_mcp_handler_test.go` +
`mcp_fake_test.go`）使用本地 fake Streamable HTTP / 旧版 SSE MCP server 与真实 PG
临时库，覆盖 tools/list 同步、tools/call、静态与 OAuth 凭据解密、缺失/过期/无
cipher、SSRF 拒绝、作用域/权限（personal/workspace/viewer/agent/topic/agent-owned）、
远端错误脱敏、超时/取消、幂等与 `replace_catalog` 刷新、tombstone 与权限保留。

`tools` 包两批工具的测试全部使用注入端口 fake，不访问外网、不启动真实 runner/sandbox，
也不创建临时数据库。

Inbound webhook 运行期规则测试：`core/inbound_webhook_rules_test.go` 与
`core/inbound_webhook_payload_test.go` 覆盖 per-kind schema/identifier 与 generic/MCP
payload 解析；`store/inbound_webhook_rules_store_test.go` 与
`api/inbound_webhook_rules_handler_test.go` 使用真实 PG 临时库覆盖 identifier 冲突/
并发、create limit 边界与并发、wake 配额预留/释放/窗口过期/并发、state merge 并发与
CAS（缺失 vs null）、channel/thread 作用域与权限、MCP 仅改名、错误脱敏与 secret 不泄露。

## 差异与缺口

- 不实现 gateway 长连接 / RPC 隧道、真实设备命令执行、并发本地执行器与远程
  设备状态探测；`CheckDeviceExecAccess` 只做授权判定，不更新 `last_used_at`
  （store 提供 `Touch`）。
- 不实现 inbound webhook HTTP receiver、gateway 投递、测试调用、维护调度与投递
  日志清理；指定行生命周期/路由/状态维护 RPC 与 workspace audit 写入已交付，
  `sendTest`/delivery log/sweep 仍留在 L4+。
- 不实现 OAuth/OIDC 授权与回调 HTTP 路由、真实外部 token exchange/refresh 调度：
  域 D 只接收“已完成授权/刷新”的结果并持久化加密账户与工具元数据；LOBE-806 的
  远程 MCP 同步/调用只按需同步调用 `tools/list`/`tools/call`，不实现并行多账户
  汇总、后台工具刷新 worker 或 token 自动刷新（过期/断开账户 fail closed）。
- MCP 包不实现真实 OAuth、真实 `lobe-gateway` 路由/设备隧道、远程设备 Stdio 进程
  管理、MCP Apps UI 渲染或 Composio；`DeviceStdioRelay` 仅为预留接口。Redis
  `ElicitationStore`、caller binding 与远程交互式 suspend/resume/timeout/cancel 已由
  LOBE-827 交付；跨进程等待唤醒 worker、PG store 与 gateway/cloud MCP 仍延后。详见
  `mcp/README.md`。
- 不实现 Composio 账号/工具执行、真实 OAuth 授权/refresh 调度、`lobe-gateway`
  设备隧道/stdio/cloud MCP 或 MCP Apps UI；远程 MCP 仅覆盖配置了
  `mcp_server_url` 的 HTTP/SSE connector。`connectorEval`（数据集隔离与 eval tool
  模型）及完整 agent 编辑权限矩阵仍延后；agent 绑定/解绑/复制/挂载/卸载写路径、工具
  catalog 复制、私有 connector 目标守卫与 `admins_only` member policy 已由 LOBE-827
  交付（含 `Get/UpdateConnectorManagePolicy` 与 workspace audit）。既有
  `ConnectorService` base 行为保留，新增 RPC 覆盖 agent scope 写路径。
- `admins_only` / `all_members` connector member policy 已接入维护、凭据、可见性与
  新建写路径，policy 更新写 workspace audit；完整 cloud RBAC `PermissionEvaluator`
  对 agent/resource 的细粒度编辑矩阵仍延后，当前沿用 workspace 角色 +
  creator/owner/public 行维护规则。
- 不实现真实 Discord/Telegram/Slack/微信/Lark 平台连接、消息投递、webhook
  回调、OAuth 回调、bot 运行/连接状态探测、owner binding code、credential
  masking/格式校验、平台 feature access、Slack `auth.test` reconcile、
  WeChat/Linq QR/session、push window 与 `/api/v1/agent/inbox` HTTP 入口。
- Messenger link token Redis 流程已交付（签发/复用、peek、GETDEL 消费、consumed
  marker、TTL）；真实 IM 平台 binder 确认通知、link code/Web 绑定流程与平台 webhook
  回调仍延后。账户 link 的持久化 RPC 仍只覆盖已确认绑定、切换 agent 与解绑。
- 不实现 `AgentBotProvider` 跨作用域 reclaim/delete（严格作用域删除）；Node
  中删除后的 `GatewayService.stopClient` / router invalidation 运行期副作用
  留给 gateway 装配层。
- `SystemBotProvider` 当前只有认证门，没有部署管理员 RBAC；真实部署入口应在
  edge/develop-center 补上管理员权限校验。
- `PluginService` 不提供 marketplace 目录/标签查询：冻结 schema 无
  `plugins` / `plugins_tags` 表（历史迁移已删除），不新建表；也不实现真实插件安装执行、
  Composio OAuth 连接、connector 迁移/镜像清理或其他成员 Composio 账户投影维护。
  MCP 远程工具同步/调用由 `ConnectorToolService` 的 LOBE-806 RPC 承担，不由
  `PluginService` 承担。
- `SkillService` 不实现 `userSkill.ts` 的 `documents`/`files` 用户技能库、ZIP 打包/上传/
  CAS、资源文件读取、GitHub Marketplace 导入/更新、脚本执行或模型注入；不镜像
  `AgentSkillRegistryModel` 的“同一 operation 内原地修订同一版本”优化（每次发布追加
  新版本，保守保留历史不可变语义）；不实现 agent 编辑权限矩阵（`agent:update` /
  resource permission），只按 workspace 角色 + 创建者/owner 行管理规则；不实现
  `draftDocumentId` / `forkedFrom` 的写入路径（保留透传/存储列）。
- `AgentInbox` 的 `agent_mails` 内容 join（正文/附件/codes/replyTo）、wake
  claim/release/markWoken、digest claim、waitConsumed 写入与 30/5 每小时配额已由
  LOBE-827 交付；真实 wake 调度/运行期上下文注入、跨域 agent account store/API 与
  历史 `deliver` 运行期投递仍延后。
- 不实现完整 cloud RBAC `PermissionEvaluator` 对 agent/messenger 的细粒度
  权限矩阵；当前按 workspace 角色 + agent 可用性 + 创建者/owner 规则判定。
- 不实现 inbound webhook HTTP receiver/gateway 投递、重试、测试调用、维护 sweep、
  投递日志清理任务、MCP Events 远端握手/订阅刷新与真实外部平台调用；channel
  delivery 已按冻结 schema 做目标校验并支持 delivery target 查询/route 配置但不会
  实际把 run 结果投递到 Channel。webhook 生命周期/route 变更与 connector policy
  更新已写 workspace audit；receiver/投递运行期审计仍随 L4+ 延后。
- 不检查 device 的 fixed-agent binding（`agents.agency_config`）阻断删除/降级
  private。
- `AgentMail` 不提供 starred / archived / read 标志：冻结 schema 的 `agent_mails`
  没有这些列，只有 `accessed_at`；因此 `MarkAgentMailRead` 只作为读回执 touch
  `accessed_at`，不新增字段或旁路表。也不实现真实 SMTP/IMAP/Gmail/Outlook 收发、
  OAuth、邮件正文/附件对象存储（仅保留 provider 附件描述符）、病毒扫描、定时同步
  worker、通知推送、wake/secret relay 查询（`findTextFromOtherSender`/
  `findSecretRepeatedFromOtherSender`/`codes` 提取）、`hasSentInThreadTo` 与
  `AgentInbox` mail join；`AgentInbox` join 已由 LOBE-827 交付，但 `AgentMail` 的
  `findTextFromOtherSender`/`findSecretRepeatedFromOtherSender`/`hasSentInThreadTo`
  查询 helper 仍未暴露 RPC；未暴露原始邮件 header/凭据，仅输出 schema 列中的 RFC
  `message_id`/`in_reply_to`/`references`。`AgentMailService` 已由 `internal/edge/assembly/runtime.go` 挂载。
- 不修改既有 Node 源码、`packages/**` 或数据库迁移；当前 integration 域 14/15 个有 RPC 的服务已由 `internal/edge/assembly/runtime.go` 挂载（空占位 `IntegrationService` 除外）。
- `tools/` 交付 registry 与首批 6 个、第二批 15 个 identifier、第三批 9 个 Tier 1 工具的
  port-based 执行器/manifest；首批 6 个已在 LOBE-805 接入真实领域/PG 适配器与 `tools/wiring` 组合根，
  不接 AgentRuntime/Workflow/市场/外部网络执行器；LOBE-833 已通过 `internal/edge/assembly`
  将 36 个 Tier 1 工具注册表接入 `cmd/lobe-core` 的 `Runtime.ToolRegistry()`，AgentRuntime
  消费仍待后续；也未新增 proto/ConnectRPC 服务。第二批 12 个工具包（work、agent-builder、
  agent-documents、agent-management、四模式 agent-signal、group-agent-builder、
  group-management、lobe-agent、skills、skill-store、skill-maintainer、project）同样是
  port-based 实现，现已在 LOBE-808 补齐真实领域/PG 适配器与组合根（AgentRuntime、市场、
  sandbox、媒体、子 Agent、LiteXML 编辑器等动作经显式端口延后）；`group-management.vote`
  已实现 options/voters 校验并持久化 pending vote signal（返回 `voteId`），真实成员
  投票分发/tally 仍属 AgentRuntime。跨 store 创建/关联补偿、`agent-documents`
  `currentTopic` SQL 分页过滤与 Work `agent_delivery_works` 引用守卫已补齐。第三批 9 个工具包（notebook、page-agent、brief、verify、
  acceptance-evidence、self-iteration、activator、creds、user-interaction）由 LOBE-809
  接入真实领域/PG 适配器与组合根（`BUILTIN_TOOLS_WIRING_CONTENT_U_DELIVERY.md`）。
  第四批 6 个 UI/产物协议工具（a2ui、artboard、canvas、dashboard、attachments、auv）已由
  LOBE-810 接入真实/PG 适配器与组合根：attachments 复用知识库解析缓存与权限；
  artboard/canvas/dashboard 真实落库（artboards/artboard_*、works/work_versions/files、
  dashboards/dashboard_items/widgets/widget_versions/widget_runs），文件字节、前端协议、
  canvas guide 状态、sandbox runner、preset catalog 与 AUV device gateway 通过明确端口
  注入并在缺失时 fail closed；A2UI processor 与 Computer Use 默认使用 fail-closed 延迟
  端口。前端 React 渲染/Inspector 仍留在 SPA；完整 widget manifest/view 校验、cron 调度、
  A2UI/LiveSurface 与 AUV gateway 仍属后续装配。
  第五批 11 个 Tier 2/3 与网络工具通过 `Tier2Dependencies` 可选注入，提供 Runner/DeviceRelay/
  HTTP/SSRF 端口契约与 parked/Resume/Cancel 状态，不实现真实 gateway、设备隧道、外部 runner
  或网络访问。805 的 Message 适配器基于 conversation 域 `ChannelStore`（平台信息保存在
  通道/消息 metadata，不接外部 IM API）；Memory 适配器使用 `UserMemoryStore` 过滤/词法能力
  （不接向量 embedding）；Goal 适配器只创建 goal 与根节点（coordinator/Work Task 调度仍属
  AgentRuntime）。
  其余 builtin-tool 包（含 message 的 bot/messenger 管理、task 的 run/schedule/verify 等）
  留待后续批次；详见 `tools/README.md`、`BUILTIN_TOOLS_AGENT_N_DELIVERY.md` 与
  `CONTENT_INTERACTION_TOOLS_O_DELIVERY.md`、`BUILTIN_TOOLS_UI_DELIVERY.md` 与
  `BUILTIN_TOOLS_RUNNER_Q_DELIVERY.md` 与 `BUILTIN_TOOLS_WIRING_DELIVERY.md`。

## 第十八批：L3.x 残余运行时查询（LOBE-842）

按 integration README/审计 G-8 的映射补齐了不依赖外部服务的 server-only runtime 查询（保留在 store 层，
不经由公开 ConnectRPC 暴露，避免泄露跨用户/未认证数据）：

- `AgentBotProviderStore`：`FindEnabledByPlatformAndApplication`、`FindEnabledRuntimeByPlatformAndApplication`（含密文凭证）、
  `ListEnabledByPlatform`；`SystemBotProviderStore`：`FindEnabledByPlatform`、`FindEnabledRuntimeByPlatform`。
- `MessengerInstallationStore`：`FindByTenant`（活跃、可选 applicationID）、`FindRuntimeByTenant`（含密文凭证）、
  `ListExpiringSoon(within)`（排除已撤销与 >24h 过期旧行）。
- `MessengerAccountLinkStore`：`FindByPlatformUser`（safe projection）、`FindByPlatformUserWithCredentials`、
  `FindAllByPlatformWithCredentials`（server-only 轮询/迁移）、`FindByUserIDs(userIDs, workspaceScope)`。
- `AgentMailStore`：`HasSentInThreadTo`（unscoped，入站边回复判定）、`FindTextFromOtherSender`、
  `ListCodesFromOtherSenders`、`FindSecretRepeatedFromOtherSender`（均按 personal/workspace + agent 可用性作用域，按入站/非本人/时间窗过滤，
  subject+text 去除非字母数字后匹配，secret 支持 URL/长 token/混合字母数字串）。

真实 PG 测试见 `internal/domain/integration/store/runtime_queries_store_test.go`。
仍未实现：`Starred`/`archived`/read 列（冻结 schema 无列）、真实 SMTP/IMAP/OAuth、真实 IM 平台 binder/通知、部署管理员 RBAC 与跨进程审批存储。
