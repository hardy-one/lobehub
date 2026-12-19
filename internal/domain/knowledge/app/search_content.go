package app

import (
	"context"
	"encoding/json"
	"strings"
)

// GetFileContents mirrors getFileContents in
// apps/server/src/services/knowledgeBase/index.ts:24-37, 240-368.
//
// The batch is validated before any content is read:
//  1. In workspace scope the search access port checks that no requested id
//     belongs to a restricted knowledge base (actor userId = askerId ?? userId).
//  2. The optional enterprise content-scope resolver returns id -> owner ids;
//     a non-empty map switches individual reads to personal scope for each
//     item's owner (the baseline constructs a child service with
//     workspaceId=undefined).
//  3. When a distinct asker is configured and no enterprise scopes apply, the
//     whole batch is read under the asker's scope in the same workspace.
//
// Successive reads preserve input order; the baseline pMap concurrency of 3 is
// replaced by sequential reads (documented in README) while keeping the first
// port error fatal.
func (s *KnowledgeBaseSearchService) GetFileContents(
	ctx context.Context,
	ids []string,
	options ...GetFileContentsOptions,
) ([]FileContentResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil {
		return nil, configError(ErrSearchServiceRequired)
	}
	if len(ids) == 0 {
		return []FileContentResult{}, nil
	}

	var opts GetFileContentsOptions
	if len(options) > 0 {
		opts = options[0]
	}

	if s.workspaceID != "" {
		if s.searchAccess == nil {
			return nil, configError(ErrSearchAccessCheckerRequired)
		}
		accessUserID := s.askerID
		if accessUserID == "" {
			accessUserID = s.userID
		}
		if err := s.searchAccess.AssertContentsNotInRestrictedKnowledgeBase(
			ctx,
			Actor{UserID: accessUserID, WorkspaceID: s.workspaceID},
			cloneStrings(ids),
			opts.ResolveUsableKnowledgeBaseIDs,
		); err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}

	scopes := map[string]string{}
	if s.enterpriseScopes != nil {
		resolved, err := s.enterpriseScopes.ResolveEnterpriseContentScopes(
			ctx,
			Actor{UserID: s.askerID, WorkspaceID: s.workspaceID},
			cloneStrings(ids),
		)
		if err != nil {
			return nil, err
		}
		if resolved != nil {
			scopes = resolved
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}

	if len(scopes) > 0 {
		results := make([]FileContentResult, 0, len(ids))
		for _, id := range ids {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			ownerID, ok := scopes[id]
			if !ok {
				ownerID = s.askerID
				if ownerID == "" {
					ownerID = s.userID
				}
			}
			// Enterprise owner scope applies to the exact item in personal
			// mode: workspaceId is cleared and the owner becomes the data
			// scope, matching the baseline child service construction.
			child := s.withScope(SearchScope{
				UserID:                ownerID,
				WorkspaceID:           "",
				CallerAgentVisibility: s.callerAgentVisibility,
			})
			items, err := child.readScopedContents(ctx, []string{id})
			if err != nil {
				return nil, err
			}
			results = append(results, items...)
		}
		return results, nil
	}

	if s.askerID != "" && s.askerID != s.userID {
		child := s.withScope(SearchScope{
			UserID:                s.askerID,
			WorkspaceID:           s.workspaceID,
			CallerAgentVisibility: s.callerAgentVisibility,
		})
		return child.readScopedContents(ctx, ids)
	}
	return s.readScopedContents(ctx, ids)
}

// readScopedContents mirrors KnowledgeBaseSearchService.readScopedContents in
// knowledgeBase/index.ts:301-368. It always reads under s.userID/s.workspaceID.
func (s *KnowledgeBaseSearchService) readScopedContents(
	ctx context.Context,
	ids []string,
) ([]FileContentResult, error) {
	scope := s.scope()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.documents == nil {
		return nil, configError(ErrSearchDocumentStoreRequired)
	}

	docIDs := make([]string, 0)
	for _, id := range ids {
		if strings.HasPrefix(id, "docs_") {
			docIDs = append(docIDs, id)
		}
	}
	revoked := make(map[string]struct{})
	if len(docIDs) > 0 {
		revokedIDs, err := s.documents.ListRevokedFromAllAgents(ctx, scope, docIDs)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, id := range revokedIDs {
			revoked[id] = struct{}{}
		}
	}

	results := make([]FileContentResult, 0, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var (
			item FileContentResult
			err  error
		)
		if strings.HasPrefix(id, "docs_") {
			item, err = s.readDocumentContent(ctx, scope, id, revoked)
		} else {
			item, err = s.readFileContent(ctx, scope, id, "", id)
		}
		if err != nil {
			return nil, err
		}
		results = append(results, item)
	}
	return results, nil
}

func (s *KnowledgeBaseSearchService) readDocumentContent(
	ctx context.Context,
	scope SearchScope,
	id string,
	revoked map[string]struct{},
) (FileContentResult, error) {
	if err := ctx.Err(); err != nil {
		return FileContentResult{}, err
	}
	doc, err := s.documents.FindByID(ctx, scope, id)
	if err != nil {
		return FileContentResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return FileContentResult{}, err
	}

	_, isRevoked := revoked[id]
	if doc == nil || isRevoked {
		return FileContentResult{
			Content:  "",
			Error:    "Document not found",
			FileID:   id,
			Filename: "Unknown document " + id,
		}, nil
	}

	if isFileBackedPlaceholder(doc) {
		filenameOverride := doc.Title
		if filenameOverride == "" {
			filenameOverride = doc.Filename
		}
		return s.readFileContent(ctx, scope, doc.FileID, filenameOverride, id)
	}

	content := derefString(doc.Content)
	preview, totalCharCount, totalLineCount := previewAndCounts(content)
	filename := doc.Title
	if filename == "" {
		filename = doc.Filename
	}
	if filename == "" {
		filename = "Untitled"
	}
	return FileContentResult{
		Content:           content,
		FileID:            id,
		Filename:          filename,
		Metadata:          doc.Metadata,
		OriginalCharCount: readOriginalCharCount(doc.Metadata),
		Preview:           preview,
		TotalCharCount:    totalCharCount,
		TotalLineCount:    totalLineCount,
	}, nil
}

// readFileContent mirrors KnowledgeBaseSearchService.readFileContent in
// knowledgeBase/index.ts:375-403.
//
// resultID is echoed as FileID so callers can match results to the ids they
// requested (a docs_* placeholder keeps its docs_* id even though the bytes
// come from the backing file). Parse failures are converted into an error
// result entry; lookup and context failures propagate.
func (s *KnowledgeBaseSearchService) readFileContent(
	ctx context.Context,
	scope SearchScope,
	fileID string,
	filenameOverride string,
	resultID string,
) (FileContentResult, error) {
	if err := ctx.Err(); err != nil {
		return FileContentResult{}, err
	}
	if s.files == nil {
		return FileContentResult{}, configError(ErrSearchFileStoreRequired)
	}
	file, err := s.files.FindByID(ctx, scope, fileID)
	if err != nil {
		return FileContentResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return FileContentResult{}, err
	}
	if file == nil {
		filename := filenameOverride
		if filename == "" {
			filename = "Unknown file " + resultID
		}
		return FileContentResult{
			Content:  "",
			Error:    "File not found",
			FileID:   resultID,
			Filename: filename,
		}, nil
	}

	document, err := s.documents.FindByFileID(ctx, scope, fileID)
	if err != nil {
		return FileContentResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return FileContentResult{}, err
	}

	filename := filenameOverride
	if filename == "" {
		filename = file.Name
	}

	var (
		content  string
		metadata map[string]any
	)
	if document == nil {
		if s.fileParser == nil {
			return FileContentResult{}, configError(ErrSearchFileParserRequired)
		}
		parsed, parseErr := s.fileParser.ParseFile(ctx, scope, fileID)
		if parseErr != nil {
			if ctx.Err() != nil {
				return FileContentResult{}, ctx.Err()
			}
			return FileContentResult{
				Content:  "",
				Error:    "Failed to parse file: " + errorMessage(parseErr),
				FileID:   resultID,
				Filename: filename,
			}, nil
		}
		if err := ctx.Err(); err != nil {
			return FileContentResult{}, err
		}
		if parsed == nil {
			return FileContentResult{
				Content:  "",
				Error:    "Failed to parse file: parse result is missing",
				FileID:   resultID,
				Filename: filename,
			}, nil
		}
		content = derefString(parsed.Content)
		metadata = parsed.Metadata
	} else {
		content = derefString(document.Content)
		metadata = document.Metadata
	}

	preview, totalCharCount, totalLineCount := previewAndCounts(content)
	return FileContentResult{
		Content:           content,
		FileID:            resultID,
		Filename:          filename,
		Metadata:          metadata,
		OriginalCharCount: readOriginalCharCount(metadata),
		Preview:           preview,
		TotalCharCount:    totalCharCount,
		TotalLineCount:    totalLineCount,
	}, nil
}

// isFileBackedPlaceholder mirrors isFileBackedPlaceholder in
// packages/database/src/utils/fileBackedPlaceholder.ts:19-23.
func isFileBackedPlaceholder(doc *SearchDocumentRecord) bool {
	if doc == nil {
		return false
	}
	return doc.SourceType == "file" &&
		doc.FileID != "" &&
		derefString(doc.Content) == "" &&
		doc.FileType != CustomDocumentFileType
}

// readOriginalCharCount mirrors readOriginalCharCount in
// packages/database/src/utils/parsedDocument.ts:5-10: only a finite JSON number
// is accepted; strings/objects and NaN/Infinity are treated as absent.
func readOriginalCharCount(metadata map[string]any) *float64 {
	if metadata == nil {
		return nil
	}
	raw, ok := metadata["originalCharCount"]
	if !ok || raw == nil {
		return nil
	}
	var value float64
	switch numeric := raw.(type) {
	case float64:
		value = numeric
	case float32:
		value = float64(numeric)
	case int:
		value = float64(numeric)
	case int8:
		value = float64(numeric)
	case int16:
		value = float64(numeric)
	case int32:
		value = float64(numeric)
	case int64:
		value = float64(numeric)
	case uint:
		value = float64(numeric)
	case uint8:
		value = float64(numeric)
	case uint16:
		value = float64(numeric)
	case uint32:
		value = float64(numeric)
	case uint64:
		value = float64(numeric)
	case json.Number:
		parsed, err := numeric.Float64()
		if err != nil {
			return nil
		}
		value = parsed
	default:
		return nil
	}
	if !isFinite(value) {
		return nil
	}
	return &value
}
