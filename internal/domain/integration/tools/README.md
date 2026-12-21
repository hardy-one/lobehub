# integration/tools — ToolRegistry 与首批 Tier 1 Builtin Tools（spec §6.5）

本包实现 `integration.ToolRegistry` 与第一批进程内原生 Go Tier 1 工具：
`lobe-calculator`、`lobe-knowledge-base`、`lobe-user-memory`、`lobe-message`、
`lobe-task`、`builtin-goal`（legacy alias `lobe-goal`）。

## 基线

- 冻结行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）。
- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  `refactor/native-backend` HEAD `b1258adbb883ad7c4c02cef0f00a926326dab012`。
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-l`，
  分支 `refactor/native-layer3-integration-tools-l`；未 push。
- 对照包：`packages/builtin-tool-{calculator,knowledge-base,memory,message,task,goal}`。
  各包只提供 manifest/types；执行器语义对照
  `apps/server/src/services/toolExecution/serverRuntimes/*` 与对应 `ExecutionRuntime`。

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

## 未实现项（后续批次）

- 其余 40+ 个 builtin-tool 包（Tier 1 其余领域/网络类、Tier 2 gateway runner、Tier 3
  外部 runner、MCP Client/Elicitation 等）全部未注册；详见交付报告清单。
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
invalid arguments、端口错误分类、goal 审批门与 legacy alias）。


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
  清单、schema 可序列化、权限非空、intervention、maxCalls、必需端口缺失、Tier2
  nil 保留原 6 工具、`NewBuiltinTools` 17 工具。
- `tier2_runtime_test.go`：11 工具经 Runner/Relay 路由与 scope 透传、权限/actor/
  审批门、parked/waiting/timed_out 状态不自动成功、Resume/Cancel、无效 parked、
  端口 deadline 分类、错误脱敏与 sentinel 分类、逐工具非法参数、SSRF 拒绝且不调用
  Runner/HTTP、HTTP/SSRF 本地测试服务器与 search 路由、平台 SSRF 适配器。
