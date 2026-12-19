package core

import (
	"context"
	"errors"
	"fmt"
)

// DocumentWriteSource mirrors DocumentWriteSource in
// packages/types/src/document/writeLimit.ts. System writes (tool-result
// archives, copies, migrations, generated reports) are never limited.
type DocumentWriteSource string

const (
	DocumentWriteSourceUser   DocumentWriteSource = "user"
	DocumentWriteSourceAgent  DocumentWriteSource = "agent"
	DocumentWriteSourceSystem DocumentWriteSource = "system"
)

// DocumentCharLimitErrorData mirrors DocumentCharLimitErrorData. It is the
// structured error data carried by a refused write.
type DocumentCharLimitErrorData struct {
	// Actual is the length the document would have after the write, in UTF-16
	// code units.
	Actual int `json:"actual"`
	// Code is always DocumentCharLimitExceeded.
	Code string `json:"code"`
	// Limit is the caller's per-document character limit.
	Limit int `json:"limit"`
	// Plan is the plan the limit comes from, shown to the user and the model.
	Plan string `json:"plan,omitempty"`
}

// DocumentCharLimitError is the typed error returned when a write would leave
// a document longer than the caller's per-document character limit.
type DocumentCharLimitError struct {
	Data DocumentCharLimitErrorData
}

// Error returns the baseline user/model facing message.
func (e *DocumentCharLimitError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return FormatDocumentCharLimitMessage(e.Data)
}

// FormatDocumentCharLimitMessage mirrors formatDocumentCharLimitMessage in
// apps/server/src/services/document/writeLimit.ts. The agent runtime passes
// only the message to the model, so it carries the numbers and what to do
// instead. Numbers stay plain digits (no grouping): tool error classification
// treats a 3-digit 4xx/5xx token as an HTTP status.
func FormatDocumentCharLimitMessage(data DocumentCharLimitErrorData) string {
	message := fmt.Sprintf(
		"Document is too long: %d characters, over the %d-character limit per document",
		data.Actual,
		data.Limit,
	)
	if data.Plan != "" {
		message += " on the current plan (" + data.Plan + ")"
	}
	return message + ". Split the content into several documents or shorten it."
}

// CheckDocumentCharLimitParams mirrors CheckDocumentCharLimitParams in
// packages/business-server/src/document/writeLimit.ts.
type CheckDocumentCharLimitParams struct {
	// CharCount is the length the document would have after the write, in
	// UTF-16 code units.
	CharCount int
	Source    DocumentWriteSource
	UserID    string
	// WorkspaceID is nullable in the baseline (workspaceId?: string | null).
	WorkspaceID *string
}

// CheckDocumentCharLimitResult mirrors the union result in
// packages/business-server/src/document/writeLimit.ts.
type CheckDocumentCharLimitResult struct {
	Allowed bool
	// Limit and Plan are set when Allowed is false.
	Limit int
	Plan  string
}

// DocumentCharLimitChecker is the pure port for the deployment's per-document
// character quota decision (baseline checkDocumentCharLimit). The default
// implementation never limits; deployments with plan limits implement this.
type DocumentCharLimitChecker interface {
	CheckDocumentCharLimit(
		ctx context.Context,
		params CheckDocumentCharLimitParams,
	) (CheckDocumentCharLimitResult, error)
}

// DocumentCharLimitCheckerFunc adapts a function to DocumentCharLimitChecker.
type DocumentCharLimitCheckerFunc func(
	ctx context.Context,
	params CheckDocumentCharLimitParams,
) (CheckDocumentCharLimitResult, error)

// CheckDocumentCharLimit implements DocumentCharLimitChecker.
func (f DocumentCharLimitCheckerFunc) CheckDocumentCharLimit(
	ctx context.Context,
	params CheckDocumentCharLimitParams,
) (CheckDocumentCharLimitResult, error) {
	return f(ctx, params)
}

// UnlimitedDocumentCharLimitChecker is the baseline default
// checkDocumentCharLimit implementation: it never limits.
type UnlimitedDocumentCharLimitChecker struct{}

// CheckDocumentCharLimit always allows the write.
func (UnlimitedDocumentCharLimitChecker) CheckDocumentCharLimit(
	context.Context,
	CheckDocumentCharLimitParams,
) (CheckDocumentCharLimitResult, error) {
	return CheckDocumentCharLimitResult{Allowed: true}, nil
}

// AssertDocumentWriteWithinLimitParams mirrors
// AssertDocumentWriteWithinLimitParams in
// apps/server/src/services/document/writeLimit.ts.
type AssertDocumentWriteWithinLimitParams struct {
	// CharCount is the length of the document after the write, in UTF-16 code
	// units.
	CharCount int
	// PreviousCharCount is the length before the write; 0 for a new document.
	PreviousCharCount int
	// Source defaults to user when empty; pass system for writes the user did
	// not ask for.
	Source DocumentWriteSource
	UserID string
	// WorkspaceID is nullable in the baseline (workspaceId?: string | null).
	WorkspaceID *string
}

// AssertDocumentWriteWithinLimit mirrors assertDocumentWriteWithinLimit:
//
//   - system writes and writes that do not make the document longer always pass
//     (so a document already over the limit stays editable);
//   - otherwise the checker is asked and a refusal carries structured data and
//     the exact formatted message.
//
// A nil checker uses the baseline default (never limits).
func AssertDocumentWriteWithinLimit(
	ctx context.Context,
	checker DocumentCharLimitChecker,
	params AssertDocumentWriteWithinLimitParams,
) error {
	source := params.Source
	if source == "" {
		source = DocumentWriteSourceUser
	}
	if source == DocumentWriteSourceSystem || params.CharCount <= params.PreviousCharCount {
		return nil
	}
	if checker == nil {
		checker = UnlimitedDocumentCharLimitChecker{}
	}

	result, err := checker.CheckDocumentCharLimit(ctx, CheckDocumentCharLimitParams{
		CharCount:   params.CharCount,
		Source:      source,
		UserID:      params.UserID,
		WorkspaceID: params.WorkspaceID,
	})
	if err != nil {
		return err
	}
	if result.Allowed {
		return nil
	}

	data := DocumentCharLimitErrorData{
		Actual: params.CharCount,
		Code:   DocumentCharLimitExceeded,
		Limit:  result.Limit,
		Plan:   result.Plan,
	}
	return &DocumentCharLimitError{Data: data}
}

// GetDocumentCharLimitErrorData mirrors getDocumentCharLimitErrorData: it
// reads the refusal data of an error thrown by AssertDocumentWriteWithinLimit.
// It returns false for any other error, or for a malformed error whose code is
// not DocumentCharLimitExceeded.
func GetDocumentCharLimitErrorData(err error) (DocumentCharLimitErrorData, bool) {
	var target *DocumentCharLimitError
	if !errors.As(err, &target) || target == nil {
		return DocumentCharLimitErrorData{}, false
	}
	if target.Data.Code != DocumentCharLimitExceeded {
		return DocumentCharLimitErrorData{}, false
	}
	return target.Data, true
}
