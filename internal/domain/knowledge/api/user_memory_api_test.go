package api_test

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type userMemoryTestServer struct {
	client knowledgev1connect.UserMemoryServiceClient
}

func resetUserMemoryDB(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		user_memory_persona_document_histories,
		user_memory_persona_documents,
		user_memories_activities,
		user_memories_context_projects,
		user_memories_dossiers,
		user_memories_edges,
		user_memories_entities,
		user_memories_entity_names,
		user_memories_experiences,
		user_memories_identities,
		user_memories_operations,
		user_memories_preferences,
		user_memories_contexts,
		user_memories,
		topics,
		async_tasks,
		agents,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func startUserMemoryServer(
	t *testing.T,
	handler *api.UserMemoryHandler,
	actor *kernel.ActorContext,
	opts ...connect.ClientOption,
) userMemoryTestServer {
	t.Helper()
	mux := http.NewServeMux()
	handler.Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	transport := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, addr)
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	client := knowledgev1connect.NewUserMemoryServiceClient(
		&http.Client{Transport: transport},
		server.URL,
		opts...,
	)
	return userMemoryTestServer{client: client}
}

func memoryLayerPointer(value knowledgev1.UserMemoryLayer) *knowledgev1.UserMemoryLayer {
	return &value
}

func memoryStatePointer(value knowledgev1.UserMemoryState) *knowledgev1.UserMemoryState {
	return &value
}

func memoryBoolPointer(value bool) *bool        { return &value }
func memoryFloatPointer(value float64) *float64 { return &value }
func memoryInt32Pointer(value int32) *int32     { return &value }

func TestUserMemoryServiceRequiresActorAndValidatesRequests(t *testing.T) {
	resetUserMemoryDB(t)
	insertUser(t, "alice")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	for _, tc := range []struct {
		name  string
		actor *kernel.ActorContext
	}{
		{name: "missing", actor: nil},
		{name: "anonymous", actor: anonymousActor(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := startUserMemoryServer(t, api.NewUserMemoryHandler(nil), tc.actor)
			calls := map[string]func() error{
				"CreateMemory": func() error {
					_, err := server.client.CreateMemory(ctx, connect.NewRequest(&knowledgev1.CreateMemoryRequest{
						Memory: &knowledgev1.UserMemoryBaseInput{Title: stringPointer("x")},
					}))
					return err
				},
				"GetMemory": func() error {
					_, err := server.client.GetMemory(ctx, connect.NewRequest(&knowledgev1.GetMemoryRequest{Id: "mem_1"}))
					return err
				},
				"QueryMemories": func() error {
					_, err := server.client.QueryMemories(ctx, connect.NewRequest(&knowledgev1.QueryMemoriesRequest{}))
					return err
				},
				"GetActivities": func() error {
					_, err := server.client.GetActivities(ctx, connect.NewRequest(&knowledgev1.GetActivitiesRequest{}))
					return err
				},
				"RestorePersonaVersion": func() error {
					_, err := server.client.RestorePersonaVersion(ctx, connect.NewRequest(&knowledgev1.RestorePersonaVersionRequest{
						HistoryId: "hist_1",
					}))
					return err
				},
				"GetMemoryExtractionTask": func() error {
					_, err := server.client.GetMemoryExtractionTask(ctx, connect.NewRequest(&knowledgev1.GetMemoryExtractionTaskRequest{}))
					return err
				},
			}
			for name, call := range calls {
				requireCode(t, call(), connect.CodeUnauthenticated)
				_ = name
			}
		})
	}

	alice := startUserMemoryServer(t, api.NewUserMemoryHandler(nil), browserActor(t, "alice", ""))
	invalidCalls := []func() error{
		func() error {
			_, err := alice.client.CreateMemory(ctx, connect.NewRequest(&knowledgev1.CreateMemoryRequest{}))
			return err
		},
		func() error {
			_, err := alice.client.CreateMemory(ctx, connect.NewRequest(&knowledgev1.CreateMemoryRequest{
				Memory: &knowledgev1.UserMemoryBaseInput{
					MemoryLayer: memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_UNSPECIFIED),
				},
			}))
			return err
		},
		func() error {
			_, err := alice.client.QueryMemories(ctx, connect.NewRequest(&knowledgev1.QueryMemoriesRequest{
				Layer: memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_UNSPECIFIED),
			}))
			return err
		},
		func() error {
			_, err := alice.client.QueryMemories(ctx, connect.NewRequest(&knowledgev1.QueryMemoriesRequest{
				Layer: memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT),
				Page:  -1,
			}))
			return err
		},
		func() error {
			_, err := alice.client.QueryMemories(ctx, connect.NewRequest(&knowledgev1.QueryMemoriesRequest{
				Layer:    memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT),
				PageSize: 101,
			}))
			return err
		},
		func() error {
			_, err := alice.client.QueryMemories(ctx, connect.NewRequest(&knowledgev1.QueryMemoriesRequest{
				Layer:  memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT),
				States: []knowledgev1.UserMemoryState{knowledgev1.UserMemoryState_USER_MEMORY_STATE_UNSPECIFIED},
			}))
			return err
		},
		func() error {
			_, err := alice.client.GetMemoryDetail(ctx, connect.NewRequest(&knowledgev1.GetMemoryDetailRequest{
				Id: "x",
			}))
			return err
		},
		func() error {
			_, err := alice.client.UpdateActivity(ctx, connect.NewRequest(&knowledgev1.UpdateActivityRequest{Id: "x"}))
			return err
		},
		func() error {
			_, err := alice.client.RestorePersonaVersion(ctx, connect.NewRequest(&knowledgev1.RestorePersonaVersionRequest{
				HistoryId: " ",
			}))
			return err
		},
		func() error {
			_, err := alice.client.GetMemoryExtractionTask(ctx, connect.NewRequest(&knowledgev1.GetMemoryExtractionTaskRequest{
				TaskId: stringPointer("not-a-uuid"),
			}))
			return err
		},
		func() error {
			from := timestamppb.New(time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC))
			to := timestamppb.New(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
			_, err := alice.client.RequestMemoryFromChatTopic(ctx, connect.NewRequest(
				&knowledgev1.RequestMemoryFromChatTopicRequest{FromDate: from, ToDate: to},
			))
			return err
		},
	}
	for _, call := range invalidCalls {
		requireCode(t, call(), connect.CodeInvalidArgument)
	}

	_, err := alice.client.RequestMemoryFromChatTopic(ctx, connect.NewRequest(
		&knowledgev1.RequestMemoryFromChatTopicRequest{},
	))
	requireCode(t, err, connect.CodeUnimplemented)

	_, err = alice.client.CreateMemory(ctx, connect.NewRequest(&knowledgev1.CreateMemoryRequest{
		Memory: &knowledgev1.UserMemoryBaseInput{
			MemoryLayer: memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT),
		},
	}))
	internalErr := requireCode(t, err, connect.CodeInternal)
	if internalErr.Message() != "internal error" {
		t.Fatalf("nil-DB internal message = %q, want generic internal error", internalErr.Message())
	}
}

func TestUserMemoryServiceMainCRUDQueryAndIsolation(t *testing.T) {
	resetUserMemoryDB(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	handler := api.NewUserMemoryHandler(testDB)
	alice := startUserMemoryServer(t, handler, browserActor(t, "alice", ""))
	bob := startUserMemoryServer(t, handler, browserActor(t, "bob", ""))

	capturedAt := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	metadata, err := structpb.NewStruct(map[string]any{"sourceId": "tpc_api", "note": "value"})
	if err != nil {
		t.Fatalf("metadata struct: %v", err)
	}
	created, err := alice.client.CreateMemory(ctx, connect.NewRequest(&knowledgev1.CreateMemoryRequest{
		Memory: &knowledgev1.UserMemoryBaseInput{
			MemoryCategory: stringPointer("work"),
			MemoryLayer:    memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT),
			MemoryType:     stringPointer("topic"),
			Title:          stringPointer("Alpha memory"),
			Summary:        stringPointer("Summary"),
			Details:        stringPointer("Details"),
			Status:         stringPointer("active"),
			State:          memoryStatePointer(knowledgev1.UserMemoryState_USER_MEMORY_STATE_ACTIVE),
			Metadata:       metadata,
			Tags:           []string{"work", "alpha"},
			CapturedAt:     timestamppb.New(capturedAt),
		},
	}))
	if err != nil {
		t.Fatalf("CreateMemory: %v", err)
	}
	id := created.Msg.GetMemory().GetId()
	if len(id) != len("mem_")+12 {
		t.Fatalf("created id = %q", id)
	}

	got, err := alice.client.GetMemory(ctx, connect.NewRequest(&knowledgev1.GetMemoryRequest{Id: id}))
	if err != nil {
		t.Fatalf("GetMemory: %v", err)
	}
	if got.Msg.GetMemory().GetTitle() != "Alpha memory" ||
		got.Msg.GetMemory().GetState() != knowledgev1.UserMemoryState_USER_MEMORY_STATE_ACTIVE ||
		got.Msg.GetMemory().GetMetadata().AsMap()["sourceId"] != "tpc_api" {
		t.Fatalf("GetMemory = %+v", got.Msg.GetMemory())
	}
	_, err = bob.client.GetMemory(ctx, connect.NewRequest(&knowledgev1.GetMemoryRequest{Id: id}))
	requireCode(t, err, connect.CodeNotFound)

	updated, err := alice.client.UpdateMemory(ctx, connect.NewRequest(&knowledgev1.UpdateMemoryRequest{
		Id: id,
		Update: &knowledgev1.UserMemoryUpdate{
			Title: stringPointer("Alpha updated"),
			State: memoryStatePointer(knowledgev1.UserMemoryState_USER_MEMORY_STATE_SUPERSEDED),
			Tags:  &knowledgev1.UserMemoryStringList{Values: []string{"updated"}},
			Metadata: mustStruct(t, map[string]any{
				"sourceId": "tpc_updated",
			}),
		},
	}))
	if err != nil {
		t.Fatalf("UpdateMemory: %v", err)
	}
	if updated.Msg.GetMemory().GetTitle() != "Alpha updated" ||
		updated.Msg.GetMemory().GetState() != knowledgev1.UserMemoryState_USER_MEMORY_STATE_SUPERSEDED ||
		len(updated.Msg.GetMemory().GetTags()) != 1 ||
		updated.Msg.GetMemory().GetTags()[0] != "updated" {
		t.Fatalf("UpdateMemory = %+v", updated.Msg.GetMemory())
	}
	_, err = alice.client.GetMemory(ctx, connect.NewRequest(&knowledgev1.GetMemoryRequest{Id: id}))
	requireCode(t, err, connect.CodeNotFound)

	_, err = alice.client.UpdateMemory(ctx, connect.NewRequest(&knowledgev1.UpdateMemoryRequest{
		Id: id,
		Update: &knowledgev1.UserMemoryUpdate{
			State: memoryStatePointer(knowledgev1.UserMemoryState_USER_MEMORY_STATE_ACTIVE),
		},
	}))
	if err != nil {
		t.Fatalf("reactivate memory: %v", err)
	}

	trashed, err := alice.client.TrashMemory(ctx, connect.NewRequest(&knowledgev1.TrashMemoryRequest{Id: id}))
	if err != nil {
		t.Fatalf("TrashMemory: %v", err)
	}
	if !trashed.Msg.GetSuccess() || !trashed.Msg.GetMemory().GetIsDeleted() ||
		trashed.Msg.GetMemory().GetDeletedAt() == nil {
		t.Fatalf("TrashMemory = %+v", trashed.Msg)
	}
	_, err = alice.client.GetMemory(ctx, connect.NewRequest(&knowledgev1.GetMemoryRequest{Id: id}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.TrashMemory(ctx, connect.NewRequest(&knowledgev1.TrashMemoryRequest{Id: id}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := alice.client.RestoreMemory(ctx, connect.NewRequest(&knowledgev1.RestoreMemoryRequest{Id: id})); err != nil {
		t.Fatalf("RestoreMemory: %v", err)
	}

	// QueryMemories joins each layer's child table; create real contexts for pagination.
	workIDs := make([]string, 0, 4)
	for i, title := range []string{"Roadmap one", "Roadmap two", "Roadmap three", "Roadmap four"} {
		captured := capturedAt.Add(time.Duration(i+1) * time.Hour)
		category := "work"
		if i == 3 {
			category = "personal"
		}
		response, err := alice.client.CreateContextMemory(ctx, connect.NewRequest(&knowledgev1.CreateContextMemoryRequest{
			Base: &knowledgev1.UserMemoryBaseInput{
				MemoryCategory: &category,
				Title:          &title,
				CapturedAt:     timestamppb.New(captured),
				State:          memoryStatePointer(knowledgev1.UserMemoryState_USER_MEMORY_STATE_ACTIVE),
			},
			Context: &knowledgev1.UserMemoryContextInput{
				Title:         &title,
				CurrentStatus: stringPointer("ongoing"),
				Tags:          []string{"alpha", "roadmap"},
				CapturedAt:    timestamppb.New(captured),
			},
		}))
		if err != nil {
			t.Fatalf("CreateContextMemory %d: %v", i, err)
		}
		workIDs = append(workIDs, response.Msg.GetMemory().GetId())
	}

	page1, err := alice.client.QueryMemories(ctx, connect.NewRequest(&knowledgev1.QueryMemoriesRequest{
		Layer:      memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT),
		Categories: []string{"work"},
		Tags:       []string{"alpha"},
		Q:          stringPointer("Roadmap"),
		Sort:       knowledgev1.UserMemorySort_USER_MEMORY_SORT_CAPTURED_AT,
		Order:      knowledgev1.SortOrder_SORT_ORDER_DESC,
		Page:       1,
		PageSize:   2,
	}))
	if err != nil {
		t.Fatalf("QueryMemories page 1: %v", err)
	}
	if page1.Msg.GetTotal() != 3 || len(page1.Msg.GetItems()) != 2 ||
		page1.Msg.GetPage() != 1 || page1.Msg.GetPageSize() != 2 {
		t.Fatalf("page1 = %+v", page1.Msg)
	}
	if page1.Msg.GetItems()[0].GetMemory().GetTitle() != "Roadmap three" ||
		page1.Msg.GetItems()[0].GetContext() == nil {
		t.Fatalf("page1 first item = %+v", page1.Msg.GetItems()[0])
	}
	page2, err := alice.client.QueryMemories(ctx, connect.NewRequest(&knowledgev1.QueryMemoriesRequest{
		Layer:      memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT),
		Categories: []string{"work"},
		Tags:       []string{"alpha"},
		Q:          stringPointer("Roadmap"),
		Sort:       knowledgev1.UserMemorySort_USER_MEMORY_SORT_CAPTURED_AT,
		Order:      knowledgev1.SortOrder_SORT_ORDER_DESC,
		Page:       2,
		PageSize:   2,
	}))
	if err != nil {
		t.Fatalf("QueryMemories page 2: %v", err)
	}
	if page2.Msg.GetTotal() != 3 || len(page2.Msg.GetItems()) != 1 ||
		page2.Msg.GetItems()[0].GetMemory().GetTitle() != "Roadmap one" {
		t.Fatalf("page2 = %+v", page2.Msg)
	}
	bobPage, err := bob.client.QueryMemories(ctx, connect.NewRequest(&knowledgev1.QueryMemoriesRequest{
		Layer: memoryLayerPointer(knowledgev1.UserMemoryLayer_USER_MEMORY_LAYER_CONTEXT),
	}))
	if err != nil || bobPage.Msg.GetTotal() != 0 {
		t.Fatalf("bob QueryMemories = (%+v, %v)", bobPage.Msg, err)
	}

	if _, err := alice.client.DeleteMemory(ctx, connect.NewRequest(&knowledgev1.DeleteMemoryRequest{Id: id})); err != nil {
		t.Fatalf("DeleteMemory: %v", err)
	}
	_, err = alice.client.GetMemory(ctx, connect.NewRequest(&knowledgev1.GetMemoryRequest{Id: id}))
	requireCode(t, err, connect.CodeNotFound)
	_ = workIDs
}

func mustStruct(t *testing.T, values map[string]any) *structpb.Struct {
	t.Helper()
	message, err := structpb.NewStruct(values)
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	return message
}
