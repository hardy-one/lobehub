# LobeHub 服务端系统性重构与迁移方案（Go + Rust 架构规范）

> **文档定位**：面向执行团队的完整系统性重构技术方案与交付规格书。
> **冻结基准版本**：LobeHub `v2.3.9`（Git Commit `5270b46b30a`，2026-12-18），不再跟随上游演进，一次性完成全量重构与切换。
> **核心目标**：验证 LobeHub 迁移至编译型语言栈的**工程可行性**、**大规模代码库长期可维护性**与**可量化的服务端性能跃升**。

---

## 1. 基准盘点与架构公理

### 1.1 冻结版本体量与边界清点

以下数据提取自冻结基准仓库，作为本次重构的**完整功能范围清单（Scope Baseline）**：

| 资产维度 | 冻结版本实测规模 | 基准代码位置 |
| :--- | :--- | :--- |
| 服务端核心代码 | ~2,439 文件 / ~44.9 万行 TS | `apps/server/src/` |
| 共享与核心包 | 132 个包 / ~5,532 文件 / ~83.3 万行 TS | `packages/*` |
| 数据库 Schema | 91 个 Schema 模块 / **~267 张 PG 表** | [`packages/database/src/schemas/index.ts`](../../packages/database/src/schemas/index.ts) |
| tRPC 控制面 | 4 组路由（`lambda` 155+ / `async` / `mobile` / `tools`），**~1,739 个 procedure** | [`apps/server/src/routers/lambda/index.ts`](../../apps/server/src/routers/lambda/index.ts) |
| 文件路由（REST/OIDC/Stream） | **37 个** `route.ts` 端点 | `apps/server/src/routeHandlers/` |
| Hono 异步/回调子路由 | Agent / Device / Webhook / Composio / Devtools / AcceptanceReview | [`apps/server/src/router-hono/index.ts`](../../apps/server/src/router-hono/index.ts) |
| 持久化工作流 | **15 个** Upstash Workflow 端点 | `apps/server/src/router-hono/workflows/` |
| LLM 适配层 | **93 家**模型 Provider（~5.7 万行） | `packages/model-runtime/src/providers/` |
| 内置工具 | **49 个** `builtin-tool-*` 包 | `packages/builtin-tool-*` |
| IM 平台适配器 | **10 大平台**（Discord/Slack/Telegram + 7 个自研 Adapter） | `packages/chat-adapter-*` + `@chat-adapter/*` |
| Redis 业务域 | **37 个**独立 Redis 领域模块 | [`apps/server/src/services/redis/index.ts`](../../apps/server/src/services/redis/index.ts) |
| 前端服务边界 | **169 个**客户端服务文件（~1,911 处 tRPC 调用） | `src/services/` |

### 1.2 四条架构公理

本次重构**严禁按 TS 文件 1:1 机械翻译**，必须通过以下四条硬原则根治历史平面膨胀：

1. **按物理特性划界，拒绝微服务碎裂**：全系统仅部署 **3 个物理可执行体**（无状态业务单体 `lobe-core`、有状态长连接守护 `lobe-gateway`、重计算与索引引擎 `lobe-worker`）。所有业务域内聚在一个模块化单体内，消除分布式事务与网络序列化税。
2. **协议与数据驱动，消灭命令式样板**：93 家模型厂商收敛为 **6 个协议内核 + 声明式 TOML 配置**；49 个内置工具按物理位置分层执行；以单一 Protobuf 契约生成 Go / Rust / TypeScript 三端强类型代码，彻底淘汰 tRPC + SuperJSON。
3. **纯逻辑内核与 I/O 严格隔离**：`AgentRuntime` 状态机、`ContextEngine` 上下文管线、权限求值与计费规则保持 **零 I/O 纯函数/纯状态机**，确保毫秒级确定性回放测试。
4. **边界靠机器守护，不靠文档约定**：模块隔离、无循环依赖、SQL 编译期校验、API 破坏性变更检测全部进入 CI 强门禁。

---

## 2. 技术栈定型与物理拓扑

### 2.1 双核语言分工（Go + Rust）

| 可执行体 | 语言与核心栈 | 定位与职责 | 物理独立理由 |
| :--- | :--- | :--- | :--- |
| **`lobe-core`** | **Go 1.24+** · ConnectRPC · `pgx/v5` + `sqlc` · `River`（PG 事务队列）· `ory/fosite` (OIDC) · OTel | 无状态主服务：7 大业务限界上下文、6 协议 LLM Gateway、Agent 编排器、15 个工作流、SPA 托管 | 秒级编译、极低心智负担、Goroutine + `context.Context` 天然契合高并发流式与超时取消；无状态可随时零中断水平扩缩容 |
| **`lobe-gateway`** | **Go 1.24+** · `coder/websocket` · gRPC Client · Redis Streams | 有状态长连接守护：10 大 IM Bot 长连接、Device RPC/PTY 隧道、Resumable SSE/WS 事件扇出、协同房间 WS 入口 | 与 `lobe-core` 生命周期解耦——滚动发布 `lobe-core` 时**绝不断开**在线设备隧道、IM 长连接与协同会话 |
| **`lobe-worker`** | **Rust** · Tokio · Tonic (gRPC) · `sqlx` · `tiktoken-rs` · `yrs` · PDF/Office 解析库 · `image` | 纯计算与高吞吐数据节点：文档解析与切块、BPE Token 估算、图片/FFmpeg 预处理、Yjs CRDT 合并、FTS Outbox 批量索引 | 零 GC 抖动、严格内存上限与多核满载；物理隔离确保解析百兆 PDF 或大规模重建索引时，主对话 P99 零抖动 |

> [!TIP]
> **本地开发与轻量自托管模式**：`lobe-core` 与 `lobe-gateway` 均为 Go，内部通过清晰接口组装，可提供一个合并入口二进制（`lobe-all-in-one`）配合单个 `lobe-worker` 二进制运行，总容器镜像 < 60MB。若团队希望单语言起步，也可在保留同样 7 域与 Layer 0→6 架构的前提下将重计算收敛为纯 Go + 外部静态库/子进程。

### 2.2 系统全景拓扑

```mermaid
flowchart TB
    Clients["Clients (Web SPA / Mobile / Electron / CLI / API / IM Platforms)"]

    subgraph Core["1. lobe-core (Go 模块化单体 · 无状态)"]
        Edge["Edge Layer: AuthN / RateLimit / OTel / ConnectRPC / REST / OIDC / SPA"]
        Domains["7 Bounded Contexts: identity · conversation · model · knowledge · agent · workspace · integration"]
        WF["Durable Workflows & Scheduler (River PG Queue)"]
        Edge --> Domains
        Domains <--> WF
    end

    subgraph GW["2. lobe-gateway (Go · 有状态长连接)"]
        SSE["Resumable SSE/WS Event Bus (Redis Streams + seq_id)"]
        DevGW["Device Gateway (WS/PTY/Git/LLM Relay)"]
        BotGW["Bot Gateway (10 IM Platforms)"]
        CollabWS["Collab Room WS Proxy"]
    end

    subgraph Worker["3. lobe-worker (Rust · 重计算与索引)"]
        Parse["lobe-parse (PDF/Office/Chunking)"]
        Token["lobe-token (tiktoken-rs BPE)"]
        Media["lobe-media (Image/FFmpeg)"]
        Collab["lobe-collab (yrs CRDT Engine)"]
        FTS["lobe-fts-sync (Outbox -> PG/ES)"]
    end

    Infra[("PostgreSQL 17 (pgvector + pg_search + River) · Redis · S3")]

    Clients -->|"ConnectRPC / HTTPS / OIDC"| Edge
    Clients <-->|"WS / SSE / Bot Webhook"| GW
    Core <-->|"Internal gRPC (Protobuf v3)"| GW
    Core -->|"Internal gRPC"| Worker
    CollabWS -->|"Internal gRPC"| Collab
    Core --> Infra
    GW --> Infra
    Worker --> Infra
```

---

## 3. 仓库结构与机械化架构治理

### 3.1 统一目录布局

```text
lobehub-native/
├── proto/
│   ├── buf.yaml
│   ├── buf.gen.yaml
│   └── lobehub/
│       ├── common/v1/          # ErrorDetail, PageCursor, StreamEnvelope, Empty
│       ├── v1/                 # 对外 ConnectRPC 契约，按 7 大上下文分目录
│       │   ├── identity/
│       │   ├── conversation/
│       │   ├── model/
│       │   ├── knowledge/
│       │   ├── agent/
│       │   ├── workspace/
│       │   └── integration/
│       └── internal/v1/        # core <-> gateway <-> worker 内部 gRPC 契约
├── gen/
│   ├── go/                     # buf 生成（严禁手改）
│   ├── rust/                   # tonic-build / prost 生成（严禁手改）
│   └── ts/                     # @connectrpc/connect-es 生成，直接供前端 src/services 消费
├── db/
│   ├── migrations/             # 单一 SQL 迁移链（Goose / Atlas 管理）
│   ├── schema.sql              # 自动导出的权威 Schema 快照
│   └── queries/                # 按 7 大限界上下文分目录的 sqlc 查询文件
│       └── <context>/*.sql
├── cmd/
│   ├── lobe-core/main.go       # 显式依赖装配 + 优雅停机（不使用反射型 DI 容器）
│   └── lobe-gateway/main.go
├── internal/
│   ├── kernel/                 # 跨域极薄原语：PrefixedID, Error, ActorContext, Clock
│   ├── platform/               # 纯基础设施，零业务依赖
│   │   ├── postgres/           # pgxpool + TxManager + WorkspaceWhere helper
│   │   ├── redis/              # 37 个类型化领域 Redis 仓储（严禁业务层拼裸 Key）
│   │   ├── storage/            # S3 客户端与预签名
│   │   ├── crypto/             # KeyVaults AES-GCM + JWT/HMAC 轮换
│   │   ├── queue/              # River 封装 + Outbox 投递器
│   │   ├── ssrf/               # 安全 HTTP Client（防内网探测）
│   │   └── telemetry/          # OTel Trace / Metrics / slog
│   ├── edge/                   # HTTP/ConnectRPC 中间件、REST(/api/v1)、OIDC、SPA 壳
│   ├── domain/                 # 7 大限界上下文，强制统一四层结构
│   │   └── <context>/
│   │       ├── ports.go        # 本域对外暴露的强类型只读/命令接口（唯一允许他域导入的文件）
│   │       ├── api/            # ConnectRPC Handler（仅参数校验、DTO 转换、调用 app）
│   │       ├── app/            # 用例编排、事务边界、权限检查、事件发布
│   │       ├── core/           # 纯领域实体、值对象、状态机、业务不变量（0 I/O）
│   │       └── store/          # sqlc 生成代码 + Repository 实现
│   └── gateway/                # lobe-gateway 专属实现：ssebus, device, bot, collab
├── workers/                    # Rust Cargo Workspace
│   ├── Cargo.toml
│   └── crates/
│       ├── lobe-proto/
│       ├── lobe-parse/
│       ├── lobe-token/
│       ├── lobe-media/
│       ├── lobe-collab/
│       ├── lobe-fts-sync/
│       └── lobe-worker/        # Tonic gRPC 入口二进制
└── bench/                      # 等价性 E2E 脚手架 + Node vs Go+Rust 自动化压测套件
```

### 3.2 CI 强制静态门禁（不可绕过）

1. **依赖边界检查（`golangci-lint` `depguard`）**：
   - `internal/domain/*/core/**` **严禁** import `pgx`、`redis`、`net/http`、`database/sql`、`river` 或任何 `store/`。
   - `internal/domain/<A>/**` **严禁** import `internal/domain/<B>/store`、`internal/domain/<B>/app`、`internal/domain/<B>/api`；跨域调用**仅允许**引用 `internal/domain/<B>` 顶层 `ports.go` 导出的接口与值类型。
   - `internal/domain/**` **严禁**直接导入底层 Redis Client 包，必须通过 `internal/platform/redis/<domain>`。
2. **零循环依赖**：Go 编译器与 Rust Cargo 原生强制阻断。
3. **编译期 SQL 一致性**：CI 运行 `sqlc verify` + `sqlc generate --check` 与 `cargo sqlx prepare --check`，杜绝 Schema 与 SQL 漂移。
4. **契约治理**：CI 运行 `buf lint` 与 `buf breaking`，所有外部接口变更必须可追踪。

---

## 4. 完整领域映射矩阵（冻结版本 → 7 大限界上下文）

以下矩阵将冻结版本中的 **91 个 Schema 模块、4 组 tRPC、37 个文件路由、15 个工作流** 全部收编，确保无遗漏、无孤儿。

| 限界上下文 | 归属 Schema 模块（表独占写权） | 归属 tRPC / 文件路由 / 工作流 | 清洗与重构说明 |
| :--- | :--- | :--- | :--- |
| **`1. identity`** | `user`, `workspace`, `rbac`, `resourcePermission`, `resourceTransferRequest`, `apiKey`, `betterAuth`, `oidc`, `notification`, `pushToken`, `favorite`, `trash` | `auth`, `user`, `apiKey`, `vault`, `oauthApp`, `oauthDeviceFlow`, `resourcePermission`, `resourceTransferRequest`, `notification`, `pushToken`, `favorite`, `trash`, `config`, `workspaceUserSettings`, `/api/auth/*`, `/oidc/*`, `/.well-known/*`, `webapi/auth/*`, `webapi/user/avatar/*`; Workflow: `trash`, `onboarding-understanding`, `onboarding-task-recommendation` | **删除 `nextauth.ts` 历史遗留表**；`betterAuth` 表结构规整为 Go 原生 Session/Passkey/Account 表；`oidc` 由 `ory/fosite` 接管（或按需外置 Ory Kratos/Hydra） |
| **`2. conversation`** | `session`, `chatGroup`, `topic`, `topicAnalysis`, `topicComment`, `message`, `channel`, `contact`, `meeting`, `emoji` | `session`, `sessionGroup`, `agentGroup`, `topic`, `topicComment`, `message`, `thread`, `home`, `recent`, `exporter`, `importer`, `share`, `meeting`, `webapi/topic-comment/events`; Workflow: `topic-auto-summary` | 统一消息树/分支/Thread 模型；导出（Markdown/JSON/PDF）由 `lobe-core` + `lobe-worker` 完成 |
| **`3. model`** | `aiInfra`, `generation`, `llmGenerationTracing`, `metric` | `aiProvider`, `aiModel`, `aiChat`, `image`, `video`, `music`, `tts`, `asr`, `comfyui`, `generation`, `generationBatch`, `generationTopic`, `usage`, `metric`, `llmGenerationTracing`, `async/{image,video,music}`, `webapi/chat/[provider]`, `webapi/models/[provider]/*`, `webapi/create-image/comfyui`, `webapi/trace` | 93 家 Provider 压成 **6 个协议引擎 + TOML 声明式清单**；保留完整多模态异步生成任务与定价追踪 |
| **`4. knowledge`** | `file`, `fileShare`, `rag`, `documentComment`, `documentHistory`, `documentLike`, `documentShare`, `ftsSearchSyncOutbox`, `userMemories/*`, `expertise` | `file`, `upload`, `chunk`, `document`, `documentComment`, `documentLike`, `knowledge`, `knowledgeBase`, `search`, `userMemory`, `userMemories`, `expertise`, `personality`, `async/{file,document,dataExport}`, `/f/[id]`, `webapi/document/events`; Workflows: `memory-user-memory`, `expertise-history`, `expertise-rejection` | 文档解析/Chunking 交 Rust `lobe-parse`；协同编辑交 Rust `yrs`；Outbox 同步交 Rust `lobe-fts-sync` |
| **`5. agent`** | `agent`, `agentAccount`, `agentDocuments`, `agentSkill`, `agentQuota`, `agentLabel`, `agentCronJob`, `agentDelivery`, `agentHistoryJob`, `agentOperations`, `agentIntervention`, `agentShare`, `agentEvals`, `agentEvalMemory`, `ragEvals`, `signal`, `signalDecision`, `heterogeneousAgentIntervention`, `asyncTask` | `agent`, `aiAgent`, `agentAccount`, `agentAvailability`, `agentDocument`, `agentEval`, `agentEvalExternal`, `agentLabel`, `agentNotify`, `agentQuota`, `agentRunBoard`, `agentSignal`, `agentSkills`, `agentSkillRegistry`, `agentSteerQueue`, `agentTrace`, `ragEval`, `async/ragEval`, `/api/agent/*`; Workflows: `agent-eval-run`, `agent-signal` | `AgentRuntime` 与 `ContextEngine` 提纯为 0 I/O 内核；无状态单步执行由 River 驱动 |
| **`6. workspace`** | `project`, `projectEnvironment`, `projectReview`, `projectWork`, `environment`, `environmentInstance`, `task`, `taskExternalLink`, `taskLabel`, `goal`, `goalGraph`, `goalShare`, `goalSubscription`, `goalTrace`, `artboard`, `dashboard`, `widget`, `work`, `liveSurface`, `acceptanceReview`, `acceptanceFlow`, `acceptanceComment`, `verify`, `scm`, `linear` | `project`, `projectReview`, `projectWorkingDirectory`, `environment`, `task`, `taskLabel`, `goal`, `goalShare`, `artboard`, `canvas`, `notebook`, `dashboard`, `widget`, `work`, `brief`, `liveSurface`, `a2ui`, `acceptance`, `acceptanceComment`, `verify`, `scm`, `linear`, `changelog`, `async/linear`, `/artboard-files/*`, `/api/acceptance-review/*`; Workflows: `goal`, `task`, `verify`, `widget` | 聚合所有高阶协作生产力实体；定时 Widget 刷新由 River Cron 驱动 |
| **`7. integration`** | `agentBotProvider`, `systemBotProvider`, `messengerAccountLink`, `messengerInstallation`, `device`, `deviceExecGrant`, `connector`, `inboundWebhook`, `agentMail`, `agentInboxMessage` | `agentBotProvider`, `agentBotWake`, `botMessage`, `messenger`, `device`, `deviceMetric`, `connector`, `composio`, `klavis`, `inboundWebhook`, `agentInbox`, `plugin`, `market`, `mcpElicitation`, `webBrowsing`, `linkPreview`, `sandboxStorage`, `tools/{composio,market,mcp,search}`, `/api/webhooks/*`, `/api/composio/*`, `/api/device/managed/*`, `/oauth/connector/*`, `/market/*`; Workflow: `inbound-webhook` | 控制面元数据与 OAuth 留在 `lobe-core`，所有长连接与 RPC 隧道下沉至 `lobe-gateway` |

> [!NOTE]
> `hardy.ts` 等 fork 扩展表按实际业务归属并入对应上下文，无需单独维护两套迁移链。

---

## 5. 必须严格对齐的底层不变量（开发避坑清单）

以下细节直接决定了迁移后的安全性、数据兼容性与前端行为一致性，开发团队**必须在 Layer 1 全部落盘并写自动化测试锁定**。

### 5.1 五类认证主体与安全边界不变量

参考 [`packages/trpc/src/lambda/context.ts`](../../packages/trpc/src/lambda/context.ts)，`internal/edge/authn` 必须统一识别并解析以下 5 类主体：

1. **Browser Session Cookie**：Web SPA 常规登录态（HTTP-only Secure Cookie）。
2. **OIDC Bearer JWT**（Header：`Oidc-Auth` / `LOBE_CHAT_OIDC_AUTH_HEADER`）：供 Desktop、CLI (`lh`)、浏览器扩展使用，校验签名、过期时间与用户激活状态。
3. **Scoped API Key**（Header：`X-API-Key`）：校验格式、启用状态、过期时间、`scopes` 列表（`NULL` 表示全权限），异步更新 `last_used_at`。**硬规则**：带有 Agent Inbox scope 的 API Key 仅限 `/api/v1/inbox/*` 使用，常规 RPC 必须拒绝。
4. **内部能力令牌（Internal JWT）**：`hetero-operation`（携带细粒度 `capabilities` 白名单，如仅允许写某次 Task 的验收附件）、MCP 回调令牌、Managed Device 令牌、LLM Relay 单次租约令牌。
5. **外部 Webhook 签名**：第三方 IM 平台签名（Slack/Discord/Feishu/DingTalk/WeCom/Telegram 等）与 Inbound Webhook HMAC。

> [!CAUTION]
> **安全红线**：`ActorContext` 中的 `actingAgentId`、`spendOrigin`、`heteroOperationCapabilities`、`clientIp`、`clientGeo` **绝对禁止从客户端请求参数读取**，只能由服务端已验证的上下文/令牌签发链路注入。

### 5.2 KeyVaults 加密算法字节级兼容

参考 [`apps/server/src/modules/KeyVaultsEncrypt/index.ts`](../../apps/server/src/modules/KeyVaultsEncrypt/index.ts)，`internal/platform/crypto/keyvaults.go` 必须实现字节级兼容，以便无缝解密存量 PostgreSQL 中的用户密钥：

- **密钥来源**：`KEY_VAULTS_SECRET`（Base64 解码后长度必须为 16 / 24 / 32 字节，对应 AES-128/192/256-GCM），支持可选 `KEY_VAULTS_FALLBACK_SECRET` 实现无停机密钥轮换（解密时先试 active，失败再试 fallback；加密永远用 active）。
- **密文格式**：`<12字节随机IV的hex>:<16字节GCM-AuthTag的hex>:<密文hex>`（冒号分隔三段）。
- 注意：Go 标准库 `cipher.AEAD.Seal` 输出为 `ciphertext || tag`，拆分/拼接时必须严格按 `iv:tag:ciphertext` 顺序互转。

### 5.3 数据库核心不变量（267 张表通用铁律）

1. **软删除三值逻辑陷阱**（参考 [`packages/database/src/schemas/_helpers.ts`](../../packages/database/src/schemas/_helpers.ts) 与 [`packages/database/src/utils/workspace.ts`](../../packages/database/src/utils/workspace.ts)）：
   - 24 张回收站表（`TRASH_AWARE_TABLES`：`agent_cron_jobs`, `agent_skills`, `agents`, `channel_threads`, `channels`, `chat_groups`, `dashboards`, `documents`, `files`, `generation_batches`, `generation_topics`, `generations`, `goals`, `knowledge_bases`, `messages`, `metrics`, `projects`, `session_groups`, `tasks`, `threads`, `topics`, `user_memories`, `widgets`, `works`）的活跃行 `is_deleted` 为 **`NULL`**（而非 `false`）。
   - **所有 `sqlc` 正常读查询必须写 `is_deleted IS NOT TRUE`，严禁写 `is_deleted = false`**（否则 SQL 三值逻辑会过滤掉所有活跃数据）。
   - 另有 3 张使用 `deleted_at` 墓碑语义但不走回收站的表（`agent_documents`、`topic_comments`、`workspace_members`），不可混用 `is_deleted`。
2. **Workspace 多租户与可见性规则**：
   - 个人空间（`ctx.WorkspaceID == nil`）：过滤 `workspace_id IS NULL AND user_id = $user_id`。
   - 团队空间（`ctx.WorkspaceID != nil`）：先校验活跃成员资格（`hasActiveWorkspaceMembership`），再过滤 `workspace_id = $ws_id`；若表含 `visibility` 列，私有条目必须叠加 `(visibility != 'private' OR user_id = $user_id)`。
   - 精细资源权限（`resource_permissions`）：在 `identity` 域提供统一 `PermissionEvaluator` 端口，统一处理 owner / workspace role / explicit share grant / public share token。
3. **列类型与 ID 前缀规范**：
   - 所有时间列统一 `timestamptz`（UTC）；所有金额/用量数值统一 `numeric(20, 6)`（Go 侧使用定点数 `shopspring/decimal` 或 `pgtype.Numeric`，严禁用 `float64` 计费）。
   - ID 采用 62 字符字母表（`0-9a-zA-Z`）带前缀 NanoID（完整映射见 [`packages/database/src/utils/idGenerator.ts`](../../packages/database/src/utils/idGenerator.ts)），关键前缀包括：`agt_`、`tpc_`、`msg_`、`ssn_`、`sg_`、`thd_`、`file_`、`docs_`、`kb_`、`ws_`、`prj_`、`task_`、`goal_`、`wk_`、`skl_`、`mem_`、`gen_`、`gb_`、`gt_`、`chn_`、`cht_`、`cg_`、`user_`、`art_`、`cron_` 等。
4. **PostgreSQL 扩展依赖**：
   - 必需：`vector`（`pgvector`，RAG 与 Memory 向量检索）。
   - 可选：`pg_search`（ParadeDB BM25 全文检索），未安装时自动回退至 `pg_like` 或 Elasticsearch。

### 5.4 Redis 37 域封装规范

完整承接 [`apps/server/src/services/redis/index.ts`](../../apps/server/src/services/redis/index.ts) 的领域隔离设计，在 `internal/platform/redis/` 下按域封装所有 Key 命名、TTL 策略与原子 Lua 脚本。重点关注以下高并发关键域：
- **Agent 执行控制**：`agentRunSlots`（并发槽位限制）、`agentRunContext`（热状态缓存）、`agentToolResults`（工具回调队列 LPUSH/BLPOP）、`steerQueue`（运行中插话队列）、`threadStartFence`（防重复启动栅栏）。
- **网关与设备隧道**：`deviceSystemInfo`、`mcpDeviceRelay`、`ephemeralSandbox`、`managedCredentialRun`、`heteroControl`、`botWake`、`botDeferred`。
- **协同与外部状态**：`pageCollab`（协同房间路由）、`connectorOAuth`（OAuth State）、`inboundWebhook`（去重幂等键）。

---

## 6. 六大核心子系统深度重构细则

### 6.1 统一契约层（ConnectRPC + 标准 HTTP）

1. **全业务接口迁移至 ConnectRPC (Protobuf v3)**：
   - 所有原 tRPC（`lambda` / `async` / `mobile` / `tools`）统一按 7 大域重组为标准 Protobuf Service（如 `lobehub.v1.conversation.TopicService`）。
   - 时间统一用 `google.protobuf.Timestamp`，可选字段用 `optional` / `FieldMask`（更新接口），彻底消除 `superjson`。
   - **可断线续传流式信封**：所有服务端流（对话、Agent RunBoard、文档/评论事件）统一封装：
     ```protobuf
     message StreamEnvelope {
       string stream_id = 1;
       uint64 seq_id = 2;       // 单调递增，断线重连携带 last_seq_id 从 Redis Stream 补发
       google.protobuf.Timestamp emitted_at = 3;
       oneof payload {
         TextDelta text_delta = 10;
         ReasoningDelta reasoning_delta = 11;
         ToolCallEvent tool_call = 12;
         InterventionRequest intervention = 13;
         UsageReport usage = 14;
         StepLifecycle step = 15;
         ErrorDetail error = 16;
         StreamDone done = 17;
       }
     }
     ```
2. **保留的标准 HTTP 协议面**（挂在 `internal/edge/http/`）：
   - `/api/v1/*`：OpenAI / OpenResponses 兼容公开 API 与 OpenAPI v3 端点。
   - `/oidc/*` & `/.well-known/*`：标准 OIDC Provider 端点（`ory/fosite`）。
   - `/f/:id` & `/artboard-files/:token/*` & `/webapi/user/avatar/*`：带鉴权与缓存头的 S3 流式文件代理。
   - `/api/webhooks/*` & `/oauth/connector/callback`：第三方平台回调入口。
   - SPA 托管与 SEO 路由：内置静态资源服务 + 轻量 HTML 模板注入（替代 `apps/server/src/router-hono/spa/`）。

### 6.2 Model Runtime（6 协议内核 + 声明式注册表）

- **协议内核层（`internal/domain/model/protocol/`）**：
  1. `openai_chat`（Chat Completions SSE + Tool Calls + Reasoning）
  2. `openai_responses`（OpenAI Responses API 状态化流 + Builtin Tools）
  3. `anthropic`（Messages API + Extended Thinking + Prompt Caching + Tool Use）
  4. `gemini`（Google GenAI Stream + Grounding + Multimodal）
  5. `bedrock`（AWS EventStream 二进制帧签名与解包）
  6. `ollama`（NDJSON 本地流 + `/pull` 模型拉取进度流）
- **声明式厂商清单（`internal/domain/model/providers/*.toml`）**：
  - 使用 `//go:embed` 编译进二进制。每个文件声明 `id`、`protocol`、`default_base_url`、`auth_scheme`、`extra_headers`、`model_overrides`、`error_mapping` 及能力矩阵。
  - 93 家厂商中约 85+ 家只需一份 20~50 行 TOML 配置即可完整覆盖，无需编写任何 Go 代码；仅 ComfyUI 与少数特殊生成接口保留独立 Adapter。
- **统一中间件链**：`Tracing → QuotaCheck → KeyVaultsDecrypt → SSRFGuard → RateLimit → ProtocolInvoke → UsageExtract & AsyncRecord`。

### 6.3 Agent Runtime & Context Engine

直接升华 [`packages/agent-runtime/src/core/runtime.ts`](../../packages/agent-runtime/src/core/runtime.ts) 与 [`packages/agent-runtime/src/transport/host.ts`](../../packages/agent-runtime/src/transport/host.ts)：

1. **纯逻辑状态机（`internal/domain/agent/core/`，0 I/O）**：
   - `Step(state AgentState, input StepInput) (AgentState, []Instruction, []DomainEvent)`
   - 指令集严格枚举：`CallLLM`、`CallToolsBatch`、`CompressContext`、`RequestHumanApprove`、`RequestHumanPrompt`、`RequestHumanSelect`、`ExecSubAgents`、`ResolveBlockedTools`、`Finish`。
   - 内置 `maxSteps` 与 wall-clock 预算检查（超限先完成在途工具，再置 `forceFinish=true` 剥离工具做总结回复）。
2. **九大端口接口（`RuntimeTransports`）**：
   - `LLMTransport` · `MessageStore` · `ToolDispatcher` · `StreamSink` · `ContextBuilder` · `CompressionTransport` · `BlobResolver` · `SubAgentDispatcher` · `OperationStore`。
3. **无状态调度与取消语义**：
   - 每次 Step 在 River Worker 上运行，执行前抢占 PostgreSQL/Redis 租约锁（`operation_lease`），执行完持久化新状态并原子入队下一 Step（若进入 `waiting_human` / `waiting_device` 则挂起并登记到期超时任务，零常驻 Goroutine 浪费）。
   - 用户取消（Abort）写状态并向 Redis Pub/Sub 广播 `abort:<op_id>`，持有该 Step 的 Worker 立即触发 `cancel()` 中断上游 LLM HTTP 连接与在途工具。
4. **Context Engine（`internal/domain/agent/context/`）**：
   - 组合式纯处理器管道：`SystemRole → AgentDocuments → MemoryRecall → KnowledgeRAG → HistoryWindow(调用 Rust lobe-token 精准计数) → CompressionTrigger → ToolManifestInject → MultimodalBlobResolve`。

### 6.4 Rust `lobe-worker` 引擎规格

全部通过 `proto/lobehub/internal/v1/worker.proto` 暴露 gRPC 接口，统一具备**并发信号量控制、单任务内存上限、超时强制取消**：

| Crate | 核心能力 | 关键实现约束 |
| :--- | :--- | :--- |
| **`lobe-parse`** | 解析 PDF、DOCX、XLSX、PPTX、EPUB、HTML、Markdown，执行结构化文本切块（Chunking） | 直接从 S3 流式拉取到临时目录（自动清理），严格限制并发 Worker 数与单文件体积，防止 OOM |
| **`lobe-token`** | 多模型 BPE Token 精确计数（OpenAI `o200k`/`cl100k`、Claude/Gemini 校准估算） | 基于 `tiktoken-rs` 预加载词表，提供批量 RPC 接口，微秒级响应 |
| **`lobe-media`** | 图片缩放、缩略图、BlurHash、格式转换；视频/音频调用静态 FFmpeg 抽帧/转码 | 彻底替代 Node 的 `sharp` 与 `plaiceholder` |
| **`lobe-collab`** | 基于 `yrs` 实现 Yjs CRDT 增量合并、文档快照压缩、与 Canonical Markdown/Block JSON 双向投影 | **彻底拔除服务端 `headlessEditorWorker`（Lexical Node 进程）**；服务端只维护与编辑器无关的规范文档模型 |
| **`lobe-fts-sync`** | 独立异步守护循环：消费 PostgreSQL `fts_search_sync_outbox`，批量写入 `pg_search` / Elasticsearch 并 ACK | 批量大小与背压自适应，支持全量 Reindex CLI 子命令 |

### 6.5 Builtin Tools（49 工具分层）与 MCP

后端不再耦合前端工具渲染组件（React Inspector/Render 留在 SPA），所有工具统一注册到 `integration.ToolRegistry`（携带 JSON Schema Manifest、权限声明、是否需要人工审批策略 `InterventionPolicy`）：

- **Tier 1 · 进程内原生 Go（~38 个）**：直接注入对应领域 `ports` 接口执行，延迟微秒级。
  - 领域操作类：`agent-builder`、`agent-documents`、`agent-management`、`agent-signal`、`brief`、`dashboard`、`goal`、`group-agent-builder`、`group-management`、`knowledge-base`、`lobe-agent`、`memory`、`message`、`notebook`、`page-agent`、`project`、`skill-maintainer`、`skill-store`、`skills`、`task`、`topic-reference`、`work`、`acceptance-evidence`、`lobe-delivery-checker`、`verify`、`web-onboarding`、`self-iteration`、`activator`、`creds`、`a2ui`、`attachments`、`user-interaction`、`auv`。
  - 工具/网络类：`calculator`（安全表达式求值器）、`web-browsing`（调用 `ssrf` 客户端 + Rust HTML 提取）、`webhook`、`agent-account`。
- **Tier 2 · `lobe-gateway` 路由 RPC（~6 个）**：`remote-device`、`local-system`、`claude-code`、`channel`、`agent-email`、`mcp-events`。由 `lobe-core` 下发指令至 `lobe-gateway`，长耗时命令使 Agent Operation 进入 `parked` 状态，待设备/外部回调后唤醒下一 Step。
- **Tier 3 · 外部隔离 Runner（~5 个）**：`cloud-sandbox`、`browser`（独立容器/Playwright 服务）、`image-generation`、`video-generation`、`artboard`/`canvas`（通过标准 HTTP/gRPC Runner 契约调用）。
- **MCP Client**：Go 原生实现 MCP 协议（Streamable HTTP / SSE / 远程设备 Stdio Relay）与 Elicitation 挂起恢复流程。

### 6.6 `lobe-gateway`（有状态长连接守护）

1. **Resumable SSE/WS Event Bus**：消费 `lobe-core` 写入 Redis Streams 的领域事件（对话流、AgentRunBoard、Document/Topic 评论事件），向客户端扇出并维护心跳与断线重连补帧。
2. **Device Gateway**：维护 CLI (`lh connect`) 与 Electron 桌面端的双向认证 WS/gRPC 隧道，路由 Shell 执行、PTY 终端流、Git 读写、项目文件操作及本地模型 LLM Relay（`/llm-relay/:callId/*`）。
3. **Bot Gateway**：定义统一 `BotAdapter` 接口（`Connect` / `VerifyWebhook` / `ParseInbound` / `SendReply` / `StreamUpdate`），用轻量 Goroutine 统一托管全部 10 大平台（Discord、Slack、Telegram、飞书、钉钉、微信、企微、QQ、Line、iMessage），收到消息后通过内部 gRPC 投递给 `lobe-core`。
4. **Collab Room Proxy**：管理在线编辑用户 WS 房间、在线状态（Awareness）广播，增量二进制更新流通过内部 gRPC 交 Rust `lobe-collab` (`yrs`) 合并并定时落盘 PG。

### 6.7 15 个持久化工作流（迁至 River）

全部 15 个工作流统一实现为 `internal/workflow/` 下的强类型 River Job（利用 PG 事务与业务写入同事务提交，彻底移除 QStash/Upstash）：

| 工作流 | 触发方式 | 幂等与可靠性策略 |
| :--- | :--- | :--- |
| `memory-user-memory` / `topic-auto-summary` | 对话/Operation 结束后事务入队 | 按 `topic_id` 防抖唯一键（Unique Job），失败指数退避 |
| `agent-eval-run` / `verify` / `goal` / `task` | 用户/调度器触发，多步骤扇出 | 父子 Job 状态表追踪 + 租约超时收割 |
| `agent-signal` / `inbound-webhook` | 外部事件到达 | 幂等去重键 + 死信队列记录 |
| `expertise-history` / `expertise-rejection` | 领域变更事件 | 异步批处理更新 |
| `onboarding-understanding` / `onboarding-task-recommendation` | 新用户引导节点 | 单用户唯一作业 |
| `trash` / `widget` | River 原生周期性 Cron（替代 Vercel Cron） | 全局分布式互斥锁保证多实例仅触发一次 |

---

## 7. 前端与多端客户端切换规范

得益于 LobeHub 现有前端架构已将服务端调用集中在 `src/services/`，**不需要重写任何 React 组件、StyleX 样式、路由或 Zustand Store**：

1. **Web / Mobile SPA（`src/services/`，169 个文件）**：
   - 引入 `gen/ts/` 生成的 `@connectrpc/connect-web` 客户端，统一封装鉴权 Header、Workspace Header、错误处理与 OTel Traceparent 透传。
   - 逐域将 `lambdaClient` / `asyncClient` / `toolsClient` 替换为对应的 ConnectRPC Service Client（彻底移除 `@trpc/client`、`superjson` 依赖）。
   - 升级 `packages/fetch-sse`：消费 ConnectRPC Server Streaming 的 `StreamEnvelope`，内置 `last_seq_id` 自动重连。
   - 文档编辑器：前端 Lexical 改为订阅 `lobe-gateway` 的 `yrs` 二进制同步流，并对接规范 Markdown/Block JSON 接口。
2. **CLI（`apps/cli`）与 Electron Desktop（`apps/desktop`）**：
   - 复用同一套 `gen/ts/` ConnectRPC 客户端与 OIDC 登录流；
   - 设备连接隧道对齐 `lobe-gateway` 的 Protobuf WS/gRPC 帧协议。

---

## 8. 自底向上系统性开发路线（Layer 0 → Layer 6）

开发顺序严格按**依赖拓扑层级**推进，同层内标 `[并行]` 的工作流可由不同工程师同时展开，**每层均设有明确的准出验收门禁（Exit Gate）**。

```mermaid
flowchart LR
    L0["Layer 0: 冻结规格与骨架"] --> L1["Layer 1: 内核/平台/Schema"]
    L1 --> L2A["Layer 2A: Rust lobe-worker"]
    L1 --> L2B["Layer 2B: Go Model Engine"]
    L2A --> L3["Layer 3: 7 大核心业务域"]
    L2B --> L3
    L3 --> L4A["Layer 4A: AgentRuntime + 15 Workflows"]
    L3 --> L4B["Layer 4B: Go lobe-gateway"]
    L4A --> L5["Layer 5: 边缘装配与前端切换"]
    L4B --> L5
    L5 --> L6["Layer 6: 等价性验收与全景压测"]
```

### Layer 0 · 规格冻结与工程骨架
- **任务**：冻结 `5270b46b30a` 行为基线并运行原 Node 服务压测留档；搭建完整目录树、`buf` 代码生成链、`sqlc`、Rust Workspace、CI 架构门禁（`depguard` / `clippy` / `buf breaking`）；完成 `proto/lobehub/v1/` 与 `proto/lobehub/internal/v1/` 顶层契约定稿。
- **准出标准**：空骨架一键 `make gen && make lint && make build` 全绿，三端（Go/Rust/TS）自动生成代码可编译通过。

### Layer 1 · 内核原语、平台底座与全量 SQL Schema
- **任务**：实现 `internal/kernel`（ID/Error/ActorContext）、`internal/platform`（`pgxpool`、`TxManager`、37 域 `redis`、`s3`、字节兼容 `KeyVaults`、`River`、`ssrf`、`otel`）；完成清洗后的全量 7 域 `db/migrations/` 与通用测试辅助（`testcontainers` 真实 PG/Redis）。
- **准出标准**：全量迁移在空 PG 17 上一键通过；KeyVaults 交叉加解密测试（Node 加密 ↔ Go 解密双向通过）；24 张软删除表与 Workspace 权限矩阵单元测试全绿。

### Layer 2 · 双引擎并行建设 `[并行]`
- **Track 2A（Rust `lobe-worker`）**：完整实现 `lobe-parse`、`lobe-token`、`lobe-media`、`lobe-collab (yrs)`、`lobe-fts-sync` 及 Tonic gRPC 服务。
- **Track 2B（Go `model` 引擎）**：完整实现 6 大协议流式内核、93 家厂商声明式 TOML 清单、RouterRuntime、多模态生成（Image/Video/Music/TTS/ASR/ComfyUI）与 Usage/Tracing。
- **准出标准**：`lobe-worker` 通过百兆 PDF/损坏文件模糊测试且内存受控；6 大协议引擎通过录制回放（VCR/Golden Fixture）流式一致性测试。

### Layer 3 · 7 大核心业务限界上下文 `[两波并行]`
- **Wave 3A（基础依赖域）**：并行开发 `identity`（含 Auth/Passkey/OIDC/RBAC/ResourcePermission）与 `knowledge`（含 S3 文件流、RAG 管线、FTS 查询、User Memory、Expertise）。
- **Wave 3B（核心交互与扩展域）**：并行开发 `conversation`、`workspace`、`integration`（含 49 个分层 Builtin Tools、MCP Client & Elicitation、Connectors、Webhooks）。
- **准出标准**：每个域完成 `core/` 纯单测 + `store/` 真实 PG 集成测试 + `api/` ConnectRPC 契约测试，且 `depguard` 跨层/跨域违规数为 0。

### Layer 4 · Agent 编排引擎、工作流与有状态网关 `[并行]`
- **Track 4A（`agent` 域与工作流）**：实现纯逻辑 `AgentRuntime` 状态机、`ContextEngine`、群聊编排、Sub-agent 扇出、Human Intervention 挂起/超时收割、Agent/RAG Eval，以及全部 15 个 River 持久化工作流。
- **Track 4B（`lobe-gateway`）**：实现 Resumable SSE/WS 总线、Device Gateway（含 PTY/Git/LLM Relay）、10 大 IM Bot 适配器、Collab Room WS 代理。
- **准出标准**：AgentRuntime 状态机确定性回放覆盖全指令集与异常/取消分支；`lobe-core` 重启压测中 `lobe-gateway` 长连接保持率 100%。

### Layer 5 · 边缘装配与全端客户端切换
- **任务**：装配 `cmd/lobe-core`（ConnectRPC + `/api/v1` OpenResponses + `/oidc` + `/f/:id` + SPA 托管与 SEO 壳）；系统性改造前端 `src/services/`（169 文件）以及 `apps/cli`、`apps/desktop` 切至 ConnectRPC 与新 Gateway 协议。
- **准出标准**：Web / Mobile / Desktop / CLI 脱离原 Node 服务端独立完整启动，核心主路径全通，前端包中彻底移除 `@trpc/*` 与 `superjson`。

### Layer 6 · 等价性验证、可维护性审计与性能基准评测
- **任务**：执行完整功能等价性验收与同口径性能对比压测，输出正式评测报告。

---

## 9. 验收体系与全景对比基准（Benchmark Spec）

为确保这次重构实验得出**客观、可复现的工程结论**，验收必须覆盖三大维度：

### 9.1 功能等价性验收矩阵
1. **端到端 UI 验收**：直接对新后端运行冻结仓库中的 `e2e/` Playwright 测试套件，覆盖登录/工作空间、多模型流式对话、工具调用与审批、知识库上传与 RAG 问答、文档实时协同、项目/任务/画板。
2. **协议合规验收**：
   - OpenResponses / OpenAI API 合规测试套件（对应仓库 `response-compliance`）；
   - OIDC 授权码 + PKCE 流程测试（Desktop / CLI 登录）；
   - MCP Client 工具调用与 Elicitation 合规测试。
3. **数据迁移验收**：将一份真实运行的原 LobeHub PG 数据库快照导入新 Schema，验证历史会话、加密 KeyVaults、知识库向量与权限完整可读。

### 9.2 同口径性能对照压测（Node Hono `5270b46b30a` vs Go+Rust）

> **控制变量铁律**：两套系统连接**同一配置 PostgreSQL 17 / Redis / S3**，LLM 上游指向**同一个可控延迟 Mock LLM Server**（固定 TTFT 200ms、固定 50 token/s 吐流，彻底消除公网波动干扰）。

| 压测场景 | 核心观测指标 | 检验目标 |
| :--- | :--- | :--- |
| **1. 部署与启动密度** | Docker 镜像总大小、冷启动至 `/health` 就绪耗时、空载常驻 RSS | 量化容器成本与弹性扩容速度优势 |
| **2. 高并发流式聊天** | 1,000 / 5,000 / 10,000 并发 SSE 长连接下的 RSS 内存曲线、CPU 使用率、帧间 P99 延迟 | 验证 Go Goroutine 相对 Node 单线程 V8 堆的并发与内存数量级差异 |
| **3. 重计算抗干扰隔离** | 维持 1,000 路在线聊天同时，并发提交 100 份 20MB PDF 解析与 FTS 同步，观测聊天 P99 抖动 | 验证 Rust `lobe-worker` 物理隔离对消除事件循环阻塞的实际效果 |
| **4. 高频控制面读写** | Topic 列表、Message 分页、RBAC/资源权限校验的极限 QPS、P95/P99 与单核效率 | 对比 `pgx + sqlc` 与 Drizzle ORM 在复杂查询下的真实吞吐 |
| **5. Agent 编排纯开销** | 10 步连续 Tool Call（Mock 0ms 响应）的端到端系统调度延迟（剔除 LLM 等待） | 衡量 River + Go 状态机 vs QStash + Node 的编排延迟压缩幅度 |
| **6. 滚动发布稳定性** | 持续 2,000 在线 Device/Bot/SSE 连接下滚动重启 `lobe-core`，统计断连率与续传丢帧数 | 验证有状态 `lobe-gateway` 拆分架构的零中断与断点续传能力 |

### 9.3 可维护性量化评分卡

在重构完成后，对比记录以下 5 项硬指标作为可维护性最终证据：
1. **代码规模压缩率**：总非测试源码行数对比（重点对比 `model-runtime` 93 厂商与核心业务层）。
2. **反馈回路速度**：全量编译耗时、增量编译耗时、单域单元测试耗时、全量静态检查耗时。
3. **变更局部性实测**：分别计时并统计改动文件数——① 新增 1 家 OpenAI 兼容模型厂商；② 新增 1 个内置领域工具；③ 新增 1 个含 DB 表的完整 CRUD 接口（从 Proto → SQL → Go → 前端类型生成）。
4. **架构健康度**：循环依赖数（目标 0）、跨层越权访问数（目标 0）、未校验动态 SQL 数（目标 0）。
5. **运行时可观测性**：单请求能否通过 TraceID 无缝贯穿 `Browser → lobe-core → lobe-gateway → lobe-worker → PostgreSQL`。
