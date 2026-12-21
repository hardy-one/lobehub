package api

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// resolveBusinessActor extracts the verified actor from the request context.
func resolveBusinessActor(ctx context.Context) (*kernel.ActorContext, error) {
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" ||
		actor.PrincipalType() == kernel.PrincipalAnonymous ||
		!actor.PrincipalType().IsValid() {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func toAppActor(actor *kernel.ActorContext) app.Actor {
	return app.Actor{UserID: actor.UserID(), WorkspaceID: actor.WorkspaceID()}
}

// actorMayReadKeyVaults mirrors the baseline isFullAccessApiKey check:
// restricted API keys must not exfiltrate decrypted provider credentials.
func actorMayReadKeyVaults(actor *kernel.ActorContext) bool {
	if actor == nil {
		return false
	}
	scopes := actor.APIKeyScopes()
	if scopes == nil {
		return true
	}
	for _, scope := range scopes {
		if scope == "*" {
			return true
		}
	}
	return false
}
