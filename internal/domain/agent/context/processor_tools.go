package context

import "strings"

// ToolManifestInjectProcessor resolves and injects offered tool manifests.
// Under forceFinish it strips tools and appends the summary-only instruction.
type ToolManifestInjectProcessor struct{}

// Name implements Processor.
func (ToolManifestInjectProcessor) Name() string { return ProcessorToolManifestInject }

// Process implements Processor.
func (ToolManifestInjectProcessor) Process(ctx *PipelineContext) error {
	if ctx.Input.ForceFinish {
		ctx.Tools = nil
		prompt := strings.TrimSpace(ctx.Input.ForceFinishPrompt)
		if prompt == "" {
			prompt = DefaultForceFinishPrompt
		}
		appendSystemSection(ctx, "<force_finish>\n"+prompt+"\n</force_finish>")
		ctx.SetMetadata("toolsStrippedByForceFinish", true)
		ctx.toolPromptInjected = true
		ctx.markInjected(1)
		return nil
	}

	resolved := resolveTools(ctx.Input)
	ctx.Tools = resolved
	block := renderToolManifests(resolved)
	ctx.toolPromptInjected = true
	if block == "" {
		return nil
	}
	appendSystemSection(ctx, block)
	ctx.markInjected(len(resolved))
	return nil
}
