# Layer 4 首批集成记录（LOBE-836 审计 + LOBE-837 ~ LOBE-842 / LOBE-843）

## 1. 基线与最终状态

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 集成前基线 HEAD：`ac62162bbcece41dc91af195def6f13f3b5bdafc`
- 最终代码 HEAD（本集成记录提交的父提交，LOBE-842 merge）：
  `87463607629ec4e75c1e6f7071b75f313fac098d`
- 本集成记录提交位于上述代码 HEAD 之上；未 push。
- 代码合并相对基线总变更：`241 files changed, 59406 insertions(+), 98 deletions(-)`
  （新增 198 个文件）。

## 2. 七个分支的合并顺序与提交

合并前逐一确认七个分支 HEAD 与任务指定 SHA 完全一致。严格按 836 → 837 → 838 → 839 →
840 → 841 → 842 顺序执行 `git merge --no-ff`，每个 merge commit 均有且仅有两个父提交。

| 顺序 | 任务 | 分支 | 分支 HEAD SHA | Merge commit | Merge 提交信息 |
| --- | --- | --- | --- | --- | --- |
| 1 | LOBE-836 | `refactor/native-layer3-reconcile-audit-ar` | `867e45b3bfd450a978c937bc45c2e06e390427c7` | `e4b226a417251ec008409a84369737ab890ac98f` | `🔀 merge(audit): integrate LOBE-836 Layer 3 reconciliation audit` |
| 2 | LOBE-837 | `refactor/native-layer4-runtime-core-as` | `0ab9e54ab085c820461548f9485ad5032a0c0ac9` | `c64f88b6f6b122b3259b6ad88870ecb89f42d4dc` | `🔀 merge(agent): integrate LOBE-837 runtime core and context engine` |
| 3 | LOBE-838 | `refactor/native-layer4-river-workflows-at` | `c28c6c64fe2f942dca3084ad3e8e061a47ffdd52` | `ba8860c932b250b5210ec4a065f3cb173b5fee9f` | `🔀 merge(workflow): integrate LOBE-838 River scheduler and workflows` |
| 4 | LOBE-839 | `refactor/native-layer4-step-executor-au` | `84407fc6a45b69b745ffeb436a5f5c9d67e9bc55` | `fe5a81ed63a97fe0b5fe2866d91af30bcf3ff6ff` | `🔀 merge(agent): integrate LOBE-839 step executor and operation runtime` |
| 5 | LOBE-840 | `refactor/native-layer4-eval-tools-av` | `34e527e06b1618d44f6dfe5ab78a65d6c90b7c97` | `8d42f772b1c22de47bb5d0dcf5214cdd84edd6d3` | `🔀 merge(agent): integrate LOBE-840 eval loop, billing and tier1 tools` |
| 6 | LOBE-841 | `refactor/native-layer4-gateway-eventbus-aw` | `64e85dc1ae72b960d415dbbc11b26192b25233c6` | `40708ffbc7cbff587c4db4b85a3e285b7d425563` | `🔀 merge(gateway): integrate LOBE-841 event bus and device gateway` |
| 7 | LOBE-842 | `refactor/native-layer4-gateway-bots-ax` | `f510c232aa1d40161d36ed64db5c5195563d7e2d` | `87463607629ec4e75c1e6f7071b75f313fac098d` | `🔀 merge(gateway): integrate LOBE-842 bot gateway, collab room and tier2 tools` |

## 3. 冲突与拓扑处理摘要

### 3.1 前置合并关系复用

- 839 分支内部已合并 837/838；840 分支内部已合并 837/838/839；842 分支内部已合并
  841/839。按任务顺序在主线上依次合并后，Git 复用已有合并关系，未产生重复提交，
  也未丢失任一前置分支的实现、测试或文档。
- 七个 merge commit 的父提交数量均为 2，第二父提交与对应分支 HEAD 完全一致（见 §5.4）。
- 836（docs-only）无冲突，仅新增 `docs/development/native-layer3-reconciliation-audit.md`。
- 837、838、839、840、841 均无冲突，自动合并。

### 3.2 LOBE-842 合并冲突

- 唯一冲突文件：`internal/domain/integration/tools/README.md`。
- 冲突原因：840 在文件末尾追加「L4A-4 运行期动作补齐（LOBE-840）」小节，842 在同一位置
  追加「L4B-2 gateway 真实端口（LOBE-842）」小节，两侧均为独立新增文档段落。
- 解决原则：完整保留两侧小节，未删改任一方内容；冲突标记已全部清除。其余 842 引入的
  Bot Gateway、Collab Room WS、MCP bridge、Tier2 工具端口、proto/生成物与测试均自动合并。
- 未出现代码、proto 或迁移的语义冲突，无需缩减任何范围。

## 4. 关键模块 / 迁移 / 文档核对

合并后逐项确认以下路径存在且内容保留（`missing=0`）：

- 迁移：`db/migrations/00022_workflow_scheduler.sql`（与 00020 River 表衔接）、
  `db/migrations/00023_agent_runtime_execution.sql`；`internal/platform/postgres/migrate`
  测试通过（`ok 9.259s`）。
- L4A 模块：`internal/domain/agent/core/runtime`、`internal/domain/agent/context`、
  `internal/domain/agent/executor`、`internal/domain/agent/eval`、
  `internal/domain/agent/billing`、`internal/domain/agent/runtimebridge`、
  `internal/workflow`、`internal/platform/queue`。
- L4B 模块：`internal/platform/redis/{agentlease,agentabort,agentstate,agentstream,eventstream,llmrelay}`、
  `cmd/lobe-gateway`、`internal/gateway/{bot,collab,mcpbridge,tools}`。
- 文档快照：`docs/development/native-layer3-reconciliation-audit.md`（LOBE-836）及
  LOBE-837 ~ LOBE-842 全部交付报告（`native-layer4a-runtime-core-report.md`、
  `native-layer4-river-workflows-report.md`、`native-layer4a-step-executor-report.md`、
  `native-layer4a-eval-tools-report.md`、`native-layer4b1-gateway-eventbus-report.md`、
  `native-layer4b2-gateway-bots-report.md`）与各模块 README 均保留。
- 各分支相对基线新增文件核对：836 `1`、837 `39`、838 `18`、839 `85`、840 `121`、
  841 `50`、842 `161`，主线均无缺失（`missing=0`）。

## 5. 门禁原始结果

执行时使用完整 PATH：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 5.1 指定测试（`go test -p 1 -count=1 ...`，EXIT=0）

```text
$ go test -p 1 -count=1 ./internal/domain/agent/... ./internal/domain/integration/... ./internal/domain/model/... ./internal/domain/conversation/... ./internal/domain/knowledge/... ./internal/domain/workspace/... ./internal/domain/identity/... ./internal/platform/queue/... ./internal/workflow/... ./internal/platform/redis/... ./internal/platform/postgres/migrate/... ./internal/edge/... ./cmd/...
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	25.011s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/billing	3.997s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/context	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core/model	0.002s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core/runtime	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/eval	16.057s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/executor	3.283s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/runtimebridge	3.459s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	30.865s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	24.386s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.090s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	25.429s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.053s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	23.081s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/model	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/api	2.526s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app	8.768s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/auth	0.090s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui	0.231s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/router	0.036s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing	2.076s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/anthropic	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/bedrock	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/gemini	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/ollama	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openaichat	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openairesponses	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/providers	0.036s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/store	2.415s
?   	github.com/hardy-one/lobehub-native/internal/domain/model/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	41.762s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	63.609s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	39.054s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.012s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.087s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	100.584s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	28.138s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	22.948s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	5.354s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/api	18.834s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/app	12.531s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/core	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/store	27.001s
ok  	github.com/hardy-one/lobehub-native/internal/platform/queue	11.066s
ok  	github.com/hardy-one/lobehub-native/internal/workflow	3.084s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis	0.217s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentabort	0.059s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentavailability	0.041s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentdocumentindex	0.042s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentidentity	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentlease	0.147s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentruncontext	0.042s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentrunslots	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentsignal	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentstate	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentstats	0.044s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agentstream	0.046s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/agenttoolresults	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/botdeferred	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/botreply	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/botwake	0.232s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/channelwatch	0.041s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/connectoroauth	0.043s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/contextreplay	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/devicesysteminfo	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/edgeconfig	0.040s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/editlock	0.060s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/ephemeralsandbox	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/eventstream	0.072s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/githubrefs	0.041s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/heterocallertools	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/heterocontrol	0.010s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/heterotracelog	0.055s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/inboundwebhook	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/linear	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/llmrelay	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/managedcredentialcommand	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/managedcredentialrun	0.007s
?   	github.com/hardy-one/lobehub-native/internal/platform/redis/manageddeviceticket	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/mcpdevicerelay	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/mcpelicitation	0.085s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/messengerlink	0.090s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/openapi	0.043s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/ownerbinding	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/pagecollab	0.043s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/qqpassive	0.007s
?   	github.com/hardy-one/lobehub-native/internal/platform/redis/redistest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/sandboxcontext	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/skillindex	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/skilltools	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/steerqueue	0.014s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/taskrundelivery	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/threadstartfence	0.044s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/tweets	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/workspacerescan	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/platform/postgres/migrate	9.259s
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.048s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	3.325s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.697s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	7.414s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.058s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.308s
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	8.864s
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-gateway	0.006s
TEST_EXIT=0
```

补充执行 `internal/gateway/...`（L4B 模块，未包含在指定包列表中）：

```text
$ go test -p 1 -count=1 ./internal/gateway/...
ok  	github.com/hardy-one/lobehub-native/internal/gateway/assembly	1.901s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/auth	1.960s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/bot	0.134s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/collab	0.036s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/device	0.172s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/eventbus	0.095s
?   	github.com/hardy-one/lobehub-native/internal/gateway/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/gateway/llmrelay	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/mcpbridge	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/gateway/tools	0.013s
GW_TEST_EXIT=0
```

### 5.2 vet / lint / 双构建 / 生成一致性 / proto

```text
$ go vet ./...
VET_EXIT=0

$ golangci-lint run ./...
0 issues.
LINT_EXIT=0

$ go build ./...
BUILD_EXIT=0

$ CGO_ENABLED=0 go build ./...
CGO0_EXIT=0

$ make gen-check
cd proto && buf generate
sqlc generate
GEN_EXIT=0

$ (cd proto && buf lint)
BUF_LINT_EXIT=0

$ (cd proto && buf breaking --against buf.baseline.bin)
BUF_BREAKING_EXIT=0
```

### 5.3 拓扑、文件覆盖与临时库

```text
HEAD=87463607629ec4e75c1e6f7071b75f313fac098d
BRANCH=refactor/native-backend
DIRTY=0
FIRST_PARENT_MERGES=7
BRANCH=refactor/native-layer3-reconcile-audit-ar SHA=867e45b3bfd450a978c937bc45c2e06e390427c7 ANCESTOR=YES MERGE=e4b226a417251ec008409a84369737ab890ac98f PARENTS=2 P2_MATCH=YES MISSING=0
BRANCH=refactor/native-layer4-runtime-core-as SHA=0ab9e54ab085c820461548f9485ad5032a0c0ac9 ANCESTOR=YES MERGE=c64f88b6f6b122b3259b6ad88870ecb89f42d4dc PARENTS=2 P2_MATCH=YES MISSING=0
BRANCH=refactor/native-layer4-river-workflows-at SHA=c28c6c64fe2f942dca3084ad3e8e061a47ffdd52 ANCESTOR=YES MERGE=ba8860c932b250b5210ec4a065f3cb173b5fee9f PARENTS=2 P2_MATCH=YES MISSING=0
BRANCH=refactor/native-layer4-step-executor-au SHA=84407fc6a45b69b745ffeb436a5f5c9d67e9bc55 ANCESTOR=YES MERGE=fe5a81ed63a97fe0b5fe2866d91af30bcf3ff6ff PARENTS=2 P2_MATCH=YES MISSING=0
BRANCH=refactor/native-layer4-eval-tools-av SHA=34e527e06b1618d44f6dfe5ab78a65d6c90b7c97 ANCESTOR=YES MERGE=8d42f772b1c22de47bb5d0dcf5214cdd84edd6d3 PARENTS=2 P2_MATCH=YES MISSING=0
BRANCH=refactor/native-layer4-gateway-eventbus-aw SHA=64e85dc1ae72b960d415dbbc11b26192b25233c6 ANCESTOR=YES MERGE=40708ffbc7cbff587c4db4b85a3e285b7d425563 PARENTS=2 P2_MATCH=YES MISSING=0
BRANCH=refactor/native-layer4-gateway-bots-ax SHA=f510c232aa1d40161d36ed64db5c5195563d7e2d ANCESTOR=YES MERGE=87463607629ec4e75c1e6f7071b75f313fac098d PARENTS=2 P2_MATCH=YES MISSING=0
MISSING_TOTAL=0

$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1"
(empty)

$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

- 测试结束后无 `lobe_native_%` 临时库残留；`lobechat_test_hl` 保留，未删除。
- `git status --porcelain` 在代码合并完成后为空；本集成记录提交后仍保持干净。
- 未 push。

## 6. 当前结论

LOBE-836 审计报告与 LOBE-837 ~ LOBE-842 六个 Layer 4 分支已按指定顺序 `--no-ff` 合并到
`refactor/native-backend`。全部 L4A/L4B 模块、`00022`/`00023` 迁移、Redis 域、`cmd/lobe-gateway`
装配、Bot/Collab/MCP/Tier2 端口与测试、以及 836 审计快照和 837–842 交付报告均保留，
各分支新增文件无缺失。共享 proto 生成物经 `make gen-check` 重新生成且零差异；全部指定测试、
补充 gateway 测试、`go vet`、`golangci-lint`、双构建、`make gen-check`、`buf lint`、
`buf breaking`、拓扑与临时库检查均通过。主线 worktree 保持干净，未 push。
