# integration/tools — ToolRegistry 与 Tier 1 Builtin Tools（spec §6.5）

本包实现 `integration.ToolRegistry` 与第一批进程内原生 Go Tier 1 工具：
`lobe-calculator`、`lobe-knowledge-base`、`lobe-user-memory`、`lobe-message`、
`lobe-task`、`builtin-goal`（legacy alias `lobe-goal`），以及第四批 UI / 产物协议工具：
`lobe-a2ui`、`builtin-artboard`、`lobe-canvas`、`builtin-dashboard`（legacy alias
`lobe-dashboard`）、`lobe-attachments`、`lobe-computer-use`。

## 基线

- 冻结行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）。
- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  `refactor/native-backend` HEAD `b1258adbb883ad7c4c02cef0f00a926326dab012`。
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-l`，
  分支 `refactor/native-layer3-integration-tools-l`；未 push。
- 对照包：`packages/builtin-tool-{calculator,knowledge-base,memory,message,task,goal}`。
  各包只提供 manifest/types；执行器语义对照
  `apps/server/src/services/toolExecution/serverRuntimes/*` 与对应 `ExecutionRuntime`。
- 第四批基线（LOBE-803）：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  `refactor/native-backend` HEAD `6d2a5822be9d8ad0f34bced2b966c527311fdfc8`。
  交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-ui-p`，
  分支 `refactor/native-layer3-integration-tools-ui-p`；未 push。
- 第四批对照包：`packages/builtin-tool-{a2ui,artboard,canvas,dashboard,attachments,auv}`，
  执行语义对照各包 `src/ExecutionRuntime/*`、`@lobehub/a2ui/processor`、
  `apps/server/src/services/toolExecution/serverRuntimes/{a2ui,attachments,auv}.ts` 与
  `packages/prompts/src/textWindow`。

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

## 未实现项（后续批次）

- 其余 builtin-tool 包（Tier 1 其余领域/内容/网络类、Tier 2 gateway runner、Tier 3
  外部 runner、MCP Client/Elicitation 等）未注册；详见交付报告清单。第四批六个 UI /
  产物协议工具的 manifest 与执行器已交付，但真实服务适配器、`cmd/lobe-core` 装配与
  SPA/前端渲染联动不在本批范围。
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
panic 恢复/scope 透传；Schema 子集校验；六个工具各自成功与失败路径（含 permission、
invalid arguments、端口错误分类、goal 审批门与 legacy alias）。第四批新增
`text_window_test.go`、`attachments_test.go`、`a2ui_test.go`、`artboard_test.go`、
`canvas_test.go`、`dashboard_test.go`、`auv_test.go`、`builtins_ui_test.go`，覆盖分页窗口、
十个/五个/四个动作成功与失败、参数与 schema 校验、权限拆分、审批门、错误脱敏、
scope 透传、legacy dashboard alias 与 `NewBuiltinTools`/`NewBuiltinRegistry` 装配。
