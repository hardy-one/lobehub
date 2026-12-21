# LOBE-797 交付报告：L3 integration Builtin Tool Registry 与首批 Tier 1 工具

## 基线 / 分支 / 提交

- 基线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 HEAD：`b1258adbb883ad7c4c02cef0f00a926326dab012`
- 工作 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-l`
- 分支：`refactor/native-layer3-integration-tools-l`
- 实现提交：`43200c43daa8f6310c69c032c1fa3cf6a81fd08c`
  （`✨ feat(integration): add builtin tool registry and first Tier1 tools (LOBE-797)`）
- 行为冻结基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）
- 未 push；交付时 `git status --porcelain` 为空（本报告随后以 docs 提交入库）。

## 交付范围

### 1. ToolRegistry 基础设施（`internal/domain/integration/tools`）

- `types.go`：`Manifest` / `ActionManifest` / `InterventionPolicy` / `Scope` / `Call` /
  `Execution` / `Invocation` / `ToolOutput` / `Tool` 接口；`Error` 错误分类（`Code`、
  安全的 `Message`、可选 `Intervention` 元数据、仅经 `Unwrap` 暴露的 cause）+ sentinel
  映射；权限匹配支持精确值、`*`、`resource:*`。
- `registry.go`：`Registry` 并发安全注册/去重（identifier + alias 冲突返回
  `ErrDuplicateTool`）、manifest 校验（actions 非空/唯一/schema/权限/intervention 合法性；
  非法返回 `ErrInvalidManifest`）、`Lookup` / `Get` / `Has` / `List`（canonical 排序）/
  `Identifiers`、统一 `Execute` 入口：unknown tool/action → actor 检查 → 权限检查 →
  intervention 审批门（未 `Approved` 返回 `intervention_required` 并携带策略）→ JSON 参数
  对象解码与 schema 校验 → 执行器调用（含 panic 恢复）→ 错误分类/脱敏。
- `schema.go`：无外部依赖的 JSON Schema 子集校验器（type/多类型/null、properties、
  required、additionalProperties、items、minItems/maxItems、enum/const、
  minimum/maximum、minLength/maxLength、oneOf/anyOf），`json.Number` 保精度，拒绝非对象/
  尾随 JSON/未知字段；统一参数访问 helper。
- `builtins.go`：`BuiltinDependencies`（5 个领域端口）、`NewBuiltinTools` /
  `NewBuiltinRegistry`（缺任一端口 loud fail，不注册空壳）、`BuiltinIdentifiers`。

### 2. 首批 Tier 1 工具（6 个）

每个工具均有 manifest、JSON Schema 参数声明、权限、InterventionPolicy、可测试执行器与
单元测试；执行器仅通过本包定义的领域端口访问数据，不导入/访问其他域 store。

| identifier | 已实现动作 | 权限 | Intervention |
| --- | --- | --- | --- |
| `lobe-calculator` | `calculate`、`evaluate`、`sort`、`base`、`differentiate`（5/10） | `calculator:use` | `never` |
| `lobe-knowledge-base` | `listFiles`、`getFileDetail`、`listKnowledgeBases`、`viewKnowledgeBase`、`searchKnowledgeBase`、`readKnowledge`、`createKnowledgeBase`、`deleteKnowledgeBase`、`createDocument`、`updateDocument`、`addFiles`、`removeFiles`（12/12） | `knowledge-base:read` / `knowledge-base:write` | `never` |
| `lobe-user-memory` | `searchUserMemory`、`queryTaxonomyOptions`、`addContextMemory`、`addActivityMemory`、`addIdentityMemory`、`addPreferenceMemory`、`updateIdentityMemory`、`removeIdentityMemory`（8/8；search 保留 `maxCallsPerOperation: 20`） | `memory:read` / `memory:write` | `never` |
| `lobe-message` | `sendMessage`、`readMessages`、`editMessage`、`deleteMessage`、`searchMessages`、`reactToMessage`、`getReactions`、`pinMessage`、`unpinMessage`、`listPins`、`createThread`、`listThreads`、`replyToThread`（13/35） | `message:read` / `message:write` | `never`（send/reply `ordered: true`） |
| `lobe-task` | `createTask`、`createTasks`、`listTasks`、`listWorkspaceMembers`、`viewTask`、`addTaskComment`、`updateTaskComment`、`deleteTaskComment`、`editTask`、`updateTaskStatus`、`deleteTask`（11/17） | `task:read` / `task:write` | `never` |
| `builtin-goal`（alias `lobe-goal`） | `createGoal`（1/1） | `goal:write` | `always`，type `goal_creation`（对齐基线 `humanIntervention: 'always'`） |

### 3. 领域 Ports

- `KnowledgeBasePort`（12 方法）、`MemoryPort`（8 方法）、`MessagePort`（13 方法）、
  `TaskPort`（10 方法）、`GoalPort`（1 方法）；DTO 定义于各工具文件，Scope
  （user/workspace/agent/topic/task/message/operation + permissions）由 Registry 原样透传。
- 组合根装配（真实领域服务/PG 适配器）不在本任务范围；本次未修改 `cmd/lobe-core`、
  未新增 proto/ConnectRPC 服务、未触碰 gateway/外部 Runner/真实网络。

### 4. 文档

- 新增 `internal/domain/integration/tools/README.md`：基础设施、ports、动作映射、
  逐工具差异、未实现清单、测试覆盖。
- 更新 `internal/domain/integration/README.md`：第六批交付范围、基线/目录/缺口说明。

## 基线映射与逐项差异

### calculator（`packages/builtin-tool-calculator`）

- 已实现：`calculate`、`evaluate`、`sort`、`base`、`differentiate`。
- 手写递归下降安全求值器（禁止 eval / 任意代码执行）：数字、`+ - * / % ^`、括号、
  一元正负、常量 `pi/e/tau`、函数 `sqrt/abs/sin/cos/tan/asin/acos/atan/exp/ln/log/
  log(x,base)/floor/ceil/round/min/max/pow`；拒绝未知符号/函数、除零、非有限结果、
  超长表达式（>2048）。
- `differentiate` 自研符号求导 + 化简，覆盖多项式、四则、常数幂与
  `sin/cos/tan/exp/ln/log/sqrt`；可变指数/复合不支持返回 `invalid_arguments`。
- `base` 使用 `math/big` 支持 2–36 进制（截断小数），`decimalValue` 为十进制字符串
  （基线 JS number，避免精度丢失）。
- `precision` schema 由 number 收紧为 integer；描述精简。
- 未注册：`integrate`、`defintegrate`、`limit`、`solve`、`execute`（依赖 nerdamer
  执行，不提供空壳）；不支持 mathjs 单位换算、矩阵、复数（如 `5 cm to inch`、
  `sin(30 deg)`、`det(...)`）。

### knowledge-base（`packages/builtin-tool-knowledge-base`）

- 12 个动作全部注册；权限按 read/write 拆分（本包新增声明，基线 manifest 无显式权限）。
- 参数名/必填项/分页范围/category 枚举/topK 5–100 对齐基线；manifest 描述精简。
- 输出为结构化 Go DTO（字段 camelCase），由端口负责可见性/受限知识库/RBAC 校验与投影；
  本包不含真实 PG 适配器。

### memory（`packages/builtin-tool-memory`）

- 8 个动作全部注册；`searchUserMemory` 保留 `maxCallsPerOperation: 20`；权限按
  read/write 拆分。
- 4 个 add 动作保留基线顶层必填字段、嵌套 `withContext/withActivity/withIdentity/
  withPreference` 必填字段及主要枚举（memory types/relationships/identity types/
  context object/subject/status/activity types/statuses/merge strategies）。
- 差异：嵌套 schema 有精简（部分嵌套对象未展开 `additionalProperties: false`；
  `timeIntent.anchor` 仅支持 `today/yesterday` 字符串，不支持递归对象；
  `queryTaxonomyOptions.limit` 增加 `maximum: 100`）；描述精简。
- 执行器只做参数转换/校验与端口调用；embedding、向量检索、taxonomy 聚合由
  `MemoryPort` 实现。

### message（`packages/builtin-tool-message`）

- 已实现 13 个动作：`sendMessage`、`readMessages`、`editMessage`、`deleteMessage`、
  `searchMessages`、`reactToMessage`、`getReactions`、`pinMessage`、`unpinMessage`、
  `listPins`、`createThread`、`listThreads`、`replyToThread`。
- 未实现：`sendDirectMessage`、`readDocument`、`getChannelInfo`、`listChannels`、
  `getMemberInfo`、`createPoll`；bot 管理 `listPlatforms/listBots/getBotDetail/
  createBot/updateBot/deleteBot/toggleBot/connectBot`；System Bot messenger 管理
  `listMessengers/getMessengerDetail/uninstallMessenger/listMessengerPlatforms/
  listMessengerLinks/setMessengerActiveAgent/unlinkMessenger/sendMessengerPush`。
- 差异：`embeds` schema 精简为 object 数组（基线有完整 Discord embed 字段约束）；
  `attachments` 保留 type 枚举与 data/fetchUrl/mimeType/name；`botId` 与
  `messengerInstallationId` 互斥在 executor 校验；描述精简。

### task（`packages/builtin-tool-task`）

- 已实现 11 个动作：`createTask`、`createTasks`、`listTasks`、`listWorkspaceMembers`、
  `viewTask`、`addTaskComment`、`updateTaskComment`、`deleteTaskComment`、`editTask`、
  `updateTaskStatus`、`deleteTask`。
- 未实现：`setTaskSchedule`、`setTaskVerify`、`runTask`、`runTasks`、`skipTaskRun`、
  `createGoal`（依赖 AgentRuntime / Workflow / 调度器）。
- 差异：`listTasks` 对齐基线默认语义（无过滤时当前 agent + 未完成状态 + 顶层；
  显式过滤不隐式补默认；空白 `parentIdentifier` 拒绝；limit 默认 20、范围 1–100）；
  `createTasks` 端口失败单项不中断（但统一 schema 校验会在 item 缺必填字段时整体
  `invalid_arguments`）；`editTask` 以字段 map 传给 `TaskPort` 保留 null 清除/省略不变；
  priority 校验 0–4 整数、sortOrder 要求整数；顶层 schema 未强制
  `additionalProperties: false`（与基线一致）；描述精简。

### goal（`packages/builtin-tool-goal`）

- 唯一 `createGoal` 注册；`humanIntervention: 'always'` → `InterventionPolicy{mode:
  always, type: goal_creation, reason: ...}`；Registry 未 `Approved` 不执行。
- 校验：`Scope.AgentID` 必填（`failed_precondition`，对齐“a goal needs the current
  agent”）；criteria 非空且每项 title 非空；deadline ISO-8601 date/RFC3339；
  maxIterations 整数 ≥2；maxTotalCost ≥0。
- 支持 legacy alias `lobe-goal`；差异：`renderDisplayControl: expand` 不进入 Go manifest
  （渲染留在 SPA）；`buildGoalRequirement` / 预算/调度细节由 `GoalPort` 实现负责；描述
  精简。

## 未实现项（后续批次）

- 其余 builtin-tool 包（未注册、无空壳）：
  `builtin-tool-a2ui`、`builtin-tool-acceptance-evidence`、`builtin-tool-activator`、
  `builtin-tool-agent-builder`、`builtin-tool-agent-documents`、
  `builtin-tool-agent-email`、`builtin-tool-agent-management`、
  `builtin-tool-agent-signal`、`builtin-tool-artboard`、`builtin-tool-attachments`、
  `builtin-tool-auv`、`builtin-tool-brief`、`builtin-tool-browser`、
  `builtin-tool-canvas`、`builtin-tool-claude-code`、`builtin-tool-cloud-sandbox`、
  `builtin-tool-creds`、`builtin-tool-dashboard`、`builtin-tool-group-agent-builder`、
  `builtin-tool-group-management`、`builtin-tool-image-generation`、
  `builtin-tool-lobe-agent`、`builtin-tool-local-system`、`builtin-tool-mcp-events`、
  `builtin-tool-notebook`、`builtin-tool-page-agent`、`builtin-tool-project`、
  `builtin-tool-remote-device`、`builtin-tool-self-iteration`、
  `builtin-tool-skill-maintainer`、`builtin-tool-skills`、`builtin-tool-skill-store`、
  `builtin-tool-user-interaction`、`builtin-tool-verify`、`builtin-tool-video-generation`、
  `builtin-tool-web-browsing`、`builtin-tool-webhook`、`builtin-tool-work`
  （以及 spec 中未在本基线包目录出现的 `topic-reference`、`lobe-delivery-checker`、
  `web-onboarding`、`agent-account`、`channel`）。
- 六个工具内未实现的动作见上文逐项清单。
- 真实领域服务/PG ports 适配器、`cmd/lobe-core` 装配、ConnectRPC 暴露均未实现；
  本任务不触碰 gateway/外部 Runner/真实网络、不新增 proto。
- 本包测试使用 fake ports；真实 PG 临时库验证由同一门禁下既有 integration store/api
  测试覆盖（自动创建 `lobe_native_integration_store_*` / `lobe_native_integration_api_*`
  并删除、检查残留；不触碰 `lobechat_test_hl`）。

## 测试覆盖

`internal/domain/integration/tools/*_test.go`：

- `registry_test.go`：注册/重复 identifier 与 alias/invalid manifest/List/Lookup/Get/
  Has/alias 执行/scope 透传、unknown tool/action、malformed/non-object/missing/extra
  参数、unauthenticated、permission denied、intervention metadata 与 approved 执行、
  sentinel 分类、internal 脱敏、panic 恢复、权限通配符。
- `schema_test.go`：DecodeObject（含尾随 JSON 拒绝）、JSON Schema 关键字（required、
  additionalProperties、type 多类型/null、integer、enum/const、最小最大、长度、
  数组、oneOf/anyOf、嵌套）、ErrorCategory。
- `calculator_test.go`：calculate/evaluate/sort/base/differentiate 成功与精度、不安全
  表达式/未知符号/未知函数/除零/非有限、非法参数（含非整数 precision）、权限/未知动作。
- `knowledge_base_test.go`：12 个动作成功路径、默认分页、scope 透传、read/write 权限
  分离、unauthenticated、非法参数、nil detail→not_found、端口 internal 脱敏与
  permission 分类。
- `memory_test.go`：search（queries 归一化/过滤/timeIntent/timeRange/topK/scope）、
  taxonomy 与默认 limit、4 种 add 的嵌套输入转换、update/remove、schema/required/enum
  失败、权限、端口 not_found/internal。
- `message_test.go`：13 个动作成功路径与输入转发（attachments/embeds/replyTo/
  botId/messengerInstallationId/thread）、权限分离、非法 platform/content/route/
  attachment/extra props、端口 unavailable/internal 脱敏。
- `task_test.go`：createTask 字段转换、createTasks 批处理单项端口失败、listTasks 默认/
  显式过滤、listWorkspaceMembers、viewTask/task context fallback、评论增改删、
  editTask patch 保留 null、updateTaskStatus（failed+error 规则）、deleteTask、全部
  非法参数、权限、delete false→not_found、端口错误分类。
- `goal_test.go`：未审批 `intervention_required` + 策略元数据（端口不执行）、权限优先、
  approved 执行与完整输入转换、legacy alias、缺 agent→failed_precondition、全部参数
  校验（含非整数 maxIterations/非法 deadline/空 criteria/枚举）、端口错误分类。
- `builtins_test.go`：依赖缺失 loud fail、六工具注册/排序/alias/manifest 序列化与
  元数据断言、经 Registry 执行 calculator 与权限拒绝。

## 门禁原始输出

完整 PATH：
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH`

```text
$ git rev-parse HEAD
b1258adbb883ad7c4c02cef0f00a926326dab012

$ go test -p 1 -count=1 ./internal/domain/integration/...
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	24.658s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	90.653s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.013s

$ go vet ./internal/domain/integration/...
vet ok

$ golangci-lint run ./internal/domain/integration/...
0 issues.

$ go build ./...
go build ok

$ CGO_ENABLED=0 go build ./...
cgo0 build ok

$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

`make gen-check` 未产生任何 `gen/` 或 `internal/domain/identity/store` 变更；工作区仅包含
本次交付文件。测试结束后 integration store/api 的 `pgtest` 已验证并删除各自临时库（命令
退出码 0，无残留失败）；未触碰 `lobechat_test_hl`。

## 工作区状态

- 分支 `refactor/native-layer3-integration-tools-l`，基线 `b1258adbb883ad7c4c02cef0f00a926326dab012`。
- 实现提交：`43200c43daa8f6310c69c032c1fa3cf6a81fd08c`。
- 未 push；结束时 `git status --porcelain` 为空；无临时库残留。
