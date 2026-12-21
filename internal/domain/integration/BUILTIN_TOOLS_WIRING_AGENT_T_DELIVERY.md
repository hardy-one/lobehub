# LOBE-808 交付报告：第二批 Builtin Tools 真实领域/PG 适配器与组合根

## 基线与提交

- 主线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 基线 HEAD：`c00222018c004d63433e8b76f6635ab235ab3723`
  （`📝 docs(integration): record Layer 3 batch 13 integration and gates (LOBE-807)`）
- 行为冻结基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-wiring-agent-t`
- 交付分支：`refactor/native-layer3-integration-tools-wiring-agent-t`
- 实现 commit：`a6c2af58db8b81909565ec93ff8fb7f225464474`
  （`✨ feat(integration): wire real adapters for second builtin tool batch (LOBE-808)`）
- 本报告以 docs commit 落在同一分支；最终 HEAD 以 `git log -1` 为准。
- 未 push；交付时 `git status --porcelain` 为空；无 `lobe_native_*` 临时库残留。

## 交付范围

将 LOBE-801 交付的第二批 12 个工具包（`work`、`agent-builder`、`agent-documents`、
`agent-management`、`agent-signal` 四模式、`group-agent-builder`、`group-management`、
`lobe-agent`、`skills`、`skill-store`、`skill-maintainer`、`project`）从 fake ports
推进到真实领域/PG 适配器，并接入 `internal/domain/integration/tools/wiring` 组合根。

未修改任何既有工具 manifest 与执行器动作语义（`internal/domain/integration/tools/*.go`
零改动）；未新增 ConnectRPC/proto；未接 gateway/外部网络；未实现未支持动作。

## 真实适配器与领域服务映射

适配器按限界上下文落在各域 `wiring` 包，跨域只经端口或组合根注入，不直接导入其他域
`store`/`app`（符合 `depguard` 边界规则）：

| Port | 适配器 | 复用的领域能力 / PG 表 |
| --- | --- | --- |
| `tools.WorkPort` | `workspace/wiring.NewWorkAdapter`（`tool_work.go`） | `WorkStore`（`works`、`work_versions`；资源唯一、版本追加、软删、project/goal 引用保护）；新增 `WorkStore.FindByResource` / `WorkStore.IsReferenced` |
| `tools.ProjectPort` | `workspace/wiring.NewProjectAdapter`（`tool_project.go`） | `ProjectStore` / `ProjectWorkingDirectoryStore`（`projects`、`project_working_directories`、`environments`、`project_environments`）；新增 `ProjectStore.GetEnvironmentConfig` / `UpdateEnvironmentConfig`；注入 `conversation/wiring.NewProjectTopicAdapter`（`topics.metadata` 待切换目标）与 `integration/wiring.NewDeviceAdapter`（`devices`） |
| `tools.AgentBuilderPort` | `agent/wiring.NewAgentBuilderAdapter`（`agent_config.go`） | `AgentService` / `AgentStore`（`agents` CRUD、编辑/删除权限、workspace viewer 拒绝）；`model/wiring.ProviderCatalog`（`ai_providers`/`ai_models`）；`integration/wiring.PluginAdapter`（`user_installed_plugins`） |
| `tools.AgentManagementPort` | `agent/wiring.NewAgentManagementAdapter`（`agent_management_adapter.go`） | 同上 + `AgentService.DuplicateAgent/DeleteAgent/ListAgents` |
| `tools.AgentDocumentsPort` | `agent/wiring.NewAgentDocumentsAdapter`（`tool_agent_documents.go`） | `AgentDocumentStore`（`agent_documents` 联表 `documents`）；新增 `ParentID` 过滤与 `CountChildrenByParent`；`parent_id` 树移动循环保护、withChildren 递归软删、workspace 角色写守卫 |
| `tools.AgentSignalPort` | `integration/tools/wiring.newAgentSignalAdapter`（`agent_signal_adapter.go`） | 组合 `integration/wiring.SkillsAdapter`（`agent_skills`/`agent_skill_versions`）、`knowledge/wiring.MemoryAdapter`（`user_memories*`）与 `agent/wiring.AgentSignalProposalAdapter`（`briefs`） |
| `tools.GroupAgentBuilderPort` | `agent/wiring.NewGroupAgentBuilderAdapter`（`tool_group_agent_builder.go`） | 新增 `agent/store.ChatGroupStore`（`chat_groups`、`chat_groups_agents`）；`AgentService`；注入 provider/plugin/market 端口 |
| `tools.GroupManagementPort` | `agent/wiring.NewGroupManagementAdapter`（`tool_group_management.go`） | `ChatGroupStore` 群组/成员校验后转发可选 `GroupDispatchRuntime`（AgentRuntime 延后） |
| `tools.LobeAgentPort` | `integration/tools/wiring.newLobeAgentAdapter`（`lobe_agent_adapter.go`） | `knowledge/wiring.PlanDocumentAdapter`（`documents` 中 `agent/plan`）、`conversation/wiring.TopicDocumentAdapter`（`topic_documents`）、计划 metadata.todos；运行期动作走可选端口 |
| `tools.SkillsPort` | `integration/wiring.NewSkillsAdapter`（`skills_adapter.go`） | `SkillService` / `SkillStore`（`agent_skills`、`agent_skill_versions`、资源文件、版本发布）；可选 `SkillRunner` |
| `tools.SkillStorePort` | `integration/wiring.NewSkillStoreAdapter`（`skills_adapter.go`） | 仅可注入 `SkillMarket`；缺省 fail-closed `unavailable` |
| `tools.SkillMaintainerPort` | `integration/wiring.NewSkillMaintainerAdapter`（`skills_adapter.go`） | `SkillService` 管理技能列表/读取/创建/发布/重命名；`agent/wiring.SkillDocumentAdapter` 处理 `sourceAgentDocumentId` 元数据更新与软删 |

### 新增/扩展的领域持久化能力

- `agent/store/chat_group_store.go`：`chat_groups` / `chat_groups_agents` 的作用域、可见性、
  workspace 成员/编辑守卫、成员角色/顺序、supervisor 保护、builtin/virtual 成员规则。
- `agent/store/self_review_store.go`：`briefs` 中 `trigger='agent-signal:nightly-review'` 的
  proposal 读取/创建/更新（metadata 路径
  `metadata.agentSignal.nightlySelfReview.selfReviewProposal`）。
- `agent/store/agent_document_store.go`：`ParentID` 列表过滤与 `CountChildrenByParent`。
- `workspace/store/project_environment_config.go`：项目单环境
  `environments.configuration` 读取与更新（懒创建 environment + `project_environments` 默认链接）。
- `workspace/store/work_lookup.go`：`FindByResource`（link 幂等复用）与 `IsReferenced`
  （project_works / goal_node_work_versions 引用保护）。
- `conversation/wiring/topic_support.go`：`topic_documents` 关联端口 + topic 项目绑定/待切换
  metadata 更新端口。
- `knowledge/wiring/plan_document.go`：`agent/plan` 文档创建/读取/按 topic 查找/更新。
- `model/wiring/provider_catalog.go`：工作区/个人作用域的启用 provider 与 chat 模型目录读取。
- `integration/wiring/device_adapter.go` / `plugin_adapter.go`：设备可选目录与已安装插件解析/补装。

## 可组合组合根（`internal/domain/integration/tools/wiring`）

保留既有首批六工具行为：

- `NewBuiltinDependencies(db, opts...)`、`NewBuiltinTools(db, opts...)`、`NewRegistry(db, opts...)`
  仍只构造首批六工具（`lobe-calculator`、`lobe-knowledge-base`、`lobe-user-memory`、
  `lobe-message`、`lobe-task`、`builtin-goal`），参数与返回保持不变。

新增可组合构造：

- `SecondBatchDependencies`：12 个真实端口集合。
- `NewSecondBatchDependencies(db, opts...)`：`db == nil` 或任一必需适配器为空时返回错误。
- `NewSecondBatchBuiltinTools(db, opts...)`：构造 15 个第二批工具
  （12 个包 + `agent-signal` 四模式）。
- `NewSecondBatchRegistry(db, opts...)`：注册 15 个第二批工具。
- `NewAllBuiltinTools(db, opts...)` / `NewAllRegistry(db, opts...)`：首批 6 + 第二批 15，
  共 21 个 canonical 工具；legacy alias `lobe-skills` 等经 Registry 解析。
- 可注入延后端口（缺省 fail-closed，不注册假实现）：
  - `WithAgentMarketToolSearcher(agentwiring.MarketToolSearcher)`
  - `WithAgentCallRuntime(agentwiring.AgentCallRuntime)`
  - `WithGroupDispatchRuntime(agentwiring.GroupDispatchRuntime)`
  - `WithSkillRunner(integrationwiring.SkillRunner)`
  - `WithSkillMarket(integrationwiring.SkillMarket)`
  - `WithLobeAgentRuntime(LobeRuntimePorts)`
  - `WithLiteXMLNodeEditor(agentwiring.LiteXMLNodeEditor)`

## 逐工具动作覆盖、延后项与差异

### 1. `lobe-work`（3/3 真实 PG）

- `createWork`、`updateWork`、`deleteWork` 全部落 PG（`works`/`work_versions`）。
- collection 的 `items`/`coverImage`/`imageCount`/`agentEditable` 写入 metadata；
  link 以 `user:topic:url` 作为 `resource_id`，重复创建追加版本而非重复卡片；
  update 追加 `updated` 版本；delete 软删并检查 `project_works`/goal 版本引用。
- 差异：未解析 generationId/fileId 到真实文件 URL；`OriginTopicID` 对应 topic 必须存在
  （`work_versions.topic_id` FK），无效 topic 返回 `not_found`。

### 2. `lobe-agent-builder`（4/5 真实 PG，1 延后）

- `getAvailableModels`：读 `ai_providers`/`ai_models`，按 scope 过滤启用 chat 模型，
  总量上限 20，provider 排序 `lobehub` 优先。
- `installPlugin`：确保 `user_installed_plugins` 记录存在并写入 `agents.plugins`。
- `updateConfig`：更新 `agents` 的 model/provider/chatConfig/params/plugins/openingMessage/
  openingQuestions/systemRole/avatar/description/name/tags/title；清空 systemRole 时清
  editorData；`togglePlugin` 增删插件并校验/补装；返回 updatedFields/previous/new。
- `updatePrompt`：更新 `system_role`，支持清空。
- 延后：`searchMarketTools` 经 `MarketToolSearcher`，缺省 `unavailable`。

### 3. `lobe-agent-documents`（10/11 真实 PG，1 延后）

- 真实 PG：`createDocument`、`readDocument`、`replaceDocumentContent`、`removeDocument`
  （withChildren 递归软删）、`renameDocument`、`copyDocument`、`createFolder`（同父同名复用）、
  `moveDocuments`（循环保护、moved/unchanged/failed）、`listDocuments`（limit/offset/
  parentId/sourceType/titleContains/childCount）、`updateLoadRule`（写入 `policy.loadRule`）。
- 角色/作用域：workspace viewer 拒绝所有写操作；读要求活跃成员；无 Agent scope 返回
  `failed_precondition`。
- 延后：`modifyNodes` 依赖 Lexical/LiteXML 无头编辑器 worker，经 `LiteXMLNodeEditor`，
  缺省 `unavailable`。
- 差异：不生成 Lexical `editor_data`/LiteXML 快照，`readDocument` 的 XML 格式回退到
  文档内容文本；`currentTopic` 列表在分页后按 metadata.topicId 过滤；`renameDocument`
  仅改 title 不改 filename。

### 4. `lobe-agent-management`（8/10 真实 PG，2 延后）

- 真实 PG：`createAgent`、`updateAgent`、`deleteAgent`、`getAgentDetail`、
  `duplicateAgent`、`installPlugin`、`updatePrompt`、`searchAgent`（`user`/`all` 本地范围）。
- 延后：`searchMarketTools` 走 `MarketToolSearcher`；`callAgent` 在验证目标可见后走
  `AgentCallRuntime`；`searchAgent` 的 `source=market` 返回 `unavailable`。
- 权限：workspace viewer 写拒绝；`deleteAgent` 审批门保持 `required`；`installPlugin`
  审批门保持 `always`。

### 5. `agent-signal` 四模式（全部持久化动作真实 PG）

- 资源：`listManagedSkills`、`getManagedSkill`、`createSkillIfAbsent`（幂等）、
  `replaceSkillContentCAS`（baseSnapshot contentHash/version 校验，stale 返回
  `skipped_stale`）、`writeMemory`（写 `user_memories*` 上下文记忆）。
- Proposal：`listSelfReviewProposals`、`readSelfReviewProposal`、
  `createSelfReviewProposal`（同 key pending/expired/stale 刷新，其余新建）、
  `refreshSelfReviewProposal`、`supersedeSelfReviewProposal`、
  `closeSelfReviewProposal`；状态写入 `briefs.metadata.agentSignal.nightlySelfReview.
  selfReviewProposal`。
- Artifact：`recordSelfReviewIdea`、`recordReflectionIdea`、`recordSelfFeedbackIntent`
  保持工具既有“无持久副作用、回显输入”语义。
- `agent-signal-review` 保持 `Scope.OperationID` 前置条件；skill-management 模式不暴露
  `writeMemory`。

### 6. `lobe-group-agent-builder`（13/14 真实 PG，1 延后）

- 真实 PG：`getAgentInfo`、`searchAgent`、`createAgent`、`createGroup`（可选 supervisor
  虚拟 agent + membership）、`batchCreateAgents`、`inviteAgent`、`removeAgent`（保护
  supervisor）、`getAvailableModels`、`installPlugin`（按 scope agent 或组 supervisor）、
  `updateConfig`（默认 supervisor）、`updateAgentPrompt`、`updateGroup`、
  `updateGroupPrompt`。
- 延后：`searchMarketTools` 经 `MarketToolSearcher`。
- 差异：group 与 agent/membership 跨 store 非事务，失败时仅尝试删除新建 agent 做补偿；
  builtin/virtual 成员规则按 `ChatGroupStore` 校验。

### 7. `lobe-group-management`（成员校验真实 PG，调度延后）

- `speak`、`broadcast`、`executeAgentTask`、`executeAgentTasks` 均先校验群组可见、
  成员存在且 enabled，再转发可选 `GroupDispatchRuntime`；缺省返回 `unavailable`。
- `vote` 保持工具既有 `failed_precondition`（提示改用 broadcast）。
- 未实现 K=N barrier、supervisor resume 等运行期编排。

### 8. `lobe-agent`（5/10 真实 PG，5 延后）

- 真实 PG：`createPlan`（`documents` `file_type='agent/plan'`、`source='lobe-agent:<topic>'`、
  workspace 下 private，并关联 `topic_documents`）、`updatePlan`、`createTodos`、
  `updateTodos`、`clearTodos`（todos 持久化于计划文档 metadata，支持
  add/update/remove/complete/processing 与 completed/all 清理）。
- 延后：`analyzeMedia`、`askUserQuestion`、`callSubAgent`、`cancelSubAgent`、`vent`
  分别经 `LobeMediaAnalyzer`、`LobeUserQuestioner`、`LobeSubAgentRuntime`、
  `LobeVentRecorder`，缺省 `unavailable`。
- 差异：todos 需要已有 plan，否则 `failed_precondition`；连续 todo 调用暂停限流留待
  runtime；`createPlan` 若 topic 关联失败不回滚已创建 plan 文档。

### 9. `builtin-skills`（6/10 真实 PG，4 延后）

- 真实 PG：`activateSkill`、`readReference`、`listSkills`、`getSkill`、`createSkill`、
  `updateSkill`（`agent_skills`、`agent_skill_versions`、资源 files 与版本发布）。
- 延后：`runCommand`、`getCommandOutput`、`execScript`、`exportFile` 经 `SkillRunner`，
  缺省 `unavailable`；不启动进程。
- 差异：skill 资源以 `agent_skill_versions.resources` 内嵌内容保存；命令/shell 会话状态
  不在 Go 侧实现。

### 10. `lobe-skill-store`（全部延后，不发网络）

- `searchSkill`、`importFromMarket`、`importSkill` 全部经可选 `SkillMarket`；缺省
  `unavailable`。无外网/市场请求。

### 11. `lobe-skill-maintainer`（5/5 真实 PG）

- `listSkills`、`getSkill`、`createSkill`、`replaceSkillIndex`、`renameSkill` 使用
  registry 管理技能（`agent_skills` + 版本）；`sourceAgentDocumentId` 通过
  `SkillDocumentAdapter` 更新 metadata（`agentSignal.convertedToSkillId`、
  `hintIsSkill=false`）并软删源文档。
- 差异：旧式 `skills/bundle` 文档技能不迁移、不列出（registry 为权威）；`renameSkill`
  仅更新 registry name/manifest.title，不重写正文 frontmatter。

### 12. `builtin-project`（8/8 真实 PG）

- 真实 PG：`listRunners`、`getEnvironment`、`updateEnvironment`、`addRunner`、
  `removeRunner`、`reorderRunners`、`switchRunner`、`switchToPersonalDevice`。
- 复用 `ProjectStore`、`ProjectWorkingDirectoryStore`、`ProjectStore` 环境配置方法、
  `DeviceAdapter`（`devices`）与 `ProjectTopicAdapter`（`topics.metadata`：
  `pendingProjectWorkingDirectoryId`、`pendingPersonalDeviceMove`）。
- 权限：workspace viewer 拒绝环境更新等写操作；`addRunner` 拒绝 workspace 下的个人设备；
  `switchToPersonalDevice` 仅接受个人设备。
- 差异：无 device gateway `statPath` 探测，设备在线状态按 `last_seen_at` 5 分钟窗口推断；
  sandbox runner 固定排在末尾，不持久化 sandbox 排序；`reorderRunners` 仅持久化设备目录
  的 `sort_order`。

## 真实 PG 集成测试

测试位于 `internal/domain/integration/tools/wiring`，使用
`internal/domain/integration/internal/pgtest`，临时库前缀
`lobe_native_integration_tools_wiring_`，Goose 全量迁移，退出时 DROP 并校验同前缀无残留；
不触碰 `lobechat_test_hl`：

- `second_batch_work_project_pg_test.go`
  - 构造器 fail-closed、`NewRegistry` 仍为 6、`NewSecondBatchRegistry` 15、
    `NewAllRegistry` 21、legacy `lobe-skills` alias。
  - Work：create collection/link、link 幂等版本、update、delete、NotFound、
    跨 workspace 拒绝、参数校验。
  - Project：list/get/update environment、add/reorder/switch/remove runner、
    switchToPersonalDevice、viewer 拒绝、NotFound、非法路径。
- `second_batch_agent_pg_test.go`
  - Agent Builder/Management：create/get/update/search/duplicate/delete、
    provider 模型、installPlugin（含补装与 agent.plugins）、updatePrompt、
    searchMarketTools/callAgent unavailable、viewer 拒绝、NotFound、审批门、参数校验。
  - Agent Documents：create/list/read/replace/rename/folder/copy/move/loadRule/
    remove(withChildren)、modifyNodes unavailable、NotFound、viewer 写拒绝、
    缺 Agent scope 前置、参数校验。
- `second_batch_group_signal_pg_test.go`
  - Group Agent Builder：createGroup 审批门与 supervisor、getAgentInfo、searchAgent、
    createAgent/batchCreateAgents/invite/remove、getAvailableModels、installPlugin、
    updateConfig/updateAgentPrompt/updateGroup/updateGroupPrompt、market unavailable、
    viewer 拒绝、NotFound、参数校验。
  - Group Management：成员校验、缺运行时 unavailable、注入 runtime 后 speak/broadcast/
    executeAgentTask(s) 转发、非成员 NotFound、缺群组 NotFound、`vote` 未实现、
    参数校验。
  - Agent Signal：管理技能 list/get/createIfAbsent/CAS（含 stale）、writeMemory、
    proposal create/list/read/refresh/supersede/close、superseded/dismissed 状态落库、
    NotFound、review 缺 OperationID 前置、参数校验。
- `second_batch_lobe_skills_pg_test.go`
  - Lobe Agent：plan 创建/审批/关联/更新、todos 创建/更新/清理、运行期动作 unavailable、
    缺 topic/plan 前置、参数校验。
  - Skills：create/list/get/readReference/activate/update、命令/脚本/输出/导出 unavailable、
    viewer 拒绝、NotFound、参数校验。
  - Skill Store：全部动作 unavailable、未认证拒绝、非法 URL 参数校验。
  - Skill Maintainer：create/list/get/replace/rename、源文档转技能（metadata + 软删）、
    NotFound、参数校验。

## 差异与缺口汇总

- 未新增 ConnectRPC/proto/handler；未接 gateway/外部网络；未接 `cmd/lobe-core` 装配。
- 以下动作经显式端口延后且缺省 fail-closed，不伪装实现：
  AgentRuntime `callAgent`、Group dispatch（speak/broadcast/executeAgentTask(s)）、
  marketplace 工具/agent/skill 搜索与导入、skill sandbox 命令/脚本/导出、
  media analysis、structured user question、sub-agent、vent、LiteXML `modifyNodes`。
- 未实现跨域事务：group 创建失败补偿有限；plan 与 topic_documents 关联失败不回滚文档；
  skill 创建后源文档转换失败会返回错误但已创建技能保留。
- 未迁移旧式 `skills/bundle` 文档技能；Agent Documents 不写 Lexical editorData/LiteXML；
  `currentTopic` 列表分页后过滤。
- Project 不调用 device gateway 的路径可达性探测，在线状态用 `last_seen_at` 窗口近似；
  sandbox runner 排序不持久化；Work 删除不检查 `agent_delivery_works` 引用
  （仅在 workspace store 层检查 project/goal 引用）。
- 既有工具 manifest 与动作语义未改变。

## 门禁原始输出

完整 PATH：
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH`

```text
$ git rev-parse HEAD
a6c2af58db8b81909565ec93ff8fb7f225464474
$ go test -p 1 -count=1 ./internal/domain/integration/... ./internal/domain/agent/... ./internal/domain/workspace/...
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	19.101s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.091s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	22.391s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.050s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	11.268s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	17.487s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	20.963s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	20.548s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	5.093s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring	[no test files]
TEST_EXIT=0
$ go vet ./internal/domain/integration/... ./internal/domain/agent/... ./internal/domain/workspace/...
VET_EXIT=0
$ golangci-lint run ./internal/domain/integration/... ./internal/domain/agent/... ./internal/domain/workspace/...
0 issues.
LINT_EXIT=0
$ go build ./...
BUILD_EXIT=0
$ CGO_ENABLED=0 go build ./...
NO_CGO_BUILD_EXIT=0
$ make gen-check
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
```

临时库检查（输出为空）：

```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1;"
(no rows)
```

`make gen-check` 未产生 `gen/` 或 `internal/domain/identity/store` 变更；临时库均由
`pgtest.Run` 退出时 DROP 并校验同前缀无残留，未触碰 `lobechat_test_hl`。

## 工作区状态

- 分支 `refactor/native-layer3-integration-tools-wiring-agent-t`，基线
  `c00222018c004d63433e8b76f6635ab235ab3723`。
- 实现提交：`a6c2af58db8b81909565ec93ff8fb7f225464474`。
- 未 push；本报告以 docs 提交入库后工作区保持干净；无 `lobe_native_*` 临时库残留。
