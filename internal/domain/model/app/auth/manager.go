package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultVertexTokenURL is Google's OAuth 2.0 token endpoint.
	DefaultVertexTokenURL = "https://oauth2.googleapis.com/token"
	// DefaultGitHubTokenURL is the baseline GitHub Copilot token exchange endpoint.
	DefaultGitHubTokenURL = "https://api.github.com/copilot_internal/v2/token"
	// UserAgent matches the frozen baseline LOBE_USER_AGENT value.
	UserAgent = "lobehub/2.3.9"

	defaultTokenTimeout = 30 * time.Second
	tokenRefreshLeeway  = 5 * time.Minute
	maxTokenResponse    = 1 << 20
)

// Options configures a Manager. Zero values select production defaults.
type Options struct {
	// HTTPClient performs token exchanges and subject-token fetches. Nil uses a
	// bounded default client. Callers that pass ValidateURL should supply an
	// SSRF-safe client.
	HTTPClient *http.Client
	// ValidateURL optionally checks each token/source URL before the request.
	ValidateURL func(ctx context.Context, rawURL string) error
	// Now is the injectable clock used for signing and token cache refresh.
	Now func() time.Time

	// VertexTokenURL overrides the token endpoint for service-account and
	// authorized-user exchanges and external-account STS exchanges.
	VertexTokenURL string
	// GitHubTokenURL overrides the GitHub Copilot token exchange endpoint.
	GitHubTokenURL string

	// VertexADCJSON and VertexADCFile configure server-side Vertex ADC when the
	// invocation does not provide user credentials. JSON takes precedence.
	// Empty values fall back to VERTEXAI_CREDENTIALS and
	// GOOGLE_APPLICATION_CREDENTIALS respectively.
	VertexADCJSON string
	VertexADCFile string
	// VertexProject and VertexLocation configure server-side Vertex defaults.
	// Empty values fall back to VERTEXAI_PROJECT and VERTEXAI_LOCATION.
	VertexProject  string
	VertexLocation string
}

// Manager owns provider authentication helpers and the shared token cache.
// It is safe for concurrent use.
type Manager struct {
	httpClient *http.Client
	validate   func(ctx context.Context, rawURL string) error
	now        func() time.Time

	vertexTokenURL string
	gitHubTokenURL string

	vertexADCJSON  string
	vertexADCFile  string
	vertexProject  string
	vertexLocation string

	mu      sync.Mutex
	cache   map[string]tokenCacheEntry
	pending map[string]*pendingToken
}

type tokenCacheEntry struct {
	token     string
	expiresAt time.Time
}

type pendingToken struct {
	done  chan struct{}
	token string
	err   error
}

// NewManager constructs a Manager. Token URLs and ADC environment defaults are
// resolved once at construction time.
func NewManager(options Options) *Manager {
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: defaultTokenTimeout}
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}

	vertexADCJSON := strings.TrimSpace(options.VertexADCJSON)
	if vertexADCJSON == "" {
		vertexADCJSON = strings.TrimSpace(os.Getenv("VERTEXAI_CREDENTIALS"))
	}
	vertexADCFile := strings.TrimSpace(options.VertexADCFile)
	if vertexADCFile == "" {
		vertexADCFile = strings.TrimSpace(os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"))
	}
	vertexProject := strings.TrimSpace(options.VertexProject)
	if vertexProject == "" {
		vertexProject = strings.TrimSpace(os.Getenv("VERTEXAI_PROJECT"))
	}
	vertexLocation := strings.TrimSpace(options.VertexLocation)
	if vertexLocation == "" {
		vertexLocation = strings.TrimSpace(os.Getenv("VERTEXAI_LOCATION"))
	}

	return &Manager{
		httpClient:     client,
		validate:       options.ValidateURL,
		now:            now,
		vertexTokenURL: strings.TrimSpace(options.VertexTokenURL),
		gitHubTokenURL: strings.TrimSpace(options.GitHubTokenURL),
		vertexADCJSON:  vertexADCJSON,
		vertexADCFile:  vertexADCFile,
		vertexProject:  vertexProject,
		vertexLocation: vertexLocation,
		cache:          make(map[string]tokenCacheEntry),
		pending:        make(map[string]*pendingToken),
	}
}

func (m *Manager) clock() time.Time {
	if m != nil && m.now != nil {
		return m.now()
	}
	return time.Now()
}

func (m *Manager) vertexURL() string {
	if m != nil && m.vertexTokenURL != "" {
		return m.vertexTokenURL
	}
	return DefaultVertexTokenURL
}

func (m *Manager) githubURL() string {
	if m != nil && m.gitHubTokenURL != "" {
		return m.gitHubTokenURL
	}
	return DefaultGitHubTokenURL
}

func (m *Manager) do(ctx context.Context, req *http.Request) (*http.Response, error) {
	if req == nil {
		return nil, errors.New("auth: nil request")
	}
	if m != nil && m.validate != nil {
		if err := m.validate(ctx, req.URL.String()); err != nil {
			return nil, err
		}
	}
	client := http.DefaultClient
	if m != nil && m.httpClient != nil {
		client = m.httpClient
	}
	return client.Do(req)
}

func (m *Manager) readBody(resp *http.Response) ([]byte, error) {
	if resp == nil || resp.Body == nil {
		return nil, errors.New("auth: missing response body")
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, maxTokenResponse+1))
}

func decodeTokenJSON(data []byte, out any) error {
	if len(data) > maxTokenResponse {
		return errors.New("token response is too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	return decoder.Decode(out)
}

func tokenCacheKey(parts ...string) string {
	hash := sha256.New()
	for _, part := range parts {
		_, _ = hash.Write([]byte(part))
		_, _ = hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func (m *Manager) cachedToken(
	ctx context.Context,
	key string,
	fetch func(context.Context) (string, time.Time, error),
) (string, error) {
	now := m.clock()
	m.mu.Lock()
	if entry, ok := m.cache[key]; ok &&
		entry.token != "" &&
		now.Before(entry.expiresAt.Add(-tokenRefreshLeeway)) {
		token := entry.token
		m.mu.Unlock()
		return token, nil
	}
	if pending := m.pending[key]; pending != nil {
		m.mu.Unlock()
		select {
		case <-pending.done:
			return pending.token, pending.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	pending := &pendingToken{done: make(chan struct{})}
	m.pending[key] = pending
	m.mu.Unlock()

	token, expiresAt, err := fetch(ctx)

	m.mu.Lock()
	delete(m.pending, key)
	if err == nil {
		if expiresAt.IsZero() {
			expiresAt = m.clock().Add(time.Hour)
		}
		m.cache[key] = tokenCacheEntry{token: token, expiresAt: expiresAt}
	} else {
		delete(m.cache, key)
	}
	pending.token = token
	pending.err = err
	close(pending.done)
	m.mu.Unlock()

	if err != nil {
		return "", err
	}
	return token, nil
}
