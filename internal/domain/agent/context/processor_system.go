package context

import (
	"strconv"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

// SystemRoleProcessor injects the base system role.
type SystemRoleProcessor struct{}

// Name implements Processor.
func (SystemRoleProcessor) Name() string { return ProcessorSystemRole }

// Process implements Processor.
func (SystemRoleProcessor) Process(ctx *PipelineContext) error {
	role := strings.TrimSpace(ctx.Input.SystemRole)
	if role == "" {
		return nil
	}
	if len(ctx.Messages) > 0 && ctx.Messages[0].Role == model.RoleSystem &&
		ctx.Messages[0].Content == ctx.Input.SystemRole {
		return nil
	}
	ctx.Messages = append([]model.Message{{
		Role:    model.RoleSystem,
		Content: ctx.Input.SystemRole,
	}}, ctx.Messages...)
	ctx.markInjected(1)
	return nil
}

// AgentDocumentsProcessor injects the resolved agent-documents index.
type AgentDocumentsProcessor struct{}

// Name implements Processor.
func (AgentDocumentsProcessor) Name() string { return ProcessorAgentDocuments }

// Process implements Processor.
func (AgentDocumentsProcessor) Process(ctx *PipelineContext) error {
	block := renderAgentDocuments(ctx.Input.AgentDocuments)
	if block == "" {
		return nil
	}
	appendSystemSection(ctx, block)
	ctx.markInjected(1)
	return nil
}

func renderAgentDocuments(documents []DocumentBlock) string {
	rendered := make([]string, 0, len(documents))
	for _, document := range documents {
		if strings.TrimSpace(document.Content) == "" && strings.TrimSpace(document.Title) == "" {
			continue
		}
		var builder strings.Builder
		builder.WriteString("<document")
		writeQuotedAttr(&builder, "id", document.ID)
		writeQuotedAttr(&builder, "title", document.Title)
		writeQuotedAttr(&builder, "path", document.Path)
		builder.WriteString(">\n")
		if document.Content != "" {
			builder.WriteString(document.Content)
			builder.WriteString("\n")
		}
		if len(document.Notes) > 0 {
			builder.WriteString("notes:\n")
			for _, note := range document.Notes {
				if strings.TrimSpace(note) == "" {
					continue
				}
				builder.WriteString("- ")
				builder.WriteString(note)
				builder.WriteString("\n")
			}
		}
		builder.WriteString("</document>")
		rendered = append(rendered, builder.String())
	}
	if len(rendered) == 0 {
		return ""
	}
	return "<agent_documents>\n" + strings.Join(rendered, "\n") + "\n</agent_documents>"
}

// MemoryRecallProcessor injects recalled user memory.
type MemoryRecallProcessor struct{}

// Name implements Processor.
func (MemoryRecallProcessor) Name() string { return ProcessorMemoryRecall }

// Process implements Processor.
func (MemoryRecallProcessor) Process(ctx *PipelineContext) error {
	block := renderMemories(ctx.Input.Memories)
	if block == "" {
		return nil
	}
	appendSystemSection(ctx, block)
	ctx.markInjected(1)
	return nil
}

func renderMemories(memories []MemoryBlock) string {
	lines := make([]string, 0, len(memories))
	for _, memory := range memories {
		content := strings.TrimSpace(memory.Content)
		if content == "" {
			continue
		}
		if strings.TrimSpace(memory.Kind) != "" {
			lines = append(lines, "- ["+strings.TrimSpace(memory.Kind)+"] "+content)
			continue
		}
		lines = append(lines, "- "+content)
	}
	if len(lines) == 0 {
		return ""
	}
	return "<user_memory>\n" + strings.Join(lines, "\n") + "\n</user_memory>"
}

// KnowledgeRAGProcessor injects retrieved knowledge chunks.
type KnowledgeRAGProcessor struct{}

// Name implements Processor.
func (KnowledgeRAGProcessor) Name() string { return ProcessorKnowledgeRAG }

// Process implements Processor.
func (KnowledgeRAGProcessor) Process(ctx *PipelineContext) error {
	block := renderKnowledge(ctx.Input.Knowledge)
	if block == "" {
		return nil
	}
	appendSystemSection(ctx, block)
	ctx.markInjected(1)
	return nil
}

func renderKnowledge(chunks []KnowledgeChunk) string {
	rendered := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		content := strings.TrimSpace(chunk.Content)
		if content == "" {
			continue
		}
		var builder strings.Builder
		builder.WriteString("<chunk")
		writeQuotedAttr(&builder, "id", chunk.ID)
		writeQuotedAttr(&builder, "source", chunk.Source)
		if chunk.Score > 0 {
			writeQuotedAttr(&builder, "score", strconv.FormatFloat(chunk.Score, 'f', 3, 64))
		}
		builder.WriteString(">\n")
		builder.WriteString(content)
		builder.WriteString("\n</chunk>")
		rendered = append(rendered, builder.String())
	}
	if len(rendered) == 0 {
		return ""
	}
	return "<knowledge_rag>\n" + strings.Join(rendered, "\n") + "\n</knowledge_rag>"
}

func appendSystemSection(ctx *PipelineContext, section string) {
	if strings.TrimSpace(section) == "" {
		return
	}
	if len(ctx.Messages) > 0 && ctx.Messages[0].Role == model.RoleSystem {
		if strings.TrimSpace(ctx.Messages[0].Content) == "" {
			ctx.Messages[0].Content = section
		} else {
			ctx.Messages[0].Content += "\n\n" + section
		}
		return
	}
	ctx.Messages = append([]model.Message{{
		Role:    model.RoleSystem,
		Content: section,
	}}, ctx.Messages...)
}

func writeQuotedAttr(builder *strings.Builder, name, value string) {
	if value == "" {
		return
	}
	builder.WriteString(" ")
	builder.WriteString(name)
	builder.WriteString("=")
	builder.WriteString(strconv.Quote(value))
}
