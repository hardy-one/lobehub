# Layer 4 首批复核审计：端到端真实装配缺口与第二批任务建议

- **任务**：LOBE-844（L4 首批复核审计，只读）
- **审计日期**：2026-12-22
- **基线**：`refactor/native-backend` HEAD `e6d554cbd5a3e7ed39760f421203cc6379c508d3`
  （LOBE-843 Layer 4 首批集成记录提交）
- **审计 worktree / 分支**：
  `/home/hardy/Workspace/LobeHub/lobehub-native-layer4-reconcile-audit-ay` /
  `refactor/native-layer4-reconcile-audit-ay`
- **规格依据**：`docs/development/native-backend-migration-spec.md` §6.3、§6.5、§6.6、
  §6.7、§8
- **交付范围**：本报告仅新增审计文档；未修改业务代码、`proto/`、生成物、迁移或
  Node/packages，未创建临时数据库。

> 状态口径：**真实装配**表示由生产 composition root 创建并启动，且请求可以穿过真实
  适配器到存储/网络；**真实组件未装配**表示存在非测试实现和 PG/Redis/HTTP 测试，但
  `cmd/lobe-core` 或 `cmd/lobe-gateway` 没有创建或调用它；**契约/本地 fake**表示只
  有接口、纯逻辑或测试替身，没有生产调用方。下文不把单元测试通过等同于端到端可运行。

## 1. 执行摘要

1. **L4 首批交付了可复用的内核和大量真实适配组件，但 `lobe-core` 仍未形成可运行的
   Agent/River 运行期。** `cmd/lobe-core/main.go` 仍只创建 `edge/assembly` 并监听
   HTTP；没有创建 River `queue.Client`，没有启动 workflow/periodic/reaper，也没有
   创建 `executor.StepExecutor`、`eval.Runner` 或 `billing.Adapter`。
2. **AgentRuntime 的 9 个运行期端口中，LLM、ContextBuilder、SubAgentDispatcher
   三个仍没有非测试实现。** `StepExecutor` 的 `Transports.Validate()` 要求所有端口
   非空，因此当前没有可在生产构造的 `StepExecutor`。ToolDispatcher、OperationStore、
   StreamSink、Clock、ApprovalTransport、BillingTransport 有非测试实现，但默认装配
   和 `cmd/lobe-core` 尚未把它们组合起来。
3. **14 个持久化工作流的调度契约完整，但业务执行仍是“契约 + fake”。**
   `internal/workflow` 定义了 14 个 workflow、48 个 action、强类型参数、幂等、退避、
   lease、孤儿扫描和 Cron；非测试代码里只有 `agent-eval-run` 的 `Runner.Execute`
   实现了对应端口，其余 13 个工作流端口没有生产 handler。`cmd/lobe-core` 未注册任何
   workflow worker，也未启动 River。
4. **L4B 的网关端点确实挂载了，但主要链路仍只有一半。**
   `cmd/lobe-gateway` 已装配 EventBus、Device、Bot、Collab、MCP 和 Tier 2/3 端口；
   但 EventBus 没有 core 事件生产者，且 core 的 `agentstream` 与 gateway 的
   `eventstream` 使用不同 keyspace；Bot 的 `BotInboundService` 无 core 实现且 core
   没有 gRPC listener；Collab 没有 PG `Persister`；MCP/Tier 2/3 未接到 core 的
   `ToolRegistry`。
5. **L3 遗留的生产链条仍有明确缺口。** model 域有 6 协议内核、provider 清单和
   `RouterRuntime`，但没有 `runtime.LLMTransport` 适配，也没有请求侧 prompt-cache
   控制和稳定的缓存前缀策略；knowledge ingestion phase C 的组件存在，但
   `cmd/lobe-core` 默认创建的 `KnowledgeIngestService` 没有 worker/文件读取器，
   `CompleteUpload` 只建 Document，不会自动 parse-to-chunks；FTS drain、上传清理和
   工作流 Cron 都没有生产调度。
6. **结论：Layer 4 首批是“内核/适配器/契约批次”，不是 Layer 4 准出。** 当前没有
   core→LLM→工具→Operation→River→gateway 的端到端运行链，不能据现有测试宣称
   Layer 4 完成。建议按 §10 的 6 个粗粒度任务补齐，其中前两个是所有后续任务的前置。

## 2. 本次统计与基线对照

### 2.1 Proto、挂载与进程

| 项目 | L4 前基线（`ac62162`） | 当前（`e6d554c`） | L4 增量 / 说明 |
| --- | ---: | ---: | --- |
| proto 文件 | 53 | 54 | 新增 `proto/lobehub/gateway/v1/gateway.proto`；`common.proto` 仅扩展消息 |
| proto service / RPC（全仓） | 73 / 1070 | 76 / 1074 | +3 service / +4 RPC |
| `lobehub.v1` Connect service / RPC | 72 / 1050 | 72 / 1050 | 未新增 core Connect service |
| `lobehub.gateway.v1` service / RPC | 0 / 0 | 3 / 4 | DeviceGateway、BotGateway、BotInbound |
| `lobehub.internal.v1.WorkerService` | 1 / 20 | 1 / 20 | Rust worker 既有契约，不计入 core 挂载 |
| `lobe-core` 实际挂载的 Connect service | 71 / 1050 | 71 / 1050 | 有 RPC 的 v1 服务均挂载；空占位 `IntegrationService` 不挂载 |
| `lobe-gateway` 实际挂载的 gRPC service | 0 / 0 | 2 / 3 | DeviceGateway(1 RPC) + BotGateway(2 RPC)；`BotInboundService` 未实现 |
| 可执行命令根 | `lobe-core`、`lobe-gateway` | 同左 | L4 使既有 `cmd/lobe-gateway` 成为可运行 gateway；未新增第三个命令目录 |

- `lobe-core` 仍只有一个 TCP listener（HTTP Connect），没有 gRPC server；因此
  `LOBE_GATEWAY_CORE_GRPC_ADDR` 当前没有可指向的 core gRPC 服务。
- gateway TCP/WS/gRPC 服务、健康检查和认证骨架已由 `cmd/lobe-gateway` 启动，但这只
  证明 gateway 进程自身可启动，不能证明 core→gateway 或 gateway→core 的业务链闭合。

### 2.2 L4 新增包、迁移与测试

- **新增 Go package 目录 24 个**（含 1 个测试 helper `internal/gateway/internal/pgtest`）：
  - agent：`core/model`、`core/runtime`、`context`、`executor`、`eval`、`billing`、
    `runtimebridge`；
  - workflow：`internal/workflow`；
  - Redis 传输/运行态：`agentlease`、`agentabort`、`agentstate`、`agentstream`、
    `eventstream`、`llmrelay`；
  - gateway：`assembly`、`auth`、`eventbus`、`device`、`bot`、`collab`、`llmrelay`、
    `mcpbridge`、`tools`、`internal/pgtest`。
- **迁移 2 个**：`db/migrations/00022_workflow_scheduler.sql`（3 张 workflow 表）与
  `db/migrations/00023_agent_runtime_execution.sql`（3 张 operation 运行态表），共
  6 张新表；River 本体仍使用既有 `00020_river.sql`。
- **测试文件**：L4 相对基线新增/修改 `*_test.go` 63 个；24 个新 package 目录内有
  49 个测试文件、148 个顶层 `func Test`。
- **测试类型分布**：
  - 纯逻辑/golden：`core/model`、`core/runtime`、`context`（26 + 13 个测试函数）；
  - 真实 PG：`executor`、`eval`、`billing`、`runtimebridge`、`workflow`、queue、
    gateway `auth`/`assembly`；
  - 真实 Redis：`agentlease`、`agentabort`、`agentstate`、`agentstream`、
    `eventstream`、`llmrelay`；
  - HTTP/WS/gRPC 契约：gateway device/eventbus/bot/collab/assembly，以及 edge
    `httptest`；
  - 本地 fake：LLM/Context/SubAgent/Billing、14 个 workflow 端口、Bot 10 平台 HTTP、
    device tunnel、WorkerService、ComfyUI 上游。
- **缺口**：没有一组测试启动 `cmd/lobe-core` 与 `cmd/lobe-gateway` 两个真实进程，
  让 core 产生事件/AI Operation、gateway 消费并回投 Bot，或让真实 core River worker
  完成工作流。已有“端到端”均是单包内的真实 PG/Redis + fake 上游，不等于整装端到端。

## 3. L4A 首批能力对照

| 能力 | 已有交付 | 生产装配状态 | 真实端到端结论 |
| --- | --- | --- | --- |
| AgentRuntime 纯状态机 | `internal/domain/agent/core/runtime`，9 类指令、预算/取消/审批/子 Agent，golden 测试 | 未被 `cmd/lobe-core` 调用 | 纯内核，**不是运行链** |
| ContextEngine | `context` 8 阶段纯管线，TokenCounter 端口，3 个 golden | 无 `ContextBuilder` runtime 适配器 | 纯内核，**不是 RAG/记忆生产链** |
| RuntimeTransports | 9 端口定义；Tool/Store/Events/Clock/Approval/Billing 有实现 | LLM、ContextBuilder、SubAgent 缺失；StepExecutor 未构造 | **无法构造生产 StepExecutor** |
| River + 14 工作流 | 14 spec / 48 action、River 原子入队、lease/orphan/Cron/死信，真实 PG fake 测试 | `cmd/lobe-core` 未创建 River client、未注册 worker | 调度底座存在，**业务未运行** |
| Step 执行器/Operation lease/Intervention | `executor` 真实 PG/Redis 实现与测试，覆盖原子入队、超时、abort、审批续跑 | 未接入 core；intervention hooks 未注入；无生产 LLM/Context/SubAgent | 真实组件，**未装配** |
| Eval/Billing/Tier1 运行期动作 | eval PG runner、billing PG adapter、36 个 Tier1 工具、runtimebridge 与 11 个 Tier2/3 端口 | eval/billing 未启动；callAgent 无生产 invoker；Tier2/3 未接 core | 局部真实，**不是完整 Agent/Eval/工具链** |

### 3.1 RuntimeTransports 逐端口核对

| 端口 | 非测试实现 | 关键文件 / 结论 |
| --- | --- | --- |
| `LLMTransport` | **无** | 只有端口；`model/app/router` 没有适配成 AgentRuntime LLM 端口 |
| `ToolDispatcher` | 有 | `executor.RegistryToolDispatcher` 调用 `integration.ToolRegistry`；registry 只装 36 个 Tier 1 |
| `SubAgentDispatcher` | **无** | 只有端口；没有把子 Agent 转成下一 Operation 的真实适配器 |
| `ContextBuilder` | **无** | 纯 `context.Engine` 不访问 DB/Redis/S3；没有把 Memory/Knowledge/Document/Blob 端口接成 Builder |
| `OperationStore` | 有 | `executor.PGOperationStore`，真实 PG + 可选 Redis 镜像；但仍使用 `agent_operations` 等运行表 |
| `StreamSink` | 有 | `executor.RedisStreamSink` 写 `agent_runtime_stream:*`；gateway 不消费该 keyspace |
| `Clock` | 有 | `executor.runtimeClock`，注入系统时钟 |
| `ApprovalTransport` | 有 | `executor.PGApprovalTransport`，写 `agent_interventions`；真实 notification/resolution 由既有策略补齐 |
| `BillingTransport` | 有 | `billing.Adapter`，真实 PG 配额/usage/pricing；不是 `executor.New` 的默认自动依赖 |

结论：`runtime.RuntimeTransports.Validate()` 要求 9 个端口全部非空；当前生产组合缺少
3 个关键端口，且 `cmd/lobe-core` 没有创建 `executor.New`，所以“状态机单元测试可用”
不等于“Agent 可以被创建并运行”。

### 3.2 14 个工作流：契约已覆盖，业务 handler 未覆盖

基线 `apps/server/src/router-hono/workflows/` 有 15 个目录，但 `middlewares/` 不是
工作流，`workflows/index.ts` 实际挂载 14 个。L4A-2 的 14 个 spec 与 48 个 action 是
正确口径；spec §6.7 的“15”是旧目录计数，不应作为第 15 个工作流补齐。

| 工作流 | 非测试业务实现 | core worker / 生产触发 |
| --- | --- | --- |
| `memory-user-memory` | 无，仅 fake 端口 | 无 |
| `topic-auto-summary` | 无，仅 fake 端口 | 无 |
| `agent-eval-run` | 有 `eval.Runner.Execute`（PG store + 可注入 Case/Judge/External） | 无；Runner 未构造，CaseExecutor 也未接 StepExecutor |
| `agent-signal` | 无，仅 fake 端口 | 无 |
| `inbound-webhook` | 无，仅 fake 端口；无 HTTP receiver | 无 |
| `expertise-history` | 无，仅 fake 端口 | 无 |
| `expertise-rejection` | 无，仅 fake 端口 | 无 |
| `onboarding-understanding` | 无，仅 fake 端口 | 无 |
| `onboarding-task-recommendation` | 无，仅 fake 端口 | 无 |
| `goal` | 无，仅 fake 端口 | 无 |
| `task` | 无，仅 fake 端口 | 无 |
| `verify` | 无，仅 fake 端口 | 无 |
| `widget` | 无，仅 fake 端口 | 无 |
| `trash` | 无，仅 fake 端口 | 无 |

工作流层的 `EnqueueTx`、租约、退避、死信和 Cron 互斥已经由真实 PG 测试覆盖；但
`Ports` 的 14 个字段里只有 `AgentEvalRun` 有非测试实现，且 `cmd/lobe-core` 没有
`queue.New(...).Start`、`Engine.RegisterWorkers`、`PeriodicJobs`、`ReapExpiredLeases`
或 `ScanOrphans` 调用。因此“River 调度契约存在”不能替代“业务 worker 正在运行”。

### 3.3 Step 执行器、Operation 和 Intervention

已经交付的真实组件：

- PG `operation_leases` + Redis fast-path + fencing token；
- `agent_operation_step` / `agent_operation_timeout` River workers；
- step 结果、状态、usage、intervention 与下一 step 的同事务提交；
- waiting human/device/async 挂起、timeout 收割、Abort Pub/Sub 中断上游 context；
- Redis AgentState 镜像、`StreamEnvelope` 写 `agent_runtime_stream:*`；
- 真实 `agent_interventions` 写入，以及 resolution/cancel hook 触发下一步 job。

当前装配缺口：

- `cmd/lobe-core` 不导入 `executor`、`workflow` 或 `queue`，因此上述 worker 和 lease
  不会启动；
- `edge/assembly` 只为 hook/内部令牌提供 optional option，未在 `New` 中构造
  `StepExecutor`；`WithInterventionResolvedHook`/`WithInterventionCancelledHook`
  没有生产调用；
- `runtimebridge.NewStepExecutorInvoker` 存在，但 `cmd/lobe-core` 未传入
  `WithAgentInvoker`，所以 Tier 1 的 `callAgent`/群组 dispatch 保持 fail-closed；
- 真实 LLM、ContextBuilder、SubAgent 未注入，`StepExecutor` 本身无法满足
  `Validate()`；
- `HeteroOperationVerifier` 只在 `LOBE_INTERNAL_JWKS` 配置时可选生效，而 core
  没有 gRPC server，无法承接 gateway 的内部 operation 调用。

### 3.4 Eval、Billing 和 Tier 1 运行期动作

- `eval.Runner` 有真实 PG 持久化、评分、分页、k 线程、external adapter 和导入器，
  但它是**可注入运行器**：`CaseExecutor`、`JudgePort`、`ExternalEvalAdapter` 和
  `Workflow` 都需要调用方构造；没有代码在 `cmd/lobe-core` 构造它，也没有自动触发
  或定时轮询。
- `billing.Adapter` 有真实 PG quota/usage/pricing 实现，但 `StepExecutor` 不会默认
  创建它；即使 `StepExecutor` 被构造，仍需显式注入 `RuntimeTransports.Billing`。
- `edge/assembly` 注册了 36 个 Tier 1 工具，并通过 `Runtime.ToolRegistry()` 暴露。
  真实领域适配器覆盖了大部分管理/内容/交互动作；A2UI、Creds、Market 等有本地或
  可注入实现，但 `callAgent`/群组 dispatch 在未注入 `AgentInvoker` 时仍 fail-closed。
- L4B 的 11 个 Tier 2/3 端口只在 gateway 的 `tools.Bundle` 内创建，没有注册到 core
  的 `ToolRegistry`，也没有 core→gateway 的调用桥。故“Tier 2/3 有真实 HTTP/device/
  parked 端口”不等于 AgentRuntime 可以调用它们。

## 4. L4B 首批能力对照

| 能力 | 代码与挂载 | 真实链路结论 |
| --- | --- | --- |
| Resumable EventBus | `gateway/eventbus` + `platform/redis/eventstream`，HTTP/SSE/WS 路由已挂，真实 Redis 测试 | **消费者已装配，生产者缺失**；core 无 publisher，且 keyspace 不一致 |
| Device Gateway | WS `/ws`、gRPC `DeviceGatewayService`、设备控制 API、Redis ticket 与真实认证 SQL 已在 gateway 装配 | **服务端可连接**；CLI/Desktop 的 device client 切换未做（L5） |
| Bot Gateway | 10 平台 adapter、webhook HTTP 路由、SQL resolver、Manager 已装配；BotGateway gRPC 已注册 | **webhook 半边可用**；core 无 BotInbound 服务且无 gRPC listener，出站 core→gateway 无调用 |
| Collab Room WS | `/api/collab/ws`、房间/awareness/二进制更新、真实 `WorkerMerger` 已装配 | **Rust merge 已接**；无 PG `Persister`、无 base snapshot hydration，重启不保留 |
| MCP 隧道 | `gateway/mcpbridge` 有 HTTP/cloud/device stdio handshake 和 device relay | **库已存在但未暴露给 core**；gateway assembly 只构造/访问，未接 core ToolRegistry |
| Tier 2/3 Runner | `gateway/tools` 有 HTTP Runner、device relay、SSRF、动态审批、parked ticket | **gateway 内可测试**；core 无调用入口，ticket 仅 `MemoryTicketStore` |

### 4.1 EventBus：有消费者，没有真实生产者

代码证据：

- gateway `eventstream` 的逻辑流前缀是 `gateway:event:<stream>`，并保存
  `stream_id/seq_id/emitted_at/event_type/payload_json`；
- core `executor` 写的是 `agent_runtime_stream:<stream>`（以及独立 seq key），并写
  `envelope` 字段；
- 仓库里 `eventstream.Publish` 没有非测试调用方；`cmd/lobe-core` 没有事件发布/
  outbox，也没有 conversation/knowledge 领域事件进入 EventBus；
- gateway 的 `GET /events/{streamID}`、`/events/{streamID}/ws` 只能读到人工预置或
  测试发布的 stream，生产上的 core 对话/AI 输出不会出现在这些路由。

因此 EventBus 不是“core 生产、gateway 扇出”的规格链路，而是两侧各自有一份 transport
实现。必须在第三批把 keyspace、seq 分配、owner/workspace 元数据以及失效重放统一，
最好用业务事务 outbox 保证事件不丢。

### 4.2 Bot Gateway 与 Inbound Webhook

已存在：

- `POST /api/agent/webhooks/{platform}` 与 `POST /api/agent/webhooks/{platform}/{appID}`；
- 10 平台验签、解析、回复/更新 adapter，SQL resolver 复用 system/agent/messenger
  provider 表和 KeyVaults；
- gateway 侧 `BotGatewayService.SendReply/StreamUpdate` gRPC 服务已注册；
- `BotInboundService.DeliverInbound` 的 proto/生成物已存在。

仍缺：

- core 没有 gRPC server，也没有 `BotInboundService` 实现；gateway 配置
  `LOBE_GATEWAY_CORE_GRPC_ADDR` 后也没有可连接的目标；
- core 没有调用 `BotGatewayService` 的 outbound 代码，因此 Bot 回复/流式更新不会
  经 gateway adapter 发出；
- 通用 `inbound-webhook` 业务与 Bot webhook 是两条链：仓库没有 `/api/webhooks/*`
  HTTP receiver、签名/secret 校验路由、wake/retry 调度或
  `workflow.InboundWebhookPort` 真实实现；
- WeCom/DingTalk/QQ/Line 的长连接客户端未实现，当前只有 webhook adapter 面和
  fake 平台测试。

### 4.3 Device、Collab 和外部工具

- **Device**：设备 WS/gRPC 服务、认证、ticket、在线 registry、Shell/PTY/Git/File
  白名单转发和 LLM relay 均在 gateway 代码中，且 `cmd/lobe-gateway` 监听并注册。
  真实设备客户端仍然在 CLI/Desktop，仓库没有切到新隧道协议（L5），所以在生产上
  `gateway` 会等不到真实设备连接。这不是 gateway 服务端缺失，而是 L5 客户端切换
  前置。
- **Collab**：`WorkerMerger` 是真实 `WorkerService` gRPC 适配器，默认地址来自
  `LOBE_WORKER_ADDR`（默认 `127.0.0.1:50051`），因此 Rust merge 端口不是“只有
  interface”。但 `Hub` 的 `Persister` 在 assembly 中没有注入，房间只有内存；
  空房间会 bootstrap 一个空 Markdown 文档，已有文档的 base snapshot 也没有加载
  接口。不能在重启后恢复协同文档。
- **MCP / Tier 2/3**：包内真实 HTTP Runner、device relay、SSRF 和 parked/approval
  服务已有；它们没有接到 core `ToolRegistry`，也没有暴露为 core 可调用的 gRPC/HTTP
  入口。`MemoryTicketStore` 不跨进程、不跨重启，parked 状态无法满足生产恢复语义。

## 5. L3 遗留到 L4 的生产链核对

| 遗留项 | 当前状态 | 是否应在 L4 完成 |
| --- | --- | --- |
| model 域真实 LLM 运行时 | `model/app/router` + 6 协议内核 + 93 家声明式 provider 已存在，具备 HTTP/中间件/SSE/usage/tracing 组件；但 core、executor、model 之间没有 `LLMTransport` 适配器，也没有 core 调用链 | **是**：L4 必须完成“RouterRuntime → AgentRuntime LLMTransport → StepExecutor”的真实装配；真实外部 provider 验收可放 L6 |
| prompt-cache 稳定性 | 只有 OpenAI usage 的 `PromptCacheHitTokens` 归一化字段；没有请求侧 `cache_control`/缓存断点/稳定 system+tool+history 前缀策略。`model/app/README` 明确把 prompt cache controls 列为延后 | **是**：至少完成请求构造、稳定前缀/缓存断点、 Anthropic/OpenAI 能力映射与回放测试；provider 实测放 L6 |
| knowledge ingestion phase C | `KnowledgeIngestService`、`DocumentParseWorker`、`ContentChunkWorker` 和 PG chunk/embedding 测试存在；但 `NewUploadServiceHandler(db)` 默认构造 `NewKnowledgeIngestService(db)`，没有 `chunkWorker`、file reader 或 embedding generator。`IngestUploadedFile` 在 worker 为 nil 时直接返回 Document，不执行 parse/chunk/embedding | **是**：把 S3 reader、worker client、embedding provider、queue/retry 注入 `lobe-core`；in-memory/tmp S3/worker 测试可在 L4，真实集群验收 L6 |
| knowledge FTS / cleanup workers | `FtsSyncDrainWorker`、`EnqueueFtsSyncDrain`、`UploadCleanupRunner` 有真实 PG/Redis/Rust client 契约测试；没有 `cmd/lobe-core` 的 River worker 注册、周期注册或运行日志 | **是**（worker/periodic 装配）；真实 ES 索引运维和容量压测 L6 |
| workspace 四个 Project services | `ProjectReviewService`、`ProjectSiteService`、`ProjectAgentService`、`ProjectChatGroupService` 已通过 `ProjectOpsHandler` 挂载并接真实 PG store，CRUD/状态约束测试存在 | **部分**：CRUD 已闭环；自动评审、site 部署、agent 执行、chat group 触发仍无 AgentRuntime/workflow 装配，属于 L4 收口 |
| S3 | `NewS3ObjectStorageFromEnv`、`NewS3FileURLAccessorFromEnv`、`NewS3FileContentReaderFromEnv` 是真实客户端；Upload/Trash/DocumentParse 部分路径可选注入，但 `KnowledgeIngestService` 默认未接 reader | **L4 接边界，L6 做真实部署验收**：L4 用本地/仿真 S3 验证端到端对象流；L6 用真实对象存储/权限/容量 |
| Elasticsearch | `ElasticsearchFtsSearchHTTPClient`、provider 选择配置和 FTS outbox 已在 L3 实现；没有真实 drain/reindex worker 装配 | **L4 接 worker，L6 做集群**：L4 用可控 HTTP fake/ES 容器验证索引消费；L6 做集群、重索引和压测 |
| Redis | core 和 gateway 都创建 Redis manager；gateway 的 EventBus/LLM Relay/device ticket 已使用；L4A 的 lease/abort/state/stream store 只在 executor 测试中真实使用，core 未构造 executor | **是**：L4 必须让 core runtime 真正构造这些 Redis 运行态；Redis HA/故障演练 L6 |
| 真实 LLM | 有可替换协议/HTTP runtime 与 provider auth，但没有真实 core 网络调用；所有交付测试都是本地 HTTP/协议 fake | **L4 完成核心装配，L6 完成公网 provider 验收**；不应把 fake LLM 当作真实 LLM 端到端证据 |

### 5.1 关键生产链结论

- **模型链**：`model` 的协议/路由器是真实可编译代码，但没有被 `executor` 使用；当前
  `cmd/lobe-core` 没有创建任何 AI operation 或 LLM 请求。
- **知识入库链**：上传完成会落 file 与 Document，但默认 handler 没有传 worker，
  所以 phase C 的 parse→chunk→embedding 在真实 `lobe-core` 上是跳过的，不是“未测但
  已运行”。
- **项目链**：四个 Project service 的 API 和 PG 持久化是真实挂载的；缺的是从项目
  评审请求到 goal/task/verify/AgentRuntime 的业务触发与状态同步，不是 API 路径本身。
- **外部服务边界**：S3/ES/Redis/LLM 的客户端与端口不是空白，但“客户端存在”与
  “composition root 注入并启动”是两回事。L4 必须完成后者；真实云资源的部署、
  权限、TLS、故障和性能验证按 L6 处理。

## 6. (a) Layer 4 仍必须补的阻塞项

| 优先级 | 阻塞项 | 当前证据 | 最小关闭条件 |
| --- | --- | --- | --- |
| P0-1 | core 无 River/Operation 运行期装配 | `cmd/lobe-core` 未导入 queue/executor/workflow；未启动 queue、periodic、reaper | `cmd/lobe-core` 启动 River worker、StepExecutor、workflow engine、periodic 与优雅停机；真实 PG 测试覆盖 |
| P0-2 | 缺少真实 LLM/Context/SubAgent runtime ports | `RuntimeTransports.Validate()` 缺 3 个；`executor` 无法在生产构造 | 通过 model router、ContextEngine+memory/knowledge、子 Operation 适配器注入；StepExecutor 可用且不依赖 fake |
| P0-3 | 14 工作流只有 eval 有真实业务实现，且无 core worker | `workflow.Ports` 13 个只有 `_test.go` fake；`workflow.Engine` 未在 core 创建 | 14/14 port 非测试实现、事务入队触发点、worker 注册、Cron/reaper/orphan 可运行 |
| P0-4 | EventBus 无 core 生产者且与 `agentstream` 不同 keyspace | `eventstream.Publish` 无非测试 caller；`agent_runtime_stream` ≠ `gateway:event` | core 领域事件/Operation 事件进入统一持久流；gateway 真实消费；断线补帧、重启重放验证 |
| P0-5 | Bot 与通用 inbound webhook 无闭环 | core 无 gRPC server/BotInbound；gateway inbound sink fail-closed；无 `/api/webhooks/*` receiver/retry | core gRPC + BotInbound + BotGateway 调用链；通用 webhook receiver、持久重试/workflow wake |
| P0-6 | knowledge ingestion phase C 默认被跳过 | `NewUploadServiceHandler` → `NewKnowledgeIngestService(db)` 无 worker/fileReader；`IngestUploadedFile` 在 nil worker 直接返回 | upload Complete 在真实装配下执行 parse→chunk→embedding；FTS drain/upload cleanup 有调度 worker |
| P1-1 | Collab 没有持久化和已有快照恢复 | assembly 未 `WithPersister`；`Hub` 仅内存，空房间 bootstrap 空 Markdown | PG snapshot/update/state vector 持久化与加载；房间销毁/进程重启后恢复；Rust merge 真实调用 |
| P1-2 | MCP/Tier 2/3 与 AgentRuntime 未接 | `mcpbridge`、`gateway/tools` 只在 gateway 内构造；core `ToolRegistry` 仍 36 个 Tier 1；ticket 是内存 | core 有可调用 gateway 的端口/路由；11 个 Tier 2/3 注册需要走真实 dispatcher；parked ticket 可持久恢复 |
| P1-3 | Project 四个 service 缺自动业务流 | 4 service 已挂载/PG 可用，但没有 workflow/Agent 触发 | Review/Goal/Task/Verify/Site 等业务触发通过 River/Operation 真实落库并可见；外部部署仍留 L5/6 |
| P1-4 | Tier 1 `callAgent`/群组执行默认 fail-closed | `edge/assembly` 无 `WithAgentInvoker` 调用；`runtimebridge` 未接 StepExecutor | core 创建 `StepExecutorInvoker` 并注入 assembly；callAgent/群组 dispatch 使用真实 operation |

## 7. (b) 明确属于 Layer 5 / Layer 6 的延后项

- **L5 前端与客户端切换**：Web/Mobile `src/services` 改 ConnectRPC，移除 TRPC/
  superjson；H5、CLI、Desktop 使用新 Device Gateway 隧道和 OIDC 登录；设备端真实
  Shell/PTY/Git/文件进程管理；SPA、`/f/:id`、头像/对象存储流式代理、SEO 托管。
- **L5 登录/边缘面**：core 的浏览器 Session/OIDC/JWKS、`/oidc/*`、`/.well-known/*`、
  回调与 token 交换；目前 gateway 侧有 SQL auth adapter，但 core HTTP 登录面未切换。
- **L5 外部平台部署与本地上线**：真实 Discord/Slack/Telegram/飞书/钉钉/企微/微信/
  QQ/Line/iMessage 凭据与长连接、真实 Bot 平台 webhook 注册、真实邮件/SMTP/IMAP、
  OAuth 回调、Composio/marketplace；这些是外部部署/平台接入，不应靠 fake adapter
  计入 L4 准出。
- **L6 外部基础设施与压测**：真实 S3/ES/Redis/PostgreSQL 集群接线验收、TLS/mTLS、
  Prometheus/OTel exporter、故障注入、数据迁移、100% 长连接保持率、10k 并发聊天、
  百兆 PDF 与 FTS 压测、Node vs Go+Rust 同口径 benchmark。
- **L6 真实 provider 与产品验收**：公网 LLM/Image/Speech/Video/Music provider 凭证
  下的请求/流式/错误/计费验收，冻结产品仓 `e2e/` Playwright 与 OpenResponses/OIDC/
  MCP 合规套件；L4 的本地 fake/VCR 证据不能替代这些验收。
- **非阻塞 L3 语义残余**：如统一 Trash 的其它 roots、部分 transfer/自定义权限、
  workspace audit 导出、OIDC provider 细节、channel 实时长连接、Meeting 音视频等，
  在它们不影响 L4 运行链时继续留在 L5/L6 或 L3.x 收口。

## 8. (c) 文档过期项

| 文档位置 | 漂移 | 处理建议 |
| --- | --- | --- |
| `docs/development/native-backend-migration-spec.md` §6.7 标题“15 个持久化工作流” | 表与基线实际均只有 14 个；第 15 个目录是 `middlewares/` | 改为“14 个持久化工作流（`middlewares/` 不计）”或注明 15 目录口径 |
| 同 spec §8 的 Layer 4 / Layer 5 边界 | Layer 4 准出要求 runtime，但 `cmd/lobe-core` 全量装配被写在 L5；当前产生了“只有包、没有进程”的空档 | 明确：L4 负责 core 内部 River/Step/gRPC 最小运行装配，L5 负责 edge HTTP/登录/SPA 与客户端切换 |
| `cmd/lobe-gateway/README.md` L4B-2 段 | 将 `BotInboundService` 列为已装配契约，容易读成 core 已实现；当前 core 无 gRPC listener | 标注“gateway 侧已实现，core 侧待 L4B 第二批接线”，或改为当前真实状态 |
| `internal/gateway/README.md` §7 | 写“由 lobe-core 实现” `BotInboundService`，但 core 没有实现 | 同上；否则会把 proto 声明误读为运行能力 |
| `internal/domain/agent/executor/README.md` 的边界说明 | 写“真实编排由 L4A-4/L5 接线”；L4A-4 已交付但没有完成真实装配 | 改为“L4 第二批待补 LLM/Context/SubAgent 与 core composition”，并在实现后删除 |
| `internal/workflow/README.md` §8 | 写 14 个端口待 L4A-3/4 接入；实际仅 eval 有实现，其余仍只有 fake | 更新为当前 1/14 已实现 + 首批未装配事实，避免把契约等式当作完成 |
| 各 L4 交付报告 | 报告本身大多明确列出“未实现/延后”，但“集成记录”只证明分支合并和门禁通过 | 在集成记录中补一句“未证明 core/gateway 双进程端到端运行”，防止下游按“可运行”引用 |

## 9. 未接入运行期的模块清单

以下模块在当前 HEAD 有代码/测试，但没有进入 `cmd/lobe-core` 的真实启动图：

1. `internal/domain/agent/core/runtime`、`internal/domain/agent/context`：无 runtime
   caller，纯内核未被组装。
2. `internal/domain/agent/executor`：PG/Redis executor 只在测试中创建；没有
   `executor.New`、`RegisterWorkers`、`HandleInterventionResolved` 运行调用。
3. `internal/domain/agent/eval`：`eval.Runner` 有实现但未构造；`agent-eval-run`
   没有 core worker。
4. `internal/domain/agent/billing`：PG adapter 未注入真实 `StepExecutor`。
5. `internal/workflow`：Engine/14 spec 未在 `cmd/lobe-core` 创建；无
   `EnqueueTx` 生产调用、无 worker 注册、无 periodic/reaper。
6. `internal/platform/queue`：River 客户端封装只在测试中启动；core 未创建 queue。
7. `internal/platform/redis/{agentlease,agentabort,agentstate,agentstream}`：代码和
   Redis 测试存在，但 core 不创建 executor，因此这些键在生产流程不会产生。
8. `internal/platform/redis/eventstream`：gateway 创建了 store/hub，但没有 core
   事件 producer；`Publish` 无非测试调用方。
9. `internal/gateway/eventbus`：HTTP/SSE/WS consumer 已挂载，但没有真实流来源。
10. `internal/gateway/bot`：webhook HTTP 路由已挂载，但 inbound sink 默认 nil，
    core 无 `BotInboundService`，core 无 outbound BotGateway 调用。
11. `internal/gateway/collab`：WS/hub/WorkerMerger 已挂载，但 persister 未注入，
    无已有文档 hydration。
12. `internal/gateway/mcpbridge`：构造了 relay，但没有 core 可访问的握手/stdio
    调用入口；测试只用本地 fake device caller。
13. `internal/gateway/tools`：11 个 Tier 2/3 registry 未接到 core ToolRegistry；
    `MemoryTicketStore` 仅内存。
14. `internal/domain/knowledge/wiring.KnowledgeIngestService`：默认没有 chunk worker、
    file reader 或 embedding generator，上传完成不会真实 parse-to-chunks。
15. `internal/domain/knowledge/wiring.FtsSyncDrainWorker` / `UploadCleanupRunner`：
    有实现与测试，但没有 core River/periodic 注册。
16. `internal/domain/model/app/router` 等模型运行时：没有适配为 runtime LLMTransport；
    prompt-cache 请求控制仍缺。
17. `internal/domain/workspace` 的 ProjectOps API 已有真实 PG 挂载，但自动评审/
    部署/Agent/ChatGroup 业务触发没有 workflow/Operation 接线。

## 10. 建议的 Layer 4 第二批 6 个任务

建议执行顺序：**1 → 2 →（3、6 并行；3 完成后再开 4；5 可在 2 后与 3/4 并行）**。
每个任务的“验收重点”都要求用真实 core/gateway 进程或真实 PG/Redis 组合证明，不能只
以包级 fake 测试代替。

### T1. L4A-5：AgentRuntime 真实端口与 prompt-cache 稳定化

- **范围**：实现并注入 `runtime.LLMTransport`（接 `model/app/router` 的 6 协议、
  provider auth、trace、usage、取消和错误映射）、`ContextBuilder`（ContextEngine +
  memory/knowledge/document/blob/token ports）、`SubAgentDispatcher`（子 Operation
  扇出）；把 `billing.Adapter`、`OperationStore`、StreamSink、ApprovalTransport、
  ToolDispatcher、Clock 组合进生产 `StepExecutor`；把 `StepExecutorInvoker` 接到
  `edge/assembly`，使 Tier 1 的 callAgent/群组动作不再 fail-closed。补齐
  Anthropic/OpenAI 请求侧 prompt-cache 控制、稳定前缀与 usage 回传。
- **依赖**：无（L4 首批基线）。
- **建议执行者**：Pi（runtime adapters/assembly）；Codex（model router 与
  prompt-cache 控制）。审查：小满 + acceptance。
- **验收重点**：真实 PG/Redis + 本地 mock LLM 下完成一次多步工具调用、审批、
  abort、子 Agent 和 usage/billing；同一稳定前缀的两次请求产生一致的 cache 控制；
  生产 `cmd/lobe-core` 能构造 StepExecutor，生产路径不依赖 fake transport。

### T2. L4A-6：core River 生命周期与 14 工作流业务闭环

- **范围**：在 `cmd/lobe-core` 创建并启动 River queue、注册 Step/Timeout/Eval/
  Workflow workers；启动 `workflow.PeriodicJobs`、lease reaper、orphan scan、上传
  cleanup/FTS drain；实现其余 13 个工作流端口并接入真实 domain service；把
  memory、topic-summary、eval、signal、expertise、onboarding、goal、task、verify、
  widget、trash、inbound webhook 的事务触发接入 `EnqueueTx`；让 eval 使用真实
  `StepExecutor`/CaseExecutor/Judge/External 适配器。
- **依赖**：T1。
- **建议执行者**：Pi（workflow/domain handlers）；Codex（core scheduler/composition）。
  审查：小满。
- **验收重点**：14/14 端口均有非测试 handler；真实 PG 事务失败回滚 job，提交后
  worker 执行并可观测；Shell 启动 `lobe-core` 后 worker/Cron 运行、停机可优雅结束。

### T3. L4B-3：统一 core 领域事件到 Resumable EventBus 的生产链

- **范围**：选定并统一 `agentstream`/`eventstream` 的 keyspace、seq、envelope 和
  owner/workspace 元数据；用事务 outbox 或等价机制发布 conversation、AgentRunBoard、
  document/topic 评论和 Operation stream 事件；让 gateway EventBus 只消费统一流，
  完成重启、断线补帧、慢消费者隔离和跨进程重放；保留 abort/control channel 的边界。
- **依赖**：T2。
- **建议执行者**：Codex（event transport/gateway）；Pi（core outbox/domain 事件）。
  审查：小满。
- **验收重点**：真实 `lobe-core` 产生一次 Operation/对话事件，真实
  `lobe-gateway` 的 SSE/WS 客户端收到；断开后带 `last_seq_id` 重连无缺口；core
  重启后已持久事件仍可补帧；复杂 workspace/owner 授权拒绝路径可验证。

### T4. L4B-4：Bot Gateway 与通用 Inbound Webhook 闭环

- **范围**：为 core 增加内部 gRPC listener 并实现 `BotInboundService.DeliverInbound`；
  将 inbound 消息幂等映射为 operation/工作流；在 core 通过 `BotGatewayService` 发送
  回复和流式更新；增加通用 inbound webhook HTTP receiver（平台验签、限流、幂等）、
  `workflow.InboundWebhookPort` 真实 wake/sweep、重试/死信/清理 worker。
- **依赖**：T2、T3（流式回复依赖统一事件链）。
- **建议执行者**：Codex（gateway/core gRPC 与 webhook receiver）；Pi（Operation/
  workflow 触发与幂等）。审查：小满。
- **验收重点**：fake 平台 webhook 经 gateway → core gRPC → Operation → core 回复 →
  gateway → fake 平台完整往返；无效签名/重复消息/临时失败有明确结果；通用 webhook
  失败进入重试/死信，不是静默丢弃。

### T5. L4B-5：Collab 持久化、MCP/Tier 2/3 与 AgentRuntime 接入

- **范围**：实现 Collab PG `Persister` 和 base snapshot hydration，保存 update/
  state vector/压缩快照并支持进程重启恢复；把 MCP device stdio/cloud 握手接入 core
  ToolRegistry/调用链；把 gateway Tier 2/3 的 HTTP Runner、device relay、SSRF 和
  approval 端口接到 core 的工具执行路径；以 PG/Redis/TTL 持久化 parked ticket 与
  resume/cancel/timeout。
- **依赖**：T1、T2（工具执行/Operation 和 worker）；可与 T3 并行。
- **建议执行者**：Codex（Collab/MCP/Tier 2/3 gateway）；Pi（core ToolRegistry/
  parked operation）。审查：小满。
- **验收重点**：两个 WS 客户端经过 Rust WorkerService 合并后断线再连接仍得到同一
  文档；core 发起 Tier 2/3 调用能 park 并在重启后 resume；MCP 工具经设备隧道完成
  握手/调用，审批拒绝不执行。

### T6. L4C-1：Knowledge/FTS 与 Project 业务生产链收口

- **范围**：在 core assembly 注入 S3 reader、Worker client、embedding generator 和
  durable task，替换默认无 worker 的 `KnowledgeIngestService`；让 Upload Complete
  走 parse→chunk→embedding，并注册 FTS drain/upload cleanup/相关周期任务；把
  ProjectReview/Site/Agent/ChatGroup 的运行时触发接入 Goal/Task/Verify/Agent Operation
  workflow，补齐真实 PG 状态回写；真实外部 S3/ES/provider 部署验收留给 L6。
- **依赖**：T2；与 T1 的 model adapter 共享 embedding/LLM 端口。
- **建议执行者**：Pi（knowledge/project wiring）；Codex（worker/queue 与 provider
  适配）。审查：小满。
- **验收重点**：上传完成在真实装配下出现 Document、chunks 和 embeddings；失败可重试
  且不重复；FTS drain 与 cleanup 有可观测 worker；Project 四服务的评审/任务触发产生
  可见 workflow/Operation，CRC/权限/作用域仍正确。

## 11. 门禁与工作区记录

本次审计在基线 `e6d554cbd5a3e7ed39760f421203cc6379c508d3` 上执行（worktree：
`/home/hardy/Workspace/LobeHub/lobehub-native-layer4-reconcile-audit-ay`）：

```text
=== go build ./... ===
BUILD_EXIT=0
=== go vet ./... ===
VET_EXIT=0
=== golangci-lint run ./... ===
0 issues.
LINT_EXIT=0
=== make gen-check ===
cd proto && buf generate
sqlc generate
GEN_EXIT=0
```

门禁未产生生成物差异；审计不创建临时数据库、不改业务代码、不 push。报告提交后使用
`git status --porcelain` 与 `git rev-parse HEAD` 复核最终工作区与提交 SHA。

## 12. 审计结论一句话

**L4 首批完成的是“可测试的内核 + 可挂载的部分适配器”，不是“真实装配并端到端可运行”；
下一批必须先补齐 T1/T2 的 core 运行期，再分别收口 EventBus、Bot/Webhook、Collab/
Tier 2/3 与 Knowledge/Project 生产链。**
