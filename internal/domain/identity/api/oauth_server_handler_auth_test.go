package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func TestOauthServerHandlerRequiresActorForEveryRPC(t *testing.T) {
	url, httpClient := startDataTestServer(t, nil, func(mux *http.ServeMux) {
		api.NewOauthServerHandlerWithService(app.NewOAuthServerService(nil)).Mount(mux)
	})
	client := newOAuthServerTestClient(httpClient, url)
	ctx := context.Background()
	future := time.Now().Add(time.Hour)

	calls := map[string]func() error{
		"CreateAuthorizationCode": func() error {
			_, err := client.CreateAuthorizationCode(ctx, connect.NewRequest(&identityv1.CreateAuthorizationCodeRequest{
				ClientId: "c", ExpiresAt: oauthAPITimestamp(future),
			}))
			return err
		},
		"ConsumeAuthorizationCode": func() error {
			_, err := client.ConsumeAuthorizationCode(ctx, connect.NewRequest(&identityv1.ConsumeAuthorizationCodeRequest{
				Code: "code", ClientId: "c",
			}))
			return err
		},
		"IssueAccessToken": func() error {
			_, err := client.IssueAccessToken(ctx, connect.NewRequest(&identityv1.IssueAccessTokenRequest{
				ClientId: "c", ExpiresAt: oauthAPITimestamp(future),
			}))
			return err
		},
		"ValidateAccessToken": func() error {
			_, err := client.ValidateAccessToken(ctx, connect.NewRequest(&identityv1.ValidateAccessTokenRequest{
				Token: "token", ClientId: "c",
			}))
			return err
		},
		"RevokeAccessToken": func() error {
			_, err := client.RevokeAccessToken(ctx, connect.NewRequest(&identityv1.RevokeAccessTokenRequest{
				Token: "token", ClientId: "c",
			}))
			return err
		},
		"IssueRefreshToken": func() error {
			_, err := client.IssueRefreshToken(ctx, connect.NewRequest(&identityv1.IssueRefreshTokenRequest{
				ClientId: "c", ExpiresAt: oauthAPITimestamp(future),
			}))
			return err
		},
		"ValidateRefreshToken": func() error {
			_, err := client.ValidateRefreshToken(ctx, connect.NewRequest(&identityv1.ValidateRefreshTokenRequest{
				Token: "token", ClientId: "c",
			}))
			return err
		},
		"RotateRefreshToken": func() error {
			_, err := client.RotateRefreshToken(ctx, connect.NewRequest(&identityv1.RotateRefreshTokenRequest{
				Token: "token", ClientId: "c",
			}))
			return err
		},
		"RevokeRefreshToken": func() error {
			_, err := client.RevokeRefreshToken(ctx, connect.NewRequest(&identityv1.RevokeRefreshTokenRequest{
				Token: "token", ClientId: "c",
			}))
			return err
		},
		"UpsertGrant": func() error {
			_, err := client.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{
				ClientId: "c", ExpiresAt: oauthAPITimestamp(future),
			}))
			return err
		},
		"GetGrant": func() error {
			_, err := client.GetGrant(ctx, connect.NewRequest(&identityv1.GetGrantRequest{Id: "g"}))
			return err
		},
		"ListGrants": func() error {
			_, err := client.ListGrants(ctx, connect.NewRequest(&identityv1.ListGrantsRequest{}))
			return err
		},
		"RevokeGrant": func() error {
			_, err := client.RevokeGrant(ctx, connect.NewRequest(&identityv1.RevokeGrantRequest{Id: "g"}))
			return err
		},
		"GrantConsent": func() error {
			_, err := client.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{
				ClientId: "c", Scopes: []string{"openid"},
			}))
			return err
		},
		"GetConsent": func() error {
			_, err := client.GetConsent(ctx, connect.NewRequest(&identityv1.GetConsentRequest{ClientId: "c"}))
			return err
		},
		"ListConsents": func() error {
			_, err := client.ListConsents(ctx, connect.NewRequest(&identityv1.ListConsentsRequest{}))
			return err
		},
		"RevokeConsent": func() error {
			_, err := client.RevokeConsent(ctx, connect.NewRequest(&identityv1.RevokeConsentRequest{ClientId: "c"}))
			return err
		},
		"CreateInteraction": func() error {
			_, err := client.CreateInteraction(ctx, connect.NewRequest(&identityv1.CreateInteractionRequest{
				ExpiresAt: oauthAPITimestamp(future),
			}))
			return err
		},
		"GetInteraction": func() error {
			_, err := client.GetInteraction(ctx, connect.NewRequest(&identityv1.GetInteractionRequest{InteractionId: "i"}))
			return err
		},
		"UpdateInteraction": func() error {
			_, err := client.UpdateInteraction(ctx, connect.NewRequest(&identityv1.UpdateInteractionRequest{
				InteractionId: "i", ExpiresAt: oauthAPITimestamp(future),
			}))
			return err
		},
		"DeleteInteraction": func() error {
			_, err := client.DeleteInteraction(ctx, connect.NewRequest(&identityv1.DeleteInteractionRequest{InteractionId: "i"}))
			return err
		},
		"CreateOauthSession": func() error {
			_, err := client.CreateOauthSession(ctx, connect.NewRequest(&identityv1.CreateOauthSessionRequest{
				ExpiresAt: oauthAPITimestamp(future),
			}))
			return err
		},
		"GetOauthSession": func() error {
			_, err := client.GetOauthSession(ctx, connect.NewRequest(&identityv1.GetOauthSessionRequest{SessionId: "s"}))
			return err
		},
		"UpdateOauthSession": func() error {
			_, err := client.UpdateOauthSession(ctx, connect.NewRequest(&identityv1.UpdateOauthSessionRequest{
				SessionId: "s", ExpiresAt: oauthAPITimestamp(future),
			}))
			return err
		},
		"ListOauthSessions": func() error {
			_, err := client.ListOauthSessions(ctx, connect.NewRequest(&identityv1.ListOauthSessionsRequest{}))
			return err
		},
		"DeleteOauthSession": func() error {
			_, err := client.DeleteOauthSession(ctx, connect.NewRequest(&identityv1.DeleteOauthSessionRequest{SessionId: "s"}))
			return err
		},
		"CreateDeviceCode": func() error {
			_, err := client.CreateDeviceCode(ctx, connect.NewRequest(&identityv1.CreateDeviceCodeRequest{
				ClientId: "c", ExpiresAt: oauthAPITimestamp(future),
			}))
			return err
		},
		"PollDeviceCode": func() error {
			_, err := client.PollDeviceCode(ctx, connect.NewRequest(&identityv1.PollDeviceCodeRequest{
				DeviceCode: "dc", ClientId: "c",
			}))
			return err
		},
		"ApproveDeviceCode": func() error {
			_, err := client.ApproveDeviceCode(ctx, connect.NewRequest(&identityv1.ApproveDeviceCodeRequest{
				UserCode: "ABCD-EFGH",
			}))
			return err
		},
		"DenyDeviceCode": func() error {
			_, err := client.DenyDeviceCode(ctx, connect.NewRequest(&identityv1.DenyDeviceCodeRequest{
				UserCode: "ABCD-EFGH",
			}))
			return err
		},
		"ConsumeDeviceCode": func() error {
			_, err := client.ConsumeDeviceCode(ctx, connect.NewRequest(&identityv1.ConsumeDeviceCodeRequest{
				DeviceCode: "dc", ClientId: "c",
			}))
			return err
		},
		"CleanupExpiredOAuthArtifacts": func() error {
			_, err := client.CleanupExpiredOAuthArtifacts(ctx, connect.NewRequest(
				&identityv1.CleanupExpiredOAuthArtifactsRequest{}))
			return err
		},
	}
	if len(calls) != 32 {
		t.Fatalf("expected 32 RPCs, got %d", len(calls))
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			err := call()
			if err == nil {
				t.Fatalf("%s without actor succeeded", name)
			}
			got := requireCode(t, err, connect.CodeUnauthenticated)
			if got.Message() != "authentication required" {
				t.Fatalf("%s message = %q", name, got.Message())
			}
		})
	}
}

func TestOauthServerHandlerInvalidArgumentsAndSanitizedInternalErrors(t *testing.T) {
	clockTime := time.Date(2026, 12, 21, 19, 0, 0, 0, time.UTC)
	clock := func() time.Time { return clockTime }
	svc := app.NewOAuthServerService(nil, app.WithOAuthServerClock(clock))
	url, httpClient := startDataTestServer(t, testActor(t, "oauth_offline_user", ""), func(mux *http.ServeMux) {
		api.NewOauthServerHandlerWithService(svc).Mount(mux)
	})
	client := newOAuthServerTestClient(httpClient, url)
	ctx := context.Background()
	future := oauthAPITimestamp(clockTime.Add(time.Hour))

	invalidCalls := map[string]func() error{
		"CreateAuthorizationCode missing expiry": func() error {
			_, err := client.CreateAuthorizationCode(ctx, connect.NewRequest(&identityv1.CreateAuthorizationCodeRequest{
				ClientId: "c",
			}))
			return err
		},
		"CreateAuthorizationCode blank client": func() error {
			_, err := client.CreateAuthorizationCode(ctx, connect.NewRequest(&identityv1.CreateAuthorizationCodeRequest{
				ClientId: " ", ExpiresAt: future,
			}))
			return err
		},
		"ConsumeAuthorizationCode blank code": func() error {
			_, err := client.ConsumeAuthorizationCode(ctx, connect.NewRequest(&identityv1.ConsumeAuthorizationCodeRequest{
				Code: "", ClientId: "c",
			}))
			return err
		},
		"IssueAccessToken missing expiry": func() error {
			_, err := client.IssueAccessToken(ctx, connect.NewRequest(&identityv1.IssueAccessTokenRequest{ClientId: "c"}))
			return err
		},
		"ValidateAccessToken blank token": func() error {
			_, err := client.ValidateAccessToken(ctx, connect.NewRequest(&identityv1.ValidateAccessTokenRequest{
				Token: "", ClientId: "c",
			}))
			return err
		},
		"RevokeAccessToken blank client": func() error {
			_, err := client.RevokeAccessToken(ctx, connect.NewRequest(&identityv1.RevokeAccessTokenRequest{
				Token: "token", ClientId: "",
			}))
			return err
		},
		"IssueRefreshToken missing expiry": func() error {
			_, err := client.IssueRefreshToken(ctx, connect.NewRequest(&identityv1.IssueRefreshTokenRequest{ClientId: "c"}))
			return err
		},
		"ValidateRefreshToken blank token": func() error {
			_, err := client.ValidateRefreshToken(ctx, connect.NewRequest(&identityv1.ValidateRefreshTokenRequest{
				Token: "", ClientId: "c",
			}))
			return err
		},
		"RotateRefreshToken blank token": func() error {
			_, err := client.RotateRefreshToken(ctx, connect.NewRequest(&identityv1.RotateRefreshTokenRequest{
				Token: "", ClientId: "c", ExpiresAt: future,
			}))
			return err
		},
		"RevokeRefreshToken blank token": func() error {
			_, err := client.RevokeRefreshToken(ctx, connect.NewRequest(&identityv1.RevokeRefreshTokenRequest{
				Token: "", ClientId: "c",
			}))
			return err
		},
		"UpsertGrant missing expiry": func() error {
			_, err := client.UpsertGrant(ctx, connect.NewRequest(&identityv1.UpsertGrantRequest{ClientId: "c"}))
			return err
		},
		"GetGrant blank id": func() error {
			_, err := client.GetGrant(ctx, connect.NewRequest(&identityv1.GetGrantRequest{Id: " "}))
			return err
		},
		"RevokeGrant blank id": func() error {
			_, err := client.RevokeGrant(ctx, connect.NewRequest(&identityv1.RevokeGrantRequest{Id: ""}))
			return err
		},
		"GrantConsent empty scopes": func() error {
			_, err := client.GrantConsent(ctx, connect.NewRequest(&identityv1.GrantConsentRequest{ClientId: "c"}))
			return err
		},
		"GetConsent blank client": func() error {
			_, err := client.GetConsent(ctx, connect.NewRequest(&identityv1.GetConsentRequest{ClientId: ""}))
			return err
		},
		"RevokeConsent blank client": func() error {
			_, err := client.RevokeConsent(ctx, connect.NewRequest(&identityv1.RevokeConsentRequest{ClientId: ""}))
			return err
		},
		"CreateInteraction missing expiry": func() error {
			_, err := client.CreateInteraction(ctx, connect.NewRequest(&identityv1.CreateInteractionRequest{}))
			return err
		},
		"GetInteraction blank id": func() error {
			_, err := client.GetInteraction(ctx, connect.NewRequest(&identityv1.GetInteractionRequest{InteractionId: ""}))
			return err
		},
		"UpdateInteraction missing expiry": func() error {
			_, err := client.UpdateInteraction(ctx, connect.NewRequest(&identityv1.UpdateInteractionRequest{InteractionId: "i"}))
			return err
		},
		"DeleteInteraction blank id": func() error {
			_, err := client.DeleteInteraction(ctx, connect.NewRequest(&identityv1.DeleteInteractionRequest{InteractionId: ""}))
			return err
		},
		"CreateOauthSession missing expiry": func() error {
			_, err := client.CreateOauthSession(ctx, connect.NewRequest(&identityv1.CreateOauthSessionRequest{}))
			return err
		},
		"GetOauthSession blank id": func() error {
			_, err := client.GetOauthSession(ctx, connect.NewRequest(&identityv1.GetOauthSessionRequest{SessionId: ""}))
			return err
		},
		"UpdateOauthSession missing expiry": func() error {
			_, err := client.UpdateOauthSession(ctx, connect.NewRequest(&identityv1.UpdateOauthSessionRequest{SessionId: "s"}))
			return err
		},
		"DeleteOauthSession blank id": func() error {
			_, err := client.DeleteOauthSession(ctx, connect.NewRequest(&identityv1.DeleteOauthSessionRequest{SessionId: ""}))
			return err
		},
		"CreateDeviceCode missing expiry": func() error {
			_, err := client.CreateDeviceCode(ctx, connect.NewRequest(&identityv1.CreateDeviceCodeRequest{ClientId: "c"}))
			return err
		},
		"PollDeviceCode blank device code": func() error {
			_, err := client.PollDeviceCode(ctx, connect.NewRequest(&identityv1.PollDeviceCodeRequest{
				DeviceCode: "", ClientId: "c",
			}))
			return err
		},
		"ApproveDeviceCode blank user code": func() error {
			_, err := client.ApproveDeviceCode(ctx, connect.NewRequest(&identityv1.ApproveDeviceCodeRequest{UserCode: ""}))
			return err
		},
		"DenyDeviceCode blank user code": func() error {
			_, err := client.DenyDeviceCode(ctx, connect.NewRequest(&identityv1.DenyDeviceCodeRequest{UserCode: ""}))
			return err
		},
		"ConsumeDeviceCode blank code": func() error {
			_, err := client.ConsumeDeviceCode(ctx, connect.NewRequest(&identityv1.ConsumeDeviceCodeRequest{
				DeviceCode: "", ClientId: "c",
			}))
			return err
		},
	}
	for name, call := range invalidCalls {
		t.Run(name, func(t *testing.T) {
			err := call()
			if err == nil {
				t.Fatalf("%s accepted", name)
			}
			got := requireCode(t, err, connect.CodeInvalidArgument)
			if got.Message() == "" {
				t.Fatalf("%s returned empty invalid argument message", name)
			}
		})
	}

	// Valid input with a nil DB returns a fixed internal message.
	internalCalls := map[string]func() error{
		"CreateAuthorizationCode": func() error {
			_, err := client.CreateAuthorizationCode(ctx, connect.NewRequest(&identityv1.CreateAuthorizationCodeRequest{
				ClientId: "c", ExpiresAt: future,
			}))
			return err
		},
		"ListGrants": func() error {
			_, err := client.ListGrants(ctx, connect.NewRequest(&identityv1.ListGrantsRequest{}))
			return err
		},
		"ListConsents": func() error {
			_, err := client.ListConsents(ctx, connect.NewRequest(&identityv1.ListConsentsRequest{}))
			return err
		},
		"CreateInteraction": func() error {
			_, err := client.CreateInteraction(ctx, connect.NewRequest(&identityv1.CreateInteractionRequest{ExpiresAt: future}))
			return err
		},
		"CreateOauthSession": func() error {
			_, err := client.CreateOauthSession(ctx, connect.NewRequest(&identityv1.CreateOauthSessionRequest{ExpiresAt: future}))
			return err
		},
		"CreateDeviceCode": func() error {
			_, err := client.CreateDeviceCode(ctx, connect.NewRequest(&identityv1.CreateDeviceCodeRequest{
				ClientId: "c", ExpiresAt: future,
			}))
			return err
		},
		"CleanupExpiredOAuthArtifacts": func() error {
			_, err := client.CleanupExpiredOAuthArtifacts(ctx, connect.NewRequest(
				&identityv1.CleanupExpiredOAuthArtifactsRequest{}))
			return err
		},
	}
	for name, call := range internalCalls {
		t.Run("internal "+name, func(t *testing.T) {
			err := call()
			if err == nil {
				t.Fatalf("%s with nil DB succeeded", name)
			}
			got := requireCode(t, err, connect.CodeInternal)
			if got.Message() != "internal error" || strings.Contains(got.Message(), "sql") {
				t.Fatalf("%s message = %q", name, got.Message())
			}
		})
	}

	// Nil service returns the same fixed internal error.
	nilURL, nilHTTP := startDataTestServer(t, testActor(t, "oauth_offline_user", ""), func(mux *http.ServeMux) {
		api.NewOauthServerHandlerWithService(nil).Mount(mux)
	})
	nilClient := newOAuthServerTestClient(nilHTTP, nilURL)
	if _, err := nilClient.ListConsents(ctx, connect.NewRequest(&identityv1.ListConsentsRequest{})); err == nil {
		t.Fatal("nil service succeeded")
	} else if got := requireCode(t, err, connect.CodeInternal); got.Message() != "internal error" {
		t.Fatalf("nil service message = %q", got.Message())
	}
}

func newOAuthServerTestClient(
	httpClient *http.Client,
	url string,
) interface {
	CreateAuthorizationCode(context.Context, *connect.Request[identityv1.CreateAuthorizationCodeRequest]) (*connect.Response[identityv1.CreateAuthorizationCodeResponse], error)
	ConsumeAuthorizationCode(context.Context, *connect.Request[identityv1.ConsumeAuthorizationCodeRequest]) (*connect.Response[identityv1.ConsumeAuthorizationCodeResponse], error)
	IssueAccessToken(context.Context, *connect.Request[identityv1.IssueAccessTokenRequest]) (*connect.Response[identityv1.IssueAccessTokenResponse], error)
	ValidateAccessToken(context.Context, *connect.Request[identityv1.ValidateAccessTokenRequest]) (*connect.Response[identityv1.ValidateAccessTokenResponse], error)
	RevokeAccessToken(context.Context, *connect.Request[identityv1.RevokeAccessTokenRequest]) (*connect.Response[identityv1.RevokeAccessTokenResponse], error)
	IssueRefreshToken(context.Context, *connect.Request[identityv1.IssueRefreshTokenRequest]) (*connect.Response[identityv1.IssueRefreshTokenResponse], error)
	ValidateRefreshToken(context.Context, *connect.Request[identityv1.ValidateRefreshTokenRequest]) (*connect.Response[identityv1.ValidateRefreshTokenResponse], error)
	RotateRefreshToken(context.Context, *connect.Request[identityv1.RotateRefreshTokenRequest]) (*connect.Response[identityv1.RotateRefreshTokenResponse], error)
	RevokeRefreshToken(context.Context, *connect.Request[identityv1.RevokeRefreshTokenRequest]) (*connect.Response[identityv1.RevokeRefreshTokenResponse], error)
	UpsertGrant(context.Context, *connect.Request[identityv1.UpsertGrantRequest]) (*connect.Response[identityv1.UpsertGrantResponse], error)
	GetGrant(context.Context, *connect.Request[identityv1.GetGrantRequest]) (*connect.Response[identityv1.GetGrantResponse], error)
	ListGrants(context.Context, *connect.Request[identityv1.ListGrantsRequest]) (*connect.Response[identityv1.ListGrantsResponse], error)
	RevokeGrant(context.Context, *connect.Request[identityv1.RevokeGrantRequest]) (*connect.Response[identityv1.RevokeGrantResponse], error)
	GrantConsent(context.Context, *connect.Request[identityv1.GrantConsentRequest]) (*connect.Response[identityv1.GrantConsentResponse], error)
	GetConsent(context.Context, *connect.Request[identityv1.GetConsentRequest]) (*connect.Response[identityv1.GetConsentResponse], error)
	ListConsents(context.Context, *connect.Request[identityv1.ListConsentsRequest]) (*connect.Response[identityv1.ListConsentsResponse], error)
	RevokeConsent(context.Context, *connect.Request[identityv1.RevokeConsentRequest]) (*connect.Response[identityv1.RevokeConsentResponse], error)
	CreateInteraction(context.Context, *connect.Request[identityv1.CreateInteractionRequest]) (*connect.Response[identityv1.CreateInteractionResponse], error)
	GetInteraction(context.Context, *connect.Request[identityv1.GetInteractionRequest]) (*connect.Response[identityv1.GetInteractionResponse], error)
	UpdateInteraction(context.Context, *connect.Request[identityv1.UpdateInteractionRequest]) (*connect.Response[identityv1.UpdateInteractionResponse], error)
	DeleteInteraction(context.Context, *connect.Request[identityv1.DeleteInteractionRequest]) (*connect.Response[identityv1.DeleteInteractionResponse], error)
	CreateOauthSession(context.Context, *connect.Request[identityv1.CreateOauthSessionRequest]) (*connect.Response[identityv1.CreateOauthSessionResponse], error)
	GetOauthSession(context.Context, *connect.Request[identityv1.GetOauthSessionRequest]) (*connect.Response[identityv1.GetOauthSessionResponse], error)
	UpdateOauthSession(context.Context, *connect.Request[identityv1.UpdateOauthSessionRequest]) (*connect.Response[identityv1.UpdateOauthSessionResponse], error)
	ListOauthSessions(context.Context, *connect.Request[identityv1.ListOauthSessionsRequest]) (*connect.Response[identityv1.ListOauthSessionsResponse], error)
	DeleteOauthSession(context.Context, *connect.Request[identityv1.DeleteOauthSessionRequest]) (*connect.Response[identityv1.DeleteOauthSessionResponse], error)
	CreateDeviceCode(context.Context, *connect.Request[identityv1.CreateDeviceCodeRequest]) (*connect.Response[identityv1.CreateDeviceCodeResponse], error)
	PollDeviceCode(context.Context, *connect.Request[identityv1.PollDeviceCodeRequest]) (*connect.Response[identityv1.PollDeviceCodeResponse], error)
	ApproveDeviceCode(context.Context, *connect.Request[identityv1.ApproveDeviceCodeRequest]) (*connect.Response[identityv1.ApproveDeviceCodeResponse], error)
	DenyDeviceCode(context.Context, *connect.Request[identityv1.DenyDeviceCodeRequest]) (*connect.Response[identityv1.DenyDeviceCodeResponse], error)
	ConsumeDeviceCode(context.Context, *connect.Request[identityv1.ConsumeDeviceCodeRequest]) (*connect.Response[identityv1.ConsumeDeviceCodeResponse], error)
	CleanupExpiredOAuthArtifacts(context.Context, *connect.Request[identityv1.CleanupExpiredOAuthArtifactsRequest]) (*connect.Response[identityv1.CleanupExpiredOAuthArtifactsResponse], error)
} {
	return identityv1connect.NewOauthServerServiceClient(httpClient, url)
}
