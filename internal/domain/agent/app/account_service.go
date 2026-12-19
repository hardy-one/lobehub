package app

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

const rotatedAtLayout = "2006-01-02T15:04:05.000Z"

// editableAccountPermission loads the owning agent and enforces the coarse
// edit rule for account writes (assertAgentUsableBy is already enforced by the
// account store's scope; this adds the edit right).
func (s *AgentService) editableAccountPermission(
	ctx context.Context,
	normalized Actor,
	access scopeAccess,
	account *store.AgentAccountRecord,
) error {
	ag, err := s.agentStore(normalized).GetByID(ctx, account.AgentID)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("agent not found")
	}
	if err != nil {
		return mapStoreError("get agent", err)
	}
	if !core.CanEditAgent(access.role, normalized.UserID, ag.UserID) {
		return forbidden("only the agent creator or a workspace owner/admin can manage this agent's accounts")
	}
	return nil
}

func validateCreateAccountInput(input store.CreateAgentAccountInput) error {
	if err := core.ValidateAgentID(input.AgentID); err != nil {
		return validationError(err)
	}
	if err := core.ValidateCreateAgentAccountKind(input.Kind); err != nil {
		return validationError(err)
	}
	if err := core.ValidateAgentAccountProvider(input.Provider); err != nil {
		return validationError(err)
	}
	if err := core.ValidateAgentAccountIdentifier(input.Identifier); err != nil {
		return validationError(err)
	}
	if err := core.ValidateAgentAccountDisplayName(input.DisplayName); err != nil {
		return validationError(err)
	}
	if input.Capabilities == nil {
		return badRequest("capabilities is required")
	}
	return nil
}

// CreateAgentAccount mounts an existing account handle under an editable agent
// visible to the caller. The account starts active (AgentAccountService.create).
func (s *AgentService) CreateAgentAccount(
	ctx context.Context,
	actor Actor,
	input store.CreateAgentAccountInput,
) (*store.AgentAccountRecord, error) {
	if err := validateCreateAccountInput(input); err != nil {
		return nil, err
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	agentRec, err := s.agentStore(normalized).GetByID(ctx, input.AgentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent", err)
	}
	if !core.CanEditAgent(access.role, normalized.UserID, agentRec.UserID) {
		return nil, forbidden("only the agent creator or a workspace owner/admin can manage this agent's accounts")
	}
	input.Status = core.DefaultAgentAccountStatus
	rec, err := s.accountStore(normalized).CreateAccount(ctx, input)
	if err != nil {
		return nil, mapStoreError("create agent account", err)
	}
	return rec, nil
}

// GetAgentAccount returns one visible agent account by uuid.
func (s *AgentService) GetAgentAccount(
	ctx context.Context,
	actor Actor,
	accountID string,
) (*store.AgentAccountRecord, error) {
	if err := core.ValidateAgentAccountID(accountID); err != nil {
		return nil, validationError(err)
	}
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	rec, err := s.accountStore(normalized).GetAccount(ctx, accountID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent account not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent account", err)
	}
	return rec, nil
}

func validateAccountListParams(
	params store.ListAgentAccountsParams,
) (store.ListAgentAccountsParams, error) {
	if params.Limit < 0 {
		return params, badRequest("limit must not be negative")
	}
	if params.Limit > MaxListLimit {
		return params, badRequest("limit must be at most 100")
	}
	if params.Limit == 0 {
		params.Limit = DefaultListLimit
	}
	if params.Offset < 0 {
		return params, badRequest("offset must not be negative")
	}
	if params.Kind != "" && !core.IsPersistedAgentAccountKind(params.Kind) {
		return params, badRequest("kind must be mail, wallet, service or phone")
	}
	return params, nil
}

// ListAgentAccounts returns one page of visible agent accounts plus the
// matching total.
func (s *AgentService) ListAgentAccounts(
	ctx context.Context,
	actor Actor,
	params store.ListAgentAccountsParams,
) ([]*store.AgentAccountRecord, int, error) {
	params, err := validateAccountListParams(params)
	if err != nil {
		return nil, 0, err
	}
	normalized, _, err := contextScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, 0, err
	}
	items, total, err := s.accountStore(normalized).ListAccounts(ctx, params)
	if err != nil {
		return nil, 0, mapStoreError("list agent accounts", err)
	}
	return items, total, nil
}

func validateAccountUpdate(update store.AgentAccountUpdate) error {
	if update.Empty() {
		return badRequest("at least one updatable field is required")
	}
	if update.DisplayName.Set {
		if err := core.ValidateAgentAccountDisplayName(update.DisplayName.Value); err != nil {
			return validationError(err)
		}
	}
	if update.Capabilities.Set && update.Capabilities.Value == nil {
		return badRequest("capabilities must be a JSON object")
	}
	if update.Metadata.Set && update.Metadata.Value == nil {
		return badRequest("metadata must be a JSON object")
	}
	if update.Settings.Set && update.Settings.Value == nil {
		return badRequest("settings must be a JSON object")
	}
	return nil
}

// UpdateAgentAccount patches non-secret account fields on one visible account
// whose owning agent the caller may edit.
func (s *AgentService) UpdateAgentAccount(
	ctx context.Context,
	actor Actor,
	accountID string,
	update store.AgentAccountUpdate,
) (*store.AgentAccountRecord, error) {
	if err := core.ValidateAgentAccountID(accountID); err != nil {
		return nil, validationError(err)
	}
	if err := validateAccountUpdate(update); err != nil {
		return nil, err
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	accountStore := s.accountStore(normalized)
	current, err := accountStore.GetAccount(ctx, accountID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent account not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent account", err)
	}
	if err := s.editableAccountPermission(ctx, normalized, access, current); err != nil {
		return nil, err
	}
	rec, err := accountStore.UpdateAccount(ctx, accountID, update)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent account not found")
	}
	if err != nil {
		return nil, mapStoreError("update agent account", err)
	}
	return rec, nil
}

// SetAgentAccountCredential encrypts credentials through the wired keyvault
// cipher, stamps credential_hint.rotatedAt and never returns the secret.
func (s *AgentService) SetAgentAccountCredential(
	ctx context.Context,
	actor Actor,
	accountID string,
	credentials map[string]string,
	hint map[string]string,
) (*store.AgentAccountRecord, error) {
	if err := core.ValidateAgentAccountID(accountID); err != nil {
		return nil, validationError(err)
	}
	if err := core.ValidateCredentialRecord(credentials); err != nil {
		return nil, validationError(err)
	}
	if err := core.ValidateCredentialHint(hint); err != nil {
		return nil, validationError(err)
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if s.cipher == nil {
		return nil, failedPrecondition("secure credential storage is unavailable")
	}
	accountStore := s.accountStore(normalized)
	current, err := accountStore.GetAccount(ctx, accountID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent account not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent account", err)
	}
	if err := s.editableAccountPermission(ctx, normalized, access, current); err != nil {
		return nil, err
	}
	plaintext, err := json.Marshal(credentials)
	if err != nil {
		return nil, badRequest("credentials must be a JSON object of strings")
	}
	ciphertext, err := s.cipher.Encrypt(string(plaintext))
	if err != nil {
		return nil, internalError("encrypt agent account credentials", err)
	}
	hintMap := make(map[string]any, len(hint)+1)
	for key, value := range hint {
		hintMap[key] = value
	}
	hintMap["rotatedAt"] = s.now().UTC().Format(rotatedAtLayout)
	rec, err := accountStore.SetCredential(ctx, accountID, ciphertext, hintMap)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent account not found")
	}
	if err != nil {
		return nil, mapStoreError("set agent account credentials", err)
	}
	return rec, nil
}

// RevokeAgentAccount marks one visible account revoked and purges credentials
// by default.
func (s *AgentService) RevokeAgentAccount(
	ctx context.Context,
	actor Actor,
	accountID string,
	purgeCredential bool,
) (*store.AgentAccountRecord, error) {
	if err := core.ValidateAgentAccountID(accountID); err != nil {
		return nil, validationError(err)
	}
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	accountStore := s.accountStore(normalized)
	current, err := accountStore.GetAccount(ctx, accountID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent account not found")
	}
	if err != nil {
		return nil, mapStoreError("get agent account", err)
	}
	if err := s.editableAccountPermission(ctx, normalized, access, current); err != nil {
		return nil, err
	}
	rec, err := accountStore.RevokeAccount(ctx, accountID, purgeCredential)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("agent account not found")
	}
	if err != nil {
		return nil, mapStoreError("revoke agent account", err)
	}
	return rec, nil
}

