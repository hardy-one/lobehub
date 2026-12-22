import { contextReplayMessageIds } from '@lobechat/context-engine';

import { UsageCounter } from '../core';
import type {
  AgentRuntimeHost,
  CompressionModelConfig,
  LLMStreamHandlers,
  LLMStreamResult,
} from '../transport';
import type {
  AgentEvent,
  AgentInstruction,
  AnyHookEvent,
  CompressionStrategy,
  GeneralAgentCompressionResultPayload,
  InstructionExecutor,
} from '../types';
import { findCompressionCutIndex } from '../utils/compressionCutPoint';
import {
  composeCompressionSummary,
  planCompressionSummary,
} from '../utils/compressionHistory';
import { applyCompressionToMessages, hasNonPersistedMessage } from '../utils/messagePersistence';

type CompressContextPayload = Extract<AgentInstruction, { type: 'compress_context' }>['payload'];

interface SummaryAttempt extends CompressionModelConfig {
  run: (handlers: LLMStreamHandlers) => Promise<LLMStreamResult>;
  strategy: CompressionStrategy;
}

const getErrorMessage = (error: unknown): string => {
  if (error instanceof Error && error.message) return error.message;
  if (typeof error === 'string' && error) return error;
  if (error && typeof error === 'object') {
    const message = (error as { message?: unknown }).message;
    if (typeof message === 'string' && message) return message;
  }
  return String(error);
};

const toModelConfig = (
  config: { model?: string; provider?: string } | undefined,
): CompressionModelConfig | undefined =>
  config?.model && config.provider ? { model: config.model, provider: config.provider } : undefined;

const isSameModel = (a?: CompressionModelConfig, b?: CompressionModelConfig) =>
  !!a && !!b && a.model === b.model && a.provider === b.provider;

const isAbortError = (error: unknown) => (error as { name?: unknown })?.name === 'AbortError';

const throwIfAborted = (signal?: AbortSignal) => {
  if (!signal?.aborted) return;
  const abortError = new Error('Context compression cancelled');
  abortError.name = 'AbortError';
  throw abortError;
};

/**
 * Cold summarization paths used when deterministic history exceeds the cap.
 *
 * 1. `cold_cheap_model` — the run's explicit `compressionModel`, else the
 *    host's choice (`CompressionTransport.resolveModel`).
 * 2. `cold_main_model` — the run's own model, when nothing cheaper is
 *    configured or the cheaper model failed. Skipped for `cheapModelOnly`.
 */
async function* summaryAttempts({
  explicitCompressionModel,
  host,
  mainModel,
  cheapModelOnly,
  rewriteHistory,
}: {
  explicitCompressionModel?: CompressionModelConfig;
  host: AgentRuntimeHost;
  mainModel?: CompressionModelConfig;
  cheapModelOnly?: boolean;
  rewriteHistory: (
    target: CompressionModelConfig,
    handlers: LLMStreamHandlers,
  ) => Promise<LLMStreamResult>;
}): AsyncGenerator<SummaryAttempt> {
  const { compression } = host.transports;

  let coldModel = explicitCompressionModel;
  if (!coldModel && compression?.resolveModel) {
    try {
      coldModel = toModelConfig(await compression.resolveModel());
    } catch (error) {
      console.warn('[compress_context] Failed to resolve the compression model:', error);
    }
  }
  // An optional early compression never pays the run model to summarize.
  if (!cheapModelOnly) coldModel ??= mainModel;

  if (coldModel && !(cheapModelOnly && isSameModel(coldModel, mainModel))) {
    const target = coldModel;
    yield {
      ...target,
      run: (handlers) => rewriteHistory(target, handlers),
      strategy: isSameModel(target, mainModel) ? 'cold_main_model' : 'cold_cheap_model',
    };
  }

  if (!cheapModelOnly && mainModel && !isSameModel(coldModel, mainModel)) {
    const target = mainModel;
    yield {
      ...target,
      run: (handlers) => rewriteHistory(target, handlers),
      strategy: 'cold_main_model',
    };
  }
}

const dispatchLifecycle = (
  host: AgentRuntimeHost,
  type: Parameters<NonNullable<AgentRuntimeHost['lifecycle']>['dispatch']>[0]['type'],
  event: AnyHookEvent,
  serializedHooks: unknown,
) => {
  host.lifecycle
    ?.dispatch({
      event,
      serializedHooks,
      type,
    })
    .catch(() => {});
};

/**
 * `compress_context` executor — creates a compressed message group, renders a
 * deterministic history for it, and summarizes older history only when that
 * history exceeds the cap. Returns a `compression_result` phase that the agent
 * can continue from.
 */
export const compressContext =
  (host: AgentRuntimeHost): InstructionExecutor =>
  async (instruction, state) => {
    const { payload } = instruction as Extract<AgentInstruction, { type: 'compress_context' }>;
    const { messages, currentTokenCount, keepRecentTokens = 0 } = payload;
    // The caller names the assistant this turn continues from. Every skip
    // below must return it: dropping it persisted the next step with a NULL
    // parent, and the reader then rendered each step as its own one-step
    // group instead of one folded turn.
    const instructionParentId =
      payload.parentMessageId ?? messages.findLast((message) => message.role === 'assistant')?.id;
    const { operation, transports } = host;
    const { operationId, stepIndex, userId } = operation;
    const events: AgentEvent[] = [];
    const newState = structuredClone(state);
    const topicId = state.origin?.topicId ?? operation.topicId;
    const workspaceId = state.origin?.workspaceId ?? operation.workspaceId;
    const agentId = operation.agentId ?? state.origin?.agentId;
    const groupId = operation.groupId ?? state.origin?.groupId;
    const threadId = operation.threadId ?? state.origin?.threadId;
    const compression = transports.compression;
    const llm = transports.llm;
    // The latest user turn is the active contract even after assistant/tool steps have followed it.
    // Keep it verbatim and re-inject it after the summary so compression can never demote a Task's
    // Current Work instruction into historical prose or reactivate an older objective.
    const latestUserMessage =
      messages.length > 1 ? messages.findLast((message) => message.role === 'user') : undefined;
    const preservedMessages = latestUserMessage ? [latestUserMessage] : [];
    const preservedMessageIds = new Set(
      preservedMessages.map((message) => message.id).filter((id): id is string => Boolean(id)),
    );
    const messagesToCompress = latestUserMessage
      ? messages.filter((message) => message !== latestUserMessage)
      : messages;
    const createNextContext = ({
      groupId,
      parentMessageId,
      skipped,
    }: GeneralAgentCompressionResultPayload) => ({
      payload: {
        groupId,
        parentMessageId,
        skipped,
      } as GeneralAgentCompressionResultPayload,
      phase: 'compression_result' as const,
      session: {
        messageCount: newState.messages.length,
        sessionId: operationId,
        status: 'running' as const,
        stepCount: state.stepCount + 1,
      },
    });

    const skippedResult = (parentMessageId?: string) => ({
      events,
      newState,
      nextContext: createNextContext({
        groupId: '',
        parentMessageId,
        skipped: true,
      }),
    });

    if (!topicId || !agentId || !compression || !llm) {
      return skippedResult(instructionParentId);
    }

    dispatchLifecycle(
      host,
      'beforeCompact',
      {
        messageCount: messagesToCompress.length,
        operationId,
        stepIndex,
        tokenCount: currentTokenCount,
        userId,
      } as AnyHookEvent,
      state.host?.hooks,
    );

    let createdGroupId: string | undefined;
    const startedAt = Date.now();

    try {
      const visibleIds = new Set(contextReplayMessageIds(messages));
      const dbMessages = (
        await transports.messages.query(
          {
            agentId,
            groupId,
            threadId,
            topicId,
          },
          { resolveAssetUrls: true },
        )
      ).filter(
        (message) =>
          (message.role === 'compressedGroup' ||
            message.threadId === undefined ||
            (message.threadId ?? null) === (threadId ?? null)) &&
          (visibleIds.has(message.id) ||
            (message.role === 'tool' && !!message.parentId && visibleIds.has(message.parentId))),
      );

      // A thread page also shows the main-conversation rows it branched from (and
      // their summaries), read back with `threadId: null`. They belong to the main
      // conversation, so a thread compaction leaves them alone. A row without the
      // field is left to the server, which scopes the group by its stored thread.
      // Only a group whose members all sit in this conversation can be superseded: the
      // server refuses to merge any other (e.g. one an earlier thread compaction mixed
      // with main-conversation rows), so its summary must not enter the new one either.
      const sourceCompressionGroups = dbMessages.filter(
        (message) =>
          message.role === 'compressedGroup' &&
          Boolean(message.id) &&
          message.threadId !== undefined &&
          (message.threadId ?? null) === (threadId ?? null),
      );
      const sourceGroupIds = sourceCompressionGroups
        .map((message) => message.id)
        .filter((id): id is string => Boolean(id));

      // Summarize only the history before the cut; the recent steps after it stay
      // verbatim so a long run keeps the exact paths, lines and tool results it is
      // acting on (see `findCompressionCutIndex`).
      const rows = dbMessages.filter(
        (message) => message.role !== 'compressedGroup' && Boolean(message.id),
      );
      const cutIndex = findCompressionCutIndex(rows, keepRecentTokens);
      const keptTailIds = new Set(rows.slice(cutIndex).map((message) => message.id));
      const messageIds = rows
        .slice(0, cutIndex)
        .filter((message) => !preservedMessageIds.has(message.id))
        .map((message) => message.id);

      if (
        (messageIds.length === 0 && sourceGroupIds.length === 0) ||
        messagesToCompress.length === 0
      ) {
        return skippedResult(instructionParentId);
      }

      const latestAssistantMessage = dbMessages.findLast((message) => message.role === 'assistant');
      const parentMessageId =
        latestAssistantMessage?.id ??
        (sourceCompressionGroups.at(-1) as { lastMessageId?: string } | undefined)?.lastMessageId;
      const mainModel = toModelConfig(newState.modelRuntimeConfig);
      const explicitCompressionModel = toModelConfig(newState.modelRuntimeConfig?.compressionModel);

      const compressionResult = await compression.createGroup({
        agentId,
        groupId,
        messageIds,
        sourceGroupIds,
        threadId,
        topicId,
        workspaceId,
      });
      createdGroupId = compressionResult.messageGroupId;

      const signal = compressionResult.signal ?? host.operation.abortSignal;
      throwIfAborted(signal);

      // Replace the summary request input: keep user text, assistant text and
      // compact tool activity locally; only summarize older blocks when the
      // deterministic history exceeds the model-window-scaled cap.
      const summaryPlan = planCompressionSummary({
        existingSummary: compressionResult.existingSummary,
        maxWindowToken: payload.maxWindowToken,
        messages: compressionResult.messagesToSummarize,
      });
      if (!summaryPlan.hasContent) {
        throw new Error('Context compression produced no history');
      }

      const { needsSummary } = summaryPlan;
      if (needsSummary && !explicitCompressionModel && !mainModel) {
        throw new Error('No compression model is configured');
      }

      const keptTailOrPreserved = keptTailIds.size > 0 || preservedMessages.length > 0;

      let finalContent = summaryPlan.deterministicContent ?? '';
      let summaryAttempt: SummaryAttempt | undefined;
      let summaryResult: LLMStreamResult | undefined;
      const fallbackFrom: CompressionStrategy[] = [];

      if (needsSummary) {
        const attempts = summaryAttempts({
          explicitCompressionModel,
          host,
          mainModel,
          cheapModelOnly: payload.cheapModelOnly,
          rewriteHistory: async (target, handlers) => {
            const compressionPayload = await compression.buildPrompt({
              existingSummary: summaryPlan.existingSummary,
              // The kept tail, latest user message and newer deterministic blocks stay outside the summary.
              hasKeptRecentHistory: keptTailOrPreserved || Boolean(summaryPlan.recentHistoryText),
              history: summaryPlan.olderHistoryText,
            });
            throwIfAborted(signal);
            return llm.stream(
              {
                messages: compressionPayload.messages,
                model: target.model,
                provider: target.provider,
                stream: true,
              },
              handlers,
              signal,
            );
          },
        });

        let lastError: unknown;
        for await (const attempt of attempts) {
          throwIfAborted(signal);
          let streamedSummary = '';
          try {
            const result = await attempt.run({
              onText: (text) => {
                streamedSummary += text;
                compression.updateGroup?.({
                  content: streamedSummary,
                  messageGroupId: compressionResult.messageGroupId,
                });
              },
            });
            throwIfAborted(signal);
            if (!result.content.trim())
              throw new Error('Context compression returned an empty summary');
            summaryAttempt = attempt;
            summaryResult = result;
            break;
          } catch (error) {
            // A cancelled compression must stop, not try the next model.
            if (signal?.aborted || isAbortError(error)) throw error;
            lastError = error;
            fallbackFrom.push(attempt.strategy);
            console.warn(
              `[compress_context] ${attempt.strategy} summary with ${attempt.provider}/${attempt.model} failed:`,
              getErrorMessage(error),
            );
            // Clear the partial text the failed attempt streamed into the group.
            if (streamedSummary)
              compression.updateGroup?.({
                content: '',
                messageGroupId: compressionResult.messageGroupId,
              });
          }
        }

        if (!summaryResult) throw lastError ?? new Error('Context compression produced no summary');
        finalContent = composeCompressionSummary(
          summaryResult.content,
          summaryPlan.recentHistoryText,
        );
      }

      throwIfAborted(signal);

      const finalCompression = await compression.finalizeGroup({
        agentId,
        content: finalContent,
        groupId,
        messageGroupId: compressionResult.messageGroupId,
        sourceGroupIds,
        threadId,
        topicId,
        workspaceId,
      });

      const sourceGroupIdSet = new Set(sourceGroupIds);
      const finalizedMessagesFallback = compressionResult.messages
        ?.filter((message) => !sourceGroupIdSet.has(message.id))
        .map((message) =>
          message.id === compressionResult.messageGroupId
            ? { ...message, content: finalContent }
            : message,
        );
      const compressedMessagesBase =
        finalCompression.messages ??
        finalizedMessagesFallback ??
        compressionResult.messagesToSummarize;
      const compressedMessages = [...compressedMessagesBase];

      // Re-inject anything kept verbatim that the returned list lacks, oldest first:
      // the latest user message (unless the tail already holds it), then the tail.
      const retainedMessages = [
        ...preservedMessages.filter((message) => !keptTailIds.has(message.id)),
        ...rows
          .slice(cutIndex)
          .map((row) => preservedMessages.find((message) => message.id === row.id) ?? row),
      ];
      for (const preservedMessage of retainedMessages) {
        if (
          !compressedMessages.some(
            (message) =>
              message === preservedMessage ||
              (Boolean(message.id) &&
                Boolean(preservedMessage.id) &&
                message.id === preservedMessage.id),
          )
        ) {
          compressedMessages.push(preservedMessage);
        }
      }

      // The summary covers history older than the kept tail, so it must precede
      // the tail. The group is dated at its newest member, but a member and the
      // first kept row can share a millisecond, so do not rely on the sort alone.
      const summaryIndex = compressedMessages.findIndex(
        (message) => message.id === compressionResult.messageGroupId,
      );
      const firstTailIndex = compressedMessages.findIndex((message) => keptTailIds.has(message.id));
      if (summaryIndex > firstTailIndex && firstTailIndex !== -1) {
        const [summary] = compressedMessages.splice(summaryIndex, 1);
        compressedMessages.splice(firstTailIndex, 0, summary);
      }

      // A run holding a message that is not in the database keeps its own list:
      // the one built here comes from stored rows, which lack that message's place.
      newState.messages = hasNonPersistedMessage(state.messages)
        ? applyCompressionToMessages(
            state.messages,
            compressedMessages,
            { messageGroupId: compressionResult.messageGroupId, messageIds, sourceGroupIds },
            await transports.messages.queryMessageGroupIds?.({ threadId, topicId }),
          )
        : compressedMessages;
      // Mid-run agent files live only in the tool result that found them, and
      // the summary may have replaced it. Forget them so the next file tool in
      // those directories shows them again; the start-of-run ones are in the
      // system prompt and unaffected.
      newState.discoveredAgentFiles = undefined;

      if (summaryResult?.usage && summaryAttempt) {
        const { usage, cost } = UsageCounter.accumulateLLM({
          cost: newState.cost,
          model: summaryAttempt.model,
          modelUsage: summaryResult.usage,
          provider: summaryAttempt.provider,
          usage: newState.usage,
        });

        newState.usage = usage;
        if (cost) newState.cost = cost;
      }

      const durationMs = Date.now() - startedAt;
      newState.usage = UsageCounter.accumulateCompression(newState.usage, durationMs);

      events.push({
        durationMs,
        ...(fallbackFrom.length > 0 && { fallbackFrom }),
        groupId: compressionResult.messageGroupId,
        ...(summaryAttempt && { model: summaryAttempt.model }),
        parentMessageId,
        ...(summaryAttempt && { provider: summaryAttempt.provider }),
        strategy: summaryAttempt?.strategy ?? 'deterministic_history',
        type: 'compression_complete',
        ...(summaryResult?.usage && { usage: summaryResult.usage }),
      });

      dispatchLifecycle(
        host,
        'afterCompact',
        {
          groupId: compressionResult.messageGroupId,
          keptRecentMessages: keptTailIds.size,
          messagesAfter: newState.messages.length,
          messagesBefore: messagesToCompress.length,
          operationId,
          stepIndex,
          summary: finalContent.slice(0, 500),
          userId,
        } as AnyHookEvent,
        state.host?.hooks,
      );

      return {
        events,
        newState,
        nextContext: {
          ...createNextContext({
            groupId: compressionResult.messageGroupId,
            parentMessageId,
          }),
          session: {
            messageCount: newState.messages.length,
            sessionId: operationId,
            status: 'running' as const,
            stepCount: state.stepCount + 1,
          },
        },
      };
    } catch (error) {
      if (createdGroupId && compression.rollbackGroup) {
        try {
          await compression.rollbackGroup({
            agentId,
            error,
            groupId,
            messageGroupId: createdGroupId,
            threadId,
            topicId,
            workspaceId,
          });
        } catch (rollbackError) {
          console.error('Failed to rollback context compression', rollbackError);
        }
      }

      dispatchLifecycle(
        host,
        'onCompactError',
        {
          error: getErrorMessage(error),
          operationId,
          stepIndex,
          tokenCount: currentTokenCount,
          userId,
        } as AnyHookEvent,
        state.host?.hooks,
      );

      const durationMs = Date.now() - startedAt;
      newState.usage = UsageCounter.accumulateCompression(newState.usage, durationMs);
      events.push({ durationMs, error, type: 'compression_error' });

      return skippedResult(instructionParentId);
    }
  };
