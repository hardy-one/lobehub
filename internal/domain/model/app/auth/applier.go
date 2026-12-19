package auth

import (
	"context"
	"net/http"

	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

// Applier mutates an outbound provider request with authentication headers or
// signatures. Implementations must not log request headers or credentials.
type Applier interface {
	Apply(ctx context.Context, req *http.Request) error
}

// ApplierFunc adapts a function to an Applier.
type ApplierFunc func(ctx context.Context, req *http.Request) error

// Apply invokes the wrapped function.
func (f ApplierFunc) Apply(ctx context.Context, req *http.Request) error {
	if f == nil {
		return nil
	}
	return f(ctx, req)
}

func bearerApplier(token string) Applier {
	return ApplierFunc(func(_ context.Context, req *http.Request) error {
		if req == nil {
			return invalid(
				providers.ErrorProviderBiz,
				"cannot apply authentication to a nil request",
				0,
				nil,
			)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		return nil
	})
}
