package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// InboundWebhookServiceOption customizes an InboundWebhookService.
type InboundWebhookServiceOption func(*InboundWebhookService)

// WithWebhookClock overrides the clock used for timestamps.
func WithWebhookClock(now func() time.Time) InboundWebhookServiceOption {
	return func(s *InboundWebhookService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithWebhookSecretCipher wires the keyvault port used to encrypt webhook
// secrets. Without it, create and secret rotation return FailedPrecondition.
func WithWebhookSecretCipher(cipher integration.SecretCipher) InboundWebhookServiceOption {
	return func(s *InboundWebhookService) {
		s.cipher = cipher
	}
}

// WithWebhookTokenGenerator overrides the token generator (tests use a
// deterministic generator; production uses 256 bits from crypto/rand).
func WithWebhookTokenGenerator(generator integration.TokenGenerator) InboundWebhookServiceOption {
	return func(s *InboundWebhookService) {
		s.tokens = generator
	}
}

func defaultWebhookToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// CreateInboundWebhookInput is the application input for webhook creation.
type CreateInboundWebhookInput struct {
	AgentID      string
	Kind         string
	Name         *string
	Status       string
	TopicID      *string
	Instructions *string
	Secret       *string
	Verification map[string]any
	Config       map[string]any
	ConnectorID  *string
	DedupeKey    *string
}

// CreateInboundWebhookResult returns the stored safe view and the plaintext
// secret shown exactly once.
type CreateInboundWebhookResult struct {
	Webhook *store.InboundWebhookRecord
	Secret  string
}

// UpdateInboundWebhookInput is the partial update accepted by Update.
type UpdateInboundWebhookInput struct {
	Name         store.Optional[*string]
	Instructions store.Optional[*string]
	Status       store.Optional[string]
	Config       store.Optional[map[string]any]
	TopicID      store.Optional[*string]
}

// InboundWebhookFilter filters the scoped webhook list.
type InboundWebhookFilter struct {
	AgentID       *string
	ConnectorID   *string
	TopicID       *string
	Kind          string
	IncludeHidden bool
}

// InboundWebhookService implements the inbound webhook lifecycle over
// InboundWebhookStore with keyvault secret handling.
type InboundWebhookService struct {
	db      *sql.DB
	members *store.MembershipStore
	cipher  integration.SecretCipher
	tokens  integration.TokenGenerator
	now     func() time.Time
}

// NewInboundWebhookService creates the inbound webhook application service.
func NewInboundWebhookService(
	db *sql.DB,
	opts ...InboundWebhookServiceOption,
) *InboundWebhookService {
	s := &InboundWebhookService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     time.Now,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *InboundWebhookService) webhookStore(actor Actor) *store.InboundWebhookStore {
	return store.NewInboundWebhookStore(s.db, store.InboundWebhookStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func (s *InboundWebhookService) resolveSecret(
	explicit *string,
) (plaintext string, ciphertext string, err error) {
	if explicit != nil && *explicit != "" {
		if err := core.ValidateWebhookSecret(*explicit); err != nil {
			return "", "", validationError(err)
		}
		plaintext = *explicit
	} else {
		generator := s.tokens
		if generator == nil {
			generator = defaultWebhookToken
		}
		generated, genErr := generator()
		if genErr != nil {
			return "", "", internalError("generate webhook token", genErr)
		}
		plaintext = generated
	}
	if s.cipher == nil {
		return "", "", failedPrecondition("secure webhook secret storage is unavailable")
	}
	encrypted, encErr := s.cipher.Encrypt(plaintext)
	if encErr != nil {
		return "", "", internalError("encrypt webhook secret", encErr)
	}
	return plaintext, encrypted, nil
}

// CreateInboundWebhook inserts one scoped webhook and returns its plaintext
// secret once.
func (s *InboundWebhookService) CreateInboundWebhook(
	ctx context.Context,
	actor Actor,
	input CreateInboundWebhookInput,
) (*CreateInboundWebhookResult, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if !core.IsValidWebhookKind(input.Kind) {
		return nil, badRequest("kind must be generic or mcp_events")
	}
	if strings.TrimSpace(input.AgentID) == "" {
		return nil, badRequest("agentId is required")
	}
	status := input.Status
	if status == "" {
		status = core.DefaultWebhookStatus(input.Kind)
	} else {
		if !core.IsValidWebhookStatus(status) {
			return nil, badRequest("status must be a known webhook status")
		}
		if status == core.WebhookStatusDeleting {
			return nil, badRequest("status cannot be set to deleting on create")
		}
	}
	if err := core.ValidateWebhookName(input.Name); err != nil {
		return nil, validationError(err)
	}
	if err := core.ValidateWebhookInstructions(input.Instructions); err != nil {
		return nil, validationError(err)
	}
	if err := core.ValidateWebhookDedupeKey(input.DedupeKey); err != nil {
		return nil, validationError(err)
	}
	if input.TopicID != nil && strings.TrimSpace(*input.TopicID) == "" {
		return nil, badRequest("topicId must not be empty")
	}
	if input.ConnectorID != nil && strings.TrimSpace(*input.ConnectorID) == "" {
		return nil, badRequest("connectorId must not be empty")
	}
	plaintext, ciphertext, err := s.resolveSecret(input.Secret)
	if err != nil {
		return nil, err
	}
	rec, err := s.webhookStore(normalized).Create(ctx, store.CreateInboundWebhookInput{
		Kind:             input.Kind,
		AgentID:          input.AgentID,
		Name:             input.Name,
		Status:           status,
		TopicID:          input.TopicID,
		Instructions:     input.Instructions,
		SecretCiphertext: &ciphertext,
		Verification:     input.Verification,
		Config:           input.Config,
		ConnectorID:      input.ConnectorID,
		DedupeKey:        input.DedupeKey,
	})
	if err != nil {
		return nil, mapStoreError("create inbound webhook", err)
	}
	return &CreateInboundWebhookResult{Webhook: rec, Secret: plaintext}, nil
}

// GetInboundWebhook returns one scoped webhook without its secret.
func (s *InboundWebhookService) GetInboundWebhook(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.InboundWebhookRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.webhookStore(normalized).FindByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("webhook not found")
	}
	if err != nil {
		return nil, mapStoreError("get inbound webhook", err)
	}
	return rec, nil
}

// ListInboundWebhooks lists scoped webhooks without secrets.
func (s *InboundWebhookService) ListInboundWebhooks(
	ctx context.Context,
	actor Actor,
	filter InboundWebhookFilter,
) ([]*store.InboundWebhookRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if filter.Kind != "" && !core.IsValidWebhookKind(filter.Kind) {
		return nil, badRequest("kind must be generic or mcp_events")
	}
	items, err := s.webhookStore(normalized).Query(ctx, store.QueryInboundWebhooksParams{
		AgentID:       filter.AgentID,
		ConnectorID:   filter.ConnectorID,
		TopicID:       filter.TopicID,
		Kind:          filter.Kind,
		IncludeHidden: filter.IncludeHidden,
	})
	if err != nil {
		return nil, mapStoreError("list inbound webhooks", err)
	}
	return items, nil
}

// UpdateInboundWebhook patches one scoped webhook without exposing secrets.
func (s *InboundWebhookService) UpdateInboundWebhook(
	ctx context.Context,
	actor Actor,
	id string,
	input UpdateInboundWebhookInput,
) (*store.InboundWebhookRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if !input.Name.Set && !input.Instructions.Set && !input.Status.Set &&
		!input.Config.Set && !input.TopicID.Set {
		return nil, badRequest("at least one updatable field is required")
	}
	webhookStore := s.webhookStore(normalized)
	target, err := webhookStore.FindByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("webhook not found")
	}
	if err != nil {
		return nil, mapStoreError("get inbound webhook", err)
	}
	if access.workspace {
		configChange := input.Name.Set || input.Instructions.Set || input.Config.Set || input.TopicID.Set
		if configChange && !core.CanConfigureInboundWebhook(normalized.UserID, target.UserID) {
			return nil, forbidden("only the member who created this webhook can change what it runs")
		}
		if !core.CanManageInboundWebhook(access.role, normalized.UserID, target.UserID) {
			return nil, forbidden("only the creator or a workspace owner/admin can manage this webhook")
		}
	}
	if input.Name.Set && input.Name.Value != nil {
		if err := core.ValidateWebhookName(input.Name.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if input.Instructions.Set && input.Instructions.Value != nil {
		if err := core.ValidateWebhookInstructions(input.Instructions.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if input.Status.Set {
		if !core.IsValidWebhookStatus(input.Status.Value) {
			return nil, badRequest("status must be a known webhook status")
		}
		if input.Status.Value == core.WebhookStatusDeleting {
			return nil, badRequest("status cannot be set to deleting; use DeleteInboundWebhook")
		}
	}
	if input.Config.Set && input.Config.Value == nil {
		return nil, badRequest("config must be an object")
	}
	if input.TopicID.Set && input.TopicID.Value != nil && strings.TrimSpace(*input.TopicID.Value) == "" {
		return nil, badRequest("topicId must not be empty")
	}
	rec, err := webhookStore.Update(ctx, id, store.InboundWebhookUpdate{
		Name:         input.Name,
		Instructions: input.Instructions,
		Status:       input.Status,
		Config:       input.Config,
		TopicID:      input.TopicID,
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("webhook not found")
	}
	if err != nil {
		return nil, mapStoreError("update inbound webhook", err)
	}
	return rec, nil
}

// DeleteInboundWebhook hard-deletes one scoped webhook.
func (s *InboundWebhookService) DeleteInboundWebhook(
	ctx context.Context,
	actor Actor,
	id string,
) error {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return err
	}
	webhookStore := s.webhookStore(normalized)
	target, err := webhookStore.FindByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("webhook not found")
	}
	if err != nil {
		return mapStoreError("get inbound webhook", err)
	}
	if access.workspace && !core.CanManageInboundWebhook(access.role, normalized.UserID, target.UserID) {
		return forbidden("only the creator or a workspace owner/admin can delete this webhook")
	}
	if err := webhookStore.Delete(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("webhook not found")
		}
		return mapStoreError("delete inbound webhook", err)
	}
	return nil
}

// RotateInboundWebhookSecret replaces the webhook secret and returns the
// plaintext once.
func (s *InboundWebhookService) RotateInboundWebhookSecret(
	ctx context.Context,
	actor Actor,
	id string,
	explicitSecret *string,
) (*CreateInboundWebhookResult, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	webhookStore := s.webhookStore(normalized)
	target, err := webhookStore.FindByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("webhook not found")
	}
	if err != nil {
		return nil, mapStoreError("get inbound webhook", err)
	}
	if access.workspace && !core.CanConfigureInboundWebhook(normalized.UserID, target.UserID) {
		return nil, forbidden("only the member who created this webhook can rotate its key")
	}
	plaintext, ciphertext, err := s.resolveSecret(explicitSecret)
	if err != nil {
		return nil, err
	}
	rec, err := webhookStore.RotateSecret(ctx, id, ciphertext)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("webhook not found")
	}
	if err != nil {
		return nil, mapStoreError("rotate inbound webhook secret", err)
	}
	return &CreateInboundWebhookResult{Webhook: rec, Secret: plaintext}, nil
}
