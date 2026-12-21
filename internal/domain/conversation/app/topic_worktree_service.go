package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/core"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

const worktreeReceiptDomain = "lobehub:owned-worktree:v1"

// WorktreeReceipt mirrors WorktreeReceipt in the baseline receipt signer.
type WorktreeReceipt struct {
	Nonce string
	Token string
}

// LocalWorktreeCleanup is one cleanup claimed for a desktop to execute.
type LocalWorktreeCleanup struct {
	Discard bool
	Entry   core.OwnedWorktree
	TopicID string
}

// TopicWorktreeServiceOptions configures a TopicWorktreeService.
type TopicWorktreeServiceOptions struct {
	UserID      string
	WorkspaceID *string
	Now         func() time.Time
	// ReceiptSecret overrides KEY_VAULTS_SECRET when ReceiptSecretSet is true.
	ReceiptSecret    string
	ReceiptSecretSet bool
}

// TopicWorktreeService mirrors WorktreeCleanupService for the metadata-centric
// owned-worktree flows exposed as Topic RPCs. Device gateway dispatch is not
// part of this layer: cleanups that need a device are recorded as pending
// (unreachable), matching an unreachable device; see README gaps.
type TopicWorktreeService struct {
	repo        TopicWorktreeRepository
	userID      string
	workspaceID string
	now         func() time.Time
	secret      string
}

// NewTopicWorktreeService builds a service over the injected repository.
func NewTopicWorktreeService(
	repo TopicWorktreeRepository,
	opts TopicWorktreeServiceOptions,
) *TopicWorktreeService {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	secret := strings.TrimSpace(opts.ReceiptSecret)
	if !opts.ReceiptSecretSet {
		secret = strings.TrimSpace(os.Getenv("KEY_VAULTS_SECRET"))
	}
	workspaceID := ""
	if opts.WorkspaceID != nil {
		workspaceID = strings.TrimSpace(*opts.WorkspaceID)
	}
	return &TopicWorktreeService{
		repo:        repo,
		userID:      opts.UserID,
		workspaceID: workspaceID,
		now:         now,
		secret:      secret,
	}
}

func (s *TopicWorktreeService) repository() (TopicWorktreeRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

func (s *TopicWorktreeService) nowISO() string {
	return s.now().UTC().Format("2006-01-02T15:04:05.000Z")
}

func (s *TopicWorktreeService) stamp(cleanup core.OwnedWorktreeCleanup) *core.OwnedWorktreeCleanup {
	cleanup.At = s.nowISO()
	return &cleanup
}

func (s *TopicWorktreeService) isStaleClaim(cleanup *core.OwnedWorktreeCleanup) bool {
	if cleanup == nil || cleanup.State != "running" {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, cleanup.At)
	if err != nil {
		return false
	}
	return s.now().Sub(at) > core.StaleOwnedWorktreeClaim
}

func (s *TopicWorktreeService) canAutoStart(cleanup *core.OwnedWorktreeCleanup) bool {
	return cleanup == nil || cleanup.State == "pending" || s.isStaleClaim(cleanup)
}

// IssueReceipt mirrors issueWorktreeReceipt: returns nil without a signing
// secret.
func (s *TopicWorktreeService) IssueReceipt() *WorktreeReceipt {
	if s == nil || s.secret == "" {
		return nil
	}
	nonce, err := newUUIDv4()
	if err != nil {
		return nil
	}
	return &WorktreeReceipt{Nonce: nonce, Token: s.sign(s.userID, nonce)}
}

func (s *TopicWorktreeService) sign(userID, nonce string) string {
	mac := hmac.New(sha256.New, []byte(s.secret))
	_, _ = mac.Write([]byte(worktreeReceiptDomain + ":" + userID + ":" + nonce))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *TopicWorktreeService) attestedOwnerToken(
	topicUserID string,
	entry core.OwnedWorktree,
) *string {
	if s == nil || s.secret == "" || entry.OwnerNonce == nil || entry.OwnerToken == nil {
		return nil
	}
	expected := s.sign(topicUserID, *entry.OwnerNonce)
	actual := *entry.OwnerToken
	if subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) != 1 {
		return nil
	}
	return &actual
}

func (s *TopicWorktreeService) attestedForEntry(
	topicUserID string,
	entry core.OwnedWorktree,
) core.OwnedWorktree {
	token := s.attestedOwnerToken(topicUserID, entry)
	entry.OwnerNonce = nil
	entry.OwnerToken = token
	return entry
}

func ownedWorktreeRowRetired(row store.OwnedWorktreeTopicRow) bool {
	return (row.IsDeleted != nil && *row.IsDeleted) ||
		(row.Status != nil && core.IsRetiredTopicStatus(*row.Status))
}

func ownedWorktreeRowHeld(row store.OwnedWorktreeTopicRow, previousStatus string) bool {
	if row.Status != nil && core.IsOwnedWorktreeHoldStatus(*row.Status) {
		return true
	}
	if previousStatus != "" && core.IsOwnedWorktreeHoldStatus(previousStatus) {
		return true
	}
	if running, ok := row.Metadata["runningOperation"]; ok && running != nil {
		return true
	}
	return false
}

func (s *TopicWorktreeService) inUseElsewhere(
	ctx context.Context,
	topicID, path string,
) (bool, error) {
	count, err := s.repo.CountLiveTopicsUsingWorktree(ctx, []string{topicID}, path)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *TopicWorktreeService) inUse(
	ctx context.Context,
	topicID, path string,
) (bool, error) {
	rows, err := s.repo.FindOwnedWorktreeTopics(ctx, []string{topicID})
	if err != nil {
		return false, err
	}
	if len(rows) > 0 && ownedWorktreeRowHeld(rows[0], "") {
		return true, nil
	}
	return s.inUseElsewhere(ctx, topicID, path)
}

func (s *TopicWorktreeService) claim(
	ctx context.Context,
	topicID, path, trigger string,
	allowed func(core.OwnedWorktree, store.OwnedWorktreeTopicRow) bool,
) (*core.OwnedWorktree, error) {
	triggerCopy := trigger
	return s.repo.UpdateOwnedWorktree(
		ctx, topicID, path,
		func(entry core.OwnedWorktree, row store.OwnedWorktreeTopicRow) *core.OwnedWorktree {
			if !allowed(entry, row) {
				return nil
			}
			entry.Cleanup = s.stamp(core.OwnedWorktreeCleanup{
				State:   "running",
				Trigger: &triggerCopy,
			})
			return &entry
		},
	)
}

func (s *TopicWorktreeService) clearCleanup(
	ctx context.Context,
	topicID, path string,
) (*core.OwnedWorktree, error) {
	return s.repo.UpdateOwnedWorktree(
		ctx, topicID, path,
		func(entry core.OwnedWorktree, _ store.OwnedWorktreeTopicRow) *core.OwnedWorktree {
			if entry.Cleanup == nil {
				return nil
			}
			entry.Cleanup = nil
			return &entry
		},
	)
}

// RecordCleanupResult mirrors WorktreeCleanupService.recordCleanupResult.
func (s *TopicWorktreeService) RecordCleanupResult(
	ctx context.Context,
	topicID, path, trigger string,
	result store.WorktreeCleanupResultInput,
) (*core.OwnedWorktree, error) {
	if _, err := s.repository(); err != nil {
		return nil, err
	}
	triggerCopy := trigger
	return s.repo.UpdateOwnedWorktree(
		ctx, topicID, path,
		func(entry core.OwnedWorktree, _ store.OwnedWorktreeTopicRow) *core.OwnedWorktree {
			// The device reads the branch the worktree is on now: it wins over
			// the one recorded at creation, which a later rename leaves stale.
			if result.Branch != nil && *result.Branch != "" {
				branch := *result.Branch
				entry.Branch = &branch
			}
			switch result.Outcome {
			case "removed":
				entry.Cleanup = s.stamp(core.OwnedWorktreeCleanup{
					State:   "removed",
					Trigger: &triggerCopy,
				})
			case "dirty":
				cleanup := core.OwnedWorktreeCleanup{
					DirtyFiles: result.DirtyFiles,
					State:      "keptDirty",
					Trigger:    &triggerCopy,
				}
				if result.UnpushedSubmodules != nil && *result.UnpushedSubmodules > 0 {
					reason := core.SubmoduleCommitsReason
					cleanup.Reason = &reason
				}
				entry.Cleanup = s.stamp(cleanup)
			case "locked":
				// `git worktree lock` is the user's own "keep": leave it unmanaged.
				entry.Cleanup = nil
			case "unreachable":
				reason := "deviceOffline"
				if result.Outdated {
					reason = "deviceOutdated"
				}
				entry.Cleanup = s.stamp(core.OwnedWorktreeCleanup{
					Reason:  &reason,
					State:   "pending",
					Trigger: &triggerCopy,
				})
			default:
				entry.Cleanup = s.stamp(core.OwnedWorktreeCleanup{
					Reason:  result.Error,
					State:   "failed",
					Trigger: &triggerCopy,
				})
			}
			return &entry
		},
	)
}

func (s *TopicWorktreeService) execute(
	ctx context.Context,
	topicID string,
	entry core.OwnedWorktree,
	trigger string,
	_ string,
) (*core.OwnedWorktree, error) {
	// The native backend has no device gateway dispatch in this layer: whether
	// the worktree has a device or not, the cleanup stays pending until a
	// desktop claims and reports it.
	return s.RecordCleanupResult(ctx, topicID, entry.Path, trigger, store.WorktreeCleanupResultInput{
		Outcome: "unreachable",
	})
}

// Discard mirrors WorktreeCleanupService.discard: claims a kept worktree for
// discard; local returns the attested entry for the desktop to run, otherwise
// the cleanup is recorded pending (gateway dispatch unavailable).
func (s *TopicWorktreeService) Discard(
	ctx context.Context,
	topicID, path string,
	local bool,
) (*core.OwnedWorktree, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	inUse, err := s.inUse(ctx, topicID, path)
	if err != nil {
		return nil, err
	}
	if inUse {
		return nil, nil
	}
	rows, err := repo.FindOwnedWorktreeTopics(ctx, []string{topicID})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	row := rows[0]
	claimed, err := s.claim(ctx, topicID, path, "discarded",
		func(entry core.OwnedWorktree, _ store.OwnedWorktreeTopicRow) bool {
			if entry.Cleanup == nil {
				return false
			}
			switch entry.Cleanup.State {
			case "failed", "kept", "keptDirty":
				return true
			case "pending":
				return entry.Cleanup.Trigger != nil && *entry.Cleanup.Trigger == "discarded"
			case "running":
				return s.isStaleClaim(entry.Cleanup)
			default:
				return false
			}
		})
	if err != nil || claimed == nil {
		return claimed, err
	}
	if local {
		entry := s.attestedForEntry(row.UserID, *claimed)
		return &entry, nil
	}
	return s.execute(ctx, topicID, *claimed, "discarded", row.UserID)
}

// Keep mirrors WorktreeCleanupService.keep.
func (s *TopicWorktreeService) Keep(
	ctx context.Context,
	topicID, path string,
) (*core.OwnedWorktree, error) {
	if _, err := s.repository(); err != nil {
		return nil, err
	}
	return s.repo.UpdateOwnedWorktree(
		ctx, topicID, path,
		func(entry core.OwnedWorktree, _ store.OwnedWorktreeTopicRow) *core.OwnedWorktree {
			var trigger *string
			if entry.Cleanup != nil {
				trigger = entry.Cleanup.Trigger
			}
			entry.Cleanup = s.stamp(core.OwnedWorktreeCleanup{
				State:   "kept",
				Trigger: trigger,
			})
			return &entry
		},
	)
}

func (s *TopicWorktreeService) takePending(
	ctx context.Context,
	row store.OwnedWorktreeTopicRow,
	entry core.OwnedWorktree,
) (*core.OwnedWorktree, string, error) {
	if entry.Cleanup == nil {
		return nil, "", nil
	}
	if entry.Cleanup.State != "pending" && !s.isStaleClaim(entry.Cleanup) {
		return nil, "", nil
	}
	trigger := "archived"
	if row.IsDeleted != nil && *row.IsDeleted {
		trigger = "trashed"
	}
	if entry.Cleanup.Trigger != nil && *entry.Cleanup.Trigger != "" {
		trigger = *entry.Cleanup.Trigger
	}
	if trigger != "discarded" {
		inUseElsewhere, err := s.inUseElsewhere(ctx, row.ID, entry.Path)
		if err != nil {
			return nil, "", err
		}
		if !ownedWorktreeRowRetired(row) || inUseElsewhere {
			if _, clearErr := s.clearCleanup(ctx, row.ID, entry.Path); clearErr != nil {
				return nil, "", clearErr
			}
			return nil, "", nil
		}
	}
	if trigger == "discarded" {
		inUse, err := s.inUse(ctx, row.ID, entry.Path)
		if err != nil {
			return nil, "", err
		}
		if inUse {
			return nil, "", nil
		}
	}
	claimed, err := s.claim(ctx, row.ID, entry.Path, trigger,
		func(current core.OwnedWorktree, _ store.OwnedWorktreeTopicRow) bool {
			if current.Cleanup == nil {
				return false
			}
			return current.Cleanup.State == "pending" || s.isStaleClaim(current.Cleanup)
		})
	return claimed, trigger, err
}

// ClaimLocalCleanups mirrors WorktreeCleanupService.claimLocalCleanups.
func (s *TopicWorktreeService) ClaimLocalCleanups(
	ctx context.Context,
	deviceID *string,
	canClaim func(store.OwnedWorktreeTopicRow) bool,
) ([]LocalWorktreeCleanup, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	rows := make([]store.OwnedWorktreeTopicRow, 0)
	hasDevice := deviceID != nil && strings.TrimSpace(*deviceID) != ""
	if hasDevice {
		pending, err := repo.FindPendingOwnedWorktreeTopics(ctx, deviceID)
		if err != nil {
			return nil, err
		}
		rows = append(rows, pending...)
	}
	noDevice, err := repo.FindPendingOwnedWorktreeTopics(ctx, nil)
	if err != nil {
		return nil, err
	}
	rows = append(rows, noDevice...)

	seen := make(map[string]struct{})
	claimedOut := make([]LocalWorktreeCleanup, 0)
	nowISO := s.nowISO()
	for _, row := range rows {
		for _, entry := range core.ResolveOwnedWorktrees(row.Metadata, nowISO) {
			if entry.DeviceID != nil && *entry.DeviceID != "" {
				if !hasDevice || *entry.DeviceID != *deviceID {
					continue
				}
			}
			key := row.ID + ":" + entry.Path
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			if canClaim != nil && !canClaim(row) {
				continue
			}
			claimed, trigger, err := s.takePending(ctx, row, entry)
			if err != nil {
				return nil, err
			}
			if claimed == nil {
				continue
			}
			attested := s.attestedForEntry(row.UserID, *claimed)
			claimedOut = append(claimedOut, LocalWorktreeCleanup{
				Discard: trigger == "discarded",
				Entry:   attested,
				TopicID: row.ID,
			})
		}
	}
	return claimedOut, nil
}

// Restore mirrors WorktreeCleanupService.restore.
func (s *TopicWorktreeService) Restore(
	ctx context.Context,
	topicID, path string,
	local bool,
	result *store.WorktreeRestoreResult,
) (store.WorktreeRestoreResult, error) {
	repo, err := s.repository()
	if err != nil {
		return store.WorktreeRestoreResult{}, err
	}
	rows, err := repo.FindOwnedWorktreeTopics(ctx, []string{topicID})
	if err != nil {
		return store.WorktreeRestoreResult{}, err
	}
	if len(rows) == 0 {
		return refusedRestore("Unknown worktree"), nil
	}
	row := rows[0]
	nowISO := s.nowISO()
	entries := core.ResolveOwnedWorktrees(row.Metadata, nowISO)
	index := -1
	for i := range entries {
		if core.SameWorktreePath(entries[i].Path, path) {
			index = i
			break
		}
	}
	if index < 0 {
		return refusedRestore("Unknown worktree"), nil
	}
	entry := entries[index]

	if result == nil {
		state := ""
		if entry.Cleanup != nil {
			state = entry.Cleanup.State
		}
		if state == "running" && !s.isStaleClaim(entry.Cleanup) {
			return store.WorktreeRestoreResult{Outcome: "busy"}, nil
		}
		if state == "pending" || state == "running" {
			cancelled, err := s.repo.UpdateOwnedWorktree(
				ctx, topicID, path,
				func(current core.OwnedWorktree, _ store.OwnedWorktreeTopicRow) *core.OwnedWorktree {
					if current.Cleanup == nil || current.Cleanup.State != state {
						return nil
					}
					current.Cleanup = nil
					return &current
				},
			)
			if err != nil {
				return store.WorktreeRestoreResult{}, err
			}
			if cancelled == nil {
				return store.WorktreeRestoreResult{Outcome: "busy"}, nil
			}
			return store.WorktreeRestoreResult{Outcome: "restored"}, nil
		}
		if state == "keptDirty" {
			if _, err := s.clearCleanup(ctx, topicID, path); err != nil {
				return store.WorktreeRestoreResult{}, err
			}
			return store.WorktreeRestoreResult{Outcome: "restored"}, nil
		}
		if state != "removed" && state != "failed" {
			return store.WorktreeRestoreResult{Outcome: "restored"}, nil
		}
	}

	var answer *store.WorktreeRestoreResult
	if result != nil {
		copied := *result
		answer = &copied
	} else {
		switch {
		case entry.Branch == nil:
			state := ""
			if entry.Cleanup != nil {
				state = entry.Cleanup.State
			}
			if state == "failed" {
				answer = &store.WorktreeRestoreResult{Outcome: "restored"}
			} else {
				answer = &store.WorktreeRestoreResult{Outcome: "branchMissing"}
			}
		case local:
			branch := *entry.Branch
			return store.WorktreeRestoreResult{Branch: &branch, Outcome: "needsLocal"}, nil
		case entry.DeviceID == nil:
			message := "Restore it from the desktop app"
			return store.WorktreeRestoreResult{Outcome: "unreachable", Error: &message}, nil
		default:
			// No device gateway in this layer; report the device unreachable.
			message := "Device gateway unavailable"
			return store.WorktreeRestoreResult{Outcome: "unreachable", Error: &message}, nil
		}
	}

	if answer.Outcome == "restored" {
		if _, err := s.clearCleanup(ctx, topicID, path); err != nil {
			return store.WorktreeRestoreResult{}, err
		}
	}
	if answer.Outcome == "branchMissing" {
		if err := s.fallBackToSource(ctx, row, entry); err != nil {
			return store.WorktreeRestoreResult{}, err
		}
	}
	return *answer, nil
}

func refusedRestore(message string) store.WorktreeRestoreResult {
	return store.WorktreeRestoreResult{Outcome: "refused", Error: &message}
}

func (s *TopicWorktreeService) fallBackToSource(
	ctx context.Context,
	row store.OwnedWorktreeTopicRow,
	entry core.OwnedWorktree,
) error {
	config := map[string]any{"path": entry.SourcePath}
	if existing, ok := row.Metadata["workingDirectoryConfig"].(map[string]any); ok {
		if envID, ok := existing["environmentId"].(string); ok && envID != "" {
			config["environmentId"] = envID
		}
		if repoType, ok := existing["repoType"].(string); ok && repoType != "" {
			config["repoType"] = repoType
		}
	}
	if _, err := s.repo.UpdateMetadata(ctx, row.ID, map[string]any{
		"workingDirectory":       entry.SourcePath,
		"workingDirectoryConfig": config,
	}); err != nil {
		return err
	}
	reason := "branchMissing"
	_, err := s.repo.UpdateOwnedWorktree(
		ctx, row.ID, entry.Path,
		func(current core.OwnedWorktree, _ store.OwnedWorktreeTopicRow) *core.OwnedWorktree {
			var trigger *string
			if current.Cleanup != nil {
				trigger = current.Cleanup.Trigger
			}
			current.Cleanup = s.stamp(core.OwnedWorktreeCleanup{
				Reason:  &reason,
				State:   "removed",
				Trigger: trigger,
			})
			return &current
		},
	)
	return err
}

func newUUIDv4() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(raw[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		encoded[0:8], encoded[8:12], encoded[12:16], encoded[16:20], encoded[20:32]), nil
}
