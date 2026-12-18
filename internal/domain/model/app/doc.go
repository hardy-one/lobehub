// Package app implements the model runtime: provider manifest assembly and
// the fixed middleware chain
//
//	Tracing -> QuotaCheck -> KeyVaultsDecrypt -> SSRFGuard -> RateLimit ->
//	ProtocolInvoke -> UsageExtract & AsyncRecord
//
// The package owns no storage and no networking policy of its own. Quota,
// rate limiting, credential resolution, and usage recording are injected
// through the cross-domain ports in the top-level model package; SSRF
// enforcement and tracing use platform/ssrf and platform/telemetry.
//
// See README.md for assembly precedence, chain short-circuit contracts,
// baseline file:line references, and known gaps.
package app
