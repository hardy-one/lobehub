# Layer 3 收尾审计报告：7 域覆盖与剩余缺口盘点（LOBE-820）

- **审计类型**：只读盘点与文档交付（不改业务代码、不新增 proto、不改生成物）
- **审计基线**：主线 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`，分支 `refactor/native-backend`，HEAD `2466f136fd2a4405d9f758618c5897960b7c7a5e`
- **审计 worktree / 分支**：`/home/hardy/Workspace/LobeHub/lobehub-native-layer3-audit-ae` / `refactor/native-layer3-audit-ae`
- **审计日期**：2026-12-22
- **规格依据**：`docs/development/native-backend-migration-spec.md`（特别是 §3.2、§4、§6.5、§8 Layer 3 准出标准）
- **基线门禁**：本报告在基线 HEAD 上执行 `go build ./...`、`go vet ./...`、`golangci-lint run ./...`、`make gen-check` 全部通过（详见 §8）。

> 口径说明：本报告中的「服务数 / RPC 数」来自当前 `proto/lobehub/v1/**/*.proto` 的直接统计；「挂载」来自 `internal/edge/assembly/runtime.go` 实际注入的 68 个 ConnectRPC handler（另含 `internal/edge/server` 固定的 `ResourcePermissionService` 与 `LLMGenerationTracingService`）。「测试」以各域 `internal/domain/<域>/{core,store,api}/**/*_test.go` 的文件数与 `func Test` 数为统计口径；全量门禁结果引用最近一次集成记录 `docs/development/native-layer3-batch-14-integration-report.md` §5，轻量复核结果见 §8。缺口分类统一为：**(a) 应在 Layer 3 收尾**、**(b) 属于 Layer 4/5 而合理延后**、**(c) 已实现但文档未更新/过期描述**。

---

## 1. 执行摘要

1. **契约与挂载总账**：7 个域共 **70 个 proto service**（**68 个有 RPC 的服务** + **2 个空占位服务** `lobehub.v1.model.ModelService`、`lobehub.v1.integration.IntegrationService`），合计 **887 个 RPC**。`internal/edge/assembly/runtime.go` 挂载了全部 **68 个有 RPC 的服务 / 887 个 RPC**，两个空占位服务按设计保持未挂载（404）。
2. **逐域覆盖**：`identity`、`conversation`、`knowledge`、`agent`、`workspace`、`integration` 六域均已形成 `core/`（纯单测）+ `store/`（真实 PG 临时库测试，统一 `main_test.go` harness）+ `api/`（ConnectRPC 契约测试）三层测试；`model` 域只有 `LLMGenerationTracingService`（3 RPC）的 api/store 切片，`internal/domain/model/core` 为空且无 core 单测，模型引擎的 425 个测试集中在 `internal/domain/model/app` / `protocol` / `providers`，因此 **model 域尚未满足 Layer 3「core/store/api 三层齐备」的形式准出条件**。
3. **测试与门禁**：最近一次主线集成记录 `docs/development/native-layer3-batch-14-integration-report.md` §5.1 记录全部域包 `go test -p 1 -count=1` 通过（12 个域/edge/cmd 测试包均 `ok`，exit 0）。本次在基线上重新执行四项基线门禁：`go build ./...` exit 0、`go vet ./...` exit 0、`golangci-lint run ./...` `0 issues` exit 0、`make gen-check` exit 0 且无生成物差异；另在 §8 记录了本次轻量 core/middleware 测试复核通过。
4. **depguard 架构门禁**：`.golangci.yml` 已启用 `depguard`，包含 1 条 `domain-core-pure`、7 条 `domain-<域>-no-cross-layer`（覆盖全部 7 个域）与 1 条 `domain-no-direct-redis`；`golangci-lint run ./...` 结果为 `0 issues.`，跨层/跨域/裸 Redis 违规数为 **0**。
5. **主要剩余 L3 阻塞项**：(1) 5 个进行中的收尾任务尚未并入基线（LOBE-815/816 knowledge 文档写侧与解析/锁/分享、LOBE-817 agent 管理、LOBE-818 conversation contacts、LOBE-819 FTS outbox 触发器）；(2) **model 域 API 面几乎空白**（仅 tracing 3 RPC + 空 `ModelService`）；(3) **conversation MessageService 仍缺大量关系装配与 RPC**；(4) **统一跨域 TrashService、RBAC/权限收尾、写侧审计埋点**尚未闭环；(5) integration 的 MCP Elicitation 持久化/交互、inbound webhook 应用层规则、connector agent 绑定、AgentInbox/Messenger 持久化细节仍在 L3 范围内；(6) 36 个 Tier 1 工具已有真实 PG 适配器，但 11 个 Tier 2/3 工具只有端口契约与 fake 测试，且 `tools/wiring` 尚未接入 `cmd/lobe-core`/AgentRuntime。
6. **文档漂移**：多个 README/历史交付报告仍保留交付当时的「未挂载 edge/cmd」「某服务尚未实现」表述，已与当前 `runtime.go`/proto 不符；详细分类见各域 (c) 项与 §4 末尾。

---

## 2. 审计口径与证据

- **服务与挂载**：`proto/lobehub/v1/{identity,conversation,model,knowledge,agent,workspace,integration}/*.proto`；挂载清单 `internal/edge/assembly/runtime.go`；edge 服务清单与缺口说明 `internal/edge/assembly/README.md`、`internal/edge/server/README.md`。
- **测试存在性**：`internal/domain/<域>/{core,store,api}/**/*_test.go`；各域 `store/main_test.go`、`api/main_test.go` 均存在临时 PG 库 harness（`lobe_native_*`，`TestMain` 结束 DROP 并检查残留；使用 `-p 1`，不触碰 `lobechat_test_hl`）。
- **最近集成门禁**：`docs/development/native-layer3-batch-11-integration-report.md`、`batch-12`、`batch-13`、`batch-14` 的 §4/§5 原始输出；本次基线门禁原始结果见 §8。
- **缺口来源**：逐域 README、交付报告与 `internal/edge/` README；任务验收标准来自 `docs/development/native-backend-migration-spec.md` §6.5 / §8。
- **只读检查**：本报告不修改任何 `*.go`、`*.proto`、`gen/` 或数据库迁移；本审计提交仅包含本报告新增（如另需修正过期 README，见对应独立提交说明）。

---

## 3. 逐域审计

### 3.1 7 域总览表

| 域 | 服务 / RPC（proto） | `runtime.go` 挂载 | core 纯单测 | store 真实 PG 测试 | api ConnectRPC 契约测试 | 主要缺口分类摘要 |
| --- | --- | --- | --- | --- | --- | --- |
| identity | 11 服务 / 131 RPC | 11 / 131 全挂载 | 13 文件 39 test（有） | 26 文件 46 test + PG harness（有） | 29 文件 45 test + PG/Connect 契约（有） | (a) transfer 实际迁移/通知 settle、favorite reorder、用户删除业务清理、OIDC 持久化细节；(b) browser session/OIDC edge 接线与 OIDC HTTP 端点、真实通知/推送；(c) 多个 README 仍称 handler 未挂载 |
| conversation | 9 服务 / 216 RPC | 9 / 216 全挂载 | 8 文件 22 test（有） | 31 文件 77 test + PG harness（有） | 38 文件 63 test + PG/Connect 契约（有） | (a) MessageService 剩余 RPC/关系装配、统一 TrashService 跨域、Topic 子表/legacy 迁移/细粒度守卫、Contacts 聚合、TopicDocument 去重/分页；(b) hetero importer、设备 worktree gateway、Redis 运行态、LLM 摘要、实时推送、会议转写/AI 纪要；(c) README 仍写 TopicComment/TopicDocument 未实现或未挂载 edge |
| model | 2 服务 / 3 RPC（含 1 个空 `ModelService`） | 1 / 3（仅 tracing；`ModelService` 未挂载） | **0 文件 0 test（空 `core/`）** | 2 文件 7 test + PG harness（仅 tracing） | 5 文件 19 test + PG/Connect 契约（仅 tracing） | (a) model 域 API 面缺失、`core`/store/api 三层未齐、`ModelService` 空占位；(b) quota/usage 持久化、异步任务/webhook/polling、非 fal 音乐、其它适配器与多模态/embedding 协议；(c) README 称 tracing 尚未挂载，已过期 |
| knowledge | 10 服务 / 128 RPC | 10 / 128 全挂载 | 16 文件 77 test（有） | 50 文件 169 test + PG harness（有） | 33 文件 89 test + PG/Connect 契约（有） | (a) 文档写侧 history/autosave/mention/files/Work/并发守卫、parse/锁/分享/可见性、UpdateFile mirror、FTS outbox 触发器、统一 Trash、KB 契约细节；(b) 真实 S3/ES/worker、page room、memory/expertise LLM 工作流、embedding 多协议与后台队列；(c) README 仍写 FileService/Upload 未挂载或服务未接入 |
| agent | 10 服务 / 126 RPC | 10 / 126 全挂载 | 5 文件 16 test（有） | 16 文件 33 test + PG harness（有） | 22 文件 28 test + PG/Connect 契约（有） | (a) UpdateAgent 深度合并/transfer ownership/Rank/Impact 等收尾、AgentDocument/Share/Label 细节、transfer/trash/purge 外部副作用、细粒度 RBAC；(b) AgentRuntime/真实 cron/River/history drain、Eval 执行、Intervention 实时/自动决策、Provider 管理/邮件/Inbox 运行时；(c) README 仍写 handler 未挂载 edge |
| workspace | 13 服务 / 176 RPC | 13 / 176 全挂载 | 7 文件 15 test（有） | 36 文件 59 test + PG harness（有） | 36 文件 39 test + PG/Connect 契约（有） | (a) Task 深度合并/子树移动、Project/WorkingDirectory 剩余操作、Goal/Work 语义与可见性收尾、audit 埋点、成员管理细节；(b) 15 个 River 工作流、device gateway statPath/在线 socket、真实部署/站点、对象存储、通知邮件；(c) api/README/TASK_REPORT 仍称服务未挂载 |
| integration | 15 服务 / 107 RPC（含 1 个空 `IntegrationService`） | 14 / 107（`IntegrationService` 未挂载） | 7 文件 23 test（有；另 mcp/core 9 文件 36 test 含 transport/elicitation） | 16 文件 44 test + PG harness（有） | 19 文件 38 test + PG/Connect 契约（有）；tools 44 文件 118 test、tools/wiring 20 文件 35 test | (a) Elicitation PG/Redis store 与交互式恢复、webhook 应用层剩余规则、connector agent 绑定/RBAC、AgentInbox/Messenger 细节、工具语义保真与 `tools/wiring` 装配边界；(b) 真实 gateway/device/runner/外部 IM/SMTP/S3/Market、Tier2 11 工具真实端口、真实 OAuth/回调、Tier1 依赖 AgentRuntime/外部服务的动作；(c) 多个 README/报告仍写服务未挂载或只完成首批 adapter |

### 3.2 identity（11 服务 / 131 RPC，全部挂载）

- **契约文件**：`proto/lobehub/v1/identity/{identity,auth,api_key,notification,oauth_server,oidc,push_token,identity_resources,resource_permission}.proto`；实现入口 `internal/domain/identity/api/`；PG store/harness `internal/domain/identity/store/main_test.go`；命令/API 说明 `internal/domain/identity/{api,app,core,store}/README.md`。
- **测试覆盖**：core 13 文件 / 39 test；store 26 / 46（含真实 PG harness）；api 29 / 45（含 Connect 契约与 PG 集成）；app 9 / 27。最近全量结果见 `docs/development/native-layer3-batch-14-integration-report.md` §5.1（`identity` 各包 `ok`）。
- **缺口与分类**：

| ID | 缺口 | 分类 | 证据 |
| --- | --- | --- | --- |
| I-1 | `ApproveTransferRequest` 仅把 `pending` 置为 `accepted` 并复核权限，不重写 `agents.user_id`/`chat_groups.user_id`、不复制/迁移资源、不重写权限、不发送通知、不 settle 关联 notification | (a) | `docs/development/native-layer3-identity-favorite-e-report.md` §4.1、§4.3；`internal/domain/identity/api/README.md` |
| I-2 | Favorite 仅实现 Add/Remove/List/Check/Count 语义，未暴露基线 `reorder`/`update` RPC；Transfer 仅 party 可查，无 admin/workspace 全局查询与资源 enrichment；`Approve` 资源复核与状态迁移分属两个事务存在竞态窗口 | (a) | `docs/development/native-layer3-identity-favorite-e-report.md` §4.5–§4.8 |
| I-3 | `DeleteUserProfile` 仅靠 schema 级联删除 accounts/auth_sessions/passkey/two_factor/verifications，不复刻基线用户删除对 share-visitor topic/channel/pending-transfer 的业务清理；verifications 归属判定为启发式（`public.verifications` 无 user/workspace 列） | (a) | `docs/development/native-layer3-identity-auth-b-report.md` §4.5、§4.9 |
| I-4 | OIDC 删除级联不清理 `oidc_authorization_codes`/`oidc_sessions`；缺少过期 OIDC 数据清理 RPC/定时任务；refresh grace 重试会签发新 refresh token 而非返回首次轮换同一明文；OIDC/PKCE token exchange HTTP 路由尚未实现（另见 b） | (a) | `docs/development/native-layer3-identity-oauth-d-report.md` §5.1–§5.7；`docs/development/native-layer3-identity-notify-oidc-c-report.md` §4.4 |
| I-5 | Browser Session Cookie / OIDC Bearer 认证器虽在 `internal/edge/authn/{session,oidc,jwt}.go` 有实现，但 `internal/edge/assembly/runtime.go` 的 `buildAuthenticator` 只构造 `APIKeyVerifier`；`internal/edge/authn/store` 没有 Session/OIDC/ActiveUser SQL adapter；`/oidc/*`、`/.well-known/*`、PKCE/device code HTTP 端点与登录/注册/回调未交付；`ENABLE_OIDC`/`JWKS_KEY` 在配置校验中被显式拒绝 | (b) | `internal/edge/assembly/runtime.go`（`buildAuthenticator`）；`internal/edge/assembly/README.md` §3、§5；`docs/development/native-layer3-identity-auth-b-report.md` §4.1；`internal/edge/authn/store/README.md` |
| I-6 | 真实通知/推送发送（APNs/FCM、Live Activity、通知实时流）、WebAuthn 密码学验证/挑战生命周期、2FA secret 对称加密、登录/注册/回调 HTTP 路由、用户头像对象存储未实现 | (b) | `docs/development/native-layer3-identity-auth-b-report.md` §4.1、§4.6；`docs/development/native-layer3-identity-notify-oidc-c-report.md` §4.6–§4.7 |
| I-7 | 文档过期：`internal/domain/identity/api/README.md` 多处及 `docs/development/native-layer3-identity-auth-b-report.md` §4.2、notify-oidc-c §4.8、oauth-d §5.1 仍称 Auth/OauthApp/OauthHandoff/OauthServer/Favorite/Transfer 等 handler 未加入 `edge/server`/`cmd/lobe-core`；当前 `runtime.go` 已全部挂载（11/11 服务） | (c) | `internal/domain/identity/api/README.md`；`docs/development/native-layer3-identity-auth-b-report.md` §4.2；`docs/development/native-layer3-identity-notify-oidc-c-report.md` §4.8；`docs/development/native-layer3-identity-oauth-d-report.md` §5.1；`internal/edge/assembly/runtime.go` |

### 3.3 conversation（9 服务 / 216 RPC，全部挂载）

- **契约文件**：`proto/lobehub/v1/conversation/{conversation,channel,channel_ops,contact,meeting}.proto`；实现入口 `internal/domain/conversation/api/`；测试 harness `internal/domain/conversation/{store,api}/main_test.go`；域说明 `internal/domain/conversation/{README.md,api/README.md,store/README.md}` 与 `LOBE-{783,788,792,798,813}-delivery-report.md`。
- **测试覆盖**：core 8 / 22；store 31 / 77（真实 PG harness）；api 38 / 63（Connect 契约 + PG 集成）；app 9 / 18。最近 `go test` 全绿见 `docs/development/native-layer3-batch-14-integration-report.md` §5.1（`conversation/api`/`store`/`core`/`app` 均 `ok`）。
- **缺口与分类**：

| ID | 缺口 | 分类 | 证据 |
| --- | --- | --- | --- |
| C-1 | MessageService 仍缺大量基线能力：`message_plugins`/`messages_files`/`message_translates`/`message_tts`/`message_queries`/`message_query_chunks`/`message_chunks`/`message_groups` 的关系装配与写入、`GetMessages` 返回整行而非 UIChatMessage、批量变更/搜索/统计/树/分支/分析等 RPC；压缩/并行组、分支快照、RAG/tool payload 投影、批量状态更新/导出导入分享及 IM 渠道消息也未覆盖 | (a) | `internal/domain/conversation/api/README.md` §7.3；`internal/domain/conversation/store/README.md` §6.3；`docs/development/native-layer3-conversation-comment-doc-report.md` |
| C-2 | Topic 收尾后仍缺：`Clone/Fork/Branch` 未复制 `message_translates`/`message_tts`/`message_queries`/`message_query_chunks`/`message_chunks`，branch tool/group id 仍用 sha256 前缀（基线 md5）；`UpdateTopicModel` 未迁移 per-model legacy reasoning key；仅 `GetTopicContext` 接入 workspace RBAC/agent 可见性/restricted KB 守卫，其余 conversation RPC 未叠加该守卫；`GetTopics` 无 `withDetails`/最新消息排序/agent_operations live marker rank；`topic_analyses` 无 ConnectRPC；`GetTopicTranscriptOperation` 未复验 OIDC active/membership/`AI_MODEL_INVOKE` RBAC | (a) | `internal/domain/conversation/LOBE-813-delivery-report.md` §未实现/明确延后清单；`internal/domain/conversation/{api,store}/README.md` §15 |
| C-3 | TrashService 只识别 conversation 5 类 roots，不列出/操作 agent/widget/task/knowledge 等类型，未实现统一跨域 handler/RBAC（owner/admin 跨成员管理、`meta.private`）、TopicDocument registry prune 与跨域 purge 子项；`EmptyTrash(expired_only=true)` 无后台 sweep worker/时间预算 | (a)（统一 Trash 与 registry/RBAC）；后台 sweep 为 (b) | `docs/development/native-layer3-conversation-trash-report.md` §4；`internal/domain/conversation/store/README.md` §9.4 |
| C-4 | Contacts 关系聚合未完成：未复制基线 `scopeRole`（workspace member/external 角色、colleague vs external）、`search`/`relationTo`/`listPeople`/地址簿 card、agent share link 解析、profile 聚合；`openContactConversation`、通知/推送/实时好友状态未接；注销联系人时双向记录语义未对齐；LOBE-818 正在补其中无外部服务部分 | (a)（关系聚合/双向语义/邀请回答）；通知推送/实时状态为 (b) | `internal/domain/conversation/api/README.md` §13.3、§15.5；任务 LOBE-818 说明（当前在途） |
| C-5 | EmojiPack 只覆盖 picker 关联与只读元数据，缺 pack/custom emoji 创建更新删除/重命名/批量上传/favorites 隐式 pack/`global_files` 写入/图片处理/对象存储/发现分享列表 | (a)（CRUD/关联）；图片处理与对象存储为 (b) | `internal/domain/conversation/api/README.md` §14.3 |
| C-6 | TopicComment 只有 moderator 本人可恢复、无 owner/RBAC 审核删除 RPC；`ModerateRemove` 未挂 RPC；mention 通知投递与 "mentions of me" 查询、`WatchEvents` 流式事件未实现；TopicDocument 未实现 `findVerbatimTwin` 去重创建、agentShare 访问作用域（shareId/visitorUserId/topicId）与分页 | (a)（RPC/作用域/去重）；通知/流式事件为 (b) | `docs/development/native-layer3-conversation-comment-doc-report.md` §5；`internal/domain/conversation/api/README.md` §9.3 |
| C-7a | Channel/ChannelOps 可在 L3 补的语义细节：Channel 无 workspace 成员/RBAC 校验、无统一 Trash 注册；ChannelOps sections/message files 列表无分页、grant schema 无 expiry | (a) | `internal/domain/conversation/LOBE-{783,788}-delivery-report.md` §差异与缺口；`internal/domain/conversation/store/README.md` §10–§12 |
| C-7b | Channel/ChannelOps/Meeting 运行期依赖：Channel 无真实 WebSocket/SSE 推送、无 Agent 身份发消息/回复与 routing 决策；ChannelOps job 不执行/claim/调度 worker；Meeting 无真实音视频采集/转写/AI 纪要、外部会议平台、音频对象存储/清理与日历邀请 | (b) | `internal/domain/conversation/LOBE-{783,788}-delivery-report.md` §差异与缺口；`internal/domain/conversation/store/README.md` §10–§12 |
| C-8 | 运行期/工作流依赖：hetero session importer、真实设备 worktree gateway/IPC 执行、AgentStateManager（Redis）运行态兜底、LLM 摘要/自动分析、`agentMigration` after-response 回填、`settleWaitingForHuman`、FTS 外部 candidate prefilter（非 pg_search provider） | (b) | `internal/domain/conversation/LOBE-798-delivery-report.md` §未实现/明确延后清单；`internal/domain/conversation/LOBE-813-delivery-report.md` 同上；`internal/domain/conversation/api/README.md` §6 |
| C-9 | 文档过期：`internal/domain/conversation/README.md` 顶部摘要仍称 `topicAnalysis` 等未实现；`internal/domain/conversation/api/README.md` §6 仍称「仍缺 TopicDocument/TopicComment」但 §9/§10 已交付；`api/README.md`、`store/README.md`、`conversation-trash-report.md` 多处称未挂载 edge/`cmd/lobe-core`，而当前 9 个服务均已挂载 | (c) | `internal/domain/conversation/README.md` §基线与范围摘要；`internal/domain/conversation/api/README.md` §6、§9、§10；`docs/development/native-layer3-conversation-trash-report.md` §4；`internal/edge/assembly/runtime.go` |

### 3.4 model（2 服务 / 3 RPC，仅 1 个服务 / 3 RPC 挂载）

- **契约文件**：`proto/lobehub/v1/model/model.proto`（`service ModelService {}`，空占位）、`proto/lobehub/v1/model/llm_generation_tracing.proto`（`LLMGenerationTracingService` 3 RPC：`RecordFeedback`/`GetTracing`/`ListRecentTracings`）；实现/说明 `internal/domain/model/api/README.md`、`internal/domain/model/app/README.md`、`internal/domain/model/protocol/README.md`、`internal/domain/model/store/README.md`。
- **测试覆盖**：`core/` 仅有 `doc.go`（0 文件 0 test）；store 2 / 7（真实 PG harness）；api 5 / 19（Connect 契约 + PG 集成）；引擎运行时测试集中在 `app/`（99 文件 / 425 test，含 6 协议内核、providers、image/video/speech/music/comfyui/router/tracing/auth）。最近全量结果见 `docs/development/native-layer3-batch-14-integration-report.md` §5.1（`model/api`/`store`/`protocol`/`providers`/`app/*` 均 `ok`）。
- **缺口与分类**：

| ID | 缺口 | 分类 | 证据 |
| --- | --- | --- | --- |
| M-1 | Model 域对外业务 API 基本缺失：proto 中仅 `LLMGenerationTracingService` 有 RPC，`ModelService` 为空占位且未挂载；基线 `aiProvider`/`aiModel`/`aiChat`/`image`/`video`/`music`/`tts`/`asr`/`comfyui`/`generation`/`generationBatch`/`generationTopic`/`usage`/`metric`/`async/{image,video,music}` 等 API 未形成 ConnectRPC 服务（仅 ComfyUI webapi 路由已交付） | (a) | `proto/lobehub/v1/model/model.proto`；`internal/edge/assembly/runtime.go`；`internal/domain/model/api/README.md` §8；`proto/lobehub/v1/model/llm_generation_tracing.proto` |
| M-2 | `internal/domain/model/core/` 为空、无 core 纯单测；store/api 仅有 `llm_generation_tracing` 一个切片；ai_providers/ai_models/generations/async_tasks/usage 等业务表的 PG store 与 ConnectRPC 契约测试缺失；尚未满足 Layer 3「每域 core+store+api」形式准出 | (a) | `internal/domain/model/core/doc.go`；`internal/domain/model/store/README.md`；`internal/domain/model/api/README.md` §7；本报告 §3.1 测试统计 |
| M-3 | Layer 2B 引擎的运行期缺口（端口已定义但真实实现留待后续层）：quota/rate-limit/keyvaults store/usage 持久化；非流式响应解码与 embedding/多模态扩展面；music 路由/服务/DB/async task 与非 fal provider；webhook 接收、后台 polling/retry、async task 持久化；Copilot/Vertex 之外的 OAuth token refresh 与剩余 Vertex ADC 变体；其余 adapter provider 与动态模型目录/pricing/cost/缓存控制；provider 专属 reasoning/tool 细节 | (b) | `internal/domain/model/app/README.md` §Implemented and gaps；`internal/domain/model/app/protocol/README.md`；`internal/domain/model/app/comfyui/README.md` |
| M-4 | 文档过期：`internal/domain/model/api/README.md` §4/§8 仍称「当前 edge 路由尚未挂载本服务」「TracingService 装配进模型运行时中间件由后续任务完成」，而 `runtime.go` 已新 `tracing.NewService` 并挂载 `LLMGenerationTracingService`；model 域缺少顶层 README 汇总当前 API/引擎边界 | (c) | `internal/domain/model/api/README.md` §4、§8；`internal/edge/assembly/runtime.go`；`internal/edge/assembly/README.md` §4 |

### 3.5 knowledge（10 服务 / 128 RPC，全部挂载）

- **契约文件**：`proto/lobehub/v1/knowledge/{knowledge,knowledge_base_ops,document_social,file,upload,user_memory,expertise}.proto`；实现入口 `internal/domain/knowledge/{api,app,core,store,wiring}/`；说明 `internal/domain/knowledge/{api,app,core,store,wiring}/README.md`；交付报告 `docs/development/native-layer3-knowledge-*.md` 与 `internal/domain/knowledge/*_DELIVERY.md`。
- **测试覆盖**：core 16 / 77；store 50 / 169（真实 PG harness）；api 33 / 89（Connect 契约 + PG 集成）；app 17 / 101；wiring 28 / 82（真实 PG/fake）。最近全量结果见 `docs/development/native-layer3-batch-14-integration-report.md` §5.1（`knowledge/*` 全部 `ok`）。
- **缺口与分类**：

| ID | 缺口 | 分类 | 证据 |
| --- | --- | --- | --- |
| K-1 | Document 写侧闭环缺口（LOBE-815 进行中）：`wiring.RoomWriter` 仍为直写近似，缺 `document_history` 追加/autosave window（`break_autosave_window`/`restore_from_history_id`/`save_source`）、mention diff 与 `MentionNotifier` 生产路径、文档写时 `files` 行同步、Work 版本登记/资源事件 hook、edit lock/lockOwnerId 与 `expectedUpdatedAt` 事务内并发控制 | (a) | `internal/domain/knowledge/api/README.md` §6 第 16–20、24–25 条；`internal/domain/knowledge/wiring/README.md`；任务 LOBE-815 说明 |
| K-2 | Document 解析/锁/分享/可见性 RPC 与 File mirror（LOBE-816 进行中）：`parseDocument`/`parseFileContent`、文档 edit lock（acquire/get/release）、文档分享/transfer/visibility 切换 RPC；`FileWriteStore.UpdateFile` 未同步 mirror document（基线 `DocumentModel.syncFromFile` 语义） | (a) | `internal/domain/knowledge/api/README.md` §6 第 4 条；`docs/development/native-layer3-knowledge-file-b-report.md` §6.4；任务 LOBE-816 说明 |
| K-3 | FTS outbox 触发器覆盖不完整（LOBE-819 进行中）：已覆盖 documents/files/knowledgeBases/knowledge_base_files，但 `messages`、`topics`、`user_memories` 等触发器尚未接入；FTS reindex status 客户端/全量重建/运维 CLI 与周期 drain 调度未接（后者属 worker/运维） | (a)（触发器覆盖）；(b)（drain/CLI/周期调度） | `internal/domain/knowledge/FTS_SYNC_B_DELIVERY.md` §映射/差异/缺口；`docs/development/native-layer3-knowledge-fts-sync-report.md` §7；任务 LOBE-819 说明 |
| K-4 | 统一跨域 TrashService 未接入 knowledge：`DeleteDocument`/`DeleteDocuments` 仍保持 live-only/硬删语义，不注册/恢复/purge trash，也不主动清理 `topicDocument` 暂存 registry；知识库删除已补对象清理但无回收站 list/restore/purge RPC | (a) | `docs/development/native-layer3-knowledge-cleanup-d-report.md` §6.1–§6.2；`internal/domain/knowledge/api/README.md` §6 第 20 条 |
| K-5 | KnowledgeBase/Document 契约保真细节：`UpdateKnowledgeBase` 无法表达 `null` 清空；store 读模型对部分 NULL 与空串区分不一致；DocumentHistory `editor_ids` 丢失部分 NULL/空数组区分；`AddFilesToKnowledgeBase` 对直接 file id 较宽松；`CreateDocuments`/批量操作部分失败语义与基线一致但无跨条事务；`SnapshotPageVersion` 恒 `recorded=false`；`GetFolderBreadcrumb` 空链返回 NotFound（基线空数组） | (a) | `internal/domain/knowledge/api/README.md` §6 第 9–13、21–27 条 |
| K-6 | KnowledgeBase 其它语义细节：`enableAgentKnowledgeSpace` 特性开关无 runtime-config 服务（当前恒开等价查询）；存储配额 `businessFileTransferStorageCheck` 未实现（依赖 billing/配额子系统）；KB 自动修复后台 worker/真实 ACL 缓存/agent space document 迁移未做 | (a)（feature flag 兼容）；(b)（billing/worker） | `internal/domain/knowledge/KB_OPS_B_DELIVERY.md` §差异与缺口第 2–3、10 条；`internal/domain/knowledge/api/README.md` §12.5 |
| K-7 | User Memory / Expertise 的工作流与向量能力：`RequestMemoryFromChatTopic` 返回 Unimplemented，不接 River 抽取；`user_memories*` 向量列保持 NULL，`QueryMemories` 为文本子串检索；persona 写入/人格分析未暴露写 RPC；Expertise 的 LLM 抽取/拒绝/历史生成、`Draft*`/`DistillRules`/`JudgeRuleDirections`/历史 River workflow、定时 retire/fill 未实现 | (b) | `internal/domain/knowledge/api/README.md` §7.4；`internal/domain/knowledge/EXPERTISE_DELIVERY.md` §6；`internal/domain/knowledge/EMBEDDING_D_DELIVERY.md` §3 |
| K-8 | 真实外部服务与运行期：真实 S3 网络/集群、ES 集群/索引重建 CLI/后台扫描、Rust worker 生命周期装配、文档 page room/协同编辑、embedding 非 OpenAI-compatible 协议（Anthropic/Gemini/Bedrock/Vertex/Ollama）与 tracing/billing/usage hook、异步 embedding/重试队列、后台上传过期清理调度；`SearchTopics` 非 pg_search external candidate prefilter、共享公开分享 HTTP 路由（`/f/:id` 等 L5）未接 | (b) | `internal/domain/knowledge/SEARCH_PROVIDERS_DELIVERY.md` §4；`internal/domain/knowledge/INGEST_C_DELIVERY.md` §3；`docs/development/native-layer3-knowledge-{cleanup-d,storage-c,upload-b,doc-social-d}-report.md` §6；`internal/domain/knowledge/api/README.md` §6 第 14 条 |
| K-9 | 文档过期：`internal/domain/knowledge/api/README.md` §9.3.6 仍称 FileService 未挂载、§6 多处仍写 `cmd/lobe-core`/edge 未挂载，但 `runtime.go` 已挂载 FileService/UploadService 等全部 10 个 knowledge 服务；`docs/development/native-layer3-knowledge-fts-sync-report.md` 仅记录 documents 触发器（后续 LOBE-757 已补 KB/file）但未加更新说明 | (c) | `internal/domain/knowledge/api/README.md` §6 第 14 条、§9.3 第 6 条；`internal/edge/assembly/runtime.go`；`internal/domain/knowledge/FTS_SYNC_B_DELIVERY.md` 对比 |

### 3.6 agent（10 服务 / 126 RPC，全部挂载）

- **契约文件**：`proto/lobehub/v1/agent/{agent,agent_resources,agent_quota,agent_operation,agent_eval}.proto`；实现入口 `internal/domain/agent/{api,app,core,store,wiring}/`；说明 `internal/domain/agent/README.md` 与 `docs/development/native-layer3-agent-*-report.md`。
- **测试覆盖**：core 5 / 16；store 16 / 33（真实 PG harness）；api 22 / 28（Connect 契约 + PG 集成）；app 1 / 4。最近全量结果见 `docs/development/native-layer3-batch-14-integration-report.md` §5.1（`agent/*` 全部 `ok`）。
- **缺口与分类**：

| ID | 缺口 | 分类 | 证据 |
| --- | --- | --- | --- |
| A-1 | Agent 管理收尾（LOBE-817 进行中）：`UpdateAgent` 为粗粒度 JSON 替换（缺深度 merge、params undefined 删除、legacy chatConfig 迁移、AgentBuilder 受保护字段拒绝、inbox 异构模型清理、设备/固定执行目标校验）；未实现 `transferAgentOwnership`、`GetBuiltinAgent` 自动建行、`CreateAgentOnly`、`AddPlatformAgent`/`ListPlatformAgents`、`RankAgents`、`GetDeleteImpact`、`GetGroupMembershipImpact`、`UpdateAgentPinned`、`queryBoundToDevice`；细粒度 `resource_permissions`/`agent:update`/`agent:fork` 权限矩阵未接入 | (a) | `internal/domain/agent/README.md` §差异与未实现范围；`docs/development/native-layer3-agent-lifecycle-b-report.md` §5；任务 LOBE-817 说明 |
| A-2 | Agent 资源域细节：`AgentDocument` 仅覆盖 binding + backing `documents` 元数据 CRUD，不实现 VFS 目录树/重命名移动/模板初始化/clone-copy 全量流程/文件解析/历史/chunk/embedding/headless editor；`UpdateAgentDocument` 的 policy 为粗粒度替换；软删关联幂等语义、access 5-bit 动态读取矩阵未实现。`AgentShare` 不接入访客会话/消息配额/计费/存储限额、设备 allowlist/contacts 解析、featured works/profile、授权观察通知/渠道 card；`UpdateAgentShare` 多写无单事务；`DeleteAgentShare` 为硬删；无 workspace share 审计/管理员 force-disable、view counter 自增 RPC。`AgentLabel` 未接 `agent_label:*` 细粒度 RBAC/自定义角色，`usage_count` 实时子查询无物化缓存，固定 name asc | (a)（CRUD/权限/事务/查询）；计费/访客运行态/headless editor 为 (b) | `internal/domain/agent/README.md` §差异与未实现范围；`docs/development/native-layer3-agent-resources-c-report.md` §5 |
| A-3 | Agent transfer/trash/purge/duplicate 副作用：Transfer 同步重写迁移行，无异步 history backfill job/transferJobId，不迁移 expertise/documents/VFS/spaces/connectors/knowledge mounts/quota bindings、不 remap topic/task document links、不投递通知/失效 transfer request；Trash/purge 仅覆盖 agent + topics/topicless messages + registry，不清理 agent documents/uploads/storage、connectors/webhooks、agent spaces、worktree、share visitor 等外部副作用；无回收站 list/count/restore-by-id RPC（仅 EmptyAgentTrash 有 deleted-by 过滤）；Duplicate 只复制配置不复制会话历史 | (a)（store/API 级清理与迁移语义）；外部存储/通知/gateway 清理为 (b) | `internal/domain/agent/README.md` §差异与未实现范围；`docs/development/native-layer3-agent-lifecycle-b-report.md` §5 |
| A-4 | Agent 运行期与调度：不实现 AgentRuntime/会话执行/消息编排、真实 Cron 调度器与 River 执行、history job drain/replay、model pricing/扣费、provider account/binding/login 管理（配额表仅依赖既有 agent_provider_accounts）、cron `execution_conditions`、Operation/Intervention 真实执行/事件流 SSE/自动干预/notification push/abandonment/redrive/child usage rollup、`recordAgentInterventionDispatch/Preparation`、工具参数 edits/remember effects 等；AgentEval 不实现真实执行器/模型调用/评分器/River 调度/结果可视化/memory 抽取/外部 benchmark 导入；AgentAccount 不实现 managed provider provision/metadata 写保护/wake zod 校验/email-inbox RPC | (b) | `internal/domain/agent/README.md` §差异与未实现范围（域 D/E/F 缺口）；`docs/development/native-layer3-agent-{quota-d,operation-e,eval-f}-report.md` §差异与缺口 |
| A-5 | 文档过期：`internal/domain/agent/api/README.md` §1 仍称「未挂载到 edge/server / edge/app」，但 AgentService/AgentAccount 及 10 个 agent 服务已在 `runtime.go` 全部挂载；部分历史报告的「未挂载 cmd/lobe-core」仅反映交付当时状态 | (c) | `internal/domain/agent/api/README.md` §1；`internal/edge/assembly/runtime.go`；`docs/development/native-layer3-edge-cmd-core-{e,f,g,h}-report.md` |

### 3.7 workspace（13 服务 / 176 RPC，全部挂载）

- **契约文件**：`proto/lobehub/v1/workspace/{workspace,project,project_ops,task,task_collab,goal,work,workspace_audit}.proto`；实现入口 `internal/domain/workspace/{api,app,core,store,wiring}/`；说明 `internal/domain/workspace/{README.md,GOAL_G_REPORT.md,TASK_REPORT.md}` 与 `docs/development/native-layer3-workspace-*-report.md`。
- **测试覆盖**：core 7 / 15；store 36 / 59（真实 PG harness）；api 36 / 39（Connect 契约 + PG 集成）；app 无测试文件。最近全量结果见 `docs/development/native-layer3-batch-14-integration-report.md` §5.1（`workspace/api`/`core`/`store` 均 `ok`，`workspace/app` 为 no test files）。
- **缺口与分类**：

| ID | 缺口 | 分类 | 证据 |
| --- | --- | --- | --- |
| W-1 | Task 深度语义：`UpdateTask` 对 `context`/`config` 整对象替换而非深度合并，`editor_data` 任意 JSON 替换；未实现 subtree 整树移动/可见性级联、tree 统计与 `reorderSubtasks`、批量状态/配置更新、自动调度/心跳 tick 语义、assignee 切换清 stale repos、origin 校验、channel delivery 校验、`copyTaskToWorkspace`、`TaskChatGroup`/`TaskShare`/`TaskAcceptance` | (a) | `internal/domain/workspace/TASK_REPORT.md` §7；`internal/domain/workspace/api/README.md` |
| W-2 | Project / WorkingDirectory 剩余：`Move/MoveTask`、项目概览/coordinator/replace 等部分 RPC；`ProjectWorkingDirectory` 的 topic/agent/repository/device-gateway/environment auto-ensure 流程（`AssociateTopic`/`Bind`/`Relocate`/`MoveTopic`/`StartTopic`/`SaveEnvironment`/`AttachRepository`/`ExecutionOrder` 等）；项目创建不自动建主 agent/频道/default team/environments；目录不做 `normalizeProjectDirectory`/设备 `statPath`；环境实例迁移/删除与 S3/执行平面清理；Project/WorkingDirectory 审计事件 | (a)（无 gateway 的 store/API 逻辑）；(b)（deviceGateway statPath/S3/执行平面/LLM 自动评审） | `docs/development/native-layer3-workspace-project-e-report.md` §6；`docs/development/native-layer3-workspace-project-i-report.md` §7 |
| W-3 | Goal 语义细节：`CreateGoalShare` 未强制 wrap-up report 前置；`UpdateGoal` 对 config 整体 JSONB 替换而非选择性合并；`ListGoals` 缺 `totalRunCost`/`totalRunDuration` 汇总；`GetGoalGraph` 不 hydrate work version 展示快照；`ListGoalSubscriptions` 不 hydrate widget/metric/trend/runs/progress；`GetSharedGoal` 未做匿名访客字段脱敏/acceptance 视图；work version 可见性未做 live-resource 二次守卫 | (a)（config merge/rollup/masking/read view）；依赖工作流的前置与归档/停止运行任务为 (b) | `internal/domain/workspace/GOAL_G_REPORT.md` §4 |
| W-4 | Goal 工作流依赖：`GoalArchiveRepository` 连带归档 graph Tasks、删除/取消运行中 task/operation、criteria/seed tasks/exploration 播种、coordinator 分解与首轮 Work Task 调度、`settleWaitingForHuman`/LLM 评审/自动 acceptance 部署 | (b) | `internal/domain/workspace/GOAL_G_REPORT.md` §4 |
| W-5 | Work 能力：未实现 Work 类型 opt-in 读门禁（`includeFileWorks`/`includeArtboardWorks`/`includeLiveReportWorks`）、`resourceLiveFilter` 对 live 资源过滤、provider tool-result 归一化与 registration 编排、canvas/artboard 发布副作用、goal/delivery 引用守卫、object storage 文件内容、project 评审工作流/自动审核部署/TrashService 登记/审计；Work 删除未检查 `agent_delivery_works` 引用 | (a)（读门禁/引用守卫/登记语义）；(b)（对象存储/发布工作流/自动审核） | `docs/development/native-layer3-workspace-work-h-report.md` §4；`internal/domain/workspace/README.md` §Work |
| W-6 | Workspace 生命周期/成员：成员 profile join、`listRemovedMembers` users+audit 归因、`searchAssignableMembers`、workspace settings/plan 写操作、API key/connector 设置助手未实现；`DeleteWorkspace` pending transfer 守卫只覆盖 `agent_history_jobs` 的 transfer 类型（不覆盖 copy 等其他类型）；成员移除清理未向 gateway 反注册在线 socket；邀请接受不写 `workspace_audit_logs`、不发邮件/通知/限流 | (a)（查询/守卫/审计）；(b)（gateway socket/邮件/通知/限流） | `docs/development/native-layer3-workspace-lifecycle-c-report.md` §6 |
| W-7 | Audit 埋点与保留：`AuditLogWriter` 端口已提供但未接入各域 app 层写路径（当前仅提供只读 List/Get RPC，追加只能内部调用）；未实现审计导出/归档/保留清理 worker/外部 SIEM/合规报表；workspace 硬删仍按 FK 级联清理审计行 | (a)（各域审计埋点接入）；(b)（保留清理/SIEM/导出） | `docs/development/native-layer3-workspace-audit-j-report.md` §7；`internal/domain/workspace/api/README.md` |
| W-8 | Project/Review/Site 运行期：CreateProjectSite 不自动创建 acceptance/verify_run/站点部署；completion review 不触发自动评审/通知/LLM 工作流；ProjectChatGroup 无专属基线模型/路由（按同构语义实现） | (b) | `docs/development/native-layer3-workspace-project-i-report.md` §7 |
| W-9 | 文档过期：`internal/domain/workspace/api/README.md` 多处仍称 Task/Goal/Work/Project/Audit 服务未挂载到 `internal/edge/assembly`/`cmd/lobe-core`，但 13 个 workspace 服务已在 `runtime.go` 全部挂载；`internal/domain/workspace/TASK_REPORT.md` 仍称 TaskService 未挂载（LOBE-763 之前的状态） | (c) | `internal/domain/workspace/api/README.md`；`internal/domain/workspace/TASK_REPORT.md` §7；`internal/edge/assembly/runtime.go` |

### 3.8 integration（15 服务 / 107 RPC，14 个服务 / 107 RPC 挂载）

- **契约文件**：`proto/lobehub/v1/integration/{integration,device,connector,connector_oauth,connector_tool,connector_scope,inbound_webhook,bot_provider,messenger,agent_inbox,plugin,skill,agent_mail}.proto`；实现入口 `internal/domain/integration/{api,app,core,store,wiring,mcp,tools}/`；说明 `internal/domain/integration/{README.md,api/README.md,app/README.md,core/README.md,store/README.md,mcp/README.md,tools/README.md}` 与各 `*_DELIVERY.md`。
- **测试覆盖**：core 7 / 23；store 16 / 44（真实 PG harness）；api 19 / 38（Connect 契约 + PG 集成）；app 3 / 9；mcp 9 / 36（含 mcp/core）；tools 44 / 118（fake 端口）；tools/wiring 20 / 35（真实 PG + fake）。最近全量结果见 `docs/development/native-layer3-batch-14-integration-report.md` §5.1（`integration/*` 全部 `ok`，`mcp`、`tools`、`tools/wiring` 均 `ok`）。
- **缺口与分类**：

| ID | 缺口 | 分类 | 证据 |
| --- | --- | --- | --- |
| G-1 | MCP Elicitation 状态机只有内存 `MemoryElicitationStore`（无 PG/Redis 持久化实现）；MCP 包未接 edge/cmd 装配；`ConnectorToolService` 远程 `tools/call` 对 `input_required` 返回 `FailedPrecondition`，不进入交互式 Elicitation 挂起/恢复；无跨进程持久化唤醒/恢复 worker | (a)（PG/Redis store 与远程 input_required 恢复）；(b)（分布式 worker/跨进程唤醒） | `internal/domain/integration/mcp/README.md` §未实现项；`internal/domain/integration/MCP_CLIENT_ELICITATION_DELIVERY.md` §6；`internal/domain/integration/MCP_REMOTE_CONNECT_DELIVERY.md` §6 |
| G-2 | MCP 远程连接运行期范围：仅支持配置了 `mcp_server_url` 的 HTTP（含旧版 `/sse`）远程连接，不支持 stdio/cloud MCP、`lobe-gateway` 设备隧道/远程设备进程管理、多账户目录合并、后台工具刷新 worker、OAuth 授权回调/自动 token refresh、Prompts/Resources/Sampling、MCP Apps UI、Composio 账号/工具执行、image/audio 结果对象存储与 marketplace telemetry/policy | (b) | `internal/domain/integration/MCP_REMOTE_CONNECT_DELIVERY.md` §6；`internal/domain/integration/mcp/README.md` §未实现项 |
| G-3 | Connectors 持久化/权限缺口：未实现 agent 绑定/挂载写路径（`bindAgent`/`copyToAgent`/`mountToAgent` 复制工具行、解绑、`syncOwnedVisibility`）；`ConnectorService` 仍只操作 base 行；无完整 cloud RBAC `PermissionEvaluator` 的 `admins_only` member policy、workspace audit log、agent edit 细粒度矩阵；`connectorEval` 数据集隔离与 eval tool 模型未实现 | (a)（agent binding/写路径与 RBAC）；`connectorEval` 可与 runtime 一起延后 (b) | `internal/domain/integration/CONNECTOR_OAUTH_D_DELIVERY.md` §6；`internal/domain/integration/README.md` §差异与缺口 |
| G-4 | Connectors 外部 OAuth 运行期：无真实 OAuth 授权/回调 HTTP 路由、外部 token exchange/refresh 调度、MCP manifest 外部拉取、Composio 账号/工具执行、后台同步 worker；`ApplyConnectorAuthorization` 仅接收已完成授权的持久化结果 | (b) | `internal/domain/integration/CONNECTOR_OAUTH_D_DELIVERY.md` §6；`internal/domain/integration/README.md` §差异与缺口 |
| G-5 | Inbound Webhook 运行期与 HTTP：无 HTTP receiver 路由与鉴权（Bearer/`?key=`/standard webhooks 验签/ack/错误映射）、无 gateway 投递/重试/测试调用/维护 sweep/stale pending/delivery 日志与 retention 清理；无 Redis cooldown、`recordDelivery`/`recordRunStarted`/updateIfStatus 维护写入、workspace audit log、MCP Events 远端握手/订阅刷新；未接 edge/cmd | (b)（HTTP receiver/gateway/worker/外部平台） | `internal/domain/integration/INBOUND_WEBHOOK_RULES_DELIVERY.md` §6；`internal/domain/integration/README.md` §差异与缺口 |
| G-6 | Inbound Webhook 应用层剩余规则：`deliveryTargets`/`upsertRoute`/`removeRoute` 独立 RPC、config 全量替换的 `expectedConfig` stale-edit 冲突检测、`sendTest` 接口、channel delivery 目标已做 schema 校验但不实际投递、workspace audit log 写入、`updateIfStatus`/`recordDelivery`/`recordRunStarted` 等维护状态写入（部分依赖 worker，可拆分） | (a)（应用层规则/RPC/审计写入）；(b)（投递 worker/sweep） | `internal/domain/integration/INBOUND_WEBHOOK_RULES_DELIVERY.md` §3、§6 |
| G-7 | Messenger/Bot/AgentInbox/AgentMail 运行期：无真实 Discord/Telegram/Slack/微信/Lark 平台连接/消息投递/webhook 回调/OAuth 回调/bot 运行探测/Slack `auth.test`/微信 Linq QR、push window、`/api/v1/agent/inbox` HTTP 入口、`GatewayService`/router 失效副作用；AgentMail 无真实 SMTP/IMAP/Gmail/Outlook、附件对象存储、病毒扫描、定时同步 worker、通知推送；Plugin 无真实代码拉取/校验/执行/市场目录；Skill 无用户技能库 documents/files、ZIP/CAS、GitHub 上传/导入、脚本执行/模型注入 | (b) | `internal/domain/integration/MESSENGER_B_DELIVERY.md` §6；`internal/domain/integration/AGENT_MAIL_F_DELIVERY.md` §6；`internal/domain/integration/PLUGIN_SKILL_C_DELIVERY.md` §6；`internal/domain/integration/README.md` §差异与缺口 |
| G-8 | Messenger/Bot/AgentInbox/AgentMail 可在 L3 补的持久化细节：`SystemBotProvider` 只有认证门、无部署管理员 RBAC；`AgentBotProvider` 无跨 scope reclaim/delete；`MessengerInstallation` 无 `listExpiringSoon`/`findByTenant`；`MessengerAccountLink` 无 link token（Redis）签发/消费、IM binder 通知与运行时凭据查询；`AgentInbox` 无 `agent_mails` 正文/附件/codes join、wake claim/release/digest、`waitConsumedBy` 更新、配额与运行期上下文注入；`AgentMail` 无 wake/secret relay 查询与 `hasSentInThreadTo`、无 starred/archived/read 标志（冻结 schema 无列，属基线限制）；`AgentInbox`/`AgentAccount` 仅直接引用校验，未交付完整 agent 域 store/API | (a)（持久化/查询/RBAC/Redis 流程）；部分运行期注入/通知为 (b) | `internal/domain/integration/MESSENGER_B_DELIVERY.md` §6；`internal/domain/integration/AGENT_MAIL_F_DELIVERY.md` §6；`internal/domain/integration/PLUGIN_SKILL_C_DELIVERY.md` §6 |
| G-9 | Builtin Tools 组合根与 Tier 2/3 真实适配器：36 个 Tier 1 canonical identifier 已有 `tools/wiring` 真实 PG 适配器，但 `tools/wiring` 的 NewBuiltinDependencies/NewAllRegistry/NewCombinedRegistry/UI wiring 未被 `cmd/lobe-core`、`internal/edge/assembly` 或 AgentRuntime 调用；Tier 2/3 11 个工具仅在 `tools` 包定义端口契约与 fake 测试，无真实 Runner/DeviceRelay/HTTP/SSRF 适配器与 wiring | (b)（AgentRuntime/edge 装配与 gateway/runner 属于 Layer 4/5）；Tier 1 语义小缺口见 G-10 | `internal/domain/integration/tools/README.md` §Tier 2/3 与真实适配器；`internal/domain/integration/README.md` §差异与缺口；`internal/domain/integration/tools/wiring/*.go` |
| G-10 | Tier 1 工具剩余动作/语义缺口（可无外部服务修复的部分）：`lobe-group-management.vote` 显式未实现；群组创建跨 store 补偿不保证回滚、plan/topic_documents 关联失败不回滚；`lobe-agent-documents` `currentTopic` 分页后过滤、不生成 Lexical/LiteXML 快照；Work 删除未检查 `agent_delivery_works` 引用；`activator` skill fallback/outcome、`user-interaction` 状态机与真实 RPC 恢复、`acceptance-evidence` `disputeCriterion` 仲裁面板/报告、`verify` finalize/报告、`self-iteration` 下游 workflow 等见下方 (b) 项 | (a)（vote/跨 store 事务/查询语义）；其余运行时/外部依赖为 (b) | `internal/domain/integration/BUILTIN_TOOLS_WIRING_AGENT_T_DELIVERY.md` §差异与缺口；`internal/domain/integration/BUILTIN_TOOLS_WIRING_CONTENT_U_DELIVERY.md`；`internal/domain/integration/tools/README.md` |
| G-11 | Tier 1 工具依赖 AgentRuntime/外部服务的剩余动作：`searchMarketTools`（agent-builder/agent-management/group-agent-builder）、`callAgent`、group dispatch（speak/broadcast/executeAgentTask(s)）、`lobe-agent` 的 `analyzeMedia`/`askUserQuestion`/`callSubAgent`/`cancelSubAgent`/`vent`、`skills` 的 `runCommand`/`getCommandOutput`/`execScript`/`exportFile`、`lobe-skill-store` 全部市场动作、`modifyNodes` LiteXML headless editor、`creds` 的 Market/Composio/OAuth/sandbox 动作、`page-agent` 协同 headless lock/room commit、`brief` 任务恢复工作流、`artboard` blob/fileRef/fromCanvas/onWorkRegistration、`canvas` validator/blob/fileRef/guide/publish、`dashboard` WidgetRunExecutor/预设 catalog/完整 schema/cron/dynamic 审批、`a2ui`/`computer-use` 延迟端口；以及 `Tier2` 11 个工具的真实 Runner/DeviceRelay/HTTP 执行、动态审批 resolver、parked ticket 持久化与 polling/retry worker | (b) | `internal/domain/integration/BUILTIN_TOOLS_{AGENT_N,CONTENT_INTERACTION_O,UI,UI_WIRING,AGENT_T,U}*.md` §未实现/差异；`internal/domain/integration/tools/README.md` |
| G-12 | 文档过期：`internal/domain/integration/api/README.md` 多处仍称服务未挂载到 `edge/server`/`cmd/lobe-core`（当前 14 个 integration 服务除空占位 `IntegrationService` 外全部挂载）；`internal/domain/integration/MCP_CLIENT_ELICITATION_DELIVERY.md` §6 称未接 edge/cmd，但远程 MCP 的 `ConnectorToolService` RPC 已挂载（MCP 包本身未单独挂载）；`docs/development/native-layer3-batch-13-integration-report.md` §4 仍称「其余 801–804 工具未被静默删减或伪装配」但只完成首批 6 个真实适配器，后续 batch 14 已补 808/809/810，历史报告未注明 | (c) | `internal/domain/integration/api/README.md`；`internal/domain/integration/MCP_CLIENT_ELICITATION_DELIVERY.md` §6；`docs/development/native-layer3-batch-13-integration-report.md` §4；`docs/development/native-layer3-batch-14-integration-report.md` §3–§4；`internal/edge/assembly/runtime.go` |

---

## 4. §6.5 Builtin Tools 与横向能力核对

### 4.1 Builtin Tools 清单核对（44 个包 / 47 canonical / 3 alias）

- **基线包**：仓库 `packages/builtin-tool-*` 共 **44 个目录**（与规格正文中「49 个 builtin-tool-* 包」的口径差异在于：冻结基线实际目录为 44 个；规格 Tier 1 列举中有 `topic-reference`、`lobe-delivery-checker`、`web-onboarding`、`agent-account`、`channel` 等未在此基线形成独立 `builtin-tool-*` 包，见 `internal/domain/integration/BUILTIN_TOOLS_L_DELIVERY.md` §未实现项）。
- **原生注册总数**：`internal/domain/integration/tools` 共注册 **47 个 canonical identifier**、**3 个 legacy alias**，由 `NewBuiltinTools` / `NewBuiltinRegistry`（及可选 UI/Tier2 依赖）暴露，`TestBuiltinRegistryIncludesAllBatches`（见 `docs/development/native-layer3-batch-13-integration-report.md` §3 LOBE-806 与 §4）校验完整集合无遗漏无重复。

| 批次（交付任务） | 对应基线包数 | canonical identifier 数 | legacy alias | 真实适配器/wiring 状态 |
| --- | --- | --- | --- | --- |
| 首批 Tier 1（LOBE-797 / 805） | 6（calculator、knowledge-base、memory、message、task、goal） | 6：`lobe-calculator`、`lobe-knowledge-base`、`lobe-user-memory`、`lobe-message`、`lobe-task`、`builtin-goal` | `lobe-goal` | `tools/wiring` 首批六工具真实 PG 适配器（805）；未接 `cmd/lobe-core` |
| 第二批 Tier 1（LOBE-801 / 808） | 12（work、agent-builder、agent-documents、agent-management、agent-signal、group-agent-builder、group-management、lobe-agent、skills、skill-store、skill-maintainer、project） | 15：`lobe-work`、`lobe-agent-builder`、`lobe-agent-documents`、`lobe-agent-management`、`agent-signal-review`、`agent-signal-reflection`、`agent-signal-feedback-intent`、`agent-signal-skill-management`、`lobe-group-agent-builder`、`lobe-group-management`、`lobe-agent`、`builtin-skills`、`lobe-skill-store`、`lobe-skill-maintainer`、`builtin-project` | `lobe-skills`（`builtin-skills`） | LOBE-808 真实 PG 适配器，部分动作经端口 fail-closed 延后 |
| 第三批 Tier 1 内容/交互/验证（LOBE-802 / 809） | 9（notebook、page-agent、brief、verify、acceptance-evidence、self-iteration、activator、creds、user-interaction） | 9：`lobe-notebook`、`lobe-page-agent`、`lobe-brief`、`lobe-verify`、`lobe-acceptance-evidence`、`lobe-self-feedback-intent`、`lobe-activator`、`lobe-creds`、`lobe-user-interaction` | 无 | LOBE-809 真实 PG 适配器；敏感外部能力 fail-closed |
| 第四批 Tier 1 UI/产物协议（LOBE-803 / 810） | 6（a2ui、artboard、canvas、dashboard、attachments、auv） | 6：`lobe-a2ui`、`builtin-artboard`、`lobe-canvas`、`builtin-dashboard`、`lobe-attachments`、`lobe-computer-use` | `lobe-dashboard`（`builtin-dashboard`） | LOBE-810 真实 PG 适配器；A2UI/AUV 默认延迟端口 fail-closed |
| 第五批 Tier 2/3 与网络（LOBE-804） | 11（remote-device、local-system、claude-code、agent-email、mcp-events、cloud-sandbox、browser、image-generation、video-generation、web-browsing、webhook） | 11：`lobe-remote-device`、`lobe-local-system`、`claude-code`、`builtin-agent-mail`、`lobe-mcp-events`、`lobe-cloud-sandbox`、`lobe-browser`、`lobe-image-generation`、`lobe-video-generation`、`lobe-web-browsing`、`lobe-webhook` | 无 | 仅端口契约（`RunnerPort`/`DeviceRelayPort`/`HTTPPort`/`SSRFGuard`）与 fake 测试，无真实适配器/wiring |
| **合计** | **44** | **47**（6+15+9+6+11） | **3** | Tier 1 36 个已接 `tools/wiring` 真实适配器；Tier 2/3 11 个未接；全部未接 `cmd/lobe-core`/AgentRuntime |

**剩余工具动作 / 真实 runner 缺口（分类）**：
- **(a) 可在 L3 内修复的语义缺口**：`lobe-group-management.vote` 显式未实现；跨 store 操作补偿不完整（group 创建、plan 与 topic_documents 关联）；`lobe-agent-documents` `currentTopic` 分页后过滤、无 Lexical editorData/LiteXML 快照；Work 删除未检查 `agent_delivery_works` 引用（见 `BUILTIN_TOOLS_WIRING_AGENT_T_DELIVERY.md` §差异与缺口、`internal/domain/integration/tools/README.md`）。
- **(b) 依赖 Layer 4/5 或外部服务的缺口**：Tier 2/3 的 11 个工具全部缺真实 Runner/DeviceRelay/HTTP/SSRF 装配与 `tools/wiring` 组合；动态审批 resolver、parked ticket 持久化、轮询/重试 worker；Tier 1 的 `searchMarketTools`、`callAgent`、group dispatch、media analysis/user question/sub-agent/vent、skills command runner、SkillStore market、LiteXML `modifyNodes`、creds Market/Composio/Sandbox/OAuth、page-agent 协同锁、brief/verify/acceptance/self-iteration/activator 工作流、artboard/canvas/dashboard 对象存储与 widget runner、A2UI、AUV/device gateway 等（详见 `internal/domain/integration/BUILTIN_TOOLS_*_DELIVERY.md` 与 `tools/README.md`）。这些端口均已 fail-closed，未伪造成功结果；真实 `lobe-gateway`、设备隧道、外部 runner、真实网络/provider 属于 Layer 4B/5。

### 4.2 MCP / Elicitation 核对

- **已交付**：`internal/domain/integration/mcp` 实现 Go 原生 MCP JSON-RPC 2.0 客户端、Streamable HTTP/旧版 SSE/stdio 帧传输、旧/新版本协商（`server/discover` 与 `initialize` 自动回退）、`tools/list` 分页与 `tools/call`、Elicitation 状态机（legacy `elicitation/create`、modern `input_required`、state-only、`-32042`、超时/取消/拒绝/首胜幂等/隐私投影）、错误分类与脱敏；`ConnectorToolService` 已接入远程 MCP 的 `SyncRemoteConnectorTools`/`CallConnectorTool`（本地 fake HTTP/SSE + 真实 PG 测试，无外网）。
- **缺口**：Elicitation 仅内存存储且远程 `tools/call` 对 `input_required` 返回 `FailedPrecondition`（不交互恢复）；无 Redis/PG `ElicitationStore`、无跨进程 Wake/恢复 worker、无 stdio/cloud MCP 与 gateway 设备隧道、无真实 OAuth 回调/刷新、无 Prompts/Resources/Sampling、MCP Apps UI/Composio。分类：Elicitation 持久化与远程交互恢复为 **(a)**；其余为 **(b)**。证据：`internal/domain/integration/mcp/README.md`、`MCP_CLIENT_ELICITATION_DELIVERY.md` §6、`MCP_REMOTE_CONNECT_DELIVERY.md` §6。

### 4.3 Connectors / Webhooks 核对

- **已交付**：`ConnectorService`（6 RPC）、`ConnectorOAuthService`（8）、`ConnectorToolService`（9，含远程 MCP 同步/调用）、`ConnectorScopeService`（9）、`InboundWebhookService`（9，含 LOBE-811 的 `MergeInboundWebhookState`/`ReserveInboundWebhookWake`/`ReleaseInboundWebhookWake`）均挂载并测试；`user_connectors.credentials` KeyVaults 加密、OAuth account 持久化、工具目录同步/权限、私有绑定解析、advisory lock、per-kind schema/payload/wake 配额 CAS/state merge 等已实现。
- **缺口**：OAuth 真实授权/回调 HTTP 路由与 token refresh、Composio、agent bind/mount/copy 写路径与 `admins_only` RBAC、`connectorEval`；inbound webhook HTTP receiver/验签/ack、gateway 投递/重试/测试/维护 sweep/delivery 日志、MCP Events 订阅刷新、Redis cooldown 等。分类：connector agent 绑定/持久化 RBAC 与 webhook 应用层 RPC 为 **(a)**；HTTP 路由/外部回调/gateway/worker/真实平台为 **(b)**。证据：`CONNECTOR_OAUTH_D_DELIVERY.md` §6、`INBOUND_WEBHOOK_RULES_DELIVERY.md` §6、`internal/domain/integration/README.md` §差异与缺口。

### 4.4 Edge 中间件核对

- **已交付**：`internal/edge/middleware` 提供 `X-Request-Id`/W3C `traceparent`/`tracestate` 传播与 context 注入、结构化访问日志/Observer、panic recover（Connect `Internal` 安全响应）、进程内按 actor 令牌桶限流（默认 50 req/s burst 100、`Retry-After`、4096 key 上限）、API key 逐路径 scope 授权（write 隐含 read、full access、explicit scope、未知路径 fail-closed、service 规则 70 条含 2 个未挂载占位、39 条 procedure 覆盖）。`internal/edge/assembly/edge_traffic_matrix_pg_test.go` 覆盖真实流量矩阵、401/403/429、trace/observer、panic recover、scope 覆盖审计；`internal/edge/middleware/*_test.go` 通过 `-race`；本次轻量复核 `go test ./internal/edge/middleware` 通过。
- **缺口**：无外部 OTel exporter/Prometheus/日志 sink；仅单进程内存限流，无 Redis 分布式限流/配额计费；无 TLS/CORS、无 workspace membership 路由守卫、无 gateway 转发；`runtime.go` 认证只接 API Key，不接 Browser Session/OIDC/内部令牌/Webhook 验签器（authn 原语已有，缺 SQL adapter 与装配）；SPA/静态资源、`/api/v1`、`/oidc/*`、webhook 回调、文件代理路由未交付（L5）。分类：均 **(b)**（Layer 4/5），其中 scope 覆盖审计报告中 RPC 总数 883 已落后于当前 887（见 C-9/M-4 与 `native-layer3-edge-traffic-matrix-report.md` §3.1），属 **(c)** 过期计数。

### 4.5 Depguard 与静态架构门禁核对

- 配置：`.golangci.yml`（`linters.default: none`，仅启用 `depguard`）包含：
  - `domain-core-pure`：禁止 `internal/domain/*/core/**` import `pgx`、`go-redis`、`net/http`、`database/sql`、`river` 及 7 个域的 `store`；
  - 7 条 `domain-<identity|conversation|model|knowledge|agent|workspace|integration>-no-cross-layer`：每域禁止 import 其他域的 `store`/`app`/`api`（仅允许顶层 `ports.go`）；
  - `domain-no-direct-redis`：禁止 `internal/domain/**` 直接 import 原始 Redis client。
- 执行结果：基线 `golangci-lint run ./...` = `0 issues.`（exit 0），证明当前跨层/跨域/裸 Redis 违规数为 0；`go build ./...`、`go vet ./...`、`make gen-check` 均 exit 0（详见 §8）。
- 补充：depguard 配置只覆盖 `internal/domain` 的上述规则；`internal/domain/model/core` 为空导致 `domain-core-pure` 对 model 实际无样本，模型引擎纯逻辑测试在 `internal/domain/model/app` 与 `protocol` 中。该形式差距记入 M-2。

---

## 5. 剩余 L3 阻塞项清单（按优先级）

> 以下均为分类 **(a)** 的 Layer 3 收尾项（依赖 AgentRuntime/Gateway/Worker/前端/真实外部服务的项统一放入 §6）。P0 为影响 Layer 3 准出或核心业务闭环的阻塞项，P1 为域内语义/权限收尾，P2 为契约保真小项。

| 优先级 | 阻塞项（关联 ID） | 说明 / 可执行边界 | 证据 |
| --- | --- | --- | --- |
| P0 | Knowledge 文档写侧闭环（K-1，LOBE-815 进行中） | history/autosave/mention/files/Work hook/edit lock/expectedUpdatedAt 并发控制；纯 Go/PG 可完成，不依赖外部协同服务 | `internal/domain/knowledge/api/README.md` §6；任务 LOBE-815 |
| P0 | Knowledge 文档解析/锁/分享/可见性与 UpdateFile mirror（K-2，LOBE-816 进行中） | `parseDocument`/`parseFileContent`、edit lock、文档分享/transfer/visibility、`syncFromFile`；可用 fake worker 测试 | `internal/domain/knowledge/api/README.md` §6.4；`native-layer3-knowledge-file-b-report.md` §6.4 |
| P0 | Knowledge FTS outbox 触发器补齐（K-3，LOBE-819 进行中） | `messages`/`topics`/`user_memories` 等同事务 outbox 入队；Rust drain/ES 运维不属于本项 | `FTS_SYNC_B_DELIVERY.md`；任务 LOBE-819 |
| P0 | Agent 管理收尾（A-1，LOBE-817 进行中） | UpdateAgent 深度合并/undefined 删除/保护字段/legacy 迁移，transferAgentOwnership、Rank/Impact/DeleteImpact 等，细粒度权限接入 | `internal/domain/agent/README.md`；任务 LOBE-817 |
| P0 | Conversation Contacts 关系聚合收尾（C-4，LOBE-818 进行中） | workspace member/external 角色、search/relationTo/listPeople/profile 聚合、agent share link、双向联系人语义；通知/实时状态延后 | `internal/domain/conversation/api/README.md` §13.3；任务 LOBE-818 |
| P0 | Model 域 API/三层覆盖补齐（M-1、M-2） | 补齐 provider/model 目录、生成/异步任务/usage 等 ConnectRPC 服务；填充或移除 `ModelService` 占位；补 `internal/domain/model/core` 纯单测、业务 PG store 与 api 契约；挂载 runtime.go | `proto/lobehub/v1/model/model.proto`；`internal/domain/model/{api,store}/README.md` |
| P0 | 统一跨域 TrashService（C-3、K-4） | 统一 conversation/agent/knowledge（及其它 trash-aware roots）list/restore/purge/count，跨域子项注册、owner/admin RBAC、topicDocument registry prune；后台 sweep worker 接口可保留注入端口 | `native-layer3-conversation-trash-report.md` §4；`native-layer3-knowledge-cleanup-d-report.md` §6 |
| P1 | Conversation MessageService 剩余契约（C-1） | 关系装配（plugins/files/translates/tts/queries/chunks/groups）、relations 投影、BatchMutate、search/analytics/tree/branch、UIChatMessage 输出；可拆分核心关系/查询与外部模型相关子项 | `internal/domain/conversation/api/README.md` §7.3；`store/README.md` §6.3 |
| P1 | Conversation Topic 剩余语义（C-2） | branch 子表复制与 md5 前缀、legacy reasoning key 迁移、全 RPC RBAC/restricted KB 守卫、withDetails/live marker、topic_analyses 契约、transcript operation 权限复验 | `LOBE-813-delivery-report.md`；`conversation/api/README.md` §6/§15 |
| P1 | Conversation 内容协作/Channel 细节（C-5、C-6、C-7 的 a 部分） | EmojiPack CRUD/上传接口、TopicComment 审核 RPC/ModerateRemove、TopicDocument 去重/agentShare 作用域/分页、Channel RBAC/分页/Trash 注册 | `conversation/api/README.md` §9.3/§10.3/§14.3；`store/README.md` §10–§12 |
| P1 | Identity transfer/favorite/user lifecycle（I-1–I-4） | ApproveTransferRequest 实际资源迁移与通知 settle、Favorites reorder/update、用户删除业务清理、OIDC artifact cleanup/过期清理 RPC、transfer 并发事务化 | `native-layer3-identity-{favorite-e,auth-b,oauth-d}-report.md` |
| P1 | Agent 资源/transfer/trash 语义（A-2、A-3） | AgentDocument VFS/扩展开、AgentShare 事务/清理/访问矩阵、AgentLabel RBAC/物化、Transfer 迁移覆盖、trash/purge 子项清理、Duplicate 历史策略 | `internal/domain/agent/README.md`；`native-layer3-agent-{resources-c,lifecycle-b}-report.md` |
| P1 | Workspace Task/Project/Goal/Work 深度语义（W-1–W-3、W-5、W-6 的 a 部分） | Task 深度合并/子树可见性/批量操作；Project/WorkingDirectory 无 gateway 的 RPC；Goal config merge/rollup/masking/read view；Work 读门禁/引用守卫；成员查询/删除守卫；AuditLogWriter 埋点接入 | `internal/domain/workspace/{TASK_REPORT.md,GOAL_G_REPORT.md,api/README.md}`；`native-layer3-workspace-*-report.md` |
| P1 | Integration MCP Elicitation 持久化与交互恢复（G-1） | 实现 PG/Redis `ElicitationStore` 适配器，让 `ConnectorToolService` 远程 `input_required` 可挂起/恢复；补真实 PG/HTTP 测试 | `integration/mcp/README.md`；`MCP_REMOTE_CONNECT_DELIVERY.md` §6 |
| P1 | Integration Connectors/Webhooks 应用层收尾（G-3、G-6） | Connector agent bind/mount/copy 写路径与 `admins_only` RBAC；inbound webhook `deliveryTargets`/`upsertRoute`/`removeRoute`/`expectedConfig`/audit/维护写入；补 PG/Connect 测试 | `CONNECTOR_OAUTH_D_DELIVERY.md` §6；`INBOUND_WEBHOOK_RULES_DELIVERY.md` §3/§6 |
| P1 | Integration Messenger/AgentInbox/AgentMail 持久化细节（G-8） | SystemBotProvider 管理者 RBAC、AgentBotProvider 跨 scope 清理、Messenger link token Redis、AgentInbox mail join/wake claim/digest/配额、AgentMail thread/secret/codes helper | `MESSENGER_B_DELIVERY.md` §6；`AGENT_MAIL_F_DELIVERY.md` §6 |
| P2 | Knowledge/Document 契约保真（K-5、K-6 的 a 部分） | UpdateKB null 语义、NULL/空串表示、history editor_ids、AddFiles 校验、批量部分失败、breadcrumb 空链、feature flag 兼容 | `internal/domain/knowledge/api/README.md` §6/§12.5 |
| P2 | Tier 1 工具语义保真（G-10） | `group-management.vote`、跨 store 补偿/回滚、agent-documents 分页后过滤、Work 引用检查 | `BUILTIN_TOOLS_WIRING_AGENT_T_DELIVERY.md`；`tools/README.md` |
| P2 | 文档过期清理与索引更新（I-7、C-9、M-4、K-9、A-5、W-9、G-12） | 修正 README/报告中的未挂载/未实现过期表述与 edge RPC 计数（883→887），统一引用最终 runtime.go；不改变业务语义 | 各域 (c) 项所列路径；`internal/edge/assembly/runtime.go` |

---

## 6. L4+ 延后项清单（分类 b）

| 大类 | 延后项（关联域/ID） | 合理延后原因 | 证据 |
| --- | --- | --- | --- |
| AgentRuntime / Workflows（Layer 4A） | AgentRuntime 状态机/ContextEngine/会话执行；Agent Cron 真实调度、history job drain/replay、quota 扣费/pricing；Operation/Intervention 真实执行、SSE、自动干预/redrive/rollup；AgentEval 执行/评分/River 调度/外部 benchmark；15 个 River 工作流（memory/expertise/agent-eval/signal/goal/task/verify/widget/trash/onboarding 等）；Goal 任务播种/归档/停止运行任务；Conversation 自动摘要/object goal handoff runtime；Knowledge memory/expertise LLM 抽取、异步 embedding/清理调度；Tier 1 工具依赖 runtime/market/sandbox/subagent/media 的剩余动作 | 规格 §8 将 Agent 编排引擎、工作流放在 Layer 4A；需要纯状态机与 River 事务队列，非 Layer 3 域数据面可独立完成 | `docs/development/native-backend-migration-spec.md` §6.3/§6.7/§8；`internal/domain/agent/README.md`；`internal/domain/workspace/*_REPORT.md`；`internal/domain/knowledge/*_DELIVERY.md`；`internal/domain/integration/BUILTIN_TOOLS_*_DELIVERY.md` |
| lobe-gateway（Layer 4B） | Resumable SSE/WS Event Bus、Device Gateway（WS/PTY/Git/LLM Relay）、10 大 IM Bot 适配器/真实平台连接、Collab Room Proxy；Browser Session/OIDC/内部令牌/Webhook 验签的 edge authn SQL adapter 与 runtime 接线；MCP stdio/cloud/gateway 设备隧道；Tier 2/3 真实 Runner/DeviceRelay/HTTP/SSRF 适配器；Outbound 通知/推送 | 规格 §6.6/§8 指定由有状态 `lobe-gateway` 承担；需要长连接、设备隧道与外部凭据/平台环境；`cmd/lobe-gateway/main.go` 当前仍为骨架 | `docs/development/native-backend-migration-spec.md` §6.6/§8；`cmd/lobe-gateway/main.go`；`internal/edge/assembly/README.md` §3/§5；`integration/tools/README.md` |
| lobe-worker（Layer 2A 接入 Layer 4/5） | 真实 Rust `lobe-worker` 进程生命周期装配与 `ParseDocument`/`ContentChunk`/embedding/FTS drain 运行接线；真实 Elasticsearch 集群/索引重建 CLI/后台扫描；S3/对象存储真实网络与清理调度；PDF/Office 解析与协同 CRDT 的运行时接线 | 计算引擎在 Layer 2A 已交付，但业务侧真实进程/网络接线依赖部署与 Layer 4/5 装配；当前测试使用 fake worker/S3/httptest | `docs/development/native-backend-migration-spec.md` §6.4/§8；`internal/domain/knowledge/INGEST_C_DELIVERY.md`；`internal/domain/knowledge/FTS_SYNC_B_DELIVERY.md` |
| 前端 / 全端切换（Layer 5） | SPA/静态资源与 SEO 壳、`/api/v1` OpenResponses、`/oidc/*`、`/.well-known/*`、`/f/:id`、`/artboard-files`、`/webapi/user/avatar`、`/api/webhooks/*`、`/oauth/connector/callback`、ComfyUI 之外的 webapi；前端从 tRPC 迁移至 ConnectRPC、Lexical→yrs 协同流；Web/Mobile/Desktop/CLI 切换 | 规格 §7/§8 明确在 Layer 5；当前 `lobe-core` 只挂载 ConnectRPC、ComfyUI webapi 与 `/healthz`，前端与客户端仍基于旧 Node 服务 | `docs/development/native-backend-migration-spec.md` §7/§8；`internal/edge/assembly/README.md` §5.1；`cmd/lobe-core/main.go` |
| 真实外部服务 / 平台（贯穿 L4/L5） | 真实 Discord/Slack/Telegram/飞书/钉钉/微信/企微/QQ/Line/iMessage 连接与回调；SMTP/IMAP/Gmail/Outlook、附件存储/病毒扫描、定时同步；Composio/MCP Apps/Prompts/Resources/Sampling；Composio/Market 市场目录/导入、Skill 脚本执行/模型注入；真实 LLM/embedding/FTS provider 网络调用（含非 OpenAI-compatible embedding 协议、ES）；真实 OAuth 回调/token refresh/refresh 调度；对象存储真实集群；WebAuthn 密码学验证/2FA 加密；真实站点部署/Widget sandbox/Playwright/云沙箱/设备 PTY 执行 | 需要外部凭据、第三方平台、容器/浏览器/桌面运行时或网络环境；规格将这些列在 Layer 4/5 或外部 Runner | `docs/development/native-backend-migration-spec.md` §6.5/§6.6/§8；`internal/domain/integration/{MESSENGER_B,AGENT_MAIL_F,PLUGIN_SKILL_C,CONNECTOR_OAUTH_D,MCP_REMOTE_CONNECT}_DELIVERY.md`；`internal/domain/model/app/README.md`；`internal/domain/knowledge/SEARCH_PROVIDERS_DELIVERY.md` |
| 其它 Layer 4/5 运行期 | Gateway 在线 socket 反注册/工作区路由守卫、请求缓存/重试/熔断、分布式限流/配额计费、OTel exporter/Prometheus/TLS/CORS、审计保留/SIEM/导出、后台 Trash/上传/定时维护 sweep worker、`cmd/lobe-core` 挂载 tools/wiring 到 AgentRuntime 工具调度器 | 需要 gateway、worker、可观测性基础设施或运行时编排层；Layer 3 只承诺数据面、连接器与注入端口 | `internal/edge/middleware/README.md` §5；`internal/domain/workspace/GOAL_G_REPORT.md`；`internal/domain/integration/tools/README.md`；`docs/development/native-layer3-edge-middleware-report.md` §7 |

---

## 7. 建议的下一批 6 个任务

> 以下建议在 LOBE-815～819 五个在途收尾任务之外，按剩余 L3 缺口给出 6 个可执行任务；每个任务均要求独立 worktree/分支、真实 PG（`lobe_native_*` 临时库清理）、不触碰 Node/packages、不改生成物除非 proto 变更并 `make gen-check`。

1. **L3-MODEL-API：Model 域业务 API 与三层测试收尾**
   - 范围：补齐 `proto/lobehub/v1/model` 下 provider/model 目录、生成/异步任务/usage 查询（按冻结基线可落地范围）；填充或明确收敛空 `ModelService`；在 `internal/domain/model/{core,store,api}` 增加纯单测、真实 PG store（`ai_providers`/`ai_models`/`generations`/async/usage 等）与 ConnectRPC 契约测试；在 `runtime.go` 挂载新服务。
   - 验收：`model` 域满足 core/store/api 三层准出；`make gen-check` 无差异；门禁全绿。

2. **L3-CONVERSATION-MESSAGE：MessageService 剩余契约与关系装配**
   - 范围：补齐 Message 关系装配（`message_plugins`/`messages_files`/`message_groups`/tool/分支相关子表）、relations 投影、批量变更/查询/搜索/统计/树/分支复制等无外部服务依赖 RPC；对 translate/TTS/RAG/IM 渠道等依赖模型/外部服务的子项显式建立端口/fail-closed 并在报告标注延后。
   - 验收：新增 RPC 的 store 真实 PG + api Connect 契约测试；补 README/缺口映射。

3. **L3-UNIFIED-TRASH：统一跨域 TrashService 与跨域清理**
   - 范围：将 conversation 现有 TrashService 泛化为跨域统一入口（conversation + agent + knowledge，扩展 task/widget 等 trash-aware roots 的注册/列表/恢复/purge）；统一 owner/admin RBAC 与 `meta.private`/scope 语义；补跨域 purge 子项清理与 `topicDocument` registry prune；预留后台 sweep worker 端口。
   - 验收：真实 PG 跨域注册/恢复/purge 测试；不破坏既有 conversation 5 类 roots 行为。

4. **L3-IDENTITY-LIFECYCLE：Identity 转移/收藏/用户生命周期收尾**
   - 范围：`ApproveTransferRequest` 实际执行资源 owner 迁移并 settle 关联通知（同事务/可补偿）；补 Favorites reorder/update RPC；补 `DeleteUserProfile` 的 share-visitor topic/channel/pending-transfer 清理；将 transfer 资源复核纳入一致事务；补 OIDC 过期/级联清理。
   - 验收：真实 PG 测试覆盖迁移后资源归属/权限/通知/失败回滚；更新 identity API README。

5. **L3-WORKSPACE-DEEP：Workspace Task/Project/Goal/Work 深度语义与审计埋点**
   - 范围：Task `context`/`config` 深度合并与未定义删除、子树可见性/批量操作；Project/WorkingDirectory 无 gateway 依赖的剩余 RPC；Goal config 合并/成本汇总/访客脱敏/读视图；Work 读门禁与引用守卫；将 `AuditLogWriter` 接入各域 app 写路径并补审计事件测试；成员查询/删除守卫补齐。
   - 验收：每个改动点真实 PG + API 契约测试；不引入 AgentRuntime/gateway 依赖。

6. **L3-INTEGRATION-CLOSURE：Integration MCP/Webhook/Connector/Inbox 应用层收尾**
   - 范围：实现 PG/Redis `ElicitationStore` 并让远程 MCP `input_required` 支持交互式挂起/恢复；补齐 inbound webhook 应用层 `deliveryTargets`/`upsertRoute`/`removeRoute`/`expectedConfig`/维护写入/审计；Connector agent bind/mount/copy 写路径与 `admins_only` RBAC；AgentInbox mail join/wake claim/digest/配额与 Messenger link token Redis 流程；Tier 1 工具 `group-management.vote`/跨 store 补偿/查询语义修复。
   - 验收：真实 PG + 本地 fake HTTP/Redis 测试；真实 gateway/外部平台/runner 继续 fail-closed 并归入 L4+。

---

## 8. 门禁结果与验证

### 8.1 本次基线门禁（在审计 worktree，基线 HEAD `2466f136fd2a4405d9f758618c5897960b7c7a5e` 执行）

命令（完整 PATH 指向已有工具链 `lobehub-native-rewrite/.tools/bin`、`.tools/cargo/bin`、`tools/ts/node_modules/.bin`）：

```bash
cd /home/hardy/Workspace/LobeHub/lobehub-native-layer3-audit-ae
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
go build ./...
go vet ./...
golangci-lint run ./...
make gen-check
```

原始结果：

```text
=== go build ===
BUILD_EXIT=0
=== go vet ===
VET_EXIT=0
=== golangci-lint ===
0 issues.
LINT_EXIT=0
=== make gen-check ===
cd proto && buf generate
sqlc generate
GENCHECK_EXIT=0
=== git status ===
（空，无生成物差异；仅存在本报告未提交/已提交文档变更）
```

轻量复核（core 纯单测与 edge/middleware 单测；model/core 无测试文件）：

```text
$ go test -p 1 -count=1 ./internal/domain/identity/core ./internal/domain/conversation/core ./internal/domain/knowledge/core ./internal/domain/agent/core ./internal/domain/workspace/core ./internal/domain/integration/core ./internal/domain/integration/mcp/core ./internal/edge/middleware
ok  github.com/hardy-one/lobehub-native/internal/domain/identity/core    0.008s
ok  github.com/hardy-one/lobehub-native/internal/domain/conversation/core 0.005s
ok  github.com/hardy-one/lobehub-native/internal/domain/knowledge/core  1.056s
ok  github.com/hardy-one/lobehub-native/internal/domain/agent/core      0.003s
ok  github.com/hardy-one/lobehub-native/internal/domain/workspace/core  0.003s
ok  github.com/hardy-one/lobehub-native/internal/domain/integration/core 0.004s
ok  github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core 0.003s
ok  github.com/hardy-one/lobehub-native/internal/edge/middleware        0.008s
CORE_EXIT=0
```

> 说明：`go test` 的错误模式 `./internal/domain/*/core/...` 仅用于确认 shell glob；实际执行采用显式包路径。未创建临时库；未重跑全量长测试，最近全量结果引用如下。

### 8.2 引用的最近全量门禁（基线集成记录）

- 来源：`docs/development/native-layer3-batch-14-integration-report.md` §5.1–§5.6（集成 HEAD `1d07f2b00cb11d09214b0ddf4b7a32c8cbff5d0c` + 文档提交 `2466f136fd2a4405d9f758618c5897960b7c7a5e`）：
  - `go test -p 1 -count=1 ...`（integration/conversation/knowledge/workspace/identity/agent/model/edge/cmd 全部门禁包）`EXIT=0`，各包均 `ok`；
  - `go vet ./...` `VET_EXIT=0`；
  - `golangci-lint run ./...` `0 issues.` `LINT_EXIT=0`；
  - `go build ./...` 与 `CGO_ENABLED=0 go build ./...` 均 `EXIT=0`；
  - `make gen-check` `EXIT=0`；
  - `cd proto && buf lint && buf breaking --against buf.baseline.bin` 均 `EXIT=0`。
- 统一测试约束：各域 PG 测试使用 `lobe_native_*` 临时库并在 `TestMain` 结束 DROP/检查残留；不触碰 `lobechat_test_hl`；本审计未创建临时库。

### 8.3 结论

- **基线本身健康**：四项基线门禁全部通过，`depguard` 无违规，生成物与 proto 一致；该结论与 `native-layer3-batch-14-integration-report.md` 的集成门禁一致。
- **Layer 3 尚未整体收尾**：5 个在途收尾任务（LOBE-815～819）未并入基线；model 域 API/三层测试、conversation Message/统一 Trash、identity transfer/auth、workspace 深度语义、integration MCP/Webhook/Connector/Inbox 等仍存在分类 (a) 的阻塞项，需按 §5 优先级和 §7 建议任务继续推进。

---

## 9. 附录：证据索引

| 主题 | 路径 |
| --- | --- |
| 迁移规格 Layer 3 范围/准出、§6.5 Builtin Tools | `docs/development/native-backend-migration-spec.md` §4、§6.5、§8 |
| 挂载清单（68 服务 / 887 RPC） | `internal/edge/assembly/runtime.go`、`internal/edge/assembly/README.md` |
| 7 域 proto | `proto/lobehub/v1/{identity,conversation,model,knowledge,agent,workspace,integration}/*.proto` |
| 测试/门禁最近全量记录 | `docs/development/native-layer3-batch-11-integration-report.md` ~ `native-layer3-batch-14-integration-report.md` §4/§5 |
| depguard 配置 | `.golangci.yml` |
| edge 流量矩阵/scope 审计 | `docs/development/native-layer3-edge-traffic-matrix-report.md`、`internal/edge/assembly/edge_traffic_matrix_pg_test.go`、`internal/edge/middleware/scope.go` |
| 各域 README/交付报告 | `internal/domain/{identity,conversation,model,knowledge,agent,workspace,integration}/**/README.md`；`docs/development/native-layer3-*-report.md`；`internal/domain/*/*_DELIVERY.md` |
| Builtin Tools 清单与适配器 | `internal/domain/integration/tools/README.md`、`identifiers_batch2.go`、`identifiers_ui.go`、`tier2_device_manifests.go`、`content_types.go`、`types.go`、`tools/wiring/` |
| MCP/Elicitation | `internal/domain/integration/mcp/README.md`、`MCP_CLIENT_ELICITATION_DELIVERY.md`、`MCP_REMOTE_CONNECT_DELIVERY.md` |
| Connectors/Webhooks | `internal/domain/integration/{CONNECTOR_OAUTH_D_DELIVERY.md,INBOUND_WEBHOOK_RULES_DELIVERY.md}` |
