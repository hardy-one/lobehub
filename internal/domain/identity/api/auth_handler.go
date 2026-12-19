package api

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// AuthHandler adapts the AuthService ConnectRPCs to the app-layer AuthService.
// Actor identity comes exclusively from the verified kernel.ActorContext
// injected by the edge authn layer; request messages never carry a caller user
// id.
type AuthHandler struct {
	service *app.AuthService
	now     func() time.Time
}

var _ identityv1connect.AuthServiceHandler = (*AuthHandler)(nil)

// AuthHandlerOption configures an AuthHandler.
type AuthHandlerOption func(*AuthHandler)

// WithAuthHandlerClock overrides the handler clock used for computed
// verification expiry fields. Tests should inject the same clock as the
// service.
func WithAuthHandlerClock(now func() time.Time) AuthHandlerOption {
	return func(h *AuthHandler) {
		if now != nil {
			h.now = now
		}
	}
}

// NewAuthHandler builds a handler over the PostgreSQL pool.
func NewAuthHandler(db *sql.DB, opts ...AuthHandlerOption) *AuthHandler {
	return NewAuthHandlerWithService(app.NewAuthService(db), opts...)
}

// NewAuthHandlerWithService builds a handler over an existing app service.
func NewAuthHandlerWithService(service *app.AuthService, opts ...AuthHandlerOption) *AuthHandler {
	h := &AuthHandler{service: service, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(h)
		}
	}
	return h
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *AuthHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return identityv1connect.NewAuthServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *AuthHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}

func (h *AuthHandler) resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	if h == nil || h.service == nil {
		return nil, internalError()
	}
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous || !actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func (h *AuthHandler) nowTime() time.Time {
	if h != nil && h.now != nil {
		return h.now().UTC()
	}
	return time.Now().UTC()
}

// GetUserProfile returns the caller's public.users profile.
func (h *AuthHandler) GetUserProfile(ctx context.Context, req *connect.Request[identityv1.GetUserProfileRequest]) (*connect.Response[identityv1.GetUserProfileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetUserProfile(ctx, authActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	profile, err := toProtoAuthUserProfile(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetUserProfileResponse{Profile: profile}), nil
}

// EnsureUserProfile ensures and returns the caller's profile row.
func (h *AuthHandler) EnsureUserProfile(ctx context.Context, req *connect.Request[identityv1.EnsureUserProfileRequest]) (*connect.Response[identityv1.EnsureUserProfileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.EnsureUserProfile(ctx, authActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	profile, err := toProtoAuthUserProfile(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.EnsureUserProfileResponse{Profile: profile}), nil
}

// CreateUserProfile creates the caller's public.users profile.
func (h *AuthHandler) CreateUserProfile(ctx context.Context, req *connect.Request[identityv1.CreateUserProfileRequest]) (*connect.Response[identityv1.CreateUserProfileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	rec, err := h.service.CreateUserProfile(ctx, authActorFromKernel(actor), app.CreateUserProfileInput{
		Username:        optionalStringCopy(msg.Username),
		Email:           optionalStringCopy(msg.Email),
		Phone:           optionalStringCopy(msg.Phone),
		Avatar:          optionalStringCopy(msg.Avatar),
		FirstName:       optionalStringCopy(msg.FirstName),
		LastName:        optionalStringCopy(msg.LastName),
		FullName:        optionalStringCopy(msg.FullName),
		IsOnboarded:     optionalBoolCopy(msg.IsOnboarded),
		Preference:      cloneProtoStruct(msg.Preference),
		Onboarding:      cloneProtoStruct(msg.Onboarding),
		AgentOnboarding: cloneProtoStruct(msg.AgentOnboarding),
		Interests:       append([]string(nil), msg.GetInterests()...),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	profile, err := toProtoAuthUserProfile(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateUserProfileResponse{Profile: profile}), nil
}

// UpdateUserProfile patches the caller's profile.
func (h *AuthHandler) UpdateUserProfile(ctx context.Context, req *connect.Request[identityv1.UpdateUserProfileRequest]) (*connect.Response[identityv1.UpdateUserProfileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	value := req.Msg.Value
	if value == nil {
		return nil, invalidArgument("value is required")
	}
	rec, err := h.service.UpdateUserProfile(ctx, authActorFromKernel(actor), app.UpdateUserProfileInput{
		Username:        authStringPatchFromProto(value.Username),
		Email:           authStringPatchFromProto(value.Email),
		Phone:           authStringPatchFromProto(value.Phone),
		Avatar:          authStringPatchFromProto(value.Avatar),
		FirstName:       authStringPatchFromProto(value.FirstName),
		LastName:        authStringPatchFromProto(value.LastName),
		FullName:        authStringPatchFromProto(value.FullName),
		IsOnboarded:     authBoolPatchFromProto(value.IsOnboarded),
		Preference:      authJSONPatchFromProto(value.Preference),
		Onboarding:      authJSONPatchFromProto(value.Onboarding),
		AgentOnboarding: authJSONPatchFromProto(value.AgentOnboarding),
		Interests:       authStringListPatchFromProto(value.Interests),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	profile, err := toProtoAuthUserProfile(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdateUserProfileResponse{Profile: profile}), nil
}

// DeleteUserProfile deletes the caller's profile row.
func (h *AuthHandler) DeleteUserProfile(ctx context.Context, req *connect.Request[identityv1.DeleteUserProfileRequest]) (*connect.Response[identityv1.DeleteUserProfileResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.DeleteUserProfile(ctx, authActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.DeleteUserProfileResponse{Deleted: deleted}), nil
}

// ListUserAccounts lists the caller's Better Auth accounts.
func (h *AuthHandler) ListUserAccounts(ctx context.Context, req *connect.Request[identityv1.ListUserAccountsRequest]) (*connect.Response[identityv1.ListUserAccountsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	page, err := authPageFromProto(req.Msg.GetLimit(), req.Msg.GetOffset())
	if err != nil {
		return nil, err
	}
	records, err := h.service.ListUserAccounts(ctx, authActorFromKernel(actor), page)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.UserAccount, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoUserAccount(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListUserAccountsResponse{Items: items}), nil
}

// GetUserAccount returns one owned account by id.
func (h *AuthHandler) GetUserAccount(ctx context.Context, req *connect.Request[identityv1.GetUserAccountRequest]) (*connect.Response[identityv1.GetUserAccountResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.GetUserAccount(ctx, authActorFromKernel(actor), id)
	if err != nil {
		return nil, mapAppError(err)
	}
	account, err := toProtoUserAccount(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetUserAccountResponse{Account: account}), nil
}

// CreateUserAccount creates one linked account for the caller.
func (h *AuthHandler) CreateUserAccount(ctx context.Context, req *connect.Request[identityv1.CreateUserAccountRequest]) (*connect.Response[identityv1.CreateUserAccountResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	accessExpires, err := authProtoTimestampValue(msg.AccessTokenExpiresAt, "accessTokenExpiresAt")
	if err != nil {
		return nil, err
	}
	refreshExpires, err := authProtoTimestampValue(msg.RefreshTokenExpiresAt, "refreshTokenExpiresAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.CreateUserAccount(ctx, authActorFromKernel(actor), app.CreateUserAccountInput{
		ID:                    msg.GetId(),
		AccountID:             msg.GetAccountId(),
		ProviderID:            msg.GetProviderId(),
		Scope:                 optionalStringCopy(msg.Scope),
		AccessToken:           optionalStringCopy(msg.AccessToken),
		RefreshToken:          optionalStringCopy(msg.RefreshToken),
		IDToken:               optionalStringCopy(msg.IdToken),
		PasswordHash:          optionalStringCopy(msg.PasswordHash),
		AccessTokenExpiresAt:  accessExpires,
		RefreshTokenExpiresAt: refreshExpires,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	account, err := toProtoUserAccount(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateUserAccountResponse{Account: account}), nil
}

// UpdateUserAccount patches one owned account.
func (h *AuthHandler) UpdateUserAccount(ctx context.Context, req *connect.Request[identityv1.UpdateUserAccountRequest]) (*connect.Response[identityv1.UpdateUserAccountResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	value := req.Msg.Value
	if value == nil {
		return nil, invalidArgument("value is required")
	}
	accessExpires, err := authTimestampPatchFromProto(value.AccessTokenExpiresAt, "accessTokenExpiresAt")
	if err != nil {
		return nil, err
	}
	refreshExpires, err := authTimestampPatchFromProto(value.RefreshTokenExpiresAt, "refreshTokenExpiresAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateUserAccount(ctx, authActorFromKernel(actor), id, app.UpdateUserAccountInput{
		Scope:                 authStringPatchFromProto(value.Scope),
		AccessToken:           authStringPatchFromProto(value.AccessToken),
		RefreshToken:          authStringPatchFromProto(value.RefreshToken),
		IDToken:               authStringPatchFromProto(value.IdToken),
		PasswordHash:          authStringPatchFromProto(value.PasswordHash),
		AccessTokenExpiresAt:  accessExpires,
		RefreshTokenExpiresAt: refreshExpires,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	account, err := toProtoUserAccount(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdateUserAccountResponse{Account: account}), nil
}

// DeleteUserAccount deletes one owned account.
func (h *AuthHandler) DeleteUserAccount(ctx context.Context, req *connect.Request[identityv1.DeleteUserAccountRequest]) (*connect.Response[identityv1.DeleteUserAccountResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	deleted, err := h.service.DeleteUserAccount(ctx, authActorFromKernel(actor), id)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.DeleteUserAccountResponse{Deleted: deleted}), nil
}

// ListAuthSessions lists the caller's Better Auth login sessions.
func (h *AuthHandler) ListAuthSessions(ctx context.Context, req *connect.Request[identityv1.ListAuthSessionsRequest]) (*connect.Response[identityv1.ListAuthSessionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	page, err := authPageFromProto(req.Msg.GetLimit(), req.Msg.GetOffset())
	if err != nil {
		return nil, err
	}
	views, err := h.service.ListAuthSessions(ctx, authActorFromKernel(actor), page)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.AuthSession, 0, len(views))
	for _, view := range views {
		mapped, mapErr := toProtoAuthSession(view)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListAuthSessionsResponse{Items: items}), nil
}

// GetAuthSession returns one owned login session.
func (h *AuthHandler) GetAuthSession(ctx context.Context, req *connect.Request[identityv1.GetAuthSessionRequest]) (*connect.Response[identityv1.GetAuthSessionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	view, err := h.service.GetAuthSession(ctx, authActorFromKernel(actor), id)
	if err != nil {
		return nil, mapAppError(err)
	}
	session, err := toProtoAuthSession(*view)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetAuthSessionResponse{Session: session}), nil
}

// CreateAuthSession creates one login session for the caller.
func (h *AuthHandler) CreateAuthSession(ctx context.Context, req *connect.Request[identityv1.CreateAuthSessionRequest]) (*connect.Response[identityv1.CreateAuthSessionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	token, err := trimRequired(msg.GetToken(), "token")
	if err != nil {
		return nil, err
	}
	expiresAt, err := authRequiredProtoTimestamp(msg.ExpiresAt, "expiresAt")
	if err != nil {
		return nil, err
	}
	view, err := h.service.CreateAuthSession(ctx, authActorFromKernel(actor), app.CreateAuthSessionInput{
		ID:             msg.GetId(),
		Token:          token,
		ExpiresAt:      expiresAt,
		IPAddress:      optionalStringCopy(msg.IpAddress),
		UserAgent:      optionalStringCopy(msg.UserAgent),
		ImpersonatedBy: optionalStringCopy(msg.ImpersonatedBy),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	session, err := toProtoAuthSession(*view)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateAuthSessionResponse{Session: session}), nil
}

// UpdateAuthSession patches one owned login session.
func (h *AuthHandler) UpdateAuthSession(ctx context.Context, req *connect.Request[identityv1.UpdateAuthSessionRequest]) (*connect.Response[identityv1.UpdateAuthSessionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	value := req.Msg.Value
	if value == nil {
		return nil, invalidArgument("value is required")
	}
	expiresAt, err := authProtoTimestampValue(value.ExpiresAt, "expiresAt")
	if err != nil {
		return nil, err
	}
	view, err := h.service.UpdateAuthSession(ctx, authActorFromKernel(actor), id, app.UpdateAuthSessionInput{
		Token:          optionalStringCopy(value.Token),
		ExpiresAt:      expiresAt,
		IPAddress:      authStringPatchFromProto(value.IpAddress),
		UserAgent:      authStringPatchFromProto(value.UserAgent),
		ImpersonatedBy: authStringPatchFromProto(value.ImpersonatedBy),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	session, err := toProtoAuthSession(*view)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdateAuthSessionResponse{Session: session}), nil
}

// RevokeAuthSession revokes one owned login session.
func (h *AuthHandler) RevokeAuthSession(ctx context.Context, req *connect.Request[identityv1.RevokeAuthSessionRequest]) (*connect.Response[identityv1.RevokeAuthSessionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	deleted, err := h.service.RevokeAuthSession(ctx, authActorFromKernel(actor), id)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.RevokeAuthSessionResponse{Deleted: deleted}), nil
}

// RevokeAllAuthSessions revokes every session owned by the caller.
func (h *AuthHandler) RevokeAllAuthSessions(ctx context.Context, req *connect.Request[identityv1.RevokeAllAuthSessionsRequest]) (*connect.Response[identityv1.RevokeAllAuthSessionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.RevokeAllAuthSessions(ctx, authActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.RevokeAllAuthSessionsResponse{Deleted: deleted}), nil
}

// PurgeExpiredAuthSessions removes the caller's expired sessions.
func (h *AuthHandler) PurgeExpiredAuthSessions(ctx context.Context, req *connect.Request[identityv1.PurgeExpiredAuthSessionsRequest]) (*connect.Response[identityv1.PurgeExpiredAuthSessionsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.PurgeExpiredAuthSessions(ctx, authActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.PurgeExpiredAuthSessionsResponse{Deleted: deleted}), nil
}

// ListUserVerifications lists caller-owned verification rows.
func (h *AuthHandler) ListUserVerifications(ctx context.Context, req *connect.Request[identityv1.ListUserVerificationsRequest]) (*connect.Response[identityv1.ListUserVerificationsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	page, err := authPageFromProto(req.Msg.GetLimit(), req.Msg.GetOffset())
	if err != nil {
		return nil, err
	}
	records, err := h.service.ListUserVerifications(ctx, authActorFromKernel(actor), page)
	if err != nil {
		return nil, mapAppError(err)
	}
	now := h.nowTime()
	items := make([]*identityv1.UserVerification, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoUserVerification(rec, now)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListUserVerificationsResponse{Items: items}), nil
}

// GetUserVerification returns one owned verification row.
func (h *AuthHandler) GetUserVerification(ctx context.Context, req *connect.Request[identityv1.GetUserVerificationRequest]) (*connect.Response[identityv1.GetUserVerificationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.GetUserVerification(ctx, authActorFromKernel(actor), id)
	if err != nil {
		return nil, mapAppError(err)
	}
	verification, err := toProtoUserVerification(*rec, h.nowTime())
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetUserVerificationResponse{Verification: verification}), nil
}

// CreateUserVerification creates one caller-owned verification row.
func (h *AuthHandler) CreateUserVerification(ctx context.Context, req *connect.Request[identityv1.CreateUserVerificationRequest]) (*connect.Response[identityv1.CreateUserVerificationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	identifier, err := trimRequired(msg.GetIdentifier(), "identifier")
	if err != nil {
		return nil, err
	}
	value, err := trimRequired(msg.GetValue(), "value")
	if err != nil {
		return nil, err
	}
	expiresAt, err := authRequiredProtoTimestamp(msg.ExpiresAt, "expiresAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.CreateUserVerification(ctx, authActorFromKernel(actor), app.CreateUserVerificationInput{
		ID:         msg.GetId(),
		Identifier: identifier,
		Value:      value,
		ExpiresAt:  expiresAt,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	verification, err := toProtoUserVerification(*rec, h.nowTime())
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreateUserVerificationResponse{Verification: verification}), nil
}

// UpdateUserVerification patches one owned verification row.
func (h *AuthHandler) UpdateUserVerification(ctx context.Context, req *connect.Request[identityv1.UpdateUserVerificationRequest]) (*connect.Response[identityv1.UpdateUserVerificationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	value := req.Msg.Value
	if value == nil {
		return nil, invalidArgument("value is required")
	}
	expiresAt, err := authProtoTimestampValue(value.ExpiresAt, "expiresAt")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.UpdateUserVerification(ctx, authActorFromKernel(actor), id, app.UpdateUserVerificationInput{
		Identifier: optionalStringCopy(value.Identifier),
		Value:      optionalStringCopy(value.Value),
		ExpiresAt:  expiresAt,
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	verification, err := toProtoUserVerification(*rec, h.nowTime())
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdateUserVerificationResponse{Verification: verification}), nil
}

// DeleteUserVerification deletes one owned verification row.
func (h *AuthHandler) DeleteUserVerification(ctx context.Context, req *connect.Request[identityv1.DeleteUserVerificationRequest]) (*connect.Response[identityv1.DeleteUserVerificationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	deleted, err := h.service.DeleteUserVerification(ctx, authActorFromKernel(actor), id)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.DeleteUserVerificationResponse{Deleted: deleted}), nil
}

// ConsumeUserVerification atomically consumes an owned verification row.
func (h *AuthHandler) ConsumeUserVerification(ctx context.Context, req *connect.Request[identityv1.ConsumeUserVerificationRequest]) (*connect.Response[identityv1.ConsumeUserVerificationResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	identifier, err := trimRequired(req.Msg.GetIdentifier(), "identifier")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.ConsumeUserVerification(ctx, authActorFromKernel(actor), identifier)
	if err != nil {
		return nil, mapAppError(err)
	}
	if rec == nil {
		return connect.NewResponse(&identityv1.ConsumeUserVerificationResponse{Consumed: false}), nil
	}
	verification, err := toProtoUserVerification(*rec, h.nowTime())
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.ConsumeUserVerificationResponse{
		Consumed:     true,
		Verification: verification,
	}), nil
}

// ListPasskeys lists the caller's passkeys.
func (h *AuthHandler) ListPasskeys(ctx context.Context, req *connect.Request[identityv1.ListPasskeysRequest]) (*connect.Response[identityv1.ListPasskeysResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	page, err := authPageFromProto(req.Msg.GetLimit(), req.Msg.GetOffset())
	if err != nil {
		return nil, err
	}
	records, err := h.service.ListPasskeys(ctx, authActorFromKernel(actor), page)
	if err != nil {
		return nil, mapAppError(err)
	}
	items := make([]*identityv1.Passkey, 0, len(records))
	for _, rec := range records {
		mapped, mapErr := toProtoPasskey(rec)
		if mapErr != nil {
			return nil, internalError()
		}
		items = append(items, mapped)
	}
	return connect.NewResponse(&identityv1.ListPasskeysResponse{Items: items}), nil
}

// GetPasskey returns one owned passkey.
func (h *AuthHandler) GetPasskey(ctx context.Context, req *connect.Request[identityv1.GetPasskeyRequest]) (*connect.Response[identityv1.GetPasskeyResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.GetPasskey(ctx, authActorFromKernel(actor), id)
	if err != nil {
		return nil, mapAppError(err)
	}
	passkey, err := toProtoPasskey(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.GetPasskeyResponse{Passkey: passkey}), nil
}

// CreatePasskey registers one passkey for the caller.
func (h *AuthHandler) CreatePasskey(ctx context.Context, req *connect.Request[identityv1.CreatePasskeyRequest]) (*connect.Response[identityv1.CreatePasskeyResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	msg := req.Msg
	credentialID, err := trimRequired(msg.GetCredentialId(), "credentialId")
	if err != nil {
		return nil, err
	}
	publicKey, err := trimRequired(msg.GetPublicKey(), "publicKey")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.CreatePasskey(ctx, authActorFromKernel(actor), app.CreatePasskeyInput{
		ID:           msg.GetId(),
		CredentialID: credentialID,
		PublicKey:    publicKey,
		Counter:      optionalInt32Copy(msg.Counter),
		DeviceType:   optionalStringCopy(msg.DeviceType),
		BackedUp:     optionalBoolCopy(msg.BackedUp),
		Transports:   optionalStringCopy(msg.Transports),
		AAGUID:       optionalStringCopy(msg.Aaguid),
		Name:         optionalStringCopy(msg.Name),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	passkey, err := toProtoPasskey(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.CreatePasskeyResponse{Passkey: passkey}), nil
}

// UpdatePasskey patches one owned passkey.
func (h *AuthHandler) UpdatePasskey(ctx context.Context, req *connect.Request[identityv1.UpdatePasskeyRequest]) (*connect.Response[identityv1.UpdatePasskeyResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	value := req.Msg.Value
	if value == nil {
		return nil, invalidArgument("value is required")
	}
	rec, err := h.service.UpdatePasskey(ctx, authActorFromKernel(actor), id, app.UpdatePasskeyInput{
		Name:       authStringPatchFromProto(value.Name),
		Counter:    authInt32PatchFromProto(value.Counter),
		DeviceType: authStringPatchFromProto(value.DeviceType),
		BackedUp:   authBoolPatchFromProto(value.BackedUp),
		Transports: authStringPatchFromProto(value.Transports),
		AAGUID:     authStringPatchFromProto(value.Aaguid),
	})
	if err != nil {
		return nil, mapAppError(err)
	}
	passkey, err := toProtoPasskey(*rec)
	if err != nil {
		return nil, internalError()
	}
	return connect.NewResponse(&identityv1.UpdatePasskeyResponse{Passkey: passkey}), nil
}

// DeletePasskey deletes one owned passkey.
func (h *AuthHandler) DeletePasskey(ctx context.Context, req *connect.Request[identityv1.DeletePasskeyRequest]) (*connect.Response[identityv1.DeletePasskeyResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	id, err := trimRequired(req.Msg.GetId(), "id")
	if err != nil {
		return nil, err
	}
	deleted, err := h.service.DeletePasskey(ctx, authActorFromKernel(actor), id)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.DeletePasskeyResponse{Deleted: deleted}), nil
}

// GetTwoFactor returns the caller's two-factor configuration state.
func (h *AuthHandler) GetTwoFactor(ctx context.Context, req *connect.Request[identityv1.GetTwoFactorRequest]) (*connect.Response[identityv1.GetTwoFactorResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	rec, err := h.service.GetTwoFactor(ctx, authActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.GetTwoFactorResponse{TwoFactor: toProtoTwoFactor(*rec)}), nil
}

// SetTwoFactor replaces the caller's two-factor configuration.
func (h *AuthHandler) SetTwoFactor(ctx context.Context, req *connect.Request[identityv1.SetTwoFactorRequest]) (*connect.Response[identityv1.SetTwoFactorResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	secret, err := trimRequired(req.Msg.GetSecret(), "secret")
	if err != nil {
		return nil, err
	}
	backupCodes, err := trimRequired(req.Msg.GetBackupCodes(), "backupCodes")
	if err != nil {
		return nil, err
	}
	rec, err := h.service.SetTwoFactor(ctx, authActorFromKernel(actor), secret, backupCodes)
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.SetTwoFactorResponse{TwoFactor: toProtoTwoFactor(*rec)}), nil
}

// DeleteTwoFactor removes the caller's two-factor configuration.
func (h *AuthHandler) DeleteTwoFactor(ctx context.Context, req *connect.Request[identityv1.DeleteTwoFactorRequest]) (*connect.Response[identityv1.DeleteTwoFactorResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, invalidArgument("request is required")
	}
	deleted, err := h.service.DeleteTwoFactor(ctx, authActorFromKernel(actor))
	if err != nil {
		return nil, mapAppError(err)
	}
	return connect.NewResponse(&identityv1.DeleteTwoFactorResponse{
		Deleted: deleted,
		Enabled: false,
	}), nil
}
