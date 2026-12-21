# integration/tools — ToolRegistry 与 Tier 1 Builtin Tools（spec §6.5）

本包实现 `integration.ToolRegistry` 与进程内原生 Go Tier 1 工具。首批（LOBE-797）：
`lobe-calculator`、`lobe-knowledge-base`、`lobe-user-memory`、`lobe-message`、
`lobe-task`、`builtin-goal`（legacy alias `lobe-goal`）。第三批（LOBE-802）：
`lobe-notebook`、`lobe-page-agent`、`lobe-brief`、`lobe-verify`、
`lobe-acceptance-evidence`、`lobe-self-feedback-intent`、`lobe-activator`、
`lobe-creds`、`lobe-user-interaction`。

## 基线

- 冻结行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）。
- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  `refactor/native-backend` HEAD `b1258adbb883ad7c4c02cef0f00a926326dab012`。
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-l`，
  分支 `refactor/native-layer3-integration-tools-l`；未 push。
- 对照包：`packages/builtin-tool-{calculator,knowledge-base,memory,message,task,goal}`。
  各包只提供 manifest/types；执行器语义对照
  `apps/server/src/services/toolExecution/serverRuntimes/*` 与对应 `ExecutionRuntime`。
- 第三批交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-content-o`，
  分支 `refactor/native-layer3-integration-tools-content-o`，从主线
  `refactor/native-backend` HEAD `6d2a5822be9d8ad0f34bced2b966c527311fdfc8` 创建；未 push。
  对照包：`packages/builtin-tool-{notebook,page-agent,brief,verify,acceptance-evidence,self-iteration,activator,creds,user-interaction}`
  与 `apps/server/src/services/toolExecution/serverRuntimes/{notebook,pageAgent,brief,verifyResult,acceptanceEvidence,selfFeedbackIntent,activator,creds,userInteraction}.ts`。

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
- Scope 透传：`Scope{UserID, WorkspaceID, AgentID, TopicID, TaskID, MessageID,
  OperationID, Permissions}` 经 `Invocation.Scope` 原样传给执行器/端口；身份不从工具参数
  读取。
- 权限声明：`calculator:use`、`knowledge-base:read|write`、`memory:read|write`、
  `message:read|write`、`task:read|write`、`goal:write`。所有 action 默认
  intervention mode=`never`；仅 `builtin-goal.createGoal` 对齐基线
  `humanIntervention: 'always'`，审批类型 `goal_creation`。

## 领域 Ports

执行器不直接访问任何 store；所有持久化/外部能力通过本包定义的端口注入，由组合根
（后续 `cmd/lobe-core` 装配）提供实现：

- `KnowledgeBasePort`：资源库文件列表/详情、知识库列表/查看、搜索、受限读取、
  知识库与文档创建/更新/删除、文件关联增删。
- `MemoryPort`：记忆搜索/分类法查询、context/activity/identity/preference 添加、
  identity 更新与删除。
- `MessagePort`：平台消息发送/读取/编辑/删除/搜索、reaction、pin、thread。
- `TaskPort`：任务创建/列表/查看/编辑/状态更新/删除、评论增改删、workspace 成员列表。
- `GoalPort`：goal graph 创建 + 首轮 coordinator 调度。
- `BuiltinDependencies` / `NewBuiltinTools` / `NewBuiltinRegistry`：缺任一必需端口即
  失败，不注册不可用的空壳工具。

## 首批工具与基线动作映射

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
    具体结果由注入的领域端口做权限/可见性校验与投影；本包不含真实 PG 适配器。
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

## 未实现项（后续批次）

- 其余 builtin-tool 包（含 Tier 1 其余领域/网络类、Tier 2 gateway runner、Tier 3
  外部 runner、MCP Client/Elicitation 等）未注册；详见交付报告清单。
- 第三批中依赖 AgentRuntime/外部服务/客户端渲染的动作延后项见上方“第三批逐工具差异 /
  延后项”，均以端口 + fake 测试承接，不伪装实现。
- 未提供真实领域服务/PG 适配器（`KnowledgeBasePort` 等）与 `cmd/lobe-core` 装配；
  端口实现留给主线装配批次。因此本包测试使用 fake ports；真实 PG 临时库验证由现有
  集成域 store/api 测试在同门禁中覆盖。
- 未新增 ConnectRPC proto 或 handlers；未触碰 gateway/外部 runner/真实网络。
- 未对 gateway/外部 Runner/真实网络做任何调用。

## 验证

```bash
go test -p 1 -count=1 ./internal/domain/integration/...
go vet ./internal/domain/integration/...
golangci-lint run ./internal/domain/integration/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

`tools` 包测试覆盖：Registry 注册/重复 identifier 与 alias/manifest 校验/列表/查找/
执行/未知工具/未知动作/非法参数/actor/权限与 intervention 元数据/错误分类与脱敏/
panic 恢复/scope 透传；Schema 子集校验；首批六个工具与第三批九个工具各自成功与失败
路径（含 manifest、permission、invalid arguments、intervention 审批门、端口错误分类与
脱敏、凭据脱敏、scope 透传、activator wire-name/skill fallback、user-interaction 状态机）。
