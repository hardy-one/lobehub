> **历史快照**：本文记录 LOBE-750 交付当时的装配状态；当前 `PluginService` / `SkillService` 已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/integration/api/README.md` 为准；历史门禁证据与数字保持原样。

# LOBE-750（L3 integration 域 C）交付报告

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-plugin-skill-c`
- 分支：`refactor/native-layer3-integration-plugin-skill-c`（未 push）
- 主线基线 SHA：`2d31a0f26ad5fedc5074e122c8bdb5b3cf0d1ebc`
  - `git log --oneline -2`：

    ```text
    78dd9e2edbd ✨ feat(integration): add plugin and agent skill stores and APIs (LOBE-750)
    2d31a0f26ad 🔀 merge(edge): integrate Layer 3 edge cmd core (LOBE-743)
    ```

- 交付实现 commit：
  `78dd9e2edbd73af89f7ab94af4f6c5b478a44016`
  `✨ feat(integration): add plugin and agent skill stores and APIs (LOBE-750)`
- 本交付报告随后以 docs commit 落在同一分支；分支 HEAD 以 `git log -1` 为准。
- 范围：
  - 新增独立 proto：`proto/lobehub/v1/integration/plugin.proto`（`PluginService` 6 RPC）与
    `proto/lobehub/v1/integration/skill.proto`（`SkillService` 11 RPC），不改既有
    `integration.proto` 与其他 integration service。
  - 新增 `internal/domain/integration/{core,store,app,api}` 域 C 实现、真实 PostgreSQL 测试与 README 更新。
  - 覆盖表：`public.user_installed_plugins`、`public.agent_skills`、
    `public.agent_skill_versions`、`public.agent_skill_bindings`，并校验
    `public.agents` / `public.users` / `public.workspaces` 作用域引用。
  - **目录/标签缺口说明**：冻结 `db/schema.sql` 不存在历史 `public.plugins` /
    `public.plugins_tags`（已在既有迁移删除），按“以基线与 schema 实际支持为准”不新建表；
    proto 注释与 README 均明确目录/标签留给外部 MarketService。

## 2. 新增/修改文件

- Proto 与生成物：
  - `proto/lobehub/v1/integration/{plugin,skill}.proto`
  - `gen/go/lobehub/v1/integration/{plugin,skill}{,_grpc}.pb.go`
  - `gen/go/lobehub/v1/integration/integrationv1connect/{plugin,skill}.connect.go`
  - `gen/ts/lobehub/v1/integration/{plugin,skill}_{pb,connect}.ts`
  - `gen/rust/lobehub/v1/integration/lobehub.v1.integration{,.tonic}.rs`（Rust 单包文件追加新服务）
- Core：
  - `core/catalog_rules.go`（plugin/skill 字段校验、分页、`enabled` 推导、Composio 合并/脱敏、
    行管理权限与 identifier 生成）
  - `core/catalog_rules_test.go`
- Store：
  - `store/catalog_records.go`
  - `store/plugin_store.go`、`store/plugin_store_test.go`
  - `store/skill_store.go`、`store/skill_version_store.go`、`store/skill_binding_store.go`、
    `store/skill_store_test.go`
  - `store/errors.go`（新增 plugin/skill sentinels 与唯一约束映射）
  - `store/fixtures_test.go`（清理新表）
- App：
  - `app/plugin_service.go`、`app/skill_service.go`
  - `app/errors.go`（新增 sentinel 映射）、`app/app_test.go`
- API：
  - `api/plugin_handler.go`、`api/skill_handler.go`、`api/catalog_mapping.go`
  - `api/plugin_handler_test.go`、`api/skill_handler_test.go`
  - `api/support_test.go`（新 handler 挂载/客户端）、`api/fixtures_test.go`
- 文档：`internal/domain/integration/README.md` 与 `{core,store,app,api}/README.md`。

## 3. 基线 file:line 映射

基线 checkout：`/home/hardy/Workspace/LobeHub/lobehub`（冻结 `5270b46b30a`）。

| 基线对象 | 基线 file:line | 本实现 |
| --- | --- | --- |
| `user_installed_plugins` schema | `db/schema.sql:5165-5177`（PK `:8109-8113`） | `store/plugin_store.go:25-401`；proto `plugin.proto:11-88`；API `api/plugin_handler.go:17-347` |
| `PluginModel` | `packages/database/src/models/plugin.ts:9-228`（create `:30`、delete `:64`、deleteOwned `:76`、query `:142`、findById `:205`、update `:222`） | `store/plugin_store.go:113-401`；`app/plugin_service.go:73-330` |
| `pluginRouter` | `apps/server/src/routers/lambda/plugin.ts:28-49`（getPlugins `:29`、removePlugin `:35`） | `app/plugin_service.go:106-330` + `api/plugin_handler.go:53-347` |
| `assertWorkspaceRowManageable` / Composio helpers | `apps/server/src/routers/lambda/_helpers/assertWorkspaceRowManageable.ts:13-38`；`composioProjection.ts:44-56`；`plugin.ts`（历史 withServerComposio） | `core/catalog_rules.go:173-211`（manageability、`MergeServerComposioParams`、`SanitizePluginCustomParams`）；`app/plugin_service.go:166-330` |
| `agent_skills` / `agent_skill_versions` / `agent_skill_bindings` schema | `db/schema.sql:1209-1271`、唯一索引 `:10117,10145,10187,10208,10222` | `store/skill_store.go`、`skill_version_store.go`、`skill_binding_store.go`；record 类型 `store/catalog_records.go:39-197` |
| `AgentSkillModel` | `packages/database/src/models/agentSkill.ts:63-278`（create `:92`、findById `:102`、findByIdentifier `:111`、findByName `:155`、findAll `:165`、update `:212`、delete `:262`） | `store/skill_store.go:184-572`；`app/skill_service.go:237-421` |
| `AgentSkillRegistryModel` | `packages/database/src/models/agentSkillRegistry.ts:109-548`（createOwned `:197`、publishVersion `:235`、insertVersion `:350`、promoteToLibrary `:374`、deleteOwned `:399`、listVersions `:436`、findVersion `:453`、bind `:475`、unbind `:528`、listBindings `:543`） | `store/skill_store.go:351-446`；`store/skill_version_store.go:121-298`；`store/skill_binding_store.go:80-298`；`app/skill_service.go:138-234,427-619` |
| `agentSkillsRouter` | `apps/server/src/routers/lambda/agentSkills.ts:267-654`（create `:270`、delete `:280`、getById `:439`、list `:572`、search `:631`、update `:637`） | proto `skill.proto:24-72` + `app/skill_service.go:138-507` + `api/skill_handler.go:41-487` |
| `agentSkillRegistryRouter` | `apps/server/src/routers/lambda/agentSkillRegistry.ts:75-133`（createSkill `:76`、getSkill `:95`、listSkills `:99`、updateSkill `:103`） | proto `skill.proto:24-72` + `app/skill_service.go:138-619` + `api/skill_handler.go:41-487` |
| `skill.ts` types/helpers | `packages/types/src/skill/index.ts:105-131`；`packages/const/src/skill.ts:31`；`services/skillManagement/frontmatter.ts:27-73`（`validateSkillName`） | `core/catalog_rules.go:183-281`；`app/skill_service.go:120-136` |
| `userSkill.ts` | `packages/database/src/models/userSkill.ts`（基于 `documents`/`files` 用户技能库） | **不在本交付范围**：schema 为 documents/files 跨域，README 缺口说明；本交付只覆盖 `agent_skills` 注册表/版本/绑定 |

## 4. 验收命令原始输出

### 4.1 `go test -p 1 -count=1 ./internal/domain/integration/...`（exit 0）

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	44.552s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.052s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.011s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	29.709s
TEST_EXIT=0
```

### 4.2 `go vet ./...`（exit 0）

```text
command: go vet ./...
output: (empty)
VET_EXIT=0
```

### 4.3 `golangci-lint run ./internal/domain/integration/...`（exit 0）

```text
0 issues.
LINT_EXIT=0
```

（lint 二进制复用相邻主线 worktree `lobehub-native-rewrite/.tools/bin/golangci-lint` v2.16.0。）

### 4.4 双构建（exit 0）

```text
$ go build ./...
BUILD_EXIT=0
$ CGO_ENABLED=0 go build ./...
CGO0_BUILD_EXIT=0
```

### 4.5 `make gen-check`（exit 0，实现 commit 后执行）

```text
$ make gen-check
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
```

（工具 PATH 复用相邻主线 worktree 的 `.tools/bin`、`.tools/cargo/bin` 与
`tools/ts/node_modules/.bin`，版本与 Makefile 固定版本一致。）

### 4.6 临时库清理与基线库保留

```text
$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_integration_%' ORDER BY 1"
(empty)
$ docker exec lobe-postgres psql -U postgres -tAc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
DB_CHECK_EXIT=0
```

### 4.7 Worktree 状态

```text
$ git status --short
(交付报告提交后为空)
$ git branch --show-current
refactor/native-layer3-integration-plugin-skill-c
$ git rev-parse 78dd9e2edbd73af89f7ab94af4f6c5b478a44016
78dd9e2edbd73af89f7ab94af4f6c5b478a44016
```

## 5. 真实 PG 测试覆盖

- `store/plugin_store_test.go`
  - personal `Install` upsert/时间戳保留、legacy `agent-eval` 隔离重命名、
    `Get`/`List` 过滤（type/source/identifier+manifest 查询）/分页/total、跨用户隔离、
    三态 `Update` 清空、单行/全量 `Delete`、负分页参数、nil DB、canceled context；
  - workspace 跨成员行、Get 自身优先、按 owner 行精确更新、单行与全 workspace 删除、
    其他 workspace 隔离、personal 与 workspace 同 identifier 迁移。
- `store/skill_store_test.go`
  - 库技能创建/ID 与名称唯一冲突/同作用域与跨用户隔离、workspace public/private 可见性、
    查询/过滤/分页、三态 patch 与清空、空 patch/清空 manifest 拒绝、Delete；
  - agent 自有技能初始版本、agent 可用性与 visibility 镜像、raw public 仍受私有 agent
    可用性隐藏、库列表排除、带 agent/owned-only 列表、外部 agent 引用拒绝；
  - 版本首次发布、base 校验/陈旧 `ErrSkillVersionStale`、description 保留/更新、版本列表
    与单版本读取、跨用户隐藏；绑定 latest↔pinned 原地更新、缺失版本/错误策略拒绝、
    agent-owned 与非可见技能拒绝、解绑幂等、workspace 共享绑定、跨作用域已有绑定冲突
    `ErrSkillBindingConflict`、删除技能级联版本与绑定。
- `core/catalog_rules_test.go`
  - plugin/skill 字段校验、分页边界、`enabled` 推导/合并、Composio 客户端块丢弃/服务端块
    保留/foreign `redirectUrl` 脱敏且不修改入参、personal/workspace 行管理权限、
    `BuildAgentSkillIdentifier`。
- `app/app_test.go`
  - 新增 store sentinel 到 app kind/安全消息的映射（含 `ErrSkillVersionStale` →
    `FailedPrecondition`）。
- `api/plugin_handler_test.go`
  - 6 RPC 的 missing actor / anonymous / nil DB；personal 安装/重装/更新/清空/启停/卸载、
    client Composio 丢弃与服务端块保留、过滤分页与非法参数、跨用户隔离；workspace 成员
    共享 list、Get 优先自有、owner patch teammate 行、owner 全量卸载、member 仅自删、
    viewer 写拒绝、跨 workspace 隔离、foreign `redirectUrl` 脱敏。
- `api/skill_handler_test.go`
  - 11 RPC 的 missing actor / anonymous / nil DB；库技能自动 `skl_` ID/identifier、CRUD/
    selector 冲突/三态 patch/列表过滤分页/非法参数；agent 自有技能初始版本、名称校验、
    agent 上下文 name 择优、owned_only、跨 agent/跨作用域隔离；workspace 可见性、行管理
    权限（创建者/owner vs member/viewer）、owner patch teammate 行；版本发布/陈旧
    `FailedPrecondition`/列表/读取/跨用户隐藏；绑定 latest↔pinned、缺失版本、agent-owned
    拒绝、解绑幂等、workspace 绑定、viewer 拒绝与 DeleteSkill 级联。

## 6. 差异与缺口

- **Plugin 目录/标签**：冻结 schema 无 `plugins` / `plugins_tags` 表，不新建本地表、
  不提供目录/标签 RPC；外部 MarketService 负责。交付仅覆盖
  `user_installed_plugins` 元数据/安装/启停/卸载。
- 不实现真实插件代码拉取/校验/执行、MCP 远程服务器连接/elicitation/工具调用、Composio
  OAuth、connector 迁移与镜像投影清理；`PluginService` 仅持久化元数据与参数。
- `PluginService` 未实现 `PluginModel.query({forClient})` 对 teammate private connector
  的投影过滤与 `deleteComposioProjection*` / `deleteComposioMirrors`（运行期装配层）；
  仅落实 client Composio 块不覆盖与 foreign `redirectUrl` 脱敏。
- `SkillService` 不实现 `userSkill.ts` 的 `documents` / `files` 用户技能库、ZIP 打包/上传/
  CAS、资源文件读取、GitHub/Market 导入更新、脚本执行、模型注入或 `draftDocumentId` /
  `forkedFrom` 写入路径。
- 不镜像 `AgentSkillRegistryModel` 同一 operation 内原地修订同一版本的优化；每次
  `PublishSkillVersion` 追加新版本（仍强制 base_version 乐观锁，保留不可变历史）。
- 不实现 agent `edit` 细粒度 resource-permission 矩阵（`agent:update` / 跨域 agent
  编辑器授权），只做 workspace 角色 + 创建者/owner 行管理 + owning agent 可用性检查；
  `promoteToLibrary` / `syncOwnedVisibility` / `deleteOwned` 的跨域级联未暴露。
- 未挂载到 `edge/server` / `cmd/lobe-core`（由后续装配任务完成）；不改既有 Node 源码、
  `packages/**` 或数据库迁移。
