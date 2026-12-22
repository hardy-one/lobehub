# platform/redis

`internal/platform/redis` owns the Redis connection manager (`Manager`), scope/key
prefixing (`ScopedClient`), circuit breaker and the 38 baseline domain packages
mirroring `apps/server/src/services/redis/index.ts`. Domain code must use this
package or a domain subpackage instead of importing `go-redis` directly
(enforced by the `domain-no-direct-redis` depguard rule).

## L4A-3 runtime additions

L4A-3 adds four runtime subpackages plus transport primitives on `ScopedClient`:

| Package | Keys / channels | Purpose |
| --- | --- | --- |
| `agentstate` | `agent_runtime_state:<op>`, `agent_runtime_meta:<op>`, `agent_runtime_interrupt:<op>`, `agent_runtime_queued_messages:<op>` | Redis `AgentStateManager`: hot `AgentState` JSON blob, metadata hash, interrupt marker, queued user messages. Default TTL 2h (mirrors Node `DEFAULT_TTL`). |
| `agentstream` | `agent_runtime_stream:<stream_id>`, `agent_runtime_stream_seq:<stream_id>` | Redis Streams producer/replay for `common.v1.StreamEnvelope`. A Lua script atomically increments `seq_id`, builds the `StreamEnvelope` JSON (`stream_id`, `seq_id`, `emitted_at`, optional `error` payload) and `XADD`s one entry with `type`, `event`, `operation_id`, `step_index`, `data`, `envelope`. Replay filters `seq_id > after_seq` in ascending order. Default retention 2h. |
| `agentabort` | Pub/Sub channel `abort:<operation_id>` | Abort broadcast (`reason`, `canResume`, metadata). `AgentRuntime` workers subscribe and cancel the upstream LLM/tool context immediately. Channels use the `AgentRuntimePrefix` in tests so isolated runs never leak to the production channel. |
| `agentlease` | `operation_lease:<operation_id>` | Redis fast-path operation lock mirroring the authoritative PostgreSQL `operation_leases` fencing token. Acquire is `SET NX PX`, renew/release are compare-and-delete Lua scripts keyed by `(owner, fencing_token)`. |

`ScopedClient` gained `XAdd`, `XRange`, `XLen`, `Publish`, `Subscribe`/`PubSub`
transport primitives (streams and Pub/Sub) so domain packages stay within the
platform/redis boundary. The PostgreSQL lease remains authoritative for fencing:
a worker that lost its PG lease/token cannot commit state even if a stale Redis
key exists.

## StreamEnvelope contract

The envelope reuses `proto/lobehub/common/v1/common.proto`
`StreamEnvelope` — no duplicate envelope message is defined. Each Redis Streams
entry stores:

- `stream_id`, `seq_id` (monotonic uint64 per stream), `emitted_at` (RFC3339Nano)
- `envelope`: proto3 JSON of `lobehub.common.v1.StreamEnvelope`
- `type`, `event`, `operation_id`, `step_index`, `data` (JSON)
- for error events: `error` oneof payload (`code`, `message`, `trace_id`)

Consumers resume with `Replay(ctx, streamID, lastSeqID, limit)`.
