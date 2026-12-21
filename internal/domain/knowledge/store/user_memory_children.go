package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"github.com/hardy-one/lobehub-native/internal/platform/queue"
)

func (s *UserMemoryStore) withUserMemoryTx(
	ctx context.Context,
	op string,
	fn func(*sql.Tx) error,
) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapWriteError(op, ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return mapWriteError(op, ctx, err)
	}
	return nil
}

// CreateContextMemory creates a parent memory and context row atomically.
func (s *UserMemoryStore) CreateContextMemory(
	ctx context.Context,
	input CreateUserMemoryContextInput,
) (*UserMemoryRecord, *UserMemoryContextRecord, error) {
	if s == nil || s.db == nil {
		return nil, nil, ErrNilDB
	}
	base := input.Base
	if base.MemoryLayer == nil {
		layer := core.UserMemoryLayerContext
		base.MemoryLayer = &layer
	}
	if base.Metadata == nil && input.Metadata != nil {
		base.Metadata = input.Metadata
	}
	if base.Tags == nil && input.Tags != nil {
		base.Tags = input.Tags
	}
	if base.CapturedAt == nil && input.CapturedAt != nil {
		base.CapturedAt = input.CapturedAt
	}

	var memory *UserMemoryRecord
	var contextRecord *UserMemoryContextRecord
	err := s.withUserMemoryTx(ctx, "create user memory context", func(tx *sql.Tx) error {
		var err error
		memory, err = s.insertMemory(ctx, tx, base, "create user memory context")
		if err != nil {
			return err
		}
		contextID, err := kernel.NewPrefixedID(kernel.NamespaceMemory)
		if err != nil {
			return mapWriteError("create user memory context", ctx, err)
		}
		userMemoryIDs := append([]string(nil), input.UserMemoryIDs...)
		if len(userMemoryIDs) == 0 {
			userMemoryIDs = []string{memory.ID}
		}
		userMemoryIDsArg, err := userMemoryJSONArrayArg("context.user_memory_ids", userMemoryIDs)
		if err != nil {
			return mapWriteError("create user memory context", ctx, err)
		}
		metadataArg, err := encodeJSONArg("context.metadata", input.Metadata)
		if err != nil {
			return mapWriteError("create user memory context", ctx, err)
		}
		associatedObjectsArg, err := encodeJSONArg(
			"context.associated_objects", defaultObjectArray(input.AssociatedObjects))
		if err != nil {
			return mapWriteError("create user memory context", ctx, err)
		}
		associatedSubjectsArg, err := encodeJSONArg(
			"context.associated_subjects", defaultObjectArray(input.AssociatedSubjects))
		if err != nil {
			return mapWriteError("create user memory context", ctx, err)
		}
		nextStepsArg, err := encodeJSONArg("context.next_steps", input.NextSteps)
		if err != nil {
			return mapWriteError("create user memory context", ctx, err)
		}
		openQuestionsArg, err := encodeJSONArg("context.open_questions", input.OpenQuestions)
		if err != nil {
			return mapWriteError("create user memory context", ctx, err)
		}
		now := s.clock().UTC()
		capturedAt := timeValueOr(input.CapturedAt, now)
		tags := input.Tags
		if tags == nil {
			tags = []string{}
		}
		contextRecord, err = s.insertContextRow(
			ctx,
			tx,
			userMemoryContextInsert{
				ID:                 contextID.String(),
				UserMemoryID:       memory.ID,
				UserMemoryIDs:      userMemoryIDsArg,
				Metadata:           metadataArg,
				Tags:               tags,
				AssociatedObjects:  associatedObjectsArg,
				AssociatedSubjects: associatedSubjectsArg,
				Title:              input.Title,
				Description:        input.Description,
				Type:               input.Type,
				CurrentStatus:      input.CurrentStatus,
				ScoreImpact:        input.ScoreImpact,
				ScoreUrgency:       input.ScoreUrgency,
				Now:                input.Now,
				NextSteps:          nextStepsArg,
				OpenQuestions:      openQuestionsArg,
				FirstSeenAt:        input.FirstSeenAt,
				LastEvidenceAt:     input.LastEvidenceAt,
				SynthesizedAt:      input.SynthesizedAt,
				CapturedAt:         capturedAt,
				AccessedAt:         now,
				CreatedAt:          now,
				UpdatedAt:          now,
			},
		)
		if err != nil {
			return err
		}
		return enqueueMemoryEntityIDsTx(
			ctx, tx, MemoryContextFtsOutboxEntity, []string{contextRecord.ID},
			queue.OutboxPriorityDefault,
		)
	})
	if err != nil {
		return nil, nil, err
	}
	return memory, contextRecord, nil
}

// CreateActivityMemory creates a parent memory and activity row atomically.
func (s *UserMemoryStore) CreateActivityMemory(
	ctx context.Context,
	input CreateUserMemoryActivityInput,
) (*UserMemoryRecord, *UserMemoryActivityRecord, error) {
	if s == nil || s.db == nil {
		return nil, nil, ErrNilDB
	}
	base := input.Base
	if base.MemoryLayer == nil {
		layer := core.UserMemoryLayerActivity
		base.MemoryLayer = &layer
	}
	if base.Metadata == nil && input.Metadata != nil {
		base.Metadata = input.Metadata
	}
	if base.Tags == nil && input.Tags != nil {
		base.Tags = input.Tags
	}
	if base.CapturedAt == nil && input.CapturedAt != nil {
		base.CapturedAt = input.CapturedAt
	}
	activityType := strings.TrimSpace(input.Type)
	if activityType == "" {
		activityType = "other"
	}
	activityStatus := strings.TrimSpace(input.Status)
	if activityStatus == "" {
		activityStatus = "pending"
	}
	if base.Status == nil {
		base.Status = &activityStatus
	}

	var memory *UserMemoryRecord
	var activity *UserMemoryActivityRecord
	err := s.withUserMemoryTx(ctx, "create user memory activity", func(tx *sql.Tx) error {
		var err error
		memory, err = s.insertMemory(ctx, tx, base, "create user memory activity")
		if err != nil {
			return err
		}
		activityID, err := kernel.NewPrefixedID(kernel.NamespaceMemory)
		if err != nil {
			return mapWriteError("create user memory activity", ctx, err)
		}
		metadataArg, err := encodeJSONArg("activity.metadata", input.Metadata)
		if err != nil {
			return mapWriteError("create user memory activity", ctx, err)
		}
		objectsArg, err := encodeJSONArg(
			"activity.associated_objects", defaultObjectArray(input.AssociatedObjects))
		if err != nil {
			return mapWriteError("create user memory activity", ctx, err)
		}
		subjectsArg, err := encodeJSONArg(
			"activity.associated_subjects", defaultObjectArray(input.AssociatedSubjects))
		if err != nil {
			return mapWriteError("create user memory activity", ctx, err)
		}
		locationsArg, err := encodeJSONArg("activity.associated_locations", input.AssociatedLocations)
		if err != nil {
			return mapWriteError("create user memory activity", ctx, err)
		}
		now := s.clock().UTC()
		capturedAt := timeValueOr(input.CapturedAt, now)
		tags := input.Tags
		if tags == nil {
			tags = []string{}
		}
		injectable := true
		if input.Injectable != nil {
			injectable = *input.Injectable
		}
		query := fmt.Sprintf(
			`INSERT INTO user_memories_activities (
				id, user_id, user_memory_id, metadata, tags, type, status, timezone,
				starts_at, ends_at, associated_objects, associated_subjects,
				associated_locations, notes, narrative, feedback, dossier_id,
				injectable, captured_at, accessed_at, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4::jsonb, $5::text[], $6, $7, $8,
				$9, $10, $11::jsonb, $12::jsonb,
				$13::jsonb, $14, $15, $16, $17,
				$18, $19, $20, $21, $22
			)
			RETURNING %s`,
			userMemoryActivityColumns(""),
		)
		activity, err = scanActivity(tx.QueryRowContext(
			ctx,
			query,
			activityID.String(),
			s.userID,
			memory.ID,
			metadataArg,
			userMemoryTextArrayArg(tags),
			activityType,
			activityStatus,
			nullableString(input.Timezone),
			nullableTime(input.StartsAt),
			nullableTime(input.EndsAt),
			objectsArg,
			subjectsArg,
			locationsArg,
			nullableString(input.Notes),
			nullableString(input.Narrative),
			nullableString(input.Feedback),
			nullableString(input.DossierID),
			injectable,
			capturedAt,
			now,
			now,
			now,
		))
		if err != nil {
			return mapWriteError("create user memory activity", ctx, err)
		}
		return enqueueMemoryEntityIDsTx(
			ctx, tx, MemoryActivityFtsOutboxEntity, []string{activity.ID},
			queue.OutboxPriorityDefault,
		)
	})
	if err != nil {
		return nil, nil, err
	}
	return memory, activity, nil
}

// CreatePreferenceMemory creates a parent memory and preference row atomically.
func (s *UserMemoryStore) CreatePreferenceMemory(
	ctx context.Context,
	input CreateUserMemoryPreferenceInput,
) (*UserMemoryRecord, *UserMemoryPreferenceRecord, error) {
	if s == nil || s.db == nil {
		return nil, nil, ErrNilDB
	}
	base := input.Base
	if base.MemoryLayer == nil {
		layer := core.UserMemoryLayerPreference
		base.MemoryLayer = &layer
	}
	if base.Metadata == nil && input.Metadata != nil {
		base.Metadata = input.Metadata
	}
	if base.Tags == nil && input.Tags != nil {
		base.Tags = input.Tags
	}
	if base.CapturedAt == nil && input.CapturedAt != nil {
		base.CapturedAt = input.CapturedAt
	}

	var memory *UserMemoryRecord
	var preference *UserMemoryPreferenceRecord
	err := s.withUserMemoryTx(ctx, "create user memory preference", func(tx *sql.Tx) error {
		var err error
		memory, err = s.insertMemory(ctx, tx, base, "create user memory preference")
		if err != nil {
			return err
		}
		preferenceID, err := kernel.NewPrefixedID(kernel.NamespaceMemory)
		if err != nil {
			return mapWriteError("create user memory preference", ctx, err)
		}
		metadataArg, err := encodeJSONArg("preference.metadata", input.Metadata)
		if err != nil {
			return mapWriteError("create user memory preference", ctx, err)
		}
		preferenceType := input.Type
		if preferenceType == nil && base.MemoryType != nil {
			preferenceType = base.MemoryType
		}
		evidenceCount := 1
		if input.EvidenceCount != nil {
			evidenceCount = *input.EvidenceCount
		}
		now := s.clock().UTC()
		capturedAt := timeValueOr(input.CapturedAt, now)
		tags := input.Tags
		if tags == nil {
			tags = []string{}
		}
		query := fmt.Sprintf(
			`INSERT INTO user_memories_preferences (
				id, user_id, user_memory_id, metadata, tags, conclusion_directives,
				type, suggestions, score_priority, holder_entity_id,
				applies_to_entity_id, scope, evidence_source, evidence_count,
				last_evidence_at, captured_at, accessed_at, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4::jsonb, $5::text[], $6,
				$7, $8, $9::numeric, $10,
				$11, $12, $13, $14,
				$15, $16, $17, $18, $19
			)
			RETURNING %s`,
			userMemoryPreferenceColumns(""),
		)
		preference, err = scanPreference(tx.QueryRowContext(
			ctx,
			query,
			preferenceID.String(),
			s.userID,
			memory.ID,
			metadataArg,
			userMemoryTextArrayArg(tags),
			nullableString(input.ConclusionDirectives),
			nullableString(preferenceType),
			nullableString(input.Suggestions),
			nullableFloat64(input.ScorePriority),
			nullableString(input.HolderEntityID),
			nullableString(input.AppliesToEntityID),
			nullableString(input.Scope),
			nullableString(input.EvidenceSource),
			evidenceCount,
			nullableTime(input.LastEvidenceAt),
			capturedAt,
			now,
			now,
			now,
		))
		if err != nil {
			return mapWriteError("create user memory preference", ctx, err)
		}
		return enqueueMemoryEntityIDsTx(
			ctx, tx, MemoryPreferenceFtsOutboxEntity, []string{preference.ID},
			queue.OutboxPriorityDefault,
		)
	})
	if err != nil {
		return nil, nil, err
	}
	return memory, preference, nil
}

// CreateExperienceMemory creates a parent memory and legacy experience row.
func (s *UserMemoryStore) CreateExperienceMemory(
	ctx context.Context,
	input CreateUserMemoryExperienceInput,
) (*UserMemoryRecord, *UserMemoryExperienceRecord, error) {
	if s == nil || s.db == nil {
		return nil, nil, ErrNilDB
	}
	base := input.Base
	if base.MemoryLayer == nil {
		layer := core.UserMemoryLayerExperience
		base.MemoryLayer = &layer
	}
	if base.Metadata == nil && input.Metadata != nil {
		base.Metadata = input.Metadata
	}
	if base.Tags == nil && input.Tags != nil {
		base.Tags = input.Tags
	}
	if base.CapturedAt == nil && input.CapturedAt != nil {
		base.CapturedAt = input.CapturedAt
	}

	var memory *UserMemoryRecord
	var experience *UserMemoryExperienceRecord
	err := s.withUserMemoryTx(ctx, "create user memory experience", func(tx *sql.Tx) error {
		var err error
		memory, err = s.insertMemory(ctx, tx, base, "create user memory experience")
		if err != nil {
			return err
		}
		experienceID, err := kernel.NewPrefixedID(kernel.NamespaceMemory)
		if err != nil {
			return mapWriteError("create user memory experience", ctx, err)
		}
		metadataArg, err := encodeJSONArg("experience.metadata", input.Metadata)
		if err != nil {
			return mapWriteError("create user memory experience", ctx, err)
		}
		now := s.clock().UTC()
		capturedAt := timeValueOr(input.CapturedAt, now)
		tags := input.Tags
		if tags == nil {
			tags = []string{}
		}
		query := fmt.Sprintf(
			`INSERT INTO user_memories_experiences (
				id, user_id, user_memory_id, metadata, tags, type, situation,
				reasoning, possible_outcome, action, key_learning,
				score_confidence, captured_at, accessed_at, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4::jsonb, $5::text[], $6, $7,
				$8, $9, $10, $11,
				$12::real, $13, $14, $15, $16
			)
			RETURNING %s`,
			userMemoryExperienceColumns(""),
		)
		experience, err = scanExperience(tx.QueryRowContext(
			ctx,
			query,
			experienceID.String(),
			s.userID,
			memory.ID,
			metadataArg,
			userMemoryTextArrayArg(tags),
			nullableString(input.Type),
			nullableString(input.Situation),
			nullableString(input.Reasoning),
			nullableString(input.PossibleOutcome),
			nullableString(input.Action),
			nullableString(input.KeyLearning),
			nullableFloat64(input.ScoreConfidence),
			capturedAt,
			now,
			now,
			now,
		))
		if err != nil {
			return mapWriteError("create user memory experience", ctx, err)
		}
		return enqueueMemoryEntityIDsTx(
			ctx, tx, MemoryExperienceFtsOutboxEntity, []string{experience.ID},
			queue.OutboxPriorityDefault,
		)
	})
	if err != nil {
		return nil, nil, err
	}
	return memory, experience, nil
}

// CreateIdentityMemory creates the parent memory and identity child atomically.
func (s *UserMemoryStore) CreateIdentityMemory(
	ctx context.Context,
	input CreateUserMemoryIdentityInput,
) (string, string, error) {
	if s == nil || s.db == nil {
		return "", "", ErrNilDB
	}
	base := input.Base
	if base.MemoryLayer == nil {
		layer := core.UserMemoryLayerIdentity
		base.MemoryLayer = &layer
	}
	if base.Status == nil {
		status := "active"
		base.Status = &status
	}

	var identityID string
	var memoryID string
	err := s.withUserMemoryTx(ctx, "create user memory identity", func(tx *sql.Tx) error {
		memory, err := s.insertMemory(ctx, tx, base, "create user memory identity")
		if err != nil {
			return err
		}
		memoryID = memory.ID
		identity, err := kernel.NewPrefixedID(kernel.NamespaceMemory)
		if err != nil {
			return mapWriteError("create user memory identity", ctx, err)
		}
		identityID = identity.String()
		metadataArg, err := encodeJSONArg("identity.metadata", input.Metadata)
		if err != nil {
			return mapWriteError("create user memory identity", ctx, err)
		}
		now := s.clock().UTC()
		capturedAt := timeValueOr(input.CapturedAt, now)
		var relationship any
		if input.Relationship != nil {
			relationship = nullableString(core.NormalizeIdentityRelationship(*input.Relationship))
		}
		var identityType any
		if input.Type != nil {
			identityType = nullableString(core.NormalizeIdentityType(*input.Type))
		}
		query := fmt.Sprintf(
			`INSERT INTO user_memories_identities (
				id, user_id, user_memory_id, metadata, tags, type, description,
				episodic_date, relationship, role, entity_id,
				captured_at, accessed_at, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4::jsonb, $5::text[], $6, $7,
				$8, $9, $10, $11,
				$12, $13, $14, $15
			)
			RETURNING %s`,
			userMemoryIdentityColumns(""),
		)
		if _, err := scanIdentity(tx.QueryRowContext(
			ctx,
			query,
			identityID,
			s.userID,
			memoryID,
			metadataArg,
			userMemoryTextArrayArg(input.Tags),
			identityType,
			nullableString(input.Description),
			nullableTime(input.EpisodicDate),
			relationship,
			nullableString(input.Role),
			nullableString(input.EntityID),
			capturedAt,
			now,
			now,
			now,
		)); err != nil {
			return mapWriteError("create user memory identity", ctx, err)
		}
		return enqueueMemoryEntityIDsTx(
			ctx, tx, MemoryIdentityFtsOutboxEntity, []string{identityID},
			queue.OutboxPriorityDefault,
		)
	})
	if err != nil {
		return "", "", err
	}
	return identityID, memoryID, nil
}

// UpdateActivity patches one visible activity row.
func (s *UserMemoryStore) UpdateActivity(
	ctx context.Context,
	id string,
	patch UserMemoryActivityUpdate,
) (bool, error) {
	b := &userMemoryArgBuilder{}
	sets := make([]string, 0, 4)
	if patch.Narrative.Set {
		sets = append(sets, "narrative = "+b.add(nullableString(patch.Narrative.Value)))
	}
	if patch.Notes.Set {
		sets = append(sets, "notes = "+b.add(nullableString(patch.Notes.Value)))
	}
	if patch.Status.Set {
		sets = append(sets, "status = "+b.add(nullableString(patch.Status.Value)))
	}
	return s.updateChildRow(ctx, "user_memories_activities", "a", id, sets, false, b, "update user memory activity")
}

// UpdateContext patches one visible context row.
func (s *UserMemoryStore) UpdateContext(
	ctx context.Context,
	id string,
	patch UserMemoryContextUpdate,
) (bool, error) {
	b := &userMemoryArgBuilder{}
	sets := make([]string, 0, 4)
	if patch.CurrentStatus.Set {
		sets = append(sets, "current_status = "+b.add(nullableString(patch.CurrentStatus.Value)))
	}
	if patch.Description.Set {
		sets = append(sets, "description = "+b.add(nullableString(patch.Description.Value)))
	}
	if patch.Title.Set {
		sets = append(sets, "title = "+b.add(nullableString(patch.Title.Value)))
	}
	return s.updateChildRow(ctx, "user_memories_contexts", "c", id, sets, true, b, "update user memory context")
}

// UpdateIdentity patches one visible identity row.
func (s *UserMemoryStore) UpdateIdentity(
	ctx context.Context,
	id string,
	patch UserMemoryIdentityUpdate,
) (bool, error) {
	b := &userMemoryArgBuilder{}
	sets := make([]string, 0, 9)
	if patch.Description.Set {
		sets = append(sets, "description = "+b.add(nullableString(patch.Description.Value)))
	}
	if patch.EpisodicDate.Set {
		sets = append(sets, "episodic_date = "+b.add(nullableTime(patch.EpisodicDate.Value)))
	}
	if patch.Relationship.Set {
		var normalized any
		if patch.Relationship.Value != nil {
			normalized = nullableString(core.NormalizeIdentityRelationship(*patch.Relationship.Value))
		}
		sets = append(sets, "relationship = "+b.add(normalized))
	}
	if patch.Role.Set {
		sets = append(sets, "role = "+b.add(nullableString(patch.Role.Value)))
	}
	if patch.Type.Set {
		var normalized any
		if patch.Type.Value != nil {
			normalized = nullableString(core.NormalizeIdentityType(*patch.Type.Value))
		}
		sets = append(sets, "type = "+b.add(normalized))
	}
	if patch.Tags.Set {
		sets = append(sets, "tags = "+b.add(userMemoryTextArrayArg(patch.Tags.Value))+"::text[]")
	}
	if patch.Metadata.Set {
		encoded, err := encodeJSONArg("identity.metadata", patch.Metadata.Value)
		if err != nil {
			return false, mapWriteError("update user memory identity", ctx, err)
		}
		sets = append(sets, "metadata = "+b.add(encoded)+"::jsonb")
	}
	if patch.EntityID.Set {
		sets = append(sets, "entity_id = "+b.add(nullableString(patch.EntityID.Value)))
	}
	return s.updateChildRow(ctx, "user_memories_identities", "i", id, sets, false, b, "update user memory identity")
}

// UpdatePreference patches one visible preference row.
func (s *UserMemoryStore) UpdatePreference(
	ctx context.Context,
	id string,
	patch UserMemoryPreferenceUpdate,
) (bool, error) {
	b := &userMemoryArgBuilder{}
	sets := make([]string, 0, 3)
	if patch.ConclusionDirectives.Set {
		sets = append(sets, "conclusion_directives = "+b.add(nullableString(patch.ConclusionDirectives.Value)))
	}
	if patch.Suggestions.Set {
		sets = append(sets, "suggestions = "+b.add(nullableString(patch.Suggestions.Value)))
	}
	return s.updateChildRow(ctx, "user_memories_preferences", "p", id, sets, false, b, "update user memory preference")
}

// UpdateExperience patches one visible legacy experience row.
func (s *UserMemoryStore) UpdateExperience(
	ctx context.Context,
	id string,
	patch UserMemoryExperienceUpdate,
) (bool, error) {
	b := &userMemoryArgBuilder{}
	sets := make([]string, 0, 10)
	if patch.Type.Set {
		sets = append(sets, "type = "+b.add(nullableString(patch.Type.Value)))
	}
	if patch.Situation.Set {
		sets = append(sets, "situation = "+b.add(nullableString(patch.Situation.Value)))
	}
	if patch.Reasoning.Set {
		sets = append(sets, "reasoning = "+b.add(nullableString(patch.Reasoning.Value)))
	}
	if patch.PossibleOutcome.Set {
		sets = append(sets, "possible_outcome = "+b.add(nullableString(patch.PossibleOutcome.Value)))
	}
	if patch.Action.Set {
		sets = append(sets, "action = "+b.add(nullableString(patch.Action.Value)))
	}
	if patch.KeyLearning.Set {
		sets = append(sets, "key_learning = "+b.add(nullableString(patch.KeyLearning.Value)))
	}
	if patch.ScoreConfidence.Set {
		sets = append(sets, "score_confidence = "+b.add(nullableFloat64(patch.ScoreConfidence.Value))+"::real")
	}
	if patch.Tags.Set {
		sets = append(sets, "tags = "+b.add(userMemoryTextArrayArg(patch.Tags.Value))+"::text[]")
	}
	if patch.Metadata.Set {
		encoded, err := encodeJSONArg("experience.metadata", patch.Metadata.Value)
		if err != nil {
			return false, mapWriteError("update user memory experience", ctx, err)
		}
		sets = append(sets, "metadata = "+b.add(encoded)+"::jsonb")
	}
	return s.updateChildRow(ctx, "user_memories_experiences", "e", id, sets, false, b, "update user memory experience")
}

func (s *UserMemoryStore) updateChildRow(
	ctx context.Context,
	table string,
	alias string,
	id string,
	sets []string,
	contextLegacy bool,
	b *userMemoryArgBuilder,
	op string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	sets = append(sets, "updated_at = "+b.add(s.clock().UTC()))
	idArg := b.add(id)
	visibility := s.userMemoryChildParentSQL(b, alias, contextLegacy)
	query := fmt.Sprintf(
		`UPDATE %s %s
		 SET %s
		 WHERE %s.id = %s AND %s
		 RETURNING %s.id`,
		table,
		alias,
		strings.Join(sets, ", "),
		alias,
		idArg,
		visibility,
		alias,
	)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, mapWriteError("begin "+op+" transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	var updatedID string
	err = tx.QueryRowContext(ctx, query, b.argsSlice()...).Scan(&updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapWriteError(op, ctx, err)
	}
	if entity := memoryChildEntity(table); entity != "" {
		if err := enqueueMemoryEntityIDsTx(
			ctx, tx, entity, []string{updatedID}, queue.OutboxPriorityDefault,
		); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, mapWriteError("commit "+op, ctx, err)
	}
	return true, nil
}

// DeleteActivity deletes the parent memory behind one visible activity.
func (s *UserMemoryStore) DeleteActivity(ctx context.Context, id string) (bool, error) {
	return s.deleteChildParentMemory(ctx, "user_memories_activities", "a", id, false, "delete user memory activity")
}

// DeleteContext deletes one visible context and every parent memory it links.
func (s *UserMemoryStore) DeleteContext(ctx context.Context, id string) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	var deleted bool
	err := s.withUserMemoryTx(ctx, "delete user memory context", func(tx *sql.Tx) error {
		b := &userMemoryArgBuilder{}
		idArg := b.add(id)
		visibility := s.userMemoryChildParentSQL(b, "c", true)
		var (
			userMemoryID  sql.NullString
			userMemoryIDs []byte
		)
		err := tx.QueryRowContext(
			ctx,
			fmt.Sprintf(
				`SELECT c.user_memory_id, c.user_memory_ids
				 FROM user_memories_contexts c
				 WHERE c.id = %s AND %s
				 FOR UPDATE`,
				idArg,
				visibility,
			),
			b.argsSlice()...,
		).Scan(&userMemoryID, &userMemoryIDs)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return mapWriteError("delete user memory context", ctx, err)
		}
		if _, err := tx.ExecContext(
			ctx,
			`DELETE FROM user_memories_contexts WHERE id = $1 AND user_id = $2`,
			id,
			s.userID,
		); err != nil {
			return mapWriteError("delete user memory context", ctx, err)
		}
		if err := enqueueMemoryEntityIDsTx(
			ctx, tx, MemoryContextFtsOutboxEntity, []string{id},
			queue.OutboxPriorityDestructive,
		); err != nil {
			return err
		}
		memoryIDs := make([]string, 0, 2)
		if userMemoryID.Valid && userMemoryID.String != "" {
			memoryIDs = append(memoryIDs, userMemoryID.String)
		}
		memoryIDs = appendUniqueStrings(memoryIDs, decodeStringArrayJSON(userMemoryIDs)...)
		if len(memoryIDs) > 0 {
			deletedParents, err := queryFtsOutboxIDsTx(ctx, tx, `
				SELECT id FROM user_memories
				WHERE user_id = $1 AND id = ANY($2::text[])
					AND is_deleted IS NOT TRUE
					AND (state IS NULL OR state NOT IN ('superseded', 'rejected'))
				ORDER BY id
				FOR UPDATE`, s.userID, memoryIDs)
			if err != nil {
				return mapWriteError("lock user memory context parents", ctx, err)
			}
			fanoutItems, err := memoryFanoutItemsTx(
				ctx, tx, deletedParents, queue.OutboxPriorityDestructive,
			)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				ctx,
				`DELETE FROM user_memories
				 WHERE user_id = $1 AND id = ANY($2::text[])
					AND is_deleted IS NOT TRUE
					AND (state IS NULL OR state NOT IN ('superseded', 'rejected'))`,
				s.userID,
				memoryIDs,
			); err != nil {
				return mapWriteError("delete user memory context", ctx, err)
			}
			if err := enqueueUserMemoryDeleteItemsTx(
				ctx, tx, deletedParents, fanoutItems,
			); err != nil {
				return err
			}
		}
		deleted = true
		return nil
	})
	return deleted, err
}

// DeleteIdentity deletes the parent memory behind one visible identity.
func (s *UserMemoryStore) DeleteIdentity(ctx context.Context, id string) (bool, error) {
	return s.deleteChildParentMemory(ctx, "user_memories_identities", "i", id, false, "delete user memory identity")
}

// DeletePreference deletes the parent memory behind one visible preference.
func (s *UserMemoryStore) DeletePreference(ctx context.Context, id string) (bool, error) {
	return s.deleteChildParentMemory(ctx, "user_memories_preferences", "p", id, false, "delete user memory preference")
}

// DeleteExperience deletes the parent memory behind one visible experience.
func (s *UserMemoryStore) DeleteExperience(ctx context.Context, id string) (bool, error) {
	return s.deleteChildParentMemory(ctx, "user_memories_experiences", "e", id, false, "delete user memory experience")
}

func (s *UserMemoryStore) deleteChildParentMemory(
	ctx context.Context,
	table string,
	alias string,
	id string,
	contextLegacy bool,
	op string,
) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrNilDB
	}
	var deleted bool
	err := s.withUserMemoryTx(ctx, op, func(tx *sql.Tx) error {
		b := &userMemoryArgBuilder{}
		idArg := b.add(id)
		visibility := s.userMemoryChildParentSQL(b, alias, contextLegacy)
		var parentID sql.NullString
		err := tx.QueryRowContext(
			ctx,
			fmt.Sprintf(
				`SELECT %s.user_memory_id
				 FROM %s %s
				 WHERE %s.id = %s AND %s
				 FOR UPDATE`,
				alias, table, alias, alias, idArg, visibility,
			),
			b.argsSlice()...,
		).Scan(&parentID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return mapWriteError(op, ctx, err)
		}
		if !parentID.Valid || parentID.String == "" {
			return nil
		}
		fanoutItems, err := memoryFanoutItemsTx(
			ctx, tx, []string{parentID.String}, queue.OutboxPriorityDestructive,
		)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(
			ctx,
			`DELETE FROM user_memories
			 WHERE id = $1 AND user_id = $2
				AND is_deleted IS NOT TRUE
				AND (state IS NULL OR state NOT IN ('superseded', 'rejected'))`,
			parentID.String,
			s.userID,
		)
		if err != nil {
			return mapWriteError(op, ctx, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return mapWriteError(op, ctx, err)
		}
		deleted = affected > 0
		if affected > 0 {
			if err := enqueueUserMemoryDeleteItemsTx(
				ctx, tx, []string{parentID.String}, fanoutItems,
			); err != nil {
				return err
			}
		}
		return nil
	})
	return deleted, err
}

type userMemoryContextInsert struct {
	ID                 string
	UserMemoryID       string
	UserMemoryIDs      any
	Metadata           any
	Tags               []string
	AssociatedObjects  any
	AssociatedSubjects any
	Title              *string
	Description        *string
	Type               *string
	CurrentStatus      *string
	ScoreImpact        *float64
	ScoreUrgency       *float64
	Now                *string
	NextSteps          any
	OpenQuestions      any
	FirstSeenAt        *time.Time
	LastEvidenceAt     *time.Time
	SynthesizedAt      *time.Time
	CapturedAt         time.Time
	AccessedAt         time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (s *UserMemoryStore) insertContextRow(
	ctx context.Context,
	q queryRower,
	input userMemoryContextInsert,
) (*UserMemoryContextRecord, error) {
	query := fmt.Sprintf(
		`INSERT INTO user_memories_contexts (
			id, user_id, user_memory_id, user_memory_ids, metadata, tags,
			associated_objects, associated_subjects, title, description, type,
			current_status, score_impact, score_urgency, now, next_steps,
			open_questions, first_seen_at, last_evidence_at, synthesized_at,
			captured_at, accessed_at, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4::jsonb, $5::jsonb, $6::text[],
			$7::jsonb, $8::jsonb, $9, $10, $11,
			$12, $13::numeric, $14::numeric, $15, $16::jsonb,
			$17::jsonb, $18, $19, $20,
			$21, $22, $23, $24
		)
		RETURNING %s`,
		userMemoryContextColumns(""),
	)
	rec, err := scanContext(q.QueryRowContext(
		ctx,
		query,
		input.ID,
		s.userID,
		input.UserMemoryID,
		input.UserMemoryIDs,
		input.Metadata,
		userMemoryTextArrayArg(input.Tags),
		input.AssociatedObjects,
		input.AssociatedSubjects,
		nullableString(input.Title),
		nullableString(input.Description),
		nullableString(input.Type),
		nullableString(input.CurrentStatus),
		nullableFloat64(input.ScoreImpact),
		nullableFloat64(input.ScoreUrgency),
		nullableString(input.Now),
		input.NextSteps,
		input.OpenQuestions,
		nullableTime(input.FirstSeenAt),
		nullableTime(input.LastEvidenceAt),
		nullableTime(input.SynthesizedAt),
		input.CapturedAt,
		input.AccessedAt,
		input.CreatedAt,
		input.UpdatedAt,
	))
	if err != nil {
		return nil, mapWriteError("create user memory context", ctx, err)
	}
	if rec == nil {
		return nil, mapWriteError("create user memory context", ctx, sql.ErrNoRows)
	}
	return rec, nil
}

func scanContext(row rowScanner) (*UserMemoryContextRecord, error) {
	var raw userMemoryContextRaw
	if err := row.Scan(raw.dest()...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}
		return nil, err
	}
	return raw.record(), nil
}

func scanActivity(row rowScanner) (*UserMemoryActivityRecord, error) {
	var raw userMemoryActivityRaw
	if err := row.Scan(raw.dest()...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}
		return nil, err
	}
	return raw.record(), nil
}

func scanIdentity(row rowScanner) (*UserMemoryIdentityRecord, error) {
	var raw userMemoryIdentityRaw
	if err := row.Scan(raw.dest()...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}
		return nil, err
	}
	return raw.record(), nil
}

func scanPreference(row rowScanner) (*UserMemoryPreferenceRecord, error) {
	var raw userMemoryPreferenceRaw
	if err := row.Scan(raw.dest()...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}
		return nil, err
	}
	return raw.record(), nil
}

func scanExperience(row rowScanner) (*UserMemoryExperienceRecord, error) {
	var raw userMemoryExperienceRaw
	if err := row.Scan(raw.dest()...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}
		return nil, err
	}
	return raw.record(), nil
}

func defaultObjectArray(value []map[string]any) []map[string]any {
	if value == nil {
		return []map[string]any{}
	}
	return value
}

func nullableFloat64(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func appendUniqueStrings(target []string, values ...string) []string {
	seen := make(map[string]struct{}, len(target)+len(values))
	for _, value := range target {
		seen[value] = struct{}{}
	}
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		target = append(target, value)
	}
	return target
}
