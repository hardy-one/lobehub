package core

import (
	"encoding/json"
	"testing"
)

func TestDocumentAccessScopeValidateAndJSON(t *testing.T) {
	ordinary := OrdinaryDocumentAccessScope()
	if err := ordinary.Validate(); err != nil {
		t.Fatalf("ordinary Validate: %v", err)
	}
	if !IsValidDocumentAccessScope(ordinary) {
		t.Fatal("ordinary scope should be valid")
	}
	encoded, err := json.Marshal(ordinary)
	if err != nil {
		t.Fatalf("marshal ordinary: %v", err)
	}
	if string(encoded) != `{"type":"ordinary"}` {
		t.Fatalf("ordinary JSON = %s", encoded)
	}

	share := AgentShareDocumentAccessScope("share-1", "topic-1", "visitor-1")
	if err := share.Validate(); err != nil {
		t.Fatalf("agentShare Validate: %v", err)
	}
	encoded, err = json.Marshal(share)
	if err != nil {
		t.Fatalf("marshal agentShare: %v", err)
	}
	if string(encoded) != `{"type":"agentShare","shareId":"share-1","topicId":"topic-1","visitorUserId":"visitor-1"}` {
		t.Fatalf("agentShare JSON = %s", encoded)
	}

	cases := map[string]DocumentAccessScope{
		"zero":              {},
		"unknown":           {Type: "other"},
		"ordinary+share":    {Type: DocumentAccessScopeTypeOrdinary, ShareID: "share-1"},
		"no share":          {Type: DocumentAccessScopeTypeAgentShare, TopicID: "topic-1", VisitorUserID: "visitor-1"},
		"no topic":          {Type: DocumentAccessScopeTypeAgentShare, ShareID: "share-1", VisitorUserID: "visitor-1"},
		"no visitor":        {Type: DocumentAccessScopeTypeAgentShare, ShareID: "share-1", TopicID: "topic-1"},
		"ordinary+topic":    {Type: DocumentAccessScopeTypeOrdinary, TopicID: "topic-1"},
		"ordinary+visitor":  {Type: DocumentAccessScopeTypeOrdinary, VisitorUserID: "visitor-1"},
		"agentShare+out of": {Type: DocumentAccessScopeTypeAgentShare},
	}
	for name, scope := range cases {
		if err := scope.Validate(); err == nil {
			t.Fatalf("%s: expected invalid scope", name)
		}
	}
}
