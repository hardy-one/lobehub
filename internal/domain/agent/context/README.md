# agent/context — ContextEngine 纯处理器管线（0 I/O）

`internal/domain/agent/context` 交付 LOBE-837 / 规格 §6.3 的确定性上下文管线：

```text
SystemRole → AgentDocuments → MemoryRecall → KnowledgeRAG → HistoryWindow
→ CompressionTrigger → ToolManifestInject → MultimodalBlobResolve
```

所有处理器只读取传入的 `Input` / `PipelineContext`；不访问数据库、Redis、网络、
文件系统或全局状态。

## 入口

```go
engine := context.NewDefaultEngine()          // 固定 8 阶段顺序
output, err := engine.Process(input)          // input 不被修改；确定性输出
```

- `NewEngine(processors...)`：按传入顺序组合自定义处理器，校验 nil/空名/重复名。
- `DefaultProcessors()` / `NewDefaultEngine()`：规格 §6.3 固定顺序。
- 处理器失败以 `*PipelineError{Processor, Err}` 包装，支持 `errors.Is/As`。
- 处理器可调用 `ctx.AbortPipeline(reason)` 中止后续阶段；`Output.Aborted` 与
  `StageTrace.Aborted` 记录原因。

## 输入（全部由宿主预解析）

`Input` 携带 `SystemRole`、`AgentDocuments`、`Memories`、`Knowledge`（RAG chunks）、
`Messages`、`ToolManifests`、`AllowedToolNames`、`DisabledPluginIDs`、
`ResolvedBlobs`、`CompressionConfig`、`ForceFinish*` 与注入的 `Tokenizer`。

`Tokenizer` 是纯 `TokenCounter` 端口：`CountText` / `CountMessage` /
`CountMessages`。默认实现 `DefaultTokenCounter` 以“4 Unicode code points ≈ 1
token”加固定 framing 开销估算，确定性且无外部依赖；L4A-3 可注入 Rust
`lobe-token` 适配器替换精确计数，不改管线逻辑。

`CompressionConfig` 默认值与 `packages/agent-runtime/src/utils/tokenCounter.ts` 对齐：

| 参数 | 默认 |
| --- | --- |
| `maxWindowTokens` | `128000` |
| `thresholdRatio` | `0.5` |
| 重压缩阈值（已有 summary 且未显式配置） | `max(initialRatio, 0.65)` |
| `driftMultiplier` | `1.25` |
| `minCompressibleTokens` | `min(max(15% × threshold, 8000), 50% × threshold)` |
| `keepRecentTokens` | `min(8000, 15% × threshold)` |

指针字段（`Enabled`、`MinCompressibleTokens`、`KeepRecentTokens`）用于区分“显式
0”和“未配置”。

## 8 个纯处理器

1. **`system_role`**：注入 `Input.SystemRole` 为前导 system 消息（不覆盖历史中的
   既有 system 消息）。
2. **`agent_documents`**：把已解析的 agent 文档渲染为 `<agent_documents>` 区块追加
   到前导 system 消息。
3. **`memory_recall`**：把回忆到的用户记忆渲染为 `<user_memory>` 区块。
4. **`knowledge_rag`**：把检索 chunk 渲染为 `<knowledge_rag>` 区块（id/source/score）。
5. **`history_window`**：按 `MaxWindowTokens` 减去 system prompt 与预计工具清单
   token 后的预算裁剪最旧历史。
   - 以“assistant(tool_calls)+紧随的 tool 结果”为不可拆分分组；
   - 从最新分组向前保留可容纳的连续后缀；
   - **永不丢弃最新 user 消息**；若当前轮自身超预算，保留最新轮并写入
     `metadata.historyWindowOverBudget=true`，把超预算交给 `compression_trigger`；
   - `StageTrace.Trimmed` 记录裁剪消息数。
6. **`compression_trigger`**：统计最终请求（消息 + 预计工具清单）token，按上述默认
   值计算 `adjusted = ceil(current × drift)`、`threshold`、`keepRecentTokens`、
   `minCompressibleTokens` 与可压缩 token（排除 system、最新 user、单个既有
   `compressedGroup` 以及保留尾部）。
   输出 `CompressionDecision`：
   - `disabled`（关闭压缩）；
   - `below_threshold`；
   - `insufficient_compressible_history`；
   - `threshold_exceeded`（`required=true`）。
7. **`tool_manifest_inject`**：按 `AllowedToolNames` 与 `DisabledPluginIDs` 过滤、
   按 `identifier____apiName` 去重，保持输入顺序渲染 `<tool_manifests>` 并写入
   `Output.Tools`。`ForceFinish=true` 时清空工具、注入
   `<force_finish>…</force_finish>` 总结提示，并记录
   `metadata.toolsStrippedByForceFinish=true`。
8. **`multimodal_blob_resolve`**：只从 `Input.ResolvedBlobs` / `BlobRef.URL` 查表
   填充 content part 的 `ResolvedURL`；不发起任何存储访问。未解析引用按首次出现
   顺序写入 `metadata.unresolvedBlobKeys`；`Output.ResolvedBlobs` 只保留被引用的项。

## 确定性与测试

- `Engine.Process` 深拷贝输入；调用前后 `Input` 不变。
- 相同 `Input` 两次运行输出逐字节一致（golden 测试断言）。
- 单测覆盖：默认顺序、构造校验、注入顺序、历史裁剪与安全分组、最新 user 保留、
  压缩决策四分支与重压缩滞回、工具过滤/去重/forceFinish、多模态解析、不可变性、
  处理器错误包装与 abort。
- `testdata/golden/*.json` 3 个场景：全管线（system/文档/记忆/RAG/历史/工具/blob）、
  历史裁剪 + 压缩触发、forceFinish 工具剥离。运行
  `go test ./internal/domain/agent/context -update` 可重生成。

## 不在本层范围

- 不实现真实记忆检索、知识库召回、文档/技能加载或 S3 解析；这些数据由宿主预解析
  后传入 `Input`。
- 不调用 Rust `lobe-token`（通过 `TokenCounter` 端口由 L4A-3 注入）或真实压缩模型
  （通过 `runtime.RuntimeTransports.ContextBuilder` 内嵌的 `CompressionTransport`
  由 L4A-3 实现）。
- 不实现 LLM 请求构建/协议编码（L2B model runtime）或消息持久化。
