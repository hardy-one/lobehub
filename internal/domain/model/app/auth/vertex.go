package auth

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

const (
	vertexDefaultBaseURL  = "https://aiplatform.googleapis.com"
	vertexDefaultLocation = "global"
	vertexAPIVersion      = "v1beta1"
	vertexScope           = "https://www.googleapis.com/auth/cloud-platform"
)

var (
	vertexLocationPattern = regexp.MustCompile(`^[a-z0-9-]+$`)
	vertexProjectPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// VertexConfig describes the resolved Vertex AI authentication and routing
// setup.
type VertexConfig struct {
	Project         string
	Location        string
	DefaultBaseURL  string
	ModelPathPrefix string
	APIVersion      string
	Applier         Applier
}

// Vertex resolves Vertex AI credentials and endpoint routing. Explicit access
// tokens bypass token exchange. Service-account JSON from the invocation uses
// the baseline user-credential path; server-side ADC supports service_account,
// authorized_user, and external_account (file/URL subject token sources).
func (m *Manager) Vertex(cred model.Credential) (VertexConfig, error) {
	accessToken := strings.TrimSpace(cred.AccessToken)
	apiKey := strings.TrimSpace(cred.APIKey)

	var (
		googleCred *googleCredential
		err        error
	)
	switch {
	case apiKey != "":
		googleCred, err = parseUserVertexServiceAccount(apiKey)
	case accessToken == "":
		googleCred, err = m.loadVertexADC()
	}
	if err != nil {
		return VertexConfig{}, err
	}
	if accessToken == "" && googleCred == nil {
		return VertexConfig{}, missing(
			providers.ErrorInvalidVertexCredentials,
			"Vertex AI credentials are missing",
		)
	}

	project := strings.TrimSpace(cred.Project)
	if project == "" && googleCred != nil {
		project = googleCred.project()
	}
	if project == "" {
		project = m.vertexProject
	}
	if project == "" ||
		!vertexProjectPattern.MatchString(project) ||
		strings.Contains(project, "..") {
		return VertexConfig{}, invalid(
			providers.ErrorInvalidVertexCredentials,
			"Vertex AI project is required or invalid",
			0,
			nil,
		)
	}

	location := strings.TrimSpace(cred.Region)
	if location == "" {
		location = m.vertexLocation
	}
	if location == "" {
		location = vertexDefaultLocation
	}
	if !vertexLocationPattern.MatchString(location) {
		return VertexConfig{}, invalid(
			providers.ErrorInvalidVertexCredentials,
			"Invalid VertexAI region",
			0,
			nil,
		)
	}

	config := VertexConfig{
		Project:         project,
		Location:        location,
		DefaultBaseURL:  VertexDefaultBaseURL(location),
		ModelPathPrefix: "projects/" + project + "/locations/" + location + "/publishers/google",
		APIVersion:      vertexAPIVersion,
	}
	if accessToken != "" {
		config.Applier = bearerApplier(accessToken)
		return config, nil
	}

	tokenURL := m.vertexTokenURLFor(googleCred)
	cacheKey := tokenCacheKey("vertex", googleCred.rawJSON, tokenURL)
	config.Applier = ApplierFunc(func(ctx context.Context, req *http.Request) error {
		token, err := m.cachedToken(
			ctx,
			cacheKey,
			func(ctx context.Context) (string, time.Time, error) {
				return m.fetchGoogleToken(ctx, googleCred, tokenURL)
			},
		)
		if err != nil {
			return err
		}
		return bearerApplier(token).Apply(ctx, req)
	})
	return config, nil
}

// VertexDefaultBaseURL returns the baseline Vertex AI host for a location.
func VertexDefaultBaseURL(location string) string {
	switch location {
	case "", "global":
		return vertexDefaultBaseURL
	case "us", "eu":
		return "https://aiplatform." + location + ".rep.googleapis.com"
	default:
		return "https://" + location + "-aiplatform.googleapis.com"
	}
}

func (m *Manager) vertexTokenURLFor(cred *googleCredential) string {
	if cred != nil && cred.Type == googleExternalAccountType {
		if m != nil && m.vertexTokenURL != "" {
			return m.vertexTokenURL
		}
		if cred.TokenURL != "" {
			return cred.TokenURL
		}
		return "https://sts.googleapis.com/v1/token"
	}
	return m.vertexURL()
}
