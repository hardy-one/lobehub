# L3 model 域交付报告：Model API 与 core/store/api 三层测试收尾（LOBE-822）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支 `refactor/native-backend`） |
| 启动前基线 SHA | `979b64ef489dd9f7bb8c9daeb4e29ead7c3c825b`（`979b64ef489`，启动前 clean） |
| 只读语义基线 | `/home/hardy/Workspace/LobeHub/lobehub`（分支 `next`，未写入） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-model-api-af` |
| 本任务分支 | `refactor/native-layer3-model-api-af`（从上述基线创建，无 upstream，未 push） |
| 实现提交 SHA | `695ed816cddeb3bafe7cb8c416c419854a18d6f8`（`695ed816cdd`） |
| 实现提交主题 | `✨ feat(model): add model catalog, generation and usage business APIs (LOBE-822)` |
| 报告提交 | 随后的 `📝 docs(model)` 提交（未 push） |

验证时实现提交的父提交为 `979b64ef489dd9f7bb8c9daeb4e29ead7c3c825b`；主线
worktree 与只读语义基线均未写入。

## 2. 交付范围与文件

- **Proto**：
  - `proto/lobehub/v1/model/model.proto`：把 Layer 0 空占位 `ModelService {}` 填充为
    22 个 RPC 的顶层聚合契约（provider 目录/配置 8 个 + model 目录/能力/配置 14 个）。
  - `proto/lobehub/v1/model/generation.proto`：新增 `GenerationService`（9 RPC）。
  - `proto/lobehub/v1/model/usage.proto`：新增 `UsageService`（4 RPC）。
  - 既有 `proto/lobehub/v1/model/llm_generation_tracing.proto` 未改；`buf breaking`
    通过（仅新增 service/message/field，不改既有字段号与语义）。
- **生成物**：`make gen` 重新生成 Go（`gen/go/lobehub/v1/model/{model,generation,usage}*.go`、
  `modelv1connect/{model,generation,usage}.connect.go`）、TypeScript
  （`gen/ts/lobehub/v1/model/{model,generation,usage}_{pb,connect}.ts`）与 Rust
  （`gen/rust/lobehub/v1/model/lobehub.v1.model{,.tonic}.rs`），未手改生成物。
- **core（纯规则 + 单测）**：`internal/domain/model/core/{model_rules,reasoning_rules,legacy_card_effort,generation_rules,usage_rules}.go`
  与对应 `*_test.go`、`core/README.md`。
- **store（真实 PG + 测试）**：`internal/domain/model/store/{scope,errors,provider_store,model_store,generation_store,usage_store}.go`，
  测试 `catalog_store_pg_test.go`、`generation_usage_store_pg_test.go`，更新
  `main_test.go`（保留 `*sql.DB` 句柄）与 `store/README.md`。
- **app（业务编排）**：`internal/domain/model/app/{service_errors,catalog_service,generation_service,usage_service}.go`。
- **api（ConnectRPC + 契约/PG 测试）**：`internal/domain/model/api/{business_service,business_errors,actor_helpers,model_handler,model_mapping,generation_handler,generation_mapping,usage_handler,usage_mapping}.go`，
  测试 `business_contract_test.go`（无 DB 契约）、`business_pg_test.go`（真实 PG 全链路），
  更新 `api/main_test.go` 与 `api/README.md`。
- **装配**：`internal/edge/assembly/runtime.go` 构造并挂载 `ModelService` /
  `GenerationService` / `UsageService`（共 71 个服务）；`internal/edge/middleware/scope.go`
  增加 scope 规则与 procedure override；更新 `assembly/README.md` 与 edge 测试
  （服务清单、流量矩阵、scope 覆盖审计）。
- **文档**：新增 `internal/domain/model/README.md`（顶层汇总）、`core/README.md`，更新
  `store/README.md`、`api/README.md`、`edge/assembly/README.md` 与本报告。

## 3. 基线能力 → 实现 / 延后 + 原因映射

### 3.1 基线盘点

盘点对象：

- `proto/lobehub/v1/model/`（原仅空 `ModelService` + tracing 3 RPC）。
- `apps/server/src/routers/lambda/`：`aiProvider.ts`、`aiModel.ts`、`generation.ts`、
  `generationBatch.ts`、`generationTopic.ts`、`usage.ts`、`metric.ts`、`aiChat.ts`、
  `image/`、`video/`、`music/`、`tts.ts`、`asr.ts`、`comfyui.ts`、
  `llmGenerationTracing.ts`。
- 冻结 schema：`db/schema.sql` 的 `ai_providers`、`ai_models`、`generation_topics`、
  `generation_batches`、`generations`、`async_tasks`、`messages`（usage 投影）、
  `topics`（存活检查）、`users`（creator 投影）；`ai_provider_*` 在本基线中不存在
  独立表（provider 配置全部在 `ai_providers` 行内），`agent_provider_accounts` 属
  agent 域，不在 model 域范围。
- 基线 DB models：`packages/database/src/models/{aiProvider,aiModel,generation,generationBatch,generationTopic,asyncTask}.ts`、
  `packages/database/src/repositories/aiInfra/`、`apps/server/src/services/usage/`。
- N-0.3 contract map（`docs/development/native-migration-assets/contract-procedures.json`）。

### 3.2 映射表

| 基线能力（procedure / model 方法） | 本任务落点 | 状态 | 说明 / 延后原因 |
| --- | --- | --- | --- |
| `aiProvider.getAiProviderList` | `ModelService.ListProviders` + `store.ProviderStore.List` | 已实现 | 排序 `sort ASC, updated_at DESC` |
| `aiProvider.getAiProviderById` | `ModelService.GetProvider` | 已实现 | 解密 keyVaults；内置 provider 缺行时自动初始化；受限 API Key 隐藏 keyVaults |
| `aiProvider.createAiProvider` | `ModelService.CreateProvider` | 已实现 | AES-GCM 加密 keyVaults；重复 ID → `already_exists` |
| `aiProvider.updateAiProvider` | `ModelService.UpdateProvider` | 已实现 | 支持 description/logo 显式清空（空串 → NULL） |
| `aiProvider.updateAiProviderConfig` | `ModelService.UpdateProviderConfig` | 已实现 | 解密既有 keyVaults → 合并新值 → 丢弃 null → 重新加密 upsert |
| `aiProvider.removeAiProvider` | `ModelService.DeleteProvider` | 已实现 | 事务内级联删除同 scope 的 `ai_models` |
| `aiProvider.toggleProviderEnabled` | `ModelService.ToggleProviderEnabled` | 已实现 | 保留官方 provider 禁停规则（开源构建 `ENABLE_BUSINESS_FEATURES=false`，当前无官方 provider） |
| `aiProvider.updateAiProviderOrder` | `ModelService.UpdateProviderOrder` | 已实现 | 事务 upsert |
| `aiProvider.checkProviderConnectivity` | — | 延后（L4） | 需要真实外部 provider 网络调用/凭据校验 |
| `aiProvider.getAiProviderRuntimeState` | — | 延后 | 依赖内置 model card 目录合并、hidden-model/redirect 业务过滤与 runtimeConfig 脱敏策略 |
| `aiProvider.getProviderBindingRuntime` | — | 延后 | 依赖 heterogeneous-agent binding 能力探测与 runtimeConfig |
| `aiModel.getAiProviderModelList` | `ModelService.ListModels` | 已实现（持久化行） | 返回调用者 scope 的 `ai_models` 行；内置 model card 合并延后（Go 构建仅嵌入 provider 清单，无 `model-bank` 模型卡片目录） |
| `aiModel.getAiModelById` | `ModelService.GetModel` | 已实现 | 含 `sdkType` 派生（config → settings） |
| `aiModel.createAiModel` | `ModelService.CreateModel` | 已实现 | preference-only 壳提升；普通重复 → conflict；`type stt→asr`、`releasedAt` 截断 |
| `aiModel.updateAiModel` | `ModelService.UpdateModel` | 已实现 | `config` 浅合并（保留 `chatConfig`） |
| `aiModel.removeAiModel` | `ModelService.DeleteModel` | 已实现 | 按 id + provider + scope |
| `aiModel.toggleModelEnabled` | `ModelService.ToggleModelEnabled` | 已实现 | 缺行 upsert；保留基线 `type` 列默认行为 |
| `aiModel.batchToggleAiModels` | `ModelService.BatchToggleModels` | 已实现 | 单条多行 upsert |
| `aiModel.batchUpdateAiModels` | `ModelService.BatchUpdateModels` | 已实现 | 复刻去重（`:image`/`:decision`）、builtin 保护 CASE、用户编辑保留、`settings.sdkType` 合并、legacy effort 迁移（`cardDeclaresEffort` 仅 `lobehub`） |
| `aiModel.clearModelsByProvider` | `ModelService.ClearModelsByProvider` | 已实现 | scope 限定 |
| `aiModel.clearRemoteModels` | `ModelService.ClearRemoteModels` | 已实现 | 带 `chatConfig` 的 remote 行降级为 preference-only 壳，其余删除 |
| `aiModel.updateAiModelOrder` | `ModelService.UpdateModelOrder` | 已实现 | 事务 upsert |
| `aiModel.getAiModelReasoningConfig` | `ModelService.GetModelReasoningConfig` | 已实现 | 个人作用域（`workspace_id IS NULL`，跨 workspace 共享） |
| `aiModel.updateAiModelReasoningConfig` | `ModelService.UpdateModelReasoningConfig` | 已实现 | 迁移 legacy effort key；只持久化 `reasoningEffort`/`reasoningMode`；设置 effort 时剔除既有 legacy keys |
| `aiModel.getAllModelReasoningConfigs` | `ModelService.GetAllModelReasoningConfigs` | 已实现 | key 为 `<provider>/<model>` |
| `generation.getGenerationStatus` | `GenerationService.GetGenerationStatus` | 已实现 | 先做 298s timeout 检查；success 返回 transform 后 generation；error 返回 task error |
| `generation.deleteGeneration` | — | 延后 | 需要对象存储删除 thumbnail / layer 文件（S3）；DB 单删会造成存储泄漏 |
| `generationBatch.getGenerationBatches` | `GenerationService.ListGenerationBatches` | 已实现 | batch + generations + creator；`type` 参数仅用于基线视频延迟补充，当前校验后忽略 |
| `generationBatch.listRecentBatches` | `GenerationService.ListRecentGenerationBatches` | 已实现 | opaque `(created_at ms, id)` keyset 游标；limit 1..100 默认 30 |
| `generationBatch.deleteGenerationBatch` | — | 延后 | 同 `deleteGeneration`（S3 清理） |
| `generationTopic.getAllGenerationTopics` | `GenerationService.ListGenerationTopics` | 已实现 | 含 creator 与 coverUrl 解析端口 |
| `generationTopic.createTopic` | `GenerationService.CreateGenerationTopic` | 已实现 | `gt_` 前缀 ID；team 默认 private，personal 默认 public |
| `generationTopic.updateTopic` | `GenerationService.UpdateGenerationTopic` | 已实现 | workspace 模式仅创建者或 primary owner；空串清空 title |
| `generationTopic.setTopicVisibility` | `GenerationService.SetGenerationTopicVisibility` | 已实现 | 仅 workspace 且仅创建者；幂等 |
| `generationTopic.deleteTopic` | — | 延后 | 同 `deleteGeneration`（S3 清理） |
| `generationTopic.updateTopicCover` | — | 延后 | 需要读取外部封面 URL 并上传对象存储 |
| `generationBatch.getGenerationBatches` 视频 `avgLatencyMs` | — | 延后 | 依赖视频运行时延迟缓存（Redis/运行时） |
| `AsyncTaskModel.findById` / `findAllByType` / `checkTimeoutTasks` | `GenerationService.GetAsyncTask` / `ListAsyncTasksByType` / status 内部 | 已实现 | timeout 写入 `{"name":"TaskTimeout","body":{"detail":"task is timeout, please try again"}}` |
| `usage.findByDateRange`（service 方法） | `UsageService.FindUsageRecordsByDateRange` | 已实现 | 从 `messages` 派生；排除 copied、回收站消息与回收站父 topic |
| `usage.findByMonth` | `UsageService.FindByMonth` | 已实现 | 未提供/非法月份回落当前月（UTC） |
| `usage.findAndGroupByDateRange` | `UsageService.FindAndGroupByDateRange` | 已实现 | 不补齐缺失日 |
| `usage.findAndGroupByDay` | `UsageService.FindAndGroupByDay` | 已实现 | 补齐当月每一天（含月末，修正基线 off-by-one） |
| `usage.getAgentUsageStats` | — | 延后 | 依赖 `agent_operations` 聚合、heterogeneous billing 分类与成本对账（`services/usage/agentUsage.ts`） |
| `usage.getAgentProfileStats` | — | 延后 | 依赖 agent 域 profile 生命周期统计与 agent 可见性规则 |
| `aiChat`（sendMessageInServer / decide / outputJSON / resolveConversationMode / archiveToolResult） | — | 延后（L4） | 真实 LLM 网络调用/流式代理与 AgentRuntime |
| `image` / `video` / `music` / `tts` / `asr` 生成入口 | Layer 2B 运行时（既有） | 延后（L4） | 真实外部 provider 调用；本任务不新增 ConnectRPC |
| `comfyui.createImage` / `getModels` / `getAuthHeaders` | ComfyUI webapi 路由（既有） | 延后（L4） | ComfyUI 外网调用 |
| `metric.*` | — | 延后 | 属 workspace/agent 度量域；依赖多 subject 可见性（agent/goal/project/task/widget）与跨域资源查询，不属本次 model API 收尾 |
| `llmGenerationTracing.recordFeedback` | `LLMGenerationTracingService`（既有） | 已实现（既有） | 本任务未改语义；保持 blocked scope |

## 4. 关键语义与差异

1. **`ModelService` 收敛**：N-0.3 contract map 曾把 provider/model 拆为
   `AiProviderService` / `AiModelService`；本任务把两者收敛为顶层 `ModelService`
   聚合（22 RPC），直接消除 Layer 0 空占位，RPC 名与基线 procedure 语义一一对应。
2. **`GenerationService` 合并**：基线 `generation` / `generationBatch` /
   `generationTopic` / `AsyncTaskModel` 合并为一个 `GenerationService`（9 RPC），
   避免 3–4 个碎片服务；读/写语义保持基线。
3. **游标格式**：`ListRecentGenerationBatches` 用 opaque base64url 游标（毫秒
   `created_at` + `id`）代替基线 JS `{createdAt: Date, id}` 对象；比较语义与
   `date_trunc('milliseconds', created_at)` 一致。
4. **keyVaults 保护**：受限 API Key（非 nil 且不含 `*`）在 `GetProvider` /
   `CreateProvider` / `UpdateProvider` / `UpdateProviderConfig` /
   `ToggleProviderEnabled` 响应中不返回 `key_vaults`；写路径 gateKeeper 未配置时
   fail-closed（`failed_precondition`）。
5. **模型卡片目录**：Go 构建只嵌入 provider TOML 清单，没有 `model-bank` 模型卡片
   目录，因此：
   - `ListModels` 返回持久化行，不合并内置卡片；
   - `providerCardDeclaresEffort` 仅保留基线特例 `providerId == "lobehub"`；
   - `ToggleModelEnabled` / `BatchToggleModels` 未提供 `type` 时依赖列默认 `chat`
     （基线会从内置卡片补 type）。
6. **URL 解析端口**：`GenerationService` 通过 `FileURLResolver` 解析 asset/config/
   cover URL；默认 identity（返回存储 key）。组装层当前未接入 S3 签名/文件代理
   （与 `knowledge` 的 S3 accessor 不同），真实对象存储 URL 属后续存储集成。
7. **usage 日期与分组**：统一 UTC（基线 `dayjs` 用服务端本地时区）；
   `FindAndGroupByDay` 补齐当月全部天数（含最后一天，修正基线
   `isBefore(endOfMonth date-only)` 漏掉月末一天）。
8. **topic 管理守卫**：`UpdateGenerationTopic` 在 workspace 模式要求创建者或
   primary owner；`SetGenerationTopicVisibility` 仅创建者（与基线一致）。由于
   `kernel.ActorContext` 不携带 workspaceRole，owner 判定通过查询
   `workspaces.primary_owner_id` 完成（非 primary 的历史 `owner` 标签按 workspace
   core 规则归一为 admin，不获 owner 覆盖）。
9. **`UpdateProvider` / `UpdateGenerationTopic` 可空字段**：proto3 `optional`
   保留 presence：未设置 = 不变；显式空字符串 = 清为 SQL NULL。`UpdateProviderConfig`
   的 `checkModel` 为普通字符串（空串写入空串）。
10. **`ai_provider_*` 表**：冻结 schema 中不存在独立 `ai_provider_*` 表；provider
    配置/凭据都在 `ai_providers`（`config`/`settings`/`key_vaults`）与 `ai_models`
    行内，因此无需额外表映射。`agent_provider_accounts` 属 agent 域，不在本次范围。

## 5. 验收命令与原始输出

以下均在实现提交 `695ed816cddeb3bafe7cb8c416c419854a18d6f8`、clean worktree 上执行；
完整 `PATH`：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 5.1 `go test -p 1 -count=1 ./internal/domain/model/... ./internal/edge/... ./cmd/...`

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/model	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/api	8.849s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app	8.273s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/auth	0.141s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/comfyui	0.230s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/router	0.034s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing	2.063s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/anthropic	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/bedrock	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/gemini	0.006s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/ollama	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openaichat	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/protocol/openairesponses	0.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/providers	0.035s
ok  	github.com/hardy-one/lobehub-native/internal/domain/model/store	2.398s
?   	github.com/hardy-one/lobehub-native/internal/domain/model/wiring	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.041s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	2.867s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	0.569s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	6.923s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.058s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.306s
ok  	github.com/hardy-one/lobehub-native/cmd/lobe-core	15.707s
?   	github.com/hardy-one/lobehub-native/cmd/lobe-gateway	[no test files]
```

退出码：`0`。

### 5.2 `go vet` / `golangci-lint`

```text
$ go vet ./internal/domain/model/... ./internal/edge/... ./cmd/...
（无输出，exit 0）

$ golangci-lint run ./internal/domain/model/... ./internal/edge/... ./cmd/...
0 issues.
```

### 5.3 `go build ./...` / `CGO_ENABLED=0 go build ./...`

```text
$ go build ./...
（无输出，exit 0）

$ CGO_ENABLED=0 go build ./...
（无输出，exit 0）
```

### 5.4 `make gen-check`

```text
$ make gen-check
cd proto && buf generate
sqlc generate
（无 diff，exit 0）
```

### 5.5 `buf lint` / `buf breaking`

```text
$ cd proto && buf lint
（无输出，exit 0）

$ buf breaking --against buf.baseline.bin
（无输出，exit 0）
```

### 5.6 Edge 装配与 scope 覆盖审计

```text
$ go test -p 1 -count=1 -run 'TestEdgeTrafficMatrixScopeCoverageAudit' -v ./internal/edge/assembly/...
=== RUN   TestEdgeTrafficMatrixScopeCoverageAudit
    edge_traffic_matrix_pg_test.go:898: mounted services=71 explicit procedure overrides=41
--- PASS: TestEdgeTrafficMatrixScopeCoverageAudit (0.03s)
PASS
```

## 6. 测试矩阵

| 层 | 文件 | 覆盖 |
| --- | --- | --- |
| core 纯单测 | `core/{model_rules,reasoning_rules,generation_rules,usage_rules}_test.go` | 类型/来源归一化、官方 provider、preference-only 判定、ID/长度校验、keyVaults 校验与 null 清理、legacy effort 迁移/冲突/卡片 key、`MigrateModelSettings`、`:image`/`:decision` 源解析、topic/visibility/status 校验、metadata 提取、limit/title 边界、cursor roundtrip、usage 日期/月范围/补齐分组 |
| store 真实 PG | `store/catalog_store_pg_test.go`、`store/generation_usage_store_pg_test.go`（临时库 `lobe_native_model_tracing_store_*`） | provider CRUD/冲突/排序/配置合并/toggle/级联删除/scope；model 创建归一化/冲突/浅合并/列表过滤/toggle/batch toggle/batch update（builtin 保护、remote 刷新、enabled 保留）/clear remote 降级/clear by provider/order/reasoning config 个人作用域；async task 查询/超时；topic 创建/可见性/更新/owner 检查；batch 列表/最近分页/回收站过滤；usage 记录映射/过滤/scope |
| api 契约（无 DB） | `api/business_contract_test.go` | 三服务未认证矩阵（缺 actor/匿名/webhook）、provider/model/generation/usage 请求响应映射、keyVaults 脱敏、presence（空串清空/未设保持）、错误码映射与 Internal 固定消息、proto Struct 映射 |
| api 真实 PG | `api/business_pg_test.go`（临时库 `lobe_native_model_api_*`） | 经 Connect client + 真实 `CatalogService`/`GenerationService`/`UsageService`：provider 加密落库/解密读取/受限脱敏/配置合并/排序；model 创建/冲突/更新/reasoning legacy 迁移/批量/toggle/order/clear/delete；generation status（success/error + URL 解析）/batch 列表/最近/主题/可见性权限；usage 区间/月/补齐分组 |
| edge | `edge/middleware/scope_test.go`、`edge/assembly/{assembly_pg_test,assembly_edge_i_pg_test,edge_traffic_matrix_pg_test}.go` | 新服务 scope 规则与 procedure override；71 个挂载服务 401 矩阵、认证后可达、scope 覆盖审计与流量矩阵 |

## 7. 未实现项 / 延后清单

1. **L4 真实外部调用**：`aiChat`、`image`/`video`/`music`/`tts`/`asr` ConnectRPC
   入口、ComfyUI 外网、真实 LLM 流式代理；`checkProviderConnectivity`。
2. **模型目录扩展**：`getAiProviderRuntimeState` / `getProviderBindingRuntime`、
   内置 model card 合并、hidden model / redirect 过滤、`providerCardDeclaresEffort`
   完整卡片判定、`toggleModelEnabled` 从内置卡片补 `type`。
3. **generation 删除与封面**：`deleteGeneration` / `deleteGenerationBatch` /
   `deleteTopic` / `updateTopicCover`（对象存储删除/上传）；`avgLatencyMs` 视频
   延迟缓存。
4. **usage 的 agent 分析**：`getAgentUsageStats` / `getAgentProfileStats`
   （`agent_operations` 聚合、heterogeneous billing 分类、成本对账）。
5. **metric 域**：`metric.*` 8 个 procedure 未纳入本任务（跨 subject 可见性）。
6. **S3 URL 解析**：`GenerationService` 的 `FileURLResolver` 默认 identity；
   组装层未接入对象存储签名/文件代理 URL。
7. **真实 PG 临时库**：本任务三类临时库（`lobe_native_model_api_*`、
   `lobe_native_model_tracing_store_*`、`lobe_native_edge_assembly_*`）均由测试
   harness 结束时 `DROP DATABASE ... WITH (FORCE)` 并校验无残留；`lobechat_test_hl`
   未触碰。并发任务正在使用的 `lobe_native_conversation_*` 库未触碰。

## 8. 工作区状态

- 分支：`refactor/native-layer3-model-api-af`（无 upstream，未 push）。
- 实现提交后 `git status --porcelain` 为空；报告提交仅新增本文件。
- 未写入主线 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 与只读
  语义基线 `/home/hardy/Workspace/LobeHub/lobehub`。
