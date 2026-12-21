package store_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func insertOpsFile(t *testing.T, id, userID string, workspaceID *string, name string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO files (id, user_id, workspace_id, file_type, name, size, url, metadata)
		VALUES ($1, $2, $3, 'application/pdf', $4, 1234, $5, $6::jsonb)`,
		id, userID, ws, name, "https://files.example.test/"+id,
		`{"pages":3,"source":"upload"}`)
}

func addOpsAgentMember(t *testing.T, owner *store.ChannelStore, channelID, agentID, name string) *store.ChannelMemberRecord {
	t.Helper()
	member, err := owner.AddMember(testContext(t), store.AddChannelMemberInput{
		ChannelID: channelID,
		ActorType: "agent",
		AgentID:   strRef(agentID),
		Name:      strRef(name),
		Config:    map[string]any{"deviceId": "dev_default"},
	})
	if err != nil {
		t.Fatalf("add agent member %s: %v", agentID, err)
	}
	return member
}

func addOpsUserMember(t *testing.T, owner *store.ChannelStore, channelID, userID, role string) *store.ChannelMemberRecord {
	t.Helper()
	member, err := owner.AddMember(testContext(t), store.AddChannelMemberInput{
		ChannelID: channelID,
		ActorType: "user",
		UserID:    strRef(userID),
		Role:      strRef(role),
	})
	if err != nil {
		t.Fatalf("add user member %s: %v", userID, err)
	}
	return member
}

func mustOpsMessage(t *testing.T, s *store.ChannelStore, channelID, content string) *store.ChannelMessageRecord {
	t.Helper()
	message, err := s.CreateMessage(testContext(t), channelID, store.CreateChannelMessageInput{Content: content})
	if err != nil {
		t.Fatalf("CreateMessage %q: %v", content, err)
	}
	return message
}

func opsUserMemberByID(t *testing.T, s *store.ChannelStore, channelID, userID string) *store.ChannelMemberRecord {
	t.Helper()
	query := `SELECT id::text FROM channel_members WHERE channel_id = $1 AND actor_type = 'user' AND user_id = $2 AND status = 'active'`
	var id string
	if err := testDB.QueryRowContext(testContext(t), query, channelID, userID).Scan(&id); err != nil {
		t.Fatalf("lookup channel member %s: %v", userID, err)
	}
	member, err := s.FindMember(testContext(t), channelID, id)
	if err != nil || member == nil {
		t.Fatalf("FindMember %s = %#v, %v", userID, member, err)
	}
	return member
}
