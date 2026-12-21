# LOBE-809 交付报告：第三批 Builtin Tools 真实领域/PG 适配器与组合根

## 基线与提交

- 冻结行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）
- 主线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 基线 HEAD：`c00222018c004d63433e8b76f6635ab235ab3723`
  （`📝 docs(integration): record Layer 3 batch 13 integration and gates (LOBE-807)`）
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-wiring-content-u`
- 交付分支：`refactor/native-layer3-integration-tools-wiring-content-u`（未 push）
- 实现提交：`7a19765b89a2bbc67471b25166c4004681667008`
  （`✨ feat(integration): wire real adapters for content interaction tools (LOBE-809)`）
- 文档与报告提交：紧随实现提交的分支 HEAD（最终 HEAD 以任务评论与 `git log -1` 为准）
- 交付时 `git status --porcelain` 为空；未 push；不触碰主 checkout
  `/home/hardy/Workspace/LobeHub/lobehub`。

## 交付范围

在 `internal/domain/integration/tools/wiring` 组合根接入第三批 9 个内容/交互/验证工具的
真实领域/PG 适配器；适配器落在各自限界上下文的 `wiring` 子包以遵守 `depguard` 跨域边界，
`integration` 层只做组合，不导入其他域 `store`/`app`。

新增/修改：

- `internal/domain/knowledge/wiring/tool_content_documents.go`：`NotebookAdapter`、
  `PageAgentAdapter`。
- `internal/domain/workspace/wiring/tool_brief.go`：`BriefAdapter`。
- `internal/domain/agent/wiring/`：`common.go`、`tool_verify.go`、
  `tool_acceptance_evidence.go`、`tool_self_iteration.go`、`tool_activator.go`、
  `tool_creds.go`、`tool_user_interaction.go`。
- `internal/domain/integration/tools/wiring/wiring.go`：组合根扩展。
- 测试：`internal/domain/integration/tools/wiring/content_pg_test.go`（1189 行）与
  `verify_acceptance_pg_test.go`（450 行）。
- 文档：`internal/domain/integration/tools/README.md`、
  `internal/domain/integration/README.md`、本报告。
- 未修改既有工具 manifest/动作语义，未新增 ConnectRPC/proto，未修改数据库迁移，
  未对接 gateway/外部网络/AgentRuntime 工作流/`cmd/lobe-core`。

## 逐工具 / Port 与领域服务映射

| identifier | Port / 真实适配器 | 复用的领域能力 / 存储 | 已落库动作与差异 / 延后项 |
| --- | --- | --- | --- |
| `lobe-notebook` | `NotebookPort` / `knowledge/wiring.NewNotebookAdapter` | knowledge 文档写流 `CreateDocumentFromInput` / `UpdateDocumentFromInput` / `DeleteDocumentFromInput`、`DocumentStore.FindByIDFull`、`KnowledgeBaseAccess.AssertContentsNotInRestrictedKnowledgeBase`、workspace 成员校验、`topics` 可见性、`topic_documents` / `task_documents` 关联 | `createDocument`、`updateDocument`（含 append）、`getDocument`、`deleteDocument` 全部真实落库；源文档 sourceType 映射 `api`→`ai`；删除先清 topic/task 关联再走删除写流。`onDocumentsMutated` 客户端回调延后。 |
| `lobe-page-agent` | `PageAgentPort` / `knowledge/wiring.NewPageAgentAdapter` | `DocumentStore.FindByIDFull` / `Update`、`MarkdownSnapshotBuilder`、`core.MeasureDocumentCharCount`、受限知识库守卫、workspace 成员校验 | `initPage` 更新标题/内容/editorData/字数行数；前导 `# ` 标题提取并保留正文，返回 `Page replaced with N block(s)` 与 changed/nodeCount/rootId。协同编辑器 headless lock / room commit / 实时会话延后（以文档行 + Lexical snapshot 近似，报告缺口）。 |
| `lobe-brief` | `BriefPort` / `workspace/wiring.NewBriefAdapter` | `workspace/store.TaskStore`（`FindByID` / `Update` / `AuthorizeScope`、editor 权限）、`briefs` 持久化、`kernel.NamespaceBriefs`（`brf_` ID） | `createBrief` 落库 type/priority/title/summary/actions/metadata（decision 存 `metadata.decision`，result 忽略 custom actions）；`requestCheckpoint` 创建 decision brief 并通过 TaskStore 将任务置 `paused`；支持从 task 恢复 workspace 并校验成员；缺失 task 时 fail closed。任务 resume/pause 前端工作流延后。 |
| `lobe-verify` | `VerifyPort` / `agent/wiring.NewVerifyAdapter` | `agent_operations` 父 operation 解析、`verify_runs` / `verify_check_results`、`toulmin` JSONB、必填项 rollup 与 `agent_operations.verify_status` | `submitVerifyResult` 写入 verdict/status/completed_at/toulmin/suggestion 并重算 run 状态；子 operation 无自有 run 时写父 run，repair own-run 优先。报告生成/finalize/repair 驱动任务延后。 |
| `lobe-acceptance-evidence` | `AcceptanceEvidencePort` / `agent/wiring.NewAcceptanceEvidenceAdapter` | `verify_runs.plan`（含 `verifierConfig.requiredEvidence`）、`verify_check_results` upsert、`verify_evidence` 写入、`documents`/`files` 作用域可见性校验、`metadata.dispute` | `listCriteria` 返回 criterion 与已提交计数；`submitEvidence` 校验 documentId/fileId 作用域并落库；`disputeCriterion` 的 `missed_evidence` 写入非判定性引用，`invalid_criterion` 因需三模型 LLM 仲裁面板 fail closed `failed_precondition`（不写伪造裁决）。artifact 文件存在性/plan 等待/最终仲裁与报告延后。 |
| `lobe-self-feedback-intent` | `SelfIterationPort` / `agent/wiring.NewSelfIterationAdapter` | `agents` 可用性校验、workspace 成员校验、`signals` 表（`source=agent-signal`、`type=agent.self_feedback_intent.declared`、`scope_key=operation:…`/`topic:…`） | `declareSelfFeedbackIntent` 写入建议性 signal，`(source, external_id)` 幂等；每 operation/topic scope 限额 3 次，超限返回 accepted=false/rate_limited；不修改 memory/skill。下游 Agent Signal 工作流/LLM 评审延后。 |
| `lobe-activator` | `ActivatorPort` / `agent/wiring.NewActivatorAdapter` | 组合根注入的 builtin tool manifests（含 alias）、`agent_operations.metadata.activatedToolIds`、`kernel` 组合根接线 | `activateTools` 解析 identifier/alias/wire-name/裸 API 名并持久化已激活 tool id，已激活/未知工具分别返回 alreadyActive/notFound；`NewCombinedRegistry` 注入 15 个工具 manifest。skill fallback（`ActivateSkill`）与 Agent Signal outcome 上报延后（探测 fail closed）；设备锁定解释（ExplainNotFound）延后。 |
| `lobe-creds` | `CredsPort` / `agent/wiring.NewCredsAdapter` | `devices` 作用域可见性（workspace/personal + visibility）、`agent_operations.metadata.managedCredentialApprovals` 非明文审批引用 | `authorizeDeviceCredential` 校验 operation/device/workspace 后仅写入 `{credentialId, deviceId, key, workspaceId}`，幂等且不写任何凭据值；Registry 保持 `required` 审批门。`checkDeviceCredential`、`connectComposioService`、`initiateOAuthConnect`、`injectCredsToSandbox`、`requestCredsInput`（ListCredKeys）依赖外部 Market/Composio/OAuth/sandbox，均 fail closed `unavailable`，不伪装实现、不返回/落库明文。 |
| `lobe-user-interaction` | `UserInteractionPort` / `agent/wiring.NewUserInteractionAdapter` | `agent_operations.metadata.userInteractions` 按 operation 作用域持久化请求生命周期 | `askUserQuestion`（`always` 审批门）、`getInteractionState`、`submitUserResponse`、`skipUserResponse`、`cancelUserResponse` 全部落库；pending→submitted/skipped/cancelled 状态机，非 pending 返回 `failed_precondition`，跨 operation/workspace requestId 返回 `not_found`。前端 RPC/推送与 UI 渲染延后。 |

### 组合根（`internal/domain/integration/tools/wiring`）

- `NewContentInteractionDependencies(db, opts...)`：构造 9 个真实适配器并校验工具装配；
  `db == nil` fail closed。
- `NewContentInteractionTools(db, opts...)` / `NewContentInteractionRegistry(db, opts...)`：九工具。
- `NewCombinedRegistry(db, opts...)`：首批六工具 + 第三批九工具共 15 个，activator manifest 覆盖全部 15 个。
- `NewBuiltinDependencies(db, opts...)` 同时填充 `ContentInteraction`；既有
  `NewBuiltinTools` / `NewRegistry` 仍只注册首批六工具，保留 LOBE-805 行为与测试。
- `WithClock(now)` 统一注入各适配器时钟。

### 敏感能力权限 / 审批 / 脱敏 / 作用域边界

- 所有适配器要求 `Scope.UserID` 且 workspace 场景校验活跃成员；身份只来自 Registry
  已验证的 `Scope`，不从工具参数读取。
- 审批门由既有 Registry 强制执行，测试覆盖 `brief.requestCheckpoint`（required）、
  `activator.activateTools`（required）、`creds.authorizeDeviceCredential`（required）、
  `creds.requestCredsInput`（always）、`user-interaction.askUserQuestion`（always）
  未 `Approved` 时返回 `intervention_required` 且不调用执行器。
- creds 不写明文凭据：仅保存审批引用；返回内容不包含 secret 值；外部依赖动作 fail closed
  `unavailable`；错误经 Registry 统一脱敏为固定消息，不泄露内部 cause。
- user-interaction 请求状态保存在当前 operation metadata，查询/变更均需 operation 在
  caller user+workspace 作用域内；跨操作/跨空间不可见（`not_found`）。
- verify / acceptance-evidence 解析 operation/父 operation/repair own-run 与 verify run，
  所有更新带 user/workspace 条件；校验 documentId/fileId 作用域；`invalid_criterion`
  仲裁面板未接线时拒绝而非伪造裁决；缺失 plan 由工具返回 `failed_precondition`。
- self-iteration 校验 agent 在 scope 内可见、workspace 成员、operation/topic scope
  限额；只写 `signals`，不直接改 memory/skill。
- activator 的 `MarkActivated` 与 `ActivatedToolIDs` 绑定当前 operation；缺 operation
  返回 `failed_precondition`；叠加工具原有 `required` 审批门。

## 真实 PG 集成测试

`content_pg_test.go` / `verify_acceptance_pg_test.go` 使用既有
`internal/domain/integration/internal/pgtest`：临时库前缀
`lobe_native_integration_tools_wiring_*`，应用全部 Goose migrations，结束
`DROP DATABASE ... WITH (FORCE)` 并校验同前缀无残留；绝不删除/触碰 `lobechat_test_hl`。

覆盖内容：

- `TestContentInteractionRegistryComposition`：nil DB fail closed、9/15 工具注册、
  `NewBuiltinDependencies` 填充 `ContentInteraction`、`NewCombinedRegistry` 注册 15 个。
- `TestNotebookToolRealPG`：create/get/update(append)/delete 落库、topic/task 关联、
  workspace/个人/跨 workspace NotFound vs permission、非成员 permission_denied、
  缺 topic failed_precondition、缺权限（Registry）permission_denied。
- `TestPageAgentToolRealPG`：initPage H1 提标题/content/editor_data 落库、返回 nodeCount/
  changed、跨 workspace NotFound、非成员 permission_denied、缺 DocumentID
  failed_precondition、缺参数 invalid_arguments。
- `TestBriefToolRealPG`：decision brief actions/metadata 落库、result brief 忽略 custom
  actions、checkpoint 缺审批 intervention_required、审批后创建 decision brief 并暂停
  task、viewer 写拒绝 permission_denied、跨 workspace task 拒绝、空 title invalid。
- `TestVerifyToolRealPG`：子 operation 写父 run、toulmin 落库、required pending→verifying、
  第二项 failed→failed 且 `agent_operations.verify_status` 同步、未知 check item NotFound、
  无 run NotFound、跨 workspace NotFound、非法 verdict invalid_arguments、缺 operation
  failed_precondition、缺权限 permission_denied。
- `TestAcceptanceEvidenceToolRealPG`：listCriteria requiredEvidence/计数、submitEvidence
  文本+截图 fileId、documentId 证据落库、证据计数增长、未知 file/document/criterion
  NotFound、视觉证据缺 fileId/互斥引用 invalid_arguments、missed_evidence dispute 落
  metadata、invalid_criterion fail closed、未知 evidence 拒绝、无 plan
  failed_precondition、跨 workspace NotFound、缺写权限 permission_denied。
- `TestSelfIterationToolRealPG`：signal 落库字段/scope_key、同 toolCallId 幂等、
  3 次限额后 accepted=false/rate_limited、不可用 agent NotFound、非成员
  permission_denied、缺 agent/topic failed_precondition、缺权限 permission_denied。
- `TestActivatorToolRealPG`：wire-name/裸 API 名解析并激活两个工具、
  `activatedToolIds` metadata 落库、二次调用 alreadyActive、未知工具 notFound、
  缺 operation failed_precondition、跨 workspace NotFound、缺权限 permission_denied、
  未审批 intervention_required。
- `TestCredsToolRealPG`：`checkDeviceCredential` fail closed unavailable、authorize 需审批、
  审批后写非明文审批引用且幂等、错误设备/错误 workspace permission_denied、缺参数
  invalid_arguments、requestCredsInput 需 always 审批、审批后 unavailable、inject/OAuth/
  Composio unavailable。
- `TestUserInteractionToolRealPG`：ask 需 always 审批、状态 pending→submitted 落库与回读、
  二次提交 failed_precondition、跨 operation/跨 workspace NotFound、缺 operation
  failed_precondition、skip/cancel 生命周期及终态拒绝、非法 options
  invalid_arguments、缺权限 permission_denied、非成员 permission_denied。

## 差异与缺口

- 未接 `cmd/lobe-core` 装配；未新增 ConnectRPC/proto；不接 gateway/外部网络。
- creds 的 Market/Composio/OAuth/sandbox 注入/凭据目录查询均延后并 fail closed unavailable；
  `requestCredsInput` 需外部凭据目录确认，当前返回 unavailable。
- user-interaction 的持久化状态机落在 operation metadata；真实客户端提交/推送/恢复 RPC 延后。
- page-agent 以文档行 + Lexical snapshot 近似 `initPage`，缺真实协同编辑器 headless lock/
  room commit；brief 任务恢复工作流、verify finalize/报告、acceptance 仲裁面板/报告、
  self-iteration 下游工作流、activator skill fallback/outcome 上报均延后。
- `AcceptanceEvidencePort.listCriteria` 对无 run/无 plan 返回空列表，由工具转换为
  `failed_precondition`；`disputeCriterion` 的 `invalid_criterion` 不写伪仲裁结果。
- 未修改既有工具 manifest/动作语义；未新增表/迁移；测试临时库与 `/tmp` 探针日志已清理。

## 门禁原始输出

执行环境：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

```text
### go test -p 1 -count=1 ./internal/domain/integration/... ./internal/domain/agent/... ./internal/domain/knowledge/... ./internal/domain/workspace/...
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	46.612s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.100s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	27.895s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.053s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	11.992s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	22.191s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	23.100s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	36.691s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.010s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.037s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	151.596s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	39.313s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	48.274s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	8.729s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring	[no test files]
EXIT:0

### go vet ./internal/domain/integration/... ./internal/domain/agent/... ./internal/domain/knowledge/... ./internal/domain/workspace/...
EXIT:0

### golangci-lint run ./internal/domain/integration/... ./internal/domain/agent/... ./internal/domain/knowledge/... ./internal/domain/workspace/...
0 issues.
EXIT:0

### go build ./...
EXIT:0

### CGO_ENABLED=0 go build ./...
EXIT:0

### make gen-check
cd proto && buf generate
sqlc generate
EXIT:0

### 临时库核对
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_integration_tools_wiring_%' ORDER BY 1"
（无输出，0 残留）
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
（保持不变）
```

## 临时库 / 清理核对

- 全部测试临时库由 `pgtest` 在退出时 `DROP DATABASE ... WITH (FORCE)` 并校验无同前缀残留；
  未触碰 `lobechat_test_hl`。
- 结束核对 `SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%';` 输出见下，
  无本任务残留（全量 `lobe_native_%` 查询中仅见并行任务 `lobe_native_edge_assembly_*`，
  本任务前缀 `lobe_native_integration_tools_wiring_*` 无输出；未删除其他会话数据库）；
  `lobechat_test_hl` 保持不变；`git status --porcelain` 为空；无本任务后台残留进程；未 push。
