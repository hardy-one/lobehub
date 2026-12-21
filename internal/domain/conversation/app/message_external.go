package app

import (
	"context"
	"fmt"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

// ToolDispatchInput mirrors message.assertToolDispatch input.
type ToolDispatchInput struct {
	AgentID            string
	TopicID            *string
	Identifier         string
	APIName            string
	CredentialKeys     []string
	ExpectedDeviceID   *string
	AssistantMessageID *string
}

// TranslatePatch mirrors message.updateTranslate value.
type TranslatePatch struct {
	Content *string
	From    *string
	To      *string
	Clear   bool
}

// TTSPatch mirrors message.updateTTS value.
type TTSPatch struct {
	ContentMD5 *string
	File       *string
	Voice      *string
	Clear      bool
}

// RAGPatch mirrors message.updateMessageRAG value.
type RAGPatch struct {
	RAGQueryID string
	ChunkIDs   []string
}

// ExternalMessagePort groups Message operations that depend on services absent
// from the native data plane (model translation/TTS, embedding RAG writes,
// agent-runtime tool-dispatch replay, topic doctor and feature-flagged topic
// previews). Wiring a real implementation is deferred to Layer 4/5.
type ExternalMessagePort interface {
	UpdateMessageRAG(ctx context.Context, id string, patch RAGPatch) error
	UpdateTranslate(ctx context.Context, id string, patch TranslatePatch) error
	UpdateTTS(ctx context.Context, id string, patch TTSPatch) error
	AssertToolDispatch(ctx context.Context, input ToolDispatchInput) error
	DiagnoseTopic(ctx context.Context, agentID *string, topicID string) error
	RepairTopic(ctx context.Context, agentID *string, topicID string) error
	GetTopicPreviews(ctx context.Context, agentID, groupID *string, topicIDs []string) error
}

// FailClosedExternalMessagePort is the default port: every method fails closed
// with ErrExternalServiceUnavailable instead of pretending to implement an
// external-service dependency.
type FailClosedExternalMessagePort struct{}

func failClosed(op string) error {
	return fmt.Errorf("%w: %s requires an external service not available in the native data plane", store.ErrExternalServiceUnavailable, op)
}

func (FailClosedExternalMessagePort) UpdateMessageRAG(context.Context, string, RAGPatch) error {
	return failClosed("updateMessageRAG")
}

func (FailClosedExternalMessagePort) UpdateTranslate(context.Context, string, TranslatePatch) error {
	return failClosed("updateTranslate")
}

func (FailClosedExternalMessagePort) UpdateTTS(context.Context, string, TTSPatch) error {
	return failClosed("updateTTS")
}

func (FailClosedExternalMessagePort) AssertToolDispatch(context.Context, ToolDispatchInput) error {
	return failClosed("assertToolDispatch")
}

func (FailClosedExternalMessagePort) DiagnoseTopic(context.Context, *string, string) error {
	return failClosed("diagnoseTopic")
}

func (FailClosedExternalMessagePort) RepairTopic(context.Context, *string, string) error {
	return failClosed("repairTopic")
}

func (FailClosedExternalMessagePort) GetTopicPreviews(context.Context, *string, *string, []string) error {
	return failClosed("getTopicPreviews")
}

func (s *MessageService) externalPort() ExternalMessagePort {
	if s == nil || s.external == nil {
		return FailClosedExternalMessagePort{}
	}
	return s.external
}

// UpdateMessageRAG fails closed until an embedding/RAG port is wired.
func (s *MessageService) UpdateMessageRAG(ctx context.Context, id string, patch RAGPatch) error {
	return s.externalPort().UpdateMessageRAG(ctx, id, patch)
}

// UpdateTranslate fails closed until a model translation port is wired.
func (s *MessageService) UpdateTranslate(ctx context.Context, id string, patch TranslatePatch) error {
	return s.externalPort().UpdateTranslate(ctx, id, patch)
}

// UpdateTTS fails closed until a speech synthesis port is wired.
func (s *MessageService) UpdateTTS(ctx context.Context, id string, patch TTSPatch) error {
	return s.externalPort().UpdateTTS(ctx, id, patch)
}

// AssertToolDispatch fails closed until agent-runtime context replay is wired.
func (s *MessageService) AssertToolDispatch(ctx context.Context, input ToolDispatchInput) error {
	return s.externalPort().AssertToolDispatch(ctx, input)
}

// DiagnoseTopic fails closed until the topic doctor planner is ported.
func (s *MessageService) DiagnoseTopic(ctx context.Context, agentID *string, topicID string) error {
	return s.externalPort().DiagnoseTopic(ctx, agentID, topicID)
}

// RepairTopic fails closed until the topic doctor planner is ported.
func (s *MessageService) RepairTopic(ctx context.Context, agentID *string, topicID string) error {
	return s.externalPort().RepairTopic(ctx, agentID, topicID)
}

// GetTopicPreviews fails closed until the feature-flagged preview runtime and
// conversation-flow tail parser are wired.
func (s *MessageService) GetTopicPreviews(ctx context.Context, agentID, groupID *string, topicIDs []string) error {
	return s.externalPort().GetTopicPreviews(ctx, agentID, groupID, topicIDs)
}
