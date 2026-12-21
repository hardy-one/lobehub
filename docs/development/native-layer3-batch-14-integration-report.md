# Layer 3 第 14 批集成记录（LOBE-808 ~ LOBE-813 / LOBE-814）

## 1. 基线与最终状态

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 集成前基线 HEAD：`c00222018c004d63433e8b76f6635ab235ab3723`
- 最终代码 HEAD（本集成记录提交的父提交，LOBE-813 merge）：`1d07f2b00cb11d09214b0ddf4b7a32c8cbff5d0c`
- 本集成记录提交位于上述代码 HEAD 之上；未 push
  （`git ls-remote origin refs/heads/refactor/native-backend` 无输出，远端不存在该分支引用）。
- 相对基线总变更：`141 files changed, 41894 insertions(+), 1672 deletions(-)`。

## 2. 六个分支的合并顺序与提交

合并前逐一确认六个分支 HEAD 与任务指定 SHA 完全一致。严格按 808 → 809 → 810 → 811 →
812 → 813 顺序执行 `git merge --no-ff`，每个 merge commit 均有两个父提交。

| 顺序 | 任务 | 分支 | 分支 HEAD SHA | Merge commit | Merge 提交信息 |
| --- | --- | --- | --- | --- | --- |
| 1 | LOBE-808 | `refactor/native-layer3-integration-tools-wiring-agent-t` | `be820d0c45b6e55f270cff7cddc243598110e057` | `3d6e170f9e31f9c136cd9e27aa0eac08da8eba4b` | `🔀 merge(integration): integrate LOBE-808 builtin tools second batch wiring` |
| 2 | LOBE-809 | `refactor/native-layer3-integration-tools-wiring-content-u` | `3706eb806c37ac6cf47fb3f27ef99ee6d4e15bf4` | `78ee12a192c1907914136464c9f40c07e6ee4c57` | `🔀 merge(integration): integrate LOBE-809 content interaction tools wiring` |
| 3 | LOBE-810 | `refactor/native-layer3-integration-tools-wiring-ui-v` | `ac252136702144f3303a4a1db9e99dfc72df0edd` | `942905dfe250c65a352ef5b41e4524838cf976cc` | `🔀 merge(integration): integrate LOBE-810 UI artifact tools wiring` |
| 4 | LOBE-811 | `refactor/native-layer3-integration-webhook-rules-w` | `bbbc8e660617d80d638353da8b31b6416c9494c4` | `ea707efb78dcb4eb884452b3d88bfe0f853ececc` | `🔀 merge(integration): integrate LOBE-811 inbound webhook runtime rules` |
| 5 | LOBE-812 | `refactor/native-layer3-edge-traffic-matrix-x` | `8a54ae51f2d44983785bf3c590fc7af0e673b793` | `e177b3940dd5b8b685c7538536d116ae6efeddc6` | `🔀 merge(integration): integrate LOBE-812 edge traffic matrix and scope audit` |
| 6 | LOBE-813 | `refactor/native-layer3-conversation-topic-closure-y` | `80991714056bd017424d5b9ada1b185ff476224e` | `1d07f2b00cb11d09214b0ddf4b7a32c8cbff5d0c` | `🔀 merge(integration): integrate LOBE-813 conversation topic closure` |

## 3. 冲突处理摘要

### LOBE-808（第二批工具真实适配器）

- 无冲突，自动合并；`second_batch.go`、`options_extra.go`、`provider_bridge.go`、
  `agent/wiring` 适配器、`integration/wiring` 适配器、`workspace/store` 与
  `conversation/wiring` 支撑文件全部保留。

### LOBE-809（第三批内容/交互/验证工具）

- `internal/domain/agent/wiring/common.go`：add/add 冲突按并集重建，保留 LOBE-808 的
  `actorFromScope` / `agentStoreFor` / `agentDocumentStoreFor` /
  `requireAgentScopeAccess` / `stringArg` / `mapAgentToolError`，并追加 LOBE-809 的
  `normalizeContext` / `agentScopeReady` / `requireActiveWorkspaceMember` /
  `mapDBError` / `operationRow` / `loadOperation` / `nullableString` /
  `stringPtrValue` / `updateOperationMetadata` / `mapAnySlice`，合并 `encoding/json`
  导入；未发现同名符号冲突。
- `internal/domain/integration/README.md`：保留 808/809 双方状态说明与 LOBE-809
  第三批适配器章节，批次号统一为 808=第十三批、809=第十四批。
- `tools/wiring/wiring.go` 自动合并后保留首次合并结果；`tools/README.md` 自动合并保留
  809 章节。

### LOBE-810（第四批 UI / 产物协议工具）

- `internal/domain/integration/tools/wiring/wiring.go`：按合并后完整集合重建组合根：
  - `options` 同时包含 808 的 `agentMarket` / `agentRuntime` / `groupRuntime` /
    `skillRunner` / `skillMarket` / `lobeRuntime` / `liteXMLEditor` 与 810 的
    `includeUI` / `uiPorts` / `ui`。
  - 保留 `defaultOptions`、`buildConfig` 与 810 全部 `With*` 选项
    （`WithUI`、`WithUIPorts`、各端口/存储/runner 注入及 deferred reason）。
  - 保留 805 的 `NewBuiltinDependencies` / `NewBuiltinTools` / `NewRegistry`、
    809 的 `NewContentInteractionDependencies` / `NewContentInteractionTools` /
    `NewContentInteractionRegistry` / `NewCombinedRegistry`，并接入 810 的
    `NewUIBuiltinDependencies` / `NewUIBuiltinTools` / `NewUIRegistry`。
  - `NewBuiltinDependencies` 在 `WithUI()` 或显式 UI 端口时填充 `deps.UI`；
    `NewBuiltinTools` / `NewRegistry` 在 `deps.UI == nil` 时仍严格返回首批六工具。
- `internal/domain/workspace/wiring/tool_common.go`：合并 808 与 810 的错误映射，
  同时保留 `ErrWork*` 与 `ErrArtboard*` / `ErrDashboard*` / `ErrWidget*` 全部分类。
- `internal/domain/integration/tools/wiring/fixtures_test.go`：
  - `TRUNCATE TABLE` 列表取 808/809 与 810 表格并集（含 `artboards` / `artboard_*`、
    `widgets` / `widget_versions` / `widget_runs`、`dashboards` / `dashboard_items`），
    去重后无重复表名。
  - 消歧同名测试辅助函数：808 的 `seedProject` / `seedTopic` 重命名为
    `seedSecondBatchProject` / `seedSecondBatchTopic` 并更新 808 四个 PG 测试调用；
    810 的 `seedProject` / `seedTopic`（含显式 title/name）保持原名与签名；双方所有
    seed 辅助（`seedDevices`、`seedProviderModel`、`seedInstalledPlugin`、`seedTask`、
    `seedParsedFileCache`）均保留，未删减任何测试数据构造。
- `internal/domain/integration/README.md`、`tools/README.md`：保留 808/809/810 全部
  批次小节、适配器表、目录说明与交付报告引用；批次号统一为 808=第十三批、
  809=第十四批、810=第十五批。同步更新 805 wiring 章节中“第三批/UI 仍留待后续 wiring”
  的过期描述。

### LOBE-811（inbound webhook 运行期规则）

- `internal/domain/integration/README.md`：合并双方全部章节，保留 808/809/810 批次说明
  与 811 的第十三批（集成后统一为第十六批）说明及 worktree 记录；保留 811 新增的
  目录表行、RPC 列表、作用域/权限规则、测试说明与差异缺口，以及 808/809/810 批次内容。
- `go.mod`：接受 811 将 `golang.org/x/text v0.44.0` 由 indirect 提升为直接依赖。
- `proto/lobehub/v1/integration/inbound_webhook.proto` 与 `gen/{go,rust,ts}` 无冲突；
  合并后执行 `make gen`（`make gen-check` 内含）重新生成并校验与提交内容一致。

### LOBE-812（edge 真实流量矩阵与 scope 审计）

- 无冲突，自动合并；`scope.go`、`runtime.go`、`server.go`、`edge_traffic_matrix_pg_test.go`
  及三份 edge README 与报告全部保留。

### LOBE-813（Topic 收尾）

- 无冲突，自动合并；`conversation.proto` 与 `gen/{go,rust,ts}`、conversation
  api/store/app/wiring 全部新增与修改、`knowledge/wiring/knowledge_base_access.go`
  扩展、conversation 三份 README 与交付报告全部保留。`make gen-check` 校验生成物一致。

未丢弃任一分支持有 RPC、proto、store、app、api、适配器、工具、端口、测试或 wiring 代码。

## 4. 组合根 / wiring 核对结果

### 4.1 组合根构造函数（全部保留）

- 首批（LOBE-805）：`NewBuiltinDependencies`、`NewBuiltinTools`、`NewRegistry`。
- 第二批（LOBE-808）：`SecondBatchDependencies`、`NewSecondBatchDependencies`、
  `NewSecondBatchBuiltinTools`、`NewSecondBatchRegistry`、`NewAllBuiltinTools`、
  `NewAllRegistry`；选项 `WithAgentMarketToolSearcher`、`WithAgentCallRuntime`、
  `WithGroupDispatchRuntime`、`WithSkillRunner`、`WithSkillMarket`、
  `WithLobeAgentRuntime`、`WithLiteXMLNodeEditor`。
- 第三批（LOBE-809）：`NewContentInteractionDependencies`、
  `NewContentInteractionTools`、`NewContentInteractionRegistry`、`NewCombinedRegistry`；
  `NewBuiltinDependencies` 同时填充 `ContentInteraction`。
- 第四批（LOBE-810）：`WithUI`、`WithUIPorts`、全部端口/存储注入选项、
  `NewUIBuiltinDependencies`、`NewUIBuiltinTools`、`NewUIRegistry`、
  `NewDeferredA2UIPort`、`NewDeferredAUVPort`。

### 4.2 工具集合（36 个 canonical identifier，3 个 legacy alias）

- 首批（6）：`lobe-calculator`、`lobe-knowledge-base`、`lobe-user-memory`、
  `lobe-message`、`lobe-task`、`builtin-goal`（alias `lobe-goal`）。
- 第二批（15，LOBE-808）：`lobe-work`、`lobe-agent-builder`、`lobe-agent-documents`、
  `lobe-agent-management`、`agent-signal-review`、`agent-signal-reflection`、
  `agent-signal-feedback-intent`、`agent-signal-skill-management`、
  `lobe-group-agent-builder`、`lobe-group-management`、`lobe-agent`、`builtin-skills`
  （alias `lobe-skills`）、`lobe-skill-store`、`lobe-skill-maintainer`、`builtin-project`。
- 第三批（9，LOBE-809）：`lobe-notebook`、`lobe-page-agent`、`lobe-brief`、
  `lobe-verify`、`lobe-acceptance-evidence`、`lobe-self-feedback-intent`、
  `lobe-activator`、`lobe-creds`、`lobe-user-interaction`。
- 第四批（6，LOBE-810）：`lobe-a2ui`、`builtin-artboard`、`lobe-canvas`、
  `builtin-dashboard`（alias `lobe-dashboard`）、`lobe-attachments`、`lobe-computer-use`。

核对结果：

- `NewAllRegistry` = 21（首批 6 + 第二批 15），`NewSecondBatchRegistry` = 15。
- `NewContentInteractionRegistry` = 9，`NewCombinedRegistry` = 15（首批 6 + 第三批 9）。
- `NewUIRegistry` = 6，`NewRegistry(db, WithUI())` = 12（首批 6 + 第四批 6）。
- 跨批次并集核对（临时 PG 测试 `TestIntegrationUnionUnique`，执行后删除）：
  `all(21) ∪ content(9) ∪ ui(6)` 共 36 个 canonical identifier，跨集合重复 0，
  legacy alias `lobe-goal` / `lobe-skills` / `lobe-dashboard` 均存在；退出码 0。
- 各分支自身 PG 测试均对各自 registry 的数量、逐 identifier 注册、legacy alias、
  fail-closed 与无重复注册作出断言，全量测试通过。

### 4.3 领域适配器核对（全部编译并进入组合根）

- `knowledge/wiring`：`NewNotebookAdapter`、`NewPageAgentAdapter`、
  `NewAttachmentsAdapter`（+ 既有 `NewKnowledgeBaseAdapter`、`NewMemoryAdapter`、
  `PlanDocumentAdapter`）。
- `workspace/wiring`：`NewWorkAdapter`、`NewProjectAdapter`、`NewBriefAdapter`、
  `NewArtboardAdapter`、`NewCanvasAdapter`、`NewDashboardAdapter`（+ 既有
  `NewTaskAdapter`、`NewGoalAdapter`）。
- `agent/wiring`：`NewAgentBuilderAdapter`、`NewAgentManagementAdapter`、
  `NewAgentDocumentsAdapter`、`NewAgentSignalProposalAdapter`、
  `NewGroupAgentBuilderAdapter`、`NewGroupManagementAdapter`、`NewVerifyAdapter`、
  `NewAcceptanceEvidenceAdapter`、`NewSelfIterationAdapter`、`NewActivatorAdapter`、
  `NewCredsAdapter`、`NewUserInteractionAdapter`、`NewSkillDocumentAdapter`。
- `conversation/wiring`：`TopicDocumentAdapter`、`ProjectTopicAdapter`、`NewTopicAccessGuard`
  （LOBE-813 上下文可见性/资源权限守卫）。
- `integration/wiring`：`NewDeviceAdapter`、`NewPluginAdapter`、`NewSkillsAdapter`、
  `NewSkillStoreAdapter`、`NewSkillMaintainerAdapter`。
- `model/wiring`：`ProviderCatalog`。
- `workspace/store`：新增 `WorkStore` 查询支撑、`ArtboardStore`、`CanvasStore`、
  `DashboardStore` 及 `project_environment_config` 查询；全部真实 PG 测试通过。

### 4.4 其余分支交付核对

- LOBE-811：`InboundWebhookService` per-kind schema/payload、generic identifier 唯一化、
  channel delivery 作用域校验、create limit、wake 配额原子操作、state merge CAS、
  3 个新增 RPC 与全量测试均保留。
- LOBE-812：`middleware/scope.go` 作用域规则、traffic matrix 测试、`edge/assembly`
  与 `edge/server` 变更、报告 `docs/development/native-layer3-edge-traffic-matrix-report.md`
  均保留。
- LOBE-813：conversation Topic 查询/feed/goal handoff/维护与权限守卫、proto/生成物、
  交付报告 `internal/domain/conversation/LOBE-813-delivery-report.md` 均保留。

## 5. 门禁原始结果

执行时使用完整 PATH：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 5.1 `go test -p 1 -count=1 ...`（EXIT=0）

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	21.328s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.094s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	24.686s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.054s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	19.413s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	29.894s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	49.364s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	29.625s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.012s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.038s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	95.495s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	23.914s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	19.743s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	5.140s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/api	16.558s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/app	10.815s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/core	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/store	25.597s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	16.975s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	19.987s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/model	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/api	2.210s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app	8.794s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/auth	0.036s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui	0.235s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/router	0.037s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing	1.944s
?   	github.com/hardy-one/lobehub-native/internal/domain/model/core	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/anthropic	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/bedrock	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/gemini	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/ollama	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openaichat	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openairesponses	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/providers	0.032s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/store	2.065s
?   	github.com/hardy-one/lobehub-native/internal/domain/model/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.044s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	2.821s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.417s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.604s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.052s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.309s
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.631s
?   	github.com/hardy-one/lobehub-native/cmd/lobe-gateway	[no test files]
EXIT=0
```

### 5.2 `go vet ./...`（EXIT=0）

```text
VET_EXIT=0
```

### 5.3 `golangci-lint run ./...`（EXIT=0）

```text
0 issues.
LINT_EXIT=0
```

### 5.4 构建（EXIT=0）

```text
$ go build ./...
BUILD_EXIT=0
$ CGO_ENABLED=0 go build ./...
CGO_BUILD_EXIT=0
```

### 5.5 `make gen-check`（EXIT=0）

```text
cd proto && buf generate
sqlc generate
EXIT=0
```

### 5.6 `cd proto && buf lint && buf breaking --against buf.baseline.bin`（EXIT=0）

```text
=== buf lint ===
BUF_LINT_EXIT=0
=== buf breaking ===
BUF_BREAKING_EXIT=0
```

## 6. 合并拓扑与文件核对

```text
merge commit 数量: 6
顺序: LOBE-808 -> LOBE-809 -> LOBE-810 -> LOBE-811 -> LOBE-812 -> LOBE-813
每个 merge commit: parents=2
父提交验证:
3d6e170f9e31f9c136cd9e27aa0eac08da8eba4b -> c00222018c004d63433e8b76f6635ab235ab3723
78ee12a192c1907914136464c9f40c07e6ee4c57 -> 3d6e170f9e31f9c136cd9e27aa0eac08da8eba4b
942905dfe250c65a352ef5b41e4524838cf976cc -> 78ee12a192c1907914136464c9f40c07e6ee4c57
ea707efb78dcb4eb884452b3d88bfe0f853ececc -> 942905dfe250c65a352ef5b41e4524838cf976cc
e177b3940dd5b8b685c7538536d116ae6efeddc6 -> ea707efb78dcb4eb884452b3d88bfe0f853ececc
1d07f2b00cb11d09214b0ddf4b7a32c8cbff5d0c -> e177b3940dd5b8b685c7538536d116ae6efeddc6
（各 merge commit 第二父提交分别为 LOBE-808 至 LOBE-813 期望分支 HEAD）
六分支 HEAD 均为最终 code HEAD 的祖先: yes
按各分支相对基线新增文件核对主线: added_paths_checked=82 missing_added=0
按各分支相对基线新增/修改路径核对主线: checked_changed_or_added_paths=151 missing=0
```

## 7. 临时数据库与工作区检查

```text
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1;"
（无输出；lobe_native 残留计数 0）
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl';"
lobechat_test_hl
```

- 测试结束后无 `lobe_native_%` 临时库残留，`lobechat_test_hl` 完好未被删除。
- `git status --porcelain` 最终为空（本集成记录与 README 整理已提交），主线 worktree 干净。
- 未执行 `git push`；`git ls-remote origin refs/heads/refactor/native-backend` 无输出，
  远端不存在该分支引用。
