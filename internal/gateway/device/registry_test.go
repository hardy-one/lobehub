package device

import (
	"errors"
	"testing"
	"time"
)

func TestRegistryFindReplaceAndUnregister(t *testing.T) {
	now := time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)
	registry := NewRegistry(WithRegistryClock(func() time.Time { return now }))
	first := newConnection(Identity{
		UserID:       "user_1",
		DeviceID:     "dev_1",
		ConnectionID: "conn_1",
		Channel:      "cli",
	}, registry, 4)
	registry.Register(first)
	if first.Identity().ConnectedAt.IsZero() {
		t.Fatal("Register did not stamp ConnectedAt")
	}
	if found, err := registry.Find(Target{UserID: "user_1", DeviceID: "dev_1"}); err != nil || found != first {
		t.Fatalf("Find = %v, %v", found, err)
	}

	now = now.Add(time.Second)
	replacement := newConnection(Identity{
		UserID:       "user_1",
		DeviceID:     "dev_1",
		ConnectionID: "conn_1",
		Channel:      "desktop",
	}, registry, 4)
	registry.Register(replacement)
	select {
	case <-first.Done():
	default:
		t.Fatal("replaced connection was not closed")
	}
	if found, err := registry.Find(Target{
		UserID:       "user_1",
		DeviceID:     "dev_1",
		ConnectionID: "conn_1",
	}); err != nil || found != replacement {
		t.Fatalf("Find replacement = %v, %v", found, err)
	}
	if found, err := registry.Find(Target{
		UserID:      "user_1",
		DeviceID:    "dev_1",
		ClientKinds: []string{"cli"},
	}); !errors.Is(err, ErrOffline) || found != nil {
		t.Fatalf("Find wrong kind = %v, %v", found, err)
	}

	statuses := registry.List("user_1", "")
	if len(statuses) != 1 || len(statuses[0].Channels) != 1 ||
		statuses[0].Channels[0].Channel != "desktop" {
		t.Fatalf("List = %+v", statuses)
	}
	registry.Unregister(replacement)
	if _, err := registry.Find(Target{UserID: "user_1", DeviceID: "dev_1"}); !errors.Is(err, ErrOffline) {
		t.Fatalf("Find after unregister err = %v", err)
	}
}

func TestRegistryWorkspaceSeparation(t *testing.T) {
	registry := NewRegistry()
	personal := newConnection(Identity{UserID: "user_1", DeviceID: "dev_1", ConnectionID: "p"}, registry, 2)
	workspace := newConnection(Identity{
		WorkspaceID:  "ws_1",
		DeviceID:     "dev_1",
		ConnectionID: "w",
	}, registry, 2)
	registry.Register(personal)
	registry.Register(workspace)
	if found, err := registry.Find(Target{WorkspaceID: "ws_1", DeviceID: "dev_1"}); err != nil || found != workspace {
		t.Fatalf("workspace Find = %v, %v", found, err)
	}
	if found, err := registry.Find(Target{UserID: "user_1", DeviceID: "dev_1"}); err != nil || found != personal {
		t.Fatalf("personal Find = %v, %v", found, err)
	}
	registry.CloseAll(nil)
	select {
	case <-workspace.Done():
	default:
		t.Fatal("CloseAll did not close workspace connection")
	}
}
