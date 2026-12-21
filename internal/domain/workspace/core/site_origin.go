package core

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

const (
	SiteOriginReasonInvalid            = "invalid"
	SiteOriginReasonInsecure           = "insecure"
	SiteOriginReasonPath               = "path"
	SiteOriginReasonSharedHostWildcard = "sharedHostWildcard"
)

var (
	siteOriginPattern      = regexp.MustCompile(`(?i)^([a-z][\d+.a-z-]*)://([^#/?]*)([#/?].*)?$`)
	siteAuthorityPattern   = regexp.MustCompile(`^(\[[^\]]+\]|[^:]+)(?::(\d+))?$`)
	siteDefaultPorts       = map[string]string{"http": "80", "https": "443"}
	siteLoopbackHosts      = map[string]bool{"localhost": true, "127.0.0.1": true, "[::1]": true, "::1": true}
	siteOriginMaxPortValue = 65535
)

// InvalidSiteOriginError reports the first invalid origin in input order. Its
// message mirrors the baseline router's invalidOrigin:<index>:<reason> shape.
type InvalidSiteOriginError struct {
	Index  int
	Reason string
}

// Error implements error.
func (e *InvalidSiteOriginError) Error() string {
	return fmt.Sprintf("invalidOrigin:%d:%s", e.Index, e.Reason)
}

func canonicalSiteHost(scheme, host string) (string, bool) {
	parsed, err := url.Parse(scheme + "://" + host)
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	hostname := parsed.Hostname()
	if hostname == "" {
		return "", false
	}
	hostname = strings.ToLower(hostname)
	if strings.Contains(hostname, ":") {
		return "[" + hostname + "]", true
	}
	ascii, err := idna.Lookup.ToASCII(hostname)
	if err != nil || ascii == "" {
		return "", false
	}
	return strings.ToLower(ascii), true
}

// NormalizeSiteOrigin normalizes one site origin exactly like
// packages/utils/src/siteOrigin.ts. It returns the normalized origin or a
// reason when invalid.
func NormalizeSiteOrigin(input string) (origin string, reason string, ok bool) {
	match := siteOriginPattern.FindStringSubmatch(strings.TrimSpace(input))
	if match == nil {
		return "", SiteOriginReasonInvalid, false
	}
	scheme := strings.ToLower(match[1])
	authority := match[2]
	rest := match[3]
	if scheme != "http" && scheme != "https" {
		return "", SiteOriginReasonInvalid, false
	}
	if authority == "" || strings.Contains(authority, "@") {
		return "", SiteOriginReasonInvalid, false
	}
	if rest != "" && rest != "/" {
		return "", SiteOriginReasonPath, false
	}

	parts := siteAuthorityPattern.FindStringSubmatch(authority)
	if parts == nil {
		return "", SiteOriginReasonInvalid, false
	}
	rawHost := strings.ToLower(parts[1])
	wildcard := strings.HasPrefix(rawHost, "*.")
	hostBody := rawHost
	if wildcard {
		hostBody = rawHost[2:]
	}
	if hostBody == "" || strings.Contains(hostBody, "*") {
		return "", SiteOriginReasonInvalid, false
	}

	hostname, hostOK := canonicalSiteHost(scheme, hostBody)
	if !hostOK {
		return "", SiteOriginReasonInvalid, false
	}
	if scheme == "http" && (wildcard || !siteLoopbackHosts[hostname]) {
		return "", SiteOriginReasonInsecure, false
	}
	if wildcard {
		suffix, _ := publicsuffix.PublicSuffix(hostname)
		if !strings.Contains(hostname, ".") || suffix == "" || suffix == hostname {
			return "", SiteOriginReasonSharedHostWildcard, false
		}
	}

	port := ""
	if parts[2] != "" {
		portNumber, err := strconv.Atoi(parts[2])
		if err != nil || portNumber > siteOriginMaxPortValue {
			return "", SiteOriginReasonInvalid, false
		}
		if strconv.Itoa(portNumber) != siteDefaultPorts[scheme] {
			port = ":" + strconv.Itoa(portNumber)
		}
	}
	prefix := ""
	if wildcard {
		prefix = "*."
	}
	return fmt.Sprintf("%s://%s%s%s", scheme, prefix, hostname, port), "", true
}

// NormalizeSiteOrigins trims, validates, normalizes and de-duplicates an
// ordered origin list. Empty input is invalid (schema CHECK
// project_sites_origins_not_empty).
func NormalizeSiteOrigins(inputs []string) ([]string, *InvalidSiteOriginError) {
	if len(inputs) == 0 {
		return nil, &InvalidSiteOriginError{Index: 0, Reason: SiteOriginReasonInvalid}
	}
	origins := make([]string, 0, len(inputs))
	seen := make(map[string]struct{}, len(inputs))
	for index, input := range inputs {
		origin, reason, ok := NormalizeSiteOrigin(input)
		if !ok {
			return nil, &InvalidSiteOriginError{Index: index, Reason: reason}
		}
		if _, exists := seen[origin]; exists {
			continue
		}
		seen[origin] = struct{}{}
		origins = append(origins, origin)
	}
	return origins, nil
}
