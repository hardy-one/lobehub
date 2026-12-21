package core

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateRedirectURI(t *testing.T) {
	valid := []string{
		"https://app.example.com/callback",
		"http://localhost:3000/cb",
		"http://127.0.0.1/cb",
		"http://[::1]:8080/cb",
		"https://app.example.com/cb?x=1",
	}
	for _, uri := range valid {
		if issue := ValidateRedirectURI(uri); issue != nil {
			t.Fatalf("ValidateRedirectURI(%q) = %v, want nil", uri, issue)
		}
	}

	invalid := map[string]RedirectURIIssue{
		"https://*.example.com/cb":         RedirectURIIssueWildcard,
		"not a url":                        RedirectURIIssueMalformed,
		"/relative/cb":                     RedirectURIIssueMalformed,
		"http://example.com/cb":            RedirectURIIssueInsecure,
		"ftp://example.com/cb":             RedirectURIIssueInsecure,
		"https://example.com/cb#fragment":  RedirectURIIssueFragment,
		"https://user:pass@example.com/cb": RedirectURIIssueCredentials,
	}
	for uri, want := range invalid {
		issue := ValidateRedirectURI(uri)
		if issue == nil || issue.Issue != want {
			t.Fatalf("ValidateRedirectURI(%q) = %v, want %s", uri, issue, want)
		}
	}
}

func TestNormalizeAndValidateRedirectURIs(t *testing.T) {
	got, err := NormalizeAndValidateRedirectURIs([]string{
		" https://a.example/cb ",
		"",
		"https://a.example/cb",
		"http://localhost/cb",
	})
	if err != nil {
		t.Fatalf("NormalizeAndValidateRedirectURIs: %v", err)
	}
	if len(got) != 2 || got[0] != "https://a.example/cb" || got[1] != "http://localhost/cb" {
		t.Fatalf("normalized = %#v", got)
	}
	if _, err := NormalizeAndValidateRedirectURIs([]string{" ", ""}); !errors.Is(err, ErrOAuthAppRedirectURIRequired) {
		t.Fatalf("empty redirect uris err = %v", err)
	}
	tooMany := make([]string, OAuthMaxRedirectURIs+1)
	for i := range tooMany {
		tooMany[i] = "https://a.example/cb"
	}
	if _, err := NormalizeAndValidateRedirectURIs(tooMany); !errors.Is(err, ErrOAuthAppTooManyRedirectURIs) {
		t.Fatalf("too many redirect uris err = %v", err)
	}
	if _, err := NormalizeAndValidateRedirectURIs([]string{
		"https://a.example/" + strings.Repeat("a", OAuthMaxRedirectURILength),
	}); !errors.Is(err, ErrOAuthAppRedirectURITooLong) {
		t.Fatalf("too long redirect uri err = %v", err)
	}
}

func TestNormalizeAndValidateOAuthScopes(t *testing.T) {
	isAPI := func(scope string) bool { return scope == "agent:read" }
	got, err := NormalizeAndValidateOAuthScopes(
		[]string{" openid ", "profile", "openid", "", "agent:read"},
		true,
		isAPI,
	)
	if err != nil {
		t.Fatalf("NormalizeAndValidateOAuthScopes: %v", err)
	}
	if len(got) != 3 || got[0] != "openid" || got[1] != "profile" || got[2] != "agent:read" {
		t.Fatalf("normalized scopes = %#v", got)
	}
	if _, err := NormalizeAndValidateOAuthScopes([]string{"agent:read"}, false, isAPI); !errors.Is(err, ErrOAuthAppScopeAPIDisabled) {
		t.Fatalf("disabled api scope err = %v", err)
	}
	if _, err := NormalizeAndValidateOAuthScopes([]string{"*"}, true, isAPI); !errors.Is(err, ErrOAuthAppScopeNotAllowed) {
		t.Fatalf("wildcard scope err = %v", err)
	}
	if _, err := NormalizeAndValidateOAuthScopes([]string{" "}, true, isAPI); !errors.Is(err, ErrOAuthAppScopeRequired) {
		t.Fatalf("empty scope err = %v", err)
	}
	if _, err := NormalizeAndValidateOAuthScopes([]string{"unknown"}, true, isAPI); !errors.Is(err, ErrOAuthAppScopeNotAllowed) {
		t.Fatalf("unknown scope err = %v", err)
	}
	if _, err := NormalizeAndValidateOAuthScopes([]string{strings.Repeat("a", OAuthMaxScopeLength+1)}, true, isAPI); !errors.Is(err, ErrOAuthAppScopeTooLong) {
		t.Fatalf("too long scope err = %v", err)
	}
	tooMany := make([]string, OAuthMaxScopes+1)
	for i := range tooMany {
		tooMany[i] = "openid"
	}
	if _, err := NormalizeAndValidateOAuthScopes(tooMany, true, isAPI); !errors.Is(err, ErrOAuthAppTooManyScopes) {
		t.Fatalf("too many scopes err = %v", err)
	}
}

func TestValidateOAuthAppFields(t *testing.T) {
	if err := ValidateOAuthAppName(""); !errors.Is(err, ErrOAuthAppNameRequired) {
		t.Fatalf("empty name err = %v", err)
	}
	if err := ValidateOAuthAppName(strings.Repeat("n", OAuthMaxNameLength+1)); !errors.Is(err, ErrOAuthAppNameTooLong) {
		t.Fatalf("long name err = %v", err)
	}
	if err := ValidateOAuthAppDescription(nil); err != nil {
		t.Fatalf("nil description err = %v", err)
	}
	tooLong := strings.Repeat("d", OAuthMaxDescriptionLength+1)
	if err := ValidateOAuthAppDescription(&tooLong); !errors.Is(err, ErrOAuthAppDescriptionTooLong) {
		t.Fatalf("long description err = %v", err)
	}
	validLogo := "https://example.com/logo.png"
	if err := ValidateOAuthAppLogoURI(&validLogo); err != nil {
		t.Fatalf("valid logo err = %v", err)
	}
	badLogo := "data:image/png;base64,abc"
	if err := ValidateOAuthAppLogoURI(&badLogo); !errors.Is(err, ErrOAuthAppLogoURIInvalid) {
		t.Fatalf("bad logo err = %v", err)
	}
	if got, err := ValidateOAuthAppType(""); err != nil || got != OAuthAppTypeDevice {
		t.Fatalf("default type = %q, %v", got, err)
	}
	if _, err := ValidateOAuthAppType("spa"); !errors.Is(err, ErrOAuthAppTypeInvalid) {
		t.Fatalf("invalid type err = %v", err)
	}
}

func TestOAuthClientHelpers(t *testing.T) {
	if IsConfidentialOAuthClient(nil) {
		t.Fatal("nil auth method must be public")
	}
	none := "none"
	if IsConfidentialOAuthClient(&none) {
		t.Fatal("none auth method must be public")
	}
	secret := "client_secret_post"
	if !IsConfidentialOAuthClient(&secret) {
		t.Fatal("client_secret_post must be confidential")
	}
	if !IsMachineOAuthClient([]string{"client_credentials"}) {
		t.Fatal("client_credentials must be machine client")
	}
	if IsMachineOAuthClient(WebOAuthGrants()) {
		t.Fatal("web grants must not be machine client")
	}
}
