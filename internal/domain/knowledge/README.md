# knowledge — KnowledgeBase / Document / File / Upload / Memory / Expertise（Layer 3 knowledge 域）

本目录是 native 后端的 `knowledge` 限界上下文，按分层组织：

| 目录/文件 | 职责 | 说明 |
| --- | --- | --- |
| `ports.go` | 跨域端口包注释 | 其它域只能 import 本包 top-level，不得直接 import 子目录 |
| `core/` | 纯规则（无 I/O） | 文档编辑数据/diff、父子校验、写入额度、附件/内联图片规则、Chunk 解析规则；详见 `core/README.md` |
| `app/` | 应用编排与端口 | Document 写入/删除编排、Chunk/Embedding 编排、User Memory/Expertise/Search 服务与全部跨域端口；详见 `app/README.md` |
| `store/` | 真实 PostgreSQL 持久化 | KnowledgeBase / Document / DocumentHistory / File / Upload / Chunk / Embedding / AsyncTask / Memory / Expertise / Trash store；详见 `store/README.md` |
| `wiring/` | 生产适配器装配 | 把 app 端口接到真实 PG / Redis / S3 / Worker / FTS / 权限适配器；详见 `wiring/README.md` |
| `api/` | ConnectRPC 协议适配 | `KnowledgeService`、`KnowledgeBaseOpsService`、`FileService`、`UploadService`、`UserMemoryService`、`ExpertiseService`、`DocumentSocial` 等 handler；详见 `api/README.md` |

基线：只读基线 checkout `/home/hardy/Workspace/LobeHub/lobehub`（LOBE-608 冻结
`5270b46b30a`）；主线 `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
`refactor/native-backend`。各交付任务报告位于本目录
`*_DELIVERY.md` 与 `docs/development/native-layer3-knowledge-*.md`。

## 交付批次索引

- api `README.md` 汇总 KnowledgeBase/Document RPC（§2）、错误码（§4）、测试（§5）、
  KnowledgeBaseOpsService（§12）、上传入库（§13）、删除清理（§19）、解析/锁/可见性/
  transfer（§20）等。
- store `README.md` 汇总各存储模型与基线 file:line 映射、PG 测试矩阵与已知差异。
- 交付报告：`KB_OPS_B_DELIVERY.md`（LOBE-770）、`DOC_WRITE_DELIVERY.md`（LOBE-815）、
  `DOC_RPC_AA_DELIVERY.md`（LOBE-816）、`KB_CONTRACT_AO_DELIVERY.md`（LOBE-832）等；
  FTS/Embedding/Ingest/Search/Expertise 见对应 `*_DELIVERY.md`。

## LOBE-832 契约细节收尾摘要

- `GetKnowledgeTreeHealth` 对齐基线错误语义：personal 不查 KB 行（缺失/他人库空树），
  workspace 缺失/软删/跨 workspace → `NotFound "Resource not found"`，同 workspace
  他人 private/受限/非成员 → `PermissionDenied "You do not have permission to view this resource"`。
- `CopyToWorkspace` 显式保留基线不筛 `is_deleted` 的文档选择语义（软删源文档复制为活跃副本）；
  `TransferTo` 同样搬运软删行。
- `TransferTo` / `CopyToWorkspace` 目标 workspace 不存在 → `store.ErrTargetWorkspaceNotFound`
  （wraps `ErrNotFound`）→ Connect `NotFound "target workspace not found"`，拒绝路径零写入。
- 存储配额：`app.FileTransferStorageChecker` 可注入端口 + `WithKnowledgeBaseStorageQuota`，
  默认 nil 不检查；Transfer/Copy 写前用 `CountFileUsage` 调用，`ErrStorageQuotaExceeded`
  映射 `ResourceExhausted`。
- AgentSpaces 特性开关：`WithKnowledgeBaseAgentSpacesEnabled`（默认开启）；关闭时在校验/store
  前返回空列表。
- 知识库可见性事件 hook：复用 `app.ResourceEventPublisher`
  （`WithKnowledgeBaseResourceEventPublisher`，默认 no-op），在 SetVisibility / Publish /
  带目标可见性的 Transfer / Copy 成功后 best-effort 发布 `knowledgeBase.visibilityChanged`。

完整基线、映射、门禁输出与未实现项见 `KB_CONTRACT_AO_DELIVERY.md`。
