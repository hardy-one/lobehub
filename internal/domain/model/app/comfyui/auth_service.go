package comfyui

import (
	"encoding/base64"
	"net/http"
	"sort"
	"strings"
)

// AuthType mirrors the ComfyUI key-vault authType union
// (packages/types/src/user/settings/keyVaults.ts:52-60).
type AuthType string

const (
	AuthTypeNone   AuthType = "none"
	AuthTypeBasic  AuthType = "basic"
	AuthTypeBearer AuthType = "bearer"
	AuthTypeCustom AuthType = "custom"
)

// CredentialType mirrors the credential `type` field consumed by
// @saintno/comfyui-sdk: "basic", "bearer_token" and "custom".
const (
	CredentialTypeBasic       = "basic"
	CredentialTypeBearerToken = "bearer_token"
	CredentialTypeCustom      = "custom"
)

// AuthOptions mirrors ComfyUIKeyVault for server-side authentication.
type AuthOptions struct {
	APIKey        string
	AuthType      AuthType
	BaseURL       string
	CustomHeaders map[string]string
	Password      string
	Username      string
}

// AuthCredentials mirrors the SDK credential union
// (comfyUIAuthService.ts:20-77). Secrets are never included in String output.
type AuthCredentials struct {
	Type     string            `json:"type"`
	Username string            `json:"username,omitempty"`
	Password string            `json:"-"`
	Token    string            `json:"-"`
	Headers  map[string]string `json:"-"`
}

// String redacts credential material for logs and errors.
func (c *AuthCredentials) String() string {
	if c == nil {
		return "<nil>"
	}
	return "AuthCredentials{type=" + c.Type + ", secrets=[REDACTED]}"
}

// GoString prevents %#v from leaking secrets.
func (c *AuthCredentials) GoString() string {
	return c.String()
}

// Clone returns a deep copy of the credentials.
func (c *AuthCredentials) Clone() *AuthCredentials {
	if c == nil {
		return nil
	}
	copied := *c
	copied.Headers = cloneStringMap(c.Headers)
	return &copied
}

// AuthService mirrors ComfyUIAuthService
// (apps/server/src/services/comfyui/core/comfyUIAuthService.ts:1-145).
//
// It validates the four auth modes (none/basic/bearer/custom), exposes the
// SDK-shaped credentials and creates the Authorization/custom headers used by
// direct HTTP requests. Credentials are copied on read and redacted from
// String output; validation errors never include secret values.
type AuthService struct {
	credentials *AuthCredentials
	authHeaders map[string]string
	secrets     []string
}

// NewAuthService validates options and builds a ComfyUI auth service.
func NewAuthService(options AuthOptions) (*AuthService, error) {
	authType := options.AuthType
	if authType == "" {
		authType = AuthTypeNone
	}

	if err := validateAuthOptions(authType, options); err != nil {
		return nil, err
	}

	service := &AuthService{}
	switch authType {
	case AuthTypeBasic:
		service.credentials = &AuthCredentials{
			Type:     CredentialTypeBasic,
			Username: options.Username,
			Password: options.Password,
		}
		service.authHeaders = map[string]string{
			"Authorization": BasicAuthHeader(options.Username, options.Password),
		}
		service.secrets = append(service.secrets,
			options.Password,
			BasicAuthHeader(options.Username, options.Password),
		)
	case AuthTypeBearer:
		service.credentials = &AuthCredentials{
			Type:  CredentialTypeBearerToken,
			Token: options.APIKey,
		}
		service.authHeaders = map[string]string{
			"Authorization": "Bearer " + options.APIKey,
		}
		service.secrets = append(service.secrets, options.APIKey, "Bearer "+options.APIKey)
	case AuthTypeCustom:
		service.credentials = &AuthCredentials{
			Type:    CredentialTypeCustom,
			Headers: cloneStringMap(options.CustomHeaders),
		}
		service.authHeaders = cloneStringMap(options.CustomHeaders)
		for _, value := range options.CustomHeaders {
			if value != "" {
				service.secrets = append(service.secrets, value)
			}
		}
	}
	return service, nil
}

func validateAuthOptions(authType AuthType, options AuthOptions) error {
	switch authType {
	case AuthTypeBasic:
		if options.Username == "" || options.Password == "" {
			return NewServicesError(
				"Basic authentication requires username and password",
				ServicesReasonInvalidArgs,
				map[string]any{"authType": string(authType)},
			)
		}
	case AuthTypeBearer:
		if options.APIKey == "" {
			return NewServicesError(
				"Bearer token authentication requires API key",
				ServicesReasonInvalidAuth,
				map[string]any{"authType": string(authType)},
			)
		}
	case AuthTypeCustom:
		if len(options.CustomHeaders) == 0 {
			return NewServicesError(
				"Custom authentication requires custom headers",
				ServicesReasonInvalidArgs,
				map[string]any{"authType": string(authType)},
			)
		}
		for key, value := range options.CustomHeaders {
			if strings.TrimSpace(key) == "" || !isSafeHeaderValue(value) {
				return NewServicesError(
					"Custom authentication headers are invalid",
					ServicesReasonInvalidArgs,
					map[string]any{"authType": string(authType)},
				)
			}
		}
	case AuthTypeNone, "":
		// No authentication.
	default:
		// The baseline switch falls through to "no credentials" for unknown
		// values; validation does not reject them.
	}
	return nil
}

func isSafeHeaderValue(value string) bool {
	if strings.ContainsAny(value, "\r\n\x00") {
		return false
	}
	return true
}

// BasicAuthHeader returns the Authorization header value for HTTP Basic auth.
// It is equivalent to `Basic ${btoa(username:password)}` used by the baseline.
func BasicAuthHeader(username, password string) string {
	encoded := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
	return "Basic " + encoded
}

// GetCredentials returns a copy of the SDK-shaped credentials, or nil when no
// authentication is configured.
func (s *AuthService) GetCredentials() *AuthCredentials {
	if s == nil {
		return nil
	}
	return s.credentials.Clone()
}

// GetAuthHeaders returns a copy of the authentication headers, or nil when no
// authentication is configured.
func (s *AuthService) GetAuthHeaders() map[string]string {
	if s == nil || len(s.authHeaders) == 0 {
		return nil
	}
	return cloneStringMap(s.authHeaders)
}

// MergeHeaders merges authentication headers over extra request headers.
// Authentication headers win case-insensitively so a caller cannot accidentally
// replace the configured Authorization/custom credentials. The returned map is
// always a fresh copy.
func (s *AuthService) MergeHeaders(extra map[string]string) map[string]string {
	merged := cloneStringMap(extra)
	if merged == nil {
		merged = make(map[string]string)
	}
	for _, key := range sortedStringKeys(s.authHeaders) {
		deleteHeaderCaseInsensitive(merged, key)
		merged[key] = s.authHeaders[key]
	}
	if len(merged) == 0 {
		return nil
	}
	return merged
}

// ApplyToHTTPHeader merges the authentication headers into dst, replacing any
// existing value for the same canonical header key.
func (s *AuthService) ApplyToHTTPHeader(dst http.Header) {
	if dst == nil || s == nil {
		return
	}
	for _, key := range sortedStringKeys(s.authHeaders) {
		dst.Set(key, s.authHeaders[key])
	}
}

// RedactText replaces every configured secret value in text with [REDACTED].
func (s *AuthService) RedactText(text string) string {
	if s == nil || text == "" || len(s.secrets) == 0 {
		return text
	}
	return redactTextValues(text, s.secrets...)
}

// RedactBytes applies RedactText to a byte slice.
func (s *AuthService) RedactBytes(data []byte) []byte {
	if len(data) == 0 {
		return data
	}
	return []byte(s.RedactText(string(data)))
}

// String redacts credential values for logs and errors.
func (s *AuthService) String() string {
	if s == nil {
		return "<nil>"
	}
	authType := string(AuthTypeNone)
	if s.credentials != nil {
		authType = s.credentials.Type
	}
	return "AuthService{authType=" + authType + ", credentials=[REDACTED]}"
}

// GoString prevents %#v from leaking secrets.
func (s *AuthService) GoString() string {
	return s.String()
}

func (s *AuthService) secretValues() []string {
	if s == nil {
		return nil
	}
	return append([]string(nil), s.secrets...)
}

func cloneStringMap(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func sortedStringKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func deleteHeaderCaseInsensitive(headers map[string]string, target string) {
	for key := range headers {
		if strings.EqualFold(key, target) {
			delete(headers, key)
		}
	}
}

func redactTextValues(text string, secrets ...string) string {
	if text == "" || len(secrets) == 0 {
		return text
	}
	seen := make(map[string]struct{}, len(secrets))
	filtered := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		if _, ok := seen[secret]; ok {
			continue
		}
		seen[secret] = struct{}{}
		filtered = append(filtered, secret)
	}
	// Replace longer secrets first so a token containing a shorter secret is
	// redacted completely.
	sort.Slice(filtered, func(i, j int) bool {
		return len(filtered[i]) > len(filtered[j])
	})
	for _, secret := range filtered {
		text = strings.ReplaceAll(text, secret, "[REDACTED]")
	}
	return text
}
