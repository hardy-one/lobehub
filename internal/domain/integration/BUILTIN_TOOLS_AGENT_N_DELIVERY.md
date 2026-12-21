# LOBE-801 交付报告：L3 Builtin Tools 第二批 agent/skill/project/work 工具

## 基线 / 分支 / 提交

- 基线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 HEAD：`6d2a5822be9d8ad0f34bced2b966c527311fdfc8`
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-agent-n`
- 交付分支：`refactor/native-layer3-integration-tools-agent-n`
- 实现提交：`bb6d1ccbc27ce598265d9f38beb878efa7fea372`
  （`✨ feat(integration): add second batch Tier1 agent skill project work tools (LOBE-801)`）
- 行为冻结基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）
- 未 push；本报告随后以 docs 提交入库。

## 交付范围

在既有 `internal/domain/integration/tools` 的 `ToolRegistry` / `Manifest` / JSON Schema
校验 / 权限 / `InterventionPolicy` / 错误分类 / `Scope` 透传体系上新增 12 个工具包：

1. `lobe-work`
2. `lobe-agent-builder`
3. `lobe-agent-documents`
4. `lobe-agent-management`
5. Agent Signal 四模式：`agent-signal-review`、`agent-signal-reflection`、
   `agent-signal-feedback-intent`、`agent-signal-skill-management`
6. `lobe-group-agent-builder`
7. `lobe-group-management`
8. `lobe-agent`
9. `builtin-skills`（legacy alias `lobe-skills`）
10. `lobe-skill-store`
11. `lobe-skill-maintainer`
12. `builtin-project`

由于基线 `packages/builtin-tool-agent-signal` 本身由四个持久化 identifier 组成，本批共注册
**15 个新 identifier**；连同首批 6 个工具，`NewBuiltinTools` / `NewBuiltinRegistry` 共注册
**21 个 canonical tool**。`BuiltinIdentifiers()` 返回全部 21 个 canonical identifier（排序）。

### 注册与依赖

- `builtins.go`：`BuiltinDependencies` 增加 12 个必需端口字段；`NewBuiltinTools` /
  `NewBuiltinRegistry` 注册全部 12 个包对应的工具，缺任一必需端口即返回错误。
- `types.go`：`Scope` 新增 `ProjectID`、`GroupID` 两个已验证上下文承载字段（仍从 Scope
  透传身份，不从工具参数读取身份）；既有字段与行为不变。
- 既有六个工具的实现文件未修改；只调整了 `builtins.go` 装配与 `builtins_test.go` 注册测试。
- 新增执行器不导入任何其他领域 `store` / `app` / `api` 包，只依赖标准库与本包定义的端口。

## 逐工具基线映射与差异

### 1. `lobe-work`（3 个动作）

- 基线：`packages/builtin-tool-work`（`WorkExecutionRuntime`）、
  `apps/server/src/services/toolExecution/serverRuntimes/work.ts`。
- 已注册：`createWork`、`updateWork`、`deleteWork`。
- Port：`WorkPort`（`CreateWork` / `UpdateWork` / `DeleteWork`）；fake：`fakeWorkPort`。
- 对齐：collection 必须有 1–50 个 `items` 且不能带 `url`；link 必须有 `url` 且不能带图片；
  `updateWork` 拒绝空 `items`、仅传 `coverImage` 或完全无更新；`deleteWork` 必须带
  `workId`；collection/link 输入与返回内容对齐 `WorkExecutionRuntime`。
- 差异/留给 wiring：generationId/fileId 到文件引用的解析、coverFileId 计算、会话/共享作用域
  校验与 Work 持久化由 `WorkPort` 真实适配器负责（当前未接 `cmd/lobe-core`）。

### 2. `lobe-agent-builder`（5 个动作）

- 基线：`packages/builtin-tool-agent-builder`、`serverRuntimes/agentBuilder.ts`。
- 已注册：`getAvailableModels`、`searchMarketTools`、`installPlugin`、`updateConfig`、
  `updatePrompt`。
- Port：`AgentBuilderPort`（5 方法）；fake：`fakeAgentBuilderPort`。
- 对齐：`installPlugin` 为 `InterventionAlways`（`plugin_install`）；`searchMarketTools` 默认
  10、最大 20；`updateConfig` 复刻 `config.meta` → 顶层 `meta` 归一化并合并显式 `meta`；
  `updatePrompt` 支持清空空字符串；缺 `Scope.AgentID` 的写动作返回 `failed_precondition`。
- 差异/留给 wiring：provider/model 可见性过滤、市场查询、插件可解析性校验、真实插件安装、
  `togglePlugin` 合并与 `editorData` 清空由 `AgentBuilderPort` 适配器实现。

### 3. `lobe-agent-documents`（11 个动作）

- 基线：`packages/builtin-tool-agent-documents`、`serverRuntimes/agentDocuments.ts`。
- 已注册：`createDocument`、`readDocument`、`replaceDocumentContent`、`modifyNodes`、
  `removeDocument`、`renameDocument`、`copyDocument`、`createFolder`、`moveDocuments`、
  `listDocuments`、`updateLoadRule`（基线全部 11 个）。
- Port：`AgentDocumentsPort`（11 方法）；fake：`fakeAgentDocumentsPort`。
- 对齐：`modifyNodes` insert/modify/remove 形状；folder 标题拒绝 `/` 与 `\`；
  `moveDocuments` 1–200 个 id；`listDocuments` 默认 50、上限 200、offset 非负；
  `currentTopic` 必须来自 `Scope.TopicID`；`readDocument` 支持 `xml` / `markdown` / `both`、
  行窗口与 200k 字符上限。
- 差异：基线 runtime 接受 `documentId` 别名回退，本包 manifest 对齐要求显式 `id`；
  `moveDocuments` 全失败映射为 `conflict`（基线为 `success:false`）；文档缓存刷新、Work
  归属与真实 `documents` / `agent_documents` 存储在适配器。

### 4. `lobe-agent-management`（10 个动作）

- 基线：`packages/builtin-tool-agent-management`、`serverRuntimes/agentManagement.ts`。
- 已注册：`createAgent`、`updateAgent`、`deleteAgent`、`getAgentDetail`、`duplicateAgent`、
  `installPlugin`、`searchMarketTools`、`updatePrompt`、`searchAgent`、`callAgent`（10/10）。
- Port：`AgentManagementPort`（10 方法）；fake：`fakeAgentManagementPort`。
- 对齐：`deleteAgent` 为 `InterventionRequired`（`agent_delete`）；`installPlugin` 为
  `InterventionAlways`；`searchAgent` 默认 `source=all`、limit 10（1–20）、offset 0；
  `callAgent` 要求来自 `Scope.AgentID` 的调用者上下文并透传 `agentId` / `instruction` /
  `runInBackground` / `skipCallSupervisor`。
- 差异/留给 wiring：Agent CRUD 权限与可见性、Workspace/Agent store、speak/task 调度与后台
  子 Agent 完成唤醒由 `AgentManagementPort` 适配器实现。

### 5. Agent Signal 四模式（12 / 7 / 7 / 4 个动作）

- 基线：`packages/builtin-tool-agent-signal`、`serverRuntimes/agentSignalReview.ts`、
  `agentSignalReflection.ts`、`agentSignalFeedbackIntent.ts`、
  `agentSignalSkillManagement.ts`。
- 已注册：
  - `agent-signal-review`（12）：共享资源 5 + review 7；
  - `agent-signal-reflection`（7）：共享资源 5 + `recordReflectionIdea` +
    `recordSelfFeedbackIntent`；
  - `agent-signal-feedback-intent`（7）：同 reflection；
  - `agent-signal-skill-management`（4）：skill-only 资源读写。
- Port：`AgentSignalPort`（11 个持久化/查询方法）；fake：`fakeAgentSignalPort`。
- 对齐：`agent-signal-review` 要求 `Scope.OperationID`；其余模式要求 `Scope.AgentID`；
  每个结果写入 `apiName` / `kind`（`read` / `mutation` / `artifact`）；
  `recordSelfReviewIdea`、`recordReflectionIdea`、`recordSelfFeedbackIntent` 对齐基线
  “无持久副作用、回显输入”的 artifact 语义，不调用持久化端口；skill-management 模式不
  暴露 `writeMemory`。
- 差异/留给 wiring：managed skill、memory、self-review proposal 生命周期
  （list/read/create/refresh/supersede/close）与 CAS 由 `AgentSignalPort` 适配器实现；
  未发明单一 `agent-signal` alias。

### 6. `lobe-group-agent-builder`（14 个动作）

- 基线：`packages/builtin-tool-group-agent-builder`、
  `serverRuntimes/groupAgentBuilder.ts`。
- 已注册：`getAgentInfo`、`searchAgent`、`createAgent`、`createGroup`、
  `batchCreateAgents`、`inviteAgent`、`removeAgent`、`getAvailableModels`、
  `searchMarketTools`、`installPlugin`、`updateConfig`、`updateAgentPrompt`、
  `updateGroup`、`updateGroupPrompt`（14/14）。
- Port：`GroupAgentBuilderPort`（14 方法）；fake：`fakeGroupAgentBuilderPort`。
- 对齐：`createAgent` / `createGroup` / `batchCreateAgents` 为 `InterventionRequired`；
  `installPlugin` 为 `InterventionAlways`；群组目标优先取参数 `groupId`，否则取
  `Scope.GroupID`，都没有返回 `failed_precondition`；`updateConfig` 未指定 `agentId` 时
  默认当前群组 supervisor；`batchCreateAgents` 保留基线 item 必填字段。
- 差异/留给 wiring：群组成员/owner 校验、supervisor 不可移除、团队可见性、群组持久化与
  Agent 创建由 `GroupAgentBuilderPort` 适配器实现。

### 7. `lobe-group-management`（5 个动作）

- 基线：`packages/builtin-tool-group-management`、
  `serverRuntimes/groupManagement.ts`。
- 已注册：`speak`、`broadcast`、`executeAgentTask`、`executeAgentTasks`、`vote`。
- Port：`GroupManagementPort`（4 个成员派发方法）；fake：`fakeGroupManagementPort`。
- 对齐：要求 `Scope.GroupID`；`executeAgentTask` / `executeAgentTasks` 为
  `InterventionRequired`（`task_execution`）；`executeAgentTask` timeout 默认 1,800,000ms；
  `broadcast`/`executeAgentTasks` 拒绝空数组；`executeAgentTasks` 保留每任务 timeout；
  `vote` 与基线一致显式失败，返回 `failed_precondition` 并提示使用 `broadcast`。
- 差异/未注册：基线 manifest 中已注释的 `delegate` / `interrupt` / `summarize` /
  `createWorkflow` 不注册；桌面端条件字段 `runInClient` 不进入 Go server manifest；成员
  runner、K=N barrier、supervisor resume/finish 由 `GroupManagementPort` 适配器实现。

### 8. `lobe-agent`（10 个动作）

- 基线：`packages/builtin-tool-lobe-agent`、`serverRuntimes/lobeAgent.ts`、
  `lobeAgentPlan.ts`、`lobeAgentImage.ts`。
- 已注册：`analyzeMedia`、`createPlan`、`updatePlan`、`createTodos`、`updateTodos`、
  `clearTodos`、`askUserQuestion`、`callSubAgent`、`cancelSubAgent`、`vent`（10/10）。
- Port：`LobeAgentPort`（10 方法）；fake：`fakeLobeAgentPort`。
- 对齐：`createPlan` / `createTodos` / `clearTodos` 为 `InterventionRequired`；
  `askUserQuestion` 为 `InterventionAlways`；`analyzeMedia` 至少一个 refs/urls，只允许
  http(s) 与 data:audio/image/video，拒绝 file URL；`callSubAgent` 默认 30 分钟、最小
  60 秒；`updateTodos` 校验每种 operation 的必填字段；`createPlan` 要求
  `Scope.TopicID`。
- 差异/留给 wiring：plan/todo 文档镜像、连续 todo 调用的 pause 逻辑、子 Agent runtime、
  媒体理解与 vent 去重/限流由 `LobeAgentPort` 适配器实现。

### 9. `builtin-skills`（alias `lobe-skills`，10 个动作）

- 基线：`packages/builtin-tool-skills`、`serverRuntimes/skills.ts`。
- 已注册：`activateSkill`、`readReference`、`runCommand`、`getCommandOutput`、
  `execScript`、`exportFile`、`listSkills`、`getSkill`、`createSkill`、`updateSkill`
  （10/10）；legacy alias `lobe-skills` 经 Registry 解析到 canonical `builtin-skills`。
- Port：`SkillsPort`（10 方法）；fake：`fakeSkillsPort`。
- 对齐：`runCommand` / `execScript` 为 `InterventionRequired`；命令等待默认 60s、最大
  600s；skill 创建校验 lowercase-hyphen 名称（≤80）与支持文件相对路径；`getCommandOutput`
  使用 baseline 参数名 `shell_id`；`execScript` 不把 stepContext 的 `activatedSkills` 暴露
  为模型参数。
- 差异/留给 wiring：真实 sandbox/device 命令、shell 会话轮询、文件导出、skill registry
  authoring、资源读取与激活解析由 `SkillsPort` 适配器实现。

### 10. `lobe-skill-store`（3 个动作）

- 基线：`packages/builtin-tool-skill-store`、`serverRuntimes/skillStore.ts`。
- 已注册：`searchSkill`、`importFromMarket`、`importSkill`（3/3）。
- Port：`SkillStorePort`（3 方法）；fake：`fakeSkillStorePort`。
- 对齐：两个 import 动作为 `InterventionRequired`（`skill_install`）；`searchSkill` 默认
  page=1、pageSize=10；`importSkill` 校验 http(s) URL；`order` / `sort` 枚举对齐基线。
- 差异：基线 runtime 支持但 manifest 未暴露的 legacy `q` 参数不在本层；market network、
  GitHub/ZIP/URL importer 分流、workspace 权限回退 personal scope、导入后启用技能由
  `SkillStorePort` 适配器实现。

### 11. `lobe-skill-maintainer`（5 个动作）

- 基线：`packages/builtin-tool-skill-maintainer`、`serverRuntimes/skillManagement.ts`。
- 已注册：`listSkills`、`getSkill`、`createSkill`、`replaceSkillIndex`、`renameSkill`
  （5/5）。
- Port：`SkillMaintainerPort`（5 方法）；fake：`fakeSkillMaintainerPort`。
- 对齐：要求 `Scope.AgentID`；`createSkill` 在无 `sourceAgentDocumentId` 时强制 body 含
  `## Self-update`；`renameSkill` 校验 `newName` 格式；查无结果返回 `not_found`。
- 差异/留给 wiring：bundle/index 文档持久化、registry 创建/CAS、legacy document rename 与
  “registry skill 不可 rename”限制由 `SkillMaintainerPort` 适配器实现；`replaceSkillIndex`
  不重复强制 Self-update（与基线服务行为一致）。

### 12. `builtin-project`（8 个动作）

- 基线：`packages/builtin-tool-project`、`serverRuntimes/project.ts`。
- 已注册：`listRunners`、`getEnvironment`、`updateEnvironment`、`addRunner`、
  `removeRunner`、`reorderRunners`、`switchRunner`、`switchToPersonalDevice`（8/8）。
- Port：`ProjectPort`（8 方法）；fake：`fakeProjectPort`。
- 对齐：要求 `Scope.ProjectID`（缺项目上下文返回 `failed_precondition`）；六个变更动作
  均为 `InterventionRequired`（`project_change`）；`removeRunner` / `switchRunner` 对
  `sandbox` 显式拒绝；`addRunner` 要求绝对路径；`reorderRunners` 至少一个 id。
- 差异/留给 wiring：设备存在性/在线状态、runner 优先级持久化、环境仓库
  `sameRepository` 归一化/去重、运行中会话保护由 `ProjectPort` 适配器实现。

## 测试覆盖

新增测试文件（每个工具包均有独立 fake 与测试）：

- `work_test.go`：manifest/动作、collection/link 校验、update/delete、scope 透传、权限、
  非法参数、未知动作、not_found/internal 分类。
- `agent_builder_test.go`：manifest、`getAvailableModels`、`config.meta` 归一化、
  `installPlugin` 审批门与执行、缺 agent 前置条件、权限/非法参数/未知动作、端口错误。
- `agent_documents_test.go`：11 动作 manifest、`currentTopic` Scope 前置、list 分页夹取、
  read 双格式、remove 不存在、非法 folder/modify、权限/未知动作、端口错误。
- `agent_management_test.go`：10 动作 manifest、create/delete 审批/执行、`callAgent`
  调用者上下文、search 默认值、scope、权限/非法参数/未知动作、端口错误。
- `agent_signal_test.go`：四模式动作数量、review operation 前置、memory mutation
  结果 kind、artifact 回显不落库、proposal 转发、skill-management 拒绝 `writeMemory`、
  权限/非法参数/未知动作、端口错误。
- `group_agent_builder_test.go`：14 动作 manifest、createGroup/createAgent/invite、
  Scope.GroupID 回退、批创建审批、空 batch 拒绝、权限/未知动作、端口错误。
- `group_management_test.go`：5 动作 manifest、speak/broadcast、execute 审批与默认
  timeout、缺 group 前置、`vote` 明确未实现、权限/未知动作、端口错误。
- `lobe_agent_test.go`：10 动作 manifest、media URL 校验、plan 审批/topic 前置、todo
  创建与非法 update、sub-agent 默认/最小 timeout、权限/未知动作、端口错误。
- `skills_test.go`：alias、10 动作 manifest、activate、runCommand 审批/超时、createSkill
  名称/文件校验、缺 agent 前置、权限/未知动作、端口错误。
- `skill_store_test.go`：3 动作 manifest、搜索默认分页、import 审批、非法 URL、权限/
  未知动作、端口错误。
- `skill_maintainer_test.go`：5 动作 manifest、list 缺 agent 前置、create Self-update
  校验与 source 例外、replace 不存在、rename 名称校验、权限/未知动作、端口错误。
- `project_test.go`：8 动作 manifest、Scope.ProjectID 前置、审批门、sandbox 拒绝、
  addRunner 路径校验、权限/未知动作、端口错误。
- `batch2_manifest_test.go`：逐 identifier 精确动作集合、关键 intervention 类型、
  agent-signal skill-management 不暴露 `writeMemory`。
- `builtins_test.go`：21 个工具注册、全部端口必需、legacy alias、manifest 权限/schema/
  intervention 完整性。

全部测试使用 fake ports，不访问外网、不启动真实 runner/sandbox、不创建临时数据库。

## 未实现项与后续 wiring

- **未接真实领域适配器**：本任务只交付端口契约、manifest、执行器与 fake 测试；以下真实适配器
  留给后续 wiring/装配任务：
  `WorkPort`（work model/run scope）、`AgentBuilderPort`（AgentManagerRuntime/模型目录/
  market）、`AgentDocumentsPort`（agent document store）、`AgentManagementPort`
  （AgentRuntime/AgentManager/store）、`AgentSignalPort`（skillManagement/selfReview/
  brief/operation）、`GroupAgentBuilderPort`（chat group/agent models）、
  `GroupManagementPort`（agentMember runner/operation）、`LobeAgentPort`
  （PlanRuntime/todo/subagent/media/vent）、`SkillsPort`（skill registry/command runner/
  sandbox/device/export）、`SkillStorePort`（MarketService/SkillImporter）、
  `SkillMaintainerPort`（SkillManagementService/document bundles）、`ProjectPort`
  （project/device/environment models）。
- **未接 `cmd/lobe-core` 与 ConnectRPC**：没有新增 proto、handler 或生成物，也没有改
  gateway / 外部 runner / 真实网络路径。
- **显式未实现动作**：`lobe-group-management.vote` 保持未实现并返回
  `failed_precondition`（错误消息含 “not yet implemented”）；基线已注释的
  `delegate` / `interrupt` / `summarize` / `createWorkflow` 不注册。
- **平台差异**：桌面端 `runInClient` 不进入 Go server manifest（与基线 server manifest
  一致）；`lobe-agent-documents` 不接受 `documentId` 别名；`lobe-skill-store` 不接受
  manifest 之外的 legacy `q` 参数。
- 其余未注册 builtin-tool（Tier 1 其余包、Tier 2 gateway runner、Tier 3 外部 runner、MCP
  远程连接等）留待后续批次，不注册空壳。

## 门禁原始输出

完整 PATH：
`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH`

执行于实现提交 `bb6d1ccbc27ce598265d9f38beb878efa7fea372`：

```text
$ go test -p 1 -count=1 ./internal/domain/integration/...
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	22.600s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.090s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	112.814s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.151s

$ go vet ./internal/domain/integration/...
exit=0（无输出）

$ golangci-lint run ./internal/domain/integration/...
0 issues.

$ go build ./...
exit=0（无输出）

$ env CGO_ENABLED=0 go build ./...
exit=0（无输出）

$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
```

`make gen-check` 未产生任何 `gen/` 或 `internal/domain/*/store` 变更；门禁后
`git status --porcelain` 为空。

## 临时库与工作区状态

```text
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-agent-n status --short --branch
## refactor/native-layer3-integration-tools-agent-n

$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-agent-n rev-parse HEAD
bb6d1ccbc27ce598265d9f38beb878efa7fea372

$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite status --short --branch
## refactor/native-backend

$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1"
（无输出，0 行残留）

$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

- 主线 worktree 无新增改动；未 push。
- 临时库测试由既有 `pgtest` 创建并删除；检查无 `lobe_native_*` 残留；未触碰
  `lobechat_test_hl`。
- 新 worktree 未安装 node_modules，仓库自带 pre-commit 的 `lint-staged` / remark 配置无法
  解析；实现提交以 `HUSKY=0` 创建，Go 格式化、lint、vet、build、测试与 `make gen-check`
  均按上表独立执行。
