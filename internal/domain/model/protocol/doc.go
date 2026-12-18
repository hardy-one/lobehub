// Package protocol defines the normalized streaming event model, request
// construction helpers, HTTP error mapping, and Server-Sent Events reader shared
// by the model protocol adapters.
//
// Each adapter (for example openaichat and openairesponses) converts its
// provider-specific stream into the sealed Event set in this package. Consumers
// can switch on concrete event values such as TextDelta, ReasoningDelta,
// ToolCallDelta, Usage, Done, and Error without depending on a vendor wire
// format.
package protocol
