// Package assembly builds the runnable lobe-core edge process from a
// validated Config.
//
// New opens the PostgreSQL pool, derives the database/sql handle used by the
// delivered domain APIs, constructs authn and the edge ConnectRPC server,
// mounts every delivered ConnectRPC service, and composes the HTTP app with
// /healthz and the ComfyUI webapi route. Runtime owns the resources it creates
// and supports graceful shutdown through Serve.
//
// The assembly layer deliberately keeps missing or not-yet-delivered optional
// subsystems explicit:
//   - browser-session and OIDC sign-in authentication are disabled because
//     their stores/verifiers are not delivered; configuring OIDC fails startup.
//     OauthAppService and OauthHandoffService are mounted for client
//     configuration and one-time handoff storage, not sign-in.
//   - the LLM tracing payload store follows the baseline switch: S3 when
//     ENABLE_LLM_GENERATION_TRACING_S3=1, the local file store in development
//     (or when LOBE_CORE_TRACING_DIR is set), and disabled otherwise.
//   - Redis, the Rust worker, and external model providers are not contacted
//     during startup.
package assembly
