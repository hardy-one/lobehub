# LOBE-832 交付报告：L3 knowledge KB 契约细节收尾

## 1. 基线与提交

- 基线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 HEAD：`8b89827fbdcf760490088e4784c95f523623efca`
  （`📝 docs(integration): record Layer 3 batch 16 integration and gates (LOBE-828)`）
- 工作 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-kb-contract-ao`
- 分支：`refactor/native-layer3-knowledge-kb-contract-ao`
- 实现提交：`f035f6f6d11`
  （`✨ feat(knowledge): close KB contract error/quota/flag/event gaps (LOBE-832)`）
- 未 push；交付时最终 HEAD / 工作树清理结果见任务评论。工作树主目录
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 未改动。

## 2. 范围与基线映射

基线对照为只读 `/home/hardy/Workspace/LobeHub/lobehub`（LOBE-608 冻结 `5270b46b30a`）及
`docs/development/native-layer3-completion-audit.md`（LOBE-820）knowledge (a) 缺口、
`internal/domain/knowledge/api/README.md` §12.5。本任务未修改 proto，既有 RPC 保持向后兼容，
无生成物改动。

### 2.1 `GetKnowledgeTreeHealth` 缺失/不可见错误语义对齐基线

- 基线 `apps/server/src/routers/lambda/knowledge.ts`：`await assertKnowledgeBaseBrowsable(ctx, id)`
  然后 `knowledgeRepo.inspectDocumentTree(id)`；personal 模式在 `assertKnowledgeBaseBrowsable`
  直接返回，`inspectDocumentTree` 按 personal 文档 scope 查询（缺失/他人库为空树）。
- 实现 `knowledge_base_ops_handler.go` 移除预置的 scoped `FindByID + notFoundError`，
  仅保留 `assertKnowledgeBaseBrowsable` 后 `InspectDocumentTree`：
  - personal 模式：不查知识库行，缺失或他人库返回空树（`{cycle:[],orphan:[],unreachable:0}`）；
  - workspace 模式：缺失/软删/跨 workspace → `NotFound "Resource not found"`（`mapAppError`
    透传 `app.NewNotFoundError("Resource not found")`）；
  - 同 workspace 他人 private / 受限知识库（workspace-wide `use` 行）/ 非成员 →
    `PermissionDenied "You do not have permission to view this resource"`。
- 测试：`api/kb_contract_pg_test.go::TestKnowledgeBaseContractPGTreeHealthErrorSemantics`（真实 PG
  矩阵：personal 空树/跨用户、workspace 缺失/软删/跨 workspace、他人 private、受限、非成员、
  普通成员 public 可浏览且健康报告返回 cycle）；`api/kb_contract_handler_internal_test.go::
  TestKnowledgeBaseContractHandlerTreeHealthSkipsPrefixLookup`；既有
  `knowledge_base_ops_pg_test.go` 跨 workspace 断言更新为 `"Resource not found"`。

### 2.2 `CopyToWorkspace` 软删文档过滤语义（基线核对并显式固定）

- 基线 `packages/database/src/models/knowledgeBase.ts` `copyToWorkspace`（冻结基线
  `5270b46b30a`）的 `documentWhere` 只按 `knowledge_base_id` / `file_id IN fileLinks` 选择
  `documents`，**不筛 `is_deleted`**；插入副本不带软删列（副本为活跃行），保留
  `metadata.duplicatedFrom`。
- 实现 `store/knowledge_base_ops.go` 保持同一谓词，在 `CopyToWorkspace` 与
  `listKnowledgeBaseDocumentsForCopyTx` 明确注释该基线语义；`TransferTo` 同样搬运匹配到的
  软删行。
- 测试：`store/kb_contract_ops_test.go::TestKnowledgeBaseStoreCopyAndTransferSoftDeletedDocuments`；
  `api/kb_contract_pg_test.go::TestKnowledgeBaseContractPGCopySoftDeletedDocumentsBaselineParity`
  （真实 PG：软删文档 by KB id / file id 均复制为活跃副本，`duplicatedFrom`/文件链接正确，
  源软删行不变）。

### 2.3 目标 workspace 不存在映射 `NotFound`

- 新增 `store.ErrTargetWorkspaceNotFound = fmt.Errorf("%w: target workspace not found", ErrNotFound)`
  （同时满足 `errors.Is(..., ErrNotFound)`）。
- handler 在 `TransferKnowledgeBase` / `CopyKnowledgeBaseToWorkspace` 权限检查前经
  `wiring.KnowledgeBaseAccess.WorkspaceExists` 预检目标 workspace；store 事务内
  `ensureTargetWorkspaceExistsTx` 再校验（覆盖 direct store 调用），缺失时返回
  `ErrTargetWorkspaceNotFound` 且零写入。
- API `mapStoreError` 将 `ErrTargetWorkspaceNotFound` 映射 `NotFound "target workspace not found"`；
  目标存在但无权限仍保持 `PermissionDenied "No write access to target workspace"`。
- 测试：`api/kb_contract_pg_test.go::TestKnowledgeBaseContractPGTargetWorkspaceNotFound`；
  `store/kb_contract_ops_test.go::TestKnowledgeBaseStoreTargetWorkspaceNotFound`；
  `api/kb_contract_handler_internal_test.go::TestKnowledgeBaseContractHandlerMissingTargetWorkspaceError`；
  `wiring/knowledge_base_access.go` 新增 `WorkspaceExists` 覆盖真实 PG 路径。

### 2.4 存储配额可注入端口

- `app/ports.go` 新增 `FileTransferStorageCheckParams{AdditionalSize, TargetUserID,
  TargetWorkspaceID}`、`ErrStorageQuotaExceeded`、`FileTransferStorageChecker.CheckFileTransferStorage`。
- `KnowledgeBaseHandler` 新增 `storageQuota`（默认 nil=不检查）与
  `WithKnowledgeBaseStorageQuota`；`knowledge_base_contract.go::checkFileTransferStorageQuota`
  在 Transfer/Copy 目标权限校验之后、store 写之前用 `CountFileUsage` 作为 `AdditionalSize`
  调用端口。`ErrStorageQuotaExceeded` → Connect `ResourceExhausted "storage quota exceeded"`；
  `*app.Error` 保留原 kind/message；其他错误固定 `Internal`。
- 测试：`api/kb_contract_handler_internal_test.go::TestKnowledgeBaseContractHandlerStorageQuotaPort`
  （默认 nil 不调用 `CountFileUsage`；成功调用参数；拒绝不写 store；`*app.Error`/泛化错误映射）；
  `api/kb_contract_pg_test.go::TestKnowledgeBaseContractPGStorageQuotaPort`（真实 PG：拒绝零写入
  KB/权限行，参数 `AdditionalSize=1024`/目标用户/目标 workspace，放行后 Copy/Transfer 成功）。

### 2.5 AgentSpaces 特性开关 handler option

- `KnowledgeBaseHandler` 新增 `agentSpacesDisabled`（零值=开启，保持默认行为）与
  `WithKnowledgeBaseAgentSpacesEnabled(enabled bool)`；`GetAgentSpaces` 在请求校验后先判开关，
  关闭时直接返回空列表（不校验成员、不读 store，匹配基线 flag off 早返回）。
- 测试：`api/kb_contract_handler_internal_test.go::TestKnowledgeBaseContractHandlerAgentSpacesFlag`；
  `api/kb_contract_pg_test.go::TestKnowledgeBaseContractPGAgentSpacesFeatureFlag`（真实 PG：
  默认开启返回 space；关闭后 owner/member/非成员均返回空且不修改数据；开启时非成员仍
  `PermissionDenied`）。

### 2.6 知识库可见性审计/事件 hook

- 已有资源事件端口 `app.ResourceEventPublisher`（`ResourceEvent`），复用它而不再新增重复端口：
  `KnowledgeBaseHandler.resourceEvents` 默认 `wiring.NoopResourceEventPublisher{}`，通过
  `WithKnowledgeBaseResourceEventPublisher` 注入。
- `knowledge_base_contract.go::publishKnowledgeBaseVisibilityEvent` 在
  `SetKnowledgeBaseVisibility`、`PublishKnowledgeBaseToWorkspace`、带目标可见性的
  `TransferKnowledgeBase`，以及 workspace/目标 workspace 的 `CopyKnowledgeBaseToWorkspace`
  成功后 best-effort 发布事件：`Type="knowledgeBase.visibilityChanged"`，
  `ResourceType="knowledgeBase"`，`ResourceID` 为受影响知识库（Copy 为新 id），
  `ActorID` 调用者，`Data{action,previousVisibility,visibility,targetWorkspaceId?}`。
  发布错误按既有 `resourceEvents` 语义吞掉，不使写请求失败；默认 no-op 不改变基线行为。
- 测试：`api/kb_contract_handler_internal_test.go::TestKnowledgeBaseContractHandlerVisibilityEventHook`；
  `api/kb_contract_pg_test.go::TestKnowledgeBaseContractPGVisibilityEventHook`（真实 PG
  四类操作事件负载与 Copy 新资源 id）。
- 契约边界：基线 knowledgeBase router 不发布 resource event、也不写
  `workspace_audit_logs`；本任务未新增持久审计表写入（无基线/需求要求），注入的 publisher
  可同时实现审计落库/转发。

### 2.7 文档更新

- 新增 `internal/domain/knowledge/README.md`（域总览、分层目录、LOBE-832 摘要）。
- 更新 `internal/domain/knowledge/api/README.md` §12.1–§12.5、§20.4（文件职责、RPC 映射、
  PG 测试矩阵、已知差异状态与事件边界）。
- 更新 `internal/domain/knowledge/store/README.md` §14.1/§14.3/§14.4/§18.2（目标 workspace
  预检、软删复制/搬运显式语义、配额端口边界、测试名）。

## 3. 门禁原始输出

执行环境 PATH：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

（共享设备负载较高时所有命令以 `nice -n 10` 降载运行；`-p 1` 保持知识域测试串行。）

### 3.1 `go test -p 1 -count=1 ./internal/domain/knowledge/...`

```text
$ nice -n 10 go test -p 1 -count=1 ./internal/domain/knowledge/...
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	71.907s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.012s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	112.076s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	55.484s
TEST_EXIT=0
```

### 3.2 `go vet ./...`

```text
$ nice -n 10 go vet ./...
VET_EXIT=0
```

### 3.3 `golangci-lint run ./internal/domain/knowledge/...`

```text
$ nice -n 10 golangci-lint run ./internal/domain/knowledge/...
0 issues.
LINT_EXIT=0
```

### 3.4 `go build ./...` 与 `CGO_ENABLED=0 go build ./...`

```text
$ nice -n 10 go build ./...
BUILD_EXIT=0
$ CGO_ENABLED=0 nice -n 10 go build ./...
CGO_BUILD_EXIT=0
```

### 3.5 `make gen-check`

```text
$ nice -n 10 make gen-check
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
```

### 3.6 `buf lint` 与 `buf breaking`

```text
$ (cd proto && nice -n 10 buf lint && nice -n 10 buf breaking --against buf.baseline.bin)
BUF_EXIT=0
```

### 3.7 临时库与基线库检查

```text
$ docker exec lobe-postgres psql -U postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1;"
(无输出，LEFTOVER_COUNT=0)
$ docker exec lobe-postgres psql -U postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl' ORDER BY 1;"
lobechat_test_hl
```

未删除 `lobechat_test_hl`；本次 API/store 测试自建临时库均由各包 `TestMain` 全量迁移后
`DROP DATABASE ... WITH (FORCE)` 并校验无残留。

## 4. 未实现项 / 边界

- 真实 billing/配额子系统未实现：仅提供 `app.FileTransferStorageChecker` 端口与 handler
  option，默认 nil 不检查；装配 `cmd/lobe-core` 仍使用默认 nil，需要部署时显式注入实现并开启。
- 真实 runtime-config feature flag 服务未实现：`GetAgentSpaces` 仅提供默认开启的 handler
  option；`cmd/lobe-core` 装配未新增对应环境变量/配置开关。
- 资源事件仅复用既有 `app.ResourceEventPublisher` 端口，默认 `NoopResourceEventPublisher`；
  真实 Redis/WebSocket 传输未接；未新增 `workspace_audit_logs` 持久审计写入（基线无此行为），
  可由注入 publisher 实现。
- `CopyToWorkspace` 保留基线复制软删源文档为活跃副本的行为（未收紧过滤）；若未来产品要求
  排除软删行需作为显式行为变更并同步测试/文档。
- 不实现真实对象存储（S3 集群）、LLM/embedding 工作流、前端；未修改 proto，无生成物变更；
  `DocumentStore.TransferTo` 的目标 workspace 预检不在本次 KB 范围（仅 KB
  `TransferTo`/`CopyToWorkspace` 增加存在性校验）。
- 既有历史缺口（与 LOBE-820 审计一致）：storage 配额真实策略、runtime-config 服务、
  后台 repair/sweep worker、真实协同 room 等仍属后续装配/基础设施工件。
