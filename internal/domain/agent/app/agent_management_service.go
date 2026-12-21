package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
	"github.com/hardy-one/lobehub-native/internal/domain/identity"
)

// PlatformAgentSummary is one catalog card (baseline PlatformAgentSummary).
type PlatformAgentSummary struct {
	ID              string
	Title           string
	Description     string
	Avatar          string
	BackgroundColor *string
	Tags            []string
}

// PlatformAgentDefinition is a deployment-published agent definition
// (baseline PlatformAgentDefinition). The open-source catalog returns none.
type PlatformAgentDefinition struct {
	ID               string
	Title            string
	Description      string
	Avatar           string
	BackgroundColor  *string
	SystemRole       string
	OpeningMessage   *string
	OpeningQuestions []string
	Plugins          []any
	Tags             []string
}

// PlatformAgentCatalog supplies deployment-published platform agents.
type PlatformAgentCatalog interface {
	List(ctx context.Context) ([]PlatformAgentSummary, error)
	Get(ctx context.Context, id string) (*PlatformAgentDefinition, bool, error)
}

type emptyPlatformAgentCatalog struct{}

func (emptyPlatformAgentCatalog) List(context.Context) ([]PlatformAgentSummary, error) {
	return []PlatformAgentSummary{}, nil
}

func (emptyPlatformAgentCatalog) Get(context.Context, string) (*PlatformAgentDefinition, bool, error) {
	return nil, false, nil
}

// WithPlatformAgentCatalog wires a platform agent catalog. Without it the
// service behaves like the open-source build: an empty catalog.
func WithPlatformAgentCatalog(catalog PlatformAgentCatalog) ServiceOption {
	return func(s *AgentService) {
		if catalog != nil {
			s.platformCatalog = catalog
		}
	}
}

// AgentDeleteImpact mirrors AgentDeleteImpact returned by
// lifecycle.getAgentDeleteImpact.
type AgentDeleteImpact struct {
	CreatedByOther    bool
	CreatorName       *string
	ForeignTopicCount int
	HasForeignContent bool
}

// PreparedAgentInput applies create-time validation, reserved slug stripping,
// workspace policy defaults, API config sanitization and id generation.
func (s *AgentService) prepareCreateAgentInput(
	input store.CreateAgentInput,
	access scopeAccess,
) (store.CreateAgentInput, error) {
	if input.Visibility == "" {
		input.Visibility = core.DefaultAgentVisibility
	}
	if err := validateCreateAgentInput(input); err != nil {
		return input, err
	}
	agencyConfig, err := normalizeAgencyConfig(input.AgencyConfig, access.workspace)
	if err != nil {
		return input, err
	}
	if agencyConfig != nil {
		if object, ok := agencyConfig.(map[string]any); ok {
			agencyConfig = core.SanitizeAgentAPIConfig(object)
		}
	}
	input.AgencyConfig = agencyConfig

	if input.Slug != nil {
		slug := strings.TrimSpace(*input.Slug)
		switch {
		case slug == "":
			input.Slug = nil
		case core.IsReservedAgentSlug(slug) || core.IsPlatformAgentSlug(slug):
			// stripReservedSlug: user input must never claim a builtin or
			// platform slug; a random slug is generated below.
			input.Slug = nil
		default:
			input.Slug = &slug
		}
	}
	if input.Slug == nil {
		generated, genErr := generateAgentSlug()
		if genErr != nil {
			return input, internalError("generate agent slug", genErr)
		}
		input.Slug = &generated
	}
	generatedID, err := generateAgentID()
	if err != nil {
		return input, internalError("generate agent id", err)
	}
	input.ID = generatedID
	return input, nil
}

func inboxNormalizedCopy(rec *store.AgentRecord) *store.AgentRecord {
	if rec == nil || rec.Slug == nil || *rec.Slug != core.InboxAgentSlug {
		return rec
	}
	copied := *rec
	if copied.Title == nil || strings.TrimSpace(*copied.Title) == "" {
		title := core.DefaultInboxTitle
		copied.Title = &title
	}
	if copied.Avatar == nil || strings.TrimSpace(*copied.Avatar) == "" {
		avatar := core.DefaultInboxAvatar
		copied.Avatar = &avatar
	}
	return &copied
}

// GetBuiltinAgent returns a builtin agent by slug, creating its virtual row on
// first read (baseline AgentModel.getBuiltinAgent).
func (s *AgentService) GetBuiltinAgent(
	ctx context.Context,
	actor Actor,
	slug string,
) (*store.AgentRecord, bool, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, false, nil
	}
	normalized, access, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, false, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:read"); err != nil {
		return nil, false, err
	}
	agentStore := s.agentStore(normalized)

	persist, known := core.LookupBuiltinAgentPersist(slug)
	existing, err := agentStore.GetBySlug(ctx, slug)
	if err == nil {
		if known && persist.ChatConfig != nil {
			updated, updateErr := agentStore.Update(ctx, existing.ID, store.AgentUpdate{
				ChatConfig: store.SetOptional[any](persist.ChatConfig),
			})
			if updateErr != nil {
				return nil, false, mapStoreError("update builtin agent chat config", updateErr)
			}
			return inboxNormalizedCopy(updated), true, nil
		}
		return inboxNormalizedCopy(existing), true, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, false, mapStoreError("get builtin agent", err)
	}

	if slug == core.InboxAgentSlug {
		migrated, migrateErr := agentStore.MigrateLegacyInboxAgent(ctx)
		if migrateErr == nil {
			return inboxNormalizedCopy(migrated), true, nil
		}
		if !errors.Is(migrateErr, store.ErrNotFound) {
			return nil, false, mapStoreError("migrate legacy inbox agent", migrateErr)
		}
	}
	if !known {
		return nil, false, nil
	}

	generatedID, err := generateAgentID()
	if err != nil {
		return nil, false, internalError("generate agent id", err)
	}
	input := store.CreateAgentInput{
		ID:       generatedID,
		Slug:     stringPointer(persist.Slug),
		Virtual:  true,
		Metadata: nil,
	}
	if persist.Model != "" {
		input.Model = stringPointer(persist.Model)
	}
	if persist.Provider != "" {
		input.Provider = stringPointer(persist.Provider)
	}
	if persist.ChatConfig != nil {
		input.ChatConfig = persist.ChatConfig
	}
	if access.workspace {
		input.AgencyConfig = core.ApplyWorkspaceAgencyDefaults(nil)
	}
	rec, created, err := agentStore.CreateIfAbsent(ctx, input)
	if err != nil {
		if errors.Is(err, store.ErrAgentSlugConflict) {
			// A trashed row keeps its unique slug; baseline GetBuiltinAgent
			// excludes trashed rows and resolves the slug as not found.
			return nil, false, nil
		}
		return nil, false, mapStoreError("create builtin agent", err)
	}
	if !created && persist.ChatConfig != nil {
		updated, updateErr := agentStore.Update(ctx, rec.ID, store.AgentUpdate{
			ChatConfig: store.SetOptional[any](persist.ChatConfig),
		})
		if updateErr != nil {
			return nil, false, mapStoreError("update builtin agent chat config", updateErr)
		}
		rec = updated
	}
	return inboxNormalizedCopy(rec), true, nil
}

// CreateAgentOnly creates an agent row and adds it to a chat group in one
// transaction (baseline lifecycle.createAgentOnly).
func (s *AgentService) CreateAgentOnly(
	ctx context.Context,
	actor Actor,
	groupID string,
	input store.CreateAgentInput,
) (*store.AgentRecord, error) {
	if strings.TrimSpace(groupID) == "" {
		return nil, badRequest("group id is required")
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:create"); err != nil {
		return nil, err
	}
	if access.workspace {
		meta, metaErr := s.loadGroupResourceMeta(ctx, groupID)
		if metaErr != nil {
			return nil, metaErr
		}
		if meta == nil || meta.Deleted || meta.WorkspaceID != normalized.WorkspaceID {
			return nil, notFound("group not found")
		}
		decision, evalErr := s.evaluateResourcePermission(
			ctx, normalized, identity.ResourceAgentGroup, groupID, meta, identity.ActionEdit,
		)
		if evalErr != nil {
			return nil, evalErr
		}
		if !decision.Allowed {
			return nil, forbidden("you do not have permission to edit this group")
		}
	}
	prepared, err := s.prepareCreateAgentInput(input, access)
	if err != nil {
		return nil, err
	}
	rec, err := s.agentStore(normalized).CreateAgentOnly(ctx, prepared, groupID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("group not found")
	}
	if err != nil {
		return nil, mapStoreError("create agent only", err)
	}
	return rec, nil
}

// AddPlatformAgent adds a platform agent to the caller's scope, idempotently.
func (s *AgentService) AddPlatformAgent(
	ctx context.Context,
	actor Actor,
	id string,
) (string, bool, error) {
	if err := core.ValidatePlatformAgentID(id); err != nil {
		return "", false, validationError(err)
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return "", false, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:create"); err != nil {
		return "", false, err
	}
	agentStore := s.agentStore(normalized)
	slug := core.ToPlatformAgentSlug(id)
	if existingID, resolveErr := agentStore.ResolveIDBySlug(ctx, slug); resolveErr == nil {
		return existingID, false, nil
	} else if !errors.Is(resolveErr, store.ErrNotFound) {
		return "", false, mapStoreError("resolve platform agent", resolveErr)
	}

	if s.platformCatalog == nil {
		return "", false, notFound("Platform agent not found: " + id)
	}
	definition, found, err := s.platformCatalog.Get(ctx, id)
	if err != nil {
		return "", false, internalError("load platform agent definition", err)
	}
	if !found || definition == nil {
		return "", false, notFound("Platform agent not found: " + id)
	}

	generatedID, err := generateAgentID()
	if err != nil {
		return "", false, internalError("generate agent id", err)
	}
	plugins := definition.Plugins
	if plugins == nil {
		plugins = []any{}
	}
	input := store.CreateAgentInput{
		ID:               generatedID,
		Slug:             stringPointer(slug),
		Title:            stringPointer(definition.Title),
		Description:      stringPointer(definition.Description),
		Avatar:           stringPointer(definition.Avatar),
		BackgroundColor:  definition.BackgroundColor,
		SystemRole:       stringPointer(definition.SystemRole),
		OpeningMessage:   definition.OpeningMessage,
		OpeningQuestions: copyStringSlice(definition.OpeningQuestions),
		Plugins:          plugins,
		Tags:             copyStringSlice(definition.Tags),
		Visibility:       core.DefaultAgentVisibility,
	}
	if access.workspace {
		input.AgencyConfig = core.ApplyWorkspaceAgencyDefaults(nil)
	}
	rec, created, err := agentStore.CreateIfAbsent(ctx, input)
	if err != nil {
		if errors.Is(err, store.ErrAgentSlugConflict) {
			return "", false, conflict("Platform agent already added: " + id)
		}
		return "", false, mapStoreError("create platform agent", err)
	}
	if created && access.workspace && rec.Visibility != core.AgentVisibilityPrivate {
		if upsertErr := agentStore.UpsertGeneralAccess(
			ctx, "agent", rec.ID, "edit", normalized.UserID,
		); upsertErr != nil {
			return "", false, mapStoreError("set platform agent permission", upsertErr)
		}
	}
	return rec.ID, created, nil
}

// ListPlatformAgents returns the deployment's platform agent catalog.
func (s *AgentService) ListPlatformAgents(
	ctx context.Context,
	actor Actor,
) ([]PlatformAgentSummary, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:read"); err != nil {
		return nil, err
	}
	if s.platformCatalog == nil {
		return []PlatformAgentSummary{}, nil
	}
	items, err := s.platformCatalog.List(ctx)
	if err != nil {
		return nil, internalError("list platform agents", err)
	}
	if items == nil {
		return []PlatformAgentSummary{}, nil
	}
	return items, nil
}

// UpdateAgentPinned pins or unpins one visible agent.
func (s *AgentService) UpdateAgentPinned(
	ctx context.Context,
	actor Actor,
	agentID string,
	pinned bool,
) (*store.AgentRecord, error) {
	if err := core.ValidateAgentID(agentID); err != nil {
		return nil, validationError(err)
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:update"); err != nil {
		return nil, err
	}
	agentStore := s.agentStore(normalized)
	current, err := agentStore.GetByID(ctx, agentID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("agent not found")
		}
		return nil, mapStoreError("get agent", err)
	}
	if access.workspace && current.Visibility != core.AgentVisibilityPrivate {
		_, codes, rbacErr := s.loadWorkspaceRBAC(
			ctx, normalized.WorkspaceID, normalized.UserID,
		)
		if rbacErr != nil {
			return nil, rbacErr
		}
		if !hasAllCapability(codes, "agent:update") {
			return nil, forbidden("only workspace owners and admins can change team pins")
		}
	}
	rec, err := agentStore.Update(ctx, agentID, store.AgentUpdate{
		Pinned: store.SetOptional(&pinned),
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("agent not found")
		}
		return nil, mapStoreError("update agent pinned", err)
	}
	return rec, nil
}

// RankAgents ranks visible agents by live creator topic count.
func (s *AgentService) RankAgents(
	ctx context.Context,
	actor Actor,
	limit *int,
) ([]store.AgentRankRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:read"); err != nil {
		return nil, err
	}
	effectiveLimit := 10
	if limit != nil {
		if *limit < 0 || *limit > 50 {
			return nil, badRequest("limit must be between 0 and 50")
		}
		effectiveLimit = *limit
	}
	items, err := s.agentStore(normalized).RankAgents(ctx, effectiveLimit)
	if err != nil {
		return nil, mapStoreError("rank agents", err)
	}
	for index := range items {
		if items[index].Slug != nil && *items[index].Slug == core.InboxAgentSlug {
			if items[index].Title == nil || strings.TrimSpace(*items[index].Title) == "" {
				title := core.DefaultInboxTitle
				items[index].Title = &title
			}
			if items[index].Avatar == nil || strings.TrimSpace(*items[index].Avatar) == "" {
				avatar := core.DefaultInboxAvatar
				items[index].Avatar = &avatar
			}
		}
	}
	return items, nil
}

// GetAgentDeleteImpact reports the foreign content deleting the agent would
// take down. The delete authority check mirrors resolveAgentDeleteAuthority.
func (s *AgentService) GetAgentDeleteImpact(
	ctx context.Context,
	actor Actor,
	agentID string,
) (AgentDeleteImpact, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return AgentDeleteImpact{}, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:read"); err != nil {
		return AgentDeleteImpact{}, err
	}
	if !access.workspace {
		return AgentDeleteImpact{}, nil
	}

	meta, err := s.loadAgentResourceMeta(ctx, agentID)
	if err != nil {
		return AgentDeleteImpact{}, err
	}
	if meta == nil || meta.Deleted || meta.WorkspaceID != normalized.WorkspaceID {
		return AgentDeleteImpact{}, notFound("resource not found")
	}

	deleteDecision, err := s.evaluateResourcePermission(
		ctx, normalized, identity.ResourceAgent, agentID, meta, identity.ActionDelete,
	)
	if err != nil {
		return AgentDeleteImpact{}, err
	}
	allowed := deleteDecision.Allowed
	if !allowed && access.role == core.WorkspaceRoleAdmin && meta.OwnerID != normalized.UserID {
		manageDecision, manageErr := s.evaluateResourcePermission(
			ctx, normalized, identity.ResourceAgent, agentID, meta, identity.ActionManage,
		)
		if manageErr != nil {
			return AgentDeleteImpact{}, manageErr
		}
		allowed = manageDecision.Allowed
	}
	if !allowed {
		return AgentDeleteImpact{}, forbidden("you do not have permission to delete this resource")
	}

	impact, err := s.agentStore(normalized).GetDeleteImpact(ctx, agentID, normalized.UserID)
	if err != nil {
		return AgentDeleteImpact{}, mapStoreError("get agent delete impact", err)
	}
	createdByOther := meta.OwnerID != "" && meta.OwnerID != normalized.UserID
	var creatorName *string
	if createdByOther {
		creatorName, err = s.userDisplayName(ctx, meta.OwnerID)
		if err != nil {
			return AgentDeleteImpact{}, err
		}
	}
	return AgentDeleteImpact{
		CreatedByOther:    createdByOther,
		CreatorName:       creatorName,
		ForeignTopicCount: impact.ForeignTopicCount,
		HasForeignContent: impact.HasForeignContent,
	}, nil
}

func (s *AgentService) userDisplayName(ctx context.Context, userID string) (*string, error) {
	var fullName, username sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT full_name, username FROM users WHERE id = $1`,
		userID).Scan(&fullName, &username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapStoreError("load agent creator name", err)
	}
	if fullName.Valid && strings.TrimSpace(fullName.String) != "" {
		value := fullName.String
		return &value, nil
	}
	if username.Valid && strings.TrimSpace(username.String) != "" {
		value := username.String
		return &value, nil
	}
	return nil, nil
}

// GetGroupMembershipImpact reports chat-group links blocking or dropped by a
// transfer, limited to agents the caller can see.
func (s *AgentService) GetGroupMembershipImpact(
	ctx context.Context,
	actor Actor,
	agentIDs []string,
) (*store.AgentGroupMembershipImpact, error) {
	if len(agentIDs) == 0 {
		return nil, badRequest("agentIds must contain at least one agent id")
	}
	if len(agentIDs) > core.MaxTransferAgents {
		return nil, badRequest("agentIds must contain at most 100 agents")
	}
	ids, err := core.ValidateTransferIDs(agentIDs)
	if err != nil {
		return nil, validationError(err)
	}
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:read"); err != nil {
		return nil, err
	}
	impact, err := s.agentStore(normalized).GetGroupMembershipImpact(ctx, ids)
	if err != nil {
		return nil, mapStoreError("get group membership impact", err)
	}
	return &impact, nil
}

// QueryAgentsBoundToDevice returns visible agents whose stored routing (or
// extra ids) bind a device.
func (s *AgentService) QueryAgentsBoundToDevice(
	ctx context.Context,
	actor Actor,
	deviceID string,
	extraAgentIDs []string,
) ([]*store.AgentRecord, error) {
	if strings.TrimSpace(deviceID) == "" {
		return nil, badRequest("device id is required")
	}
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	if err := s.requireCapability(ctx, normalized, "agent:read"); err != nil {
		return nil, err
	}
	items, err := s.agentStore(normalized).QueryAgentsBoundToDevice(
		ctx, deviceID, extraAgentIDs,
	)
	if err != nil {
		return nil, mapStoreError("query agents bound to device", err)
	}
	for index := range items {
		items[index] = inboxNormalizedCopy(items[index])
	}
	return items, nil
}

// RequestAgentOwnershipTransfer creates a pending same-workspace handover
// request for one agent.
func (s *AgentService) RequestAgentOwnershipTransfer(
	ctx context.Context,
	actor Actor,
	agentID, recipientID string,
) (*store.OwnershipTransferRequestRecord, error) {
	if err := core.ValidateAgentID(agentID); err != nil {
		return nil, validationError(err)
	}
	recipientID = strings.TrimSpace(recipientID)
	if recipientID == "" {
		return nil, badRequest("target member id is required")
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if !access.workspace {
		return nil, badRequest("member transfer happens inside the current workspace")
	}
	if err := s.requireCapability(ctx, normalized, "agent:update"); err != nil {
		return nil, err
	}
	agentStore := s.agentStore(normalized)
	current, err := agentStore.GetByID(ctx, agentID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("agent not found")
		}
		return nil, mapStoreError("get agent", err)
	}
	if current.Virtual {
		return nil, badRequest("this agent cannot be transferred")
	}

	workspaceID := normalized.WorkspaceID
	meta := &resourcePermissionMeta{
		OwnerID:     current.UserID,
		Visibility:  current.Visibility,
		WorkspaceID: workspaceID,
		Virtual:     current.Virtual,
	}
	if current.Slug != nil {
		meta.Slug = *current.Slug
	}
	decision, err := s.evaluateResourcePermission(
		ctx, normalized, identity.ResourceAgent, agentID, meta, identity.ActionTransfer,
	)
	if err != nil {
		return nil, err
	}
	if !decision.Allowed {
		return nil, forbidden("only the agent creator or workspace primary owner can transfer this agent")
	}

	if recipientID == normalized.UserID || recipientID == current.UserID {
		return nil, badRequest("the agent already belongs to this member")
	}
	role, roleErr := s.members.ActiveRole(ctx, workspaceID, recipientID)
	if roleErr != nil {
		if errors.Is(roleErr, store.ErrNotMember) {
			return nil, badRequest("the recipient is not an active member of this workspace")
		}
		return nil, mapStoreError("check transfer recipient", roleErr)
	}
	if !core.CanWriteWorkspace(role) {
		return nil, badRequest("the recipient cannot own resources in this workspace")
	}

	request, err := agentStore.CreateOwnershipTransferRequest(ctx, store.OwnershipTransferInput{
		AgentID:         current.ID,
		InitiatorID:     normalized.UserID,
		RecipientID:     recipientID,
		PreviousOwnerID: current.UserID,
	})
	if err != nil {
		return nil, mapStoreError("create ownership transfer request", err)
	}
	return request, nil
}

// TransferAgentOwnership accepts a pending same-workspace handover request and
// rewrites ownership atomically.
func (s *AgentService) TransferAgentOwnership(
	ctx context.Context,
	actor Actor,
	requestID string,
) (*store.AgentRecord, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return nil, badRequest("request id is required")
	}
	if _, err := uuid.Parse(requestID); err != nil {
		return nil, badRequest("request id must be a valid uuid")
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if !access.workspace {
		return nil, badRequest("member transfer happens inside the current workspace")
	}
	if err := s.requireCapability(ctx, normalized, "agent:update"); err != nil {
		return nil, err
	}
	agentStore := s.agentStore(normalized)

	request, err := agentStore.GetOwnershipTransferRequest(ctx, requestID)
	if err != nil {
		if errors.Is(err, store.ErrTransferRequestNotFound) {
			return nil, notFound("transfer request not found")
		}
		return nil, mapStoreError("get ownership transfer request", err)
	}
	// A reassignment (primary owner moving someone else's agent) borrowed the
	// initiator's authority at creation; re-check it before the handover.
	if request.PreviousOwnerID != nil && request.InitiatorID != nil &&
		*request.PreviousOwnerID != *request.InitiatorID {
		initiator := Actor{UserID: *request.InitiatorID, WorkspaceID: normalized.WorkspaceID}
		meta, metaErr := s.loadAgentResourceMeta(ctx, request.ResourceID)
		if metaErr != nil {
			return nil, metaErr
		}
		if meta == nil || meta.Deleted || meta.WorkspaceID != normalized.WorkspaceID {
			return nil, failedPrecondition("the resource changed since this request was created")
		}
		decision, evalErr := s.evaluateResourcePermission(
			ctx, initiator, identity.ResourceAgent, request.ResourceID, meta, identity.ActionTransfer,
		)
		if evalErr != nil {
			return nil, evalErr
		}
		if !decision.Allowed {
			return nil, failedPrecondition("the initiator's authority changed since this request was created")
		}
	}

	result, err := agentStore.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID:   requestID,
		RecipientID: normalized.UserID,
	})
	if err != nil {
		return nil, mapStoreError("accept ownership transfer", err)
	}
	return result.Agent, nil
}
