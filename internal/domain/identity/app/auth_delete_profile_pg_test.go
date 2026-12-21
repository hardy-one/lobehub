package app_test

import (
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
)

func resetUserLifecycleTables(t *testing.T) {
	t.Helper()
	query := `TRUNCATE TABLE
		agent_history_jobs,
		oidc_sessions,
		oidc_device_codes,
		oidc_consents,
		oidc_grants,
		oidc_refresh_tokens,
		oidc_access_tokens,
		oidc_authorization_codes,
		oidc_clients,
		environment_instances,
		project_environments,
		environments,
		projects,
		channel_messages,
		channels,
		topics,
		messages,
		goals,
		task_labels,
		agent_account_pools,
		verifications,
		two_factor,
		passkey,
		auth_sessions,
		accounts,
		users
		RESTART IDENTITY CASCADE`
	execSQL(t, query)
	t.Cleanup(func() {
		if testDB != nil {
			_, _ = testDB.ExecContext(testContext(t), query)
		}
	})
}

func TestAuthServiceDeleteUserProfileCleanupCascadeAndPendingTransferGuard(t *testing.T) {
	resetUserLifecycleTables(t)
	ctx := testContext(t)
	svc := app.NewAuthService(testDB)

	execSQL(t, `INSERT INTO users (id, email) VALUES
		('user_del', 'user_del@example.com'),
		('creator_1', 'creator_1@example.com'),
		('other_1', 'other_1@example.com')`)
	execSQL(t, `INSERT INTO workspaces (id, slug, name, primary_owner_id)
		VALUES ('ws_1', 'ws_1', 'WS', 'creator_1')`)

	// Share-visitor topics, personal/workspace channels and digest cleanup.
	execSQL(t, `INSERT INTO topics (id, user_id, sender_id, title) VALUES
		('visitor_topic', 'creator_1', 'user_del', 'visitor chat'),
		('creator_topic', 'creator_1', NULL, 'creator chat')`)
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id)
		VALUES ('msg_visitor', 'user', 'hello', 'creator_1', 'visitor_topic')`)
	execSQL(t, `INSERT INTO channels (id, user_id, workspace_id, title) VALUES
		('c_personal', 'user_del', NULL, 'Personal'),
		('c_workspace', 'user_del', 'ws_1', 'Workspace')`)
	execSQL(t, `INSERT INTO channel_messages
		(channel_id, sequence, content, user_id, request_key, routing_status, kind)
		VALUES
		('c_workspace', 1, 'Digest', 'user_del', 'req-1', 'skipped', 'digest'),
		('c_workspace', 2, 'Said', 'user_del', 'req-2', 'skipped', 'text')`)
	execSQL(t, `INSERT INTO agent_account_pools (user_id, workspace_id, provider, name) VALUES
		('user_del', NULL, 'openai', 'personal-pool'),
		('user_del', 'ws_1', 'openai', 'workspace-pool')`)
	execSQL(t, `INSERT INTO task_labels (user_id, workspace_id, name) VALUES
		('user_del', NULL, 'personal-label'),
		('user_del', 'ws_1', 'workspace-label')`)
	execSQL(t, `INSERT INTO goals (id, user_id, workspace_id, title)
		VALUES ('goal_del', 'user_del', NULL, 'Delete account goal')`)

	// Project environments: unbuilt environments go with projects; environments
	// inside someone else's project are handed over to that project owner.
	execSQL(t, `INSERT INTO projects (id, name, user_id, workspace_id) VALUES
		('proj_own', 'Own', 'user_del', NULL),
		('proj_other', 'Other', 'creator_1', 'ws_1')`)
	execSQL(t, `INSERT INTO environments (id, user_id, name, configuration, project_id)
		VALUES ('11111111-1111-1111-1111-111111111111', 'user_del', 'env-own', '{}'::jsonb, 'proj_own')`)
	execSQL(t, `INSERT INTO environments (id, user_id, name, configuration, project_id)
		VALUES ('22222222-2222-2222-2222-222222222222', 'user_del', 'env-shared', '{}'::jsonb, 'proj_other')`)

	// Verifications ownership heuristic leaves other users' rows untouched.
	execSQL(t, `INSERT INTO verifications (id, identifier, value, expires_at) VALUES
		('ver_del', 'email-otp-user_del@example.com', 'payload', now() + interval '1 hour'),
		('ver_other', 'email-otp-other_1@example.com', 'payload', now() + interval '1 hour')`)

	// OIDC artifacts: client-scoped rows (including pending unbound device
	// codes) and user sessions are cleaned up.
	execSQL(t, `INSERT INTO oidc_clients
		(id, name, redirect_uris, grants, response_types, scopes,
		 token_endpoint_auth_method, application_type, is_first_party,
		 user_id, workspace_id, enabled)
		VALUES ('client_del', 'Client', ARRAY[]::text[], ARRAY['authorization_code'],
		 ARRAY['code'], ARRAY['openid'], 'none', 'native', false, 'user_del', NULL, true)`)
	execSQL(t, `INSERT INTO oidc_authorization_codes (id, data, expires_at, user_id, client_id)
		VALUES ('ac_del', '{}'::jsonb, now() + interval '1 hour', 'user_del', 'client_del')`)
	execSQL(t, `INSERT INTO oidc_access_tokens (id, data, expires_at, user_id, client_id)
		VALUES ('at_del', '{}'::jsonb, now() + interval '1 hour', 'user_del', 'client_del')`)
	execSQL(t, `INSERT INTO oidc_refresh_tokens (id, data, expires_at, user_id, client_id)
		VALUES ('rt_del', '{}'::jsonb, now() + interval '1 hour', 'user_del', 'client_del')`)
	execSQL(t, `INSERT INTO oidc_grants (id, data, expires_at, user_id, client_id)
		VALUES ('gr_del', '{}'::jsonb, now() + interval '1 hour', 'user_del', 'client_del')`)
	execSQL(t, `INSERT INTO oidc_consents (user_id, client_id, scopes)
		VALUES ('user_del', 'client_del', ARRAY['openid'])`)
	execSQL(t, `INSERT INTO oidc_device_codes (id, data, expires_at, client_id)
		VALUES ('dc_del', '{}'::jsonb, now() + interval '1 hour', 'client_del')`)
	execSQL(t, `INSERT INTO oidc_sessions (id, data, expires_at, user_id)
		VALUES ('ses_del', '{}'::jsonb, now() + interval '1 hour', 'user_del')`)

	delActor := authActor("user_del", "")

	// Pending agent transfer job blocks deletion and preserves the user.
	execSQL(t, `INSERT INTO agent_history_jobs
		(id, status, type, agent_ids, session_ids, source_user_id, target_user_id, total_topics)
		VALUES ('job_pending', 'pending', 'transfer', '[]'::jsonb, '[]'::jsonb,
			'user_del', 'other_1', 0)`)
	if _, err := svc.DeleteUserProfile(ctx, delActor); err == nil {
		t.Fatalf("DeleteUserProfile succeeded with pending transfer job")
	} else {
		requireAuthErrorKind(t, err, app.ErrorKindFailedPrecondition)
	}
	var userCount int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE id = 'user_del'`).Scan(&userCount); err != nil || userCount != 1 {
		t.Fatalf("user after blocked delete = %d, %v", userCount, err)
	}
	execSQL(t, `DELETE FROM agent_history_jobs WHERE id = 'job_pending'`)

	deleted, err := svc.DeleteUserProfile(ctx, delActor)
	if err != nil || !deleted {
		t.Fatalf("DeleteUserProfile = %v, %v", deleted, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE id = 'user_del'`).Scan(&userCount); err != nil || userCount != 0 {
		t.Fatalf("user after delete = %d, %v", userCount, err)
	}

	// Share-visitor topic + message removed, creator topic survives.
	var topicCount int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM topics WHERE id = 'visitor_topic'`).Scan(&topicCount); err != nil || topicCount != 0 {
		t.Fatalf("visitor topic count = %d, %v", topicCount, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE id = 'msg_visitor'`).Scan(&topicCount); err != nil || topicCount != 0 {
		t.Fatalf("visitor message count = %d, %v", topicCount, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM topics WHERE id = 'creator_topic'`).Scan(&topicCount); err != nil || topicCount != 1 {
		t.Fatalf("creator topic count = %d, %v", topicCount, err)
	}

	// Personal channel removed, workspace channel survives with user_id NULL.
	var channelCount int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM channels WHERE id = 'c_personal'`).Scan(&channelCount); err != nil || channelCount != 0 {
		t.Fatalf("personal channel count = %d, %v", channelCount, err)
	}
	var workspaceChannelUser *string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM channels WHERE id = 'c_workspace'`).Scan(&workspaceChannelUser); err != nil || workspaceChannelUser != nil {
		t.Fatalf("workspace channel user = %v, %v", workspaceChannelUser, err)
	}
	var digestCount int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM channel_messages WHERE channel_id = 'c_workspace' AND kind = 'digest'`).Scan(&digestCount); err != nil || digestCount != 0 {
		t.Fatalf("digest count = %d, %v", digestCount, err)
	}
	var remainingMessageUser *string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM channel_messages WHERE channel_id = 'c_workspace' AND kind = 'text'`).Scan(&remainingMessageUser); err != nil || remainingMessageUser != nil {
		t.Fatalf("remaining message user = %v, %v", remainingMessageUser, err)
	}

	// Personal pools/labels/goals removed; workspace pools/labels survive.
	var count int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM agent_account_pools WHERE name = 'personal-pool'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("personal pool count = %d, %v", count, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM agent_account_pools WHERE name = 'workspace-pool'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("workspace pool count = %d, %v", count, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM task_labels WHERE name = 'personal-label'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("personal label count = %d, %v", count, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM task_labels WHERE name = 'workspace-label'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("workspace label count = %d, %v", count, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM goals WHERE id = 'goal_del'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("goal count = %d, %v", count, err)
	}

	// Environment cleanup: owned unbuilt environment removed; shared project
	// environment handed to the project owner.
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM environments WHERE id = '11111111-1111-1111-1111-111111111111'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("owned environment count = %d, %v", count, err)
	}
	var sharedEnvUser string
	if err := testDB.QueryRowContext(ctx, `SELECT user_id FROM environments WHERE id = '22222222-2222-2222-2222-222222222222'`).Scan(&sharedEnvUser); err != nil || sharedEnvUser != "creator_1" {
		t.Fatalf("shared environment owner = %q, %v", sharedEnvUser, err)
	}

	// Verifications heuristic cleanup: caller row removed, other row kept.
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM verifications WHERE id = 'ver_del'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("owned verification count = %d, %v", count, err)
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM verifications WHERE id = 'ver_other'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("other verification count = %d, %v", count, err)
	}

	// OIDC cascade: all client artifacts and user sessions gone.
	for _, table := range []string{
		"oidc_authorization_codes", "oidc_access_tokens", "oidc_refresh_tokens",
		"oidc_grants", "oidc_consents", "oidc_device_codes", "oidc_sessions",
	} {
		if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s count = %d, %v", table, count, err)
		}
	}
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM oidc_clients`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("oidc_clients count = %d, %v", count, err)
	}
}
