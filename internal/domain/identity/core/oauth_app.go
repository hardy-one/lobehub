package core

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

// OIDC client configuration limits mirror packages/utils/src/oauthApp.ts and
// apps/server/src/routers/lambda/oauthApp.ts.
const (
	// OAuthAppTypeDevice mirrors the baseline `device` app type.
	OAuthAppTypeDevice = "device"
	// OAuthAppTypeWeb mirrors the baseline `web` app type.
	OAuthAppTypeWeb = "web"

	// OAuthMaxRedirectURIs mirrors MAX_OAUTH_REDIRECT_URIS.
	OAuthMaxRedirectURIs = 20
	// OAuthMaxRedirectURILength mirrors the zod max(2000) per redirect URI.
	OAuthMaxRedirectURILength = 2000
	// OAuthMaxNameLength mirrors the oauthApp zod name max(64).
	OAuthMaxNameLength = 64
	// OAuthMaxDescriptionLength mirrors the oauthApp zod description max(500).
	OAuthMaxDescriptionLength = 500
	// OAuthMaxLogoURILength mirrors the oauthApp zod logoUri max(2048).
	OAuthMaxLogoURILength = 2048
	// OAuthMaxScopes mirrors MAX_OAUTH_APP_SCOPES.
	OAuthMaxScopes = 64
	// OAuthMaxScopeLength mirrors the zod scope max(64).
	OAuthMaxScopeLength = 64

	// OAuthAPIFullAccessScope is the API key full-access wildcard, which is
	// never a valid OAuth scope.
	OAuthAPIFullAccessScope = "*"
)

// oidcAppScopes mirrors OIDC_APP_SCOPES in oauthApp.ts.
var oidcAppScopes = map[string]struct{}{
	"openid":         {},
	"profile":        {},
	"email":          {},
	"offline_access": {},
}

// Sentinel validation errors for OIDC client configuration. Callers map them
// to InvalidArgument without exposing internal detail.
var (
	ErrOAuthAppNameRequired        = errors.New("oauth app name is required")
	ErrOAuthAppNameTooLong         = errors.New("oauth app name is too long")
	ErrOAuthAppDescriptionTooLong  = errors.New("oauth app description is too long")
	ErrOAuthAppLogoURIInvalid      = errors.New("logoUri.notWebUrl")
	ErrOAuthAppTypeInvalid         = errors.New("oauth app type is invalid")
	ErrOAuthAppTooManyRedirectURIs = errors.New("redirectUris.tooMany")
	ErrOAuthAppRedirectURITooLong  = errors.New("redirectUri.tooLong")
	ErrOAuthAppRedirectURIRequired = errors.New("redirectUri.required")
	ErrOAuthAppRedirectURIInvalid  = errors.New("redirectUri.invalid")
	ErrOAuthAppTooManyScopes       = errors.New("scope.tooMany")
	ErrOAuthAppScopeTooLong        = errors.New("scope.tooLong")
	ErrOAuthAppScopeRequired       = errors.New("scope.required")
	ErrOAuthAppScopeNotAllowed     = errors.New("scope.notAllowed")
	ErrOAuthAppScopeAPIDisabled    = errors.New("scope.apiScopesDisabled")
)

// RedirectURIIssue mirrors the baseline RedirectUriIssue union.
type RedirectURIIssue string

const (
	RedirectURIIssueMalformed   RedirectURIIssue = "malformed"
	RedirectURIIssueInsecure    RedirectURIIssue = "insecure"
	RedirectURIIssueFragment    RedirectURIIssue = "fragment"
	RedirectURIIssueCredentials RedirectURIIssue = "credentials"
	RedirectURIIssueWildcard    RedirectURIIssue = "wildcard"
)

// RedirectURIError reports why a redirect URI was rejected without echoing
// the submitted URI.
type RedirectURIError struct {
	Issue RedirectURIIssue
}

func (e *RedirectURIError) Error() string {
	return "redirectUri." + string(e.Issue)
}

func (e *RedirectURIError) Unwrap() error { return ErrOAuthAppRedirectURIInvalid }

// ValidateOAuthAppType normalizes an optional app type; empty selects device.
func ValidateOAuthAppType(value string) (string, error) {
	switch value {
	case "", OAuthAppTypeDevice:
		return OAuthAppTypeDevice, nil
	case OAuthAppTypeWeb:
		return OAuthAppTypeWeb, nil
	default:
		return "", ErrOAuthAppTypeInvalid
	}
}

// ValidateOAuthAppName mirrors the oauthApp zod name rule: non-empty and at
// most 64 characters.
func ValidateOAuthAppName(name string) error {
	if name == "" {
		return ErrOAuthAppNameRequired
	}
	if utf8.RuneCountInString(name) > OAuthMaxNameLength {
		return ErrOAuthAppNameTooLong
	}
	return nil
}

// ValidateOAuthAppDescription mirrors the zod description max(500). Nil means
// the description is omitted.
func ValidateOAuthAppDescription(description *string) error {
	if description == nil {
		return nil
	}
	if utf8.RuneCountInString(*description) > OAuthMaxDescriptionLength {
		return ErrOAuthAppDescriptionTooLong
	}
	return nil
}

// ValidateOAuthAppLogoURI mirrors logoUriSchema: at most 2048 characters and
// an absolute http(s) URL.
func ValidateOAuthAppLogoURI(logoURI *string) error {
	if logoURI == nil {
		return nil
	}
	if utf8.RuneCountInString(*logoURI) > OAuthMaxLogoURILength {
		return ErrOAuthAppLogoURIInvalid
	}
	parsed, err := url.Parse(*logoURI)
	if err != nil || parsed.Host == "" {
		return ErrOAuthAppLogoURIInvalid
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return ErrOAuthAppLogoURIInvalid
	}
	return nil
}

// ValidateRedirectURI mirrors validateRedirectUri in packages/utils/src/oauthApp.ts.
func ValidateRedirectURI(input string) *RedirectURIError {
	value := strings.TrimSpace(input)
	if strings.Contains(value, "*") {
		return &RedirectURIError{Issue: RedirectURIIssueWildcard}
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return &RedirectURIError{Issue: RedirectURIIssueMalformed}
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return &RedirectURIError{Issue: RedirectURIIssueInsecure}
	}
	if parsed.Scheme == "http" && !isLoopbackHost(parsed.Hostname()) {
		return &RedirectURIError{Issue: RedirectURIIssueInsecure}
	}
	if parsed.Fragment != "" {
		return &RedirectURIError{Issue: RedirectURIIssueFragment}
	}
	if parsed.User != nil {
		return &RedirectURIError{Issue: RedirectURIIssueCredentials}
	}
	return nil
}

func isLoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1", "[::1]":
		return true
	default:
		return false
	}
}

// NormalizeRedirectURIs mirrors normalizeRedirectUris: trims, drops blanks
// and de-duplicates while preserving order.
func NormalizeRedirectURIs(input []string) []string {
	seen := make(map[string]struct{}, len(input))
	out := make([]string, 0, len(input))
	for _, item := range input {
		value := strings.TrimSpace(item)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

// NormalizeAndValidateRedirectURIs applies the oauthApp zod redirectUris
// schema: at most 20 entries, each at most 2000 characters, normalized, at
// least one entry, and every entry valid.
func NormalizeAndValidateRedirectURIs(input []string) ([]string, error) {
	if len(input) > OAuthMaxRedirectURIs {
		return nil, ErrOAuthAppTooManyRedirectURIs
	}
	for _, item := range input {
		if utf8.RuneCountInString(item) > OAuthMaxRedirectURILength {
			return nil, ErrOAuthAppRedirectURITooLong
		}
	}
	normalized := NormalizeRedirectURIs(input)
	if len(normalized) == 0 {
		return nil, ErrOAuthAppRedirectURIRequired
	}
	for _, uri := range normalized {
		if issue := ValidateRedirectURI(uri); issue != nil {
			return nil, issue
		}
	}
	return normalized, nil
}

// NormalizeAndValidateOAuthScopes applies the oauthApp scopes schema. The
// isValidAPIKeyScope predicate is supplied by the app layer (the API key scope
// catalog lives there), keeping core free of app imports.
func NormalizeAndValidateOAuthScopes(
	input []string,
	apiScopesEnabled bool,
	isValidAPIKeyScope func(string) bool,
) ([]string, error) {
	if len(input) > OAuthMaxScopes {
		return nil, ErrOAuthAppTooManyScopes
	}
	for _, item := range input {
		if utf8.RuneCountInString(item) > OAuthMaxScopeLength {
			return nil, ErrOAuthAppScopeTooLong
		}
	}
	seen := make(map[string]struct{}, len(input))
	normalized := make([]string, 0, len(input))
	for _, item := range input {
		value := strings.TrimSpace(item)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	if len(normalized) == 0 {
		return nil, ErrOAuthAppScopeRequired
	}
	for _, scope := range normalized {
		if _, ok := oidcAppScopes[scope]; ok {
			continue
		}
		isAPIScope := scope != OAuthAPIFullAccessScope &&
			isValidAPIKeyScope != nil && isValidAPIKeyScope(scope)
		if isAPIScope {
			if apiScopesEnabled {
				continue
			}
			return nil, ErrOAuthAppScopeAPIDisabled
		}
		return nil, ErrOAuthAppScopeNotAllowed
	}
	return normalized, nil
}

// DefaultOAuthScopes mirrors DEFAULT_SCOPES in OidcClientModel.
func DefaultOAuthScopes() []string {
	return []string{"openid", "profile", "email", "offline_access"}
}

// DeviceOAuthGrants mirrors DEVICE_FLOW_GRANTS in OidcClientModel.
func DeviceOAuthGrants() []string {
	return []string{"urn:ietf:params:oauth:grant-type:device_code", "refresh_token"}
}

// WebOAuthGrants mirrors WEB_FLOW_GRANTS in OidcClientModel.
func WebOAuthGrants() []string {
	return []string{"authorization_code", "refresh_token"}
}

// IsConfidentialOAuthClient reports whether an OIDC client stores a secret.
// Mirrors the baseline `tokenEndpointAuthMethod?.startsWith('client_secret')`
// check that gates rotateSecret.
func IsConfidentialOAuthClient(tokenEndpointAuthMethod *string) bool {
	if tokenEndpointAuthMethod == nil {
		return false
	}
	return strings.HasPrefix(*tokenEndpointAuthMethod, "client_secret")
}

// HasOAuthGrant reports whether grants contains grant.
func HasOAuthGrant(grants []string, grant string) bool {
	for _, item := range grants {
		if item == grant {
			return true
		}
	}
	return false
}

// IsMachineOAuthClient reports whether the client carries the
// client_credentials grant, which is gated to its creator in the baseline.
func IsMachineOAuthClient(grants []string) bool {
	return HasOAuthGrant(grants, "client_credentials")
}

// FormatOAuthScopeError renders a public validation message for an OAuth scope
// failure without echoing the submitted scope.
func FormatOAuthScopeError(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("invalid oauth scope: %s", err.Error())
}
