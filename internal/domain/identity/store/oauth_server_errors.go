package store

import "errors"

// OAuth/OIDC authorization-server persistence sentinels. They are returned
// wrapped with the failing operation, never with SQL text or bound values.
var (
	// ErrOAuthClientUnavailable matches a missing client, a client outside the
	// actor scope, or a confidential client whose secret has not been issued.
	ErrOAuthClientUnavailable = errors.New("identity/store: oauth client unavailable")
	// ErrOAuthClientDisabled matches a scoped client whose enabled column is
	// explicitly false.
	ErrOAuthClientDisabled = errors.New("identity/store: oauth client disabled")
	// ErrOAuthArtifactNotFound matches a missing or out-of-scope artifact row.
	ErrOAuthArtifactNotFound = errors.New("identity/store: oauth artifact not found")
	// ErrOAuthArtifactExpired matches an artifact whose expires_at <= clock.
	ErrOAuthArtifactExpired = errors.New("identity/store: oauth artifact expired")
	// ErrOAuthCodeReused matches an authorization code consumed more than once.
	ErrOAuthCodeReused = errors.New("identity/store: authorization code reuse detected")
	// ErrOAuthRefreshTokenReused matches a consumed refresh token presented
	// after the baseline 180-second retry grace period.
	ErrOAuthRefreshTokenReused = errors.New("identity/store: refresh token reuse detected")
	// ErrOAuthDeviceCodeNotApproved matches consumption of a pending device code.
	ErrOAuthDeviceCodeNotApproved = errors.New("identity/store: device code has not been approved")
	// ErrOAuthDeviceCodeDenied matches approval/consumption of a denied code.
	ErrOAuthDeviceCodeDenied = errors.New("identity/store: device code was denied")
	// ErrOAuthDeviceCodeAlreadyApproved matches re-approval or denial of an
	// already approved device code.
	ErrOAuthDeviceCodeAlreadyApproved = errors.New("identity/store: device code already approved")
	// ErrOAuthDeviceCodeReused matches a device code consumed more than once.
	ErrOAuthDeviceCodeReused = errors.New("identity/store: device code reuse detected")
)
