package app

import (
	"context"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/core"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

// CreateOAuthInteractionInput mirrors CreateInteractionRequest.
type CreateOAuthInteractionInput struct {
	Data      map[string]any
	ExpiresAt time.Time
}

// UpdateOAuthInteractionInput mirrors UpdateInteractionRequest.
type UpdateOAuthInteractionInput struct {
	Data      map[string]any
	ExpiresAt time.Time
}

// CreateInteraction stores one hashed interaction capability.
func (s *OAuthServerService) CreateInteraction(
	ctx context.Context,
	actor OAuthServerActor,
	input CreateOAuthInteractionInput,
) (*store.OAuthInteractionIssue, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	if err := core.ValidateOAuthExpiresAt(input.ExpiresAt, s.nowUTC()); err != nil {
		return nil, oauthServerValidationError(err)
	}
	issue, err := s.storeFor(normalized).CreateInteraction(ctx, store.OAuthInteractionCreateParams{
		Data:      input.Data,
		ExpiresAt: input.ExpiresAt,
	})
	if err != nil {
		return nil, mapOAuthServerStoreError("create interaction", "interaction", err)
	}
	if issue == nil {
		return nil, internalError("create interaction", errNilStoreResult())
	}
	if err := oauthServerInternalIfNil("create interaction", issue.Record); err != nil {
		return nil, err
	}
	return issue, nil
}

// GetInteraction returns one unexpired interaction by plaintext capability.
func (s *OAuthServerService) GetInteraction(
	ctx context.Context,
	actor OAuthServerActor,
	interactionID string,
) (*store.OAuthInteractionRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	interactionID, err = core.ValidateOAuthInteractionID(interactionID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).GetInteraction(ctx, interactionID)
	if err != nil {
		return nil, mapOAuthServerStoreError("get interaction", "interaction", err)
	}
	if err := oauthServerInternalIfNil("get interaction", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// UpdateInteraction replaces one interaction's data and expiry.
func (s *OAuthServerService) UpdateInteraction(
	ctx context.Context,
	actor OAuthServerActor,
	interactionID string,
	input UpdateOAuthInteractionInput,
) (*store.OAuthInteractionRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	interactionID, err = core.ValidateOAuthInteractionID(interactionID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	if err := core.ValidateOAuthExpiresAt(input.ExpiresAt, s.nowUTC()); err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).UpdateInteraction(ctx, interactionID, store.OAuthInteractionUpdateParams{
		Data:      input.Data,
		ExpiresAt: input.ExpiresAt,
	})
	if err != nil {
		return nil, mapOAuthServerStoreError("update interaction", "interaction", err)
	}
	if err := oauthServerInternalIfNil("update interaction", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// DeleteInteraction deletes one interaction by plaintext capability.
func (s *OAuthServerService) DeleteInteraction(
	ctx context.Context,
	actor OAuthServerActor,
	interactionID string,
) (bool, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return false, err
	}
	interactionID, err = core.ValidateOAuthInteractionID(interactionID)
	if err != nil {
		return false, oauthServerValidationError(err)
	}
	deleted, err := s.storeFor(normalized).DeleteInteraction(ctx, interactionID)
	if err != nil {
		return false, mapOAuthServerStoreError("delete interaction", "interaction", err)
	}
	return deleted, nil
}

// CreateOAuthSessionInput mirrors CreateOauthSessionRequest.
type CreateOAuthSessionInput struct {
	Data      map[string]any
	ExpiresAt time.Time
}

// UpdateOAuthSessionInput mirrors UpdateOauthSessionRequest.
type UpdateOAuthSessionInput struct {
	Data      map[string]any
	ExpiresAt time.Time
}

// CreateOAuthSession stores one hashed session capability owned by the actor.
func (s *OAuthServerService) CreateOAuthSession(
	ctx context.Context,
	actor OAuthServerActor,
	input CreateOAuthSessionInput,
) (*store.OAuthSessionIssue, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	if err := core.ValidateOAuthExpiresAt(input.ExpiresAt, s.nowUTC()); err != nil {
		return nil, oauthServerValidationError(err)
	}
	issue, err := s.storeFor(normalized).CreateOAuthSession(ctx, store.OAuthSessionCreateParams{
		Data:      input.Data,
		ExpiresAt: input.ExpiresAt,
	})
	if err != nil {
		return nil, mapOAuthServerStoreError("create oauth session", "session", err)
	}
	if issue == nil {
		return nil, internalError("create oauth session", errNilStoreResult())
	}
	if err := oauthServerInternalIfNil("create oauth session", issue.Record); err != nil {
		return nil, err
	}
	return issue, nil
}

// GetOAuthSession returns one unexpired session owned by the actor.
func (s *OAuthServerService) GetOAuthSession(
	ctx context.Context,
	actor OAuthServerActor,
	sessionID string,
) (*store.OAuthSessionRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	sessionID, err = core.ValidateOAuthSessionID(sessionID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).GetOAuthSession(ctx, sessionID)
	if err != nil {
		return nil, mapOAuthServerStoreError("get oauth session", "session", err)
	}
	if err := oauthServerInternalIfNil("get oauth session", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// UpdateOAuthSession replaces one session's data and expiry.
func (s *OAuthServerService) UpdateOAuthSession(
	ctx context.Context,
	actor OAuthServerActor,
	sessionID string,
	input UpdateOAuthSessionInput,
) (*store.OAuthSessionRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	sessionID, err = core.ValidateOAuthSessionID(sessionID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	if err := core.ValidateOAuthExpiresAt(input.ExpiresAt, s.nowUTC()); err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).UpdateOAuthSession(ctx, sessionID, store.OAuthSessionUpdateParams{
		Data:      input.Data,
		ExpiresAt: input.ExpiresAt,
	})
	if err != nil {
		return nil, mapOAuthServerStoreError("update oauth session", "session", err)
	}
	if err := oauthServerInternalIfNil("update oauth session", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// ListOAuthSessions lists the actor's sessions.
func (s *OAuthServerService) ListOAuthSessions(
	ctx context.Context,
	actor OAuthServerActor,
) ([]store.OAuthSessionRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	records, err := s.storeFor(normalized).ListOAuthSessions(ctx)
	if err != nil {
		return nil, mapOAuthServerStoreError("list oauth sessions", "session", err)
	}
	return records, nil
}

// DeleteOAuthSession deletes one session owned by the actor.
func (s *OAuthServerService) DeleteOAuthSession(
	ctx context.Context,
	actor OAuthServerActor,
	sessionID string,
) (bool, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return false, err
	}
	sessionID, err = core.ValidateOAuthSessionID(sessionID)
	if err != nil {
		return false, oauthServerValidationError(err)
	}
	deleted, err := s.storeFor(normalized).DeleteOAuthSession(ctx, sessionID)
	if err != nil {
		return false, mapOAuthServerStoreError("delete oauth session", "session", err)
	}
	return deleted, nil
}

// CreateOAuthDeviceCodeInput mirrors CreateDeviceCodeRequest.
type CreateOAuthDeviceCodeInput struct {
	ClientID  string
	GrantID   string
	Data      map[string]any
	ExpiresAt time.Time
}

// CreateDeviceCode creates one hashed device_code/user_code pair.
func (s *OAuthServerService) CreateDeviceCode(
	ctx context.Context,
	actor OAuthServerActor,
	input CreateOAuthDeviceCodeInput,
) (*store.OAuthDeviceCodeIssue, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	clientID, err := core.ValidateOAuthClientID(input.ClientID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	grantID, err := core.ValidateOAuthGrantID(input.GrantID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	if err := core.ValidateOAuthExpiresAt(input.ExpiresAt, s.nowUTC()); err != nil {
		return nil, oauthServerValidationError(err)
	}
	issue, err := s.storeFor(normalized).CreateDeviceCode(ctx, store.OAuthDeviceCodeCreateParams{
		ClientID:  clientID,
		GrantID:   grantID,
		Data:      input.Data,
		ExpiresAt: input.ExpiresAt,
	})
	if err != nil {
		return nil, mapOAuthServerStoreError("create device code", "device code", err)
	}
	if issue == nil {
		return nil, internalError("create device code", errNilStoreResult())
	}
	if err := oauthServerInternalIfNil("create device code", issue.Record); err != nil {
		return nil, err
	}
	return issue, nil
}

// PollDeviceCode reports the derived lifecycle state of one device code.
func (s *OAuthServerService) PollDeviceCode(
	ctx context.Context,
	actor OAuthServerActor,
	deviceCode, clientID string,
) (*store.OAuthDeviceCodeRecord, core.OAuthDeviceCodeStatus, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, "", err
	}
	deviceCode, err = core.ValidateOAuthDeviceCode(deviceCode)
	if err != nil {
		return nil, "", oauthServerValidationError(err)
	}
	clientID, err = core.ValidateOAuthClientID(clientID)
	if err != nil {
		return nil, "", oauthServerValidationError(err)
	}
	rec, status, err := s.storeFor(normalized).PollDeviceCode(ctx, deviceCode, clientID)
	if err != nil {
		return nil, "", mapOAuthServerStoreError("poll device code", "device code", err)
	}
	if err := oauthServerInternalIfNil("poll device code", rec); err != nil {
		return nil, "", err
	}
	return rec, status, nil
}

// ApproveDeviceCode binds one pending device code to the actor by user_code.
func (s *OAuthServerService) ApproveDeviceCode(
	ctx context.Context,
	actor OAuthServerActor,
	userCode string,
) (*store.OAuthDeviceCodeRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	userCode, err = core.ValidateOAuthUserCode(userCode)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).ApproveDeviceCode(ctx, userCode)
	if err != nil {
		return nil, mapOAuthServerStoreError("approve device code", "device code", err)
	}
	if err := oauthServerInternalIfNil("approve device code", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// DenyDeviceCode consumes one pending device code without binding a user.
func (s *OAuthServerService) DenyDeviceCode(
	ctx context.Context,
	actor OAuthServerActor,
	userCode string,
) (*store.OAuthDeviceCodeRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	userCode, err = core.ValidateOAuthUserCode(userCode)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).DenyDeviceCode(ctx, userCode)
	if err != nil {
		return nil, mapOAuthServerStoreError("deny device code", "device code", err)
	}
	if err := oauthServerInternalIfNil("deny device code", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// ConsumeDeviceCode consumes one approved unexpired device code.
func (s *OAuthServerService) ConsumeDeviceCode(
	ctx context.Context,
	actor OAuthServerActor,
	deviceCode, clientID string,
) (*store.OAuthDeviceCodeRecord, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	deviceCode, err = core.ValidateOAuthDeviceCode(deviceCode)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	clientID, err = core.ValidateOAuthClientID(clientID)
	if err != nil {
		return nil, oauthServerValidationError(err)
	}
	rec, err := s.storeFor(normalized).ConsumeDeviceCode(ctx, deviceCode, clientID)
	if err != nil {
		return nil, mapOAuthServerStoreError("consume device code", "device code", err)
	}
	if err := oauthServerInternalIfNil("consume device code", rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// CleanupExpiredOAuthArtifacts deletes expired authorization-server artifacts
// for the actor's user and workspace scope at the service clock.
func (s *OAuthServerService) CleanupExpiredOAuthArtifacts(
	ctx context.Context,
	actor OAuthServerActor,
) (*store.OAuthCleanupResult, error) {
	normalized, err := s.authorize(ctx, actor)
	if err != nil {
		return nil, err
	}
	result, err := s.storeFor(normalized).CleanupExpired(ctx)
	if err != nil {
		return nil, mapOAuthServerStoreError("cleanup expired oauth artifacts", "oauth artifact", err)
	}
	if err := oauthServerInternalIfNil("cleanup expired oauth artifacts", result); err != nil {
		return nil, err
	}
	return result, nil
}
