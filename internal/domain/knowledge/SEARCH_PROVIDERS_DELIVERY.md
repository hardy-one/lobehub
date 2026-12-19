# Knowledge Search Production Providers（LOBE-740 / L3-35）

本文件记录 LOBE-729 遗留的两个搜索生产缺口的收口：为
`KnowledgeBaseSearchService` 接入可配置的真实 OpenAI-compatible Embedding 适配器，以及补齐
FTS provider 选择与 ParadeDB `pg_search` 适配器。实现落在
`internal/domain/knowledge/wiring/{embedding_provider,fts_provider,search_factory}.go` 与
`internal/domain/knowledge/store/document_search_pg_search.go`；不修改 729 已交付的
`app`/`api` 语义与既有 `pg_like` 方法行为。

- 基线代码：`/home/hardy/Workspace/LobeHub/lobehub`（fork `next`，冻结基线 `5270b46b30a`）
  - `apps/server/src/services/knowledgeBase/index.ts`：`resolveFileEmbeddingModel` →
    `initModelRuntimeFromDB(db,userId,provider,workspaceId)` →
    `modelRuntime.embeddings({dimensions:1024,input:query.slice(0,8000),model},
    {metadata:{trigger:RequestTrigger.SemanticSearch}, user:userId})`；
    BM25 路径 `createFtsSearchRepo({callerAgentVisibility,db,userId,workspaceId,usage:'knowledge_base'})`
    → `searchKnowledgeBaseDocuments(query, knowledgeIds, topK)`。
  - `apps/server/src/services/ftsSearch/index.ts` + `packages/env/src/ftsSearch.ts`：
    `FTS_SEARCH_PROVIDER`（`pg_search` 默认 / `pg_like` / `elasticsearch`）、
    `loadElasticsearchFtsSearchConfig` 条件、provider 工厂不静默 fallback。
  - `packages/database/src/repositories/ftsSearch/pgSearch/dialect.ts` +
    `postgres/documents.ts` + `utils/bm25.ts`：ParadeDB `@@@` / `paradedb.score` 查询、
    inline / file-backed 两条扫描与合并、`sanitizeBm25Query`。
- 开发基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`，分支
  `refactor/native-backend`，基线 HEAD `6fca2da28edb95bc89bcf98ca4ced27b75566607`；
  开发 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-search-providers`，
  分支 `refactor/native-layer3-knowledge-search-providers`。

## 1. 交付范围

1. **Embedding 适配器** `wiring.OpenAICompatibleEmbeddingProvider`（实现
   `app.SearchEmbeddingGenerator` 与 `wiring.EmbeddingProvider`）：
   - 请求遵循基线 OpenAI-compatible `/embeddings` 形状：`POST {baseURL}/embeddings`，
     body `{model, input, dimensions?, encoding_format:"float", user?}`；`provider/model/
     dimensions/trigger` 均来自 app 的 `EmbeddingParams`，`trigger` 通过可选
     `OnRequest` 观察回调保留（基线中 trigger 只进入 model-runtime metadata/tracing，
     不上 wire）。
   - 凭据解析顺序：显式 `Config.APIKey` → `ai_providers.key_vaults`（AES-GCM
     `platform/crypto.KeyVaultsGateKeeper`，兼容 `KEY_VAULTS_SECRET` /
     `KEY_VAULTS_FALLBACK_SECRET` 与旧密文）→ 部署环境 `{PROVIDER}_API_KEY`（仅在
     `canUseServerProviderConfig` 语义成立时：builtin provider、无用户 baseURL、runtime
     provider 与 provider 一致；支持逗号多 key 与 `API_KEY_SELECT_MODE` 的 turn/random）。
   - baseURL / endpoint 解析顺序：`Config.Endpoint`（完整 URL）→ `Config.BaseURL` →
     `ai_providers.key_vaults.baseURL`（`azure` 另支持 `endpoint` 且归一化到 `/openai/v1`）
     → 部署 env `{PROVIDER}_PROXY_URL` / `AZURE_ENDPOINT` / `OLLAMA_PROXY_URL` →
     provider TOML manifest 的 `default_base_url`（如 openai
     `https://api.openai.com/v1`）。
   - 支持 provider：manifest protocol 为 `openai_chat` / `openai_responses` 的 builtin
     provider（含 openai、azure 等）以及 `settings.sdkType == "openai"` 的自定义 provider
     （与基线 `resolveRuntimeProvider` 一致）。其余协议（Anthropic/Gemini/Bedrock/Vertex/
     Ollama 等）返回显式 `ErrEmbeddingProviderUnsupported`，不会伪装成 openai 调用。
   - 可注入 `HTTPClient`、`Getenv`、`ProviderConfigs`（默认 SQL `ai_providers` reader）、
     `KeyVaultsDecryptor`、`OnRequest`；`httptest` 测试覆盖成功 / HTTP 错误（消息脱敏，
     不回显 key）/ 取消（pre-cancel + in-flight）/ 空响应 / 非法 JSON / 不支持的协议。
   - 缺配置/凭据返回 `ErrEmbeddingProviderConfigRequired`；HTTP 非 2xx 返回
     `*EmbeddingProviderError`（只含 provider/status/脱敏截断 message）；空 `data` 返回空
     `EmbeddingResponse`，由 app 映射为既有 `ErrEmptyEmbeddingResponse` 并写入
     `Errors.Vector` / `Rejections.Vector`，不影响 BM25 路径。

2. **FTS provider 选择与 pg_search 适配器**：
   - `wiring.LoadFtsSearchConfig` / `ResolveFtsSearchProvider` / `NewFtsDocumentSearcher`
     对齐基线 `FTS_SEARCH_PROVIDER`（`pg_search`/`pg_like`/`elasticsearch`）、
     `ES_URL`/`ES_API_KEY`/`ES_INDEX_NAMESPACE`/`ES_ALLOW_INSECURE_HTTP` 解析与
     `NODE_ENV=development` 默认 namespace `lobehub-dev`、`allowInsecureHttp` 规则；
     非法值返回显式错误。
   - `loadFtsSearchConfig` 默认 provider 保持基线 `pg_search`；`NewKnowledgeBaseSearchService`
     在未注入 `FTSDocuments`、未设置 `KnowledgeSearchConfig.FTSProvider` 且未设置
     `FTS_SEARCH_PROVIDER` 时保留 L3-34 的 `pg_like` 默认（默认行为不倒退），显式
     env/config 切换 `pg_search` 或 `elasticsearch`。
   - `DocumentStore.SearchKnowledgeBaseDocumentsPgSearch` 实现 ParadeDB BM25：
     `paradedb.score(documents.id)`、`title/slug/content @@@`、`sanitizeBm25Query`
     （去 boolean 运算符、hyphen→空格、最多 48 词、Tantivy 特殊字符转义）、inline 与
     file-backed 两条单表 BM25 扫描（personal 模式候选池 `max(limit*5,500)`）、
     `file_type <> 'custom/folder'`、软删/跨 scope/`agentShare` 文档与文件引用过滤、
     按 document id 去重取最高分、`score DESC` 稳定排序并 `limit`。
   - `wiring.PgSearchDocumentSearcher` 复用统一 `mapDocumentSearchHits` 映射
     （`relevance = maxScore>0 ? 1+2*(1-score/maxScore) : 3`、`title||filename||"Untitled"`、
     300 UTF-16 码元 snippet + `...`）。
   - 工厂不静默 fallback：`FTS_SEARCH_PROVIDER=elasticsearch` 或 `FTSProvider=elasticsearch`
     返回 `*FtsSearchBackendUnavailableError`，由 `unavailableDocumentSearcher` 在 BM25
     路径暴露为 `Errors.BM25`；调用方可注入自定义 `FTSDocuments`。Elasticsearch 仅提供
     `ElasticsearchFtsSearchConfig` 与 `ElasticsearchFtsSearchClient` 接口槽位，不包含
     集群运维 / HTTP 客户端 / 索引重建 CLI。

3. **装配入口** `KnowledgeSearchConfig` 新增：
   ```go
   EmbeddingConfig *EmbeddingProviderConfig // Embedding 为 nil 时构建真实适配器；两者皆 nil 保持旧 vector 未配置语义
   FTSProvider     FtsSearchProvider        // FTSDocuments 为 nil 时生效；空值解析 FTS_SEARCH_PROVIDER，未设置沿用 pg_like
   ```
   原有 `Embedding`/`FTSDocuments` 注入覆盖仍优先；`FTSDocuments` 注入任意实现可覆盖
   provider 选择（包括未来 Elasticsearch 实现）。

## 2. 配置方式

| 目标 | 配置 |
| --- | --- |
| Embedding provider/model | `DEFAULT_FILES_CONFIG=embedding_model=<provider>/<model>`（部署默认）或 `user_settings.system_agent.fileEmbedding`（personal 覆盖）→ app 既有 `ResolveFileEmbeddingModel` |
| Embedding endpoint | `EmbeddingProviderConfig.Endpoint` / `BaseURL`；或 `ai_providers.key_vaults` 解密出的 `baseURL`；或 env `OPENAI_PROXY_URL` 等 `{PROVIDER}_PROXY_URL`；或 manifest 默认 baseURL |
| Embedding 凭据 | `EmbeddingProviderConfig.APIKey`；或 `ai_providers.key_vaults`（`KEY_VAULTS_SECRET`/`KEY_VAULTS_FALLBACK_SECRET` 加密）；或 env `OPENAI_API_KEY` 等（仅 builtin + 未设置用户 baseURL） |
| Embedding trigger / dimensions | 由 app `EmbeddingParams` 传入（`semantic_search` / `1024`）；`OnRequest` 可观测 |
| FTS provider | `FTS_SEARCH_PROVIDER=pg_like|pg_search|elasticsearch` 或 `KnowledgeSearchConfig.FTSProvider`（显式配置优先） |
| Elasticsearch config（仅配置解析/接口，后端未实现） | `ES_URL`、`ES_API_KEY`、`ES_INDEX_NAMESPACE`、`NODE_ENV=development`、`ES_ALLOW_INSECURE_HTTP=true` |

示例：

```go
service := wiring.NewKnowledgeBaseSearchService(db, wiring.KnowledgeSearchConfig{
    UserID: workingUserID,
    EmbeddingConfig: &wiring.EmbeddingProviderConfig{
        HTTPClient: injectedClient, // nil 时默认 60s timeout
    },
    FTSProvider: wiring.FtsProviderPgSearch, // 或留空由 FTS_SEARCH_PROVIDER 决定
})
```

## 3. 映射与测试证据

- store 单元：`store/document_search_pg_search_internal_test.go`
  `TestSanitizeBm25Query`、`TestBuildPgSearchQueries`（SQL 片段、占位符、参数、前后
  scope）。
- store 真实 PG 条件测试：`store/document_search_pg_search_test.go`
  `TestDocumentStoreSearchKnowledgeBaseDocumentsPgSearchWithRealPG` 先查
  `pg_extension`；未安装 `pg_search` 时以明确原因 `t.Skip` 并依赖上述 SQL/sanitizer
  单元测试；安装时执行真实 BM25 查询（inline + file-backed 合并、评分排序、limit、
  多词 AND、scope/visibility/agentShare/软删/目录/非 custom 文档过滤、invalid input、
  空输入、nil store）。本环境 ParadeDB PostgreSQL 17 已安装 `pg_search`，测试实际执行
  通过。
- wiring 单元：`wiring/embedding_provider_test.go`（请求形状/headers/body/dimensions/
  user/trigger、env 与自定义 provider KeyVaults、HTTP 错误脱敏、空响应、非法 JSON、
  不支持的协议、取消）、`wiring/fts_provider_test.go`（配置解析、provider 选择、ES
  显式 unavailable、服务不 fallback）、`wiring/search_providers_internal_test.go`
  （pg_search/snippet/title/relevance 映射单元）。
- wiring 真实 PG 端到端：`wiring/search_providers_integration_test.go`
  `TestKnowledgeBaseSearchServiceConfiguredEmbeddingAndFTSWithRealPG`：真实
  `ai_providers` 行 + `KeyVaultsGateKeeper` 加密/解密 + `httptest` fake embedding 服务 +
  真实 PG pgvector 检索 + env/配置 provider 选择；分别覆盖 `pg_like`、条件执行
  `pg_search`（未安装时明确 skip）、embedding HTTP 失败隔离为 `Errors.Vector` 且 BM25
  仍返回、空 embedding 响应映射为 app `ErrEmptyEmbeddingResponse`。

## 4. 明确缺口 / 与基线差异

1. **Elasticsearch**：仅实现配置解析（基线条件一致）与 `ElasticsearchFtsSearchClient`
   接口槽位；未实现 HTTP 搜索客户端、索引投影/重建/运维 CLI，工厂显式返回
   `FtsSearchBackendUnavailableError`，不静默切换 provider。
2. **非 OpenAI-compatible Embedding 协议**：Anthropic/Gemini/Bedrock/Vertex/Ollama 等
   原生协议未实现；按 manifest protocol 判定后返回显式
   `ErrEmbeddingProviderUnsupported`。Azure OpenAI v1 `/openai/v1` 的 OpenAI-compatible
   路径可走同一适配器（baseURL 归一化与基线一致）。
3. **Embedding 请求元数据**：未接入 `llm_generation_tracing` / billing / usage hooks；
   `trigger` 仅通过 `OnRequest` 可观测，未上报 tracing 表，也没有 token usage 入库。
4. **KeyVaults/配置缓存**：`ai_providers` 行与 `KEY_VAULTS_SECRET` 每次请求读取（无缓存，
   与基线按请求构造 runtime 的语义一致）；未接多租户域名/动态配置热更新。
5. **FTS 默认值差异**：`LoadFtsSearchConfig` 独立默认沿用基线 `pg_search`；
   `NewKnowledgeBaseSearchService` 在 env 与 config 都未指定时仍用 L3-34 默认 `pg_like`，
   避免默认行为回退/无扩展部署报错；设置 `FTS_SEARCH_PROVIDER=pg_search` 即得到基线
   默认。
6. **pg_search SQL 细节**：严格按基线单表 BM25 扫描 shape；personal 候选池
   `max(limit*5,500)`、workspace 用 `limit`。追加了 `documents.id`/`hits.id ASC`
   tie-break 以稳定测试排序（基线依赖未指定顺序）；未实现 `FTS_SEARCH_PROVIDER`
   的观测指标/OTel hook。`Usage` 仍只作为 port 参数不落 SQL。
7. **未纳入范围**：真实外部 embedding/FTS 网络服务、Elasticsearch 集群运维/索引重建
   CLI、后台搜索任务/异步 embedding、ANN 索引、729 已交付 store/API 语义均未改动；
   `SearchKnowledgeBaseDocuments`（pg_like）保持原 SQL 与行为不变。
