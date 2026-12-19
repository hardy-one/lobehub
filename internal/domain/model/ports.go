// Package model is the top-level bounded context package. Its ports.go file is the
// only cross-domain surface; other contexts must import this package instead of
// its api, app, or store subpackages.
package model

import (
	"context"
	"time"
)

// QuotaCheckRequest describes one model invocation evaluated by a QuotaChecker.
// The model runtime never reads or writes quota storage itself; other bounded
// contexts implement the port and import only this top-level package.
type QuotaCheckRequest struct {
	Provider    string
	Model       string
	UserID      string
	WorkspaceID string
}

// QuotaChecker is the cross-domain port called by the QuotaCheck middleware.
// Returning a non-nil error rejects the invocation before credentials are
// resolved or any network request is made.
type QuotaChecker interface {
	Check(ctx context.Context, req QuotaCheckRequest) error
}

// RateLimitRequest describes one model invocation evaluated by a RateLimiter.
type RateLimitRequest struct {
	Provider    string
	Model       string
	UserID      string
	WorkspaceID string
}

// RateLimiter is the cross-domain port called by the RateLimit middleware.
// Returning a non-nil error rejects the invocation before any HTTP request is
// issued.
type RateLimiter interface {
	Allow(ctx context.Context, req RateLimitRequest) error
}

// CredentialRequest describes the provider credential lookup performed by the
// KeyVaultsDecrypt middleware.
type CredentialRequest struct {
	Provider string
	Model    string
	UserID   string
	// EncryptedKeyVaults is the provider's encrypted keyVaults blob when the
	// caller already has it. The default resolver decrypts it with
	// platform/crypto.GetUserKeyVaults.
	EncryptedKeyVaults *string
}

// Credential is the provider credential understood by the runtime.
// Callers must never log it.
type Credential struct {
	// APIKey is the provider secret. It is placed into the auth header
	// selected by the provider manifest and is never logged or traced.
	APIKey string
	// AccessKeyID is the AWS access key identifier for Bedrock SigV4. It is
	// sensitive metadata and is never logged or traced.
	AccessKeyID string
	// SecretAccessKey is the AWS secret access key for Bedrock SigV4. Never
	// logged or traced.
	SecretAccessKey string
	// SessionToken is the optional AWS STS session token paired with
	// AccessKeyID and SecretAccessKey. Never logged or traced.
	SessionToken string
	// OAuthAccessToken is the GitHub OAuth access token used for Copilot token
	// exchange. Never logged or traced.
	OAuthAccessToken string
	// BearerToken is a cached GitHub Copilot bearer token. Never logged or
	// traced.
	BearerToken string
	// BearerTokenExpiresAt is the cached Copilot bearer token expiration. A
	// zero value means the cached token is not usable and must be exchanged.
	BearerTokenExpiresAt time.Time
	// BaseURL is the user/channel base URL override. It takes precedence over
	// provider defaults according to the documented baseURL priority.
	BaseURL string
	// AccessToken is the legacy provider Access Token secret (currently
	// Doubao Speech's legacy console credential). Never logged or traced.
	AccessToken string
	// AppID is the legacy provider App ID paired with AccessToken (Doubao
	// Speech). It is not a secret on its own but is only sent with its token.
	AppID string
	// Project is an optional provider project identifier (Vertex AI). It is
	// not a secret; when empty Vertex AI derives the project from the service
	// account credentials.
	Project string
	// Region is an optional provider region/location (Vertex AI keyVaults
	// `region`). It is not a secret and defaults to `global` for Vertex AI.
	Region string
	// AuthType is the ComfyUI keyVaults authentication mode
	// (`none`/`basic`/`bearer`/`custom`). It is not a secret.
	AuthType string
	// Username is the ComfyUI basic-auth username. It is not a secret.
	Username string
	// Password is the ComfyUI basic-auth password secret. Never log or trace it.
	Password string
	// CustomHeaders are the ComfyUI custom-auth headers. Their values are
	// secrets and are never logged or traced.
	CustomHeaders map[string]string
}

// CredentialResolver is the injectable cross-domain port used to resolve a
// provider credential. When no resolver is configured, the runtime falls back
// to decrypting CredentialRequest.EncryptedKeyVaults with platform/crypto.
type CredentialResolver interface {
	Resolve(ctx context.Context, req CredentialRequest) (Credential, error)
}

// TokenUsage mirrors protocol.Usage using only top-level types so other
// bounded contexts can implement UsageRecorder without importing protocol.
type TokenUsage struct {
	PromptTokens     int64
	CompletionTokens int64
	TotalTokens      int64
	CachedTokens     int64
	CacheWriteTokens int64
	ReasoningTokens  int64
}

// UsageOutcome describes how a model invocation ended.
type UsageOutcome string

const (
	// UsageOutcomeSuccess marks an invocation that finished without error.
	UsageOutcomeSuccess UsageOutcome = "success"
	// UsageOutcomeError marks an invocation that ended with a typed error,
	// including upstream HTTP, stream, SSRF, quota, or credentials failures.
	UsageOutcomeError UsageOutcome = "error"
	// UsageOutcomeCanceled marks an invocation whose context was canceled or
	// timed out.
	UsageOutcomeCanceled UsageOutcome = "canceled"
)

// UsageRecord is the asynchronous accounting record dispatched after a
// ProtocolInvoke stage ends. ErrorKind and ErrorType are string copies of the
// runtime error kind and normalized provider ErrorType.
type UsageRecord struct {
	Provider   string
	Model      string
	Protocol   string
	Usage      *TokenUsage
	Outcome    UsageOutcome
	ErrorKind  string
	ErrorType  string
	StatusCode int
	Duration   time.Duration
	// Attempt optionally attributes this record to a routed attempt created by
	// the RouterRuntime. It is nil for direct model runtime callers.
	Attempt *UsageAttempt
}

// UsageAttempt identifies the routed attempt that produced a UsageRecord.
// Metadata is cloned when the record is built so callers may reuse their map.
type UsageAttempt struct {
	RequestID   string
	AttemptID   string
	RuntimeID   string
	RouterID    string
	ChannelID   string
	OptionIndex int
	Metadata    map[string]any
}

// UsageRecorder is the cross-domain port called asynchronously exactly once
// after a ProtocolInvoke stage finishes (success, error, or cancellation).
// Errors returned by Record are logged in redacted form and never affect the
// invocation result.
type UsageRecorder interface {
	Record(ctx context.Context, record UsageRecord) error
}

// CloneMetadata returns a deep copy of request metadata so asynchronous
// accounting and attempt records cannot observe caller mutations.
func CloneMetadata(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = cloneMetadataValue(value)
	}
	return out
}

func cloneMetadataValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return CloneMetadata(typed)
	case map[string]string:
		if typed == nil {
			return nil
		}
		out := make(map[string]string, len(typed))
		for key, item := range typed {
			out[key] = item
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneMetadataValue(item)
		}
		return out
	case []string:
		return append([]string(nil), typed...)
	default:
		return value
	}
}
