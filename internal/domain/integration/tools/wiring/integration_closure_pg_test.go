package wiring_test

import (
	"context"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func installFailTrigger(t *testing.T, table, functionName, triggerName, condition string) {
	t.Helper()
	execSQL(t, `CREATE OR REPLACE FUNCTION `+functionName+`() RETURNS trigger AS $$
		BEGIN
			IF `+condition+` THEN
				RAISE EXCEPTION 'forced failure for compensation test';
			END IF;
			RETURN NEW;
		END;
	$$ LANGUAGE plpgsql`)
	execSQL(t, `DROP TRIGGER IF EXISTS `+triggerName+` ON `+table)
	execSQL(t, `CREATE TRIGGER `+triggerName+` BEFORE INSERT ON `+table+
		` FOR EACH ROW EXECUTE FUNCTION `+functionName+`()`)
	t.Cleanup(func() {
		_, _ = pgtest.DB.ExecContext(context.Background(),
			`DROP TRIGGER IF EXISTS `+triggerName+` ON `+table)
		_, _ = pgtest.DB.ExecContext(context.Background(),
			`DROP FUNCTION IF EXISTS `+functionName+`()`)
	})
}

func TestGroupAgentBuilderCompensationRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	seedUser(t, aliceID)
	installFailTrigger(
		t, "chat_groups_agents", "fn_fail_supervisor_member", "trg_fail_supervisor_member",
		"NEW.role = 'supervisor'",
	)
	registry, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		Permissions: []string{
			tools.PermissionGroupAgentBuilderRead,
			tools.PermissionGroupAgentBuilderWrite,
		},
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.GroupAgentBuilderIdentifier,
		Action:     "createGroup",
		Arguments: mustJSONArgs(t, map[string]any{
			"title":      "Compensated Group",
			"supervisor": map[string]any{"title": "Compensated Supervisor"},
		}),
		Scope:    scope,
		Approved: true,
	})
	if err == nil {
		t.Fatal("createGroup succeeded despite failing supervisor membership trigger")
	}
	if got := queryCount(t, `SELECT count(*) FROM chat_groups WHERE title = 'Compensated Group'`); got != 0 {
		t.Fatalf("group rows after compensation = %d, want 0", got)
	}
	if got := queryCount(t, `SELECT count(*) FROM agents WHERE user_id = $1 AND title = 'Compensated Supervisor'`, aliceID); got != 0 {
		t.Fatalf("supervisor agent rows after compensation = %d, want 0", got)
	}
}

func TestNotebookCreateDocumentCompensationRealPG(t *testing.T) {
	seedContentWorkspaceWorld(t)
	installFailTrigger(
		t, "topic_documents", "fn_fail_notebook_topic_link", "trg_fail_notebook_topic_link",
		"NEW.topic_id = '"+contentTopicOne+"'",
	)
	registry, err := toolswiring.NewContentInteractionRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		TopicID:     contentTopicOne,
		TaskID:      contentTaskOne,
		Permissions: []string{tools.PermissionNotebookRead, tools.PermissionNotebookWrite},
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.NotebookIdentifier,
		Action:     "createDocument",
		Arguments: mustJSONArgs(t, map[string]any{
			"title":       "Compensated Notebook",
			"description": "Desc",
			"content":     "Body",
		}),
		Scope: scope,
	})
	if err == nil {
		t.Fatal("createDocument succeeded despite failing topic_documents trigger")
	}
	if got := queryCount(t, `SELECT count(*) FROM documents WHERE title = 'Compensated Notebook'`); got != 0 {
		t.Fatalf("compensated document rows = %d, want 0", got)
	}
	if got := queryCount(t, `SELECT count(*) FROM task_documents WHERE task_id = $1`, contentTaskOne); got != 0 {
		t.Fatalf("task_documents rows after compensation = %d, want 0", got)
	}
}

func TestPlanDocumentAssociationCompensationRealPG(t *testing.T) {
	resetTables(t)
	seedWorkspace(t, wsOne, aliceID)
	seedUser(t, aliceID)
	seedSecondBatchTopic(t, "tpc_plan_comp", aliceID, ptrString(wsOne), "")
	installFailTrigger(
		t, "topic_documents", "fn_fail_plan_topic_link", "trg_fail_plan_topic_link",
		"NEW.topic_id = 'tpc_plan_comp'",
	)
	registry, err := toolswiring.NewAllRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewAllRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		TopicID:     "tpc_plan_comp",
		Permissions: []string{tools.PermissionLobeAgentRead, tools.PermissionLobeAgentWrite},
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.LobeAgentIdentifier,
		Action:     "createPlan",
		Arguments: mustJSONArgs(t, map[string]any{
			"goal":        "Compensated plan",
			"description": "desc",
			"context":     "ctx",
		}),
		Scope:    scope,
		Approved: true,
	})
	if err == nil {
		t.Fatal("createPlan succeeded despite failing topic_documents trigger")
	}
	if got := queryCount(t, `SELECT count(*) FROM documents WHERE file_type = 'agent/plan' AND source = 'lobe-agent:tpc_plan_comp'`); got != 0 {
		t.Fatalf("compensated plan document rows = %d, want 0", got)
	}
}
