# model 域（`internal/domain/model`）

本目录是 LobeHub 原生后端的 model 限界上下文。它同时包含：

- **业务 API / 目录与配置**：provider/model 目录与用户配置、generation /
  batch / topic / async task、usage 记录查询（`proto/lobehub/v1/model/{model,generation,usage}.proto`）。
- **模型运行时（Layer 2B）**：协议内核、provider 清单、Router、image / video /
  speech / music / ComfyUI 运行时与 tracing（`app/`、`protocol/`、`providers/`）。

## 分层与边界

| 目录 | 职责 | 约束 |
| --- | --- | --- |
| `core/` | 无 I/O 纯规则：模型类型/来源归一化、keyVaults 校验、legacy reasoning effort 迁移、topic/async/cursor 规则、usage 日期与分组 | `domain-core-pure` 禁止 pgx / redis / net/http / database/sql / store |
| `store/` | PostgreSQL 持久化：`ai_providers` / `ai_models` / `generation_*` / `async_tasks` / `messages`（usage 投影）与既有 `llm_generation_tracing` | 只接受已验证 `Scope`；个人/团队作用域谓词与基线 `buildWorkspaceWhere` 一致 |
| `app/` | 业务编排：`CatalogService`、`GenerationService`、`UsageService`；Layer 2B 运行时与 tracing | 不直接暴露 SQL；密钥经 `platform/crypto`；外部存储/模型调用通过端口 |
| `api/` | ConnectRPC handler：`ModelService`、`GenerationService`、`UsageService`、`LLMGenerationTracingService` | actor 只来自 `kernel.ActorContext`；错误只返回安全文案 |
| `protocol/` / `providers/` / `app/...` | 协议内核与运行时（Layer 2B） | 不实现真实外部鉴权刷新 / 平台存储 |
| `wiring/` | 跨域端口适配（provider catalog 供 integration tools） | 只读冻结表 |

跨域规则：其它域只能 import 顶层 `internal/domain/model`（`ports.go`），不能
import `model/{core,store,app,api}`（`.golangci.yml` `domain-model-no-cross-layer`）。

## 已挂载 ConnectRPC 服务

由 `internal/edge/assembly/runtime.go` 挂载（共 4 个，含既有 tracing）：

| 服务 | RPC 数 | 说明 |
| --- | --- | --- |
| `lobehub.v1.model.ModelService` | 22 | provider 目录/配置（8）+ model 目录/能力/配置/reasoning config（14） |
| `lobehub.v1.model.GenerationService` | 9 | generation 状态、batch、topic、async task |
| `lobehub.v1.model.UsageService` | 4 | usage 记录与按日分组 |
| `lobehub.v1.model.LLMGenerationTracingService` | 3 | tracing 查询与反馈（既有） |

API Key scope（`internal/edge/middleware/scope.go`）：

- `ModelService`：`model:read` / `model:write`（与基线 `aiProvider` / `aiModel` 一致）。
- `GenerationService`：`model:invoke`；`UpdateGenerationTopic` /
  `SetGenerationTopicVisibility` 额外要求 `file:write`（基线 procedure override）。
- `UsageService`：`usage:read`。
- `LLMGenerationTracingService`：保持 blocked。

## 基线映射摘要

| 基线能力 | 原生落点 | 状态 |
| --- | --- | --- |
| `aiProvider` CRUD / order / config（除 connectivity / runtime state / binding） | `ModelService` + `store.ProviderStore` | 已实现 |
| `aiModel` CRUD / toggle / batch update / clear / order / reasoning config | `ModelService` + `store.ModelStore` | 已实现 |
| `generation.getGenerationStatus` | `GenerationService.GetGenerationStatus` | 已实现 |
| `generationBatch.getGenerationBatches` / `listRecentBatches` | `GenerationService.ListGenerationBatches` / `ListRecentGenerationBatches` | 已实现（视频延迟补充延后） |
| `generationTopic.getAllGenerationTopics` / `createTopic` / `updateTopic` / `setTopicVisibility` | `GenerationService` | 已实现 |
| `generation` / `generationBatch` / `generationTopic` 删除与封面上传 | — | 延后（对象存储删除/上传） |
| `AsyncTaskModel.findById` / `findAllByType` / `checkTimeoutTasks` | `GenerationService.GetAsyncTask` / `ListAsyncTasksByType` / status 内部 | 已实现 |
| `usage.findByMonth` / `findAndGroupByDateRange` / `findAndGroupByDay` / `findByDateRange` | `UsageService` | 已实现 |
| `usage.getAgentUsageStats` / `getAgentProfileStats` | — | 延后（agent 域聚合/heterogeneous 计费） |
| `aiChat` / `image` / `video` / `music` / `tts` / `asr` / `comfyui` | Layer 2B 运行时 + ComfyUI webapi | 真实外部调用属 L4；无新 ConnectRPC |
| `metric` | — | 未在本任务范围（workspace/agent 域度量，待后续任务） |

完整「基线能力 → 实现/延后 + 原因」映射、门禁原始输出与未实现项见
`docs/development/native-layer3-model-api-report.md`。

## 测试与门禁

```bash
go test -p 1 -count=1 ./internal/domain/model/... ./internal/edge/... ./cmd/...
go vet ./internal/domain/model/... ./internal/edge/... ./cmd/...
golangci-lint run ./internal/domain/model/... ./internal/edge/... ./cmd/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
(cd proto && buf lint && buf breaking --against buf.baseline.bin)
```

真实 PG 测试使用唯一临时库 `lobe_native_*`（`model_api` / `model_tracing_store` /
`edge_assembly`），测试结束 `DROP DATABASE ... WITH (FORCE)` 并检查无残留；不会触碰
`lobechat_test_hl` 或任何既有库。
