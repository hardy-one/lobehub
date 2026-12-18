package kernel

import "context"

// actorContextKey is the unexported context key used to carry the verified
// actor context from the edge authn layer to request handlers.
type actorContextKey struct{}

// WithActorContext returns a child context carrying actor. It is the trusted
// boundary between the edge authn layer and domain request handlers: only the
// authn layer (or a test simulating it) should call it with a verified
// ActorContext, never with values parsed from client request fields or
// headers. Passing a nil actor or nil ctx returns ctx unchanged.
func WithActorContext(ctx context.Context, actor *ActorContext) context.Context {
	if ctx == nil || actor == nil {
		return ctx
	}
	return context.WithValue(ctx, actorContextKey{}, actor)
}

// ActorContextFrom returns the verified ActorContext injected by the edge
// authn layer, if any. Handlers must use this helper instead of reading
// identity from request fields or headers.
func ActorContextFrom(ctx context.Context) (*ActorContext, bool) {
	if ctx == nil {
		return nil, false
	}
	actor, ok := ctx.Value(actorContextKey{}).(*ActorContext)
	if !ok || actor == nil {
		return nil, false
	}
	return actor, true
}
