package core

import "testing"

func TestEvaluatePublicShareTokens(t *testing.T) {
	ev := NewEvaluator()

	shareResource := func(resourceType ResourceType, owner, visibility string) ResourceMeta {
		return ResourceMeta{
			Type:        resourceType,
			OwnerID:     owner,
			WorkspaceID: "ws-1",
			Visibility:  VisibilityPublic,
		}
	}

	cases := []struct {
		name       string
		resource   ResourceMeta
		actor      Actor
		action     Action
		share      *PublicShareState
		wantAllow  bool
		wantReason ReasonCode
		wantReq    AccessLevel
		wantEff    AccessLevel
	}{
		// Agent link shares.
		{
			name: "agent link anonymous view landing", resource: shareResource(ResourceAgent, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
			wantAllow: true, wantReason: ReasonAllowShareLink, wantReq: AccessView, wantEff: AccessView,
		},
		{
			name: "agent link anonymous use requires session", resource: shareResource(ResourceAgent, "creator", ""),
			action:    ActionUse,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
			wantAllow: false, wantReason: ReasonDenyShareAnonymousAuth, wantReq: AccessUse,
		},
		{
			name: "agent link signed-in visitor use", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionUse,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
			wantAllow: true, wantReason: ReasonAllowShareLink, wantReq: AccessUse, wantEff: AccessUse,
		},
		{
			name: "agent link visitor edit limited", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "visitor", PermissionCodes: roleCodes("owner", true)}, action: ActionEdit,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
			wantAllow: false, wantReason: ReasonDenyShareScopeLimited, wantReq: AccessEdit,
		},
		{
			name: "agent link manage limited", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionManage,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
			wantAllow: false, wantReason: ReasonDenyShareScopeLimited,
		},
		{
			name: "agent link delete limited", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionDelete,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
			wantAllow: false, wantReason: ReasonDenyShareScopeLimited,
		},
		{
			name: "agent link transfer limited", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionTransfer,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
			wantAllow: false, wantReason: ReasonDenyShareScopeLimited,
		},
		{
			name: "agent link change visibility limited", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionChangeVisibility,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
			wantAllow: false, wantReason: ReasonDenyShareScopeLimited,
		},

		// Agent card shares.
		{
			name: "agent card granted signed-in visitor use", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionUse,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityCard, CardGrantActive: true},
			wantAllow: true, wantReason: ReasonAllowShareCard, wantReq: AccessUse, wantEff: AccessUse,
		},
		{
			name: "agent card granted signed-in visitor view", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityCard, CardGrantActive: true},
			wantAllow: true, wantReason: ReasonAllowShareCard, wantReq: AccessView, wantEff: AccessView,
		},
		{
			name: "agent card signed-in without grant denied", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionUse,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityCard},
			wantAllow: false, wantReason: ReasonDenyShareCardGrantRequired, wantReq: AccessUse,
		},
		{
			name: "agent card anonymous denied even with stale grant flag", resource: shareResource(ResourceAgent, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityCard, CardGrantActive: true},
			wantAllow: false, wantReason: ReasonDenyShareAnonymousAuth, wantReq: AccessView,
		},
		{
			name: "agent card visitor edit limited", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionEdit,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityCard, CardGrantActive: true},
			wantAllow: false, wantReason: ReasonDenyShareScopeLimited, wantReq: AccessEdit,
		},

		// Private and invalid share states.
		{
			name: "agent private share non-owner denied", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityPrivate},
			wantAllow: false, wantReason: ReasonDenySharePrivate, wantReq: AccessView,
		},
		{
			name: "agent private share anonymous denied", resource: shareResource(ResourceAgent, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityPrivate},
			wantAllow: false, wantReason: ReasonDenySharePrivate, wantReq: AccessView,
		},
		{
			name: "agent private share owner allowed", resource: shareResource(ResourceAgent, "creator", ""),
			actor: Actor{UserID: "creator"}, action: ActionEdit,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityPrivate},
			wantAllow: true, wantReason: ReasonAllowShareOwner, wantReq: AccessEdit,
		},
		{
			name: "agent share token not found", resource: shareResource(ResourceAgent, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: false},
			wantAllow: false, wantReason: ReasonDenyShareTokenInvalid,
		},
		{
			name: "agent share token mismatched resource", resource: shareResource(ResourceAgent, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: false, Visibility: ShareVisibilityLink},
			wantAllow: false, wantReason: ReasonDenyShareTokenInvalid,
		},
		{
			name: "agent share expired", resource: shareResource(ResourceAgent, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Expired: true, Visibility: ShareVisibilityLink},
			wantAllow: false, wantReason: ReasonDenyShareExpired,
		},
		{
			name: "agent share revoked", resource: shareResource(ResourceAgent, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Revoked: true, Visibility: ShareVisibilityLink},
			wantAllow: false, wantReason: ReasonDenyShareRevoked,
		},
		{
			name: "agent share invalid visibility", resource: shareResource(ResourceAgent, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibility("weird")},
			wantAllow: false, wantReason: ReasonDenyShareVisibilityInvalid,
		},

		// Document link shares.
		{
			name: "document link read anonymous view", resource: shareResource(ResourceDocument, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink, Permission: SharePermissionRead},
			wantAllow: true, wantReason: ReasonAllowShareLink, wantReq: AccessView, wantEff: AccessView,
		},
		{
			name: "document link read anonymous edit denied", resource: shareResource(ResourceDocument, "creator", ""),
			action:    ActionEdit,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink, Permission: SharePermissionRead},
			wantAllow: false, wantReason: ReasonDenyShareScopeLimited, wantReq: AccessEdit, wantEff: AccessView,
		},
		{
			name: "document link comment allows view only", resource: shareResource(ResourceDocument, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionEdit,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink, Permission: SharePermissionComment},
			wantAllow: false, wantReason: ReasonDenyShareScopeLimited, wantReq: AccessEdit, wantEff: AccessView,
		},
		{
			name: "document link comment view allowed", resource: shareResource(ResourceDocument, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink, Permission: SharePermissionComment},
			wantAllow: true, wantReason: ReasonAllowShareLink, wantReq: AccessView, wantEff: AccessView,
		},
		{
			name: "document link edit permission allows edit", resource: shareResource(ResourceDocument, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionEdit,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink, Permission: SharePermissionEdit},
			wantAllow: true, wantReason: ReasonAllowShareLink, wantReq: AccessEdit, wantEff: AccessEdit,
		},
		{
			name: "document link edit permission view reports effective edit", resource: shareResource(ResourceDocument, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink, Permission: SharePermissionEdit},
			wantAllow: true, wantReason: ReasonAllowShareLink, wantReq: AccessView, wantEff: AccessEdit,
		},
		{
			name: "document link empty permission defaults to read", resource: shareResource(ResourceDocument, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
			wantAllow: true, wantReason: ReasonAllowShareLink, wantReq: AccessView, wantEff: AccessView,
		},
		{
			name: "document link invalid permission rejected", resource: shareResource(ResourceDocument, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink, Permission: SharePermission("admin")},
			wantAllow: false, wantReason: ReasonDenySharePermissionInvalid, wantReq: AccessView,
		},
		{
			name: "document card visibility unsupported", resource: shareResource(ResourceDocument, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityCard},
			wantAllow: false, wantReason: ReasonDenyShareVisibilityInvalid, wantReq: AccessView,
		},
		{
			name: "document private share non-owner denied", resource: shareResource(ResourceDocument, "creator", ""),
			actor: Actor{UserID: "visitor"}, action: ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityPrivate},
			wantAllow: false, wantReason: ReasonDenySharePrivate, wantReq: AccessView,
		},
		{
			name: "document private share owner allowed", resource: shareResource(ResourceDocument, "creator", ""),
			actor: Actor{UserID: "creator"}, action: ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityPrivate},
			wantAllow: true, wantReason: ReasonAllowShareOwner, wantReq: AccessView,
		},

		// Unsupported resource types and not-presented share.
		{
			name: "knowledge base has no share token", resource: shareResource(ResourceKnowledgeBase, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
			wantAllow: false, wantReason: ReasonDenyShareNotSupported,
		},
		{
			name: "agentGroup has no share token", resource: shareResource(ResourceAgentGroup, "creator", ""),
			action:    ActionView,
			share:     &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
			wantAllow: false, wantReason: ReasonDenyShareNotSupported,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := PermissionRequest{
				Actor:    tc.actor,
				Resource: tc.resource,
				Action:   tc.action,
				Share:    tc.share,
			}
			got := ev.Evaluate(req)
			assertDecision(t, got, tc.wantAllow, tc.wantReason, tc.wantReq, tc.wantEff)
		})
	}

	t.Run("share token path ignores workspace membership", func(t *testing.T) {
		req := PermissionRequest{
			Actor:    Actor{UserID: "stranger"},
			Resource: shareResource(ResourceAgent, "creator", ""),
			Action:   ActionView,
			Share:    &PublicShareState{Presented: true, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
		}
		got := ev.Evaluate(req)
		assertDecision(t, got, true, ReasonAllowShareLink, AccessView, AccessView)
	})

	t.Run("not-presented share falls through to normal evaluation", func(t *testing.T) {
		resource := ResourceMeta{Type: ResourceAgent, OwnerID: "alice"}
		req := PermissionRequest{
			Actor:    Actor{UserID: "alice"},
			Resource: resource,
			Action:   ActionView,
			Share:    &PublicShareState{Presented: false, Found: true, TokenMatches: true, Visibility: ShareVisibilityLink},
		}
		got := ev.Evaluate(req)
		assertDecision(t, got, true, ReasonAllowPersonalOwner, AccessView, "")
	})
}
