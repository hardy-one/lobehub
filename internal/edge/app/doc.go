// Package app composes the edge HTTP surface for lobe-core.
//
// App is a thin, immutable HTTP mux over caller-injected handlers: the
// ConnectRPC edge server handler, an optional ComfyUI webapi handler and a
// built-in GET /healthz endpoint. It never constructs database, authn or
// domain services itself and never reads, rewrites or buffers a request body.
//
// Routing precedence is exact health path, exact ComfyUI webapi path, exact
// ExtraRoutes entries and finally the required Connect handler as the root
// fallback (so Connect owns its generated /lobehub.v1... service paths and
// every unknown path reaches its own 404 response).
package app
