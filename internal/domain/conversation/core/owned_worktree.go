package core

import (
	"encoding/json"
	"strings"
	"time"
)

// Owned worktree state helpers mirror packages/types/src/ownedWorktree.ts and
// the inbox-agent normalization in packages/database/src/utils/inboxAgent.ts.
const (
	// OwnedWorktreeHoldStatusRunning and OwnedWorktreeHoldStatusWaitingForHuman
	// are the topic statuses under which an owned worktree is never cleaned.
	OwnedWorktreeHoldStatusRunning         = "running"
	OwnedWorktreeHoldStatusWaitingForHuman = "waitingForHuman"

	// RetiredTopicStatusCompleted and RetiredTopicStatusArchived are the
	// statuses the UI calls archived.
	RetiredTopicStatusCompleted = "completed"
	RetiredTopicStatusArchived  = "archived"

	// SubmoduleCommitsReason is the cleanup reason for a kept dirty worktree
	// whose submodules hold unpushed commits.
	SubmoduleCommitsReason = "submoduleCommits"

	// StaleOwnedWorktreeClaim is how long a running cleanup claim may stay
	// before another executor treats it as abandoned.
	StaleOwnedWorktreeClaim = 10 * time.Minute

	// InboxSessionID is the inbox agent/session slug.
	InboxSessionID = "inbox"
	// DefaultInboxAvatar is the branding fallback avatar for the inbox agent.
	DefaultInboxAvatar = "/avatars/lobe-ai.png"
	// DefaultInboxTitle is the branding fallback title for the inbox agent.
	DefaultInboxTitle = "Lobe AI"
)

// OwnedWorktree mirrors OwnedWorktree in packages/types/src/ownedWorktree.ts.
type OwnedWorktree struct {
	Branch     *string               `json:"branch,omitempty"`
	Cleanup    *OwnedWorktreeCleanup `json:"cleanup,omitempty"`
	CreatedAt  string                `json:"createdAt"`
	DeviceID   *string               `json:"deviceId,omitempty"`
	OwnerNonce *string               `json:"ownerNonce,omitempty"`
	OwnerToken *string               `json:"ownerToken,omitempty"`
	Path       string                `json:"path"`
	SourcePath string                `json:"sourcePath"`
}

// OwnedWorktreeCleanup mirrors OwnedWorktreeCleanup in
// packages/types/src/ownedWorktree.ts.
type OwnedWorktreeCleanup struct {
	At         string  `json:"at"`
	DirtyFiles *int    `json:"dirtyFiles,omitempty"`
	Reason     *string `json:"reason,omitempty"`
	State      string  `json:"state"`
	Trigger    *string `json:"trigger,omitempty"`
}

type workingDirectoryConfig struct {
	Path        string         `json:"path"`
	SessionPath string         `json:"sessionPath"`
	Git         *workingDirGit `json:"git"`
}

type workingDirGit struct {
	ActiveWorktree string `json:"activeWorktree"`
	AutoCreated    bool   `json:"autoCreated"`
	AutoCreatedAt  string `json:"autoCreatedAt"`
	Branch         string `json:"branch"`
	OwnerNonce     string `json:"ownerNonce"`
	OwnerToken     string `json:"ownerToken"`
}

type ownedWorktreeMetadata struct {
	BoundDeviceID          string                  `json:"boundDeviceId"`
	OwnedWorktrees         []OwnedWorktree         `json:"ownedWorktrees"`
	WorkingDirectoryConfig *workingDirectoryConfig `json:"workingDirectoryConfig"`
}

func decodeOwnedWorktreeMetadata(metadata map[string]any) ownedWorktreeMetadata {
	if metadata == nil {
		return ownedWorktreeMetadata{}
	}
	var out ownedWorktreeMetadata
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return ownedWorktreeMetadata{}
	}
	_ = json.Unmarshal(encoded, &out)
	return out
}

// EncodeOwnedWorktrees converts typed records into JSON-compatible values so
// they can be stored inside the topics.metadata JSONB object.
func EncodeOwnedWorktrees(worktrees []OwnedWorktree) any {
	if worktrees == nil {
		worktrees = []OwnedWorktree{}
	}
	encoded, err := json.Marshal(worktrees)
	if err != nil {
		return []any{}
	}
	var out any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return []any{}
	}
	return out
}

// DecodeOwnedWorktrees reads metadata.ownedWorktrees from a decoded JSONB
// object, ignoring missing or malformed values.
func DecodeOwnedWorktrees(metadata map[string]any) []OwnedWorktree {
	if metadata == nil {
		return nil
	}
	return decodeOwnedWorktreeMetadata(metadata).OwnedWorktrees
}

// WithOwnedWorktrees returns a shallow copy of metadata with ownedWorktrees
// replaced by the JSON-compatible projection of worktrees.
func WithOwnedWorktrees(metadata map[string]any, worktrees []OwnedWorktree) map[string]any {
	out := make(map[string]any, len(metadata)+1)
	for key, value := range metadata {
		out[key] = value
	}
	out["ownedWorktrees"] = EncodeOwnedWorktrees(worktrees)
	return out
}

// SameWorktreePath compares two paths ignoring trailing separators.
func SameWorktreePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.TrimRight(a, "/\\") == strings.TrimRight(b, "/\\")
}

// IsRetiredTopicStatus reports whether status is completed or archived.
func IsRetiredTopicStatus(status string) bool {
	return status == RetiredTopicStatusCompleted || status == RetiredTopicStatusArchived
}

// IsOwnedWorktreeHoldStatus reports whether status is running or waiting for
// human input, both of which hold owned worktrees against cleanup.
func IsOwnedWorktreeHoldStatus(status string) bool {
	return status == OwnedWorktreeHoldStatusRunning || status == OwnedWorktreeHoldStatusWaitingForHuman
}

// ClaimAutoCreatedWorktree records the auto-created worktree declared by
// metadata.workingDirectoryConfig.git.autoCreated into metadata.ownedWorktrees.
// It is idempotent and returns metadata unchanged when there is nothing to add.
func ClaimAutoCreatedWorktree(metadata map[string]any, now string) map[string]any {
	parsed := decodeOwnedWorktreeMetadata(metadata)
	config := parsed.WorkingDirectoryConfig
	if config == nil || config.Git == nil || !config.Git.AutoCreated || config.Git.ActiveWorktree == "" {
		return metadata
	}
	path := config.Git.ActiveWorktree
	owned := append([]OwnedWorktree(nil), parsed.OwnedWorktrees...)
	for index := range owned {
		if !SameWorktreePath(owned[index].Path, path) {
			continue
		}
		if owned[index].DeviceID != nil || parsed.BoundDeviceID == "" {
			return metadata
		}
		deviceID := parsed.BoundDeviceID
		owned[index].DeviceID = &deviceID
		return WithOwnedWorktrees(metadata, owned)
	}

	entry := OwnedWorktree{
		CreatedAt:  firstNonEmpty(config.Git.AutoCreatedAt, now),
		Path:       path,
		SourcePath: config.Path,
	}
	if config.Git.Branch != "" {
		branch := config.Git.Branch
		entry.Branch = &branch
	}
	if parsed.BoundDeviceID != "" {
		deviceID := parsed.BoundDeviceID
		entry.DeviceID = &deviceID
	}
	if config.Git.OwnerToken != "" {
		token := config.Git.OwnerToken
		entry.OwnerToken = &token
	}
	if config.Git.OwnerNonce != "" {
		nonce := config.Git.OwnerNonce
		entry.OwnerNonce = &nonce
	}
	owned = append(owned, entry)
	return WithOwnedWorktrees(metadata, owned)
}

// ResolveOwnedWorktrees returns every worktree the topic owns, including
// records backfilled from legacy markers (autoCreated worktree or CLI
// sessionPath).
func ResolveOwnedWorktrees(metadata map[string]any, now string) []OwnedWorktree {
	if metadata == nil {
		return []OwnedWorktree{}
	}
	claimed := ClaimAutoCreatedWorktree(metadata, now)
	parsed := decodeOwnedWorktreeMetadata(claimed)
	owned := append([]OwnedWorktree(nil), parsed.OwnedWorktrees...)
	config := parsed.WorkingDirectoryConfig
	if config != nil && config.SessionPath != "" && !SameWorktreePath(config.SessionPath, config.Path) {
		exists := false
		for _, entry := range owned {
			if SameWorktreePath(entry.Path, config.SessionPath) {
				exists = true
				break
			}
		}
		if !exists {
			entry := OwnedWorktree{
				CreatedAt:  now,
				Path:       config.SessionPath,
				SourcePath: config.Path,
			}
			if config.Git != nil {
				if config.Git.AutoCreatedAt != "" {
					entry.CreatedAt = config.Git.AutoCreatedAt
				}
				if SameWorktreePath(config.Git.ActiveWorktree, config.SessionPath) && config.Git.Branch != "" {
					branch := config.Git.Branch
					entry.Branch = &branch
				}
			}
			if parsed.BoundDeviceID != "" {
				deviceID := parsed.BoundDeviceID
				entry.DeviceID = &deviceID
			}
			owned = append(owned, entry)
		}
	}
	return owned
}

// GetTopicWorktreePaths returns the paths a topic runs in: the current
// worktree and the CLI start folder.
func GetTopicWorktreePaths(metadata map[string]any) []string {
	parsed := decodeOwnedWorktreeMetadata(metadata)
	if parsed.WorkingDirectoryConfig == nil {
		return nil
	}
	var paths []string
	if parsed.WorkingDirectoryConfig.Git != nil && parsed.WorkingDirectoryConfig.Git.ActiveWorktree != "" {
		paths = append(paths, parsed.WorkingDirectoryConfig.Git.ActiveWorktree)
	}
	if parsed.WorkingDirectoryConfig.SessionPath != "" {
		paths = append(paths, parsed.WorkingDirectoryConfig.SessionPath)
	}
	return paths
}

// NormalizeInboxAgentTitle applies the inbox fallback title for a blank title.
func NormalizeInboxAgentTitle(title *string, slug string) *string {
	if slug == InboxSessionID && (title == nil || strings.TrimSpace(*title) == "") {
		fallback := DefaultInboxTitle
		return &fallback
	}
	return title
}

// NormalizeInboxAgentAvatar applies the inbox fallback avatar for a blank avatar.
func NormalizeInboxAgentAvatar(avatar *string, slug string) *string {
	if slug == InboxSessionID && (avatar == nil || strings.TrimSpace(*avatar) == "") {
		fallback := DefaultInboxAvatar
		return &fallback
	}
	return avatar
}

func firstNonEmpty(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}
