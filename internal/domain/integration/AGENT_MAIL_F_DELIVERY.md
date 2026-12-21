> **历史快照**：本文记录 LOBE-790 交付当时的装配状态；当前 `AgentMailService` 已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/integration/api/README.md` 为准；历史门禁证据与数字保持原样。

# LOBE-790（L3 integration 域 F）交付报告：AgentMail

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-agentmail-f`
- 分支：`refactor/native-layer3-integration-agentmail-f`（未 push）
- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  （`refactor/native-backend`），基线 SHA
  `3ee1fea7016cea7c231fcff6da820e811d728eed`
  - `git log --oneline -2`：

    ```text
    8b54fe38208 ✨ feat(integration): add agent mail store and API (LOBE-790)
    3ee1fea7016 🔀 merge(identity): integrate Layer 3 favorite and transfer request APIs E (LOBE-785)
    ```

- 交付实现 commit：
  `8b54fe382089456d7001006fe74b0e71ad7f8bc0`
  `✨ feat(integration): add agent mail store and API (LOBE-790)`
- 本交付报告随后以 docs commit 落在同一分支；分支 HEAD 以 `git log -1` 为准。
- 范围：
  - 新增独立 proto：`proto/lobehub/v1/integration/agent_mail.proto`
    （`AgentMailService` 7 个 RPC），生成物 `gen/go` / `gen/ts` / `gen/rust`
    一并提交；未修改既有 Agent / Inbox / Messenger RPC。
  - 新增 `internal/domain/integration/{core,store,app,api}` 域 F 实现、
    真实 PostgreSQL store/API 测试与 README 更新。
  - 覆盖表：`public.agent_mails`，并校验/关联 `public.agent_accounts`、
    `public.signals`、`public.agents`、`public.workspace_members`、
    `public.users`、`public.workspaces`。
- **Schema 支持口径**：冻结 `db/schema.sql` 的 `agent_mails` 没有
  `starred` / `archived` / `read` 列，只有 `accessed_at`；按“不发明 schema 无字段”
  将已读实现为 `MarkAgentMailRead` 推进 `accessed_at`（+`updated_at`）回执，
  星标/归档不暴露 RPC（也不建旁路表/JSON 元数据），差异与缺口在 README 与第 6 节
  明确记录。

## 2. 新增/修改文件

- Proto 与生成物：
  - `proto/lobehub/v1/integration/agent_mail.proto`
  - `gen/go/lobehub/v1/integration/agent_mail{,_grpc}.pb.go`
  - `gen/go/lobehub/v1/integration/integrationv1connect/agent_mail.connect.go`
  - `gen/ts/lobehub/v1/integration/agent_mail_{connect,pb}.ts`
  - `gen/rust/lobehub/v1/integration/lobehub.v1.integration{,.tonic}.rs`
- Core：
  - `core/agent_mail_rules.go`（必填字段、direction 枚举、分页 1..100、thread 选择器）
  - `core/agent_mail_rules_test.go`
- Store：
  - `store/agent_mail_records.go`
  - `store/agent_mail_store.go`（`AgentMailStore`：Record / FindByProviderMessage /
    GetByID / List / ListThread / ListMailboxes / MarkRead / Delete）
  - `store/agent_mail_store_test.go`
  - `store/errors.go`（新增 `ErrAgentMailConflict` 与唯一约束映射）
  - `store/fixtures_test.go`（清理 `agent_mails` / `signals`，新增 `insertSignal`）
- App：
  - `app/agent_mail_service.go`（作用域、viewer 写限制、校验、分页游标、错误映射）
  - `app/errors.go`（新增冲突映射）
- API：
  - `api/agent_mail_handler.go`（ConnectRPC handler、proto↔store 映射）
  - `api/agent_mail_handler_test.go`（真实 PG + httptest/h2c）
  - `api/support_test.go`（挂载/客户端）、`api/fixtures_test.go`（清理与 signal fixture）
- 文档：`internal/domain/integration/README.md` 及 `{core,store,app,api}/README.md`。

## 3. 基线 file:line 映射

基线 checkout：`/home/hardy/Workspace/LobeHub/lobehub`（冻结 `5270b46b30a`）。

| 基线对象 | 基线 file:line | 本实现 |
| --- | --- | --- |
| `agent_mails` schema | `db/schema.sql:940-967`（PK `:6389-6393`，unique/index `:9743-9777`，FK `:18022-18060`） | `store/agent_mail_records.go`、`store/agent_mail_store.go:1-798`；proto `agent_mail.proto:11-198` |
| `normalizeMailAddress` | `packages/database/src/models/agentMail.ts:48` | `store/agent_mail_store.go` `normalizeAgentMailAddress`（trim + lowercase） |
| `AgentMailModel.record` | `agentMail.ts:82`（`onConflictDoNothing` on `(account_id, provider_message_id)`） | `store/agent_mail_store.go` `Record`：`ON CONFLICT ... DO NOTHING` + 作用域回查返回 `created=false`；跨作用域冲突 `AlreadyExists` |
| `AgentMailModel.listThread` | `agentMail.ts:286` | `store/agent_mail_store.go` `ListThread`（同 account+thread_key，`delivered_at ASC, id ASC`） |
| 作用域 `buildWorkspaceWhere` + `agentUsableBy` | `packages/database/src/utils/workspace.ts`、`agent-access.ts` | `store/agent_mail_store.go` `scopeConditions`（personal `user_id+workspace IS NULL` / workspace + agent 可用性） |
| `AgentMailAddress` / `AgentMailAttachment` / 方向类型 | `packages/types/src/agentMail.ts:2-22` | `store/agent_mail_records.go` 结构体 JSON tag 保持 `address/name/contentType/filename/index/size`；proto `AgentMailAddress` / `AgentMailAttachment`；API 双向映射 |
| `agent_accounts` / `signals` 关联 | `db/schema.sql:354-373`、`:4520-4541`、`agent_mails` FK | `validateAgentUsable` / `validateAccountUsable` / `validateAgentMailSignalUsable`；`ListMailboxes` 仅投影 account 非敏感列与 `agent_mails` 计数 |
| `AgentMailModel.hasSentInThreadTo` | `agentMail.ts:262` | **不在本交付范围**：用于 inbound edge 回复判定，已列缺口 |
| `findTextFromOtherSender` / `listCodesFromOtherSenders` / `findSecretRepeatedFromOtherSender` | `agentMail.ts:141-258` | **不在本交付范围**：wake/secret relay 查询，已列缺口 |

## 4. 验收命令原始输出

### 4.1 `go test -p 1 -count=1 ./internal/domain/integration/...`（exit 0）

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	22.808s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	34.409s
TEST_EXIT=0
```

（包含新增真实 PG 测试：`store/agent_mail_store_test.go`、
`api/agent_mail_handler_test.go`、`core/agent_mail_rules_test.go`。）

### 4.2 `go vet ./...`（exit 0）

```text
command: go vet ./...
output: (empty)
VET_EXIT=0
```

### 4.3 `golangci-lint run ./internal/domain/integration/...`（exit 0）

```text
0 issues.
LINT_EXIT=0
```

### 4.4 `buf lint`（proto 附加校验，exit 0）

```text
command: cd proto && buf lint
output: (empty)
BUF_LINT_EXIT=0
```

### 4.5 双构建（exit 0）

```text
$ go build ./...
BUILD_EXIT=0
$ CGO_ENABLED=0 go build ./...
CGO0_BUILD_EXIT=0
```

### 4.6 `make gen-check`（实现 commit 后执行，exit 0）

```text
$ make gen-check
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
```

（工具 PATH 复用相邻主线 worktree 的 `.tools/bin`、`.tools/cargo/bin` 与
`tools/ts/node_modules/.bin`，版本与 Makefile 固定版本一致。）

### 4.7 临时库清理与基线库保留

```text
$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_integration_%' ORDER BY 1"
(empty)
TMP_DBS_EXIT=0
$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
BASE_DB_EXIT=0
```

### 4.8 Worktree 状态

```text
$ git status --porcelain
(实现 commit 后为空；本报告 commit 后同样为空)
$ git branch --show-current
refactor/native-layer3-integration-agentmail-f
$ git rev-parse 8b54fe382089456d7001006fe74b0e71ad7f8bc0
8b54fe382089456d7001006fe74b0e71ad7f8bc0
```

## 5. 真实 PG 测试覆盖

- `store/agent_mail_store_test.go`
  - **生命周期/幂等**：全字段 Record（signal、RFC 引用/`thread_key`、多个
    to/cc/reply_to、attachment 描述符、codes、subject/text）、`from_address`
    trim+lowercase、JSON 往返；同 `(account_id, provider_message_id)` 重复返回已有行
    `created=false`；`GetByID` / `FindByProviderMessage`。
  - **列表与分页**：`(delivered_at, id)` 降序 keyset 两页；agent/account/direction/
    provider/thread/时间窗/from/subject/query 含正文过滤；非法方向/cursor 缺
    delivered_at 拒绝。
  - **mailbox/thread 关联**：`ListThread` 同 account+thread_key 旧到新；`ListMailboxes`
    派生 message_count/thread_count/last_delivered_at，agent 过滤；workspace 中
    public/private 账号可见性。
  - **已读/删除**：`MarkRead` 以推进后的时钟更新 `accessed_at`/`updated_at` 且保留
    `created_at`；`Delete` 硬删与重复删除 `ErrNotFound`。
  - **越权与冲突**：跨用户 Get/Find/List/ListThread/MarkRead/Delete 不可见；跨用户
    Record 引用 agent/account 返回 `ErrReferenceViolation`；跨作用域 signal 拒绝；
    workspace 成员可读 public agent 邮件、看不到 private agent 邮件、不能写 private；
    personal 不泄露 workspace 行。
  - **级联**：删 `signals` 行将 `signal_id` 置 NULL；删 `agent_accounts` 级联删除
    邮件；删 `agents` 级联删除；nil DB 返回 `ErrNilDB`。
- `api/agent_mail_handler_test.go`
  - 7 个 RPC 的 missing actor / anonymous 返回 `Unauthenticated`，nil DB 返回固定
    `Internal("internal error")`。
  - **端到端 RPC**：Record 全字段 proto 映射、幂等 duplicate `created=false`、
    Get、List keyset 分页与全部过滤、thread/mailbox、MarkRead 时间戳、Delete 幂等；
    非法 limit=101 / cursor 缺 delivered_at / direction / 缺 deliveredAt 返回
    `InvalidArgument`。
  - **跨 scope**：跨用户读/写/已读 `NotFound`、删除幂等 `deleted=false`；
    workspace public/private、跨成员可见性、viewer 可 List/Read/MarkRead 但
    Record/Delete `PermissionDenied`；workspace 与 personal mailbox 隔离。
- `core/agent_mail_rules_test.go`：必填字段、direction、limit 默认/边界、thread 选择器。

## 6. 差异与缺口

- **星标 / 归档 / 独立已读标志**：冻结 schema 的 `agent_mails` 无对应列，未实现、
  不新增字段或旁路表；已读仅映射为 `accessed_at` 回执（`MarkAgentMailRead`）。
- 不含真实 SMTP/IMAP/Gmail/Outlook 收发、OAuth、附件字节/对象存储（schema 只存
  provider 附件描述符）、病毒扫描、定时同步 worker、通知/推送。
- 不实现 `AgentMailModel` 的 wake/secret relay 查询（`findTextFromOtherSender`、
  `listCodesFromOtherSenders`、`findSecretRepeatedFromOtherSender`）与
  `hasSentInThreadTo`；不实现 `AgentInbox` 对 `agent_mails` 的内容 join（
  inbox 仍为独立表与本域未接线内容投影）。
- 不暴露原始邮件 header 或任何账号凭据：响应只含 schema 列中的 RFC
  `message_id` / `in_reply_to` / `references` 与 mail 正文/附件描述符；
  `ListMailboxes` 不选择 `agent_accounts` 的密文字段。
- 未接 edge/cmd 装配（由后续装配任务挂载 `AgentMailHandler`）；未修改既有
  Agent/Inbox/Messenger RPC、Node 源码、`packages/**` 或数据库迁移。
