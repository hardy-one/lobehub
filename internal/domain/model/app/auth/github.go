package auth

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// GitHubConfig describes the resolved GitHub Copilot authentication setup.
type GitHubConfig struct {
	Applier Applier
}

// GitHub resolves GitHub Copilot credentials. A cached bearer token is reused
// only while it has more than five minutes remaining, matching the baseline
// eager-refresh window. Otherwise OAuthAccessToken, then APIKey, is exchanged
// for a Copilot bearer token.
func (m *Manager) GitHub(cred model.Credential) (GitHubConfig, error) {
	now := m.clock()
	bearerToken := strings.TrimSpace(cred.BearerToken)
	if bearerToken != "" &&
		!cred.BearerTokenExpiresAt.IsZero() &&
		now.Before(cred.BearerTokenExpiresAt.Add(-tokenRefreshLeeway)) {
		return GitHubConfig{Applier: bearerApplier(bearerToken)}, nil
	}

	githubToken := strings.TrimSpace(cred.OAuthAccessToken)
	if githubToken == "" {
		githubToken = strings.TrimSpace(cred.APIKey)
	}
	if githubToken == "" {
		return GitHubConfig{}, missing(
			providers.ErrorInvalidGitHubCopilotToken,
			"GitHub token is required",
		)
	}

	tokenURL := m.githubURL()
	cacheKey := tokenCacheKey("github", githubToken, tokenURL)
	return GitHubConfig{
		Applier: ApplierFunc(func(ctx context.Context, req *http.Request) error {
			token, err := m.cachedToken(
				ctx,
				cacheKey,
				func(ctx context.Context) (string, time.Time, error) {
					return m.exchangeGitHubToken(ctx, githubToken)
				},
			)
			if err != nil {
				return err
			}
			return bearerApplier(token).Apply(ctx, req)
		}),
	}, nil
}

func (m *Manager) exchangeGitHubToken(
	ctx context.Context,
	githubToken string,
) (string, time.Time, error) {
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		m.githubURL(),
		nil,
	)
	if err != nil {
		return "", time.Time{}, invalid(
			providers.ErrorProviderBiz,
			"failed to build GitHub token exchange request",
			0,
			nil,
		)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Token "+githubToken)
	request.Header.Set("User-Agent", UserAgent)

	response, err := m.do(ctx, request)
	if err != nil {
		return "", time.Time{}, invalid(
			providers.ErrorProviderBiz,
			"GitHub token exchange failed",
			0,
			err,
		)
	}
	payload, readErr := m.readBody(response)
	if readErr != nil {
		return "", time.Time{}, invalid(
			providers.ErrorProviderBiz,
			"GitHub token exchange failed",
			response.StatusCode,
			readErr,
		)
	}
	if response.StatusCode == http.StatusUnauthorized {
		return "", time.Time{}, invalid(
			providers.ErrorInvalidGitHubCopilotToken,
			"Invalid GitHub Personal Access Token",
			response.StatusCode,
			nil,
		)
	}
	if response.StatusCode == http.StatusForbidden {
		return "", time.Time{}, invalid(
			providers.ErrorPermissionDenied,
			"No GitHub Copilot subscription or access denied",
			response.StatusCode,
			nil,
		)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", time.Time{}, exchangeHTTPError(
			providers.ErrorProviderBiz,
			response.StatusCode,
			"Token exchange failed",
		)
	}

	var parsed struct {
		Token     string `json:"token"`
		ExpiresAt int64  `json:"expires_at"`
	}
	if err := decodeTokenJSON(payload, &parsed); err != nil ||
		strings.TrimSpace(parsed.Token) == "" ||
		parsed.ExpiresAt <= 0 {
		return "", time.Time{}, invalid(
			providers.ErrorProviderBiz,
			"Invalid token response format",
			response.StatusCode,
			nil,
		)
	}
	return strings.TrimSpace(parsed.Token), time.Unix(parsed.ExpiresAt, 0).UTC(), nil
}
