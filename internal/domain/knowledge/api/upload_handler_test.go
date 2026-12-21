package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	knowledgev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge"
	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type uploadTestServer struct {
	client knowledgev1connect.UploadServiceClient
}

func startUploadServer(
	t *testing.T,
	handler *api.UploadServiceHandler,
	actor *kernel.ActorContext,
	opts ...connect.ClientOption,
) uploadTestServer {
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
	return uploadTestServer{
		client: knowledgev1connect.NewUploadServiceClient(newH2CClient(t), server.URL, opts...),
	}
}

func TestUploadServiceHandlerRequiresActor(t *testing.T) {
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
			server := startUploadServer(t, api.NewUploadServiceHandler(nil), tc.actor)
			calls := map[string]func() error{
				"InitiateUpload": func() error {
					_, err := server.client.InitiateUpload(ctx, connect.NewRequest(&knowledgev1.InitiateUploadRequest{
						Pathname: "files/a.txt", Size: 1,
					}))
					return err
				},
				"GetUpload": func() error {
					_, err := server.client.GetUpload(ctx, connect.NewRequest(&knowledgev1.GetUploadRequest{
						Id: "upload-1",
					}))
					return err
				},
				"UpdateUploadPart": func() error {
					_, err := server.client.UpdateUploadPart(ctx, connect.NewRequest(&knowledgev1.UpdateUploadPartRequest{
						Id: "upload-1", MultipartUploadId: "mp-1", PartNumber: 1,
					}))
					return err
				},
				"CompleteUpload": func() error {
					_, err := server.client.CompleteUpload(ctx, connect.NewRequest(&knowledgev1.CompleteUploadRequest{
						Id: "upload-1", FileType: "text/plain", Name: "a.txt",
					}))
					return err
				},
				"AbortUpload": func() error {
					_, err := server.client.AbortUpload(ctx, connect.NewRequest(&knowledgev1.AbortUploadRequest{
						Id: "upload-1",
					}))
					return err
				},
				"ListUploads": func() error {
					_, err := server.client.ListUploads(ctx, connect.NewRequest(&knowledgev1.ListUploadsRequest{}))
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

func TestUploadServiceHandlerValidationAndNilDB(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server := startUploadServer(
		t, api.NewUploadServiceHandler(nil), browserActor(t, "alice", ""),
	)

	tests := []struct {
		name string
		call func() error
	}{
		{
			name: "initiate missing pathname",
			call: func() error {
				_, err := server.client.InitiateUpload(ctx, connect.NewRequest(&knowledgev1.InitiateUploadRequest{
					Size: 1,
				}))
				return err
			},
		},
		{
			name: "initiate negative size",
			call: func() error {
				_, err := server.client.InitiateUpload(ctx, connect.NewRequest(&knowledgev1.InitiateUploadRequest{
					Pathname: "files/a", Size: -1,
				}))
				return err
			},
		},
		{
			name: "initiate multipart zero size",
			call: func() error {
				_, err := server.client.InitiateUpload(ctx, connect.NewRequest(&knowledgev1.InitiateUploadRequest{
					Pathname: "files/a", Size: 0, Multipart: boolPointer(true),
				}))
				return err
			},
		},
		{
			name: "initiate zero part size",
			call: func() error {
				_, err := server.client.InitiateUpload(ctx, connect.NewRequest(&knowledgev1.InitiateUploadRequest{
					Pathname: "files/a", Size: 10, Multipart: boolPointer(true),
					PartSize: int32Pointer(0),
				}))
				return err
			},
		},
		{
			name: "initiate too many parts",
			call: func() error {
				_, err := server.client.InitiateUpload(ctx, connect.NewRequest(&knowledgev1.InitiateUploadRequest{
					Pathname: "files/a", Size: 100_001, Multipart: boolPointer(true),
					PartSize: int32Pointer(1),
				}))
				return err
			},
		},
		{
			name: "get missing selector",
			call: func() error {
				_, err := server.client.GetUpload(ctx, connect.NewRequest(&knowledgev1.GetUploadRequest{}))
				return err
			},
		},
		{
			name: "update part missing multipart id",
			call: func() error {
				_, err := server.client.UpdateUploadPart(ctx, connect.NewRequest(&knowledgev1.UpdateUploadPartRequest{
					Id: "upload-1", PartNumber: 1,
				}))
				return err
			},
		},
		{
			name: "update part zero part number",
			call: func() error {
				_, err := server.client.UpdateUploadPart(ctx, connect.NewRequest(&knowledgev1.UpdateUploadPartRequest{
					Id: "upload-1", MultipartUploadId: "mp-1",
				}))
				return err
			},
		},
		{
			name: "complete missing file type",
			call: func() error {
				_, err := server.client.CompleteUpload(ctx, connect.NewRequest(&knowledgev1.CompleteUploadRequest{
					Id: "upload-1", Name: "a.txt",
				}))
				return err
			},
		},
		{
			name: "complete missing name",
			call: func() error {
				_, err := server.client.CompleteUpload(ctx, connect.NewRequest(&knowledgev1.CompleteUploadRequest{
					Id: "upload-1", FileType: "text/plain",
				}))
				return err
			},
		},
		{
			name: "complete negative size",
			call: func() error {
				_, err := server.client.CompleteUpload(ctx, connect.NewRequest(&knowledgev1.CompleteUploadRequest{
					Id: "upload-1", FileType: "text/plain", Name: "a.txt",
					Size: int32Pointer(-1),
				}))
				return err
			},
		},
		{
			name: "abort missing selector",
			call: func() error {
				_, err := server.client.AbortUpload(ctx, connect.NewRequest(&knowledgev1.AbortUploadRequest{}))
				return err
			},
		},
		{
			name: "list zero limit",
			call: func() error {
				_, err := server.client.ListUploads(ctx, connect.NewRequest(&knowledgev1.ListUploadsRequest{
					Limit: int32Pointer(0),
				}))
				return err
			},
		},
		{
			name: "list excessive limit",
			call: func() error {
				_, err := server.client.ListUploads(ctx, connect.NewRequest(&knowledgev1.ListUploadsRequest{
					Limit: int32Pointer(101),
				}))
				return err
			},
		},
		{
			name: "list negative offset",
			call: func() error {
				_, err := server.client.ListUploads(ctx, connect.NewRequest(&knowledgev1.ListUploadsRequest{
					Offset: int32Pointer(-1),
				}))
				return err
			},
		},
		{
			name: "list unspecified status",
			call: func() error {
				_, err := server.client.ListUploads(ctx, connect.NewRequest(&knowledgev1.ListUploadsRequest{
					Statuses: []knowledgev1.UploadStatus{knowledgev1.UploadStatus_UPLOAD_STATUS_UNSPECIFIED},
				}))
				return err
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}

	validCalls := map[string]func() error{
		"InitiateUpload": func() error {
			_, err := server.client.InitiateUpload(ctx, connect.NewRequest(&knowledgev1.InitiateUploadRequest{
				Pathname: "files/a", Size: 1,
			}))
			return err
		},
		"GetUpload": func() error {
			_, err := server.client.GetUpload(ctx, connect.NewRequest(&knowledgev1.GetUploadRequest{
				Id: "upload-1",
			}))
			return err
		},
		"UpdateUploadPart": func() error {
			_, err := server.client.UpdateUploadPart(ctx, connect.NewRequest(&knowledgev1.UpdateUploadPartRequest{
				Id: "upload-1", MultipartUploadId: "mp-1", PartNumber: 1,
			}))
			return err
		},
		"CompleteUpload": func() error {
			_, err := server.client.CompleteUpload(ctx, connect.NewRequest(&knowledgev1.CompleteUploadRequest{
				Id: "upload-1", FileType: "text/plain", Name: "a.txt",
			}))
			return err
		},
		"AbortUpload": func() error {
			_, err := server.client.AbortUpload(ctx, connect.NewRequest(&knowledgev1.AbortUploadRequest{
				Id: "upload-1",
			}))
			return err
		},
		"ListUploads": func() error {
			_, err := server.client.ListUploads(ctx, connect.NewRequest(&knowledgev1.ListUploadsRequest{}))
			return err
		},
	}
	for name, call := range validCalls {
		t.Run("nil db "+name, func(t *testing.T) {
			requireCode(t, call(), connect.CodeInternal)
		})
	}
}

func boolPointer(value bool) *bool {
	return &value
}
