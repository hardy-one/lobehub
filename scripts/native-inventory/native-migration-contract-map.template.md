# LobeHub 原生后端迁移：接口契约映射清单

> **冻结基线**：`5270b46b30a`（v2.3.9）
> **范围**：4 组 tRPC router（`lambda` / `async` / `mobile` / `tools`）、37 个文件路由（`route.ts`）、`apps/server/src/router-hono/workflows/` 下的工作流。
> **目标**：作为 Layer 0 契约定稿与 Layer 3/5 的输入；只做盘点与映射，不修改既有源码，不实现 proto。
> **配套产物**：`docs/development/native-migration-assets/contract-procedures.json`、`docs/development/native-migration-assets/route-handlers.json`、`scripts/native-inventory/`。

## 1. 基线结论

<!-- SUMMARY_TABLES -->

<!-- KEY_NUMBERS -->

### 1.1 字段与口径

- `group`：procedure 所属 tRPC 组（`lambda` / `async` / `mobile` / `tools`）。
- `procedure`：唯一键，格式为 `<group>.<tRPC path>`；`path` 为原始 tRPC 路径（如 `topic.create`）。同一路径在 `lambda` 与 `mobile` 各有一条记录，因此用组前缀保证 JSON 中每条记录唯一。
- `context`：7 大上下文之一：`identity` / `conversation` / `model` / `knowledge` / `agent` / `workspace` / `integration`。
- `service` / `rpc`：目标 ConnectRPC 服务全名 `lobehub.v1.<context>.<Name>Service` 与 RPC 名。
- `kind`：`query` / `mutation` / `subscription`（`async` 组仍使用 tRPC builder 的真实类别；其后台任务语义由 `*JobService` 体现）。
- `sourceFile` / `sourceLine`：procedure 表达式起始位置（1-based），便于跳转；`definitionFile` / `definitionLine` 为解析到的 `.query/.mutation/.subscription` 调用节点；`mountFile` / `mountLine` 为挂载位置（spread/import 场景下可能不同于定义位置）。
- `streaming`：`true` 表示 server streaming；`streamMode` 为 `server_stream` / `unary`；`streamingKind` 为 `subscription` / `async_iterable` / `readable_stream` / `null`。
- `inputType` / `outputType`：从 `.input()` / `.output()`、handler return type 提取的可读类型；未显式标注的输出记为 `inferred`。
- `specialTypes`：wire 类型中命中 Date / BigInt / Map / Set / File/Blob/ Bytes / Base64 / Tuple / Record / ArbitraryJSON / LargeJSON 的标记。

## 2. 枚举方法与复现

### 2.1 脚本

| 文件                                                                 | 作用                                                                                                                                                                                               |
| -------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `scripts/native-inventory/ast-resolver.mjs`                          | TypeScript AST 解析器：解析 tsconfig 路径别名、import/re-export、`router()`、`mergeRouters()`、router 工厂、procedure 工厂、对象 spread（后写覆盖）、procedure builder 链、route handler HTTP 方法 |
| `scripts/native-inventory/context-map.mjs`                           | 上下文归属、service 覆盖、37 个文件路由规则、workflow 规则与挂载前缀                                                                                                                               |
| `scripts/native-inventory/enumerate-contracts.mjs`                   | 枚举 CLI：生成两个 JSON 与本映射文档，校验完整性与 RPC 冲突，支持 `--check`                                                                                                                        |
| `scripts/native-inventory/native-migration-contract-map.template.md` | 本文件的叙述模板；表格由脚本从 JSON 注入                                                                                                                                                           |

### 2.2 解析规则

1. 从 4 个根 router 导出开始递归：`apps/server/src/routers/{lambda,async,mobile,tools}/index.ts` 的 `lambdaRouter` / `asyncRouter` / `mobileRouter` / `toolsRouter`。
2. 沿 `@/*`、`@/server/*`、`@/business/server/*` 等 tsconfig 路径解析到真实文件；`@/business/server/*` 按 tsconfig 顺序优先落到 `packages/business-server`，与运行时一致。
3. 支持 `router({...})`、`mergeRouters(...)`、`export { x } from` 重导出、对象 spread（例如 `...verifyRunReportProcedures`、`...connectorAccountProcedures`、`...workspaceDeviceWorkingDirProcedures`、`...goalGraphEditProcedures`、`...businessConfigEndpoints`、`...environmentProcedures`）、spread 后同名 key 覆盖（`sandboxStorage` 的 `createEnvironment` / `removeEnvironment` 由 `legacyEnvironment.ts` 覆盖）、router 工厂（`createAgentNotifyRouter`、`createTaskExecutionRouter`）、procedure 工厂与别名（`copyProcedure`、`importDatasetPackageProcedure`、`legacyCreateEnvironment`、`legacyRemoveEnvironment`）。
4. 同一 router 被挂到多个前缀时分别展开：`agentAccount.email.*` 与 `agentAccount.inbox.*`；`mobile` 组复用 `lambda` 子 router 时保留 `mobile.*` 记录。
5. 每个 leaf 的 kind 由末端 `.query` / `.mutation` / `.subscription` 决定；输入从所有 `.input(...)` 汇总；输出取 `.output(...)` 或 handler 返回类型标注，否则为 `inferred`；流式由 `subscription`、handler `async function*` / `yield`、返回类型中的 `AsyncIterable` / `AsyncGenerator` / `ReadableStream` 判定。
6. 37 个 `route.ts` 通过文件系统扫描，HTTP 方法由导出的 `GET` / `POST` / `PUT` / `PATCH` / `DELETE` / `OPTIONS` / `HEAD` 解析；workflow 通过 `router-hono/workflows/*` 目录与 `url:` / Hono `.post(...)` 字面量提取。

### 2.3 重复执行命令与本次输出

```bash
node scripts/native-inventory/enumerate-contracts.mjs
```

<!-- REPRO_OUTPUT -->

```bash
node scripts/native-inventory/enumerate-contracts.mjs --check
```

`Generated assets match the committed outputs.`（`--check` 同时校验两个 JSON 与本文件。）

> 脚本要求当前 checkout 能解析仓库依赖（`node_modules` 存在），以确保 `@lobechat/*` schema 类型完整解析；否则脚本会非零退出而不是静默少计。独立 worktree 请先执行 `pnpm install`，或复用已有依赖 checkout 的 `node_modules`。脚本依赖仓库已声明的 `typescript`、`prettier` 与 `remark`。

### 2.4 生成结果摘要

<!-- OUTPUT_HASHES -->

### 2.5 交叉核对

- 4 组计数由脚本从根 router 重新解析计算，和 JSON 数组按 `group` 统计一致。
- `contract-procedures.json` 的 `procedure` 唯一性、必填字段、上下文枚举、目标 `(service, rpc)` 冲突均在脚本中校验；任何未在 `context-map.mjs` 注册的顶层 router 会让脚本非零退出。
- `mobile` 组 30 个非空顶层 router 与 `lambda` 同路径 procedure 数量逐项一致；`mobile.subscription` 与 `mobile` 未挂载的 router 不计入。
- 可达 router 源文件中含终端 procedure 调用的文件共 248 个，全部出现在 JSON；仅 `apps/server/src/routers/lambda/_template.ts`（未挂载模板）与 `apps/server/src/routers/lambda/agentEval/lobeBenchMembership.ts`（辅助函数中的 `runModel.query`，不是 tRPC procedure）不在可达图中。
- 手工抽查覆盖：`sandboxStorage` 覆盖语义、`verify.getReportBundle`、`agentEval.importDatasetPackage`、`goal` graph 编辑、`connector` 账号扩展、`device` workspace 扩展、`market.deployments`、`agentAccount.email` / `inbox` 双挂载、`task.run` 工厂、4 组 `healthcheck`。
- 目标 RPC 冲突：除允许的镜像别名（`mobile` 复用 `lambda`）与 4 组 `healthcheck` 合并到 `identity.SystemService/Healthcheck` 外，无冲突。

## 3. 七大上下文 Service / RPC 划分

**Service 粒度规则**：一个顶层 tRPC router 对应一个目标 service（`lobehub.v1.<context>.<Router>Service`）；`async` 组后台 router 使用 `*JobService`，避免与 `lambda` 同名 RPC 冲突；`healthcheck` 统一为 `identity.SystemService/Healthcheck`；`mobile` 镜像复用 `lambda` 的 service/RPC。RPC 名由去掉顶层 router 后的路径段按 PascalCase 拼接。

**归属判断说明**：

- `tools.search` → `integration.SearchService`；`lambda.search` → `knowledge.SearchService`（FQN 不同，不冲突）。
- `async/{image,video,music}` → `*JobService`（`CreateImage` / `CreateVideo` / `CreateMusic` 与 `lambda` 同名 RPC 已拆分）；`async/{file,document,dataExport,ragEval,linear}` 同理使用 `*JobService`。
- `group`（`agentGroupRouter`）→ `conversation.GroupService`（spec §4）；`sandboxStorage` → `integration`（spec §4 明列），`environment` → `workspace`。
- `changelog` → `workspace`（spec §4 明列）；`followUpAction` → `conversation`（消息后续动作）；`userSkill` → `agent`（用户级 skill 库，与 `agentSkills` 同域）；`taskTemplate` → `workspace`。
- 未在 spec §4 列表中的运营 / 账号 router（`accountDeletion`、`referral`、`spend`、`storageOverage`、`subscription`、`topUp`、`waitlist`、`workspace*`）归 `identity`；`healthcheck` 归 `identity.SystemService`（跨域基础设施，单点归口）。

以下按上下文列出全部 service 与 RPC；`⚡` 表示 server streaming。`(N RPCs / M procedures)` 中的 M 包含 `mobile` 镜像与跨组复用（如 `ComposioService` 合并 lambda + tools + mobile）。

<!-- SERVICE_RPC_LIST -->

## 4. 特殊类型表示约定

<!-- SPECIAL_TYPES_TABLE -->

补充说明：

- 4 组 tRPC 均配置了全局 `superjson` transformer（见 `packages/trpc/src/lambda/init.ts`、`packages/trpc/src/async/init.ts`）；当前 `Date`、`undefined` 等特殊值依赖它，迁移后必须按字段显式建模并移除 SuperJSON。
- 统计仅扫描 `.input()` / `.output()` 与 handler 返回类型中的 wire 类型，不扫描 handler 内部临时变量；因此 handler 内使用 `Map` / `Set` / `File` 不会误报（当前 wire schema 中这些类型为 0）。
- 大 JSON 的判定基于 `z.record` / `z.any` / `z.unknown` / `z.json` 以及常见大字段名（`metadata`、`config`、`payload`、`snapshot`、`schema`、`settings`、`blocks`、`args`、`parameters`、`result`、`fixtureData`、`inputSchema`、`outputSchema`、`toolArgs`）。Layer 3 仍应按字段上限决定 `Struct`、JSON `bytes` 或对象存储引用。
- 文件上传 / 下载当前不走 tRPC 二进制：tRPC 侧使用 `fileId`、S3 预签名 URL 或 base64（`asr.transcribe`）；下载保留 HTTP `/f/:id`、`/artboard-files/:token/*`、`/webapi/user/avatar/:id/:image`。

## 5. 流式接口清单

### 5.1 tRPC 服务端流

<!-- STREAMING_PROCEDURES_TABLE -->

说明：`lambda.user.watchOnboardingGenerationProgress` 与 `mobile.user.watchOnboardingGenerationProgress` 指向同一目标 RPC `lobehub.v1.identity.UserService/WatchOnboardingGenerationProgress`，因此共有 2 条 procedure、1 个唯一 RPC。其实现为 `async function*` + `yield tracked(...)`；在原生契约中使用 `StreamEnvelope` server stream。

### 5.2 文件路由流

<!-- STREAMING_ROUTES_TABLE -->

说明：`/webapi/chat/[provider]`、`/webapi/models/[provider]/pull`、`/webapi/document/events`、`/webapi/topic-comment/events` 当前均为 SSE / 流式 Response；目标统一为 ConnectRPC server streaming，事件 / 聊天流由 `lobe-gateway` 的 Redis Streams 事件总线提供断点续传，统一携带 `StreamEnvelope`（`stream_id`、`seq_id`、`emitted_at` + `oneof payload`）。

### 5.3 非流式与边界

- 其余 tRPC procedure 均为 unary；未发现 `.query` / `.mutation` 返回 `ReadableStream` 或 `AsyncIterable` 的情况。
- 当前对话 / Agent RunBoard / 文档评论等尚未在 tRPC 侧暴露为 subscription；Layer 4 新增的流式事件也统一使用 `StreamEnvelope`，不另建 SSE 协议。

## 6. 文件路由（37 个 route.ts）

目标形态汇总：保留 HTTP **29** 个；ConnectRPC RPC **8** 个（其中 **4** 个 server streaming）。`/api/v1/[[...route]]` 是覆盖全部 7 个上下文的 OpenAPI/OpenResponses HTTP facade，清单中主归属记为 `integration`，并在 JSON 的 `crossContext` / `relatedContexts` 中标明。

<!-- ROUTE_HANDLER_TABLE -->

补充：

- 37 个 `route.ts` 之外，`router-hono/index.ts` 还挂载了 Hono 子路由：`/api/agent/*`（agent）、`/api/acceptance-review/*`（workspace）、`/api/composio/*`（integration）、`/api/dev/*`（devtools/edge）、`/api/device/managed/*`（integration）、`/api/webhooks/*`（integration）。这些不计入 37 个文件路由，建议在 Layer 5 边缘装配清单中继续跟踪。
- 目标形态判断：spec §6.1 明列的公共协议面保留 HTTP（`/api/v1/*`、`/oidc/*`、`/.well-known/*`、`/api/auth/*`、`/f/:id`、`/artboard-files/*`、`/webapi/user/avatar/*`、`/oauth/connector/*`）；其余内部 JSON / 流式 WebAPI 迁 ConnectRPC；`/market/*` 作为公开 market facade 暂保留 HTTP，内部可委托 `integration.MarketService`。

## 7. Workflows（14 个 family / 15 个目录）

**计数对账**：spec §1.1 写 “15 个 Upstash Workflow 端点”；基线 `apps/server/src/router-hono/workflows/` 下确有 15 个子目录，但其中 `middlewares/` 是共享的 QStash 鉴权中间件，不是 workflow。实际 workflow family 为 **14** 个（与 spec §4/§6.7 表格中列出的 14 个名称一致），共暴露 **52** 个 HTTP 端点。全部目标形态为 **River Job**；`agent-eval-run` 中的 `on-thread-complete` / `on-trajectory-complete` 是 AgentRuntime 回调端点，随 workflow 状态机一并迁入 River。

> 另：`router-hono/webhooks/handlers/memoryUserMemoryChatTopicCancel.ts` 仅通过 Upstash `WorkflowClient.cancel` 取消运行，不是独立 workflow family；迁移时并入 River 的取消语义。

<!-- WORKFLOW_TABLE -->

## 8. 空 router、未归属与限制

### 8.1 0-procedure 顶层 router（OSS stub）

<!-- EMPTY_ROUTERS -->

这些 router 在 `packages/business-server/src/...` 或 `apps/server/src/...` 中为空实现，cloud 版本会覆盖；基线条目不计 procedure，但仍出现在上下文归属表中。Layer 3 若需 cloud 契约，应在合并 cloud 覆盖后重新运行本脚本。

### 8.2 未归属清单

- 无。脚本校验结果 `unmapped = 0`；任何未映射的顶层 router 会使枚举失败，而不是静默漏项。

### 8.3 已知限制与 Layer 3 待定项

<!-- OUTPUT_TYPE_STATS -->

- Layer 3 定稿：除显式 `.output()` 或 handler return type 外，JSON 标记为 `inferred`；必须从 DB schema /domain model 定稿 proto message。`inferred` 不代表 void，也不替代类型检查。
- Service 粒度：当前按顶层 router 1:1 切分，便于无遗漏盘点；超大 service（如 `MarketService`、`DeviceService`、`AiAgentService`、`TaskService`、`GoalService`、`AgentEvalService`）可由 Layer 3 按聚合拆分，但应保留本文件的 service/RPC 映射作为追踪依据。
- `async` 组的 `*JobService` 为契约映射层命名；实现阶段可进一步映射到 River Job 或 `lobe-core` 内部 gRPC，不必作为公开 ConnectRPC 暴露。
- `honoExtensions` / 部署覆盖（`@/business/server/*` 的 cloud 版本）不在本基线范围；本清单严格对应冻结基线 `5270b46b30a` 的 OSS 解析结果。

## 9. 交付物与本地复现

| 产物                                                                | 内容                                                                                                                                                                                                                      |
| ------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `docs/development/native-migration-assets/contract-procedures.json` | 顶层数组；每条含 `context` / `service` / `rpc` / `procedure` / `kind` / `sourceFile` / `sourceLine` / `streaming` 及 `path` / `group` / `inputType` / `outputType` / `specialTypes` / `mount*` / `definition*` 等扩展字段 |
| `docs/development/native-migration-assets/route-handlers.json`      | 37 个 `routeHandlers`、14 个 `workflows`、`summary` 与 `countReconciliation`                                                                                                                                              |
| `scripts/native-inventory/`                                         | AST 枚举器、上下文 / 规则配置、本文档模板与生成入口                                                                                                                                                                       |
| `docs/development/native-migration-contract-map.md`                 | 本文件（由模板 + JSON 自动填充）                                                                                                                                                                                          |

复现校验：

```bash
node scripts/native-inventory/enumerate-contracts.mjs --check
```

预期最后一行：`Generated assets match the committed outputs.`
