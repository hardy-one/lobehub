package wiring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// FtsSearchProvider mirrors FTS_SEARCH_PROVIDER_VALUES in
// packages/env/src/ftsSearch.ts.
type FtsSearchProvider string

const (
	// FtsProviderPgLike is the extension-free PostgreSQL ILIKE backend.
	FtsProviderPgLike FtsSearchProvider = "pg_like"
	// FtsProviderPgSearch is the ParadeDB BM25 backend.
	FtsProviderPgSearch FtsSearchProvider = "pg_search"
	// FtsProviderElasticsearch is the external Elasticsearch backend.
	FtsProviderElasticsearch FtsSearchProvider = "elasticsearch"

	// BaselineDefaultFtsSearchProvider mirrors getFtsSearchConfig's
	// defaultProvider = 'pg_search'.
	BaselineDefaultFtsSearchProvider = FtsProviderPgSearch
	// LegacyDefaultFtsSearchProvider preserves the L3-34 default of
	// NewKnowledgeBaseSearchService when neither FTS_SEARCH_PROVIDER nor a
	// config override is supplied.
	LegacyDefaultFtsSearchProvider = FtsProviderPgLike

	// EnvFtsSearchProvider mirrors FTS_SEARCH_PROVIDER.
	EnvFtsSearchProvider = "FTS_SEARCH_PROVIDER"
	// EnvElasticsearchURL mirrors ES_URL.
	EnvElasticsearchURL = "ES_URL"
	// EnvElasticsearchAPIKey mirrors ES_API_KEY.
	EnvElasticsearchAPIKey = "ES_API_KEY"
	// EnvElasticsearchIndexNamespace mirrors ES_INDEX_NAMESPACE.
	EnvElasticsearchIndexNamespace = "ES_INDEX_NAMESPACE"
	// EnvElasticsearchAllowInsecureHTTP mirrors ES_ALLOW_INSECURE_HTTP.
	EnvElasticsearchAllowInsecureHTTP = "ES_ALLOW_INSECURE_HTTP"
	// EnvNodeEnv mirrors NODE_ENV for the development default index namespace.
	EnvNodeEnv = "NODE_ENV"
)

// FtsSearchBackendUnavailableError mirrors
// FtsSearchBackendUnavailableError in apps/server/src/services/ftsSearch and
// additionally reports an unimplemented or invalid configuration reason.
type FtsSearchBackendUnavailableError struct {
	Provider FtsSearchProvider
	Reason   string
}

// Error returns the baseline unavailable-provider message or the specific
// native gap reason.
func (e *FtsSearchBackendUnavailableError) Error() string {
	if e == nil {
		return "Full-text search backend provider is not configured"
	}
	if e.Reason != "" {
		return fmt.Sprintf("Full-text search backend provider is unavailable: %s: %s", e.Provider, e.Reason)
	}
	return fmt.Sprintf("Full-text search backend provider is not configured: %s", e.Provider)
}

// ElasticsearchFtsSearchConfig mirrors
// ElasticsearchFtsSearchConfig in apps/server/src/services/ftsSearch/index.ts.
type ElasticsearchFtsSearchConfig struct {
	AllowInsecureHTTP bool
	APIKey            string
	IndexNamespace    string
	URL               string
}

// FtsSearchConfig mirrors the effective getFtsSearchConfig() result for the
// pieces the native provider factory consumes. Elasticsearch is nil when the
// baseline deployment conditions are not met.
type FtsSearchConfig struct {
	Provider      FtsSearchProvider
	Elasticsearch *ElasticsearchFtsSearchConfig
}

// FtsSearchConfigOptions customizes LoadFtsSearchConfig. DefaultProvider is
// used when FTS_SEARCH_PROVIDER is unset (baseline default: pg_search).
type FtsSearchConfigOptions struct {
	DefaultProvider FtsSearchProvider
}

// Getenv matches a getenv lookup function; nil uses os.Getenv.
type Getenv func(string) string

func resolveGetenv(getenv []Getenv) Getenv {
	if len(getenv) > 0 && getenv[0] != nil {
		return getenv[0]
	}
	return os.Getenv
}

// LoadFtsSearchConfig mirrors getFtsSearchConfig and
// loadElasticsearchFtsSearchConfig. Invalid FTS_SEARCH_PROVIDER or
// ES_ALLOW_INSECURE_HTTP values are rejected; Elasticsearch configuration is
// returned only when the baseline conditions hold (URL + namespace + API key,
// or explicit insecure opt-in).
func LoadFtsSearchConfig(
	getenv ...Getenv,
) (FtsSearchConfig, error) {
	return LoadFtsSearchConfigWithOptions(FtsSearchConfigOptions{}, getenv...)
}

// LoadFtsSearchConfigWithOptions is LoadFtsSearchConfig with an explicit
// fallback provider.
func LoadFtsSearchConfigWithOptions(
	options FtsSearchConfigOptions,
	getenv ...Getenv,
) (FtsSearchConfig, error) {
	lookup := resolveGetenv(getenv)
	defaultProvider := options.DefaultProvider
	if defaultProvider == "" {
		defaultProvider = BaselineDefaultFtsSearchProvider
	}
	provider, err := resolveFtsSearchProviderValue(lookup, defaultProvider)
	if err != nil {
		return FtsSearchConfig{}, err
	}
	esConfig, err := LoadElasticsearchFtsSearchConfig(lookup)
	if err != nil {
		return FtsSearchConfig{}, err
	}
	return FtsSearchConfig{Provider: provider, Elasticsearch: esConfig}, nil
}

// LoadElasticsearchFtsSearchConfig mirrors loadElasticsearchFtsSearchConfig:
// invalid ES_ALLOW_INSECURE_HTTP or ES_URL values are rejected, the
// development default namespace is lobehub-dev, and a config is returned only
// when ES_URL + namespace + (ES_API_KEY or ES_ALLOW_INSECURE_HTTP=true) hold.
func LoadElasticsearchFtsSearchConfig(
	getenv ...Getenv,
) (*ElasticsearchFtsSearchConfig, error) {
	lookup := resolveGetenv(getenv)
	insecureRaw := strings.TrimSpace(lookup(EnvElasticsearchAllowInsecureHTTP))
	if insecureRaw != "" && insecureRaw != "true" && insecureRaw != "false" {
		return nil, fmt.Errorf(
			"knowledge/wiring: invalid %s: must be true or false", EnvElasticsearchAllowInsecureHTTP,
		)
	}
	allowInsecureHTTP := insecureRaw == "true"

	esURL := strings.TrimSpace(lookup(EnvElasticsearchURL))
	if esURL != "" {
		parsed, parseErr := url.Parse(esURL)
		if parseErr != nil || parsed.Scheme == "" || parsed.Host == "" {
			return nil, fmt.Errorf(
				"knowledge/wiring: invalid %s: must be an absolute URL", EnvElasticsearchURL,
			)
		}
	}

	namespace := strings.TrimSpace(lookup(EnvElasticsearchIndexNamespace))
	if namespace == "" && lookup(EnvNodeEnv) == "development" {
		namespace = "lobehub-dev"
	}
	apiKey := lookup(EnvElasticsearchAPIKey)
	if esURL != "" && namespace != "" && (apiKey != "" || allowInsecureHTTP) {
		return &ElasticsearchFtsSearchConfig{
			AllowInsecureHTTP: allowInsecureHTTP,
			APIKey:            apiKey,
			IndexNamespace:    namespace,
			URL:               esURL,
		}, nil
	}
	return nil, nil
}

// ResolveFtsSearchProvider resolves FTS_SEARCH_PROVIDER, falling back to
// defaultProvider when the env var is unset.
func ResolveFtsSearchProvider(
	defaultProvider FtsSearchProvider,
	getenv ...Getenv,
) (FtsSearchProvider, error) {
	lookup := resolveGetenv(getenv)
	if defaultProvider == "" {
		defaultProvider = BaselineDefaultFtsSearchProvider
	}
	return resolveFtsSearchProviderValue(lookup, defaultProvider)
}

func resolveFtsSearchProviderValue(
	lookup Getenv,
	defaultProvider FtsSearchProvider,
) (FtsSearchProvider, error) {
	raw := strings.TrimSpace(lookup(EnvFtsSearchProvider))
	if raw == "" {
		if err := validateFtsSearchProvider(defaultProvider); err != nil {
			return "", err
		}
		return defaultProvider, nil
	}
	provider := FtsSearchProvider(raw)
	if err := validateFtsSearchProvider(provider); err != nil {
		return "", err
	}
	return provider, nil
}

func validateFtsSearchProvider(provider FtsSearchProvider) error {
	switch provider {
	case FtsProviderPgLike, FtsProviderPgSearch, FtsProviderElasticsearch:
		return nil
	default:
		return fmt.Errorf(
			"knowledge/wiring: invalid %s %q (expected pg_like, pg_search or elasticsearch)",
			EnvFtsSearchProvider, provider,
		)
	}
}

// ElasticsearchFtsSearchClient is the app-level knowledge-base document
// searcher contract. NewElasticsearchFtsSearchHTTPClient implements it over
// the baseline Elasticsearch HTTP protocol; callers may also inject their own
// implementation through KnowledgeSearchConfig.FTSDocuments. The provider
// factory never substitutes another backend for elasticsearch.
type ElasticsearchFtsSearchClient interface {
	SearchKnowledgeBaseDocuments(
		ctx context.Context,
		scope app.SearchScope,
		params app.KnowledgeBaseDocumentSearchParams,
	) ([]app.FtsSearchKnowledgeBaseDocumentHit, error)
}

// FtsDocumentSearcherOptions supplies the explicit Elasticsearch configuration
// and HTTP policy used by NewFtsDocumentSearcherWithOptions.
type FtsDocumentSearcherOptions struct {
	Elasticsearch  *ElasticsearchFtsSearchConfig
	HTTPClient     *http.Client
	RequestTimeout time.Duration
}

// NewFtsDocumentSearcher builds the selected FTS document searcher. pg_like
// and pg_search are native PostgreSQL implementations. elasticsearch requires
// an explicit configuration through NewFtsDocumentSearcherWithOptions; this
// convenience form reports a configuration error instead of silently falling
// back.
func NewFtsDocumentSearcher(
	db *sql.DB,
	provider FtsSearchProvider,
) (app.KnowledgeBaseDocumentSearcher, error) {
	return NewFtsDocumentSearcherWithOptions(db, provider, FtsDocumentSearcherOptions{})
}

// NewFtsDocumentSearcherWithOptions builds the selected FTS document searcher
// with explicit provider options. When provider is elasticsearch, options
// must include a non-nil Elasticsearch configuration (for example the result
// of LoadElasticsearchFtsSearchConfig or KnowledgeSearchConfig.FTSConfig); the
// factory constructs the real HTTP client and never reports it as
// unimplemented.
func NewFtsDocumentSearcherWithOptions(
	db *sql.DB,
	provider FtsSearchProvider,
	options FtsDocumentSearcherOptions,
) (app.KnowledgeBaseDocumentSearcher, error) {
	switch provider {
	case FtsProviderPgLike:
		return NewDocumentSearcher(db), nil
	case FtsProviderPgSearch:
		return NewPgSearchDocumentSearcher(db), nil
	case FtsProviderElasticsearch:
		if options.Elasticsearch == nil {
			return nil, &FtsSearchBackendUnavailableError{
				Provider: provider,
				Reason: "Elasticsearch configuration is required " +
					"(ES_URL, ES_INDEX_NAMESPACE and ES_API_KEY or ES_ALLOW_INSECURE_HTTP=true)",
			}
		}
		client, err := NewElasticsearchFtsSearchHTTPClient(db, ElasticsearchFtsSearchClientOptions{
			Config:         *options.Elasticsearch,
			HTTPClient:     options.HTTPClient,
			RequestTimeout: options.RequestTimeout,
		})
		if err != nil {
			return nil, err
		}
		return client, nil
	case "":
		return nil, &FtsSearchBackendUnavailableError{
			Provider: provider,
			Reason:   "no FTS search provider selected",
		}
	default:
		return nil, &FtsSearchBackendUnavailableError{
			Provider: provider,
			Reason:   "unknown FTS search provider",
		}
	}
}

// PgSearchDocumentSearcher adapts store.DocumentStore's ParadeDB BM25 query
// to app.KnowledgeBaseDocumentSearcher.
//
// The adapter is immutable after construction and safe for concurrent use.
type PgSearchDocumentSearcher struct {
	db *sql.DB
}

// NewPgSearchDocumentSearcher builds a pg_search document searcher over db.
func NewPgSearchDocumentSearcher(db *sql.DB) *PgSearchDocumentSearcher {
	return &PgSearchDocumentSearcher{db: db}
}

// SearchKnowledgeBaseDocuments mirrors the baseline pg_search provider's
// searchKnowledgeBaseDocuments path: it delegates the two BM25 scoring scans
// and merge to the store, then applies the shared relevance/title/snippet
// mapping.
func (s *PgSearchDocumentSearcher) SearchKnowledgeBaseDocuments(
	ctx context.Context,
	scope app.SearchScope,
	params app.KnowledgeBaseDocumentSearchParams,
) ([]app.FtsSearchKnowledgeBaseDocumentHit, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	if strings.TrimSpace(params.Query) == "" || len(params.KnowledgeBaseIDs) == 0 {
		return []app.FtsSearchKnowledgeBaseDocumentHit{}, nil
	}
	docStore := newSearchDocumentStore(s.db, app.SearchScope{
		UserID:                scope.UserID,
		WorkspaceID:           scope.WorkspaceID,
		CallerAgentVisibility: scope.CallerAgentVisibility,
	}, true)
	rows, err := docStore.SearchKnowledgeBaseDocumentsPgSearch(
		ctx, params.Query, params.KnowledgeBaseIDs, params.TopK,
	)
	if err != nil {
		return nil, err
	}
	return mapDocumentSearchHits(rows), nil
}

// unavailableDocumentSearcher keeps KnowledgeSearchConfig's constructor
// signature intact when FTS provider resolution fails: the error is surfaced
// on the BM25 path (matching createFtsSearchRepo rejecting inside bm25Path)
// rather than falling back to another provider.
type unavailableDocumentSearcher struct {
	err error
}

func (s *unavailableDocumentSearcher) SearchKnowledgeBaseDocuments(
	ctx context.Context,
	_ app.SearchScope,
	_ app.KnowledgeBaseDocumentSearchParams,
) ([]app.FtsSearchKnowledgeBaseDocumentHit, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.err == nil {
		return nil, errors.New("knowledge/wiring: FTS search provider is unavailable")
	}
	return nil, s.err
}
