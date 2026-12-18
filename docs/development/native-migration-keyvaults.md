# KeyVaults 字节级兼容语义分析与契约规格

> **冻结基线**：LobeHub `v2.3.9`（Git Commit `5270b46b30a5f292569709f82eb5d4a1cdc14bda`）
> **权威参考源码**：
> - `apps/server/src/modules/KeyVaultsEncrypt/index.ts`（L1–L171）
> - `apps/server/src/modules/KeyVaultsEncrypt/index.test.ts`（L1–L151）
> - `packages/app-config/src/db.ts`（L4–L54）
> **确定性测试向量**：`docs/development/native-migration-assets/keyvaults-vectors.json`（32 条向量）
> **复现与校验脚本**：`scripts/native-crypto/verify-keyvaults-vectors.mjs`（零外部依赖，直接加载基线源码并同步以 `node:crypto` 交叉校验）
> **目标消费方**：Layer 1 Go 原生实现 `internal/platform/crypto/keyvaults.go`（对应迁移规格书 `docs/development/native-backend-migration-spec.md` §5.2）

本文档只描述冻结基线 Node 端的真实行为语义与 Go 端待实现的契约约束，不包含 Go 实现代码。

---

## 1. 密钥来源、环境变量解析与长度校验

### 1.1 环境变量读取链路

- `packages/app-config/src/db.ts:L4-L52` 定义 `getServerDBConfig()`，在每次调用时实时从 `process.env.KEY_VAULTS_SECRET`（L17、L47）和 `process.env.KEY_VAULTS_FALLBACK_SECRET`（L16、L46）读取可选字符串（`z.string().optional()`）。
- `apps/server/src/modules/KeyVaultsEncrypt/index.ts:L1` 导入 `getServerDBConfig`，并在 `getKeyVaultsSecrets()`（`index.ts:L24-L34`）中每次动态调用该函数（而非读取模块加载期冻结的 `serverDBEnv`，使运行时/测试期修改环境变量生效）。

### 1.2 Trim 判定、空值屏蔽与去重规则

`getKeyVaultsSecrets()`（`apps/server/src/modules/KeyVaultsEncrypt/index.ts:L24-L34`）的精确语义如下：

1. **active 密钥判空（`index.ts:L26`）**：
   - 使用 `KEY_VAULTS_SECRET?.trim()` 判断是否为非空非纯空白字符串；若为 `undefined`、`""` 或纯空白（如 `"   \t\n  "`），则 `active` 归为 `undefined`。
   - **关键细节**：`.trim()` **仅用于真值判定**，当判空通过后返回的是**未经过 `.trim()` 的原始字符串** `KEY_VAULTS_SECRET`。
2. **fallback 密钥依赖 active（`index.ts:L27-L28`）**：
   - 仅当 `active` 为真 **且** `KEY_VAULTS_FALLBACK_SECRET?.trim()` 为真时，才返回未截断的 `KEY_VAULTS_FALLBACK_SECRET`；否则 `fallback` 为 `undefined`。
   - 这意味着当 `KEY_VAULTS_SECRET` 缺失或纯空白时，即使配置了合法的 `KEY_VAULTS_FALLBACK_SECRET`，fallback 也会被完全禁用（对应测试 `index.test.ts:L65-L79`）。
3. **重复密钥去重（`index.ts:L32`）**：
   - 若 `fallback === active`（精确字符串相等），则将 `fallback` 置为 `undefined`，避免重复导入密钥与二次无效解密。

### 1.3 Base64 解码与 16/24/32 字节长度校验

`importAesKey(secret, envName)`（`apps/server/src/modules/KeyVaultsEncrypt/index.ts:L9-L22`）负责将环境变量字符串转为 AES-GCM 密钥：

1. **Base64 解码（`index.ts:L10`）**：
   - 执行 `Buffer.from(secret, 'base64')` 将环境变量解码为原始字节 `rawKey`。
   - Node.js 的 `Buffer.from(..., 'base64')` 具有宽容性：会忽略字符串中的 ASCII 空白字符与非法 Base64 字符，并容忍省略尾部 `=` 填充或 URL-safe 字符；若字符串全部为非 Base64 字符则解码为 0 字节。因此包裹在首尾空白中的有效 Base64 密钥仍能解码为原 16/24/32 字节并正常加解密。
2. **密钥长度白名单（`index.ts:L12-L19`）**：
   - 严格检查 `rawKey.length` 必须属于 `[16, 24, 32]`，分别对应 **AES-128-GCM（128 bit）**、**AES-192-GCM（192 bit）** 与 **AES-256-GCM（256 bit）**（生产环境推荐通过 `openssl rand -base64 32` 生成 32 字节 AES-256-GCM 密钥）。
   - 任何其他字节长度（如 0、5、15、17、23、25、31、33 字节）均抛出 `Error`，错误信息包含对应环境变量名（`KEY_VAULTS_SECRET` 或 `KEY_VAULTS_FALLBACK_SECRET`）与实际解码字节数 `got ${rawKey.length} bytes`（对应测试 `index.test.ts:L57-L63`、`L100-L106`）。
3. **Web Crypto 导入（`index.ts:L21`）**：
   - 使用 `crypto.subtle.importKey('raw', rawKey, { name: 'AES-GCM' }, false, ['encrypt', 'decrypt'])` 生成不可导出（`extractable: false`）的 `CryptoKey`。

### 1.4 初始化与急切校验（Eager Validation）

`KeyVaultsGateKeeper.initWithEnvKey()`（`apps/server/src/modules/KeyVaultsEncrypt/index.ts:L54-L68`）：

- 若 `active` 为 `undefined`（未设置、空字符串或纯空白），立即抛出缺失错误：`` `KEY_VAULTS_SECRET` is not set, please set it in your environment variables...``（`index.ts:L56-L60`，测试 `index.test.ts:L89-L98`）。
- 依次导入 `activeAesKey`（`index.ts:L62`）与可选 `fallbackAesKey`（`index.ts:L63-L65`）。
- **急切校验**：若配置了非空且不等于 `active` 的 `KEY_VAULTS_FALLBACK_SECRET`，但 Base64 解码长度不在 `{16, 24, 32}` 内，初始化阶段即刻失败并抛出错误，不会延迟到解密阶段才报错（测试 `index.test.ts:L57-L63`）。
- **跨密钥长度轮换**：`activeAesKey` 与 `fallbackAesKey` 各自独立调用 `importAesKey`，因此允许在不同合法长度之间无停机轮换（例如 16 字节 fallback 轮换至 32 字节 active）。

---

## 2. 加密流程与密文线格式

`KeyVaultsGateKeeper.encrypt(keyVault: string): Promise<string>`（`apps/server/src/modules/KeyVaultsEncrypt/index.ts:L73-L91`）：

1. **密钥选择（`index.ts:L82`）**：
   - 加密**永远且仅使用** `this.activeAesKey`，即使同时配置了 `fallbackAesKey` 也绝不会用 fallback 加密（测试 `index.test.ts:L50-L54`）。
2. **IV / Nonce 生成（`index.ts:L74`）**：
   - 通过 `crypto.getRandomValues(new Uint8Array(12))` 生成 **12 字节（96 bit）** 密码学随机 IV。
3. **明文编码（`index.ts:L75`）**：
   - 使用 `new TextEncoder().encode(keyVault)` 编码为标准 UTF-8 字节流。空字符串 `""` 编码为 0 字节数组。
4. **AES-GCM 加密参数（`index.ts:L77-L84`）**：
   - 算法：`AES-GCM`（依据密钥长度自动对应 AES-128-GCM / AES-192-GCM / AES-256-GCM）。
   - `tagLength`：未显式指定，Web Crypto 规范默认 **128 bit（16 字节）**。
   - `additionalData`（AAD）：未指定（空 AAD）。
5. **输出拆解与拼接（`index.ts:L86-L90`）**：
   - Web Crypto `crypto.subtle.encrypt` 返回的缓冲区布局为 `ciphertext || authTag`（与 Go 标准库 `cipher.AEAD.Seal` 输出布局一致）。
   - `authTag = buffer.slice(-16)`（`index.ts:L87`）：取末尾 16 字节作为认证标签。
   - `encrypted = buffer.slice(0, -16)`（`index.ts:L88`）：取前缀剩余字节作为纯密文（空明文时为 0 字节）。
   - 输出格式（`index.ts:L90`）：三段小写十六进制字符串以英文冒号 `:` 连接：

     ```text
     <ivHex>:<authTagHex>:<ciphertextHex>
     ```

   - 各段长度恒定关系：
     - `ivHex`：24 个小写 hex 字符（12 字节）；
     - `authTagHex`：32 个小写 hex 字符（16 字节）；
     - `ciphertextHex`：`2 * utf8ByteLength(plaintext)` 个小写 hex 字符（空明文时为 `""`，完整密文以 `:` 结尾，形如 `<24-hex>:<32-hex>:`）。

---

## 3. 解密流程、格式错误与认证失败边界

解密由对外入口 `decrypt()`（`apps/server/src/modules/KeyVaultsEncrypt/index.ts:L119-L148`）与内部方法 `decryptWithKey()`（`index.ts:L93-L116`）协作完成。

### 3.1 结构校验与异常抛出的精确边界

1. **三段冒号前置检查（`index.ts:L120-L122`，以及 `index.ts:L94-L97`）**：
   - `decrypt()` 在进入 `try` 块**之前**先执行 `if (encryptedData.split(':').length !== 3) throw new Error('Invalid encrypted data format')`。
   - **语义结论**：当且仅当输入按 `:` 分割后段数不等于 3（如 `""`、`"invalid-format"`、2 段 `"aa:bb"`、4 段 `"a:b:c:d"`）时，`decrypt()` **抛出错误** `Error('Invalid encrypted data format')`（测试 `index.test.ts:L108-L112`）。
2. **三段输入的解码与重组（`index.ts:L99-L104`）**：
   - 分别用 `Buffer.from(parts[0], 'hex')`、`Buffer.from(parts[1], 'hex')`、`Buffer.from(parts[2], 'hex')` 解码为 `iv`、`authTag`、`encrypted`。
   - 通过 `Buffer.concat([encrypted, authTag])`（`index.ts:L104`）重新拼接为 **`ciphertext || authTag`** 顺序，以匹配 Web Crypto `crypto.subtle.decrypt`（与 Go `cipher.AEAD.Open` 所需输入顺序一致）。
3. **认证解密与 UTF-8 还原（`index.ts:L106-L115`）**：
   - 调用 `crypto.subtle.decrypt({ iv, name: 'AES-GCM' }, aesKey, combined)`（默认 128-bit / 16 字节 AuthTag，无 AAD）。
   - 认证通过后使用 `new TextDecoder().decode(decryptedBuffer)` 还原 UTF-8 字符串。
4. **认证失败与三段非法数据的吞错语义（`index.ts:L124-L147`）**：
   - 凡是通过了 `split(':').length === 3` 的输入，后续所有失败——包括非 hex 字符（如 `"invalid:encrypted:data"`）、空段 `"::"`、截断的 IV 或 15 字节截断 AuthTag、篡改的 AuthTag/密文/IV、或密钥不匹配——均在 `try/catch` 内被捕获。
   - **不会抛出异常**，而是统一返回：
     - `plaintext`: `""`
     - `wasAuthentic`: `false`
   - 对应测试：`index.test.ts:L81-L87`（`"invalid:encrypted:data"` 返回 `{ plaintext: '', wasAuthentic: false }`）。

---

## 4. Fallback 解密顺序与 `wasAuthentic` 语义

`decrypt()`（`apps/server/src/modules/KeyVaultsEncrypt/index.ts:L124-L147`）严格按如下状态机执行：

| 步骤 | 尝试密钥 | 成功结果 | 失败动作 | 源码行号 |
| :--- | :--- | :--- | :--- | :--- |
| 1 | `this.activeAesKey` | 立即返回 `{ plaintext, wasAuthentic: true }`（不再尝试 fallback） | 进入 `catch` 分支 | `index.ts:L124-L130` |
| 2 | `this.fallbackAesKey`（仅当已配置时） | 返回 `{ plaintext, wasAuthentic: true }` | 吞掉异常，进入步骤 3 | `index.ts:L131-L141` |
| 3 | 无可用密钥 / 均失败 | — | 返回 `{ plaintext: '', wasAuthentic: false }` | `index.ts:L143-L146` |

**`wasAuthentic` 关键契约**：
- `wasAuthentic: true` 表示密文通过了 `active` **或** `fallback` 任一密钥的 AES-GCM 完整认证，返回值本身不区分具体命中了哪把密钥。
- `wasAuthentic: false` 恒伴随 `plaintext === ""`；调用方**必须**依据 `wasAuthentic` 判断是否认证成功（而非判断 `plaintext !== ""`，因为合法加密的空字符串 `""` 解密后会返回 `{ plaintext: '', wasAuthentic: true }`）。

---

## 5. 辅助入口语义

### 5.1 `KeyVaultsGateKeeper.getUserKeyVaults(encryptedKeyVaults, userId?)`

定义位置：`apps/server/src/modules/KeyVaultsEncrypt/index.ts:L150-L170`（测试 `index.test.ts:L114-L150`）：

1. **空输入短路（`index.ts:L154`）**：若 `!encryptedKeyVaults`（即 `null` 或 `""`），直接返回 `{}`，**不会调用 `initWithEnvKey()`**（因此未设置 `KEY_VAULTS_SECRET` 时也不会报错）。
2. **初始化与解密（`index.ts:L158-L159`）**：调用 `initWithEnvKey()` 后执行 `gateKeeper.decrypt(encryptedKeyVaults)`。注意：若密文不含恰好两个冒号导致 `decrypt` 抛出 `Invalid encrypted data format`，该异常会直接向外传播（方法内未包 `try/catch`）。
3. **JSON 解析（`index.ts:L161-L167`）**：
   - 当 `wasAuthentic === true` 且 `!!plaintext`（非空字符串）时，执行 `JSON.parse(plaintext)`；若解析抛异常，则 `console.error(\`Failed to parse keyVaults, userId: ${userId}. Error:\`, e)` 并返回 `{}`。
   - 当 `wasAuthentic === false` 或 `plaintext === ""` 时，静默返回 `{}`（不打错误日志）。

### 5.2 `isKeyVaultsSecretBearerToken(authorization: string | null)`

定义位置：`apps/server/src/modules/KeyVaultsEncrypt/index.ts:L36-L43`（测试 `index.test.ts:L65-L79`）：

- 通过 `getKeyVaultsSecrets()` 读取 `{ active, fallback }`。
- 若 `!active`，直接返回 `false`（即使传入了 `Bearer ${fallback}` 亦拒绝）。
- 否则检查 `authorization` 是否与 `Bearer ${active}` 或 `Bearer ${fallback}`（存在时）完全匹配（注意使用未 `.trim()` 的原始密钥字符串）。
- 注：Node 现行实现使用 `===` 直接比较；Go 侧实现该 Bearer 校验时建议保持等价的匹配语义并采用常量时间比较（`subtle.ConstantTimeCompare`）以消除时序侧信道。

---

## 6. 全仓 `KEY_VAULTS_SECRET` / `KeyVaultsGateKeeper` 调用面盘点

对冻结基线 `5270b46b30a` 全量检索结果分为两类，供 Layer 1 与后续域迁移对齐：

### 6.1 使用 `KeyVaultsGateKeeper`（AES-GCM 静态加密/解密）的业务域

| 类别 | 代表文件与源码行号 | 加密对象 |
| :--- | :--- | :--- |
| 用户与 AI Provider 密钥 | `apps/server/src/routers/lambda/user/settings.ts:L210`、`profile.ts:L114,L179`、`aiProvider.ts:L42,L104,L200,L220,L260,L349`、`aiModel.ts:L84`、`apps/server/src/modules/ModelRuntime/index.ts:L605,L613`、`apps/server/src/services/user/index.ts:L55`、`packages/openapi/src/services/provider.service.ts:L37`、`provider-ops.service.ts:L159`、`chat.service.ts:L200` | `user_settings.key_vaults`、`ai_providers.key_vaults` |
| 异步 tRPC 上下文令牌 | `packages/trpc/src/async/context.ts:L52,L55`、`apps/server/src/routers/async/caller.ts:L16` | `LOBE_CHAT_AUTH_HEADER` 载荷（`{ userId }`） |
| API Key / OIDC / OAuth Device Flow | `packages/database/src/models/apiKey.ts:L60`、`oidcClient.ts:L74`、`src/libs/oidc-provider/adapter.ts:L60,L68`、`apps/server/src/routers/lambda/oauthDeviceFlow.ts:L19,L52`、`services/oauthDeviceFlow/refresh.ts:L77,L91` | API Key 加密值、OIDC Client Secret、Device Flow 凭据 |
| Bot / Messenger / Gateway 凭据 | `apps/server/src/services/bot/BotMessageRouter/index.ts:L275`、`commands.ts:L198,L393`、`BotCallbackService.ts:L455`、`platforms/wecom/client.ts:L334`、`services/gateway/index.ts:L126,L193,L240,L290,L343`、`GatewayManager.ts:L132,L217`、`services/messenger/installations/{slack,wechat}.ts`、`packages/app-config/src/messenger.ts:L155` | `agent_bot_providers.credentials`、`system_bot_providers.credentials`、`messenger_installations` |
| Connector / Webhook / SCM / Linear / Agent 账户与配额 | `apps/server/src/routeHandlers/oauth/connector/callback/route.ts:L174`、`routers/lambda/connector/procedures.ts:L16`、`linear.ts:L94`、`agentAccount.ts:L38`、`agentEval/procedures.ts:L34,L53`、`router-hono/webhooks/handlers/{linearCallback,githubSetup}.ts`、`services/inboundWebhook/{lifecycle,manage,receiver,sweep,waker}.ts`、`services/widget/credentials.ts:L268`、`packages/database/src/models/agentQuota.ts:L70` | Connector OAuth Token、Inbound Webhook Secret、SCM/Linear/Widget/AgentAccount/AgentQuota 凭据 |
| Memory / Onboarding / Pricing / Tool Execution | `apps/server/src/services/memory/userMemory/**`、`services/onboarding/index.ts:L74`、`routeHandlers/webapi/models/[provider]/pricing/route.ts:L32`、`services/toolExecution/index.ts:L477`、`services/heteroToolBridge/index.ts:L729` | 后台读取用户 Provider KeyVaults 与工具凭据 |

### 6.2 直接将 `KEY_VAULTS_SECRET`（原始字符串）用于非 AES-GCM 场景的调用方

以下调用方**不经过** Base64 解码与 AES-GCM，而是直接把环境变量的原始 UTF-8 字符串用作 HMAC 密钥、Cookie 签名密钥或 Bearer 令牌。在密钥轮换与迁移到 Go 时**必须保持各自语义一致**，不可误将 Base64 解码后的字节传给它们：

| 用途 | 文件与源码行号 | 是否支持 `KEY_VAULTS_FALLBACK_SECRET` | 关键语义 |
| :--- | :--- | :--- | :--- |
| API Key HMAC-SHA256 哈希 | `packages/utils/src/server/apiKeyHash.ts:L3-L33` | 是（`getApiKeyHashes` 返回 `[active, fallback]` 列表） | `HMAC-SHA256(secret, apiKey)` hex 摘要；验证时先比 active 再比 fallback |
| OIDC Provider Cookie 签名 | `src/libs/oidc-provider/cookies.ts:L13-L28` | 是（Keygrip `[key, fallbackKey]`） | 读取模块期 `serverDBEnv`；用于 `_session` Cookie 签名与校验 |
| LLM Relay Lease 签名 | `apps/server/src/modules/AgentRuntime/llmRelay/protocol.ts:L112-L140` | 是（`getLeaseVerificationSecrets`） | `HMAC-SHA256(secret, "llm-relay-lease:" + body)` base64url |
| 内部 Bearer 令牌鉴权（ComfyUI） | `apps/server/src/routeHandlers/webapi/create-image/comfyui/route.ts:L80`、`packages/model-runtime/src/providers/comfyui/index.ts:L96` | 是（调用 `isKeyVaultsSecretBearerToken`） | `Authorization: Bearer <KEY_VAULTS_SECRET>` |
| 内部 Bearer 令牌鉴权（Gateway Start） | `apps/server/src/router-hono/agent/index.ts:L126-L135` | 是（`[activeSecret, fallback]`） | `activeSecret?.trim()` 判空后传入 `bearerSecretAuth` |
| QStash 内部回调签名 | `src/libs/qstash/internalSignature.ts:L14,L26,L48` | 否（仅 active） | 先派生 `HMAC-SHA256(secret, "lobehub:internal-callback:v1")`，再签请求 |
| Artboard 文件访问令牌 | `apps/server/src/services/artboard/fileAccess.ts:L23-L43` | 否（仅 active，使用 `.trim() \|\| undefined` 裁剪值） | `HMAC-SHA256(key, "lobehub:artboard-file:v1:" + payload)` base64url |
| Worktree 所有权回执 | `apps/server/src/services/worktreeCleanup/receipt.ts:L19-L45` | 否（仅 active，使用 `.trim() \|\| undefined`） | `HMAC-SHA256(key, "lobehub:owned-worktree:v1:" + userId + ":" + nonce)` base64url |
| MCP 连接绑定摘要 | `apps/server/src/services/mcp/elicitation/binding.ts:L11-L12` | 否（仅 active） | 绑定手动配置凭据与 OAuth 稳定字段的 HMAC |
| Telegram Webhook Secret 派生 | `apps/server/src/services/bot/platforms/telegram/helpers.ts:L50-L53` | 否（仅 active） | 从 `botToken` 与 `KEY_VAULTS_SECRET` 派生默认 webhook secret |
| 数据库实例启动前置校验 | `packages/database/src/core/web-server.ts:L61-L68` | 否 | 启动连接数据库时检查 `env.KEY_VAULTS_SECRET` 非空 |

---

## 7. Node 细节差异与 Go 端实现契约（`internal/platform/crypto/keyvaults.go`）

Go 端实现 `internal/platform/crypto/keyvaults.go` 时必须对齐以下契约，并显式处理 Node 与 Go 标准库的差异点：

### 7.1 必须满足的行为契约

1. **密钥解析与校验**：
   - 从 `KEY_VAULTS_SECRET` 与 `KEY_VAULTS_FALLBACK_SECRET` 解析密钥：先以空白裁剪结果判断非空；`active` 缺失或纯空白时立即报错并屏蔽 `fallback`；`fallback == active` 时去重。
   - Base64 解码前建议先去除空白字符（匹配 Node `Buffer.from(..., 'base64')` 忽略空白的行为，保证 `edge-whitespace-wrapped-secret` 兼容）；同时在 `isKeyVaultsSecretBearerToken` 类字符串比对场景保留原始未裁剪值契约。
   - 仅接受解码后长度为 **16 / 24 / 32 字节**的密钥（对应 AES-128/192/256-GCM）；任何非法长度在构造函数/初始化阶段立即返回错误（包括急切校验 `fallback`）。
   - 允许 `active` 与 `fallback` 拥有不同的合法 AES 密钥长度（如 16 字节与 32 字节混用）。
2. **加密契约**：
   - 始终使用 `active` 密钥加密，使用密码学安全随机源生成 12 字节 IV（nonce），无 AAD，AuthTag 长度固定 16 字节（标准 GCM Tag Size）。
   - Go `cipher.AEAD.Seal` 返回 `ciphertext || authTag`（末尾 16 字节为 tag，前面为密文），必须拆分为 `authTag = sealed[len-16:]`、`ciphertext = sealed[:len-16]`，并以小写十六进制按 `ivHex:authTagHex:ciphertextHex` 输出。
   - 空明文 `""` 必须输出 `<24-hex-iv>:<32-hex-tag>:`（保留末尾冒号和空第三段）。
3. **解密契约**：
   - 先按 `:` 分割：若段数不等于 3，立即返回结构化格式错误（语义对应 Node 抛出 `Error("Invalid encrypted data format")`）。
   - 若段数等于 3：
     - 分别对三段执行十六进制解码（兼容大小写 hex，对应 `edge-uppercase-hex-ciphertext`）；
     - 校验 `len(iv) == 12` 且 `len(authTag) == 16`（Go `cipher.NewGCM` 标准 nonce 长度 12 字节、tag 长度 16 字节，杜绝短 tag 截断攻击）；
     - 按 **`ciphertext || authTag`** 顺序拼接后送入 AEAD `Open`（无 AAD）；
     - 先试 `active` 密钥，失败且存在 `fallback` 时再试 `fallback` 密钥；
     - 任一密钥认证通过则返回 `{ Plaintext, WasAuthentic: true }`（无 error）；
     - 十六进制解码失败、IV/Tag 长度非法、或全部密钥认证失败均**不返回格式错误**，而是返回 `{ Plaintext: "", WasAuthentic: false }`（无 error），与 Node 的 `try/catch` 降级边界完全一致。
4. **`GetUserKeyVaults` 辅助契约**：
   - 输入为 `nil` 或空字符串 `""` 时直接返回空 map，不要求环境变量已初始化；
   - `WasAuthentic == false` 或解密后明文为空字符串时静默返回空 map；
   - JSON 反序列化失败时记录错误日志并返回空 map；
   - 仅当密文段数不等于 3（格式错误）或初始化密钥失败时向上返回错误。

### 7.2 已知的 Node 宽容边界（Go 侧无需复刻的异常宽松行为）

在冻结基线 Node 运行时实测发现以下属于 `Buffer.from(..., 'hex')` 的历史宽松特性，正常由 `encrypt()` 产出的密文绝不会触发它们，Go 端使用标准 `encoding/hex` 严格解码并在失败时归为 `WasAuthentic = false` 即可：

- **奇数长度或尾部带非 hex 字符的段**：Node `Buffer.from("...0", "hex")` 或 `Buffer.from("...zz", "hex")` 会静默截断尾部非法字符并忽略剩余部分；在 Go 严格十六进制解码下会返回解码失败并安全降级为 `{ Plaintext: "", WasAuthentic: false }`。
- **非 12 字节 IV**：Web Crypto 理论上允许非 12 字节 IV（通过 GHASH 派生 J0），但 LobeHub `encrypt()`（`index.ts:L74`）自始至终固定生成 12 字节 IV；Go 端固定使用标准 12 字节 GCM Nonce（对非 12 字节 IV 返回 `WasAuthentic = false`）既符合存量密文也满足 NIST SP 800-38D 安全规范。
- **截断 AuthTag**：实测发现 Node `node:crypto` 若不显式传入 `{ authTagLength: 16 }` 会触发 `DEP0182` 并允许 15 字节前缀 tag 通过校验；而基线使用的 Web Crypto（默认 128 bit）与 Go 标准 `cipher.NewGCM` 均严格强制 16 字节 AuthTag，天然安全一致。

---

## 8. 确定性测试向量目录与源码对照表

完整向量定义位于 `docs/development/native-migration-assets/keyvaults-vectors.json`（共 **32 条**），每条向量的密文均由冻结基线真实 `KeyVaultsGateKeeper.encrypt()`（通过注入固定 12 字节 IV）生成，并同步经 `node:crypto`（`createCipheriv` / `createDecipheriv`，显式 `{ authTagLength: 16 }`）交叉校验一致。

### 8.1 校验与重新生成命令

在 worktree 根目录执行（零 `node_modules` 依赖，直接使用 Node.js >= 22.15 / 24.x）：

```bash
# 校验 JSON 中全部 32 条向量（退出码 0 表示全部通过）
node scripts/native-crypto/verify-keyvaults-vectors.mjs

# 输出机器可读 JSON 校验报告
node scripts/native-crypto/verify-keyvaults-vectors.mjs --json

# 使用冻结基线真实代码路径确定性重新生成 JSON 并立即全量校验
node scripts/native-crypto/verify-keyvaults-vectors.mjs --generate
```

### 8.2 向量与语义逐项映射（32/32）

| 向量 ID | 分类 | 校验内容与预期结果 | 对应源码证据 |
| :--- | :--- | :--- | :--- |
| `rt-128-json` | `roundtrip_16` | 16 字节密钥（AES-128-GCM）加密/解密 JSON 往返，字节精确匹配 | `index.ts:L9-L22,L73-L91,L93-L148` |
| `rt-128-empty` | `roundtrip_16` | 16 字节密钥加密空字符串 `""`，产出 `ivHex:tagHex:`（空第三段）并还原 `wasAuthentic=true` | `index.ts:L73-L91,L93-L148` |
| `rt-192-json` | `roundtrip_24` | 24 字节密钥（AES-192-GCM）加密/解密 JSON 往返 | `index.ts:L9-L22,L73-L91,L93-L148` |
| `rt-192-utf8` | `roundtrip_24` | 24 字节密钥多字节 UTF-8（中文、Emoji、希腊字母）往返 | `index.ts:L75,L115` |
| `rt-256-ascii` | `roundtrip_32` | 32 字节密钥（AES-256-GCM，沿用 `index.test.ts:L16` 测试密钥）ASCII 往返 | `index.ts:L9-L22,L73-L148`、`index.test.ts:L16,L29-L36` |
| `rt-256-json-unicode` | `roundtrip_32` | 32 字节密钥加密真实 `UserKeyVaults` Unicode + 换行符 JSON 往返 | `index.ts:L73-L91,L93-L148` |
| `rt-256-empty` | `roundtrip_32` | 32 字节密钥加密空字符串 `""`，产出空第三段并还原 `wasAuthentic=true` | `index.ts:L73-L91,L93-L148` |
| `fb-32-to-32-decrypt` | `fallback` | 32 字节 active 解密失败（单独试返回 `wasAuthentic=false`），32 字节 fallback 接力成功返回 `wasAuthentic=true` | `index.ts:L62-L67,L124-L147`、`index.test.ts:L38-L55` |
| `fb-16-to-32-cross-size` | `fallback` | 跨长度轮换：32 字节 active 失败，16 字节 fallback 解密成功并返回 `wasAuthentic=true` | `index.ts:L9-L22,L62-L67,L124-L147` |
| `fb-encrypt-always-uses-active` | `fallback` | 同时配置 active+fallback 时，`encrypt()` 始终用 active；仅用 fallback 解密返回 `wasAuthentic=false` | `index.ts:L73-L91`、`index.test.ts:L50-L54` |
| `fb-both-keys-fail` | `fallback` | 第三方无关密钥密文经 active+fallback 均失败，返回 `{ plaintext: "", wasAuthentic: false }` | `index.ts:L124-L147` |
| `fmt-empty-string` | `invalid_format` | 空字符串 `""`（1 段）抛出 `Invalid encrypted data format` | `index.ts:L120-L122` |
| `fmt-no-colon` | `invalid_format` | 无冒号 `"invalid-format"`（1 段）抛出 `Invalid encrypted data format` | `index.ts:L120-L122`、`index.test.ts:L108-L112` |
| `fmt-two-parts` | `invalid_format` | 仅 2 段抛出 `Invalid encrypted data format` | `index.ts:L120-L122` |
| `fmt-four-parts` | `invalid_format` | 4 段（多余冒号）抛出 `Invalid encrypted data format` | `index.ts:L120-L122` |
| `fmt-three-parts-non-hex` | `invalid_format` | 3 段非 hex `"invalid:encrypted:data"` 不抛错，返回 `wasAuthentic=false` | `index.ts:L99-L113,L124-L147`、`index.test.ts:L81-L87` |
| `fmt-three-parts-empty-segments` | `invalid_format` | 3 空段 `"::"` 不抛错，返回 `wasAuthentic=false` | `index.ts:L99-L113,L124-L147` |
| `fmt-three-parts-short-tag` | `invalid_format` | 15 字节截断 AuthTag（30 hex 字符）不抛错，返回 `wasAuthentic=false` | `index.ts:L100-L113,L124-L147` |
| `fmt-three-parts-short-iv` | `invalid_format` | 11 字节截断 IV（22 hex 字符）不抛错，返回 `wasAuthentic=false` | `index.ts:L99-L113,L124-L147` |
| `auth-tampered-tag` | `auth_failure` | AuthTag 末字节 XOR `0xff` 篡改，认证失败返回 `{ plaintext: "", wasAuthentic: false }` | `index.ts:L104-L113,L124-L147` |
| `auth-tampered-ciphertext` | `auth_failure` | 密文首字节 XOR `0x01` 篡改，GCM 认证失败返回 `wasAuthentic=false` | `index.ts:L104-L113,L124-L147` |
| `auth-tampered-iv` | `auth_failure` | IV 首字节 XOR `0x01` 篡改，GCM 认证失败返回 `wasAuthentic=false` | `index.ts:L104-L113,L124-L147` |
| `auth-wrong-key-no-fallback` | `auth_failure` | 无 fallback 时使用错误 32 字节密钥解密，返回 `wasAuthentic=false` | `index.ts:L124-L147` |
| `key-missing-active` | `key_validation` | `KEY_VAULTS_SECRET=""` 时 `initWithEnvKey()` 抛出未设置错误 | `index.ts:L24-L34,L54-L61`、`index.test.ts:L89-L98` |
| `key-blank-active-disables-fallback` | `key_validation` | 纯空白 active 屏蔽 fallback：`getKeyVaultsSecrets()` 返回双空、`initWithEnvKey()` 抛错、Bearer 鉴权返回 `false` | `index.ts:L24-L43,L54-L61`、`index.test.ts:L65-L79` |
| `key-invalid-len-active-5` | `key_validation` | active 解码仅 5 字节时抛出长度错误（点名 `KEY_VAULTS_SECRET`） | `index.ts:L9-L19`、`index.test.ts:L100-L106` |
| `key-invalid-len-active-31` | `key_validation` | active 解码 31 字节（32 下边界）时抛出长度错误 | `index.ts:L9-L19` |
| `key-invalid-len-fallback-5` | `key_validation` | active 合法但 fallback 解码 5 字节时，初始化阶段即刻抛出错误（点名 `KEY_VAULTS_FALLBACK_SECRET`） | `index.ts:L9-L19,L62-L66`、`index.test.ts:L57-L63` |
| `key-dedup-same-fallback` | `key_validation` | `fallback === active` 时 `getKeyVaultsSecrets()` 去重为 `fallback: undefined` | `index.ts:L24-L43` |
| `edge-whitespace-wrapped-secret` | `edge_case` | 首尾含空格的合法 Base64 密钥：`getKeyVaultsSecrets()` 保留原串、Bearer 仅匹配原串、AES-GCM 仍可正常解密 | `index.ts:L9-L10,L24-L43` |
| `edge-uppercase-hex-ciphertext` | `edge_case` | 全大写 hex 密文 `IV:TAG:CT` 正常解密返回 `wasAuthentic=true` | `index.ts:L99-L115` |
| `helper-get-user-key-vaults` | `helper_semantics` | `getUserKeyVaults` 全部 6 个分支：`null`/空串短路、合法 JSON、空明文、错密钥、非 JSON 记日志返 `{}` | `index.ts:L150-L170`、`index.test.ts:L114-L150` |
