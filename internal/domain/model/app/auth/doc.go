// Package auth implements provider authentication schemes for the model
// runtime. It owns provider credential parsing, AWS SigV4 signing, Google
// Vertex token acquisition/refresh, and GitHub Copilot token exchange.
//
// The package performs no logging. Credentials and exchanged tokens are never
// included in error messages.
package auth
