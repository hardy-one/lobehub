package store_test

import (
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
)

func TestLoadShareStateAndEvaluator(t *testing.T) {
	resetDatabase(t)
	ctx := testContext(t)
	now := time.Now().UTC()

	for _, id := range []string{"user_owner", "user_visitor", "user_revoked"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	ws1 := nullString("ws_1")

	insertAgent(t, "agent_link", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_card", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_private", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_other", "user_owner", ws1, "public", "", false, false)
	insertAgent(t, "agent_invalid_visibility", "user_owner", ws1, "public", "", false, false)
	insertAgentGroup(t, "group_shareable", "user_owner", ws1, "public", false)
	insertKnowledgeBase(t, "kb_shareable", "user_owner", ws1, "public", false)

	insertDocument(t, "doc_link", "user_owner", ws1, "public", false)
	insertDocument(t, "doc_private", "user_owner", ws1, "public", false)
	insertDocument(t, "doc_card", "user_owner", ws1, "public", false)
	insertDocument(t, "doc_other", "user_owner", ws1, "public", false)

	shareLinkID := insertAgentShare(t, "agent_link", "link", "promo")
	shareCardID := insertAgentShare(t, "agent_card", "card", "")
	insertAgentShareGrant(t, shareCardID, "user_visitor", false)
	insertAgentShareGrant(t, shareCardID, "user_revoked", true)
	sharePrivateID := insertAgentShare(t, "agent_private", "private", "")
	invalidShareID := insertAgentShare(t, "agent_invalid_visibility", "bogus", "")

	docLinkShareID := insertDocumentShare(t, "doc_link", "user_owner", "ws_1", "link", "edit")
	insertDocumentShare(t, "doc_private", "user_owner", "ws_1", "private", "read")
	insertDocumentShare(t, "doc_card", "user_owner", "ws_1", "card", "read")

	loader := store.NewLoader(testDB, store.WithClock(func() time.Time { return now }))

	type shareCase struct {
		name           string
		actor          string
		workspaceID    string
		resourceType   identity.ResourceType
		resourceID     string
		action         identity.Action
		shareReference string
		wantShare      *identity.PublicShareState
		wantAllowed    bool
		wantReason     identity.ReasonCode
		wantRequired   identity.AccessLevel
		wantEffective  identity.AccessLevel
	}

	cases := []shareCase{
		{
			name:         "agent link share by id allows anonymous view",
			resourceType: identity.ResourceAgent, resourceID: "agent_link",
			action: identity.ActionView, shareReference: shareLinkID,
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibilityLink,
			},
			wantAllowed: true, wantReason: identity.ReasonAllowShareLink,
			wantRequired: identity.AccessView, wantEffective: identity.AccessView,
		},
		{
			name:         "agent link share by slug allows signed in use",
			actor:        "user_visitor",
			resourceType: identity.ResourceAgent, resourceID: "agent_link",
			action: identity.ActionUse, shareReference: "PROMO",
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibilityLink,
			},
			wantAllowed: true, wantReason: identity.ReasonAllowShareLink,
			wantRequired: identity.AccessUse, wantEffective: identity.AccessUse,
		},
		{
			name:         "agent card share with active grant allows use",
			actor:        "user_visitor",
			resourceType: identity.ResourceAgent, resourceID: "agent_card",
			action: identity.ActionUse, shareReference: shareCardID,
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibilityCard, CardGrantActive: true,
			},
			wantAllowed: true, wantReason: identity.ReasonAllowShareCard,
			wantRequired: identity.AccessUse, wantEffective: identity.AccessUse,
		},
		{
			name:         "agent card share revoked grant requires active grant",
			actor:        "user_revoked",
			resourceType: identity.ResourceAgent, resourceID: "agent_card",
			action: identity.ActionUse, shareReference: shareCardID,
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibilityCard,
			},
			wantAllowed: false, wantReason: identity.ReasonDenyShareCardGrantRequired,
			wantRequired: identity.AccessUse,
		},
		{
			name:         "agent card share requires authentication",
			resourceType: identity.ResourceAgent, resourceID: "agent_card",
			action: identity.ActionView, shareReference: shareCardID,
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibilityCard,
			},
			wantAllowed: false, wantReason: identity.ReasonDenyShareAnonymousAuth,
			wantRequired: identity.AccessView,
		},
		{
			name:         "agent private share owner allowed",
			actor:        "user_owner",
			resourceType: identity.ResourceAgent, resourceID: "agent_private",
			action: identity.ActionView, shareReference: sharePrivateID,
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibilityPrivate,
			},
			wantAllowed: true, wantReason: identity.ReasonAllowShareOwner,
			wantRequired: identity.AccessView,
		},
		{
			name:         "agent private share non owner denied",
			actor:        "user_visitor",
			resourceType: identity.ResourceAgent, resourceID: "agent_private",
			action: identity.ActionView, shareReference: sharePrivateID,
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibilityPrivate,
			},
			wantAllowed: false, wantReason: identity.ReasonDenySharePrivate,
			wantRequired: identity.AccessView,
		},
		{
			name:         "agent share reference bound to another agent invalid",
			resourceType: identity.ResourceAgent, resourceID: "agent_other",
			action: identity.ActionView, shareReference: shareLinkID,
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: false,
				Visibility: identity.ShareVisibilityLink,
			},
			wantAllowed: false, wantReason: identity.ReasonDenyShareTokenInvalid,
		},
		{
			name:         "agent missing share reference invalid",
			resourceType: identity.ResourceAgent, resourceID: "agent_link",
			action: identity.ActionView, shareReference: "00000000-0000-0000-0000-000000000000",
			wantShare:   &identity.PublicShareState{Presented: true},
			wantAllowed: false, wantReason: identity.ReasonDenyShareTokenInvalid,
		},
		{
			name:         "agent share invalid visibility denied",
			resourceType: identity.ResourceAgent, resourceID: "agent_invalid_visibility",
			action: identity.ActionView, shareReference: invalidShareID,
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibility("bogus"),
			},
			wantAllowed: false, wantReason: identity.ReasonDenyShareVisibilityInvalid,
		},
		{
			name:         "document share by share id grants edit level",
			resourceType: identity.ResourceDocument, resourceID: "doc_link",
			action: identity.ActionEdit, shareReference: docLinkShareID,
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibilityLink, Permission: identity.SharePermissionEdit,
			},
			wantAllowed: true, wantReason: identity.ReasonAllowShareLink,
			wantRequired: identity.AccessEdit, wantEffective: identity.AccessEdit,
		},
		{
			name:         "document share by document id grants view with edit effective level",
			resourceType: identity.ResourceDocument, resourceID: "doc_link",
			action: identity.ActionView, shareReference: "doc_link",
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibilityLink, Permission: identity.SharePermissionEdit,
			},
			wantAllowed: true, wantReason: identity.ReasonAllowShareLink,
			wantRequired: identity.AccessView, wantEffective: identity.AccessEdit,
		},
		{
			name:         "document private share non owner denied",
			actor:        "user_visitor",
			resourceType: identity.ResourceDocument, resourceID: "doc_private",
			action: identity.ActionView, shareReference: "doc_private",
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibilityPrivate, Permission: identity.SharePermissionRead,
			},
			wantAllowed: false, wantReason: identity.ReasonDenySharePrivate,
			wantRequired: identity.AccessView,
		},
		{
			name:         "document card visibility is invalid for document shares",
			resourceType: identity.ResourceDocument, resourceID: "doc_card",
			action: identity.ActionView, shareReference: "doc_card",
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: true,
				Visibility: identity.ShareVisibilityCard, Permission: identity.SharePermissionRead,
			},
			wantAllowed: false, wantReason: identity.ReasonDenyShareVisibilityInvalid,
			wantRequired: identity.AccessView,
		},
		{
			name:         "document share bound to another document invalid",
			resourceType: identity.ResourceDocument, resourceID: "doc_other",
			action: identity.ActionView, shareReference: docLinkShareID,
			wantShare: &identity.PublicShareState{
				Presented: true, Found: true, TokenMatches: false,
				Visibility: identity.ShareVisibilityLink, Permission: identity.SharePermissionEdit,
			},
			wantAllowed: false, wantReason: identity.ReasonDenyShareTokenInvalid,
		},
		{
			name:         "agentGroup has no share table",
			resourceType: identity.ResourceAgentGroup, resourceID: "group_shareable",
			action: identity.ActionView, shareReference: "whatever",
			wantShare:   &identity.PublicShareState{Presented: true},
			wantAllowed: false, wantReason: identity.ReasonDenyShareNotSupported,
		},
		{
			name:         "knowledgeBase has no share table",
			resourceType: identity.ResourceKnowledgeBase, resourceID: "kb_shareable",
			action: identity.ActionView, shareReference: "whatever",
			wantShare:   &identity.PublicShareState{Presented: true},
			wantAllowed: false, wantReason: identity.ReasonDenyShareNotSupported,
		},
		{
			name:  "no share reference leaves share nil and uses workspace path",
			actor: "user_owner", workspaceID: "ws_1",
			resourceType: identity.ResourceAgent, resourceID: "agent_link",
			action:      identity.ActionView,
			wantShare:   nil,
			wantAllowed: true, wantReason: identity.ReasonAllowOwner,
			wantRequired: identity.AccessView,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := loader.LoadPermissionContext(ctx, store.LoadRequest{
				ActorUserID:    tc.actor,
				WorkspaceID:    tc.workspaceID,
				ResourceType:   tc.resourceType,
				ResourceID:     tc.resourceID,
				Action:         tc.action,
				ShareReference: tc.shareReference,
			})
			if err != nil {
				t.Fatalf("LoadPermissionContext: %v", err)
			}
			if tc.wantShare == nil {
				if req.Share != nil {
					t.Fatalf("Share = %#v, want nil", req.Share)
				}
			} else {
				if req.Share == nil {
					t.Fatalf("Share = nil, want %#v", tc.wantShare)
				}
				if *req.Share != *tc.wantShare {
					t.Fatalf("Share = %#v, want %#v", *req.Share, *tc.wantShare)
				}
				// Agent/document share tables have no expiry or share-level
				// revoked column; the loader must leave both false.
				if req.Share.Expired || req.Share.Revoked {
					t.Fatalf("Expired=%v Revoked=%v, want both false (documented gap)",
						req.Share.Expired, req.Share.Revoked)
				}
			}

			decision := identity.EvaluatePermission(req)
			if decision.Allowed != tc.wantAllowed || decision.Reason != tc.wantReason {
				t.Fatalf("decision = %#v, want allowed=%v reason=%q",
					decision, tc.wantAllowed, tc.wantReason)
			}
			if decision.RequiredAccessLevel != tc.wantRequired {
				t.Fatalf("RequiredAccessLevel = %q, want %q",
					decision.RequiredAccessLevel, tc.wantRequired)
			}
			if decision.EffectiveAccessLevel != tc.wantEffective {
				t.Fatalf("EffectiveAccessLevel = %q, want %q",
					decision.EffectiveAccessLevel, tc.wantEffective)
			}
		})
	}
}
