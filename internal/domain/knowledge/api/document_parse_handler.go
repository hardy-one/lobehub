package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
)

const (
	documentUpdatePermission = "document:update"
	documentCreatePermission = "document:create"
	documentResourceType     = "document"

	documentParseNotFoundMessage     = "File not found"
	documentParseEmptyContentMessage = "File content is empty"
)

func notFoundWithMessage(message string) error {
	return newConnectError(connect.CodeNotFound, message)
}

func mapDocumentVisibilityValue(value knowledgev1.DocumentVisibility) (string, error) {
	switch value {
	case knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PRIVATE:
		return "private", nil
	case knowledgev1.DocumentVisibility_DOCUMENT_VISIBILITY_PUBLIC:
		return "public", nil
	default:
		return "", invalidArgument("visibility must be private or public")
	}
}

func mapDocumentAccessLevelPtr(value *knowledgev1.DocumentAccessLevel) (*string, error) {
	if value == nil {
		return nil, nil
	}
	var mapped string
	switch *value {
	case knowledgev1.DocumentAccessLevel_DOCUMENT_ACCESS_LEVEL_VIEW:
		mapped = "view"
	case knowledgev1.DocumentAccessLevel_DOCUMENT_ACCESS_LEVEL_EDIT:
		mapped = "edit"
	default:
		return nil, invalidArgument("accessLevel must be view or edit")
	}
	return &mapped, nil
}

// ParseDocument parses a file into a fresh page-editor document row.
func (h *KnowledgeBaseHandler) ParseDocument(
	ctx context.Context,
	req *connect.Request[knowledgev1.ParseDocumentRequest],
) (*connect.Response[knowledgev1.ParseDocumentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	fileID := strings.TrimSpace(req.Msg.GetId())
	if fileID == "" {
		return nil, invalidArgument("id is required")
	}
	if err := h.assertScopedPermission(ctx, actor, documentUpdatePermission); err != nil {
		return nil, err
	}
	if err := h.assertNotRestricted(ctx, actor, fileID); err != nil {
		return nil, err
	}
	if h == nil || h.documentParse == nil {
		return nil, newConnectError(connect.CodeFailedPrecondition, "file parse service is not configured")
	}
	record, err := h.documentParse.ParseDocument(ctx, appActor(actor), fileID)
	if err != nil {
		return nil, mapDocumentParseError(err)
	}
	document, err := mapDocumentRecord(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.ParseDocumentResponse{Document: document}), nil
}

// ParseFileContent returns the cached parse document for a file, creating it
// once when missing.
func (h *KnowledgeBaseHandler) ParseFileContent(
	ctx context.Context,
	req *connect.Request[knowledgev1.ParseFileContentRequest],
) (*connect.Response[knowledgev1.ParseFileContentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	fileID := strings.TrimSpace(req.Msg.GetId())
	if fileID == "" {
		return nil, invalidArgument("id is required")
	}
	if err := h.assertScopedPermission(ctx, actor, documentUpdatePermission); err != nil {
		return nil, err
	}
	if err := h.assertNotRestricted(ctx, actor, fileID); err != nil {
		return nil, err
	}
	if h == nil || h.documentParse == nil {
		return nil, newConnectError(connect.CodeFailedPrecondition, "file parse service is not configured")
	}
	record, err := h.documentParse.ParseFileContent(ctx, appActor(actor), fileID)
	if err != nil {
		return nil, mapDocumentParseError(err)
	}
	document, err := mapDocumentRecord(*record)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&knowledgev1.ParseFileContentResponse{Document: document}), nil
}

func mapDocumentParseError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	if errors.Is(err, store.ErrFileNotFound) ||
		errors.Is(err, wiring.ErrFileStorageKeyNotFound) ||
		errors.Is(err, storage.ErrObjectNotFound) {
		return invalidArgument(documentParseNotFoundMessage)
	}
	if errors.Is(err, wiring.ErrParseFileContentEmpty) {
		return invalidArgument(documentParseEmptyContentMessage)
	}
	if errors.Is(err, wiring.ErrDocumentParserNotConfigured) ||
		errors.Is(err, wiring.ErrFileContentReaderNotConfigured) {
		return newConnectError(connect.CodeFailedPrecondition, "file parse service is not configured")
	}
	var budgetErr *core.FileParseBudgetError
	if errors.As(err, &budgetErr) && budgetErr != nil {
		return newConnectError(connect.CodeResourceExhausted, budgetErr.Error())
	}
	var parseErr *core.FileParseError
	if errors.As(err, &parseErr) && parseErr != nil {
		switch parseErr.Code {
		case core.FileParseErrorCodeInputTooLarge, core.FileParseErrorCodeOutOfMemory:
			return newConnectError(connect.CodeResourceExhausted, parseErr.Error())
		case core.FileParseErrorCodeLoadFailed:
			return newConnectError(connect.CodeInvalidArgument, parseErr.Error())
		case core.FileParseErrorCodeQueueFull, core.FileParseErrorCodeQueueTimeout:
			return newConnectError(connect.CodeResourceExhausted, parseErr.Error())
		case core.FileParseErrorCodeStartFailed, core.FileParseErrorCodeUnavailable:
			return newConnectError(connect.CodeUnavailable, parseErr.Error())
		case core.FileParseErrorCodeTimeout:
			return newConnectError(connect.CodeDeadlineExceeded, parseErr.Error())
		default:
			return internalError()
		}
	}
	if errors.Is(err, workerclient.ErrClosed) || errors.Is(err, workerclient.ErrUnavailable) {
		return newConnectError(connect.CodeUnavailable, "file parse service unavailable")
	}
	if errors.Is(err, workerclient.ErrInvalidArgument) {
		return newConnectError(connect.CodeInvalidArgument, "invalid file parse input")
	}
	if errors.Is(err, workerclient.ErrResourceExhausted) {
		return newConnectError(connect.CodeResourceExhausted, "file parse resource exhausted")
	}
	if errors.Is(err, workerclient.ErrUnimplemented) {
		return newConnectError(connect.CodeUnimplemented, "file parse is not supported")
	}
	if errors.Is(err, workerclient.ErrCanceled) {
		return newConnectError(connect.CodeCanceled, "request canceled")
	}
	if errors.Is(err, workerclient.ErrDeadlineExceeded) {
		return newConnectError(connect.CodeDeadlineExceeded, "request deadline exceeded")
	}
	if errors.Is(err, workerclient.ErrInternal) || errors.Is(err, workerclient.ErrUnknown) {
		return internalError()
	}
	return mapStoreError(err)
}
