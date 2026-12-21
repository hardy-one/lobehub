> **历史快照**：本文记录 LOBE-794 装配当时的挂载清单；当前状态见 `internal/edge/assembly/README.md`；历史门禁证据与数字保持原样。

# L3 edge 装配 I 交付报告：挂载 LOBE-788～792 新增 8 个服务（LOBE-794）

## 1. 基线与隔离

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 启动前基线 SHA：`b1258adbb883ad7c4c02cef0f00a926326dab012`
  （`📝 docs(integration): record Layer 3 batch 11 integration and gates (LOBE-793)`）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-edge-assembly-i`
- 本任务分支：`refactor/native-layer3-edge-assembly-i`
- 实现提交 / 最终代码 HEAD（门禁与验收对象）：
  `3bcb9be4d316cfb8b84aed2f5aee2aed8d800640`
  （`✨ feat(edge): mount LOBE-788~792 services in edge assembly (LOBE-794)`）
- 主 checkout `/home/hardy/Workspace/LobeHub/lobehub` 未改动；未 push。
- 本报告随后续 `docs(edge)` 提交交付，位于实现提交之上；任务评论记录包含该
  docs 提交的最终 HEAD。

基线确认原始输出：

```text
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite rev-parse HEAD
b1258adbb883ad7c4c02cef0f00a926326dab012
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite status --short --branch
## refactor/native-backend
```

在 LOBE-787 的 60 服务装配基础上，把 LOBE-788（Meeting）、LOBE-789
（TaskComment / TaskActivity）、LOBE-790（AgentMail）、LOBE-792
（Contact / ContactRequest / ContactTag / EmojiPack）中已交付但尚未挂载的
8 个 ConnectRPC 服务接入 `internal/edge/assembly/runtime.go` 的
`edgeserver.Services`，累计挂载 68 个 edge ConnectRPC 服务。未改变任何业务域
逻辑、proto 或生成物。

## 2. 交付文件

- `internal/edge/assembly/runtime.go`：通过 `edgeserver.ServiceFactory` 新增挂载
  8 个服务：
  - conversation：`NewMeetingHandler(db)`、`NewContactHandler(db)`、
    `NewContactRequestHandler(db)`、`NewContactTagHandler(db)`、
    `NewEmojiPackHandler(db)`；
  - workspace：`NewTaskCommentHandler(db, workspaceapp.WithTaskClock(now))`、
    `NewTaskActivityHandler(db, workspaceapp.WithTaskClock(now))`；
  - integration：`NewAgentMailHandler(db, integrationOpts...)`（复用注入 clock 的
    `integrationOpts`）。
- `internal/edge/assembly/assembly_pg_test.go`：服务注册表新增 8 个新服务路径，
  未认证请求全部断言返回 Connect `unauthenticated`（HTTP 401）而非 404。
- `internal/edge/assembly/assembly_edge_i_pg_test.go`：真实 PostgreSQL 17 +
  HTTP 探针，覆盖：
  - 8 个新服务实际构造器的 Connect 路径与生成路径完全一致、互不重复，并确认在完整
    `assembly.New`（`edgeserver.New` 拒绝重复路径）中可同时注册；
  - 8 个新服务的无凭证请求、仅伪造 `X-User-Id` / `X-Workspace-Id` 请求、个人
    API Key + 伪造 `X-Workspace-Id` 请求均返回 401 `unauthenticated`；
  - API Key 认证后 8 个新服务均可达并返回 200（TaskComment / TaskActivity 使用
    新建任务执行列表探针）；
  - 伪造 `X-User-Id` 头无法改写 `CreateContactTag`、`CreateTaskComment`、
    `AppendTaskActivity`、`RecordAgentMail` 的归属，响应与 PostgreSQL 行均归属
    API Key 用户；请求体伪造 `actorUserId` 被拒绝为 403 `permission_denied`；
  - 既有 identity / model / conversation / workspace / integration / knowledge
    六个域各选一个代表服务，经认证仍返回 200；
  - 真实监听下新服务可达、取消上下文后 graceful shutdown 停止接收请求、`Close`
    幂等。
- `internal/edge/assembly/README.md`：服务总数更新为 68（67 个需认证 + 公开
  `OauthHandoffService`），服务表补入 8 个新服务及注入方式，补充 LOBE-788～792
  依赖说明、测试覆盖与仍未挂载服务清单。
- `docs/development/native-layer3-edge-assembly-i-report.md`：本报告。

## 3. 新增挂载与依赖注入（8 个服务）

| ConnectRPC 服务                                | 来源     | Handler / 装配注入                                                                                         |
| ---------------------------------------------- | -------- | ---------------------------------------------------------------------------------------------------------- |
| `lobehub.v1.conversation.MeetingService`       | LOBE-788 | `conversation/api.NewMeetingHandler(db)`（Meetings/Speakers/Segments/Minutes）                             |
| `lobehub.v1.conversation.ContactService`       | LOBE-792 | `conversation/api.NewContactHandler(db)`                                                                   |
| `lobehub.v1.conversation.ContactRequestService` | LOBE-792 | `conversation/api.NewContactRequestHandler(db)`                                                             |
| `lobehub.v1.conversation.ContactTagService`     | LOBE-792 | `conversation/api.NewContactTagHandler(db)`                                                                 |
| `lobehub.v1.conversation.EmojiPackService`      | LOBE-792 | `conversation/api.NewEmojiPackHandler(db)`                                                                  |
| `lobehub.v1.workspace.TaskCommentService`       | LOBE-789 | `workspace/api.NewTaskCommentHandler(db, workspace/app.WithTaskClock(now))`                                  |
| `lobehub.v1.workspace.TaskActivityService`      | LOBE-789 | `workspace/api.NewTaskActivityHandler(db, workspace/app.WithTaskClock(now))`                                 |
| `lobehub.v1.integration.AgentMailService`      | LOBE-790 | `integration/api.NewAgentMailHandler(db, integrationOpts...)`（复用 `WithClock(now)` 等既有 integration options） |

核对说明：

- 8 个服务均由已存在的生成 ConnectRPC 服务定义提供；`New*Handler` 实际返回的
  路径经测试逐个比对生成常量 `*ServiceName` 前缀并验证唯一。
- `edgeserver.New` 对重复服务路径返回错误；完整 `assembly.New` 成功构建并同时
  探测 68 个服务，确认没有重复注册或路径冲突。
- LOBE-791 为对象存储写入删除闭环与 Document source 签名 URL 接入，未新增
  ConnectRPC service；既有 `FileService` / `UploadService` 保持挂载。
- 原有 60 个服务全部保留；总挂载数 60 + 8 = 68。

## 4. 已挂载 / 未挂载清单

### 4.1 已挂载（68 个）

在既有 60 个服务（identity 11、model 1、agent 10、conversation 4、workspace 10、
knowledge 8、integration 13）基础上新增：

1. `lobehub.v1.conversation.MeetingService`（LOBE-788）
2. `lobehub.v1.conversation.ContactService`（LOBE-792）
3. `lobehub.v1.conversation.ContactRequestService`（LOBE-792）
4. `lobehub.v1.conversation.ContactTagService`（LOBE-792）
5. `lobehub.v1.conversation.EmojiPackService`（LOBE-792）
6. `lobehub.v1.workspace.TaskCommentService`（LOBE-789）
7. `lobehub.v1.workspace.TaskActivityService`（LOBE-789）
8. `lobehub.v1.integration.AgentMailService`（LOBE-790）

`ResourcePermissionService` 与 `LLMGenerationTracingService` 由
`edgeserver.New` 必填参数挂载，其余 66 个由 `ServiceFactory` 经
`Options.Services` 挂载。

认证属性：除 `lobehub.v1.identity.OauthHandoffService` 为有意公开服务
（无凭证可调用，单独验证 200）外，其余 67 个已挂载服务均要求 API Key 认证，
未认证请求返回 Connect `unauthenticated`（HTTP 401）。

### 4.2 未挂载（占位 / 内部服务，保持 404）

| 服务                                        | 原因                                                              |
| ------------------------------------------- | ----------------------------------------------------------------- |
| `lobehub.v1.integration.IntegrationService` | Layer 0 空占位 proto（无 RPC），尚无业务 handler                  |
| `lobehub.v1.model.ModelService`             | Layer 0 空占位 proto（无 RPC），尚无业务 handler                  |
| `lobehub.internal.v1.WorkerService`         | 内部 worker gRPC 服务，由 Rust `lobe-worker` 提供，不属于 edge 面 |

## 5. 环境变量

本次装配不新增必填或可选环境变量。新增 8 个服务仅依赖 PostgreSQL 与注入 clock；
`AgentMailService` 复用已构造的 `integrationOpts`，不新增外部配置。

## 6. 测试覆盖

- `internal/edge/assembly`（真实 PG 17，临时库 `lobe_native_edge_assembly_*`）：
  - 68 个已挂载服务注册：67 个非公开服务未认证返回 `unauthenticated`（401，非 404）；
    公开 `OauthHandoffService` 无凭证返回 200；
  - 8 个新服务各自路径唯一、未认证 / 伪造 actor 头 / 伪造 workspace 401、认证后
    返回 200；伪造 actor 头不改写归属，请求体伪造 actor 被拒绝；
  - 既有六域代表服务（`NotificationService`、`LLMGenerationTracingService`、
    `ConversationService`、`ProjectService`、`PluginService`、`FileService`）
    认证后继续返回 200；
  - 新服务在真实监听上可达、graceful shutdown 与幂等关闭正常；
  - `GET /healthz` 200、ComfyUI webapi 401、占位 / 内部服务 404、未知路径 404、
    ExtraRoutes、不可达 DB 与 S3 配置失败路径保持通过。
- 测试命令使用 `-p 1 -count=1`；临时库 `lobe_native_edge_*` 全部清理，
  `lobechat_test_hl` 未被触碰。

## 7. 验证命令与原始输出

以下命令均在实现提交
`3bcb9be4d316cfb8b84aed2f5aee2aed8d800640` 后的干净工作树执行；
`PATH` 前置主线 worktree 的 `.tools/bin`、`.tools/cargo/bin` 与
`tools/ts/node_modules/.bin`。

### 7.1 `go test -p 1 -count=1 ./internal/edge/... ./cmd/...`

```text
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.025s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	2.172s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.639s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.763s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.042s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.308s
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	4.602s
?   	github.com/hardy-one/lobehub-native/cmd/lobe-gateway	[no test files]
go_test_exit=0
```

### 7.2 `go vet`、`golangci-lint`、双构建、`make gen-check`

```text
$ go vet ./internal/edge/... ./cmd/...
go_vet_exit=0

$ golangci-lint run ./internal/edge/... ./cmd/...
0 issues.
golangci_lint_exit=0

$ go build ./...
go_build_exit=0

$ CGO_ENABLED=0 go build ./...
cgo0_go_build_exit=0

$ make gen-check
cd proto && buf generate
sqlc generate
make_gen_check_exit=0
```

### 7.3 新服务路由 / 认证 / 回归 focus（真实 PG）

命令：`go test -timeout 15m -p 1 -count=1 -v -run 'TestRuntimeEdgeAssemblyI|TestRuntimeRegistersAllDeliveredServices|TestRuntimeAuthenticatedAPIKeyRequest' ./internal/edge/assembly`

```text
[edge assembly test] created temporary database lobe_native_edge_assembly_3621934_12296e3f_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
=== RUN   TestRuntimeEdgeAssemblyIServicePathsAreUnique
--- PASS: TestRuntimeEdgeAssemblyIServicePathsAreUnique (0.01s)
=== RUN   TestRuntimeEdgeAssemblyINewServices
=== RUN   TestRuntimeEdgeAssemblyINewServices/unauthenticated_forged_actor_and_forged_workspace_stay_unauthenticated
=== RUN   TestRuntimeEdgeAssemblyINewServices/authenticated_new_services_are_reachable
=== RUN   TestRuntimeEdgeAssemblyINewServices/forged_actor_headers_cannot_change_ownership
=== RUN   TestRuntimeEdgeAssemblyINewServices/task_comment_and_activity_ignore_forged_headers_and_reject_forged_body_actor
=== RUN   TestRuntimeEdgeAssemblyINewServices/existing_domain_representative_services_are_unaffected
--- PASS: TestRuntimeEdgeAssemblyINewServices (0.25s)
=== RUN   TestRuntimeEdgeAssemblyINewServiceGracefulShutdown
--- PASS: TestRuntimeEdgeAssemblyINewServiceGracefulShutdown (0.02s)
=== RUN   TestRuntimeRegistersAllDeliveredServices
--- PASS: TestRuntimeRegistersAllDeliveredServices (0.05s)
=== RUN   TestRuntimeAuthenticatedAPIKeyRequest
--- PASS: TestRuntimeAuthenticatedAPIKeyRequest (0.22s)
PASS
[edge assembly test] dropped temporary database lobe_native_edge_assembly_3621934_12296e3f_main
focused_test_exit=0
```

### 7.4 收尾检查

```text
$ git status --porcelain
（空）
$ git ls-remote --heads origin refactor/native-layer3-edge-assembly-i
（无输出：未 push）
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "SELECT count(*) FROM pg_database WHERE datname LIKE 'lobe_native_%'"
0
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

## 8. 剩余缺口

- `lobehub.v1.integration.IntegrationService`、`lobehub.v1.model.ModelService`
  仍为 Layer 0 空占位 proto（无 RPC、无 handler）；`lobehub.internal.v1.WorkerService`
  仍由 Rust `lobe-worker` 提供，不属于 edge 面。
- 本次仅做 edge 装配与验证，不启动 Redis / River worker / Rust worker / 外部模型
  Provider，不新增认证面（浏览器 Session、OIDC 登录/授权仍未接线）。
- LOBE-795 及后续的 edge 中间件（API key scope、限流、tracing、recover）、
  MCP Client/Elicitation、Builtin Tool Registry、Topic 剩余 RPC / TopicAnalysis、
  knowledge 清理闭环仍为独立后续任务，不在本任务范围。
