package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
)

// resolveCredentialValues implements the shared KeyVaultsDecrypt resolution
// used by the chat Invoker and the image/speech/video generators: injected
// resolver first, otherwise platform/crypto decryption of EncryptedKeyVaults,
// then inline credential overrides applied field by field. A non-empty prefix
// identifies the failure stage and cause carries the underlying error.
func resolveCredentialValues(
	ctx context.Context,
	resolver model.CredentialResolver,
	logger *slog.Logger,
	request model.CredentialRequest,
	inline model.Credential,
) (model.Credential, error, string) {
	cred := model.Credential{}
	switch {
	case resolver != nil:
		resolved, err := resolver.Resolve(ctx, request)
		if err != nil {
			return model.Credential{}, err, "credential resolver failed"
		}
		cred = resolved
	case request.EncryptedKeyVaults != nil && *request.EncryptedKeyVaults != "":
		vaults, err := crypto.GetUserKeyVaultsWithLogger(
			request.EncryptedKeyVaults,
			request.UserID,
			logger,
		)
		if err != nil {
			return model.Credential{}, err, "key vaults decryption failed"
		}
		cred.APIKey = stringFromVaults(vaults, "apiKey")
		cred.AccessKeyID = stringFromVaults(vaults, "accessKeyId")
		cred.SecretAccessKey = stringFromVaults(vaults, "secretAccessKey")
		cred.SessionToken = stringFromVaults(vaults, "sessionToken")
		cred.OAuthAccessToken = stringFromVaults(vaults, "oauthAccessToken")
		cred.BearerToken = stringFromVaults(vaults, "bearerToken")
		cred.BearerTokenExpiresAt = timeFromVaultsMillis(vaults, "bearerTokenExpiresAt")
		cred.AccessToken = stringFromVaults(vaults, "accessToken")
		cred.AppID = stringFromVaults(vaults, "appId")
		cred.BaseURL = firstNonEmptyString(
			stringFromVaults(vaults, "baseURL"),
			stringFromVaults(vaults, "endpoint"),
		)
		cred.Project = stringFromVaults(vaults, "project")
		cred.Region = stringFromVaults(vaults, "region")
		cred.AuthType = stringFromVaults(vaults, "authType")
		cred.Username = stringFromVaults(vaults, "username")
		cred.Password = stringFromVaults(vaults, "password")
		cred.CustomHeaders = stringMapFromVaults(vaults, "customHeaders")
	}

	if inline.APIKey != "" {
		cred.APIKey = inline.APIKey
	}
	if inline.AccessKeyID != "" {
		cred.AccessKeyID = inline.AccessKeyID
	}
	if inline.SecretAccessKey != "" {
		cred.SecretAccessKey = inline.SecretAccessKey
	}
	if inline.SessionToken != "" {
		cred.SessionToken = inline.SessionToken
	}
	if inline.OAuthAccessToken != "" {
		cred.OAuthAccessToken = inline.OAuthAccessToken
	}
	if inline.BearerToken != "" {
		cred.BearerToken = inline.BearerToken
	}
	if !inline.BearerTokenExpiresAt.IsZero() {
		cred.BearerTokenExpiresAt = inline.BearerTokenExpiresAt
	}
	if inline.AccessToken != "" {
		cred.AccessToken = inline.AccessToken
	}
	if inline.AppID != "" {
		cred.AppID = inline.AppID
	}
	if inline.BaseURL != "" {
		cred.BaseURL = inline.BaseURL
	}
	if inline.Project != "" {
		cred.Project = inline.Project
	}
	if inline.Region != "" {
		cred.Region = inline.Region
	}
	if inline.AuthType != "" {
		cred.AuthType = inline.AuthType
	}
	if inline.Username != "" {
		cred.Username = inline.Username
	}
	if inline.Password != "" {
		cred.Password = inline.Password
	}
	if len(inline.CustomHeaders) > 0 {
		copied := make(map[string]string, len(inline.CustomHeaders))
		for name, value := range inline.CustomHeaders {
			copied[name] = value
		}
		cred.CustomHeaders = copied
	}
	return cred, nil, ""
}

func (state *invokeState) secretValues() []string {
	if state == nil {
		return nil
	}
	values := append([]string(nil), state.requestSecrets...)
	values = append(values, credentialSecrets(state.credentials)...)
	values = append(values, credentialSecrets(state.input.Credentials)...)
	return values
}

func (state *invokeState) captureRequestSecrets(request *http.Request) {
	if state == nil || request == nil {
		return
	}
	secretHeaders := []string{
		"Authorization",
		"X-Amz-Security-Token",
		"X-Goog-Api-Key",
		"X-Api-Key",
		"Api-Key",
	}
	for _, name := range secretHeaders {
		value := strings.TrimSpace(request.Header.Get(name))
		if value == "" {
			continue
		}
		state.requestSecrets = append(state.requestSecrets, value)
		for _, prefix := range []string{"Bearer ", "Token "} {
			if strings.HasPrefix(value, prefix) && len(value) > len(prefix) {
				state.requestSecrets = append(state.requestSecrets, strings.TrimSpace(value[len(prefix):]))
			}
		}
	}
}

func credentialSecrets(cred model.Credential) []string {
	values := make([]string, 0, 9+len(cred.CustomHeaders))
	values = append(values,
		cred.APIKey,
		cred.AccessKeyID,
		cred.SecretAccessKey,
		cred.SessionToken,
		cred.OAuthAccessToken,
		cred.BearerToken,
		cred.AccessToken,
		cred.Password,
	)
	for _, value := range cred.CustomHeaders {
		values = append(values, value)
	}
	return values
}

func stringFromVaults(values map[string]any, key string) string {
	raw, ok := values[key]
	if !ok {
		return ""
	}
	text, ok := raw.(string)
	if !ok {
		return ""
	}
	return text
}

func timeFromVaultsMillis(values map[string]any, key string) time.Time {
	raw, ok := values[key]
	if !ok || raw == nil {
		return time.Time{}
	}
	var millis int64
	switch value := raw.(type) {
	case float64:
		millis = int64(value)
	case int64:
		millis = value
	case json.Number:
		parsed, err := value.Int64()
		if err != nil {
			return time.Time{}
		}
		millis = parsed
	case string:
		trimmed := strings.TrimSpace(value)
		if parsed, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			millis = parsed
		} else if parsedFloat, err := strconv.ParseFloat(trimmed, 64); err == nil {
			millis = int64(parsedFloat)
		} else {
			return time.Time{}
		}
	default:
		return time.Time{}
	}
	if millis <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(millis).UTC()
}

// stringMapFromVaults extracts a map[string]string field (for example the
// ComfyUI keyVaults `customHeaders`) from decrypted KeyVaults. Non-string
// entries are ignored rather than stringified so malformed vault payloads
// cannot inject unintended header values.
func stringMapFromVaults(values map[string]any, key string) map[string]string {
	raw, ok := values[key]
	if !ok || raw == nil {
		return nil
	}
	source, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(source))
	for name, item := range source {
		value, isString := item.(string)
		if !isString {
			continue
		}
		out[name] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
