# LOBE-803 交付报告：L3 Builtin Tools 第四批（UI / 产物协议工具）

## 基线 / 分支 / 提交

- 基线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 HEAD：`6d2a5822be9d8ad0f34bced2b966c527311fdfc8`
- 工作 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-ui-p`
- 分支：`refactor/native-layer3-integration-tools-ui-p`
- 实现提交（HEAD）：`0ddf701ed248adeff7145c4c5163694dfb9cf38c`
  （`✨ feat(integration): add UI/artifact Tier1 builtin tools (LOBE-803)`）
- 行为冻结基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）
- 未 push；交付时 `git status --porcelain` 为空（本报告随后以 docs 提交入库）。

## 交付范围

在 `internal/domain/integration/tools` 现有 ToolRegistry / Manifest / Schema / 权限 /
InterventionPolicy / 错误脱敏 / Scope 透传体系上，新增第四批 6 个 Tier 1 工具：

| identifier | 已实现动作 | 权限 | Intervention |
| --- | --- | --- | --- |
| `lobe-a2ui` | `renderUI`、`readCardDocs`、`createLiveSurface`、`repairLiveSurfaceScript`（4/4） | `a2ui:read` / `a2ui:write` | `never` |
| `builtin-artboard` | `createArtboard`、`updateArtboard`、`readArtboard`、`writeArtboardFiles`、`readArtboardFile`、`listArtboards`、`listArtboardComments`、`replyArtboardComment`、`resolveArtboardComment`、`askArtboardQuestion`（10/10） | `artboard:read` / `artboard:write` | `never` |
| `lobe-canvas` | `readCanvasGuide`、`createCanvas`、`updateCanvas`、`readCanvas`、`listCanvases`（5/5） | `canvas:read` / `canvas:write` | `never` |
| `builtin-dashboard`（alias `lobe-dashboard`） | `listDashboards`、`listWidgetPresets`、`createDashboard`、`createWidgetDraft`、`updateWidgetDraft`、`dryRunWidget`、`requestPublish`、`addWidgetToDashboard`、`updateDashboard`、`getWidgetRuns`（10/10） | `dashboard:read` / `dashboard:write` | `dryRunWidget` / `requestPublish` 为 `always`；其余 `never` |
| `lobe-attachments` | `readAttachment`（1/1） | `attachments:read` | `never` |
| `lobe-computer-use` | `runCommand`（1/1） | `computer-use:execute` | `required`，type `computer_use_command` |

所有工具均实现 `Manifest()` 与 `Execute(ctx, Invocation)`；执行器只做参数校验、结果投影与
模型可读文本格式化，不导入/访问其他域 store，不在 Go 中实现 React Inspector/Render。

### 1. 独立文件与最小共享改动

- 新增 `identifiers_ui.go`：6 个 identifier、`LegacyDashboardIdentifier`、10 个权限常量、
  `BuiltinUIDependencies`、`NewUIBuiltinTools`、`UIBuiltinIdentifiers`。
- 新增每个工具的实现 / manifest / 测试文件：`a2ui*`、`artboard*`、`attachments*`、
  `canvas*`、`dashboard*`、`auv*`；新增共享分页 `text_window.go` 及其测试；新增
  装配测试 `builtins_ui_test.go`。
- 共享文件只改 `builtins.go`：`BuiltinDependencies` 增加可选 `UI *BuiltinUIDependencies`；
  `NewBuiltinTools` 在 `UI != nil` 时追加六个 UI 工具并注册进 `NewBuiltinRegistry`。
  `UI == nil` 时行为与原测试完全不变（仍返回首批 6 个工具，既有测试未改动）。
- 未改动既有工具实现、Schema、Registry、错误分类或 `cmd/lobe-core`；未新增 proto /
  ConnectRPC / 数据库迁移。

### 2. 领域 Ports

- `A2UIPort`：`RenderUI`、`ReadCardDocs`、`CreateLiveSurface`、`RepairLiveSurfaceScript`。
  catalog 校验、组件文档、sandbox dry-run 与 LiveSurface 持久化由适配器负责。
- `ArtboardPort`：`Create`、`Update`、`Read`、`WriteFiles`、`ReadFile`、`List`、
  `ListComments`、`ReplyComment`、`ResolveComment`、`AskQuestion`。
- `CanvasPort`：`ReadGuide`、`HasReadGuide`、`Create`、`Update`、`Read`、`List`。
- `DashboardPort`：dashboard/widget/preset/draft/dry-run/publish/runs 共 13 个方法。
- `AttachmentsPort`：`GetFileContents(ctx, scope, fileIDs)`；适配器可复用 knowledge 域
  `core.ResolveAttachmentsByFileIDs` 或既有 knowledge 文件内容能力，按 Scope 做可见性/
  归属校验。
- `AUVPort`：`RunCommand(ctx, scope, input)`；适配器负责 active device、desktop /
  `lh connect --auv` 能力探测、device gateway 路由与 replay 安全。

所有端口方法都接收 Registry 透传的 `Scope`；执行器不修改/伪造身份字段。六个端口在
`BuiltinUIDependencies` 中均为必需，缺一即返回错误（不注册空壳）。

## 逐工具映射与差异

### a2ui（`packages/builtin-tool-a2ui` + `@lobehub/a2ui`）

- 四个动作全部注册；`renderUI` 通过 `A2UIRenderOutcome` 返回 processor 校验结果与
  `surface` record；校验失败（`OK=false`）映射为 `invalid_arguments` 并返回错误列表。
- `readCardDocs` 对齐 `components` 1–8 项约束与空列表提示；文档内容由 `A2UIPort` 生成。
- `createLiveSurface` / `repairLiveSurfaceScript` 校验 `sandbox`
  （`entryFile`/`files`/`command` 必填与类型、`presentation` 枚举），失败 dry-run 以
  `failed_precondition` 返回基线格式（code/message/details/stderr）。
- `createLiveSurface` 复用 `A2UICatalogID = https://lobehub.com/a2ui/catalog/v1`、
  `A2UIVersion = 1.0`；当 `LatestData != nil` 时在 operations 末尾追加
  `updateDataModel`（path `/`），与基线一致。
- 差异 / 延后：`renderUI` 的 `operations` 在 Go manifest 中限定为对象数组（基线
  processor 还接受 JSON 字符串）；React 渲染与 Inspector 留在 SPA；A2UI catalog、
  processor 校验、docs 与 LiveSurface 工作流均延后到 `A2UIPort` 适配器。

### artboard（`packages/builtin-tool-artboard`）

- 十个动作全部注册；参数 schema（`files.deletes/edits/writes`、`ops` 的 14 种 op type、
  `id`/`revision`/`commentId`/`content` 等必填项）对齐基线。
- 结果内容、状态字段（`artboardId`/`boardCount`/`changedIds`/`groupCount`/`phase`/
  `revision`/`title`）与 read 文本格式（Pages/Rounds/Groups/Boards/Edges/Questions/Files）
  对齐基线 `ArtboardExecutionRuntime`。
- 领域失败（`conflict`/`exists`/`locked`/`not_found`/`invalid`/`permission`/
  `unavailable`）映射到分类错误并拼接基线 hint（`conflict`→`conflict`，`exists`→
  `conflict`，`locked`→`failed_precondition`）。
- 差异 / 延后：基线 `success:false` + `error.type` 在 Go 中统一为 `*Error`；revision
  校验、op 应用、文件存储、项目/会话访问由 `ArtboardPort` 负责；
  `onWorkRegistration`（工作卡片注册）由适配器/工作流负责，本工具不发射。

### canvas（`packages/builtin-tool-canvas`）

- 五个动作全部注册；`readCanvasGuide` 文本与 `guideRead` 状态、`createCanvas`/
  `updateCanvas` 的 `HasReadGuide` 前置校验（未读返回 `failed_precondition`）对齐基线。
- `createCanvas`/`updateCanvas` 的参数（`files` 的 `encoding` 枚举、`fileRef`、
  `writes/edits/deletes`、`paths`）与保存结果（内容、`metadata`、`title`）对齐基线；
  保存失败按基线输出 `file:line [rule] message`。
- 差异 / 延后：基线保存失败返回 `success:false` + `state.issues`，Go 返回
  `invalid_arguments` 分类错误（文本保留全部 issues）；组件参考文本与“已读 guide”标记
  由 `CanvasPort` 提供（不在 Go 中复制 `@lobechat/canvas` 组件参考）；
  `CanvasWorkVersionMetadata` 与 work 注册由端口负责。

### dashboard（`packages/builtin-tool-dashboard`）

- 十个动作全部注册；支持 legacy alias `lobe-dashboard`（Execution 返回 canonical
  `builtin-dashboard`）。
- 标题/描述长度上限（200 / 2000）校验、`updateDashboard` 空描述清空、
  `addWidgetToDashboard` 的 `dashboardId`/`newDashboardTitle` 二选一、
  `createWidgetDraft` 的 `presetId` 或显式字段要求、`updateWidgetDraft` 的 meta-only/
  reused draft 文案、`dryRunWidget`/`getWidgetRuns` 的 run 格式化与错误提示均对齐基线。
- `requestPublish` 为 `always` + type `dashboard_publish`。
- 差异 / 延后：基线 `dryRunWidget` 的 `humanIntervention` 是动态策略（无 connector/
  network 时 `never`，有则 `always`）；Go `InterventionPolicy` 目前为静态声明，本批
  fail-closed：统一声明 `always` + type `dashboard_dry_run_audit`（任何 dry run 都需
  人工批准），动态解析与 standing dry-run grants 延后到装配批次。基线
  `renderDisplayControl: expand` 不进入 Go manifest（渲染留在 SPA）。preset 的完整
  script/manifest/view 合并与 `listWidgetPresets` 的参数摘要由 `DashboardPort` 负责。

### attachments（`packages/builtin-tool-attachments` + `packages/prompts/src/textWindow`）

- `readAttachment` 对齐基线分页语义：默认 400 行、上限 2000 行、10k 字符预算、整行
  切分、超长行截断、`lines/total_lines/total_chars/truncated/original_chars` 属性、
  `<file ...>` 包装、续读提示
  `call readAttachment with fileId="..." and offset=N` 与 stored-cut 说明。
- 分页逻辑独立实现于 `text_window.go`（纯 Go、无外部依赖），未改动既有
  `readKnowledge` 实现。
- 差异 / 延后：基线容忍 provider 把 `limit`/`offset` 发成字符串；Go manifest 仍要求
  `integer`（与基线 manifest 一致）。文件不可读/出错时基线返回
  `<file id="..." error="..." />` + state；Go 返回分类错误（`not_found` /
  `permission_denied`），原始上游错误文本不暴露给调用方。实际解析由
  `AttachmentsPort` 适配器复用 knowledge 能力实现。

### auv（`packages/builtin-tool-auv`）

- 唯一动作 `runCommand` 注册为 `required` 审批（type `computer_use_command`），参数
  `argv`（minItems 2）+ 可选 `reasoning` 对齐基线。
- 执行器校验 `argv[0] == "invoke"`、第二项非空、拒绝 NUL 与非法类型；无 caller
  deadline 时施加 120s 默认超时（对应基线 `defaultTimeoutMs: 120000`）；`reasoning`
  仅透传给端口用于 inspector/审计，不作为 CLI 参数。
- 零退出返回 JSON 内容（`argv`/`exitCode`/`output`/`stderr?`）与结构化 Output；非零退出
  返回 `failed_precondition` 错误（消息为 stderr 或 `Computer Use exited with code N`），
  结构化结果通过 `AUVCommandError` cause 保留，`errors.As` 可提取。
- 差异 / 延后：device capability 探测、desktop / `lh connect --auv` 路由、replay 安全由
  `AUVPort` 适配器负责；基线 manifest 的 `deviceClients`/`executors` 元数据不在 Go
  `ActionManifest` 模型内；历史只读 inspector alias `lobe-auv` 不注册为执行 alias。

## 未实现项 / 后续批次

- 未提供真实领域服务适配器（A2UI processor、Artboard/Canvas/Dashboard 存储与 workflow、
  AUV device gateway、attachments 解析）与 `cmd/lobe-core` 装配；本包测试全部使用 fake
  ports；真实 PG 临时库验证由同一门禁下既有 integration store/api 测试覆盖。
- 未新增 ConnectRPC proto / handlers；未触碰 SPA 渲染、React Inspector、gateway、
  外部 runner 或真实网络。
- `dryRunWidget` 动态审批（per-version manifest env/network + standing grants）延后；
  当前为保守 fail-closed 静态 `always`。
- Canvas `CanvasWorkVersionMetadata` 与 work 卡片注册、Artboard `onWorkRegistration`
  延后到端口/工作流适配器。
- 其余 builtin-tool 包（content/interaction/agent/skill/project/work 等由其他批次交付，
  Tier 2/Tier 3、MCP Client/Elicitation 等）不在本批范围。

## 测试覆盖

新增测试文件：

- `text_window_test.go`：默认分页、2000 行/10k 字符边界、整行切分、超长行截断、
  stored-cut `original_chars` 与完整读取无 notice。
- `attachments_test.go`：1000 行分页与续读提示、默认分页、stored-cut、文件缺失/
  permission/not_found 映射、端口错误分类与内部错误脱敏、参数校验、未认证/权限、
  scope 透传、manifest。
- `a2ui_test.go`：四个动作成功路径、renderUI 校验失败、readCardDocs 空列表提示与
  components 约束、createLiveSurface 输入转换/record 生成、dry-run 失败与 repair 失败、
  端口内部错误脱敏、参数校验、读/写权限拆分、未认证、scope 透传、manifest。
- `artboard_test.go`：create/update/read/writeFiles/readFile/list/listComments/
  reply/resolve/askQuestion 成功路径与格式化、conflict/locked 映射与 hint、全部参数
  校验、读/写权限、未认证、端口错误脱敏、scope 透传、manifest。
- `canvas_test.go`：guide、create/update（含 guide 前置门）、issues 格式化、read 缺失
  not_found、list 空/非空、参数校验、权限、未认证、端口错误脱敏、scope 透传、manifest。
- `dashboard_test.go`：listDashboards/listWidgetPresets、createDashboard/updateDashboard
  （含清空描述与长度校验）、create/updateWidgetDraft（含 preset/reused/meta-only）、
  dryRunWidget 与 requestPublish 审批门与格式化、addWidgetToDashboard、getWidgetRuns
  （含 limit 截断与 runId 明细）、全部参数校验、权限、未认证、端口错误脱敏、scope 透传、
  legacy alias、manifest。
- `auv_test.go`：unapproved `intervention_required`（端口不执行）、权限优先、approved
  执行与 scope 透传、120s 默认超时与 caller deadline 保留、零退出 JSON、非零退出
  `AUVCommandError`、argv 校验、端口超时/内部错误分类与脱敏、manifest。
- `builtins_ui_test.go`：`NewUIBuiltinTools` 缺端口 loud fail、`BuiltinDependencies.UI`
  可选（nil 保持首批 6 工具）、`NewBuiltinRegistry` 注册 12 工具与 legacy aliases、
  manifest 序列化/RequiresActor，以及经完整 Registry 执行 attachments 与 AUV 审批门。

## 门禁原始输出

完整 PATH：
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH`

```text
$ git rev-parse HEAD
6d2a5822be9d8ad0f34bced2b966c527311fdfc8

$ git status --porcelain
 M internal/domain/integration/README.md
 M internal/domain/integration/tools/README.md
 M internal/domain/integration/tools/builtins.go
?? internal/domain/integration/tools/a2ui.go
?? internal/domain/integration/tools/a2ui_manifest.go
?? internal/domain/integration/tools/a2ui_test.go
?? internal/domain/integration/tools/artboard.go
?? internal/domain/integration/tools/artboard_manifest.go
?? internal/domain/integration/tools/artboard_test.go
?? internal/domain/integration/tools/attachments.go
?? internal/domain/integration/tools/attachments_manifest.go
?? internal/domain/integration/tools/attachments_test.go
?? internal/domain/integration/tools/auv.go
?? internal/domain/integration/tools/auv_manifest.go
?? internal/domain/integration/tools/auv_test.go
?? internal/domain/integration/tools/builtins_ui_test.go
?? internal/domain/integration/tools/canvas.go
?? internal/domain/integration/tools/canvas_manifest.go
?? internal/domain/integration/tools/canvas_test.go
?? internal/domain/integration/tools/dashboard.go
?? internal/domain/integration/tools/dashboard_manifest.go
?? internal/domain/integration/tools/dashboard_test.go
?? internal/domain/integration/tools/identifiers_ui.go
?? internal/domain/integration/tools/text_window.go
?? internal/domain/integration/tools/text_window_test.go

$ go test -p 1 -count=1 ./internal/domain/integration/...
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	22.098s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.091s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	30.626s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.021s
test_exit=0

$ go vet ./internal/domain/integration/...
vet_exit=0

$ golangci-lint run ./internal/domain/integration/...
0 issues.
lint_exit=0

$ go build ./...
build_exit=0

$ CGO_ENABLED=0 go build ./...
cgo0_exit=0

$ make gen-check
cd proto && buf generate
sqlc generate
gen_check_exit=0
```

`make gen-check` 未产生任何 `gen/` 或 `internal/domain/identity/store` 变更。
`go test -race -count=1 ./internal/domain/integration/tools/` 同样通过。

临时库核查（经 `pgx` 查询 admin 库）：仅存在 `lobechat_test_hl`，无 `lobe_native_*`
残留；`lobechat_test_hl` 未被删除或修改。测试结束时 integration store/api 的 `pgtest`
均自行删除临时库并通过残留检查。

## 工作区状态

- 分支 `refactor/native-layer3-integration-tools-ui-p`，基线
  `6d2a5822be9d8ad0f34bced2b966c527311fdfc8`。
- 实现提交（HEAD）：`0ddf701ed248adeff7145c4c5163694dfb9cf38c`。
- 未 push；交付后 `git status --porcelain` 为空；无临时库残留。
