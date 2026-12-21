> **历史快照**：本文记录 LOBE-792 交付当时的实现与状态；当前 conversation 域 9/9 服务已由 `internal/edge/assembly/runtime.go` 挂载，Contacts 关系聚合已由 LOBE-818 补齐，当前状态见 `internal/domain/conversation/README.md`；历史门禁证据与数字保持原样。

# LOBE-792 交付报告 — L3 conversation 域 I：Contacts / ContactRequests / Tags / EmojiPacks

## 基线、分支与提交

- 任务：LOBE-792（父任务 LOBE-593）
- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-conversation-contact-i`
- 分支：`refactor/native-layer3-conversation-contact-i`
- 基线：`3ee1fea7016cea7c231fcff6da820e811d728eed`（主线 `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 的 `refactor/native-backend` HEAD，启动前已确认）
- 实现提交：`9da3f837396057f7dca8c3dc42d981067e079cc7`
  （`✨ feat(conversation): add contacts, tags and emoji pack PG stores and ConnectRPC API (LOBE-792)`）
- 交付报告提交：本文件所在提交（见 `git log -1`）；未 push。
- 证据日志目录：`/home/hardy/Workspace/LobeHub/LOBE-792-evidence/`（01~08 原始输出）。
- 门禁：全部通过；未触碰 `lobechat_test_hl`；`lobe_native_conversation_*` 临时库无残留。

## 契约与实现映射

新增独立 `proto/lobehub/v1/conversation/contact.proto`（不改既有 `conversation.proto`/
`channel.proto`/`channel_ops.proto`），定义 4 个服务共 25 个 unary RPC，生成物 `gen/go`、
`gen/rust`、`gen/ts` 全部随提交，`buf lint`/`buf breaking`/`make gen-check` 零差异：

| 服务 | RPC | store / app / api 文件 | 规则摘要 |
| --- | --- | --- | --- |
| `ContactService`（5） | `CreateContact`/`GetContact`/`ListContacts`/`UpdateContact`/`DeleteContact` | `store/contact_{records,store,errors}.go`；`app/contact_{ports,service}.go`；`api/contact_{handler,mapping,errors}.go` | 仅 `user_id=caller` + personal/workspace 边界；type=user 校验存在 user 且非自己，type=agent 校验当前 scope 可见未删 agent；remark 64 UTF-16；phones `text[]` JSON 往返；更新 tri-state 清 remark/description/phones/metadata 且推进 `updated_at`；列表 type/tag_id/query + 分页排序；user/agent 唯一冲突 AlreadyExists；跨用户/跨 scope NotFound；删除只删 caller 行，tag assignments FK CASCADE |
| `ContactRequestService`（6） | `SendContactRequest`/`GetContactRequest`/`ListContactRequests`/`AcceptContactRequest`/`DeclineContactRequest`/`CancelContactRequest` | `store/contact_request_store.go`；`app/contact_service.go`；`api/contact_request_handler.go` | `pending → accepted/declined/cancelled` 状态机；发送校验 addressee/self/message 上限 200 并按 pair+scope 加 `pg_advisory_xact_lock`；已有联系人→AlreadyExists；己方 pending 幂等返回；对方 pending 自动接受并事务写双向 `user_contacts`；接受仅 addressee、拒绝仅 addressee、取消仅 requester；非 pending→FailedPrecondition；非当事人/跨 scope NotFound；列表 direction/status/分页；workspace request 严格 scope 隔离 |
| `ContactTagService`（9） | `CreateContactTag`/`GetContactTag`/`ListContactTags`/`UpdateContactTag`/`DeleteContactTag`/`AssignContactTag`/`UnassignContactTag`/`ListContactTagsForContact`/`ListTagContacts` | `store/contact_tag_store.go`；`app/contact_service.go`；`api/contact_tag_handler.go` | tag 仅 caller 私有 personal 资产，name trim 非空上限 64、`(user_id,name)` 唯一→AlreadyExists、color/sortOrder/update nullable；distribution 校验 tag 属 caller 且 contact 在 caller 当前 scope，重复→AlreadyExists、越权→NotFound；解除不存在返回 0；按联系人/按标签查询遵守 scope；删除 tag/contact FK CASCADE assignments |
| `EmojiPackService`（5） | `ListEmojiPacks`/`GetEmojiPack`/`AddUserEmojiPack`/`UpdateUserEmojiPack`/`RemoveUserEmojiPack` | `store/emoji_pack_store.go`；`app/emoji_pack_service.go`；`api/emoji_pack_handler.go` | 只读写 `user_emoji_packs`（`user_id=caller`）并联表读取 `emoji_packs`/`custom_emojis` 元数据；pack 需 `removed_at IS NULL` 且 own user/当前 workspace/public；重复 add→AlreadyExists；列表 scope/kind/includeRemoved/分页；Get 返回 pack + live custom emoji 元数据（file_hash/keywords/bound_emojis/animated/width/height/sort_order）与 in_user_packs/sort_order，不读写图片字节/对象存储；跨 scope 私有 pack NotFound；删除 pack/workspace/user FK CASCADE |

一致性约束：actor 仅来自已验证 `kernel.ActorContext`（请求体无 user/workspace 字段，伪造
`X-User-Id`/`X-Workspace-Id` 无效）；nil DB/未知 DB 错误→通用 `Internal "internal error"`；
store 错误不转发 SQL/绑定值/driver cause；`Error` 仅含 op/分类/SQLSTATE/约束名。
既有 `ConversationService`/`TrashService`/`ChannelService`/`ChannelOpsService` 行为不变；
本轮未改 Channel/Meeting/Topic RPC。

## 真实 PG 测试

复用 `lobe_native_conversation_{store,api}_*` 临时库（PG17+ Goose 全量迁移，测试后
`DROP DATABASE ... WITH (FORCE)` 并检查同 prefix 无残留，不触碰 `lobechat_test_hl`，
`-p 1` 串行）：

- `store/contact_store_test.go`：`TestContactStoreCRUDListScopeAndCascade`、
  `TestContactRequestStoreStateMachineScopeAndAcceptance`、
  `TestContactTagStoreCRUDUniqueAssignmentsAndCascade`
- `store/emoji_pack_store_test.go`：`TestEmojiPackStoreListGetMetadataAccessAndCascade`
- `api/contact_api_test.go`：`TestContactAndRequestHandlersPGRoundTripScopeAndStateMachine`、
  `TestContactTagHandlersPGUniqueAssignmentAndCascade`、
  `TestEmojiPackHandlersPGListMetadataAccessAndCascade`、
  `TestContactHandlersAuthInvalidAndNilDB`
- `core/contact_test.go`：枚举与归一化/长度上限规则

覆盖联系人 CRUD/列表分页过滤、user/agent 冲突、master 归属与跨用户/跨 workspace 越权、
请求发送/幂等/交叉接受/接受/拒绝/取消/非法迁移、接受创建双向联系人、标签唯一与分配/
解除/双向查询/级联、emoji pack 列表/元数据/可访问性/排序/跨 scope 隔离/级联、伪造头、
nil DB 与错误码映射。

## 命令原始输出

### 01 `go test -p 1 -count=1 ./internal/domain/conversation/...`
```text
$ go test -p 1 -count=1 ./internal/domain/conversation/...
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	40.867s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	43.057s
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

### 07 `cd proto && buf lint && buf breaking --against buf.baseline.bin`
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

- **基线口径差异**：基线 `ContactModel` 的 workspace member/external 角色判定、
  `scopeRole`/`isExternal`/`openTo`/`removeExternal`/`listExternalWorkspaces`、
  `search`/`relationTo`/`listPeople`/`provide 地址簿 card`、`openContactConversation`、
  联系人 profile 聚合与 `agent_shares` link 解析未复制；本轮以严格
  `user_id=caller + workspace_id` 存储边界实现。
- **联系人行为差异**：`CreateContact` 是单条低层 CRUD（不会强制只能由接受请求产生或自动
  写反向行）；`DeleteContact` 只删 caller 自己的一条（基线 `removeUser` 删除双向）；
  `AcceptContactRequest` 按基线写双向；workspace 邀请接受按本轮 strict scope 要求在请求
  所属 workspace scope 进行（基线允许 addressee 从 personal 接受 workspace 邀请）。
- **请求语义缺口**：`source` 仅保存 JSONB，未校验 channelId/messageId 是否真实由对方
  分享；未实现通知/推送发送、`notifyContactRequestAfterResponse`/
  `notifyContactsChangedAfterResponse`、实时好友状态、外部 IM 同步、对话创建。
- **标签缺口**：schema 无 workspace 列，tag 为 personal 资产跨 workspace 共用；未实现基线
  未落表的高级分组/颜色校验/批量排序；分配按当前 scope 可见性校验。
- **EmojiPack 缺口**：仅覆盖 `user_emoji_packs` picker 关联与只读元数据；未实现 emoji pack/
  custom emoji 创建/更新/删除/重命名/批量上传、favorites 隐式 pack 自动创建、
  `global_files` 写入、图片处理/头像、对象存储、日志/统计、pack 发现/分享列表；
  `GetEmojiPack` 的 emoji 列表不分页。
- **架构缺口**：未接入 workspace RBAC/角色校验、统一跨域 TrashService、edge/`cmd/lobe-core`
  装配、实时推送/gateway。均在任务“不在范围”内。
