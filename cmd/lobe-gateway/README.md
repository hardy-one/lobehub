# cmd/lobe-gateway

`lobe-gateway` 是有状态长连接进程：提供可断线续传事件总线、设备 WS/gRPC 隧道、
设备控制 API 与本地模型 LLM Relay。

## 启动

```bash
go build ./cmd/lobe-gateway
DATABASE_URL='<postgres-dsn>' \
KEY_VAULTS_SECRET='<base64-16/24/32-byte-key>' \
REDIS_URL='redis://127.0.0.1:6379' \
LOBE_GATEWAY_ADDR=127.0.0.1:8788 \
LOBE_GATEWAY_GRPC_ADDR=127.0.0.1:8789 \
./lobe-gateway
```

## 必填配置

- `DATABASE_URL`：PostgreSQL；用于 API Key、Browser Session、用户状态与设备权限；
- `REDIS_URL`：Redis Streams、显式在线票据与 LLM Relay 状态；
- `KEY_VAULTS_SECRET`：KeyVaults AES-GCM / API Key HMAC / LLM Relay lease 签名。

## 常用可选配置

| 变量 | 缺省 |
| --- | --- |
| `KEY_VAULTS_FALLBACK_SECRET` | 无 |
| `LOBE_GATEWAY_ADDR` | `:8788` |
| `LOBE_GATEWAY_GRPC_ADDR` | `:8789` |
| `LOBE_GATEWAY_SHUTDOWN_TIMEOUT` | `10s` |
| `LOBE_GATEWAY_HEARTBEAT_INTERVAL` | `15s` |
| `LOBE_GATEWAY_SUBSCRIBER_QUEUE` | `64` |
| `LOBE_GATEWAY_WS_READ_LIMIT` | `1048576` |
| `LOBE_GATEWAY_TRUSTED_PROXIES` | 无 |
| `ENABLE_OIDC` / `JWKS_KEY` | 关闭；开启时 JWKS 必填 |
| `OIDC_ISSUER` / `OIDC_AUDIENCES` | 无 / 无 |
| `AUTH_COOKIE_PREFIX` / `LOBE_GATEWAY_AUTH_COOKIE_SECURE` | Better Auth 默认 / false |
| `LOBE_GATEWAY_WEBHOOK_*` | 按平台可选，未配置平台拒绝验签 |

## 健康检查与停机

- `GET /healthz`：进程存活检查；
- `GET /readyz`：PostgreSQL 与 Redis 连通性检查，失败返回 503；
- `SIGINT` / `SIGTERM`：先关闭事件 hub 与设备连接，再在
  `LOBE_GATEWAY_SHUTDOWN_TIMEOUT` 内停止 HTTP 与 gRPC，最后释放 PostgreSQL/Redis。

完整协议、路由、Redis key 与权限规则见 `internal/gateway/README.md`。


## L4B-2 新增能力

`lobe-gateway` 现同时装配：

- Bot Gateway：`/api/agent/webhooks/{platform}/{appID}`（兼容无 appID）、10 平台 `BotAdapter`、Manager goroutine 托管与优雅停机、
  `BotGatewayService` / `BotInboundService` gRPC 契约（`BotInboundService` 地址由 `LOBE_GATEWAY_CORE_GRPC_ADDR` 配置）；
- Collab Room WS：`/api/collab/ws/{documentID}`、`/ws/collab/{documentID}`、`/api/collab/rooms`；增量更新经
  `WorkerService.ApplyCollabUpdates` gRPC 交 lobe-collab，Awareness/在线用户由 hub 广播；
- MCP 设备 stdio relay 与远程工具握手（`internal/gateway/mcpbridge`）；
- Tier 2/3 真实工具端口（HTTP runner 默认可由 `LOBE_GATEWAY_RUNNER_URL` 配置、device relay、HTTP+SSRF、动态审批与 parked ticket）。
