package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// ErrorKind classifies persistence failures without exposing SQL text or
// bound values.
type ErrorKind string

const (
	// ErrorKindInvalidInput marks NOT NULL, CHECK, type, length, and numeric
	// conversion violations plus caller-side validation failures.
	ErrorKindInvalidInput ErrorKind = "invalid input"
	// ErrorKindConflict marks unique and exclusion constraint violations.
	ErrorKindConflict ErrorKind = "conflict"
	// ErrorKindReference marks foreign-key violations and missing referenced
	// rows.
	ErrorKindReference ErrorKind = "missing reference"
	// ErrorKindNotFound marks scoped lookups that matched no row.
	ErrorKindNotFound ErrorKind = "not found"
	// ErrorKindDatabase marks any other database failure.
	ErrorKindDatabase ErrorKind = "database failure"
)

var (
	// ErrNilDB is returned when a store has no database handle.
	ErrNilDB = errors.New("integration/store: nil database")
	// ErrInvalidInput matches validation failures and invalid database input
	// errors (NOT NULL, CHECK, type, length, numeric conversion).
	ErrInvalidInput = errors.New("integration/store: invalid input")
	// ErrConflict matches any unique/exclusion constraint violation.
	ErrConflict = errors.New("integration/store: conflict")
	// ErrDeviceConflict matches devices_user_id_device_id_unique or
	// devices_workspace_id_device_id_unique.
	ErrDeviceConflict = errors.New("integration/store: device already exists in scope")
	// ErrConnectorConflict matches user_connectors_pkey.
	ErrConnectorConflict = errors.New("integration/store: connector id already exists")
	// ErrConnectorLinkNotFound marks a connector account lookup that matched
	// no OAuth account on the scoped connector row.
	ErrConnectorLinkNotFound = errors.New("integration/store: connector link not found")
	// ErrConnectorLinkNameTaken marks a link rename colliding with another
	// account's display name on the same connector.
	ErrConnectorLinkNameTaken = errors.New("integration/store: connector link name already exists")
	// ErrConnectorToolConflict matches user_connector_tools_connector_tool_unique
	// or user_connector_tools_pkey.
	ErrConnectorToolConflict = errors.New("integration/store: connector tool already exists")
	// ErrCipherUnavailable marks a store operation that must read or write
	// encrypted connector credentials without a configured keyvault cipher.
	ErrCipherUnavailable = errors.New("integration/store: secret cipher is unavailable")
	// ErrWebhookDedupeConflict matches inbound_webhooks_user_kind_dedupe_unique.
	ErrWebhookDedupeConflict = errors.New("integration/store: webhook dedupe key already exists")
	// ErrWebhookLimitUser marks the per-creator inbound webhook quota (50 per scope).
	ErrWebhookLimitUser = errors.New("integration/store: inbound webhook user subscription limit reached")
	// ErrWebhookLimitTopic marks the per-topic inbound webhook quota (10 per topic).
	ErrWebhookLimitTopic = errors.New("integration/store: inbound webhook topic subscription limit reached")
	// ErrWebhookLimitWorkspace marks the workspace per-active-member quota (50 each).
	ErrWebhookLimitWorkspace = errors.New("integration/store: inbound webhook workspace subscription limit reached")
	// ErrWebhookChannelUnavailable marks a webhook delivery target (channel or
	// thread) that is missing, outside scope, archived/deleted, or not usable
	// by the caller and the webhook's agent.
	ErrWebhookChannelUnavailable = errors.New("integration/store: webhook channel delivery target is unavailable")
	// ErrWebhookConfigConflict marks an inbound webhook config compare-and-set
	// that lost to a concurrent edit.
	ErrWebhookConfigConflict = errors.New("integration/store: inbound webhook config changed")
	// ErrBotProviderApplicationConflict matches
	// agent_bot_providers_platform_app_id_unique.
	ErrBotProviderApplicationConflict = errors.New("integration/store: bot provider application id already bound")
	// ErrSystemBotProviderConflict matches system_bot_providers_platform_unique.
	ErrSystemBotProviderConflict = errors.New("integration/store: system bot provider already exists for platform")
	// ErrInstallationConflict matches messenger_installations_platform_app_tenant_unique.
	ErrInstallationConflict = errors.New("integration/store: messenger installation already exists")
	// ErrInstallationOwnedByOther marks an installation upsert colliding with
	// a row installed by a different LobeHub user.
	ErrInstallationOwnedByOther = errors.New("integration/store: messenger installation belongs to another user")
	// ErrInstallationRevoked marks credential rotation against a revoked row.
	ErrInstallationRevoked = errors.New("integration/store: messenger installation is revoked")
	// ErrLinkIdentityConflict matches
	// messenger_account_links_platform_tenant_user_unique.
	ErrLinkIdentityConflict = errors.New("integration/store: messenger identity already linked to another user")
	// ErrLinkRelinkRequired matches
	// messenger_account_links_user_platform_tenant_unique with a different IM identity.
	ErrLinkRelinkRequired = errors.New("integration/store: existing messenger link must be unlinked before relinking")
	// ErrLinkApplicationConflict matches
	// messenger_account_links_platform_tenant_application_unique.
	ErrLinkApplicationConflict = errors.New("integration/store: messenger application id already claimed")
	// ErrInboxSourceConflict matches agent_inbox_messages_source_unique.
	ErrInboxSourceConflict = errors.New("integration/store: inbox source already delivered")
	// ErrAgentMailConflict matches agent_mails_account_provider_message_unique
	// or an existing provider message that falls outside the caller scope.
	ErrAgentMailConflict = errors.New("integration/store: agent mail provider message already recorded")
	// ErrPluginConflict matches user_installed_plugins_user_id_identifier_pk.
	ErrPluginConflict = errors.New("integration/store: installed plugin already exists")
	// ErrSkillIDConflict matches agent_skills_pkey.
	ErrSkillIDConflict = errors.New("integration/store: skill id already exists")
	// ErrSkillNameConflict matches agent_skills_user_id_name_unique,
	// agent_skills_workspace_id_name_unique or agent_skills_owner_agent_id_name_unique.
	ErrSkillNameConflict = errors.New("integration/store: skill name already exists in scope")
	// ErrSkillVersionConflict matches agent_skill_versions_skill_id_version_unique
	// or agent_skill_versions_pkey.
	ErrSkillVersionConflict = errors.New("integration/store: skill version already exists")
	// ErrSkillVersionStale marks a publish whose base version no longer matches
	// the skill's latest_version.
	ErrSkillVersionStale = errors.New("integration/store: skill version is stale")
	// ErrSkillBindingConflict matches agent_skill_bindings_agent_id_skill_id_unique
	// or agent_skill_bindings_pkey, or an out-of-scope existing binding.
	ErrSkillBindingConflict = errors.New("integration/store: skill binding already exists")
	// ErrReferenceViolation matches foreign-key violations and referenced rows
	// missing or outside the caller's scope.
	ErrReferenceViolation = errors.New("integration/store: missing reference")
	// ErrNotFound matches a scoped lookup or mutation that matched no row.
	ErrNotFound = errors.New("integration/store: not found")
	// ErrManagedDeviceConflict marks a registration colliding with a managed
	// cloud device row, which clients may never overwrite.
	ErrManagedDeviceConflict = errors.New("integration/store: managed cloud device cannot be overwritten")
	// ErrPrivateDeviceConflict marks a workspace enrollment colliding with
	// another member's private row for the same device id.
	ErrPrivateDeviceConflict = errors.New("integration/store: device is privately enrolled by another member")
	// ErrScopeMismatch is returned when a workspace-only operation runs
	// without a workspace scope.
	ErrScopeMismatch = errors.New("integration/store: workspace scope required")
	// ErrNotMember is returned when the actor holds no active workspace
	// membership for the workspace.
	ErrNotMember = errors.New("integration/store: not an active workspace member")
	// ErrDatabase matches unclassified database errors.
	ErrDatabase = errors.New("integration/store: database error")
)

// Error is the typed error returned by integration store operations. Error()
// includes the operation, classification, SQLSTATE and constraint name only —
// never SQL text, bound values, or raw driver messages.
type Error struct {
	Op         string
	Kind       ErrorKind
	SQLState   string
	Constraint string
	Sentinels  []error
	cause      error
}

// Error implements error.
func (e *Error) Error() string {
	switch {
	case e.Constraint != "":
		return fmt.Sprintf("integration/store: %s: %s (constraint %s)", e.Op, e.Kind, e.Constraint)
	case e.SQLState != "":
		return fmt.Sprintf("integration/store: %s: %s (SQLSTATE %s)", e.Op, e.Kind, e.SQLState)
	default:
		return fmt.Sprintf("integration/store: %s: %s", e.Op, e.Kind)
	}
}

// Is lets errors.Is match the classification and more specific sentinels.
func (e *Error) Is(target error) bool {
	for _, sentinel := range e.Sentinels {
		if errors.Is(sentinel, target) {
			return true
		}
	}
	return false
}

// Unwrap exposes the sentinels for errors.Is/errors.As.
func (e *Error) Unwrap() error {
	switch len(e.Sentinels) {
	case 0:
		return e.cause
	case 1:
		return e.Sentinels[0]
	default:
		return errors.Join(e.Sentinels...)
	}
}

// Cause returns the original driver error for diagnostics. Do not log it to
// untrusted surfaces.
func (e *Error) Cause() error {
	return e.cause
}

func mapDBError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("integration/store: %s: %w", op, err)
	}
	if ctx != nil && ctx.Err() != nil {
		return fmt.Errorf("integration/store: %s: %w", op, ctx.Err())
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		storeErr := &Error{
			Op:         op,
			SQLState:   pgErr.Code,
			Constraint: pgErr.ConstraintName,
			cause:      err,
		}
		switch pgErr.Code {
		case "23505", "23P01":
			storeErr.Kind = ErrorKindConflict
			storeErr.Sentinels = conflictSentinels(pgErr.ConstraintName)
		case "23503":
			storeErr.Kind = ErrorKindReference
			storeErr.Sentinels = []error{ErrReferenceViolation}
		case "23502", "23514", "22001", "22003", "22P02", "22007", "22008", "22012":
			storeErr.Kind = ErrorKindInvalidInput
			storeErr.Sentinels = []error{ErrInvalidInput}
		default:
			storeErr.Kind = ErrorKindDatabase
			storeErr.Sentinels = []error{ErrDatabase}
		}
		return storeErr
	}

	return &Error{
		Op:        op,
		Kind:      ErrorKindDatabase,
		Sentinels: []error{ErrDatabase},
		cause:     err,
	}
}

func conflictSentinels(constraint string) []error {
	sentinels := []error{ErrConflict}
	switch constraint {
	case "devices_user_id_device_id_unique", "devices_workspace_id_device_id_unique":
		sentinels = append(sentinels, ErrDeviceConflict)
	case "user_connectors_pkey":
		sentinels = append(sentinels, ErrConnectorConflict)
	case "user_connector_tools_connector_tool_unique", "user_connector_tools_pkey":
		sentinels = append(sentinels, ErrConnectorToolConflict)
	case "inbound_webhooks_user_kind_dedupe_unique":
		sentinels = append(sentinels, ErrWebhookDedupeConflict)
	case "agent_bot_providers_platform_app_id_unique":
		sentinels = append(sentinels, ErrBotProviderApplicationConflict)
	case "system_bot_providers_platform_unique":
		sentinels = append(sentinels, ErrSystemBotProviderConflict)
	case "messenger_installations_platform_app_tenant_unique":
		sentinels = append(sentinels, ErrInstallationConflict)
	case "messenger_account_links_platform_tenant_user_unique":
		sentinels = append(sentinels, ErrLinkIdentityConflict)
	case "messenger_account_links_user_platform_tenant_unique":
		sentinels = append(sentinels, ErrLinkRelinkRequired)
	case "messenger_account_links_platform_tenant_application_unique":
		sentinels = append(sentinels, ErrLinkApplicationConflict)
	case "agent_inbox_messages_source_unique":
		sentinels = append(sentinels, ErrInboxSourceConflict)
	case "agent_mails_account_provider_message_unique":
		sentinels = append(sentinels, ErrAgentMailConflict)
	case "user_installed_plugins_user_id_identifier_pk":
		sentinels = append(sentinels, ErrPluginConflict)
	case "agent_skills_pkey":
		sentinels = append(sentinels, ErrSkillIDConflict)
	case "agent_skills_user_id_name_unique", "agent_skills_workspace_id_name_unique",
		"agent_skills_owner_agent_id_name_unique":
		sentinels = append(sentinels, ErrSkillNameConflict)
	case "agent_skill_versions_skill_id_version_unique", "agent_skill_versions_pkey":
		sentinels = append(sentinels, ErrSkillVersionConflict)
	case "agent_skill_bindings_agent_id_skill_id_unique", "agent_skill_bindings_pkey":
		sentinels = append(sentinels, ErrSkillBindingConflict)
	}
	return sentinels
}

func invalidInputError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindInvalidInput,
		Sentinels: []error{ErrInvalidInput},
		cause:     fmt.Errorf("%s", detail),
	}
}

func notFoundError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindNotFound,
		Sentinels: []error{ErrNotFound},
		cause:     fmt.Errorf("%s", detail),
	}
}

func referenceError(op, detail string) error {
	return &Error{
		Op:        op,
		Kind:      ErrorKindReference,
		Sentinels: []error{ErrReferenceViolation},
		cause:     fmt.Errorf("%s", detail),
	}
}
