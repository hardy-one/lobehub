// Package middleware provides the HTTP middleware building blocks used by the
// edge ConnectRPC server: request id / traceparent propagation, structured
// access logging, panic recovery, in-memory token-bucket rate limiting and API
// key path-to-scope authorization.
//
// The package is transport-oriented and dependency-injected: it never opens a
// database connection, Redis connection or outbound socket, and time and log
// outputs are injectable for deterministic tests. Access and panic logs never
// include request bodies, headers, credentials or actor identities, the
// token-bucket map is bounded, and unknown scope paths fail closed.
package middleware
