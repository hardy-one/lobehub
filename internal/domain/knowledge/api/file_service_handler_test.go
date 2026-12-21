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

func TestFileServiceHandlerRequiresActor(t *testing.T) {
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
			server := startFileServer(t, api.NewFileServiceHandler(nil), tc.actor)
			calls := map[string]func() error{
				"CreateFile": func() error {
					_, err := server.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
						FileType: "text/plain", Name: "a.txt", Size: 1, Url: "files/a.txt",
					}))
					return err
				},
				"GetFile": func() error {
					_, err := server.client.GetFile(ctx, connect.NewRequest(&knowledgev1.GetFileRequest{Id: "file_1"}))
					return err
				},
				"ListFiles": func() error {
					_, err := server.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{}))
					return err
				},
				"UpdateFile": func() error {
					_, err := server.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
						Id: "file_1", Value: &knowledgev1.UpdateFileValue{Name: stringPointer("x")},
					}))
					return err
				},
				"DeleteFile": func() error {
					_, err := server.client.DeleteFile(ctx, connect.NewRequest(&knowledgev1.DeleteFileRequest{Id: "file_1"}))
					return err
				},
				"DeleteFiles": func() error {
					_, err := server.client.DeleteFiles(ctx, connect.NewRequest(&knowledgev1.DeleteFilesRequest{
						Ids: []string{"file_1"},
					}))
					return err
				},
				"GetFileAccessURL": func() error {
					_, err := server.client.GetFileAccessURL(ctx, connect.NewRequest(&knowledgev1.GetFileAccessURLRequest{
						Id: "file_1",
					}))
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

func TestFileServiceHandlerValidationBeforeDatabase(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server := startFileServer(t, api.NewFileServiceHandler(nil), browserActor(t, "alice", ""))

	tests := []struct {
		name string
		call func() error
	}{
		{
			name: "create missing file_type",
			call: func() error {
				_, err := server.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
					Name: "a.txt", Size: 1, Url: "files/a.txt",
				}))
				return err
			},
		},
		{
			name: "create negative size",
			call: func() error {
				_, err := server.client.CreateFile(ctx, connect.NewRequest(&knowledgev1.CreateFileRequest{
					FileType: "text/plain", Name: "a.txt", Size: -1, Url: "files/a.txt",
				}))
				return err
			},
		},
		{
			name: "list zero limit",
			call: func() error {
				_, err := server.client.ListFiles(ctx, connect.NewRequest(&knowledgev1.ListFilesRequest{
					Limit: int32Pointer(0),
				}))
				return err
			},
		},
		{
			name: "update missing value",
			call: func() error {
				_, err := server.client.UpdateFile(ctx, connect.NewRequest(&knowledgev1.UpdateFileRequest{
					Id: "file_1",
				}))
				return err
			},
		},
		{
			name: "delete invalid mode",
			call: func() error {
				_, err := server.client.DeleteFile(ctx, connect.NewRequest(&knowledgev1.DeleteFileRequest{
					Id: "file_1", Mode: knowledgev1.FileDeleteMode(99),
				}))
				return err
			},
		},
		{
			name: "delete files blank id",
			call: func() error {
				_, err := server.client.DeleteFiles(ctx, connect.NewRequest(&knowledgev1.DeleteFilesRequest{
					Ids: []string{"file_1", ""},
				}))
				return err
			},
		},
		{
			name: "access url missing id",
			call: func() error {
				_, err := server.client.GetFileAccessURL(ctx, connect.NewRequest(&knowledgev1.GetFileAccessURLRequest{}))
				return err
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}

	emptyDelete, err := server.client.DeleteFiles(ctx, connect.NewRequest(&knowledgev1.DeleteFilesRequest{}))
	if err != nil || emptyDelete.Msg.GetDeleted() != 0 {
		t.Fatalf("empty DeleteFiles = (%+v, %v), want 0", emptyDelete, err)
	}
}
