> **历史快照**：本文记录第 13 批（LOBE-801 ~ LOBE-807）交付时的工具适配器与挂载状态；当时仅 LOBE-805 首批六工具具备真实领域适配器，后续第 14 批已合并 LOBE-808/809/810（第二、三、四批 Tier 1 真实适配器）与后续服务挂载。当前状态请以 `internal/domain/integration/README.md`、`internal/domain/integration/tools/README.md` 与 `internal/edge/assembly/README.md` 为准；历史门禁证据与数字保持原样。

# Layer 3 第 13 批集成记录（LOBE-801 ~ LOBE-806 / LOBE-807）

## 1. 基线与最终状态

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 集成前基线 HEAD：`6d2a5822be9d8ad0f34bced2b966c527311fdfc8`
- 最终代码 HEAD（本集成记录提交的父提交）：`8383bf9e7a5120cb2a685b976d39b73a6b2d762f`
- 本集成记录提交位于上述代码 HEAD 之上；未 push
  （`git ls-remote origin refs/heads/refactor/native-backend` 无输出，远端不存在该分支引用）。

## 2. 六个分支的合并顺序与提交

合并前逐一确认六个分支 HEAD 与任务指定 SHA 完全一致。严格按 801 → 802 → 803 → 804 →
805 → 806 顺序执行 `git merge --no-ff`，每个 merge commit 均有两个父提交。

| 顺序 | 任务 | 分支 | 分支 HEAD SHA | Merge commit | Merge 提交信息 |
| --- | --- | --- | --- | --- | --- |
| 1 | LOBE-801 | `refactor/native-layer3-integration-tools-agent-n` | `75cbcb77c9c02a750e14114da4c463a14c23528a` | `ccc810041a044f91a84f1b09274af9aef5e862c9` | `🔀 merge(integration): integrate LOBE-801 builtin tools batch 2` |
| 2 | LOBE-802 | `refactor/native-layer3-integration-tools-content-o` | `5f5cd9b24bd91e6448d70ac6cad68ae9db8c00ec` | `82cb2316c0bc76bb786abb731f9dee0c67eaefd0` | `🔀 merge(integration): integrate LOBE-802 content interaction tools batch 3` |
| 3 | LOBE-803 | `refactor/native-layer3-integration-tools-ui-p` | `551cfcef5b7b3a85b90010e7eba6adbdc0088b98` | `17783b28d6e99a3d1952353f91b899511dd917c5` | `🔀 merge(integration): integrate LOBE-803 UI artifact tools batch 4` |
| 4 | LOBE-804 | `refactor/native-layer3-integration-tools-runner-q` | `45023a9f48e82d668cb1f6e29b153e94ff171686` | `8690d99c7e9f1e077b6107d6670c9035925f4a89` | `🔀 merge(integration): integrate LOBE-804 tier2 tier3 network tools batch 5` |
| 5 | LOBE-805 | `refactor/native-layer3-integration-tools-wiring-r` | `4f36b09e161a30e16f796c37ef65ec2b067d1d77` | `34444fd373ef607f736d6c8fa2d4c3f1d273392b` | `🔀 merge(integration): integrate LOBE-805 builtin tools wiring adapters` |
| 6 | LOBE-806 | `refactor/native-layer3-integration-mcp-connect-s` | `fe71a96a24c675e1d4364cc84cd57e0be8f7c0ef` | `8383bf9e7a5120cb2a685b976d39b73a6b2d762f` | `🔀 merge(integration): integrate LOBE-806 remote MCP connector calls` |

## 3. 冲突处理摘要

### LOBE-802（第三批工具）

- `internal/domain/integration/tools/types.go`：合并 `Scope` 字段并集，保留 LOBE-801 的
  `ProjectID` / `GroupID` 与 LOBE-802 的 `DocumentID` / `ToolCallID`，不丢失任一字段。
- `internal/domain/integration/tools/builtins.go`：将首批 6 个、LOBE-801 的 15 个
  identifier 与 LOBE-802 的 `ContentInteraction` 9 个 identifier 一并接入
  `BuiltinDependencies`、`NewBuiltinTools` 与 `BuiltinIdentifiers`，注册总数重建为 30。
- `internal/domain/integration/tools/builtins_test.go`：合并两批测试桩并更新为 30 个
  manifest；保留 LOBE-802 的逐端口缺失检查。
- `internal/domain/integration/README.md` 与 `internal/domain/integration/tools/README.md`：
  保留 801、802 全部批次小节、目录说明与交付报告引用。

### LOBE-803（UI / 产物协议工具）

- `internal/domain/integration/tools/builtins.go`：增加可选 `UI *BuiltinUIDependencies`，
  前三个必需批次保持 30 个工具；`UI` 非 nil 时再注册 6 个 UI/产物协议工具并通过
  `UIBuiltinIdentifiers()` 独立列出，合计 36 个。
- `internal/domain/integration/tools/builtins_ui_test.go`：将原本只构造首批 6 个端口的测试
  基线提升为合并后的必需端口集，验证无 UI 时 30 个、带 UI 时 36 个。
- README 合并双方全部小节与目录表，不丢弃任一 UI 工具说明。

### LOBE-804（Tier 2/3 与网络工具）

- `internal/domain/integration/tools/builtins.go`：增加可选 `Tier2 *Tier2Dependencies`，
  在必需三批 30 个工具基础上注册 11 个 Tier 2/3 与网络工具；UI + Tier2 同时启用时为
  47 个 canonical identifier。
- `internal/domain/integration/tools/types.go`：合并 `Scope.DeviceID` 与既有全部字段，
  并保留 LOBE-804 新增的 `Execution` / `ToolOutput` 的 `Status`、`Parked` 字段。
- `internal/domain/integration/tools/tier2_manifest_test.go`：改用合并后的测试依赖，
  校验基础 30 个与带 Tier2 的 41 个工具。
- 语义符号冲突：LOBE-802 `activator_test.go` 的测试辅助函数 `webBrowsingManifest` 与
  LOBE-804 `tier2_network_manifests.go` 的同名生产函数冲突，重命名为
  `activatorWebBrowsingManifest`，仅消歧测试辅助符号，不删减任何测试或工具语义。
- README 合并双方批次章节与目录行。

### LOBE-805（真实领域适配器与 wiring）

- 无自动合并代码冲突；集成语义适配：LOBE-805 的 `NewBuiltinDependencies` 只提供首批
  六个工具的真实适配器，而合并后的 `tools.NewBuiltinTools` 已要求 LOBE-801/802 端口。
  为保留 805 的组合根契约，`tools/wiring.NewBuiltinTools` 使用
  `newFirstBatchBuiltinTools` 直接构造 805 首批六工具真实适配器组合，
  `tools/wiring.NewRegistry` 仍通过 `tools.NewRegistry` 包装该首批六工具；805 的
  knowledge / conversation / workspace wiring 与全部真实 PG 适配器原样保留。
- `tools/wiring/wiring_pg_test.go`：保留首批六工具断言，并将
  `tools.BuiltinIdentifiers()` 断言更新为合并后的 30 个必需 identifier 且包含首批六个。
- README 保留 805 的适配器、组合根与真实 PG 测试说明，并明确其只接线首批六工具；
  第二至五批仍由 `tools` 包端口 + fake 测试覆盖。

### LOBE-806（远程 MCP 连接）

- 代码、proto 与生成物无冲突；`ConnectorToolService`、MCP handler/app/store/core
  扩展及 LOBE-806 交付报告全部保留。
- `internal/domain/integration/README.md` 发生冲突，合并双方全部章节、worktree 记录、
  目录行、RPC 说明与差异缺口，LOBE-806 文档内容无遗漏。
- 在 LOBE-806 merge 提交中补充最终组合测试
  `TestBuiltinRegistryIncludesAllBatches`，直接验证 47 个 canonical identifier 与
  `lobe-goal` / `lobe-skills` / `lobe-dashboard` 三个 legacy alias。

未丢弃任一分支持有 RPC、store、app、api、工具、端口、测试或 wiring 代码。

## 4. 最终工具注册清单（47 个 canonical identifier）

最终组合由 `tools.NewBuiltinTools` / `tools.NewBuiltinRegistry` 提供：

- 首批（6 个）：`lobe-calculator`、`lobe-knowledge-base`、`lobe-user-memory`、
  `lobe-message`、`lobe-task`、`builtin-goal`（alias `lobe-goal`）。
- LOBE-801 第二批（15 个 identifier）：`lobe-work`、`lobe-agent-builder`、
  `lobe-agent-documents`、`lobe-agent-management`、`agent-signal-review`、
  `agent-signal-reflection`、`agent-signal-feedback-intent`、
  `agent-signal-skill-management`、`lobe-group-agent-builder`、`lobe-group-management`、
  `lobe-agent`、`builtin-skills`（alias `lobe-skills`）、`lobe-skill-store`、
  `lobe-skill-maintainer`、`builtin-project`。
- LOBE-802 第三批（9 个）：`lobe-notebook`、`lobe-page-agent`、`lobe-brief`、
  `lobe-verify`、`lobe-acceptance-evidence`、`lobe-self-feedback-intent`、
  `lobe-activator`、`lobe-creds`、`lobe-user-interaction`。
- LOBE-803 UI / 产物协议（6 个）：`lobe-a2ui`、`builtin-artboard`、`lobe-canvas`、
  `builtin-dashboard`（alias `lobe-dashboard`）、`lobe-attachments`、
  `lobe-computer-use`。
- LOBE-804 Tier 2/3 与网络工具（11 个）：`lobe-remote-device`、`lobe-local-system`、
  `claude-code`、`builtin-agent-mail`、`lobe-mcp-events`、`lobe-cloud-sandbox`、
  `lobe-browser`、`lobe-image-generation`、`lobe-video-generation`、
  `lobe-web-browsing`、`lobe-webhook`。

合计 47 个 canonical identifier（6 + 15 + 9 + 6 + 11），覆盖 44 个工具包；其中
`agent-signal` 一个工具包贡献 4 个持久化 identifier。另保留 3 个 legacy alias：
`lobe-goal`、`lobe-skills`、`lobe-dashboard`。`TestBuiltinRegistryIncludesAllBatches`
已校验完整集合、无遗漏、无重复。

LOBE-805 的 `tools/wiring` 组合根明确提供首批六个真实领域适配器；其余 801–804 工具
仍以端口契约与 fake 测试存在，未被静默删减或伪装配。

## 5. 门禁原始结果

执行时使用完整 PATH：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 5.1 `go test -p 1 -count=1 ...`（EXIT=0）

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	18.928s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.002s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.093s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	24.329s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.055s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	5.671s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	29.526s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	45.595s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	29.539s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.010s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	97.349s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	24.354s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	20.977s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	4.975s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/api	16.610s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/app	11.470s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/core	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/store	24.818s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	17.679s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	20.698s
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.037s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	2.189s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.776s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.707s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.058s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.308s
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.909s
?   	github.com/hardy-one/lobehub-native/cmd/lobe-gateway	[no test files]
EXIT=0
```

### 5.2 `go vet ./...`（EXIT=0）

```text
（无输出，退出码 0）
```

### 5.3 `golangci-lint run ./...`（EXIT=0）

```text
0 issues.
```

### 5.4 构建（EXIT=0）

```text
$ go build ./...
EXIT=0
$ CGO_ENABLED=0 go build ./...
EXIT=0
```

### 5.5 `make gen-check`（EXIT=0）

```text
cd proto && buf generate
sqlc generate
EXIT=0
```

### 5.6 `cd proto && buf lint && buf breaking --against buf.baseline.bin`（EXIT=0）

```text
EXIT=0
```

## 6. 合并拓扑与文件核对

```text
merge commit 数量: 6
顺序: LOBE-801 -> LOBE-802 -> LOBE-803 -> LOBE-804 -> LOBE-805 -> LOBE-806
每个 merge commit: parents=2
父提交验证:
ccc810041a044f91a84f1b09274af9aef5e862c9 -> 6d2a5822be9d8ad0f34bced2b966c527311fdfc8
82cb2316c0bc76bb786abb731f9dee0c67eaefd0 -> ccc810041a044f91a84f1b09274af9aef5e862c9
17783b28d6e99a3d1952353f91b899511dd917c5 -> 82cb2316c0bc76bb786abb731f9dee0c67eaefd0
8690d99c7e9f1e077b6107d6670c9035925f4a89 -> 17783b28d6e99a3d1952353f91b899511dd917c5
34444fd373ef607f736d6c8fa2d4c3f1d273392b -> 8690d99c7e9f1e077b6107d6670c9035925f4a89
8383bf9e7a5120cb2a685b976d39b73a6b2d762f -> 34444fd373ef607f736d6c8fa2d4c3f1d273392b
（各 merge commit 第二父提交分别为 LOBE-801 至 LOBE-806 期望分支 HEAD）
六分支 HEAD 均为最终 code HEAD 的祖先: yes
按各分支相对基线新增文件核对主线: added_paths_checked=108 missing_added=0
按各分支相对基线新增/修改路径核对主线: checked_changed_or_added_paths=149 missing=0
```

## 7. 临时数据库与工作区检查

```text
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1;"
（无输出；lobe_native 残留计数 0）
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl';"
lobechat_test_hl
```

- 测试结束后无 `lobe_native_%` 临时库残留，`lobechat_test_hl` 完好未被删除。
- `git status --porcelain` 最终为空，主线 worktree 干净。
- 未执行 `git push`；`git ls-remote origin refs/heads/refactor/native-backend` 无输出，
  远端不存在该分支引用。
