// Package kernel holds cross-domain primitives for the native backend. It is
// pure Go with zero I/O so every bounded context (and tests) can depend on it.
package kernel

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
)

// NanoIDAlphabet is the 62-character alphabet used by LobeHub IDs
// (matches packages/database/src/utils/idGenerator.ts: 0-9a-zA-Z).
const NanoIDAlphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// DefaultNanoIDSize matches the default `size` in idGenerator() (12).
const DefaultNanoIDSize = 12

// Namespace identifies an ID namespace in the database ID prefix table.
type Namespace string

// Namespace constants mirror the `prefixes` object in
// packages/database/src/utils/idGenerator.ts. Do not invent new prefixes here;
// update the table only when the TypeScript generator does.
const (
	NamespaceConnectorLinks    Namespace = "connectorLinks"
	NamespaceAgentCronJobs     Namespace = "agentCronJobs"
	NamespaceAgentSkills       Namespace = "agentSkills"
	NamespaceAgentHistoryJobs  Namespace = "agentHistoryJobs"
	NamespaceBriefs            Namespace = "briefs"
	NamespaceTaskComments      Namespace = "taskComments"
	NamespaceTasks             Namespace = "tasks"
	NamespaceAgents            Namespace = "agents"
	NamespaceArtboardGroups    Namespace = "artboardGroups"
	NamespaceArtboardPages     Namespace = "artboardPages"
	NamespaceArtboards         Namespace = "artboards"
	NamespaceBudget            Namespace = "budget"
	NamespaceChannelThreads    Namespace = "channelThreads"
	NamespaceChannels          Namespace = "channels"
	NamespaceChatGroups        Namespace = "chatGroups"
	NamespaceCustomEmojis      Namespace = "customEmojis"
	NamespaceDocuments         Namespace = "documents"
	NamespaceEmojiPacks        Namespace = "emojiPacks"
	NamespaceEvalBenchmarks    Namespace = "evalBenchmarks"
	NamespaceEvalDatasets      Namespace = "evalDatasets"
	NamespaceEvalExperiments   Namespace = "evalExperiments"
	NamespaceEvalRuns          Namespace = "evalRuns"
	NamespaceEvalTestCases     Namespace = "evalTestCases"
	NamespaceExpertiseDomains  Namespace = "expertiseDomains"
	NamespaceFiles             Namespace = "files"
	NamespaceCollections       Namespace = "collections"
	NamespaceGenerationBatches Namespace = "generationBatches"
	NamespaceGenerationTopics  Namespace = "generationTopics"
	NamespaceGenerations       Namespace = "generations"
	NamespaceGoals             Namespace = "goals"
	NamespaceKnowledgeBases    Namespace = "knowledgeBases"
	NamespaceLiveSurfaceRuns   Namespace = "liveSurfaceRuns"
	NamespaceLiveSurfaces      Namespace = "liveSurfaces"
	NamespaceMemory            Namespace = "memory"
	NamespaceMessageGroups     Namespace = "messageGroups"
	NamespaceMessages          Namespace = "messages"
	NamespaceMetrics           Namespace = "metrics"
	NamespacePlugins           Namespace = "plugins"
	NamespaceProjects          Namespace = "projects"
	NamespaceProjectSites      Namespace = "projectSites"
	NamespaceScmChangeRequests Namespace = "scmChangeRequests"
	NamespaceSessionGroups     Namespace = "sessionGroups"
	NamespaceSessions          Namespace = "sessions"
	NamespaceThreads           Namespace = "threads"
	NamespaceTopicComments     Namespace = "topicComments"
	NamespaceTopics            Namespace = "topics"
	NamespaceUser              Namespace = "user"
	NamespaceWorkspaceAudits   Namespace = "workspaceAuditLogs"
	NamespaceWorkspaceInvites  Namespace = "workspaceInvitations"
	NamespaceWorkspaces        Namespace = "workspaces"
	NamespaceWorks             Namespace = "works"
)

// namespacePrefixes is the authoritative copy of the TypeScript `prefixes`
// table in packages/database/src/utils/idGenerator.ts.
var namespacePrefixes = map[Namespace]string{
	NamespaceConnectorLinks:    "lnk",
	NamespaceAgentCronJobs:     "cron",
	NamespaceAgentSkills:       "skl",
	NamespaceAgentHistoryJobs:  "ahj",
	NamespaceBriefs:            "brf",
	NamespaceTaskComments:      "cmt",
	NamespaceTasks:             "task",
	NamespaceAgents:            "agt",
	NamespaceArtboardGroups:    "abg",
	NamespaceArtboardPages:     "abp",
	NamespaceArtboards:         "art",
	NamespaceBudget:            "bgt",
	NamespaceChannelThreads:    "cht",
	NamespaceChannels:          "chn",
	NamespaceChatGroups:        "cg",
	NamespaceCustomEmojis:      "emj",
	NamespaceDocuments:         "docs",
	NamespaceEmojiPacks:        "epk",
	NamespaceEvalBenchmarks:    "evb",
	NamespaceEvalDatasets:      "ds",
	NamespaceEvalExperiments:   "exp",
	NamespaceEvalRuns:          "run",
	NamespaceEvalTestCases:     "case",
	NamespaceExpertiseDomains:  "epd",
	NamespaceFiles:             "file",
	NamespaceCollections:       "col",
	NamespaceGenerationBatches: "gb",
	NamespaceGenerationTopics:  "gt",
	NamespaceGenerations:       "gen",
	NamespaceGoals:             "goal",
	NamespaceKnowledgeBases:    "kb",
	NamespaceLiveSurfaceRuns:   "lsr",
	NamespaceLiveSurfaces:      "ls",
	NamespaceMemory:            "mem",
	NamespaceMessageGroups:     "mg",
	NamespaceMessages:          "msg",
	NamespaceMetrics:           "mtr",
	NamespacePlugins:           "plg",
	NamespaceProjects:          "prj",
	NamespaceProjectSites:      "psite",
	NamespaceScmChangeRequests: "scr",
	NamespaceSessionGroups:     "sg",
	NamespaceSessions:          "ssn",
	NamespaceThreads:           "thd",
	NamespaceTopicComments:     "tcm",
	NamespaceTopics:            "tpc",
	NamespaceUser:              "user",
	NamespaceWorkspaceAudits:   "wal",
	NamespaceWorkspaceInvites:  "wsi",
	NamespaceWorkspaces:        "ws",
	NamespaceWorks:             "wk",
}

var knownPrefixes = func() map[string]Namespace {
	m := make(map[string]Namespace, len(namespacePrefixes))
	for ns, prefix := range namespacePrefixes {
		m[prefix] = ns
	}
	return m
}()

// PrefixForNamespace returns the ID prefix for a namespace.
func PrefixForNamespace(ns Namespace) (string, bool) {
	prefix, ok := namespacePrefixes[ns]
	return prefix, ok
}

// NamespaceForPrefix resolves an ID prefix back to its namespace.
func NamespaceForPrefix(prefix string) (Namespace, bool) {
	ns, ok := knownPrefixes[prefix]
	return ns, ok
}

// IsKnownPrefix reports whether prefix is one of the prefixes from the
// TypeScript idGenerator table.
func IsKnownPrefix(prefix string) bool {
	_, ok := knownPrefixes[prefix]
	return ok
}

// PrefixedID is an ID of the form `<prefix>_<nanoid>`.
type PrefixedID string

// String returns the raw ID.
func (id PrefixedID) String() string { return string(id) }

// Split returns the prefix and the random body of the ID. It returns ok=false
// when the ID is not a well-formed known-prefixed ID.
func (id PrefixedID) Split() (prefix, body string, ok bool) {
	return ParsePrefixedID(string(id))
}

// Prefix returns the prefix portion of the ID, or "" if malformed.
func (id PrefixedID) Prefix() string {
	prefix, _, _ := id.Split()
	return prefix
}

// Valid reports whether the ID is well-formed.
func (id PrefixedID) Valid() bool {
	_, _, ok := id.Split()
	return ok
}

// ParsePrefixedID splits `<prefix>_<body>` and validates that the prefix is in
// the known table and that the body is a non-empty string over the 62-char
// NanoID alphabet.
func ParsePrefixedID(id string) (prefix, body string, ok bool) {
	prefix, body, found := strings.Cut(id, "_")
	if !found || prefix == "" || body == "" {
		return "", "", false
	}
	if !IsKnownPrefix(prefix) {
		return "", "", false
	}
	if !isAlphabetString(body) {
		return "", "", false
	}
	return prefix, body, true
}

// NewPrefixedID generates an ID for namespace with the default size.
func NewPrefixedID(ns Namespace) (PrefixedID, error) {
	return NewPrefixedIDSize(ns, DefaultNanoIDSize)
}

// NewPrefixedIDSize generates an ID for namespace with a custom body size.
func NewPrefixedIDSize(ns Namespace, size int) (PrefixedID, error) {
	prefix, ok := namespacePrefixes[ns]
	if !ok {
		return "", fmt.Errorf("kernel: unknown id namespace %q", ns)
	}
	if size <= 0 {
		return "", fmt.Errorf("kernel: id size must be positive, got %d", size)
	}
	body, err := NewNanoID(size)
	if err != nil {
		return "", err
	}
	return PrefixedID(prefix + "_" + body), nil
}

// NewPrefixedIDFromPrefix generates an ID from a known prefix rather than a
// namespace name.
func NewPrefixedIDFromPrefix(prefix string, size int) (PrefixedID, error) {
	if !IsKnownPrefix(prefix) {
		return "", fmt.Errorf("kernel: unknown id prefix %q", prefix)
	}
	if size <= 0 {
		return "", fmt.Errorf("kernel: id size must be positive, got %d", size)
	}
	body, err := NewNanoID(size)
	if err != nil {
		return "", err
	}
	return PrefixedID(prefix + "_" + body), nil
}

// NewNanoID generates a random ID over NanoIDAlphabet using crypto/rand.
func NewNanoID(size int) (string, error) {
	if size <= 0 {
		return "", fmt.Errorf("kernel: id size must be positive, got %d", size)
	}
	return NewNanoIDFromReader(size, rand.Reader)
}

// NewNanoIDFromReader is NewNanoID with an injectable entropy source. It uses
// rejection sampling to keep the distribution uniform over the 62 chars.
func NewNanoIDFromReader(size int, r io.Reader) (string, error) {
	if size <= 0 {
		return "", fmt.Errorf("kernel: id size must be positive, got %d", size)
	}
	if r == nil {
		return "", errors.New("kernel: nil randomness reader")
	}
	const (
		alphabetLen = len(NanoIDAlphabet)
		// Largest multiple of alphabetLen below 256 (4 * 62 = 248); bytes
		// >= limit are rejected so every symbol is equally likely.
		limit = 256 - (256 % alphabetLen)
	)
	out := make([]byte, 0, size)
	buf := make([]byte, 256)
	for len(out) < size {
		n, err := r.Read(buf)
		for _, b := range buf[:n] {
			if int(b) >= limit {
				continue
			}
			out = append(out, NanoIDAlphabet[int(b)%alphabetLen])
			if len(out) == size {
				break
			}
		}
		if len(out) == size {
			break
		}
		if err != nil {
			return "", fmt.Errorf("kernel: read randomness: %w", err)
		}
	}
	return string(out), nil
}

func isAlphabetString(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isAlphabetByte(s[i]) {
			return false
		}
	}
	return true
}

func isAlphabetByte(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
