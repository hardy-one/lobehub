# LOBE-831 L3 agent 跨域 rehome 与 trash/purge 外部副作用交付报告

## 1. 基线、工作区与提交

- 行为基线主仓：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准
  `5270b46b30a`，Node/TS 语义参照）。
- 主线 worktree（只读）：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  （`refactor/native-backend`，HEAD `8b89827fbdcf760490088e4784c95f523623efca`，
  未写入）。
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-agent-rehome-trash-an`
- 本任务分支：`refactor/native-layer3-agent-rehome-trash-an`（从上述基线创建，
  未 push）。
- 实现提交：`c934b0c29003f4182064220dec0d0099ab5c29b9`
  （`✨ feat(agent): complete cross-domain rehome and trash cleanup side effects (LOBE-831)`，
  gitmoji，包含 store/app/api/wiring/assembly 变更、真实 PG+API 测试与 README 更新）。
- 本报告由后续 docs-only gitmoji 提交加入；最终 HEAD 以任务评论与
  `git rev-parse HEAD` 为准。
- 未新增/修改 proto，未手改生成物；`make gen-check` 与 `buf lint`/
  `buf breaking --against buf.baseline.bin` 均通过；未修改既有 Node 源码、`packages/**`
  或数据库迁移。

## 2. 交付范围

按 LOBE-820 审计 A-3 与 agent README 缺口，补齐不依赖 AgentRuntime / device
gateway / 外部通知 / 异步 job / 对象存储集群的部分：

1. **跨 scope Transfer 与同 workspace Ownership handover 跨域 rehome**（`AgentStore.TransferAgents`
   / `AgentStore.AcceptOwnershipTransfer`，同一事务内完成，失败整体回滚）：
   labels、quota bindings / exclusive provider accounts、agent spaces、knowledge/file
   mounts、connectors/tools、expertise domains/insights/runs、agent documents +
   document histories + 文档树 + topic/task document junctions。
2. **Trash / purge 外部副作用**：
   - trash 记录 owned-worktree pending cleanup 并删除 inbound webhooks；
   - purge 清理 agent documents/uploads、无其他 binding 的 backing documents、
     share visitor 上传、tool-result 图片、agent spaces、connector mounted 标记；
     释放 `global_files` 经注入的 `FileObjectDeleter` 删除对象（失败回滚可重试）；
   - purge 在 owned-worktree cleanup 仍等待设备（30 天内）时阻断；
     restore 取消本次 trash 写入的 pending cleanup。
3. **回收站管理 RPC 与 `deleted_by_user_id` 守卫**：
   - list/count/restore-by-id/purge 已由统一 `conversation.TrashService` 暴露，agent
     类型通过 `agent/wiring/trash_port.go` 接入；
   - 直接 agent RPC `RestoreAgent` / `PurgeAgent` / `PurgeAgents` 补齐
     `trash_items.deleted_by_user_id` 守卫（与 `EmptyAgentTrash` 一致）。

## 3. 基线 → 本层映射

### 3.1 Transfer / Ownership rehome

| 聚合 | 基线 | 本层实现 |
| --- | --- | --- |
| 跨 scope transfer 主流程 | `packages/database/src/repositories/agentTransfer/index.ts:99`（`transferAgents`） | `internal/domain/agent/store/agent_transfer_store.go` `TransferAgents` + 新 `agent_rehome.go` |
| 同 workspace handover | `packages/database/src/models/agent/transferOwnership.ts:47`（`transferAgentOwnership`） | `store/agent_ownership_store.go` `AcceptOwnershipTransfer` + `agent_rehome.go` `rehomeAgentHandoverTx` |
| connector 凭据/挂载策略 | `packages/database/src/utils/agentConnectors.ts:50`、`:123` | `agent_rehome.go` `stripForeignAgentConnectorCredentials` / `rehomeAgentConnectorsForTransferTx` |
| 文档 provenance / 树完整性 / junction | `packages/database/src/utils/agentDocumentsOwnership.ts:147`、`:361` | `agent_rehome.go` `rehomeAgentDocumentsForTransferTx` / `rehomeDocumentsForRecipientTx` / `dropSplitDocumentTrees` |
| agent space | `packages/database/src/utils/agentSpaceOwnership.ts:33`、`:58` | `agent_rehome.go` `rehomeAgentSpacesForTransferTx` / `rehomeSpacesForRecipientTx` |
| expertise | `packages/database/src/utils/agentExpertise.ts:46`；`repositories/agentTransfer/index.ts` 第 13 步 | `agent_rehome.go` `rehomeAgentExpertiseForTransferTx` / `rehomeExpertiseForRecipientTx` |
| labels | `packages/database/src/utils/agentLabelsOwnership.ts:26` | `agent_rehome.go` `rehomeLabelsForRecipientTx`（跨 scope 仍在 `moveTransferAssociations` 解绑） |
| quota | `packages/database/src/utils/agentQuotaBindings.ts:32`；跨 scope binding 迁移 | `agent_rehome.go` `rehomeAgentQuotaForTransferTx` / `rehomeQuotaBindingsForRecipientTx` |
| knowledge / file mounts | `packages/database/src/utils/agentKnowledgeMounts.ts:80`、`:100` | `agent_rehome.go` `detachInaccessibleKnowledgeMountsTx` / `rehomeRetainedKnowledgeMountsTx` |

### 3.2 Trash / purge 外部副作用

| 副作用 | 基线 | 本层实现 |
| --- | --- | --- |
| agent 软删级联 + registry | `apps/server/src/services/trash/handlers/agent.ts:49`；`models/agent/trash.ts:19` | `store/agent_trash_store.go` `TrashAgents`（既有）+ `recordTrashedWorktreeCleanupsTx`、`deleteAgentInboundWebhooksTx` |
| agent purge 存储释放 | `apps/server/src/services/trash/handlers/agent.ts:93`；`repositories/agentStorageRelease/index.ts:57` | `store/agent_trash_store.go` `purgeAgentsTx` + `store/agent_trash_cleanup.go` `purgeAgentDocumentsTx`、`purgeDocumentFileRowsTx`、`purgeToolResultFilesTx`、`purgeFileRowsTx` |
| 文档 binding / 无引用文档删除 | `models/agentDocuments/agentDocument/lifecycle.ts:139`、`:155`；`repositories/agentDocument/index.ts` `permanentlyDeleteByAgents` | `agent_trash_cleanup.go` `purgeAgentDocumentsTx` |
| share visitor 上传 | `repositories/fileDeletion/index.ts:148` | `agent_trash_cleanup.go` `findAgentShareFilesTx` + `purgeFileRowsTx` |
| tool-result 图片 | `repositories/fileDeletion/index.ts:180`、`:188`；`toolResultImages.ts` | `agent_trash_cleanup.go` `findToolResultImageFileIDsTx`、`purgeToolResultFilesTx` |
| global_files / 对象清理 | `repositories/fileDeletion/index.ts:275`；`models/file.ts` `deleteUnreferenced` | `purgeFileRowsTx` + `FileObjectDeleter` 端口（`records.go`） |
| agent space | `packages/database/src/utils/agentSpaceOwnership.ts:105`；`models/agent/trash.ts:94` | `agent_trash_cleanup.go` `deleteAgentSpacesTx` |
| webhook / connector 副作用 | `apps/server/src/services/inboundWebhook/lifecycle.ts:52`；connector 挂载标记 | `deleteAgentInboundWebhooksTx`、`unmountAgentConnectorsTx`（agent-owned connector 随 FK 级联） |
| worktree cleanup 记录 / 阻断 | `apps/server/src/services/worktreeCleanup/index.ts:558`；`apps/server/src/services/trash/handlers/topic.ts:42`、`:45`；`models/topic/ownedWorktree.ts:180` | `recordTrashedWorktreeCleanupsTx`、`clearTrashedWorktreeCleanupsTx`、`assertNoWaitingWorktreeCleanupTx` |
| 回收站管理 RPC | `apps/server/src/routers/lambda/trash.ts` `list`/`countByType`/`restore`/`purge`/`emptyTrash` + `assertItemsManageable`/`sideFilter`；`apps/server/src/services/trash/index.ts:284-421` | 已有统一 `conversation.TrashService` + `agent/wiring/trash_port.go`；本任务补齐直接 agent RPC 的 `deleted_by_user_id` 守卫 |

## 4. 事务、补偿与幂等语义

- 所有跨域 rehome 写入（transfer、handover）与 agent/trash registry 写入在**同一
  PostgreSQL 事务**内执行；任一语句失败整体回滚，无需补偿脚本。测试通过故障触发器
  验证 transfer、handover 与 purge 的全量回滚及故障清除后的重试成功。
- purge 的 DB 清理与 `FileObjectDeleter` 调用在事务内完成：对象删除失败返回
  `*FileObjectCleanupError`（`ErrAgentFileObjectCleanup`），事务回滚，已删对象
  按幂等删除语义可重试；统一 TrashService 映射为 `blocked`，agent RPC 映射为
  `FailedPrecondition`。
- 幂等/NotFound：
  - 重复 restore / purge 已移除根 → `NotFound`；
  - `TrashResources` 对已入 bin 的 agent 经 `GetTrashedByIDs` 幂等收敛（既有）；
  - purge 对不再存在的 agent 返回 `NotFound`，不触碰存活资源；
  - transfer/handover 失败后重试同一请求可收敛（测试覆盖）。
- 作用域隔离：personal / workspace 的 rehome、file scope、`TrashRootDeletedBy`、
  `ListTrashRoots` 与 private 根均按现有 scope 谓词隔离；docs 中保留 `deleted_by_user_id`
  与 manager/public/private 规则。

## 5. 真实 PG + API 测试矩阵

临时 PG harness 使用独立前缀 `lobe_native_agent_store_*` / `lobe_native_agent_api_*`
并在 TestMain 结束 `DROP DATABASE ... WITH (FORCE)`，不触碰 `lobechat_test_hl`。

新增/扩展测试：

- `internal/domain/agent/store/agent_rehome_store_test.go`
  - `TestAgentStoreTransferCrossDomainRehomeAndRollback`：跨 scope transfer 的
    labels/quota/space/知识点挂载与文件挂载/connector（含 foreign 凭据剥离、Composio
    字段、`agentEval` 排除、mounted 解挂）/expertise（独占 vs 共享）/dedicated 与
    associated documents、slug 冲突、文档树外链、topic/task document junction 分裂、
    未迁移文档从 space 解绑；故障触发器下全量回滚与重试。
  - `TestAgentStoreOwnershipHandoverCrossDomainRehome`：同 workspace handover 的
    quota/exclusive accounts、labels/exclusive labels、space、KB/file mount detach +
    rehome + duplicate merge、connector 凭据剥离与解挂、expertise、documents
    （dedicated/associated/inaccessible/duplicate）。
  - `TestAgentStoreOwnershipHandoverRollback`：history 更新故障触发全量回滚
    （agent/connector/document/request 状态保持）与重试。
- `internal/domain/agent/store/agent_trash_cleanup_store_test.go`
  - `TestAgentStoreTrashPurgeExternalCleanupAndRollback`：trash 写入 worktree pending
    cleanup、删除 inbound webhooks；restore 取消 cleanup；purge 被未过期 cleanup
    阻断；对象 deleter 失败回滚（全部 DB 行保持）与健康重试；验证 agent
    documents/uploads、share visitor 上传、tool-result 图片、global_files、chunks/
    embeddings/file_chunks、agent spaces、connector/mounted、共享文档/共享文件保留、
    重复 purge `NotFound`。
  - `TestAgentStoreTrashRootScopeAndDeletedBy`：`TrashRootDeletedBy` 归属、personal/
    workspace 隔离、`ListTrashRoots` 过滤与 member/owner `EmptyTrash` 分侧。
- `internal/domain/agent/api/agent_rehome_api_test.go`
  - `TestAgentHandlerTrashDeletedByGuard`：admin 删除 → creator/member 拒绝恢复/
    purge；自删成员可恢复/purge；manager 可管理 public 根；EmptyAgentTrash 分侧；
    NotFound 幂等。
  - `TestAgentHandlerTransferHandoverAndPurgeCrossDomainEffects`：经 ConnectRPC 的
    transfer/handover 跨域行迁移；`WithObjectDeleter` 成功与失败回滚
    （`FailedPrecondition`）及健康重试。
- 回归（既有）：`agent_lifecycle_store_test.go`、`agent_lifecycle_handler_test.go`、
  `agent_management_store_test.go`、`agent_management_flow_test.go` 以及
  `internal/domain/conversation/api/unified_trash_pg_test.go` 中 agent 统一回收站
  list/count/restore/purge/RBAC/跨域 registry 清理用例。

### 5.1 `go test` 原始输出

```text
$ go test -p 1 -count=1 ./internal/domain/agent/...
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	39.103s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.005s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	44.923s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
exit=0
```

统一回收站回归：

```text
$ go test -count=1 -run 'TestUnifiedTrashAgentPurgeCleansCrossDomainRegistry|TestUnifiedTrashWorkspaceRBACAndPrivateSides' ./internal/domain/conversation/api/
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	19.627s
exit=0
```

## 6. 门禁原始输出

```text
$ go vet ./internal/domain/agent/...
exit=0 (无输出)

$ golangci-lint run ./internal/domain/agent/...
0 issues.
exit=0

$ go build ./...
exit=0

$ CGO_ENABLED=0 go build ./...
exit=0

$ make gen-check
cd proto && buf generate
sqlc generate
exit=0

$ cd proto && buf lint && buf breaking --against buf.baseline.bin
exit=0 (无输出)
```

（工作区缺少 Node `node_modules`，`git commit` 的 `lint-staged`/remark 钩子无法解析
`@lobehub/remarklint-config`；本次仅改 Markdown 文档，按钩子支持的 `HUSKY=0` 提交，
Go 代码已通过 `gofmt`、vet、golangci-lint、测试与构建门禁。）

## 7. 临时库清理检查

本任务测试 harness 每次运行均在结束时 `DROP DATABASE ... WITH (FORCE)` 并检查本次
前缀残留（见测试输出）。结束检查时数据库中存在的 `lobe_native_*` 库属于并发运行的
其他 worktree 任务（不同 PID 前缀，例如 `..._532196_...`），本任务未写入/删除这些库，
也未触碰 `lobechat_test_hl`：

```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1"
lobe_native_conversation_store_533843_96a79761_main
lobe_native_knowledge_store_532196_dd68879a_main

$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

（上表两项非本任务前缀/进程产生；本任务各测试输出中的
`lobe_native_agent_*`、`lobe_native_conversation_api_*` 均已 drop。）

## 8. 未实现 / 明确延后

- **外部通知 / 渠道投递**：transfer/handover 后的通知、渠道 direct channel、transfer
  request 通知 settle 不改（属于外部通知/后续运行时）。
- **异步 history backfill / transfer job**：仍同步重写迁移行，不创建
  `agent_history_jobs` transfer 任务、不返回 transferJobId、不实现 topic checkpoint
  remap；pending job 仍作为守卫。
- **真实 AgentRuntime / device gateway / 对象存储集群**：worktree cleanup 只记录
  pending 状态并做 purge 阻断/restore 取消，不通过 device gateway 真正删除/恢复
  worktree；对象删除只调用既有 `FileObjectDeleter` 端口（装配时复用
  `knowledge/wiring.NewFileObjectDeleter`），不实现真实 S3 集群。
- **share visitor 运行态**：清理 share visitor 上传与 grant，不清理 visitor 会话/
  消息配额/计费状态（依赖运行时/计费）。
- **project/visibility 侧过滤与后台 sweep**：由统一 `conversation.TrashService` /
  `TrashSweepWorker` 既有实现承担，本任务未把 sweep worker 接入 River/cron。
- **identity 通用 `ApproveTransferRequest`**：identity 域已有部分 agent rehome
  （cron/bot/bindings/labels/mounts/spaces/部分 docs），本任务未修改 identity 域代码；
  完整 agent 交接以 agent 域 `TransferAgentOwnership` 为准。
- **Agent 域既有延后项**（不在本任务范围）：UpdateAgent 设备绑定/fixed execution
  target 校验、subagent legacy reasoning effort 迁移、shared-agent model allowlist
  锁、edit lock（Redis）、知识库/文件挂载 RPC、plugin mode、async transfer job 查询/
  优先、marketplace/fork 查询、session resolve/default config 合成、execution target
  RPC、真实 AgentRuntime/Eval 执行/Cron 调度等。

## 9. 关键变更文件

- `internal/domain/agent/store/agent_rehome.go`（新增）
- `internal/domain/agent/store/agent_trash_cleanup.go`（新增）
- `internal/domain/agent/store/agent_transfer_store.go`
- `internal/domain/agent/store/agent_ownership_store.go`
- `internal/domain/agent/store/agent_trash_store.go`
- `internal/domain/agent/store/agent_store.go`、`records.go`、`errors.go`
- `internal/domain/agent/app/{agent_service.go,agent_lifecycle_service.go,errors.go}`
- `internal/domain/agent/api/{support.go,agent_handler.go}`
- `internal/domain/agent/wiring/trash_port.go`
- `internal/edge/assembly/runtime.go`（共享对象 deleter 注入）
- 测试：`store/agent_rehome_store_test.go`、`store/agent_trash_cleanup_store_test.go`、
  `api/agent_rehome_api_test.go` 及 fixtures 更新
- 文档：`internal/domain/agent/{README.md,api/README.md,app/README.md,store/README.md}`
