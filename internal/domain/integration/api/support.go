package api

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	integrationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/app"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/redis/messengerlink"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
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
	clock              func() time.Time
	cipher             integration.SecretCipher
	tokens             integration.TokenGenerator
	ssrfConfig         *ssrf.Config
	mcpTimeout         time.Duration
	elicitation        *mcp.ElicitationService
	elicitationTimeout time.Duration
	linkTokens         *messengerlink.Store
}

// HandlerOption configures the integration ConnectRPC handlers.
type HandlerOption func(*handlerConfig)

// WithClock overrides the clock used for timestamps and expiry checks.
func WithClock(now func() time.Time) HandlerOption {
	return func(c *handlerConfig) {
		if now != nil {
			c.clock = now
		}
	}
}

// WithSecretCipher wires the keyvault port used to encrypt connector
// credentials and inbound webhook secrets.
func WithSecretCipher(cipher integration.SecretCipher) HandlerOption {
	return func(c *handlerConfig) {
		c.cipher = cipher
	}
}

// WithTokenGenerator overrides inbound webhook token generation (tests use a
// deterministic generator).
func WithTokenGenerator(generator integration.TokenGenerator) HandlerOption {
	return func(c *handlerConfig) {
		c.tokens = generator
	}
}

// WithMCPSSRFConfig overrides the SSRF policy used by remote MCP connector
// operations. Tests use a loopback-only allow list for local fake servers.
func WithMCPSSRFConfig(cfg ssrf.Config) HandlerOption {
	return func(c *handlerConfig) {
		copied := cfg
		c.ssrfConfig = &copied
	}
}

// WithMCPTimeout bounds one remote MCP connector operation.
func WithMCPTimeout(timeout time.Duration) HandlerOption {
	return func(c *handlerConfig) {
		if timeout > 0 {
			c.mcpTimeout = timeout
		}
	}
}

// WithMCPElicitationService injects the remote MCP elicitation state machine.
// Production wires a persistent store; tests may use an in-memory store.
func WithMCPElicitationService(service *mcp.ElicitationService) HandlerOption {
	return func(c *handlerConfig) {
		if service != nil {
			c.elicitation = service
		}
	}
}

// WithMCPElicitationTimeout bounds pending remote MCP input_required items.
func WithMCPElicitationTimeout(timeout time.Duration) HandlerOption {
	return func(c *handlerConfig) {
		if timeout > 0 {
			c.elicitationTimeout = timeout
		}
	}
}

// WithMessengerLinkTokenStore injects the Redis-backed link token store.
func WithMessengerLinkTokenStore(store *messengerlink.Store) HandlerOption {
	return func(c *handlerConfig) {
		if store != nil {
			c.linkTokens = store
		}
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
		return nil, fmt.Errorf("invalid timestamp: %w", err)
	}
	return ts, nil
}

func toProtoOptionalTimestamp(value *time.Time) (*timestamppb.Timestamp, error) {
	if value == nil {
		return nil, nil
	}
	return toProtoTimestamp(*value)
}

func timestampFromProto(value *timestamppb.Timestamp, field string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, invalidArgument(field + " is invalid")
	}
	converted := value.AsTime()
	return &converted, nil
}

func toProtoStruct(value map[string]any) (*structpb.Struct, error) {
	if value == nil {
		return nil, nil
	}
	converted, err := structpb.NewStruct(value)
	if err != nil {
		return nil, fmt.Errorf("encode struct: %w", err)
	}
	return converted, nil
}

func toProtoValue(value any) (*structpb.Value, error) {
	if value == nil {
		return nil, nil
	}
	converted, err := structpb.NewValue(value)
	if err != nil {
		return nil, fmt.Errorf("encode value: %w", err)
	}
	return converted, nil
}

func structFromProto(value *structpb.Struct) map[string]any {
	if value == nil {
		return nil
	}
	return value.AsMap()
}

func optionalStringFromProto(value *integrationv1.NullableString) store.Optional[*string] {
	if value == nil {
		return store.Optional[*string]{}
	}
	if value.Value == nil {
		return store.ClearOptional[*string]()
	}
	copied := *value.Value
	return store.SetOptional(&copied)
}

// optionalRequiredStringFromProto maps tri-state NullableString onto a NOT
// NULL string column: absent leaves it unchanged, present without value sets
// the empty string so app validation rejects the clear.
func optionalRequiredStringFromProto(value *integrationv1.NullableString) store.Optional[string] {
	if value == nil {
		return store.Optional[string]{}
	}
	if value.Value == nil {
		return store.SetOptional("")
	}
	return store.SetOptional(*value.Value)
}

func optionalStructFromProto(value *integrationv1.NullableStruct) store.Optional[map[string]any] {
	if value == nil {
		return store.Optional[map[string]any]{}
	}
	if value.Value == nil {
		return store.ClearOptional[map[string]any]()
	}
	return store.SetOptional(value.Value.AsMap())
}

func optionalValueFromProto(value *integrationv1.NullableValue) store.Optional[any] {
	if value == nil {
		return store.Optional[any]{}
	}
	if value.Value == nil {
		return store.ClearOptional[any]()
	}
	return store.SetOptional(value.Value.AsInterface())
}

func optionalBoolFromProto(value *integrationv1.NullableBool) store.Optional[bool] {
	if value == nil {
		return store.Optional[bool]{}
	}
	if value.Value == nil {
		return store.Optional[bool]{}
	}
	return store.SetOptional(*value.Value)
}

func deviceMetadataFromProto(value *structpb.Struct) (map[string]string, error) {
	if value == nil {
		return nil, nil
	}
	out := make(map[string]string, len(value.Fields))
	for key, field := range value.Fields {
		if field == nil {
			return nil, invalidArgument("metadata values must be strings")
		}
		text, ok := field.Kind.(*structpb.Value_StringValue)
		if !ok {
			return nil, invalidArgument("metadata values must be strings")
		}
		out[key] = text.StringValue
	}
	return out, nil
}

func deviceRegistrationFromProto(
	deviceID, identitySource string,
	hostname, platform, architecture *string,
	metadata *structpb.Struct,
) (store.RegisterDeviceInput, error) {
	meta, err := deviceMetadataFromProto(metadata)
	if err != nil {
		return store.RegisterDeviceInput{}, err
	}
	return store.RegisterDeviceInput{
		DeviceID:       deviceID,
		IdentitySource: identitySource,
		Hostname:       hostname,
		Platform:       platform,
		Architecture:   architecture,
		Metadata:       meta,
	}, nil
}
