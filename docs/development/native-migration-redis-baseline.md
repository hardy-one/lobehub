# Redis 域基线盘点（冻结基线 5270b46b30a）

- 基线 commit：`5270b46b30a5f292569709f82eb5d4a1cdc14bda`（`next` / v2.3.9）
- 盘点分支：`refactor/native-platform-survey`
- 盘点范围：`apps/server/src/services/redis/`（业务域封装）+ `apps/server/src/modules/Redis/keys.ts`（key 命名）
- 性质：只读盘点，未改动任何源码
- 对应 spec：`docs/development/native-backend-migration-spec.md` §5.4（`Redis 37 域封装规范`）

## 1. 计数对账：spec 写 37，`redisService` 实际导出 38 个域

命令与原始结果：

```bash
$ node -e "...解析 apps/server/src/services/redis/index.ts..."
exports 38 distinct files 37
[ [ 'managedCredentialCommand', [ 'managedCredentialCommand', 'managedCredentialRun' ] ] ]
```

- `apps/server/src/services/redis/index.ts:38-77` 的 `redisService` 对象共 **38 个导出域**。
- 这 38 个导出名来自 **37 个源文件**；唯一一对多来源是 `managedCredentialCommand.ts`，它同时导出 `managedCredentialCommand`（`:28`）与 `managedCredentialRun`（`:45`）。
- 因此 spec §5.4 的“37 域”与“37 个域模块文件”一致，但与 `redisService` 实际可调用导出键数（38）相差 **+1**。Layer 1 的 `internal/platform/redis` 按域封装时应以 **38 个导出域**为准，或明确把 managed credential 的 command/run 合并计为 1 个模块但保留两个入口。
- spec §5.4 点名的 15 个重点域全部存在：`agentRunSlots`、`agentRunContext`、`agentToolResults`、`steerQueue`、`threadStartFence`、`deviceSystemInfo`、`mcpDeviceRelay`、`ephemeralSandbox`、`managedCredentialRun`、`heteroControl`、`botWake`、`botDeferred`、`pageCollab`、`connectorOAuth`、`inboundWebhook`。
- 另有 **2 个导出域在 5270b46b30a 生产代码中没有任何调用方**（仅有测试/realRedis 测试）：`agentRunSlots`、`channelWatch`。见 §3 与 §4。
- 未导出到 `redisService` 的同目录文件是内部实现，不单独计域：`client.ts`、`cache.ts`、`validatedCache.ts`、`managedDeviceTicket.ts`、`heteroControl.cases.ts`、`heteroControl.fake.ts`、`heteroTraceLog.cases.ts`。

### 1.1 公共基础设施（所有域共用）

| 组件 | 位置 | 事实 |
| --- | --- | --- |
| 业务客户端获取 | `apps/server/src/services/redis/client.ts:82-105` | `getRedisServiceClient(scope)` 按 `RedisKeyScopeNamespace[scope]` 加 key 前缀（`:94` 组合 `REDIS_PREFIX`）；获取有 1500ms 上限（`:16`），连接超时 1000ms、命令超时 1000ms（`:17-18`）；获取失败或命令失败会为该 scope 打开 **30s 熔断**（`:19`, `:63`），期间返回 `null` 让调用方走回退。 |
| 患者型客户端 | `client.ts:125-151` | `getPatientRedisServiceClient(scope)` 使用 4000ms 命令超时，不受/不触发 scope 熔断（用于 `heteroCallerTools` 与 `heteroTraceLog` 的最终读取）。 |
| 内部 Redis | `client.ts:158` / `apps/server/src/modules/Redis/internal.ts` | `getInternalRedisClient()` 读取 `INTERNAL_REDIS_URL`，key **不加** `REDIS_PREFIX`，失败抛错。仅 `edgeConfig` 使用。 |
| 读穿缓存 | `cache.ts:28-53` | `readThroughRedis(redis, key, read, {shouldCache, ttlMs})`：命中 `getJSONFromRedis` 即返回；`read()` 异常不缓存；写回 fire-and-forget。 |
| 一次性 claim | `cache.ts:85-99` | `claimRedisOnce`：`SET key 1 NX PX ttl`；无 Redis 或命令失败时退化为进程内 Map（`:56-70`），不会提前释放。 |
| 释放 claim | `cache.ts:107-115` | `releaseRedisClaim`：清进程内并 `DEL`。 |
| 校验缓存 | `validatedCache.ts`（`contextReplay` 使用） | 进程内 LRU + 内容 hash 校验，读写后台续期；32MB 上限（`contextReplay.ts:20`）。 |
| key 命名与 scope | `apps/server/src/modules/Redis/keys.ts:17-100`（namespace）、`:116-533`（`RedisKeys`）、`:540-563`（scope→namespace 映射） | 实际 key = `[REDIS_PREFIX:] + namespace: + 相对 key`。`contextReplay` 与 `agentRun` 共用 `agentRun` namespace（`:545`）。 |

> 注：Redis 不可用时各域行为不统一——缓存类多返回 `undefined`/回退实时读；`steerQueue`/`heteroControl` 的写抛错；`agentToolResults` 抛错；`heteroCallerTools` 在 Redis 未启用时抛错。迁移时需逐域保留这些失败语义。

## 2. 38 个导出域总表

| # | 导出域 | 源文件:导出对象行 | namespace（前缀） | key 模板（相对） | TTL | 数据结构 | 主要调用方 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | `agentAvailability` | `agentAvailability.ts:70` | `agent-availability` | `device:v1:{pool}:{deviceId}`；`quota:v1:{userId}:{pool}:{agentId}:{deviceId\|none}` | device 30s；quota 60s；exhausted `min(resetsAt-now, 10m)`（`:26-33`, `:65-68`） | JSON string（`SET PX`，pipeline 批量） | `services/agentAvailability/index.ts:143,164,193` |
| 2 | `agentDocumentIndex` | `agentDocumentIndex.ts:23` | `lobechat` | `agent_document_index:v1:{topicId}:{threadId\|main}:{agentId}` | 86400s（`:12`） | JSON string | `modules/Mecha/ContextEngineering/providers/agentDocumentIndex.ts:50,63` |
| 3 | `agentIdentity` | `agentIdentity.ts:11` | `agent-identity` | `webhook_event:v1:{provider}:{eventId}` | 调用方传入 `ttlSeconds`（`:13`） | string claim（`SET NX PX`） | `services/agentIdentity/providers/index.ts:46,51` |
| 4 | `agentRunContext` | `agentRunContext.ts:19` | `agentRun` | `run_context:v1:{operationId}` | 7d（`px`，`:11`） | JSON string | `services/aiAgent/runContext.ts:15,19`；`packages/openapi/src/services/run.service.ts:774` |
| 5 | `agentRunSlots` | `agentRunSlots.ts:61` | `agentRun` | `run_slots:v1:{userId}` | 每次写 `PEXPIREAT` 为最新租约到期时间（调用方传 `ttlMs`） | Hash：field=holderId，value=expiresAt(ms) | **无生产调用方**（仅 `agentRunSlots.realRedis.test.ts`） |
| 6 | `agentToolResults` | `agentToolResults.ts:11` | 无（AgentRuntime Redis 客户端） | `tool_result:mcp-delivered:{mcpInvocationKey}`；`tool_result:{mcpTransportCallId}` | 300s（脚本内 `EXPIRE`/`SET EX`，`:20-21`） | 去重 marker string + LPUSH 等待队列 list | `routers/lambda/mcpElicitation.ts:217` |
| 7 | `agentSignal` | `agentSignal.ts:49` | `agent-signal` | `classifier_calls:v1:{userId}:{utcDay}`；`declaration_slots:v1:{scopeKey}`；`manual_triggers:v1:{userId}`；`nightly_topics:v1:{userId}:{localDate}` | 2d / 24h / 1h / 3d（`:10-13`） | 计数器 string；nightly 为 Set | `services/agentSignal/budget.ts:62`；`services/agentSignal/services/selfFeedbackIntent.ts:86,96`；`selfIteration/review/topicQuota.ts:53` |
| 8 | `agentStats` | `agentStats.ts:11` | `agentStats` | `profile:v1:{userId}:{scope}:{agentId}`（scope = workspaceId 或 `personal`） | 5min（`:9`） | JSON string（read-through） | `routers/lambda/usage.ts:33` |
| 9 | `botDeferred` | `botDeferred.ts:23` | `bot-deferred` | `replays:v1:{applicationId}:{threadId}:{messageId}` | 30min（`:13`） | string 计数器（pipeline INCR/DECR + EXPIRE） | `services/bot/deferredMessages.ts:92,168` |
| 10 | `botReply` | `botReply.ts:29` | `bot-reply` | `dingtalk_session_webhook:v1:{applicationId}:{threadId}` | `expiresAt - now - 30s`（`:11`, `:35`） | JSON string | `services/bot/platforms/dingtalk/send.ts:46,59`；`sessionWebhook.ts:68` |
| 11 | `botWake` | `botWake.ts:155` | `bot-wake` | 见 §3.10 | 24h / 3d / 2h / 30min / lock 3s（`:22-42`） | Hash / List / string / Set / 分布式锁 | `services/bot/BotMessageRouter/wakeDecision.ts:444`；`platforms/discord/patch/messageEdits.ts:72-74` |
| 12 | `channelWatch` | `channelWatch.ts:11` | `agentSteer` | `channel_watch_stopped:v1:{watchId}` | 5d（`:8`） | string flag | **无生产调用方**（仅导出） |
| 13 | `connectorOAuth` | `connectorOAuth.ts:18` | `integrations` | `connector_oauth_completion:v1:{flowId}` | 600s（`:8`） | JSON string | `services/connector/stateStore.ts:94,99` |
| 14 | `contextReplay` | `contextReplay.ts:108` | `agentRun`（scope 名 `contextReplay`） | `context_replay:v1:{userId}:{messageId}` | 3600s（`:17`） + 进程内校验缓存（10min 重校验） | JSON string | `modules/AgentRuntime/adapters/ServerMessageTransport.ts:35`；`services/contextReplay/index.ts:226` |
| 15 | `deviceSystemInfo` | `deviceSystemInfo.ts:8` | `sendPathCache` | `device_system_info:v1:{userId}:{pool}:{deviceId}` | 默认 3min（参数 `maxAgeMs`，`:12`） | JSON string（read-through） | `services/deviceGateway/index.ts:225` |
| 16 | `edgeConfig` | `edgeConfig.ts:103` | 无（internal Redis，**不是** `getRedisServiceClient`） | `edge-config:{key}`（直接拼接，`:13`） | 无（持久配置存储，`:5-8`） | 每个 item 一个 JSON string；`MGET`，CROSSSLOT 回退逐 key `GET`（`:47-58`） | `services/edgeConfig/index.ts:11` |
| 17 | `ephemeralSandbox` | `ephemeralSandbox.ts:49` | `lobechat` | `ephemeral_sandbox:v1:{userId}:{topicId}` | 30d（`:8`） | Hash：`activeAt` / `aliveAt` / `keepAliveUntil` / `recycledAt` | `services/sandbox/service.ts:84,152,170`；`routers/tools/market.ts:947` |
| 18 | `gitHubRefs` | `gitHubRefs.ts:17` | `integrations` | `github_ref_commit:v1:{owner}/{repo}:{ref}`（owner/repo 小写，`:15`） | 5min（`:5`） | JSON string（`SET NX PX` 后二次读） | `services/skill/githubRepository.ts:135,137`；`services/skill/importer.ts:294` |
| 19 | `heteroCallerTools` | `heteroCallerTools.ts:66` | `agentRun`（patient client，`:8`） | `hetero_caller_tools:v1:{operationId}`（pending hash）；`hetero_caller_tools:v1:{operationId}:settled`（settled hash） | 2h（`:11`） | Hash：field=toolCallId，value=JSON | `services/aiAgent/pipeline/heteroDispatch/index.ts:394`；`services/heterogeneousAgent/*` |
| 20 | `heteroControl` | `heteroControl.ts:188` | `agentSteer` | `hetero_control:v1:{operationId}`（List）；`hetero_control_state:v1:{operationId}`（Hash） | key 60min（`:12`）；单条消息最长等待 10min（`:15`） | List item = `<id>\t<expiresAt>\n<JSON>`；Hash field=id，value=`<status>\t<expiry>\n<report JSON>` | `services/aiAgent/steerQueue/heteroControl.ts:78,90,145,156` |
| 21 | `heteroTraceLog` | `heteroTraceLog.ts:103` | `agentTrace` | `hetero_log:v1:{operationId}` | 24h（`:20`） | List，item = zstd 压缩后 base64 的 JSON 事件批 | `services/heterogeneousAgent/HeteroTraceRecorder.ts:225`；`finalizeTrace.ts:23`；`index.ts:308` |
| 22 | `inboundWebhook` | `inboundWebhook.ts:12` | `inbound-webhook` | `deliveries:v2:{scope}:{minute}`；`members:v1:{workspaceId}`；`wake:v1:{id}`；`check:v1:{id}`；`maintenance:v1:{id}`；`sweep:v1:slot` | 120s / 5min / 10s / 30s / 60s / 60s（`:8-9`, `:38-48`） | 计数 string、JSON 缓存、claim string | `services/inboundWebhook/receiver.ts:50,81`；`manage.ts:439`；`scheduler.ts:6` |
| 23 | `linear` | `linear.ts:20` | `integrations` | `linear_oauth_state:v1:{state}` | 600s（`:9`） | JSON string；消费为 `GET` 后 `DEL`（非 Lua） | `router-hono/webhooks/handlers/linearCallback.ts:47`；`linearInstall.ts:48` |
| 24 | `managedCredentialCommand` | `managedCredentialCommand.ts:28` | `agentRun` | `managed_credential_command:v2:{sha256(ticket,deviceId,sub,workspaceId)}` | 60s（`managedDeviceTicket.ts:9`） | JSON string（`SET NX PX`；消费 `GETDEL`） | `services/managedDeviceCredential/command.ts:78,93` |
| 25 | `managedCredentialRun` | `managedCredentialCommand.ts:45` | `agentRun` | `managed_credential_run:v1:{sha256(...)}` | 60s（同上） | JSON string（`SET NX PX`；消费 `GETDEL`） | `services/managedDeviceCredential/run.ts:72,84` |
| 26 | `mcpDeviceRelay` | `mcpDeviceRelay.ts:28` | `sendPathCache` | `mcp_device_features:v1:{userId}:{pool}:{deviceId}:{clientKinds}`；`mcp_relay_target:v1:{userId}:{pool}:{connectorId}:{deviceId}` | 60s；15s（`:9`, `:16`） | JSON string（read-through） | `services/connector/exec.ts:328`；`services/deviceGateway/deviceChannels.ts:105` |
| 27 | `openapi` | `openapi.ts:92` | `openapi` | `rate_limit:v1:{identity}:{bucket}:{windowStart}`；`idempotency:v1:{userId}:{keyHash}` | rate window `windowSeconds+1`；idempotency pending 300s / completed 86400s（`:10`, `:17`） | 计数 string；idempotency JSON（pending/completed） | `packages/openapi/src/middleware/rate-limit.ts:59`；`middleware/idempotency.ts:170` |
| 28 | `ownerBinding` | `ownerBinding.ts:75` | `bot`（`RedisKeyNamespace.BOT_OWNER_BINDING`） | `owner-binding:{platform}:{applicationId}` | 15min（`:5`） | JSON state（`attempts`/`claimed`/`code`/`global`/`globalResetAt`） | `services/bot/ownerBindingStore.ts:18,41,60,74` |
| 29 | `pageCollab` | `pageCollab.ts:9` | `lobechat` | `page_projection:v1:{documentId}`；`page_room_state:v1:{documentId}` | 24h（`:7`） | string digest；base64 state vector string | `services/pageCollab/persist.ts:88,116,118`；`bodyWriter.ts:154` |
| 30 | `qqPassive` | `qqPassive.ts:159`（对象字面量实现） | `qq-passive` | `window:v1:{applicationId}:{threadId}`；`pending:v1:{applicationId}:{threadId}` | 65min；24h（`:16`, `:18`） | Hash：`at`/`eventId`/`msgId`/`seq`；pending string | `services/bot/platforms/qq/client.ts:341,464`；`passiveReply.ts:34,46` |
| 31 | `sandboxContext` | `sandboxContext.ts:24` | `lobechat` | `sandbox_context:v1:{topicId}:{threadId\|main}:{agentId}` | 24h（`:13`） | JSON string | `modules/Mecha/ContextEngineering/providers/sandboxContext.ts:319,367` |
| 32 | `skillIndex` | `skillIndex.ts:23` | `lobechat` | `skill_index:v1:{topicId}:{threadId\|main}:{agentId}` | 24h（`:12`） | JSON string | `modules/Mecha/ContextEngineering/providers/skillIndex.ts:51,64` |
| 33 | `skillTools` | `skillTools.ts:6` | `sendPathCache` | `lobehub_skill_tools:v1:{userId}:{providerId}:{identity}` | 10min（`:29`） | JSON string（仅缓存 `source==='live'` 且 tools 非空，`:27-28`） | `services/market/index.ts:463` |
| 34 | `steerQueue` | `steerQueue.ts:442` | `agentSteer` | 见 §3.3（主 key `follow_ups:v1:{userId}:{topicId}:{threadId\|main}`，另有 taken/drained/hetero_deliveries/sealed_run） | queue 24h；drain lease 5min（`:9`, `:17`） | List（条目带 header）；Set（taken ids）；Hash（drained batch）；Hash（hetero deliveries）；string（sealed） | `services/agentRuntime/AgentRuntimeService/operationControl.ts:333,357,407` 等 33 处 |
| 35 | `taskRunDelivery` | `taskRunDelivery.ts:25` | `agentRun` | `task_run_delivery:v1:{operationId}` | settling 10min；settled 3d（`:10`, `:12`） | string（`SET NX PX` / `SET PX`） | `router-hono/workflows/task/handlers/onTopicComplete.ts:110,138,142` |
| 36 | `threadStartFence` | `threadStartFence.ts:26` | `agentSteer` | `thread_start:v1:{threadId}` | 30s 租约（`:9`），重试间隔 100ms（`:10`） | string（owner），`SET NX PX` + 比较后 `DEL` Lua | `services/aiAgent/pipeline/topicStart.ts:229,251` |
| 37 | `tweets` | `tweets.ts:8` | `integrations` | `tweet:v1:{tweetId}` | 30min（`:6`） | JSON string（read-through，`null` 也缓存） | `services/linkPreview/tweet.ts:146` |
| 38 | `workspaceRescan` | `workspaceRescan.ts:7` | `sendPathCache` | `workspace_rescan_claim:v1:{userId}:{pool}:{deviceId}:{cwd}` | 45s（`:17`） | string claim（`SET NX PX`） | `services/aiAgent/pipeline/operationPrep.ts:432` |

> 表中 `pool` = `workspaceId ?? 'personal'`（如 `:190`、`mcpDeviceRelay.ts:38`、`skillTools.ts` 由调用方给 identity）。所有 key 定义集中在 `apps/server/src/modules/Redis/keys.ts`，表中模板已去掉命名空间前缀。

## 3. 重点域详细事实（spec §5.4 点名）

### 3.1 `agentRunSlots` — 用户级在途 run 并发槽位

- 文件：`apps/server/src/services/redis/agentRunSlots.ts`
- key：`agentRun:run_slots:v1:{userId}`（`RedisKeys.agentRun.runSlots`，`keys.ts:283`）
- 结构：Hash，field = holderId，value = 租约到期 Unix ms；key 的 PEXPIREAT 始终等于最新租约到期时间，因此任一租约存活期间 key 不会提前过期（`:54-57`）。
- 导出方法：
  - `acquire(userId, holderId, {limit, ttlMs}): Promise<{status:'acquired'|'full'|'unavailable'; inFlight:number}>`（`:69-94`）
  - `rebind(userId, fromHolderId, toHolderId, ttlMs)`（`:96-110`）
  - `release(userId, holderId)`（`:113-118`，`HDEL`）
  - `renew(userId, holderId, ttlMs)`（`:121-134`，仅续已存在租约）
- Lua：
  - `ACQUIRE_SCRIPT`（`:12-30`）：`HGETALL` 清理过期字段，统计其他存活租约；达到 `limit`（当 `limit=-1` 表示不限）且调用方无租约时返回 `{0, others}`；否则 `HSET` + `PEXPIREAT` 返回 `{1, others+1}`。
  - `RENEW_SCRIPT`（`:33-38`）：字段不存在返回 0，不重建。
  - `REBIND_SCRIPT`（`:41-46`）：原 holder 不存在返回 0；存在则移动到新 holder 并刷新到期时间。
- 失败语义：无 Redis 或脚本异常返回 `{status:'unavailable'}`（caller 可 fail-open）。
- **与 spec 的出入**：spec 只列 `agentRunSlots`，未说它尚未接线；当前树内除 `index.ts` 导出与测试外没有生产调用方。

### 3.2 `agentRunContext` — run 热状态（additionalContexts）

- 文件：`apps/server/src/services/redis/agentRunContext.ts`
- key：`agentRun:run_context:v1:{operationId}`（`keys.ts:275`）
- TTL：`CONTEXT_TTL_MS = 7 * 24 * 60 * 60 * 1000`（`px`，`:11`, `:41-43`）
- 结构：JSON string，内容为 `RuntimeAdditionalContextFragment[]`
- 导出方法：`get(operationId)`（`:21-34`）、`set(operationId, fragments)`（`:36-47`）
- 调用方：`services/aiAgent/runContext.ts:15,19`（读取与继承）；`packages/openapi/src/services/run.service.ts:774`（写入）。
- 失败语义：`get` 在无 Redis/解析失败时返回 `undefined`；`set` 无 Redis 或异常返回 `false`。

### 3.3 `steerQueue` — 运行中插话队列（含 Lua 状态机）

- 文件：`apps/server/src/services/redis/steerQueue.ts`（779 行）
- key（`keys.ts:307-367`，全部在 `agentSteer` namespace）：
  - `follow_ups:v1:{userId}:{topicId}:{threadId|main}` — List（队列）
  - `follow_ups_taken:v1:{userId}:{topicId}:{threadId|main}` — Set（已投递过的 entry id）
  - `follow_ups_drained:v1:{userId}:{topicId}:{threadId|main}` — Hash（`drainId` → 批次串）
  - `hetero_deliveries:v1:{operationId}` — Hash（`messageId` → JSON）
  - `sealed_run:v1:{operationId}` — string marker
- 常量：`QUEUE_TTL_SECONDS = 24h`（`:9`）、`PROCESSING_LEASE_MS = 5min`（`:17`）、`STEER_QUEUE_MAX_ENTRIES = 20`（`:23`）。
- 条目编码（`:84-88`）：`<entry id>\t<joinOnly ? '=' : ''><operationId 或 '*' >\n<entry JSON>`；drained 批次为 `<lease expiry ms>` + 0x1E 分隔的条目串。
- Lua 脚本（均随 `LUA_HELPERS` 内联，`:91-167`）：
  - `APPEND_SCRIPT`（`:168-180`）：按 entry id 幂等；`taken` 集合存在返回 -2；队列已有返回当前长度；`#items + inFlight(drained) >= max` 返回 -1；否则 `RPUSH` + `EXPIRE`。
  - `LIST_SCRIPT`（`:182`）、`SNAPSHOT_SCRIPT`（`:192-210`，先回收过期 drained 批次）、`ENTRY_STATE_SCRIPT`（`:212-240`，可带 `remove`）、`LENGTH_SCRIPT`（`:242-267`）、`PEEK_SCRIPT`（`:269-289`）、`REMOVE_SCRIPT`（`:291-296`）。
  - `DRAIN_SCRIPT`（`:313-360`）：按 operationId/已结束 run/unbound/join-only 规则把条目移入 drained 批次；同 `drainId` 重试返回同一批；记录 taken ids；重写队列保留原 TTL。
  - `SETTLE_SCRIPT`（`:362-384`）：返回指定 id 到队首，或整批确认；删除空批次。
  - `RENEW_SCRIPT`（`:386-394`）：续 drained 批次 lease。
- 导出方法：`append`（`:455`）、`drain`（`:503`）、`settle`（`:539`）、`renew`（`:561`）、`putHeteroDelivery`（`:580`）、`listHeteroDeliveries`（`:590`）、`removeHeteroDelivery`（`:601`）、`boundOperations`（`:615`）、`seal`（`:644`）、`unseal`（`:654`）、`isSealed`（`:665`）、`length`（`:673`）、`peek`（`:693`）、`list`（`:710`）、`snapshot`（`:725`）、`entryState`（`:747`）、`remove`（`:773`）。
- 失败语义：写操作无 Redis 抛 `SteerQueueUnavailableError`；append 命令失败后回滚也失败时抛 `SteerQueueWriteUnknownError`（`:52-74`）。
- 主要调用方：`services/agentRuntime/AgentRuntimeService/operationControl.ts:333,357,407`、`graphSteerReopen.ts:35` 等 33 处。

### 3.4 `agentToolResults` — MCP 工具结果回调队列

- 文件：`apps/server/src/services/redis/agentToolResults.ts`
- **不在 `RedisKeys` / `getRedisServiceClient` 体系**：使用 `getAgentRuntimeRedisClient()`（`:7`, `:13`），key 是在此文件硬编码的：
  - `tool_result:mcp-delivered:{mcpInvocationKey(scope)}` — 去重 marker
  - `tool_result:{mcpTransportCallId(scope)}` — LPUSH 结果队列
- TTL：300s（脚本内 `EXPIRE 300` 与 `SET ... EX 300`，`:18-22`）
- Lua（`:16-28`）：若 marker 已存在返回 0；否则 `LPUSH` 结果、`EXPIRE 300`、`SET marker 1 EX 300`、返回 1。
- 导出方法：`publishMcpResult(scope: McpInvocationIdentity, result: ToolResultPayload)`（`:12-29`）；无 Redis 或 `result.toolCallId !== scope.toolCallId` 时抛错（`:14-15`）。
- 调用方：`routers/lambda/mcpElicitation.ts:217`。
- 注意：spec 说 `agentToolResults` 是“工具回调队列 LPUSH/BLPOP”；本域只做 `LPUSH` 与首投递去重，`BLPOP` 在 `modules/AgentRuntime/ToolResultWaiter` 侧，盘点范围内未改动。

### 3.5 `threadStartFence` — 线程启动互斥栅栏

- 文件：`apps/server/src/services/redis/threadStartFence.ts`
- key：`agentSteer:thread_start:v1:{threadId}`（`keys.ts:341`）
- TTL：`FENCE_TTL_MS = 30s`（`:9`）；轮询间隔 100ms（`:10`）
- 结构：string，值为 owner
- 导出方法：`acquire(threadId, owner, waitMs): 'held'|'busy'|'unavailable'`（`:33-52`，`SET NX PX`）；`release(threadId, owner)`（`:55-62`，Lua 比较 owner 后 `DEL`，`:13-16`）
- 调用方：`services/aiAgent/pipeline/topicStart.ts:229,251`。

### 3.6 `deviceSystemInfo`

- 文件：`apps/server/src/services/redis/deviceSystemInfo.ts`
- key：`sendPathCache:device_system_info:v1:{userId}:{pool}:{deviceId}`（`keys.ts:469`）
- TTL：默认 3 分钟（`maxAgeMs = 3 * 60 * 1000`，`:12`）
- 结构：JSON string（read-through cache）
- 导出方法：`remember(scope, fetch, maxAgeMs?)`（`:9-24`）
- 调用方：`services/deviceGateway/index.ts:225`。

### 3.7 `mcpDeviceRelay`

- 文件：`apps/server/src/services/redis/mcpDeviceRelay.ts`
- key：
  - `sendPathCache:mcp_device_features:v1:{userId}:{pool}:{deviceId}:{clientKinds}`（`keys.ts:475`，`clientKinds` 排序后逗号连接，`:40`）
  - `sendPathCache:mcp_relay_target:v1:{userId}:{pool}:{connectorId}:{deviceId}`（`keys.ts:485`）
- TTL：features 60s（`:9`）；target 15s（`:16`）
- 结构：JSON string（read-through）
- 导出方法：`rememberFeatures(scope, fetch)`（`:30-45`）、`rememberTarget(scope, fetch)`（`:48-63`）
- 调用方：`services/connector/exec.ts:328`；`services/deviceGateway/deviceChannels.ts:105`。

### 3.8 `ephemeralSandbox`

- 文件：`apps/server/src/services/redis/ephemeralSandbox.ts`
- key：`lobechat:ephemeral_sandbox:v1:{userId}:{topicId}`（`keys.ts:456`）
- TTL：30 天（`:8`）
- 结构：Hash，字段 `activeAt` / `aliveAt` / `keepAliveUntil` / `recycledAt`（值为 Unix ms，`:10`）
- 导出方法：`read(userId, topicId)`（`:55-72`）、`recordAgentActivity(userId, topicId, {keepAliveUntil?})`（`:79-90`）、`recordAlive(userId, topicId)`（`:93`）、`recordRecycled(userId, topicId)`（`:96-97`）
- 写入方式：pipeline `HSET` + `EXPIRE 30d`（`:36-47`）
- 调用方：`services/sandbox/service.ts:84,152,170`；`routers/tools/market.ts:947`。

### 3.9 `managedCredentialRun`（及 `managedCredentialCommand`）

- 文件：`apps/server/src/services/redis/managedCredentialCommand.ts` + 工厂 `managedDeviceTicket.ts`
- key：
  - `agentRun:managed_credential_command:v2:{digest}`（`keys.ts:265`）
  - `agentRun:managed_credential_run:v1:{digest}`（`keys.ts:266`）
  - `digest = sha256(JSON.stringify([ticket, deviceId, sub, workspaceId]))`（`managedDeviceTicket.ts:35-40`，`sub = workspaceId ?? userId`）
- TTL：60s（`:9`）
- 结构：JSON `{expiresAt, grant}`，`schema` 为 `strictObject`，拒绝夹带额外字段/明文凭据（`:28-31`, `managedCredentialCommand.ts:12-26`）
- 原子操作：`issue` 使用 `SET NX PX 60000`（`managedDeviceTicket.ts:53`）；`consume` 使用 **`GETDEL`** 一次消费（`:62`），随后校验 ticket 格式、过期时间、deviceId/workspaceId/sub 匹配（`:57-73`）。
- 导出方法：两域各自暴露 `issue(input)` 与 `consume(ticket, principal)`（`managedCredentialCommand.ts:28,45`）。
- 调用方：`services/managedDeviceCredential/command.ts:78,93`；`services/managedDeviceCredential/run.ts:72,84`。

### 3.10 `heteroControl`

- 文件：`apps/server/src/services/redis/heteroControl.ts`
- key：
  - `agentSteer:hetero_control:v1:{operationId}` — List 队列
  - `agentSteer:hetero_control_state:v1:{operationId}` — Hash 状态
- TTL：key 60min（`:12`）；`HETERO_CONTROL_MAX_TTL_MS = 10min`（`:15`，单条消息等待上限）
- 结构：队列元素 `<id>\t<expiresAt>\n<message JSON>`；状态值 `<status>\t<expiry>\n<report JSON>`；状态机 `pending → claimed → ok|unsupported|error / expired`（`:36-43`, `:56-63`）
- Lua：
  - `ENQUEUE_SCRIPT`（`:77-82`）：`HSET state pending` + `RPUSH` + 双 `EXPIRE`
  - `CLAIM_SCRIPT`（`:92-110`）：循环 `LPOP`，过期消息置 `expired`，否则置 `claimed` 并返回；消息弹出即 claim，投递 at-most-once
  - `READ_SCRIPT`（`:121-130`）：读状态；pending 且过期则懒结算为 `expired`
  - `REPORT_SCRIPT`（`:138-146`）：仅 `claimed` 状态可写入报告；其余返回原状态
- 导出方法：`enqueue(operationId, message, expiresAt)`（`:195-216`）、`claim(operationId)`（`:221-241`）、`report(operationId, id, report)`（`:247-267`）、`read(operationId, id)`（`:271-278`）
- 调用方：`services/aiAgent/steerQueue/heteroControl.ts:78,90,145,156`。

### 3.11 `botWake`

- 文件：`apps/server/src/services/redis/botWake.ts`
- key（均 `bot-wake` namespace，`keys.ts:191-234`）：
  - `channel:v1:{key}` — Hash（`ownerLastSpokeAt`、`botLastSpokeAt`、`followupUntil`、`followupAuthorId`、`standDownUntil`、`silentWakes`），TTL 24h
  - `conversation_log:v1:{key}` — List（最近消息行），TTL 3d（`:32`）
  - `initiation:v1:{applicationId}:{messageId}` — string，TTL 30min（`:26`）
  - `edit_wake:v1:{applicationId}:{messageId}` — string（`SET NX`），TTL 30min（`:29`, `:280-281`）
  - `classifier_calls:v1:{applicationId}:{utcHour}` — 计数 string，TTL 2h（`:24`）
  - `scheduler:v1:{key}` — JSON string，TTL 24h（`:23`）
  - `scheduler_lock:v1:{key}` — string 互斥锁，`SET NX PX 3000`，重试 25 次 / 30ms（`:41-43`, `:450`）
- Lua：`BOT_SPOKE_SCRIPT`（`:109-119`）、`SILENT_WAKE_SCRIPT`（`:121-130`）、`RELEASE_LOCK_SCRIPT`（`:132-138`）、`REMEMBER_MESSAGES_SCRIPT`（`:141-149`，按来源合并后保留最新 N 条并刷新 TTL）、`READ_MESSAGES_SCRIPT`（`:151-153`）。
- 导出方法：`rememberMessages`（`:161`）、`readRecentMessages`（`:191`）、`rememberInitiation`（`:221`）、`readInitiation`（`:235`）、`markEditWakeEngaged`（`:251`）、`claimEditWake`（`:275`）、`countClassifierCall`（`:297`）、`readChannel`（`:316`）、`recordWakeAuthor`（`:335`）、`recordStandDown`（`:355`）、`recordOwnerSpoke`（`:371`）、`recordBotSpoke`（`:393`）、`recordSilentWake`（`:412`）、`mutateScheduler<TState,TResult>(key, mutate)`（`:436-475`，锁内读改写）。
- 调用方：`services/bot/BotMessageRouter/wakeDecision.ts:444`；`platforms/discord/patch/messageEdits.ts:72-74` 等 10 处。

### 3.12 `botDeferred`

- 文件：`apps/server/src/services/redis/botDeferred.ts`
- key：`bot-deferred:replays:v1:{applicationId}:{threadId}:{messageId}`（`keys.ts:175`）
- TTL：30min（`:13`）
- 结构：string 计数器
- 导出方法：`replayCounts(applicationId, threadId, messageIds): Promise<number[]|undefined>`（`:25-42`，MGET）；`countReplays(...)`（`:45`，INCR）；`refundReplays(...)`（`:50`，DECR）（pipeline 批量，`:65-71`）
- 调用方：`services/bot/deferredMessages.ts:92,168`。

### 3.13 `pageCollab`

- 文件：`apps/server/src/services/redis/pageCollab.ts`
- key：`lobechat:page_projection:v1:{documentId}`（digest string）；`lobechat:page_room_state:v1:{documentId}`（Yjs state vector base64 string）（`keys.ts:446,451`）
- TTL：24h（`:7`）
- 导出方法：`lastProjectedBody(documentId)`（`:15`）、`rememberProjectedBody(documentId, digest)`（`:25`）、`lastPersistedRoomState(documentId)`（`:39`，返回 `Uint8Array|null|undefined`）、`rememberPersistedRoomState(documentId, stateVector)`（`:50`）
- 调用方：`services/pageCollab/persist.ts:88,116,118`；`bodyWriter.ts:154`。
- 说明：这是**协作房间投影**的持久化辅助（digest / Yjs state vector），不是房间路由表；spec §5.4 称其为“协同房间路由”，与代码事实有出入——本域不保存 room 路由，只保存投影摘要与状态向量。

### 3.14 `connectorOAuth`

- 文件：`apps/server/src/services/redis/connectorOAuth.ts`
- key：`integrations:connector_oauth_completion:v1:{flowId}`（`keys.ts:402`）
- TTL：600s（`:8`）
- 结构：JSON `{connectorId, linkId, lobeUserId, outcome, workspaceId?}`（`:10-16`）
- 导出方法：`saveCompletion(flowId, completion)`（`:25-35`）、`readCompletion(flowId)`（`:38-49`）
- 调用方：`services/connector/stateStore.ts:94,99`。
- 说明：本域保存的是 OAuth 流程**结果**（callback 后供发起窗口读取），不是 OAuth State 本身；OAuth State 由 connector 自身状态存储管理与 `linear` 域各自实现。

### 3.15 `inboundWebhook`

- 文件：`apps/server/src/services/redis/inboundWebhook.ts`
- key（`keys.ts:131-140`）：
  - `deliveries:v2:{scope}:{minute}` — 投递计数，TTL `60*2 = 120s`（`:8`, `:26`）
  - `members:v1:{workspaceId}` — 活跃成员数缓存，TTL 5min（`:9`）
  - `wake:v1:{id}` — 10s claim；`check:v1:{id}` — 30s；`maintenance:v1:{id}` — 60s；`sweep:v1:slot` — 60s（`:38-48`）
- 导出方法：`countDelivery(scope)`（`:19-28`，先 `SET 0 EX 120 NX` 再 `INCR`）、`workspaceMemberCount(workspaceId, read)`（`:33-37`）、`claimWakeWindow(id)`、`claimCheck(id)`、`claimMaintenance(id)`、`claimSweep()`（均为 `claimRedisOnce`）
- 调用方：`services/inboundWebhook/receiver.ts:50,81`；`manage.ts:439`；`scheduler.ts:6`。
- 说明：这是**限流/租约**域；webhook 本身的 HMAC 校验与去重幂等键在 `inboundWebhook/receiver.ts` + DB 唯一约束，不在本 Redis 域内（见认证盘点文档）。

## 4. 与 spec 描述的其他出入与风险点

1. **域数量**：spec §5.4 写 37；`redisService` 导出 38 个键 / 37 个模块文件（`managedCredentialCommand.ts` 同时导出 command 与 run）。建议 Layer 1 的域清单写成 38 个导出域（或注明 command/run 同模块）。
2. **未接线的导出**：`agentRunSlots`、`channelWatch` 在当前基线只有导出与测试，没有生产调用方。若 Go 侧按“调用即需要”排序，这两个可后置，但仍应保留接口契约。
3. **不走统一前缀/keys.ts 的域**：`agentToolResults`（AgentRuntime Redis 客户端 + 硬编码 `tool_result:*` key）与 `edgeConfig`（`INTERNAL_REDIS_URL` + 直接 `edge-config:*` key）不受 `getRedisServiceClient` 的 scope 前缀、熔断和 1s 超时约束。迁移时不能把二者简单套进 `internal/platform/redis` 的统一 namespace。
4. **`contextReplay` 的 namespace 复用**：scope 名是 `contextReplay`，但实际 namespace 映射到 `agentRun`（`keys.ts:545`），实际 key 前缀是 `agentRun:context_replay:v1:...`。
5. **spec 重点域语义校正**：
   - `pageCollab` 不是房间路由，而是页面投影摘要 + Yjs state vector 缓存（§3.13）。
   - `inboundWebhook` 域只做投递限流与租约，不做去重幂等键（去重由 `signals(source, external_id)` 唯一约束兜底，`receiver.ts:91-111`）。
   - `connectorOAuth` 保存的是流程完成结果，不是 OAuth state（§3.14）。
   - `agentToolResults` 只有 LPUSH 与首投递去重，BLPOP 在 runtime waiter 侧。
6. **非原子读改**：`linear.consumeOAuthState` 是 `GET` 后 `DEL`（`linear.ts:42-45`），并发回调存在双花窗口；其余一次性消费（`managedDeviceTicket` 用 `GETDEL`，`qqPassive` 用 Lua）是原子的。迁移时需决定是否保持原语义或修正（属功能改动，需另外授权）。
7. **`gitHubRefs.remember`** 对未命中使用 `SET NX PX`（`gitHubRefs.ts:35-38`），并发时后写者读回先写值；`agentAvailability.readMany` 用 `MGET` 而非 pipeline。
8. **`botWake` 的 conversation_log 是跨 bot 共享的**（key 不含 applicationId，`keys.ts:218-223`），与 `channel`/`initiation` 的按 applicationId 隔离不同。
9. **全局 Redis 前缀**：`getRedisServiceClient` 会把 `REDIS_PREFIX` 与 scope namespace 用 `:` 组合（`client.ts:92-95`），Go 侧必须复现这一拼接，否则存量 key 不命中。

## 5. 复核命令（只读）

```bash
# 导出域计数与源文件数
node -e "const s=require('fs').readFileSync('apps/server/src/services/redis/index.ts','utf8'); \
const m=[...s.matchAll(/import \{ ([^}]+) \} from '\.\/([^']+)';/g)]; \
const map={}; for (const x of m) for (const n of x[1].split(',').map(t=>t.trim())) map[n]=x[2]; \
const names=s.match(/export const redisService = \{([\s\S]*?)\};/)[1].split(',').map(x=>x.trim()).filter(Boolean); \
console.log('exports', names.length, 'distinct files', new Set(names.map(n=>map[n])).size);"

# 关键域调用方
grep -rn "redisService\.agentRunSlots" apps packages src --include=*.ts
grep -rn "redisService\.channelWatch" apps packages src --include=*.ts
grep -rn "redisService\." apps/server/src packages --include=*.ts | grep -v "services/redis/" | wc -l
```

实测输出：`exports 38 distinct files 37`；`agentRunSlots` / `channelWatch` 无生产引用；`redisService.` 生产引用 414 行（grep 原始计数，含注释与测试）。
