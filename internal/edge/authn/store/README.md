# edge/authn/store — APIKeyStore + LastUsedUpdater + WorkspaceAccess（L4A-3 / L4A-4）

本目录是 `internal/edge/authn` 的真实 PostgreSQL 存储实现：从 `public.api_keys`
读取 scoped API Key 校验所需的记录（`authn.APIKeyStore`），向 `last_used_at` 写入
最近使用时间（`authn.LastUsedUpdater`），并实现 workspace 成员活跃状态与 API Key 权益端口
（`authn.WorkspaceAccessPort`）。L4B-1 在 `internal/gateway/auth` 中增加了
`authn.SessionStore` / `authn.ActiveUserChecker` 的适配器，直接复用身份域已交付的
`AuthSessionStore` 与 `UserProfileStore`，因此本包仍不复制 session/OIDC SQL。

基线事实来自只读基线 `/home/hardy/Workspace/LobeHub/lobehub`（branch `next`，LOBE-608 冻结
commit `5270b46b30a`），下文行号即该 commit。核心校验/作用域逻辑仍在 `internal/edge/authn`，
本包不重新实现 verifier 规则，也不修改 `authn` 的接口语义。

## 1. 导出 API

```go
const (
    EnvKeyVaultsSecret         = "KEY_VAULTS_SECRET"
    EnvKeyVaultsFallbackSecret = "KEY_VAULTS_FALLBACK_SECRET"
)

var (
    ErrNilDB                    = errors.New("authn/store: nil database")
    ErrNilStore                 = errors.New("authn/store: nil API key store")
    ErrMissingKeyVaultsSecret   // KEY_VAULTS_SECRET 未配置（不包含任何 secret 值）
)

type HashSecrets struct {
    Active   string // 原始 KEY_VAULTS_SECRET；空串 = 未配置
    Fallback string // 原始 KEY_VAULTS_FALLBACK_SECRET；按基线规则决定是否使用
}

func HashSecretsFromEnv() HashSecrets
func HashAPIKeyWithSecret(apiKey, secret string) string
func APIKeyHashCandidates(apiKey string, secrets HashSecrets) ([]string, error)

type Option func(*APIKeyStore) error

type APIKeyStore struct{} // 不可变，可并发使用

func NewAPIKeyStore(db *sql.DB, options ...Option) (*APIKeyStore, error)

func WithClock(clock func() time.Time) Option
func WithPrefix(prefix string) Option
func WithHashSecrets(activeSecret, fallbackSecret string) Option

func (s *APIKeyStore) FindByKey(ctx context.Context, key string) (*authn.APIKeyRecord, error)
func (s *APIKeyStore) UpdateLastUsed(ctx context.Context, apiKeyID string) error

// 编译期断言
var _ authn.APIKeyStore     = (*APIKeyStore)(nil)
var _ authn.LastUsedUpdater = (*APIKeyStore)(nil)
```

WorkspaceAccess（L4A-4，详见 §10）：

```go
var ErrNilWorkspaceAccess = errors.New("authn/store: nil workspace access store")

type WorkspaceAccess struct{} // 不可变，可并发使用

func NewWorkspaceAccess(db *sql.DB) (*WorkspaceAccess, error)

func (w *WorkspaceAccess) HasActiveWorkspaceMembership(ctx context.Context, userID, workspaceID string) (bool, error)
func (w *WorkspaceAccess) CanUseWorkspaceAPIKeys(ctx context.Context, workspaceID string) (bool, error)

// 编译期断言
var _ authn.WorkspaceAccessPort = (*WorkspaceAccess)(nil)
```

构造校验：`NewWorkspaceAccess(nil)` 返回 `ErrNilDB`；nil receiver 调用
`HasActiveWorkspaceMembership` 返回 `ErrNilWorkspaceAccess`。无额外选项。

选项与构造校验：

- `WithClock`：注入 `UpdateLastUsed` 使用的时钟（默认 `time.Now`）；nil 视为保留默认。
- `WithPrefix`：覆盖 `authn.ValidateAPIKeyFormat` 的 key 前缀（默认
  `authn.DefaultAPIKeyPrefix` = `sk-lh-`，对应基线 `packages/utils/src/apiKey.ts:11-13` 与
  `packages/business/const/src/index.ts:49`）；空串恢复默认。
- `WithHashSecrets(active, fallback)`：绕过环境变量，显式注入 active/fallback secret；
  **构造时校验** `active != ""`，否则返回 `ErrMissingKeyVaultsSecret`（错误不含 fallback 值）。
  fallback 的 trim/去重/原始值规则与默认 env 路径相同，在查询时应用。
- `NewAPIKeyStore(nil)` 返回 `ErrNilDB`。
- 未使用 `WithHashSecrets` 时，构造阶段不读取 env；每次 `FindByKey` 实时读取
  `KEY_VAULTS_SECRET` / `KEY_VAULTS_FALLBACK_SECRET`，与基线 `process.env` 读取时机一致。
  缺失 active secret 在**格式校验之后**由 `FindByKey` 返回 `ErrMissingKeyVaultsSecret`，
  因此无效格式的 key 仍按基线先返回 `(nil, nil)`。

## 2. 基线对照（file:line）

| 本实现行为 | 基线来源 |
| --- | --- |
| 静态 `ApiKeyModel.findByKey(db, key)`：先 `validateApiKeyFormat(key)`（不合法返回 null，不查库），再 `getApiKeyHashes(key)`，`where(inArray(apiKeys.keyHash, keyHashes)).limit(1)` | `packages/database/src/models/apiKey.ts:13-25` |
| 全局校验不使用实例 `findByKey` 的 `manageable()` 作用域；本 store 不按 user/workspace 过滤（只按 `key_hash IN (...)`） | `packages/database/src/models/apiKey.ts:173-183`（带 `manageable()`，供管理查询，非 authn 校验） |
| `getApiKeyHashes`：active 必须存在（空串 falsy 抛错）；fallback 在 `trim()` 非空且 `!== active` 时加入，顺序 `[active, fallback]`；原始未 trim 的 fallback 参与 HMAC；fallback 等于 active 去重 | `packages/utils/src/server/apiKeyHash.ts:20-33` |
| `hashApiKeyWithSecret`：`createHmac('sha256', secret).update(apiKey).digest('hex')`（HMAC-SHA-256，小写 hex） | `packages/utils/src/server/apiKeyHash.ts:7-8` |
| `hashApiKey` / `getApiKeyHashes` 缺失 active 时抛错；**没有**无 secret 的 plain SHA-256 fallback | `packages/utils/src/server/apiKeyHash.ts:10-24`；测试 `packages/utils/src/server/apiKeyHash.test.ts:25-37`；本仓库基线说明 `docs/development/native-migration-keyvaults.md:173-176` |
| `validateApiKeyFormat`：`startsWith(prefix)`；suffix 长度只能是当前长度或 legacy 16；suffix 只允许 `[\da-z]` | `packages/utils/src/apiKey.ts:11-13, 23, 41-44, 106-114`；Go 侧 `internal/edge/authn/apikey.go:29-60` |
| 当前默认前缀下 `APIKeySuffixLength("sk-lh-") == 58`（总长 64），legacy suffix 16（总长 22）；legacy key 仍用同一 HMAC | `packages/utils/src/apiKey.ts:20-26, 41-44, 106-114`；`internal/edge/authn/apikey.go:24-28, 49-60` |
| 字段语义：`scopes` jsonb NULL = full access（legacy），`[]` = 受限且无 scope，`["*"]` = 显式 full access；`enabled`/`expires_at` 由 verifier 判定 | `packages/database/src/schemas/apiKey.ts:18-29`；`internal/edge/authn/apikey.go:62-77, 300-313` |
| `updateLastUsed(id)`：只设 `lastUsedAt = new Date()`，不更新 `updatedAt`，不检查 affected rows | `packages/database/src/models/apiKey.ts:211-216` |
| `api_keys` 表结构、唯一约束（`id` PK、`key_hash` UNIQUE、`key` UNIQUE）、索引 `user_id`/`workspace_id` | `packages/database/src/schemas/apiKey.ts:9-37`；`db/schema.sql:1422-1436, 6549-6577, 10451-10461, 18574-18586` |
| 回退 secret 校验测试（rotation fallback 命中） | `packages/database/src/models/__tests__/apiKey.test.ts:311-330` |

说明：需求提及的“当前/legacy/带 secret 的 HMAC/SHA-256 顺序”在冻结基线中只存在
**带 secret 的 HMAC-SHA-256** 候选（active → fallback）；legacy 指 16 字符 suffix 的旧 key
格式，其哈希算法与新格式相同。本实现不引入无 secret 的 SHA-256 或裸 key 比较。

## 3. 哈希与 secret 规则

`FindByKey` 的顺序严格对齐基线：

1. `authn.ValidateAPIKeyFormat(key, prefix)`：不 trim 输入；前后空格、大小写、错误前缀、
   长度不符（既非当前 58 也非 legacy 16）、非 `[0-9a-z]` 字符、空串等直接返回 `(nil, nil)`，
   **不读取 secret、不访问数据库**。
2. 解析 secret：
   - 显式 `WithHashSecrets` 时使用注入值；否则 `HashSecretsFromEnv()` 每次读取 env。
   - `Active == ""` → 返回 `ErrMissingKeyVaultsSecret`。与 Node 的 `if (!activeSecret)` 一致，
     active 仅空白（如 `"   "`）视为 truthy，按原始字符串参与 HMAC。
   - `strings.TrimSpace(Fallback) != "" && Fallback != Active` 时保留 fallback；使用**原始未
     trim**的 fallback 字符串；否则忽略。顺序固定 active 在前、fallback 在后。
3. 对每个 secret 计算 `HMAC-SHA-256(key=secret, message=apiKey)` 的 64 位小写 hex。
4. 把候选 hash 作为绑定参数传入 `key_hash IN ($1[, $2])`。

安全约束：

- 本包不使用任何日志输出；不打印 key、secret、hash。
- 错误只包含固定上下文（如 `authn/store: query api key: ...`、`authn/store: decode api
  key scopes: ...`、`authn/store: update api key last used: ...`、`ErrMissingKeyVaultsSecret`）
  与底层驱动/JSON 错误的 `%w` 包装；`ErrMissingKeyVaultsSecret` 只点名环境变量名，不回显值；
  `WithHashSecrets` 校验错误不回显 fallback；所有数据库参数均为绑定参数，SQL 文本只含固定
  列名与生成的整数占位符。

## 4. SQL 与 schema 映射

### 4.1 `FindByKey`

固定投影 + 参数化查询（候选数 1 或 2）：

```sql
SELECT id, name, user_id, workspace_id, enabled, expires_at, scopes
FROM api_keys
WHERE key_hash IN ($1, $2) -- 无 fallback 时仅 $1
LIMIT 1
```

- 绑定参数只包含上一步计算的候选 hash；不拼接 key/hash 到 SQL。
- 查询不附加 `user_id` / `workspace_id` / `enabled` / `expires_at` 过滤，与静态基线
  `ApiKeyModel.findByKey` 一致；禁用、过期记录仍返回，由 `authn.APIKeyVerifier` 拒绝。
- `key_hash` 在 schema 上无 `NOT NULL`，但匹配值始终是非空 hash，`NULL` 行不会命中。
- `sql.ErrNoRows` → `(nil, nil)`；其他扫描/查询错误用 `%w` 包装，保留
  `errors.Is(context.Canceled/DeadlineExceeded)` 与驱动错误链。

### 4.2 `APIKeyRecord` 字段映射

SQL 列为 `db/schema.sql:1422-1436`、`packages/database/src/schemas/apiKey.ts:9-37`。

| SQL 列 | Go 字段 | NULL / 特殊值映射 |
| --- | --- | --- |
| `id` (`text NOT NULL`) | `ID string` | 原样 |
| `name` (`varchar(256) NOT NULL`) | `Name string` | 原样 |
| `user_id` (`text NOT NULL`) | `UserID string` | 原样 |
| `workspace_id` (`text`) | `WorkspaceID *string` | SQL NULL → `nil`；非 NULL（含空串）→ 指向该值的指针 |
| `enabled` (`boolean DEFAULT true`) | `Enabled bool` | `true`/`false`；SQL NULL → `false`（fail-closed，对齐 JS `!apiKey.enabled`） |
| `expires_at` (`timestamptz`) | `ExpiresAt *time.Time` | SQL NULL → `nil`；否则转为 UTC 时间指针 |
| `scopes` (`jsonb`) | `Scopes *[]string` | SQL NULL 或 JSON `null` → `nil`（full access）；JSON `[]` → **非 nil 空 slice**（受限且无 scope，不可放宽为 full access）；JSON 字符串数组（如 `["*"]`、`["file:read","chat:write"]`）按序保留；非数组或含非字符串元素 → 解码错误（`decode api key scopes`） |

不投影 `key`（加密明文列）、`key_hash`、`last_used_at`、`accessed_at`/`created_at`/`updated_at`，
返回结构不携带这些敏感或无关数据。

### 4.3 `UpdateLastUsed`

```sql
UPDATE api_keys SET last_used_at = $2 WHERE id = $1
```

- `$1 = apiKeyID`，`$2 = clock().UTC()`（`WithClock` 注入；默认 `time.Now().UTC()`）。
- 只更新目标行的 `last_used_at`；不改 `updated_at`/`accessed_at` 等其他字段（对齐基线
  `updateLastUsed` 仅 `set({ lastUsedAt: new Date() })`）。
- 不检查 `RowsAffected`：0 行（不存在的 id）不返回错误，仅 SQL/上下文错误返回，与基线
  Drizzle 调用语义一致。
- 查询是单条带绑定参数的语句，无共享可变状态，可并发调用；连接由调用方传入的 `*sql.DB` 池管理。

## 5. 错误与不泄漏策略

| 场景 | 返回 |
| --- | --- |
| `NewAPIKeyStore(nil)` | `ErrNilDB` |
| nil `*APIKeyStore` 上调用方法 | `ErrNilStore` |
| `WithHashSecrets("", ...)` 或 env 缺失 active 且 key 格式合法 | `ErrMissingKeyVaultsSecret`（`errors.Is` 可判定；不含 secret/key/hash） |
| key 格式不合法 | `(nil, nil)`，不查库、不读 secret |
| 查询无行 | `(nil, nil)` |
| 数据库/上下文/扫描错误 | `authn/store: query api key: %w`，保留 `errors.Is`；不添加 key/secret/hash |
| scopes JSON 解码失败 | `authn/store: decode api key scopes: %w`；不包含 key/secret/hash |
| `UpdateLastUsed` 0 行 | `nil` |
| `UpdateLastUsed` 数据库/上下文错误 | `authn/store: update api key last used: %w`；不添加 secret/key |

## 6. 测试覆盖

所有测试位于本目录，**无 skip**；真实 PG 测试由 `TestMain` 创建独占临时库、应用 Goose
迁移并在退出时 `DROP DATABASE ... WITH (FORCE)` 并检查残留库。

### 6.1 离线单元测试（`hash_test.go`、`apikey_store_test.go`、`fake_driver_test.go`）

使用内存 `database/sql/driver` 实现（无需数据库、无需联网），并通过
`t.Setenv` 覆盖环境变量矩阵：

- 哈希候选矩阵：无 active/仅 fallback → `ErrMissingKeyVaultsSecret`；仅 active；active →
  fallback 顺序；fallback 空白忽略；fallback 与 active 相同去重；fallback 首尾空白保留原值；
  仅空白 active 按 Node truthiness 保留原值；legacy 16 字符 suffix 与新格式使用同一 HMAC；
  固定 HMAC 向量；确认不输出 plain SHA-256 候选。
- 环境变量读取：`HashSecretsFromEnv` 保留原值；`FindByKey` 每次查询按 env 规则生成绑定参数
  与顺序；缺失 active 时合法 key 报错、非法格式仍返回 `(nil, nil)`；构造 `WithHashSecrets`
  拒绝空 active 且错误不泄漏 fallback。
- 格式/注入：与 `authn.ValidateAPIKeyFormat` 逐项一致性（当前 58/legacy 16 suffix、大小写、
  前后空格、错误前缀、长度边界、SQL 注入形状、空串/null 字节），非法格式不触发任何查询；
  合法格式查询 SQL 只含 `$1`/`$2` 占位符，绑定参数为 64 位 hash 且查询文本不含 key/secret。
- 字段映射表：完整行、NULL 可选字段 + 禁用、`Scopes` `[]` 非 nil 空 slice、`["*"]`、JSON
  `null`、SQL NULL `enabled`、string/[]byte 编码，以及 `ExpiresAt` 非 UTC 输入转为 UTC；
  `WorkspaceID` NULL vs 空串指针。
- 错误与上下文：无行 → `(nil, nil)`；驱动错误 `%w` 包装且不含 key/secret；scopes 解码错误；
  查询/更新 context deadline 传播；nil receiver。
- `UpdateLastUsed`：注入时钟（非 UTC 输入转 UTC）、参数化 SQL 与绑定参数、0 行成功、驱动
  错误包装、context deadline 传播。

### 6.2 真实 PostgreSQL 17 测试（`apikey_store_pg_test.go`、`fixtures_test.go`、`main_test.go`）

`TestMain` 要求 PostgreSQL 17+（`server_version_num >= 170000`），创建
`lobe_native_authn_store_<pid>_<token>_main` 临时库并运行 `migrate.Up`；`CREATE DATABASE`
遇到 SQLSTATE `53200` 时按退避重试（最多 30 次，日志记录等待），避免同机多 worktree 并发建库
瞬时资源错误；结束时强制删除临时库并查询确认无 `testRunPrefix` 残留。

- `TestAPIKeyStoreFindByKeyPGMatrix`：插入当前格式与 legacy 16 格式 key（哈希由实际
  `HashAPIKeyWithSecret` 生成）、active/fallback 两个 secret、不同 user/workspace、`enabled`
  true/false、`expires_at` past/future/NULL、`scopes` NULL/`[]`/`["*"]`/`["read"]` 及
  `["file:read","chat:write"]`、`key_hash` NULL 行与未签发 key；断言各命中记录字段精确、
  UTC 时间、disabled/expired 仍返回、`Scopes` NULL vs `[]` vs `["*"]` 区分、跨行不串、未知
  合法 key / NULL hash / 非法格式未命中；重复非 NULL `key_hash` 插入命中唯一约束
  SQLSTATE `23505`。
- `TestAPIKeyStoreEnvSecretsPG`：默认 store 按 env 命中 active 与 fallback 行；fallback
  等于 active 时去重导致 fallback-only 行未命中；active 为空时合法 key 返回
  `ErrMissingKeyVaultsSecret`（错误不泄漏 key/fallback）且非法格式仍 `(nil, nil)`；空白 active
  按原始值可用且 fallback 仍生效；`WithHashSecrets` 在 env 为空时独立工作。
- `TestAPIKeyStoreUpdateLastUsedPG`：CHECK 前后快照断言仅目标行 `last_used_at` 变为注入时钟
  UTC 值，其他列（含 `key_hash`/`scopes`/`expires_at`/`workspace_id`/`updated_at` 等）与其他
  行全部不变；不存在的 id 返回 nil 且 0 行无副作用；已取消 context 的更新与查找均返回
  `context.Canceled` 且不修改数据。
- `TestAPIKeyStoreConcurrencyAndPoolCleanupPG`：共享同一 store 8 goroutine × 25 轮并发
  查找（命中/未命中/作用域映射）与更新；随后 100 轮重复查询/更新后 `testDB.Stats()` 断言
  `InUse == 0` 且 `OpenConnections <= 8`（连接不泄漏）。
- `TestAPIKeyVerifierWithRealStorePG`：真实 store + `authn.APIKeyVerifier` +
  fake `WorkspaceAccessPort` + fake `LastUsedUpdater` 集成：成功 personal 全权限 key
  （异步 last_used 触发）、禁用 key 返回 `ErrInvalidCredential`、过期 key 返回 `ErrExpired`
  （且 store 仍返回该行）、未来过期通过、受限 scopes 与 `[]` 空 scopes 不下放权限、workspace
  key 匹配 header + 活跃成员/权益检查、成员失效或无权益返回 `ErrForbidden`，被拒尝试不触发
  last_used 回调。

## 7. 依赖边界

- 非测试代码只 import 标准库、`database/sql` 与 `internal/edge/authn`（`APIKeyStore` 与
  `WorkspaceAccess` 相同）；不 import 任何 domain app/api/store、Redis、HTTP server 或 edge
  其它包，不联网、不写日志。
- 测试代码额外 import `github.com/jackc/pgx/v5`（PG 驱动/测试）与本仓库
  `internal/platform/postgres/migrate`（套用真实 Goose 迁移）。
- depguard 规则（`.golangci.yml`）未新增例外；`golangci-lint run ./internal/edge/...` 通过。

## 8. 未实现 / 后续任务

本包已交付 `APIKeyStore`、`LastUsedUpdater` 与 `WorkspaceAccess`；以下依赖明确留待后续任务，
不在本包中：

- `SessionStore`（better-auth session / cookie 会话读取与用户状态）
- `TicketStore`（异步路由/设备等 ticket 的存储或 Redis 删除语义）
- OIDC verifier 的持久化/JWKS 用户状态（`authn.OIDCVerifier` 仍由调用方注入）
- API Key 签发与管理读写（`create`/`update`/`delete`/`query`、KeyVaults 加解密、
  `hashApiKey` 签发时计算与明文一次性展示）：已由 L3 identity API Key 任务落在
  `internal/domain/identity/store`、`internal/domain/identity/app` 与
  `internal/domain/identity/api`（`ApiKeyService`），本包仍只承担 authn 校验读端口与
  `last_used_at` 更新，不重复实现管理写入
- `main` / `cmd/lobe-core` / edge server 装配与接线（当前无生产调用方；`NewAPIKeyStore`
  由后续装配层显式构造并注入 `authn.APIKeyVerifier`）
- proto / ConnectRPC 变更（本包不涉及）

## 9. 验收命令

```bash
go test -timeout 300s -count=1 ./internal/edge/authn/... \
  ./internal/domain/identity/... ./internal/kernel/...
gofmt -l internal/edge/authn/store
go vet ./internal/edge/...
golangci-lint run ./internal/edge/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

## 10. WorkspaceAccess（L4A-4）

### 10.1 API 与构造

`WorkspaceAccess` 实现 `authn.WorkspaceAccessPort`，只持有调用方传入的 `*sql.DB`，
构造后不可变、可并发使用：

- `NewWorkspaceAccess(db *sql.DB) (*WorkspaceAccess, error)`：`db == nil` 返回 `ErrNilDB`。
- `HasActiveWorkspaceMembership(ctx, userID, workspaceID)`：返回 `(bool, error)`；参数顺序严格遵守
  authn 接口 `(userID, workspaceID)`（与 `internal/platform/postgres` 的
  `(workspaceID, userID)` 相反，本包不调用该 helper，避免参数颠倒）。
- `CanUseWorkspaceAPIKeys(ctx, workspaceID)`：返回 `(true, nil)`，不访问数据库。
- `ErrNilWorkspaceAccess`：nil receiver 调用 `HasActiveWorkspaceMembership` 时返回。

### 10.2 基线语义对照

| 本实现行为 | 基线来源 |
| --- | --- |
| 成员检查 = 活跃 `workspace_members` 行（`deleted_at IS NULL`）且 `workspaces` 存在；按 `(user_id, workspace_id)` 精确匹配，不检查 role | `packages/database/src/models/workspace.ts:68-73`（`getActiveWorkspaceMembershipRole` 以 `innerJoin(workspaces)` + `isNull(workspaceMembers.deletedAt)` 查询）；`hasActiveWorkspaceMembership` 在同文件 `:95-99` 由其非 null 推出 |
| OpenAPI workspace 绑定同样先查 `workspaces` 存在，再取 `workspace_members` 且 `isNull(deletedAt)` | `packages/openapi/src/middleware/workspace.ts:90-118` |
| API Key 校验顺序：先 workspace 归属/header 绑定检查，再 `hasActiveWorkspaceMembership`，再 `canUseWorkspaceApiKeys` | `packages/trpc/src/lambda/context.ts:298-345`；`packages/openapi/src/middleware/workspace.ts:124-128` |
| `canUseWorkspaceApiKeys(_workspaceId)` 是常量 `async => true`（无持久化开关、无 DB 访问） | `packages/business-server/src/workspaceApiKey.ts:1` |
| verifier 的 workspace 绑定/成员/权益/作用域/actor 构建不由本包复制，仍由 `internal/edge/authn/apikey.go` 负责 | `internal/edge/authn/apikey.go:264-350` |

说明：基线 tRPC 的 `hasActiveWorkspaceMembership` 走
`getActiveWorkspaceMembershipRole`，其 SQL 显式 `INNER JOIN workspaces`，因此 membership 行必须
对应存在的 workspace 才算活跃；本实现保留该 join。`CanUseWorkspaceAPIKeys` 当前严格保留常量
`true` 语义（即使空 workspace、不存在 workspace、已取消 context 也返回 true），方法保留在端口上，
未来接入按 workspace 的套餐/开关时只需替换该方法实现，不改 verifier。

### 10.3 SQL / 表 / join 规则

```sql
SELECT EXISTS (
    SELECT 1
    FROM workspace_members AS wm
    INNER JOIN workspaces AS w ON w.id = wm.workspace_id
    WHERE wm.user_id = $1
      AND wm.workspace_id = $2
      AND wm.deleted_at IS NULL
)
```

- 绑定参数顺序固定为 `$1 = userID`、`$2 = workspaceID`；只使用参数化占位符，不拼接任何输入。
- 表与列：`workspace_members(workspace_id text NOT NULL, user_id text NOT NULL, deleted_at timestamptz)`、
  `workspaces(id text PK)`，对应 `db/schema.sql:6006-6031` 与 `db/schema.sql:8406-8411`。
- 空串或只含空白（`strings.TrimSpace`）的 `userID`/`workspaceID` 直接返回 `(false, nil)`，不查库；
  非空参数**不 trim**，按原始值绑定（与基线 `eq` 精确匹配一致）。没有 SQL 注入面，异常 ID 只会
  作为参数值参与比较。
- 查询只用 `QueryRowContext`；context cancel/deadline 传播为 `context.Canceled` /
  `context.DeadlineExceeded`（`errors.Is` 可判定）。查询/扫描错误包装为
  `authn/store: query active workspace membership: %w`，不包含 DSN、ID 参数或连接串。
- `CanUseWorkspaceAPIKeys` 不执行 SQL、不读取 `WorkspaceAccess.db`。

### 10.4 Verifier 集成行为与错误表

`authn.APIKeyVerifier.Verify` 对 workspace-bound key（`api_keys.workspace_id` 非空）的调用顺序
（`internal/edge/authn/apikey.go`）：

| 顺序 | 检查 | 本包参与 | 结果/错误 |
| --- | --- | --- | --- |
| 1 | key 格式（默认/自定义 prefix） | 否 | 非法格式 → `ErrInvalidCredential` |
| 2 | `APIKeyStore.FindByKey`（真实 PG） | 否 | 未找到 → `ErrInvalidCredential`；查询错误也归一为 `ErrInvalidCredential` |
| 3 | `enabled` / `expires_at` | 否 | disabled → `ErrInvalidCredential`；expired → `ErrExpired` |
| 4 | agent-inbox scope 路径限制 | 否 | 越界 → `ErrForbidden` |
| 5 | workspace header 绑定（personal key 不可带 header；workspace key 不可跨 header workspace） | 否 | `ErrForbidden`，不会调用 WorkspaceAccess |
| 6 | `HasActiveWorkspaceMembership(ctx, record.UserID, keyWorkspace)` | 是（PG EXISTS） | false 或错误 → `ErrForbidden` |
| 7 | `CanUseWorkspaceAPIKeys(ctx, keyWorkspace)` | 是（常量 true） | 当前恒为 true；未来 false/错误 → `ErrForbidden` |
| 8 | last-used 异步回调 + `kernel.NewAPIKeyPrincipal` / `NewActor` | 否（`LastUsedUpdater` 由 688 store 实现） | 成功才触发异步 `UpdateLastUsed` |

测试中真实 `APIKeyStore` + 真实 `WorkspaceAccess` + `authn.APIKeyVerifier` + 捕获
`LastUsedUpdater` fake 共同验证：personal key、workspace key（活跃成员/无成员/软删/跨 workspace/
header 不匹配/无 header）、scopes 传递、disabled/expired 拦截、`CanUseWorkspaceAPIKeys` true
路径、拒绝场景不触发 last-used。

### 10.5 测试矩阵

无 skip；离线单元（`workspace_access_test.go`）+ 真实 PostgreSQL 17（`workspace_access_pg_test.go`，
复用 688 的 `TestMain` 临时库/migrate/fixture，退出 `DROP DATABASE ... WITH (FORCE)`）：

- 单元：`NewWorkspaceAccess(nil)` → `ErrNilDB`；参数化 SQL 片段与绑定参数顺序（`$1=userID`,
  `$2=workspaceID`）；true/false 映射；空/空白参数不查库；注入形状 ID 仅作绑定参数；DB 错误
  `%w` 包装且不泄漏 ID；canceled/deadline 传播；nil receiver；`CanUseWorkspaceAPIKeys` 对空串/
  缺失 workspace/已取消 context 恒 true 且零查询；零值 receiver 恒 true。
- PG 成员矩阵：活跃成员、软删（`deleted_at` 非 NULL）、缺失成员、跨 workspace、不存在
  workspace、workspace 被删除级联后 false、多成员、软删恢复为活跃、参数顺序互换返回 false、
  注入形状 ID 不影响数据或表、canceled/deadline。
- PG 权益：`CanUseWorkspaceAPIKeys` 对存在/不存在/空/空白/注入 workspace 与取消 context 恒
  `(true, nil)`。
- PG 错误脱敏：关闭的独立 `*sql.DB` 查询返回包装错误，断言不含 DSN/`postgres://`/bind ID。
- PG 并发与连接池：8 goroutine × 25 轮成员/权益并发查询，随后 100 轮重复查询，断言
  `InUse == 0` 且 `OpenConnections <= 8`。
- PG Verifier E2E：`TestAPIKeyVerifierWorkspaceAccessE2EPG` 覆盖 §10.4 顺序表与错误语义，
  并用记录型 wrapper 断言调用序列 `membership,entitlement`（personal/disabled/expired/header
  不匹配为 0 次调用，成员失败只调用 membership 且无 last-used）。

### 10.6 未实现（本包后续）

- `SessionStore`、`TicketStore`、OIDC verifier 持久化/JWKS 用户状态
  （L4B-1 已由 `internal/gateway/auth` 提供 SQL 适配与接线；本包保持 API Key/workspace
  职责边界，不重复实现）
- edge server / `cmd/lobe-core` / `main` 装配与注入（目前由后续装配层显式构造
  `NewAPIKeyStore` 与 `NewWorkspaceAccess` 并注入 `authn.APIKeyVerifier`）
- 按 workspace 的真实 API Key 权益/套餐开关（当前严格保持基线常量 true）
- API Key 签发/管理读写与 ConnectRPC 变更
