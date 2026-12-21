package wiring

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

// KnowledgeBaseAdapterOption customizes KnowledgeBaseAdapter.
type KnowledgeBaseAdapterOption func(*KnowledgeBaseAdapter)

// WithKnowledgeBaseEmbedding injects the embedding provider used by the
// knowledge-base vector search path. Nil keeps the vector path unconfigured;
// the BM25 document path still works.
func WithKnowledgeBaseEmbedding(provider EmbeddingProvider) KnowledgeBaseAdapterOption {
	return func(a *KnowledgeBaseAdapter) {
		if provider != nil {
			a.embedding = provider
		}
	}
}

// WithKnowledgeBaseClock overrides the clock used by the scoped stores.
func WithKnowledgeBaseClock(now func() time.Time) KnowledgeBaseAdapterOption {
	return func(a *KnowledgeBaseAdapter) {
		if now != nil {
			a.now = now
		}
	}
}

// KnowledgeBaseAdapter implements tools.KnowledgeBasePort over the knowledge
// domain's PostgreSQL stores and document write flow.
type KnowledgeBaseAdapter struct {
	db        *sql.DB
	embedding EmbeddingProvider
	now       func() time.Time
}

var _ tools.KnowledgeBasePort = (*KnowledgeBaseAdapter)(nil)

// NewKnowledgeBaseAdapter builds the real knowledge-base tool port over db.
func NewKnowledgeBaseAdapter(
	db *sql.DB,
	opts ...KnowledgeBaseAdapterOption,
) *KnowledgeBaseAdapter {
	adapter := &KnowledgeBaseAdapter{db: db, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(adapter)
		}
	}
	return adapter
}

func (a *KnowledgeBaseAdapter) ready() error {
	if a == nil || a.db == nil {
		return fmt.Errorf("%w: knowledge database is not configured", tools.ErrUnavailable)
	}
	return nil
}

func knowledgeScopeActor(scope tools.Scope) (app.Actor, error) {
	userID := strings.TrimSpace(scope.UserID)
	if userID == "" {
		return app.Actor{}, tools.ErrPermissionDenied
	}
	return app.Actor{
		UserID:      userID,
		WorkspaceID: strings.TrimSpace(scope.WorkspaceID),
	}, nil
}

func knowledgeWorkspacePtr(actor app.Actor) *string {
	if actor.WorkspaceID == "" {
		return nil
	}
	value := actor.WorkspaceID
	return &value
}

func (a *KnowledgeBaseAdapter) requireWorkspaceMember(ctx context.Context, actor app.Actor) error {
	if actor.WorkspaceID == "" {
		return nil
	}
	active, err := NewDocumentViewAccessResolver(
		a.db,
		WithDocumentViewAccessClock(a.now),
	).IsActiveWorkspaceMember(ctx, actor)
	if err != nil {
		return mapKnowledgeToolError(err)
	}
	if !active {
		return tools.ErrPermissionDenied
	}
	return nil
}

func (a *KnowledgeBaseAdapter) assertScopedPermission(
	ctx context.Context,
	actor app.Actor,
	action string,
) error {
	if actor.WorkspaceID == "" {
		return nil
	}
	err := NewKnowledgeBaseAccess(
		a.db,
		WithKnowledgeBaseAccessClock(a.now),
	).AssertWorkspaceScopedPermission(ctx, actor, action)
	if err != nil {
		return mapKnowledgeToolError(err)
	}
	return nil
}

func (a *KnowledgeBaseAdapter) assertContentsReadable(
	ctx context.Context,
	actor app.Actor,
	ids []string,
) error {
	if actor.WorkspaceID == "" || len(ids) == 0 {
		return nil
	}
	err := NewKnowledgeBaseAccess(
		a.db,
		WithKnowledgeBaseAccessClock(a.now),
	).AssertContentsNotInRestrictedKnowledgeBase(ctx, actor, ids)
	if err != nil {
		return mapKnowledgeToolError(err)
	}
	return nil
}

func mapKnowledgeToolError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, store.ErrNilDB) {
		return fmt.Errorf("%w: knowledge database is not configured", tools.ErrUnavailable)
	}
	if appErr, ok := app.AsError(err); ok {
		switch appErr.Kind() {
		case app.ErrorKindBadRequest:
			return fmt.Errorf("%w: %s", tools.ErrInvalidInput, appErr.Message())
		case app.ErrorKindNotFound:
			return fmt.Errorf("%w: %s", tools.ErrNotFound, appErr.Message())
		case app.ErrorKindForbidden:
			return fmt.Errorf("%w: %s", tools.ErrPermissionDenied, appErr.Message())
		case app.ErrorKindUnauthenticated:
			return fmt.Errorf("%w: authentication is required", tools.ErrPermissionDenied)
		case app.ErrorKindConflict:
			return fmt.Errorf("%w: %s", tools.ErrConflict, appErr.Message())
		case app.ErrorKindPreconditionFailed:
			return fmt.Errorf("%w: %s", tools.ErrFailedPrecondition, appErr.Message())
		case app.ErrorKindUnimplemented:
			return fmt.Errorf("%w: %s", tools.ErrUnavailable, appErr.Message())
		default:
			return err
		}
	}
	switch {
	case errors.Is(err, store.ErrInvalidInput):
		return fmt.Errorf("%w: invalid knowledge input", tools.ErrInvalidInput)
	case errors.Is(err, store.ErrConflict):
		return fmt.Errorf("%w: knowledge resource conflict", tools.ErrConflict)
	case errors.Is(err, store.ErrNotFound),
		errors.Is(err, store.ErrDocumentNotFound),
		errors.Is(err, store.ErrFileNotFound),
		errors.Is(err, store.ErrReferenceViolation):
		return fmt.Errorf("%w: knowledge resource not found", tools.ErrNotFound)
	case errors.Is(err, store.ErrUserMemoryNotFound),
		errors.Is(err, store.ErrUserMemoryChildNotFound):
		return fmt.Errorf("%w: user memory not found", tools.ErrNotFound)
	default:
		return err
	}
}

func knowledgeFileItem(record *store.FileRecord) tools.KnowledgeFileItem {
	if record == nil {
		return tools.KnowledgeFileItem{}
	}
	return tools.KnowledgeFileItem{
		ID:         record.ID,
		Name:       record.Name,
		FileType:   record.FileType,
		SourceType: "file",
		Size:       int64(record.Size),
		UpdatedAt:  formatToolTime(record.UpdatedAt),
	}
}

func knowledgeDocumentItem(record *store.DocumentRecord) (tools.KnowledgeFileItem, time.Time) {
	if record == nil {
		return tools.KnowledgeFileItem{}, time.Time{}
	}
	name := record.Title
	if strings.TrimSpace(name) == "" {
		name = record.Filename
	}
	if strings.TrimSpace(name) == "" {
		name = "Untitled"
	}
	item := tools.KnowledgeFileItem{
		ID:         record.ID,
		Name:       name,
		FileType:   record.FileType,
		SourceType: record.SourceType,
		Size:       int64(record.TotalCharCount),
		UpdatedAt:  formatToolTime(record.UpdatedAt),
	}
	if item.SourceType == "" {
		item.SourceType = "document"
	}
	return item, record.UpdatedAt
}

func formatToolTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func knowledgeBaseInfo(record *store.KnowledgeBaseRecord) tools.KnowledgeBaseInfo {
	if record == nil {
		return tools.KnowledgeBaseInfo{}
	}
	return tools.KnowledgeBaseInfo{
		ID:          record.ID,
		Name:        record.Name,
		Description: record.Description,
		Avatar:      record.Avatar,
		UpdatedAt:   formatToolTime(record.UpdatedAt),
	}
}

func isKnowledgeCategory(value string) bool {
	if value == "" {
		return true
	}
	for _, candidate := range tools.KnowledgeFileCategories {
		if value == candidate {
			return true
		}
	}
	return false
}

func (a *KnowledgeBaseAdapter) queryAllDocuments(
	ctx context.Context,
	documents *store.DocumentStore,
	params store.QueryDocumentsParams,
) ([]*store.DocumentRecord, error) {
	const pageSize = 200
	items := make([]*store.DocumentRecord, 0)
	for offset := 0; ; {
		page := pageSize
		start := offset
		params.PageSize = &page
		params.Offset = &start
		result, err := documents.QueryDocuments(ctx, params)
		if err != nil {
			return nil, err
		}
		items = append(items, result.Items...)
		offset += len(result.Items)
		if len(result.Items) == 0 || int64(offset) >= result.Total {
			break
		}
	}
	return items, nil
}

type knowledgeListItem struct {
	item    tools.KnowledgeFileItem
	updated time.Time
}

func sortAndSliceKnowledgeItems(
	items []knowledgeListItem,
	limit, offset int,
) ([]tools.KnowledgeFileItem, int, bool) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].updated.Equal(items[j].updated) {
			return items[i].item.ID < items[j].item.ID
		}
		return items[i].updated.After(items[j].updated)
	})
	total := len(items)
	if offset >= total {
		return []tools.KnowledgeFileItem{}, total, false
	}
	end := offset + limit
	if end > total {
		end = total
	}
	page := make([]tools.KnowledgeFileItem, 0, end-offset)
	for _, entry := range items[offset:end] {
		page = append(page, entry.item)
	}
	return page, total, end < total
}

// ListFiles returns files and standalone documents visible in the caller's
// resource library.
func (a *KnowledgeBaseAdapter) ListFiles(
	ctx context.Context,
	scope tools.Scope,
	query tools.KnowledgeListFilesQuery,
) (tools.KnowledgeFileList, error) {
	if err := a.ready(); err != nil {
		return tools.KnowledgeFileList{}, err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return tools.KnowledgeFileList{}, err
	}
	if !isKnowledgeCategory(query.Category) || query.Limit < 1 || query.Limit > 100 || query.Offset < 0 {
		return tools.KnowledgeFileList{}, tools.ErrInvalidInput
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return tools.KnowledgeFileList{}, err
	}

	filesStore := store.NewFileWriteStore(a.db, store.FileWriteStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
		Clock:       a.now,
	})
	fileResult, err := filesStore.QueryFiles(ctx, store.QueryFilesParams{
		Category: query.Category,
		Keyword:  strings.TrimSpace(query.Query),
	})
	if err != nil {
		return tools.KnowledgeFileList{}, mapKnowledgeToolError(err)
	}

	combined := make([]knowledgeListItem, 0, len(fileResult.Items))
	for _, record := range fileResult.Items {
		combined = append(combined, knowledgeListItem{
			item:    knowledgeFileItem(record),
			updated: record.UpdatedAt,
		})
	}

	if query.Category == "" || query.Category == "documents" {
		documents := store.NewDocumentStore(a.db, store.DocumentStoreOptions{
			UserID:      actor.UserID,
			WorkspaceID: knowledgeWorkspacePtr(actor),
		})
		docs, docErr := a.queryAllDocuments(ctx, documents, store.QueryDocumentsParams{
			Keyword: strings.TrimSpace(query.Query),
		})
		if docErr != nil {
			return tools.KnowledgeFileList{}, mapKnowledgeToolError(docErr)
		}
		for _, record := range docs {
			if record == nil || record.SourceType == "file" {
				continue
			}
			item, updated := knowledgeDocumentItem(record)
			combined = append(combined, knowledgeListItem{item: item, updated: updated})
		}
	}

	page, total, hasMore := sortAndSliceKnowledgeItems(combined, query.Limit, query.Offset)
	return tools.KnowledgeFileList{Files: page, HasMore: hasMore, Total: total}, nil
}

// GetFileDetail returns a file or document detail visible to the caller.
func (a *KnowledgeBaseAdapter) GetFileDetail(
	ctx context.Context,
	scope tools.Scope,
	id string,
) (*tools.KnowledgeFileDetail, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, tools.ErrInvalidInput
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return nil, err
	}
	if err := a.assertContentsReadable(ctx, actor, []string{id}); err != nil {
		return nil, err
	}

	if strings.HasPrefix(id, "docs_") {
		documents := store.NewDocumentStore(a.db, store.DocumentStoreOptions{
			UserID:      actor.UserID,
			WorkspaceID: knowledgeWorkspacePtr(actor),
		})
		record, findErr := documents.FindByIDFull(ctx, id)
		if findErr != nil {
			return nil, mapKnowledgeToolError(findErr)
		}
		if record == nil {
			return nil, tools.ErrNotFound
		}
		name := record.Title
		if strings.TrimSpace(name) == "" {
			name = record.Filename
		}
		if strings.TrimSpace(name) == "" {
			name = "Untitled"
		}
		return &tools.KnowledgeFileDetail{
			ID:         record.ID,
			Name:       name,
			FileType:   record.FileType,
			SourceType: record.SourceType,
			Size:       int64(record.TotalCharCount),
			URL:        record.Source,
			CreatedAt:  formatToolTime(record.CreatedAt),
			UpdatedAt:  formatToolTime(record.UpdatedAt),
		}, nil
	}

	filesStore := store.NewFileStore(a.db, store.FileStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
	})
	record, findErr := filesStore.FindByID(ctx, id)
	if findErr != nil {
		return nil, mapKnowledgeToolError(findErr)
	}
	if record == nil {
		return nil, tools.ErrNotFound
	}
	return &tools.KnowledgeFileDetail{
		ID:         record.ID,
		Name:       record.Name,
		FileType:   record.FileType,
		SourceType: "file",
		Size:       int64(record.Size),
		URL:        record.URL,
		CreatedAt:  formatToolTime(record.CreatedAt),
		UpdatedAt:  formatToolTime(record.UpdatedAt),
	}, nil
}

// ListKnowledgeBases lists user-visible knowledge bases in caller scope.
func (a *KnowledgeBaseAdapter) ListKnowledgeBases(
	ctx context.Context,
	scope tools.Scope,
) ([]tools.KnowledgeBaseInfo, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return nil, err
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return nil, err
	}
	kbStore := store.NewKnowledgeBaseStore(a.db, store.KnowledgeBaseStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
	})
	records, err := kbStore.Query(ctx, store.KnowledgeBaseQueryOptions{})
	if err != nil {
		return nil, mapKnowledgeToolError(err)
	}

	restricted := make(map[string]struct{})
	if actor.WorkspaceID != "" {
		ids, restrictErr := NewKnowledgeBaseAccess(
			a.db,
			WithKnowledgeBaseAccessClock(a.now),
		).RestrictedKnowledgeBaseIDs(ctx, actor)
		if restrictErr != nil {
			return nil, mapKnowledgeToolError(restrictErr)
		}
		for _, id := range ids {
			restricted[id] = struct{}{}
		}
	}

	items := make([]tools.KnowledgeBaseInfo, 0, len(records))
	for i := range records {
		record := records[i]
		if _, hidden := restricted[record.ID]; hidden {
			continue
		}
		items = append(items, knowledgeBaseInfo(&record))
	}
	return items, nil
}

// ViewKnowledgeBase returns one browsable knowledge base with a page of its
// linked files and standalone documents.
func (a *KnowledgeBaseAdapter) ViewKnowledgeBase(
	ctx context.Context,
	scope tools.Scope,
	id string,
	limit, offset int,
) (*tools.KnowledgeBaseView, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" || limit < 1 || limit > 100 || offset < 0 {
		return nil, tools.ErrInvalidInput
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return nil, err
	}

	kbStore := store.NewKnowledgeBaseStore(a.db, store.KnowledgeBaseStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
	})
	record, findErr := kbStore.FindByID(ctx, id)
	if findErr != nil {
		return nil, mapKnowledgeToolError(findErr)
	}
	if record == nil {
		return nil, tools.ErrNotFound
	}
	if browseErr := NewKnowledgeBaseAccess(
		a.db,
		WithKnowledgeBaseAccessClock(a.now),
	).AssertKnowledgeBaseBrowsable(ctx, actor, id); browseErr != nil {
		return nil, mapKnowledgeToolError(browseErr)
	}

	fileIDs, idsErr := kbStore.FindFileIDsByKnowledgeBaseIDs(ctx, []string{id})
	if idsErr != nil {
		return nil, mapKnowledgeToolError(idsErr)
	}
	combined := make([]knowledgeListItem, 0, len(fileIDs))
	if len(fileIDs) > 0 {
		filesStore := store.NewFileStore(a.db, store.FileStoreOptions{
			UserID:      actor.UserID,
			WorkspaceID: knowledgeWorkspacePtr(actor),
		})
		files, filesErr := filesStore.FindByIDs(ctx, fileIDs)
		if filesErr != nil {
			return nil, mapKnowledgeToolError(filesErr)
		}
		for _, file := range files {
			combined = append(combined, knowledgeListItem{
				item:    knowledgeFileItem(file),
				updated: file.UpdatedAt,
			})
		}
	}

	documents := store.NewDocumentStore(a.db, store.DocumentStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
	})
	docs, docsErr := a.queryAllDocuments(ctx, documents, store.QueryDocumentsParams{
		KnowledgeBaseIDs: []string{id},
	})
	if docsErr != nil {
		return nil, mapKnowledgeToolError(docsErr)
	}
	for _, doc := range docs {
		if doc == nil || doc.FileID != "" || doc.SourceType == "file" {
			continue
		}
		item, updated := knowledgeDocumentItem(doc)
		combined = append(combined, knowledgeListItem{item: item, updated: updated})
	}

	page, total, hasMore := sortAndSliceKnowledgeItems(combined, limit, offset)
	return &tools.KnowledgeBaseView{
		KnowledgeBase: knowledgeBaseInfo(record),
		Files:         page,
		Total:         total,
		HasMore:       hasMore,
	}, nil
}

func (a *KnowledgeBaseAdapter) searchService(actor app.Actor) *app.KnowledgeBaseSearchService {
	return NewKnowledgeBaseSearchService(a.db, KnowledgeSearchConfig{
		UserID:      actor.UserID,
		WorkspaceID: actor.WorkspaceID,
		AskerID:     actor.UserID,
		Embedding:   a.embedding,
		Now:         a.now,
	})
}

func structSliceToMaps(value any) ([]map[string]any, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []map[string]any{}
	}
	return out, nil
}

// SearchKnowledgeBase searches the caller's browsable knowledge bases using
// the knowledge domain search orchestration.
func (a *KnowledgeBaseAdapter) SearchKnowledgeBase(
	ctx context.Context,
	scope tools.Scope,
	query string,
	topK int,
) (tools.KnowledgeSearchResult, error) {
	if err := a.ready(); err != nil {
		return tools.KnowledgeSearchResult{}, err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return tools.KnowledgeSearchResult{}, err
	}
	query = strings.TrimSpace(query)
	if query == "" || topK < 1 || topK > 100 {
		return tools.KnowledgeSearchResult{}, tools.ErrInvalidInput
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return tools.KnowledgeSearchResult{}, err
	}

	kbStore := store.NewKnowledgeBaseStore(a.db, store.KnowledgeBaseStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
	})
	records, err := kbStore.Query(ctx, store.KnowledgeBaseQueryOptions{})
	if err != nil {
		return tools.KnowledgeSearchResult{}, mapKnowledgeToolError(err)
	}
	restricted := make(map[string]struct{})
	if actor.WorkspaceID != "" {
		ids, restrictErr := NewKnowledgeBaseAccess(
			a.db,
			WithKnowledgeBaseAccessClock(a.now),
		).RestrictedKnowledgeBaseIDs(ctx, actor)
		if restrictErr != nil {
			return tools.KnowledgeSearchResult{}, mapKnowledgeToolError(restrictErr)
		}
		for _, id := range ids {
			restricted[id] = struct{}{}
		}
	}
	knowledgeIDs := make([]string, 0, len(records))
	for _, record := range records {
		if _, hidden := restricted[record.ID]; hidden {
			continue
		}
		knowledgeIDs = append(knowledgeIDs, record.ID)
	}
	if len(knowledgeIDs) == 0 {
		return tools.KnowledgeSearchResult{
			Chunks:       []map[string]any{},
			Documents:    []tools.KnowledgeDocumentHit{},
			FileResults:  []map[string]any{},
			Scope:        "none",
			TotalResults: 0,
		}, nil
	}

	result, err := a.searchService(actor).SemanticSearchForChat(ctx, app.SemanticSearchInput{
		Query:        query,
		TopK:         &topK,
		KnowledgeIDs: knowledgeIDs,
	})
	if err != nil {
		return tools.KnowledgeSearchResult{}, mapKnowledgeToolError(err)
	}
	chunks, err := structSliceToMaps(result.Chunks)
	if err != nil {
		return tools.KnowledgeSearchResult{}, err
	}
	fileResults, err := structSliceToMaps(result.FileResults)
	if err != nil {
		return tools.KnowledgeSearchResult{}, err
	}
	documents := make([]tools.KnowledgeDocumentHit, 0, len(result.Documents))
	for _, doc := range result.Documents {
		fileID := ""
		if doc.FileID != nil {
			fileID = *doc.FileID
		}
		documents = append(documents, tools.KnowledgeDocumentHit{
			DocumentID:      doc.DocumentID,
			FileID:          fileID,
			KnowledgeBaseID: doc.KnowledgeBaseID,
			Relevance:       doc.Relevance,
			Snippet:         doc.Snippet,
			Title:           doc.Title,
			UpdatedAt:       formatToolTime(doc.UpdatedAt),
		})
	}
	var errMap map[string]string
	if result.Errors != nil {
		errMap = map[string]string{}
		if result.Errors.BM25 != "" {
			errMap["bm25"] = result.Errors.BM25
		}
		if result.Errors.Vector != "" {
			errMap["vector"] = result.Errors.Vector
		}
		if len(errMap) == 0 {
			errMap = nil
		}
	}
	return tools.KnowledgeSearchResult{
		Chunks:       chunks,
		Documents:    documents,
		FileResults:  fileResults,
		Errors:       errMap,
		TotalResults: len(chunks) + len(documents),
	}, nil
}

// ReadKnowledge reads bounded windows of the requested visible resources.
func (a *KnowledgeBaseAdapter) ReadKnowledge(
	ctx context.Context,
	scope tools.Scope,
	fileIDs []string,
	limit, offset int,
) ([]tools.KnowledgeFileContent, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return nil, err
	}
	if len(fileIDs) == 0 || limit < 1 || limit > 2000 || offset < 1 {
		return nil, tools.ErrInvalidInput
	}
	ids := make([]string, len(fileIDs))
	for i, raw := range fileIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, tools.ErrInvalidInput
		}
		ids[i] = id
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return nil, err
	}

	contents, err := a.searchService(actor).GetFileContents(ctx, ids)
	if err != nil {
		return nil, mapKnowledgeToolError(err)
	}
	results := make([]tools.KnowledgeFileContent, 0, len(contents))
	for _, file := range contents {
		if file.Error != "" {
			results = append(results, tools.KnowledgeFileContent{
				FileID:   file.FileID,
				Filename: file.Filename,
				Preview:  file.Preview,
				Error:    file.Error,
			})
			continue
		}
		content, startLine, endLine, truncated, totalLines := sliceKnowledgeReadWindow(
			file.Content, limit, offset,
		)
		totalChars := file.TotalCharCount
		if totalChars == 0 && file.Content != "" {
			totalChars = len([]rune(file.Content))
		}
		results = append(results, tools.KnowledgeFileContent{
			FileID:         file.FileID,
			Filename:       file.Filename,
			Content:        content,
			Preview:        firstLines(content, 5),
			StartLine:      startLine,
			EndLine:        endLine,
			TotalCharCount: totalChars,
			TotalLineCount: totalLines,
			Truncated:      truncated,
		})
	}
	return results, nil
}

func sliceKnowledgeReadWindow(
	content string,
	limit, offset int,
) (window string, startLine, endLine int, truncated bool, totalLines int) {
	lines := strings.Split(content, "\n")
	totalLines = len(lines)
	if offset < 1 {
		offset = 1
	}
	if offset > totalLines {
		return "", offset, totalLines, false, totalLines
	}
	startLine = offset
	endLine = startLine + limit - 1
	if endLine > totalLines {
		endLine = totalLines
	}
	window = strings.Join(lines[startLine-1:endLine], "\n")
	truncated = startLine > 1 || endLine < totalLines
	return window, startLine, endLine, truncated, totalLines
}

func firstLines(value string, count int) string {
	if value == "" || count <= 0 {
		return ""
	}
	lines := strings.Split(value, "\n")
	if len(lines) > count {
		lines = lines[:count]
	}
	return strings.Join(lines, "\n")
}

// CreateKnowledgeBase creates a knowledge base in the caller's scope.
func (a *KnowledgeBaseAdapter) CreateKnowledgeBase(
	ctx context.Context,
	scope tools.Scope,
	name string,
	description *string,
) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", tools.ErrInvalidInput
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return "", err
	}
	if err := a.assertScopedPermission(ctx, actor, "knowledge_base:create"); err != nil {
		return "", err
	}
	if description != nil {
		trimmed := strings.TrimSpace(*description)
		description = &trimmed
	}
	kbStore := store.NewKnowledgeBaseStore(a.db, store.KnowledgeBaseStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
	})
	record, createErr := kbStore.Create(ctx, store.CreateKnowledgeBaseInput{
		Name:        name,
		Description: description,
	})
	if createErr != nil {
		return "", mapKnowledgeToolError(createErr)
	}
	if record == nil {
		return "", errors.New("knowledge base create returned no row")
	}
	return record.ID, nil
}

// DeleteKnowledgeBase deletes one manageable knowledge base.
func (a *KnowledgeBaseAdapter) DeleteKnowledgeBase(
	ctx context.Context,
	scope tools.Scope,
	id string,
) error {
	if err := a.ready(); err != nil {
		return err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return tools.ErrInvalidInput
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return err
	}
	kbStore := store.NewKnowledgeBaseStore(a.db, store.KnowledgeBaseStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
	})
	record, findErr := kbStore.FindByID(ctx, id)
	if findErr != nil {
		return mapKnowledgeToolError(findErr)
	}
	if record == nil {
		return tools.ErrNotFound
	}
	if record.Type == "agent" || record.Type == "project" {
		return fmt.Errorf(
			"%w: this knowledge base belongs to an agent or project",
			tools.ErrPermissionDenied,
		)
	}
	if browseErr := NewKnowledgeBaseAccess(
		a.db,
		WithKnowledgeBaseAccessClock(a.now),
	).AssertKnowledgeBaseBrowsable(ctx, actor, id); browseErr != nil {
		return mapKnowledgeToolError(browseErr)
	}
	if err := a.assertScopedPermission(ctx, actor, "knowledge_base:delete"); err != nil {
		return err
	}
	affected, deleteErr := kbStore.Delete(ctx, id)
	if deleteErr != nil {
		return mapKnowledgeToolError(deleteErr)
	}
	if affected == 0 {
		return tools.ErrNotFound
	}
	return nil
}

// CreateDocument creates a text/markdown document inside a knowledge base.
func (a *KnowledgeBaseAdapter) CreateDocument(
	ctx context.Context,
	scope tools.Scope,
	input tools.KnowledgeCreateDocumentInput,
) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(input.KnowledgeBaseID) == "" || strings.TrimSpace(input.Title) == "" {
		return "", tools.ErrInvalidInput
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return "", err
	}
	if err := a.assertScopedPermission(ctx, actor, "knowledge_base:update"); err != nil {
		return "", err
	}
	parentID := ""
	if input.ParentID != nil {
		parentID = strings.TrimSpace(*input.ParentID)
	}
	content := input.Content
	fileType := core.CustomDocumentFileType
	writeContext := NewDocumentWriteContext(a.db, actor)
	created, createErr := app.CreateDocumentFromInput(ctx, writeContext, app.CreateDocumentInput{
		Content:         &content,
		FileType:        &fileType,
		KnowledgeBaseID: strings.TrimSpace(input.KnowledgeBaseID),
		ParentID:        parentID,
		Title:           strings.TrimSpace(input.Title),
	})
	if createErr != nil {
		return "", mapKnowledgeToolError(createErr)
	}
	return created.ID, nil
}

// UpdateDocument updates title, content and/or parent of an existing document.
func (a *KnowledgeBaseAdapter) UpdateDocument(
	ctx context.Context,
	scope tools.Scope,
	input tools.KnowledgeUpdateDocumentInput,
) error {
	if err := a.ready(); err != nil {
		return err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return err
	}
	documentID := strings.TrimSpace(input.DocumentID)
	if documentID == "" {
		return tools.ErrInvalidInput
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return err
	}
	if err := a.assertScopedPermission(ctx, actor, "knowledge_base:update"); err != nil {
		return err
	}
	parent := app.AbsentString()
	if input.ParentID != nil {
		parent = app.StringValue(strings.TrimSpace(*input.ParentID))
	}
	writeContext := NewDocumentWriteContext(a.db, actor)
	_, updateErr := app.UpdateDocumentFromInput(ctx, writeContext, app.UpdateDocumentInput{
		ID:          documentID,
		Content:     input.Content,
		ParentID:    parent,
		Title:       input.Title,
		WriteSource: core.DocumentWriteSourceAgent,
	})
	return mapKnowledgeToolError(updateErr)
}

func (a *KnowledgeBaseAdapter) validateAccessibleFiles(
	ctx context.Context,
	actor app.Actor,
	fileIDs []string,
) error {
	documentIDs := make([]string, 0)
	directFileIDs := make([]string, 0)
	for _, raw := range fileIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			return tools.ErrInvalidInput
		}
		if strings.HasPrefix(id, "docs_") {
			documentIDs = append(documentIDs, id)
		} else {
			directFileIDs = append(directFileIDs, id)
		}
	}
	if len(directFileIDs) > 0 {
		filesStore := store.NewFileStore(a.db, store.FileStoreOptions{
			UserID:      actor.UserID,
			WorkspaceID: knowledgeWorkspacePtr(actor),
		})
		found, err := filesStore.FindByIDs(ctx, directFileIDs)
		if err != nil {
			return mapKnowledgeToolError(err)
		}
		if len(found) != len(uniqueStrings(directFileIDs)) {
			return tools.ErrNotFound
		}
	}
	if len(documentIDs) > 0 {
		documents := store.NewDocumentStore(a.db, store.DocumentStoreOptions{
			UserID:      actor.UserID,
			WorkspaceID: knowledgeWorkspacePtr(actor),
		})
		found, err := documents.FindByIDs(ctx, documentIDs)
		if err != nil {
			return mapKnowledgeToolError(err)
		}
		if len(found) != len(uniqueStrings(documentIDs)) {
			return tools.ErrNotFound
		}
	}
	return nil
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

// AddFiles links accessible files or documents to a knowledge base.
func (a *KnowledgeBaseAdapter) AddFiles(
	ctx context.Context,
	scope tools.Scope,
	knowledgeBaseID string,
	fileIDs []string,
) error {
	if err := a.ready(); err != nil {
		return err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return err
	}
	knowledgeBaseID = strings.TrimSpace(knowledgeBaseID)
	if knowledgeBaseID == "" || len(fileIDs) == 0 {
		return tools.ErrInvalidInput
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return err
	}
	if err := a.assertScopedPermission(ctx, actor, "knowledge_base:update"); err != nil {
		return err
	}
	kbStore := store.NewKnowledgeBaseStore(a.db, store.KnowledgeBaseStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
	})
	record, findErr := kbStore.FindByID(ctx, knowledgeBaseID)
	if findErr != nil {
		return mapKnowledgeToolError(findErr)
	}
	if record == nil {
		return tools.ErrNotFound
	}
	if browseErr := NewKnowledgeBaseAccess(
		a.db,
		WithKnowledgeBaseAccessClock(a.now),
	).AssertKnowledgeBaseBrowsable(ctx, actor, knowledgeBaseID); browseErr != nil {
		return mapKnowledgeToolError(browseErr)
	}
	if err := a.validateAccessibleFiles(ctx, actor, fileIDs); err != nil {
		return err
	}
	if _, addErr := kbStore.AddFilesToKnowledgeBase(ctx, knowledgeBaseID, fileIDs); addErr != nil {
		return mapKnowledgeToolError(addErr)
	}
	return nil
}

// RemoveFiles unlinks files or documents from a knowledge base.
func (a *KnowledgeBaseAdapter) RemoveFiles(
	ctx context.Context,
	scope tools.Scope,
	knowledgeBaseID string,
	fileIDs []string,
) error {
	if err := a.ready(); err != nil {
		return err
	}
	actor, err := knowledgeScopeActor(scope)
	if err != nil {
		return err
	}
	knowledgeBaseID = strings.TrimSpace(knowledgeBaseID)
	if knowledgeBaseID == "" || len(fileIDs) == 0 {
		return tools.ErrInvalidInput
	}
	if err := a.requireWorkspaceMember(ctx, actor); err != nil {
		return err
	}
	if err := a.assertScopedPermission(ctx, actor, "knowledge_base:update"); err != nil {
		return err
	}
	kbStore := store.NewKnowledgeBaseStore(a.db, store.KnowledgeBaseStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: knowledgeWorkspacePtr(actor),
	})
	record, findErr := kbStore.FindByID(ctx, knowledgeBaseID)
	if findErr != nil {
		return mapKnowledgeToolError(findErr)
	}
	if record == nil {
		return tools.ErrNotFound
	}
	if browseErr := NewKnowledgeBaseAccess(
		a.db,
		WithKnowledgeBaseAccessClock(a.now),
	).AssertKnowledgeBaseBrowsable(ctx, actor, knowledgeBaseID); browseErr != nil {
		return mapKnowledgeToolError(browseErr)
	}
	if _, removeErr := kbStore.RemoveFilesFromKnowledgeBase(
		ctx, knowledgeBaseID, fileIDs,
	); removeErr != nil {
		return mapKnowledgeToolError(removeErr)
	}
	return nil
}
