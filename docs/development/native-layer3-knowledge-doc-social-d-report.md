> **历史快照**：本文记录 LOBE-769 交付当时的实现与装配状态；当前 knowledge 域 10/10 服务均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/knowledge/api/README.md` 为准；历史门禁证据与数字保持原样。

# L3 knowledge 文档协作与共享 D 交付报告（LOBE-769）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支 `refactor/native-backend`） |
| 启动前基线 SHA（已核验，worktree clean） | `d523dfe9798a0b5a797371e51f097ccce78cbcbf`（`d523dfe9798`） |
| 只读语义参照 | `/home/hardy/Workspace/LobeHub/lobehub`（`next`，冻结 `5270b46b30a`） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-doc-social-d` |
| 本任务分支 | `refactor/native-layer3-knowledge-doc-social-d`（从上述基线创建） |
| 实现提交 SHA | `46709599e06f498270ff363d12d058bbc341c193`（`46709599e06`） |
| 实现提交主题 | `✨ feat(knowledge): add document comments, likes, shares and file shares (LOBE-769)` |
| 报告提交 | 本报告作为后续 `📝 docs(knowledge)` 提交；不 push |

主线 worktree 与只读基线均未写入；本分支未 push。实现提交包含 41 个文件（proto、Go/TS/Rust
生成物、core/app/store/api 与测试、store/api/app README 更新）。

核验命令原始输出：

```text
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite rev-parse HEAD
d523dfe9798a0b5a797371e51f097ccce78cbcbf
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite branch --show-current
refactor/native-backend
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite status --short
（无输出）
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-knowledge-doc-social-d status --short --branch
## refactor/native-layer3-knowledge-doc-social-d
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-knowledge-doc-social-d log -2 --oneline
46709599e06 ✨ feat(knowledge): add document comments, likes, shares and file shares (LOBE-769)
d523dfe9798 🔀 merge(conversation): integrate Layer 3 conversation TrashService E (LOBE-764)
```

## 2. 交付范围

- **独立 proto 契约**：新增 `proto/lobehub/v1/knowledge/document_social.proto`（不改既有
  `knowledge.proto` / `file.proto` / `upload.proto`），定义 `DocumentCommentService`（8 RPC）、
  `DocumentLikeService`（3 RPC）、`DocumentShareService`（5 RPC）、`FileShareService`（5 RPC）
  及请求/响应/enum；重新生成并提交 Go (`gen/go`)、TS (`gen/ts`)、Rust (`gen/rust`) 生成物。
- **core 规则**：`core/document_social.go` 实现 comment id/content（JS trim、UTF-16 长度、
  editorData 128KiB）/selection anchor（start/end/quote/prefix/suffix/UTF-16）/
  attachment 完整性（uploaded file/image -> completed）/member mention 提取（忽略 agent 与畸形节点）、
  share visibility/permission 校验与 `created_at + TTL` 过期纯函数。
- **store**：
  - `DocumentCommentStore`：`document_comments` + `document_comment_mentions`，文档/父评论/workspace
    隔离，幂等 `(document_id, author_user_id, client_id)`，回复继承 root anchor 且忽略自带 anchor，
    mention 过滤 active workspace member（排除 actor）与 Update diff，live/tombstone 删除与 parent 清理，
    keyset 分页 threads/replies（默认 20/50、上限 50），anchors 与 live summary。
  - `DocumentLikeStore`：`document_likes` 文档行锁下幂等 like/unlike、并发唯一、post-write summary
    （total/liked/likers ≤200，仅安全资料字段）、workspace 隔离、级联。
  - `DocumentShareStore`：`document_shares` 创建/重复/冲突/读取/更新（visibility/permission）/撤销、
    personal↔workspace 作用域、公共解析（owner 或 link、非 owner 计数）、TTL 过期、级联。
  - `FileShareStore`：`file_shares` CSPRNG 22 字符 base64url token、创建/重复/冲突/读取/更新
    （visibility/config/metadata）/撤销、personal↔workspace 作用域、公共解析（owner 或 link、
    非 owner 计数）、TTL 过期、级联；公共投影不含 token/owner id/URL/config/metadata。
- **app**：`DocumentCommentService`、`DocumentLikeService`、`DocumentShareService`、
  `FileShareService` 及端口，负责输入规范化、body/anchor 校验、mention 过滤、分页参数与 share 默认值。
- **api**：4 个 ConnectRPC handler、映射、`SocialOption`（`WithSocialClock` / `WithSocialShareTTL`）、
  actor/workspace 注入、comment 权限码（`document_comment:*:all|owner`）与文档 view/ordinary
  provenance 守卫、公共分享端点可选 actor、错误脱敏与 social 错误映射。
- **测试**：真实 PG17 临时库 store/API 测试 + core/app 单测 + auth/validation 无 DB 矩阵。
- **文档**：更新 `internal/domain/knowledge/{store,api,app}/README.md` 并新增本报告。

## 3. Schema 与基线语义映射

冻结 schema（`db/schema.sql`）：

| 表 | 列/约束要点 | 基线参照 |
| --- | --- | --- |
| `public.document_comments` | `id uuid`、`document_id`、`parent_comment_id`、`reply_to_comment_id`、`author_user_id`、`workspace_id NOT NULL`、`content`、`editor_data jsonb`、`client_id`、`selection_anchor jsonb`、`deleted_at`、timestamps、`(document_id, author_user_id, client_id)` 唯一、`reply_has_no_anchor` CHECK、FK 级联 | `packages/database/src/models/documentComment.ts`、`schemas/documentComment.ts`、`apps/server/src/routers/lambda/documentComment.ts` |
| `public.document_comment_mentions` | `comment_id`、`mentioned_user_id`、`workspace_id`、`(comment_id, mentioned_user_id)` 唯一、comment FK `ON DELETE CASCADE` | 同上 + `apps/server/src/utils/commentMentions.ts` |
| `public.document_likes` | `document_id`、`user_id`、`workspace_id NOT NULL`、`(document_id, user_id)` 唯一、级联 FK | `models/documentLike.ts`、`apps/server/src/routers/lambda/documentLike.ts` |
| `public.document_shares` | `document_id` 唯一、`user_id`、`workspace_id`、`visibility`（private / link）、`permission`（read / comment / edit）、`page_view_count`、`accessed_at`、timestamps | `models/documentShare.ts`、`packages/business-server/src/lambda-routers/pageShare.ts` |
| `public.file_shares` | `id text` token、`file_id` 唯一、`user_id`、`workspace_id`、`page_view_count`、`config jsonb`、`metadata jsonb`、`visibility`（private / link）、timestamps | `models/fileShare.ts`、`packages/business-server/src/lambda-routers/fileShare.ts`、`schemas/fileShare.ts` |

关键语义：workspace 内 share 所有权按基线 `buildWorkspaceWhere` 匹配 `workspace_id`（成员共享管理），
personal 匹配 `user_id + workspace_id IS NULL`；文件 share `user_id` 保持文件创建者；评论/点赞强制
workspace scope；公共解析要求资源 live 且排除 `agentShare` provenance；评论 tombstone 保留 anchor 与
reply 计数，最后一个回复删除时清理已 tombstone 的 parent。

## 4. RPC 契约与错误语义

- `DocumentCommentService`：`Create`、`Get`、`Update`、`Delete`、`ListAnchors`、`ListReplies`、
  `ListThreads`、`Summary`（对应基线 `documentComment` 8 procedures）。
- `DocumentLikeService`：`Like`、`Unlike`、`Summary`（对应基线 `documentLike` 3 procedures）。
- `DocumentShareService`：`CreateDocumentShare`、`GetDocumentShare`、`UpdateDocumentShare`、
  `DeleteDocumentShare`、`GetSharedDocument`（管理面 + 公共投影，对应基线 `DocumentShareModel`）。
- `FileShareService`：`CreateFileShare`、`GetShareSettings`、`UpdateShareSettings`、
  `DeleteFileShare`、`GetSharedFile`（覆盖基线 `fileShare` 3 procedures + 创建/撤销生命周期）。
- 所有请求不带 user/workspace id；身份来自 `kernel.ActorContext`。Comment/Like 缺/空 workspace →
  `InvalidArgument`；view `Denied` → `PermissionDenied`；`None`/缺失/软删/跨 workspace/agentShare →
  `NotFound`。公共分享 RPC 不要求认证，匿名/缺失 actor 以 `accessUserID=""` 解析。
- 错误固定安全文案：comment/parent/share 缺失 `NotFound`；私有 share `PermissionDenied
  "document/file share is private"`；冲突 `AlreadyExists`；过期 `FailedPrecondition "share has expired"`；
  未知/SQL/凭据折叠为 `Internal "internal error"`，不转发 SQL、绑定值、share token 或 config。

### 4.1 已知差异与缺口

1. **TTL 过期**：冻结 schema 无 expiry 列，过期由 handler/store 配置 `WithSocialShareTTL`（默认 0=不过期）
   按 `created_at + TTL` 派生；`GetSharedDocument` / `GetSharedFile` 过期返回 `FailedPrecondition`，
   管理读返回 `expired=true` 与 `expires_at`，可删除重建恢复。非逐 share 持久化过期。
2. **公共投影脱敏**：`SharedFile` 不返回 token(share id)、owner id、存储 URL、config/metadata；
   `SharedDocument` 不返回 share 行 id、workspace id、owner id。owner 管理面（`GetShareSettings` /
   `GetDocumentShare`）返回完整 share 设置（含 token/config/metadata）。
3. **schema/模型差异**：创建 share 时若 `ON CONFLICT` 已有行不在 caller ownership 内，store 返回冲突
   sentinel（基线 model 可能返回 null）；ts 游标使用 `RFC3339Nano|uuid` 而非 PG 时间戳文本；评论
   mention 仅从 editorData member 节点提取，不解析 markdown fallback。
4. **不在范围**：公开分享 HTTP 路由/edge 中间件、`cmd/lobe-core` 装配、通知投递（评论/点赞/share
   通知与活动流）、实时协作/编辑锁、评论审核恢复、share 自定义 slug/token 轮换、文件内容预览/下载
   签名/S3 对象访问、配额/限流、后台 sweeper。

## 5. 真实 PG 测试矩阵

- `store` 包临时库名 `lobe_native_knowledge_store_<pid>_<token>_main`（PostgreSQL 17.11）：
  - `document_comment_store_test.go`：创建/幂等/mention 过滤与 diff/回复与 replyTo/跨 document 父错误/
    threads 分页与 anchored 过滤/replies 分页与 total/anchors/summary/tombstone 与 parent 清理/
    overrideAuthorScope/文档硬删级联。
  - `document_like_store_test.go`：初始 summary、like/unlike 幂等、likers 顺序与资料、计数、并发 like 唯一、
    workspace 隔离、trashed/agentShare/缺失错误、文档删除级联。
  - `document_share_store_test.go`：create/duplicate/conflict、个人↔workspace 隔离、可见性/权限校验、
    公共 owner/non-owner 视图与 page_view_count、过期（TTL 0 与 1h）、更新、删除/重建、硬删级联。
  - `file_share_store_test.go`：22 字符 base64url token、create/duplicate/conflict、config/metadata patch
    与清 NULL、个人↔workspace 隔离、公共 owner/private/link 视图与计数、过期、trashed/agentShare 隐藏、
    删除/重建、文件硬删级联。
- api 包 `lobe_native_knowledge_api_<pid>_<token>_main`：
  - `document_comment_handler_pg_test.go`：8 RPC 全链路、幂等/回复/mention diff、分页与 anchors/summary、
    viewer/member/owner 权限矩阵、非成员、私有/跨 workspace/trashed/agentShare、tombstone 清理与
    delete:all override。
  - `document_like_handler_pg_test.go`：like/unlike/summary、profile 映射、viewer 可点赞、非成员/私有/
    跨 workspace/trashed/agentShare/缺失矩阵。
  - `document_share_handler_pg_test.go`：管理生命周期、personal/workspace/跨 scope、owner no-share、
    公共 owner/link/private、TTL 过期与删除重建、页计数、级联。
  - `file_share_handler_pg_test.go`：创建/重复/冲突/config+metadata/个人↔workspace、公共 SharedFile
    JSON 断言不泄露 secret/config/URL/token/owner id、owner/非 owner/私有/trashed、TTL 过期与删除重建、
    跨 workspace 删除、级联。
  - `social_auth_validation_test.go`：19 个有认证 RPC 缺 actor/匿名 → `Unauthenticated`；公共 RPC 无需
    认证且 nil DB → `Internal`；全部 handler 非法输入在 DB 前 → `InvalidArgument`。
- `core`/`app` 单测：规则纯函数与 fake repository 校验/mention/分页/默认值。
- 临时库由各包 `TestMain` 创建并 `DROP DATABASE ... WITH (FORCE)`，`-p 1` 串行；不删除 `lobechat_test_hl`。

## 6. 验收命令与原始输出

### 6.1 `go test -p 1 -count=1 ./internal/domain/knowledge/...`

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	29.950s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.050s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	93.485s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	17.018s
```

`TEST_EXIT:0`。

### 6.2 vet / lint / 双构建 / gen-check

```text
=== go vet ./internal/domain/knowledge/... ===
EXIT 0
=== golangci-lint run ./internal/domain/knowledge/... ===
0 issues.
EXIT 0
=== go build ./... ===
EXIT 0
=== CGO_ENABLED=0 go build ./... ===
EXIT 0
=== make gen-check ===
cd proto && buf generate
sqlc generate
EXIT 0
=== git status --short ===
EXIT 0
```

### 6.3 工作区与临时库检查

```text
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-knowledge-doc-social-d status --short --branch
## refactor/native-layer3-knowledge-doc-social-d
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_knowledge_%' ORDER BY 1"
（无输出）
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "SELECT count(*) FROM pg_database WHERE datname = 'lobechat_test_hl'"
1
```

本任务完整测试 run 的 `TestMain` 自行校验并清理其 run prefix（exit 0）；开发过程中被终止
的旧测试残留库 `lobe_native_knowledge_store_2988258_ba010eda_main` 已由本会话清理。最终复核时
共享实例上的其他并发任务（LOBE-770 worktree）已结束并清理其临时库；`lobe_native_knowledge_*`
查询无输出，`lobechat_test_hl` 保留未删除。

结论：真实 PG store/API 测试、vet、knowledge 域 lint、普通与 `CGO_ENABLED=0` 双构建、
`make gen-check` 全部 exit 0；实现提交 `46709599e06` 与报告文档提交均在本分支，未 push；
无本会话遗留进程/临时库。
