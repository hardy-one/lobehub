import {
  type ContextEngineeringResult,
  type ContextSnapshot,
  runContextEngineering,
} from '@lobechat/mecha';

import { type ServerMessagesEngineParams, type ServerUserMemoryConfig } from './types';

/**
 * Project the server's user-memory envelope into the context-engine world.
 *
 * The envelope's `enabled` is the run's memory gate, and it is checked last on purpose: a run whose
 * memory is switched off must inject neither half, even when a producer handed both over. The
 * personality profile is part of the creator's personal context, and a share visitor without
 * `allowReadMemory` runs as the creator (`resolveRunSettings` folds that gate into
 * `globalMemoryEnabled: false`), so this is a privacy boundary rather than a rendering preference.
 */
const toUserMemoryWorld = (userMemory?: ServerUserMemoryConfig) => {
  const allowed = userMemory?.enabled !== false;
  const memories = allowed ? userMemory?.memories : undefined;
  const personality = allowed ? userMemory?.personality : undefined;

  if (!memories && !personality) return undefined;

  return { enabled: allowed, fetchedAt: userMemory?.fetchedAt, memories, personality };
};

/**
 * Shape the server's per-step gathering into the host-agnostic context
 * snapshot. The assembly itself (engine parameters, placeholder generators,
 * page-agent gating) lives in `@lobechat/mecha` and is shared with the client.
 */
export const toContextSnapshot = ({
  additionalContexts,
  contextReplay,
  additionalVariables,
  agentAccountContext,
  agentBuilderContext,
  agentDocumentChanges,
  agentDocuments,
  agentGroup,
  agentIdentity,
  agentManagementContext,
  attachmentPreviewFileIds,
  botPlatformContext,
  capabilities,
  connectorOwnershipNote,
  discordContext,
  documentReferences,
  enableAgentMode,
  enableExpertise,
  enableMcpAppContext,
  enableHistoryCount,
  enableStaleToolResultTrim,
  enableTimeReminder,
  evalContext,
  expertise,
  forceFinish,
  formatHistorySummary,
  groupAgentBuilderContext,
  historyCount,
  historySummary,
  initialContext,
  inlineVisuals,
  inputTemplate,
  knowledge,
  messages = [],
  model,
  modelDisplayName,
  modelKnowledgeCutoff,
  planTodo,
  projectInstructions,
  provider,
  revokedDocumentReads,
  runtimePrompt,
  sandboxChanges,
  skillChanges,
  skillsConfig,
  systemRole,
  toolDiscoveryConfig,
  toolsConfig,
  topicReferences,
  userMemory,
  userTimezone,
  workspaceContext,
}: ServerMessagesEngineParams): ContextSnapshot => ({
  agent: {
    documentChanges: agentDocumentChanges,
    documents: agentDocuments,
    enableHistoryCount,
    enableStaleToolResultTrim,
    historyCount,
    identity: agentIdentity,
    inputTemplate,
    knowledge: { fileContents: knowledge?.fileContents, knowledgeBases: knowledge?.knowledgeBases },
    revokedDocumentReads,
    systemRole,
  },
  // Server-side file access URLs resolve to stable file-proxy URLs in production.
  fileContext: { enabled: true, includeFileUrl: true, previewFileIds: attachmentPreviewFileIds },
  model: {
    capabilities: {
      isCanUseAudio: capabilities?.isCanUseAudio,
      isCanUseFC: capabilities?.isCanUseFC,
      isCanUseVideo: capabilities?.isCanUseVideo,
      isCanUseVision: capabilities?.isCanUseVision,
    },
    displayName: modelDisplayName,
    knowledgeCutoff: modelKnowledgeCutoff,
    model,
    provider,
  },
  run: {
    contextReplay,
    additionalContexts,
    enableAgentMode,
    enableExpertise,
    enableMcpAppContext,
    enableTimeReminder,
    expertise,
    forceFinish,
    formatHistorySummary,
    historySummary,
    initialContext,
    messages,
  },
  step: {
    agentAccountContext,
    agentBuilderContext,
    agentManagementContext,
    documentReferences,
    groupAgentBuilderContext,
    planTodo,
    topicReferences,
    workspaceContext,
  },
  tools: {
    disabledToolIdentifiers: toolsConfig?.disabledToolIdentifiers,
    enabledSkills: skillsConfig?.enabledSkills,
    enabledToolIds: toolsConfig?.tools,
    manifests: toolsConfig?.manifests,
    sandboxChanges,
    skillChanges,
    toolDiscoveryConfig,
  },
  variables: additionalVariables,
  world: {
    botPlatformContext,
    connectorOwnershipNote,
    discordContext,
    evalContext,
    group: agentGroup,
    inlineVisuals,
    projectInstructions,
    runtimePrompt,
    userMemory: toUserMemoryWorld(userMemory),
    userTimezone,
  },
});

/**
 * Server-side messages engine function.
 *
 * Unlike the frontend version, it receives all data as parameters instead of
 * fetching from stores, shapes them into a {@link ContextSnapshot} and runs the
 * shared context engineering core.
 *
 * Returns the pipeline metadata alongside the messages: processors record
 * per-request decisions there (trim stats, cache-warmth gates, truncation
 * counts), and the agent-runtime trace recorder persists them per step.
 */
export const serverMessagesEngine = async (
  params: ServerMessagesEngineParams,
): Promise<ContextEngineeringResult> => runContextEngineering(toContextSnapshot(params));

// Re-export types
export type {
  BotPlatformContext,
  EvalContext,
  ServerKnowledgeConfig,
  ServerMessagesEngineParams,
  ServerModelCapabilities,
  ServerToolsConfig,
  ServerUserMemoryConfig,
} from './types';
