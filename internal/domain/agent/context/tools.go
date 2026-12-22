package context

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"
)

func resolveTools(input Input) []model.ToolManifest {
	allowed := make(map[string]struct{}, len(input.AllowedToolNames))
	for _, name := range input.AllowedToolNames {
		if name != "" {
			allowed[name] = struct{}{}
		}
	}
	disabled := make(map[string]struct{}, len(input.DisabledPluginIDs))
	for _, id := range input.DisabledPluginIDs {
		if id != "" {
			disabled[id] = struct{}{}
		}
	}

	seen := make(map[string]struct{}, len(input.ToolManifests))
	resolved := make([]model.ToolManifest, 0, len(input.ToolManifests))
	for _, manifest := range input.ToolManifests {
		if _, blocked := disabled[manifest.Identifier]; blocked {
			continue
		}
		if len(allowed) > 0 {
			_, identifierOK := allowed[manifest.Identifier]
			_, apiOK := allowed[manifest.APIName]
			_, fullOK := allowed[manifest.FullName()]
			if !identifierOK && !apiOK && !fullOK {
				continue
			}
		}
		key := manifest.FullName()
		if key == "" {
			continue
		}
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		cloned := manifest
		if manifest.Parameters != nil {
			cloned.Parameters = append(json.RawMessage(nil), manifest.Parameters...)
		}
		resolved = append(resolved, cloned)
	}
	return resolved
}

func renderToolManifests(manifests []model.ToolManifest) string {
	if len(manifests) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString("<tool_manifests>\n")
	for _, manifest := range manifests {
		name := manifest.FullName()
		builder.WriteString("- ")
		builder.WriteString(name)
		if manifest.Name != "" && manifest.Name != name {
			builder.WriteString(" (")
			builder.WriteString(manifest.Name)
			builder.WriteString(")")
		}
		if manifest.Description != "" {
			builder.WriteString(": ")
			builder.WriteString(manifest.Description)
		}
		if manifest.RequiresApproval {
			builder.WriteString(" [requires approval]")
		}
		if manifest.MaxCallsPerOperation > 0 {
			builder.WriteString(" [max calls: ")
			builder.WriteString(strconv.Itoa(manifest.MaxCallsPerOperation))
			builder.WriteString("]")
		}
		builder.WriteString("\n")
		if len(manifest.Parameters) > 0 {
			if compact := compactJSON(manifest.Parameters); compact != "" {
				builder.WriteString("  parameters: ")
				builder.WriteString(compact)
				builder.WriteString("\n")
			}
		}
	}
	builder.WriteString("</tool_manifests>")
	return builder.String()
}

func compactJSON(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, trimmed); err != nil {
		return string(trimmed)
	}
	return buffer.String()
}

func projectedToolTokens(tokenizer TokenCounter, input Input) int {
	if tokenizer == nil {
		tokenizer = DefaultTokenCounter{}
	}
	if input.ForceFinish {
		prompt := strings.TrimSpace(input.ForceFinishPrompt)
		if prompt == "" {
			prompt = DefaultForceFinishPrompt
		}
		return tokenizer.CountText("<force_finish>\n" + prompt + "\n</force_finish>")
	}
	return tokenizer.CountText(renderToolManifests(resolveTools(input)))
}
