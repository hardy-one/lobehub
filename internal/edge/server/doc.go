// Package server assembles the edge ConnectRPC HTTP surface for lobe-core.
//
// The initial slice mounts the generated identity ResourcePermissionService
// and model LLMGenerationTracingService handlers, runs the edge authn layer
// before each mounted service, and injects the verified kernel.ActorContext
// into the request context. Authentication inputs are limited to HTTP method,
// path, query and headers (never the Connect request body), and only a
// verified outcome produced by the injected Authenticator is allowed to
// populate ActorContext.
package server
