package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

func (s *InboundWebhookService) auditWebhook(
	ctx context.Context,
	actor Actor,
	action string,
	rec *store.InboundWebhookRecord,
	metadata map[string]any,
) error {
	if rec == nil || strings.TrimSpace(actor.WorkspaceID) == "" {
		return nil
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	if _, ok := metadata["direction"]; !ok {
		metadata["direction"] = "inbound"
	}
	if _, ok := metadata["kind"]; !ok {
		metadata["kind"] = rec.Kind
	}
	resourceType := "webhook"
	resourceID := rec.ID
	if err := store.AppendWorkspaceAudit(ctx, s.db, store.WorkspaceAuditInput{
		WorkspaceID:  actor.WorkspaceID,
		UserID:       actor.UserID,
		Action:       action,
		ResourceType: &resourceType,
		ResourceID:   &resourceID,
		Metadata:     metadata,
	}, s.now); err != nil {
		return mapStoreError("append inbound webhook audit log", err)
	}
	return nil
}

// ListInboundWebhookDeliveryTargets returns the Channels and Threads the
// caller may deliver one agent's webhook results to.
func (s *InboundWebhookService) ListInboundWebhookDeliveryTargets(
	ctx context.Context,
	actor Actor,
	agentID string,
) (*store.InboundWebhookDeliveryTargets, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, badRequest("agentId is required")
	}
	targets, err := s.webhookStore(normalized).ListDeliveryTargets(ctx, agentID)
	if err != nil {
		if errors.Is(err, store.ErrReferenceViolation) {
			return nil, notFound("agent not found")
		}
		return nil, mapStoreError("list inbound webhook delivery targets", err)
	}
	return targets, nil
}

// InboundWebhookRouteInput is the payload accepted by UpsertInboundWebhookRoute.
type InboundWebhookRouteInput struct {
	ID           *string
	ChannelID    string
	ThreadID     *string
	Instructions string
	Enabled      *bool
	AutoApprove  *bool
}

func validateInboundWebhookRouteInput(input InboundWebhookRouteInput) (string, *string, error) {
	channelID := strings.TrimSpace(input.ChannelID)
	if channelID == "" {
		return "", nil, badRequest("channelId is required")
	}
	instructions := strings.TrimSpace(input.Instructions)
	if instructions == "" {
		return "", nil, badRequest("Route instructions cannot be empty.")
	}
	if len([]rune(instructions)) > core.MaxWebhookRouteInstructionsLength {
		return "", nil, badRequest("Route instructions are too long.")
	}
	if input.ID != nil {
		trimmed := strings.TrimSpace(*input.ID)
		if len(trimmed) > core.MaxWebhookRouteIDLength {
			return "", nil, badRequest("route id is too long")
		}
	}
	var threadID *string
	if input.ThreadID != nil {
		trimmed := strings.TrimSpace(*input.ThreadID)
		if trimmed != "" {
			threadID = &trimmed
		}
	}
	return instructions, threadID, nil
}

func webhookRoutesFromConfig(config map[string]any) ([]map[string]any, error) {
	if config == nil {
		return nil, nil
	}
	raw, ok := config["routes"]
	if !ok || raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		if typed, ok := raw.([]map[string]any); ok {
			out := make([]map[string]any, 0, len(typed))
			for _, item := range typed {
				out = append(out, core.CloneWebhookMap(item))
			}
			return out, nil
		}
		return nil, badRequest("webhook routes are invalid")
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		route, ok := item.(map[string]any)
		if !ok {
			return nil, badRequest("webhook routes are invalid")
		}
		out = append(out, core.CloneWebhookMap(route))
	}
	return out, nil
}

func webhookRoutesArg(routes []map[string]any) []any {
	out := make([]any, 0, len(routes))
	for _, route := range routes {
		out = append(out, route)
	}
	return out
}

func sameWebhookRouteTarget(route map[string]any, channelID string, threadID *string) bool {
	routeChannel, _ := route["channelId"].(string)
	if routeChannel != channelID {
		return false
	}
	routeThread, _ := route["threadId"].(string)
	if threadID == nil {
		return routeThread == ""
	}
	return routeThread == *threadID
}

func newWebhookRouteID() (string, error) {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "rt_" + hex.EncodeToString(raw[:]), nil
}

func (s *InboundWebhookService) loadManageableGeneric(
	ctx context.Context,
	actor Actor,
	access scopeAccess,
	id string,
) (*store.InboundWebhookStore, *store.InboundWebhookRecord, error) {
	whStore := s.webhookStore(actor)
	target, err := whStore.FindByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, notFound("webhook not found")
	}
	if err != nil {
		return nil, nil, mapStoreError("get inbound webhook", err)
	}
	if target.Status == core.WebhookStatusPending || target.Status == core.WebhookStatusDeleting ||
		!core.IsVisibleWebhookStatus(target.Status) {
		return nil, nil, notFound("webhook not found")
	}
	if access.workspace {
		if !core.CanManageInboundWebhook(access.role, actor.UserID, target.UserID) {
			return nil, nil, forbidden("only the creator or a workspace owner or admin can manage this webhook")
		}
		if target.Kind == core.WebhookKindMCPEvents {
			return nil, nil, badRequest("only generic webhooks have routes")
		}
		if !core.CanConfigureInboundWebhook(actor.UserID, target.UserID) {
			return nil, nil, forbidden("only the member who created this webhook can change what it runs")
		}
	} else if target.Kind == core.WebhookKindMCPEvents {
		return nil, nil, badRequest("only generic webhooks have routes")
	}
	return whStore, target, nil
}

// UpsertInboundWebhookRoute adds or updates one Layer 2 Channel delivery route
// on a generic webhook using compare-and-set on the read config.
func (s *InboundWebhookService) UpsertInboundWebhookRoute(
	ctx context.Context,
	actor Actor,
	id string,
	input InboundWebhookRouteInput,
) (*store.InboundWebhookRecord, map[string]any, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, nil, err
	}
	instructions, threadID, err := validateInboundWebhookRouteInput(input)
	if err != nil {
		return nil, nil, err
	}
	whStore, target, err := s.loadManageableGeneric(ctx, normalized, access, id)
	if err != nil {
		return nil, nil, err
	}
	if err := whStore.ValidateChannelDelivery(ctx, target.AgentID, strings.TrimSpace(input.ChannelID), threadID); err != nil {
		return nil, nil, mapStoreError("validate inbound webhook route target", err)
	}
	existing, err := webhookRoutesFromConfig(target.Config)
	if err != nil {
		return nil, nil, err
	}
	channelID := strings.TrimSpace(input.ChannelID)
	targetIndex := -1
	for index, route := range existing {
		if sameWebhookRouteTarget(route, channelID, threadID) {
			targetIndex = index
			break
		}
	}
	index := -1
	if input.ID != nil && strings.TrimSpace(*input.ID) != "" {
		routeID := strings.TrimSpace(*input.ID)
		for i, route := range existing {
			if existingID, _ := route["id"].(string); existingID == routeID {
				index = i
				break
			}
		}
		if index == -1 {
			return nil, nil, notFound("Route not found.")
		}
	} else {
		index = targetIndex
	}
	if targetIndex >= 0 && targetIndex != index {
		existingID, _ := existing[targetIndex]["id"].(string)
		return nil, nil, conflict("Route " + existingID + " already targets this Channel or Thread. Edit that route or choose a different target.")
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	routeID := ""
	if index >= 0 {
		routeID, _ = existing[index]["id"].(string)
	}
	if routeID == "" {
		routeID, err = newWebhookRouteID()
		if err != nil {
			return nil, nil, internalError("generate webhook route id", err)
		}
	}
	nextRoute := map[string]any{
		"channelId":    channelID,
		"id":           routeID,
		"instructions": instructions,
	}
	if !enabled {
		nextRoute["enabled"] = false
	}
	if threadID != nil {
		nextRoute["threadId"] = *threadID
	}
	if index >= 0 {
		existing[index] = nextRoute
	} else {
		if len(existing) >= core.MaxInboundWebhookRoutes {
			return nil, nil, rateLimited("A webhook can have at most 20 Channel routes.")
		}
		existing = append(existing, nextRoute)
	}
	config := core.CloneWebhookMap(target.Config)
	if config == nil {
		config = map[string]any{}
	}
	if input.AutoApprove != nil {
		config["autoApprove"] = *input.AutoApprove
	}
	config["routes"] = webhookRoutesArg(existing)
	rec, err := whStore.UpdateWithExpectedConfig(ctx, id, store.InboundWebhookUpdate{
		Config: store.SetOptional(config),
	}, target.Config)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, notFound("webhook not found")
	}
	if err != nil {
		return nil, nil, mapStoreError("upsert inbound webhook route", err)
	}
	if err := s.auditWebhook(ctx, normalized, "webhook.updated", rec, map[string]any{
		"direction":   "inbound",
		"kind":        rec.Kind,
		"channelId":   channelID,
		"routeAction": "upsert",
		"routeId":     routeID,
	}); err != nil {
		return nil, nil, err
	}
	return rec, nextRoute, nil
}

// RemoveInboundWebhookRoute removes one route by id or (channelId, threadId).
func (s *InboundWebhookService) RemoveInboundWebhookRoute(
	ctx context.Context,
	actor Actor,
	id string,
	routeID, channelID, threadID *string,
) (*store.InboundWebhookRecord, error) {
	normalized, access, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	selectorID := ""
	if routeID != nil {
		selectorID = strings.TrimSpace(*routeID)
	}
	selectorChannel := ""
	if channelID != nil {
		selectorChannel = strings.TrimSpace(*channelID)
	}
	if selectorID == "" && selectorChannel == "" {
		return nil, badRequest("Pass routeId or channelId.")
	}
	var selectorThread *string
	if threadID != nil && strings.TrimSpace(*threadID) != "" {
		trimmed := strings.TrimSpace(*threadID)
		selectorThread = &trimmed
	}
	whStore, target, err := s.loadManageableGeneric(ctx, normalized, access, id)
	if err != nil {
		return nil, err
	}
	existing, err := webhookRoutesFromConfig(target.Config)
	if err != nil {
		return nil, err
	}
	index := -1
	for i, route := range existing {
		if selectorID != "" {
			existingID, _ := route["id"].(string)
			if existingID == selectorID {
				index = i
				break
			}
			continue
		}
		if sameWebhookRouteTarget(route, selectorChannel, selectorThread) {
			index = i
			break
		}
	}
	if index == -1 {
		return nil, notFound("Route not found.")
	}
	remaining := make([]map[string]any, 0, len(existing)-1)
	remaining = append(remaining, existing[:index]...)
	remaining = append(remaining, existing[index+1:]...)
	config := core.CloneWebhookMap(target.Config)
	delete(config, "routes")
	if len(remaining) > 0 {
		config["routes"] = webhookRoutesArg(remaining)
	}
	rec, err := whStore.UpdateWithExpectedConfig(ctx, id, store.InboundWebhookUpdate{
		Config: store.SetOptional(config),
	}, target.Config)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("webhook not found")
	}
	if err != nil {
		return nil, mapStoreError("remove inbound webhook route", err)
	}
	auditMeta := map[string]any{
		"direction":   "inbound",
		"kind":        rec.Kind,
		"routeAction": "remove",
	}
	if selectorChannel != "" {
		auditMeta["channelId"] = selectorChannel
	}
	if selectorID != "" {
		auditMeta["routeId"] = selectorID
	}
	if err := s.auditWebhook(ctx, normalized, "webhook.updated", rec, auditMeta); err != nil {
		return nil, err
	}
	return rec, nil
}

// RecordInboundWebhookDelivery records a real event delivery (non-events are
// no-ops) and clears delivery-only error state.
func (s *InboundWebhookService) RecordInboundWebhookDelivery(
	ctx context.Context,
	actor Actor,
	id string,
	isEvent bool,
) (*store.InboundWebhookRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	rec, err := s.webhookStore(normalized).RecordDelivery(ctx, id, isEvent)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("webhook not found")
	}
	if err != nil {
		return nil, mapStoreError("record inbound webhook delivery", err)
	}
	return rec, nil
}

// RecordInboundWebhookRunStarted clears wake quota/credit errors once a run starts.
func (s *InboundWebhookService) RecordInboundWebhookRunStarted(
	ctx context.Context,
	actor Actor,
	id string,
) (*store.InboundWebhookRecord, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	rec, err := s.webhookStore(normalized).RecordRunStarted(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("webhook not found")
	}
	if err != nil {
		return nil, mapStoreError("record inbound webhook run started", err)
	}
	return rec, nil
}

// UpdateInboundWebhookIfStatus applies a status-guarded runtime maintenance patch.
func (s *InboundWebhookService) UpdateInboundWebhookIfStatus(
	ctx context.Context,
	actor Actor,
	id string,
	update store.InboundWebhookMaintenanceUpdate,
	statuses []string,
) (*store.InboundWebhookRecord, bool, error) {
	normalized, _, err := contextScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, false, err
	}
	rec, err := s.webhookStore(normalized).UpdateIfStatus(ctx, id, update, statuses)
	if errors.Is(err, store.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, mapStoreError("update inbound webhook status", err)
	}
	return rec, true, nil
}
