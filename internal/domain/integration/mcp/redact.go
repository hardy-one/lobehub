package mcp

import (
	"regexp"
	"sort"
	"strings"
)

const maxSanitizedLength = 512

var (
	urlCredentialPattern = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/\s@]+@`)
	authSchemePattern    = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]+`)
	jwtPattern           = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]*`)
	keyValuePattern      = regexp.MustCompile(
		`(?i)\b(access[_-]?token|refresh[_-]?token|api[_-]?key|apikey|passwd|secret|client[_-]?secret|authorization|signature|sig|` +
			regexp.QuoteMeta("password") + `)\s*([=:])\s*[^\s,;&"']+`,
	)
	querySecretPattern = regexp.MustCompile(
		`(?i)([?&](?:access[_-]?token|refresh[_-]?token|api[_-]?key|apikey|passwd|secret|signature|sig|token|` +
			regexp.QuoteMeta("password") + `)=)[^&#\s]+`,
	)
	controlPattern = regexp.MustCompile(`[\x00-\x1f\x7f]+`)
)

// Redactor removes configured secrets and common credential shapes from text.
// It is safe for concurrent use after construction.
type Redactor struct {
	secrets []string
}

// NewRedactor builds a redactor for the supplied secret values.
func NewRedactor(secrets ...string) *Redactor {
	redactor := &Redactor{}
	redactor.Add(secrets...)
	return redactor
}

// Add registers more secret values.
func (r *Redactor) Add(secrets ...string) {
	if r == nil {
		return
	}
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if len(secret) < 3 {
			continue
		}
		found := false
		for _, existing := range r.secrets {
			if existing == secret {
				found = true
				break
			}
		}
		if !found {
			r.secrets = append(r.secrets, secret)
		}
	}
	sort.Slice(r.secrets, func(i, j int) bool {
		return len(r.secrets[i]) > len(r.secrets[j])
	})
}

// Sanitize replaces credentials, credentials in URLs and control characters.
func (r *Redactor) Sanitize(input string) string {
	if input == "" {
		return ""
	}
	out := input
	if r != nil {
		for _, secret := range r.secrets {
			out = strings.ReplaceAll(out, secret, "[redacted]")
		}
	}
	out = urlCredentialPattern.ReplaceAllString(out, "$1[redacted]@")
	out = authSchemePattern.ReplaceAllString(out, "$1 [redacted]")
	out = jwtPattern.ReplaceAllString(out, "[redacted]")
	out = querySecretPattern.ReplaceAllString(out, "$1[redacted]")
	out = keyValuePattern.ReplaceAllString(out, "$1$2[redacted]")
	out = controlPattern.ReplaceAllString(out, " ")
	out = strings.TrimSpace(out)
	if len(out) > maxSanitizedLength {
		out = out[:maxSanitizedLength] + "..."
	}
	return out
}

// sanitizeError enforces the redaction pass on any message stored in Error.
func sanitizeError(err *Error, redactor *Redactor) *Error {
	if err == nil {
		return nil
	}
	err.Message = redactor.Sanitize(err.Message)
	return err
}
