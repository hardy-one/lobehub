package store

import "strings"

func userMemoryContextColumns(alias string) string {
	return prefixedColumnList(alias,
		"id",
		"user_id",
		"user_memory_id",
		"user_memory_ids",
		"metadata",
		"to_jsonb(tags) AS tags",
		"associated_objects",
		"associated_subjects",
		"title",
		"description",
		"type",
		"current_status",
		"score_impact::double precision AS score_impact",
		"score_urgency::double precision AS score_urgency",
		"now",
		"next_steps",
		"open_questions",
		"first_seen_at",
		"last_evidence_at",
		"synthesized_at",
		"captured_at",
		"accessed_at",
		"created_at",
		"updated_at",
	)
}

func userMemoryActivityColumns(alias string) string {
	return prefixedColumnList(alias,
		"id",
		"user_id",
		"user_memory_id",
		"metadata",
		"to_jsonb(tags) AS tags",
		"type",
		"status",
		"timezone",
		"starts_at",
		"ends_at",
		"associated_objects",
		"associated_subjects",
		"associated_locations",
		"notes",
		"narrative",
		"feedback",
		"dossier_id",
		"injectable",
		"captured_at",
		"accessed_at",
		"created_at",
		"updated_at",
	)
}

func userMemoryIdentityColumns(alias string) string {
	return prefixedColumnList(alias,
		"id",
		"user_id",
		"user_memory_id",
		"metadata",
		"to_jsonb(tags) AS tags",
		"type",
		"description",
		"episodic_date",
		"relationship",
		"role",
		"entity_id",
		"captured_at",
		"accessed_at",
		"created_at",
		"updated_at",
	)
}

func userMemoryPreferenceColumns(alias string) string {
	return prefixedColumnList(alias,
		"id",
		"user_id",
		"user_memory_id",
		"metadata",
		"to_jsonb(tags) AS tags",
		"conclusion_directives",
		"type",
		"suggestions",
		"score_priority::double precision AS score_priority",
		"holder_entity_id",
		"applies_to_entity_id",
		"scope",
		"evidence_source",
		"evidence_count",
		"last_evidence_at",
		"captured_at",
		"accessed_at",
		"created_at",
		"updated_at",
	)
}

func userMemoryExperienceColumns(alias string) string {
	return prefixedColumnList(alias,
		"id",
		"user_id",
		"user_memory_id",
		"metadata",
		"to_jsonb(tags) AS tags",
		"type",
		"situation",
		"reasoning",
		"possible_outcome",
		"action",
		"key_learning",
		"score_confidence::double precision AS score_confidence",
		"captured_at",
		"accessed_at",
		"created_at",
		"updated_at",
	)
}

func userPersonaDocumentColumns(alias string) string {
	return prefixedColumnList(alias,
		"id",
		"user_id",
		"profile",
		"tagline",
		"persona",
		"memory_ids",
		"source_ids",
		"metadata",
		"version",
		"captured_at",
		"accessed_at",
		"created_at",
		"updated_at",
	)
}

func userPersonaHistoryColumns(alias string) string {
	return prefixedColumnList(alias,
		"id",
		"user_id",
		"persona_id",
		"profile",
		"snapshot_persona",
		"snapshot_tagline",
		"reasoning",
		"diff_persona",
		"diff_tagline",
		"snapshot",
		"summary",
		"edited_by",
		"memory_ids",
		"source_ids",
		"metadata",
		"previous_version",
		"next_version",
		"captured_at",
		"accessed_at",
		"created_at",
		"updated_at",
	)
}

func prefixedColumnList(alias string, columns ...string) string {
	parts := make([]string, len(columns))
	for i, column := range columns {
		if alias == "" {
			parts[i] = column
			continue
		}
		parts[i] = qualifyColumn(alias, column)
	}
	return strings.Join(parts, ", ")
}

func qualifyColumn(alias, expression string) string {
	if strings.Contains(expression, " AS ") {
		parts := strings.SplitN(expression, " AS ", 2)
		return qualifyColumn(alias, parts[0]) + " AS " + parts[1]
	}
	if _, _, ok := strings.Cut(expression, "("); ok {
		// to_jsonb(tags): qualify the bare column inside the parentheses.
		if strings.HasPrefix(expression, "to_jsonb(") && strings.HasSuffix(expression, ")") {
			inner := strings.TrimSuffix(strings.TrimPrefix(expression, "to_jsonb("), ")")
			return "to_jsonb(" + alias + "." + inner + ")"
		}
		return expression
	}
	if strings.Contains(expression, ".") {
		return expression
	}
	if strings.Contains(expression, "::") {
		parts := strings.SplitN(expression, "::", 2)
		return alias + "." + parts[0] + "::" + parts[1]
	}
	return alias + "." + expression
}
