package api_test

import (
	"net/http"
	"testing"

	identityv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity/identityv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/api"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func startFavoriteClient(
	t *testing.T,
	svc *app.FavoriteService,
	actor *kernel.ActorContext,
) identityv1connect.FavoriteServiceClient {
	t.Helper()
	url, httpClient := startDataTestServer(t, actor, func(mux *http.ServeMux) {
		api.NewFavoriteHandlerWithService(svc).Mount(mux)
	})
	return identityv1connect.NewFavoriteServiceClient(httpClient, url)
}

func startTransferRequestClient(
	t *testing.T,
	svc *app.TransferRequestService,
	actor *kernel.ActorContext,
) identityv1connect.ResourceTransferRequestServiceClient {
	t.Helper()
	url, httpClient := startDataTestServer(t, actor, func(mux *http.ServeMux) {
		api.NewTransferRequestHandlerWithService(svc).Mount(mux)
	})
	return identityv1connect.NewResourceTransferRequestServiceClient(httpClient, url)
}
