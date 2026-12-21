package api_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func TestExtraMessageRPCMissingActorUnauthenticated(t *testing.T) {
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, nil)
	rpcs := []string{
		"AddFilesToMessage", "BatchMutate", "UpdateMessagePlugin", "UpdatePluginState", "UpdatePluginError",
		"UpdateToolMessage", "UpdateToolArguments", "UpdateMessageGroupMetadata", "UpdateMessageRAG",
		"UpdateTranslate", "UpdateTTS", "AssertToolDispatch", "DiagnoseTopic", "RepairTopic", "GetTopicPreviews",
		"GetMessagesByCursor", "ListAll", "Count", "CountByTopic", "CountWords", "TopicStats", "RankModels",
		"GetHeatmaps", "GetTokenHeatmaps", "GetReasonings", "GetMessageOrigin", "GetToolResultPayload",
		"GetToolResultPayloads", "GetInterventionSnapshot", "SearchInTopic", "SearchMessages", "SearchByKeyword",
		"RemoveMessageQuery", "RemoveMessagesByAssistant", "RemoveMessagesByGroup", "CreateCompressionGroup",
		"FinalizeCompression", "CancelCompression", "GetCompressedGroupMembers",
	}
	httpClient := &http.Client{}
	for _, rpc := range rpcs {
		t.Run(rpc, func(t *testing.T) {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost,
				server.url+"/lobehub.v1.conversation.ConversationService/"+rpc,
				strings.NewReader("{}"))
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := httpClient.Do(req)
			if err != nil {
				t.Fatalf("call: %v", err)
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), "authentication required") {
				t.Fatalf("status=%d body=%s", resp.StatusCode, string(body))
			}
		})
	}
}

func TestExtraMessageExternalRPCsFailClosed(t *testing.T) {
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	client := server.client
	calls := map[string]func() error{
		"UpdateMessageRAG": func() error {
			_, err := client.UpdateMessageRAG(ctx, connect.NewRequest(&conversationv1.UpdateMessageRAGRequest{Id: "msg_x"}))
			return err
		},
		"UpdateTranslate": func() error {
			_, err := client.UpdateTranslate(ctx, connect.NewRequest(&conversationv1.UpdateTranslateRequest{Id: "msg_x", To: strPtr("zh")}))
			return err
		},
		"UpdateTTS": func() error {
			_, err := client.UpdateTTS(ctx, connect.NewRequest(&conversationv1.UpdateTTSRequest{Id: "msg_x", Voice: strPtr("v")}))
			return err
		},
		"AssertToolDispatch": func() error {
			_, err := client.AssertToolDispatch(ctx, connect.NewRequest(&conversationv1.AssertToolDispatchRequest{AgentId: "agt_x", Identifier: "i", ApiName: "a"}))
			return err
		},
		"DiagnoseTopic": func() error {
			_, err := client.DiagnoseTopic(ctx, connect.NewRequest(&conversationv1.DiagnoseTopicRequest{TopicId: "tpc_x"}))
			return err
		},
		"RepairTopic": func() error {
			_, err := client.RepairTopic(ctx, connect.NewRequest(&conversationv1.RepairTopicRequest{TopicId: "tpc_x"}))
			return err
		},
		"GetTopicPreviews": func() error {
			_, err := client.GetTopicPreviews(ctx, connect.NewRequest(&conversationv1.GetTopicPreviewsRequest{TopicIds: []string{"tpc_x"}}))
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			connectErr := requireCode(t, call(), connect.CodeUnimplemented)
			if !strings.Contains(connectErr.Message(), "external service") {
				t.Fatalf("message = %q", connectErr.Message())
			}
		})
	}
}
