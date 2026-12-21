> **历史快照**：本文记录 LOBE-774 交付当时的装配状态；当前 workspace 域 13/13 服务均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/workspace/api/README.md` 为准；历史门禁证据与数字保持原样。

# L3 workspace 域 I 交付报告：ProjectCompletionReview / ProjectSite / ProjectAgent / ProjectChatGroup（LOBE-774）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支 `refactor/native-backend`，启动时 clean） |
| 启动前基线 SHA | `0b1bc558697ff14dd6e3df2fa148ee77d905a29c`（`0b1bc558697`） |
| 只读语义基线 | `/home/hardy/Workspace/LobeHub/lobehub`（分支 `next`，`474667336f92967d323d01f8778ceaacd6bb9b14`，未写入） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-workspace-project-i` |
| 本任务分支 | `refactor/native-layer3-workspace-project-i`（从上述基线创建，无 upstream，未 push） |
| 实现提交 SHA | `efa0875becde112e49dacd22af3c6ccedd925882`（`efa0875becd`） |
| 实现提交主题 | `✨ feat(workspace): add project review, site, agent and chat group PG stores and APIs (LOBE-774)` |
| 报告提交 | 本报告随后的 `📝 docs(workspace)` 提交（未 push） |

主线 worktree 与只读语义基线均未写入；本分支未 push。

## 2. 交付范围与文件

- **Proto 契约**：新增独立 `proto/lobehub/v1/workspace/project_ops.proto`，定义四个服务共
  22 个 unary RPC；复用 `project.proto` 的 `Project` 与 `workspace.proto` 的
  `NullableString`，不修改既有 proto/service：
  - `ProjectReviewService`（6）：`RequestProjectCompletion`、`AcceptProjectCompletion`、
    `RejectProjectCompletion`、`ReopenProject`、`GetProjectCompletionReview`、
    `ListProjectCompletionReviews`。
  - `ProjectSiteService`（6）：`ListProjectSites`、`GetProjectSite`、`CreateProjectSite`、
    `UpdateProjectSite`、`TouchProjectSite`、`DeleteProjectSite`。
  - `ProjectAgentService`（5）：`ListProjectAgents`、`GetProjectAgent`、`AddProjectAgent`、
    `UpdateProjectAgent`、`RemoveProjectAgent`。
  - `ProjectChatGroupService`（5）：`ListProjectChatGroups`、`GetProjectChatGroup`、
    `AddProjectChatGroup`、`UpdateProjectChatGroup`、`RemoveProjectChatGroup`。
  - 生成物一并提交：`gen/go/lobehub/v1/workspace/project_ops*.go`、
    `gen/go/lobehub/v1/workspace/workspacev1connect/project_ops.connect.go`、
    `gen/ts/lobehub/v1/workspace/project_ops_{pb,connect}.ts`、Rust workspace 生成文件。
- **Core（无 I/O）**：`core/site_origin.go`、`core/project_ops_rules.go` 及对应测试：
  逐条移植 `packages/utils/src/siteOrigin.ts` 的 origin 归一化/通配符规则；completion
  decision、request/reopen 状态守卫、项目内容/绑定管理角色判定、site id 与文本上限。
- **Store（真实 PostgreSQL）**：
  - `store/project_ops_scope.go`：`projectOpsScope`（workspace/personal scope、
    有效项目角色、读/写/绑定管理守卫、可见 agent/chat group、acceptance scope 校验、
    sentinel 保留与上下文传播）。
  - `store/project_completion_review_store.go`：completion review 创建/查询/列表/状态结算/
    reopen，项目行锁内 round 分配。
  - `store/project_site_store.go`：site CRUD/分页过滤/touch 节流/acceptance 链接/安全删除。
  - `store/project_agent_store.go`、`store/project_chat_group_store.go`：绑定 upsert/list/get/
    update/remove、资源可见性与共享项目规则。
  - `store/project_binding_helpers.go`：role/responsibility 归一化与长度校验。
  - `store/errors.go`：新增 project ops sentinel 与唯一约束映射；`fixtures_test.go`
    扩充清理顺序。
- **App**：`internal/domain/workspace/app/project_ops_service.go`：`ProjectOpsService`
  门面，复用 `Actor` / `ServiceOption` / `WithClock`，按请求构造四个 store。
- **API**：`internal/domain/workspace/api/project_ops_handler.go`、
  `project_site_handler.go`、`project_binding_handler.go`、`project_ops_mapping.go`、
  `project_ops_errors.go`：`ProjectOpsHandler` 实现四个生成接口并通过 `Mount` 注册。
- **测试**：
  - Core：`core/site_origin_test.go`、`core/project_ops_rules_test.go`
    （含 `siteOrigin.ts` 全部有效/无效样本）。
  - Store：`store/project_completion_review_store_test.go`、
    `project_site_store_test.go`、`project_agent_store_test.go`、
    `project_chat_group_store_test.go`、`project_ops_store_errors_test.go`、
    `project_ops_fixtures_test.go`。
  - API：`api/project_review_handler_pg_test.go`、
    `project_site_handler_pg_test.go`、`project_binding_handler_pg_test.go`、
    `project_ops_handler_auth_test.go`、`project_ops_test_support_test.go`。
- **文档**：`internal/domain/workspace/README.md`、`store/README.md`、
  `api/README.md`、`app/README.md`、`core/README.md` 与本报告。

## 3. 基线映射

语义基线位于只读 `/home/hardy/Workspace/LobeHub/lobehub`：

| 本层实现 | 基线位置 | 语义 |
| --- | --- | --- |
| `project_ops.proto` 四服务 / `ProjectOpsHandler` | `apps/server/src/routers/lambda/projectReview.ts`、`packages/database/src/models/projectReview.ts`、`packages/database/src/models/project/index.ts`、`packages/database/src/repositories/project/index.ts`、`packages/database/src/models/project/agents.ts`、`packages/database/src/schemas/{project,projectReview,chatGroup}.ts` | 冻结 `project_completion_reviews` / `project_sites` / `project_agents` / `project_chat_groups` 列、索引、CHECK 与 FK；字段一一对应 |
| `ProjectCompletionReviewStore.RequestCompletion/Accept/Reject/Reopen/Get/List` | `ProjectModel.requestCompletion`、`ProjectRepository.reviewCompletion`、`ProjectModel.applyCompletionReview/listCompletionReviews/reopen`、`routers/lambda/project.ts` `acceptCompletion/rejectCompletion/requestCompletion/reopen/listCompletionReviews` | active/paused → reviewing；reviewing 下按 `max(round)+1` 记录 accepted/rejected；accept 置 completed + completed_review_id/completed_at，reject 回 active；reopen 清除完成标记；列表 round DESC |
| `ProjectSiteStore` + `core/site_origin.go` | `ProjectSiteModel.create/findById/listByProject/update/delete/markSeen`、`ProjectReviewService.createSite/updateSite/deleteSite`、`packages/utils/src/siteOrigin.ts` | `psite_<12>` id、name trim 1..255、origins 1..20/≤512、归一化去重、markSeen 1 小时节流、删除站点清理自有 acceptance；`x/net/publicsuffix`（含私有后缀）对齐 tldts `allowPrivateDomains:true` |
| `ProjectAgentStore` | `ProjectModel.listAgents/addAgent/updateAgent/removeAgent/hasAgent/findAccessibleAgent/assertSharedResource`、`models/project/agents.ts`、`routers/lambda/project.ts` `addAgent/updateAgent/removeAgent` | `(project_id,agent_id)` upsert 保留 id/creator/workspace/created_at/accessed_at；coordinator 绑定由项目行管理；public workspace 项目只接受 public agent；列表 coordinator 优先 + sort_order/created_at/id |
| `ProjectChatGroupStore` | `packages/database/src/schemas/project.ts` `projectChatGroups`、`chatGroup.ts` 可见性/删除列；`ProjectAgentStore` 同构语义 | `(project_id,chat_group_id)` upsert；chat group 需 live 且在当前 scope 可见；public workspace 项目只接受 public chat group；chat group/项目删除 FK 级联绑定 |
| `projectOpsScope` 有效角色解析 | `apps/server/src/services/acceptanceReview/projectAccess.ts` `resolveProjectReviewRole`；`ProjectModel.membersManageable`；`_helpers/projectRights.ts` | 活跃 workspace 成员角色（owner/admin 归一 admin）可被活跃 `project_members.role` 覆盖；private 项目仅创建者；写/管理权限在 store 层前移 |

## 4. 行为、权限、冲突与差异

- **Actor 与 scope**：actor/user/workspace 只来自 `kernel.ActorContext`，请求体无可覆盖
  身份字段；workspace 模式读需 active member（viewer 可读），personal 模式按 user id 隔离；
  跨 workspace/不可见 private 项目一律隐藏（`NotFound`/`PermissionDenied` 与既有项目域
  约定一致）。
- **有效项目角色**：站点与 completion review 写要求有效角色 `admin`/`member`；agent/chat
  group 绑定管理要求有效角色 `admin` 或非 viewer 的项目创建者。`project_members` override
  可提升或降低 workspace 角色（如 member 被 override 为 viewer 时不能写）。
- **completion review 状态机**：
  - `RequestProjectCompletion` 仅 active/paused 可进入 reviewing（锁项目行、清 archive 标记）。
  - `Accept/Reject` 仅 reviewing 可执行；项目行 `FOR UPDATE` 内 `max(round)+1` 分配 round，
    插入 review 与更新项目状态同事务；reject 必须带非空 comment（trim 后存储）。
  - accept 写 `completed`、`completed_at`、`completed_review_id`；reject 回 `active` 并清空
    完成标记；`ReopenProject` 仅 completed/archived 且存在完成 review 时回 active；review
    行不可单独更新/删除，随项目删除 FK 级联。
- **site 链接/元数据**：
  - 缺省生成 `psite_<12>`；显式 id 由 API 校验 `psite_<12>`；name trim 1..255；origins 1..20、
    每条 ≤512，经与基线一致的归一化（http 仅 loopback、拒绝 path/query/凭据、单层通配且
    必须可注册域、默认端口归一化）并去重保序；非法 origin 保留
    `invalidOrigin:<index>:<reason>`。
  - `acceptance_id` 为显式可空元数据链接，只允许同 scope 可见、`project_id IS NULL` 或同项目
    的 acceptance；不自动创建 acceptance/verify run 或部署。
  - `TouchProjectSite` 在 `last_seen_at IS NULL OR < now-1h` 时写入（不改 `updated_at`）；
    删除站点同事务只删除 `subject_type='site' AND subject_id=site.id` 的自有 acceptance，
    `acceptance_reviews` FK 级联，其他 acceptance 保留。
- **project agent / chat group 绑定**：
  - 绑定需可管理项目且资源在 scope 可见（workspace：同 workspace 且 public/own private；
    personal：workspace NULL 且本人；排除 deleted/软删）；public workspace 项目仅接受
    public 资源；项目 coordinator agent 不可经绑定服务增改删。
  - `(project_id, resource_id)` upsert 仅更新 enabled/role/responsibility/sort_order/
    updated_at，保留 binding id、added_by、workspace_id、accessed_at、created_at；显式
    binding id 冲突映射 `AlreadyExists`。
  - 列表 join 可见 live 资源；agent 列表 coordinator 优先；过滤 enabled/role（空字符串匹配
    NULL）/search（role/responsibility + 资源 title/name）；offset 分页默认 50、上限 100。
  - agent/chat group 删除及项目删除由 FK 级联清理绑定。
- **错误映射**：项目/资源/review/site/binding 缺失或不可见 → `NotFound`；唯一 id/pair
  冲突 → `AlreadyExists`；completion 状态守卫、coordinator 绑定 → `FailedPrecondition`；
  参数/origin/共享项目私有资源 → `InvalidArgument`；viewer/非创建者/非管理员 →
  `PermissionDenied`；context cancel/deadline → `Canceled`/`DeadlineExceeded`；nil DB 与未知
  数据库错误 → 固定 `Internal "internal error"`，不泄露 SQL/绑定值。

## 5. 真实 PG 测试矩阵

所有测试使用临时库 `lobe_native_workspace_store_*` / `lobe_native_workspace_api_*`
（PostgreSQL 17+，`TEMPLATE template0` + Goose 全量迁移；`TestMain` 结束
`DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留；不触碰 `lobechat_test_hl`），串行 `-p 1`：

| 测试文件 | 覆盖 |
| --- | --- |
| `core/site_origin_test.go` | 基线全部有效/无效 origin 样本（大小写/端口/leading zero/loopback/通配/私有后缀/凭据/path）、去重保序、index/reason 与 `invalidOrigin` 消息 |
| `core/project_ops_rules_test.go` | completion decision、request/reopen 状态守卫、内容写/绑定管理角色、site id、role/responsibility trim |
| `store/project_completion_review_store_test.go` | request/accept/reject/reopen 状态机、round 递增、comment 必填与 trim、get by id/round、list round DESC/过滤/分页/total、private/跨 workspace/personal、project member override、归档 completed、项目删除级联 |
| `store/project_site_store_test.go` | site 创建/默认 id/显式冲突、name/origins 校验与归一化、acceptance scope/project 校验、permission/private/cross workspace、list 排序/搜索/acceptance 过滤/分页、get/update/clear acceptance、touch 1h 节流、删除站点与自有 acceptance/acceptance_reviews 级联、非 site acceptance 保留、项目级联、personal |
| `store/project_agent_store_test.go` | add/upsert 保留字段/显式 id 冲突、agent 可见性与共享项目规则、coordinator 守卫、list coordinator 优先/排序/过滤/搜索/分页/隐藏私有 agent、get/update/remove 权限与 project override admin、personal、agent/项目删除级联 |
| `store/project_chat_group_store_test.go` | 同上 chat group 变体：可见性与公开项目规则、绑定 upsert、过滤/搜索/分页、隐藏私有 group、权限/override、personal、chat group/项目删除级联 |
| `store/project_ops_store_errors_test.go` | 四个 store nil DB → `ErrNilDB`；取消 context 传播 |
| `api/project_review_handler_pg_test.go` | ConnectRPC 端到端完成 review 生命周期/round/reopen/list/filter/get/权限/private/personal/project member override |
| `api/project_site_handler_pg_test.go` | ConnectRPC site CRUD/归一化/`invalidOrigin` 消息/元数据/acceptance 链接/touch/删除级联/list 分页过滤/权限/private/personal |
| `api/project_binding_handler_pg_test.go` | ConnectRPC agent/chat group add/upsert/list/get/update/remove、coordinator、共享项目、隐藏资源、过滤/搜索/分页、权限与 override、personal |
| `api/project_ops_handler_auth_test.go` | 全部 22 个 RPC：无 actor 与 anonymous → `Unauthenticated`；nil DB → 固定 `Internal "internal error"` |

## 6. 门禁原始输出

以下在实现提交 `efa0875becde112e49dacd22af3c6ccedd925882` 上执行（执行前 worktree clean）：

```text
$ go test -p 1 -count=1 ./internal/domain/workspace/...
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	35.104s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	16.107s
go_test_EXIT=0

$ go vet ./...
go_vet_EXIT=0

$ golangci-lint run ./internal/domain/workspace/...
0 issues.
golangci_lint_EXIT=0

$ go build ./...
go_build_EXIT=0

$ CGO_ENABLED=0 go build ./...
cgo0_go_build_EXIT=0

$ make gen-check
cd proto && buf generate
sqlc generate
make_gen_check_EXIT=0

$ make lint-proto
cd proto && buf lint
cd proto && buf breaking --against buf.baseline.bin
make_lint_proto_EXIT=0

$ gofmt -l <本任务新增/修改的 Go 文件>
（无输出）
gofmt_EXIT=0

$ git status --short --branch
## refactor/native-layer3-workspace-project-i
git_status_EXIT=0

$ docker exec lobe-postgres psql -U postgres -Atc \
    "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_workspace_%' ORDER BY 1"
（无输出，无临时库残留）
DB_CHECK_EXIT=0
```

## 7. 已知差异与缺口

1. **不自动创建项目生态**：`CreateProjectSite` 不自动创建 acceptance/verify_run 或站点部署；
   completion review 不触发自动评审/通知/LLM 工作流；`CreateProject` 仍不自动创建
   coordinator agent/chat group 绑定。
2. **基线 `project_chat_groups` 尚无模型/路由**：本项目按冻结 schema 与 `project_agents`
   同构语义实现绑定 CRUD/作用域/共享资源规则；若后续基线定义专属工作流，可在此契约上扩展。
3. **reopen 保留 `archived_at`**：遵循基线 `ProjectModel.reopen` 仅清空 `status`/
   `completed_at`/`completed_review_id` 的行为，未额外清 `archived_at`。
4. **site origin 归一化**：Go 使用 `x/net/publicsuffix`（含 private section）与 `idna`
   近似 JS `URL`/tldts；已覆盖基线测试向量，但极端 Unicode 域名/IDNA 边界可能与 Node
   URL 实现存在语言级细微差异。
5. **未接审计/装配/部署**：未写 `workspace_audit_logs`，未挂载 `internal/edge/assembly`
   与 `cmd/lobe-core`（由后续装配任务完成），未实现真实部署/site 发布、自动评审/工作流、
   LLM/AgentRuntime 编排。
6. **不修改既有 RPC**：未改动既有 `ProjectService`/`TaskService`/`GoalService`/
   `WorkService`/`WorkspaceService` 行为；新服务仅通过 `ProjectOpsHandler.Mount` 提供。
