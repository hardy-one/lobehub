package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	integrationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration/integrationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/api"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
)

func validDeviceRPCCalls(
	ctx context.Context,
	client integrationv1connect.DeviceServiceClient,
	now time.Time,
) map[string]func() error {
	future := timestamppb.New(now.Add(time.Hour))
	return map[string]func() error{
		"RegisterDevice": func() error {
			_, err := client.RegisterDevice(ctx, connect.NewRequest(&integrationv1.RegisterDeviceRequest{
				DeviceId: "dev-1", IdentitySource: "machine-id",
			}))
			return err
		},
		"RegisterWorkspaceDevice": func() error {
			_, err := client.RegisterWorkspaceDevice(ctx, connect.NewRequest(&integrationv1.RegisterWorkspaceDeviceRequest{
				DeviceId: "dev-1", IdentitySource: "machine-id",
			}))
			return err
		},
		"ListDevices": func() error {
			_, err := client.ListDevices(ctx, connect.NewRequest(&integrationv1.ListDevicesRequest{}))
			return err
		},
		"GetDevice": func() error {
			_, err := client.GetDevice(ctx, connect.NewRequest(&integrationv1.GetDeviceRequest{DeviceId: "dev-1"}))
			return err
		},
		"UpdateDevice": func() error {
			_, err := client.UpdateDevice(ctx, connect.NewRequest(&integrationv1.UpdateDeviceRequest{
				DeviceId:     "dev-1",
				FriendlyName: &integrationv1.NullableString{Value: strPtr("Box")},
			}))
			return err
		},
		"DeleteDevice": func() error {
			_, err := client.DeleteDevice(ctx, connect.NewRequest(&integrationv1.DeleteDeviceRequest{DeviceId: "dev-1"}))
			return err
		},
		"SetWorkspaceDeviceVisibility": func() error {
			_, err := client.SetWorkspaceDeviceVisibility(ctx, connect.NewRequest(
				&integrationv1.SetWorkspaceDeviceVisibilityRequest{
					DeviceId:   "dev-1",
					Visibility: integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PUBLIC,
				}))
			return err
		},
		"CheckDeviceExecAccess": func() error {
			_, err := client.CheckDeviceExecAccess(ctx, connect.NewRequest(
				&integrationv1.CheckDeviceExecAccessRequest{DeviceId: "dev-1"}))
			return err
		},
		"GrantDeviceExec": func() error {
			_, err := client.GrantDeviceExec(ctx, connect.NewRequest(&integrationv1.GrantDeviceExecRequest{
				DeviceId: "dev-1", GranteeId: "bob", ExpiresAt: future,
			}))
			return err
		},
		"RevokeDeviceExec": func() error {
			_, err := client.RevokeDeviceExec(ctx, connect.NewRequest(&integrationv1.RevokeDeviceExecRequest{
				DeviceId: "dev-1", GranteeId: "bob",
			}))
			return err
		},
		"ListDeviceExecGrants": func() error {
			_, err := client.ListDeviceExecGrants(ctx, connect.NewRequest(
				&integrationv1.ListDeviceExecGrantsRequest{DeviceId: "dev-1"}))
			return err
		},
		"ListManagedDeviceExecGrants": func() error {
			_, err := client.ListManagedDeviceExecGrants(ctx, connect.NewRequest(
				&integrationv1.ListManagedDeviceExecGrantsRequest{}))
			return err
		},
	}
}

func TestDeviceHandlerUnauthenticatedAnonymousAndNilDB(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	t.Run("missing actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, nil, api.WithClock(fixedClock(now)))
		for name, call := range validDeviceRPCCalls(ctx, server.device, now) {
			t.Run(name, func(t *testing.T) {
				connectErr := requireCode(t, call(), connect.CodeUnauthenticated)
				if connectErr.Message() != "authentication required" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}
	})

	t.Run("anonymous actor", func(t *testing.T) {
		server := startIntegrationServer(t, pgtest.DB, testAnonymousActor(t), api.WithClock(fixedClock(now)))
		for name, call := range validDeviceRPCCalls(ctx, server.device, now) {
			t.Run(name, func(t *testing.T) {
				requireCode(t, call(), connect.CodeUnauthenticated)
			})
		}
	})

	t.Run("nil db", func(t *testing.T) {
		server := startIntegrationServer(t, nil, testActor(t, "alice", wsOne), api.WithClock(fixedClock(now)))
		for name, call := range validDeviceRPCCalls(ctx, server.device, now) {
			t.Run(name, func(t *testing.T) {
				requireGenericInternal(t, call())
			})
		}
	})
}

func TestDeviceHandlerPersonalLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx := testContext(t)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", ""), api.WithClock(fixedClock(now)))
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", ""), api.WithClock(fixedClock(now)))

	created, err := alice.device.RegisterDevice(ctx, connect.NewRequest(&integrationv1.RegisterDeviceRequest{
		DeviceId:       "alice-box",
		IdentitySource: "machine-id",
		Hostname:       strPtr("alice-laptop"),
		Platform:       strPtr("darwin"),
		Architecture:   strPtr("arm64"),
		Metadata:       mustStruct(t, map[string]any{"appVersion": "1.0.0"}),
	}))
	if err != nil {
		t.Fatalf("RegisterDevice: %v", err)
	}
	device := created.Msg.GetDevice()
	if device.GetUserId() != "alice" || device.GetDeviceId() != "alice-box" ||
		device.WorkspaceId != nil || device.GetVisibility() != integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PRIVATE ||
		device.GetHostname() != "alice-laptop" || device.GetPlatform() != "darwin" ||
		device.GetArchitecture() != "arm64" || device.GetMetadata().AsMap()["appVersion"] != "1.0.0" {
		t.Fatalf("created device = %#v", device)
	}
	if device.GetFirstSeenAt() == nil || device.GetLastSeenAt() == nil ||
		device.GetAccessedAt() == nil || device.GetCreatedAt() == nil || device.GetUpdatedAt() == nil {
		t.Fatalf("timestamps missing: %#v", device)
	}
	if device.GetWorkingDirs() == nil {
		t.Fatal("working_dirs default was not returned")
	}

	otherList, err := bob.device.ListDevices(ctx, connect.NewRequest(&integrationv1.ListDevicesRequest{}))
	if err != nil || len(otherList.Msg.GetItems()) != 0 {
		t.Fatalf("bob list = %v, %v", otherList, err)
	}
	if _, err := bob.device.GetDevice(ctx, connect.NewRequest(&integrationv1.GetDeviceRequest{
		DeviceId: "alice-box",
	})); err == nil {
		t.Fatal("bob read alice's personal device")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	updated, err := alice.device.UpdateDevice(ctx, connect.NewRequest(&integrationv1.UpdateDeviceRequest{
		DeviceId:     "alice-box",
		FriendlyName: &integrationv1.NullableString{Value: strPtr("My Laptop")},
		DefaultCwd:   &integrationv1.NullableString{Value: strPtr("/repo")},
		WorkingDirs: &integrationv1.NullableValue{Value: mustValue(t, []any{
			map[string]any{"path": "/repo"},
		})},
	}))
	if err != nil {
		t.Fatalf("UpdateDevice: %v", err)
	}
	if updated.Msg.GetDevice().GetFriendlyName() != "My Laptop" ||
		updated.Msg.GetDevice().GetDefaultCwd() != "/repo" {
		t.Fatalf("updated device = %#v", updated.Msg.GetDevice())
	}
	dirs, ok := updated.Msg.GetDevice().GetWorkingDirs().AsInterface().([]any)
	if !ok || len(dirs) != 1 {
		t.Fatalf("workingDirs = %#v", updated.Msg.GetDevice().GetWorkingDirs())
	}

	reRegistered, err := alice.device.RegisterDevice(ctx, connect.NewRequest(&integrationv1.RegisterDeviceRequest{
		DeviceId:       "alice-box",
		IdentitySource: "fallback",
		Hostname:       strPtr("alice-laptop-2"),
		Metadata:       mustStruct(t, map[string]any{"cliVersion": "2.0.0"}),
	}))
	if err != nil {
		t.Fatalf("re-register: %v", err)
	}
	reDevice := reRegistered.Msg.GetDevice()
	if reDevice.GetId() != device.GetId() || reDevice.GetFriendlyName() != "My Laptop" ||
		reDevice.GetDefaultCwd() != "/repo" || reDevice.GetHostname() != "alice-laptop-2" ||
		reDevice.GetIdentitySource() != "fallback" ||
		reDevice.GetMetadata().AsMap()["appVersion"] != "1.0.0" ||
		reDevice.GetMetadata().AsMap()["cliVersion"] != "2.0.0" {
		t.Fatalf("re-registered device = %#v", reDevice)
	}

	list, err := alice.device.ListDevices(ctx, connect.NewRequest(&integrationv1.ListDevicesRequest{}))
	if err != nil || len(list.Msg.GetItems()) != 1 {
		t.Fatalf("alice list = %v, %v", list, err)
	}
	got, err := alice.device.GetDevice(ctx, connect.NewRequest(&integrationv1.GetDeviceRequest{
		DeviceId: "alice-box",
		Scope:    integrationv1.DeviceScope_DEVICE_SCOPE_PERSONAL,
	}))
	if err != nil || got.Msg.GetDevice().GetId() != device.GetId() {
		t.Fatalf("GetDevice = %v, %v", got, err)
	}

	// Invalid identity source and managed-device conflict map to typed codes.
	_, err = alice.device.RegisterDevice(ctx, connect.NewRequest(&integrationv1.RegisterDeviceRequest{
		DeviceId: "other-box", IdentitySource: "managed-cloud-device",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	insertManagedDevice(t, "alice", "managed-box", nil)
	_, err = alice.device.RegisterDevice(ctx, connect.NewRequest(&integrationv1.RegisterDeviceRequest{
		DeviceId: "managed-box", IdentitySource: "machine-id",
	}))
	requireCode(t, err, connect.CodeAlreadyExists)

	deleted, err := alice.device.DeleteDevice(ctx, connect.NewRequest(&integrationv1.DeleteDeviceRequest{
		DeviceId: "alice-box",
	}))
	if err != nil || !deleted.Msg.GetDeleted() || deleted.Msg.GetDeviceId() != "alice-box" {
		t.Fatalf("DeleteDevice = %v, %v", deleted, err)
	}
	_, err = alice.device.GetDevice(ctx, connect.NewRequest(&integrationv1.GetDeviceRequest{DeviceId: "alice-box"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.device.DeleteDevice(ctx, connect.NewRequest(&integrationv1.DeleteDeviceRequest{DeviceId: "alice-box"}))
	requireCode(t, err, connect.CodeNotFound)
	// An empty update patch is rejected.
	_, err = alice.device.UpdateDevice(ctx, connect.NewRequest(&integrationv1.UpdateDeviceRequest{
		DeviceId: "managed-box",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
}

func TestDeviceHandlerWorkspacePermissionsAndExecGrants(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, user)
	}
	insertUser(t, "outsider")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "admin")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")

	ctx := testContext(t)
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	clock := base
	clockFn := func() time.Time { return clock }
	opts := []api.HandlerOption{api.WithClock(clockFn)}
	alice := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bob := startIntegrationServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carol := startIntegrationServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	dave := startIntegrationServer(t, pgtest.DB, testActor(t, "dave", wsOne), opts...)
	outsider := startIntegrationServer(t, pgtest.DB, testActor(t, "outsider", wsOne), opts...)
	aliceOther := startIntegrationServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	created, err := alice.device.RegisterWorkspaceDevice(ctx, connect.NewRequest(&integrationv1.RegisterWorkspaceDeviceRequest{
		DeviceId: "shared-box", IdentitySource: "machine-id", Hostname: strPtr("build-01"),
	}))
	if err != nil {
		t.Fatalf("RegisterWorkspaceDevice: %v", err)
	}
	if created.Msg.GetDevice().WorkspaceId == nil ||
		created.Msg.GetDevice().GetWorkspaceId() != wsOne ||
		created.Msg.GetDevice().GetVisibility() != integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PRIVATE {
		t.Fatalf("workspace device = %#v", created.Msg.GetDevice())
	}
	// Private enrollment is hidden from every other member, including admins.
	for name, server := range map[string]integrationTestServer{"bob": bob, "carol": carol, "dave": dave} {
		server := server
		_, err := server.device.GetDevice(ctx, connect.NewRequest(&integrationv1.GetDeviceRequest{
			DeviceId: "shared-box",
			Scope:    integrationv1.DeviceScope_DEVICE_SCOPE_WORKSPACE,
		}))
		if err == nil {
			t.Fatalf("%s read alice's private device", name)
		}
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.device.ListDevices(ctx, connect.NewRequest(&integrationv1.ListDevicesRequest{
		Scope: integrationv1.DeviceScope_DEVICE_SCOPE_WORKSPACE,
	})); err != nil {
		t.Fatalf("bob ListDevices: %v", err)
	}

	published, err := alice.device.RegisterWorkspaceDevice(ctx, connect.NewRequest(&integrationv1.RegisterWorkspaceDeviceRequest{
		DeviceId:       "shared-box",
		IdentitySource: "machine-id",
		Visibility:     integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PUBLIC,
	}))
	if err != nil || published.Msg.GetDevice().GetVisibility() != integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PUBLIC {
		t.Fatalf("publish = %v, %v", published, err)
	}

	bobList, err := bob.device.ListDevices(ctx, connect.NewRequest(&integrationv1.ListDevicesRequest{}))
	if err != nil || len(bobList.Msg.GetItems()) != 1 {
		t.Fatalf("bob workspace list = %v, %v", bobList, err)
	}
	if _, err := bob.device.UpdateDevice(ctx, connect.NewRequest(&integrationv1.UpdateDeviceRequest{
		DeviceId: "shared-box", FriendlyName: &integrationv1.NullableString{Value: strPtr("stolen")},
	})); err == nil {
		t.Fatal("member edited another member's workspace device")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if updated, err := carol.device.UpdateDevice(ctx, connect.NewRequest(&integrationv1.UpdateDeviceRequest{
		DeviceId: "shared-box", FriendlyName: &integrationv1.NullableString{Value: strPtr("Admin Name")},
	})); err != nil || updated.Msg.GetDevice().GetFriendlyName() != "Admin Name" {
		t.Fatalf("admin update public device = %v, %v", updated, err)
	}

	// Viewer writes are blocked; reads still work. Non-members are forbidden.
	if _, err := dave.device.RegisterWorkspaceDevice(ctx, connect.NewRequest(&integrationv1.RegisterWorkspaceDeviceRequest{
		DeviceId: "dave-box", IdentitySource: "machine-id",
	})); err == nil {
		t.Fatal("viewer registered a workspace device")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if items, err := dave.device.ListDevices(ctx, connect.NewRequest(&integrationv1.ListDevicesRequest{})); err != nil || len(items.Msg.GetItems()) != 1 {
		t.Fatalf("viewer list = %v, %v", items, err)
	}
	if _, err := outsider.device.ListDevices(ctx, connect.NewRequest(&integrationv1.ListDevicesRequest{})); err == nil {
		t.Fatal("non-member listed workspace devices")
	} else {
		requireCode(t, err, connect.CodePermissionDenied)
	}
	if items, err := aliceOther.device.ListDevices(ctx, connect.NewRequest(&integrationv1.ListDevicesRequest{})); err != nil || len(items.Msg.GetItems()) != 0 {
		t.Fatalf("other workspace list = %v, %v", items, err)
	}
	if _, err := aliceOther.device.GetDevice(ctx, connect.NewRequest(&integrationv1.GetDeviceRequest{
		DeviceId: "shared-box", Scope: integrationv1.DeviceScope_DEVICE_SCOPE_WORKSPACE,
	})); err == nil {
		t.Fatal("other workspace read shared-box")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}

	// A member's private row stays hidden from the workspace owner as well.
	if _, err := bob.device.RegisterWorkspaceDevice(ctx, connect.NewRequest(&integrationv1.RegisterWorkspaceDeviceRequest{
		DeviceId: "bob-private", IdentitySource: "machine-id",
		Visibility: integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PRIVATE,
	})); err != nil {
		t.Fatalf("bob private register: %v", err)
	}
	if _, err := alice.device.GetDevice(ctx, connect.NewRequest(&integrationv1.GetDeviceRequest{
		DeviceId: "bob-private", Scope: integrationv1.DeviceScope_DEVICE_SCOPE_WORKSPACE,
	})); err == nil {
		t.Fatal("owner read another member's private device")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := alice.device.SetWorkspaceDeviceVisibility(ctx, connect.NewRequest(
		&integrationv1.SetWorkspaceDeviceVisibilityRequest{
			DeviceId:   "bob-private",
			Visibility: integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PUBLIC,
		})); err == nil {
		t.Fatal("owner changed visibility of another member's private device")
	} else {
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := bob.device.DeleteDevice(ctx, connect.NewRequest(&integrationv1.DeleteDeviceRequest{
		DeviceId: "bob-private", Scope: integrationv1.DeviceScope_DEVICE_SCOPE_WORKSPACE,
	})); err != nil {
		t.Fatalf("bob delete private: %v", err)
	}

	// Exec-grant flow on a public workspace device.
	if _, err := alice.device.RegisterWorkspaceDevice(ctx, connect.NewRequest(&integrationv1.RegisterWorkspaceDeviceRequest{
		DeviceId: "exec-box", IdentitySource: "machine-id",
		Visibility: integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PUBLIC,
	})); err != nil {
		t.Fatalf("register exec device: %v", err)
	}
	checkAccess := func(server integrationTestServer, deviceID string) *integrationv1.CheckDeviceExecAccessResponse {
		t.Helper()
		resp, err := server.device.CheckDeviceExecAccess(ctx, connect.NewRequest(
			&integrationv1.CheckDeviceExecAccessRequest{DeviceId: deviceID}))
		if err != nil {
			t.Fatalf("CheckDeviceExecAccess: %v", err)
		}
		return resp.Msg
	}
	if access := checkAccess(alice, "exec-box"); !access.GetAllowed() || !access.GetIsManager() {
		t.Fatalf("enroller access = %#v", access)
	}
	if access := checkAccess(carol, "exec-box"); !access.GetAllowed() || !access.GetIsManager() {
		t.Fatalf("admin manager access = %#v", access)
	}
	if access := checkAccess(bob, "exec-box"); access.GetAllowed() {
		t.Fatalf("bob access before grant = %#v", access)
	}
	if access := checkAccess(dave, "exec-box"); access.GetAllowed() {
		t.Fatalf("viewer access = %#v", access)
	}

	expiresAt := base.Add(time.Hour)
	granted, err := alice.device.GrantDeviceExec(ctx, connect.NewRequest(&integrationv1.GrantDeviceExecRequest{
		DeviceId:  "exec-box",
		GranteeId: "bob",
		Note:      strPtr("pairing"),
		ExpiresAt: timestamppb.New(expiresAt),
	}))
	if err != nil {
		t.Fatalf("GrantDeviceExec: %v", err)
	}
	grant := granted.Msg.GetGrant()
	if grant.GetGranteeId() != "bob" || grant.GetGrantedBy() != "alice" ||
		grant.GetNote() != "pairing" || grant.GetExpiresAt() == nil ||
		!grant.GetExpiresAt().AsTime().Equal(expiresAt) || grant.GetRevokedAt() != nil {
		t.Fatalf("grant = %#v", grant)
	}
	access := checkAccess(bob, "exec-box")
	if !access.GetAllowed() || access.GetIsManager() || access.GetGrantId() != grant.GetId() ||
		access.GetExpiresAt() == nil || !access.GetExpiresAt().AsTime().Equal(expiresAt) {
		t.Fatalf("bob access after grant = %#v", access)
	}
	listed, err := alice.device.ListDeviceExecGrants(ctx, connect.NewRequest(
		&integrationv1.ListDeviceExecGrantsRequest{DeviceId: "exec-box"}))
	if err != nil || len(listed.Msg.GetItems()) != 1 || listed.Msg.GetItems()[0].GetId() != grant.GetId() {
		t.Fatalf("ListDeviceExecGrants = %v, %v", listed, err)
	}
	managed, err := alice.device.ListManagedDeviceExecGrants(ctx, connect.NewRequest(
		&integrationv1.ListManagedDeviceExecGrantsRequest{}))
	if err != nil {
		t.Fatalf("ListManagedDeviceExecGrants: %v", err)
	}
	foundManaged := false
	for _, item := range managed.Msg.GetItems() {
		if item.GetGrant().GetDeviceId() == "exec-box" && item.GetGrant().GetId() == grant.GetId() {
			foundManaged = true
			if item.GetEnrollerUserId() != "alice" ||
				item.GetDeviceVisibility() != integrationv1.DeviceVisibility_DEVICE_VISIBILITY_PUBLIC ||
				item.GetGrantee().GetUsername() != "bob_name" ||
				item.GetGranter().GetUsername() != "alice_name" {
				t.Fatalf("managed context = %#v", item)
			}
		}
	}
	if !foundManaged {
		t.Fatalf("managed grants did not include exec-box: %v", managed.Msg.GetItems())
	}
	if bobManaged, err := bob.device.ListManagedDeviceExecGrants(ctx, connect.NewRequest(
		&integrationv1.ListManagedDeviceExecGrantsRequest{})); err != nil || len(bobManaged.Msg.GetItems()) != 0 {
		t.Fatalf("non-manager managed list = %v, %v", bobManaged, err)
	}

	// Permission/validation failures.
	_, err = bob.device.GrantDeviceExec(ctx, connect.NewRequest(&integrationv1.GrantDeviceExecRequest{
		DeviceId: "exec-box", GranteeId: "dave",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = alice.device.GrantDeviceExec(ctx, connect.NewRequest(&integrationv1.GrantDeviceExecRequest{
		DeviceId: "exec-box", GranteeId: "dave",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.device.GrantDeviceExec(ctx, connect.NewRequest(&integrationv1.GrantDeviceExecRequest{
		DeviceId: "exec-box", GranteeId: "outsider",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.device.GrantDeviceExec(ctx, connect.NewRequest(&integrationv1.GrantDeviceExecRequest{
		DeviceId: "exec-box", GranteeId: "bob", ExpiresAt: timestamppb.New(base.Add(-time.Minute)),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.device.GrantDeviceExec(ctx, connect.NewRequest(&integrationv1.GrantDeviceExecRequest{
		DeviceId: "exec-box", GranteeId: "bob", Note: strPtr(strings.Repeat("x", 501)),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	revoked, err := alice.device.RevokeDeviceExec(ctx, connect.NewRequest(&integrationv1.RevokeDeviceExecRequest{
		DeviceId: "exec-box", GranteeId: "bob",
	}))
	if err != nil || !revoked.Msg.GetRevoked() {
		t.Fatalf("RevokeDeviceExec = %v, %v", revoked, err)
	}
	if access := checkAccess(bob, "exec-box"); access.GetAllowed() {
		t.Fatalf("bob access after revoke = %#v", access)
	}
	revokedAgain, err := alice.device.RevokeDeviceExec(ctx, connect.NewRequest(&integrationv1.RevokeDeviceExecRequest{
		DeviceId: "exec-box", GranteeId: "bob",
	}))
	if err != nil || revokedAgain.Msg.GetRevoked() {
		t.Fatalf("second revoke = %v, %v", revokedAgain, err)
	}

	// Expiry is enforced against the service clock.
	shortExpiry := clock.Add(30 * time.Second)
	if _, err := alice.device.GrantDeviceExec(ctx, connect.NewRequest(&integrationv1.GrantDeviceExecRequest{
		DeviceId: "exec-box", GranteeId: "bob", ExpiresAt: timestamppb.New(shortExpiry),
	})); err != nil {
		t.Fatalf("grant short expiry: %v", err)
	}
	if access := checkAccess(bob, "exec-box"); !access.GetAllowed() {
		t.Fatalf("bob access within expiry = %#v", access)
	}
	clock = shortExpiry.Add(time.Minute)
	if access := checkAccess(bob, "exec-box"); access.GetAllowed() {
		t.Fatalf("expired grant still allowed: %#v", access)
	}
	if items, err := alice.device.ListDeviceExecGrants(ctx, connect.NewRequest(
		&integrationv1.ListDeviceExecGrantsRequest{DeviceId: "exec-box"})); err != nil || len(items.Msg.GetItems()) != 0 {
		t.Fatalf("expired grants listed = %v, %v", items, err)
	}

	// Delete permission: member cannot delete a public device they did not enroll.
	_, err = bob.device.DeleteDevice(ctx, connect.NewRequest(&integrationv1.DeleteDeviceRequest{
		DeviceId: "exec-box", Scope: integrationv1.DeviceScope_DEVICE_SCOPE_WORKSPACE,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	deleted, err := alice.device.DeleteDevice(ctx, connect.NewRequest(&integrationv1.DeleteDeviceRequest{
		DeviceId: "exec-box", Scope: integrationv1.DeviceScope_DEVICE_SCOPE_WORKSPACE,
	}))
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("owner delete exec-box = %v, %v", deleted, err)
	}
}
