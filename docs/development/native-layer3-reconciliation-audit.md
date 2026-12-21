# Layer 3 收尾复核审计：旧缺口对账与 Layer 4 启动建议（LOBE-836）

- **审计类型**：只读复核审计 + 文档交付（不改业务代码、不改 `proto/`、不改生成物与迁移）
- **主线基线**：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`，分支 `refactor/native-backend`，HEAD `ac62162bbcece41dc91af195def6f13f3b5bdafc`（`📝 docs(integration): record Layer 3 batch 17 integration and gates (LOBE-835)`）
- **审计 worktree / 分支**：`/home/hardy/Workspace/LobeHub/lobehub-native-layer3-reconcile-audit-ar` / `refactor/native-layer3-reconcile-audit-ar`（从上述基线创建，未 push）
- **审计日期**：2026-12-22
- **规格依据**：`docs/development/native-backend-migration-spec.md` §3.2、§4、§6.1–§6.5、§8
- **对账基线**：`docs/development/native-layer3-completion-audit.md`（LOBE-820 快照，基线 `2466f136fd2a`）
- **新增批次依据**：`docs/development/native-layer3-batch-15-integration-report.md`、`native-layer3-batch-16-integration-report.md`、`native-layer3-batch-17-integration-report.md` 及各任务交付报告
- **本次基线门禁**：`go build ./...`、`go vet ./...`、`golangci-lint run ./...`、`make gen-check` 全部通过（见 §8）

> 口径说明：本报告中的 proto 服务/RPC 数来自当前 `proto/lobehub/v1/**/*.proto` 直接统计；挂载数来自 `internal/edge/assembly/runtime.go` 与 `internal/edge/server` 实际注册；测试数按 `internal/domain/<域>/{core,store,api}/**/*_test.go` 文件数 / `func Test` 数统计。状态统一记为：**retired**（旧缺口已被覆盖）、**partial**（主阻断面已覆盖，仍有残余）、**open**（仍存在，且不依赖 L4 运行期即可继续补）、**deferred**（依赖 L4/L5、外部平台或生产装配，合理延后）。

---

## 1. 执行摘要

1. **契约与挂载总账**：7 个域共 **72 个 proto service / 1050 个 RPC**，其中 **1 个空占位** `lobehub.v1.integration.IntegrationService`（0 RPC）。`internal/edge/assembly/runtime.go` 显式挂载 69 个服务，另由 `internal/edge/server` 固定挂载 `ResourcePermissionService` 与 `LLMGenerationTracingService`，合计 **71 个已挂载服务 / 1050 个 RPC**；**全部 71 个有 RPC 的服务均已挂载**，空占位按设计保持 404。
2. **三层测试齐备**：7 个域全部具备 `core/` 纯单测 + `store/` 真实 PG 测试（均含 `main_test.go` 临时库 harness）+ `api/` ConnectRPC 契约/PG 测试。LOBE-820 时唯一缺层的是 `model` 域（`core/` 为空）；LOBE-822 已补齐（core 4 文件 / 23 test，store 4 / 13，api 7 / 27），并填充 `ModelService`（22 RPC）。
3. **旧缺口对账**：LOBE-820 §5 列出的 P0/P1 阻塞项在批次 15–17 中均已获得覆盖：批次 15 关闭 knowledge 写侧/解析锁与可见性/FTS outbox、agent 管理、contacts 聚合；批次 16 关闭 model API/三层、conversation Message 主体、统一跨域 Trash 核心、identity 生命周期、workspace 深度语义与 audit 埋点、integration 应用层；批次 17 关闭 conversation Topic 子表与 legacy 迁移、EmojiPack/Channel RBAC 与 Trash、agent 跨域 rehome/trash、KB 契约细节、ToolRegistry 装配与文档漂移。LOBE-820 §7 的 6 条建议任务对应 LOBE-822～827，已全部执行。
4. **残余项性质**：仍真实存在的缺口全部是以下两类之一：**(i) 非阻塞的 L3 语义/契约残余**（已登记在各域 README，可做 L3.x 收尾或并入 L4 同类任务），**(ii) L4/L5 运行期与外部依赖项**（AgentRuntime、15 个 River 工作流、`lobe-gateway`、`lobe-worker` 运行接线、前端切换、真实外部平台/S3/ES、生产装配）。
5. **L3 准出结论**：**已达到规格 §8 的 Layer 3 准出标准，可以进入 Layer 4**。依据：7/7 域 `core/store/api` 三层测试齐备且最近全量门禁全绿；71/71 个有 RPC 服务已挂载；`depguard` 违规 0（`golangci-lint run ./...` = `0 issues.`）；`go build` / `go vet` / `make gen-check` 全通过；本审计未发现必须在 L3 修复、会阻塞 Layer 4 启动的问题（§6.2 记为「无」）。
6. **需并行关注的前置**：`internal/domain/conversation/api/README.md` 记录的 `HeteroOperationVerifier` / 内部令牌认证链尚未接入 `runtime.go`，属 LOBE-820 已归类的 (b) 延后项，但会在 Agent Operation 实时执行暴露后成为必需前置，建议作为 Layer 4 首批任务（L4A-3 / L4B-1）的共享前置一并交付。
7. **文档状态**：LOBE-834 已修正主要 README 的挂载/计数漂移；仍有三处局部历史措辞与一处已被批次 17 取代的 RPC 计数（1036 → 1050）建议在后续 docs 清理中标注，不阻塞准出（§6.5）。

---

## 2. 审计口径与证据

- **Proto / 挂载**：`proto/lobehub/v1/**/*.proto`；`internal/edge/assembly/runtime.go`、`internal/edge/server/server.go`；`internal/edge/assembly/README.md`、`internal/edge/middleware/scope.go`。
- **测试存在性**：`internal/domain/<域>/{core,store,api}/**/*_test.go` 与各域 `store/main_test.go` / `api/main_test.go` 临时 PG harness（`lobe_native_*` 前缀，结束后 DROP，不触碰 `lobechat_test_hl`）。
- **最近全量门禁**：`docs/development/native-layer3-batch-17-integration-report.md` §5（批次 17 合并后对全部 7 域、`internal/edge/...`、`cmd/...` 执行 `go test -p 1 -count=1`，exit 0）；批次 15/16 报告 §5 为历史记录。
- **本次执行门禁**：在审计 worktree、基线 `ac62162...` 上执行 `go build ./...`、`go vet ./...`、`golangci-lint run ./...`、`make gen-check`，原始结果见 §8；另对 7 域 `core/`、`integration/mcp`、`integration/mcp/core`、`integration/tools`、`internal/edge/middleware` 做了轻量单测复核（不创建临时库）。
- **逐域现状来源**：各域 `README.md`、`api/README.md`、`store/README.md`、`core/README.md`、交付报告与 `internal/edge/assembly/README.md`；所有结论回溯当前代码/契约，不直接沿用 LOBE-820 结论。
- **只读约束**：本审计不修改 `*.go`、`*.proto`、`gen/`、迁移或 Node 源码；不创建临时数据库；仅新增本报告。

---

## 3. 当前总账

### 3.1 Proto 服务 / RPC 与挂载

| 域 | proto 服务 / RPC | 空占位 | `runtime.go` 挂载 | 说明 |
| --- | ---: | ---: | ---: | --- |
| identity | 11 / 134 | 0 | 11 / 134 | `ResourcePermissionService` 由 `edge/server` 固定挂载 |
| conversation | 9 / 279 | 0 | 9 / 279 | `ConversationService` 131、Meeting 33、Channel 31、ChannelOps 31、EmojiPack 17 等 |
| model | 4 / 38 | 0 | 4 / 38 | `ModelService` 22（原空占位已填充）、Generation 9、Usage 4、Tracing 3 |
| knowledge | 10 / 136 | 0 | 10 / 136 | Knowledge 29、UserMemory 37、Expertise 28、KB Ops 8 等 |
| agent | 10 / 136 | 0 | 10 / 136 | Agent 33、AgentEval 45、Quota 11、Share 9、Label 8、Cron/History/Operation/Intervention/Document |
| workspace | 13 / 191 | 0 | 13 / 191 | Workspace 44、Task 34、Goal 30、Work 21、Project 20 等（LOBE-826 新增 15 RPC） |
| integration | 15 / 136 | 1（`IntegrationService`，0 RPC） | 14 / 136 | 14 个有 RPC 服务全部挂载；空占位按设计未挂载 |
| **合计** | **72 / 1050** | **1** | **71 / 1050** | 全部有 RPC 服务 100% 挂载；另 `lobehub.internal.v1.WorkerService` 属 Rust worker，不属 edge 面 |

- `internal/edge/middleware/scope.go`：**72** 条 service 规则（含空占位 1 条）+ **41** 条 procedure override，由 `TestEdgeTrafficMatrixScopeCoverageAudit` 对 71 个已挂载服务做显式覆盖审计。
- **LOBE-820 口径对比**：原 70 服务 / 887 RPC / 68 挂载；当前 +2 服务（Generation/Usage）、+163 RPC、+3 挂载（Model/Generation/Usage），且 `ModelService` 由空占位变为 22 RPC；`IntegrationService` 是唯一剩余空占位。

### 3.2 各域三层测试

| 域 | core 文件 / test | store 文件 / test（真实 PG） | api 文件 / test（Connect/PG） | 最近结果 |
| --- | ---: | ---: | ---: | --- |
| identity | 13 / 39 | 28 / 49 | 32 / 48 | 全绿（批次 17 §5） |
| conversation | 9 / 26 | 45 / 97 | 48 / 80 | 全绿 |
| model | 4 / 23 | 4 / 13 | 7 / 27 | 全绿（LOBE-822 新增三层） |
| knowledge | 17 / 79 | 52 / 176 | 40 / 112 | 全绿 |
| agent | 6 / 21 | 20 / 49 | 25 / 40 | 全绿 |
| workspace | 8 / 19 | 41 / 67 | 37 / 43 | 全绿 |
| integration | 7 / 23 | 16 / 44 | 23 / 43 | 全绿 |

补充测试面：`integration/mcp` 9 文件 / 36 test；`integration/tools` 44 / 118；`integration/tools/wiring` 21 / 38；`internal/edge/middleware` 5 / 22；`internal/edge/authn` 8 / 29；`internal/edge/authn/store` 8 / 28；`internal/edge/assembly` 6 / 32；`cmd/lobe-core` 2 / 5；`internal/platform/redis` 42 / 50。批次 17 报告 §5.1 的 68 个包（53 `ok` + 15 无测试 `?`）全部通过、无 FAIL/panic；批次 16 报告 §5.1 更广口径（含 platform/redis）的 112 个包（95 `ok` + 17 无测试 `?`）亦全部通过。

### 3.3 depguard 与静态架构门禁

- `.golangci.yml` 仅启用 `depguard`，共 **9** 条规则：1 条 `domain-core-pure`、7 条 `domain-<域>-no-cross-layer`、1 条 `domain-no-direct-redis`。
- `domain-core-pure` 覆盖 7 域（model/core 在 LOBE-822 后有真实代码与测试样本，不再空转）。
- 本次 `golangci-lint run ./...`：**`0 issues.`**（exit 0）；跨层/跨域/裸 Redis 违规数为 0。

### 3.4 Builtin Tools 与 ToolRegistry 装配

- 基线冻结包：`packages/builtin-tool-*` 共 **44** 个目录；原生注册 **47 个 canonical identifier**（6 首批 + 15 第二批 + 9 内容/交互/验证 + 6 UI/产物 + 11 Tier 2/3）+ **3 个 legacy alias**（`lobe-goal`、`lobe-skills`、`lobe-dashboard`）。
- **Tier 1（36 = 30 + 6）**：已由 LOBE-805/808/809/810 接入 `tools/wiring` 真实领域/PG 适配器；LOBE-833 在 `internal/edge/assembly/tools.go` 组合 36 个工具（`expectedTier1ToolCount=36`、缺一 fail-closed），通过 `Runtime.ToolRegistry()` 暴露，并在 `cmd/lobe-core/main.go` 监听前校验/记录 `tier1_tools=36`。A2UI / Computer Use 为 deferred 端口，返回 `unavailable`。
- **Tier 2/3（11）**：`lobe-remote-device`、`lobe-local-system`、`claude-code`、`builtin-agent-mail`、`lobe-mcp-events`、`lobe-cloud-sandbox`、`lobe-browser`、`lobe-image-generation`、`lobe-video-generation`、`lobe-web-browsing`、`lobe-webhook`——仅端口契约 + fake 测试，**未注册**，调用返回 `unknown_tool`，真实 Runner/DeviceRelay/HTTP/SSRF 适配器属 L4/L5。

### 3.5 本次基线门禁

- `go build ./...` exit 0
- `go vet ./...` exit 0
- `golangci-lint run ./...` → `0 issues.` exit 0
- `make gen-check`（`buf generate` + `sqlc generate`）exit 0，无生成物差异
- 轻量复核：7 域 `core` + `integration/mcp` + `integration/mcp/core` + `integration/tools` + `internal/edge/middleware` 全部 `ok`（见 §8）

---

## 4. LOBE-820 旧缺口逐条对账

### 4.1 LOBE-820 §5「剩余 L3 阻塞项」对账

| 旧优先级 / 旧条目（关联 ID） | 对账状态 | 覆盖任务（批次） | 当前依据与残余（分类） |
| --- | --- | --- | --- |
| P0 Knowledge 文档写侧闭环（K-1） | **retired** | LOBE-815（批 15） | `wiring.RoomWriter` 已落地单事务 `expectedUpdatedAt` 并发校验、`document_history` 追加/autosave 窗口、mention diff、files mirror、Work 登记与 `doc.updated` hook、edit-lock 守卫。残余：真实 live collab room 投影/条件写/重试、`dropPageRooms`、真实 WebSocket/Redis Streams 事件传输、默认 `MentionNotifier` → **deferred**（L4B/L5/外部）。 |
| P0 Knowledge 文档解析/锁/分享/可见性与 UpdateFile mirror（K-2） | **retired** | LOBE-816（批 15） | 8 个 RPC（`ParseDocument`/`ParseFileContent`/`Acquire/Get/ReleaseDocumentLock`/`SetDocumentVisibility`/`PublishDocumentToWorkspace`/`TransferDocument`）已挂载；Redis edit lock；`FileWriteStore.UpdateFile` 同事务 mirror 同步 + `file:update` 守卫。残余：`copyDocumentToWorkspace`、`file.publishFileToWorkspace`/`setFileVisibility` 未暴露 → **open（非阻塞契约项）**；`lock.changed` 事件与真实 room → **deferred**。 |
| P0 Knowledge FTS outbox 触发器补齐（K-3） | **retired** | LOBE-819（批 15） | `messages`/`topics` 已在 conversation/workspace/agent store 事务入队，`userMemories` 及 memory 子表已在 knowledge store 入队；真实 PG 测试覆盖 `user_memory_fts_outbox_test.go` 等。残余：真实 Elasticsearch/全量重建/drain 周期任务 → **deferred**（worker/运维）。 |
| P0 Agent 管理收尾（A-1） | **retired** | LOBE-817（批 15） | `UpdateAgent` 深度合并/删除键/受保护字段/legacy graph 迁移；`GetBuiltinAgent`、`CreateAgentOnly`、`AddPlatformAgent`/`ListPlatformAgents`、`RankAgents`、`GetAgentDeleteImpact`、`GetGroupMembershipImpact`、`UpdateAgentPinned`、`QueryAgentsBoundToDevice`、`TransferAgentOwnership` 与 `resource_permissions`/workspace RBAC 细粒度权限已落地。残余：设备绑定/fixed execution target 校验、subagent legacy effort 迁移、shared-agent model allowlist、edit lock、知识库/文件挂载 RPC、plugin mode、async transfer job 查询、marketplace/fork/session resolve → **open/deferred**。 |
| P0 Conversation Contacts 关系聚合（C-4） | **retired** | LOBE-818（批 15） | `scopeRole`、`search`/`relationTo`/`listPeople`、地址簿、profile 聚合、agent share link、`ListExternalWorkspaces`/`OpenToExternal`/`RemoveExternal` 与双向语义已覆盖。残余：好友通知/推送/实时在线状态 → **deferred**。 |
| P0 Model API 与三层覆盖（M-1、M-2） | **retired** | LOBE-822（批 16） | `ModelService` 22 RPC、`GenerationService` 9、`UsageService` 4，加既有 Tracing 3，共 4 服务 / 38 RPC 全部挂载；`core/`、`store/`（真实 PG）、`api/`（契约 + PG）齐备。残余：connectivity/runtime-state/model-card 合并、generation 删除与封面（S3）、agent usage/profile stats、aiChat、image/video/music/tts/asr/ComfyUI 对外 API、metric → **deferred**（L4/L5/外部）。 |
| P0 统一跨域 TrashService（C-3、K-4） | **partial（主项 retired）** | LOBE-824（批 16）、LOBE-830（批 17）、LOBE-831（批 17） | conversation（topic/message/thread/topicComment/topicDocument）+ agent + knowledge（document/file/knowledgeBase）+ channel/channelThread 已收编；owner/admin 跨成员管理、`meta.private` 快照、跨域 registry prune、对象删除端口、`Tick` sweep 端口与 agent purge 清理已落地。残余：`task`/`widget`/`dashboard`/`project`/`goal`/`work`/generation*/`user_memories`/`agent_skills`/`agent_cron_jobs`/`chat_groups`/`session_groups`/`metrics` 等 roots、真实 sweep worker、真实 S3 清理 → **open（非阻塞）/deferred**。 |
| P1 Conversation MessageService 剩余契约（C-1） | **partial（主体 retired）** | LOBE-823（批 16）、LOBE-829（批 17） | 新增 39 个 Message RPC，覆盖关系装配、批量变更、搜索/统计/树/分支、pg 查询与外部端口 fail-closed；Clone/Fork/Branch 子表复制已由 829 补齐。残余：translate/TTS/RAG 实际生成（外部模型）→ **deferred**；`GetTopicPreviews`/`DiagnoseTopic`/`RepairTopic`/`AssertToolDispatch` 仍 fail-closed、group 虚拟合成、topic usage 重算、branch snapshot、`GetMessages` 非 UIChatMessage、BM25/rank → **open（非阻塞，其中多项依赖 runtime/外部）**。 |
| P1 Conversation Topic 剩余语义（C-2） | **partial（主体 retired）** | LOBE-813、LOBE-829（批 17） | `message_translates/tts/queries/query_chunks/chunks/files` 复制、group/tool md5 前缀、per-model legacy reasoning 迁移、TopicComment 审核/恢复 RBAC、TopicDocument 去重/agentShare 作用域/分页已在 829 闭环。残余：`GetTopics` 的 `withDetails`/最新消息排序/live marker rank、`UpdateTopic`/`UpdateTopicMetadata` 的 model/provider 副作用、`GetTopicTranscriptOperation` 的 `HeteroOperationVerifier`、`ImportHeteroSessions`/`GetHeteroSessionImportStatus` → **open/deferred**（后两项属 runtime/hetero 导入）。 |
| P1 Conversation 内容协作 / Channel（C-5、C-6、C-7a） | **partial（主体 retired）** | LOBE-829、LOBE-830（批 17） | EmojiPack 17 RPC（pack CRUD/可见性/发现、custom emoji 批创/更新/删除/保存/favorites/resolve、`global_files` 元数据）；TopicComment `ModerateRemoveTopicComment`/RBAC 恢复；Channel workspace 成员/RBAC、sections/message files 分页、channel/channelThread Trash。残余：emoji `removed_at` 恢复/workspace-scope pack 管理/分享链接、真实图片处理/对象存储、`WatchEvents`/mention 通知、Channel 实时 WS/SSE 与 Agent 身份/routing/job worker、Meeting 真实音视频/转写 → **open/deferred**。 |
| P1 Identity transfer / favorite / user lifecycle（I-1–I-4） | **partial（主体 retired）** | LOBE-825（批 16） | `ApproveTransferRequest` 单事务迁移 agent/group 及辅助行（labels/quota/accounts/spaces/mounts/documents/topics）并 settle 通知；Favorite `ReorderFavorites`/`UpdateFavorite`；`DeleteUserProfile` share-visitor/channel/oidc/pending-transfer 清理；OIDC 级联与 `CleanupExpiredOAuthArtifacts`。残余：`ListTransferRequests` 仅 initiator/recipient（无 admin/workspace 全局查询与 enrichment）、agent 深度 transfer（connectors/expertise/topic checkpoint 重映射、document/file/kb transfer 类型仍拒绝）、refresh grace 仍签发新 refresh token、无批量分批删除与后台过期清理 → **open/deferred**；`/oidc/*` HTTP 端点 → **deferred**（L5）。 |
| P1 Agent 资源 / transfer / trash 语义（A-2、A-3） | **partial（A-3 retired，A-2 仍 open）** | LOBE-831（批 17） | 831 在单事务内完成跨 scope transfer 与同 workspace handover 的跨域 rehome（labels/quota/spaces/knowledge/file mounts/connectors/expertise/documents/junctions）与 trash/purge 副作用（agent documents/uploads、visitor 上传、tool-result 图片、global_files、agent spaces、webhooks、connector 解挂、worktree pending/restore guard、`deleted_by_user_id`）。残余：异步 history backfill/transfer job/通知/gateway/S3 → **deferred**；A-2 的 AgentDocument VFS/模板/headless editor、UpdateAgentDocument policy/access 5-bit、AgentShare force-disable/view counter/软删语义、AgentLabel `agent_label:*` 自定义角色与 usage_count 物化 → **open（非阻塞）/deferred**。 |
| P1 Workspace Task / Project / Goal / Work 深度语义（W-1–W-3、W-5、W-6、W-7） | **partial（主体 retired）** | LOBE-826（批 16） | Task `context/config` 深合并与删除、assignee 切换清 stale repos、可见性/子树/整树/批量；Project `Move`/overviews/`MoveProjectTask`、WorkingDirectory `Resolve`/`ListTopics`/`AssociateTopic`/execution order；Goal config 合并/成本汇总/graph work 快照/访客脱敏；Work opt-in 读门禁/live filter/引用守卫；Removed/Assignable 成员查询与删除守卫；`AuditLogWriter` 接入 workspace/task/project/goal/work/lifecycle 写路径。残余：TaskShare/TaskAcceptance/TaskChatGroup/copyTaskToWorkspace/自动 tick/批量 edit-lock、Goal wrap-up 前置/订阅 hydrate/Work live 二次守卫、Work provider 归一化与发布副作用/Trash 登记、workspace settings/plan/API key+connector helper、gateway socket/邮件/通知、audit 导出/归档/保留 → **open/deferred**。 |
| P1 Integration MCP Elicitation 持久化与交互恢复（G-1） | **retired** | LOBE-827（批 16） | 新增 Redis `mcpelicitation` store（key 前缀、版本 CAS、24h TTL、损坏 fail-closed）、`StartConnectorToolCall`/`GetConnectorToolCall`/`ResolveConnectorToolCall`/`CancelConnectorToolCall`，覆盖挂起/恢复/超时/取消/首胜幂等/跨用户隔离；`runtime.go` 在 Redis 启用时注入。残余：PG store（Redis 已覆盖跨进程恢复，非必需）、分布式 Wait 唤醒 worker、stdio/cloud/gateway 设备隧道、MCP Apps UI、Composio → **deferred**（L4/L5）。 |
| P1 Integration Connectors / Webhooks 应用层（G-3、G-6） | **retired** | LOBE-827（批 16） | Connector agent bind/unbind/copy/mount/unmount、私有/共享校验、`admins_only` member policy（Get/Update）+ workspace audit；Inbound Webhook `ListInboundWebhookDeliveryTargets`、`Upsert/RemoveInboundWebhookRoute`、`expected_config` CAS、`RecordDelivery`/`RecordRunStarted`/`UpdateIfStatus`、workspace audit。残余：完整 `PermissionEvaluator` 矩阵/device binding/`connectorEval`、HTTP receiver/`sendTest`/`listDeliveries`/gateway 投递/sweep/真实平台 → **deferred**。 |
| P1 Integration Messenger / AgentInbox / AgentMail（G-8） | **partial** | LOBE-827（批 16） | AgentInbox `agent_mails` join、wake claim/release/markWoken/waitConsumedBy、digest claim、配额；Messenger link token Redis 流程已交付并装配。残余：`SystemBotProvider` 部署管理员 RBAC、`AgentBotProvider` 跨 scope reclaim/delete、`MessengerInstallation` `listExpiringSoon`/`findByTenant`、`MessengerAccountLink` 运行时凭据查询、AgentMail `findTextFromOtherSender`/`findSecretRepeatedFromOtherSender`/`hasSentInThreadTo`、完整 cloud RBAC → **open/deferred**。 |
| P2 Knowledge/Document 契约保真（K-5、K-6a） | **partial** | LOBE-832（批 17） | `GetKnowledgeTreeHealth` 错误语义、`CopyToWorkspace` 软删复制语义固定、目标 workspace `NotFound`、可注入存储配额端口、AgentSpaces 特性开关 option、KB 可见性资源事件端口已落地。残余：KB Update 无法表达 null 清空、NULL/空串与 JSON null 不可区分、`DocumentHistoryListItem.editor_ids` 丢失 NULL/空数组差异、`AddFilesToKnowledgeBase` 宽松校验与无跨条事务、`SnapshotPageVersion` 恒 `recorded=false`（无 live room）、真实 billing/runtime-config 服务 → **open（契约限制/非阻塞）/deferred**。 |
| P2 Tier 1 工具语义保真（G-10） | **retired（可纯逻辑部分）** | LOBE-827（批 16） | `group-management.vote`、群组/计划跨 store 失败补偿、`agent-documents.currentTopic` SQL 下推、Work `agent_delivery_works` 引用守卫已落地。残余：agent-documents Lexical/LiteXML 快照与 `modifyNodes`（需 headless editor/runtime）→ **deferred**。 |
| P2 文档过期清理与索引（I-7、C-9、M-4、K-9、A-5、W-9、G-12） | **retired（主体）** | LOBE-834（批 17）、LOBE-822/833 | identity/agent/knowledge/workspace/integration/model README 已改为当前挂载状态；edges traffic 审计报告补当前状态注记；assembly README 同步 71 服务 / 1050 RPC / 72 规则 / 41 override；tools README 顶部补当前状态。残余：见 §6.5（4 处局部历史措辞/旧计数）。 |

### 4.2 LOBE-820 §7 建议的 6 个任务落实情况

| 旧建议任务 | 对应执行任务 | 批次 | 状态 |
| --- | --- | --- | --- |
| 1. L3-MODEL-API | LOBE-822 | 16（LOBE-828 集成） | 已完成；三层测试与 4 服务挂载；残余为 L4+ |
| 2. L3-CONVERSATION-MESSAGE | LOBE-823（+ LOBE-829/830 收尾） | 16/17 | 已完成主体；残余 open/deferred 见 §4.1 |
| 3. L3-UNIFIED-TRASH | LOBE-824（+ LOBE-830 channel、831 agent 细节） | 16/17 | 已完成 conversation/agent/knowledge/channel 核心；其余 roots deferred |
| 4. L3-IDENTITY-LIFECYCLE | LOBE-825 | 16 | 已完成主体；深度迁移/OIDC HTTP 等 deferred |
| 5. L3-WORKSPACE-DEEP | LOBE-826 | 16 | 已完成主体；运行期/工作流项 deferred |
| 6. L3-INTEGRATION-CLOSURE | LOBE-827 | 16 | 已完成主体；G-8 部分残余与外部运行期 deferred |

### 4.3 逐域旧缺口 ID 对账

| ID | 状态 | 覆盖任务 | 残余 / 归类 |
| --- | --- | --- | --- |
| I-1 | retired | LOBE-825 | 仅外部通知投递 deferred |
| I-2 | partial | LOBE-825 | 收藏 reorder/update、approve 事务已闭环；transfer 全局/admin 查询与资源 enrichment open |
| I-3 | retired | LOBE-825 | 单事务清理已对齐；无批量分批删除（schema 限制，open） |
| I-4 | partial | LOBE-825 | 级联/过期清理 RPC 已闭环；refresh grace 重签仍 open；OIDC HTTP deferred（L5） |
| I-5 | deferred | — | Session/OIDC SQL store、内部令牌/`HeteroOperationVerifier` 装配（L4B/L5） |
| I-6 | deferred | — | 真实通知/推送、WebAuthn/2FA、HTTP 登录路由、头像对象存储（L4/L5/外部） |
| I-7 | retired | LOBE-834 | identity README 已更新 |
| C-1 | partial | LOBE-823/829 | 外部 translate/TTS/RAG deferred；4 个 fail-closed RPC、group 虚拟合成、topic usage、branch snapshot、UIChatMessage 形状 open/deferred |
| C-2 | partial | LOBE-813/829 | Topic 子表/md5/legacy/审核/去重/作用域已闭环；GetTopics 细节、metadata 副作用、hetero verifier/import open/deferred |
| C-3 | partial | LOBE-824/830/831 | 统一 Trash 核心已闭环；其它 trash-aware roots 与 sweep/S3 deferred（记为非阻塞 open） |
| C-4 | retired | LOBE-818 | 通知/在线状态 deferred |
| C-5 | partial | LOBE-830 | EmojiPack CRUD/favorites/global_files 元数据已闭环；恢复/workspace 管理/图片处理/对象存储 open/deferred |
| C-6 | partial | LOBE-829 | 审核/去重/作用域/分页已闭环；WatchEvents/mention 通知 deferred |
| C-7a | retired | LOBE-830 | Channel RBAC/分页/Trash 已闭环 |
| C-7b | deferred | — | Channel 实时 WS/SSE、Agent 发消息 routing、ChannelOps worker、Meeting 音视频/转写（L4/L4B） |
| C-8 | deferred | — | hetero importer、worktree gateway、Redis 运行态、LLM 摘要、FTS 外部 prefilter（L4） |
| C-9 | retired | LOBE-834 | conversation README/API/store 及交付报告已注明当前状态 |
| M-1 | retired | LOBE-822 | 4 服务 38 RPC 已挂载；runtime/外部能力 deferred |
| M-2 | retired | LOBE-822 | core/store/api 三层测试齐备 |
| M-3 | deferred | — | Layer 2B 运行期扩展（quota/usage/async/music/polling/provider 细节） |
| M-4 | retired | LOBE-822/834 | model 顶层 README 与 API README 已更新 |
| K-1 | retired | LOBE-815 | live room/事件传输/默认 notifier deferred |
| K-2 | retired | LOBE-816 | 8 RPC + mirror 已闭环；`copyDocumentToWorkspace`/file publish 等 open |
| K-3 | retired | LOBE-819 | messages/topics/userMemories 已覆盖；ES/reindex deferred |
| K-4 | retired | LOBE-824 | KB/document/file trash 与对象清理已闭环；knowledge transfer/agentShare 回收站作用域 open |
| K-5 | partial | LOBE-832 | TreeHealth/Copy/target NotFound 已闭环；null/NULL/editor_ids/AddFiles 校验等契约边缘 open |
| K-6 | partial | LOBE-832 | 配额端口/开关 option/事件端口已落；真实 billing/runtime-config deferred |
| K-7 | deferred | — | UserMemory/Expertise 工作流与向量抽取（L4A） |
| K-8 | deferred | — | 真实 S3/ES/worker 生命周期、page room、embedding 多协议、后台队列（L4/L5/外部） |
| K-9 | retired | LOBE-834 | knowledge README/API/store 已更新 |
| A-1 | retired | LOBE-817 | 设备/fixed target、edit lock、KB/file 挂载 RPC、plugin mode、async job 查询等 open/deferred |
| A-2 | partial / open | — | AgentDocument VFS/editor deferred；AgentShare/AgentLabel 细节仍 open（非阻塞） |
| A-3 | retired | LOBE-831 | 异步 backfill/transfer job、通知、gateway/S3 deferred |
| A-4 | deferred | — | AgentRuntime、Cron、Operation/Intervention 执行、Eval 执行、Provider 管理（L4A） |
| A-5 | retired | LOBE-834 | agent README/API README 已更新 |
| W-1 | partial | LOBE-826 | 深合并/子树/批量已闭环；TaskShare/Acceptance/ChatGroup/copy/auto tick/edit-lock open/deferred |
| W-2 | partial | LOBE-826 | 无 gateway 的 Project/WorkingDirectory RPC 已闭环；statPath/env auto-ensure/自动建 agent/环境/S3 deferred |
| W-3 | partial | LOBE-826 | config merge/汇总/hydrate/脱敏已闭环；wrap-up 前置/订阅 hydrate/live 二次守卫 open/deferred |
| W-4 | deferred | — | Goal 归档/播种/coordinator/评审工作流（L4A） |
| W-5 | partial | LOBE-826 | 读门禁/live filter/引用守卫已闭环；provider 归一化/发布/对象存储/Trash 登记 deferred |
| W-6 | partial | LOBE-826 | 成员查询/删除守卫/审计已闭环；gateway socket/邮件/通知/settings/plan open/deferred |
| W-7 | partial | LOBE-826 | AuditLogWriter 已接入各写路径；导出/归档/保留/SIEM deferred |
| W-8 | deferred | — | ProjectSite/Review 自动评审、LLM、自动部署（L4/L5） |
| W-9 | retired | LOBE-826/834 | workspace README/TASK_REPORT 等已更新 |
| G-1 | retired | LOBE-827 | Redis store + 交互 RPC 已闭环；分布式唤醒/stdio/cloud/MCP Apps/Composio deferred |
| G-2 | deferred | — | MCP 远程运行期范围（stdio/cloud/设备隧道/多账户/worker/Prompts 等） |
| G-3 | retired | LOBE-827 | agent 绑定/挂载/RBAC/审计已闭环；完整 PermissionEvaluator/device binding/connectorEval deferred |
| G-4 | deferred | — | 真实 OAuth 回调/token refresh、Composio、外部 manifest（L4/L5/外部） |
| G-5 | deferred | — | Inbound Webhook HTTP receiver、gateway 投递/重试、sweep、MCP Events 远端握手 |
| G-6 | retired | LOBE-827 | 应用层规则/RPC/维护写入/审计已闭环；sendTest/deliveries/receiver/sweep deferred |
| G-7 | deferred | — | 真实 IM/SMTP/IMAP/Market/Skill 执行、gateway 外部平台（L4/L5/外部） |
| G-8 | partial | LOBE-827 | Inbox join/wake/digest/quota、link token Redis 已闭环；SystemBot RBAC/AgentBot reclaim/Installation 查询/AgentMail helper open/deferred |
| G-9 | partial | LOBE-833 | Tier 1 36 工具已接入 assembly/cmd；Tier 2/3 11 工具未注册、真实 runner/设备隧道 deferred |
| G-10 | retired | LOBE-827 | vote/补偿/查询/引用已闭环；LiteXML/Lexical 快照 deferred |
| G-11 | deferred | — | Tier 1 依赖 AgentRuntime/外部服务动作、Tier 2/3 真实端口、动态审批/parked ticket（L4/L5） |
| G-12 | retired | LOBE-834/833 | integration API/README 与 tools README 当前状态已更新 |

---

## 5. 当前逐域状态

### 5.1 identity（11 服务 / 134 RPC，全挂载）

- 已挂载：Session、ApiKey、Auth、Notification、OAuthApp、OAuthHandoff、OAuthServer、PushToken、Favorite、TransferRequest、ResourcePermission。`OauthHandoffService` 为有意公开合约，其余要求认证（API Key；Session/OIDC/内部令牌未接）。
- 最新收尾：LOBE-825 完成 transfer 实际迁移与通知 settle、Favorite `ReorderFavorites`/`UpdateFavorite`、`DeleteUserProfile` 业务清理、OIDC client 级联与 `CleanupExpiredOAuthArtifacts`；单事务复核消除 approve 竞态。
- 仍存在：transfer 仅 party 可查（无 admin/workspace 全局查询与资源 enrichment）；深度跨域 transfer（connectors/expertise/history remap、document/file/kb transfer 类型创建期拒绝）；refresh grace 仍重签新 token；Session/OIDC/内部令牌/Webhook 认证器与 `/oidc/*`、`/.well-known/*` HTTP 端点未接线；真实通知/推送/WebAuthn/2FA 加密未实现。

### 5.2 conversation（9 服务 / 279 RPC，全挂载）

- 已挂载：Conversation（131）、Trash、Channel（31）、ChannelOps（31）、Meeting（33）、Contact（15）、ContactRequest（6）、ContactTag（9）、EmojiPack（17）。
- 最新收尾：LOBE-823 交付 Message 39 RPC 与关系装配；LOBE-818 Contacts 聚合；LOBE-829 Topic 子表复制/md5 前缀/legacy reasoning 迁移、TopicComment 审核/恢复、TopicDocument 去重与 agentShare 作用域/分页；LOBE-830 EmojiPack CRUD、Channel RBAC/分页/Trash。
- 仍存在：`GetTopicPreviews`/`DiagnoseTopic`/`RepairTopic`/`AssertToolDispatch` 仍 fail-closed；translate/TTS/RAG 实际生成与摘要、IM 渠道消息、group 虚拟合成、topic usage 重算、branch snapshot、UIChatMessage 形状、`GetTopics` details/live marker、metadata 副作用、hetero import、`HeteroOperationVerifier` 接线；Emoji 恢复/workspace 管理/图片处理与对象存储、WatchEvents/mention 通知、Meeting 音视频/转写；Trash 其余 roots 与 sweep。

### 5.3 model（4 服务 / 38 RPC，全挂载）

- 已挂载：`ModelService`（22）、`GenerationService`（9）、`UsageService`（4）、`LLMGenerationTracingService`（3）。
- 最新收尾：LOBE-822 填充原空 `ModelService`，补齐 provider/model 目录、配置、order、reasoning 偏好、generation/batch/topic/async task 与 usage 查询，并新增 core/store/api 三层测试。
- 仍存在：provider connectivity/runtime state/binding、内置 model-card 合并、generation 删除/封面/视频延迟（S3）、agent usage/profile 统计、aiChat、生成入口对外 ConnectRPC、metric 属后续；Layer 2B 运行期扩展（quota/usage 持久化、异步任务/polling、多协议 embedding 等）延后。

### 5.4 knowledge（10 服务 / 136 RPC，全挂载）

- 已挂载：Knowledge、KnowledgeBaseOps、DocumentComment、DocumentLike、DocumentShare、FileShare、FileService、UploadService、UserMemory、Expertise。
- 最新收尾：LOBE-815 文档写侧（history/autosave/mention/files/Work/edit lock/并发）；LOBE-816 parse/lock/visibility/publish/transfer + UpdateFile mirror；LOBE-819 FTS outbox messages/topics/userMemories；LOBE-824 Trash document/file/kb + 对象清理；LOBE-832 TreeHealth 错误语义、Copy 语义、目标 workspace NotFound、配额/开关/事件端口。
- 仍存在：live collab room/`dropPageRooms`/真实事件传输/默认 MentionNotifier；`copyDocumentToWorkspace`、file publish/setVisibility；契约保真边缘（KB Update null、NULL/空串、editor_ids、AddFiles 宽松校验）；knowledge transfer/agentShare 回收站作用域；reindex/ES/S3 集群；UserMemory/Expertise 工作流与向量抽取。

### 5.5 agent（10 服务 / 136 RPC，全挂载）

- 已挂载：Agent（33）、AgentEval（45）、Operation、Intervention、Quota、CronJob、HistoryJob、AgentDocument、AgentShare、AgentLabel。
- 最新收尾：LOBE-817 管理收尾（深度合并/管理 RPC/权限）；LOBE-831 跨域 transfer/handover rehome 与 trash/purge 外部副作用清理（含对象删除端口、worktree pending/restore、`deleted_by_user_id`）。
- 仍存在：AgentRuntime/Cron/Operation/Intervention 真实执行、AgentEval 执行/评分/River、Provider 管理与计价扣费；AgentDocument VFS/headless editor、AgentShare force-disable/view counter/软删语义、AgentLabel 自定义角色/usage_count 物化；设备目标校验/model allowlist/edit lock/KB&file 挂载 RPC/async transfer job/notifications。

### 5.6 workspace（13 服务 / 191 RPC，全挂载）

- 已挂载：Workspace（44）、Task（34）、Goal（30）、Work（21）、Project（20）、ProjectWorkingDirectory（10）、ProjectOps 4 服务（Review/Site/Agent/ChatGroup）、TaskComment、TaskActivity、WorkspaceAudit。
- 最新收尾：LOBE-826 Task 深合并/子树可见性/批量、Project/WorkingDirectory 无 gateway RPC、Goal config/成本/快照/脱敏、Work 门禁/live filter/引用守卫、成员查询/删除守卫、`AuditLogWriter` 全写路径埋点。
- 仍存在：TaskShare/Acceptance/ChatGroup/copy/auto tick/批量 edit-lock；Goal wrap-up 前置/订阅 hydrate/coordinator 工作流；Work provider 归一化/发布/对象存储/Trash 登记；workspace settings/plan/API key+connector helper、gateway socket/邮件/通知；audit 导出/归档/SIEM；ProjectSite/Review 自动评审、device statPath、env auto-ensure/S3 清理。

### 5.7 integration（15 服务 / 136 RPC，14 个有 RPC 全挂载，1 空占位）

- 已挂载：Device、Connector、ConnectorOAuth、ConnectorTool、ConnectorScope、InboundWebhook、AgentBotProvider、SystemBotProvider、MessengerInstallation、MessengerAccountLink、AgentInbox、Plugin、Skill、AgentMail；空占位 `IntegrationService` 未挂载。
- 最新收尾：LOBE-827 MCP Redis Elicitation + 交互 RPC、Inbound Webhook 应用层与审计、Connector agent 绑定/RBAC/审计、AgentInbox join/wake/digest/quota、Messenger link token Redis、Tier1 `vote`/补偿/查询语义；LOBE-833 ToolRegistry 36 Tier1 接入 assembly/cmd；LOBE-831 agent purge 清理 inbound webhooks/connector 标记。
- 仍存在：真实 MCP stdio/cloud/gateway 隧道与分布式唤醒、MCP Apps/Prompts/Sampling/Composio；真实 OAuth 回调/refresh、外部 IM 平台/SMTP/IMAP/Market/Skill 执行；Webhook HTTP receiver/投递/重试/测试/维护 sweep/日志清理；Messenger Installation/AccountLink 运行时查询、SystemBot 部署管理员 RBAC、AgentBot 跨 scope reclaim、AgentMail helper；Tier 2/3 11 工具真实端口与 Tier1 运行期动作。

### 5.8 横向：Trash / Builtin Tools / Edge

- **Trash**：统一 `TrashService` 已支持 conversation 6 类 + agent + document/file/knowledgeBase + channel/channelThread；owner/admin 跨成员管理、`meta.private`、registry prune、purge 对象清理端口、`Tick` 端口就绪。未收编 roots 与真实 sweep/S3 见 §6.3/§6.4。
- **Builtin Tools**：47 canonical / 44 包 / 3 alias；36 Tier1 已由 assembly 暴露 `Runtime.ToolRegistry()`，11 Tier2/3 未注册（fail-closed `unknown_tool`）。
- **Edge**：API Key 逐路径 scope + 41 override、限流、trace/access log/panic recover 已由真实流量矩阵审计；Session/OIDC/内部令牌/Webhook 签名认证器尚未接入装配（delayed）。

---

## 6. L3 准出结论

### 6.1 对规格 §8 准出标准的逐项核对

| 准出条件（spec §8） | 现状 | 结论 |
| --- | --- | --- |
| 每个域完成 `core/` 纯单测 | 7/7 域均有 core 测试（min model 4 文件 / 23 test）；`domain-core-pure` 生效 | 满足 |
| 每个域完成 `store/` 真实 PG 集成测试 | 7/7 域均有 store 测试与 `main_test.go` 临时 PG harness | 满足 |
| 每个域完成 `api/` ConnectRPC 契约测试 | 7/7 域均有 api 测试与 PG/Connect 契约 | 满足 |
| `depguard` 跨层/跨域违规数为 0 | `golangci-lint run ./...` = `0 issues.`（9 条规则） | 满足 |
| 契约/生成物/构建健康 | `go build`、`go vet`、`golangci-lint`、`make gen-check` 全通过；71/71 有 RPC 服务挂载 | 满足 |

### 6.2 (a) 仍应在 Layer 3 补的阻塞项

**无。**

依据：规格 §8 对 Layer 3 的硬准出就是上表 4 项，当前全部满足；全部 71 个有 RPC 的 ConnectRPC 服务已挂载并有 handler/store/契约测试，唯一空占位 `IntegrationService` 无 RPC、按设计不挂载（不构成失败面）；`depguard` 违规 0；基线门禁与最近全量测试均通过。本审计未发现任何必须在 L4 启动前修复的正确性、安全边界或装配阻塞问题。

### 6.3 非阻塞 L3 残余（不阻塞 L4，建议 L3.x 或并入 L4 对应任务）

1. **统一 Trash 其余 roots**：task/widget/dashboard/project/goal/work/generation*/user_memories/agent_skills/agent_cron_jobs/chat_groups/session_groups/metrics + 真实 sweep/S3 清理（需各域生命周期与运行期配合）。
2. **Conversation 语义残余**：4 个 fail-closed RPC（`GetTopicPreviews`/`DiagnoseTopic`/`RepairTopic`/`AssertToolDispatch`）、group 虚拟合成、topic usage 重算、branch snapshot、`GetTopics` details/live marker、metadata 副作用、hetero import、Emoji 恢复/workspace 管理。
3. **Identity 残余**：transfer 全局/admin 查询与资源 enrichment、深度跨域迁移（connectors/expertise/document remap）、refresh grace 复用、用户删除分批、OIDC HTTP 端点。
4. **Agent 残余**：AgentDocument VFS/headless editor、AgentShare force-disable/view counter、AgentLabel 细粒度 RBAC/物化、设备目标/模型 allowlist/edit lock、KB/file 挂载 RPC、async transfer job、通知。
5. **Knowledge 契约保真**：KB Update null 清空、NULL/空串与 JSON null 区分、history `editor_ids`、`AddFilesToKnowledgeBase` 校验/事务、`copyDocumentToWorkspace`/file publish/setVisibility、storage quota 真实策略、runtime-config。
6. **Workspace 残余**：TaskShare/Acceptance/ChatGroup/copy/自动 tick/batch edit-lock、Goal wrap-up 前置/订阅 hydrate、Work provider 归一化/发布/Trash 登记、workspace settings/plan、audit 导出/归档、gateway socket/邮件。
7. **Integration 残余**：SystemBot 部署管理员 RBAC、AgentBot 跨 scope reclaim、MessengerInstallation 过期/租户查询、AgentMail helper、PG ElicitationStore 对齐（可选）、完整 `PermissionEvaluator` 矩阵。
8. **Edge 运行前置**：`HeteroOperationVerifier`/内部令牌认证器、Browser Session/OIDC SQL store 与装配（LOBE-820 归类为 L4/L5；必须在 L4A-3 暴露 Operation 执行与 L4B 网关认证前完成）。

### 6.4 (b) 明确属于 Layer 4/5 的延后项

| 大类 | 延后项 | 归属 |
| --- | --- | --- |
| AgentRuntime / ContextEngine | 纯状态机 `Step`、9 指令、9 端口、maxSteps/wall-clock、ContextEngine 管线、Sub-agent 扇出、Human Intervention 挂起/超时收割 | Layer 4A（§6.3） |
| River 工作流 | 15 个持久化工作流（memory-user-memory、topic-auto-summary、agent-eval-run、agent-signal、inbound-webhook、expertise-history、expertise-rejection、onboarding-understanding、onboarding-task-recommendation、goal、task、verify、widget、trash、其余按 spec §6.7 清单） | Layer 4A（§6.7） |
| Step 运行与事件 | Operation lease、River Step 调度、Abort Redis Pub/Sub、AgentStateManager 运行态、SSE `StreamEnvelope` producer（seq_id）、子 Agent/工具调度、计价扣费 | Layer 4A（§6.3/§6.1） |
| Eval/工具运行期 | Agent/RAG Eval 执行、评分、benchmark 导入、memory 抽取；Tier1 依赖 runtime 的动作；Tier2/3 11 工具真实 Runner/DeviceRelay/HTTP/SSRF | Layer 4A/4B/5（§6.5） |
| `lobe-gateway` | Resumable SSE/WS Event Bus（Redis Streams + seq_id + 心跳/续传）、Device Gateway（WS/gRPC、PTY、Git、LLM Relay）、10 大 IM Bot 适配器与 webhook 验签、Collab Room WS 代理、MCP 设备/stdio 隧道 | Layer 4B（§6.6） |
| `lobe-worker` 运行接线 | 真实 Rust worker 进程生命周期、Parse/Chunk/Embedding/FTS drain 运行接线、ES 集群/全量重建 CLI、S3 真实集群、页面协同 CRDT 运行传输 | Layer 4/5（§6.4/§6.6） |
| 前端与全端切换 | 169 个客户端服务从 tRPC 切 ConnectRPC、移除 `@trpc/*`/`superjson`、`fetch-sse` 消费 `StreamEnvelope`、编辑器 Lexical→yrs、SPA/SEO 壳、`/api/v1` OpenResponses、`/oidc/*`、`/.well-known/*`、`/f/:id`、`/artboard-files`、`/webapi/user/avatar`、`/api/webhooks/*`、`/oauth/connector/callback`、CLI/Desktop/Mobile 切换 | Layer 5（§7/§8） |
| 真实外部服务 | Discord/Slack/Telegram/飞书/钉钉/微信/企微/QQ/Line/iMessage 连接与回调；SMTP/IMAP/Gmail/Outlook、附件存储/病毒扫描；Composio/Market/插件与 Skill 市场、脚本执行；真实 LLM/embedding/FTS provider、OAuth 回调/refresh、S3/ES；WebAuthn/2FA、真实通知推送；站点部署/Widget sandbox/云沙箱/设备 PTY | Layer 4/5（§6.5/§6.6） |
| 生产链装配 | 分布式限流/配额计费、OTel exporter/Prometheus、TLS/CORS、审计保留/SIEM/导出、后台 Trash/上传/维护 sweep、gateway 在线 socket 反注册、生产配置注入 | Layer 5/运维（§6.1/§6.6） |

### 6.5 (c) 文档过期或需修正项

LOBE-834 已修正绝大多数 README 的挂载与计数漂移；本次复核发现以下局部项，建议后续文档清理提交处理（不影响 L3 准出）：

1. `docs/development/native-layer3-docs-drift-cleanup-report.md` 记录「当前 72 service / **1036** RPC」，该数字是 LOBE-834 交付时基线（`8b89827`，未含 LOBE-829/830 新增 RPC）的值；当前应为 **1050 RPC**。建议补一行当前状态注记或标记为历史快照。
2. `internal/domain/integration/tools/README.md` 顶部已声明当前状态（36 Tier1 已接 `cmd/lobe-core` / `Runtime.ToolRegistry()`），但第三/四/五批历史小节仍保留「未在 `cmd/lobe-core` 装配」「未接入 gateway」等交付时措辞；建议在各批小节加「历史范围」行内注记。
3. `internal/domain/conversation/README.md`「Message 交付」历史小节仍把 `message_plugins/files/translates/tts` 写入与关系装配、branch snapshot 等列为「未实现（不在本轮范围）」，其中关系装配/子表复制已由 LOBE-823/829 交付；建议在该小节加历史范围注记并与 §当前状态对齐。
4. `internal/domain/conversation/api/README.md` §13 的 Meeting 缺口与 `store/README.md` §12「meeting 未纳入统一 Trash」仍真实有效；保留即可。`GetTopicTranscriptOperation` 的 `HeteroOperationVerifier` 未接与 `runtime.go` 一致，属真实缺口而非过期描述。

---

## 7. Layer 4 启动建议（首批 6 个粗粒度任务）

> 原则：按规格 §8 Layer 4A（AgentRuntime + 15 工作流）与 4B（`lobe-gateway`）并行拆分；每个任务独立 worktree/分支、真实 PG/Redis/本地 fake（禁止外网）、不触碰既有 Node/packages、不改生成物除非 proto 变更并 `make gen-check`。**6 个任务均不依赖 L3 阻塞项（§6.2 为无）**；§6.3 的残余项作为可并行 L3.x 或任务内附带项，不阻塞启动。

| # | 建议任务 | 范围 | 依赖 | 建议执行者 | 需先补 L3 阻塞项 |
| --- | --- | --- | --- | --- | --- |
| 1 | **L4A-1 AgentRuntime 纯状态机 + ContextEngine 确定性内核** | `internal/domain/agent/core/runtime`：`Step(state,input)→(state,instructions,events)`；9 类指令（CallLLM/CallToolsBatch/CompressContext/RequestHumanApprove/Prompt/Select/ExecSubAgents/ResolveBlockedTools/Finish）；`maxSteps` + wall-clock 预算与 `forceFinish`；9 个 `RuntimeTransports` 端口接口；ContextEngine 纯管线（SystemRole→AgentDocuments→MemoryRecall→KnowledgeRAG→HistoryWindow→CompressionTrigger→ToolManifestInject→MultimodalBlobResolve）；全指令集/异常/取消的确定性回放 golden 测试（0 I/O） | L1 kernel、L2B model runtime、L3 agent/model ports；`domain-core-pure` 约束 | Codex | 无 |
| 2 | **L4A-2 River 调度底座 + 15 个持久化工作流** | `internal/platform/queue` 接入 River；`internal/workflow/` 类型化 Job、幂等/唯一键、指数退避、租约/超时收割、孤儿扫描、Cron sweep；落地 spec §6.7 的 15 个工作流（含 memory/topic-auto-summary/agent-eval-run/agent-signal/inbound-webhook/expertise-history/rejection/onboarding×2/goal/task/verify/widget/trash 等）与真实 PG 测试；为各域提供可注入的事务入队端口 | L1 River/queue、各域 L3 store；并行依赖 L4A-1 状态机契约；`trash`/`widget` 可顺手收编 §6.3 部分 Trash roots | Pi | 无 |
| 3 | **L4A-3 Step 执行器、Operation/Intervention 与运行态/流产出** | Operation lease（PG/Redis 抢占与 fencing）、River 驱动单步执行、原子入队下一步、`waiting_human`/`waiting_device` 挂起与超时收割、Abort（写状态 + Redis Pub/Sub 中断上游连接）、AgentStateManager Redis 运行态、Operation/Intervention 真实执行与子用量 rollup、`StreamEnvelope`（`stream_id`/`seq_id`/`emitted_at`）写入 Redis Streams；`ToolDispatcher` 消费 `Runtime.ToolRegistry()`；补齐 `HeteroOperationVerifier`/内部令牌认证装配（与 §6.3 第 8 项） | L4A-1、L4A-2、L3 agent operation/intervention + knowledge/workspace 端口；`internal/edge/authn` 原语 | Pi | 无（`HeteroOperationVerifier` 为 L4 内共享前置，建议本任务交付） |
| 4 | **L4A-4 Agent/RAG Eval 执行闭环 + Tier 1 工具运行期动作** | AgentEval 真实执行器/评分器/实验调度、benchmark 导入、memory 抽取、外部 eval 适配（本地 fake）；Agent quota/usage/pricing 扣费消费；补齐 §6.3 中依赖运行期的 Tier1 动作（`searchMarketTools`、`callAgent`、group dispatch、Skills 命令、Creds OAuth/Market、Artboard/Canvas/Dashboard 发布、A2UI/ComputerUse 端口接线等），保留 fail-closed 边界 | L4A-1/2/3、L2B、L3 agent/tools/wiring；建议并行补 §6.3 的 Agent/KB 契约残余 | Codex | 无 |
| 5 | **L4B-1 `lobe-gateway`：Resumable EventBus + Device Gateway** | `cmd/lobe-gateway` 可运行装配（优雅停机）；消费 Redis Streams 领域事件并扇出 Resumable SSE/WS（`last_seq_id` 补帧、心跳、断线续传）；Device Gateway WS/gRPC 隧道（设备注册、Shell/PTY、Git、文件、LLM Relay `/llm-relay/:callId/*`）；设备票据/认证、在线 socket 反注册；补齐 Browser Session/OIDC SQL store 与内部令牌/Webhook 验签的 gateway 侧接线 | L1 platform/redis/authn、L3 edge/assembly、L4A-3 的 `StreamEnvelope` 产出；L4A-3 的 Operation Abort 通道 | Codex | 无 |
| 6 | **L4B-2 `lobe-gateway`：Bot Gateway（10 平台）+ Collab Room WS + 外部工具端口** | 统一 `BotAdapter`（Connect/VerifyWebhook/ParseInbound/SendReply/StreamUpdate）；Discord/Slack/Telegram/飞书/钉钉/微信/企微/QQ/Line/iMessage 适配器与回调验签（本地 fake 平台）；Collab Room WS 代理/在线状态与 `lobe-collab` 增量流；MCP stdio/cloud/设备隧道与远程工具握手；Tier 2/3 11 工具的 Runner/DeviceRelay/HTTP/SSRF 真实端口及动态审批/ parked ticket 基础；补齐 §6.3 的 Messenger/AgentMail 残余查询 | L4B-1、L3 integration/mcp/tools、L2A crate 契约；建议并行收编 L3.x Messenger/AgentMail 残余 | Pi | 无 |

**建议启动顺序**：L4A-1 与 L4A-2 可立即并行；L4A-3 紧随 1/2（并先落 `HeteroOperationVerifier`/内部令牌共享前置）；L4A-4 在 1–3 的 Step 契约稳定后并行展开；L4B-1 与 4A-2 可并行启动（先定 `StreamEnvelope`/Redis Streams 契约），L4B-2 依赖 4B-1 的隧道与事件底座。若团队希望先追求更高功能保真，可在不阻塞上述启动的前提下，另开 1 个 L3.x 清理批覆盖 §6.3 的 Trash 其余 roots、Identity 全局 transfer/refresh、Conversation 4 个 fail-closed RPC、Agent KB/file 挂载 RPC、Knowledge 契约保真与 Integration Messenger/AgentMail 残余。

---

## 8. 门禁结果与复核记录

### 8.1 本次基线门禁（审计 worktree，基线 `ac62162bbcece41dc91af195def6f13f3b5bdafc`）

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
cd /home/hardy/Workspace/LobeHub/lobehub-native-layer3-reconcile-audit-ar
go build ./...
go vet ./...
golangci-lint run ./...
make gen-check
```

原始结果摘要：

```text
HEAD ac62162bbcece41dc91af195def6f13f3b5bdafc
BUILD_EXIT=0
VET_EXIT=0
0 issues.
LINT_EXIT=0
cd proto && buf generate
sqlc generate
GENCHECK_EXIT=0
git status --porcelain: （空，无生成物差异）
```

### 8.2 轻量单测复核（不创建临时库）

```text
$ go test -count=1 ./internal/domain/identity/core ./internal/domain/conversation/core \
  ./internal/domain/model/core ./internal/domain/knowledge/core ./internal/domain/agent/core \
  ./internal/domain/workspace/core ./internal/domain/integration/core \
  ./internal/domain/integration/mcp ./internal/domain/integration/mcp/core \
  ./internal/domain/integration/tools ./internal/edge/middleware
ok  github.com/hardy-one/lobehub-native/internal/domain/identity/core
ok  github.com/hardy-one/lobehub-native/internal/domain/conversation/core
ok  github.com/hardy-one/lobehub-native/internal/domain/model/core
ok  github.com/hardy-one/lobehub-native/internal/domain/knowledge/core
ok  github.com/hardy-one/lobehub-native/internal/domain/agent/core
ok  github.com/hardy-one/lobehub-native/internal/domain/workspace/core
ok  github.com/hardy-one/lobehub-native/internal/domain/integration/core
ok  github.com/hardy-one/lobehub-native/internal/domain/integration/mcp
ok  github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core
ok  github.com/hardy-one/lobehub-native/internal/domain/integration/tools
ok  github.com/hardy-one/lobehub-native/internal/edge/middleware
```

### 8.3 引用的最近全量门禁

`docs/development/native-layer3-batch-17-integration-report.md` §5（合并 LOBE-829～834 后，代码 HEAD `64b3787ea214`）：

- `go test -p 1 -count=1 ./internal/domain/conversation/... ./internal/domain/agent/... ./internal/domain/knowledge/... ./internal/domain/workspace/... ./internal/domain/identity/... ./internal/domain/integration/... ./internal/domain/model/... ./internal/edge/... ./cmd/...`：68 个包（53 个 `ok` + 15 个无测试 `?`），无 FAIL/panic，`GO_TEST_EXIT=0`；批次 16 报告 §5.1 更广口径（含 `platform/redis`）的 112 个包（95 `ok` + 17 `?`）亦全绿。
- `go vet ./...` EXIT=0；`golangci-lint run ./...` `0 issues.`；`go build ./...` 与 `CGO_ENABLED=0 go build ./...` EXIT=0；`make gen-check` EXIT=0；`buf lint` / `buf breaking --against buf.baseline.bin` EXIT=0。
- 临时库检查：`lobe_native_%` 残留 0，`lobechat_test_hl` 保留。

本审计未重跑全量 PG/API 测试与全量 `go test`（保持只读、不创建临时库），以上引用批次 17 集成记录并辅以本次 core/middleware 轻量复核与四项基线门禁。

---

## 9. 附录：证据索引

| 主题 | 路径 |
| --- | --- |
| L3 准出标准 / Layer 4 规格 / §6.1–§6.5 | `docs/development/native-backend-migration-spec.md` §3.2、§4、§6.1–§6.5、§8 |
| 前次审计快照 | `docs/development/native-layer3-completion-audit.md` |
| 批次 15–17 集成记录 | `docs/development/native-layer3-batch-{15,16,17}-integration-report.md` |
| 装配与 scope 覆盖 | `internal/edge/assembly/runtime.go`、`internal/edge/assembly/README.md`、`internal/edge/middleware/scope.go` |
| 7 域 proto | `proto/lobehub/v1/{identity,conversation,model,knowledge,agent,workspace,integration}/*.proto` |
| depguard 配置 | `.golangci.yml` |
| Model 三层交付 | `docs/development/native-layer3-model-api-report.md`、`internal/domain/model/{README.md,core/README.md,store/README.md,api/README.md}` |
| Conversation 收尾 | `docs/development/native-layer3-conversation-message-ag-report.md`、`internal/domain/conversation/LOBE-{829,830}-delivery-report.md`、`internal/domain/conversation/{README.md,api/README.md,store/README.md}` |
| 统一 Trash | `docs/development/native-layer3-unified-trash-report.md` |
| Identity 生命周期 | `docs/development/native-layer3-identity-lifecycle-report.md` |
| Workspace 深度语义 | `docs/development/native-layer3-workspace-deep-aj-report.md` |
| Agent rehome/trash | `docs/development/native-layer3-agent-rehome-trash-an-report.md`、`docs/development/native-layer3-agent-management-report.md` |
| Knowledge 收尾 | `internal/domain/knowledge/{DOC_WRITE_DELIVERY.md,DOC_RPC_AA_DELIVERY.md,KB_CONTRACT_AO_DELIVERY.md,FTS_SYNC_B_DELIVERY.md}` |
| Integration 收尾 | `internal/domain/integration/LOBE-827_DELIVERY.md`、`internal/domain/integration/{README.md,api/README.md,mcp/README.md,tools/README.md}` |
| 文档漂移清理 | `docs/development/native-layer3-docs-drift-cleanup-report.md`、`docs/development/native-layer3-tools-assembly-report.md` |
