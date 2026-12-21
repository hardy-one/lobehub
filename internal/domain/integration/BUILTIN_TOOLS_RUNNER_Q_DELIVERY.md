# LOBE-804 交付报告：L3 Builtin Tools 第五批 Tier 2/Tier 3 与网络工具 Runner/Relay 契约

## 基线 / 分支 / 提交

- 主线基线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 HEAD：`6d2a5822be9d8ad0f34bced2b966c527311fdfc8`
- 行为冻结基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-runner-q`
- 分支：`refactor/native-layer3-integration-tools-runner-q`
- 实现提交：`aa37194c0cfc9a662461463358b22eb44e70a70b`
  (`✨ feat(integration): add Tier2/3 and network builtin tool runner contracts (LOBE-804)`)
- 未 push；本报告随后以 docs 提交入库，最终 HEAD 以任务评论为准。

## 交付范围

### 1. Runner / DeviceRelay / HTTP / SSRF 可注入端口与执行契约

- `runner_contracts.go`
  - `RunnerPort`：`Run(ctx, scope, RunnerRequest)` / `Resume(ctx, scope, ticketID)` /
    `Cancel(ctx, scope, ticketID)`；`RunnerRequest` 只含 `ToolIdentifier`、`Action`、
    已验证 `Arguments`、`TimeoutMs`。
  - `DeviceRelayPort`：`Call` / `Resume` / `Cancel`；`DeviceRelayRequest` 含
    `ToolIdentifier`、`Action`、`DeviceID`、`SessionID`、`Arguments`、`TimeoutMs`。
  - `HTTPPort`：`Do(ctx, scope, HTTPRequest)`；提供 `NewHTTPClientPort` 与
    `NewHTTPClientPortWithLimit`（默认 8 MiB body 上限），可复用平台 SSRF 加固
    `*http.Client`。
  - `SSRFGuard`：`ValidateURL(ctx, scope, rawURL)`；`NewPlatformSSRFGuard` 复用
    `internal/platform/ssrf.Client.ValidateURL`。
  - `RunnerResult` 状态：`completed` / `parked` / `waiting` / `timed_out` / `canceled`；
    `ParkedState` 包含 `TicketID`、`Status`、`Kind`、`ToolIdentifier`、`Action`、
    `ResumeAction`、`PollAction`、`ExpiresAt`、`Metadata`（无密钥/上游原文）。
  - `AsyncTool`：附加 `Resume` / `Cancel` 方法；11 个工具全部实现。
  - `ToolOutput` / `Execution` 新增可选 `Status` 与 `Parked`；Registry 仅在状态为空或
    `completed` 时置 `Success=true`，parked/waiting/timed_out/canceled 永不自动成功。
- 执行器不阻塞等待设备/回调、不做轮询 sleep；参数校验、路由与结果映射之外全部交给
  注入端口。
- 原有 `ToolRegistry` / `Manifest` / JSON Schema / 权限 / `InterventionPolicy` /
  错误分类脱敏 / Scope 透传全部复用；`Scope` 增加可选 `DeviceID` 并原样透传到端口。
- `BuiltinDependencies.Tier2` 可选启用新批次；为 nil 时原 6 个 Tier 1 工具行为与既有
  测试保持不变。`NewTier2BuiltinTools` / `NewTier2BuiltinRegistry` 缺任一端口即失败；
  `Tier2Identifiers()` 返回排序后的 11 个 canonical identifier。

### 2. 工具清单、分层与端口映射

| identifier | 动作 | 权限 | Intervention | 端口 / 分层 |
| --- | --- | --- | --- | --- |
| `lobe-remote-device` | `listOnlineDevices`、`activateDevice`（2） | `device:read` / `device:write` | never | DeviceRelay |
| `lobe-local-system` | `readFile`、`searchFiles`、`moveFiles`、`writeFile`、`editFile`、`runCommand`、`getCommandOutput`、`killCommand`、`grepContent`、`globFiles`（10） | `local-system:read` / `local-system:write` | pathScopeAudit 动作静态化为 `required/pathScopeAudit`；`runCommand` 为 `required/shellCommandApproval`；其余 never | DeviceRelay |
| `claude-code` | `Agent`、`askUserQuestion`、`Bash`、`Edit`、`EnterWorktree`、`ExitWorktree`、`Glob`、`Grep`、`Monitor`、`Read`、`ScheduleWakeup`、`SendMessage`、`Skill`、`TaskCreate`、`TaskGet`、`TaskList`、`TaskOutput`、`TaskStop`、`TaskUpdate`、`TodoWrite`、`ToolSearch`、`WebFetch`、`WebSearch`、`Write`（24） | `claude-code:read` / `claude-code:write` | 执行/变更动作 `required/claudeCodeExecution`，`askUserQuestion` 为 `required/userQuestion`，其余 never | Runner（WebFetch 先经 SSRFGuard） |
| `builtin-agent-mail` | `listMailboxes`、`createMailbox`、`readInbox`、`searchMessages`、`readMessage`、`readThread`、`sendMessage`、`waitForMessage`（8） | `agent-email:read` / `agent-email:write` | `createMailbox`/`sendMessage` 为 `always/agentEmailOutboundAudit`，其余 never | Runner |
| `lobe-mcp-events` | `listEventTypes`、`subscribeEvent`、`listSubscriptions`、`renameSubscription`、`checkSubscription`、`unsubscribeEvent`（6） | `mcp-events:read` / `mcp-events:write` | `subscribeEvent`/`unsubscribeEvent` 为 `required/mcpEventsSubscription`，其余 never | Runner |
| `lobe-cloud-sandbox` | `executeCode`、`listFiles`、`readFile`、`searchFiles`、`moveFiles`、`writeFile`、`editFile`、`runCommand`、`getCommandOutput`、`killCommand`、`grepContent`、`globFiles`、`exportFile`、`analyzeStorage`、`deleteFiles`（15） | `cloud-sandbox:read` / `cloud-sandbox:write` | `executeCode`/`moveFiles`/`writeFile`/`editFile`/`runCommand` 为 `required/sandboxOperation`；`deleteFiles` 为 `always/cloudSandboxDeleteAudit`；其余 never | Runner |
| `lobe-browser` | `navigate`、`snapshot`、`click`、`fill`、`press`、`scroll`、`setViewport`、`screenshot`、`readPage`（9） | `browser:read` / `browser:control` | never | DeviceRelay |
| `lobe-image-generation` | `listImageModels`、`getImageModelParameters`、`generateImage`、`getImageGenerationStatus`（4） | `image-generation:read` / `image-generation:write` | never | Runner |
| `lobe-video-generation` | `listVideoModels`、`getVideoModelParameters`、`generateVideo`、`getVideoGenerationStatus`（4） | `video-generation:read` / `video-generation:write` | never | Runner |
| `lobe-web-browsing` | `search`（`maxCallsPerOperation: 10`）、`crawlSinglePage`、`crawlMultiPages`（3） | `web-browsing:read` | never | Runner（search）/ HTTPPort + SSRFGuard（crawl） |
| `lobe-webhook` | `listWebhooks`、`createWebhook`、`updateWebhook`、`setWebhookRoute`、`removeWebhookRoute`、`sendTestWebhook`、`listWebhookCalls`、`deleteWebhook`（8） | `webhook:read` / `webhook:write` | 变更动作 `required/webhookManagement`，读取 never | Runner |

### 3. 参数校验 / 长耗时语义 / 差异

- 语义校验：必填字符串非空；http(s) URL 绝对且有 host、拒绝 userinfo；`since`/`until`
  RFC3339；timeout/waitTimeout/limit 归一；browser 要求 `Scope.TopicID` 且会话键
  `topic:<TopicID>`；video `endImageUrl` 依赖 `imageUrl`；webhook update 至少一个变更
  字段；Claude Code 别名/互斥与 `ScheduleWakeup.delaySeconds` clamp [60,3600]；
  server schema 的 bounds/enum/additionalProperties/maxItems 仍由 Registry 校验。
- parked/waiting 必须带非空 `TicketID`，否则返回 `internal` 契约错误；parked/waiting/
  timed_out/canceled 的结果均 `Success=false`。Resume/Cancel 通过 `AsyncTool` 调注入
  端口，超时/取消由端口状态机完成；上下文取消/截止经 Registry 分类为
  `unavailable`（`"operation canceled"` / `"operation timed out"`）。
- 错误脱敏：端口未知错误 -> `internal` + `"tool execution failed"`；sentinel 映射保留；
  SSRF 拒绝 -> `permission_denied` 固定消息且不泄漏策略细节；HTTP 非 2xx 返回状态码
  固定错误、不回显 body。
- 动态审批差异：基线的 `pathScopeAudit` / `cloudSandboxDeleteAudit` /
  `agentEmailOutboundAudit` 动态 resolver 在静态 `InterventionPolicy` 中映射为
  `required`/`always` + 原 type；动态 safe/out-of-scope 判定留给后续 gateway/组合根。
- `claude-code` 基线包无 `manifest.ts`（仅 `types.ts` 的动作名/参数类型），本包据其
  补出 24 动作契约 manifest；具体 CC 进程/协议执行留给 RunnerPort。
- 图像/视频生成只交付模型目录、参数查询、生成与状态查询契约；等待/长耗时由
  RunnerPort 返回 parked/waiting/timed_out，不在工具内等待真实 provider。

### 4. 文档

- 更新 `internal/domain/integration/tools/README.md`：新增 Tier 2/3 与网络工具章节
  （端口契约、11 工具映射、状态机语义、参数校验差异、未实现项、测试覆盖）。
- 更新 `internal/domain/integration/README.md`：第七批交付范围、基线、目录表、缺口。
- 新增本报告 `internal/domain/integration/BUILTIN_TOOLS_RUNNER_Q_DELIVERY.md`。

## 测试覆盖

- `tier2_manifest_test.go`：11 工具注册与排序（共 17 工具）、全部动作清单、manifest
  可序列化、权限/intervention/maxCalls 断言、必需端口缺失 loud fail、Tier2 nil 保留
  原 6 工具、`NewBuiltinTools` 17 工具。
- `tier2_runtime_test.go`：11 工具经 Runner/Relay 路由与 Scope 透传、权限/actor/审批门
  （含 mode/type 元数据与未审批不调用端口）、parked/waiting 不自动成功、Resume/Cancel
  经 AsyncTool 端口调用、timed_out 结果、无效 parked、端口 deadline 分类、错误脱敏与
  sentinel 分类、逐工具非法参数、Claude Code WebFetch SSRF 拒绝且不调用 Runner、
  `httptest.Server` 本地 HTTP crawl（单页/多页/500）、SSRF 拒绝不发起 HTTP、search
  经 RunnerPort、`NewPlatformSSRFGuard` 适配器。
- `tier2_fakes_test.go`：fake Runner/DeviceRelay/HTTP/SSRF，记录 Scope 与请求、支持
  scripted Run/Resume/Cancel。测试不访问外网、不使用真实设备/gateway/runner。

## 门禁原始输出

完整 PATH：
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH`

```text
$ git rev-parse HEAD
aa37194c0cfc9a662461463358b22eb44e70a70b

$ go test -p 1 -count=1 ./internal/domain/integration/...
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	28.570s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.002s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.090s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	29.165s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.027s

$ go vet ./internal/domain/integration/...
(exit 0, no output)

$ golangci-lint run ./internal/domain/integration/...
0 issues.

$ go build ./...
(exit 0)

$ CGO_ENABLED=0 go build ./...
(exit 0)

$ make gen-check
cd proto && buf generate
sqlc generate
(exit 0; no generated diff)
```

`make gen-check` 未产生 `gen/` / `internal/**/store` 变更；测试未触碰
`lobechat_test_hl`，整合包既有 `pgtest` 临时库自动创建 `lobe_native_*` 并在退出时删除
（命令退出码 0）；本批 `tools` 测试仅使用 fake runner/relay、fake HTTP/SSRF 与本地
`httptest.Server`，无外网访问、无临时库残留、无进程/端口残留。

## 未实现项

- 不实现真实 `lobe-gateway`、设备隧道、远程 Stdio、Playwright/容器 Runner、cloud
  sandbox 执行器、S3/OAuth、真实 SMTP/IMAP、图片/视频 provider 生成、webhook HTTP
  receiver/wake 调度或 MCP server 订阅握手；全部由后续装配注入端口实现。
- 不实现动态审批 resolver、重试/轮询 worker、持久化 parked ticket 状态机。
- 不新增 proto/ConnectRPC、数据库迁移、Node/packages 修改或 `cmd/lobe-core` 装配。
- 未 push。

## 工作区状态

- 分支 `refactor/native-layer3-integration-tools-runner-q`，基线
  `6d2a5822be9d8ad0f34bced2b966c527311fdfc8`。
- 实现提交 `aa37194c0cfc9a662461463358b22eb44e70a70b`；本报告随后以 docs 提交入库。
- 结束时 `git status --porcelain` 为空、未 push、无临时库/临时文件残留。
