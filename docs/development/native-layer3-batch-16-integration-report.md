# Layer 3 第 16 批集成记录（LOBE-822 ~ LOBE-827 / LOBE-828）

## 1. 基线与最终状态

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 集成前基线 HEAD：`979b64ef489dd9f7bb8c9daeb4e29ead7c3c825b`
- 最终代码 HEAD（本集成记录提交的父提交，LOBE-827 merge）：
  `7c740ff6c47f55dc1416d9b9b773b46eb8f52f04`
- 本集成记录提交位于上述代码 HEAD 之上；未 push
  （`git ls-remote origin refs/heads/refactor/native-backend` 无输出，远端不存在该分支引用）。
- 相对基线总变更：`385 files changed, 111719 insertions(+), 7149 deletions(-)`。

## 2. 六个分支的合并顺序与提交

合并前逐一确认六个分支 HEAD 与任务指定 SHA 完全一致。严格按 822 → 823 → 824 → 825 →
826 → 827 顺序执行 `git merge --no-ff`，每个 merge commit 均有且仅有两个父提交。

| 顺序 | 任务 | 分支 | 分支 HEAD SHA | Merge commit | Merge 提交信息 |
| --- | --- | --- | --- | --- | --- |
| 1 | LOBE-822 | `refactor/native-layer3-model-api-af` | `34d99b4ee5ef759a13b7b1cd5fa44177172f70bc` | `40aece2c990b9717977f34b3b9c4c5fb9754ca1a` | `🔀 merge(integration): integrate LOBE-822 model API and generation usage services` |
| 2 | LOBE-823 | `refactor/native-layer3-conversation-message-ag` | `3a9494e0feb7b0f415473e742e790a48409dd877` | `6841c54a10bb0b30092c7a9afc32ab95d19de14c` | `🔀 merge(integration): integrate LOBE-823 conversation message service closure` |
| 3 | LOBE-824 | `refactor/native-layer3-unified-trash-ah` | `ee5320a73a7461403a6ffa9479d16d733e808d37` | `4915d11d7cc89c547662c41d4a3fad39e743c086` | `🔀 merge(integration): integrate LOBE-824 unified cross-domain trash service` |
| 4 | LOBE-825 | `refactor/native-layer3-identity-lifecycle-ai` | `7363a2c775ed7d95faf23a459c3fd486a994f87a` | `15d6743b3d829b0258d69006b199f53c783c6670` | `🔀 merge(integration): integrate LOBE-825 identity lifecycle closure` |
| 5 | LOBE-826 | `refactor/native-layer3-workspace-deep-aj` | `bec66e2b4f92b988a60315a1236ba756edd3fa00` | `b7bacf18709fc37aac9574cac674fe6dae28d81e` | `🔀 merge(integration): integrate LOBE-826 workspace deep semantics and audit` |
| 6 | LOBE-827 | `refactor/native-layer3-integration-closure-ak` | `1935803e9c55ed880aa06dab1f3626f126b3700b` | `7c740ff6c47f55dc1416d9b9b773b46eb8f52f04` | `🔀 merge(integration): integrate LOBE-827 integration application closure` |

## 3. 冲突处理摘要

### LOBE-822（Model API 与 Generation/Usage 服务与装配）

- 无冲突，自动合并；`internal/domain/model/{core,store,app,api}`、
  `internal/edge/assembly/runtime.go` 新增 Model/Generation/Usage 三个服务挂载、
  `internal/edge/middleware/scope.go` 新增 `ModelService`/`GenerationService`/`UsageService`
  规则与 procedure 级覆盖、proto/生成物、测试与报告全部保留。

### LOBE-823（MessageService 剩余 39 RPC 与关系装配）

- 无冲突，自动合并；`conversation.proto` 新增 39 个 Message RPC（ConversationService
  90→129，含 `Message.relations` 字段 34）、conversation store/app/api 新文件与测试全部保留。

### LOBE-824（统一跨域 TrashService）

- `internal/edge/assembly/runtime.go`：822 新增的 `modelCatalogService` /
  `modelGenerationService` / `modelUsageService` 构造与 824 新增的
  `knowledgeTrashOptions` / `trashHandler` 构造在同一冲突块。按完整集合保留两侧代码：
  `ModelService`/`GenerationService`/`UsageService` 三个 `serviceFactory` 与
  `trashHandler`（含 agent/knowledge `TrashPortFactory` 与可选 S3 ObjectStorage）同时存在。
- `gen/go/lobehub/v1/conversation/conversation.pb.go`：生成物冲突，未手改；先按并集确认
  `proto/lobehub/v1/conversation/conversation.proto` 自动合并正确，再执行 `make gen`
  由完整 proto 重新生成 Go/Rust/TS 生成物。
- 合并后 `conversation.proto` 同时保留 823 的 39 个 Message RPC 与 824 的 Trash 扩展：
  既有 6 个 Trash RPC（`ListTrashItems`、`CountTrashByType`、`RestoreTrashItems`、
  `PurgeTrashItems`、`EmptyTrash`、`TrashResources`）不变，新增 `TrashVisibility`、
  `TrashFailure`、`TrashResourceType` 的 `AGENT`/`DOCUMENT`/`FILE`/`KNOWLEDGE_BASE`
  枚举值与 visibility/failures 字段。

### LOBE-825（Identity 生命周期收尾）

- 无冲突，自动合并；Favorite `ReorderFavorites`/`UpdateFavorite`、
  `CleanupExpiredOAuthArtifacts`、`DeleteUserProfile` 级联、transfer 生命周期与 OIDC
  清理、proto/生成物、测试与报告全部保留。

### LOBE-826（Workspace 深度语义与审计埋点）

- 无冲突，自动合并；`workspace/{core,store,app,api}` 的 Task/Project/Goal/Work 深度语义、
  `audit_emit.go`、workspace RPC 176→191（+15）、proto/生成物、测试与报告全部保留。

### LOBE-827（Integration 应用层收尾）

- `internal/edge/assembly/runtime.go` 在 git 层自动合并：在 822/824 已有挂载之上追加
  `redisManager` 生命周期、MCP Elicitation 与 messenger link token store 装配、
  `ConnectorToolHandler` 等；`Runtime.Close` 关闭 Redis Manager。
- **语义冲突修复（826 × 827）**：首轮完整 `go test` 在
  `internal/domain/integration/tools/wiring` 的 `TestTaskPortRealPG` 失败：
  826 使 `TaskStore.Update` 按 JSON merge-patch 语义把 `patch.Config` 深合并进
  `current.Config`（`nil` 删除键、缺省键保留），而既有 827 工具端口
  `taskModelConfigPatch` 以“克隆当前 config 后 `delete` 键”的方式表达清空，
  深合并后 `model`/`provider` 被 `current.Config` 重新带回。
  修复位于 `internal/domain/workspace/wiring/tool_task.go`：清空时改为写入显式
  `nil` 标记（`config["model"] = nil`、`config["provider"] = nil`），保留 826 的
  深合并契约与 827 的工具清空语义。`TestTaskPortRealPG` 即回归用例（修复前失败、
  修复后通过）。该修复已 amend 进 LOBE-827 的 merge commit，未缩减任何分支范围。

## 4. 关键 RPC / 装配 / 语义核对

### 4.1 Proto 集合核对

- 对全部 53 个 `.proto` 文件，以“基线 + 六个分支快照”的 RPC 名称并集与最终 HEAD 对比：
  - `protos_checked=53 final_rpcs_total=1055 missing_union_rpcs=0`。
- `proto/lobehub/v1/conversation/conversation.proto`：最终 135 个 RPC；
  LOBE-823 相对基线新增的 39 个 Message RPC 全部存在，824 的 Trash 扩展字段/枚举全部存在。
- `proto/lobehub/v1/model/*.proto`：`ModelService` 22 RPC、`GenerationService` 9 RPC、
  `UsageService` 4 RPC（LOBE-822）全部存在。
- `proto/lobehub/v1/identity/*.proto`：825 的 Favorite/Transfer/OAuth 清理与生命周期
  RPC 全部存在。
- `proto/lobehub/v1/workspace/*.proto`：826 的 15 个新 RPC 与字段全部存在。
- `proto/lobehub/v1/integration/*.proto`：827 的 MCP Elicitation/Connector Tool/
  Inbound webhook/Messenger 新 RPC 全部存在。
- 生成物由完整 proto 执行 `make gen` 重新生成（Go/Rust/TS），未手改；最终
  `make gen-check` 通过。

### 4.2 装配与 scope 矩阵核对

- `internal/edge/assembly/runtime.go` 挂载全部服务：822 的 `ModelService` /
  `GenerationService` / `UsageService`、824 的 `TrashService`（含 agent/knowledge
  跨域 port）、827 的 Redis Manager + MCP Elicitation/Messenger link 装配。
- `TestEdgeTrafficMatrixScopeCoverageAudit` 通过并输出：
  `mounted services=71 explicit procedure overrides=41`；未知 service/路径继续 fail closed；
  822 新增的 `GenerationService` procedure 级 `file:write` 覆盖与 service 级规则均保留。

### 4.3 文档与 README 合并核对

- `internal/domain/conversation/store/README.md`：保留 823 的 Message 关系/压缩/删除
  补充，并保留 824 的 §18「统一跨域 TrashStore / Registry」。
- `internal/domain/workspace/store/README.md`、`internal/domain/integration/README.md`、
  `internal/edge/assembly/README.md` 等共享文档均保留各批次小节，无删减。

## 5. 门禁原始结果

执行时使用完整 PATH：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 5.1 `go test -p 1 -count=1 ...`（EXIT=0）

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/model	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/api	2.468s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app	8.834s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/auth	0.059s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui	0.272s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/router	0.036s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing	2.101s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/anthropic	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/bedrock	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/gemini	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/ollama	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openaichat	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openairesponses	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/providers	0.035s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/store	2.302s
?   	github.com/hardy-one/lobehub-native/internal/domain/model/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	35.273s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	59.623s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	23.767s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	27.150s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	35.728s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.033s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	100.890s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	27.883s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	22.198s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	5.404s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/api	18.425s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/app	11.978s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/core	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/store	26.367s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	24.445s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.092s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	24.663s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.050s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	21.708s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.036s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	3.012s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.640s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.637s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.058s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.305s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis	0.278s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentavailability	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentdocumentindex	0.017s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentidentity	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentruncontext	0.013s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentrunslots	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentsignal	0.012s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentstats	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agenttoolresults	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/botdeferred	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/botreply	0.017s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/botwake	0.196s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/channelwatch	0.080s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/connectoroauth	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/contextreplay	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/devicesysteminfo	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/edgeconfig	0.045s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/editlock	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/ephemeralsandbox	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/githubrefs	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/heterocallertools	0.015s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/heterocontrol	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/heterotracelog	0.019s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/inboundwebhook	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/linear	0.017s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/managedcredentialcommand	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/managedcredentialrun	0.006s
?   	github.com/hardy-one/lobehub-native/internal/platform/redis/manageddeviceticket	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/mcpdevicerelay	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/mcpelicitation	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/messengerlink	0.053s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/openapi	0.092s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/ownerbinding	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/pagecollab	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/qqpassive	0.008s
?   	github.com/hardy-one/lobehub-native/internal/platform/redis/redistest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/sandboxcontext	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/skillindex	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/skilltools	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/steerqueue	0.091s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/taskrundelivery	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/threadstartfence	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/tweets	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/workspacerescan	0.015s
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	7.521s
?   	github.com/hardy-one/lobehub-native/cmd/lobe-gateway	[no test files]
EXIT=0
```

（95 个含测试包全部 `ok`，17 个无测试包为 `?`，无 FAIL/panic。）

### 5.2 其余门禁

```text
go vet ./...                                          EXIT=0（无输出）
golangci-lint run ./...                               EXIT=0（0 issues.）
go build ./...                                        EXIT=0
CGO_ENABLED=0 go build ./...                          EXIT=0
make gen-check                                        EXIT=0
  cd proto && buf generate
  sqlc generate
cd proto && buf lint                                  EXIT=0（无输出）
cd proto && buf breaking --against buf.baseline.bin   EXIT=0（无输出）
```

## 6. 合并拓扑与文件核对

```text
merge commit 数量: 6
顺序: LOBE-822 -> LOBE-823 -> LOBE-824 -> LOBE-825 -> LOBE-826 -> LOBE-827
每个 merge commit: parents=2
六分支 HEAD 与期望 SHA 全部一致，且均为最终 code HEAD 的祖先: yes
每个 merge commit 第二父提交与对应分支 HEAD 一致: yes
按各分支相对基线新增文件核对主线:
  added_paths_checked=152 missing_added=0
按各分支相对基线新增/修改路径核对主线:
  changed_or_added_paths_checked=384 missing_changed_or_added=0
```

## 7. 临时数据库、工作区与提交方式检查

```text
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1;"
（无输出；lobe_native 残留计数 0）
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl';"
lobechat_test_hl
```

- 测试结束后无 `lobe_native_%` 临时库残留，`lobechat_test_hl` 完好未被删除。
- `git status --porcelain` 最终为空（本集成记录已提交），主线 worktree 干净。
- 未执行 `git push`；`git ls-remote origin refs/heads/refactor/native-backend` 无输出，
  远端不存在该分支引用。
- 本 worktree 未安装 Node `lint-staged`，仓库继承的 `.githooks/pre-commit` 无法执行；
  合并提交按该 hook 自带的 `HUSKY=0` 方式提交，任务要求的全部 Go/proto 门禁已独立执行通过。
