package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"math"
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
	State        map[string]any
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
	// ExpectedConfig optionally supplies the config the caller observed.
	// When set with a config patch, the update is compare-and-set and fails
	// with Conflict when another edit changed the stored config.
	ExpectedConfig *map[string]any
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

type webhookDeliveryTarget struct {
	channelID string
	threadID  *string
}

func webhookDeliveryTargets(config map[string]any) []webhookDeliveryTarget {
	if config == nil {
		return nil
	}
	var targets []webhookDeliveryTarget
	if delivery, ok := config["delivery"].(map[string]any); ok {
		if channelID, ok := delivery["channelId"].(string); ok && channelID != "" {
			target := webhookDeliveryTarget{channelID: channelID}
			if threadID, ok := delivery["threadId"].(string); ok {
				copied := threadID
				target.threadID = &copied
			}
			targets = append(targets, target)
		}
	}
	if routes, ok := config["routes"].([]any); ok {
		for _, rawRoute := range routes {
			route, ok := rawRoute.(map[string]any)
			if !ok {
				continue
			}
			channelID, ok := route["channelId"].(string)
			if !ok || channelID == "" {
				continue
			}
			target := webhookDeliveryTarget{channelID: channelID}
			if threadID, ok := route["threadId"].(string); ok {
				copied := threadID
				target.threadID = &copied
			}
			targets = append(targets, target)
		}
	}
	return targets
}

func (s *InboundWebhookService) validateChannelTargets(
	ctx context.Context,
	whStore *store.InboundWebhookStore,
	agentID string,
	config map[string]any,
) error {
	for _, target := range webhookDeliveryTargets(config) {
		if err := whStore.ValidateChannelDelivery(ctx, agentID, target.channelID, target.threadID); err != nil {
			return mapStoreError("validate inbound webhook channel delivery", err)
		}
	}
	return nil
}

func (s *InboundWebhookService) validatePinnedTopic(
	ctx context.Context,
	whStore *store.InboundWebhookStore,
	agentID, ownerUserID string,
	config map[string]any,
) error {
	if config == nil || config["topicMode"] != core.GenericWebhookTopicModeReuse {
		return nil
	}
	topicID, ok := config["topicId"].(string)
	if !ok || topicID == "" {
		return nil
	}
	if err := whStore.ValidateTopicReference(ctx, agentID, ownerUserID, topicID); err != nil {
		if errors.Is(err, store.ErrReferenceViolation) {
			return badRequest("pick one of your own topics of this agent")
		}
		return mapStoreError("validate inbound webhook pinned topic", err)
	}
	return nil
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

	// Baseline create flows synthesize the per-kind defaults: generic configs
	// default autoApprove=false/topicMode=new, MCP configs default arguments={}
	// and the per-kind verification scheme is the documented default when the
	// optional raw column is omitted. Explicit values are still validated
	// strictly.
	configInput := core.CloneWebhookMap(input.Config)
	if configInput == nil {
		configInput = map[string]any{}
	}
	if input.Kind == core.WebhookKindGeneric {
		if _, ok := configInput["autoApprove"]; !ok {
			configInput["autoApprove"] = false
		}
		if _, ok := configInput["topicMode"]; !ok {
			configInput["topicMode"] = core.GenericWebhookTopicModeNew
		}
	} else {
		if _, ok := configInput["arguments"]; !ok {
			configInput["arguments"] = map[string]any{}
		}
	}
	verificationInput := core.CloneWebhookMap(input.Verification)
	if verificationInput == nil {
		verificationInput = core.DefaultWebhookVerification(input.Kind)
	}
	stateInput := core.CloneWebhookMap(input.State)
	if stateInput == nil {
		stateInput = map[string]any{}
	}
	data, err := core.NormalizeWebhookData(input.Kind, configInput, stateInput, verificationInput)
	if err != nil {
		return nil, validationError(err)
	}
	if input.Kind == core.WebhookKindGeneric && data.Config["topicMode"] != core.GenericWebhookTopicModeReuse {
		delete(data.Config, "topicId")
	}

	whStore := s.webhookStore(normalized)
	if err := s.validatePinnedTopic(ctx, whStore, input.AgentID, normalized.UserID, data.Config); err != nil {
		return nil, err
	}
	if err := s.validateChannelTargets(ctx, whStore, input.AgentID, data.Config); err != nil {
		return nil, err
	}
	plaintext, ciphertext, err := s.resolveSecret(input.Secret)
	if err != nil {
		return nil, err
	}
	rec, err := whStore.CreateWithLimits(ctx, store.CreateInboundWebhookInput{
		Kind:             input.Kind,
		AgentID:          input.AgentID,
		Name:             input.Name,
		Status:           status,
		TopicID:          input.TopicID,
		Instructions:     input.Instructions,
		SecretCiphertext: &ciphertext,
		Verification:     data.Verification,
		Config:           data.Config,
		State:            data.State,
		ConnectorID:      input.ConnectorID,
		DedupeKey:        input.DedupeKey,
	}, store.DefaultInboundWebhookLimits)
	if err != nil {
		return nil, mapStoreError("create inbound webhook", err)
	}
	auditMeta := map[string]any{
		"direction":   "inbound",
		"kind":        rec.Kind,
		"autoApprove": data.Config["autoApprove"],
	}
	if delivery, ok := data.Config["delivery"].(map[string]any); ok {
		if channelID, _ := delivery["channelId"].(string); channelID != "" {
			auditMeta["channelId"] = channelID
		}
	}
	if err := s.auditWebhook(ctx, normalized, "webhook.created", rec, auditMeta); err != nil {
		return nil, err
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

	if target.Kind == core.WebhookKindMCPEvents {
		if input.Instructions.Set || input.Status.Set || input.Config.Set || input.TopicID.Set {
			return nil, badRequest("only the name of an MCP Events subscription can be changed; ask the agent to subscribe again to change the rest")
		}
		if input.Name.Set {
			eventName, _ := target.Config["eventName"].(string)
			var name *string
			if input.Name.Value != nil {
				trimmed := strings.TrimSpace(*input.Name.Value)
				if trimmed == "" {
					name = &eventName
				} else {
					name = &trimmed
				}
			} else {
				name = &eventName
			}
			if name != nil {
				if err := core.ValidateWebhookName(name); err != nil {
					return nil, validationError(err)
				}
			}
			input.Name = store.SetOptional(name)
		}
		rec, err := webhookStore.Update(ctx, id, store.InboundWebhookUpdate{
			Name: input.Name,
		})
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("webhook not found")
		}
		if err != nil {
			return nil, mapStoreError("update inbound webhook", err)
		}
		if err := s.auditWebhook(ctx, normalized, "webhook.updated", rec, map[string]any{
			"direction": "inbound",
			"kind":      rec.Kind,
			"renamed":   true,
		}); err != nil {
			return nil, err
		}
		return rec, nil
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
	if input.TopicID.Set && input.TopicID.Value != nil && strings.TrimSpace(*input.TopicID.Value) == "" {
		return nil, badRequest("topicId must not be empty")
	}
	if input.Config.Set {
		if input.Config.Value == nil {
			return nil, badRequest("config must be an object")
		}
		normalizedConfig, err := core.NormalizeGenericWebhookConfig(input.Config.Value)
		if err != nil {
			return nil, validationError(err)
		}
		// The identifier is fixed for the row's life: renaming or editing
		// settings leaves what the Agent knows it by untouched.
		if existing, ok := target.Config["identifier"].(string); ok && existing != "" {
			normalizedConfig["identifier"] = existing
		} else {
			delete(normalizedConfig, "identifier")
		}
		if normalizedConfig["topicMode"] != core.GenericWebhookTopicModeReuse {
			delete(normalizedConfig, "topicId")
		}
		if err := s.validatePinnedTopic(ctx, webhookStore, target.AgentID, target.UserID, normalizedConfig); err != nil {
			return nil, err
		}
		if err := s.validateChannelTargets(ctx, webhookStore, target.AgentID, normalizedConfig); err != nil {
			return nil, err
		}
		input.Config = store.SetOptional(normalizedConfig)
	}
	update := store.InboundWebhookUpdate{
		Name:         input.Name,
		Instructions: input.Instructions,
		Status:       input.Status,
		Config:       input.Config,
		TopicID:      input.TopicID,
	}
	var rec *store.InboundWebhookRecord
	if input.Config.Set {
		expected := target.Config
		if input.ExpectedConfig != nil {
			expected = *input.ExpectedConfig
		}
		rec, err = webhookStore.UpdateWithExpectedConfig(ctx, id, update, expected)
	} else {
		rec, err = webhookStore.Update(ctx, id, update)
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("webhook not found")
	}
	if err != nil {
		return nil, mapStoreError("update inbound webhook", err)
	}
	auditMeta := map[string]any{"direction": "inbound", "kind": rec.Kind}
	if input.Config.Set {
		if autoApprove, ok := rec.Config["autoApprove"]; ok {
			auditMeta["autoApprove"] = autoApprove
		}
		if delivery, ok := rec.Config["delivery"].(map[string]any); ok {
			if channelID, _ := delivery["channelId"].(string); channelID != "" {
				auditMeta["channelId"] = channelID
			}
		}
	}
	if input.Status.Set {
		auditMeta["paused"] = rec.Status == core.WebhookStatusPaused
	}
	if err := s.auditWebhook(ctx, normalized, "webhook.updated", rec, auditMeta); err != nil {
		return nil, err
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
	return s.auditWebhook(ctx, normalized, "webhook.deleted", target, map[string]any{
		"direction": "inbound",
		"kind":      target.Kind,
	})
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
	if target.Kind != core.WebhookKindGeneric {
		return nil, badRequest("only generic webhooks can be rotated")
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
	if err := s.auditWebhook(ctx, normalized, "webhook.updated", rec, map[string]any{
		"direction":    "inbound",
		"kind":         rec.Kind,
		"rotatedToken": true,
	}); err != nil {
		return nil, err
	}
	return &CreateInboundWebhookResult{Webhook: rec, Secret: plaintext}, nil
}

// MergeInboundWebhookState merges state keys for one scoped webhook, optionally
// fenced by compare-and-set expectations. It returns updated=false when a CAS
// expectation no longer matches.
func (s *InboundWebhookService) MergeInboundWebhookState(
	ctx context.Context,
	actor Actor,
	id string,
	patch map[string]any,
	expected []store.InboundWebhookStateExpectation,
) (*store.InboundWebhookRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	webhookStore := s.webhookStore(normalized)
	target, err := webhookStore.FindByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, false, notFound("webhook not found")
	}
	if err != nil {
		return nil, false, mapStoreError("get inbound webhook", err)
	}
	normalizedPatch, err := core.NormalizeWebhookStateForKind(target.Kind, patch)
	if err != nil {
		return nil, false, validationError(err)
	}
	normalizedExpected := make([]store.InboundWebhookStateExpectation, 0, len(expected))
	seenKeys := make(map[string]struct{}, len(expected))
	for _, expectation := range expected {
		key := strings.TrimSpace(expectation.Key)
		if key == "" {
			return nil, false, badRequest("expected state key is required")
		}
		if _, duplicate := seenKeys[key]; duplicate {
			return nil, false, badRequest("duplicate expected state key")
		}
		seenKeys[key] = struct{}{}
		if expectation.Absent {
			if !core.IsWebhookStateKeyAllowed(target.Kind, key) {
				return nil, false, badRequest("invalid expected state key")
			}
			normalizedExpected = append(normalizedExpected, store.InboundWebhookStateExpectation{
				Key:    key,
				Absent: true,
			})
			continue
		}
		value, err := core.NormalizeWebhookStateField(target.Kind, key, expectation.Value)
		if err != nil {
			return nil, false, validationError(err)
		}
		normalizedExpected = append(normalizedExpected, store.InboundWebhookStateExpectation{
			Key:   key,
			Value: value,
		})
	}
	rec, err := webhookStore.MergeStateIf(ctx, id, normalizedPatch, normalizedExpected)
	if err != nil {
		return nil, false, mapStoreError("merge inbound webhook state", err)
	}
	if rec == nil {
		return nil, false, nil
	}
	return rec, true, nil
}

// ReserveInboundWebhookWake atomically reserves one agent run in the webhook's
// rolling window (default 30 runs per 10 minutes) and returns the updated row
// plus the window fence used by Release.
func (s *InboundWebhookService) ReserveInboundWebhookWake(
	ctx context.Context,
	actor Actor,
	id string,
	limit int,
	windowMS int64,
) (*store.InboundWebhookRecord, string, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, "", false, err
	}
	if limit < 0 {
		return nil, "", false, badRequest("limit must be positive")
	}
	if windowMS < 0 {
		return nil, "", false, badRequest("windowMs must be positive")
	}
	if limit == 0 {
		limit = core.DefaultWebhookRunsPerWindow
	}
	if windowMS == 0 {
		windowMS = core.WebhookWakeWindowDefaultMilliseconds
	}
	if windowMS > math.MaxInt64/int64(time.Millisecond) {
		return nil, "", false, badRequest("windowMs is too large")
	}
	webhookStore := s.webhookStore(normalized)
	target, err := webhookStore.FindByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, "", false, notFound("webhook not found")
	}
	if err != nil {
		return nil, "", false, mapStoreError("get inbound webhook", err)
	}
	rec, err := webhookStore.ReserveWake(ctx, id, limit, time.Duration(windowMS)*time.Millisecond)
	if err != nil {
		return nil, "", false, mapStoreError("reserve inbound webhook wake", err)
	}
	if rec == nil {
		return target, "", false, nil
	}
	window := rec.WakeWindowStartedAt.UTC().Format(time.RFC3339Nano)
	return rec, window, true, nil
}

// ReleaseInboundWebhookWake returns a reservation that never started an agent
// run, fenced by the exact window returned from Reserve.
func (s *InboundWebhookService) ReleaseInboundWebhookWake(
	ctx context.Context,
	actor Actor,
	id, wakeWindow string,
) (*store.InboundWebhookRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	trimmedWindow := strings.TrimSpace(wakeWindow)
	if trimmedWindow == "" {
		return nil, false, badRequest("wakeWindow is required")
	}
	if _, err := time.Parse(time.RFC3339Nano, trimmedWindow); err != nil {
		return nil, false, badRequest("wakeWindow must be an RFC3339 timestamp")
	}
	webhookStore := s.webhookStore(normalized)
	target, err := webhookStore.FindByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, false, notFound("webhook not found")
	}
	if err != nil {
		return nil, false, mapStoreError("get inbound webhook", err)
	}
	rec, err := webhookStore.ReleaseWake(ctx, id, trimmedWindow)
	if err != nil {
		return nil, false, mapStoreError("release inbound webhook wake", err)
	}
	if rec == nil {
		return target, false, nil
	}
	return rec, true, nil
}
