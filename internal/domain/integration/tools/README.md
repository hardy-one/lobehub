# integration/tools — ToolRegistry 与 Tier 1 Builtin Tools（spec §6.5）

本包实现 `integration.ToolRegistry` 与五批进程内原生 Go builtin 工具。第一批为
`lobe-calculator`、`lobe-knowledge-base`、`lobe-user-memory`、`lobe-message`、
`lobe-task`、`builtin-goal`（legacy alias `lobe-goal`）；第二批（LOBE-801）为
`lobe-work`、`lobe-agent-builder`、`lobe-agent-documents`、`lobe-agent-management`、
Agent Signal 的四个模式、`lobe-group-agent-builder`、`lobe-group-management`、
`lobe-agent`、`builtin-skills`（alias `lobe-skills`）、`lobe-skill-store`、
`lobe-skill-maintainer` 与 `builtin-project`；第三批（LOBE-802）为
`lobe-notebook`、`lobe-page-agent`、`lobe-brief`、`lobe-verify`、
`lobe-acceptance-evidence`、`lobe-self-feedback-intent`、`lobe-activator`、
`lobe-creds`、`lobe-user-interaction`；第四批 UI / 产物协议工具（LOBE-803）为
`lobe-a2ui`、`builtin-artboard`、`lobe-canvas`、`builtin-dashboard`（legacy alias
`lobe-dashboard`）、`lobe-attachments`、`lobe-computer-use`；第五批 Tier 2/3 与网络工具
（LOBE-804）为 `lobe-remote-device`、`lobe-local-system`、`claude-code`、`builtin-agent-mail`、
`lobe-mcp-events`、`lobe-cloud-sandbox`、`lobe-browser`、`lobe-image-generation`、
`lobe-video-generation`、`lobe-web-browsing`、`lobe-webhook`。

> **当前状态（LOBE-833 集成后）**：47 个 canonical identifier / 44 个工具包均已注册；Tier 1 36 个工具已由 LOBE-805/808/809/810 接入 `tools/wiring` 真实领域/PG 适配器，并由 LOBE-833 经 `internal/edge/assembly` 接入 `cmd/lobe-core` 的 `Runtime.ToolRegistry()`；Tier 2/3 11 个工具仍为端口契约与 fake 测试；AgentRuntime 消费仍待后续。下文各批次小节的「未接 `cmd/lobe-core`」「只完成首批」等表述仅反映交付当时状态，当前以本段与 `internal/domain/integration/README.md` 为准。

## 基线

- 冻结行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）。
- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  `refactor/native-backend` HEAD `b1258adbb883ad7c4c02cef0f00a926326dab012`。
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-l`，
  分支 `refactor/native-layer3-integration-tools-l`；未 push。
- 对照包：`packages/builtin-tool-{calculator,knowledge-base,memory,message,task,goal}`。
  各包只提供 manifest/types；执行器语义对照
  `apps/server/src/services/toolExecution/serverRuntimes/*` 与对应 `ExecutionRuntime`。
- 第二批基线：主线 `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  `refactor/native-backend` HEAD `6d2a5822be9d8ad0f34bced2b966c527311fdfc8`；交付 worktree
  `/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-agent-n`，分支
  `refactor/native-layer3-integration-tools-agent-n`；未 push。对照
  `packages/builtin-tool-{work,agent-builder,agent-documents,agent-management,agent-signal,
  group-agent-builder,group-management,lobe-agent,skills,skill-store,skill-maintainer,project}`
  及 `apps/server/src/services/toolExecution/serverRuntimes/` 对应 runtime。
- 第三批交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-content-o`，
  分支 `refactor/native-layer3-integration-tools-content-o`，从主线
  `refactor/native-backend` HEAD `6d2a5822be9d8ad0f34bced2b966c527311fdfc8` 创建；未 push。
  对照包：`packages/builtin-tool-{notebook,page-agent,brief,verify,acceptance-evidence,self-iteration,activator,creds,user-interaction}`
  与 `apps/server/src/services/toolExecution/serverRuntimes/{notebook,pageAgent,brief,verifyResult,acceptanceEvidence,selfFeedbackIntent,activator,creds,userInteraction}.ts`。
- 第四批基线（LOBE-803）：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  `refactor/native-backend` HEAD `6d2a5822be9d8ad0f34bced2b966c527311fdfc8`。
  交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-ui-p`，
  分支 `refactor/native-layer3-integration-tools-ui-p`；未 push。
- 第四批对照包：`packages/builtin-tool-{a2ui,artboard,canvas,dashboard,attachments,auv}`，
  执行语义对照各包 `src/ExecutionRuntime/*`、`@lobehub/a2ui/processor`、
  `apps/server/src/services/toolExecution/serverRuntimes/{a2ui,attachments,auv}.ts` 与
  `packages/prompts/src/textWindow`。
- 第五批基线（LOBE-804）：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  `refactor/native-backend` HEAD `6d2a5822be9d8ad0f34bced2b966c527311fdfc8`。
  交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-runner-q`，
  分支 `refactor/native-layer3-integration-tools-runner-q`；未 push。
- 第五批对照包：`packages/builtin-tool-{remote-device,local-system,claude-code,agent-email,
  mcp-events,cloud-sandbox,browser,image-generation,video-generation,web-browsing,webhook}`。

## 基础设施

- `ToolRegistry`（`registry.go`）：
  - `Register` / `MustRegister` / `NewRegistry` / `NewBuiltinRegistry`：manifest 校验
    （identifier、name、actions 非空、action 唯一、parameters schema 可序列化、
    intervention mode 合法、需审批时必须有审批类型、权限非空、alias 唯一）、重复
    identifier/alias 返回 `ErrDuplicateTool`、失败注册不落半成品状态。
  - `Lookup` / `Get` / `Has` / `List` / `Identifiers`：按 identifier 或 alias 查找，
    `List` 只返回 canonical manifest 并按 identifier 排序（支持并发读）。
  - `Execute(ctx, Call) (Execution, error)`：统一入口，顺序为
    unknown tool → unknown action → actor 检查（`RequiresActor`）→ 权限检查（支持
    `*` 与 `resource:*`）→ intervention 审批门（未 `Approved` 时返回
    `intervention_required` 且错误携带 `InterventionPolicy`）→ 参数对象解码/JSON Schema
    校验 → 调用执行器（含 panic 恢复）→ 错误分类与脱敏。
- `Manifest` / `ActionManifest`：identifier/aliases/name/description/avatar/systemRole/
  type/requiresActor；action 携带 description、`parameters` JSON Schema、`permissions`、
  `intervention`（mode: never/required/always + type + reason）、可选
  `maxCallsPerOperation` 与 `ordered`。
- 参数校验（`schema.go`）：内置纯 Go JSON Schema 子集校验器（无外部依赖），支持
  type（含多类型/null）、properties/required/additionalProperties、items、
  minItems/maxItems、enum/const、minimum/maximum、minLength/maxLength、oneOf/anyOf；
  数字使用 `json.Number` 避免精度损失；拒绝非对象、尾随内容与多余字段。
- 错误分类与脱敏（`types.go`）：`unknown_tool`、`unknown_action`、`invalid_arguments`、
  `unauthenticated`、`permission_denied`、`intervention_required`、`not_found`、
  `conflict`、`failed_precondition`、`unavailable`、`internal`。端口返回 sentinel
  （`ErrPermissionDenied` / `ErrNotFound` / `ErrConflict` / `ErrInvalidInput` /
  `ErrFailedPrecondition` / `ErrUnavailable`）或 `*Error` 会被分类；其余错误统一脱敏为
  `internal` + `"tool execution failed"`，原始 cause 只通过 `Unwrap` 留给内部日志。
- Scope 透传：`Scope{UserID, WorkspaceID, AgentID, ProjectID, GroupID, TopicID, TaskID,
  MessageID, OperationID, Permissions}` 经 `Invocation.Scope` 原样传给执行器/端口；身份不从
  工具参数读取。第二批新增 `ProjectID` / `GroupID` 仅用于承载已验证的当前项目/群组上下文，
  不替代鉴权身份。
- 权限声明：`calculator:use`、`knowledge-base:read|write`、`memory:read|write`、
  `message:read|write`、`task:read|write`、`goal:write`；第二批按领域声明
  `work:write`、`agent-builder:read|write`、`agent-documents:read|write`、
  `agent-management:read|write|call`、`agent-signal:read|write`、
  `group-agent-builder:read|write`、`group-management:orchestrate|execute`、
  `lobe-agent:read|write`、`skills:read|execute|write`、`skill-store:read|write`、
  `skill-maintainer:read|write`、`project:read|write`。所有 action 默认 intervention
  mode=`never`；需审批动作逐项对齐基线并声明类型（如 `goal_creation`、`plugin_install`、
  `agent_delete`、`group_create`、`task_execution`、`user_question`、`skill_install`、
  `project_change`）。

## 领域 Ports

执行器不直接访问任何 store；所有持久化/外部能力通过本包定义的端口注入，由组合根
提供实现（真实 PG 适配器与组合根见下文“真实适配器与组合根”）：本地测试也使用 fake ports
覆盖 Registry 语义；真实 PG 适配器独立由 `internal/domain/integration/tools/wiring` 装配。

- `KnowledgeBasePort`：资源库文件列表/详情、知识库列表/查看、搜索、受限读取、
  知识库与文档创建/更新/删除、文件关联增删。
- `MemoryPort`：记忆搜索/分类法查询、context/activity/identity/preference 添加、
  identity 更新与删除。
- `MessagePort`：平台消息发送/读取/编辑/删除/搜索、reaction、pin、thread。
- `TaskPort`：任务创建/列表/查看/编辑/状态更新/删除、评论增改删、workspace 成员列表。
- `GoalPort`：goal graph 创建与根节点播种；首轮 coordinator 调度属于 AgentRuntime 装配，
  本批次不接入。
- 第二批 ports：`WorkPort`、`AgentBuilderPort`、`AgentDocumentsPort`、
  `AgentManagementPort`、`AgentSignalPort`、`GroupAgentBuilderPort`、
  `GroupManagementPort`、`LobeAgentPort`、`SkillsPort`、`SkillStorePort`、
  `SkillMaintainerPort`、`ProjectPort`；所有 AgentRuntime/Workflow/子 Agent/群组调度、
  文档持久化、市场搜索与导入、技能执行/registry、项目 runner 与命令执行均经端口注入，
  测试使用 fake 实现。
- `BuiltinDependencies` / `NewBuiltinTools` / `NewBuiltinRegistry`：缺任一必需端口即
  失败，不注册不可用的空壳工具。

## 首批工具与基线动作映射（LOBE-797）

所有工具均实现 `Manifest()` 与 `Execute(ctx, Invocation)`；动作名、identifier 与参数
必填项对齐基线，manifest 描述做了精简（见“差异”）。

| 工具 identifier | 已实现动作（对齐基线动作名） | 权限 |
| --- | --- | --- |
| `lobe-calculator` | `calculate`、`evaluate`、`sort`、`base`、`differentiate` | `calculator:use` |
| `lobe-knowledge-base` | `listFiles`、`getFileDetail`、`listKnowledgeBases`、`viewKnowledgeBase`、`searchKnowledgeBase`、`readKnowledge`、`createKnowledgeBase`、`deleteKnowledgeBase`、`createDocument`、`updateDocument`、`addFiles`、`removeFiles`（基线全部 12 个） | read / write |
| `lobe-user-memory` | `searchUserMemory`、`queryTaxonomyOptions`、`addContextMemory`、`addActivityMemory`、`addIdentityMemory`、`addPreferenceMemory`、`updateIdentityMemory`、`removeIdentityMemory`（基线全部 8 个；`searchUserMemory` 保留 `maxCallsPerOperation: 20`） | read / write |
| `lobe-message` | `sendMessage`、`readMessages`、`editMessage`、`deleteMessage`、`searchMessages`、`reactToMessage`、`getReactions`、`pinMessage`、`unpinMessage`、`listPins`、`createThread`、`listThreads`、`replyToThread`（13 个） | read / write |
| `lobe-task` | `createTask`、`createTasks`、`listTasks`、`listWorkspaceMembers`、`viewTask`、`addTaskComment`、`updateTaskComment`、`deleteTaskComment`、`editTask`、`updateTaskStatus`、`deleteTask`（11 个） | read / write |
| `builtin-goal`（alias `lobe-goal`） | `createGoal`（基线唯一动作；`humanIntervention: always` → `InterventionPolicy{mode: always, type: goal_creation}`） | `goal:write` |

### 逐工具差异（与基线 manifest / 执行语义）

- **calculator**
  - 安全表达式求值器为手写递归下降 parser/evaluator：支持数字、`+ - * / % ^`、括号、
    一元正负、常量 `pi/e/tau`、函数 `sqrt/abs/sin/cos/tan/asin/acos/atan/exp/ln/log/
    log(x,base)/floor/ceil/round/min/max/pow`；禁止 `eval`/任意代码执行，拒绝未知
    符号/函数、除零、非有限结果，表达式长度上限 2048。
  - `differentiate` 为自研符号求导 + 化简，覆盖多项式、四则、常数幂、`sin/cos/tan/
    exp/ln/log/sqrt`；不支持的复合/可变指数返回 `invalid_arguments`。
  - `base` 支持 2–36 进制二进制大整数转换、截断小数部分；`decimalValue` 输出字符串
    （基线为 JS number，避免大整数精度丢失）。
  - 未注册基线动作：`integrate`、`defintegrate`、`limit`、`solve`、`execute`
    （依赖 nerdamer 符号执行；无空壳占位）。不支持 mathjs 单位换算/矩阵/复数，如
    `5 cm to inch`、`sin(30 deg)`、`det([[1,2],[3,4]])`。
  - `precision` schema 收紧为 integer（基线为 number 但语义是小数位数）。
  - manifest `humanIntervention` 基线未配置 → 这里显式 `never`。
- **knowledge-base**
  - 12 个动作全部注册；read 动作要求 `knowledge-base:read`，写动作要求
    `knowledge-base:write`（基线无显式工具级权限枚举，本包新增声明）。
  - 输出 DTO 为结构化 Go 类型（字段名 camelCase 对齐基线 state 常见字段），
    具体结果由注入的领域端口做权限/可见性校验与投影；本包执行器不绑定 PG，真实适配器
    由 `internal/domain/integration/tools/wiring` 组合根注入。
  - `readKnowledge` 的 `KnowledgeFileContent` 新增 additive `content` 字段承载限长窗口内容；
    `preview` 仍为窗口前 5 行，原有字段与动作语义保持不变。
  - manifest 描述精简；参数名、必填项、分页范围、category/topK 约束对齐基线。
- **memory**
  - 8 个动作全部注册；权限按 read/write 拆分。
  - 4 个 add 动作保留基线顶层必填字段与嵌套 `withContext/withActivity/withIdentity/
    withPreference` 必填字段及主要枚举；嵌套 schema 有精简（例如部分嵌套对象未展开
    `additionalProperties: false`、`timeIntent.anchor` 仅支持 `today/yesterday`
    字符串而不支持递归对象）。`searchUserMemory` 其余过滤字段全部保留。
  - 结果/入参通过 `MemoryPort` 传递；本包不负责 embedding、向量检索、taxonomy 生成。
- **message**
  - 已实现 13 个消息/反应/置顶/线程动作；基线中的 `sendDirectMessage`、
    `readDocument`、`getChannelInfo`、`listChannels`、`getMemberInfo`、`createPoll`、
    全部 bot 管理（`listPlatforms/listBots/getBotDetail/createBot/updateBot/deleteBot/
    toggleBot/connectBot`）和 System Bot messenger 管理（`listMessengers/
    getMessengerDetail/uninstallMessenger/listMessengerPlatforms/listMessengerLinks/
    setMessengerActiveAgent/unlinkMessenger/sendMessengerPush`）未实现，后续批次通过
    gateway/bot 适配器补齐。
  - `embeds` schema 精简为 object 数组（基线有完整 Discord embed 字段约束）；
    `attachments` 保留 type 枚举与 data/fetchUrl/mimeType/name。
  - `botId` 与 `messengerInstallationId` 互斥校验在 executor 中执行（与基线一致）。
- **task**
  - 已实现 11 个 CRUD/评论/成员动作；未实现 `setTaskSchedule`、`setTaskVerify`、
    `runTask`、`runTasks`、`skipTaskRun`、`createGoal`（依赖 AgentRuntime/Workflow/
    调度器，不在本任务范围）。
  - `listTasks` 对齐基线默认作用域语义：无任何过滤时默认当前 agent（`Scope.AgentID`）、
    未完成状态集合、仅顶层任务（`TopLevelOnly`）；显式过滤时不加隐式默认；空白
    `parentIdentifier` 拒绝；limit 默认 20、范围 1–100。基线的 `isForAllAgents/
    isForCurrentAgent` 展示标记与 labels 分组解析由端口负责。
  - `createTasks` 逐项调用端口、单项失败不中断批次；但由于统一入口先按 manifest
    校验整组参数，item 缺必填字段会在 schema 阶段整体返回 `invalid_arguments`，
    而端口失败（如 conflict）会体现在单项结果中。
  - `editTask` patch 直接以字段 map 传给 `TaskPort`（保留 null 清除与省略不变语义）；
    返回 `TaskRecord` 统一投影。
  - manifest 未设置 `additionalProperties: false` 的顶层 schema 与基线一致（允许
    额外字段）；优先级在 executor 中校验 0–4 整数。
- **goal**
  - 唯一 `createGoal` 动作注册为 `InterventionPolicy{mode: always, type: goal_creation}`
    （基线 `humanIntervention: 'always'`）；Registry 未收到 `Approved` 时不执行执行器
    并返回策略元数据。
  - 要求 `Scope.AgentID` 非空（否则 `failed_precondition` “a goal needs the current
    agent”，对齐基线）；校验 criteria 非空且每项 title 非空、deadline 为 ISO-8601
    date/RFC3339、maxIterations 整数 ≥2、maxTotalCost ≥0。
  - 基线 `renderDisplayControl: expand` 未进入 Go manifest 数据模型（渲染留在 SPA）；
    `buildGoalRequirement` / `resolveGoalAttemptBudget` / `resolveGoalScheduleConfig`
    的文本/调度细节由 `GoalPort` 实现负责。
  - 支持 legacy alias `lobe-goal` 查找与执行，Execution 返回 canonical
    `builtin-goal`。

## 第二批工具与基线动作映射（LOBE-801）

第二批覆盖 12 个工具包。`agent-signal` 基线本身由四个持久化 identifier 组成，因此本包
注册四个模式工具；合计 21 个 canonical tool（首批 6 个 + 第二批 15 个 identifier）。

| 工具 identifier | 已实现动作（对齐基线 manifest） | 权限 / Intervention |
| --- | --- | --- |
| `lobe-work` | `createWork`、`updateWork`、`deleteWork`（3/3） | `work:write`；均 `never` |
| `lobe-agent-builder` | `getAvailableModels`、`searchMarketTools`、`installPlugin`、`updateConfig`、`updatePrompt`（5/5） | read / write；`installPlugin` 为 `always` |
| `lobe-agent-documents` | `createDocument`、`readDocument`、`replaceDocumentContent`、`modifyNodes`、`removeDocument`、`renameDocument`、`copyDocument`、`createFolder`、`moveDocuments`、`listDocuments`、`updateLoadRule`（11/11） | read / write；均 `never` |
| `lobe-agent-management` | `createAgent`、`updateAgent`、`deleteAgent`、`getAgentDetail`、`duplicateAgent`、`installPlugin`、`searchMarketTools`、`updatePrompt`、`searchAgent`、`callAgent`（10/10） | read / write / call；`deleteAgent` 为 `required`，`installPlugin` 为 `always` |
| `agent-signal-review` | 资源 5 + review 7：`listManagedSkills`、`getManagedSkill`、`writeMemory`、`createSkillIfAbsent`、`replaceSkillContentCAS`、`listSelfReviewProposals`、`readSelfReviewProposal`、`createSelfReviewProposal`、`refreshSelfReviewProposal`、`supersedeSelfReviewProposal`、`closeSelfReviewProposal`、`recordSelfReviewIdea`（12/12） | read / write；均 `never` |
| `agent-signal-reflection` | 资源 5 + `recordReflectionIdea`、`recordSelfFeedbackIntent`（7/7） | read / write；均 `never` |
| `agent-signal-feedback-intent` | 同 reflection 的 7 个动作（7/7） | read / write；均 `never` |
| `agent-signal-skill-management` | `listManagedSkills`、`getManagedSkill`、`createSkillIfAbsent`、`replaceSkillContentCAS`（4/4） | read / write；均 `never` |
| `lobe-group-agent-builder` | `getAgentInfo`、`searchAgent`、`createAgent`、`createGroup`、`batchCreateAgents`、`inviteAgent`、`removeAgent`、`getAvailableModels`、`searchMarketTools`、`installPlugin`、`updateConfig`、`updateAgentPrompt`、`updateGroup`、`updateGroupPrompt`（14/14） | read / write；`createAgent` / `createGroup` / `batchCreateAgents` 为 `required`，`installPlugin` 为 `always` |
| `lobe-group-management` | `speak`、`broadcast`、`executeAgentTask`、`executeAgentTasks`、`vote`（5/5） | orchestrate / execute；`executeAgentTask(s)` 为 `required`；`vote` 持久化 pending signal（voteId） |
| `lobe-agent` | `analyzeMedia`、`createPlan`、`updatePlan`、`createTodos`、`updateTodos`、`clearTodos`、`askUserQuestion`、`callSubAgent`、`cancelSubAgent`、`vent`（10/10） | read / write；`createPlan` / `createTodos` / `clearTodos` 为 `required`，`askUserQuestion` 为 `always` |
| `builtin-skills`（alias `lobe-skills`） | `activateSkill`、`readReference`、`runCommand`、`getCommandOutput`、`execScript`、`exportFile`、`listSkills`、`getSkill`、`createSkill`、`updateSkill`（10/10） | read / execute / write；`runCommand` / `execScript` 为 `required` |
| `lobe-skill-store` | `searchSkill`、`importFromMarket`、`importSkill`（3/3） | read / write；两个 import 动作均为 `required` |
| `lobe-skill-maintainer` | `listSkills`、`getSkill`、`createSkill`、`replaceSkillIndex`、`renameSkill`（5/5） | read / write；均 `never` |
| `builtin-project` | `listRunners`、`getEnvironment`、`updateEnvironment`、`addRunner`、`removeRunner`、`reorderRunners`、`switchRunner`、`switchToPersonalDevice`（8/8） | read / write；六个变更动作均为 `required` |

### 第二批逐工具差异与接线边界

- **work**
  - `createWork` 对齐 collection/link 约束：collection 必须有 1–50 项 `items` 且不能带
    `url`；link 必须有 `url` 且不能带图片；`updateWork` 拒绝空 `items`、仅传
    `coverImage` 和空更新；`deleteWork` 要求 `workId`。
  - 基线在 Worker 侧解析 generationId/fileId、计算 coverFileId 并校验会话/共享作用域；
    本包将这些持久化与引用解析留给 `WorkPort`，执行器仅传 `Scope` 与归一化输入。
- **agent-builder**
  - 5 个动作全部注册；`getAvailableModels` 保留 `providerId` 过滤，`searchMarketTools`
    默认 10、上限 20，`installPlugin` 对齐 `humanIntervention: always`。
  - `updateConfig` 复刻基线的 `config.meta` → 顶层 `meta` 归一化并合并显式 `meta`；
    `togglePlugin`、`systemRole` 清空 editorData、插件可解析性校验由 `AgentBuilderPort`
    适配器实现。缺 `Scope.AgentID` 时写动作返回 `failed_precondition`。
- **agent-documents**
  - 11 个动作全部注册；保留 `modifyNodes` 的 insert/modify/remove 形状、folder 标题不能含
    斜杠、`moveDocuments` 1–200 个 id、`listDocuments` 默认 50/上限 200、`currentTopic`
    必须由 `Scope.TopicID` 提供、`readDocument` 200k 字符窗口上限。
  - 差异：manifest 对齐基线要求显式 `id`，本包未实现基线 runtime 的 `documentId` 别名
    回退；`moveDocuments` 全部失败时映射为 `conflict`（基线为 `success:false`）；文档
    缓存刷新与 Work 归属不在本层。
- **agent-management**
  - 10 个动作全部注册；`searchAgent` 默认 `source=all`、limit 10（1–20）、offset 0；
    `deleteAgent` 需审批，`installPlugin` 始终审批；`callAgent` 要求来自 `Scope.AgentID`
    的调用者上下文，`runInBackground`/`skipCallSupervisor` 透传。
  - `createAgent`/`updateAgent`/`getAgentDetail`/`duplicateAgent` 的权限、可见性和持久化
    由 `AgentManagementPort` 负责；AgentRuntime 调度（speak/task、后台唤醒、群组 supervisor）
    留给后续 wiring 适配器。
- **agent-signal**
  - 按基线注册四个 identifier，而不是发明单一 `agent-signal` alias；review 要求
    `Scope.OperationID`（对齐 runtime 对 operation marker 的依赖），其他模式要求
    `Scope.AgentID`。
  - 资源读写与 proposal 生命周期走 `AgentSignalPort`；`recordSelfReviewIdea`、
    `recordReflectionIdea`、`recordSelfFeedbackIntent` 对齐基线“无持久副作用、回显输入并
    标注 `apiName`/`kind`”语义；skill-management 模式不暴露 `writeMemory`。
- **group-agent-builder**
  - 14 个动作全部注册；成员/群组目标优先取参数 `groupId`，否则取 `Scope.GroupID`，两者
    都没有时返回 `failed_precondition`。`createGroup` 不需要已有群组；`updateConfig`
    未指定 `agentId` 时解析当前群组 supervisor。
  - group 创建、成员邀请/移除、supervisor 提示词和模型配置均经
    `GroupAgentBuilderPort`；群主校验、supervisor 不可移除、团队可见性由真实适配器保持。
- **group-management**
  - 对齐基线**未注释**的 5 个 manifest 动作；`delegate`、`interrupt`、`summarize`、
    `createWorkflow` 在基线 manifest 中已注释，本包同样不注册。
  - `speak`/`broadcast`/`executeAgentTask(s)` 经 `GroupManagementPort` 转发成员调度；
    `executeAgentTask(s)` 需审批；`vote` 校验 options/voters 并持久化 pending signal
    `failed_precondition` 并提示改用 `broadcast`。桌面端专属 `runInClient` 不在 Go
    server manifest 中（与基线 server manifest 一致）。
- **lobe-agent**
  - 10 个动作全部注册；`analyzeMedia` 要求 refs/urls 至少一个并仅允许 http(s)/data 媒体 URL
    （拒绝本地路径和 file URL）；`callSubAgent` 默认超时 30 分钟、最小 60 秒；
    `updateTodos` 校验每种 operation 的必填字段；`askUserQuestion` 限制 1–4 个问题、每题
    2–4 个选项。
  - `createPlan` 要求 `Scope.TopicID` 并按基线将 plan 关联当前 topic；plan/todo 的文档镜像、
    连续 todo 调用限流、子 Agent runtime 与媒体理解由 `LobeAgentPort` 负责。`vent` 的
    去重/限流语义由端口实现，执行器只做参数与枚举校验。
- **skills**
  - 10 个动作全部注册，identifier `builtin-skills` 并保留 legacy alias `lobe-skills`；
    `runCommand`/`execScript` 需审批，命令等待默认 60s、上限 600s；创建/更新 skill 校验
    lowercase-hyphen 名称、文件相对路径及必填 `note`。
  - 命令执行、文件导出、技能激活/引用读取和 registry authoring 由 `SkillsPort` 实现；
    真实 sandbox/device 执行器留给后续 wiring。基线 `execScript` 的 `activatedSkills`
    来自 stepContext，不作为模型参数暴露，本包同样不放入 manifest。
- **skill-store**
  - 3 个动作全部注册；`searchSkill` 默认 page=1、pageSize=10；两个 import 动作需审批。
    分页输入收紧为整数；基线 runtime 支持的 legacy `q` 参数未写入 manifest，因此本层仅
    接受基线 manifest 的 `query`。
  - marketplace 搜索、GitHub/ZIP/URL 导入分流、权限不足回退 personal scope、导入后启用技能
    均由 `SkillStorePort` 负责；本层不发网络请求。
- **skill-maintainer**
  - 5 个动作全部注册；要求 `Scope.AgentID`。`createSkill` 在未提供
    `sourceAgentDocumentId` 时强制 body 包含 `## Self-update` 标题；`renameSkill` 校验
    `newName` 格式；查无结果映射为 `not_found`。
  - 文档 bundle/index 持久化、registry CAS 与 legacy rename 限制由
    `SkillMaintainerPort` 实现；`replaceSkillIndex` 未重复强制 Self-update（与基线服务行为
    一致）。
- **project**
  - 8 个动作全部注册；要求 `Scope.ProjectID`（无项目上下文返回 `failed_precondition`）；
    六个变更动作均需审批；`removeRunner`/`switchRunner` 对 `sandbox` 显式拒绝。
  - 真实 runner 配置、设备存在性/在线状态、环境仓库去重与 `sameRepository` 归一化、持久化
    与运行中会话保护由 `ProjectPort` 负责；本层只做输入校验和 scope 透传。

### 未实现项（后续批次）

- 第二批已覆盖的 12 个工具包之外，其余 Tier 1 / Tier 2 / Tier 3 builtin-tool 仍全部未注册；
  `agent-signal` 以基线四个模式分别注册，没有额外合并工具。
- 未提供真实领域服务/PG/AgentRuntime/Workflow/市场/执行器适配器（`WorkPort` 等）与
  `cmd/lobe-core` 装配；这些实现留给后续 wiring 任务。因此本包测试全部使用 fake ports，
  不访问外网、不启动真实 runner/sandbox，也不新建数据库。

## 第三批工具（内容 / 交互 / 验证，LOBE-802）

`ContentInteractionDependencies`（`content_types.go`）与 `NewContentInteractionTools`
（`content_builtins.go`）为 9 个工具提供必需端口；`BuiltinDependencies.ContentInteraction`
接入 `NewBuiltinTools` / `NewBuiltinRegistry`，缺任一端口即失败，不注册空壳。所有工具
`RequiresActor=true`，身份只从 `Scope` 读取，忽略工具参数中的身份字段。

| 工具 identifier | 已实现动作 | 权限 | Intervention |
| --- | --- | --- | --- |
| `lobe-notebook` | `createDocument`、`updateDocument`、`getDocument`、`deleteDocument`（基线全部 4 个） | `notebook:read` / `notebook:write` | `never` |
| `lobe-page-agent` | `initPage`（基线 manifest 唯一动作） | `page-agent:write` | `never` |
| `lobe-brief` | `createBrief`、`requestCheckpoint`（基线全部 2 个） | `brief:write` | `createBrief: never`；`requestCheckpoint: required`（type `brief_checkpoint`） |
| `lobe-verify` | `submitVerifyResult`（基线唯一动作） | `verify:submit` | `never` |
| `lobe-acceptance-evidence` | `listCriteria`、`submitEvidence`、`disputeCriterion`（基线全部 3 个） | `acceptance-evidence:read` / `acceptance-evidence:write` | `never` |
| `lobe-self-feedback-intent` | `declareSelfFeedbackIntent`（基线唯一动作） | `self-iteration:declare` | `never` |
| `lobe-activator` | `activateTools`（基线 manifest 唯一动作） | `activator:activate` | `required`（type `activateToolsAudit`） |
| `lobe-creds` | `checkDeviceCredential`、`authorizeDeviceCredential`、`connectComposioService`、`initiateOAuthConnect`、`injectCredsToSandbox`、`requestCredsInput`（基线全部 6 个） | `creds:read` / `creds:authorize` / `creds:connect` / `creds:inject` / `creds:request` | `authorizeDeviceCredential: required`（type `device_*_authorization`）；`requestCredsInput: always`（type `creds_input`）；其余 `never` |
| `lobe-user-interaction` | `askUserQuestion`、`submitUserResponse`、`skipUserResponse`、`cancelUserResponse`、`getInteractionState`（基线全部 5 个） | `user-interaction:ask` / `user-interaction:respond` / `user-interaction:read` | `askUserQuestion: always`（type `user_interaction_question`）；其余 `never` |

### 领域 Ports（第三批）

- `NotebookPort`：文档创建/更新/读取/删除；`Scope.TopicID`/`TaskID` 透传。
- `PageAgentPort`：`InitPage`；需要 `Scope.DocumentID` 页面上下文。
- `BriefPort`：`CreateBrief`、`RequestCheckpoint`；执行器负责结果类 brief 忽略 actions、
  默认 actions、decision metadata 规范化（draft/refs/stats/url 安全/长度上限/
  recommendedAction 只保留匹配 action key 的值）。
- `VerifyPort`：`SubmitVerifyResult`；需要 `Scope.OperationID`，父 operation 解析留给端口。
- `AcceptanceEvidencePort`：`ListCriteria`、`SubmitEvidence`、`DisputeCriterion`；需要
  `Scope.OperationID`；执行器校验证据引用形状（content/documentId/fileId 至少一个、
  documentId 与 fileId 互斥、gif/screenshot/video 必须引用 fileId）。
- `SelfIterationPort`：`DeclareIntent`；需要 `Scope.AgentID`/`UserID`/`TopicID`，仅记录
  建议性意图，不直接改 memory/skill。
- `ActivatorPort`：已激活 id、manifest 查询/全量发现、标记激活、不可用原因与 skill
  fallback；执行器实现基线 wire-name 解析（`identifier____apiName____type`、MD5HASH
  段、裸 API 名唯一匹配、去重、already-active/notAvailable/notFound）。
- `CredsPort`：设备凭据检查/授权、Composio 服务解析、OAuth 状态/授权 URL、沙箱注入、
  凭据 key 列表；`injectCredsToSandbox` 对 `credentials.env` 值全部脱敏为 `******`，
  内容只输出变量名/file 路径；错误统一走 Registry 脱敏，不泄露凭据或内部 cause。
- `UserInteractionPort`：问题创建与 submit/skip/cancel/get 生命周期；端口按 Scope 隔离
  requestId。`askUserQuestion` 返回 `pending`，执行器不会自动提交/确认；需要用户输入的
  流程由端口状态机与审批门承接。

### 第三批逐工具差异 / 延后项

- **notebook**：保留 deprecated 标识与 4 个动作；文档计数/主题关联由端口负责；
  `onDocumentsMutated` 回调（客户端重校验）不在 Go 工具层。
- **page-agent**：仅注册基线 manifest 的 `initPage`；`bash`/`editTitle`/`getPageContent`/
  `modifyNodes`/`replaceText` 未出现在基线 manifest，未注册；协同编辑器会话由
  `PageAgentPort` 实现负责。
- **brief**：`requestCheckpoint` 对齐基线 `humanIntervention: required`；`result` 类
  brief 忽略自定义 actions；decision metadata 规范化在 Go 侧实现；Brief 持久化/任务
  pause 与格式化由 `BriefPort` 负责。
- **verify**：基线无 `humanIntervention`，显式声明 `never` + `verify:submit` 权限；
  父 operation/run 解析、toulmin 落库与 finalize 由 `VerifyPort` 负责。
- **acceptance-evidence**：基线无 `humanIntervention`，显式声明权限；计划等待/父 run
  解析、文档/文件存在性校验与 dispute 仲裁由 `AcceptanceEvidencePort` 负责。
- **self-iteration**：基线无 `humanIntervention`，显式声明 `self-iteration:declare`；
  限流/门禁/Agent Signal enqueue 由 `SelfIterationPort` 负责；错误不泄露内部 cause。
- **activator**：基线为动态 intervention（全部已启用时可跳过审批），Go manifest 只有静态
  策略，因此统一声明 `required` + `activateToolsAudit`，已激活请求也会要求审批（差异）；
  `activateSkill` 仅在基线 types/executor 中存在、不在 manifest，未单独注册动作，保留为
  `activateTools` 未命中时的 skill fallback 端口；Agent Signal outcome 上报延后。
- **creds**：基线无显式权限枚举，本包新增细粒度权限；`authorizeDeviceCredential` 基线
  `required`、`requestCredsInput` 基线 `always` 对齐；基线依赖 Market/ManagedDevice/
  Sandbox 外部服务，本包通过 `CredsPort` 抽象，真实适配器延后；`connectComposioService`
  保持服务端引导用户到 UI 的语义；`initiateOAuthConnect` 使用 `APP_URL`（默认
  `https://app.lobehub.com`）构造 redirect URI，OAuth 打开/popup 属客户端。
- **user-interaction**：`askUserQuestion` 基线 `always` 对齐；`renderDisplayControl` 未
  进入 Go manifest 数据模型（渲染留在 SPA）；基线服务端使用进程内 Map，本包改为可注入
  `UserInteractionPort`，由端口保证 Scope 隔离与生命周期状态。
- 所有端口真实领域/PG 适配器与 `cmd/lobe-core` 装配不在本任务范围；测试使用 fake ports，
  不依赖外网。

### 未实现项（后续批次）

- 其余 builtin-tool 包（含 Tier 1 其余领域/网络类、Tier 2 gateway runner、Tier 3
  外部 runner、MCP Client/Elicitation 等）未注册；详见交付报告清单。
- 第三批中依赖 AgentRuntime/外部服务/客户端渲染的动作延后项见上方“第三批逐工具差异 /
  延后项”，均以端口 + fake 测试承接，不伪装实现。

## 第四批：UI / 产物协议工具（LOBE-803）

六个工具全部通过 `BuiltinUIDependencies` 注入端口；`BuiltinDependencies.UI` 为可选指针，
为 `nil` 时 `NewBuiltinTools` / `NewBuiltinRegistry` 仍只注册首批六工具（保留既有行为与
测试）；非 `nil` 时六端口缺一即 loud fail，不注册不可用空壳。`NewUIBuiltinTools` 可单独
构造这六个工具；`UIBuiltinIdentifiers()` 返回其 canonical identifier（已排序）。

| 工具 identifier | 已实现动作（对齐基线动作名） | 权限 | Intervention |
| --- | --- | --- | --- |
| `lobe-a2ui` | `renderUI`、`readCardDocs`、`createLiveSurface`、`repairLiveSurfaceScript`（4/4） | `a2ui:read` / `a2ui:write` | `never` |
| `builtin-artboard` | `createArtboard`、`updateArtboard`、`readArtboard`、`writeArtboardFiles`、`readArtboardFile`、`listArtboards`、`listArtboardComments`、`replyArtboardComment`、`resolveArtboardComment`、`askArtboardQuestion`（10/10） | `artboard:read` / `artboard:write` | `never` |
| `lobe-canvas` | `readCanvasGuide`、`createCanvas`、`updateCanvas`、`readCanvas`、`listCanvases`（5/5） | `canvas:read` / `canvas:write` | `never` |
| `builtin-dashboard`（alias `lobe-dashboard`） | `listDashboards`、`listWidgetPresets`、`createDashboard`、`createWidgetDraft`、`updateWidgetDraft`、`dryRunWidget`、`requestPublish`、`addWidgetToDashboard`、`updateDashboard`、`getWidgetRuns`（10/10） | `dashboard:read` / `dashboard:write` | `dryRunWidget` / `requestPublish` 为 `always`（见差异），其余 `never` |
| `lobe-attachments` | `readAttachment`（1/1） | `attachments:read` | `never` |
| `lobe-computer-use` | `runCommand`（1/1） | `computer-use:execute` | `required`，type `computer_use_command` |

### 第四批领域 Ports

执行器只做参数校验、结果投影与模型可读文本格式化；不导入其他域 store，不实现前端
渲染组件。所有持久化/解析/沙箱/设备能力通过端口注入：

- `A2UIPort`：`RenderUI`、`ReadCardDocs`、`CreateLiveSurface`、`RepairLiveSurfaceScript`；
  A2UI catalog 校验、文档生成、sandbox dry-run 与 LiveSurface 持久化由适配器负责。
- `ArtboardPort`：`Create`、`Update`、`Read`、`WriteFiles`、`ReadFile`、`List`、
  `ListComments`、`ReplyComment`、`ResolveComment`、`AskQuestion`；revision/op 应用/文件
  存储/项目访问由适配器负责。
- `CanvasPort`：`ReadGuide`、`HasReadGuide`、`Create`、`Update`、`Read`、`List`；组件参考
  文本、会话级“已读 guide”标记、文件校验/版本化由适配器负责。
- `DashboardPort`：13 个方法覆盖 dashboard/widget/preset/draft/dry-run/publish/runs；
  widget 持久化、preset catalog、sandbox runner 与发布由适配器负责。
- `AttachmentsPort`：`GetFileContents(ctx, scope, fileIDs)`；适配器可复用 knowledge 域
  `core.ResolveAttachmentsByFileIDs` 或既有 knowledge 文件内容能力，并负责按 Scope 做
  可见性/归属校验。
- `AUVPort`：`RunCommand(ctx, scope, input)`；适配器负责 active device、desktop/`lh connect
  --auv` 能力探测、device gateway 路由与 replay 安全。

### 第四批逐工具差异与延后项

- **a2ui**：四个动作全部注册；`renderUI` 记录结构化 `surface`（`catalogId` 为
  `https://lobehub.com/a2ui/catalog/v1`、`version` 为 `1.0`），`createLiveSurface` 复用同一
  常量并按基线在 `latestOkDataModel` 存在时追加 `updateDataModel`；`renderUI` 的
  `operations` 在 Go manifest 中限定为对象数组（基线 processor 也接受 JSON 字符串）。
  卡片/组件渲染与 Inspector 留在 SPA；catalog 校验、docs 生成、LiveSurface dry-run 与
  持久化全部延后到 `A2UIPort` 适配器（本批只用 fake 测试，不伪造校验结果）。
- **artboard**：十个动作、manifest 参数与状态字段对齐基线；领域失败（`conflict` /
  `exists` / `locked` / `not_found` 等）映射为 Registry 分类错误并保留基线 hint 文本
  （`conflict`→`conflict`，`locked`→`failed_precondition`）。基线 runtime 的
  `success:false` + `error.type` 在 Go 中统一为 `*Error`；`onWorkRegistration`（工作卡片
  注册）由适配器/工作流负责，本工具不发射。
- **canvas**：五个动作全部注册；`readCanvasGuide` 文本与 `HasReadGuide` 会话标记由
  `CanvasPort` 提供（组件参考来自 `@lobechat/canvas`，不在 Go 中复制）。保存失败按基线
  格式输出 `file:line [rule] message`，但以 `invalid_arguments` 分类错误返回；
  `CanvasWorkVersionMetadata` 与 work 注册由端口负责。
- **dashboard**：十个动作全部注册；标题/描述长度（200/2000）与鉴权/参数校验对齐基线。
  基线 `dryRunWidget` 使用动态干预策略（无 connector/network 时 `never`，有则 `always`）；
  Go `InterventionPolicy` 目前是静态声明，本批采用 fail-closed：`dryRunWidget` 统一声明
  `always` + type `dashboard_dry_run_audit`，任何 dry run 都需人工批准，动态解析与
  standing dry-run grants 延后；`requestPublish` 为 `always` + `dashboard_publish`。
  基线 `renderDisplayControl: expand` 与前端渲染留在 SPA；preset 完整脚本合并由
  `DashboardPort` 负责，`listWidgetPresets` 只透传 `ParamsSummary`。
- **attachments**：`readAttachment` 对齐基线分页语义（默认 400 行、上限 2000 行、10k 字符
  预算、整行切分、超长行截断、stored-cut `original_chars`、续读提示
  `call readAttachment with fileId="..." and offset=N`），实现于 `text_window.go`。基线
  对“provider 把数字参数发成字符串”的容忍在 Go manifest 中仍要求 `integer`（与基线
  manifest 一致）。文件不可读时基线返回 `<file ... error=... />` + state；Go 返回分类
  错误（`not_found` / `permission_denied`），原始上游错误文本不暴露给调用方。
- **auv**：唯一 `runCommand` 注册为 `required` 审批（type `computer_use_command`），
  `argv` 校验至少两项且首项必须为 `invoke`、第二项非空、拒绝 NUL；无 caller deadline
  时施加 120s 默认超时（对应基线 `defaultTimeoutMs: 120000`）。非零退出返回
  `failed_precondition` 分类错误（消息为 stderr 或 `Computer Use exited with code N`），
  结构化结果通过 `AUVCommandError` cause 保留。Device 能力探测/路由/replay 安全、基线
  manifest 的 `deviceClients` / `executors` 元数据与历史只读别名 `lobe-auv` 不在本批
  注册范围内；`reasoning` 透传给端口用于 inspector/审计，不作为 CLI 参数。

### 第四批未实现项（后续批次）

- 其余 builtin-tool 包（Tier 1 其余领域/内容/网络类、Tier 2 gateway runner、Tier 3
  外部 runner、MCP Client/Elicitation 等）未注册；详见交付报告清单。第四批六个 UI /
  产物协议工具的 manifest 与执行器已交付，但真实服务适配器、`cmd/lobe-core` 装配与
  SPA/前端渲染联动不在本批范围。
- 未提供真实领域服务/PG 适配器（`KnowledgeBasePort` 等）与 `cmd/lobe-core` 装配；
  端口实现留给主线装配批次。因此本包测试使用 fake ports；真实 PG 临时库验证由现有
  集成域 store/api 测试在同门禁中覆盖。

## 真实适配器与组合根（LOBE-805）

真实领域适配器按限界上下文落在各自 `wiring` 包，`integration` 层只做组合，不直接导入
其他域的 `store`/`app`（符合 `depguard` 边界规则）：

| Port | 真实适配器 | 复用的领域能力 |
| --- | --- | --- |
| `KnowledgeBasePort` | `internal/domain/knowledge/wiring.NewKnowledgeBaseAdapter` | `KnowledgeBaseStore`、`FileStore`/`FileWriteStore`、`DocumentStore`、`DocumentWriteContext` 写流、`KnowledgeBaseAccess` 权限/受限知识库守卫、`KnowledgeBaseSearchService`（FTS/可选 embedding） |
| `MemoryPort` | `internal/domain/knowledge/wiring.NewMemoryAdapter` | `UserMemoryStore`（用户隔离、可见状态、分页与写入）、`QueryMemories`/`Create*Memory`/`UpdateIdentity`/`DeleteIdentity` |
| `MessagePort` | `internal/domain/conversation/wiring.NewMessageAdapter` | `ChannelStore`（`channels`/`channel_members`/`channel_messages`/`channel_threads`/reactions/pins、成员与作者权限、thread 生命周期） |
| `TaskPort` | `internal/domain/workspace/wiring.NewTaskAdapter` | `TaskStore`、`TaskLabelStore`、`TaskCommentStore`、`WorkspaceMemberStore`（workspace 成员/项目/可见性与角色守卫） |
| `GoalPort` | `internal/domain/workspace/wiring.NewGoalAdapter` | `GoalStore.Create`（goal + 根 `problem` 节点 + created 事件）+ 调用者 agent 作用域校验 |

组合根（`internal/domain/integration/tools/wiring`）：

- `NewBuiltinDependencies(db, options...)`：构造上述 5 个真实适配器；`db == nil` 时 fail closed。
- `NewBuiltinTools(db, options...)` / `NewRegistry(db, options...)`：使用真实适配器构造
  首批六个工具并注册；缺任一首批端口即返回错误，不注册不可用工具。完整多批次 Registry
  由 `tools.NewBuiltinTools` / `tools.NewBuiltinRegistry` 在提供全部必需 Tier 1 端口及可选
  UI/Tier2 端口时构造。
- `WithClock(now)`：统一注入各域 store 时钟；`WithKnowledgeEmbedding(provider)`：为知识库
  向量检索注入 embedding provider（未注入时 FTS 路径仍可用，向量路径在结果 `errors.vector`
  中报告不可用）。
- calculator 不依赖领域端口，仍随组合根注册。

真实 PG 集成测试位于 `internal/domain/integration/tools/wiring`，使用
`lobe_native_integration_tools_wiring_*` 临时库、Goose 全量迁移，结束自动 DROP 并校验
无同前缀残留；绝不触碰 `lobechat_test_hl`。每个 port 覆盖成功路径、NotFound/权限/作用域、
参数校验与错误分类；Message/Task/Goal 同时覆盖真实 PG 写入与回读。

已知差异/缺口（相对完整基线）：

- 未接 `cmd/lobe-core` 装配，未新增 ConnectRPC；不接 gateway/外部 Runner/真实网络。
- 知识库搜索的向量路径需要注入 embedding provider；默认组合只保证 FTS（pg_like）。
- Memory 搜索使用现有 `UserMemoryStore` 的词法/过滤能力，未接向量 embedding 与
  `timeIntent` 的全部相对日期递归形态；`experience` 层不由首批工具暴露。
- Message 适配器把平台路由信息持久化在通道/消息 `metadata`（`platform` 等），不调用
  外部 Discord/Slack/Telegram/企业 IM API；`botId`/`messengerInstallationId` 作为元数据
  保留并继续由工具层做互斥校验。
- Task 的 `model`/`provider` 写入 `tasks.config`（与基线任务模型一致）；成员目录仅提供
  user id/nickname/role，未 join 用户邮箱/IM 别名；评论按 comment id 反查 task 后复用
  `TaskCommentStore` 的可见性与管理权限。
- Goal 适配器仅创建 goal 聚合与根问题节点；coordinator 分解/首轮 Work Task 调度仍由
  AgentRuntime/工作流装配负责，因此 `GoalCreateResult.TaskID` 当前为空。

### 未实现项（LOBE-805 wiring）

- 本批次 wiring 只为首批六个工具提供真实领域适配器；第二批、第三批、UI/产物协议与
  Tier 2/3 网络工具在 `tools` 包中以端口契约与 fake 测试交付；其中第二批 12 个工具包
  的真实领域/PG 适配器已在 LOBE-808 补齐，第三批 9 个内容/交互/验证工具由 LOBE-809
  补齐，第四批 6 个 UI/产物协议工具由 LOBE-810 补齐（见下节）；Tier 2/3 仍留待后续 wiring。
- 未接 `cmd/lobe-core` 装配；本批次只提供 `integration/tools/wiring` 组合函数与真实
  领域适配器。本包自身仍用 fake ports 做 Registry 行为测试，真实适配器由
  `internal/domain/integration/tools/wiring` 的真实 PG 测试覆盖。
- 未新增 ConnectRPC proto 或 handlers；未触碰 gateway/外部 runner/真实网络。
- `group-management.vote` 持久化 pending vote signal（tally/dispatch 留待 AgentRuntime）；其余基线注释掉的动作不注册。
- 未对 gateway/外部 Runner/真实网络做任何调用。

## 第三批真实适配器与组合根（LOBE-809）

第三批 9 个内容/交互/验证工具已从 fake ports 推进到真实领域/PG 适配器，并在
`internal/domain/integration/tools/wiring` 组合根接线；保留 805 的首批六工具与
`NewRegistry` / `NewBuiltinTools` 六工具行为。

| Port | 真实适配器 | 复用的领域能力 / 存储 |
| --- | --- | --- |
| `NotebookPort` | `knowledge/wiring.NewNotebookAdapter` | knowledge 文档写流 `CreateDocumentFromInput` / `UpdateDocumentFromInput` / `DeleteDocumentFromInput`、`DocumentStore`、`KnowledgeBaseAccess` 受限内容守卫、`topic_documents` / `task_documents` 作用域关联 |
| `PageAgentPort` | `knowledge/wiring.NewPageAgentAdapter` | `DocumentStore` + `MarkdownSnapshotBuilder`（H1 提标题、内容/editorData/字数更新、受限知识库守卫） |
| `BriefPort` | `workspace/wiring.NewBriefAdapter` | `TaskStore`（FindByID / Update 暂停任务 / 成员/编辑权限）、`briefs` 持久化（`brf_` ID、actions、decision metadata） |
| `VerifyPort` | `agent/wiring.NewVerifyAdapter` | `agent_operations`（父 operation 解析）、`verify_runs` / `verify_check_results`，toulmin 写入、必填项 rollup 到 `verify_runs.status` 与 `agent_operations.verify_status` |
| `AcceptanceEvidencePort` | `agent/wiring.NewAcceptanceEvidenceAdapter` | `verify_runs.plan` 条件、`verify_check_results` upsert、`verify_evidence` 写入、`documents`/`files` 作用域可见性校验、`metadata.dispute`（missed_evidence） |
| `SelfIterationPort` | `agent/wiring.NewSelfIterationAdapter` | `agents` 可用性、`signals` 事件入队（`source=agent-signal`、`type=agent.self_feedback_intent.declared`）、每 operation/topic scope 3 次限额与 `(source, external_id)` 幂等 |
| `ActivatorPort` | `agent/wiring.NewActivatorAdapter` | 组合根注入的 builtin tool manifests、`agent_operations.metadata.activatedToolIds` 持久化 |
| `CredsPort` | `agent/wiring.NewCredsAdapter` | `devices` 作用域校验 + `agent_operations.metadata.managedCredentialApprovals` 非明文审批引用；其余动作 fail closed unavailable |
| `UserInteractionPort` | `agent/wiring.NewUserInteractionAdapter` | `agent_operations.metadata.userInteractions` 按 operation 作用域持久化 pending/submitted/skipped/cancelled 生命周期 |

组合根新增构造函数（均 `db == nil` fail closed）：

- `NewContentInteractionDependencies(db, opts...)`：构造 9 个真实适配器并校验工具装配。
- `NewContentInteractionTools(db, opts...)` / `NewContentInteractionRegistry(db, opts...)`：九工具集合。
- `NewCombinedRegistry(db, opts...)`：首批六工具 + 第三批九工具（15 个）。
- `NewBuiltinDependencies(db, opts...)` 现在同时填充 `ContentInteraction`；既有
  `NewBuiltinTools` / `NewRegistry` 仍只注册首批六工具（保持 805 行为）。
- 可选 `WithClock(now)` 统一注入各适配器时钟。

### 敏感能力边界与延后项

- **creds**：`authorizeDeviceCredential` 在校验 operation/device/workspace 作用域后仅写入非明文
  `{credentialId, deviceId, key, workspaceId}` 审批引用，不写任何凭据值；工具 Registry
  继续强制 `required` 审批门。`checkDeviceCredential`（需外部 Market 凭据目录）、
  `connectComposioService`、`initiateOAuthConnect`（需 Market OAuth）、
  `injectCredsToSandbox`（需外部 sandbox/Market）与 `requestCredsInput`/`ListCredKeys`
  均 fail closed 返回 `unavailable`，不伪装实现，不返回/落库明文。
- **user-interaction**：`askUserQuestion` 保持 `always` 审批门，用户生命周期在 operation scope 内
  持久化，跨 operation/workspace 的 requestId 返回 `not_found`；真实前端 RPC/推送/恢复
  通道延后。
- **verify / acceptance-evidence**：按 operation（父/子 operation 与 repair own-run 规则）作用域
  解析 verify run，校验 check item、文档/文件可见性；`listCriteria` 无 plan 时由工具返回
  `failed_precondition`；`disputeCriterion` 的 `missed_evidence` 写入非判定性引用，
  `invalid_criterion` 需三模型仲裁面板（LLM/AgentRuntime）故 fail closed
  `failed_precondition` 且不写入伪造裁决；最终报告生成/repair 驱动任务延后。
- **activator**：审批门保持 `required/activateToolsAudit`；manifest 来自已装配 builtin 工具；
  `MarkActivated` 仅持久化已激活 tool id。skill fallback（`ActivateSkill`）与 Agent Signal tool outcome
  上报延后（探测失败按 not found 处理）；`ExplainNotFound` 的设备锁定解释延后。
- **self-iteration**：仅向 `signals` 记录建议性事件，不修改 memory/skill；校验 agent 在
  scope 内可用、workspace 成员身份与每 scope 3 次限额；下游 Agent Signal 工作流/LLM 评审延后。
- **notebook / page-agent**：复用 knowledge 文档写流和权限守卫；`page-agent` 的协同编辑器
  headless lock / room commit 语义以文档行 + Lexical snapshot 近似，实时协同会话与
  `onDocumentsMutated` 客户端回调延后；`notebook` 仍保留 deprecated 语义与 topic/task 关联。
- **brief**：`requestCheckpoint` 保持 `required/brief_checkpoint` 审批门并在有 task 时暂停任务；
  任务卡恢复/pause 工作流与其他前端渲染延后。
- 未改既有工具 manifest/动作语义（除向后兼容修复）；不新增 ConnectRPC/proto；不接 gateway、
  外部网络、AgentRuntime/Workflow 或 `cmd/lobe-core` 装配；无数据库迁移。

### LOBE-809 真实 PG 测试覆盖

`internal/domain/integration/tools/wiring/content_pg_test.go` 与
`verify_acceptance_pg_test.go` 使用 `lobe_native_integration_tools_wiring_*` 临时库，覆盖：
9 工具真实适配器的成功路径与失败路径、NotFound/权限/作用域隔离、参数校验与错误分类、
Registry 权限/审批门（brief checkpoint、activator、creds authorize/requestCredsInput、
user-interaction ask）、凭据脱敏与无明文落库、verify rollup、acceptance evidence/document/file
校验与 dispute 边界；组合根 fail-closed、九工具与十五工具注册。

## 真实适配器与组合根（LOBE-810：第四批 UI / 产物协议）

第四批六个工具从端口契约推进到真实领域/PG 适配器，并接入
`internal/domain/integration/tools/wiring` 组合根。适配器按限界上下文落在各自 `wiring`
包，`integration` 只做组合，不直接访问其他域 store：

| Port | 真实适配器 / 默认实现 | 复用的领域能力 |
| --- | --- | --- |
| `AttachmentsPort` | `internal/domain/knowledge/wiring.NewAttachmentsAdapter` | `KnowledgeBaseSearchService.GetFileContents`（`FileStore` + `DocumentStore` 解析缓存）、`DocumentViewAccessResolver.IsActiveWorkspaceMember`、受限知识库权限守卫与普通文件可见性（user/workspace/private/deleted） |
| `ArtboardPort` | `internal/domain/workspace/wiring.NewArtboardAdapter` | 新增 `workspace/store.ArtboardStore`（`artboards`、`artboard_pages`、`artboard_rounds`、`artboard_groups`、`artboard_boards`、`artboard_edges`、`artboard_comments`、`files` source=`artboard`、`global_files`）、`TaskStore.FindByReference`、`ProjectStore.FindByReference`、workspace 成员/编辑器权限；完整 14 种 op、引用解析、布局包裹/重叠检查、revision 冲突、journey 锁定与评论线程 |
| `CanvasPort` | `internal/domain/workspace/wiring.NewCanvasAdapter` | 新增 `workspace/store.CanvasStore`（复用 `WorkStore` 的 `works`/`work_versions`，登记 `files` source=`canvas` 与 `global_files`）；`CanvasBlobStore`、`CanvasProjectValidator`、`CanvasFileRefResolver`、`CanvasGuideSource` 为可注入端口 |
| `DashboardPort` | `internal/domain/workspace/wiring.NewDashboardAdapter` | 新增 `workspace/store.DashboardStore`（`dashboards`、`dashboard_items`、`widgets`、`widget_versions`、`widget_runs`）；真实 board/widget/draft/publish/runs 落库与内容哈希 dry-run 发布门；`WidgetRunExecutor`、`WidgetPresetCatalog` 为可注入端口 |
| `A2UIPort` | `wiring.NewDeferredA2UIPort`（默认 fail-closed；可用 `WithA2UIPort` 注入真实实现） | 无 Go 侧 A2UI processor/catalog；所有动作返回 `unavailable` 并说明原因，不伪造校验/渲染结果 |
| `AUVPort` | `wiring.NewDeferredAUVPort`（默认 fail-closed；可用 `WithAUVPort` 注入真实实现） | 无 Go 侧设备 gateway；所有调用返回 `unavailable`，不伪造 argv/exitCode/output |

### 分层与组合根

- `internal/domain/knowledge/wiring`：`NewAttachmentsAdapter`（`WithAttachmentsClock` /
  `WithAttachmentsEmbedding`）。读取前检查 workspace active membership；缺失/不可见文件
  返回 per-file error（工具映射 `not_found`），受限知识库/非成员返回
  `permission_denied`，原始上游错误不外泄。
- `internal/domain/workspace/wiring`：`NewArtboardAdapter` / `NewCanvasAdapter` /
  `NewDashboardAdapter` 及各自选项。artboard 文件字节、canvas blob/前端协议/guide 状态、
  widget sandbox runner/preset catalog 均在端口边界之后；端口缺失时对应动作 fail closed
  （`unavailable`），其余已落库动作仍可工作。
- `internal/domain/integration/tools/wiring`：
  - `WithUI()` 启用第四批六个工具；默认 `NewBuiltinDependencies` / `NewBuiltinTools` /
    `NewRegistry` 仍严格保持首批六工具（LOBE-805 行为不变）。
  - `NewUIBuiltinDependencies(db, opts...)`、`NewUIBuiltinTools(db, opts...)`、
    `NewUIRegistry(db, opts...)` 可单独构造/注册六个 UI 工具；`db == nil` 或显式
    `WithUIPorts` 缺任一端口即返回错误（fail closed）。
  - 可组合选项：`WithUIPorts`、`WithAttachmentsPort`、`WithArtboardPort`、
    `WithCanvasPort`、`WithDashboardPort`、`WithA2UIPort`、`WithAUVPort`、
    `WithArtboardBlobStore`、`WithArtboardFileRefResolver`、`WithArtboardCanvasImporter`、
    `WithCanvasBlobStore`、`WithCanvasProjectValidator`、`WithCanvasFileRefResolver`、
    `WithCanvasGuideSource`、`WithWidgetRunExecutor`、`WithWidgetPresetCatalog`、
    `WithA2UIDeferredReason`、`WithAUVDeferredReason`。
  - `NewBuiltinTools(db, WithUI())` / `NewRegistry(db, WithUI())` 返回首批六工具 + 六个
    UI 工具的 12 工具集合；`WithUIPorts` 必须提供完整非空六端口。

### 逐工具领域映射与延后项

- **attachments**：`GetFileContents` 复用 knowledge 域的解析缓存读取与权限规则；
  `readAttachment` 分页由工具层 `text_window.go` 完成。解析器 worker（worker gRPC）与
  非文本对象读取仍在既有知识入库/文件能力内，不由本批新增。
- **artboard**：10/10 动作落库（含 14 种 op、refs、`wrapBoards` 布局、edge 默认唯一、
  journey finalized 锁定、评论 ask/reply/resolve/list 与 `delivered_at` 标记）；文件
  元数据写 `files`/`global_files`。**延后**：artboard 文件字节对象存储（需注入
  `ArtboardBlobStore`）、`fileRef` 图片解析（`ArtboardFileRefResolver`）、`fromCanvas`
  导入（`ArtboardCanvasImporter`，依赖 canvas 运行时）；未注入时对应动作返回
  `unavailable`。`onWorkRegistration` 仍由上层 Work 装配负责。
- **canvas**：`List` 真实读取 `works`；`Create`/`Update`/`Read` 在注入 blob/validator/
  guide-state 后可完整落库 `works`/`work_versions`/`files`/`global_files`（含 text/base64/
  fileRef、edits 唯一匹配、deletes、`index.html` 与 64 文件/512KB 文本/5MB 单文件/20MB
  总量结构限制）。**延后**：`@lobechat/canvas` 组件/标签全量校验（`CanvasProjectValidator`）、
  对象存储（`CanvasBlobStore`）、`fileRef` 解析（`CanvasFileRefResolver`）、guide 文本与
  会话级已读标记（`CanvasGuideSource`，基线来自 messages plugin state）；未注入时
  create/update/read-guide 返回 `unavailable`。Canvas 发布/部署与 work 卡片注册不在本批。
- **dashboard**：10/10 动作落库；board/widget CRUD、dashboard_items 摆放（200 上限、
  同 board+widget 幂等）、widget_versions 内容哈希去重、dry-run 审批门、`requestPublish`
  的 `hasSucceededRunForContentHash` 发布门、手动首刷与 widget_runs 查询均真实 PG；
  `listDashboards`/`listWidgets` 按 conversation 的 agent/project 层级与 workspace 可见性
  过滤。**延后**：sandbox 执行（`WidgetRunExecutor`）、预设 catalog（`WidgetPresetCatalog`，
  基线脚本/组件在 `packages/widget-spec` 前端侧）；未注入时 `dryRunWidget`/
  `listWidgetPresets` 返回 `unavailable`，发布前无可用 dry-run 时返回
  `failed_precondition`。**差异**：manifest/view 的完整 `@lobechat/widget-spec` JSON
  Schema 校验（仅做 runtime/outputType 枚举、脚本/changeNote 上限与结构校验）、cron
  调度自动采纳/校验（保持既有 schedule 字段，不自动生成 next_run_at）与动态 dry-run
  审批/standing grants 仍延后；`requestPublish` 在无 runner 时仅发布并保持 manual 刷新，
  不伪造首刷状态。
- **a2ui**：四个动作通过 `A2UIPort` 端口接入组合根；因 A2UI catalog/processor 与
  LiveSurface sandbox 属前端协议/外部执行，默认注册为 fail-closed 延迟端口，任何调用
  返回 `unavailable`；可经 `WithA2UIPort` 注入真实实现。React 渲染/Inspector 仍在 SPA。
- **computer-use**：`runCommand` 通过 `AUVPort` 接入；设备能力探测/desktop 或
  `lh connect --auv` 路由、replay 安全由外部 gateway 提供；默认延迟端口在审批通过后
  仍返回 `unavailable`，不伪造 exit code 或 output，可经 `WithAUVPort` 注入真实实现。

### LOBE-810 真实 PG 测试覆盖

新增 `internal/domain/integration/tools/wiring/ui_*_pg_test.go`（继续使用
`lobe_native_integration_tools_wiring_*` 临时库、Goose 全量迁移与退出清理，不触碰
`lobechat_test_hl`）：

- `TestAttachmentsPortRealPG`：解析缓存读取/分页、成员与 viewer 可读、缺失/私有/个人跨
  作用域 NotFound、受限知识库/非成员/缺权限 PermissionDenied、schema 参数校验与
  nil-DB fail-closed。
- `TestArtboardPortRealPG`：任务解析/项目解析/落库、文件写入与 blob/global_files/files
  记录、14 op（addPage/addRound/addGroup/addBoard/addEdge/setCheck/updatePage/
  updateBoard）、refs/布局、revision 冲突、未知 op 目标、list by project/topic、
  write/edit/read file、ask/list/reply/resolve 评论、viewer/非成员权限、finalized journey
  文件锁定、缺 blob 端口 unavailable 与参数校验。
- `TestCanvasPortRealPG`：`works`/`work_versions`/`files`/`global_files` 落库、guide、
  create/read/list/update（write/edit/delete/fileRef）与版本递增、validator 拒绝、
  缺 index.html/坏路径/坏 edit/缺失 canvas/非 owner、权限/非成员、缺失参数，以及未配置
  blob/validator/guide 端口时的 unavailable。
- `TestDashboardPortRealPG`：dashboard/widget/version/run 落库，meta-only 与内容 draft
  （内容哈希去重）、dry-run 审批门与 preview run、publish 审批门/成功发布/首刷 manual
  run/未 dry-run 的 failed_precondition、preset list/create、board 摆放与幂等/new board
  原子创建/未知 widget 不产生 board、updateDashboard 清空描述、project 作用域隔离、
  viewer/非成员/非 owner/缺权限/参数错误与缺失 runner/preset catalog 的 unavailable。
- `TestA2UIAndComputerUseFailClosed`：A2UI 四方法与 AUV 调用 fail-closed、参数错误、
  权限与审批门；`TestCompositionRootPreservesFirstBatchAndAddsUI`：默认六工具/UI nil
  保持、WithUI 12 工具、UI-only 注册、显式端口缺失 fail-closed。

## 验证

```bash
go test -p 1 -count=1 ./internal/domain/integration/...
go test -p 1 -count=1 ./internal/domain/integration/... ./internal/domain/knowledge/... ./internal/domain/workspace/...
go vet ./internal/domain/integration/...
golangci-lint run ./internal/domain/integration/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

`tools` 包测试覆盖：Registry 注册/重复 identifier 与 alias/manifest 校验/列表/查找/
执行/未知工具/未知动作/非法参数/actor/权限与 intervention 元数据/错误分类与脱敏/
panic 恢复/scope 透传；Schema 子集校验；首批六个、第二批十五个、第三批九个与第四批六个
工具的 manifest 完整性、主要动作成功/失败、权限拒绝、非法参数、端口错误分类、审批门、
scope 透传与未支持动作拒绝（含凭据脱敏、activator wire-name/skill fallback、user-interaction
状态机）。第四批新增
`text_window_test.go`、`attachments_test.go`、`a2ui_test.go`、`artboard_test.go`、
`canvas_test.go`、`dashboard_test.go`、`auv_test.go`、`builtins_ui_test.go`，覆盖分页窗口、
十个/五个/四个动作成功与失败、参数与 schema 校验、权限拆分、审批门、错误脱敏、
scope 透传、legacy dashboard alias 与 `NewBuiltinTools`/`NewBuiltinRegistry` 装配。

## Tier 2/3 与网络工具（LOBE-804，独立批次）

- 基线：主线 `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 的
  `refactor/native-backend` HEAD `6d2a5822be9d8ad0f34bced2b966c527311fdfc8`；
  行为冻结基线 `/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）。
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-runner-q`，
  分支 `refactor/native-layer3-integration-tools-runner-q`；未 push。
  交付报告：`BUILTIN_TOOLS_RUNNER_Q_DELIVERY.md`。
- 对照包：`packages/builtin-tool-{remote-device,local-system,claude-code,agent-email,
  mcp-events,cloud-sandbox,browser,image-generation,video-generation,web-browsing,webhook}`。

### 注入端口与执行契约

- `RunnerPort`（`Run` / `Resume` / `Cancel`）：外部 runner 统一契约，承载
  `claude-code`、`cloud-sandbox`、`agent-email`、`mcp-events`、`image-generation`、
  `video-generation`、`webhook` 以及 `web-browsing.search`；请求只带
  `ToolIdentifier` / `Action` / 已验证参数 / `TimeoutMs`，Scope 经独立参数原样透传。
- `DeviceRelayPort`（`Call` / `Resume` / `Cancel`）：设备绑定契约，承载
  `remote-device`、`local-system`、`browser`；`DeviceID` 来自参数或已验证
  `Scope.DeviceID`，browser 会话键为 `topic:<Scope.TopicID>`。不建立真实设备隧道。
- `HTTPPort`（`Do`）+ `SSRFGuard`（`ValidateURL`）：网络工具契约；`web-browsing`
  crawl 先经 `SSRFGuard` 再调用 `HTTPPort`，search 经 `RunnerPort`。复用
  `internal/platform/ssrf` 提供 `NewPlatformSSRFGuard` 适配器，并提供
  `NewHTTPClientPort` / `NewHTTPClientPortWithLimit` 标准库适配器。
- `RunnerResult.Status`：`completed` / `parked` / `waiting` / `timed_out` / `canceled`；
  `ToolOutput` 与 `Execution` 新增可选 `Status` 与 `Parked`。parked/waiting 必须携带
  非空 `Parked.TicketID`，Registry 保证 `Success=false` 且不自动成功；`timed_out`
  与 `canceled` 同样为 `Success=false` 的非成功终态。
- `AsyncTool`：所有 11 个工具实现 `Resume(ctx, scope, ticketID)` 与
  `Cancel(ctx, scope, ticketID)`，路由到注入端口；超时/取消由端口状态机完成，
  执行器不阻塞等待设备/回调，也不做轮询 sleep。
- 组合根装配：`BuiltinDependencies.Tier2` 可选启用 11 个工具；为 nil 时严格保持
  原 6 个 Tier 1 工具行为与既有测试。`NewTier2BuiltinTools` /
  `NewTier2BuiltinRegistry` 缺任一 `Runner`/`DeviceRelay`/`HTTP`/`SSRF` 端口即 loud
  fail；`Tier2Identifiers()` 返回排序后的 11 个 canonical identifier。

### 工具清单与基线映射

| identifier | 动作 | 权限 | Intervention | 端口 |
| --- | --- | --- | --- | --- |
| `lobe-remote-device` | `listOnlineDevices`、`activateDevice` | `device:read` / `device:write` | never | DeviceRelay |
| `lobe-local-system` | `readFile`、`searchFiles`、`moveFiles`、`writeFile`、`editFile`、`runCommand`、`getCommandOutput`、`killCommand`、`grepContent`、`globFiles`（10） | `local-system:read` / `local-system:write` | pathScopeAudit 动作静态化为 `required/pathScopeAudit`；`runCommand` 为 `required/shellCommandApproval`；其余 never | DeviceRelay |
| `claude-code` | `Agent`、`askUserQuestion`、`Bash`、`Edit`、`EnterWorktree`、`ExitWorktree`、`Glob`、`Grep`、`Monitor`、`Read`、`ScheduleWakeup`、`SendMessage`、`Skill`、`TaskCreate`、`TaskGet`、`TaskList`、`TaskOutput`、`TaskStop`、`TaskUpdate`、`TodoWrite`、`ToolSearch`、`WebFetch`、`WebSearch`、`Write`（24） | `claude-code:read` / `claude-code:write` | 执行/变更动作 `required/claudeCodeExecution`，`askUserQuestion` 为 `required/userQuestion`，其余 never | Runner（WebFetch 先经 SSRF） |
| `builtin-agent-mail` | `listMailboxes`、`createMailbox`、`readInbox`、`searchMessages`、`readMessage`、`readThread`、`sendMessage`、`waitForMessage`（8） | `agent-email:read` / `agent-email:write` | `createMailbox`/`sendMessage` 为 `always/agentEmailOutboundAudit`，其余 never | Runner |
| `lobe-mcp-events` | `listEventTypes`、`subscribeEvent`、`listSubscriptions`、`renameSubscription`、`checkSubscription`、`unsubscribeEvent`（6） | `mcp-events:read` / `mcp-events:write` | `subscribeEvent`/`unsubscribeEvent` 为 `required/mcpEventsSubscription`，其余 never | Runner |
| `lobe-cloud-sandbox` | `executeCode`、`listFiles`、`readFile`、`searchFiles`、`moveFiles`、`writeFile`、`editFile`、`runCommand`、`getCommandOutput`、`killCommand`、`grepContent`、`globFiles`、`exportFile`、`analyzeStorage`、`deleteFiles`（15） | `cloud-sandbox:read` / `cloud-sandbox:write` | `executeCode`/`moveFiles`/`writeFile`/`editFile`/`runCommand` 为 `required/sandboxOperation`；`deleteFiles` 为 `always/cloudSandboxDeleteAudit`；其余 never | Runner |
| `lobe-browser` | `navigate`、`snapshot`、`click`、`fill`、`press`、`scroll`、`setViewport`、`screenshot`、`readPage`（9） | `browser:read` / `browser:control` | never | DeviceRelay |
| `lobe-image-generation` | `listImageModels`、`getImageModelParameters`、`generateImage`、`getImageGenerationStatus`（4） | `image-generation:read` / `image-generation:write` | never | Runner |
| `lobe-video-generation` | `listVideoModels`、`getVideoModelParameters`、`generateVideo`、`getVideoGenerationStatus`（4） | `video-generation:read` / `video-generation:write` | never | Runner |
| `lobe-web-browsing` | `search`（`maxCallsPerOperation: 10`）、`crawlSinglePage`、`crawlMultiPages`（3） | `web-browsing:read` | never | Runner（search）/ HTTP + SSRF（crawl） |
| `lobe-webhook` | `listWebhooks`、`createWebhook`、`updateWebhook`、`setWebhookRoute`、`removeWebhookRoute`、`sendTestWebhook`、`listWebhookCalls`、`deleteWebhook`（8） | `webhook:read` / `webhook:write` | 变更动作 `required/webhookManagement`，读取 never | Runner |

### 参数校验与差异

- 执行器只做参数语义校验、路由与结果映射：必填字符串非空、合法 http(s) URL
  （拒绝 userinfo）、ISO-8601 `since`/`until`、timeout/waitTimeout/limit/poll 等数值
  归一到基线范围（get 类 schema bounds 越界仍由 Registry schema 返回
  `invalid_arguments`）、browser 必须有 `Scope.TopicID`、video `endImageUrl` 依赖
  `imageUrl`、webhook update 至少一个变更字段、Claude Code 参数别名/互斥与
  `ScheduleWakeup.delaySeconds` clamp 到 [60,3600]。
- 动态审批策略（`local-system` pathScopeAudit、`cloud-sandbox deleteFiles`、
  `agent-email createMailbox/sendMessage`）在静态 `InterventionPolicy` 中映射为
  `required`/`always` + 原审批 type；动态 resolver 的 safe/out-of-scope 判定留给后续
  gateway/组合根，本包不假装已执行动态判定。
- `claude-code` 基线包无 `manifest.ts`（仅有 `types.ts` 的 `ClaudeCodeApiName`/参数
  类型），本包据其动作与参数类型补出 24 动作契约 manifest；具体 CC 进程/协议执行
  留给 RunnerPort。
- 图像/视频生成只交付模型目录、参数查询、生成与状态查询契约；等待/长耗时由
  RunnerPort 返回 parked/waiting/timed_out，工具不等待真实 provider。
- 错误仍由 Registry 统一分类与脱敏：端口未知错误 -> `internal` + 固定消息；SSRF
  拒绝 -> `permission_denied` 固定消息且不泄漏解析/策略细节；HTTP 非 2xx 仅返回
  状态码固定错误、不回显 body。

### 未实现项

- 不实现真实 `lobe-gateway`、设备隧道、远程 Stdio 进程、Playwright/容器 Runner、
  cloud sandbox 执行器、S3/OAuth、真实 SMTP/IMAP、图片/视频 provider 生成、Webhook
  HTTP receiver/wake 调度或 MCP server 订阅握手；全部由后续装配注入端口实现。
- 不实现动态审批 resolver、重试/轮询 worker、持久化 parked ticket 状态机；本包只
  定义并测试可注入的端口/AsyncTool 契约。
- 不提供真实 HTTP 外部网络访问；测试使用 fake runner/relay/SSRF 与本地
  `httptest.Server`，不访问外网。
- 不新增 proto/ConnectRPC、数据库迁移、Node/packages 改动或 `cmd/lobe-core` 装配。

### 测试覆盖

- `tier2_manifest_test.go`：11 工具注册排序、anchor/canonical identifier、全部动作
  清单、schema 可序列化、权限非空、intervention、maxCalls、必需端口缺失、UI/Tier2
  nil 保留必需 Tier 1 工具、`NewBuiltinTools` 41 工具。
- `tier2_runtime_test.go`：11 工具经 Runner/Relay 路由与 scope 透传、权限/actor/
  审批门、parked/waiting/timed_out 状态不自动成功、Resume/Cancel、无效 parked、
  端口 deadline 分类、错误脱敏与 sentinel 分类、逐工具非法参数、SSRF 拒绝且不调用
  Runner/HTTP、HTTP/SSRF 本地测试服务器与 search 路由、平台 SSRF 适配器。

### LOBE-805 wiring 测试覆盖

panic 恢复/scope 透传；Schema 子集校验；六个工具各自成功与失败路径（含 permission、
invalid arguments、端口错误分类、goal 审批门与 legacy alias）。`tools/wiring` 额外覆盖
真实 PG 的五类领域适配器、组合根 fail-closed、六个工具注册及 calculator 无领域端口执行。

## 第二批真实领域适配器与组合根（LOBE-808）

- 基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 的
  `refactor/native-backend` HEAD `c00222018c004d63433e8b76f6635ab235ab3723`。
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-wiring-agent-t`，
  分支 `refactor/native-layer3-integration-tools-wiring-agent-t`；未 push。交付报告见
  `BUILTIN_TOOLS_WIRING_AGENT_T_DELIVERY.md`。
- 适配器按限界上下文落在各自 `wiring` 包，`integration/tools/wiring` 只负责组合；
  不直接跨域导入 store/app。

### 适配器与领域服务映射

| Port | 真实适配器 | 复用的领域能力 / 持久化 |
| --- | --- | --- |
| `WorkPort` | `workspace/wiring.NewWorkAdapter` | `WorkStore`（`works`/`work_versions`、资源唯一、版本化、软删与引用保护） |
| `ProjectPort` | `workspace/wiring.NewProjectAdapter` | `ProjectStore`/`ProjectWorkingDirectoryStore`（`projects`/`project_working_directories`/`environments`）、`conversation/wiring.ProjectTopicAdapter`（`topics.metadata` 待切换目标）、`integration/wiring.DeviceAdapter`（`devices` 可选设备） |
| `AgentBuilderPort` / `AgentManagementPort` | `agent/wiring.NewAgentBuilderAdapter` / `NewAgentManagementAdapter` | `AgentService`/`AgentStore`（`agents` CRUD、可见性、编辑/删除权限、复制）、`model/wiring.ProviderCatalog`（`ai_providers`/`ai_models`）、`integration/wiring.PluginAdapter`（`user_installed_plugins`） |
| `AgentDocumentsPort` | `agent/wiring.NewAgentDocumentsAdapter` | `AgentDocumentStore`（`agent_documents` 联表 `documents`）、`CountChildrenByParent`、`documents.parent_id` 树移动/循环保护、软删级联 |
| `AgentSignalPort` | `integration/tools/wiring.newAgentSignalAdapter` | `integration/wiring.SkillsAdapter`（`agent_skills`/`agent_skill_versions` 管理技能）、`knowledge/wiring.MemoryAdapter`（`user_memories*`）、`agent/wiring.AgentSignalProposalAdapter`（`briefs` 中 `agent-signal:nightly-review` 提案） |
| `GroupAgentBuilderPort` | `agent/wiring.NewGroupAgentBuilderAdapter` | `ChatGroupStore`（`chat_groups`/`chat_groups_agents`、supervisor/成员/可见性与编辑守卫）、`AgentService`、provider/plugin 端口 |
| `GroupManagementPort` | `agent/wiring.NewGroupManagementAdapter` | `ChatGroupStore` 成员/组长校验后转发可注入的 `GroupDispatchRuntime`（AgentRuntime 延后） |
| `LobeAgentPort` | `integration/tools/wiring.newLobeAgentAdapter` | `knowledge/wiring.PlanDocumentAdapter`（`documents` 中 `agent/plan`）+ `conversation/wiring.TopicDocumentAdapter`（`topic_documents`）+ 计划 metadata 中的 todos；其余动作走可注入 runtime 端口 |
| `SkillsPort` | `integration/wiring.NewSkillsAdapter` | `SkillService`/`SkillStore`（`agent_skills`/`agent_skill_versions`/资源文件、版本发布、名称与文件校验）+ 可选 `SkillRunner` |
| `SkillStorePort` | `integration/wiring.NewSkillStoreAdapter` | 仅可注入 `SkillMarket`（市场搜索/导入延后）；未配置时显式 `unavailable`，不发网络请求 |
| `SkillMaintainerPort` | `integration/wiring.NewSkillMaintainerAdapter` | `SkillService` 管理技能列表/读取/创建/发布版本/重命名 + `agent/wiring.SkillDocumentAdapter`（源文档转技能并软删） |

### 可组合构造函数与 fail-closed

保留既有首批六工具行为：

- `NewBuiltinDependencies(db, opts...)`、`NewBuiltinTools(db)`、`NewRegistry(db)` 仍只装配首批
  六个工具（`lobe-calculator`、`lobe-knowledge-base`、`lobe-user-memory`、`lobe-message`、
  `lobe-task`、`builtin-goal`），行为与既有测试不变。
- 新增 `SecondBatchDependencies` 与 `NewSecondBatchDependencies(db, opts...)`：构造 12 个
  第二批端口适配器；`db == nil` 或任一适配器为空即返回错误。
- 新增 `NewSecondBatchBuiltinTools` / `NewSecondBatchRegistry`：装配第二批 15 个工具
  （12 个包 + Agent Signal 四模式）。
- 新增 `NewAllBuiltinTools` / `NewAllRegistry`：组装首批 6 + 第二批 15，共 21 个工具；
  `NewAllRegistry` 保留 legacy alias `lobe-skills` 等查找。
- 可注入的延后能力（缺省 fail-closed，不注册假实现）：
  `WithAgentMarketToolSearcher`、`WithAgentCallRuntime`、`WithGroupDispatchRuntime`、
  `WithSkillRunner`、`WithSkillMarket`、`WithLobeAgentRuntime`、`WithLiteXMLNodeEditor`。

### 各工具真实 PG 动作与延后项

- **lobe-work**：`createWork`、`updateWork`、`deleteWork` 全部真实 PG。collection 的图片列表、
  cover 与 `agentEditable` 标记存储于 metadata；link 以 `(user, topic, canonical URL)` 复用并追加版本；
  generation/file 引用解析仍留待文件域适配器，未解析引用按传入值保存。
- **lobe-agent-builder**：`getAvailableModels`（真实 PG provider/model 目录）、`installPlugin`
  （写 `user_installed_plugins` + `agents.plugins`）、`updateConfig`（含 plugin toggle、
  editorData 清理与配置/元数据归一）、`updatePrompt` 为真实 PG；`searchMarketTools` 经
  `MarketToolSearcher` 延后，缺省返回 `unavailable`。
- **lobe-agent-documents**：`createDocument`、`listDocuments`、`readDocument`、
  `replaceDocumentContent`、`removeDocument`（含 withChildren 递归软删）、`renameDocument`、
  `copyDocument`、`createFolder`、`moveDocuments`（含父子循环保护与 unchanged/failed 状态）、
  `updateLoadRule` 为真实 PG；`modifyNodes` 依赖 Lexical/LiteXML 无头编辑器 worker，经
  `LiteXMLNodeEditor` 延后，缺省 `unavailable`。文档当前在 Go 侧以 Markdown/plain 内容读写，
  `readDocument` 的 XML 格式回退到内容文本；`currentTopic` 过滤已下推 SQL 元数据条件，分页/
  总数语义与基线一致。
- **lobe-agent-management**：`createAgent`、`updateAgent`、`deleteAgent`、
  `getAgentDetail`、`duplicateAgent`、`installPlugin`、`updatePrompt`、`searchAgent`
  （`user`/`all` 本地范围）为真实 PG；`searchMarketTools`（市场）与 `searchAgent` 的
  `market` 来源延后；`callAgent` 经 `AgentCallRuntime` 延后。
- **agent-signal 四模式**：`listManagedSkills`、`getManagedSkill`、`writeMemory`、
  `createSkillIfAbsent`、`replaceSkillContentCAS`（内容 hash/version CAS）、
  `listSelfReviewProposals`、`readSelfReviewProposal`、`createSelfReviewProposal`、
  `refreshSelfReviewProposal`、`supersedeSelfReviewProposal`、`closeSelfReviewProposal`
  为真实 PG；`recordSelfReviewIdea` / `recordReflectionIdea` / `recordSelfFeedbackIntent`
  保持工具既有回显语义（不写库）。
- **lobe-group-agent-builder**：`getAgentInfo`、`searchAgent`、`createAgent`、
  `createGroup`（含可选 supervisor 虚拟 agent 与 membership）、`batchCreateAgents`、
  `inviteAgent`、`removeAgent`（保护 supervisor）、`getAvailableModels`、
  `installPlugin`（定位 supervisor/scope agent）、`updateConfig`、`updateAgentPrompt`、
  `updateGroup`、`updateGroupPrompt` 为真实 PG；`searchMarketTools` 延后。群组创建与
  agent 创建跨 store，失败时补偿硬删新建 agent 并回滚新建 group；批量创建失败回滚本批
  新建 agents。
- **lobe-group-management**：`speak`、`broadcast`、`executeAgentTask`、
  `executeAgentTasks` 先在真实 PG 校验群组/成员，再转发 `GroupDispatchRuntime`；
  缺省 `unavailable`。`vote` 经 `GroupManagementAdapter.Vote` 持久化 pending signal。
- **lobe-agent**：`createPlan`、`updatePlan`、`createTodos`、`updateTodos`、`clearTodos`
  真实 PG（`documents` `agent/plan` + `topic_documents` + metadata.todos；
  创建 todos 前必须已有 plan，否则 `failed_precondition`）；`analyzeMedia`、
  `askUserQuestion`、`callSubAgent`、`cancelSubAgent`、`vent` 分别经 `LobeMediaAnalyzer`、
  `LobeUserQuestioner`、`LobeSubAgentRuntime`、`LobeVentRecorder` 延后。
- **builtin-skills**：`activateSkill`、`readReference`、`listSkills`、`getSkill`、
  `createSkill`、`updateSkill` 真实 PG；`runCommand`、`getCommandOutput`、`execScript`、
  `exportFile` 经 `SkillRunner` 延后（缺省 `unavailable`），不启动进程。
- **lobe-skill-store**：`searchSkill`、`importFromMarket`、`importSkill` 全部经
  `SkillMarket` 延后（缺省 `unavailable`），不发起外部网络请求。
- **lobe-skill-maintainer**：`listSkills`、`getSkill`、`createSkill`、
  `replaceSkillIndex`、`renameSkill` 真实 PG（`agent_skills` 管理技能 + 版本/资源）；
  `sourceAgentDocumentId` 通过 `SkillDocumentAdapter` 更新文档 metadata 并软删；
  旧式 `skills/bundle` 文档技能不迁移、不列出（以 registry 为权威）。
- **builtin-project**：`listRunners`、`getEnvironment`、`updateEnvironment`、
  `addRunner`、`removeRunner`、`reorderRunners`、`switchRunner`、
  `switchToPersonalDevice` 全部真实 PG（`project_working_directories`、`environments`、
  `topics.metadata`、`devices`）。`sandbox` runner 固定置于末尾，不持久化 sandbox 排序；
  设备在线状态由 `devices.last_seen_at` 5 分钟窗口推断，设备网关的 `statPath` 可达性探测延后；
  `addRunner` 拒绝 workspace 下的个人设备，`switchToPersonalDevice` 仅接受个人设备。

### 真实 PG 测试

位于 `internal/domain/integration/tools/wiring`，沿用 `lobe_native_integration_tools_wiring_*`
临时库和 Goose 迁移，退出时 DROP 并校验同前缀无残留，不触碰 `lobechat_test_hl`：

- `second_batch_work_project_pg_test.go`：构造器 fail-closed、21 工具与 legacy alias 注册、
  Work 3 动作/版本/幂等/权限/NotFound/跨 workspace 拒绝、Project 8 动作/环境配置/runner/
  topic 待切换/个人设备/viewer 拒绝/NotFound/非法路径。
- `second_batch_agent_pg_test.go`：Agent Builder/Management 创建/查询/更新/复制/删除/
  provider 模型/插件安装/市场与运行时 unavailable/viewer 拒绝/NotFound/审批门；
  Agent Documents 11 动作中的真实 PG 动作、folder/copy/move/loadRule/withChildren 软删、
  viewer 拒绝、NotFound、`modifyNodes` unavailable。
- `second_batch_group_signal_pg_test.go`：Group Agent Builder 14 动作、审批门、
  supervisor/成员写入、viewer 拒绝、NotFound、market unavailable；Group Management
  成员校验/四动作转发/`vote` 持久化/显式 voter 校验/群组缺失；Agent Signal 管理技能、CAS、
  memory、proposal 全生命周期、NotFound 与 review operation 前置条件。
- `second_batch_lobe_skills_pg_test.go`：Lobe Agent 计划/todos/运行时 unavailable/
  参数与状态前置；Skills 6 个 PG 动作 + 4 个命令/导出 unavailable + viewer/NotFound；
  Skill Store 三动作 unavailable；Skill Maintainer 5 动作 + 源文档转换与 NotFound。

### 差异与缺口（LOBE-808）

- 未新增 ConnectRPC/proto、未接入 gateway/外部网络、未在 `cmd/lobe-core` 装配。
- AgentRuntime/工作流/市场/sandbox 命令/媒体理解/用户提问/子 Agent/vent/LiteXML 编辑器
  全部通过显式端口延后并 fail-closed，不伪装成功。
- 群组创建/批量创建、notebook 创建与 plan/topic_documents 关联失败已加入跨 store 补偿
  （hard delete 新建行/关联），仍非单事务原子提交。
- Agent Documents 不生成 Lexical editorData/LiteXML 快照，`modifyNodes` 延后；
  `currentTopic` 过滤已下推 SQL 并修复分页语义。
- Group Management 只做成员校验与派发端口转发，不实现 K=N barrier、supervisor 恢复。
- Project 不调用 device gateway `statPath`，在线状态按 `last_seen_at` 启发式判定；
  sandbox runner 排序不持久化。
- Skill Store 全部延后，Skill legacy 文档 bundle 不迁移；Skills/Agent Signal 不发外部网络。


## 第十七批应用层收尾（LOBE-827）

- `lobe-group-management.vote` 校验 question/options（id 唯一）与 voterAgentIds（默认组内
  enabled 成员），通过 `GroupManagementAdapter.Vote` 写入 `signals` pending 记录并返回
  `voteId`；真实成员投票分发/tally 仍依赖 AgentRuntime（L4+）。
- 群组创建/批量创建、`NotebookAdapter.CreateDocument`、`PlanDocumentAdapter.CreatePlan`
  增加跨 store 失败补偿（硬删新建 agent/group、删除文档及 topic/task 关联）。
- `lobe-agent-documents` `currentTopic` 过滤下推到 SQL 避免分页后过滤；Work 删除引用检查
  覆盖 `agent_delivery_works`。`AgentDocuments` LiteXML/Lexical 快照编辑仍按原契约延后。

## L4A-4 运行期动作补齐（LOBE-840）

本批次把依赖 AgentRuntime / 本地市场 / 本地存储的 Tier 1 动作接线到可注入端口，
能在无外部服务前提下落地的实现直接落地，其余保持 fail-closed：

### 逐项映射

| 工具 / 动作 | 本轮实现 | 未注入/外部依赖时 |
| --- | --- | --- |
| `lobe-agent-builder.searchMarketTools`、`lobe-agent-management.searchMarketTools`、`lobe-group-agent-builder.searchMarketTools` | `integration/wiring.LocalMarketCatalog`（本地 JSON/内存目录，无网络，按 query/category/pageSize 过滤）；经 `WithAgentMarketToolSearcher` 或 assembly `WithMarketCatalog` 注入 | `unavailable`（保持 fail-closed） |
| `lobe-agent-management.callAgent` | `agent/runtimebridge.Dispatcher`：校验 agent 可见性、读取 model/provider、创建 topic；`runInBackground` 走 `Invoker.Start`，否则 `Invoker.Invoke` | 未注入 `Invoker` 时 `unavailable` |
| `lobe-group-management.speak` / `broadcast` / `executeAgentTask` / `executeAgentTasks` | 同一 `Dispatcher`：复核群组成员与 enabled 状态、为成员创建带 `group_id` 的 topic 并启动 operation，返回 `started/deferred` receipt | 未注入 `Invoker` 时 `unavailable`；`vote` 保持既有 PG pending signal |
| `lobe-skill-store.searchSkill` / `importFromMarket` / `importSkill` | `LocalMarketCatalog` 实现 `SkillMarket`：搜索本地目录；`importFromMarket` 将携带 `SKILL.md` 内容的条目写入真实 `agent_skills`（幂等，重复导入返回 `already_installed`）；`importSkill` 仅允许匹配本地目录 `sourceUrl` 的 http(s) URL | 未知 URL / 无内容 / 无 DB 时 `unavailable` 或 `failed_precondition`，不访问网络 |
| `lobe-creds.initiateOAuthConnect` | `agent/wiring.LocalOAuthConnector`：从 `user_connectors` 读取连接状态（按 scope/visibility），按配置的 provider authorize URL + client id 生成带 `state` 的授权 URL | 未注入 `WithCredsOAuthConnector` 或 provider 未配置时 `unavailable`；Composio / `injectCredsToSandbox` / `ListCredKeys` / `CheckDeviceCredential` 仍 fail-closed |
| `lobe-a2ui.renderUI` / `readCardDocs` | 默认 `NewLocalA2UIPort(nil)`：本地校验 A2UI 1.0 `createSurface`/`updateComponents`/`updateDataModel` 消息序列（未知 surface、缺组件、多个 message 等返回 `invalid_arguments`）并提供内置组件文档 | `createLiveSurface` / `repairLiveSurfaceScript` 需注入 `A2UISandbox`（`WithA2UISandbox`），否则 `unavailable`；显式 `WithA2UIDeferredReason` 仍整体 deferred |
| `lobe-computer-use.runCommand` | 新增 `DeviceAUVPort`（`WithAUVDispatcher` / assembly `WithAUVDispatcher`）校验 `invoke` 前缀并转发设备 dispatcher；非零退出码携带 `AUVCommandError` | 默认仍为 deferred `unavailable`（无 device gateway） |
| `builtin-canvas.readCanvasGuide` / `createCanvas` / `updateCanvas` | 默认装配 `BuiltinCanvasGuideSource`（内置 guide，`topics.metadata.canvasGuideRead` 记录已读）与 `BasicCanvasProjectValidator`（index.html、相对路径、体积、JSON、禁止远程资源/网络调用）；`WithLocalBlobDir` 提供本地文件系统 blob store | 未配置 blob store 时对象存储相关动作 `unavailable`；`fileRef` 解析仍 fail-closed |
| `builtin-artboard` 文件读写 | 同一 `LocalFileBlobStore`（hash key，原子写）经 `WithLocalBlobDir` / `WithArtboardBlobStore` 接入 | 未配置 blob store 或 `fileRef` 解析器时 `unavailable` |
| `builtin-dashboard.requestPublish` | 既有真实 PG 实现不变（审批 + dry-run + 首跑手动执行）；本轮补充回归覆盖 | 无 widget runner 时仍发布并跳过首跑（既有行为） |
| `lobe-agent-documents.modifyNodes` | 保持注入 `LiteXMLNodeEditor`（assembly `WithLiteXMLNodeEditor`） | 未注入时 `unavailable` |
| `lobe-agent.*` 运行期动作（`analyzeMedia` / `askUserQuestion` / `callSubAgent` / `cancelSubAgent` / `vent`） | 保持注入 `LobeRuntimePorts` | 未注入时 `unavailable` |
| `builtin-skills.runCommand` / `getCommandOutput` / `execScript` / `exportFile` | 保持注入 `SkillRunner`（assembly `WithSkillRunner`） | 无 sandbox runner 时 `unavailable` |
| Tier 2/3 11 工具 | 不变，仍不注册（`unknown_tool`） | L4B-2 处理 |

### 装配扩展点（`internal/edge/assembly`）

- `WithAgentInvoker(runtimebridge.Invoker)`：注入后自动为 `callAgent` 与 group dispatch
  构造 `runtimebridge.Dispatcher`；`Runtime.AgentInvoker()` 可查询。
- `WithMarketCatalog(catalog)` / `WithAgentMarketToolSearcher` / `WithSkillMarket`。
- `WithSkillRunner`、`WithCredsOAuthConnector`、`WithA2UISandbox`、`WithAUVDispatcher`、
  `WithLiteXMLNodeEditor`。
- `WithLocalBlobDir(dir)`：为 artboard/canvas 同时配置 `LocalFileBlobStore`；
  `WithArtboardBlobStore` / `WithCanvasBlobStore` / `WithCanvasGuideSource` /
  `WithCanvasProjectValidator` 可逐项覆盖。
- 默认（全部不注入）仍保持 callAgent/group/Skills 命令/Composio/live surface/AUV/
  fileRef/modifyNodes 等动作 fail-closed（`unavailable`），不伪造成功。

### L4A-4 测试覆盖

位于 `internal/domain/integration/tools/wiring/runtime_tier1_pg_test.go`（真实 PG 17，
沿用 `lobe_native_integration_tools_wiring_*` 临时库）与
`internal/edge/assembly/runtime_tools_pg_test.go`：

- 本地 A2UI：默认 `renderUI`/`readCardDocs` 成功、非法消息 `invalid_arguments`、
  live surface 无 sandbox `unavailable`；注入 sandbox 后 live surface 成功；
- `DeviceAUVPort`：注入 dispatcher 后成功转发、非零退出码失败、未注入 fail-closed；
- `LocalMarketCatalog`：`searchMarketTools`、`searchSkill`、`importFromMarket`
  持久化真实 `agent_skills` 并可重复导入、`importSkill` 命中本地目录 URL，
  未命中 URL 返回 `unavailable`；
- `LocalOAuthConnector`：authorize URL 参数完整；`user_connectors` private 连接仅对
  所属用户返回 already connected，另一用户不可见；未配置 provider fail-closed；
- 本地 canvas：先读 guide 才能创建（未读 `failed_precondition`）、内置 guide 落库
  `canvasGuideRead`、本地 blob store 写入磁盘、远程资源/缺 index.html 拒绝；
- assembly：`WithAgentInvoker` + `WithMarketCatalog` + `WithLocalBlobDir` 后
  `callAgent`、`searchMarketTools`、`readCanvasGuide` + `createCanvas` 通过
  `Runtime.ToolRegistry()` 端到端成功。

## L4B-2 gateway 真实端口（LOBE-842）

Tier 2/3 11 个工具的端口契约保持不变；真实组合根移至 `internal/gateway/tools`（`Bundle`/`Service`）：

- `HTTPRunner`（`RunnerPort`）：外部 runner HTTP `/run` `/resume` `/cancel` 客户端，parked/waiting 自动生成/更新 Ticket，
  未配置 endpoint fail-closed `unavailable`；
- `DeviceRelay`（`DeviceRelayPort`）：经 L4B-1 device 隧道 `DeviceCaller`/`RegistryDeviceCaller` 路由 remote-device/local-system/browser，
  离线/断连返回 parked ticket，支持 Resume/Cancel；
- `NewHTTPDeps`（`HTTPPort` + `SSRFGuard`）：`platform/ssrf` + `NewHTTPClientPortWithLimit`，crawl 前先验证 URL；
- `Service`：动态审批（`ApprovalResolver` -> approved/denied/pending）与 `MemoryTicketStore` parked ticket 生命周期；
  `DecisionApproval` 批准后执行原调用，拒绝/取消返回 canceled，过期返回 timed_out。
- 测试见 `internal/gateway/tools/bundle_test.go`，全部使用本地 fake HTTP/device，不访问外网。
