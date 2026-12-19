package app

import (
	"context"
	"net/http"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/auth"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

type authenticatedAdapter struct {
	inner        ProtocolAdapter
	auth         auth.Applier
	extraHeaders map[string]string
}

func (a *authenticatedAdapter) BuildRequest(
	ctx context.Context,
	req protocol.Request,
) (*http.Request, error) {
	if a == nil || a.inner == nil {
		return nil, &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "model runtime: authenticated adapter is nil",
		}
	}
	request, err := a.inner.BuildRequest(ctx, req)
	if err != nil || request == nil {
		return request, err
	}
	if a.auth != nil {
		if err := a.auth.Apply(ctx, request); err != nil {
			return nil, err
		}
	}
	// Caller headers have the highest priority and are re-applied after
	// authentication headers or signatures are attached.
	applyHeaderMap(request.Header, a.extraHeaders)
	return request, nil
}

func (a *authenticatedAdapter) DecodeResponse(
	ctx context.Context,
	resp *http.Response,
	emit protocol.EmitFunc,
) error {
	return a.inner.DecodeResponse(ctx, resp, emit)
}

func (r *Resolution) authFailureOrInternal(err error, cred model.Credential) *Error {
	if typed, ok := r.authFailure(err, cred); ok {
		return typed
	}
	return &Error{
		Kind:       ErrorKindCredentialsInvalid,
		Provider:   r.Manifest.ID,
		Model:      r.Model,
		Protocol:   r.Protocol,
		AuthScheme: r.AuthScheme,
		Message:    "provider authentication failed",
		Err:        sanitizedCause(err, credentialSecrets(cred)...),
	}
}

func (r *Resolution) authFailure(err error, cred model.Credential) (*Error, bool) {
	typed, ok := auth.AsError(err)
	if !ok {
		return nil, false
	}
	kind := ErrorKindCredentialsInvalid
	if typed.Kind == auth.ErrorKindMissing {
		kind = ErrorKindCredentialsMissing
	}
	return &Error{
		Kind:       kind,
		Provider:   r.Manifest.ID,
		Model:      r.Model,
		Protocol:   r.Protocol,
		AuthScheme: r.AuthScheme,
		StatusCode: typed.StatusCode,
		ErrorType:  typed.ErrorType,
		Message:    typed.Message,
		Err:        sanitizedCause(typed.Err, credentialSecrets(cred)...),
	}, true
}
