package wiring_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

func envLookup(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadFtsSearchConfig(t *testing.T) {
	t.Run("baseline default is pg_search", func(t *testing.T) {
		config, err := wiring.LoadFtsSearchConfig(envLookup(nil))
		if err != nil {
			t.Fatalf("LoadFtsSearchConfig: %v", err)
		}
		if config.Provider != wiring.FtsProviderPgSearch || config.Elasticsearch != nil {
			t.Fatalf("config = %#v", config)
		}
	})

	t.Run("explicit providers and Elasticsearch conditions", func(t *testing.T) {
		config, err := wiring.LoadFtsSearchConfig(envLookup(map[string]string{
			"FTS_SEARCH_PROVIDER": "pg_like",
		}))
		if err != nil || config.Provider != wiring.FtsProviderPgLike {
			t.Fatalf("pg_like config = (%#v, %v)", config, err)
		}

		config, err = wiring.LoadFtsSearchConfig(envLookup(map[string]string{
			"FTS_SEARCH_PROVIDER": "elasticsearch",
			"ES_URL":              "https://es.example.invalid:9200",
			"ES_API_KEY":          "es-secret",
			"ES_INDEX_NAMESPACE":  "prod",
		}))
		if err != nil {
			t.Fatalf("elasticsearch config: %v", err)
		}
		if config.Provider != wiring.FtsProviderElasticsearch || config.Elasticsearch == nil ||
			config.Elasticsearch.URL != "https://es.example.invalid:9200" ||
			config.Elasticsearch.APIKey != "es-secret" ||
			config.Elasticsearch.IndexNamespace != "prod" ||
			config.Elasticsearch.AllowInsecureHTTP {
			t.Fatalf("elasticsearch config = %#v", config)
		}

		config, err = wiring.LoadFtsSearchConfig(envLookup(map[string]string{
			"FTS_SEARCH_PROVIDER":    "elasticsearch",
			"ES_URL":                 "http://es.internal:9200",
			"ES_INDEX_NAMESPACE":     "dev",
			"ES_ALLOW_INSECURE_HTTP": "true",
		}))
		if err != nil || config.Elasticsearch == nil || !config.Elasticsearch.AllowInsecureHTTP ||
			config.Elasticsearch.APIKey != "" {
			t.Fatalf("insecure elasticsearch config = (%#v, %v)", config, err)
		}

		config, err = wiring.LoadFtsSearchConfig(envLookup(map[string]string{
			"FTS_SEARCH_PROVIDER": "elasticsearch",
			"ES_URL":              "http://es.internal:9200",
			"ES_INDEX_NAMESPACE":  "dev",
		}))
		if err != nil || config.Elasticsearch != nil {
			t.Fatalf("missing API key without insecure opt-in = (%#v, %v)", config, err)
		}

		config, err = wiring.LoadFtsSearchConfig(envLookup(map[string]string{
			"FTS_SEARCH_PROVIDER": "elasticsearch",
			"ES_URL":              "http://es.internal:9200",
			"ES_API_KEY":          "es-secret",
			"NODE_ENV":            "development",
		}))
		if err != nil || config.Elasticsearch == nil ||
			config.Elasticsearch.IndexNamespace != "lobehub-dev" {
			t.Fatalf("development namespace config = (%#v, %v)", config, err)
		}
	})

	t.Run("invalid env values are rejected", func(t *testing.T) {
		cases := []map[string]string{
			{"FTS_SEARCH_PROVIDER": "postgres"},
			{"FTS_SEARCH_PROVIDER": "pg_like", "ES_ALLOW_INSECURE_HTTP": "maybe"},
			{"ES_URL": "not-a-url"},
		}
		for _, env := range cases {
			if _, err := wiring.LoadFtsSearchConfig(envLookup(env)); err == nil {
				t.Fatalf("env %#v should fail", env)
			}
		}
	})

	t.Run("default provider option override", func(t *testing.T) {
		config, err := wiring.LoadFtsSearchConfigWithOptions(
			wiring.FtsSearchConfigOptions{DefaultProvider: wiring.FtsProviderPgLike},
			envLookup(nil),
		)
		if err != nil || config.Provider != wiring.FtsProviderPgLike {
			t.Fatalf("option default config = (%#v, %v)", config, err)
		}
	})
}

func TestResolveFtsSearchProvider(t *testing.T) {
	provider, err := wiring.ResolveFtsSearchProvider(
		wiring.LegacyDefaultFtsSearchProvider, envLookup(nil),
	)
	if err != nil || provider != wiring.FtsProviderPgLike {
		t.Fatalf("unset provider = (%#v, %v)", provider, err)
	}
	provider, err = wiring.ResolveFtsSearchProvider(
		wiring.LegacyDefaultFtsSearchProvider,
		envLookup(map[string]string{"FTS_SEARCH_PROVIDER": "pg_search"}),
	)
	if err != nil || provider != wiring.FtsProviderPgSearch {
		t.Fatalf("pg_search env provider = (%#v, %v)", provider, err)
	}
	if _, err := wiring.ResolveFtsSearchProvider(
		wiring.LegacyDefaultFtsSearchProvider,
		envLookup(map[string]string{"FTS_SEARCH_PROVIDER": "bogus"}),
	); err == nil {
		t.Fatal("invalid provider should fail")
	}
}

func TestNewFtsDocumentSearcherProviderSelection(t *testing.T) {
	pgLike, err := wiring.NewFtsDocumentSearcher(nil, wiring.FtsProviderPgLike)
	if err != nil {
		t.Fatalf("pg_like searcher: %v", err)
	}
	if _, ok := pgLike.(*wiring.DocumentSearcher); !ok {
		t.Fatalf("pg_like type = %T", pgLike)
	}
	pgSearch, err := wiring.NewFtsDocumentSearcher(nil, wiring.FtsProviderPgSearch)
	if err != nil {
		t.Fatalf("pg_search searcher: %v", err)
	}
	if _, ok := pgSearch.(*wiring.PgSearchDocumentSearcher); !ok {
		t.Fatalf("pg_search type = %T", pgSearch)
	}
	searcher, err := wiring.NewFtsDocumentSearcher(nil, wiring.FtsProviderElasticsearch)
	if searcher != nil || err == nil {
		t.Fatalf("elasticsearch selector = (%#v, %v), want explicit error", searcher, err)
	}
	var unavailable *wiring.FtsSearchBackendUnavailableError
	if !errors.As(err, &unavailable) ||
		unavailable.Provider != wiring.FtsProviderElasticsearch ||
		!strings.Contains(err.Error(), "not implemented") {
		t.Fatalf("elasticsearch error = %v", err)
	}
	if _, err := wiring.NewFtsDocumentSearcher(nil, "unknown"); err == nil {
		t.Fatal("unknown provider should fail")
	}
	if _, err := wiring.NewFtsDocumentSearcher(nil, ""); err == nil {
		t.Fatal("empty provider should fail")
	}
}

func TestKnowledgeBaseSearchServiceDoesNotFallbackForUnavailableFTS(t *testing.T) {
	service := wiring.NewKnowledgeBaseSearchService(nil, wiring.KnowledgeSearchConfig{
		UserID:      "alice",
		FTSProvider: wiring.FtsProviderElasticsearch,
		Embedding: wiring.EmbeddingProviderFunc(func(
			context.Context, app.EmbeddingParams,
		) (app.EmbeddingResponse, error) {
			return app.EmbeddingResponse{}, errors.New("vector unavailable")
		}),
	})
	result, err := service.SemanticSearchForChat(context.Background(), app.SemanticSearchInput{
		Query:        "kubernetes",
		KnowledgeIDs: []string{"kb_1"},
	})
	if err != nil {
		t.Fatalf("SemanticSearchForChat: %v", err)
	}
	if result.Errors == nil || result.Errors.BM25 == "" ||
		!strings.Contains(result.Errors.BM25, "elasticsearch") ||
		len(result.Documents) != 0 {
		t.Fatalf("result = %#v", result)
	}

	t.Setenv("FTS_SEARCH_PROVIDER", "invalid-provider")
	envService := wiring.NewKnowledgeBaseSearchService(nil, wiring.KnowledgeSearchConfig{
		UserID: "alice",
	})
	envResult, err := envService.SemanticSearchForChat(
		context.Background(),
		app.SemanticSearchInput{Query: "kubernetes", KnowledgeIDs: []string{"kb_1"}},
	)
	if err != nil {
		t.Fatalf("env service search: %v", err)
	}
	if envResult.Errors == nil || !strings.Contains(envResult.Errors.BM25, "invalid-provider") {
		t.Fatalf("env result = %#v", envResult)
	}
}
