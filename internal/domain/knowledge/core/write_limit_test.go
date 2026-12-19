package core

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestAssertDocumentWriteWithinLimit(t *testing.T) {
	ctx := context.Background()

	newChecker := func(result CheckDocumentCharLimitResult, err error) (*DocumentCharLimitCheckerFunc, *[]CheckDocumentCharLimitParams) {
		var calls []CheckDocumentCharLimitParams
		checker := DocumentCharLimitCheckerFunc(func(_ context.Context, params CheckDocumentCharLimitParams) (CheckDocumentCharLimitResult, error) {
			calls = append(calls, params)
			return result, err
		})
		return &checker, &calls
	}

	t.Run("refuses a write past the limit with structured error data", func(t *testing.T) {
		checker, calls := newChecker(CheckDocumentCharLimitResult{Allowed: false, Limit: 100, Plan: "free"}, nil)
		err := AssertDocumentWriteWithinLimit(ctx, *checker, AssertDocumentWriteWithinLimitParams{
			CharCount: 150,
			UserID:    "u1",
		})
		if err == nil {
			t.Fatal("expected an error")
		}
		data, ok := GetDocumentCharLimitErrorData(err)
		if !ok {
			t.Fatalf("GetDocumentCharLimitErrorData(%v) = false", err)
		}
		wantData := DocumentCharLimitErrorData{
			Actual: 150, Code: DocumentCharLimitExceeded, Limit: 100, Plan: "free",
		}
		if data != wantData {
			t.Fatalf("data = %#v, want %#v", data, wantData)
		}
		if err.Error() != FormatDocumentCharLimitMessage(wantData) {
			t.Fatalf("message = %q, want %q", err.Error(), FormatDocumentCharLimitMessage(wantData))
		}
		wantMessage := "Document is too long: 150 characters, over the 100-character limit per document on the current plan (free). Split the content into several documents or shorten it."
		if err.Error() != wantMessage {
			t.Fatalf("message = %q, want %q", err.Error(), wantMessage)
		}
		if len(*calls) != 1 {
			t.Fatalf("checker calls = %d, want 1", len(*calls))
		}
		wantCall := CheckDocumentCharLimitParams{
			CharCount: 150, Source: DocumentWriteSourceUser, UserID: "u1", WorkspaceID: nil,
		}
		if !reflect.DeepEqual((*calls)[0], wantCall) {
			t.Fatalf("checker params = %#v, want %#v", (*calls)[0], wantCall)
		}
	})

	t.Run("passes workspace and source to the checker", func(t *testing.T) {
		checker, calls := newChecker(CheckDocumentCharLimitResult{Allowed: false, Limit: 10}, nil)
		workspaceID := "ws_1"
		err := AssertDocumentWriteWithinLimit(ctx, *checker, AssertDocumentWriteWithinLimitParams{
			CharCount:   11,
			Source:      DocumentWriteSourceAgent,
			UserID:      "u1",
			WorkspaceID: &workspaceID,
		})
		if err == nil {
			t.Fatal("expected error")
		}
		wantCall := CheckDocumentCharLimitParams{
			CharCount: 11, Source: DocumentWriteSourceAgent, UserID: "u1", WorkspaceID: &workspaceID,
		}
		if !reflect.DeepEqual((*calls)[0], wantCall) {
			t.Fatalf("checker params = %#v, want %#v", (*calls)[0], wantCall)
		}
		data, ok := GetDocumentCharLimitErrorData(err)
		if !ok || data.Plan != "" {
			t.Fatalf("data = %#v, ok=%v", data, ok)
		}
		wantMessage := "Document is too long: 11 characters, over the 10-character limit per document. Split the content into several documents or shorten it."
		if err.Error() != wantMessage {
			t.Fatalf("message = %q, want %q", err.Error(), wantMessage)
		}
	})

	t.Run("passes when the slot allows the write", func(t *testing.T) {
		checker, calls := newChecker(CheckDocumentCharLimitResult{Allowed: true}, nil)
		err := AssertDocumentWriteWithinLimit(ctx, *checker, AssertDocumentWriteWithinLimitParams{
			CharCount: 150, UserID: "u1",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(*calls) != 1 {
			t.Fatalf("checker calls = %d, want 1", len(*calls))
		}
	})

	t.Run("nil checker uses the unlimited default", func(t *testing.T) {
		if err := AssertDocumentWriteWithinLimit(ctx, nil, AssertDocumentWriteWithinLimitParams{
			CharCount: 150, UserID: "u1",
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var checker UnlimitedDocumentCharLimitChecker
		result, err := checker.CheckDocumentCharLimit(ctx, CheckDocumentCharLimitParams{CharCount: 1})
		if err != nil || !result.Allowed {
			t.Fatalf("unlimited checker = %#v, %v", result, err)
		}
	})

	t.Run("skips system writes without asking the slot", func(t *testing.T) {
		checker, calls := newChecker(CheckDocumentCharLimitResult{Allowed: false, Limit: 1}, nil)
		err := AssertDocumentWriteWithinLimit(ctx, *checker, AssertDocumentWriteWithinLimitParams{
			CharCount: 150, Source: DocumentWriteSourceSystem, UserID: "u1",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(*calls) != 0 {
			t.Fatalf("checker should not be called, got %d", len(*calls))
		}
	})

	t.Run("lets a write that does not make the document longer through", func(t *testing.T) {
		checker, calls := newChecker(CheckDocumentCharLimitResult{Allowed: false, Limit: 1}, nil)
		if err := AssertDocumentWriteWithinLimit(ctx, *checker, AssertDocumentWriteWithinLimitParams{
			CharCount: 150, PreviousCharCount: 200, UserID: "u1",
		}); err != nil {
			t.Fatalf("shrink failed: %v", err)
		}
		if err := AssertDocumentWriteWithinLimit(ctx, *checker, AssertDocumentWriteWithinLimitParams{
			CharCount: 200, PreviousCharCount: 200, UserID: "u1",
		}); err != nil {
			t.Fatalf("same-length failed: %v", err)
		}
		if len(*calls) != 0 {
			t.Fatalf("checker should not be called, got %d", len(*calls))
		}
	})

	t.Run("checks a write that grows a document already over the limit", func(t *testing.T) {
		checker, calls := newChecker(CheckDocumentCharLimitResult{Allowed: false, Limit: 100}, nil)
		err := AssertDocumentWriteWithinLimit(ctx, *checker, AssertDocumentWriteWithinLimitParams{
			CharCount: 201, PreviousCharCount: 200, UserID: "u1",
		})
		if err == nil {
			t.Fatal("expected error")
		}
		if len(*calls) != 1 {
			t.Fatalf("checker calls = %d, want 1", len(*calls))
		}
	})

	t.Run("propagates checker errors", func(t *testing.T) {
		wantErr := errors.New("quota service down")
		checker, _ := newChecker(CheckDocumentCharLimitResult{}, wantErr)
		err := AssertDocumentWriteWithinLimit(ctx, *checker, AssertDocumentWriteWithinLimitParams{
			CharCount: 150, UserID: "u1",
		})
		if !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
		if _, ok := GetDocumentCharLimitErrorData(err); ok {
			t.Fatal("quota service error must not be read as limit refusal")
		}
	})
}

func TestFormatDocumentCharLimitMessage(t *testing.T) {
	message := FormatDocumentCharLimitMessage(DocumentCharLimitErrorData{Actual: 1_234_567, Limit: 500_000})
	want := "Document is too long: 1234567 characters, over the 500000-character limit per document. " +
		"Split the content into several documents or shorten it."
	if message != want {
		t.Fatalf("message = %q, want %q", message, want)
	}
}

func TestGetDocumentCharLimitErrorData(t *testing.T) {
	ctx := context.Background()
	data := DocumentCharLimitErrorData{
		Actual: 200, Code: DocumentCharLimitExceeded, Limit: 100, Plan: "team",
	}
	baseErr := &DocumentCharLimitError{Data: data}
	wrapped := fmt.Errorf("write failed: %w", baseErr)
	got, ok := GetDocumentCharLimitErrorData(wrapped)
	if !ok || got != data {
		t.Fatalf("wrapped data = %#v, ok=%v, want %#v", got, ok, data)
	}

	cases := []error{
		nil,
		errors.New("other"),
		&DocumentCharLimitError{Data: DocumentCharLimitErrorData{Actual: 200, Code: "Other", Limit: 100}},
	}
	for _, err := range cases {
		if _, ok := GetDocumentCharLimitErrorData(err); ok {
			t.Fatalf("GetDocumentCharLimitErrorData(%v) = true, want false", err)
		}
	}

	// Ensure Assert returns the same error data shape consumed by callers.
	err := AssertDocumentWriteWithinLimit(ctx, DocumentCharLimitCheckerFunc(func(
		context.Context, CheckDocumentCharLimitParams,
	) (CheckDocumentCharLimitResult, error) {
		return CheckDocumentCharLimitResult{Allowed: false, Limit: 100, Plan: "team"}, nil
	}), AssertDocumentWriteWithinLimitParams{CharCount: 101, UserID: "u1"})
	gotData, ok := GetDocumentCharLimitErrorData(err)
	if !ok || gotData.Actual != 101 || gotData.Limit != 100 || gotData.Plan != "team" || gotData.Code != DocumentCharLimitExceeded {
		t.Fatalf("assert error data = %#v, ok=%v", gotData, ok)
	}
}
