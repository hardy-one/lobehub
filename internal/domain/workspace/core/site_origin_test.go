package core_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

func TestNormalizeSiteOriginMatchesBaselineVectors(t *testing.T) {
	valid := map[string]string{
		"HTTPS://Fieldnotes.App:443":          "https://fieldnotes.app",
		"https://preview.fieldnotes.app:8443": "https://preview.fieldnotes.app:8443",
		"https://fieldnotes.app:65535":        "https://fieldnotes.app:65535",
		"https://fieldnotes.app:00443":        "https://fieldnotes.app",
		"http://localhost:3000":               "http://localhost:3000",
		"http://127.0.0.1:5173":               "http://127.0.0.1:5173",
		"https://fieldnotes.app/":             "https://fieldnotes.app",
		"https://*.Fieldnotes.app":            "https://*.fieldnotes.app",
		"https://*.preview.fieldnotes.app":    "https://*.preview.fieldnotes.app",
	}
	for input, want := range valid {
		got, reason, ok := core.NormalizeSiteOrigin(input)
		if !ok || got != want || reason != "" {
			t.Errorf("NormalizeSiteOrigin(%q) = (%q, %q, %v), want (%q, ok)", input, got, reason, ok, want)
		}
	}

	invalid := map[string]string{
		"https://fieldnotes.app:99999":   core.SiteOriginReasonInvalid,
		"http://192.168.1.5:3000":        core.SiteOriginReasonInsecure,
		"https://fieldnotes.app/blog":    core.SiteOriginReasonPath,
		"https://fieldnotes.app/?a=1":    core.SiteOriginReasonPath,
		"https://user:pw@fieldnotes.app": core.SiteOriginReasonInvalid,
		"https://*.vercel.app":           core.SiteOriginReasonSharedHostWildcard,
		"https://*.netlify.app":          core.SiteOriginReasonSharedHostWildcard,
		"https://*.github.io":            core.SiteOriginReasonSharedHostWildcard,
		"https://*.pages.dev":            core.SiteOriginReasonSharedHostWildcard,
		"https://*.com":                  core.SiteOriginReasonSharedHostWildcard,
		"https://*.co.uk":                core.SiteOriginReasonSharedHostWildcard,
		"https://app.*.fieldnotes.app":   core.SiteOriginReasonInvalid,
		"https://*":                      core.SiteOriginReasonInvalid,
		"fieldnotes.app":                 core.SiteOriginReasonInvalid,
		"ftp://fieldnotes.app":           core.SiteOriginReasonInvalid,
		"":                               core.SiteOriginReasonInvalid,
	}
	for input, wantReason := range invalid {
		got, reason, ok := core.NormalizeSiteOrigin(input)
		if ok || got != "" || reason != wantReason {
			t.Errorf("NormalizeSiteOrigin(%q) = (%q, %q, %v), want reason %q", input, got, reason, ok, wantReason)
		}
	}
}

func TestNormalizeSiteOriginsDeduplicatesAndReportsIndex(t *testing.T) {
	origins, issue := core.NormalizeSiteOrigins([]string{
		"HTTPS://Fieldnotes.App/",
		"https://fieldnotes.app",
		"https://*.fieldnotes.app",
		"https://*.fieldnotes.app/",
	})
	if issue != nil {
		t.Fatalf("NormalizeSiteOrigins issue = %v", issue)
	}
	want := []string{"https://fieldnotes.app", "https://*.fieldnotes.app"}
	if !reflect.DeepEqual(origins, want) {
		t.Fatalf("origins = %#v, want %#v", origins, want)
	}

	_, issue = core.NormalizeSiteOrigins([]string{"https://fieldnotes.app", "https://*.vercel.app"})
	if issue == nil || issue.Index != 1 || issue.Reason != core.SiteOriginReasonSharedHostWildcard {
		t.Fatalf("issue = %#v", issue)
	}
	if issue.Error() != "invalidOrigin:1:sharedHostWildcard" {
		t.Fatalf("issue message = %q", issue.Error())
	}

	var wrapped error = &core.InvalidSiteOriginError{Index: 2, Reason: "invalid"}
	var target *core.InvalidSiteOriginError
	if !errors.As(wrapped, &target) || target.Index != 2 {
		t.Fatalf("errors.As failed: %v", wrapped)
	}
}
