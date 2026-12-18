package workerclient

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func TestErrorMappingAndRetryable(t *testing.T) {
	cases := []struct {
		name      string
		code      codes.Code
		sentinel  error
		retryable bool
	}{
		{name: "InvalidArgument", code: codes.InvalidArgument, sentinel: ErrInvalidArgument, retryable: false},
		{name: "ResourceExhausted", code: codes.ResourceExhausted, sentinel: ErrResourceExhausted, retryable: false},
		{name: "DeadlineExceeded", code: codes.DeadlineExceeded, sentinel: ErrDeadlineExceeded, retryable: true},
		{name: "Canceled", code: codes.Canceled, sentinel: ErrCanceled, retryable: false},
		{name: "Unavailable", code: codes.Unavailable, sentinel: ErrUnavailable, retryable: true},
		{name: "Unimplemented", code: codes.Unimplemented, sentinel: ErrUnimplemented, retryable: false},
		{name: "Internal", code: codes.Internal, sentinel: ErrInternal, retryable: false},
		{name: "Unknown", code: codes.Unknown, sentinel: ErrUnknown, retryable: false},
		{name: "PermissionDenied", code: codes.PermissionDenied, sentinel: nil, retryable: false},
		{name: "NotFound", code: codes.NotFound, sentinel: nil, retryable: false},
	}

	const serverMessage = "server rejected the request"
	const secretPayload = "TOP_SECRET_REQUEST_PAYLOAD"

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake, addr := startTestServer(t)
			fake.setHook(func(context.Context, string, proto.Message) error {
				return status.Error(tc.code, serverMessage)
			})
			client := newTestClient(t, addr, nil)

			_, err := client.CountTokens(context.Background(), &internalv1.CountTokensRequest{
				Model: "gpt-4o",
				Texts: []string{secretPayload},
			})
			if err == nil {
				t.Fatal("CountTokens succeeded, want error")
			}

			var wcErr *Error
			if !errors.As(err, &wcErr) {
				t.Fatalf("errors.As(*Error) = false for %T", err)
			}
			if wcErr.Op != opCountTokens {
				t.Fatalf("Op = %q, want %q", wcErr.Op, opCountTokens)
			}
			if wcErr.Code != tc.code {
				t.Fatalf("Code = %s, want %s", wcErr.Code, tc.code)
			}
			if wcErr.Message != serverMessage {
				t.Fatalf("Message = %q, want %q", wcErr.Message, serverMessage)
			}
			if Code(err) != tc.code {
				t.Fatalf("Code(err) = %s, want %s", Code(err), tc.code)
			}
			if status.Code(err) != tc.code {
				t.Fatalf("status.Code(err) = %s, want %s", status.Code(err), tc.code)
			}

			if tc.sentinel != nil && !errors.Is(err, tc.sentinel) {
				t.Fatalf("errors.Is(err, %v) = false", tc.sentinel)
			}
			if Retryable(err) != tc.retryable || wcErr.Retryable() != tc.retryable {
				t.Fatalf("Retryable = %v/%v, want %v", Retryable(err), wcErr.Retryable(), tc.retryable)
			}

			// Cause is preserved as the original gRPC status error.
			if wcErr.Unwrap() == nil {
				t.Fatal("Unwrap() = nil, want cause")
			}
			causeStatus, ok := status.FromError(wcErr.Unwrap())
			if !ok {
				t.Fatalf("cause does not carry a gRPC status: %T", wcErr.Unwrap())
			}
			if causeStatus.Code() != tc.code || causeStatus.Message() != serverMessage {
				t.Fatalf("cause status = %s/%q, want %s/%q", causeStatus.Code(), causeStatus.Message(), tc.code, serverMessage)
			}

			// Request payloads never leak into the error.
			if strings.Contains(err.Error(), secretPayload) || strings.Contains(wcErr.Message, secretPayload) {
				t.Fatalf("error leaks request payload: %v", err)
			}

			// errors.Is/errors.As keep working through fmt.Errorf wrapping.
			wrapped := fmt.Errorf("outer: %w", err)
			var wrappedErr *Error
			if !errors.As(wrapped, &wrappedErr) || wrappedErr.Code != tc.code {
				t.Fatalf("wrapped errors.As failed: %v", wrapped)
			}
			if tc.sentinel != nil && !errors.Is(wrapped, tc.sentinel) {
				t.Fatalf("wrapped errors.Is(%v) = false", tc.sentinel)
			}
		})
	}
}

func TestRetryableAndCodeHelpers(t *testing.T) {
	if Retryable(nil) {
		t.Fatal("Retryable(nil) = true")
	}
	if Retryable(errors.New("plain")) {
		t.Fatal("Retryable(plain) = true")
	}
	wrapped := fmt.Errorf("outer: %w", &Error{Code: codes.Unavailable, Message: "down"})
	if !Retryable(wrapped) {
		t.Fatal("Retryable(wrapped Unavailable) = false")
	}

	if Code(nil) != codes.OK {
		t.Fatalf("Code(nil) = %s, want OK", Code(nil))
	}
	if Code(errors.New("plain")) != codes.Unknown {
		t.Fatalf("Code(plain) = %s, want Unknown", Code(errors.New("plain")))
	}
	if Code(status.Error(codes.NotFound, "missing")) != codes.NotFound {
		t.Fatalf("Code(status NotFound) = %s, want NotFound", Code(status.Error(codes.NotFound, "missing")))
	}

	for code, wantRetry := range map[codes.Code]bool{
		codes.Unavailable:       true,
		codes.DeadlineExceeded:  true,
		codes.ResourceExhausted: false,
		codes.Canceled:          false,
		codes.InvalidArgument:   false,
		codes.Unimplemented:     false,
		codes.Internal:          false,
	} {
		if got := (&Error{Code: code}).Retryable(); got != wantRetry {
			t.Fatalf("Retryable(%s) = %v, want %v", code, got, wantRetry)
		}
	}
}

func TestNilRequestAndNilContextDoNotReachServer(t *testing.T) {
	fake, addr := startTestServer(t)
	client := newTestClient(t, addr, nil)

	if _, err := client.ParseDocument(context.Background(), nil); !errors.Is(err, ErrInvalidArgument) || Code(err) != codes.InvalidArgument {
		t.Fatalf("nil request error = %v, want InvalidArgument", err)
	}
	var nilCtx context.Context
	if _, err := client.ParseDocument(nilCtx, &internalv1.ParseDocumentRequest{}); !errors.Is(err, ErrInvalidArgument) || Code(err) != codes.InvalidArgument {
		t.Fatalf("nil context error = %v, want InvalidArgument", err)
	}
	if got := fake.callCount(opParseDocument); got != 0 {
		t.Fatalf("server call count = %d, want 0", got)
	}
}
