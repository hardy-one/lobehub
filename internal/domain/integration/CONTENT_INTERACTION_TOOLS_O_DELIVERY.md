# LOBE-802 交付报告：L3 Builtin Tools 第三批（内容 / 交互 / 验证工具）

## 基线 / 分支 / 提交

- 冻结行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）
- 主线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 HEAD：`6d2a5822be9d8ad0f34bced2b966c527311fdfc8`
- 交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-tools-content-o`
- 交付分支：`refactor/native-layer3-integration-tools-content-o`（未 push）
- 实现提交：`cb1722da921b691b3a9f5557a6d9c905f1a0a2b6`
  （`✨ feat(integration): add content interaction verification Tier1 tools (LOBE-802)`）
- 文档与报告提交：分支 HEAD（本报告与 README 更新紧随实现提交）

## 交付范围

在 `internal/domain/integration/tools` 现有 `ToolRegistry` / `Manifest` / JSON Schema /
权限 / `InterventionPolicy` / 错误脱敏 / `Scope` 透传体系上新增 9 个进程内 Tier 1 工具，
全部通过本包端口注入，不直接访问 store，不新增 proto/ConnectRPC/DB 迁移。

新增/修改文件：

- `content_types.go`：9 个 identifier、权限常量、intervention 类型常量、
  `ContentInteractionDependencies`。
- `content_builtins.go`：`NewContentInteractionTools`（缺任一端口即失败）与
  `ContentInteractionIdentifiers`。
- `builtins.go` / `builtins_test.go`：`BuiltinDependencies.ContentInteraction` 接入
  `NewBuiltinTools` / `NewBuiltinRegistry` / `BuiltinIdentifiers`，既有 6 个工具行为保留。
- `types.go`：`Scope` 增加可选 `DocumentID`（page-agent 页面上下文）与 `ToolCallID`
  （self-feedback intent 幂等 source id 上下文），仍只由认证/运行时填充。
- 工具实现与测试：`notebook.go`、`page_agent.go`、`brief.go`、`verify.go`、
  `acceptance_evidence.go`、`self_iteration.go`、`activator.go`、`creds.go`、
  `user_interaction.go` 及对应 `*_test.go`。
- 文档：`tools/README.md`、`integration/README.md`、本报告。

## 逐工具映射 / 差异 / 延后项

| identifier | 动作（对齐基线 manifest） | 权限 | Intervention | 端口 / 延后项 |
| --- | --- | --- | --- | --- |
| `lobe-notebook` | `createDocument`、`updateDocument`、`getDocument`、`deleteDocument`（4/4） | `notebook:read` / `notebook:write` | `never` | `NotebookPort`；文档持久化/主题与 task 关联/可见性由端口实现；`onDocumentsMutated` 客户端回调不在工具层。保留 deprecated 标识。 |
| `lobe-page-agent` | `initPage`（1/1，基线 manifest 唯一动作） | `page-agent:write` | `never` | `PageAgentPort`；需要 `Scope.DocumentID`（缺失返回 `failed_precondition`）；协同编辑器 session 由端口实现；`bash`/`editTitle`/`getPageContent`/`modifyNodes`/`replaceText` 不在基线 manifest，未注册。 |
| `lobe-brief` | `createBrief`、`requestCheckpoint`（2/2） | `brief:write` | `createBrief: never`；`requestCheckpoint: required`（type `brief_checkpoint`） | `BriefPort`；实现 result 类忽略 actions、decision 默认 actions、decision metadata 规范化（draft/refs/stats/url 安全/长度上限/recommendedAction 校验）；brief 落库、任务 pause 与文本格式化由端口/执行器对齐基线。 |
| `lobe-verify` | `submitVerifyResult`（1/1） | `verify:submit` | `never`（基线未声明 humanIntervention） | `VerifyPort`；需要 `Scope.OperationID`；父 operation/run 解析、toulmin 落库、状态重算与 finalize 由端口负责。 |
| `lobe-acceptance-evidence` | `listCriteria`、`submitEvidence`、`disputeCriterion`（3/3） | `acceptance-evidence:read` / `acceptance-evidence:write` | `never`（基线未声明 humanIntervention） | `AcceptanceEvidencePort`；需要 `Scope.OperationID`；执行器校验证据形状（至少 content/documentId/fileId 之一、documentId 与 fileId 互斥、视觉类型必须 fileId、type 枚举）；计划等待、文档/文件存在性校验与 dispute 仲裁由端口负责。 |
| `lobe-self-feedback-intent` | `declareSelfFeedbackIntent`（1/1） | `self-iteration:declare` | `never`（基线未声明 humanIntervention） | `SelfIterationPort`；需要 `Scope.AgentID`/`UserID`/`TopicID`；仅记录 advisory intent，不改 memory/skill；限流/门禁/Agent Signal enqueue 由端口负责；端口错误经 Registry 脱敏，不泄露内部 cause。 |
| `lobe-activator` | `activateTools`（1/1，基线 manifest 唯一动作） | `activator:activate` | `required`（type `activateToolsAudit`） | `ActivatorPort`；实现基线 wire-name 解析（`identifier____apiName____type`、MD5HASH 段、裸 API 名唯一匹配、去重、already-active/notAvailable/notFound）与 skill fallback；差异：基线动态 intervention（已启用工具可跳过审批）在 Go manifest 中统一为静态 `required`，已激活请求也需审批；`activateSkill` 不在基线 manifest，未单独注册，仅作为 `activateTools` 未命中时的 skill fallback；Agent Signal outcome 上报延后。 |
| `lobe-creds` | `checkDeviceCredential`、`authorizeDeviceCredential`、`connectComposioService`、`initiateOAuthConnect`、`injectCredsToSandbox`、`requestCredsInput`（6/6） | `creds:read` / `creds:authorize` / `creds:connect` / `creds:inject` / `creds:request` | `authorizeDeviceCredential: required`（type `device_*_authorization`）；`requestCredsInput: always`（type `creds_input`）；其余 `never` | `CredsPort`；`injectCredsToSandbox` 将 `credentials.env` 值全部脱敏为 `******`，内容仅输出变量名/file 路径；`requestCredsInput` 只返回 key、绝不接收/输出 secret；`initiateOAuthConnect` 用 `APP_URL`（默认 `https://app.lobehub.com`）构造 redirect URI；`connectComposioService` 保持服务端引导 UI 语义；基线依赖 Market/ManagedDevice/Sandbox 外部服务，真实适配器延后。 |
| `lobe-user-interaction` | `askUserQuestion`、`submitUserResponse`、`skipUserResponse`、`cancelUserResponse`、`getInteractionState`（5/5） | `user-interaction:ask` / `user-interaction:respond` / `user-interaction:read` | `askUserQuestion: always`（type `user_interaction_question`）；其余 `never` | `UserInteractionPort`；按 Scope 隔离 requestId；`askUserQuestion` 只创建 `pending` 状态，执行器不自动替用户确认；生命周期状态机由端口实现；`renderDisplayControl` 未进入 Go manifest（渲染留在 SPA）。 |

### 安全 / 审批 / 脱敏 / 身份

- 所有工具 `RequiresActor=true`；身份/工作区/agent/topic/task/operation/document/toolCall
  仅从 `Scope` 读取，不从工具参数读取；测试覆盖参数伪造身份字段被忽略。
- 敏感动作按基线声明审批：`brief.requestCheckpoint`（required）、
  `activator.activateTools`（required）、`creds.authorizeDeviceCredential`（required）、
  `creds.requestCredsInput`（always）、`user-interaction.askUserQuestion`（always）；
  Registry 在未 `Approved` 时返回 `intervention_required` 且不调用端口。
- 凭据脱敏：注入结果 env 值不进入 content 或 Output（统一 `******`）；请求凭据只返回
  key；端口返回的原始错误由 `ErrorCategory` 统一脱敏为 `internal / tool execution failed`，
  不泄露内部 cause；测试覆盖 secret 字符串不出现在错误/输出中。
- 用户输入/挂起流程：`UserInteractionPort` 可注入状态，测试覆盖 pending → submitted /
  skipped / cancelled、非 pending 拒绝、跨请求 not_found；`askUserQuestion` 不自动确认。

## 门禁原始输出

执行环境：`export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"`

```text
### go test -p 1 -count=1 ./internal/domain/integration/...
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	39.522s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.003s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.095s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	100.094s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.270s
EXIT:0
### go vet ./internal/domain/integration/...
EXIT:0
### golangci-lint run ./internal/domain/integration/...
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
```

临时库核对：测试使用 `lobe_native_integration_*` 前缀并由 pgtest 退出时删除；通过
`docker exec lobe-postgres psql ... "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%'"` 查询无输出（0 残留），未触碰 `lobechat_test_hl`。

## 未实现项 / 延后项

- 真实领域服务/PG 端口适配器与 `cmd/lobe-core` 装配不在本任务范围；当前全部使用 fake
  ports 测试，无外网依赖。
- `page-agent` 仅实现基线 manifest 的 `initPage`；其余 types 中未暴露动作未注册。
- `activator` 静态审批策略与基线动态审批存在差异（见上）；`activateSkill` 未单独暴露；
  Agent Signal outcome 上报延后。
- `creds` 依赖的 Market / ManagedDevice / Sandbox / Composio 外部服务由 `CredsPort`
  抽象，真实适配器延后；OAuth popup/前端交互不在 Go 工具层。
- `brief` 的 Brief 持久化/任务 pause、`verify` 的 run finalize、`acceptance-evidence`
  的 dispute 仲裁与证据落库、`self-iteration` 的限流/Agent Signal enqueue、
  `user-interaction` 的持久化状态机均由端口实现，真实适配器延后。
- 其余 builtin-tool 包（第二批 agent/skill/project/work、第四批 UI/产物协议、第五批
  Tier2/Tier3、MCP 远程连接等）不在本任务范围。
