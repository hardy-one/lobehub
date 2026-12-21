package core

import "strings"

const (
	// MaxPlatformAgentIDLength mirrors the baseline addPlatformAgent zod cap.
	MaxPlatformAgentIDLength = 64
)

// ToPlatformAgentSlug mirrors toPlatformAgentSlug.
func ToPlatformAgentSlug(id string) string {
	return PlatformAgentSlugPrefix + id
}

// ParsePlatformAgentSlug mirrors parsePlatformAgentSlug: it returns the id
// after `platform:` or false for any other slug.
func ParsePlatformAgentSlug(slug string) (string, bool) {
	if !strings.HasPrefix(slug, PlatformAgentSlugPrefix) {
		return "", false
	}
	id := strings.TrimPrefix(slug, PlatformAgentSlugPrefix)
	if id == "" {
		return "", false
	}
	return id, true
}

// ValidatePlatformAgentID enforces the baseline input length cap and keeps the
// derived `platform:<id>` slug inside the agents.slug varchar(100) limit.
func ValidatePlatformAgentID(id string) error {
	if strings.TrimSpace(id) == "" {
		return validationErr("id", "is required")
	}
	if len([]rune(id)) > MaxPlatformAgentIDLength {
		return validationErr("id", "must be at most 64 characters")
	}
	if len([]rune(ToPlatformAgentSlug(id))) > MaxAgentSlugLength {
		return validationErr("id", "produces a slug longer than 100 characters")
	}
	return nil
}
