# LOBE-810 交付报告：L3 Builtin Tools 第四批 UI/产物协议真实领域适配器与组合根

## 基线与提交

- 主线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 基线 HEAD：`c00222018c004d63433e8b76f6635ab235ab3723`
  （`📝 docs(integration): record Layer 3 batch 13 integration and gates (LOBE-807)`）
- 行为冻结基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-wiring-ui-v`
- 交付分支：`refactor/native-layer3-integration-tools-wiring-ui-v`
- 实现提交（代码 + 测试）：`0cc6904651a8aed3544c7f43c25b2658b2620b85`
  （`✨ feat(integration): wire real domain adapters for UI artifact tools (LOBE-810)`）
- 文档与报告随后以 docs commit 落在同一分支；最终 HEAD 以 `git log -1` 为准。
- 未 push；交付时 `git status --porcelain` 为空。

## 交付范围

把 LOBE-803 交付的第四批六个工具（`lobe-a2ui`、`builtin-artboard`、`lobe-canvas`、
`builtin-dashboard`、`lobe-attachments`、`lobe-computer-use`）从 fake ports 推进到
真实领域/PostgreSQL 适配器，并接入 `internal/domain/integration/tools/wiring` 组合根。
合规边界：

- 适配器按限界上下文落位（knowledge/wiring、workspace/store、workspace/wiring），
  `integration` 层只做组合，不直接导入其他域 `store`/`app`。
- `attachments` 接真实知识库解析缓存与文件权限；`artboard`/`canvas`/`dashboard`
  真实落库；`a2ui`/`computer-use` 以及其余依赖前端协议/sandbox runner/device gateway
  的动作以明确端口注入，缺失时 fail closed，不伪造成功结果。
- 不新增 ConnectRPC/proto/handler，不接 gateway、外部网络、真实 sandbox 或设备隧道。
- 不改既有工具 manifest/动作语义（除既有 `attachments`/`artboard` 等实现内向后兼容
  修补），保留首批六工具与 LOBE-805 行为。

## 逐工具 Port 与领域服务映射

| 工具 / Port | 适配器 / 默认实现 | 复用领域能力与持久化 |
| --- | --- | --- |
| `lobe-attachments` / `AttachmentsPort` | `knowledge/wiring.NewAttachmentsAdapter` | `KnowledgeBaseSearchService.GetFileContents`（`FileStore`、`DocumentStore` 解析缓存、FTS/embedding service 装配）、`DocumentViewAccessResolver.IsActiveWorkspaceMember`、受限知识库守卫（`SearchAccessChecker`）、user/workspace/visibility/soft-delete 规则；输出 `AttachmentContent`（含 `OriginalCharCount`） |
| `builtin-artboard` / `ArtboardPort` | `workspace/wiring.NewArtboardAdapter` | `workspace/store.ArtboardStore`（`artboards`、`artboard_pages`、`artboard_rounds`、`artboard_groups`、`artboard_boards`、`artboard_edges`、`artboard_comments`、`files` source=`artboard`、`global_files`）、`TaskStore.FindByReference`、`ProjectStore.FindByReference`、workspace 成员/编辑器规则。实现 10/10 动作、14 种 op、refs、布局 wrap/重叠检查、revision CAS、journey finalized 锁定、评论线程与文件元数据登记 |
| `lobe-canvas` / `CanvasPort` | `workspace/wiring.NewCanvasAdapter` | `workspace/store.CanvasStore`（复用 `WorkStore` 的 `works`/`work_versions`，登记 `files` source=`canvas` 与 `global_files`）；`CanvasBlobStore`、`CanvasProjectValidator`、`CanvasFileRefResolver`、`CanvasGuideSource` 为注入端口；实现 5/5 动作（guide、create/update/read/list）与 64 文件/512KB 文本/5MB 单文件/20MB 总量限制 |
| `builtin-dashboard` / `DashboardPort` | `workspace/wiring.NewDashboardAdapter` | `workspace/store.DashboardStore`（`dashboards`、`dashboard_items`、`widgets`、`widget_versions`、`widget_runs`）；`WidgetContentHash` 内容去重、`hasSucceededRunForContentHash` 发布门、发布/归档/首刷、board 摆放（200 上限、同 board+widget 幂等）、run 查询与 snapshot fold；`WidgetRunExecutor`、`WidgetPresetCatalog` 为注入端口；preset params 按基线类型（text/number/boolean/date/select）写入 manifest |
| `lobe-a2ui` / `A2UIPort` | `wiring.NewDeferredA2UIPort`（可用 `WithA2UIPort` 替换） | 无 Go 侧 processor/catalog；`RenderUI`/`ReadCardDocs`/`CreateLiveSurface`/`RepairLiveSurfaceScript` 均返回 `unavailable` 并附带明确原因；React 渲染/Inspector 留在 SPA |
| `lobe-computer-use` / `AUVPort` | `wiring.NewDeferredAUVPort`（可用 `WithAUVPort` 替换） | 无 Go 侧 device gateway；`RunCommand` 在审批通过后仍返回 `unavailable`，不伪造 exitCode/output；desktop/`lh connect --auv` 路由与 replay 安全由端口实现 |

### 组合根 API

`internal/domain/integration/tools/wiring`：

- 默认 `NewBuiltinDependencies` / `NewBuiltinTools` / `NewRegistry` 仍只装配首批
  六工具（LOBE-805 行为不变，`UI == nil`）。
- `WithUI()` 启用第四批六个 UI 工具；`NewBuiltinTools(db, WithUI())` /
  `NewRegistry(db, WithUI())` 注册 12 个工具。
- `NewUIBuiltinDependencies(db, opts...)` / `NewUIBuiltinTools(db, opts...)` /
  `NewUIRegistry(db, opts...)` 可单独构造/注册六个 UI 工具；`db == nil` 或
  `WithUIPorts` 缺任一端口均 fail closed 返回错误。
- 可组合选项：`WithUIPorts`、`WithAttachmentsPort`、`WithArtboardPort`、
  `WithCanvasPort`、`WithDashboardPort`、`WithA2UIPort`、`WithAUVPort`、
  `WithArtboardBlobStore`、`WithArtboardFileRefResolver`、`WithArtboardCanvasImporter`、
  `WithCanvasBlobStore`、`WithCanvasProjectValidator`、`WithCanvasFileRefResolver`、
  `WithCanvasGuideSource`、`WithWidgetRunExecutor`、`WithWidgetPresetCatalog`、
  `WithA2UIDeferredReason`、`WithAUVDeferredReason`、`WithClock`。
- 首批适配器和 UI 适配器共享同一 `WithClock`；`WithKnowledgeEmbedding` 继续用于知识库
  向量检索。

### 组合根/错误处理

- `mapDashboardToolError` / `mapCanvasToolError` / `mapWorkspaceToolError` 将各 store
  sentinel 映射到 `not_found`、`permission_denied`、`invalid_arguments`、`conflict`、
  `failed_precondition`、`unavailable` 等稳定错误码；内部 DB/驱动错误由 Registry 脱敏
  为 `internal` + `tool execution failed`。
- 仅在请求作用域内构造 store，所有写入都使用 `scope.UserID` / `scope.WorkspaceID`
  并在 workspace 模式校验 active member/editor；NotFound 不泄漏跨用户/跨 workspace
  行存在性。

## 真实 PG 集成测试

位于 `internal/domain/integration/tools/wiring`，沿用 `pgtest.Run`：
`lobe_native_integration_tools_wiring_*` 临时库、全量 Goose migrations、结束 DROP 并
检查同前缀无残留；绝不触碰 `lobechat_test_hl`。

- `ui_attachments_pg_test.go`（`TestAttachmentsPortRealPG`）：解析缓存读取与分页、
  workspace 成员/viewer 可读、缺失/私有/个人跨作用域 NotFound、受限知识库/非成员/
  缺权限 PermissionDenied、缺 actor unauthenticated、schema 参数校验、nil-DB fail-closed。
- `ui_artboard_pg_test.go`（`TestArtboardPortRealPG`）：任务/项目解析、artboard/page/
  round/group/board/edge/files 落库、14 种 op 与 refs/布局、revision 冲突、未知目标、
  project/topic 列表、写/编辑/读文件、ask/list/reply/resolve 评论、viewer/非成员权限、
  finalized journey 锁定、缺 blob 端口 unavailable、参数校验。
- `ui_canvas_pg_test.go`（`TestCanvasPortRealPG`）：`works`/`work_versions`/`files`/
  `global_files` 落库、guide、create/read/list/update（write/edit/delete/fileRef）、
  validator 拒绝、缺 `index.html`/坏路径/坏 edit/缺失 canvas/非 owner、权限/非成员、
  缺参数、未注入 blob/validator/guide 时的 unavailable。
- `ui_dashboard_pg_test.go`（`TestDashboardPortRealPG`）：dashboard/widget/version/run
  落库、meta-only/内容 draft（哈希复用）、dry-run 审批与 preview run、publish 审批/
  成功发布/首刷 manual run/未 dry-run 的 failed_precondition、预设列表/参数/未知 preset、
  board 摆放/幂等/new board 原子创建/未知 widget 不留 board、updateDashboard 清空描述、
  project 作用域隔离、viewer/非成员/非 owner/缺权限/参数错误、缺 runner/preset 的
  unavailable。
- `ui_deferred_pg_test.go`（`TestA2UIAndComputerUseFailClosed`、
  `TestCompositionRootPreservesFirstBatchAndAddsUI`）：A2UI 四方法与 AUV 调用
  fail-closed/权限/审批/参数校验；默认六工具与 `UI == nil` 保持、`WithUI()` 12 工具、
  UI-only 注册、显式端口缺失 fail-closed、legacy alias。
- 共享 `ui_test_helpers_test.go`：内存 blob、fake validator/guide/fileRef、runner 与
  preset catalog、错误码断言、scope 构造。

## 差异 / 缺口（逐项）

- **attachments**：完全落在 knowledge 域真实能力上；不新增解析器 worker，非文本附件
  读取/解析仍依赖既有知识入库 worker 与文件对象存储能力。
- **artboard**：结构/评论/文件元数据真实 PG；**延后**文件对象存储
  （`ArtboardBlobStore`）、`fileRef` 图片解析（`ArtboardFileRefResolver`）、`fromCanvas`
  导入（`ArtboardCanvasImporter`，依赖 Canvas 运行时）与 `onWorkRegistration`；未注入
  时相应动作返回 `unavailable`。文件字节写失败不改变已提交结构，元数据/对象清理为
  后续事务补偿（与基线 prepare-then-apply 模型一致）。
- **canvas**：works/versions/files/global_files 真实 PG；**延后** `@lobechat/canvas`
  全量组件/标签校验（`CanvasProjectValidator`）、对象存储（`CanvasBlobStore`）、
  fileRef（`CanvasFileRefResolver`）、guide 文本与会话级已读状态
  （`CanvasGuideSource`，基线存于 message plugin state）、publish/deploy 与 work 卡片
  注册；未注入时 create/update/read-guide 返回 `unavailable`。
- **dashboard**：**延后** sandbox 执行（`WidgetRunExecutor`）、预设 catalog
  （`WidgetPresetCatalog`，基线脚本在 `packages/widget-spec`）、完整
  `@lobechat/widget-spec` manifest/view JSON Schema 校验、cron 自动采纳/校验与
  `next_run_at` 生成、动态 dry-run 审批/standing grants；未注入 runner/preset 时
  dry-run/listWidgetPresets 返回 `unavailable`，无可用 dry-run 发布返回
  `failed_precondition`。`requestPublish` 无 runner 时只发布并保持 manual 刷新，不伪造
  首刷状态。widget `source_message_id` 仅记录不 join messages（无 FK）。
- **a2ui**：processor/catalog/校验/文档/LiveSurface sandbox/持久化均未在 Go 实现；默认
  延迟端口全部 fail closed；React 渲染/Inspector 留在 SPA。
- **computer-use**：真实设备网关、能力探测、desktop/`lh connect --auv` 路由与 replay
  安全均未实现；默认延迟端口在审批通过后仍返回 `unavailable`。
- 前端 React 渲染/Inspector、Canvas 组件参考全文与 A2UI 组件目录未复制到 Go。
- 未接 `cmd/lobe-core` 装配；本批只交付 `integration/tools/wiring` 组合函数与真实领域
  适配器。未新增 proto/ConnectRPC、迁移或外部网络。

## 门禁原始输出

完整 PATH：
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH`

```text
$ go test -p 1 -count=1 ./internal/domain/integration/... ./internal/domain/knowledge/... ./internal/domain/workspace/...
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	19.107s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.091s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	22.527s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.051s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	7.374s
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	29.516s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.028s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	95.082s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	23.344s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	20.228s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	5.167s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring	[no test files]
TEST_EXIT=0

$ go vet ./internal/domain/integration/... ./internal/domain/knowledge/... ./internal/domain/workspace/...
VET_EXIT=0

$ golangci-lint run ./internal/domain/integration/... ./internal/domain/knowledge/... ./internal/domain/workspace/...
0 issues.
LINT_EXIT=0

$ go build ./...
BUILD_EXIT=0

$ CGO_ENABLED=0 go build ./...
CGO0_BUILD_EXIT=0

$ make gen-check
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
```

`make gen-check` 未产生任何 `gen/` 或其它已跟踪文件变更。

临时库残留检查（经 `docker exec lobe-postgres psql`）：

```text
$ SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1;
(no rows)
$ SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl';
lobechat_test_hl
```

无 `lobe_native_*` 残留，`lobechat_test_hl` 未被删除或修改。

## 工作区状态

- 分支：`refactor/native-layer3-integration-tools-wiring-ui-v`
- 基线：`c00222018c004d63433e8b76f6635ab235ab3723`
- 实现提交：`0cc6904651a8aed3544c7f43c25b2658b2620b85`
- 文档提交随后落在同一分支；未 push；交付时 `git status --porcelain` 为空。
