# Layer 3 第 17 批集成记录（LOBE-829 ~ LOBE-834 / LOBE-835）

## 1. 基线与最终状态

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 集成前基线 HEAD：`8b89827fbdcf760490088e4784c95f523623efca`
- 最终代码 HEAD（本集成记录提交的父提交，LOBE-834 merge）：
  `64b3787ea2141f0c95c0f7b1111f3c0e7caea55d`
- 本集成记录提交位于上述代码 HEAD 之上；未 push。
- 代码合并相对基线总变更：`197 files changed, 23178 insertions(+), 1711 deletions(-)`。

## 2. 六个分支的合并顺序与提交

合并前逐一确认六个分支 HEAD 与任务指定 SHA 完全一致。严格按 829 → 830 → 831 → 832 →
833 → 834 顺序执行 `git merge --no-ff`，每个 merge commit 均有且仅有两个父提交。

| 顺序 | 任务 | 分支 | 分支 HEAD SHA | Merge commit | Merge 提交信息 |
| --- | --- | --- | --- | --- | --- |
| 1 | LOBE-829 | `refactor/native-layer3-conversation-topic-subtables-al` | `87c6714cbc1e889b64658dd9b05a8c9a7aecc2a2` | `43c5067633812ff17f69b1d06fa03f69b53d15f7` | `🔀 merge(integration): integrate LOBE-829 conversation topic subtables and legacy migration` |
| 2 | LOBE-830 | `refactor/native-layer3-conversation-emoji-channel-am` | `ee3e947195d74425409f69191f9f302376b2a418` | `a1baf1c903b3573af8997520930535a36895fb23` | `🔀 merge(integration): integrate LOBE-830 conversation emoji packs and channel RBAC/trash` |
| 3 | LOBE-831 | `refactor/native-layer3-agent-rehome-trash-an` | `db8cf54a57807cdea4349c7a549c2de7d015e392` | `e3203e2cc4bfeccd7c5754b1a311bf871b37a6fe` | `🔀 merge(integration): integrate LOBE-831 agent rehome and trash side effects` |
| 4 | LOBE-832 | `refactor/native-layer3-knowledge-kb-contract-ao` | `180c439f02d0b633000ad6f6abea5e97a446e0c5` | `be126892187383101bbe592f49e3d0ccf1771943` | `🔀 merge(integration): integrate LOBE-832 knowledge KB contract details` |
| 5 | LOBE-833 | `refactor/native-layer3-tools-assembly-ap` | `822986a8ee61fe6abec520554ff4fad47f31088a` | `a1913d12b281b5e585902a922d65daf97e21d007` | `🔀 merge(integration): integrate LOBE-833 ToolRegistry assembly wiring` |
| 6 | LOBE-834 | `refactor/native-layer3-docs-drift-cleanup-aq` | `856fd3929885bbea2d90b0a4716aa3ed2685450a` | `64b3787ea2141f0c95c0f7b1111f3c0e7caea55d` | `🔀 merge(integration): integrate LOBE-834 documentation drift cleanup` |

## 3. 冲突处理摘要

### LOBE-829（Topic 子表/legacy 迁移与 TopicComment/TopicDocument 收尾）

- 无冲突，自动合并；Topic/Message 子表复制、legacy reasoning 迁移、
  `ModerateRemoveTopicComment`/`CreateTopicDocument`、RBAC 审核与 agentShare 作用域全部保留。

### LOBE-830（EmojiPack CRUD 与 Channel RBAC/Trash 细节）

- `gen/go/lobehub/v1/conversation/conversation.pb.go` 生成物冲突；未手改生成物：
  合并后的 `proto/lobehub/v1/conversation/conversation.proto` 自动合并成功，同时包含
  829 的 2 个 RPC 与 830 的 12 个 EmojiPack RPC，随后以完整 proto 执行 `make gen`
  重新生成 Go/Rust/TS 生成物。
- 另 830 的 `gen/rust/...`、`gen/ts/...`、`contact.proto`、`channel_ops.proto`、
  conversation store/app/api/wiring 与 `internal/edge/assembly/runtime.go` 改动全部保留。

### LOBE-831（Agent 跨域 rehome 与 trash/purge 外部副作用）

- 无冲突，自动合并；`internal/edge/assembly/runtime.go` 中 agent 回收站对象 deleter、
  `agent/wiring` trash port 与 rehome/cleanup store/API 代码全部保留。

### LOBE-832（Knowledge KB 契约细节）

- 无冲突，自动合并；KB contract 错误/配额/feature flag/event hook 与真实 PG 测试全部保留。

### LOBE-833（ToolRegistry 接入 assembly/cmd）

- `internal/edge/assembly/runtime.go`、`internal/edge/assembly/README.md`、`cmd/lobe-core`
  自动合并；按合并后完整集合保留全部 71 个 ConnectRPC 服务挂载、agent/knowledge/channel
  Trash 端口、36 个 Tier 1 builtin 工具、`Runtime.ToolRegistry()` 以及
  `cmd/lobe-core` 启动前的 registry 校验。

### LOBE-834（文档漂移清理）

- 冲突文件为四份共享 README：`internal/domain/agent/api/README.md`、
  `internal/domain/conversation/README.md`、`internal/domain/conversation/api/README.md`、
  `internal/domain/conversation/store/README.md`。
- 解决原则：保留 834 已更新的“当前状态”表述（agent 域 10/10、conversation 域 9/9
  服务已挂载等），同时完整保留 829–833 新增的批次小节、测试列表与目录表；对 829–833
  已改变的事实同步修正文档，未回退为过期描述：
  - LOBE-830 后，conversation 文档明确 `channel`/`channelThread` 已接入统一
    `TrashService`，EmojiPack/custom emoji CRUD 与 Channel workspace RBAC、sections/files
    分页已补齐。
  - LOBE-833 后，integration/tools 文档明确 36 个 Tier 1 工具经 `internal/edge/assembly`
    接入 `cmd/lobe-core` 的 `Runtime.ToolRegistry()`；AgentRuntime 消费仍标注为后续。
  - 共享 README 保留 829–833 的全部小节/表，未丢弃任何 RPC、store、app、API、测试或装配改动。
  - `internal/edge/assembly/README.md` 与 `docs/development/native-layer3-edge-traffic-matrix-report.md`
    的当前 RPC 计数按合并后 proto 同步为 **1050**（71 个已挂载服务不变）；
    834 交付报告中的基线快照保持其为历史记录。

## 4. 关键 RPC / 装配 / 语义核对

### 4.1 Proto 与生成物

- 合并后 `proto/lobehub/v1/**/*.proto`：**72** 个 edge service、**1050** 个 RPC；
  `proto/lobehub/internal` 的 worker RPC 不重复计入 edge 口径。
- 829：`ConversationService` 新增 `ModerateRemoveTopicComment`、`CreateTopicDocument`；
  `TopicCommentDeleteMode` 增加 `MODERATED`，`TrashResourceType` 保留既有枚举。
- 830：`EmojiPackService` 扩展为 17 RPC，新增 `CreateEmojiPack`、`RenameEmojiPack`、
  `DeleteEmojiPack`、`UpdateEmojiPackVisibility`、`ListAccessibleEmojiPacks`、
  `CreateCustomEmoji`、`CreateCustomEmojiBatch`、`UpdateCustomEmoji`、`DeleteCustomEmoji`、
  `SaveCustomEmoji`、`ListFavoriteEmojis`、`ResolveCustomEmojis`；
  `TrashResourceType` 新增 `TRASH_RESOURCE_TYPE_CHANNEL=10` 与
  `TRASH_RESOURCE_TYPE_CHANNEL_THREAD=11`；`ListChannelSections`/`ListChannelMessageFiles`
  保留分页字段。
- Go/Rust/TS 生成物由完整 proto 重新执行 `make gen` 生成；`make gen-check` 零差异。

### 4.2 装配与运行时

- `internal/edge/assembly/runtime.go` 保持 71 个已挂载 ConnectRPC 服务；
  `conversation.TrashService` 同时注入 agent、knowledge、channel 三类 `TrashPortFactory`，
  agent purge 保留对象 deleter 注入。
- `internal/edge/assembly/tools.go` 组合 36 个 Tier 1 builtin 工具并 fail-closed 校验；
  `Runtime.ToolRegistry()` 暴露完整 registry；`cmd/lobe-core/main.go` 在监听前检查
  `runtime.ToolRegistry() != nil` 并记录 `lobe-core tool registry ready`。
- 831 的 rehome/trash cleanup、832 的 KB contract 端口/hook、829/830 的 conversation
  RPC 与 store/API 均在最终树中，未发现缺失文件或语义缩减。

## 5. 门禁原始结果

执行时使用完整 PATH：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 5.1 `go test -p 1 -count=1 ...`（EXIT=0）

```text
$ go test -p 1 -count=1 ./internal/domain/conversation/... ./internal/domain/agent/... ./internal/domain/knowledge/... ./internal/domain/workspace/... ./internal/domain/identity/... ./internal/domain/integration/... ./internal/domain/model/... ./internal/edge/... ./cmd/...
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	41.165s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	65.587s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	25.074s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	31.233s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	39.674s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.010s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	0.994s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	105.580s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	28.753s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	22.303s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	5.443s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/api	18.157s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/app	12.020s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/core	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/store	26.240s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	23.924s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.092s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	24.272s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.051s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	20.628s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/model	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/api	2.477s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app	8.799s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/auth	0.035s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui	0.234s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/router	0.034s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing	2.112s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/anthropic	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/bedrock	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/gemini	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/ollama	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openaichat	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openairesponses	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/providers	0.036s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/store	2.378s
?   	github.com/hardy-one/lobehub-native/internal/domain/model/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.026s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	3.062s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.711s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.808s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.058s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.308s
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	8.078s
?   	github.com/hardy-one/lobehub-native/cmd/lobe-gateway	[no test files]
GO_TEST_EXIT=0
```

### 5.2 其余门禁原始输出

```text
$ go vet ./...
GO_VET_EXIT=0

$ golangci-lint run ./...
0 issues.
GOLANGCI_LINT_EXIT=0

$ go build ./...
GO_BUILD_EXIT=0
$ CGO_ENABLED=0 go build ./...
CGO0_GO_BUILD_EXIT=0

$ make gen-check
cd proto && buf generate
sqlc generate
MAKE_GEN_CHECK_EXIT=0

$ (cd proto && buf lint)
BUF_LINT_EXIT=0

$ (cd proto && buf breaking --against buf.baseline.bin)
BUF_BREAKING_EXIT=0
```

### 5.3 拓扑与临时库检查

```text
HEAD 64b3787ea2141f0c95c0f7b1111f3c0e7caea55d
BRANCH refactor/native-backend
DIRTY 0
FIRST_PARENT_MERGES 6
BRANCH=refactor/native-layer3-conversation-topic-subtables-al SHA=87c6714cbc1e889b64658dd9b05a8c9a7aecc2a2 EXPECTED=87c6714cbc1e889b64658dd9b05a8c9a7aecc2a2 ANCESTOR=YES MERGE=43c5067633812ff17f69b1d06fa03f69b53d15f7 PARENTS=2 P2_MATCH=YES MISSING=0
BRANCH=refactor/native-layer3-conversation-emoji-channel-am SHA=ee3e947195d74425409f69191f9f302376b2a418 EXPECTED=ee3e947195d74425409f69191f9f302376b2a418 ANCESTOR=YES MERGE=a1baf1c903b3573af8997520930535a36895fb23 PARENTS=2 P2_MATCH=YES MISSING=0
BRANCH=refactor/native-layer3-agent-rehome-trash-an SHA=db8cf54a57807cdea4349c7a549c2de7d015e392 EXPECTED=db8cf54a57807cdea4349c7a549c2de7d015e392 ANCESTOR=YES MERGE=e3203e2cc4bfeccd7c5754b1a311bf871b37a6fe PARENTS=2 P2_MATCH=YES MISSING=0
BRANCH=refactor/native-layer3-knowledge-kb-contract-ao SHA=180c439f02d0b633000ad6f6abea5e97a446e0c5 EXPECTED=180c439f02d0b633000ad6f6abea5e97a446e0c5 ANCESTOR=YES MERGE=be126892187383101bbe592f49e3d0ccf1771943 PARENTS=2 P2_MATCH=YES MISSING=0
BRANCH=refactor/native-layer3-tools-assembly-ap SHA=822986a8ee61fe6abec520554ff4fad47f31088a EXPECTED=822986a8ee61fe6abec520554ff4fad47f31088a ANCESTOR=YES MERGE=a1913d12b281b5e585902a922d65daf97e21d007 PARENTS=2 P2_MATCH=YES MISSING=0
BRANCH=refactor/native-layer3-docs-drift-cleanup-aq SHA=856fd3929885bbea2d90b0a4716aa3ed2685450a EXPECTED=856fd3929885bbea2d90b0a4716aa3ed2685450a ANCESTOR=YES MERGE=64b3787ea2141f0c95c0f7b1111f3c0e7caea55d PARENTS=2 P2_MATCH=YES MISSING=0
MISSING_TOTAL=0

$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select datname from pg_database where datname like 'lobe_native_%' order by 1"
LOBE_NATIVE_RESIDUAL_COUNT=0
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select count(*) from pg_database where datname='lobechat_test_hl'"
LOBECHAT_TEST_HL_COUNT=1
```

## 6. 当前结论

第 17 批六个分支已按指定顺序 `--no-ff` 合并，全部 RPC、store、app、API、测试、装配与
文档小节均保留；共享 proto 生成物已用 `make gen` 重建，所有指定测试、vet、lint、双构建、
生成一致性、buf lint/breaking、拓扑与临时库检查均通过。主线 worktree 保持干净，未 push，
未删除 `lobechat_test_hl`。
