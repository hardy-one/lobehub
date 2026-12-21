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
- `NewBuiltinTools(db, options...)` / `NewRegistry(db, options...)`：把真实适配器注入
  `tools.NewBuiltinTools` / `tools.NewBuiltinRegistry`；缺任一端口即返回错误，不注册不可用工具。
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

## 未实现项（后续批次）

- 其余 40+ 个 builtin-tool 包（Tier 1 其余领域/网络类、Tier 2 gateway runner、Tier 3
  外部 runner、MCP Client/Elicitation 等）全部未注册；详见交付报告清单。
- 未接 `cmd/lobe-core` 装配；本批次只提供 `integration/tools/wiring` 组合函数与真实
  领域适配器。本包自身仍用 fake ports 做 Registry 行为测试，真实适配器由
  `internal/domain/integration/tools/wiring` 的真实 PG 测试覆盖。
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
invalid arguments、端口错误分类、goal 审批门与 legacy alias）。`tools/wiring` 额外覆盖
真实 PG 的五类领域适配器、组合根 fail-closed、六个工具注册及 calculator 无领域端口执行。
