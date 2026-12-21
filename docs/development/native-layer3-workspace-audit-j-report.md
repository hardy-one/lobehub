# L3 workspace 域 J 交付报告：WorkspaceAuditLog 不可变审计日志（LOBE-781）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支 `refactor/native-backend`） |
| 启动前基线 SHA | `42dfcf782aae5b4d39f55f1675f9d02fd8ecd52b`（`42dfcf782aa`，启动前 clean） |
| 只读语义基线 | `/home/hardy/Workspace/LobeHub/lobehub`（分支 `next`，`474667336f92967d323d01f8778ceaacd6bb9b14`，未写入） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-workspace-audit-j` |
| 本任务分支 | `refactor/native-layer3-workspace-audit-j`（从上述基线创建，无 upstream，未 push） |
| 实现提交 SHA | `cbb6b7fe674ae280ed65d26d8e771dc49ff3be47`（`cbb6b7fe674`） |
| 实现提交主题 | `✨ feat(workspace): add immutable audit log store and query API (LOBE-781)` |
| 报告提交 | 随后的 `📝 docs(workspace)` 提交（未 push） |

验证时实现提交的父提交为 `42dfcf782aae5b4d39f55f1675f9d02fd8ecd52b`，工作区
`git status --porcelain` 为空；主线 worktree 与只读语义基线均未写入。

## 2. 交付范围与文件

- **Proto**：新增独立 `proto/lobehub/v1/workspace/workspace_audit.proto`，定义
  `WorkspaceAuditService`，仅含两个只读 RPC：`ListAuditLogs`、`GetAuditLog`；请求不携带
  workspace id 或 caller user id。未修改既有 `workspace.proto` 及既有 RPC。
- **生成物**：提交 Go（`workspace_audit.pb.go`、`workspace_audit_grpc.pb.go`、
  `workspacev1connect/workspace_audit.connect.go`）、TypeScript
  （`workspace_audit_{pb,connect}.ts`）与 Rust 包级生成文件。Rust 聚合文件仅追加新消息
  与新服务，不改造既有服务定义。
- **Store**：新增 `store/audit_log_store.go`、`audit_log_metadata.go`、
  `audit_log_errors.go`；复用冻结表 `workspace_audit_logs` 的九列；提供 `Append` / `Get` /
  `List`、可复用 `AppendAuditLog` 跨域端口实现，不提供 Update/Delete。
- **App**：新增 `app/audit_log_service.go`，按已验证 `Actor` 绑定 per-request store。
- **API**：新增 `api/audit_log_handler.go`、`audit_log_mapping.go`、
  `audit_log_errors.go`，通过 `Mount` 注册 `WorkspaceAuditService`。
- **数据库不可变**：新增
  `db/migrations/00021_workspace_audit_append_only.sql`，只增加
  `BEFORE UPDATE OR DELETE` 触发器，不修改表字段；在保留 workspace FK 级联的前提下拒绝
  直接 UPDATE/DELETE。
- **真实 PG 测试**：新增 `store/audit_log_store_test.go`、
  `api/audit_log_pg_test.go`；更新共享 store 清理顺序以通过 workspace 级联清审计行，并在
  迁移测试中纳入版本 21 与触发器存在断言。
- **文档**：更新 `internal/domain/workspace/README.md`、`store/README.md`、
  `app/README.md`、`api/README.md`、`db/migrations/README.md` 与本报告。

## 3. 基线映射

| 本层实现 | 基线位置 | 语义 |
| --- | --- | --- |
| `WorkspaceAuditLog`、九列扫描/写入 | `packages/database/src/schemas/workspace.ts` `workspaceAuditLogs`；`db/schema.sql:5969` | 精确对应 `id/workspace_id/user_id/action/resource_type/resource_id/metadata/ip_address/created_at` |
| `AuditLogStore.Append` | `packages/database/src/models/workspaceAuditLog.ts` `create` | 生成 16 位 NanoID（允许内部测试传入 id）、默认 `{}` metadata、写入 `created_at`；workspace/actor 由 store scope 绑定，不能由 payload 伪造 |
| `AuditLogStore.List` | `workspaceAuditLog.ts` `list` | 按 `created_at DESC` 查询；支持 action/resourceType/time/userIds 过滤、关键词匹配 action/resourceType/resourceId/ipAddress、默认 limit 50、上限 200 |
| `AuditLogStore.Get` + `WorkspaceAuditService` | 基线 open-source router 仅有 `list` 占位；归档 schema/model 提供读取语义 | 新增只读详情查询；新增 owner/admin 门禁与跨 workspace 防探测 |
| `workspace_audit_logs` append-only 触发器 | 冻结 baseline schema 仅有主键/索引/FK，无变更触发器 | 按任务验收要求补充数据库级不可变；表字段保持冻结 |
| `AuditLogWriter` 端口 | 基线各域直接调用 `WorkspaceAuditLogModel.create` | 在 `ports.go` 暴露只接收事件内容、由 scoped store 补 workspace/actor 的复用接口 |

## 4. 与基线的差异

1. **服务归属与命名**：N-0.3 contract map 将 `workspaceAuditLog.list` 暂映射到
   `lobehub.v1.identity.WorkspaceAuditLogService`；本任务明确要求独立
   `proto/lobehub/v1/workspace/workspace_audit.proto` 的
   `WorkspaceAuditService`，故按本任务交付，未改既有 contract map 或既有服务。
2. **只读 RPC**：对外仅暴露 `ListAuditLogs`/`GetAuditLog`。追加只能经内部
   `AuditLogStore.Append`/`AuditLogWriter`，避免把审计写入变成可伪造的公开 RPC。
3. **过滤语义**：`user_ids` 作为独立 AND 条件在 SQL 中生效；`q` 仅在
   action/resource_type/resource_id/ip_address 上 ILIKE。基线 `list` 把 `userIds` 放入 `q`
   的 OR 分支，本实现按任务“时间/actor/resource/action 过滤”要求改为可组合独立维度。
4. **分页稳定**：基线 cursor 只有 `created_at`；本实现使用 opaque base64url
   `(created_at, id)` 复合 keyset，同一微秒的多条记录不会因分页丢行或重复。
5. **Metadata 安全**：基线直接存储/返回任意 JSONB；本实现写入前做 64 KiB/深度 16/节点
   4096 限制和递归敏感键剔除，读取时再次清洗，历史/直接写入行的敏感键也不会出现在 API
   响应。
6. **DB 级不可变**：新增 migration 00021 的触发器拒绝直接 UPDATE/DELETE（SQLSTATE
   55000）；`workspaces ON DELETE CASCADE` 仍按冻结 FK 删除父工作区并级联清理审计行。
7. **时间与 limit**：显式写入 UTC（微秒精度）`created_at`；`limit=0` 取默认 50，负数或
   >200 返回 `InvalidArgument`，空结果返回空列表而不是错误。

## 5. 验收命令与原始输出

以下均在实现提交 `cbb6b7fe674ae280ed65d26d8e771dc49ff3be47`、clean worktree 上执行。

### 5.1 `go test -p 1 -count=1 -v ./internal/domain/workspace/...`

原始输出片段：

```text
[workspace api test] created temporary database lobe_native_workspace_api_3333144_d2316072_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
[workspace api test] applied all Goose migrations to lobe_native_workspace_api_3333144_d2316072_main
=== RUN   TestAuditLogHandlerPGListFiltersPaginationPermissionsAndMetadata
--- PASS: TestAuditLogHandlerPGListFiltersPaginationPermissionsAndMetadata (0.55s)
=== RUN   TestAuditLogProtoServiceIsReadOnly
--- PASS: TestAuditLogProtoServiceIsReadOnly (0.00s)
PASS
[workspace api test] dropped temporary database lobe_native_workspace_api_3333144_d2316072_main
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	19.955s
[workspace store test] created temporary database lobe_native_workspace_store_3334221_1cad8f87_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
[workspace store test] applied all Goose migrations to lobe_native_workspace_store_3334221_1cad8f87_main
=== RUN   TestAuditLogStoreAppendMetadataAndErrors
--- PASS: TestAuditLogStoreAppendMetadataAndErrors (0.02s)
=== RUN   TestAuditLogStoreListFiltersPaginationAndPermissions
--- PASS: TestAuditLogStoreListFiltersPaginationAndPermissions (0.11s)
=== RUN   TestAuditLogStoreSchemaImmutabilityAndCascade
--- PASS: TestAuditLogStoreSchemaImmutabilityAndCascade (0.22s)
PASS
[workspace store test] dropped temporary database lobe_native_workspace_store_3334221_1cad8f87_main
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	5.084s
```

关键断言覆盖：

- `TestAuditLogStoreSchemaImmutabilityAndCascade`：核对 `workspace_audit_logs` 九列冻结顺序、
  `workspace_audit_logs_append_only` 触发器存在；反射确认 `AuditLogStore` 无 update/delete
  方法；真实 PG 直接 `UPDATE` 与 `DELETE` 均返回 SQLSTATE 55000，随后内容与行数不变；
  删除 workspace 时 FK 级联成功清空审计行。
- `TestAuditLogStoreAppendMetadataAndErrors`：追加写入字段/id/时间；metadata 中
  token/secret/authorization/apiKey/password/cookie 在 DB 与读路径均被剔除；历史直接
  写入行读取时再次清洗；重复 id/cycle metadata/空 action/缺 workspace/nil DB 错误映射。
- `TestAuditLogStoreListFiltersPaginationAndPermissions`：时间/actor/resource/action 各维度
  与组合过滤、空结果、三页 keyset、越界 cursor、limit 0/负数/201、admin/owner 可读、
  member/viewer/非成员拒绝、跨 workspace 列表隔离与按 id 不可见。
- `TestAuditLogHandlerPGListFiltersPaginationPermissionsAndMetadata`：ConnectRPC 层覆盖
  同一过滤/分页/权限/隔离/历史 metadata 清洗矩阵，以及 `limit`/cursor/时间范围错误码。
- `TestAuditLogProtoServiceIsReadOnly`：protoreflect 断言 `WorkspaceAuditService` 仅有
  `ListAuditLogs`、`GetAuditLog`。

### 5.2 `go vet ./...`

```text
(no output; exit 0)
```

### 5.3 `golangci-lint run ./internal/domain/workspace/...`

```text
0 issues.
```

### 5.4 `go build ./...`

```text
(no output; exit 0)
```

### 5.5 `CGO_ENABLED=0 go build ./...`

```text
(no output; exit 0)
```

### 5.6 `make gen-check`

```text
cd proto && buf generate
sqlc generate
```

退出码 0；生成代码无未提交漂移。

### 5.7 附加验证

```text
$ go test -p 1 -count=1 ./internal/platform/postgres/migrate
ok  	github.com/hardy-one/lobehub-native/internal/platform/postgres/migrate	43.297s

$ make lint-proto
cd proto && buf lint
cd proto && buf breaking --against buf.baseline.bin
```

### 5.8 临时库残留与基线库保护

```text
$ docker exec lobe-postgres psql -U postgres -Atc \
    "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_workspace_%' ORDER BY 1"
（空结果）

$ docker exec lobe-postgres psql -U postgres -Atc \
    "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

## 6. 映射与验证总结

| 验收项 | 结果 | 证据 |
| --- | --- | --- |
| 审计日志仅可追加；真实 PG 不可篡改/删除 | 通过 | `audit_log_store_test.go` 三组测试 + migration 00021 触发器 + `make gen-check` |
| 时间/actor/resource/action 过滤、分页、owner/admin 读权、跨 workspace、敏感字段清洗 | 通过 | `audit_log_pg_test.go` 与 store 对应测试；SQL 全部 `$n` 参数化 |
| 独立 `workspace_audit.proto`、只含查询 RPC、生成物提交、既有 workspace RPC 未改 | 通过 | 新增 proto/生成物；`git diff` 无 `workspace.proto`/既有 handler 修改；protoreflect 测试 |
| 独立 worktree/branch、gitmoji 提交、未 push、临时库清理、报告完整 | 通过 | 本报告 §1、§5、§6；`git status --porcelain` 为空；无 `lobe_native_workspace_%` 库 |

## 7. 缺口与后续

- 按要求不接入全库各域自动审计埋点；`AuditLogWriter` 端口已提供，后续域需在自身 app
  层接入并自行决定审计事件 action/resource 字段。
- 未实现审计导出、归档、保留清理 worker、外部 SIEM 或合规报表；`workspaces` 硬删仍按
  冻结 FK 级联清理其审计行，这不是保留策略。
- 未将 `WorkspaceAuditService` 挂载到 `internal/edge/assembly` / `cmd/lobe-core`（本任务
  明确排除 edge/cmd 装配）。
- 未实现基线 model 的 `countJoinsByInvitation` 聚合 helper；列表不搜索 JSONB metadata。
- N-0.3 contract map 中审计服务仍位于 identity 章节；本任务按指定路径交付 workspace
  service，集成阶段如需要统一命名需由主管协调更新契约地图，不改既有 identity RPC。
