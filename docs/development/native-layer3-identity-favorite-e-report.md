> **历史快照**：本文记录 LOBE-785 交付当时的实现与状态；当前 identity 域 11/11 服务均已由 `internal/edge/assembly/runtime.go` 挂载，当前状态见 `internal/domain/identity/api/README.md`；历史门禁证据与数字保持原样。

# L3 identity 域 E 交付报告（LOBE-785，UserFavorite + ResourceTransferRequest 真实 PG store 与 API）

## 1. 基线与工作区

- 基线主 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支 `refactor/native-backend`）
- 启动前确认基线 SHA：`42dfcf782aae5b4d39f55f1675f9d02fd8ecd52b`（`42dfcf782aa`，`🔀 merge(identity): integrate Layer 3 identity OAuth server D (LOBE-778)`）
- 任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-identity-favorite-e`
- 任务分支：`refactor/native-layer3-identity-favorite-e`
- 实现提交 SHA：`ff61da2ad228bd1d38184628beb5f233135b5053`（`✨ feat(identity): add favorite and resource transfer request stores and APIs (LOBE-785)`）
- 报告文档提交 SHA：提交后见本 worktree HEAD 与任务评论（实现提交后仅新增本报告文件；未 push，worktree 干净）
- 构建基线：`db/schema.sql`（冻结 schema，不改 schema/迁移）与基线 `/home/hardy/Workspace/LobeHub/lobehub` @ `5270b46b30a` 的 `packages/database/src/models/{favorite.ts,resourceTransferRequest.ts}`、`apps/server/src/routers/lambda/{favorite.ts,resourceTransferRequest.ts}`、`apps/server/src/routers/lambda/agent/transfer.ts`、`apps/server/src/services/resourceTransferRequest/index.ts`。

范围：新增独立 `proto/lobehub/v1/identity/identity_resources.proto`（不改既有 Auth/ApiKey/OIDC/notification/permission RPC 语义与 proto 文件），实现冻结 schema `user_favorites` 与 `resource_transfer_requests` 两张表的 PostgreSQL store、app 与 ConnectRPC API，并附真实 PG17 store/API 测试：

- `user_favorites`：FavoriteService 6 RPC（Add/Remove/RemoveByTarget/List/Check/Count）。
- `resource_transfer_requests`：ResourceTransferRequestService 6 RPC（Create/Get/List/Approve/Reject/Cancel）。

不在范围（未实现）：实际资源迁移执行（跨知识库/项目复制/历史迁移/权限重写；批准只翻请求状态，资源 owner 保持不变）、通知/邮件发送、后台过期清理 worker（采用 lazy expiry）、审计集成、edge/cmd 装配。

## 2. 交付文件

- proto：`proto/lobehub/v1/identity/identity_resources.proto`（`FavoriteService` 6 unary RPC + `ResourceTransferRequestService` 6 unary RPC；`FavoriteType`/`TransferResourceType`/`TransferRequestStatus` 枚举与全字段消息）。
- 生成物：`gen/go/lobehub/v1/identity/{identity_resources.pb.go,identity_resources_grpc.pb.go,identityv1connect/identity_resources.connect.go}`；`gen/ts/lobehub/v1/identity/{identity_resources_pb.ts,identity_resources_connect.ts}`；`gen/rust/lobehub/v1/identity/lobehub.v1.identity{.rs,.tonic.rs}`（由 `make gen` 重生成并提交）。
- store：
  - `internal/domain/identity/store/favorite_store.go`、`favorite_store_test.go`
  - `internal/domain/identity/store/transfer_request_store.go`、`transfer_request_store_test.go`
  - `internal/domain/identity/store/data_errors.go`（新增 `resource_transfer_requests_pending_resource_unique → ErrTransferRequestAlreadyPending` 映射）
  - `internal/domain/identity/store/fixtures_test.go`（`resetDatabase` 追加 `resource_transfer_requests`、`user_favorites`；不触碰 `lobechat_test_hl`）
- app：
  - `internal/domain/identity/app/favorite_service.go`
  - `internal/domain/identity/app/transfer_request_service.go`
- api：
  - `internal/domain/identity/api/favorite_handler.go`
  - `internal/domain/identity/api/transfer_request_handler.go`
  - `internal/domain/identity/api/identity_resources_mapping.go`
  - `internal/domain/identity/api/identity_resources_test_support_test.go`
  - `internal/domain/identity/api/favorite_handler_pg_test.go`
  - `internal/domain/identity/api/transfer_request_handler_pg_test.go`
  - `internal/domain/identity/api/identity_resources_handler_auth_test.go`
  - `internal/domain/identity/api/fixtures_test.go`（追加两张表清理）
- 文档：`internal/domain/identity/{store,app,api}/README.md` 增补 LOBE-785 章节；本报告 `docs/development/native-layer3-identity-favorite-e-report.md`。

## 3. 表 → Store → App → ConnectRPC 映射

| 表 / 基线模型 | Store | App | ConnectRPC |
| --- | --- | --- | --- |
| `user_favorites` / `FavoriteModel` | `FavoriteStore.Add`（advisory lock + 限量 + 幂等 upsert）/`Remove`/`RemoveByTarget`/`List`/`Check`/`Count` | `FavoriteService.AddFavorite`/`RemoveFavorite`/`RemoveFavoriteByTarget`/`ListFavorites`/`CheckFavorite`/`CountFavorites` | `FavoriteService` 同名 6 RPC |
| `resource_transfer_requests` / `ResourceTransferRequestModel` + `resourceTransferRequest` router | `TransferRequestStore.Create`/`GetByID`/`GetByIDForUser`/`ListForUser`/`Approve`/`Reject`/`Cancel`/`InvalidateRequest`/`InvalidateForResources` | `TransferRequestService.CreateTransferRequest`/`GetTransferRequest`/`ListTransferRequests`/`ApproveTransferRequest`/`RejectTransferRequest`/`CancelTransferRequest` | `ResourceTransferRequestService` 同名 6 RPC（Approve=基线 accept） |

### 3.1 Favorite 规则

- 作用域：每个请求固定 `user_id = actor` 与 workspace `workspace_id IS NULL`（personal）或 `= actor workspace`；workspace 模式 app 先校验活跃成员（非成员 `PermissionDenied "workspace membership required"`）。跨用户/跨 sidebar 不可见。
- 校验：`type ∈ FAVORITE_TYPES`（10 种）；`targetId` 非空 ≤2048；`path` 非空 ≤2048 且站内绝对路径（拒绝 `//`、`/\`）；`title` trim 后非空并按 code point 截断到 512（`toFavoriteTitle`）；`icon` 可空 ≤2048；remove id 必须 uuid；list `limit` 缺省=1000/显式 1..1000，`offset` ≥0。
- 幂等与限量：`Add` 在事务内按 sidebar `pg_advisory_xact_lock(hashtext('user-favorites:<uid>:<ws|personal>'))` 串行化；新 target 且数量 ≥1000 返回 `InvalidArgument "A sidebar holds at most 1000 favorites"`；同 `(user_id, workspace_id, type, target_id)` 通过 partial unique index `ON CONFLICT DO UPDATE` 仅刷新 `path/title/icon/updated_at`，保留 `id/sort_order/created_at`；刷新已存在项不增长列表。新项 `sort_order = MIN(sort_order)-1`（可负），列表按 `sort_order ASC, created_at ASC, id ASC`。
- 删除幂等：`Remove` / `RemoveByTarget` 缺失或越权返回 `deleted=false`，不报错。
- 级联：DB FK `user_favorites.user_id → users ON DELETE CASCADE`、`workspace_id → workspaces ON DELETE CASCADE`。

### 3.2 ResourceTransferRequest 规则

- 仅 workspace 模式：personal → `InvalidArgument "Resource transfer requests only apply inside a workspace"`；非活跃成员 → `PermissionDenied "workspace membership required"`。
- 创建授权：资源类型枚举 5 种（schema `TRANSFER_RESOURCE_TYPES`），成员转移仅支持 `agent` / `agentGroup`（对齐基线 `TRANSFERABLE_TO_MEMBER_RESOURCE_TYPES`），其他 → `InvalidArgument "Member transfer is not supported for <type> yet"`。通过 identity 读侧 `Loader.LoadPermissionContext(ActionTransfer)` + `identity.EvaluatePermission` 判定：缺失/软删/跨 workspace/非成员/他人 `private`/`owner` 资源统一 `NotFound "Resource not found"`（不泄漏存在性/私有元数据）；可见但无 transfer 权限 → `PermissionDenied "You do not have permission to transfer this resource"`（creator 或 workspace primary owner 且具备 RBAC update 能力）。`previous_owner_id` 从资源行读取，不接受请求体传入。
- Recipient 校验：必须是不同人的活跃 workspace 成员且非 `viewer`；等于 initiator/当前 owner → `InvalidArgument "The resource already belongs to this member"`；非成员或已移除 → `InvalidArgument "The recipient is not an active member of this workspace"`；viewer → `InvalidArgument "The recipient cannot own resources in this workspace"`。
- 唯一冲突与过期：partial unique index `resource_transfer_requests_pending_resource_unique` 仅约束 `status='pending' AND recipient_id IS NOT NULL`；重复 live 请求 → `AlreadyExists "A transfer request is already pending for this resource"`；创建前先把同资源超时 pending 标 `expired`；TTL 7 天（`TRANSFER_REQUEST_TTL_MS`）。过期 lazy：读/列表/状态迁移时先条件 stamp `expired` + `resolved_at`；过期 pending 不再阻塞替换请求；orphan pending（recipient 账号删除 → `recipient_id NULL`）不可审批且不阻塞替换。
- 查询与列表：`Get`/`List` 仅返回 `initiator_id` 或 `recipient_id` 为调用者的请求，非 party/跨 workspace 统一 `NotFound "Transfer request not found"` 防探测；列表支持 `status`/`resource_type` 过滤、`limit` 默认 50（1..100，对齐 `PENDING_TRANSFER_LIST_LIMIT`）、`offset` ≥0，按 `created_at DESC, id DESC`，返回 `items + total_count`；响应只含请求行字段，不附带资源标题/头像等摘要（避免向 recipient 泄露私有资源元数据）。
- 状态机：`pending → accepted | declined | cancelled | expired`，全部终态；`Approve` 仅 recipient、`Reject` 仅 recipient、`Cancel` 仅 initiator；越权调用者一律 `NotFound`（不暴露请求存在）。状态迁移事务内 `SELECT ... FOR UPDATE` 锁行；过期 → `FailedPrecondition "This transfer request expired"`；已解决 → `FailedPrecondition "This transfer request was already resolved"`。`Approve` 事务内锁定 recipient 活跃成员行并要求非 viewer（removed → `InvalidArgument`，viewer → `InvalidArgument`），且调用前复核资源仍存在、未删除、属于同 workspace、owner 仍为 `previous_owner_id`（primary owner 代转时重验 initiator transfer 权限）；资源变化则条件取消请求并返回 `FailedPrecondition "The resource changed since this request was created"`，pending 保持可重试的 viewer 拒绝不取消。
- 级联：`workspace_id → workspaces ON DELETE CASCADE`；`initiator_id/recipient_id/previous_owner_id → users ON DELETE SET NULL`（终态审计行保留）。

### 3.3 错误映射

- Handler 全部 12 RPC 先 `resolveDataActor`：无 actor/匿名/空 user/非法 principal → `Unauthenticated "authentication required"`；请求体与 `X-User-Id`/`X-Workspace-Id` 等头不参与身份/作用域。
- `mapAppError`：BadRequest → `InvalidArgument`；NotFound → `NotFound`；Forbidden → `PermissionDenied`；AlreadyExists → `AlreadyExists`；FailedPrecondition → `FailedPrecondition`；Unauthenticated → `Unauthenticated`；nil service/nil DB/store/SQL 未知故障 → 固定 `Internal "internal error"`（不携带 SQL/cause/元数据）；context canceled/deadline 透传 `Canceled`/`DeadlineExceeded`。

## 4. 与基线差异及缺口（如实记录）

1. **批准不执行实际资源迁移**：`ApproveTransferRequest` 只把 `pending` 翻为 `accepted` 并复核 recipient/资源归属/initiator 权限，不重写 `agents.user_id` / `chat_groups.user_id`，不迁移历史/复制资源/重写权限/发送通知——按任务“实际资源迁移执行不在范围”保留，`rejected`/`cancelled`/`expired` 语义完整。测试显式断言 approve 后 agent owner 不变。
2. **成员转移类型限制**：schema 枚举含 `document`/`file`/`knowledgeBase`，但沿用基线 `TRANSFERABLE_TO_MEMBER_RESOURCE_TYPES` 仅允许 `agent`/`agentGroup`；其他类型创建返回 `InvalidArgument`。
3. **通知集成未做**：基线 accept/decline/invalidate/expiry 会 settle 关联通知（`notifications.metadata.transfer.requestId`），本切片不触碰 notifications（任务排除通知发送/审计集成）。
4. **lazy expiry 而非 worker**：没有后台过期清理任务；过期在 Get/List/Approve/Reject/Cancel/Create 时条件更新为 `expired` 并写 `resolved_at`。已终态 `expired` 行再次 Reject/Cancel 返回 `FailedPrecondition "This transfer request expired"`（基线 transition 对已终态 expired 返回 NOT_PENDING）；列表/读取前会先批量 stamp 调用者 scope 内的超时 pending。
5. **查询接口范围**：`GetTransferRequest` 仅 party 可见，不提供管理员/工作区全局查询，也不提供基线 `getPendingByResource`/`getTransferManifest`/`listMine` 的资源 enrichment 字段（避免泄漏资源元数据）；`ListTransferRequests` 扩展了状态/资源类型过滤、offset/limit 分页与 total。
6. **Favorite 接口范围**：按任务“添加/移除/列表/检查/计数”实现；基线 `reorder` / `update` / 删除按 target 已实现为 `RemoveFavoriteByTarget`，`sort_order` 仅由 Add 维护，未暴露 reorder/update RPC。
7. **未装配**：两个 handler 仅提供 `Handler`/`Mount`/构造器；未加入 `internal/edge/server` 默认路由、未修改 `cmd/lobe-core`（留给 LOBE-780 装配）；未接入 `withScopedPermission`/API key scope 守卫、限流/tracing、workspace 审计日志、后台过期清理。
8. **并发资源复核不在同一 DB 事务**：`Approve` 的资源 owner/initiator 权限复核使用独立读事务，随后调用状态迁移事务；状态迁移本身锁行并复核 recipient 成员锁，但资源 owner 在两步之间变化存在极小竞态窗口（与基线把授权复核放在同一事务相比更弱，已在本报告 §4 第 8 条记录）。
9. **非阻塞约束**：`resource_transfer_requests` 没有 `CHECK`/enum 约束；type/status 合法性由 app/store 校验（历史非法行由 handler 映射 `Internal`）。`user_favorites` title 截断按 Go rune（code point）与基线 `Array.from` 一致。

## 5. 验收命令与原始输出

执行环境：worktree 干净、PostgreSQL 17.11（`lobe-postgres` 容器）、`-p 1` 串行（按设备卫生纪律在负载回落后以 `GOMAXPROCS=8 nice -n 10 ionice -c3` 降载执行完整测试）。

### 5.1 完整 identity 测试（含新增真实 PG store/API 测试）

```text
$ GOMAXPROCS=8 nice -n 10 ionice -c3 go test -p 1 -count=1 ./internal/domain/identity/...
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/api	37.200s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/app	22.367s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/core	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/store	29.378s
EXIT:0
```

### 5.2 vet + golangci-lint（identity 域）

```text
$ go vet ./internal/domain/identity/...
exit=0
$ golangci-lint run ./internal/domain/identity/...
0 issues.
exit=0
```

### 5.3 双构建 + make gen-check

```text
$ go build ./...
exit=0
$ CGO_ENABLED=0 go build ./...
exit=0
$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

### 5.4 临时库残留核对

```text
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_identity_%' ORDER BY 1"
（空输出：无 lobe_native_identity_* 临时库残留）
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

测试进程自身使用 `main_test.go` 的 `lobe_native_identity_store_*` / `lobe_native_identity_api_*` 唯一临时库，TestMain 结束 `DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留；未触碰 `lobechat_test_hl`。

### 5.5 新增测试覆盖矩阵

- store 真实 PG（`store/favorite_store_test.go`、`store/transfer_request_store_test.go`）：
  - favorite：personal/workspace 同 target 隔离、幂等 upsert 保序保 id/created_at、刷新 updated_at、类目过滤/分页/total、Check/Count、跨用户与跨 scope 删除幂等、workspace 级联、1000 上限与刷新不增长、非法 type/uuid/limit/offset、nil store/空用户。
  - transfer：创建默认 7 天 TTL/options/previous_owner、重复 pending 唯一冲突 `ErrTransferRequestAlreadyPending`、party/跨 workspace 隔离、列表排序/过滤/分页、Reject/Cancel/Approve 迁移与越权 NotFound、重复迁移 NotPending、removed/viewer recipient 审批拒绝、lazy expiry（读/列表/迁移）、过期后替换创建、orphan recipient 不阻塞替换且不可审批、InvalidateRequest/InvalidateForResources、workspace 级联与 FK SET NULL。
- API 真实 PG（`api/favorite_handler_pg_test.go`、`api/transfer_request_handler_pg_test.go`）：
  - favorite：Add 截断 title/刷新幂等/默认 sort_order 与第二项 -1、List 排序/过滤/分页/total、Check/Count、跨用户隔离、workspace 与 personal sidebar 隔离、Remove/RemoveByTarget 幂等与跨用户、workspace 行保留；非成员 PermissionDenied、11 类参数校验、1000 上限消息与刷新仍成功。
  - transfer：personal/非成员拒绝、owner/member creator/agentGroup 创建成功与字段映射、重复 AlreadyExists、member 转移他人 PermissionDenied、private/deleted/跨 workspace/缺失 NotFound（含 primary owner 不可见他人 private）、recipient 为 initiator/inactive/viewer 校验、List/Get party 隔离与过滤/分页、Reject/Cancel/Approve 迁移/越权 NotFound/终态 FailedPrecondition、approve 后资源 owner 不变、过期 lazy stamp/过期后替换、资源 owner 变化 stale 取消、recipient 降级 viewer/移除拒绝。
- API 离线（`api/identity_resources_handler_auth_test.go`）：12 RPC 缺失/匿名 actor → Unauthenticated，nil service/nil DB → 固定 Internal。

## 6. 结论

`user_favorites` 与 `resource_transfer_requests` 的 store/app/ConnectRPC 已按冻结 schema 与基线字段/语义落地，真实 PG store/API 测试、vet、golangci-lint、双构建、`make gen-check` 全部通过，worktree 干净且无 `lobe_native_identity_*` 临时库残留。已知缺口（批准不执行迁移、通知/审计/worker/edge 装配、部分基线辅助接口）已在 §4 明示，供后续装配与跨域迁移任务衔接。
