package wiring_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/tools"
	toolswiring "github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring"
)

func seedVerifyRun(
	t *testing.T,
	runID, userID, workspaceID, operationID string,
	plan []map[string]any,
) {
	t.Helper()
	var workspace any
	if workspaceID != "" {
		workspace = workspaceID
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatalf("marshal verify plan: %v", err)
	}
	execSQL(t, `INSERT INTO verify_runs (
			id, user_id, workspace_id, operation_id, title, plan,
			plan_confirmed_at, status
		) VALUES ($1::uuid, $2, $3, $4, 'Verify policy', $5::jsonb, now(), 'verifying')`,
		runID, userID, workspace, operationID, string(encoded))
}

func seedVerifyCheckResult(
	t *testing.T,
	runID, userID, workspaceID, operationID, checkItemID, title, status string,
	index int,
) {
	t.Helper()
	var workspace any
	if workspaceID != "" {
		workspace = workspaceID
	}
	execSQL(t, `INSERT INTO verify_check_results (
			operation_id, user_id, workspace_id, check_item_id, check_item_title,
			required, check_item_index, verifier_type, status, verify_run_id
		) VALUES ($1, $2, $3, $4, $5, true, $6, 'manual', $7, $8::uuid)`,
		operationID, userID, workspace, checkItemID, title, index, status, runID)
}

func TestVerifyToolRealPG(t *testing.T) {
	seedContentWorkspaceWorld(t)
	seedContentOperation(t, contentParentOp, aliceID, wsOne, agentOneID, "", contentTaskOne, contentTopicOne)
	seedContentOperation(t, contentChildOp, aliceID, wsOne, agentOneID, contentParentOp, contentTaskOne, contentTopicOne)
	seedContentOperation(t, "op_content_no_run", aliceID, wsOne, agentOneID, "", "", contentTopicOne)
	runID := "22222222-2222-4222-8222-222222222222"
	seedVerifyRun(t, runID, aliceID, wsOne, contentParentOp, []map[string]any{
		{"id": "c1", "index": 0, "title": "Build passes", "required": true, "verifierType": "manual"},
		{"id": "c2", "index": 1, "title": "Tests pass", "required": true, "verifierType": "manual"},
	})
	seedVerifyCheckResult(t, runID, aliceID, wsOne, contentParentOp, "c1", "Build passes", "pending", 0)
	seedVerifyCheckResult(t, runID, aliceID, wsOne, contentParentOp, "c2", "Tests pass", "pending", 1)

	registry, err := toolswiring.NewContentInteractionRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		OperationID: contentChildOp,
		Permissions: []string{tools.PermissionVerifySubmit},
	}
	first := executeToolOK(t, registry, tools.Call{
		Identifier: tools.VerifyIdentifier,
		Action:     "submitVerifyResult",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId":     "c1",
			"verdict":         "passed",
			"evidence":        "go test ./...",
			"reasoning":       "all green",
			"counterEvidence": "none",
			"limitation":      "none",
			"suggestion":      "",
		}),
		Scope: scope,
	})
	firstOutput := contentOutputMap(t, first)
	if firstOutput["status"] != "passed" || firstOutput["verdict"] != "passed" {
		t.Fatalf("verify output = %#v", firstOutput)
	}
	var checkStatus, verdict, toulmin string
	if err := pgtest.DB.QueryRow(`
		SELECT status, verdict, toulmin::text
		FROM verify_check_results
		WHERE verify_run_id = $1::uuid AND check_item_id = 'c1'`, runID,
	).Scan(&checkStatus, &verdict, &toulmin); err != nil {
		t.Fatalf("query check result: %v", err)
	}
	if checkStatus != "passed" || verdict != "passed" ||
		!strings.Contains(toulmin, "go test ./...") ||
		!strings.Contains(toulmin, "all green") {
		t.Fatalf("check result = %s/%s/%s", checkStatus, verdict, toulmin)
	}
	var runStatus, operationVerifyStatus string
	if err := pgtest.DB.QueryRow(`
		SELECT status FROM verify_runs WHERE id = $1::uuid`, runID,
	).Scan(&runStatus); err != nil {
		t.Fatalf("query verify run: %v", err)
	}
	if err := pgtest.DB.QueryRow(`
		SELECT COALESCE(verify_status, '') FROM agent_operations WHERE id = $1`, contentParentOp,
	).Scan(&operationVerifyStatus); err != nil {
		t.Fatalf("query operation verify status: %v", err)
	}
	if runStatus != "verifying" || operationVerifyStatus != "verifying" {
		t.Fatalf("rollup after first verdict = run:%s op:%s, want verifying", runStatus, operationVerifyStatus)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.VerifyIdentifier,
		Action:     "submitVerifyResult",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "c2",
			"verdict":     "failed",
			"evidence":    "unit test failed",
			"reasoning":   "exit code 1",
			"suggestion":  "fix the failing test",
		}),
		Scope: scope,
	})
	if err := pgtest.DB.QueryRow(`
		SELECT status FROM verify_runs WHERE id = $1::uuid`, runID,
	).Scan(&runStatus); err != nil {
		t.Fatalf("query verify run: %v", err)
	}
	if err := pgtest.DB.QueryRow(`
		SELECT COALESCE(verify_status, '') FROM agent_operations WHERE id = $1`, contentParentOp,
	).Scan(&operationVerifyStatus); err != nil {
		t.Fatalf("query operation verify status: %v", err)
	}
	if runStatus != "failed" || operationVerifyStatus != "failed" {
		t.Fatalf("rollup after failed verdict = run:%s op:%s, want failed", runStatus, operationVerifyStatus)
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.VerifyIdentifier,
		Action:     "submitVerifyResult",
		Arguments:  mustJSONArgs(t, map[string]any{"checkItemId": "missing", "verdict": "passed"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.VerifyIdentifier,
		Action:     "submitVerifyResult",
		Arguments:  mustJSONArgs(t, map[string]any{"checkItemId": "c1", "verdict": "passed"}),
		Scope: tools.Scope{
			UserID: aliceID, WorkspaceID: wsOne, OperationID: "op_content_no_run",
			Permissions: []string{tools.PermissionVerifySubmit},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.VerifyIdentifier,
		Action:     "submitVerifyResult",
		Arguments:  mustJSONArgs(t, map[string]any{"checkItemId": "c1", "verdict": "passed"}),
		Scope: tools.Scope{
			UserID: daveID, WorkspaceID: wsTwo, OperationID: contentParentOp,
			Permissions: []string{tools.PermissionVerifySubmit},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.VerifyIdentifier,
		Action:     "submitVerifyResult",
		Arguments:  mustJSONArgs(t, map[string]any{"checkItemId": "c1", "verdict": "maybe"}),
		Scope:      scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.VerifyIdentifier,
		Action:     "submitVerifyResult",
		Arguments:  mustJSONArgs(t, map[string]any{"checkItemId": "c1", "verdict": "passed"}),
		Scope:      tools.Scope{UserID: aliceID, WorkspaceID: wsOne, Permissions: []string{tools.PermissionVerifySubmit}},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.VerifyIdentifier,
		Action:     "submitVerifyResult",
		Arguments:  mustJSONArgs(t, map[string]any{"checkItemId": "c1", "verdict": "passed"}),
		Scope:      tools.Scope{UserID: aliceID, WorkspaceID: wsOne, OperationID: contentChildOp},
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
}

func TestAcceptanceEvidenceToolRealPG(t *testing.T) {
	seedContentWorkspaceWorld(t)
	seedContentOperation(t, contentOperation, aliceID, wsOne, agentOneID, "", contentTaskOne, contentTopicOne)
	seedContentOperation(t, "op_content_no_run", aliceID, wsOne, agentOneID, "", "", contentTopicOne)
	seedFile(t, "file_content_evidence", "evidence.png", aliceID, ptrString(wsOne), "public")
	seedDocument(t, "docs_content_accept", "Evidence doc", "evidence body", aliceID, wsOne, "", "")
	seedDocument(t, "docs_content_other", "Other workspace doc", "secret", daveID, wsTwo, "", "")
	runID := "33333333-3333-4333-8333-333333333333"
	seedVerifyRun(t, runID, aliceID, wsOne, contentOperation, []map[string]any{
		{
			"id": "c1", "index": 0, "title": "Works", "required": true, "verifierType": "manual",
			"verifierConfig": map[string]any{
				"requiredEvidence": []any{
					map[string]any{"type": "text", "hint": "observed result"},
					map[string]any{"type": "screenshot"},
				},
			},
		},
		{"id": "c2", "index": 1, "title": "Documented", "required": true, "verifierType": "manual"},
	})
	registry, err := toolswiring.NewContentInteractionRegistry(pgtest.DB)
	if err != nil {
		t.Fatalf("NewContentInteractionRegistry: %v", err)
	}
	scope := tools.Scope{
		UserID:      aliceID,
		WorkspaceID: wsOne,
		OperationID: contentOperation,
		Permissions: []string{
			tools.PermissionAcceptanceEvidenceRead,
			tools.PermissionAcceptanceEvidenceWrite,
		},
	}

	listed := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "listCriteria",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      scope,
	})
	criteria := contentOutputMap(t, listed)["criteria"].([]any)
	if len(criteria) != 2 {
		t.Fatalf("criteria = %#v", criteria)
	}
	firstCriterion := criteria[0].(map[string]any)
	if firstCriterion["id"] != "c1" || firstCriterion["submittedEvidence"].(float64) != 0 {
		t.Fatalf("criterion c1 = %#v", firstCriterion)
	}
	required := firstCriterion["requiredEvidence"].([]any)
	if len(required) != 2 {
		t.Fatalf("requiredEvidence = %#v", required)
	}

	submitted := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "submitEvidence",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "c1",
			"evidence": []any{
				map[string]any{"type": "text", "content": "observed output", "description": "terminal"},
				map[string]any{"type": "screenshot", "fileId": "file_content_evidence"},
			},
		}),
		Scope: scope,
	})
	if contentOutputMap(t, submitted)["recorded"].(float64) != 2 {
		t.Fatalf("submit output = %#v", submitted.Output)
	}
	if count := queryCount(t, `SELECT count(*) FROM verify_check_results WHERE verify_run_id = $1::uuid AND check_item_id = 'c1'`, runID); count != 1 {
		t.Fatalf("check result rows = %d, want 1", count)
	}
	if count := queryCount(t, `
		SELECT count(*) FROM verify_evidence ve
		INNER JOIN verify_check_results vcr ON vcr.id = ve.check_result_id
		WHERE vcr.verify_run_id = $1::uuid AND vcr.check_item_id = 'c1'`, runID); count != 2 {
		t.Fatalf("evidence rows = %d, want 2", count)
	}
	var fileEvidenceID string
	if err := pgtest.DB.QueryRow(`
		SELECT ve.id::text FROM verify_evidence ve
		INNER JOIN verify_check_results vcr ON vcr.id = ve.check_result_id
		WHERE vcr.verify_run_id = $1::uuid AND ve.file_id = 'file_content_evidence'`, runID,
	).Scan(&fileEvidenceID); err != nil {
		t.Fatalf("query file evidence: %v", err)
	}

	executeToolOK(t, registry, tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "submitEvidence",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "c1",
			"evidence": []any{
				map[string]any{"type": "text", "documentId": "docs_content_accept"},
			},
		}),
		Scope: scope,
	})
	if count := queryCount(t, `
		SELECT count(*) FROM verify_evidence ve
		INNER JOIN verify_check_results vcr ON vcr.id = ve.check_result_id
		WHERE vcr.verify_run_id = $1::uuid AND vcr.check_item_id = 'c1'`, runID); count != 3 {
		t.Fatalf("evidence rows after document = %d, want 3", count)
	}
	listedAgain := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "listCriteria",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope:      scope,
	})
	_ = listedAgain
	if contentOutputMap(t, listedAgain)["criteria"].([]any)[0].(map[string]any)["submittedEvidence"].(float64) != 3 {
		t.Fatalf("listed criteria after evidence = %#v", listedAgain.Output)
	}

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "submitEvidence",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "c1",
			"evidence":    []any{map[string]any{"type": "screenshot", "fileId": "file_missing"}},
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "submitEvidence",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "c1",
			"evidence":    []any{map[string]any{"type": "text", "documentId": "docs_content_other"}},
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "submitEvidence",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "missing", "evidence": []any{map[string]any{"type": "text", "content": "x"}},
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "submitEvidence",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "c1",
			"evidence":    []any{map[string]any{"type": "screenshot", "content": "no file"}},
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "submitEvidence",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "c1",
			"evidence": []any{map[string]any{
				"type": "text", "content": "x", "documentId": "docs_content_accept", "fileId": "file_content_evidence",
			}},
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeInvalidArguments)

	disputed := executeToolOK(t, registry, tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "disputeCriterion",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "c1",
			"kind":        "missed_evidence",
			"reason":      "Evidence already submitted.",
			"evidenceIds": []any{fileEvidenceID},
		}),
		Scope: scope,
	})
	if contentOutputMap(t, disputed)["success"] != true {
		t.Fatalf("dispute output = %#v", disputed.Output)
	}
	if count := queryCount(t, `
		SELECT count(*) FROM verify_check_results
		WHERE verify_run_id = $1::uuid AND check_item_id = 'c1'
			AND metadata->'dispute'->>'kind' = 'missed_evidence'`, runID); count != 1 {
		t.Fatalf("dispute metadata rows = %d, want 1", count)
	}
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "disputeCriterion",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "c1",
			"kind":        "invalid_criterion",
			"reason":      "Criterion is wrong.",
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "disputeCriterion",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "c1",
			"kind":        "missed_evidence",
			"reason":      "Point at foreign evidence.",
			"evidenceIds": []any{"44444444-4444-4444-8444-444444444444"},
		}),
		Scope: scope,
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)

	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "listCriteria",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope: tools.Scope{
			UserID: aliceID, WorkspaceID: wsOne, OperationID: "op_content_no_run",
			Permissions: []string{tools.PermissionAcceptanceEvidenceRead},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "listCriteria",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope: tools.Scope{
			UserID: daveID, WorkspaceID: wsTwo, OperationID: contentOperation,
			Permissions: []string{tools.PermissionAcceptanceEvidenceRead},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeNotFound)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "submitEvidence",
		Arguments: mustJSONArgs(t, map[string]any{
			"checkItemId": "c1",
			"evidence":    []any{map[string]any{"type": "text", "content": "x"}},
		}),
		Scope: tools.Scope{
			UserID: aliceID, WorkspaceID: wsOne, OperationID: contentOperation,
			Permissions: []string{tools.PermissionAcceptanceEvidenceRead},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodePermissionDenied)
	_, err = registry.Execute(context.Background(), tools.Call{
		Identifier: tools.AcceptanceEvidenceIdentifier,
		Action:     "listCriteria",
		Arguments:  mustJSONArgs(t, map[string]any{}),
		Scope: tools.Scope{
			UserID: aliceID, WorkspaceID: wsOne,
			Permissions: []string{tools.PermissionAcceptanceEvidenceRead},
		},
	})
	requireToolErrorCode(t, err, tools.ErrorCodeFailedPrecondition)
}
