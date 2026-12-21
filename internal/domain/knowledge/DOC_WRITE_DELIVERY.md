> **历史快照**：本文记录 LOBE-815 交付当时的写侧闭环与装配状态；当前 knowledge 域 10/10 服务均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/knowledge/api/README.md` 为准；历史门禁证据与数字保持原样。

# LOBE-815 交付报告：L3 knowledge 文档写侧闭环（history/autosave/mention/files/Work 与并发守卫）

## 基线 / 分支 / 提交

- 基线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支 `refactor/native-backend`）
- 基线 HEAD：`2466f136fd2a4405d9f758618c5897960b7c7a5e`
- 工作 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-doc-write-z`
- 分支：`refactor/native-layer3-knowledge-doc-write-z`
- 实现提交：`ee5aed401ecd4fd2b9df8473dec4d0cbcbbf9c0e`
  （`✨ feat(knowledge): close RoomWriter write-side gaps (LOBE-815)`）
- 报告提交：本文档所在 docs 提交；最终 `git rev-parse HEAD` 与门禁结果见任务评论。
- 未 push；交付时 `git status --porcelain` 为空；未改动主线 worktree / Node 源码。

## 1. 交付范围与基线映射

| 交付项 | 基线位置 | 本分支实现 | 说明 |
| --- | --- | --- | --- |
| `UpdateDocument` 写侧闭环 | `apps/server/src/services/document/index.ts:710-910` `DocumentService.updateDocument` | `wiring/room_writer.go` + `store/document_update_atomic.go` | 单事务 `UpdateDocumentAtomic`：scoped `SELECT ... FOR UPDATE`、`expectedUpdatedAt` 校验、HTML editorData 丢弃/清理、accepted-view 比较、history 追加/合并、mention diff、edit lock、UTF-16 写额度、字段更新 + `updated_at`、files 同步、document/file FTS outbox |
| `document_history` 追加 / autosave / restore | `apps/server/src/services/document/history.ts:55-148`；`index.ts:845-880` | `store/document_history_write.go`（`createHistoryWith` 复用 `DocumentHistoryStore` 语义）+ `RoomWriter` | 以更新前 accepted `editorData` 写历史；默认 `saveSource=autosave`；10 分钟网格桶合并、`breakAutosaveWindow` 强制新行、`saveSource` 5 类各自 trim、`history` attribution（agent/editor/operation）透传；`history_appended=true` 时 `saved_at` 等于提交后 `updated_at`，否则 `nil`；历史 id 在 app 结果 `HistoryID`（不新增 RPC 字段） |
| `restore_from_history_id` / `save_source` 语义 | `routers/lambda/_schema/documentHistory.ts:40-70`；`types.ts`；OpenAPI `document.service.ts:454-467` | `api/document_write_handler.go` + `app` + `RoomWriter` | 与基线一致：`restore_from_history_id` 仅兼容透传，不在服务端反查历史；恢复 body 由 `content`/`editor_data` 提供并以 `save_source=restore` 记录；`writeSource` 固定 `user`，写额度不豁免 |
| mention diff 与 `MentionNotifier` 路径 | `apps/server/src/utils/documentMentions.ts` + `commentMentions.ts` + `writeFlow.ts:71-135`；`index.ts:765-772` | `core/document_write_diff.go`（`EditorDataEqual` / `DiffAddedMentionUserIDs`）、`RoomWriter`、`app.UpdateDocumentFromInput` | accepted view 上忽略 pending `add` diff、去重、排除已存在 mention；`added_mention_user_ids` 不再恒空；注入 `MentionNotifier` 时保留 actor 排除/去重、workspace 权限复核、`DocumentContentAccess` 复核与 `AfterResponse` 投递；默认 nil 与基线 OSS business slot 一致 |
| 文档写时 `files` 镜像/同步 | `index.ts:184-304`（create KB mirror file）+ `index.ts:882-887`（update name/parentId） | `store/document_create_mirror.go` + `wiring/document_writer.go` + `store/document_update_atomic.go` | KB 非 folder 文档创建时同事务建 `files` 镜像行 + `knowledge_base_files` link + files outbox 并回填 `documents.file_id`（folder 不建文件，metadata 补 `knowledgeBaseId`）；更新 title/parentId 且 `file_id` 非空时同事务同步 `files.name`/`parent_id`/`updated_at` 并写 files outbox；不做对象存储上传/`global_files` |
| Work 版本登记 / resource event hook | `routers/lambda/document.ts:71-100` `registerRunDocumentWork`；`packages/database/src/models/work/{document,writes}.ts`；`services/resourceEvents/index.ts` | `wiring/document_work.go`（`DocumentWorkRegistrar`）+ `wiring/resource_events.go` + `app` | `operation_id` 非空时登记 created/updated Work 版本：校验 owned/running `agent_operations`（排除 agent-share visitor topic）、解析 root operation、解析 scoped ordinary document、单事务 upsert `works` + 追加 `work_versions` + 更新 current 投影；错误 best-effort 吞掉。workspace 且 `Changed` 时调用 `ResourceEventPublisher` 发布 `doc.updated`（默认 no-op；可注入） |
| edit lock / `lockOwnerId` 守卫 | `apps/server/src/services/editLock/index.ts:254-274` `canWrite`；`index.ts:783-804` | `wiring/document_edit_lock.go`（`RedisDocumentEditLock` / `AllowAllDocumentEditLock`） | 协作文档（workspace 且 doc workspace 非空且 visibility != private）body 变化且 `origin != room-projection` 时校验 `editlock:document:<id>`；无 Redis/读取错误 fail-open；无锁时仅无 `ownerId` 允许；校验 holder userId/ownerId；冲突返回 `CONFLICT`（Connect `CodeAborted` `"Document is being edited by another user"`） |
| `expectedUpdatedAt` 并发守卫 | `index.ts:728-753`（`FOR UPDATE` + 毫秒比较） | `store/document_update_atomic.go` | 在校验锁定行后、事务内比较毫秒版本，消除旧写前读预检查 TOCTOU；不一致返回 `CONFLICT`（Connect `CodeAborted` `"Document has been updated by another session"`）；无字段且无 history 时保留当前 `updated_at`、`Changed=false` |
| 写额度检查 | `DocumentService.updateDocument:807-828` | `RoomWriter.buildUpdatePlan` 事务内 prepare | 旧 `charLimitRoomWriter` 已移除；存在性、edit lock、写额度与所有 side effect 在锁定行后的同一事务内完成，失败不写库 |
| API 映射 / 错误码 | `apps/server/src/routers/lambda/document.ts:481-505` | `api/document_write_handler.go`、`api/errors.go`、`api/knowledge_base_handler.go` | `operation_id` 透传 Work hook；`UpdateDocumentResponse` 保持原字段，`saved_at` 仅在 `history_appended=true` 时设置；冲突统一 `CodeAborted` 稳定消息；handler 支持 `WithKnowledgeBaseWriteOptions(...)` 注入 notifier/checker/registrar/publisher |

## 2. 测试覆盖

- `internal/domain/knowledge/core/document_write_diff_test.go`：accepted-view JSON 相等与 mention diff（pending add 忽略、去重、已存在不重复）。
- `internal/domain/knowledge/wiring/room_writer_history_mentions_integration_test.go`（真实 PG）：
  - history 追加/attribution、autosave 10 分钟桶合并（固定网格中点避免边界抖动）、`breakAutosaveWindow`、新桶、restore `save_source`、无变化 no-op；
  - history 插入触发器失败时整笔更新回滚（文档、updated_at、history 行均不变）；
  - mention diff 使用 accepted view，pending add 不计，重复 id 去重。
- `internal/domain/knowledge/wiring/room_writer_guards_files_integration_test.go`（真实 PG）：
  - 协作文档 edit lock 拒绝/元数据放行/private 文档跳过/`lockOwnerId` 透传；
  - `expectedUpdatedAt` 命中/过期冲突（行不变），双 goroutine 并发更新仅一胜一冲突；
  - backing `files` name/parentId 同步与 file outbox、detach NULL；
  - KB mirror file 创建（字段/visibility/metadata/outbox/`knowledge_base_files` link）与 folder 不建文件。
- `internal/domain/knowledge/wiring/document_work_integration_test.go`（真实 PG）：
  - running/owned 操作、root operation 解析、非 running/未知/visitor topic/跨 workspace no-op；
  - Work 版本字段（title/description 截断/identifier/tool/root/topic/agent）、重复登记复用 Work 并追加版本；
  - `NewDocumentWriteContext` 的 Work + resource-event hook（create/update/no-op；personal 不发布 workspace 事件）。
- `internal/domain/knowledge/api/document_write_side_pg_test.go`（真实 PG + ConnectRPC API）：
  - `UpdateDocument` history/autosave 合并/`break_autosave_window`/restore/manual `save_source` 与响应 `history_appended`/`saved_at`；
  - mention diff + 注入 notifier 的权限复核/去重/AfterResponse；private/非成员不通知；
  - KB mirror file 创建 + title/parent 同步 + metadata-only 不触碰 file + detach；
  - `operation_id` 的 Create/Update Work 版本登记与非 running/未知 no-op；
  - 双请求并发 `expectedUpdatedAt` 仅一胜、其余 `CodeAborted`；edit lock `CodeAborted`、元数据放行、private 跳过。
- 既有测试回归：更新了 `wiring`/`api` 中旧的 `saved_at == updated_at`、无 history、`file_id` 为空等断言；跨作用域/受限 KB/权限/删除/查询/解析等既有真实 PG 套件全部通过。
- 临时库：三个包的 `TestMain` 均使用 `lobe_native_knowledge_{api,store,wiring}_<pid>_<token>_main`，结束
  `DROP DATABASE ... WITH (FORCE)` 并校验前缀无残留；未创建/读取/删除 `lobechat_test_hl`。

## 3. 明确未实现 / 范围外缺口

1. **协同 room 投影/条件写/重试**：native 尚无 live collab room；`origin="room-projection"` 仅按基线跳过
   edit lock，仍走直写行，不投影 room，也不实现 room 冲突重试/`PageRoomStaleBaseError`。
2. **文档锁 RPC**：`acquireDocumentLock` / `getDocumentLock` / `releaseDocumentLock` 与 `lock.changed`
   事件未暴露；本任务只实现 Update 写路径的 `lockOwnerId` 校验与 Redis `canWrite` 语义。
3. **`dropPageRooms` / 回收站 purge RPC**：删除路径沿用 LOBE-799 的 files/对象级联，不 drop page room，
   也未接 knowledge TrashService purge。
4. **resource event 真实传输**：`ResourceEventPublisher` 默认 `NoopResourceEventPublisher`（无 Go realtime
   stream transport）；可注入 publisher（测试已验证 hook 调用）。`MentionNotifier` 默认 nil（可注入）。
5. **`restore_from_history_id`**：按基线仅作为入参兼容透传，不反查历史行；恢复由调用方提供 body 并用
   `save_source=restore` 标记。
6. 不实现 WebSocket/协同 room 服务、LLM/外部服务、S3 对象上传或前端。

## 4. 门禁命令原始输出

执行环境：完整 PATH
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH`

```text
=== go test -p 1 -count=1 ./internal/domain/knowledge/... ===
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	49.214s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.108s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	120.182s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	38.077s
GO_TEST_EXIT=0
=== go vet ./internal/domain/knowledge/... ===
GO_VET_EXIT=0
=== golangci-lint run ./internal/domain/knowledge/... ===
0 issues.
GOLANGCI_LINT_EXIT=0
=== go build ./... ===
GO_BUILD_EXIT=0
=== CGO_ENABLED=0 go build ./... ===
GO_BUILD_NOCGO_EXIT=0
=== make gen-check ===
cd proto && buf generate
sqlc generate
MAKE_GEN_CHECK_EXIT=0
=== git status --porcelain ===
=== git log -1 --oneline ===
ee5aed401ec ✨ feat(knowledge): close RoomWriter write-side gaps (LOBE-815)
```

## 5. 临时库与工作区检查

```text
=== knowledge temp DBs (must be empty) ===
=== lobechat_test_hl (must remain) ===
lobechat_test_hl
=== baseline ===
2466f136fd2a4405d9f758618c5897960b7c7a5e
=== implementation HEAD ===
ee5aed401ecd4fd2b9df8473dec4d0cbcbbf9c0e
=== worktree status ===
```

说明：查询时另有并发任务的 `lobe_native_conversation_store_140438_*` 正在运行（`store.test` 进程 140438
存活），未触碰；本任务 `lobe_native_knowledge_*` 前缀为空，`lobechat_test_hl` 保留。
