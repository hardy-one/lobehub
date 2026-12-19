package server_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	edgeserver "github.com/hardy-one/lobehub-native/internal/edge/server"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestSuccessPathIdentityAndModelReceiveAuthenticatedActorAndParams(t *testing.T) {
	identitySvc := &fakeIdentityService{getOut: defaultGeneralAccess()}
	modelSvc := &fakeModelService{}
	auth := &fakeAuthenticator{
		handle: func(_ context.Context, transport authn.Transport, req authn.Request, edge authn.EdgeInfo) (*authn.AuthOutcome, error) {
			if transport != authn.TransportTRPC {
				t.Fatalf("transport = %q, want trpc", transport)
			}
			return testOutcome(t, "authn_user", "authn_ws"), nil
		},
	}
	opts := baseOptions(auth)
	opts.IdentityService = identitySvc
	opts.ModelService = modelSvc
	_, ts := newTestServer(t, opts)

	spoofHeaders := withHeaders(map[string]string{
		"X-User-Id":             "forged_user",
		authn.HeaderWorkspaceID: "forged_ws",
	})

	identityRequest := generalAccessRequest()
	resp, err := newIdentityClient(ts, spoofHeaders).GetGeneralAccess(
		testContext(t),
		connect.NewRequest(identityRequest),
	)
	if err != nil {
		t.Fatalf("GetGeneralAccess: %v", err)
	}
	if resp.Msg.GetAccessLevel() != identityv1.ResourceAccessLevel_RESOURCE_ACCESS_LEVEL_EDIT ||
		!resp.Msg.GetCanManage() ||
		resp.Msg.GetCreatorId() != "owner_1" ||
		resp.Msg.GetVisibility() != identityv1.ResourceVisibility_RESOURCE_VISIBILITY_PRIVATE {
		t.Fatalf("GetGeneralAccess response = %+v", resp.Msg)
	}
	resolves := identitySvc.resolveSnapshot()
	if len(resolves) != 1 || resolves[0].userID != "authn_user" || resolves[0].workspaceID != "authn_ws" {
		t.Fatalf("ResolveActor calls = %+v", resolves)
	}
	gets := identitySvc.getSnapshot()
	if len(gets) != 1 {
		t.Fatalf("GetGeneralAccess calls = %d, want 1", len(gets))
	}
	if gets[0].actor.UserID != "authn_user" || gets[0].actor.WorkspaceID != "authn_ws" {
		t.Fatalf("operation actor = %+v", gets[0].actor)
	}
	if gets[0].resourceType != identity.ResourceDocument || gets[0].resourceID != "docs_1" {
		t.Fatalf("operation params = (%s, %s)", gets[0].resourceType, gets[0].resourceID)
	}

	feedbackRequest := &modelv1.RecordFeedbackRequest{
		TracingId: "00000000-0000-4000-8000-000000000001",
		Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
		Source:    "explicit_thumbs",
		Score:     float64Ptr(0.75),
		Data:      validFeedbackData(t),
	}
	feedbackResp, err := newModelClient(ts, spoofHeaders).RecordFeedback(
		testContext(t),
		connect.NewRequest(feedbackRequest),
	)
	if err != nil {
		t.Fatalf("RecordFeedback: %v", err)
	}
	if !feedbackResp.Msg.GetOk() {
		t.Fatal("RecordFeedback ok = false, want true")
	}
	calls := modelSvc.snapshot()
	if len(calls) != 1 {
		t.Fatalf("RecordFeedback calls = %d, want 1", len(calls))
	}
	call := calls[0]
	if call.userID != "authn_user" || call.workspaceID != "authn_ws" {
		t.Fatalf("model actor = (%q, %q)", call.userID, call.workspaceID)
	}
	if call.tracingID != feedbackRequest.GetTracingId() ||
		call.params.Signal != tracing.FeedbackSignalPositive ||
		call.params.Source != "explicit_thumbs" ||
		call.params.Score == nil || *call.params.Score != "0.75" {
		t.Fatalf("model params = %+v", call.params)
	}
	if call.params.Data == nil ||
		call.params.Data["accepted_text"] != "hello" ||
		call.params.Data["count"] != float64(2) {
		t.Fatalf("model data = %#v", call.params.Data)
	}
}

func TestUnauthenticatedOutcomeNeverInjectsActor(t *testing.T) {
	anonymousPrincipal, err := kernel.NewAnonymousPrincipal()
	if err != nil {
		t.Fatalf("NewAnonymousPrincipal: %v", err)
	}
	anonymousActor, err := kernel.NewActorContext(anonymousPrincipal)
	if err != nil {
		t.Fatalf("NewActorContext anonymous: %v", err)
	}

	cases := []struct {
		name    string
		outcome *authn.AuthOutcome
	}{
		{
			name: "authenticator failure outcome",
			outcome: &authn.AuthOutcome{
				PrincipalType: kernel.PrincipalAnonymous,
				AuthFailure:   "no_token",
			},
		},
		{
			name:    "nil outcome",
			outcome: nil,
		},
		{
			name:    "empty outcome",
			outcome: &authn.AuthOutcome{},
		},
		{
			name: "anonymous actor is still rejected by handlers",
			outcome: &authn.AuthOutcome{
				Actor:         anonymousActor,
				PrincipalType: kernel.PrincipalAnonymous,
				Method:        "anonymous",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			identitySvc := &fakeIdentityService{getOut: defaultGeneralAccess()}
			modelSvc := &fakeModelService{}
			opts := edgeserver.Options{
				IdentityService: identitySvc,
				ModelService:    modelSvc,
				Authenticator:   fixedAuthenticator{outcome: tc.outcome},
			}
			_, ts := newTestServer(t, opts)

			_, identityErr := newIdentityClient(ts).GetGeneralAccess(
				testContext(t),
				connect.NewRequest(generalAccessRequest()),
			)
			identityConnectErr := requireCode(t, identityErr, connect.CodeUnauthenticated)
			if identityConnectErr.Message() != "authentication required" {
				t.Fatalf("identity message = %q", identityConnectErr.Message())
			}

			_, modelErr := newModelClient(ts).RecordFeedback(
				testContext(t),
				connect.NewRequest(validFeedbackRequest()),
			)
			modelConnectErr := requireCode(t, modelErr, connect.CodeUnauthenticated)
			if modelConnectErr.Message() != "authentication required" {
				t.Fatalf("model message = %q", modelConnectErr.Message())
			}

			if calls := identitySvc.resolveSnapshot(); len(calls) != 0 {
				t.Fatalf("identity service called %d times without actor", len(calls))
			}
			if calls := identitySvc.getSnapshot(); len(calls) != 0 {
				t.Fatalf("identity operation called %d times without actor", len(calls))
			}
			if calls := modelSvc.snapshot(); len(calls) != 0 {
				t.Fatalf("model service called %d times without actor", len(calls))
			}
		})
	}
}

type fakeTracingRepository struct {
	updated bool
	err     error
}

func (f *fakeTracingRepository) InsertTracing(context.Context, tracing.Record) (tracing.InsertedTracing, error) {
	return tracing.InsertedTracing{}, nil
}

func (f *fakeTracingRepository) UpdateTracingStorage(context.Context, string, tracing.StorageUpdate) (int64, error) {
	return 0, nil
}

func (f *fakeTracingRepository) UpdateTracingFeedback(context.Context, tracing.Scope, string, tracing.FeedbackUpdate) (bool, error) {
	return f.updated, f.err
}

func (f *fakeTracingRepository) FindTracingByID(context.Context, tracing.Scope, string) (*tracing.Record, error) {
	return nil, nil
}

func (f *fakeTracingRepository) ListRecentTracing(context.Context, tracing.Scope, int) ([]tracing.Record, error) {
	return nil, nil
}

func TestServiceErrorMappingsStayUnchanged(t *testing.T) {
	successAuth := &fakeAuthenticator{
		handle: func(context.Context, authn.Transport, authn.Request, authn.EdgeInfo) (*authn.AuthOutcome, error) {
			return testOutcome(t, "user_1", "ws_1"), nil
		},
	}

	t.Run("identity handler invalid argument", func(t *testing.T) {
		identitySvc := &fakeIdentityService{getOut: defaultGeneralAccess()}
		opts := baseOptions(successAuth)
		opts.IdentityService = identitySvc
		_, ts := newTestServer(t, opts)

		request := generalAccessRequest()
		request.ResourceId = ""
		_, err := newIdentityClient(ts).GetGeneralAccess(
			testContext(t),
			connect.NewRequest(request),
		)
		connectErr := requireCode(t, err, connect.CodeInvalidArgument)
		if connectErr.Message() != "resourceId is required" {
			t.Fatalf("message = %q", connectErr.Message())
		}
		if len(identitySvc.getSnapshot()) != 0 {
			t.Fatal("operation must not run for invalid handler input")
		}
	})

	t.Run("identity internal error sanitized", func(t *testing.T) {
		identitySvc := &fakeIdentityService{
			resolveErr: errors.New("SELECT secret_column FROM private_table: connection refused"),
		}
		opts := baseOptions(successAuth)
		opts.IdentityService = identitySvc
		_, ts := newTestServer(t, opts)

		_, err := newIdentityClient(ts).GetGeneralAccess(
			testContext(t),
			connect.NewRequest(generalAccessRequest()),
		)
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q, want internal error", connectErr.Message())
		}
		if strings.Contains(connectErr.Error(), "SELECT") ||
			strings.Contains(connectErr.Error(), "private_table") ||
			strings.Contains(connectErr.Error(), "secret_column") {
			t.Fatalf("internal error leaked cause: %q", connectErr.Error())
		}
		if len(connectErr.Details()) != 0 {
			t.Fatalf("internal error details = %+v, want none", connectErr.Details())
		}
	})

	t.Run("model service not found", func(t *testing.T) {
		modelSvc := &fakeModelService{
			err: &tracing.Error{
				Kind:    tracing.ErrorKindNotFound,
				Message: "tracing row not found",
			},
		}
		opts := baseOptions(successAuth)
		opts.ModelService = modelSvc
		_, ts := newTestServer(t, opts)

		_, err := newModelClient(ts).RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		)
		connectErr := requireCode(t, err, connect.CodeNotFound)
		if connectErr.Message() != "tracing row not found" {
			t.Fatalf("message = %q, want tracing row not found", connectErr.Message())
		}
	})

	t.Run("real tracing service not found maps unchanged", func(t *testing.T) {
		svc, err := tracing.NewService(&fakeTracingRepository{updated: false}, nil, nil)
		if err != nil {
			t.Fatalf("tracing.NewService: %v", err)
		}
		opts := baseOptions(successAuth)
		opts.ModelService = svc
		_, ts := newTestServer(t, opts)

		_, err = newModelClient(ts).RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		)
		connectErr := requireCode(t, err, connect.CodeNotFound)
		if connectErr.Message() != "tracing row not found" {
			t.Fatalf("message = %q, want tracing row not found", connectErr.Message())
		}
	})

	t.Run("model handler invalid argument", func(t *testing.T) {
		modelSvc := &fakeModelService{}
		opts := baseOptions(successAuth)
		opts.ModelService = modelSvc
		_, ts := newTestServer(t, opts)

		request := validFeedbackRequest()
		request.TracingId = "not-a-uuid"
		_, err := newModelClient(ts).RecordFeedback(
			testContext(t),
			connect.NewRequest(request),
		)
		connectErr := requireCode(t, err, connect.CodeInvalidArgument)
		if connectErr.Message() != "tracingId must be a valid UUID" {
			t.Fatalf("message = %q", connectErr.Message())
		}
		if len(modelSvc.snapshot()) != 0 {
			t.Fatal("service must not run for invalid handler input")
		}
	})

	t.Run("model db failure sanitized", func(t *testing.T) {
		modelSvc := &fakeModelService{
			err: &tracing.Error{
				Kind:    tracing.ErrorKindDBFailure,
				Message: "tracing storage unavailable",
			},
		}
		opts := baseOptions(successAuth)
		opts.ModelService = modelSvc
		_, ts := newTestServer(t, opts)

		_, err := newModelClient(ts).RecordFeedback(
			testContext(t),
			connect.NewRequest(validFeedbackRequest()),
		)
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q, want internal error", connectErr.Message())
		}
		if strings.Contains(connectErr.Error(), "tracing storage unavailable") {
			t.Fatalf("db failure leaked detail: %q", connectErr.Error())
		}
		if len(connectErr.Details()) != 0 {
			t.Fatalf("db failure details = %+v, want none", connectErr.Details())
		}
	})
}
