package api

import (
	"context"
	"time"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/hardy-one/lobehub-native/internal/domain/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/app"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func resolveActor(ctx context.Context) (*kernel.ActorContext, error) {
	actor, ok := kernel.ActorContextFrom(ctx)
	if !ok || actor == nil || actor.UserID() == "" || !actor.PrincipalType().IsValid() ||
		actor.PrincipalType() == kernel.PrincipalAnonymous {
		return nil, unauthenticatedError()
	}
	return actor, nil
}

func appActor(actor *kernel.ActorContext) app.Actor {
	if actor == nil {
		return app.Actor{}
	}
	return app.Actor{UserID: actor.UserID(), WorkspaceID: actor.WorkspaceID()}
}

type handlerConfig struct {
	clock                    func() time.Time
	cipher                   agent.SecretCipher
	objectDeleter            store.FileObjectDeleter
	platformCatalog          app.PlatformAgentCatalog
	interventionResolvedHook app.InterventionResolvedHook
	interventionCancelHook   app.InterventionCancelledHook
}

// HandlerOption configures the agent ConnectRPC handler.
type HandlerOption func(*handlerConfig)

// WithClock overrides the clock used for persisted timestamps and credential
// hint rotation stamps.
func WithClock(now func() time.Time) HandlerOption {
	return func(c *handlerConfig) {
		if now != nil {
			c.clock = now
		}
	}
}

// WithSecretCipher wires the keyvault port used to encrypt agent account
// credentials.
func WithSecretCipher(cipher agent.SecretCipher) HandlerOption {
	return func(c *handlerConfig) {
		c.cipher = cipher
	}
}

// WithObjectDeleter wires the stored-object cleanup port used by purge RPCs.
func WithObjectDeleter(deleter store.FileObjectDeleter) HandlerOption {
	return func(c *handlerConfig) {
		c.objectDeleter = deleter
	}
}

// WithPlatformAgentCatalog wires a platform agent catalog. Without it the
// handler behaves like the open-source build: an empty catalog.
func WithPlatformAgentCatalog(catalog app.PlatformAgentCatalog) HandlerOption {
	return func(c *handlerConfig) {
		if catalog != nil {
			c.platformCatalog = catalog
		}
	}
}

// WithInterventionResolvedHook wires the AgentRuntime continuation hook fired
// after a sealed intervention batch resolution commits.
func WithInterventionResolvedHook(hook app.InterventionResolvedHook) HandlerOption {
	return func(c *handlerConfig) {
		c.interventionResolvedHook = hook
	}
}

// WithInterventionCancelledHook wires the cancellation continuation hook.
func WithInterventionCancelledHook(hook app.InterventionCancelledHook) HandlerOption {
	return func(c *handlerConfig) {
		c.interventionCancelHook = hook
	}
}

func newHandlerConfig(opts []HandlerOption) handlerConfig {
	cfg := handlerConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

func toProtoTimestamp(value time.Time) (*timestamppb.Timestamp, error) {
	ts := timestamppb.New(value)
	if err := ts.CheckValid(); err != nil {
		return nil, err
	}
	return ts, nil
}

func toProtoOptionalTimestamp(value *time.Time) (*timestamppb.Timestamp, error) {
	if value == nil {
		return nil, nil
	}
	return toProtoTimestamp(*value)
}

func timeFromProtoOptional(value *timestamppb.Timestamp) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, invalidArgument("invalid timestamp")
	}
	parsed := value.AsTime()
	return &parsed, nil
}

func timeFromProtoRequired(value *timestamppb.Timestamp, field string) (time.Time, error) {
	if value == nil {
		return time.Time{}, invalidArgument(field + " is required")
	}
	if err := value.CheckValid(); err != nil {
		return time.Time{}, invalidArgument(field + " is invalid")
	}
	return value.AsTime(), nil
}

func int32PtrFromInt(value *int) *int32 {
	if value == nil {
		return nil
	}
	converted := int32(*value)
	return &converted
}

func intPtrFromInt32(value *int32) *int {
	if value == nil {
		return nil
	}
	converted := int(*value)
	return &converted
}

func int32Value(value int) int32 {
	return int32(value)
}

func toProtoStruct(value map[string]any) (*structpb.Struct, error) {
	if value == nil {
		return nil, nil
	}
	return structpb.NewStruct(value)
}

func toProtoValue(value any) (*structpb.Value, error) {
	if value == nil {
		return nil, nil
	}
	return structpb.NewValue(value)
}

func valueToAny(value *structpb.Value) any {
	if value == nil {
		return nil
	}
	return value.AsInterface()
}

func optionalStringFromProto(value *agentv1.NullableString) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*string]()
	}
	return store.SetOptional(value.Value)
}

func optionalStringListFromProto(value *agentv1.NullableStringList) store.Optional[[]string] {
	if value == nil {
		return store.Optional[[]string]{}
	}
	values := make([]string, len(value.Values))
	copy(values, value.Values)
	return store.SetOptional(values)
}

func optionalValueFromProto(value *agentv1.NullableValue) store.Optional[any] {
	if value == nil {
		return store.Optional[any]{}
	}
	if value.Value == nil {
		return store.SetOptional[any](nil)
	}
	return store.SetOptional[any](value.Value.AsInterface())
}

func quotaNullableStringFromProto(value *agentv1.QuotaNullableString) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*string]()
	}
	return store.SetOptional(value.Value)
}

func quotaNullableInt32FromProto(value *agentv1.QuotaNullableInt32) store.Optional[*int] {
	if value == nil {
		return store.Optional[*int]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*int]()
	}
	converted := int(*value.Value)
	return store.SetOptional(&converted)
}

func quotaNullableValueFromProto(value *agentv1.QuotaNullableValue) store.Optional[any] {
	if value == nil {
		return store.Optional[any]{}
	}
	if value.Value == nil {
		return store.SetOptional[any](nil)
	}
	return store.SetOptional[any](value.Value.AsInterface())
}

func structToMap(value *structpb.Struct) map[string]any {
	if value == nil {
		return nil
	}
	return value.AsMap()
}
