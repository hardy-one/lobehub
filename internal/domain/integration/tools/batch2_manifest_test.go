package tools

import (
	"sort"
	"testing"
)

func TestSecondBatchManifestActionCoverage(t *testing.T) {
	registry, err := NewBuiltinRegistry(stubBuiltinDeps())
	if err != nil {
		t.Fatalf("NewBuiltinRegistry: %v", err)
	}
	expected := map[string][]string{
		WorkIdentifier:                  {"createWork", "updateWork", "deleteWork"},
		AgentBuilderIdentifier:          {"getAvailableModels", "searchMarketTools", "installPlugin", "updateConfig", "updatePrompt"},
		AgentDocumentsIdentifier:        {"createDocument", "readDocument", "replaceDocumentContent", "modifyNodes", "removeDocument", "renameDocument", "copyDocument", "createFolder", "moveDocuments", "listDocuments", "updateLoadRule"},
		AgentManagementIdentifier:       {"createAgent", "updateAgent", "deleteAgent", "getAgentDetail", "duplicateAgent", "installPlugin", "searchMarketTools", "updatePrompt", "searchAgent", "callAgent"},
		AgentSignalReviewIdentifier:     {"listManagedSkills", "getManagedSkill", "writeMemory", "createSkillIfAbsent", "replaceSkillContentCAS", "listSelfReviewProposals", "readSelfReviewProposal", "createSelfReviewProposal", "refreshSelfReviewProposal", "supersedeSelfReviewProposal", "closeSelfReviewProposal", "recordSelfReviewIdea"},
		AgentSignalReflectionIdentifier: {"listManagedSkills", "getManagedSkill", "writeMemory", "createSkillIfAbsent", "replaceSkillContentCAS", "recordReflectionIdea", "recordSelfFeedbackIntent"},
		AgentSignalFeedbackIdentifier:   {"listManagedSkills", "getManagedSkill", "writeMemory", "createSkillIfAbsent", "replaceSkillContentCAS", "recordReflectionIdea", "recordSelfFeedbackIntent"},
		AgentSignalSkillMgrIdentifier:   {"listManagedSkills", "getManagedSkill", "createSkillIfAbsent", "replaceSkillContentCAS"},
		GroupAgentBuilderIdentifier:     {"getAgentInfo", "searchAgent", "createAgent", "createGroup", "batchCreateAgents", "inviteAgent", "removeAgent", "getAvailableModels", "searchMarketTools", "installPlugin", "updateConfig", "updateAgentPrompt", "updateGroup", "updateGroupPrompt"},
		GroupManagementIdentifier:       {"speak", "broadcast", "executeAgentTask", "executeAgentTasks", "vote"},
		LobeAgentIdentifier:             {"analyzeMedia", "createPlan", "updatePlan", "createTodos", "updateTodos", "clearTodos", "askUserQuestion", "callSubAgent", "cancelSubAgent", "vent"},
		SkillsIdentifier:                {"activateSkill", "readReference", "runCommand", "getCommandOutput", "execScript", "exportFile", "listSkills", "getSkill", "createSkill", "updateSkill"},
		SkillStoreIdentifier:            {"searchSkill", "importFromMarket", "importSkill"},
		SkillMaintainerIdentifier:       {"listSkills", "getSkill", "createSkill", "replaceSkillIndex", "renameSkill"},
		ProjectIdentifier:               {"listRunners", "getEnvironment", "updateEnvironment", "addRunner", "removeRunner", "reorderRunners", "switchRunner", "switchToPersonalDevice"},
	}
	for identifier, wantNames := range expected {
		_, manifest, ok := registry.Lookup(identifier)
		if !ok {
			t.Fatalf("missing manifest %s", identifier)
		}
		gotNames := make([]string, 0, len(manifest.Actions))
		for _, action := range manifest.Actions {
			gotNames = append(gotNames, action.Name)
		}
		sort.Strings(gotNames)
		sort.Strings(wantNames)
		if len(gotNames) != len(wantNames) {
			t.Fatalf("%s actions = %v, want %v", identifier, gotNames, wantNames)
		}
		for i := range wantNames {
			if gotNames[i] != wantNames[i] {
				t.Fatalf("%s actions = %v, want %v", identifier, gotNames, wantNames)
			}
		}
	}
}

func TestSecondBatchApprovalAndUnsupportedContracts(t *testing.T) {
	registry, err := NewBuiltinRegistry(stubBuiltinDeps())
	if err != nil {
		t.Fatalf("NewBuiltinRegistry: %v", err)
	}
	approvalCases := []struct {
		identifier string
		action     string
		mode       string
		kind       string
	}{
		{AgentBuilderIdentifier, "installPlugin", InterventionAlways, "plugin_install"},
		{AgentManagementIdentifier, "deleteAgent", InterventionRequired, "agent_delete"},
		{AgentManagementIdentifier, "installPlugin", InterventionAlways, "plugin_install"},
		{AgentDocumentsIdentifier, "createDocument", InterventionNever, ""},
		{AgentSignalReviewIdentifier, "createSelfReviewProposal", InterventionNever, ""},
		{GroupAgentBuilderIdentifier, "createAgent", InterventionRequired, "agent_create"},
		{GroupAgentBuilderIdentifier, "createGroup", InterventionRequired, "group_create"},
		{GroupAgentBuilderIdentifier, "installPlugin", InterventionAlways, "plugin_install"},
		{GroupManagementIdentifier, "executeAgentTask", InterventionRequired, "task_execution"},
		{LobeAgentIdentifier, "createPlan", InterventionRequired, "plan_create"},
		{LobeAgentIdentifier, "askUserQuestion", InterventionAlways, "user_question"},
		{SkillsIdentifier, "runCommand", InterventionRequired, "command_execution"},
		{SkillsIdentifier, "execScript", InterventionRequired, "skill_script_execution"},
		{SkillStoreIdentifier, "importFromMarket", InterventionRequired, "skill_install"},
		{ProjectIdentifier, "addRunner", InterventionRequired, "project_change"},
	}
	for _, tc := range approvalCases {
		_, manifest, ok := registry.Lookup(tc.identifier)
		if !ok {
			t.Fatalf("missing manifest %s", tc.identifier)
		}
		action, ok := manifest.Action(tc.action)
		if !ok {
			t.Fatalf("%s missing action %s", tc.identifier, tc.action)
		}
		if action.Intervention.Mode != tc.mode || action.Intervention.Type != tc.kind {
			t.Fatalf("%s.%s intervention = %#v, want %s/%s",
				tc.identifier, tc.action, action.Intervention, tc.mode, tc.kind)
		}
	}
	if _, _, ok := registry.Lookup(AgentSignalSkillMgrIdentifier); !ok {
		t.Fatal("missing skill-management manifest")
	}
	_, manifest, _ := registry.Lookup(AgentSignalSkillMgrIdentifier)
	if _, ok := manifest.Action("writeMemory"); ok {
		t.Fatal("skill-management mode must not expose writeMemory")
	}
}
