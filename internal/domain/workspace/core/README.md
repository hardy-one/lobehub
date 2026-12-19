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
