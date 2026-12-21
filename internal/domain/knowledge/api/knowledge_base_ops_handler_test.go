package api_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestKnowledgeBaseOpsHandlerRequiresActor(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, tc := range []struct {
		name  string
		actor *kernel.ActorContext
	}{
		{name: "missing actor", actor: nil},
		{name: "anonymous actor", actor: anonymousActor(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := startOpsServer(t, api.NewKnowledgeBaseHandler(nil), tc.actor)
			calls := map[string]func() error{
				"SetKnowledgeBaseVisibility": func() error {
					_, err := server.ops.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
						Id:         "kb_1",
						Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC,
					}))
					return err
				},
				"PublishKnowledgeBaseToWorkspace": func() error {
					_, err := server.ops.PublishKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishKnowledgeBaseToWorkspaceRequest{Id: "kb_1"}))
					return err
				},
				"TransferKnowledgeBase": func() error {
					_, err := server.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
						Id:                "kb_1",
						TargetWorkspaceId: stringPointer("ws_2"),
					}))
					return err
				},
				"CopyKnowledgeBaseToWorkspace": func() error {
					_, err := server.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{Id: "kb_1"}))
					return err
				},
				"ReorderKnowledgeItems": func() error {
					_, err := server.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
						KnowledgeBaseId: "kb_1",
						DragIds:         []string{"file_1"},
						TargetId:        "file_2",
						Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
					}))
					return err
				},
				"RepairKnowledgeTree": func() error {
					_, err := server.ops.RepairKnowledgeTree(ctx, connect.NewRequest(&knowledgev1.RepairKnowledgeTreeRequest{
						KnowledgeBaseId: "kb_1",
					}))
					return err
				},
				"GetKnowledgeTreeHealth": func() error {
					_, err := server.ops.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
						KnowledgeBaseId: "kb_1",
					}))
					return err
				},
				"GetAgentSpaces": func() error {
					_, err := server.ops.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
					return err
				},
			}
			for name, call := range calls {
				t.Run(name, func(t *testing.T) {
					requireCode(t, call(), connect.CodeUnauthenticated)
				})
			}
		})
	}
}

func TestKnowledgeBaseOpsHandlerValidation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server := startOpsServer(t, api.NewKnowledgeBaseHandler(nil), browserActor(t, "user_1", "ws_1"))

	cases := map[string]func() error{
		"set visibility missing id": func() error {
			_, err := server.ops.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
				Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC,
			}))
			return err
		},
		"set visibility unspecified": func() error {
			_, err := server.ops.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
				Id: "kb_1",
			}))
			return err
		},
		"publish missing id": func() error {
			_, err := server.ops.PublishKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishKnowledgeBaseToWorkspaceRequest{}))
			return err
		},
		"transfer missing id": func() error {
			_, err := server.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
				TargetWorkspaceId: stringPointer("ws_2"),
			}))
			return err
		},
		"transfer same workspace": func() error {
			_, err := server.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
				Id:                "kb_1",
				TargetWorkspaceId: stringPointer("ws_1"),
			}))
			return err
		},
		"transfer invalid visibility": func() error {
			_, err := server.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
				Id:                "kb_1",
				TargetWorkspaceId: stringPointer("ws_2"),
				TargetVisibility:  visibility(knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_UNSPECIFIED),
			}))
			return err
		},
		"copy missing id": func() error {
			_, err := server.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{}))
			return err
		},
		"reorder missing knowledge base": func() error {
			_, err := server.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
				DragIds:  []string{"file_1"},
				TargetId: "file_2",
				Position: knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
			}))
			return err
		},
		"reorder empty drag ids": func() error {
			_, err := server.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
				KnowledgeBaseId: "kb_1",
				TargetId:        "file_2",
				Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
			}))
			return err
		},
		"reorder missing target": func() error {
			_, err := server.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
				KnowledgeBaseId: "kb_1",
				DragIds:         []string{"file_1"},
				Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
			}))
			return err
		},
		"reorder invalid position": func() error {
			_, err := server.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
				KnowledgeBaseId: "kb_1",
				DragIds:         []string{"file_1"},
				TargetId:        "file_2",
			}))
			return err
		},
		"repair missing knowledge base": func() error {
			_, err := server.ops.RepairKnowledgeTree(ctx, connect.NewRequest(&knowledgev1.RepairKnowledgeTreeRequest{}))
			return err
		},
		"health missing knowledge base": func() error {
			_, err := server.ops.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{}))
			return err
		},
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			requireCode(t, call(), connect.CodeInvalidArgument)
		})
	}
}

func TestKnowledgeBaseOpsHandlerNilDBIsGenericInternal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server := startOpsServer(t, api.NewKnowledgeBaseHandler(nil), browserActor(t, "user_1", "ws_1"))

	cases := map[string]func() error{
		"set visibility": func() error {
			_, err := server.ops.SetKnowledgeBaseVisibility(ctx, connect.NewRequest(&knowledgev1.SetKnowledgeBaseVisibilityRequest{
				Id:         "kb_1",
				Visibility: knowledgev1.KnowledgeBaseVisibility_KNOWLEDGE_BASE_VISIBILITY_PUBLIC,
			}))
			return err
		},
		"publish": func() error {
			_, err := server.ops.PublishKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.PublishKnowledgeBaseToWorkspaceRequest{Id: "kb_1"}))
			return err
		},
		"transfer": func() error {
			_, err := server.ops.TransferKnowledgeBase(ctx, connect.NewRequest(&knowledgev1.TransferKnowledgeBaseRequest{
				Id:                "kb_1",
				TargetWorkspaceId: stringPointer("ws_2"),
			}))
			return err
		},
		"copy": func() error {
			_, err := server.ops.CopyKnowledgeBaseToWorkspace(ctx, connect.NewRequest(&knowledgev1.CopyKnowledgeBaseToWorkspaceRequest{Id: "kb_1"}))
			return err
		},
		"reorder": func() error {
			_, err := server.ops.ReorderKnowledgeItems(ctx, connect.NewRequest(&knowledgev1.ReorderKnowledgeItemsRequest{
				KnowledgeBaseId: "kb_1",
				DragIds:         []string{"file_1"},
				TargetId:        "file_2",
				Position:        knowledgev1.ReorderPosition_REORDER_POSITION_BEFORE,
			}))
			return err
		},
		"repair": func() error {
			_, err := server.ops.RepairKnowledgeTree(ctx, connect.NewRequest(&knowledgev1.RepairKnowledgeTreeRequest{
				KnowledgeBaseId: "kb_1",
			}))
			return err
		},
		"health": func() error {
			_, err := server.ops.GetKnowledgeTreeHealth(ctx, connect.NewRequest(&knowledgev1.GetKnowledgeTreeHealthRequest{
				KnowledgeBaseId: "kb_1",
			}))
			return err
		},
		"agent spaces": func() error {
			_, err := server.ops.GetAgentSpaces(ctx, connect.NewRequest(&knowledgev1.GetAgentSpacesRequest{}))
			return err
		},
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			err := call()
			connectErr := requireCode(t, err, connect.CodeInternal)
			if connectErr.Message() != "internal error" {
				t.Fatalf("message = %q, want generic internal error", connectErr.Message())
			}
		})
	}
}
