# workspace/app — 应用层编排

- `lifecycle_service.go`：邀请接受、成员移除/离开与 workspace 删除的应用层包装（L3-C）。
- `project_service.go`（LOBE-759）：`ProjectService` 应用层门面，按 `Actor`（UserID +
  WorkspaceID）构造 per-request `ProjectStore` / `ProjectMemberStore` /
  `ProjectWorkingDirectoryStore` / `ProjectEnvironmentStore`，注入共享 clock，并暴露
  项目、成员、工作目录、环境链接的全部用例。它不把 SQL 或 Connect 错误透传给调用方；
  handler 只做协议校验/映射。`WithClock` 同时作用于 `LifecycleService` 与 `ProjectService`。
- 事务边界与权限前移保留在各 store 内（见 `../store/README.md` §7）。
