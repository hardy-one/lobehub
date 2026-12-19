package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func validAuthRPCCalls(ctx context.Context, client identityv1connect.AuthServiceClient) map[string]func() error {
	expires := timestamppb.New(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))
	limit := int32(10)
	validName := "alice"
	validEmail := "alice@example.com"
	validExpires := timestamppb.New(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))
	return map[string]func() error{
		"GetUserProfile": func() error {
			_, err := client.GetUserProfile(ctx, connect.NewRequest(&identityv1.GetUserProfileRequest{}))
			return err
		},
		"EnsureUserProfile": func() error {
			_, err := client.EnsureUserProfile(ctx, connect.NewRequest(&identityv1.EnsureUserProfileRequest{}))
			return err
		},
		"CreateUserProfile": func() error {
			_, err := client.CreateUserProfile(ctx, connect.NewRequest(&identityv1.CreateUserProfileRequest{
				Username: &validName, Email: &validEmail,
			}))
			return err
		},
		"UpdateUserProfile": func() error {
			_, err := client.UpdateUserProfile(ctx, connect.NewRequest(&identityv1.UpdateUserProfileRequest{
				Value: &identityv1.UpdateUserProfileValue{
					FullName: &identityv1.AuthStringPatch{Value: &validName},
				},
			}))
			return err
		},
		"DeleteUserProfile": func() error {
			_, err := client.DeleteUserProfile(ctx, connect.NewRequest(&identityv1.DeleteUserProfileRequest{}))
			return err
		},
		"ListUserAccounts": func() error {
			_, err := client.ListUserAccounts(ctx, connect.NewRequest(&identityv1.ListUserAccountsRequest{}))
			return err
		},
		"GetUserAccount": func() error {
			_, err := client.GetUserAccount(ctx, connect.NewRequest(&identityv1.GetUserAccountRequest{Id: "acct_1"}))
			return err
		},
		"CreateUserAccount": func() error {
			_, err := client.CreateUserAccount(ctx, connect.NewRequest(&identityv1.CreateUserAccountRequest{
				AccountId: "provider-account", ProviderId: "github",
			}))
			return err
		},
		"UpdateUserAccount": func() error {
			_, err := client.UpdateUserAccount(ctx, connect.NewRequest(&identityv1.UpdateUserAccountRequest{
				Id: "acct_1", Value: &identityv1.UpdateUserAccountValue{
					Scope: &identityv1.AuthStringPatch{Value: &validName},
				},
			}))
			return err
		},
		"DeleteUserAccount": func() error {
			_, err := client.DeleteUserAccount(ctx, connect.NewRequest(&identityv1.DeleteUserAccountRequest{Id: "acct_1"}))
			return err
		},
		"ListAuthSessions": func() error {
			_, err := client.ListAuthSessions(ctx, connect.NewRequest(&identityv1.ListAuthSessionsRequest{}))
			return err
		},
		"GetAuthSession": func() error {
			_, err := client.GetAuthSession(ctx, connect.NewRequest(&identityv1.GetAuthSessionRequest{Id: "sess_1"}))
			return err
		},
		"CreateAuthSession": func() error {
			_, err := client.CreateAuthSession(ctx, connect.NewRequest(&identityv1.CreateAuthSessionRequest{
				Token: "session-token", ExpiresAt: expires,
			}))
			return err
		},
		"UpdateAuthSession": func() error {
			_, err := client.UpdateAuthSession(ctx, connect.NewRequest(&identityv1.UpdateAuthSessionRequest{
				Id: "sess_1", Value: &identityv1.UpdateAuthSessionValue{
					ExpiresAt: expires,
				},
			}))
			return err
		},
		"RevokeAuthSession": func() error {
			_, err := client.RevokeAuthSession(ctx, connect.NewRequest(&identityv1.RevokeAuthSessionRequest{Id: "sess_1"}))
			return err
		},
		"RevokeAllAuthSessions": func() error {
			_, err := client.RevokeAllAuthSessions(ctx, connect.NewRequest(&identityv1.RevokeAllAuthSessionsRequest{}))
			return err
		},
		"PurgeExpiredAuthSessions": func() error {
			_, err := client.PurgeExpiredAuthSessions(ctx, connect.NewRequest(&identityv1.PurgeExpiredAuthSessionsRequest{}))
			return err
		},
		"ListUserVerifications": func() error {
			_, err := client.ListUserVerifications(ctx, connect.NewRequest(&identityv1.ListUserVerificationsRequest{}))
			return err
		},
		"GetUserVerification": func() error {
			_, err := client.GetUserVerification(ctx, connect.NewRequest(&identityv1.GetUserVerificationRequest{Id: "ver_1"}))
			return err
		},
		"CreateUserVerification": func() error {
			_, err := client.CreateUserVerification(ctx, connect.NewRequest(&identityv1.CreateUserVerificationRequest{
				Identifier: "reset-password:token", Value: "user_1", ExpiresAt: validExpires,
			}))
			return err
		},
		"UpdateUserVerification": func() error {
			_, err := client.UpdateUserVerification(ctx, connect.NewRequest(&identityv1.UpdateUserVerificationRequest{
				Id: "ver_1", Value: &identityv1.UpdateUserVerificationValue{
					ExpiresAt: validExpires,
				},
			}))
			return err
		},
		"DeleteUserVerification": func() error {
			_, err := client.DeleteUserVerification(ctx, connect.NewRequest(&identityv1.DeleteUserVerificationRequest{Id: "ver_1"}))
			return err
		},
		"ConsumeUserVerification": func() error {
			_, err := client.ConsumeUserVerification(ctx, connect.NewRequest(&identityv1.ConsumeUserVerificationRequest{
				Identifier: "reset-password:token",
			}))
			return err
		},
		"ListPasskeys": func() error {
			_, err := client.ListPasskeys(ctx, connect.NewRequest(&identityv1.ListPasskeysRequest{Limit: limit}))
			return err
		},
		"GetPasskey": func() error {
			_, err := client.GetPasskey(ctx, connect.NewRequest(&identityv1.GetPasskeyRequest{Id: "pk_1"}))
			return err
		},
		"CreatePasskey": func() error {
			_, err := client.CreatePasskey(ctx, connect.NewRequest(&identityv1.CreatePasskeyRequest{
				CredentialId: "cred-1", PublicKey: "public-key",
			}))
			return err
		},
		"UpdatePasskey": func() error {
			_, err := client.UpdatePasskey(ctx, connect.NewRequest(&identityv1.UpdatePasskeyRequest{
				Id: "pk_1", Value: &identityv1.UpdatePasskeyValue{
					Name: &identityv1.AuthStringPatch{Value: &validName},
				},
			}))
			return err
		},
		"DeletePasskey": func() error {
			_, err := client.DeletePasskey(ctx, connect.NewRequest(&identityv1.DeletePasskeyRequest{Id: "pk_1"}))
			return err
		},
		"GetTwoFactor": func() error {
			_, err := client.GetTwoFactor(ctx, connect.NewRequest(&identityv1.GetTwoFactorRequest{}))
			return err
		},
		"SetTwoFactor": func() error {
			_, err := client.SetTwoFactor(ctx, connect.NewRequest(&identityv1.SetTwoFactorRequest{
				Secret: "secret", BackupCodes: "backup-codes",
			}))
			return err
		},
		"DeleteTwoFactor": func() error {
			_, err := client.DeleteTwoFactor(ctx, connect.NewRequest(&identityv1.DeleteTwoFactorRequest{}))
			return err
		},
	}
}

func TestAuthHandlerUnauthenticatedAndAnonymous(t *testing.T) {
	ctx := authTestContext(t)

	t.Run("missing actor context", func(t *testing.T) {
		server := startAuthServer(t, app.NewAuthService(testDB), nil, time.Now)
		for name, call := range validAuthRPCCalls(ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})

	t.Run("anonymous actor", func(t *testing.T) {
		principal, err := kernel.NewAnonymousPrincipal()
		if err != nil {
			t.Fatalf("NewAnonymousPrincipal: %v", err)
		}
		anonymous, err := kernel.NewActorContext(principal)
		if err != nil {
			t.Fatalf("NewActorContext: %v", err)
		}
		server := startAuthServer(t, app.NewAuthService(testDB), anonymous, time.Now)
		for name, call := range validAuthRPCCalls(ctx, server.client) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})
}

func TestAuthHandlerNilDBReturnsGenericInternal(t *testing.T) {
	ctx := authTestContext(t)
	server := startAuthServer(t, app.NewAuthService(nil), testActor(t, "user_1", ""), time.Now)
	for name, call := range validAuthRPCCalls(ctx, server.client) {
		t.Run(name, func(t *testing.T) {
			requireGenericInternal(t, call())
		})
	}
}

func TestAuthHandlerInputValidation(t *testing.T) {
	ctx := authTestContext(t)
	server := startAuthServer(t, app.NewAuthService(nil), testActor(t, "user_1", ""), time.Now)
	client := server.client
	invalidTimestamp := &timestamppb.Timestamp{Seconds: 253402300800}
	validTimestamp := timestamppb.New(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))

	cases := map[string]func() error{
		"UpdateUserProfile missing value": func() error {
			_, err := client.UpdateUserProfile(ctx, connect.NewRequest(&identityv1.UpdateUserProfileRequest{}))
			return err
		},
		"UpdateUserProfile empty value": func() error {
			_, err := client.UpdateUserProfile(ctx, connect.NewRequest(&identityv1.UpdateUserProfileRequest{
				Value: &identityv1.UpdateUserProfileValue{},
			}))
			return err
		},
		"GetUserAccount missing id": func() error {
			_, err := client.GetUserAccount(ctx, connect.NewRequest(&identityv1.GetUserAccountRequest{}))
			return err
		},
		"CreateUserAccount missing accountId": func() error {
			_, err := client.CreateUserAccount(ctx, connect.NewRequest(&identityv1.CreateUserAccountRequest{ProviderId: "github"}))
			return err
		},
		"CreateUserAccount missing providerId": func() error {
			_, err := client.CreateUserAccount(ctx, connect.NewRequest(&identityv1.CreateUserAccountRequest{AccountId: "a"}))
			return err
		},
		"UpdateUserAccount missing id": func() error {
			_, err := client.UpdateUserAccount(ctx, connect.NewRequest(&identityv1.UpdateUserAccountRequest{
				Value: &identityv1.UpdateUserAccountValue{Scope: &identityv1.AuthStringPatch{Value: sptr("x")}},
			}))
			return err
		},
		"UpdateUserAccount missing value": func() error {
			_, err := client.UpdateUserAccount(ctx, connect.NewRequest(&identityv1.UpdateUserAccountRequest{Id: "a"}))
			return err
		},
		"UpdateUserAccount empty value": func() error {
			_, err := client.UpdateUserAccount(ctx, connect.NewRequest(&identityv1.UpdateUserAccountRequest{
				Id: "a", Value: &identityv1.UpdateUserAccountValue{},
			}))
			return err
		},
		"DeleteUserAccount missing id": func() error {
			_, err := client.DeleteUserAccount(ctx, connect.NewRequest(&identityv1.DeleteUserAccountRequest{}))
			return err
		},
		"CreateAuthSession missing token": func() error {
			_, err := client.CreateAuthSession(ctx, connect.NewRequest(&identityv1.CreateAuthSessionRequest{ExpiresAt: validTimestamp}))
			return err
		},
		"CreateAuthSession missing expiresAt": func() error {
			_, err := client.CreateAuthSession(ctx, connect.NewRequest(&identityv1.CreateAuthSessionRequest{Token: "token"}))
			return err
		},
		"CreateAuthSession invalid timestamp": func() error {
			_, err := client.CreateAuthSession(ctx, connect.NewRequest(&identityv1.CreateAuthSessionRequest{
				Token: "token", ExpiresAt: invalidTimestamp,
			}))
			return err
		},
		"UpdateAuthSession missing id": func() error {
			_, err := client.UpdateAuthSession(ctx, connect.NewRequest(&identityv1.UpdateAuthSessionRequest{
				Value: &identityv1.UpdateAuthSessionValue{ExpiresAt: validTimestamp},
			}))
			return err
		},
		"UpdateAuthSession missing value": func() error {
			_, err := client.UpdateAuthSession(ctx, connect.NewRequest(&identityv1.UpdateAuthSessionRequest{Id: "s"}))
			return err
		},
		"UpdateAuthSession empty value": func() error {
			_, err := client.UpdateAuthSession(ctx, connect.NewRequest(&identityv1.UpdateAuthSessionRequest{
				Id: "s", Value: &identityv1.UpdateAuthSessionValue{},
			}))
			return err
		},
		"UpdateAuthSession invalid timestamp": func() error {
			_, err := client.UpdateAuthSession(ctx, connect.NewRequest(&identityv1.UpdateAuthSessionRequest{
				Id: "s", Value: &identityv1.UpdateAuthSessionValue{ExpiresAt: invalidTimestamp},
			}))
			return err
		},
		"CreateUserVerification missing identifier": func() error {
			_, err := client.CreateUserVerification(ctx, connect.NewRequest(&identityv1.CreateUserVerificationRequest{
				Value: "user_1", ExpiresAt: validTimestamp,
			}))
			return err
		},
		"CreateUserVerification missing value": func() error {
			_, err := client.CreateUserVerification(ctx, connect.NewRequest(&identityv1.CreateUserVerificationRequest{
				Identifier: "id", ExpiresAt: validTimestamp,
			}))
			return err
		},
		"CreateUserVerification missing expiresAt": func() error {
			_, err := client.CreateUserVerification(ctx, connect.NewRequest(&identityv1.CreateUserVerificationRequest{
				Identifier: "id", Value: "user_1",
			}))
			return err
		},
		"UpdateUserVerification missing value": func() error {
			_, err := client.UpdateUserVerification(ctx, connect.NewRequest(&identityv1.UpdateUserVerificationRequest{Id: "v"}))
			return err
		},
		"UpdateUserVerification empty value": func() error {
			_, err := client.UpdateUserVerification(ctx, connect.NewRequest(&identityv1.UpdateUserVerificationRequest{
				Id: "v", Value: &identityv1.UpdateUserVerificationValue{},
			}))
			return err
		},
		"CreatePasskey missing credentialId": func() error {
			_, err := client.CreatePasskey(ctx, connect.NewRequest(&identityv1.CreatePasskeyRequest{PublicKey: "pk"}))
			return err
		},
		"CreatePasskey missing publicKey": func() error {
			_, err := client.CreatePasskey(ctx, connect.NewRequest(&identityv1.CreatePasskeyRequest{CredentialId: "cred"}))
			return err
		},
		"UpdatePasskey empty value": func() error {
			_, err := client.UpdatePasskey(ctx, connect.NewRequest(&identityv1.UpdatePasskeyRequest{
				Id: "pk", Value: &identityv1.UpdatePasskeyValue{},
			}))
			return err
		},
		"SetTwoFactor missing secret": func() error {
			_, err := client.SetTwoFactor(ctx, connect.NewRequest(&identityv1.SetTwoFactorRequest{BackupCodes: "codes"}))
			return err
		},
		"SetTwoFactor missing backupCodes": func() error {
			_, err := client.SetTwoFactor(ctx, connect.NewRequest(&identityv1.SetTwoFactorRequest{Secret: "secret"}))
			return err
		},
		"ListUserAccounts negative limit": func() error {
			_, err := client.ListUserAccounts(ctx, connect.NewRequest(&identityv1.ListUserAccountsRequest{Limit: -1}))
			return err
		},
		"ListUserAccounts excessive limit": func() error {
			_, err := client.ListUserAccounts(ctx, connect.NewRequest(&identityv1.ListUserAccountsRequest{Limit: 201}))
			return err
		},
		"ListAuthSessions negative offset": func() error {
			_, err := client.ListAuthSessions(ctx, connect.NewRequest(&identityv1.ListAuthSessionsRequest{Offset: -1}))
			return err
		},
		"ListUserVerifications negative offset": func() error {
			_, err := client.ListUserVerifications(ctx, connect.NewRequest(&identityv1.ListUserVerificationsRequest{Offset: -1}))
			return err
		},
		"ListPasskeys excessive limit": func() error {
			_, err := client.ListPasskeys(ctx, connect.NewRequest(&identityv1.ListPasskeysRequest{Limit: 201}))
			return err
		},
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			requireCode(t, call(), connect.CodeInvalidArgument)
		})
	}
}
