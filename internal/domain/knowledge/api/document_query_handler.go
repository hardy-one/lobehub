package api

import (
	"context"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func mapQueryCreator(value knowledgev1.DocumentQueryCreator) (store.DocumentQueryCreator, error) {
	switch value {
	case knowledgev1.DocumentQueryCreator_DOCUMENT_QUERY_CREATOR_SELF:
		return store.DocumentQueryCreatorSelf, nil
	case knowledgev1.DocumentQueryCreator_DOCUMENT_QUERY_CREATOR_OTHERS:
		return store.DocumentQueryCreatorOthers, nil
	default:
		return "", invalidArgument("creator must be self or others")
	}
}

func mapQuerySortBy(value knowledgev1.DocumentQuerySortBy) (store.DocumentQuerySortBy, error) {
	switch value {
	case knowledgev1.DocumentQuerySortBy_DOCUMENT_QUERY_SORT_BY_UPDATED_AT:
		return store.DocumentQuerySortByUpdatedAt, nil
	case knowledgev1.DocumentQuerySortBy_DOCUMENT_QUERY_SORT_BY_CREATED_AT:
		return store.DocumentQuerySortByCreatedAt, nil
	case knowledgev1.DocumentQuerySortBy_DOCUMENT_QUERY_SORT_BY_TITLE:
		return store.DocumentQuerySortByTitle, nil
	default:
		return "", invalidArgument("sortBy must be createdAt, title or updatedAt")
	}
}

// QueryDocuments lists documents visible in the caller's scope through the
// store's baseline DocumentModel.query implementation.
func (h *KnowledgeBaseHandler) QueryDocuments(
	ctx context.Context,
	req *connect.Request[knowledgev1.QueryDocumentsRequest],
) (*connect.Response[knowledgev1.QueryDocumentsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg

	params := store.QueryDocumentsParams{}
	if msg.Creator != nil {
		creator, mapErr := mapQueryCreator(msg.GetCreator())
		if mapErr != nil {
			return nil, mapErr
		}
		params.Creator = creator
	}
	if msg.Current != nil {
		if msg.GetCurrent() < 0 {
			return nil, invalidArgument("current must not be negative")
		}
		current := int(msg.GetCurrent())
		params.Current = &current
	}
	if msg.PageSize != nil {
		if msg.GetPageSize() < 0 {
			return nil, invalidArgument("pageSize must not be negative")
		}
		if msg.GetPageSize() > 100 {
			return nil, invalidArgument("pageSize must be at most 100")
		}
		pageSize := int(msg.GetPageSize())
		params.PageSize = &pageSize
	}
	if msg.SortBy != nil {
		sortBy, mapErr := mapQuerySortBy(msg.GetSortBy())
		if mapErr != nil {
			return nil, mapErr
		}
		params.SortBy = sortBy
	}
	params.FileTypes = append([]string(nil), msg.GetFileTypes()...)
	params.SourceTypes = append([]string(nil), msg.GetSourceTypes()...)
	if msg.StandaloneOnly != nil {
		params.StandaloneOnly = msg.GetStandaloneOnly()
	}

	if err := h.requireWorkspaceMember(ctx, actor); err != nil {
		return nil, err
	}
	restrictedIDs, err := h.restrictedKnowledgeBaseIDs(ctx, actor)
	if err != nil {
		return nil, err
	}
	if len(restrictedIDs) > 0 {
		params.ExcludeKnowledgeBaseIDs = restrictedIDs
	}

	st, err := h.requestDocumentStore(actor)
	if err != nil {
		return nil, err
	}
	result, err := st.QueryDocuments(ctx, params)
	if err != nil {
		return nil, mapStoreError(err)
	}

	items := make([]*knowledgev1.Document, 0, len(result.Items))
	for _, rec := range result.Items {
		if rec == nil {
			continue
		}
		mapped, mapErr := mapDocumentRecord(*rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&knowledgev1.QueryDocumentsResponse{
		Items: items,
		Total: result.Total,
	}), nil
}

// GetFolderBreadcrumb resolves a folder id or legacy slug and returns the
// ancestor chain root -> target document inclusive.
func (h *KnowledgeBaseHandler) GetFolderBreadcrumb(
	ctx context.Context,
	req *connect.Request[knowledgev1.GetFolderBreadcrumbRequest],
) (*connect.Response[knowledgev1.GetFolderBreadcrumbResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	slug := req.Msg.GetSlug()
	if slug == "" {
		return nil, invalidArgument("slug is required")
	}

	if err := h.requireWorkspaceMember(ctx, actor); err != nil {
		return nil, err
	}

	st, err := h.requestDocumentStore(actor)
	if err != nil {
		return nil, err
	}
	chain, err := st.FolderBreadcrumb(ctx, slug)
	if err != nil {
		return nil, mapStoreError(err)
	}
	if len(chain) == 0 {
		return nil, documentNotFoundError()
	}
	items := make([]*knowledgev1.FolderBreadcrumbItem, 0, len(chain))
	for _, item := range chain {
		items = append(items, &knowledgev1.FolderBreadcrumbItem{
			Id:   item.ID,
			Name: item.Name,
			Slug: item.Slug,
		})
	}
	return connect.NewResponse(&knowledgev1.GetFolderBreadcrumbResponse{Items: items}), nil
}
