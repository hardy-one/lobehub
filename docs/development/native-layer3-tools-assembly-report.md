# L3 ToolRegistry 全量 wiring 接入 assembly/cmd 交付报告（LOBE-833）

## 1. 基线与隔离

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 启动前基线 SHA：`8b89827fbdcf760490088e4784c95f523623efca`
  （`📝 docs(integration): record Layer 3 batch 16 integration and gates (LOBE-828)`）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-tools-assembly-ap`
- 本任务分支：`refactor/native-layer3-tools-assembly-ap`
- 实现提交 / 门禁对象 HEAD：
  `e9c54644c049f23e37cf2f2ba198ce1fbb2775d0`
  （`✨ feat(edge): wire Tier 1 tool registry into assembly (LOBE-833)`）
- 主 checkout `/home/hardy/Workspace/LobeHub/lobehub` 未改动；未 push。
- 本报告随后续 `docs(edge)` 提交交付，位于实现提交之上；任务评论记录包含该
  docs 提交的最终 HEAD。

基线确认原始输出：

```text
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite rev-parse HEAD
8b89827fbdcf760490088e4784c95f523623efca
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite status --short --branch
## refactor/native-backend
```

## 2. 交付范围与组合根映射

`assembly.New` 使用同一 `*sql.DB` 与注入 clock，通过现有 `tools/wiring` 组合函数构建
Tier 1 `*tools.Registry`，并由 `Runtime.ToolRegistry()` 提供给上层 AgentRuntime：

| 批次 | 组合函数 / 适配器来源 | 工具数 | 说明 |
| --- | --- | ---: | --- |
| 首批 Tier 1（LOBE-797 / 805） | `toolswiring.NewBuiltinDependencies(db, WithClock(now), WithUI())` | 6 | calculator、knowledge-base、user-memory、message、task、goal（含 `lobe-goal` alias） |
| 第二批 Tier 1（LOBE-801 / 808） | `toolswiring.NewSecondBatchDependencies(db, WithClock(now))` | 15 | 12 个工具包 + agent-signal 四种模式，保留 `lobe-skills` alias |
| 内容 / 交互 / 验证（LOBE-802 / 809） | 同上 `NewBuiltinDependencies` 内已装配的 `ContentInteraction` | 9 | notebook、page-agent、brief、verify、acceptance-evidence、self-iteration、activator、creds、user-interaction |
| UI / 产物协议（LOBE-803 / 810） | `WithUI()` 触发的 `buildUIDependencies` | 6 | attachments、artboard、canvas、dashboard（真实 PG）；A2UI、Computer Use 使用既有 deferred fail-closed 端口 |
| **合计** | `composeToolRegistry` → `tools.NewBuiltinRegistry` | **36** | 精确校验 `tools.BuiltinIdentifiers()`（30）+ `tools.UIBuiltinIdentifiers()`（6）全部存在，无不一致 |

组合后还会用 `Registry.List()` 刷新真实 `ActivatorAdapter` 的可发现工具目录，使
activator 覆盖全部 36 个 Tier 1 工具，不改变任何工具 manifest 语义。

Provider / 生命周期接线：

- `internal/edge/assembly/tools.go`：`buildToolRegistry`、`composeToolRegistry`、
  `validateTier1Registry`；`db == nil`、任一批次构造失败、UI 依赖缺失、注册数不等于
  36 或缺少任一预期 identifier 时均 fail closed。
- `internal/edge/assembly/runtime.go`：`Runtime.toolRegistry` 字段与
  `Runtime.ToolRegistry() *tools.Registry` getter；`assembly.New` 在构造 edge server
  前完成组合，失败时关闭已创建的数据库资源；启动日志记录 `tier1_tools=36`。
- `cmd/lobe-core/main.go`：监听前确认 `Runtime.ToolRegistry() != nil`，记录
  `lobe-core tool registry ready tier1_tools=36` 后才开始接受 HTTP 流量。
- 未新增 ConnectRPC、proto、数据库迁移或业务域行为；未改动既有工具 manifest。

## 3. Tier 2/3 与 fail-closed 边界

- 11 个 Tier 2/3 与网络工具（`Tier2Identifiers()`）**保持未注册**：真实
  `RunnerPort` / `DeviceRelayPort` / `HTTPPort` / `SSRFGuard` 尚属后续 gateway /
  runner / AgentRuntime 装配；当前 registry 不含这些 identifier，调用返回
  `unknown_tool`，不伪造执行成功。
- UI 批次 A2UI / Computer Use 按既有约定注册为 deferred 端口，调用返回
  `unavailable`。
- `tools.NewBuiltinDependencies` 中未注入的可选运行时能力（AgentCallRuntime、
  GroupDispatchRuntime、LobeRuntime、SkillRunner、SkillMarket、LiteXMLNodeEditor）
  继续由既有适配器返回明确的未配置错误。

## 4. 测试覆盖

新增 / 更新测试：

- `internal/edge/assembly/tools_test.go`
  - `TestBuildToolRegistryRequiresDatabase`：`buildToolRegistry(nil)` fail closed；
  - `TestComposeToolRegistryRejectsPartialDependencies`：空依赖与缺失第二批
    `ProjectPort` 均 fail closed；
  - `TestNilRuntimeToolRegistry`：nil Runtime getter 返回 nil。
- `internal/edge/assembly/tools_pg_test.go`
  - `TestRuntimeToolRegistryRealPG`：真实 PostgreSQL 17 临时库
    `lobe_native_edge_assembly_*`，验证 `Runtime.ToolRegistry()` 精确注册 36 个
    Tier 1 identifier、无 Tier 2/3 identifier、启动日志带 `tier1_tools=36`；
  - 经真实 PG 执行代表性工具：`lobe-calculator` `calculate`、
    `lobe-user-memory` `addContextMemory`、`lobe-work` `createWork`、
    `lobe-notebook` `createDocument`，断言对应 `user_memories` / `works` /
    `documents` 行落库；
  - `lobe-a2ui` deferred 端口返回 `unavailable`；
  - `lobe-web-browsing` 未注册返回 `unknown_tool`。
- `cmd/lobe-core/e2e_pg_test.go`：真实 `run()` 与编译后二进制 smoke 均断言启动输出包含
  `tier1_tools=36`。
- 原有 `internal/edge/assembly` 服务挂载、authn、scope 矩阵、graceful shutdown 与
  `cmd/lobe-core` 回归测试保持通过。

测试临时库仍由各包 `TestMain` 创建/退出时 `DROP DATABASE ... WITH (FORCE)`，只检查
本次 run 前缀残留，不触碰 `lobechat_test_hl`。

## 5. 门禁命令与原始输出

完整 PATH：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 5.1 `go test`

```text
$ go test -p 1 -count=1 ./internal/edge/... ./internal/domain/integration/tools/... ./cmd/...
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.039s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	3.123s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.562s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.943s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.180s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.313s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.051s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	22.771s
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	7.990s
?   	github.com/hardy-one/lobehub-native/cmd/lobe-gateway	[no test files]
```

### 5.2 `go vet`

```text
$ go vet ./internal/edge/... ./internal/domain/integration/tools/... ./cmd/...
(no output; exit 0)
```

### 5.3 `golangci-lint`

```text
$ golangci-lint run ./internal/edge/... ./internal/domain/integration/tools/... ./cmd/...
0 issues.
```

### 5.4 `go build`

```text
$ go build ./...
```

### 5.5 `CGO_ENABLED=0 go build`

```text
$ env CGO_ENABLED=0 go build ./...
```

### 5.6 `make gen-check`

```text
$ make gen-check
cd proto && buf generate
sqlc generate
```

### 5.7 Worktree 与临时库收尾

```text
$ git rev-parse HEAD
e9c54644c049f23e37cf2f2ba198ce1fbb2775d0
$ git status --short --branch
## refactor/native-layer3-tools-assembly-ap
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_edge_assembly_%' OR datname LIKE 'lobe_native_edge_cmdcore_%' OR datname LIKE 'lobe_native_integration_tools_%' ORDER BY 1"
(no rows)
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

检查与最终审计期间，共享 PostgreSQL 中可能瞬时出现其他并发任务的
`lobe_native_agent_*` / `lobe_native_conversation_*` 活动临时库；它们不属于本任务
前缀，未被触碰。本任务的 `lobe_native_edge_assembly_*`、
`lobe_native_edge_cmdcore_*` 与 `lobe_native_integration_tools_*` 临时库均无残留，
`lobechat_test_hl` 保持存在。

## 6. 明确未做

- 不实现真实 AgentRuntime；仅提供 `Runtime.ToolRegistry()` 供后续 AgentRuntime 获取。
- 不注册 Tier 2/3 的 11 个工具，不实现真实 `lobe-gateway` / runner / 设备隧道 /
  外部网络 / 外部供应商调用；未注入 runner 时保持 fail closed。
- 不实现动态审批 resolver、parked ticket 持久化、轮询/重试 worker。
- 不新增 ConnectRPC / proto / 数据库迁移，不修改既有工具 manifest 语义或 Node 源码。
- 未 push；主线 worktree 与主 checkout 未改动。
