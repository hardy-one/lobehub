package tools

// Memory enums mirror packages/types/src/userMemory/shared.ts and layers.ts.
var (
	MemoryRelationships = []string{
		"aunt", "brother", "classmate", "colleague", "couple", "coworker",
		"daughter", "father", "friend", "granddaughter", "grandfather",
		"grandmother", "grandson", "husband", "manager", "mentee", "mentor",
		"mother", "nephew", "niece", "other", "partner", "self", "sibling",
		"sister", "son", "spouse", "teammate", "uncle", "wife",
	}
	MemoryTypes = []string{
		"activity", "context", "event", "fact", "location", "other",
		"people", "preference", "technology", "topic",
	}
	MemoryContextStatuses     = []string{"aborted", "cancelled", "completed", "ongoing", "on_hold", "planned"}
	MemoryContextObjectTypes  = []string{"application", "item", "knowledge", "other", "person", "place"}
	MemoryContextSubjectTypes = []string{"item", "other", "person", "pet"}
	MemoryIdentityTypes       = []string{"demographic", "personal", "professional"}
	MemoryLayers              = []string{"activity", "context", "identity", "preference"}
	MemoryMergeStrategies     = []string{"merge", "replace"}
	MemoryActivityTypes       = []string{
		"appointment", "call", "celebration", "class", "conference", "errand",
		"event", "exercise", "meal", "meeting", "other", "project-session",
		"social", "task", "trip", "workshop",
	}
	MemoryActivityStatuses = []string{"planned", "completed", "cancelled", "ongoing", "on_hold", "pending"}
	MemoryTaxonomyIncludes = []string{"categories", "labels", "relationships", "roles", "statuses", "tags", "types"}
)

func memoryManifest() Manifest {
	never := InterventionPolicy{Mode: InterventionNever}
	readPerm := []string{PermissionMemoryRead}
	writePerm := []string{PermissionMemoryWrite}

	stringArray := func(description string) map[string]any {
		return map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": description,
		}
	}
	nullableStringArray := func(description string) map[string]any {
		return map[string]any{
			"type":        []string{"array", "null"},
			"items":       map[string]any{"type": "string"},
			"description": description,
		}
	}
	enumString := func(values []string, description string) map[string]any {
		return map[string]any{"type": "string", "enum": values, "description": description}
	}

	contextMemoryProps := map[string]any{
		"title":          map[string]any{"type": "string", "description": "Brief descriptive title."},
		"summary":        map[string]any{"type": "string", "description": "Concise overview of this specific memory."},
		"details":        map[string]any{"type": "string", "description": "Optional detailed information."},
		"memoryCategory": map[string]any{"type": "string", "description": "Memory category."},
		"memoryType":     enumString(MemoryTypes, "Memory type."),
		"tags":           stringArray("User defined tags that summarize the context facets."),
		"sourceIds":      nullableStringArray("Stable source message ids that support this memory."),
	}
	contextDetail := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"title":         map[string]any{"type": "string"},
			"description":   map[string]any{"type": "string"},
			"type":          map[string]any{"type": "string"},
			"currentStatus": enumString(MemoryContextStatuses, "High level status marker."),
			"scoreImpact":   map[string]any{"type": "number", "minimum": 0, "maximum": 1},
			"scoreUrgency":  map[string]any{"type": "number", "minimum": 0, "maximum": 1},
			"labels":        stringArray("Model generated tags that summarize the context themes."),
			"associatedObjects": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"name":  map[string]any{"type": "string"},
						"type":  enumString(MemoryContextObjectTypes, "Associated object type."),
						"extra": map[string]any{"type": []string{"string", "null"}},
					},
					"required": []string{"extra", "name", "type"},
				},
			},
			"associatedSubjects": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"name":  map[string]any{"type": "string"},
						"type":  enumString(MemoryContextSubjectTypes, "Associated subject type."),
						"extra": map[string]any{"type": []string{"string", "null"}},
					},
					"required": []string{"extra", "name", "type"},
				},
			},
		},
		"required": []string{
			"associatedObjects", "associatedSubjects", "currentStatus", "description",
			"labels", "scoreImpact", "scoreUrgency", "title", "type",
		},
	}
	addContextSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"title":          contextMemoryProps["title"],
			"summary":        contextMemoryProps["summary"],
			"details":        contextMemoryProps["details"],
			"memoryCategory": contextMemoryProps["memoryCategory"],
			"memoryType":     contextMemoryProps["memoryType"],
			"tags":           contextMemoryProps["tags"],
			"sourceIds":      contextMemoryProps["sourceIds"],
			"withContext":    contextDetail,
		},
		"required": []string{"details", "memoryCategory", "memoryType", "summary", "tags", "title", "withContext"},
	}

	activityDetail := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"narrative": map[string]any{"type": "string"},
			"type":      enumString(MemoryActivityTypes, "Activity type enum."),
			"status":    map[string]any{"type": []string{"string", "null"}, "enum": appendStringNull(MemoryActivityStatuses)},
			"timezone":  map[string]any{"type": []string{"string", "null"}},
			"startsAt":  map[string]any{"type": []string{"string", "null"}},
			"endsAt":    map[string]any{"type": []string{"string", "null"}},
			"feedback":  map[string]any{"type": []string{"string", "null"}},
			"notes":     map[string]any{"type": []string{"string", "null"}},
			"tags":      nullableStringArray("Optional activity-specific tags."),
			"metadata":  map[string]any{"type": []string{"object", "null"}},
			"associatedLocations": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"name":    map[string]any{"type": "string"},
						"type":    map[string]any{"type": "string"},
						"address": map[string]any{"type": []string{"string", "null"}},
						"extra":   map[string]any{"type": []string{"string", "null"}},
						"tags":    nullableStringArray("Location tags."),
					},
					"required": []string{"name"},
				},
			},
			"associatedObjects": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"name":  map[string]any{"type": "string"},
						"type":  map[string]any{"type": "string"},
						"extra": map[string]any{"type": []string{"string", "null"}},
					},
					"required": []string{"name"},
				},
			},
			"associatedSubjects": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"name":  map[string]any{"type": "string"},
						"type":  map[string]any{"type": "string"},
						"extra": map[string]any{"type": []string{"string", "null"}},
					},
					"required": []string{"name"},
				},
			},
		},
		"required": []string{
			"narrative", "type", "associatedLocations", "associatedObjects", "associatedSubjects",
			"startsAt", "endsAt", "status", "tags", "timezone", "metadata", "feedback", "notes",
		},
	}
	addActivitySchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"title":          map[string]any{"type": "string"},
			"summary":        map[string]any{"type": "string"},
			"details":        map[string]any{"type": "string"},
			"memoryCategory": map[string]any{"type": "string"},
			"memoryType":     map[string]any{"type": "string", "const": "activity"},
			"tags":           stringArray("Model generated tags."),
			"sourceIds":      nullableStringArray("Stable source message ids."),
			"withActivity":   activityDetail,
		},
		"required": []string{"title", "summary", "details", "memoryType", "memoryCategory", "tags", "withActivity"},
	}

	identityDetail := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"description":     map[string]any{"type": "string"},
			"role":            map[string]any{"type": "string"},
			"relationship":    enumString(MemoryRelationships, "Relationship."),
			"type":            enumString(MemoryIdentityTypes, "Identity type."),
			"episodicDate":    map[string]any{"type": []string{"string", "null"}},
			"sourceEvidence":  map[string]any{"type": []string{"string", "null"}},
			"extractedLabels": stringArray("Extracted labels."),
			"sourceIds":       nullableStringArray("Stable source message ids."),
			"scoreConfidence": map[string]any{"type": "number"},
		},
		"required": []string{
			"description", "episodicDate", "extractedLabels", "relationship", "role",
			"scoreConfidence", "sourceEvidence", "type",
		},
	}
	addIdentitySchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"title":          map[string]any{"type": "string"},
			"summary":        map[string]any{"type": "string"},
			"details":        map[string]any{"type": []string{"string", "null"}},
			"memoryCategory": map[string]any{"type": "string"},
			"memoryType":     enumString(MemoryTypes, "Memory type."),
			"tags":           stringArray("Model generated tags."),
			"withIdentity":   identityDetail,
		},
		"required": []string{"details", "memoryCategory", "memoryType", "summary", "tags", "title", "withIdentity"},
	}

	preferenceDetail := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"conclusionDirectives": map[string]any{"type": "string"},
			"type":                 map[string]any{"type": "string"},
			"scorePriority":        map[string]any{"type": "number", "minimum": 0, "maximum": 1},
			"extractedLabels":      stringArray("Model generated tags."),
			"extractedScopes":      stringArray("Preference scopes."),
			"suggestions":          stringArray("Follow-up suggestions."),
			"appContext": map[string]any{
				"type": []string{"object", "null"},
				"properties": map[string]any{
					"app":     map[string]any{"type": []string{"string", "null"}},
					"feature": map[string]any{"type": []string{"string", "null"}},
					"route":   map[string]any{"type": []string{"string", "null"}},
					"surface": map[string]any{"type": []string{"string", "null"}},
				},
				"required": []string{"app", "feature", "route", "surface"},
			},
			"originContext": map[string]any{
				"type": []string{"object", "null"},
				"properties": map[string]any{
					"actor":             map[string]any{"type": "string"},
					"applicableWhen":    map[string]any{"type": []string{"string", "null"}},
					"notApplicableWhen": map[string]any{"type": []string{"string", "null"}},
					"scenario":          map[string]any{"type": []string{"string", "null"}},
					"trigger":           map[string]any{"type": []string{"string", "null"}},
				},
				"required": []string{"actor", "applicableWhen", "notApplicableWhen", "scenario", "trigger"},
			},
		},
		"required": []string{
			"appContext", "conclusionDirectives", "extractedLabels", "extractedScopes",
			"originContext", "scorePriority", "suggestions", "type",
		},
	}
	addPreferenceSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"title":          map[string]any{"type": "string"},
			"summary":        map[string]any{"type": "string"},
			"details":        map[string]any{"type": "string"},
			"memoryCategory": map[string]any{"type": "string"},
			"memoryType":     enumString(MemoryTypes, "Memory type."),
			"tags":           stringArray("Model generated tags."),
			"sourceIds":      nullableStringArray("Stable source message ids."),
			"withPreference": preferenceDetail,
		},
		"required": []string{"title", "summary", "tags", "details", "memoryCategory", "memoryType", "withPreference"},
	}

	timeIntentSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"selector": map[string]any{
				"type": "string",
				"enum": []string{
					"today", "yesterday", "currentWeek", "lastWeek", "lastWeekend",
					"lastWeekdays", "currentMonth", "lastMonth", "currentYear", "lastYear",
					"day", "month", "year", "relativeDay", "range",
				},
			},
			"anchor":     map[string]any{"type": "string", "enum": []string{"today", "yesterday"}},
			"date":       map[string]any{"type": "string"},
			"start":      map[string]any{"type": "string"},
			"end":        map[string]any{"type": "string"},
			"month":      map[string]any{"type": "integer", "minimum": 1, "maximum": 12},
			"year":       map[string]any{"type": "integer", "minimum": 1970, "maximum": 9999},
			"offsetDays": map[string]any{"type": "integer"},
		},
		"required": []string{"selector"},
	}
	searchSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"queries":       stringArray("One or more search queries."),
			"categories":    stringArray("Optional memory categories."),
			"tags":          stringArray("Optional tags."),
			"labels":        stringArray("Optional labels."),
			"types":         stringArray("Optional memory types."),
			"status":        stringArray("Optional status values."),
			"relationships": map[string]any{"type": "array", "items": enumString(MemoryRelationships, "Relationship")},
			"layers":        map[string]any{"type": "array", "items": enumString(MemoryLayers, "Memory layer")},
			"timeIntent":    timeIntentSchema,
			"timeRange": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"start": map[string]any{"type": "string"},
					"end":   map[string]any{"type": "string"},
					"field": map[string]any{
						"type": "string",
						"enum": []string{"capturedAt", "createdAt", "endsAt", "episodicDate", "startsAt", "updatedAt"},
					},
				},
			},
			"topK": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"activities":  map[string]any{"type": "integer", "minimum": 0},
					"contexts":    map[string]any{"type": "integer", "minimum": 0},
					"identities":  map[string]any{"type": "integer", "minimum": 0},
					"preferences": map[string]any{"type": "integer", "minimum": 0},
				},
			},
		},
	}
	taxonomySchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"include": map[string]any{"type": "array", "items": enumString(MemoryTaxonomyIncludes, "Taxonomy bucket")},
			"layers":  map[string]any{"type": "array", "items": enumString(MemoryLayers, "Memory layer")},
			"limit":   map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
			"q":       map[string]any{"type": "string"},
		},
	}

	nullableString := func(description string) map[string]any {
		return map[string]any{"type": []string{"string", "null"}, "description": description}
	}
	updateSetSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"title":          nullableString("New title or null to keep."),
			"summary":        nullableString("New summary or null to keep."),
			"details":        nullableString("New details or null to keep."),
			"memoryCategory": nullableString("New category or null to keep."),
			"memoryType": map[string]any{
				"type": []string{"string", "null"},
				"enum": appendStringNull(MemoryTypes),
			},
			"tags": nullableStringArray("New tags or null to keep."),
			"withIdentity": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"description":     nullableString("Description."),
					"extractedLabels": nullableStringArray("Extracted labels."),
					"role":            nullableString("Role."),
					"relationship":    map[string]any{"type": []string{"string", "null"}},
					"type":            map[string]any{"type": []string{"string", "null"}},
					"episodicDate":    nullableString("Episodic date."),
					"sourceEvidence":  nullableString("Source evidence."),
					"sourceIds":       nullableStringArray("Source ids."),
					"scoreConfidence": map[string]any{"type": []string{"number", "null"}},
				},
				"required": []string{"description", "extractedLabels", "role"},
			},
		},
		"required": []string{"withIdentity"},
	}
	updateIdentitySchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"id":            map[string]any{"type": "string"},
			"mergeStrategy": enumString(MemoryMergeStrategies, "Merge strategy."),
			"set":           updateSetSchema,
		},
		"required": []string{"id", "mergeStrategy", "set"},
	}
	removeIdentitySchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"id":     map[string]any{"type": "string"},
			"reason": map[string]any{"type": "string"},
		},
		"required": []string{"id", "reason"},
	}

	return Manifest{
		Identifier:    MemoryIdentifier,
		Name:          "Memory",
		Description:   "Store and recall user preferences, activities, identities, and contexts across conversations.",
		Avatar:        "🧠",
		SystemRole:    "Use the memory tool to search and maintain the user's long-term memories with their current taxonomy.",
		Type:          "builtin",
		RequiresActor: true,
		Actions: []ActionManifest{
			{
				Name:                 "searchUserMemory",
				Description:          "Retrieve memories using one or more search queries plus optional filters.",
				Permissions:          readPerm,
				Intervention:         never,
				MaxCallsPerOperation: 20,
				Parameters:           searchSchema,
			},
			{
				Name:         "queryTaxonomyOptions",
				Description:  "List existing taxonomy options such as categories, tags, labels, statuses, roles and relationships.",
				Permissions:  readPerm,
				Intervention: never,
				Parameters:   taxonomySchema,
			},
			{
				Name:         "addContextMemory",
				Description:  "Create a context memory capturing ongoing situations, projects or environments.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters:   addContextSchema,
			},
			{
				Name:         "addActivityMemory",
				Description:  "Record an activity memory capturing what happened, when, where and with whom.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters:   addActivitySchema,
			},
			{
				Name:         "addIdentityMemory",
				Description:  "Add an identity memory describing enduring facts about a person.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters:   addIdentitySchema,
			},
			{
				Name:         "addPreferenceMemory",
				Description:  "Create a preference memory encoding durable directives or choices.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters:   addPreferenceSchema,
			},
			{
				Name:         "updateIdentityMemory",
				Description:  "Update an existing identity memory using merge or replace strategy.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters:   updateIdentitySchema,
			},
			{
				Name:         "removeIdentityMemory",
				Description:  "Remove an identity memory with a concise reason.",
				Permissions:  writePerm,
				Intervention: never,
				Parameters:   removeIdentitySchema,
			},
		},
	}
}

func appendStringNull(values []string) []any {
	out := make([]any, 0, len(values)+1)
	for _, value := range values {
		out = append(out, value)
	}
	out = append(out, nil)
	return out
}
