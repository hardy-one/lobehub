package core

import (
	"errors"
	"fmt"
)

// DocumentAccessScopeType mirrors the baseline DocumentAccessScope discriminant
// in packages/types/src/document/access.ts.
const (
	DocumentAccessScopeTypeOrdinary   = "ordinary"
	DocumentAccessScopeTypeAgentShare = "agentShare"
)

// DocumentAccessScope is the Go equivalent of the baseline discriminated union:
//
//	{ type: 'ordinary' } |
//	{ type: 'agentShare', shareId, topicId, visitorUserId }
//
// The zero value is treated as ordinary by store options so existing callers
// keep the ordinary provenance filter. Callers must pass an explicit scope to
// Validate when they need a security boundary.
type DocumentAccessScope struct {
	Type          string `json:"type"`
	ShareID       string `json:"shareId,omitempty"`
	TopicID       string `json:"topicId,omitempty"`
	VisitorUserID string `json:"visitorUserId,omitempty"`
}

// OrdinaryDocumentAccessScope returns the `{ type: 'ordinary' }` scope.
func OrdinaryDocumentAccessScope() DocumentAccessScope {
	return DocumentAccessScope{Type: DocumentAccessScopeTypeOrdinary}
}

// AgentShareDocumentAccessScope returns an agent-share document provenance
// scope matching documents whose metadata carries the same shareId, topicId
// and visitorUserId.
func AgentShareDocumentAccessScope(shareID, topicID, visitorUserID string) DocumentAccessScope {
	return DocumentAccessScope{
		Type:          DocumentAccessScopeTypeAgentShare,
		ShareID:       shareID,
		TopicID:       topicID,
		VisitorUserID: visitorUserID,
	}
}

// Validate checks the scope shape. Ordinary scopes must not carry agent-share
// provenance; agent-share scopes require shareId, topicId and visitorUserId.
func (scope DocumentAccessScope) Validate() error {
	switch scope.Type {
	case DocumentAccessScopeTypeOrdinary:
		if scope.ShareID != "" || scope.TopicID != "" || scope.VisitorUserID != "" {
			return fmt.Errorf(
				"%w: ordinary scope must not carry agent-share provenance",
				ErrInvalidDocumentAccessScope,
			)
		}
		return nil
	case DocumentAccessScopeTypeAgentShare:
		if scope.ShareID == "" || scope.TopicID == "" || scope.VisitorUserID == "" {
			return fmt.Errorf(
				"%w: agent-share scope requires shareId, topicId and visitorUserId",
				ErrInvalidDocumentAccessScope,
			)
		}
		return nil
	default:
		return fmt.Errorf(
			"%w: unsupported scope type %q", ErrInvalidDocumentAccessScope, scope.Type,
		)
	}
}

// IsValidDocumentAccessScope reports whether scope has a valid shape.
func IsValidDocumentAccessScope(scope DocumentAccessScope) bool {
	return scope.Validate() == nil
}

// ErrInvalidDocumentAccessScope is returned when a caller supplies a malformed
// document access scope.
var ErrInvalidDocumentAccessScope = errors.New("knowledge: invalid document access scope")
