# workspace/core — 纯规则

`internal/domain/workspace/core` 只包含无 I/O 的 workspace 规则；不导入 `database/sql`、
pgx、Redis 或任何 store 包（由 `.golangci.yml` 的 `domain-core-pure` depguard 约束）。

| 文件       | 导出 API                                                                                                                                                                                       | 基线依据                                                                                                                                           |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| `rules.go` | `RoleOwner` / `RoleAdmin` / `RoleMember` / `RoleViewer`、`DefaultTeamIdentifier`、`MaxTeamIdentifierLength`、`IsBuiltInRole`、`IsAssignableMemberRole`、`IsManagerRole`、`NormalizeActiveRole` | `packages/database/src/models/workspace.ts:20-73`（活跃 owner 标签归一化）、`packages/database/src/models/workspaceMember.ts:36`（可分配成员角色） |
| `rules.go` | `WorkspaceSlugMin`/`Max`、`IsWorkspaceSlugValid`                                                                                                                                               | `packages/const/src/workspace.ts:20-33`                                                                                                            |
| `rules.go` | `DeriveTeamIdentifier`、`TeamIdentifierForName`                                                                                                                                                | `packages/database/src/models/workspaceTeam.ts:21-42`、`packages/database/src/models/workspace.ts:136-151`                                         |

注意：`DeriveTeamIdentifier` 对 ASCII 字母 / 数字的推导与基线一致；Go `strings.ToUpper` 的
Unicode 完整大小写折叠与 JS `toUpperCase` 在极端非拉丁码点上存在语言级差异，非拉丁名称按基线
回落 `TEAM`。`IsWorkspaceSlugValid` 对应 API schema 的格式 / 长度规则；store 本身按真实 PG
`varchar(100)` 约束映射错误，不拒绝历史短 slug。

## Project 规则（L3 workspace 域 E，LOBE-759）

`project_rules.go` 新增无 I/O 的项目聚合规则，供 store / app / API 共用：

| 规则 | 基线依据 | 语义 |
| --- | --- | --- |
| `ProjectStatus*`、`IsProjectStatus`、`IsDirectProjectStatusUpdate`、`CanUpdateProjectStatus` | `packages/types/src/project/index.ts:27-37`；`packages/database/src/models/project/index.ts` `updateStatus` | 状态枚举 `backlog/active/paused/reviewing/completed/canceled/archived`；直接状态更新只允许 backlog/active/paused/canceled/archived；`reviewing` 当前拒绝所有直接更新，`completed` 只能转 `archived`，存在 `completed_review_id` 的已归档项目只能保持/转 `archived`（须先走 review reopen） |
| `ProjectVisibility*`、`IsProjectVisibility`、`CanReadProject` | `buildWorkspaceWhere`（`packages/database/src/utils/workspace.ts`） | `public` 同 scope 可读，`private` 仅创作者可读 |
| `IsProjectIDValid`、`IsProjectSlugValid`、`NormalizeProjectIdentifier`、`IsProjectIdentifierLengthValid`、`IsProjectIdentifierFormatValid` | `packages/types/src/project/index.ts:1-7`；`models/projectIdentifier.ts`；`apps/server/src/routers/lambda/project.ts` zod | ID `^prj_[0-9A-Za-z]{12}$`；slug 3 段式小写/数字/单个 `-`/`_`、≤100；identifier trim+大写后 3–6 位；API 用 `^[A-Z][A-Z0-9]{2,5}$`（store 只按 3–6 位归一化） |
| `CanEditProjects`、`CanManageProjectMembers`、`ResolveProjectRole` | `apps/server/src/routers/lambda/project.ts` `projectWriteProcedure`；`ProjectModel.getPermissions/membersManageable`；`services/acceptanceReview/projectAccess.ts` | 活跃 workspace 角色的 owner/admin/member 可编辑，viewer 只读；项目成员覆盖管理需创作者或 workspace owner/admin；角色解析 override 优先并将 owner/admin 归一化为 admin |
| `IsProjectMemberRole`、`IsProjectWorkingDirectoryPermission` | `packages/types/src/project/index.ts:41-60` | project member 仅 `viewer/member/admin`；目录权限仅 `readOnly/readWrite` |

## Project 运营规则（LOBE-774）

- `site_origin.go`：`NormalizeSiteOrigin` / `NormalizeSiteOrigins` 逐条对齐
  `packages/utils/src/siteOrigin.ts`：仅 http/https、http 仅 loopback、拒绝 path/query/
  fragment/凭据、单层 `*.` 通配且必须位于可注册域（`x/net/publicsuffix` 含私有后缀，
  与 tldts `allowPrivateDomains:true` 对齐）、端口范围/默认端口归一化、去重保序；
  `InvalidSiteOriginError` 输出基线 `invalidOrigin:<index>:<reason>`。
- `project_ops_rules.go`：completion decision 校验、`CanRequestProjectCompletion`
  （active/paused）、`CanReopenProject`（completed/archived + completed review）、
  `CanWriteProjectContent`（project admin/member）、`CanManageProjectBindings`
  （project admin，或非 viewer 的项目创建者）、`IsProjectSiteIDValid`
  （`psite_<12>`）与 role/responsibility 文本上限（100/1000）。
