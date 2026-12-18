# LobeHub 原生后端迁移：接口契约映射清单

> **冻结基线**：`5270b46b30a`（v2.3.9）
> **范围**：4 组 tRPC router（`lambda` / `async` / `mobile` / `tools`）、37 个文件路由（`route.ts`）、`apps/server/src/router-hono/workflows/` 下的工作流。
> **目标**：作为 Layer 0 契约定稿与 Layer 3/5 的输入；只做盘点与映射，不修改既有源码，不实现 proto。
> **配套产物**：`docs/development/native-migration-assets/contract-procedures.json`、`docs/development/native-migration-assets/route-handlers.json`、`scripts/native-inventory/`。

## 1. 基线结论

| tRPC 组  | 顶层 router | procedures |
| -------- | ----------: | ---------: |
| `lambda` |         138 |      1,671 |
| `async`  |           9 |          9 |
| `mobile` |          31 |        783 |
| `tools`  |           5 |         29 |
| **合计** |           — |  **2,492** |

| 上下文         | procedures |  唯一 RPC | services | route.ts | workflow families |
| -------------- | ---------: | --------: | -------: | -------: | ----------------: |
| `identity`     |        175 |       123 |       19 |       19 |                 3 |
| `conversation` |        270 |       167 |       14 |        1 |                 1 |
| `model`        |         96 |        67 |       18 |        6 |                 0 |
| `knowledge`    |        250 |       175 |       17 |        2 |                 3 |
| `agent`        |        488 |       322 |       19 |        0 |                 2 |
| `workspace`    |        577 |       440 |       26 |        1 |                 4 |
| `integration`  |        636 |       413 |       19 |        8 |                 1 |
| **合计**       |  **2,492** | **1,707** |  **132** |   **37** |            **14** |

- **tRPC**：4 组共 **2,492** 条 procedure（lambda 1,671 /async 9 /mobile 783 /tools 29）；按 `sourceFile:sourceLine` 去重 **1,696** 个定义；按 `(service, rpc)` 去重 **1,707** 个目标 RPC；7 域共 **132** 个 service。
- **未归属**：**0**。
- **文件路由**：**37** 个；保留 HTTP **29**，ConnectRPC RPC **8**（其中 **4** 个 server streaming）。
- **Workflows**：**14** 个 family（**15** 个目录，含 `middlewares/`），**52** 个端点；全部 River Job。
- **流式**：tRPC **2** 条 procedure / **1** 个唯一 RPC；文件路由 **4** 条。

### 1.1 字段与口径

- `group`：procedure 所属 tRPC 组（`lambda` / `async` / `mobile` / `tools`）。
- `procedure`：唯一键，格式为 `<group>.<tRPC path>`；`path` 为原始 tRPC 路径（如 `topic.create`）。同一路径在 `lambda` 与 `mobile` 各有一条记录，因此用组前缀保证 JSON 中每条记录唯一。
- `context`：7 大上下文之一：`identity` / `conversation` / `model` / `knowledge` / `agent` / `workspace` / `integration`。
- `service` / `rpc`：目标 ConnectRPC 服务全名 `lobehub.v1.<context>.<Name>Service` 与 RPC 名。
- `kind`：`query` / `mutation` / `subscription`（`async` 组仍使用 tRPC builder 的真实类别；其后台任务语义由 `*JobService` 体现）。
- `sourceFile` / `sourceLine`：procedure 表达式起始位置（1-based），便于跳转；`definitionFile` / `definitionLine` 为解析到的 `.query/.mutation/.subscription` 调用节点；`mountFile` / `mountLine` 为挂载位置（spread/import 场景下可能不同于定义位置）。
- `streaming`：`true` 表示 server streaming；`streamMode` 为 `server_stream` / `unary`；`streamingKind` 为 `subscription` / `async_iterable` / `readable_stream` / `null`。
- `inputType` / `outputType`：从 `.input()` / `.output()`、handler return type 提取的可读类型；未显式标注的输出记为 `inferred`。
- `specialTypes`：wire 类型中命中 Date / BigInt / Map / Set / File/Blob/ Bytes / Base64 / Tuple / Record / ArbitraryJSON / LargeJSON 的标记。

## 2. 枚举方法与复现

### 2.1 脚本

| 文件                                                                 | 作用                                                                                                                                                                                               |
| -------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `scripts/native-inventory/ast-resolver.mjs`                          | TypeScript AST 解析器：解析 tsconfig 路径别名、import/re-export、`router()`、`mergeRouters()`、router 工厂、procedure 工厂、对象 spread（后写覆盖）、procedure builder 链、route handler HTTP 方法 |
| `scripts/native-inventory/context-map.mjs`                           | 上下文归属、service 覆盖、37 个文件路由规则、workflow 规则与挂载前缀                                                                                                                               |
| `scripts/native-inventory/enumerate-contracts.mjs`                   | 枚举 CLI：生成两个 JSON 与本映射文档，校验完整性与 RPC 冲突，支持 `--check`                                                                                                                        |
| `scripts/native-inventory/native-migration-contract-map.template.md` | 本文件的叙述模板；表格由脚本从 JSON 注入                                                                                                                                                           |

### 2.2 解析规则

1. 从 4 个根 router 导出开始递归：`apps/server/src/routers/{lambda,async,mobile,tools}/index.ts` 的 `lambdaRouter` / `asyncRouter` / `mobileRouter` / `toolsRouter`。
2. 沿 `@/*`、`@/server/*`、`@/business/server/*` 等 tsconfig 路径解析到真实文件；`@/business/server/*` 按 tsconfig 顺序优先落到 `packages/business-server`，与运行时一致。
3. 支持 `router({...})`、`mergeRouters(...)`、`export { x } from` 重导出、对象 spread（例如 `...verifyRunReportProcedures`、`...connectorAccountProcedures`、`...workspaceDeviceWorkingDirProcedures`、`...goalGraphEditProcedures`、`...businessConfigEndpoints`、`...environmentProcedures`）、spread 后同名 key 覆盖（`sandboxStorage` 的 `createEnvironment` / `removeEnvironment` 由 `legacyEnvironment.ts` 覆盖）、router 工厂（`createAgentNotifyRouter`、`createTaskExecutionRouter`）、procedure 工厂与别名（`copyProcedure`、`importDatasetPackageProcedure`、`legacyCreateEnvironment`、`legacyRemoveEnvironment`）。
4. 同一 router 被挂到多个前缀时分别展开：`agentAccount.email.*` 与 `agentAccount.inbox.*`；`mobile` 组复用 `lambda` 子 router 时保留 `mobile.*` 记录。
5. 每个 leaf 的 kind 由末端 `.query` / `.mutation` / `.subscription` 决定；输入从所有 `.input(...)` 汇总；输出取 `.output(...)` 或 handler 返回类型标注，否则为 `inferred`；流式由 `subscription`、handler `async function*` / `yield`、返回类型中的 `AsyncIterable` / `AsyncGenerator` / `ReadableStream` 判定。
6. 37 个 `route.ts` 通过文件系统扫描，HTTP 方法由导出的 `GET` / `POST` / `PUT` / `PATCH` / `DELETE` / `OPTIONS` / `HEAD` 解析；workflow 通过 `router-hono/workflows/*` 目录与 `url:` / Hono `.post(...)` 字面量提取。

### 2.3 重复执行命令与本次输出

```bash
node scripts/native-inventory/enumerate-contracts.mjs
```

```text
tRPC procedures by group:
  lambda    1671
  async        9
  mobile     783
  tools       29
  total     2492

Procedures by context:
  identity       175 procedures   19 services
  conversation   270 procedures   14 services
  model           96 procedures   18 services
  knowledge      250 procedures   17 services
  agent          488 procedures   19 services
  workspace      577 procedures   26 services
  integration    636 procedures   19 services

Streaming tRPC procedures: 2
Target RPCs after mobile/health deduplication: 1707
Route handlers: 37
Workflow families: 14 (directories incl. middlewares: 15)
Unmapped procedures: 0
Special type counts: {"ArbitraryJSON":151,"LargeJSON":156,"Record":164,"Tuple":8,"Date":34,"Base64":2}
```

```bash
node scripts/native-inventory/enumerate-contracts.mjs --check
```

`Generated assets match the committed outputs.`（`--check` 同时校验两个 JSON 与本文件。）

> 脚本要求当前 checkout 能解析仓库依赖（`node_modules` 存在），以确保 `@lobechat/*` schema 类型完整解析；否则脚本会非零退出而不是静默少计。独立 worktree 请先执行 `pnpm install`，或复用已有依赖 checkout 的 `node_modules`。脚本依赖仓库已声明的 `typescript`、`prettier` 与 `remark`。

### 2.4 生成结果摘要

| 文件                                                                | SHA-256                                                            |
| ------------------------------------------------------------------- | ------------------------------------------------------------------ |
| `docs/development/native-migration-assets/contract-procedures.json` | `ce7350f10938ffc1928b58585c2d861bdc9ce29efba5ea50e042ed892bfdbe9b` |
| `docs/development/native-migration-assets/route-handlers.json`      | `9e2f19252457dc4f5a3654b8b7df5d7de9f47fd4c2b20b89c86c6243480ff02b` |

### 2.5 交叉核对

- 4 组计数由脚本从根 router 重新解析计算，和 JSON 数组按 `group` 统计一致。
- `contract-procedures.json` 的 `procedure` 唯一性、必填字段、上下文枚举、目标 `(service, rpc)` 冲突均在脚本中校验；任何未在 `context-map.mjs` 注册的顶层 router 会让脚本非零退出。
- `mobile` 组 30 个非空顶层 router 与 `lambda` 同路径 procedure 数量逐项一致；`mobile.subscription` 与 `mobile` 未挂载的 router 不计入。
- 可达 router 源文件中含终端 procedure 调用的文件共 248 个，全部出现在 JSON；仅 `apps/server/src/routers/lambda/_template.ts`（未挂载模板）与 `apps/server/src/routers/lambda/agentEval/lobeBenchMembership.ts`（辅助函数中的 `runModel.query`，不是 tRPC procedure）不在可达图中。
- 手工抽查覆盖：`sandboxStorage` 覆盖语义、`verify.getReportBundle`、`agentEval.importDatasetPackage`、`goal` graph 编辑、`connector` 账号扩展、`device` workspace 扩展、`market.deployments`、`agentAccount.email` / `inbox` 双挂载、`task.run` 工厂、4 组 `healthcheck`。
- 目标 RPC 冲突：除允许的镜像别名（`mobile` 复用 `lambda`）与 4 组 `healthcheck` 合并到 `identity.SystemService/Healthcheck` 外，无冲突。

## 3. 七大上下文 Service / RPC 划分

**Service 粒度规则**：一个顶层 tRPC router 对应一个目标 service（`lobehub.v1.<context>.<Router>Service`）；`async` 组后台 router 使用 `*JobService`，避免与 `lambda` 同名 RPC 冲突；`healthcheck` 统一为 `identity.SystemService/Healthcheck`；`mobile` 镜像复用 `lambda` 的 service/RPC。RPC 名由去掉顶层 router 后的路径段按 PascalCase 拼接。

**归属判断说明**：

- `tools.search` → `integration.SearchService`；`lambda.search` → `knowledge.SearchService`（FQN 不同，不冲突）。
- `async/{image,video,music}` → `*JobService`（`CreateImage` / `CreateVideo` / `CreateMusic` 与 `lambda` 同名 RPC 已拆分）；`async/{file,document,dataExport,ragEval,linear}` 同理使用 `*JobService`。
- `group`（`agentGroupRouter`）→ `conversation.GroupService`（spec §4）；`sandboxStorage` → `integration`（spec §4 明列），`environment` → `workspace`。
- `changelog` → `workspace`（spec §4 明列）；`followUpAction` → `conversation`（消息后续动作）；`userSkill` → `agent`（用户级 skill 库，与 `agentSkills` 同域）；`taskTemplate` → `workspace`。
- 未在 spec §4 列表中的运营 / 账号 router（`accountDeletion`、`referral`、`spend`、`storageOverage`、`subscription`、`topUp`、`waitlist`、`workspace*`）归 `identity`；`healthcheck` 归 `identity.SystemService`（跨域基础设施，单点归口）。

以下按上下文列出全部 service 与 RPC；`⚡` 表示 server streaming。`(N RPCs / M procedures)` 中的 M 包含 `mobile` 镜像与跨组复用（如 `ComposioService` 合并 lambda + tools + mobile）。

### 3.1 `identity`（175 procedures / 19 services / 123 unique RPCs）

- `lobehub.v1.identity.ApiKeyService` — 9 RPCs / 9 procedures: `CreateAgentInboxKey`, `CreateApiKey`, `DeleteAllApiKeys`, `DeleteApiKey`, `GetApiKey`, `GetApiKeyById`, `GetApiKeys`, `UpdateApiKey`, `ValidateApiKey`
- `lobehub.v1.identity.AuthService` — 2 RPCs / 2 procedures: `CreateCliPairingCode`, `GetScope`
- `lobehub.v1.identity.ConfigService` — 2 RPCs / 4 procedures: `GetDefaultAgentConfig`, `GetGlobalConfig`
- `lobehub.v1.identity.FavoriteService` — 6 RPCs / 6 procedures: `Add`, `List`, `Remove`, `RemoveByTarget`, `Reorder`, `Update`
- `lobehub.v1.identity.NotificationService` — 7 RPCs / 14 procedures: `Archive`, `ArchiveAll`, `List`, `MarkAllAsRead`, `MarkAsRead`, `NavigationCounts`, `UnreadCount`
- `lobehub.v1.identity.OauthAppService` — 9 RPCs / 9 procedures: `Create`, `CreateRegistrationToken`, `Delete`, `GetById`, `List`, `OpenPlatform`, `RotateSecret`, `SetEnabled`, `Update`
- `lobehub.v1.identity.OauthDeviceFlowService` — 4 RPCs / 4 procedures: `GetAuthStatus`, `InitiateDeviceCode`, `PollAuthStatus`, `RevokeAuth`
- `lobehub.v1.identity.PushTokenService` — 3 RPCs / 6 procedures: `Register`, `RegisterLiveActivity`, `Unregister`
- `lobehub.v1.identity.ResourcePermissionService` — 5 RPCs / 5 procedures: `AddCollaborators`, `GetGeneralAccess`, `ListCollaborators`, `RemoveCollaborator`, `SetGeneralAccess`
- `lobehub.v1.identity.ResourceTransferRequestService` — 6 RPCs / 6 procedures: `Accept`, `Cancel`, `Decline`, `GetPendingByResource`, `GetTransferManifest`, `ListMine`
- `lobehub.v1.identity.SystemService` — 1 RPC / 4 procedures: `Healthcheck`
- `lobehub.v1.identity.TrashService` — 5 RPCs / 5 procedures: `CountByType`, `EmptyTrash`, `List`, `Purge`, `Restore`
- `lobehub.v1.identity.UserService` — 37 RPCs / 74 procedures: `AddDismissedCards`, `AddIslandDismissals`, `ConfirmOnboardingUnderstanding`, `CreateOnboardingTasks`, `FinishOnboarding`, `GetNotificationSettings`, `GetOnboardingTaskRecommendations`, `GetOnboardingUnderstanding`, `GetOrCreateOnboardingState`, `GetSupportedUnderstandingProviders`, `GetUserActivitySummary`, `GetUserRegistrationDuration`, `GetUserSSOProviders`, `GetUserState`, `MakeUserOnboarded`, `ResetSettings`, `RetryOnboardingUnderstandingSource`, `ReviseOnboardingUnderstanding`, `SetFavoriteModel`, `SetHeteroPermissionModeDir`, `SetHeteroPlanModeDir`, `SetWorktreeModeDir`, `StartOnboardingUnderstanding`, `UpdateAvatar`, `UpdateFullName`, `UpdateGuide`, `UpdateInterests`, `UpdateNotificationSettings`, `UpdateOnboarding`, `UpdatePersonalSystemAgent`, `UpdatePreference`, `UpdateSettings`, `UpdateToolChannels`, `UpdateToolIntervention`, `UpdateUninstalledBuiltinTools`, `UpdateUsername`, `WatchOnboardingGenerationProgress` ⚡
- `lobehub.v1.identity.VaultService` — 4 RPCs / 4 procedures: `DecideCredentialRequest`, `DismissCredentialRequest`, `ListCredentialRequests`, `RequestCredential`
- `lobehub.v1.identity.WorkspaceAuditLogService` — 1 RPC / 1 procedure: `List`
- `lobehub.v1.identity.WorkspaceMemberService` — 7 RPCs / 7 procedures: `Invite`, `List`, `ListInvitations`, `Remove`, `RevokeInvitation`, `UpdateProfile`, `UpdateRole`
- `lobehub.v1.identity.WorkspaceService` — 9 RPCs / 9 procedures: `CheckSlugAvailable`, `Create`, `EnsureMarketOrganization`, `GetById`, `GetMyStatistics`, `GetSettings`, `GetStatistics`, `List`, `Update`
- `lobehub.v1.identity.WorkspaceUsageService` — 1 RPC / 1 procedure: `GetCurrentUsage`
- `lobehub.v1.identity.WorkspaceUserSettingsService` — 5 RPCs / 5 procedures: `GetPreference`, `SetHeteroPermissionModeDir`, `SetHeteroPlanModeDir`, `SetWorktreeModeDir`, `UpdatePreference`

### 3.2 `conversation`（270 procedures / 14 services / 167 unique RPCs）

- `lobehub.v1.conversation.ExporterService` — 5 RPCs / 5 procedures: `ExportData`, `ExportPdf`, `GetExportDownloadUrl`, `GetLatestExport`, `StartExport`
- `lobehub.v1.conversation.FollowUpActionService` — 1 RPC / 1 procedure: `Extract`
- `lobehub.v1.conversation.GroupService` — 23 RPCs / 23 procedures: `AcquireGroupLock`, `AddAgentsToGroup`, `BatchCreateAgentsInGroup`, `CheckAgentsBeforeRemoval`, `CreateGroup`, `CreateGroupWithMembers`, `DeleteGroup`, `DuplicateGroup`, `GetGroup`, `GetGroupAgents`, `GetGroupByForkedFromIdentifier`, `GetGroupDetail`, `GetGroupLock`, `GetGroups`, `GetTransferJobStatus`, `ListReferencedMembers`, `PublishGroupToWorkspace`, `ReleaseGroupLock`, `RemoveAgentsFromGroup`, `SetGroupVisibility`, `TransferGroup`, `UpdateAgentInGroup`, `UpdateGroup`
- `lobehub.v1.conversation.HomeService` — 6 RPCs / 12 procedures: `GetDailyBrief`, `GetSidebarAgentList`, `SearchAgents`, `UpdateAgentSessionGroupId`, `UpdatePinnedOrder`, `UpdateRecommendedAgents`
- `lobehub.v1.conversation.ImporterService` — 3 RPCs / 3 procedures: `ImportByFile`, `ImportByPost`, `ImportPgByPost`
- `lobehub.v1.conversation.MeetingService` — 13 RPCs / 13 procedures: `AppendSegments`, `AttachAudio`, `CompleteRefinement`, `Create`, `Delete`, `Detail`, `Finish`, `List`, `Pause`, `Rename`, `RenameSpeaker`, `Resume`, `SaveMinutes`
- `lobehub.v1.conversation.MessageService` — 45 RPCs / 90 procedures: `AddFilesToMessage`, `AssertToolDispatch`, `BatchMutate`, `CancelCompression`, `Count`, `CountByTopic`, `CountWords`, `CreateCompressionGroup`, `CreateMessage`, `DiagnoseTopic`, `FinalizeCompression`, `GetCompressedGroupMembers`, `GetHeatmaps`, `GetInterventionSnapshot`, `GetMessageOrigin`, `GetMessages`, `GetMessagesByCursor`, `GetReasonings`, `GetTokenHeatmaps`, `GetToolResultPayload`, `GetToolResultPayloads`, `GetTopicPreviews`, `ListAll`, `RankModels`, `RemoveMessage`, `RemoveMessageQuery`, `RemoveMessages`, `RemoveMessagesByAssistant`, `RemoveMessagesByGroup`, `RepairTopic`, `SearchByKeyword`, `SearchInTopic`, `SearchMessages`, `TopicStats`, `Update`, `UpdateMessageGroupMetadata`, `UpdateMessagePlugin`, `UpdateMessageRAG`, `UpdateMetadata`, `UpdatePluginError`, `UpdatePluginState`, `UpdateToolArguments`, `UpdateToolMessage`, `UpdateTranslate`, `UpdateTTS`
- `lobehub.v1.conversation.RecentService` — 1 RPC / 1 procedure: `GetAll`
- `lobehub.v1.conversation.SessionGroupService` — 6 RPCs / 12 procedures: `CreateSessionGroup`, `GetSessionGroup`, `PublishSessionGroupToWorkspace`, `RemoveSessionGroup`, `UpdateSessionGroup`, `UpdateSessionGroupOrder`
- `lobehub.v1.conversation.SessionService` — 2 RPCs / 4 procedures: `CreateSession`, `UpdateSession`
- `lobehub.v1.conversation.ShareService` — 3 RPCs / 3 procedures: `GetSharedAgent`, `GetSharedTopic`, `GetSharedTopicText`
- `lobehub.v1.conversation.ThreadService` — 7 RPCs / 7 procedures: `CreateThread`, `CreateThreadWithMessage`, `GetThread`, `GetThreads`, `RemoveAllThreads`, `RemoveThread`, `UpdateThread`
- `lobehub.v1.conversation.TopicCommentService` — 8 RPCs / 8 procedures: `Create`, `Delete`, `Get`, `ListReplies`, `ListThreads`, `Restore`, `Summary`, `Update`
- `lobehub.v1.conversation.TopicService` — 44 RPCs / 88 procedures: `BatchCreateTopics`, `BatchDelete`, `BatchDeleteByAgentId`, `BatchDeleteByGroupId`, `BatchDeleteBySessionId`, `BatchMoveTopics`, `BranchTopicAtMessage`, `CancelRateLimitContinuation`, `ClaimLocalWorktreeCleanups`, `CloneTopic`, `CountTopics`, `CreateTopic`, `DisableSharing`, `DiscardOwnedWorktree`, `EnableSharing`, `ForkTopic`, `GetHeteroSessionImportStatus`, `GetMaxTaskDuration`, `GetShareInfo`, `GetTopicContext`, `GetTopicDetail`, `GetTopics`, `GetTopicTranscript`, `GetTopicTranscriptOperation`, `HasTopicFiles`, `HasTopics`, `ImportHeteroSessions`, `ImportTopic`, `IssueWorktreeReceipt`, `KeepOwnedWorktree`, `MarkTopicRead`, `QueryTopics`, `RankTopics`, `RecentTopics`, `RemoveAllTopics`, `RemoveTopic`, `ReportOwnedWorktreeCleanup`, `RestoreOwnedWorktree`, `SearchTopics`, `SettleRunningOperation`, `UpdateShareVisibility`, `UpdateTopic`, `UpdateTopicMetadata`, `UpdateTopicModel`

### 3.3 `model`（96 procedures / 18 services / 67 unique RPCs）

- `lobehub.v1.model.AiChatService` — 5 RPCs / 10 procedures: `ArchiveToolResult`, `Decide`, `OutputJSON`, `ResolveConversationMode`, `SendMessageInServer`
- `lobehub.v1.model.AiModelService` — 13 RPCs / 26 procedures: `BatchToggleAiModels`, `BatchUpdateAiModels`, `ClearModelsByProvider`, `ClearRemoteModels`, `CreateAiModel`, `GetAiModelById`, `GetAiModelReasoningConfig`, `GetAiProviderModelList`, `RemoveAiModel`, `ToggleModelEnabled`, `UpdateAiModel`, `UpdateAiModelOrder`, `UpdateAiModelReasoningConfig`
- `lobehub.v1.model.AiProviderService` — 11 RPCs / 22 procedures: `CheckProviderConnectivity`, `CreateAiProvider`, `GetAiProviderById`, `GetAiProviderList`, `GetAiProviderRuntimeState`, `GetProviderBindingRuntime`, `RemoveAiProvider`, `ToggleProviderEnabled`, `UpdateAiProvider`, `UpdateAiProviderConfig`, `UpdateAiProviderOrder`
- `lobehub.v1.model.AsrService` — 1 RPC / 1 procedure: `Transcribe`
- `lobehub.v1.model.ComfyuiService` — 3 RPCs / 3 procedures: `CreateImage`, `GetAuthHeaders`, `GetModels`
- `lobehub.v1.model.GenerationBatchService` — 3 RPCs / 3 procedures: `DeleteGenerationBatch`, `GetGenerationBatches`, `ListRecentBatches`
- `lobehub.v1.model.GenerationService` — 2 RPCs / 2 procedures: `DeleteGeneration`, `GetGenerationStatus`
- `lobehub.v1.model.GenerationTopicService` — 6 RPCs / 6 procedures: `CreateTopic`, `DeleteTopic`, `GetAllGenerationTopics`, `SetTopicVisibility`, `UpdateTopic`, `UpdateTopicCover`
- `lobehub.v1.model.ImageJobService` — 1 RPC / 1 procedure: `CreateImage`
- `lobehub.v1.model.ImageService` — 1 RPC / 1 procedure: `CreateImage`
- `lobehub.v1.model.LlmGenerationTracingService` — 1 RPC / 1 procedure: `RecordFeedback`
- `lobehub.v1.model.MetricService` — 8 RPCs / 8 procedures: `AddPoint`, `DeleteSeries`, `GetSeries`, `ListPoints`, `ListSeries`, `ListSeriesWithPoints`, `UpdateSeries`, `UpsertSeries`
- `lobehub.v1.model.MusicJobService` — 1 RPC / 1 procedure: `CreateMusic`
- `lobehub.v1.model.MusicService` — 1 RPC / 1 procedure: `CreateMusic`
- `lobehub.v1.model.TtsService` — 1 RPC / 1 procedure: `Synthesize`
- `lobehub.v1.model.UsageService` — 5 RPCs / 5 procedures: `FindAndGroupByDateRange`, `FindAndGroupByDay`, `FindByMonth`, `GetAgentProfileStats`, `GetAgentUsageStats`
- `lobehub.v1.model.VideoJobService` — 1 RPC / 1 procedure: `CreateVideo`
- `lobehub.v1.model.VideoService` — 3 RPCs / 3 procedures: `CreateVideo`, `GetModelLatencies`, `GetVideoFreeQuota`

### 3.4 `knowledge`（250 procedures / 17 services / 175 unique RPCs）

- `lobehub.v1.knowledge.ChunkService` — 7 RPCs / 14 procedures: `CreateEmbeddingChunksTask`, `CreateParseFileTask`, `GetChunksByFileId`, `GetFileContents`, `RetryParseFileTask`, `SemanticSearch`, `SemanticSearchForChat`
- `lobehub.v1.knowledge.DataExportJobService` — 1 RPC / 1 procedure: `Run`
- `lobehub.v1.knowledge.DocumentCommentService` — 8 RPCs / 8 procedures: `Create`, `Delete`, `Get`, `ListAnchors`, `ListReplies`, `ListThreads`, `Summary`, `Update`
- `lobehub.v1.knowledge.DocumentLikeService` — 3 RPCs / 3 procedures: `Like`, `Summary`, `Unlike`
- `lobehub.v1.knowledge.DocumentService` — 22 RPCs / 44 procedures: `AcquireDocumentLock`, `CompareDocumentHistoryItems`, `CopyDocumentToWorkspace`, `CreateDocument`, `CreateDocuments`, `DeleteDocument`, `DeleteDocuments`, `GetDocumentById`, `GetDocumentHistoryItem`, `GetDocumentLock`, `GetFolderBreadcrumb`, `ListDocumentHistory`, `ParseDocument`, `ParseFileContent`, `PublishDocumentToWorkspace`, `QueryDocuments`, `ReleaseDocumentLock`, `SaveDocumentHistory`, `SetDocumentVisibility`, `SnapshotPageVersion`, `TransferDocument`, `UpdateDocument`
- `lobehub.v1.knowledge.ExpertiseService` — 31 RPCs / 31 procedures: `CommitDistilledRules`, `CountHistory`, `CreateDomain`, `CreateRule`, `CreateRuleGroup`, `DeleteDomain`, `DismissInsight`, `DistillRules`, `DraftDomain`, `DraftRule`, `DraftRuleGroup`, `GetDomain`, `GetLesson`, `IngestHistory`, `JudgeRuleDirections`, `ListByAgent`, `ListHistoryTopics`, `ListLessons`, `ListRules`, `MergeRules`, `MoveRule`, `ReorderRule`, `RestoreLesson`, `RetireLesson`, `ReviseLesson`, `RuleRevisions`, `RuleSources`, `SetHitDecision`, `TeachLesson`, `UpdateRule`, `UpdateRuleGroup`
- `lobehub.v1.knowledge.FileJobService` — 2 RPCs / 2 procedures: `EmbeddingChunks`, `ParseFileToChunks`
- `lobehub.v1.knowledge.FileService` — 25 RPCs / 50 procedures: `CheckFileHash`, `CopyEntityToWorkspace`, `CreateFile`, `DeleteKnowledgeItemsByQuery`, `FindById`, `GetFileItemById`, `GetFiles`, `GetKnowledgeItems`, `GetKnowledgeItemStatusesByIds`, `GetReadableUrl`, `HomeItems`, `ListOrphanedFiles`, `PublishFileToWorkspace`, `RecentFiles`, `RecentPages`, `RehostImage`, `RemoveFile`, `RemoveFileAsyncTask`, `RemoveFiles`, `RemoveOrphanedFiles`, `RemoveUnreferencedFile`, `ResolveKnowledgeItemIds`, `SetFileVisibility`, `TransferEntity`, `UpdateFile`
- `lobehub.v1.knowledge.FileShareService` — 3 RPCs / 3 procedures: `GetSharedFile`, `GetShareSettings`, `UpdateShareSettings`
- `lobehub.v1.knowledge.KnowledgeBaseService` — 15 RPCs / 30 procedures: `AddFilesToKnowledgeBase`, `CopyKnowledgeBaseToWorkspace`, `CreateKnowledgeBase`, `GetAgentSpaces`, `GetKnowledgeBaseById`, `GetKnowledgeBases`, `PublishKnowledgeBaseToWorkspace`, `RemoveAllKnowledgeBases`, `RemoveFilesFromKnowledgeBase`, `RemoveKnowledgeBase`, `ReorderKnowledgeItems`, `RepairKnowledgeTree`, `SetKnowledgeBaseVisibility`, `TransferKnowledgeBase`, `UpdateKnowledgeBase`
- `lobehub.v1.knowledge.KnowledgeService` — 2 RPCs / 2 procedures: `GetKnowledgeItems`, `GetKnowledgeTreeHealth`
- `lobehub.v1.knowledge.PageShareService` — 3 RPCs / 3 procedures: `GetSharedDocument`, `GetShareSettings`, `UpdateShareSettings`
- `lobehub.v1.knowledge.PersonalityService` — 5 RPCs / 5 procedures: `Delete`, `GetHistoryDetail`, `GetProfile`, `ListHistory`, `Rollback`
- `lobehub.v1.knowledge.SearchService` — 2 RPCs / 2 procedures: `Query`, `Recall`
- `lobehub.v1.knowledge.UploadService` — 6 RPCs / 12 procedures: `AbortS3MultipartUpload`, `AbortS3Upload`, `CompleteS3MultipartUpload`, `CreateS3MultipartUpload`, `CreateS3MultipartUploadPartUrl`, `CreateS3PreSignedUrl`
- `lobehub.v1.knowledge.UserMemoriesService` — 18 RPCs / 18 procedures: `GetMemoryDetail`, `QueryActivities`, `QueryIdentities`, `QueryIdentitiesForInjection`, `QueryIdentityRoles`, `QueryMemories`, `QueryTags`, `QueryTaxonomyOptions`, `ReEmbedMemories`, `RetrieveMemoryForTopic`, `SearchMemory`, `ToolAddActivityMemory`, `ToolAddContextMemory`, `ToolAddIdentityMemory`, `ToolAddPreferenceMemory`, `ToolRemoveIdentityMemory`, `ToolSearchMemory`, `ToolUpdateIdentityMemory`
- `lobehub.v1.knowledge.UserMemoryService` — 22 RPCs / 22 procedures: `CreateIdentity`, `DeleteActivity`, `DeleteAll`, `DeleteContext`, `DeleteIdentity`, `DeletePersona`, `DeletePreference`, `GetActivities`, `GetContexts`, `GetContextStories`, `GetContextStory`, `GetIdentities`, `GetMemoryExtractionTask`, `GetPersona`, `GetPreferences`, `ListPersonaVersions`, `RequestMemoryFromChatTopic`, `RestorePersonaVersion`, `UpdateActivity`, `UpdateContext`, `UpdateIdentity`, `UpdatePreference`

### 3.5 `agent`（488 procedures / 19 services / 322 unique RPCs）

- `lobehub.v1.agent.AgentAccountService` — 23 RPCs / 23 procedures: `Create`, `EmailGet`, `EmailList`, `EmailMarkAllRead`, `EmailMarkRead`, `EmailSearch`, `EmailSend`, `EmailThread`, `EmailUnreadCount`, `Get`, `InboxGet`, `InboxList`, `InboxMarkAllRead`, `InboxMarkRead`, `InboxSearch`, `InboxSend`, `InboxThread`, `InboxUnreadCount`, `List`, `Provision`, `Revoke`, `SetCredential`, `Update`
- `lobehub.v1.agent.AgentAvailabilityService` — 1 RPC / 1 procedure: `GetAvailability`
- `lobehub.v1.agent.AgentDocumentService` — 46 RPCs / 92 procedures: `AssociateDocument`, `CloneDocuments`, `ConvertDocumentToSkill`, `CopyDocument`, `CopyDocumentByPath`, `CreateDocument`, `CreateFolder`, `CreateForTopic`, `CreateSkillByPath`, `DeleteAllDocuments`, `DeleteDocument`, `DeleteDocumentByPath`, `DeleteDocumentPermanentlyByPath`, `DeleteSkillByPath`, `GenerateSkillMeta`, `GetContext`, `GetContextDocuments`, `GetDocument`, `GetDocuments`, `GetDocumentsMap`, `GetOrCreateChatTopic`, `GetReaderDocument`, `GetSkill`, `GetTemplates`, `HasDocuments`, `ImportFile`, `InitializeFromTemplate`, `ListDocuments`, `ListDocumentsByPath`, `ListRevokedDocumentReads`, `ListTrashDocumentsByPath`, `MkdirDocumentByPath`, `ModifyNodes`, `MoveDocuments`, `ReadDocument`, `ReadDocumentByPath`, `RemoveDocument`, `RenameDocument`, `RenameDocumentByPath`, `ReplaceDocumentContent`, `RestoreDocumentFromTrashByPath`, `StatDocumentByPath`, `UpdateLoadRule`, `UpdateSkillByPath`, `UpsertDocument`, `WriteDocumentByPath`
- `lobehub.v1.agent.AgentEvalExternalService` — 13 RPCs / 13 procedures: `DatasetGet`, `MessagesList`, `ReportResult`, `ReportResultsBatch`, `RunClaim`, `RunCreate`, `RunExecuteCase`, `RunGet`, `RunSetStatus`, `RunTopicReportResult`, `RunTopicsList`, `TestCasesCount`, `ThreadsList`
- `lobehub.v1.agent.AgentEvalService` — 56 RPCs / 56 procedures: `AbortRun`, `BatchCreateTestCases`, `BatchResumeRunCases`, `CheckProviders`, `CreateBenchmark`, `CreateDataset`, `CreateEnvironment`, `CreateEvalConnector`, `CreateExperiment`, `CreateRun`, `CreateTestCase`, `DeleteBenchmark`, `DeleteDataset`, `DeleteEnvironment`, `DeleteExperiment`, `DeleteRun`, `DeleteTestCase`, `DraftTestCaseFromTopic`, `GetBenchmark`, `GetDataset`, `GetDatasetConnectorBindings`, `GetEnvironment`, `GetEvalConnector`, `GetExperiment`, `GetResumableCases`, `GetRunDetails`, `GetRunProgress`, `GetRunResults`, `GetTestCase`, `ImportDataset`, `ImportDatasetPackage`, `ListBenchmarks`, `ListDatasets`, `ListEnvironments`, `ListEvalConnectors`, `ListExperiments`, `ListRuns`, `ListTestCases`, `ParseDatasetFile`, `RejudgeRun`, `RerunRunUnverified`, `ResumeRunCase`, `RetryRunCase`, `RetryRunErrors`, `StartRun`, `TestEvalConnector`, `UpdateBenchmark`, `UpdateDataset`, `UpdateDatasetConnectorBindings`, `UpdateEnvironment`, `UpdateEvalConnector`, `UpdateExperiment`, `UpdateRun`, `UpdateRunMetrics`, `UpdateRunStatus`, `UpdateTestCase`
- `lobehub.v1.agent.AgentLabelService` — 6 RPCs / 6 procedures: `CreateLabel`, `GetLabels`, `RemoveLabel`, `SetAgentLabels`, `ToggleAgentLabel`, `UpdateLabel`
- `lobehub.v1.agent.AgentNotifyService` — 1 RPC / 1 procedure: `Notify`
- `lobehub.v1.agent.AgentQuotaService` — 23 RPCs / 23 procedures: `BindAccount`, `CreateAccount`, `DeleteAccount`, `GetDeviceAccount`, `GetLatestReadings`, `GetWindows`, `IngestSnapshot`, `ListAccounts`, `ListActiveRuns`, `ListBindings`, `ListSnapshots`, `ListUsageTurns`, `RecordUsage`, `RefreshCodexQuota`, `RefreshKimiCodeQuota`, `ResolveAccountLoads`, `ResolveAgentAvailability`, `SelectAccountForAgent`, `SetDeviceAccount`, `SwitchAccount`, `SyncDeviceLogins`, `UnbindAccount`, `UpdateAccount`
- `lobehub.v1.agent.AgentRunBoardService` — 1 RPC / 1 procedure: `Get`
- `lobehub.v1.agent.AgentService` — 41 RPCs / 82 procedures: `AcquireAgentLock`, `AddPlatformAgent`, `CheckByMarketIdentifier`, `CountAgents`, `CreateAgent`, `CreateAgentFiles`, `CreateAgentKnowledgeBase`, `CreateAgentOnly`, `DeleteAgentFile`, `DeleteAgentKnowledgeBase`, `DuplicateAgent`, `GetAgentByForkedFromIdentifier`, `GetAgentByMarketIdentifier`, `GetAgentConfig`, `GetAgentConfigById`, `GetAgentDeleteImpact`, `GetAgentLock`, `GetBuiltinAgent`, `GetGroupMembershipImpact`, `GetKnowledgeBasesAndFiles`, `GetPluginAgentModes`, `GetTransferJobStatus`, `ListPlatformAgents`, `PrioritizeTransferTopic`, `PublishAgentToWorkspace`, `QueryAgents`, `RankAgents`, `ReleaseAgentLock`, `RemoveAgent`, `ResolveAgentIdBySlug`, `ResolveAgentRoute`, `SetAgentVisibility`, `SetPluginMode`, `ToggleFile`, `ToggleKnowledgeBase`, `TransferAgent`, `TransferAgents`, `UpdateAgentConfig`, `UpdateAgentExecutionTarget`, `UpdateAgentPinned`, `UpdateAgentSlug`
- `lobehub.v1.agent.AgentSignalService` — 4 RPCs / 4 procedures: `EmitSourceEvent`, `ListReceipts`, `RollbackReceipt`, `TriggerSourceEvent`
- `lobehub.v1.agent.AgentSkillRegistryService` — 4 RPCs / 4 procedures: `CreateSkill`, `GetSkill`, `ListSkills`, `UpdateSkill`
- `lobehub.v1.agent.AgentSkillsService` — 27 RPCs / 54 procedures: `ApplyGitHubUpdate`, `CheckGitHubUpdates`, `Create`, `Delete`, `DeleteAgentOwned`, `DiscoverGitHubSkills`, `EnsureFromMarket`, `GetAgentOwned`, `GetById`, `GetByIdentifier`, `GetByIdWithZipUrl`, `GetByName`, `ImportFromGitHub`, `ImportFromMarket`, `ImportFromUrl`, `ImportFromZip`, `ImportGitHubSkills`, `List`, `ListAgentOwned`, `ListAllAgentOwned`, `ListResources`, `LocateAgentOwned`, `PromoteAgentOwned`, `ReadResource`, `Search`, `TrackLegacyGitHubSkill`, `Update`
- `lobehub.v1.agent.AgentSteerQueueService` — 3 RPCs / 3 procedures: `Append`, `List`, `Remove`
- `lobehub.v1.agent.AgentTraceService` — 4 RPCs / 4 procedures: `GetGoalTrajectoryUrl`, `GetSnapshotUrl`, `ListGoalTraces`, `ListOperations`
- `lobehub.v1.agent.AiAgentService` — 52 RPCs / 104 procedures: `BeginLocalHeteroRunFee`, `BeginServerDefaultHeterogeneousOperation`, `CancelServerDefaultHeterogeneousOperation`, `CancelWorktreeTurn`, `CreateClientGroupAgentTaskThread`, `CreateClientTaskThread`, `DescribeServerDefaultHeterogeneousModel`, `ExecAgent`, `ExecAgents`, `ExecGroupAgent`, `ExecSubAgentTask`, `FinishLocalHeteroRunFee`, `FinishServerDefaultHeterogeneousOperation`, `GetAgentInterventionReview`, `GetAgentInterventionReviewBySource`, `GetHeteroInterventionReview`, `GetOperationStatus`, `GetOperationStreamHistory`, `GetPendingInterventions`, `GetServerDefaultHeterogeneousCapability`, `GetSubAgentTaskStatus`, `HeteroFinish`, `HeteroIngest`, `HeteroToolExec`, `HeteroToolSearch`, `InterruptTask`, `IssueGatewayUserToken`, `ListClientLlmWaits`, `ProcessHumanIntervention`, `RefreshGatewayToken`, `RefreshHeteroOperationToken`, `ReleaseSubAgentLlmRelay`, `ReportHeteroControlResult`, `ReportHeteroRunAccount`, `ResolveAgentIntervention`, `ResolveAgentInterventionBySource`, `ResolveHeteroIntervention`, `ResumeClientLlmWait`, `RetryWorktreeTurn`, `ReturnHeteroSteer`, `ScheduleAgentRun`, `SetHeteroCollaborationMode`, `SetHeteroPermissionMode`, `SetQueuedMessages`, `StartExecution`, `StopHeteroBackgroundTask`, `StopPendingApproval`, `SubmitHeteroIntervention`, `SubmitWorktreeTurn`, `UpdateClientTaskThreadStatus`, `WaitHeteroSteer`, `WaitInterventionResponse`
- `lobehub.v1.agent.RagEvalJobService` — 1 RPC / 1 procedure: `RunRecordEvaluation`
- `lobehub.v1.agent.RagEvalService` — 14 RPCs / 14 procedures: `CheckEvaluationStatus`, `CreateDataset`, `CreateDatasetRecords`, `CreateEvaluation`, `GetDatasetRecords`, `GetDatasets`, `GetEvaluationList`, `ImportDatasetRecords`, `RemoveDataset`, `RemoveDatasetRecords`, `RemoveEvaluation`, `StartEvaluationTask`, `UpdateDataset`, `UpdateDatasetRecords`
- `lobehub.v1.agent.UserSkillService` — 2 RPCs / 2 procedures: `Get`, `GetVersion`

### 3.6 `workspace`（577 procedures / 26 services / 440 unique RPCs）

- `lobehub.v1.workspace.A2uiService` — 2 RPCs / 2 procedures: `ReadCardDocs`, `RenderUI`
- `lobehub.v1.workspace.AcceptanceCommentService` — 7 RPCs / 7 procedures: `AnswerAccessRequest`, `Create`, `Delete`, `List`, `React`, `RequestAccess`, `SetResolved`
- `lobehub.v1.workspace.AcceptanceService` — 39 RPCs / 39 procedures: `Accept`, `AddGroupFeedback`, `AdjudicateProposal`, `AttachRun`, `CompleteFlow`, `DeleteFlow`, `Ensure`, `GetBundle`, `GetBySubject`, `GetOriginConversation`, `LinkPullRequest`, `List`, `ListPage`, `ListStatusesBySubjects`, `MarkRepairing`, `Merge`, `PredictReviews`, `PublishFlow`, `PurgePreview`, `RecordFlowStep`, `RegroupChecks`, `Reject`, `Remove`, `RemoveBatch`, `Rename`, `RequestRepair`, `ReviewChecks`, `ReviewFlowStep`, `SaveChecklist`, `SaveGoal`, `SendToOriginAgent`, `SetPreviewUrl`, `SetProject`, `SetProjectBatch`, `SetVisibility`, `StartFlow`, `UnlinkPullRequest`, `UpdateStatus`, `UpdateStatusBatch`
- `lobehub.v1.workspace.ArtboardService` — 31 RPCs / 31 procedures: `AddComment`, `AskQuestion`, `ChooseBoard`, `CountUndeliveredComments`, `Create`, `Delete`, `DeliverComments`, `Finalize`, `Get`, `GetByTask`, `GetPublish`, `GetRevision`, `List`, `ListByProject`, `ListComments`, `ListFiles`, `ListRecent`, `PrepareFileUploads`, `Publish`, `Read`, `ReadFile`, `ReopenComment`, `ReplyAsAgent`, `ReplyComment`, `ResolveComment`, `SubmitRound`, `SubmitRounds`, `TakeComments`, `Unpublish`, `Update`, `WriteFiles`
- `lobehub.v1.workspace.ArtifactShareService` — 1 RPC / 1 procedure: `GetShared`
- `lobehub.v1.workspace.BriefService` — 10 RPCs / 20 procedures: `Create`, `Delete`, `Find`, `FindByTaskId`, `List`, `ListNewsByDay`, `ListUnresolved`, `MarkRead`, `Resolve`, `ResolveManyAsRead`
- `lobehub.v1.workspace.CanvasService` — 9 RPCs / 9 procedures: `Delete`, `GetProject`, `GetPublishContext`, `GetVersion`, `ListStorage`, `ListVersions`, `Publish`, `RunAgentTool`, `Save`
- `lobehub.v1.workspace.ChangelogService` — 2 RPCs / 2 procedures: `GetIndex`, `GetPostById`
- `lobehub.v1.workspace.DashboardService` — 12 RPCs / 12 procedures: `AddItem`, `Create`, `Delete`, `Detail`, `List`, `ListByProject`, `RemoveItems`, `Restore`, `RunAgentTool`, `Trash`, `Update`, `UpdateItemLayouts`
- `lobehub.v1.workspace.EnvironmentService` — 7 RPCs / 7 procedures: `CreateEnvironment`, `ListEnvironments`, `ListGithubBranches`, `ListGithubRepositories`, `RemoveEnvironment`, `SetEnvironmentVisibility`, `UpdateEnvironment`
- `lobehub.v1.workspace.GoalService` — 67 RPCs / 134 procedures: `AddEdge`, `AddMark`, `AddMarkOperation`, `AddNode`, `Advance`, `AnswerClarifications`, `Archive`, `BindOperationTopic`, `BindSubscription`, `BindTopic`, `Close`, `CopyGoalToWorkspace`, `Create`, `CreateConversationGoal`, `Decide`, `Delete`, `DisableSubscription`, `EnableSubscription`, `Events`, `EventsOperation`, `Graph`, `GraphOperation`, `JudgeMarkOperation`, `List`, `ListSubscriptions`, `Marks`, `MarksOperation`, `MetricState`, `MetricStateOperation`, `Objective`, `ObjectiveOperation`, `Pause`, `PendingClarifications`, `PendingForIsland`, `PlanContext`, `PlanContextOperation`, `RebindSubscription`, `RecordEvaluation`, `RecordEvaluationOperation`, `RecordObservation`, `RemoveEdge`, `RemoveMetricCriteria`, `Restart`, `Resume`, `RetireMark`, `RetireNodes`, `SetAcceptanceCriteria`, `SetAgent`, `SetBudget`, `SetMetricCriteria`, `SetModel`, `SetObjective`, `SetTaskAgent`, `SetTaskModel`, `SetVisibility`, `Start`, `StartOperation`, `SubmitOperationPlan`, `SubmitOperationReport`, `SubmitPlan`, `SubmitReport`, `Supervision`, `Tick`, `UpdateRequirement`, `UpdateSubscription`, `UpdateTitle`, `Wake`
- `lobehub.v1.workspace.GoalShareService` — 5 RPCs / 5 procedures: `Disable`, `Enable`, `GetInfo`, `GetSharedGoal`, `SetVisibility`
- `lobehub.v1.workspace.LinearJobService` — 1 RPC / 1 procedure: `RunSync`
- `lobehub.v1.workspace.LinearService` — 14 RPCs / 14 procedures: `CancelSync`, `CountIssues`, `CreateSyncRule`, `DeleteSyncRule`, `Disconnect`, `GetConfig`, `ListConnections`, `ListIssues`, `ListProjects`, `ListSyncJobs`, `ListSyncRules`, `ListTeams`, `StartImport`, `StartRuleSync`
- `lobehub.v1.workspace.LiveSurfaceService` — 8 RPCs / 8 procedures: `Create`, `Delete`, `Get`, `List`, `ListRuns`, `Refresh`, `RepairScript`, `ResolveRunData`
- `lobehub.v1.workspace.NotebookService` — 6 RPCs / 6 procedures: `AssociateDocument`, `CreateDocument`, `DeleteDocument`, `GetDocument`, `ListDocuments`, `UpdateDocument`
- `lobehub.v1.workspace.ProjectReviewService` — 9 RPCs / 9 procedures: `CreateSite`, `DeleteSite`, `ListMembers`, `ListSites`, `ListTransferCandidates`, `RemoveMember`, `SetMemberRole`, `TransferProject`, `UpdateSite`
- `lobehub.v1.workspace.ProjectService` — 24 RPCs / 24 procedures: `AcceptCompletion`, `AddAgent`, `AddKnowledgeBase`, `AddWork`, `Create`, `Delete`, `Detail`, `Find`, `List`, `ListCompletionReviews`, `ListOverviews`, `Move`, `MoveTask`, `RejectCompletion`, `RemoveAgent`, `RemoveKnowledgeBase`, `RemoveWork`, `Reopen`, `ReplaceCoordinator`, `RequestCompletion`, `Update`, `UpdateAgent`, `UpdateKnowledgeBase`, `UpdateStatus`
- `lobehub.v1.workspace.ProjectWorkingDirectoryService` — 20 RPCs / 20 procedures: `AssociateTopic`, `AttachEnvironment`, `AttachRepository`, `Bind`, `CreateProjectTopic`, `DetachEnvironment`, `ExecutionOrder`, `GetEnvironment`, `List`, `ListEnvironments`, `ListProjectTopics`, `ListTopics`, `MoveTopic`, `Relocate`, `Remove`, `ReorderExecutionEnvironments`, `Resolve`, `SaveEnvironment`, `StartTopic`, `UpdateEnvironment`
- `lobehub.v1.workspace.ScmService` — 8 RPCs / 8 procedures: `ConnectInstallation`, `GetConfig`, `GetIdentity`, `HasWakeTarget`, `ListChangeRequests`, `ListInstallations`, `ListRepositories`, `SetChangeRequestAutoFix`
- `lobehub.v1.workspace.TaskLabelService` — 8 RPCs / 8 procedures: `AddToTask`, `ChangeForTask`, `Create`, `Delete`, `List`, `RemoveFromTask`, `SetForTask`, `Update`
- `lobehub.v1.workspace.TaskService` — 57 RPCs / 114 procedures: `AcquireTaskLock`, `AddComment`, `AddDependency`, `AnalyzeIntent`, `Archive`, `BatchArchive`, `BatchDelete`, `BatchRestoreDeleted`, `BatchRevert`, `BatchUpdate`, `BatchUpdateStatus`, `CancelTopic`, `CheckChannelDelivery`, `ClearAll`, `CopyTaskToWorkspace`, `Create`, `Delete`, `DeleteComment`, `DeleteTopic`, `Detail`, `Find`, `GetCheckpoint`, `GetDependencies`, `GetPinnedDocuments`, `GetReview`, `GetSubtasks`, `GetTaskLock`, `GetTaskTree`, `GetTopics`, `GetVerifyConfig`, `GroupList`, `Heartbeat`, `List`, `MoveTreeToProject`, `PinDocument`, `PreviewSubtaskLayers`, `ReleaseTaskLock`, `RemoveDependency`, `ReorderSubtasks`, `Run`, `RunReadySubtasks`, `RunReview`, `SkipRun`, `SynthesizeInstruction`, `TransferTask`, `UnpinDocument`, `Update`, `UpdateCheckpoint`, `UpdateComment`, `UpdateConfig`, `UpdateReview`, `UpdateStatus`, `UpdateStatusCascade`, `UpdateVerifyConfig`, `UpdateVisibility`, `Usage`, `Watchdog`
- `lobehub.v1.workspace.TaskTemplateService` — 3 RPCs / 6 procedures: `Dismiss`, `ListDailyRecommend`, `RecordCreated`
- `lobehub.v1.workspace.VerifyService` — 49 RPCs / 49 procedures: `ConfirmPlan`, `CreateCriteria`, `CreateCriterion`, `CreateRubric`, `CreateRun`, `DeleteCriterion`, `DeleteEvidence`, `DeleteResult`, `DeleteRubric`, `DeleteRun`, `DisputeCheck`, `ExecuteVerify`, `ForkRubricCriteria`, `GenerateCriteria`, `GenerateDraftPlan`, `GenerateGoalCriteria`, `GenerateGoalPlan`, `GetCriteria`, `GetCriterionResults`, `GetReport`, `GetReportBundle`, `GetRubric`, `GetRubricCriteria`, `GetRun`, `GetRunAcceptanceRound`, `GetSkillBundle`, `GetVerifierThread`, `GetVerifierTracing`, `GetVerifyState`, `IngestResult`, `ListCriteria`, `ListEvidence`, `ListReportSummaries`, `ListResults`, `ListResultsByRun`, `ListRubrics`, `ListRuns`, `RegenerateReport`, `SetRubricCriteria`, `SetRunVisibility`, `SkipPlan`, `SubmitCheckEvidence`, `SubmitDecision`, `UpdateCriterion`, `UpdateDraftItems`, `UpdateRubric`, `UpdateRun`, `UploadEvidence`, `UpsertReport`
- `lobehub.v1.workspace.WidgetService` — 20 RPCs / 20 procedures: `Create`, `Delete`, `Detail`, `DryRun`, `GetPreviewRun`, `GetRun`, `GetVersion`, `GrantDryRunAccess`, `List`, `ListByProject`, `ListRuns`, `ListVersions`, `Publish`, `Restore`, `Rollback`, `Run`, `SaveDraft`, `SetSchedule`, `Trash`, `Update`
- `lobehub.v1.workspace.WorkService` — 21 RPCs / 21 procedures: `CreateAgentWork`, `DeleteAgentWork`, `DeleteTaskWork`, `DeleteWork`, `HandleSkillToolResult`, `LinkPushedPullRequests`, `LinkTopicPullRequest`, `ListByConversation`, `ListByRootOperation`, `ListByRootOperations`, `ListByWorkspace`, `ListTopicPullRequests`, `ListTopicsPullRequests`, `ListVersions`, `LookupPullRequest`, `RegisterCanvas`, `RegisterDocument`, `RegisterShellWorksForRun`, `RegisterTask`, `SetTopicPullRequestDismissed`, `UpdateAgentWork`

### 3.7 `integration`（636 procedures / 19 services / 413 unique RPCs）

- `lobehub.v1.integration.AgentBotProviderService` — 20 RPCs / 20 procedures: `ConnectBot`, `Create`, `CreateOwnerBindingCode`, `Delete`, `ExportByAgentId`, `FeishuFetchOwnerId`, `FeishuRegisterBegin`, `FeishuRegisterPoll`, `GetByAgentId`, `GetRuntimeStatus`, `LineFetchBotInfo`, `List`, `ListPlatforms`, `RefreshRuntimeStatus`, `RefreshRuntimeStatusesByAgent`, `TestConnection`, `Update`, `WakeBot`, `WechatGetQrCode`, `WechatPollQrStatus`
- `lobehub.v1.integration.AgentBotWakeService` — 3 RPCs / 3 procedures: `GetWakeSummary`, `LabelWakeDecision`, `ListWakeDecisions`
- `lobehub.v1.integration.AgentInboxService` — 1 RPC / 1 procedure: `Overview`
- `lobehub.v1.integration.BotMessageService` — 19 RPCs / 19 procedures: `CreatePoll`, `CreateThread`, `DeleteMessage`, `EditMessage`, `GetChannelInfo`, `GetMemberInfo`, `GetReactions`, `ListChannels`, `ListPins`, `ListThreads`, `PinMessage`, `ReactToMessage`, `ReadDocument`, `ReadMessages`, `ReplyToThread`, `SearchMessages`, `SendDirectMessage`, `SendMessage`, `UnpinMessage`
- `lobehub.v1.integration.ComposioService` — 9 RPCs / 15 procedures: `CreateConnection`, `DeleteConnection`, `ExecuteAction`, `GetActions`, `GetComposioPlugins`, `GetConnection`, `ListActions`, `RemoveComposioPlugin`, `UpdateComposioPlugin`
- `lobehub.v1.integration.ConnectorService` — 41 RPCs / 41 procedures: `BindAgent`, `CallTool`, `CompleteLegacyPluginMigration`, `CopyToAgent`, `Create`, `Delete`, `DeleteLink`, `FeishuCliAppBegin`, `FeishuCliAppPoll`, `FeishuCliDisconnect`, `FeishuCliStatus`, `FeishuCliUserBegin`, `FeishuCliUserPoll`, `GetDeviceMcpManifest`, `GetForEdit`, `GetForRun`, `GetLocalCallToken`, `GetManagePolicy`, `GetRedirectUri`, `List`, `ListAgentBound`, `ListByAgent`, `ListForRun`, `MigrateLegacyPlugin`, `MountToAgent`, `OauthResult`, `ReadUiResource`, `RenameLink`, `ResetPermissions`, `ResolveForRun`, `StartOAuth`, `SyncBuiltinTool`, `SyncPluginTools`, `SyncTools`, `SyncToolsFromClient`, `SyncToolsFromClientById`, `UnbindAgent`, `UnmountFromAgent`, `Update`, `UpdateManagePolicy`, `UpdateToolPermission`
- `lobehub.v1.integration.DeviceMetricService` — 1 RPC / 1 procedure: `GetSeries`
- `lobehub.v1.integration.DeviceService` — 93 RPCs / 186 procedures: `AddGitWorktree`, `AddWorkspaceDeviceWorkingDir`, `BrowseDirectory`, `CheckAppUpdate`, `CheckCapability`, `CheckCliUpdate`, `CheckoutGitBranch`, `CloseTerminal`, `CopyAssetForPublish`, `CopyProjectFiles`, `CountRunningTopicsInDirectory`, `CreateDirectory`, `CreateProjectDirectory`, `CreateProjectFile`, `CreateTerminalSession`, `CreateTunnel`, `DeleteGitBranch`, `DrainWorktreeCleanups`, `GetAgentDeviceBindings`, `GetAgentProfile`, `GetAgentRunRuntimes`, `GetAntigravityQuota`, `GetAppUpdateState`, `GetClaudeCodeQuota`, `GetCliUpdateState`, `GetDeviceActivity`, `GetDeviceSystemInfo`, `GetFixedAgentBindings`, `GetGitBranchDiff`, `GetGitWorkingTreeFiles`, `GetGitWorkingTreePatches`, `GetLocalFilePreview`, `GetProjectFileIndex`, `GetRunningSummary`, `GetShellCommandStatus`, `GitAheadBehind`, `GitBranch`, `GitLinkedPullRequest`, `GitPullRequestActivity`, `GitPullRequestDetail`, `GitPullRequestMergeContext`, `GitWorkingTreeStatus`, `GrantDeviceExec`, `InstallAppUpdate`, `KillShellCommand`, `ListClaudeCodeMemory`, `ListDeviceExecGrants`, `ListDevices`, `ListGitBranches`, `ListGitRemoteBranches`, `ListGitWorktrees`, `ListHeterogeneousAgentModels`, `ListListeningPorts`, `ListManagedDeviceExecGrants`, `ListProjectDirectory`, `ListProjectSkills`, `ListTunnels`, `MintDeviceExecToken`, `MintWorkspaceConnectToken`, `MoveProjectFiles`, `OpenTunnel`, `ProbeHeterogeneousThinkingLevels`, `PullGitBranch`, `PushGitBranch`, `ReadExternalAssetForPublish`, `ReadTerminal`, `Register`, `RegisterWorkspaceDevice`, `RemoveDevice`, `RemoveGitWorktree`, `RemoveWorkspaceDevice`, `RemoveWorkspaceDeviceWorkingDir`, `RenameGitBranch`, `RenameProjectFile`, `ResizeTerminal`, `RestartCli`, `RevertGitFile`, `RevokeDeviceExec`, `RevokeTunnel`, `RunGitPullRequestAction`, `ScanAgents`, `SearchProjectFiles`, `SetWorkspaceDeviceVisibility`, `ShareDeviceToWorkspace`, `StatPath`, `Status`, `TrashProjectFiles`, `UpdateDevice`, `UpdateDeviceInfo`, `UpdateWorkspaceDevice`, `WakeManagedDevice`, `WriteProjectFile`, `WriteTerminal`
- `lobehub.v1.integration.InboundWebhookService` — 12 RPCs / 12 procedures: `Check`, `Create`, `Delete`, `DeliveryTargets`, `Get`, `List`, `ListDeliveries`, `RemoveRoute`, `RotateToken`, `SendTest`, `Update`, `UpsertRoute`
- `lobehub.v1.integration.KlavisService` — 1 RPC / 1 procedure: `GetKlavisPlugins`
- `lobehub.v1.integration.LinkPreviewService` — 1 RPC / 1 procedure: `GetTweet`
- `lobehub.v1.integration.MarketService` — 136 RPCs / 257 procedures: `AgentCheckOwnership`, `AgentCreateAgent`, `AgentCreateAgentVersion`, `AgentDeprecateAgent`, `AgentForkAgent`, `AgentGetAgentDetail`, `AgentGetAgentForks`, `AgentGetAgentForkSource`, `AgentGetOnboardingFull`, `AgentGetOwnAgents`, `AgentGroupCheckOwnership`, `AgentGroupDeprecateAgentGroup`, `AgentGroupForkAgentGroup`, `AgentGroupGetAgentGroupDetail`, `AgentGroupGetAgentGroupForks`, `AgentGroupGetAgentGroupForkSource`, `AgentGroupGetAgentGroupList`, `AgentGroupPublishOrCreate`, `AgentPublishAgent`, `AgentPublishOrCreate`, `AgentUnpublishAgent`, `CallCloudMcpEndpoint`, `CallCodeInterpreterTool`, `ConnectCallTool`, `ConnectGetAllHealth`, `ConnectGetAuthorizeUrl`, `ConnectGetStatus`, `ConnectListConnections`, `ConnectListProviders`, `ConnectListTools`, `ConnectRefresh`, `ConnectRevoke`, `CredsCreateFile`, `CredsCreateKV`, `CredsCreateOAuth`, `CredsDelete`, `CredsDeleteByKey`, `CredsGet`, `CredsGetByKey`, `CredsGetSkillCredStatus`, `CredsInject`, `CredsInjectForSkill`, `CredsList`, `CredsListForContext`, `CredsListOAuthConnections`, `CredsPublish`, `CredsShare`, `CredsUnshare`, `CredsUpdate`, `CredsUploadFile`, `DeploymentsGetById`, `DeploymentsPublishArtifact`, `DeploymentsUnpublish`, `ExecInSandbox`, `ExportAndUploadFile`, `GetAgentsByPlugin`, `GetAssistantCategories`, `GetAssistantDetail`, `GetAssistantIdentifiers`, `GetAssistantList`, `GetGroupAgentCategories`, `GetGroupAgentDetail`, `GetGroupAgentIdentifiers`, `GetGroupAgentList`, `GetLegacyPluginList`, `GetMcpCategories`, `GetMcpDetail`, `GetMcpList`, `GetMcpManifest`, `GetModelCategories`, `GetModelDetail`, `GetModelIdentifiers`, `GetModelList`, `GetPluginCategories`, `GetPluginDetail`, `GetPluginIdentifiers`, `GetPluginList`, `GetProviderDetail`, `GetProviderIdentifiers`, `GetProviderList`, `GetSandboxCommandStatus`, `GetUserInfo`, `ListEphemeralSandboxFiles`, `McpAuthorizeGithub`, `McpClaimPlugin`, `McpDeletePlugin`, `McpGetGithubStatus`, `McpListOwnPlugins`, `McpPublishPlugin`, `McpPublishPluginVersion`, `McpRevokeGithub`, `McpRevokeGithubPublisher`, `McpUpdatePluginStatus`, `OidcExchangeAuthorizationCode`, `OidcGetOAuthHandoff`, `OidcGetUserInfo`, `OidcRefreshToken`, `RegisterClientInMarketplace`, `RegisterM2MToken`, `ReportAgentEvent`, `ReportAgentInstall`, `ReportCall`, `ReportGroupAgentEvent`, `ReportGroupAgentInstall`, `ReportMcpEvent`, `ReportMcpInstallResult`, `SkillGetSkillCategories`, `SkillGetSkillComments`, `SkillGetSkillDetail`, `SkillGetSkillList`, `SkillGetSkillRatingDistribution`, `SocialAddFavorite`, `SocialCheckFavorite`, `SocialCheckFollowStatus`, `SocialCheckLike`, `SocialFollow`, `SocialGetFollowCounts`, `SocialGetFollowers`, `SocialGetFollowing`, `SocialGetMyFavorites`, `SocialGetUserFavoriteAgents`, `SocialGetUserFavoritePlugins`, `SocialGetUserFavorites`, `SocialGetUserLikedAgents`, `SocialGetUserLikedPlugins`, `SocialLike`, `SocialProfileClaimResources`, `SocialProfileScanClaimableResources`, `SocialProfileSubmitRepo`, `SocialRemoveFavorite`, `SocialToggleLike`, `SocialUnfollow`, `SocialUnlike`, `SubmitFeedback`, `UserGetUserByUsername`, `UserUpdateUserProfile`
- `lobehub.v1.integration.McpElicitationService` — 12 RPCs / 12 procedures: `BeginProducer`, `CancelClientStep`, `ClientSteps`, `ClientToolOutcome`, `LeaseClientStep`, `LegacyRequest`, `Pending`, `ProducerResult`, `Recover`, `RegisterClientStep`, `Resolve`, `StartClientTool`
- `lobehub.v1.integration.McpService` — 6 RPCs / 6 procedures: `CallTool`, `GetStreamableMcpServerManifest`, `ListPrompts`, `ListResources`, `ListTools`, `ReadUiResource`
- `lobehub.v1.integration.MessengerService` — 17 RPCs / 17 procedures: `AvailablePlatforms`, `ConfirmLink`, `CreateLinqLink`, `CreateWechatQrSession`, `GetMessengerPushWindow`, `GetMyLink`, `ListAgentsForBinding`, `ListBindingScopes`, `ListMyInstallations`, `ListMyLinks`, `PeekLinkToken`, `PollLinqLink`, `PollWechatQrSession`, `SendMessengerPush`, `SetActiveAgent`, `UninstallInstallation`, `Unlink`
- `lobehub.v1.integration.PluginService` — 3 RPCs / 6 procedures: `GetPlugins`, `RemovePlugin`, `UpdatePlugin`
- `lobehub.v1.integration.SandboxStorageService` — 33 RPCs / 33 procedures: `AnalyzeStorage`, `CopyInstance`, `CreateDirectory`, `CreateEnvironment`, `CreateInstance`, `CreateInstanceForEnvironment`, `DeleteFiles`, `GetDriveUsage`, `GetEntitlement`, `GetInstance`, `GetStorage`, `InstanceBuildStatus`, `ListEnvironments`, `ListFiles`, `ListGithubBranches`, `ListGithubRepositories`, `ListInstances`, `ListInstanceSessions`, `PrepareDownload`, `PreparePreview`, `ReadFile`, `RefreshStorageUsage`, `RemoveEnvironment`, `RemoveFile`, `RemoveInstance`, `RenameFile`, `RenameInstance`, `ResolveSessionPlacement`, `SetEnvironmentVisibility`, `StartInstanceBuild`, `StopInstance`, `UpdateEnvironment`, `WriteFile`
- `lobehub.v1.integration.SearchService` — 4 RPCs / 4 procedures: `CrawlPages`, `GetAvailableChannels`, `Query`, `WebSearch`
- `lobehub.v1.integration.WebBrowsingService` — 1 RPC / 1 procedure: `UpsertCrawledDocument`

## 4. 特殊类型表示约定

| 标记            | procedure 条数 | 目标 proto 表示                                | 说明                                                        |
| --------------- | -------------: | ---------------------------------------------- | ----------------------------------------------------------- |
| `Date`          |             34 | `google.protobuf.Timestamp`                    | 统一 UTC；替代 SuperJSON Date。                             |
| `Tuple`         |              8 | 具名 message 或 `repeated`                     | 固定长度元组（如 `range`）优先具名 message。                |
| `Record`        |            164 | `google.protobuf.Struct` 或 `map<string, ...>` | 按 value schema 定；常见于 metadata/config。                |
| `ArbitraryJSON` |            151 | `google.protobuf.Value` / `Struct`             | `z.any` / `z.unknown` / `z.json`。                          |
| `LargeJSON`     |            156 | `bytes`（JSON 编码）或 `Struct` + 大小上限     | 大 payload 建议对象存储引用，避免超过 ConnectRPC 消息上限。 |
| `Base64`        |              2 | `bytes`                                        | 当前仅 `asr.transcribe` 的 `audioBase64`。                  |
| `Map`           |              0 | `map<K, V>`                                    | 当前 wire schema 中为 0；handler 内部 Map 不计。            |
| `Set`           |              0 | `repeated<T>`                                  | 当前 wire schema 中为 0；handler 内部 Set 不计。            |
| `File/Blob`     |              0 | `bytes` 或 S3 预签名 / 保留 HTTP 文件代理      | 当前 wire schema 中为 0。                                   |
| `Bytes`         |              0 | `bytes`                                        | 当前 wire schema 中为 0。                                   |
| `BigInt`        |              0 | `string`                                       | 当前 wire schema 中为 0。                                   |

补充说明：

- 4 组 tRPC 均配置了全局 `superjson` transformer（见 `packages/trpc/src/lambda/init.ts`、`packages/trpc/src/async/init.ts`）；当前 `Date`、`undefined` 等特殊值依赖它，迁移后必须按字段显式建模并移除 SuperJSON。
- 统计仅扫描 `.input()` / `.output()` 与 handler 返回类型中的 wire 类型，不扫描 handler 内部临时变量；因此 handler 内使用 `Map` / `Set` / `File` 不会误报（当前 wire schema 中这些类型为 0）。
- 大 JSON 的判定基于 `z.record` / `z.any` / `z.unknown` / `z.json` 以及常见大字段名（`metadata`、`config`、`payload`、`snapshot`、`schema`、`settings`、`blocks`、`args`、`parameters`、`result`、`fixtureData`、`inputSchema`、`outputSchema`、`toolArgs`）。Layer 3 仍应按字段上限决定 `Struct`、JSON `bytes` 或对象存储引用。
- 文件上传 / 下载当前不走 tRPC 二进制：tRPC 侧使用 `fileId`、S3 预签名 URL 或 base64（`asr.transcribe`）；下载保留 HTTP `/f/:id`、`/artboard-files/:token/*`、`/webapi/user/avatar/:id/:image`。

## 5. 流式接口清单

### 5.1 tRPC 服务端流

| procedure                                       | 目标 RPC                                                            | kind         | streamingKind | 源位置                                                               |
| ----------------------------------------------- | ------------------------------------------------------------------- | ------------ | ------------- | -------------------------------------------------------------------- |
| `lambda.user.watchOnboardingGenerationProgress` | `lobehub.v1.identity.UserService/WatchOnboardingGenerationProgress` | subscription | subscription  | `apps/server/src/routers/lambda/user/onboardingUnderstanding.ts:184` |
| `mobile.user.watchOnboardingGenerationProgress` | `lobehub.v1.identity.UserService/WatchOnboardingGenerationProgress` | subscription | subscription  | `apps/server/src/routers/lambda/user/onboardingUnderstanding.ts:184` |

说明：`lambda.user.watchOnboardingGenerationProgress` 与 `mobile.user.watchOnboardingGenerationProgress` 指向同一目标 RPC `lobehub.v1.identity.UserService/WatchOnboardingGenerationProgress`，因此共有 2 条 procedure、1 个唯一 RPC。其实现为 `async function*` + `yield tracked(...)`；在原生契约中使用 `StreamEnvelope` server stream。

### 5.2 文件路由流

| Route                            | Methods | Context      | 目标 RPC                                                  | streamingKind  |
| -------------------------------- | ------- | ------------ | --------------------------------------------------------- | -------------- |
| `/webapi/chat/[provider]`        | POST    | model        | `lobehub.v1.model.ChatService/StreamChat`                 | server\_stream |
| `/webapi/document/events`        | GET     | knowledge    | `lobehub.v1.knowledge.DocumentService/WatchEvents`        | server\_stream |
| `/webapi/models/[provider]/pull` | POST    | model        | `lobehub.v1.model.AiProviderService/PullModel`            | server\_stream |
| `/webapi/topic-comment/events`   | GET     | conversation | `lobehub.v1.conversation.TopicCommentService/WatchEvents` | server\_stream |

说明：`/webapi/chat/[provider]`、`/webapi/models/[provider]/pull`、`/webapi/document/events`、`/webapi/topic-comment/events` 当前均为 SSE / 流式 Response；目标统一为 ConnectRPC server streaming，事件 / 聊天流由 `lobe-gateway` 的 Redis Streams 事件总线提供断点续传，统一携带 `StreamEnvelope`（`stream_id`、`seq_id`、`emitted_at` + `oneof payload`）。

### 5.3 非流式与边界

- 其余 tRPC procedure 均为 unary；未发现 `.query` / `.mutation` 返回 `ReadableStream` 或 `AsyncIterable` 的情况。
- 当前对话 / Agent RunBoard / 文档评论等尚未在 tRPC 侧暴露为 subscription；Layer 4 新增的流式事件也统一使用 `StreamEnvelope`，不另建 SSE 协议。

## 6. 文件路由（37 个 route.ts）

目标形态汇总：保留 HTTP **29** 个；ConnectRPC RPC **8** 个（其中 **4** 个 server streaming）。`/api/v1/[[...route]]` 是覆盖全部 7 个上下文的 OpenAPI/OpenResponses HTTP facade，清单中主归属记为 `integration`，并在 JSON 的 `crossContext` / `relatedContexts` 中标明。

| Route                                         | Methods                                      | Context                      | 目标形态       | 目标 service / RPC                                        | Streaming             |
| --------------------------------------------- | -------------------------------------------- | ---------------------------- | -------------- | --------------------------------------------------------- | --------------------- |
| `/api/auth/[...all]`                          | GET, POST                                    | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/api/auth/check-user`                        | POST                                         | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/api/auth/resolve-username`                  | POST                                         | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/api/v1/[[...route]]`                        | DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT | integration（cross-context） | 保留 HTTP      | —                                                         | no                    |
| `/api/version`                                | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/artboard-files/[token]/[...path]`           | GET                                          | workspace                    | 保留 HTTP      | —                                                         | no                    |
| `/f/[id]`                                     | GET                                          | knowledge                    | 保留 HTTP      | —                                                         | no                    |
| `/market/agent/[[...segments]]`               | GET, POST                                    | integration                  | 保留 HTTP      | —                                                         | no                    |
| `/market/oidc/[[...segments]]`                | GET, POST                                    | integration                  | 保留 HTTP      | —                                                         | no                    |
| `/market/social/[[...segments]]`              | GET, POST                                    | integration                  | 保留 HTTP      | —                                                         | no                    |
| `/market/user/[username]`                     | GET                                          | integration                  | 保留 HTTP      | —                                                         | no                    |
| `/market/user/me`                             | PUT                                          | integration                  | 保留 HTTP      | —                                                         | no                    |
| `/oauth/connector/callback`                   | GET                                          | integration                  | 保留 HTTP      | —                                                         | no                    |
| `/oauth/connector/client-metadata.json`       | GET                                          | integration                  | 保留 HTTP      | —                                                         | no                    |
| `/oidc/[...oidc]`                             | DELETE, GET, PATCH, POST, PUT                | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/oidc/acceptance/callback`                   | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/oidc/app-sign-in/[uid]`                     | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/oidc/app-sign-in/[uid]/switch-account`      | POST                                         | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/oidc/callback/desktop`                      | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/oidc/clear-session`                         | POST                                         | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/oidc/client-metadata/[clientId]`            | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/oidc/consent`                               | POST                                         | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/oidc/extension-sign-in/[uid]`               | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/oidc/handoff`                               | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/oidc/interaction/[uid]`                     | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/webapi/auth/spa-config`                     | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/webapi/chat/[provider]`                     | POST                                         | model                        | ConnectRPC RPC | `lobehub.v1.model.ChatService/StreamChat`                 | yes（server\_stream） |
| `/webapi/create-image/comfyui`                | POST                                         | model                        | ConnectRPC RPC | `lobehub.v1.model.ComfyuiService/CreateImage`             | no                    |
| `/webapi/document/events`                     | GET                                          | knowledge                    | ConnectRPC RPC | `lobehub.v1.knowledge.DocumentService/WatchEvents`        | yes（server\_stream） |
| `/webapi/models/[provider]`                   | GET                                          | model                        | ConnectRPC RPC | `lobehub.v1.model.AiProviderService/ListModels`           | no                    |
| `/webapi/models/[provider]/pricing`           | GET                                          | model                        | ConnectRPC RPC | `lobehub.v1.model.AiProviderService/GetPricing`           | no                    |
| `/webapi/models/[provider]/pull`              | POST                                         | model                        | ConnectRPC RPC | `lobehub.v1.model.AiProviderService/PullModel`            | yes（server\_stream） |
| `/webapi/topic-comment/events`                | GET                                          | conversation                 | ConnectRPC RPC | `lobehub.v1.conversation.TopicCommentService/WatchEvents` | yes（server\_stream） |
| `/webapi/trace`                               | POST                                         | model                        | ConnectRPC RPC | `lobehub.v1.model.TraceService/RecordUserEvent`           | no                    |
| `/webapi/user/avatar/[id]/[image]`            | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/well-known/oauth-authorization-server/oidc` | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |
| `/well-known/oauth-protected-resource/api/v1` | GET                                          | identity                     | 保留 HTTP      | —                                                         | no                    |

补充：

- 37 个 `route.ts` 之外，`router-hono/index.ts` 还挂载了 Hono 子路由：`/api/agent/*`（agent）、`/api/acceptance-review/*`（workspace）、`/api/composio/*`（integration）、`/api/dev/*`（devtools/edge）、`/api/device/managed/*`（integration）、`/api/webhooks/*`（integration）。这些不计入 37 个文件路由，建议在 Layer 5 边缘装配清单中继续跟踪。
- 目标形态判断：spec §6.1 明列的公共协议面保留 HTTP（`/api/v1/*`、`/oidc/*`、`/.well-known/*`、`/api/auth/*`、`/f/:id`、`/artboard-files/*`、`/webapi/user/avatar/*`、`/oauth/connector/*`）；其余内部 JSON / 流式 WebAPI 迁 ConnectRPC；`/market/*` 作为公开 market facade 暂保留 HTTP，内部可委托 `integration.MarketService`。

## 7. Workflows（14 个 family / 15 个目录）

**计数对账**：spec §1.1 写 “15 个 Upstash Workflow 端点”；基线 `apps/server/src/router-hono/workflows/` 下确有 15 个子目录，但其中 `middlewares/` 是共享的 QStash 鉴权中间件，不是 workflow。实际 workflow family 为 **14** 个（与 spec §4/§6.7 表格中列出的 14 个名称一致），共暴露 **52** 个 HTTP 端点。全部目标形态为 **River Job**；`agent-eval-run` 中的 `on-thread-complete` / `on-trajectory-complete` 是 AgentRuntime 回调端点，随 workflow 状态机一并迁入 River。

> 另：`router-hono/webhooks/handlers/memoryUserMemoryChatTopicCancel.ts` 仅通过 Upstash `WorkflowClient.cancel` 取消运行，不是独立 workflow family；迁移时并入 River 的取消语义。

| Family                           | Context      | 目标形态  | Mount base                                       | Endpoints                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| -------------------------------- | ------------ | --------- | ------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `agent-eval-run`                 | agent        | River Job | `/api/workflows/agent-eval-run`                  | `/api/workflows/agent-eval-run/execute-test-case`<br>`/api/workflows/agent-eval-run/finalize-run`<br>`/api/workflows/agent-eval-run/on-thread-complete`<br>`/api/workflows/agent-eval-run/on-trajectory-complete`<br>`/api/workflows/agent-eval-run/paginate-test-cases`<br>`/api/workflows/agent-eval-run/resume-agent-trajectory`<br>`/api/workflows/agent-eval-run/resume-thread-trajectory`<br>`/api/workflows/agent-eval-run/run-agent-trajectory`<br>`/api/workflows/agent-eval-run/run-benchmark`<br>`/api/workflows/agent-eval-run/run-thread-trajectory`                           |
| `agent-signal`                   | agent        | River Job | `/api/workflows/agent-signal`                    | `/api/workflows/agent-signal/cron-hourly-nightly-self-review`<br>`/api/workflows/agent-signal/execute-nightly-review-user`<br>`/api/workflows/agent-signal/paginate-nightly-review-users`<br>`/api/workflows/agent-signal/prune-signals`<br>`/api/workflows/agent-signal/run`                                                                                                                                                                                                                                                                                                               |
| `expertise-history`              | knowledge    | River Job | `/api/workflows/expertise-history`               | `/api/workflows/expertise-history/run`<br>`/api/workflows/expertise-history/topic`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `expertise-rejection`            | knowledge    | River Job | `/api/workflows/expertise-rejection`             | `/api/workflows/expertise-rejection/run`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `goal`                           | workspace    | River Job | `/api/workflows/goal`                            | `/api/workflows/goal/advance`<br>`/api/workflows/goal/sweep`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `inbound-webhook`                | integration  | River Job | `/api/workflows/inbound-webhook`                 | `/api/workflows/inbound-webhook/sweep`<br>`/api/workflows/inbound-webhook/wake`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `memory-user-memory`             | knowledge    | River Job | `/api/workflows/memory-user-memory`              | `/api/workflows/memory-user-memory/call-cron-hourly-analysis`<br>`/api/workflows/memory-user-memory/pipelines/chat-topic/process-topic`<br>`/api/workflows/memory-user-memory/pipelines/chat-topic/process-topics`<br>`/api/workflows/memory-user-memory/pipelines/chat-topic/process-user-topics`<br>`/api/workflows/memory-user-memory/pipelines/chat-topic/process-users`<br>`/api/workflows/memory-user-memory/pipelines/consolidation/run`<br>`/api/workflows/memory-user-memory/pipelines/persona/update-writing`<br>`/api/workflows/memory-user-memory/pipelines/personality/update` |
| `onboarding-task-recommendation` | identity     | River Job | `/api/workflows/onboarding/task-recommendations` | `/api/workflows/onboarding/task-recommendations/:workflowId`<br>`/api/workflows/onboarding/task-recommendations/process`                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `onboarding-understanding`       | identity     | River Job | `/api/workflows/onboarding/understanding`        | `/api/workflows/onboarding/understanding/:workflowId`<br>`/api/workflows/onboarding/understanding/process-collected`<br>`/api/workflows/onboarding/understanding/process-detailed-persona`<br>`/api/workflows/onboarding/understanding/process-providers`                                                                                                                                                                                                                                                                                                                                   |
| `task`                           | workspace    | River Job | `/api/workflows/task`                            | `/api/workflows/task/heartbeat-tick`<br>`/api/workflows/task/on-creator-complete`<br>`/api/workflows/task/on-topic-complete`<br>`/api/workflows/task/schedule-dispatch`<br>`/api/workflows/task/schedule-execute`<br>`/api/workflows/task/scheduled-topic-dispatch`<br>`/api/workflows/task/watchdog`                                                                                                                                                                                                                                                                                       |
| `topic-auto-summary`             | conversation | River Job | `/api/workflows/topic-auto-summary`              | `/api/workflows/topic-auto-summary/dispatch`<br>`/api/workflows/topic-auto-summary/execute`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `trash`                          | identity     | River Job | `/api/workflows/trash`                           | `/api/workflows/trash/purge`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `verify`                         | workspace    | River Job | `/api/workflows/verify`                          | `/api/workflows/verify/on-evidence-complete`<br>`/api/workflows/verify/on-operation-complete`<br>`/api/workflows/verify/on-verifier-complete`<br>`/api/workflows/verify/sweep`                                                                                                                                                                                                                                                                                                                                                                                                              |
| `widget`                         | workspace    | River Job | `/api/workflows/widget`                          | `/api/workflows/widget/run-widget`<br>`/api/workflows/widget/tick`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |

## 8. 空 router、未归属与限制

### 8.1 0-procedure 顶层 router（OSS stub）

- `lambda`（15）：`accountDeletion`, `agentShare`, `channel`, `contact`, `referral`, `shareChat`, `spend`, `storageOverage`, `subscription`, `topUp`, `waitlist`, `workspaceCredits`, `workspaceCreds`, `workspaceData`, `workspaceTeam`
- `async`（1）：`document`
- `mobile`（1）：`subscription`
- `tools`（0）：无

这些 router 在 `packages/business-server/src/...` 或 `apps/server/src/...` 中为空实现，cloud 版本会覆盖；基线条目不计 procedure，但仍出现在上下文归属表中。Layer 3 若需 cloud 契约，应在合并 cloud 覆盖后重新运行本脚本。

### 8.2 未归属清单

- 无。脚本校验结果 `unmapped = 0`；任何未映射的顶层 router 会使枚举失败，而不是静默漏项。

### 8.3 已知限制与 Layer 3 待定项

- 输出类型：显式 `.output()` /handler 返回类型标注 **138** 条，`inferred` **2,354** 条；输入为 `void` 的 **198** 条（均按 procedure 条数计，含 mobile 镜像）。

- Layer 3 定稿：除显式 `.output()` 或 handler return type 外，JSON 标记为 `inferred`；必须从 DB schema /domain model 定稿 proto message。`inferred` 不代表 void，也不替代类型检查。

- Service 粒度：当前按顶层 router 1:1 切分，便于无遗漏盘点；超大 service（如 `MarketService`、`DeviceService`、`AiAgentService`、`TaskService`、`GoalService`、`AgentEvalService`）可由 Layer 3 按聚合拆分，但应保留本文件的 service/RPC 映射作为追踪依据。

- `async` 组的 `*JobService` 为契约映射层命名；实现阶段可进一步映射到 River Job 或 `lobe-core` 内部 gRPC，不必作为公开 ConnectRPC 暴露。

- `honoExtensions` / 部署覆盖（`@/business/server/*` 的 cloud 版本）不在本基线范围；本清单严格对应冻结基线 `5270b46b30a` 的 OSS 解析结果。

## 9. 交付物与本地复现

| 产物                                                                | 内容                                                                                                                                                                                                                      |
| ------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `docs/development/native-migration-assets/contract-procedures.json` | 顶层数组；每条含 `context` / `service` / `rpc` / `procedure` / `kind` / `sourceFile` / `sourceLine` / `streaming` 及 `path` / `group` / `inputType` / `outputType` / `specialTypes` / `mount*` / `definition*` 等扩展字段 |
| `docs/development/native-migration-assets/route-handlers.json`      | 37 个 `routeHandlers`、14 个 `workflows`、`summary` 与 `countReconciliation`                                                                                                                                              |
| `scripts/native-inventory/`                                         | AST 枚举器、上下文 / 规则配置、本文档模板与生成入口                                                                                                                                                                       |
| `docs/development/native-migration-contract-map.md`                 | 本文件（由模板 + JSON 自动填充）                                                                                                                                                                                          |

复现校验：

```bash
node scripts/native-inventory/enumerate-contracts.mjs --check
```

预期最后一行：`Generated assets match the committed outputs.`
