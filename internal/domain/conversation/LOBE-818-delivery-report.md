> **历史快照**：本文记录 LOBE-818 交付当时的实现与状态；当前 conversation 域 9/9 服务已由 `internal/edge/assembly/runtime.go` 挂载，统一跨域 TrashService 已由 LOBE-824 交付，当前状态见 `internal/domain/conversation/README.md`；历史门禁证据与数字保持原样。

# LOBE-818 交付报告 — L3 conversation Contacts 关系聚合与 workspace external 收尾

## 基线、分支与提交

- 任务：LOBE-818（父任务 LOBE-593）
- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-conversation-contact-close-ac`
- 分支：`refactor/native-layer3-conversation-contact-close-ac`
- 基线：`2466f136fd2a4405d9f758618c5897960b7c7a5e`（主线 `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 的 `refactor/native-backend` HEAD）
- 基线能力参考：上游 Contacts 基线 `ContactModel`（`fcd202e8ae0^:packages/database/src/models/contact.ts`）、`packages/types/src/contact.ts`、冻结 schema `public.user_contacts` / `user_contact_requests` / `user_contact_tags` / `user_contact_tag_assignments` / `workspace_members` / `agents` / `agent_shares` / `agent_share_grants` / `users` / `workspaces`
- 实现提交（本次代码 HEAD）：`e194dcfbd602d52967fcb2f39ad7385ac86a7e03`（`✨ feat(conversation): close contacts relationship aggregation and workspace external semantics (LOBE-818)`）
- 交付报告提交：`f413606da6f01509d4f6d5d2caabb1e57dda2237`（`📝 docs(conversation): add LOBE-818 delivery report and gate evidence`）；当前报告修订提交见 `git log -1`；未 push。
- 证据日志：`/tmp/lobe818-gates.log`（门禁原始输出，交付前可复核；非持久依赖）。
- 门禁：全部通过；未触碰 `lobechat_test_hl`；本任务创建的 `lobe_native_conversation_{store,api}_*` 临时库均已 DROP，无残留。

## 基线能力 → 实现/延后映射

| 基线能力 | 本轮实现 | 测试覆盖 |
| --- | --- | --- |
| `ContactModel.scopeRole`：workspace member（含原始 role）/ external / forbidden；personal | `store.ContactScopeRole` + `ScopeRole` / `requireScopeRole` / `requireMemberRole`；`GetContactScopeRole` RPC 返回 role + member_role | store `TestContactRelationshipStore...`、`TestContactStoreBidirectional...`；API `TestContactRelationshipHandlers...` |
| `ContactModel.openTo`：member 打开自己给 external，双向幂等 | `ContactStore.OpenToExternal` + `OpenToExternal` RPC；要求 member 及以上，拒绝 self/非 external/viewer/external/personal | 同上（成功、幂等、各失败路径） |
| `ContactModel.removeExternal`：owner/admin 移除 external，删除全部配对并取消 pending 邀请 | `ContactStore.RemoveExternal` + `RemoveExternal` RPC；admin/owner 校验、事务删除 `user_contacts` 配对并取消 `user_contact_requests` pending | 同上（member 拒绝、非 external NotFound、owner 清理、pending cancelled） |
| `ContactModel.listExternalWorkspaces`：不依赖 active scope，仅保留配对对象仍为活跃成员且本人非成员 | `ContactStore.ListExternalWorkspaces` + `ListExternalWorkspaces` RPC（DISTINCT workspace，按 name/id 排序） | 同上（external 可见、成员/移除后为空、独立 scope） |
| `ContactModel.search`：`@username` / `/a/<slug>` / share id 精确查用户与 link share；external 返回空 | `ContactStore.SearchContacts` + `SearchContacts` RPC；`parseContactHandle` 解析 handle/URL；只查 `visibility='link'` 且未软删 Agent | 同上（用户名、slug、URL、share id、card 排除、missing、external 空） |
| `ContactModel.relationTo`：self/member/contact/request_sent/request_received/none | `ContactStore.ContactRelation` + `GetContactRelation` RPC | 同上（self/member/contact/request_sent/received/none） |
| `ContactModel.listPeople`：member 其他成员 + 已 opened external；external 已配对成员；query/limit/hasMore | `ContactStore.ListPeople` + `ListPeople` RPC（limit 1..100 默认 50，ILIKE 过滤，has_more） | 同上（member/external/query/limit/hasMore/越界） |
| `ContactModel.userProfile` / profile 聚合：公开 profile + relation + link-shared Agents | `ContactStore.ContactProfile` + `GetContactProfile` RPC；`ListAddressBook` 聚合 `ContactUserItem`/`ContactAgentItem`；`Contact`/`ListContacts`/`GetContact` 附带 `user_profile`/`agent_profile`/`agent_available`/`external_opened_to_me` | 同上（profile、sharedAgents、缺失 NotFound、AddressBook 聚合、card/link available） |
| `agent_shares` link share 解析 / 他人 Agent 添加 | `ResolveAgentShare` RPC + `CreateContact` 支持 `agent_share`（或 `agent_id` 传 share id/slug/URL）解析 link share，拒绝自己的 Agent 与 card/private share | 同上（slug/URL/share id、own Agent、card/private 拒绝） |
| `CreateContact` 语义对齐：user 条目双向（调用方 notes + 反向默认） | `ContactStore.CreateContact` 事务写双向行；workspace 成员拒绝目标为活跃成员；viewer/external 拒绝；agent 单条 | store `TestContactStoreBidirectional...`、`TestContactRelationshipStore...`；API 同上 |
| `DeleteContact` 语义对齐：user 双向删除/关联级联；保持现有权限/scope | `ContactStore.DeleteContact`：user 删除当前 scope 双向行，tag assignments 由 FK 级联；agent 按 scope 删除共享行；重复删除已删除 id 幂等返回 deleted=0；存在但跨用户/跨 scope 的行返回 NotFound | 同上（双向删除、重复删除幂等、tag 级联、共享 workspace agent 删除、跨用户 NotFound） |
| workspace 邀请在请求所属 workspace 回答，不因 strict scope 错误归属 | `Accept/Decline/Cancel/FindContactRequest` 按 id+当事人（addressee 可从个人空间读/接受/拒绝 workspace 邀请）；accept 校验 requester 仍为活跃成员、addressee 非成员，按 `request.WorkspaceID` 写双向联系人；`QueryContactRequests` 按角色返回 personal+发给本人的 workspace 邀请 / member 本人发出 / external 空 | store `TestContactStoreBidirectional...`、`TestContactRelationshipStore...`；API 同上（个人空间接受、requester 离组、已是成员、decline/cancel） |
| 通知/推送/实时好友状态/外部 IM 同步 | 延后：需要外部服务/推送通道，任务明确不在范围 | — |
| `openContactConversation` | 延后：属于 conversation 创建编排与通知触发，不在本轮 Contacts 关系聚合范围 | — |
| contact card 分享 / Channel card 校验 / agent card grant 写入 | 延后：依赖 Channel 消息 card 与 AgentShare grant 写入编排，任务未列入本轮实现范围（只读 available 已支持 card grant 判定） | — |
| emoji pack / custom emoji 写操作、图片上传、对象存储、头像处理 | 延后：任务明确不在范围；LOBE-792 只读元数据行为保持不变 | 既有 `TestEmojiPackStore...` / `TestEmojiPackHandlers...` 回归 |
| workspace RBAC 新体系 | 延后：仅实现基线 Contacts 所需的 workspace_members 角色最小判定（owner/admin/member/viewer），不建设新 RBAC 体系 | — |
| edge 装配 / `cmd/lobe-core` 挂载 | 延后：任务明确不在范围；handler 可挂载但未在 edge/cmd 注册新 RPC | — |
| 统一 TrashService | 延后：任务明确不在范围；删除语义仅使用现有 FK/事务清理 | — |

## 契约与实现映射

- `proto/lobehub/v1/conversation/contact.proto`（additive，向后兼容）：
  - `ContactService` 新增 10 个 unary RPC：`GetContactScopeRole`、`ListAddressBook`、`SearchContacts`、`GetContactRelation`、`ListPeople`、`GetContactProfile`、`ResolveAgentShare`、`ListExternalWorkspaces`、`OpenToExternal`、`RemoveExternal`。
  - 新增枚举 `ContactScopeRole`、`ContactRelation`；消息 `ContactUserProfile`、`ContactAgentProfile`、`ContactWorkspace`、`AddressBookItem`、`ContactSearchResult` 及 10 组请求/响应。
  - `Contact` 新增 additive 字段 `user_profile=14`、`agent_profile=15`、`agent_available=16`、`external_opened_to_me=17`；`CreateContactRequest` 新增 `agent_share=8`。既有字段/RPC 未删改。
  - `make gen` 重新生成 Go/Rust/TS 生成物（`gen/go/lobehub/v1/conversation/contact*.go` + connect、`gen/rust/...`、`gen/ts/...`）；未手改生成物；`buf lint` / `buf breaking --against buf.baseline.bin` / `make gen-check` 零差异。
- `store/contact_relationship_store.go`：角色解析、外部联系人、地址簿/profile 聚合、search/relation/listPeople/profile、link share 解析、`ListExternalWorkspaces`、`OpenToExternal`、`RemoveExternal`；`ContactRecord` hydration。
- `store/contact_store.go`：`CreateContact` 双向 user 写入与 agent share 解析、`DeleteContact` 双向/共享删除、scope role 校验与 external 过滤、profile hydration。
- `store/contact_request_store.go`：workspace 邀请跨 scope 回答、accept 归属请求 workspace、成员/离组校验、按角色查询与取消/拒绝；advisory lock 按请求 workspace。
- `store/contact_errors.go`：新增 `ErrContactForbidden`、`ErrContactUserNotFound`、`ErrContactShareNotFound`、`ErrContactMemberConflict` 与错误构造 helper。
- `app/contact_ports.go` / `app/contact_service.go`：扩展 repository 端口与服务转发。
- `api/contact_handler.go` / `api/contact_mapping.go` / `api/contact_errors.go`：新 RPC 适配、profile/address book/search 映射、错误码稳定映射（PermissionDenied/NotFound/AlreadyExists/InvalidArgument/Internal），不泄露 SQL/绑定值/cause。
- 文档更新：`internal/domain/conversation/README.md`、`api/README.md` §17、`store/README.md` §16。

## 真实 PG 测试

复用 `lobe_native_conversation_{store,api}_*` 临时库（PG17 + Goose 全量迁移，测试结束 `DROP DATABASE ... WITH (FORCE)` 并检查同 prefix 无残留，不触碰 `lobechat_test_hl`，`-p 1` 串行）：

- 新增 `store/contact_relationship_store_test.go`：
  - `TestContactRelationshipStoreRolesAddressBookProfilesAndExternal`
  - `TestContactStoreBidirectionalDeleteAndWorkspaceInvitationSemantics`
- 新增 `api/contact_relationship_api_test.go`：
  - `TestContactRelationshipHandlersPGRolesProfilesSearchAndExternal`
- 既有回归适配：`store/contact_store_test.go`、`api/contact_api_test.go`（workspace 成员 fixture、双向 create/delete 期望、workspace 邀请从个人空间回答、external 列表语义）；`store/emoji_pack_store_test.go`、`api/contact_api_test.go` 的 EmojiPack 测试保持通过。

覆盖：personal/member/external/forbidden 角色与原始 member role；workspace 邀请发送/读取/接受/拒绝/取消与归属 workspace、requester 离组、addressee 已是成员、成员目标冲突；external 列表/搜索/请求隔离；openTo/removeExternal/listExternalWorkspaces；地址簿聚合/openedToMe/available（link 与 card live grant）；profile/sharedAgents；search/relation/listPeople/ResolveAgentShare；双向 Create/Delete 与 tag 级联、共享 workspace agent 删除；错误码、Unauthenticated、nil DB 通用 Internal、伪造头不生效。

## 命令原始输出

```text
### go test
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	73.536s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	89.138s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
exit=0
### go vet
exit=0
### golangci-lint
0 issues.
exit=0
### go build
exit=0
### CGO_ENABLED=0 go build
exit=0
### make gen-check
cd proto && buf generate
sqlc generate
exit=0
### proto lint/breaking
exit=0
```

## 临时库与工作区检查

```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select datname from pg_database where datname like 'lobe_native_conversation_%' order by 1"
(no rows)

$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select datname from pg_database where datname = 'lobechat_test_hl'"
lobechat_test_hl
```

说明：设备上另有其他并发会话遗留/使用中的 `lobe_native_knowledge_*` 临时库（检查时存在活动连接），按共享设备清理纪律未触碰、未删除；本任务自身创建的 `lobe_native_conversation_{store,api}_*` 临时库均已在测试结束自动 DROP 且无残留。工作区结束前 `git status --short` 为空（报告提交后）。

## 未实现项（明确延后）

- 通知/推送发送、实时好友状态、外部 IM 同步。
- `openContactConversation` 会话创建与请求接受后的通知触发。
- contact card 分享/Channel card 校验、agent card grant 写入（本轮仅读取 `agent_share_grants` 判定 `available`）。
- emoji pack / custom emoji 写操作、图片上传/处理、对象存储/头像。
- workspace RBAC 新体系（仅使用 `workspace_members` 最小角色判定）。
- edge/`cmd/lobe-core` 新 RPC 装配。
- 统一跨域 TrashService。
- `CreateContact` 仍保留原生直接创建入口（按基线写双向），未改为强制仅能由接受请求产生；`source` 仅保存 JSONB，未校验 Channel card 真实性；`contact` 列表/请求未提供基线卡片分享与通知副作用。
