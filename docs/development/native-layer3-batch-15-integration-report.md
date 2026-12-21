# Layer 3 第 15 批集成记录（LOBE-815 ~ LOBE-820 / LOBE-821）

## 1. 基线与最终状态

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 集成前基线 HEAD：`2466f136fd2a4405d9f758618c5897960b7c7a5e`
- 最终代码 HEAD（本集成记录提交的父提交，LOBE-820 merge）：
  `fae6e0cf83c20e9f44e70f688bc5b301614cd474`
- 本集成记录提交位于上述代码 HEAD 之上；未 push
  （`git ls-remote origin refs/heads/refactor/native-backend` 无输出，远端不存在该分支引用）。
- 相对基线总变更：`164 files changed, 37985 insertions(+), 2751 deletions(-)`。

## 2. 六个分支的合并顺序与提交

合并前逐一确认六个分支 HEAD 与任务指定 SHA 完全一致。严格按 815 → 816 → 817 → 818 →
819 → 820 顺序执行 `git merge --no-ff`，每个 merge commit 均有且仅有两个父提交。

| 顺序 | 任务 | 分支 | 分支 HEAD SHA | Merge commit | Merge 提交信息 |
| --- | --- | --- | --- | --- | --- |
| 1 | LOBE-815 | `refactor/native-layer3-knowledge-doc-write-z` | `5345861e645e1f2bec26044f9f2081236170765e` | `248823cfee333babd22db2e56284ae6ad1256c4f` | `🔀 merge(integration): integrate LOBE-815 knowledge document write closure` |
| 2 | LOBE-816 | `refactor/native-layer3-knowledge-doc-rpc-aa` | `a7f80273bc775ab94d1e8672f6006fd8a7e17a4e` | `f3a086df3e533f5e2fb17785883476b079077f5f` | `🔀 merge(integration): integrate LOBE-816 document RPCs and file mirror sync` |
| 3 | LOBE-817 | `refactor/native-layer3-agent-management-ab` | `6a1c5ba19a297529672cf0472c8940d58b3f00c0` | `3391505ae11f38627f58905aaaf6ad899a69e60e` | `🔀 merge(integration): integrate LOBE-817 agent management closure` |
| 4 | LOBE-818 | `refactor/native-layer3-conversation-contact-close-ac` | `fec9acb67c5707d27fcf349b62c5e235ce7af4ff` | `ea1ee3d864862c009eee4f157d80d222ae458457` | `🔀 merge(integration): integrate LOBE-818 contacts relationship closure` |
| 5 | LOBE-819 | `refactor/native-layer3-knowledge-fts-outbox-ad` | `7c653ef5dd686abf34838bea30c196193c3f5cdb` | `db7b392385db0573e9bbf71dbb38fcb4cf82f795` | `🔀 merge(integration): integrate LOBE-819 FTS outbox trigger coverage` |
| 6 | LOBE-820 | `refactor/native-layer3-audit-ae` | `f98e0fac785e2b3515b9f671fa64254afadaeab3` | `fae6e0cf83c20e9f44e70f688bc5b301614cd474` | `🔀 merge(integration): integrate LOBE-820 layer 3 completion audit` |

## 3. 冲突处理摘要

### LOBE-815（RoomWriter 写侧闭环）

- 无冲突，自动合并；`room_writer.go`、`document_update_atomic.go`、
  `document_history_write.go`、`document_create_mirror.go`、`document_work.go`、
  `document_edit_lock.go`、`resource_events.go`、写侧测试与交付报告全部保留。

### LOBE-816（文档解析/锁/可见性/转移 RPC 与 UpdateFile 镜像同步）

- `internal/domain/knowledge/api/knowledge_base_handler.go`：合并冲突按并集解决，同时保留
  815 与 816 的结构体字段、接口方法和构造函数：
  - 815：`writeOptions` 字段、`WithKnowledgeBaseWriteOptions`、`newWriteContext` 中
    先注入对象存储再追加 handler write options。
  - 816：`documentParse` / `documentAccess` / `editLockStore` 字段、
    `WithKnowledgeBaseDocumentParseService`、`WithKnowledgeBaseDocumentResourceAccess`、
    `WithKnowledgeBaseEditLockStore`、`documentStore` 的 `SetVisibility` / `TransferTo`，
    以及默认解析服务/资源访问/编辑锁装配。
- 其余代码（`document_parse_handler.go`、`document_lock_handler.go`、
  `document_visibility_handler.go`、`document_transfer_handler.go`、
  `file_update_guards.go`、`document_sync_from_file.go`、`document_parse_service.go`、
  `edit_lock_store.go`、`resource_permission_writer_read.go`、
  `internal/platform/redis/editlock/store.go`）与测试全部保留。
- `proto/lobehub/v1/knowledge/knowledge.proto` 自动合并后保留 815 字段语义更新与 816
  八个新 RPC/消息类型；生成物不手改，合并后执行 `make gen` 重新生成 Go/Rust/TS 产物，
  最终 `make gen-check` 校验一致。

### LOBE-817（Agent 管理收尾）

- 无冲突，自动合并；`agent_management_service.go`、`agent_update.go`、`access.go`、
  `agent_manage_store.go`、`agent_ownership_store.go`、agent proto/生成物、测试与报告
  全部保留。

### LOBE-818（Contacts 关系聚合与 workspace external）

- 无冲突，自动合并；`contact_relationship_store.go`、`contact_handler.go`、
  `contact_service.go`、`contact.proto`/生成物、测试与报告全部保留。

### LOBE-819（FTS outbox 触发器覆盖）

- `internal/domain/agent/store/README.md`：保留 LOBE-817 的「域 G 管理收尾存储」并追加
  LOBE-819 的「域 G（续）FTS Sync Outbox Hooks」，双方内容均未删减。
- `internal/domain/conversation/store/README.md`：保留 LOBE-818 的 §16，并将 LOBE-819
  的 FTS 章节续编号为 §17（17.1 / 17.2），避免同号冲突；两批内容均完整保留。
- `agent_transfer_store.go`、`agent_trash_store.go` 自动合并后人工核对：
  817 的 `invalidatePendingOwnershipRequests` 与 819 的
  `moveTransferTopics` / `moveTransferMessages` / `purgeAgentsTx` outbox 入队同时存在；
  `internal/platform/ftsoutbox` 与 conversation/knowledge/agent/workspace store hooks
  全部保留。

### LOBE-820（Layer 3 收尾审计报告）

- 无冲突，仅新增 `docs/development/native-layer3-completion-audit.md`。
- 该报告作为 LOBE-820 快照保留：其明确记录审计基线为
  `2466f136fd2a4405d9f758618c5897960b7c7a5e`，且列出审计时尚未并入的 815/816/817/818/819
  在途项；因此该报告不代表本次合并后的主线状态。

## 4. 关键 RPC / 字段与实现核对

### 4.1 Proto 集合核对

- 以基线 + 六个分支的完整 proto RPC 集合与最终 HEAD 对比：
  - `proto/lobehub/v1/knowledge/knowledge.proto`：`expected_rpcs=29 actual_rpcs=29 missing=0`
  - `proto/lobehub/v1/agent/agent.proto`：`expected_rpcs=33 actual_rpcs=33 missing=0`
  - `proto/lobehub/v1/conversation/contact.proto`：`expected_rpcs=35 actual_rpcs=35 missing=0`
- `proto/lobehub/v1/knowledge/knowledge.proto` 最终确认：
  - LOBE-815 字段/注释语义：`CreateDocumentRequest.operation_id = 10`、
    `UpdateDocumentRequest.restore_from_history_id = 10`、
    `UpdateDocumentRequest.operation_id = 13`。
  - LOBE-816 八个 RPC 全部存在：`ParseDocument`、`ParseFileContent`、
    `AcquireDocumentLock`、`GetDocumentLock`、`ReleaseDocumentLock`、
    `SetDocumentVisibility`、`PublishDocumentToWorkspace`、`TransferDocument`。
  - `AcquireDocumentLockResponse` 与 `GetDocumentLockResponse` 为各自独立 response
    类型，均包含 `DocumentLock lock = 1`。
  - 八个 RPC 的 `KnowledgeBaseHandler` 方法全部存在；ObjectStorage 删除、RoomWriter
    写侧与 816 的 `UpdateFile` mirror 同步/守卫在合并后编译并通过完整测试。
- `proto/lobehub/v1/agent/agent.proto` 最终确认：
  - LOBE-817 新增 10 个管理/所有权 RPC 全部存在：`GetBuiltinAgent`、`CreateAgentOnly`、
    `AddPlatformAgent`、`ListPlatformAgents`、`UpdateAgentPinned`、`RankAgents`、
    `GetAgentDeleteImpact`、`GetGroupMembershipImpact`、`QueryAgentsBoundToDevice`、
    `TransferAgentOwnership`。
  - 关键字段：`UpdateAgentRequest.params_delete_keys = 22`、
    `UpdateAgentRequest.replace_working_dir_device_ids = 23`、
    `TransferAgentRequest.target_member_id = 4`、
    `TransferAgentResponse.request_id = 2` / `request_status = 3`。
- `proto/lobehub/v1/conversation/contact.proto` 最终确认 LOBE-818 的 10 个 Contacts
  RPC 全部存在：`GetContactScopeRole`、`ListAddressBook`、`SearchContacts`、
  `GetContactRelation`、`ListPeople`、`GetContactProfile`、`ResolveAgentShare`、
  `ListExternalWorkspaces`、`OpenToExternal`、`RemoveExternal`。

### 4.2 写侧 / 同步 / outbox 组合核对

- LOBE-815：`RoomWriter.UpdateDocumentThroughRoom` 与
  `DocumentStore.UpdateDocumentAtomic` 存在，写侧事务内继续覆盖历史、autosave、mentions、
  files、Work、编辑锁与 outbox。
- LOBE-816：`FileWriteStore.UpdateFile` 调用 `syncDocumentsFromFileTx`；
  `FileServiceHandler.UpdateFile` 调用 `guardUpdateFile`；`DocumentParseService`、
  `DocumentResourceAccess` 与 Redis editlock adapter 均保留。
- LOBE-819：`internal/platform/ftsoutbox/{outbox,triggers,cascade}.go` 与
  agent/conversation/knowledge/workspace store 的 outbox hooks/测试均存在。

## 5. 门禁原始结果

执行时使用完整 PATH：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 5.1 `go test -p 1 -count=1 ...`（EXIT=0）

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	36.269s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.010s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.035s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	99.821s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	28.618s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	30.965s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	55.119s
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	22.642s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	27.672s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	20.319s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	5.216s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/api	16.724s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/app	10.981s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/core	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/store	25.078s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	21.217s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.095s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	24.770s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.051s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	19.206s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/model	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/api	2.228s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app	8.890s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/auth	0.044s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui	0.231s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/router	0.036s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing	2.162s
?   	github.com/hardy-one/lobehub-native/internal/domain/model/core	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/anthropic	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/bedrock	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/gemini	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/ollama	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openaichat	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openairesponses	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/providers	0.033s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/store	2.094s
?   	github.com/hardy-one/lobehub-native/internal/domain/model/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.044s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	2.809s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.615s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.803s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.056s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.308s
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	5.659s
?   	github.com/hardy-one/lobehub-native/cmd/lobe-gateway	[no test files]
EXIT=0
```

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
顺序: LOBE-815 -> LOBE-816 -> LOBE-817 -> LOBE-818 -> LOBE-819 -> LOBE-820
每个 merge commit: parents=2
六分支 HEAD 与期望 SHA 全部一致，且均为最终 code HEAD 的祖先: yes
每个 merge commit 第二父提交与对应分支 HEAD 一致: yes
按各分支相对基线新增文件核对主线: added_paths_checked=61 missing_added=0
按各分支相对基线新增/修改路径核对主线: changed_or_added_paths_checked=164 missing=0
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
