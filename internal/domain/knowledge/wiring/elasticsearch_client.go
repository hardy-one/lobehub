package wiring

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

const (
	// ElasticsearchDefaultRequestTimeout mirrors the baseline HTTP client's
	// requestTimeoutMs default (10_000 ms).
	ElasticsearchDefaultRequestTimeout = 10 * time.Second
	// ElasticsearchMaxErrorResponseBytes mirrors MAX_ERROR_RESPONSE_BYTES: only
	// a bounded prefix of an error body is inspected for error type names.
	ElasticsearchMaxErrorResponseBytes = 16_384
	// ElasticsearchDefaultTopK mirrors searchKnowledgeBaseDocuments' default limit.
	ElasticsearchDefaultTopK = 20
	// ElasticsearchCandidateMultiplier mirrors CANDIDATE_MULTIPLIER in
	// packages/database/src/repositories/ftsSearch/elasticsearch/candidates.ts.
	ElasticsearchCandidateMultiplier = 4
	// ElasticsearchMultiMatchLeafClauseBudget mirrors
	// MULTI_MATCH_LEAF_CLAUSE_BUDGET; query characters are truncated to keep
	// multi_match expansion below the dynamic clause limit.
	ElasticsearchMultiMatchLeafClauseBudget = 768
)

// ElasticsearchFtsSearchErrorCode classifies a failed Elasticsearch search.
// It mirrors ElasticsearchFtsSearchErrorCode in
// apps/server/src/services/ftsSearch/observability.ts plus native transport
// error codes.
type ElasticsearchFtsSearchErrorCode string

const (
	ElasticsearchErrorAuthentication  ElasticsearchFtsSearchErrorCode = "authentication"
	ElasticsearchErrorAuthorization   ElasticsearchFtsSearchErrorCode = "authorization"
	ElasticsearchErrorIndexNotFound   ElasticsearchFtsSearchErrorCode = "index_not_found"
	ElasticsearchErrorRequestTooLarge ElasticsearchFtsSearchErrorCode = "request_too_large"
	ElasticsearchErrorRateLimited     ElasticsearchFtsSearchErrorCode = "rate_limited"
	ElasticsearchErrorServerError     ElasticsearchFtsSearchErrorCode = "server_error"
	ElasticsearchErrorInvalidQuery    ElasticsearchFtsSearchErrorCode = "invalid_query"
	ElasticsearchErrorTooManyClauses  ElasticsearchFtsSearchErrorCode = "too_many_clauses"
	ElasticsearchErrorUnknownHTTP     ElasticsearchFtsSearchErrorCode = "unknown_http_error"
	ElasticsearchErrorTimeout         ElasticsearchFtsSearchErrorCode = "timeout"
	ElasticsearchErrorCanceled        ElasticsearchFtsSearchErrorCode = "canceled"
	ElasticsearchErrorTransport       ElasticsearchFtsSearchErrorCode = "transport_error"
	ElasticsearchErrorResponseParse   ElasticsearchFtsSearchErrorCode = "response_parse_error"
	ElasticsearchErrorInvalidConfig   ElasticsearchFtsSearchErrorCode = "invalid_config"
)

// ElasticsearchFtsSearchError is returned for transport, HTTP, timeout,
// cancellation and response-shape failures. Its Error() deliberately omits the
// endpoint URL, API key, request payload and response body so credentials and
// query content never leak through logs or error strings. Unwrap exposes only
// context errors (for errors.Is(err, context.DeadlineExceeded/Canceled)).
type ElasticsearchFtsSearchError struct {
	Code       ElasticsearchFtsSearchErrorCode
	StatusCode int
	cause      error
}

func (e *ElasticsearchFtsSearchError) Error() string {
	if e == nil {
		return "knowledge/wiring: elasticsearch search failed"
	}
	if e.StatusCode > 0 {
		return fmt.Sprintf(
			"knowledge/wiring: elasticsearch search failed (status %d, %s)",
			e.StatusCode, e.Code,
		)
	}
	if e.cause != nil {
		return fmt.Sprintf(
			"knowledge/wiring: elasticsearch search failed (%s): %v", e.Code, e.cause,
		)
	}
	return fmt.Sprintf("knowledge/wiring: elasticsearch search failed (%s)", e.Code)
}

func (e *ElasticsearchFtsSearchError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// ElasticsearchURLOptions mirrors ParseElasticsearchUrlOptions.
type ElasticsearchURLOptions struct {
	// AllowInsecureHTTP permits plaintext HTTP to a non-loopback host. It never
	// permits sending an API key over plaintext HTTP.
	AllowInsecureHTTP bool
}

// ElasticsearchTransport mirrors ElasticsearchTransport in
// packages/database/src/repositories/ftsSearch/elasticsearch/url.ts.
type ElasticsearchTransport struct {
	AuthorizationHeader string
	URL                 *url.URL
}

func isElasticsearchLoopbackHostname(hostname string) bool {
	lower := strings.ToLower(hostname)
	return lower == "127.0.0.1" ||
		lower == "::1" ||
		lower == "[::1]" ||
		lower == "localhost" ||
		strings.HasSuffix(lower, ".localhost")
}

// ParseElasticsearchURL mirrors parseElasticsearchUrl: the URL must be an
// absolute URL without embedded credentials and must use HTTPS unless it
// targets loopback or AllowInsecureHTTP is explicitly set.
func ParseElasticsearchURL(
	value string,
	options ...ElasticsearchURLOptions,
) (*url.URL, error) {
	allowInsecureHTTP := false
	if len(options) > 0 {
		allowInsecureHTTP = options[0].AllowInsecureHTTP
	}
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, errors.New("Elasticsearch URL must be a valid absolute URL")
	}
	if parsed.User != nil {
		return nil, errors.New("Elasticsearch URL must not contain embedded credentials")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, errors.New("Elasticsearch URL must use HTTPS unless it targets loopback")
	}
	allowedPlaintext := parsed.Scheme == "http" &&
		(isElasticsearchLoopbackHostname(parsed.Hostname()) || allowInsecureHTTP)
	if parsed.Scheme != "https" && !allowedPlaintext {
		return nil, errors.New("Elasticsearch URL must use HTTPS unless it targets loopback")
	}
	return parsed, nil
}

// ResolveElasticsearchTransport mirrors resolveElasticsearchTransport: an API
// key is required unless AllowInsecureHTTP is enabled, and an API key is never
// sent to a non-loopback host over plaintext HTTP.
func ResolveElasticsearchTransport(
	config ElasticsearchFtsSearchConfig,
) (ElasticsearchTransport, error) {
	endpoint, err := ParseElasticsearchURL(config.URL, ElasticsearchURLOptions{
		AllowInsecureHTTP: config.AllowInsecureHTTP,
	})
	if err != nil {
		return ElasticsearchTransport{}, err
	}
	if config.APIKey == "" {
		if !config.AllowInsecureHTTP {
			return ElasticsearchTransport{}, errors.New(
				"Elasticsearch API key is required unless ES_ALLOW_INSECURE_HTTP=true",
			)
		}
		return ElasticsearchTransport{URL: endpoint}, nil
	}
	if endpoint.Scheme == "http" && !isElasticsearchLoopbackHostname(endpoint.Hostname()) {
		return ElasticsearchTransport{}, errors.New(
			"Elasticsearch API key must not be sent over plaintext HTTP; use HTTPS or remove ES_API_KEY",
		)
	}
	return ElasticsearchTransport{
		AuthorizationHeader: "ApiKey " + config.APIKey,
		URL:                 endpoint,
	}, nil
}

// ElasticsearchFtsSearchResponseHit is one parsed search hit: document id,
// score, highlight fragments and optional _source fields.
type ElasticsearchFtsSearchResponseHit struct {
	ID        string
	Score     float64
	Highlight map[string][]string
	Source    map[string]any
}

// ElasticsearchFtsSearchResponse is the parsed subset of the Elasticsearch
// search response consumed by the knowledge-base document searcher.
type ElasticsearchFtsSearchResponse struct {
	Took  int
	Total int64
	Hits  []ElasticsearchFtsSearchResponseHit
}

// ElasticsearchFtsSearchClientOptions configures
// NewElasticsearchFtsSearchHTTPClient.
type ElasticsearchFtsSearchClientOptions struct {
	Config         ElasticsearchFtsSearchConfig
	HTTPClient     *http.Client
	RequestTimeout time.Duration
}

// ElasticsearchFtsSearchHTTPClient implements ElasticsearchFtsSearchClient and
// app.KnowledgeBaseDocumentSearcher over the baseline Elasticsearch HTTP
// protocol. It is safe for concurrent use after construction.
type ElasticsearchFtsSearchHTTPClient struct {
	authHeader  string
	baseURL     *url.URL
	db          *sql.DB
	httpClient  *http.Client
	namespace   string
	requestTime time.Duration
}

var _ ElasticsearchFtsSearchClient = (*ElasticsearchFtsSearchHTTPClient)(nil)
var _ app.KnowledgeBaseDocumentSearcher = (*ElasticsearchFtsSearchHTTPClient)(nil)

// NewElasticsearchFtsSearchHTTPClient validates the transport configuration
// and builds an HTTP-backed knowledge-base document searcher. A nil db skips
// PostgreSQL hydration and maps hits from highlight/_source only.
func NewElasticsearchFtsSearchHTTPClient(
	db *sql.DB,
	options ElasticsearchFtsSearchClientOptions,
) (*ElasticsearchFtsSearchHTTPClient, error) {
	namespace := strings.TrimSpace(options.Config.IndexNamespace)
	if namespace == "" {
		return nil, &ElasticsearchFtsSearchError{
			Code:  ElasticsearchErrorInvalidConfig,
			cause: errors.New("Elasticsearch search index namespace is required"),
		}
	}
	transport, err := ResolveElasticsearchTransport(options.Config)
	if err != nil {
		return nil, &ElasticsearchFtsSearchError{
			Code:  ElasticsearchErrorInvalidConfig,
			cause: err,
		}
	}
	timeout := options.RequestTimeout
	if timeout <= 0 {
		timeout = ElasticsearchDefaultRequestTimeout
	}
	client := options.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	return &ElasticsearchFtsSearchHTTPClient{
		authHeader:  transport.AuthorizationHeader,
		baseURL:     transport.URL,
		db:          db,
		httpClient:  client,
		namespace:   namespace,
		requestTime: timeout,
	}, nil
}

// Search sends one POST /<index>/_search request and parses the response.
// The index name is passed as supplied (the knowledge-base searcher uses the
// baseline "<namespace>-documents" alias).
func (c *ElasticsearchFtsSearchHTTPClient) Search(
	ctx context.Context,
	index string,
	body map[string]any,
) (*ElasticsearchFtsSearchResponse, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, elasticsearchContextError(err)
	}
	if c == nil || c.httpClient == nil || c.baseURL == nil || c.namespace == "" {
		return nil, &ElasticsearchFtsSearchError{Code: ElasticsearchErrorInvalidConfig}
	}
	if strings.TrimSpace(index) == "" {
		return nil, &ElasticsearchFtsSearchError{
			Code:  ElasticsearchErrorInvalidConfig,
			cause: errors.New("Elasticsearch search index is required"),
		}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, &ElasticsearchFtsSearchError{Code: ElasticsearchErrorInvalidConfig}
	}

	requestCtx, cancel := context.WithTimeout(ctx, c.requestTime)
	defer cancel()

	request, err := http.NewRequestWithContext(
		requestCtx, http.MethodPost, c.searchEndpoint(index), bytes.NewReader(payload),
	)
	if err != nil {
		return nil, &ElasticsearchFtsSearchError{Code: ElasticsearchErrorTransport}
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if c.authHeader != "" {
		request.Header.Set("Authorization", c.authHeader)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, classifyElasticsearchRequestError(ctx, requestCtx, err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		errorText := readBoundedElasticsearchResponse(response.Body)
		code := classifyElasticsearchHTTPError(response.StatusCode, errorText)
		return nil, &ElasticsearchFtsSearchError{
			Code:       code,
			StatusCode: response.StatusCode,
		}
	}

	responseBytes, err := io.ReadAll(response.Body)
	if err != nil {
		if requestCtx.Err() != nil {
			return nil, classifyElasticsearchRequestError(ctx, requestCtx, requestCtx.Err())
		}
		return nil, &ElasticsearchFtsSearchError{
			Code:       ElasticsearchErrorTransport,
			StatusCode: response.StatusCode,
		}
	}
	parsed, err := parseElasticsearchSearchResponse(responseBytes)
	if err != nil {
		return nil, &ElasticsearchFtsSearchError{
			Code:       ElasticsearchErrorResponseParse,
			StatusCode: response.StatusCode,
		}
	}
	return parsed, nil
}

func (c *ElasticsearchFtsSearchHTTPClient) searchEndpoint(index string) string {
	endpoint := *c.baseURL
	endpoint.Path = "/" + url.PathEscape(index) + "/_search"
	endpoint.RawPath = ""
	endpoint.RawQuery = ""
	endpoint.Fragment = ""
	return endpoint.String()
}

func elasticsearchContextError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &ElasticsearchFtsSearchError{
			Code:  ElasticsearchErrorTimeout,
			cause: context.DeadlineExceeded,
		}
	}
	if errors.Is(err, context.Canceled) {
		return &ElasticsearchFtsSearchError{
			Code:  ElasticsearchErrorCanceled,
			cause: context.Canceled,
		}
	}
	return &ElasticsearchFtsSearchError{
		Code:  ElasticsearchErrorCanceled,
		cause: err,
	}
}

func classifyElasticsearchRequestError(
	parent context.Context,
	requestCtx context.Context,
	err error,
) error {
	if parentErr := parent.Err(); parentErr != nil {
		return elasticsearchContextError(parentErr)
	}
	if errors.Is(requestCtx.Err(), context.DeadlineExceeded) ||
		errors.Is(err, context.DeadlineExceeded) {
		return &ElasticsearchFtsSearchError{
			Code:  ElasticsearchErrorTimeout,
			cause: context.DeadlineExceeded,
		}
	}
	if errors.Is(requestCtx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return &ElasticsearchFtsSearchError{
			Code:  ElasticsearchErrorCanceled,
			cause: context.Canceled,
		}
	}
	return &ElasticsearchFtsSearchError{Code: ElasticsearchErrorTransport}
}

func readBoundedElasticsearchResponse(body io.Reader) string {
	if body == nil {
		return ""
	}
	limited := io.LimitReader(body, ElasticsearchMaxErrorResponseBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return ""
	}
	if len(data) > ElasticsearchMaxErrorResponseBytes {
		data = data[:ElasticsearchMaxErrorResponseBytes]
	}
	return string(data)
}

var elasticsearchErrorTypePattern = regexp.MustCompile(`(?i)"type"\s*:\s*"([A-Za-z0-9_]+)"`)

func readElasticsearchErrorTypes(responseText string) map[string]struct{} {
	result := make(map[string]struct{})
	for _, match := range elasticsearchErrorTypePattern.FindAllStringSubmatch(responseText, -1) {
		if len(match) > 1 && match[1] != "" {
			result[strings.ToLower(match[1])] = struct{}{}
		}
	}
	return result
}

func classifyElasticsearchHTTPError(status int, responseText string) ElasticsearchFtsSearchErrorCode {
	errorTypes := readElasticsearchErrorTypes(responseText)
	if _, ok := errorTypes["too_many_clauses"]; ok {
		return ElasticsearchErrorTooManyClauses
	}
	if _, ok := errorTypes["too_many_nested_clauses"]; ok {
		return ElasticsearchErrorTooManyClauses
	}
	if status == http.StatusUnauthorized {
		return ElasticsearchErrorAuthentication
	}
	if status == http.StatusForbidden {
		return ElasticsearchErrorAuthorization
	}
	_, indexNotFound := errorTypes["index_not_found_exception"]
	if status == http.StatusNotFound || indexNotFound {
		return ElasticsearchErrorIndexNotFound
	}
	if status == http.StatusRequestEntityTooLarge {
		return ElasticsearchErrorRequestTooLarge
	}
	if status == http.StatusTooManyRequests {
		return ElasticsearchErrorRateLimited
	}
	if status >= 500 {
		return ElasticsearchErrorServerError
	}
	if status == http.StatusBadRequest {
		return ElasticsearchErrorInvalidQuery
	}
	return ElasticsearchErrorUnknownHTTP
}

func parseElasticsearchSearchResponse(payload []byte) (*ElasticsearchFtsSearchResponse, error) {
	var topLevel map[string]json.RawMessage
	if err := json.Unmarshal(payload, &topLevel); err != nil {
		return nil, errors.New("invalid JSON")
	}
	hitsRaw, ok := topLevel["hits"]
	if !ok {
		return nil, errors.New("missing hits")
	}
	var hitsObject map[string]json.RawMessage
	if err := json.Unmarshal(hitsRaw, &hitsObject); err != nil {
		return nil, errors.New("invalid hits object")
	}
	hitsListRaw, ok := hitsObject["hits"]
	if !ok {
		return nil, errors.New("missing hits.hits")
	}
	var rawHits []struct {
		ID        *string             `json:"_id"`
		Score     *float64            `json:"_score"`
		Highlight map[string][]string `json:"highlight"`
		Source    map[string]any      `json:"_source"`
	}
	if err := json.Unmarshal(hitsListRaw, &rawHits); err != nil {
		return nil, errors.New("invalid hits array")
	}

	response := &ElasticsearchFtsSearchResponse{
		Hits: make([]ElasticsearchFtsSearchResponseHit, 0, len(rawHits)),
	}
	if tookRaw, ok := topLevel["took"]; ok {
		var took float64
		if err := json.Unmarshal(tookRaw, &took); err == nil && took >= 0 {
			response.Took = int(took)
		}
	}
	if totalRaw, ok := hitsObject["total"]; ok {
		response.Total = parseElasticsearchTotal(totalRaw, len(rawHits))
	}

	for _, raw := range rawHits {
		if raw.ID == nil {
			return nil, errors.New("hit is missing _id")
		}
		hit := ElasticsearchFtsSearchResponseHit{
			ID:        *raw.ID,
			Highlight: raw.Highlight,
			Source:    raw.Source,
		}
		if raw.Score != nil {
			hit.Score = *raw.Score
		}
		response.Hits = append(response.Hits, hit)
	}
	return response, nil
}

func parseElasticsearchTotal(raw json.RawMessage, fallback int) int64 {
	var number float64
	if err := json.Unmarshal(raw, &number); err == nil {
		return int64(number)
	}
	var object struct {
		Value float64 `json:"value"`
	}
	if err := json.Unmarshal(raw, &object); err == nil {
		return int64(object.Value)
	}
	return int64(fallback)
}

func normalizeElasticsearchQuery(query string) string {
	trimmed := strings.TrimSpace(query)
	replaced := strings.ReplaceAll(trimmed, "-", " ")
	return strings.Join(strings.Fields(replaced), " ")
}

func isElasticsearchCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hangul, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r)
}

func isElasticsearchNonCJKWordRune(r rune) bool {
	if isElasticsearchCJK(r) {
		return false
	}
	return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) || r == '_'
}

func prepareElasticsearchMultiMatchQuery(query string, fieldCount int) (string, bool) {
	characters := []rune(query)
	if fieldCount < 1 {
		fieldCount = 1
	}
	maximumCharacters := ElasticsearchMultiMatchLeafClauseBudget / fieldCount
	if maximumCharacters < 1 {
		maximumCharacters = 1
	}
	if len(characters) <= maximumCharacters {
		return query, false
	}
	executed := characters[:maximumCharacters]
	if isElasticsearchNonCJKWordRune(executed[len(executed)-1]) &&
		isElasticsearchNonCJKWordRune(characters[maximumCharacters]) {
		boundary := -1
		for i := len(executed) - 1; i >= 0; i-- {
			if !isElasticsearchNonCJKWordRune(executed[i]) {
				boundary = i
				break
			}
		}
		if boundary > 0 {
			executed = executed[:boundary]
		}
	}
	return string(executed), true
}

var elasticsearchKnowledgeBaseDocumentFields = []string{"title^4", "slug^3", "content"}

func buildElasticsearchKnowledgeBaseDocumentBody(
	scope app.SearchScope,
	params app.KnowledgeBaseDocumentSearchParams,
	normalizedQuery string,
	limit int,
) map[string]any {
	filter := make([]any, 0, 3)
	mustNot := make([]any, 0, 3)
	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	if workspaceID == "" {
		filter = append(filter, map[string]any{
			"term": map[string]any{"user_id": scope.UserID},
		})
		mustNot = append(mustNot, map[string]any{
			"exists": map[string]any{"field": "workspace_id"},
		})
	} else {
		filter = append(filter, map[string]any{
			"term": map[string]any{"workspace_id": workspaceID},
		})
		should := []any{
			map[string]any{
				"bool": map[string]any{
					"must_not": []any{
						map[string]any{"exists": map[string]any{"field": "visibility"}},
					},
				},
			},
			map[string]any{"term": map[string]any{"visibility": "public"}},
		}
		if scope.CallerAgentVisibility != "public" {
			should = append(should, map[string]any{
				"term": map[string]any{"user_id": scope.UserID},
			})
		}
		filter = append(filter, map[string]any{
			"bool": map[string]any{
				"minimum_should_match": 1,
				"should":               should,
			},
		})
	}
	filter = append(filter, map[string]any{
		"terms": map[string]any{"knowledge_base_ids": params.KnowledgeBaseIDs},
	})
	mustNot = append(mustNot,
		map[string]any{"term": map[string]any{"fts_search_sync_deleted": true}},
		map[string]any{"term": map[string]any{"file_type": "custom/folder"}},
	)

	executedQuery, _ := prepareElasticsearchMultiMatchQuery(
		normalizedQuery, len(elasticsearchKnowledgeBaseDocumentFields),
	)
	fields := make([]any, len(elasticsearchKnowledgeBaseDocumentFields))
	for i, field := range elasticsearchKnowledgeBaseDocumentFields {
		fields[i] = field
	}

	return map[string]any{
		"_source": false,
		"query": map[string]any{
			"bool": map[string]any{
				"filter": filter,
				"must": []any{
					map[string]any{
						"multi_match": map[string]any{
							"fields":   fields,
							"operator": "and",
							"query":    executedQuery,
							"type":     "best_fields",
						},
					},
				},
				"must_not": mustNot,
			},
		},
		"highlight": map[string]any{
			"fields": map[string]any{
				"title":   map[string]any{},
				"slug":    map[string]any{},
				"content": map[string]any{},
			},
		},
		"size": limit * ElasticsearchCandidateMultiplier,
		"sort": []any{
			map[string]any{"_score": "desc"},
			map[string]any{"id": "asc"},
		},
	}
}

// SearchKnowledgeBaseDocuments implements app.KnowledgeBaseDocumentSearcher
// over the baseline Elasticsearch documents alias and query mapping. When a
// database was supplied, hits are hydrated through PostgreSQL with the same
// scope, visibility and knowledge-base membership rules as
// hydrateKnowledgeBaseDocuments; otherwise fields are read from highlight and
// _source.
func (c *ElasticsearchFtsSearchHTTPClient) SearchKnowledgeBaseDocuments(
	ctx context.Context,
	scope app.SearchScope,
	params app.KnowledgeBaseDocumentSearchParams,
) ([]app.FtsSearchKnowledgeBaseDocumentHit, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, elasticsearchContextError(err)
	}
	if c == nil || c.httpClient == nil || c.baseURL == nil || c.namespace == "" {
		return nil, &ElasticsearchFtsSearchError{Code: ElasticsearchErrorInvalidConfig}
	}
	normalizedQuery := normalizeElasticsearchQuery(params.Query)
	if normalizedQuery == "" || len(params.KnowledgeBaseIDs) == 0 {
		return []app.FtsSearchKnowledgeBaseDocumentHit{}, nil
	}
	limit := params.TopK
	if limit <= 0 {
		return nil, &ElasticsearchFtsSearchError{
			Code:  ElasticsearchErrorInvalidQuery,
			cause: errors.New("search limit must be positive"),
		}
	}

	index := c.namespace + "-documents"
	body := buildElasticsearchKnowledgeBaseDocumentBody(scope, params, normalizedQuery, limit)
	response, err := c.Search(ctx, index, body)
	if err != nil {
		return nil, err
	}
	return c.mapKnowledgeBaseDocumentHits(ctx, scope, params, response.Hits, limit)
}

type elasticsearchKnowledgeBaseDocumentCandidate struct {
	hit   ElasticsearchFtsSearchResponseHit
	score float64
}

type hydratedElasticsearchDocument struct {
	ID              string
	FileID          sql.NullString
	KnowledgeBaseID sql.NullString
	Title           sql.NullString
	Filename        sql.NullString
	UpdatedAt       time.Time
	Content         sql.NullString
	MatchingKBID    string
}

func (c *ElasticsearchFtsSearchHTTPClient) mapKnowledgeBaseDocumentHits(
	ctx context.Context,
	scope app.SearchScope,
	params app.KnowledgeBaseDocumentSearchParams,
	rawHits []ElasticsearchFtsSearchResponseHit,
	limit int,
) ([]app.FtsSearchKnowledgeBaseDocumentHit, error) {
	seen := make(map[string]struct{}, len(rawHits))
	candidates := make([]elasticsearchKnowledgeBaseDocumentCandidate, 0, len(rawHits))
	for _, hit := range rawHits {
		if hit.ID == "" {
			continue
		}
		if _, ok := seen[hit.ID]; ok {
			continue
		}
		seen[hit.ID] = struct{}{}
		candidates = append(candidates, elasticsearchKnowledgeBaseDocumentCandidate{hit: hit, score: hit.Score})
	}
	if len(candidates) == 0 {
		return []app.FtsSearchKnowledgeBaseDocumentHit{}, nil
	}

	var hydrated map[string]hydratedElasticsearchDocument
	if c.db != nil {
		var err error
		hydrated, err = c.hydrateKnowledgeBaseDocuments(ctx, scope, params.KnowledgeBaseIDs, candidates)
		if err != nil {
			return nil, err
		}
	}

	authorized := make([]elasticsearchKnowledgeBaseDocumentCandidate, 0, len(candidates))
	if c.db != nil {
		for _, item := range candidates {
			if _, ok := hydrated[item.hit.ID]; ok {
				authorized = append(authorized, item)
			}
		}
	} else {
		authorized = candidates
	}

	maxScore := 0.0
	for _, item := range authorized {
		if item.score > maxScore {
			maxScore = item.score
		}
	}
	if len(authorized) > limit {
		authorized = authorized[:limit]
	}

	result := make([]app.FtsSearchKnowledgeBaseDocumentHit, 0, len(authorized))
	for _, item := range authorized {
		relevance := 3.0
		if maxScore > 0 {
			relevance = 1 + 2*(1-item.score/maxScore)
		}
		hit := app.FtsSearchKnowledgeBaseDocumentHit{
			DocumentID: item.hit.ID,
			Relevance:  relevance,
		}
		highlightSnippet := firstElasticsearchHighlight(item.hit.Highlight, "content")
		if row, ok := hydrated[item.hit.ID]; ok {
			hit.FileID = nullableStringPointer(row.FileID)
			hit.KnowledgeBaseID = row.MatchingKBID
			title := row.Title.String
			if !row.Title.Valid || title == "" {
				title = row.Filename.String
			}
			hit.Title = fallbackElasticsearchTitle(title)
			hit.UpdatedAt = row.UpdatedAt
			if highlightSnippet != "" {
				hit.Snippet = truncateSearchSnippet(highlightSnippet)
			} else {
				hit.Snippet = truncateSearchSnippet(row.Content.String)
			}
			result = append(result, hit)
			continue
		}

		source := item.hit.Source
		if value, ok := sourceString(source, "file_id"); ok && value != "" {
			hit.FileID = &value
		}
		hit.KnowledgeBaseID = elasticsearchSourceKnowledgeBaseID(source, params.KnowledgeBaseIDs)
		title, _ := sourceString(source, "title")
		if title == "" {
			title, _ = sourceString(source, "filename")
		}
		hit.Title = fallbackElasticsearchTitle(title)
		if updated, ok := sourceString(source, "updated_at"); ok && updated != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, updated); err == nil {
				hit.UpdatedAt = parsed
			}
		}
		if highlightSnippet != "" {
			hit.Snippet = truncateSearchSnippet(highlightSnippet)
		} else if content, ok := sourceString(source, "content"); ok && content != "" {
			hit.Snippet = truncateSearchSnippet(content)
		}
		result = append(result, hit)
	}
	return result, nil
}

func nullableStringPointer(value sql.NullString) *string {
	if !value.Valid || value.String == "" {
		return nil
	}
	copied := value.String
	return &copied
}

func fallbackElasticsearchTitle(title string) string {
	if title == "" {
		return "Untitled"
	}
	return title
}

func firstElasticsearchHighlight(highlight map[string][]string, field string) string {
	if len(highlight) == 0 {
		return ""
	}
	for _, fragment := range highlight[field] {
		if strings.TrimSpace(fragment) != "" {
			return fragment
		}
	}
	return ""
}

func sourceString(source map[string]any, field string) (string, bool) {
	if len(source) == 0 {
		return "", false
	}
	value, ok := source[field]
	if !ok || value == nil {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}

func elasticsearchSourceKnowledgeBaseID(source map[string]any, requested []string) string {
	if value, ok := sourceString(source, "knowledge_base_id"); ok && value != "" {
		return value
	}
	rawIDs, ok := source["knowledge_base_ids"]
	if !ok {
		return ""
	}
	requestedSet := make(map[string]struct{}, len(requested))
	for _, id := range requested {
		requestedSet[id] = struct{}{}
	}
	values := make([]string, 0)
	switch typed := rawIDs.(type) {
	case []any:
		for _, item := range typed {
			if text, ok := item.(string); ok && text != "" {
				values = append(values, text)
			}
		}
	case []string:
		values = append(values, typed...)
	}
	sort.Strings(values)
	for _, value := range values {
		if _, ok := requestedSet[value]; ok {
			return value
		}
	}
	if len(values) > 0 {
		return values[0]
	}
	return ""
}

func buildElasticsearchDocumentScopePredicate(
	scope app.SearchScope,
	start int,
) (string, []any) {
	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	if workspaceID == "" {
		return fmt.Sprintf("d.user_id = $%d AND d.workspace_id IS NULL", start),
			[]any{scope.UserID}
	}
	if scope.CallerAgentVisibility == "public" {
		return fmt.Sprintf(
				"d.workspace_id = $%d AND (d.visibility IS NULL OR d.visibility = 'public')",
				start,
			),
			[]any{workspaceID}
	}
	return fmt.Sprintf(
			"d.workspace_id = $%d AND (d.visibility IS NULL OR d.visibility = 'public' OR (d.visibility IN ('private', 'owner') AND d.user_id = $%d))",
			start, start+1,
		),
		[]any{workspaceID, scope.UserID}
}

func buildElasticsearchKnowledgeBaseFileScopePredicate(
	scope app.SearchScope,
	start int,
) (string, []any) {
	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	if workspaceID == "" {
		return fmt.Sprintf("kbf.user_id = $%d AND kbf.workspace_id IS NULL", start),
			[]any{scope.UserID}
	}
	return fmt.Sprintf("kbf.workspace_id = $%d", start), []any{workspaceID}
}

func (c *ElasticsearchFtsSearchHTTPClient) hydrateKnowledgeBaseDocuments(
	ctx context.Context,
	scope app.SearchScope,
	knowledgeBaseIDs []string,
	candidates []elasticsearchKnowledgeBaseDocumentCandidate,
) (map[string]hydratedElasticsearchDocument, error) {
	hitIDs := make([]string, 0, len(candidates))
	for _, item := range candidates {
		hitIDs = append(hitIDs, item.hit.ID)
	}
	scopeSQL, scopeArgs := buildElasticsearchDocumentScopePredicate(scope, 2)
	query := fmt.Sprintf(
		`SELECT d.id, d.file_id, d.knowledge_base_id, d.title, d.filename, d.updated_at,
			left(d.content, 301)
		 FROM documents d
		 WHERE d.id = ANY($1)
			AND (%s)
			AND d.is_deleted IS NOT TRUE
			AND d.file_type <> 'custom/folder'
			AND NOT COALESCE(d.metadata ? 'agentShare', false)
			AND NOT EXISTS (
				SELECT 1 FROM files f
				WHERE f.id = d.file_id
					AND COALESCE(f.metadata ? 'agentShare', false)
			)`,
		scopeSQL,
	)
	args := make([]any, 0, len(scopeArgs)+1)
	args = append(args, hitIDs)
	args = append(args, scopeArgs...)
	rows, err := c.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("knowledge/wiring: hydrate elasticsearch documents: %w", err)
	}
	defer func() { _ = rows.Close() }()

	rowsByID := make(map[string]hydratedElasticsearchDocument)
	fileIDs := make([]string, 0)
	fileSeen := make(map[string]struct{})
	for rows.Next() {
		var row hydratedElasticsearchDocument
		if scanErr := rows.Scan(
			&row.ID,
			&row.FileID,
			&row.KnowledgeBaseID,
			&row.Title,
			&row.Filename,
			&row.UpdatedAt,
			&row.Content,
		); scanErr != nil {
			return nil, fmt.Errorf("knowledge/wiring: scan hydrated elasticsearch document: %w", scanErr)
		}
		rowsByID[row.ID] = row
		if row.FileID.Valid && row.FileID.String != "" {
			if _, ok := fileSeen[row.FileID.String]; !ok {
				fileSeen[row.FileID.String] = struct{}{}
				fileIDs = append(fileIDs, row.FileID.String)
			}
		}
	}
	if iterErr := rows.Err(); iterErr != nil {
		return nil, fmt.Errorf("knowledge/wiring: iterate hydrated elasticsearch documents: %w", iterErr)
	}

	requested := make(map[string]struct{}, len(knowledgeBaseIDs))
	for _, id := range knowledgeBaseIDs {
		requested[id] = struct{}{}
	}
	knowledgeBaseIDsByFile := make(map[string][]string)
	if len(fileIDs) > 0 {
		fileScopeSQL, fileScopeArgs := buildElasticsearchKnowledgeBaseFileScopePredicate(scope, 3)
		linkQuery := fmt.Sprintf(
			`SELECT kbf.file_id, kbf.knowledge_base_id
			 FROM knowledge_base_files kbf
			 WHERE kbf.file_id = ANY($1)
				AND kbf.knowledge_base_id = ANY($2)
				AND (%s)`,
			fileScopeSQL,
		)
		linkArgs := make([]any, 0, len(fileScopeArgs)+2)
		linkArgs = append(linkArgs, fileIDs, knowledgeBaseIDs)
		linkArgs = append(linkArgs, fileScopeArgs...)
		linkRows, linkErr := c.db.QueryContext(ctx, linkQuery, linkArgs...)
		if linkErr != nil {
			return nil, fmt.Errorf("knowledge/wiring: hydrate elasticsearch knowledge base links: %w", linkErr)
		}
		for linkRows.Next() {
			var fileID, knowledgeBaseID string
			if scanErr := linkRows.Scan(&fileID, &knowledgeBaseID); scanErr != nil {
				_ = linkRows.Close()
				return nil, fmt.Errorf(
					"knowledge/wiring: scan hydrated elasticsearch knowledge base link: %w", scanErr,
				)
			}
			knowledgeBaseIDsByFile[fileID] = append(
				knowledgeBaseIDsByFile[fileID], knowledgeBaseID,
			)
		}
		if iterErr := linkRows.Err(); iterErr != nil {
			_ = linkRows.Close()
			return nil, fmt.Errorf(
				"knowledge/wiring: iterate hydrated elasticsearch knowledge base links: %w", iterErr,
			)
		}
		if closeErr := linkRows.Close(); closeErr != nil {
			return nil, fmt.Errorf(
				"knowledge/wiring: close hydrated elasticsearch knowledge base links: %w", closeErr,
			)
		}
		for fileID, ids := range knowledgeBaseIDsByFile {
			sort.Strings(ids)
			knowledgeBaseIDsByFile[fileID] = ids
		}
	}

	result := make(map[string]hydratedElasticsearchDocument, len(rowsByID))
	for id, row := range rowsByID {
		matching := ""
		if row.KnowledgeBaseID.Valid {
			if _, ok := requested[row.KnowledgeBaseID.String]; ok {
				matching = row.KnowledgeBaseID.String
			}
		}
		if matching == "" && row.FileID.Valid {
			for _, knowledgeBaseID := range knowledgeBaseIDsByFile[row.FileID.String] {
				if _, ok := requested[knowledgeBaseID]; ok {
					matching = knowledgeBaseID
					break
				}
			}
		}
		if matching == "" {
			continue
		}
		row.MatchingKBID = matching
		result[id] = row
	}
	return result, nil
}
