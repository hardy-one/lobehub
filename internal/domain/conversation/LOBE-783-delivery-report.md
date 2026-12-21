# LOBE-783 交付报告 — L3 conversation 域 G：Channel sections/files/grants/jobs/audit

## 基线、分支与提交

- 任务：LOBE-783（父任务 LOBE-593）
- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-conversation-channel-g`
- 分支：`refactor/native-layer3-conversation-channel-g`
- 基线：`42dfcf782aae5b4d39f55f1675f9d02fd8ecd52b`（`refactor/native-backend`，已含 776 ChannelService）
- 实现提交：`63635b958c11f1b65273114826de7716923981d5`（gitmoji：`✨ feat(conversation): add channel ops PG stores and ConnectRPC API (LOBE-783)`）
- 交付报告提交：本文件所在提交（见 `git log -1`）；未 push。
- 证据日志目录：`/home/hardy/Workspace/LobeHub/LOBE-783-evidence/`（01~08 原始输出）。

## 契约与实现映射

新增独立 `proto/lobehub/v1/conversation/channel_ops.proto`（不改已有 `channel.proto`），
定义 `ChannelOpsService` 31 个 unary RPC；生成物 `gen/go`、`gen/rust`、`gen/ts` 随提交。
既有 `ConversationService`（65 RPC）、`TrashService`（6 RPC）、`ChannelService`（31 RPC）
行为不变；仅 `ChannelStore.Purge` 增加先清理新子表（jobs/grants）步骤，避免 FK NO ACTION
阻塞。

| 领域 | 冻结 schema 表 | store / app / api 文件 | 规则摘要 |
| --- | --- | --- | --- |
| Sections | `channel_sections` | `store/channel_section_store.go`、`channel_ops_records.go`；`app/channel_ops_{ports,service}.go`；`api/channel_ops_{handler,mapping,errors}.go` | 仅本人 personal/workspace 边界；名称 scope 内唯一（应用层冲突 AlreadyExists）；`sort` 列表排序；`ReorderChannelSections` 要求无重复且覆盖全部 section，事务赋 `sort=index`；删除经 FK SET NULL 清 `channel_members.section_id` |
| Files | `channel_message_files`（+ `files` 元数据联表） | `store/channel_file_store.go` | 仅消息作者或 owner/admin 可挂/解，否则 PermissionDenied；file 必须属 caller scope 且未软删，否则 NotFound；重复 `(message_id,file_id)` AlreadyExists；自动 sort_order 递增/显式值；列表返回 name/type/size/url/metadata；挂解 bump channel+message version；消息/频道删除 FK CASCADE |
| Member grants | `channel_member_grants` | `store/channel_grant_store.go` | requested_by=caller 活跃成员；device owner 必须同频道活跃 user 成员；member_id 唯一冲突 AlreadyExists；仅 device owner 决定/撤销；仅 pending 可决定；已撤销撤销幂等；状态过滤+分页 |
| Agent grants | `channel_agent_grants` | `store/channel_grant_store.go` | 目标必须 agent 成员，owner 由 `agents.user_id` 派生；grantee/thread 必须同频道；live `(member,grantee,thread)` 唯一；仅 owner 决定/撤销；revoked 释放 live scope |
| credential grants | `channel_credential_grants` | `store/channel_credential_grant_store.go` | grantor=caller、workspace=store 边界；once/thread/channel/agent scope 约束与未来 expires_at；live scope 唯一（revoked/once 除外）；仅 grantor Get/List/Revoke，resolve 允许 grantor 或绑定频道活跃成员；revoked/expired FailedPrecondition；resolve 递增 use_count 并写最后使用字段 |
| Jobs | `channel_jobs` | `store/channel_job_store.go` | 仅创建 queued/状态/取消，不执行；目标 agent 成员、message/thread/requester 同频道；`(message_id,member_id)` 与 operation_id 唯一；状态机 queued→running/failed/cancelled/merged、running→completed/failed/cancelled/silent，终态 FailedPrecondition；取消设置 publication_revoked 且幂等；requester 用户或 owner/admin 可管理；状态/成员/requester 过滤分页 |
| Audit | `channel_audit` | `store/channel_audit_store.go` | 只追加（仅 owner/admin，空 event/target 拒绝，details 默认 `{}`）与分页过滤查询（活跃成员）；无更新/删除 RPC |

作用域/错误：所有 store 方法构造 per-request `ChannelStore`（UserID/WorkspaceID），
频道内操作要求 active user member；非成员/跨域 NotFound，角色/所有权不足
PermissionDenied；冲突 AlreadyExists；状态/终态/过期 FailedPrecondition；参数校验
InvalidArgument；nil DB 与未知 DB 错误为通用 Internal；不泄露 SQL/绑定值/cause。

真实 PG 测试（`lobe_native_conversation_store_*` / `..._api_*`，结束 DROP 并查残留，
不触碰 `lobechat_test_hl`，`-p 1`）：
- store：`channel_section_file_store_test.go`、`channel_grant_job_audit_store_test.go`
- api：`channel_ops_handler_auth_test.go`、`channel_ops_sections_files_grants_pg_test.go`、`channel_ops_jobs_audit_pg_test.go`

## 命令原始输出

### 01 `go test -p 1 -count=1 ./internal/domain/conversation/...`
```text
$ go test -p 1 -count=1 ./internal/domain/conversation/...
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	34.712s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	39.092s
exit=0
```

### 02 `go vet ./internal/domain/conversation/...`
```text
$ go vet ./internal/domain/conversation/...
exit=0
```

### 03 `golangci-lint run ./internal/domain/conversation/...`
```text
$ golangci-lint run ./internal/domain/conversation/...
0 issues.
exit=0
```

### 04 `go build ./...`
```text
$ go build ./...
exit=0
```

### 05 `CGO_ENABLED=0 go build ./...`
```text
$ CGO_ENABLED=0 go build ./...
exit=0
```

### 06 `make gen-check`
```text
$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

### 07 proto `buf lint` + `buf breaking --against buf.baseline.bin`
```text
$ cd proto && buf lint && buf breaking --against buf.baseline.bin
exit=0
```

### 08 临时库残留检查
```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select datname from pg_database where datname like 'lobe_native_conversation_%' order by 1"
exit=0
(no rows above means no retained temporary databases)
```

## 差异与缺口

- 范围外（未实现）：真实 job 执行/worker/claim 租约调度、实时 WebSocket/SSE 推送、
  gateway 连接、文件对象存储/解析、Webhook 回调、审计外部导出、AgentRuntime、
  edge/`cmd/lobe-core` 装配与统一跨域 TrashService。
- 列表形态：sections 与 message files 按用户/单消息基数全量返回（无分页参数）；
  grants/jobs/audit 列表均支持分页与过滤。
- schema 限制：member/agent grant 表无过期列（仅 credential grant 带 `expires_at`/过期拒绝，
  且 `once` scope 依 schema check 禁止 `expires_at`）；credential 值本身不入库。
- Audit 只支持追加与查询；未提供修改/删除入口（不可变）。Job 终态不可迁移，已取消取消幂等。
- 既有 776 `PurgeChannel` 行为因新增子表 FK 顺序增加前置清理（jobs/grants），仍保持
  favorites 快照保留等 776 语义；776 真实 PG 测试持续通过。
