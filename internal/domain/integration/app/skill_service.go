package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// SkillServiceOption customizes a SkillService.
type SkillServiceOption func(*SkillService)

// WithSkillClock overrides the clock used for persisted timestamps.
func WithSkillClock(now func() time.Time) SkillServiceOption {
	return func(s *SkillService) {
		if now != nil {
			s.now = now
		}
	}
}

// WithSkillIDGenerator overrides generated skill ids (tests use deterministic
// ids; the default matches kernel idGenerator agentSkills: skl_<nanoid>).
func WithSkillIDGenerator(generator func() (string, error)) SkillServiceOption {
	return func(s *SkillService) {
		if generator != nil {
			s.newID = generator
		}
	}
}

// CreateSkillInput is the application input for creating a library skill or,
// when AgentID is set, an agent-owned skill together with its initial version.
type CreateSkillInput struct {
	ID          string
	AgentID     string
	Name        string
	Description string
	Identifier  string
	Source      string
	Manifest    map[string]any
	Content     *string
	EditorData  map[string]any
	Resources   map[string]any
	ZipFileHash *string
	Visibility  string
	Note        *string
	Origin      map[string]any
}

// GetSkillInput selects one visible skill by id, identifier or name. AgentID
// gives name lookup an agent context so that agent's own skill wins.
type GetSkillInput struct {
	ID         string
	Identifier string
	Name       string
	AgentID    string
}

// ListSkillsInput filters the scoped skill library.
type ListSkillsInput struct {
	Source    string
	AgentID   string
	OwnedOnly bool
	Query     string
	Limit     int
	Offset    int
}

// BindAgentSkillInput binds a library skill to a usable agent.
type BindAgentSkillInput struct {
	AgentID       string
	SkillID       string
	VersionPolicy string
	PinnedVersion *int
}

// SkillService implements the agent skill registry (library and agent-owned
// skills), immutable version publishing and agent bindings over PostgreSQL.
type SkillService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
	newID   func() (string, error)
}

// NewSkillService creates the skill registry application service.
func NewSkillService(db *sql.DB, opts ...SkillServiceOption) *SkillService {
	s := &SkillService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     time.Now,
		newID: func() (string, error) {
			id, err := kernel.NewPrefixedID(kernel.NamespaceAgentSkills)
			if err != nil {
				return "", err
			}
			return id.String(), nil
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func (s *SkillService) skillStore(actor Actor) *store.SkillStore {
	return store.NewSkillStore(s.db, store.SkillStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func normalizeSkillName(value string, agentOwned bool) (string, error) {
	trimmed := strings.TrimSpace(value)
	if agentOwned {
		if err := core.ValidateAgentSkillName(trimmed); err != nil {
			return "", validationError(err)
		}
		return trimmed, nil
	}
	if err := core.ValidateLibrarySkillName(trimmed); err != nil {
		return "", validationError(err)
	}
	return trimmed, nil
}

// CreateSkill inserts a library skill, or an agent-owned skill with its
// initial immutable version 1 in the same transaction.
func (s *SkillService) CreateSkill(
	ctx context.Context,
	actor Actor,
	input CreateSkillInput,
) (*store.SkillRecord, *store.SkillVersionRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, nil, err
	}
	agentID := strings.TrimSpace(input.AgentID)
	name, err := normalizeSkillName(input.Name, agentID != "")
	if err != nil {
		return nil, nil, err
	}
	if err := core.ValidateSkillDescription(input.Description); err != nil {
		return nil, nil, validationError(err)
	}
	source := strings.TrimSpace(input.Source)
	if source == "" {
		source = core.SkillSourceUser
	}
	if err := core.ValidateSkillSource(source); err != nil {
		return nil, nil, validationError(err)
	}
	visibility := strings.TrimSpace(input.Visibility)
	if visibility == "" {
		visibility = core.SkillVisibilityPublic
	}
	if err := core.ValidateSkillVisibility(visibility); err != nil {
		return nil, nil, validationError(err)
	}
	identifier := strings.TrimSpace(input.Identifier)
	if identifier == "" {
		if agentID != "" {
			identifier = core.BuildAgentSkillIdentifier(name)
		} else {
			body, err := kernel.NewNanoID(kernel.DefaultNanoIDSize)
			if err != nil {
				return nil, nil, internalError("generate skill identifier", err)
			}
			identifier = "user." + body
		}
	}
	if err := core.ValidateSkillIdentifier(identifier); err != nil {
		return nil, nil, validationError(err)
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		generated, err := s.newID()
		if err != nil {
			return nil, nil, internalError("generate skill id", err)
		}
		id = generated
	}
	var initial *store.SkillVersionInput
	if agentID != "" {
		content := ""
		if input.Content != nil {
			content = *input.Content
		}
		initial = &store.SkillVersionInput{
			Content:     content,
			Manifest:    input.Manifest,
			Resources:   input.Resources,
			ZipFileHash: input.ZipFileHash,
			Note:        input.Note,
			Origin:      input.Origin,
		}
	}
	var ownerAgentID *string
	if agentID != "" {
		ownerAgentID = &agentID
	}
	rec, version, err := s.skillStore(normalized).Create(ctx, store.CreateSkillInput{
		ID:             id,
		Name:           name,
		Description:    input.Description,
		Identifier:     identifier,
		Source:         source,
		Manifest:       input.Manifest,
		Content:        input.Content,
		EditorData:     input.EditorData,
		Resources:      input.Resources,
		ZipFileHash:    input.ZipFileHash,
		OwnerAgentID:   ownerAgentID,
		Visibility:     visibility,
		InitialVersion: initial,
	})
	if err != nil {
		if errors.Is(err, store.ErrReferenceViolation) {
			return nil, nil, notFound("agent not found")
		}
		return nil, nil, mapStoreError("create skill", err)
	}
	return rec, version, nil
}

// GetSkill returns one visible skill selected by exactly one of id, identifier
// or name.
func (s *SkillService) GetSkill(
	ctx context.Context,
	actor Actor,
	input GetSkillInput,
) (*store.SkillRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(input.ID)
	identifier := strings.TrimSpace(input.Identifier)
	name := strings.TrimSpace(input.Name)
	count := 0
	for _, value := range []string{id, identifier, name} {
		if value != "" {
			count++
		}
	}
	if count == 0 {
		return nil, badRequest("one of id, identifier or name is required")
	}
	if count > 1 {
		return nil, badRequest("provide only one of id, identifier or name")
	}
	skillStore := s.skillStore(normalized)
	var rec *store.SkillRecord
	switch {
	case id != "":
		rec, err = skillStore.GetByID(ctx, id)
	case identifier != "":
		rec, err = skillStore.GetByIdentifier(ctx, identifier)
	default:
		rec, err = skillStore.GetByName(ctx, name, strings.TrimSpace(input.AgentID))
	}
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("skill not found")
		}
		return nil, mapStoreError("get skill", err)
	}
	return rec, nil
}

// ListSkills returns visible skills with validated pagination and filters.
func (s *SkillService) ListSkills(
	ctx context.Context,
	actor Actor,
	input ListSkillsInput,
) ([]*store.SkillRecord, int64, int, int, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	limit, offset, err := core.ValidateListPagination(input.Limit, input.Offset)
	if err != nil {
		return nil, 0, 0, 0, validationError(err)
	}
	source := strings.TrimSpace(input.Source)
	if source != "" {
		if err := core.ValidateSkillSource(source); err != nil {
			return nil, 0, 0, 0, validationError(err)
		}
	}
	agentID := strings.TrimSpace(input.AgentID)
	if input.OwnedOnly && agentID == "" {
		return nil, 0, 0, 0, badRequest("agent id is required when owned only is set")
	}
	items, total, err := s.skillStore(normalized).List(ctx, store.SkillQuery{
		Source:    source,
		AgentID:   agentID,
		OwnedOnly: input.OwnedOnly,
		Query:     input.Query,
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		if errors.Is(err, store.ErrReferenceViolation) {
			return nil, 0, 0, 0, notFound("agent not found")
		}
		return nil, 0, 0, 0, mapStoreError("list skills", err)
	}
	return items, total, limit, offset, nil
}

// UpdateSkill patches one visible skill row manageable by the caller.
func (s *SkillService) UpdateSkill(
	ctx context.Context,
	actor Actor,
	id string,
	update store.SkillUpdate,
) (*store.SkillRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, badRequest("id is required")
	}
	skillStore := s.skillStore(normalized)
	target, err := skillStore.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("skill not found")
		}
		return nil, mapStoreError("get skill", err)
	}
	if access.workspace && !core.CanManageSkillRow(access.role, normalized.UserID, target.UserID) {
		return nil, forbidden("only the creator or a workspace owner can modify this skill")
	}
	agentOwned := target.OwnerAgentID != nil
	if update.Name.Set {
		name, err := normalizeSkillName(update.Name.Value, agentOwned)
		if err != nil {
			return nil, err
		}
		update.Name.Value = name
	}
	if update.Description.Set {
		if err := core.ValidateSkillDescription(update.Description.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if update.Identifier.Set {
		update.Identifier.Value = strings.TrimSpace(update.Identifier.Value)
		if err := core.ValidateSkillIdentifier(update.Identifier.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if update.Source.Set {
		if err := core.ValidateSkillSource(update.Source.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if update.Visibility.Set {
		if agentOwned {
			return nil, badRequest("visibility of an agent-owned skill follows its owning agent")
		}
		if err := core.ValidateSkillVisibility(update.Visibility.Value); err != nil {
			return nil, validationError(err)
		}
	}
	if update.Manifest.Set && update.Manifest.Value == nil {
		return nil, badRequest("manifest cannot be cleared")
	}
	rec, err := skillStore.Update(ctx, id, update)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("skill not found")
		}
		return nil, mapStoreError("update skill", err)
	}
	return rec, nil
}

// DeleteSkill hard-deletes one visible skill after row manageability checks.
// Missing skills report success=false.
func (s *SkillService) DeleteSkill(
	ctx context.Context,
	actor Actor,
	id string,
) (bool, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false, badRequest("id is required")
	}
	skillStore := s.skillStore(normalized)
	target, err := skillStore.GetByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, mapStoreError("get skill", err)
	}
	if access.workspace && !core.CanManageSkillRow(access.role, normalized.UserID, target.UserID) {
		return false, forbidden("only the creator or a workspace owner can delete this skill")
	}
	removed, err := skillStore.Delete(ctx, id)
	if err != nil {
		return false, mapStoreError("delete skill", err)
	}
	return removed > 0, nil
}

// PublishSkillVersion publishes the next immutable version of one visible,
// manageable skill and mirrors the package onto the skill row.
func (s *SkillService) PublishSkillVersion(
	ctx context.Context,
	actor Actor,
	skillID string,
	input store.PublishSkillVersionInput,
) (*store.SkillRecord, *store.SkillVersionRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, nil, err
	}
	skillID = strings.TrimSpace(skillID)
	if skillID == "" {
		return nil, nil, badRequest("skill id is required")
	}
	if strings.TrimSpace(input.Content) == "" {
		return nil, nil, badRequest("content is required")
	}
	if input.BaseVersion != nil && *input.BaseVersion < 0 {
		return nil, nil, badRequest("base version must not be negative")
	}
	if input.Description != nil {
		if err := core.ValidateSkillDescription(*input.Description); err != nil {
			return nil, nil, validationError(err)
		}
	}
	skillStore := s.skillStore(normalized)
	target, err := skillStore.GetByID(ctx, skillID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, notFound("skill not found")
		}
		return nil, nil, mapStoreError("get skill", err)
	}
	if access.workspace && !core.CanManageSkillRow(access.role, normalized.UserID, target.UserID) {
		return nil, nil, forbidden("only the creator or a workspace owner can publish this skill")
	}
	rec, version, err := skillStore.PublishVersion(ctx, skillID, input)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, notFound("skill not found")
		}
		return nil, nil, mapStoreError("publish skill version", err)
	}
	return rec, version, nil
}

// ListSkillVersions lists every published version of a visible skill, newest
// first.
func (s *SkillService) ListSkillVersions(
	ctx context.Context,
	actor Actor,
	skillID string,
) ([]*store.SkillVersionRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	skillID = strings.TrimSpace(skillID)
	if skillID == "" {
		return nil, badRequest("skill id is required")
	}
	items, err := s.skillStore(normalized).ListVersions(ctx, skillID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("skill not found")
		}
		return nil, mapStoreError("list skill versions", err)
	}
	return items, nil
}

// GetSkillVersion returns one immutable version package of a visible skill.
func (s *SkillService) GetSkillVersion(
	ctx context.Context,
	actor Actor,
	skillID string,
	version int,
) (*store.SkillVersionRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	skillID = strings.TrimSpace(skillID)
	if skillID == "" {
		return nil, badRequest("skill id is required")
	}
	if version <= 0 {
		return nil, badRequest("version must be positive")
	}
	rec, err := s.skillStore(normalized).GetVersion(ctx, skillID, version)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("skill version not found")
		}
		return nil, mapStoreError("get skill version", err)
	}
	return rec, nil
}

// BindAgentSkill binds a library skill to a usable agent, or updates an
// existing binding's version policy in place.
func (s *SkillService) BindAgentSkill(
	ctx context.Context,
	actor Actor,
	input BindAgentSkillInput,
) (*store.SkillBindingRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(input.AgentID)
	skillID := strings.TrimSpace(input.SkillID)
	if agentID == "" || skillID == "" {
		return nil, badRequest("agent id and skill id are required")
	}
	policy := strings.TrimSpace(input.VersionPolicy)
	if policy == "" {
		policy = core.SkillVersionPolicyLatest
	}
	if err := core.ValidateSkillVersionPolicy(policy); err != nil {
		return nil, validationError(err)
	}
	var pinned *int
	if policy == core.SkillVersionPolicyPinned {
		if input.PinnedVersion == nil || *input.PinnedVersion <= 0 {
			return nil, badRequest("pinned version is required for a pinned binding")
		}
		value := *input.PinnedVersion
		pinned = &value
	}
	rec, err := s.skillStore(normalized).BindAgentSkill(ctx, store.SkillBindingInput{
		AgentID:       agentID,
		SkillID:       skillID,
		VersionPolicy: policy,
		PinnedVersion: pinned,
	})
	if err != nil {
		if errors.Is(err, store.ErrReferenceViolation) {
			return nil, notFound("agent, skill or version not found")
		}
		return nil, mapStoreError("bind agent skill", err)
	}
	return rec, nil
}

// UnbindAgentSkill removes an agent's visible binding to a skill.
func (s *SkillService) UnbindAgentSkill(
	ctx context.Context,
	actor Actor,
	agentID, skillID string,
) (bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return false, err
	}
	agentID = strings.TrimSpace(agentID)
	skillID = strings.TrimSpace(skillID)
	if agentID == "" || skillID == "" {
		return false, badRequest("agent id and skill id are required")
	}
	removed, err := s.skillStore(normalized).UnbindAgentSkill(ctx, agentID, skillID)
	if err != nil {
		if errors.Is(err, store.ErrReferenceViolation) {
			return false, notFound("agent not found")
		}
		return false, mapStoreError("unbind agent skill", err)
	}
	return removed, nil
}

// ListAgentSkillBindings lists the bindings of an agent usable in caller scope.
func (s *SkillService) ListAgentSkillBindings(
	ctx context.Context,
	actor Actor,
	agentID string,
) ([]*store.SkillBindingRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, badRequest("agent id is required")
	}
	items, err := s.skillStore(normalized).ListAgentSkillBindings(ctx, agentID)
	if err != nil {
		if errors.Is(err, store.ErrReferenceViolation) {
			return nil, notFound("agent not found")
		}
		return nil, mapStoreError("list agent skill bindings", err)
	}
	return items, nil
}
