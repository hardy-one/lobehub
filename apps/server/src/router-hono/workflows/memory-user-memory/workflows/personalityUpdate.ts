import { type WorkflowContext } from '@upstash/workflow';
import { z } from 'zod';

import {
  HISTORY_PRUNE_EVERY_N_VERSIONS,
  UserPersonalityModel,
} from '@/database/models/userMemory/personality';
import { getServerDB } from '@/database/server';
import {
  collectPersonalityBackfillMaterial,
  collectPersonalityExtractionMaterial,
  hasUnprocessedPersonalityMessages,
} from '@/server/services/memory/userMemory/personality/retrieval';
import {
  resolvePersonalityExtractionRuntime,
  UserPersonalityExtractionService,
} from '@/server/services/memory/userMemory/personality/service';
import {
  createRunPersonalityAnalysisGate,
  createUserMemorySettingsReader,
} from '@/server/services/memory/userMemory/personality/switch';
import { runStep } from '@/server/workflows/step';

import { checkGuard, ensureWorkflowStarted } from './runGuard';
import { isHourlyMemoryExtractionCancelled } from './utils';

const WORKFLOW_PATH = 'api/workflows/memory-user-memory/pipelines/personality/update';

const workflowPayloadSchema = z.object({
  hourlyTaskId: z.string().uuid().optional(),
  userIds: z.array(z.string()).optional(),
});

type PersonalityExtractionStepResult =
  | {
      previousVersion: number | null;
      sources: string[];
      status: 'persisted';
      version: number;
    }
  | { reason: string; status: 'skipped' };

const prunePersonalityHistories = async (userId: string, version: number): Promise<number> => {
  const isPruneWindow = version % HISTORY_PRUNE_EVERY_N_VERSIONS === 0;
  if (!isPruneWindow) return 0;

  const db = await getServerDB();
  const result = await new UserPersonalityModel(db, userId).pruneHistories();
  return result.deleted;
};

const runPersonalityExtraction = async (userId: string, hourlyTaskId?: string) => {
  const db = await getServerDB();
  // The switch is read before any material collection: a user who opted out must not pay for
  // reading messages, memories, or a profile. The gate is memoized for this user in this run, so
  // the extraction service reuses the decision instead of reading `user_settings` again.
  const isPersonalityAnalysisEnabled = createRunPersonalityAnalysisGate(
    createUserMemorySettingsReader(db),
  );
  if (!(await isPersonalityAnalysisEnabled(userId))) {
    return { reason: 'personality_disabled', status: 'skipped' as const };
  }

  if (await isHourlyMemoryExtractionCancelled(hourlyTaskId)) {
    return { reason: 'hourly_cancelled', status: 'skipped' as const };
  }

  // Material cursor, checked before anything reads the conversation: every message the stored
  // cursor covers has already been read by a previous round, so there is nothing new. This is one
  // `limit 1` existence read — asking for the material itself would cost the message query, its
  // token counts and a model call every hour for material that has not moved.
  if (!(await hasUnprocessedPersonalityMessages(db, userId))) {
    return { reason: 'no_new_material', status: 'skipped' as const };
  }

  // Real material, not an empty template: message ids, the rendered conversation, existing
  // memories and the user's profile. `null` means the user has no recent conversation, so the
  // extractor could not quote a single User utterance — skip without resolving a runtime.
  // Forward material (new messages after `metadata.material`) and one bounded reverse-history
  // batch (older than `metadata.backfillCursor`) are collected independently: an old profile with
  // no new messages still backfills, and a backfill-only round judges history into the ledger.
  const [input, backfill] = await Promise.all([
    collectPersonalityExtractionMaterial(db, userId),
    collectPersonalityBackfillMaterial(db, userId),
  ]);
  if (!input && !backfill) {
    return { reason: 'no_material', status: 'skipped' as const };
  }

  const service = new UserPersonalityExtractionService(
    db,
    (targetUserId) => resolvePersonalityExtractionRuntime(db, targetUserId),
    undefined,
    isPersonalityAnalysisEnabled,
  );
  // No time-based throttle here any more: repeated rounds are bounded by the webhook schedule, and
  // a round that loses the write race reports `version_conflict` instead of overwriting the winner.
  const result = await service.extract(userId, input, backfill);

  return result.status === 'persisted'
    ? {
        previousVersion: result.previousVersion,
        sources: result.sources,
        status: result.status,
        version: result.version,
      }
    : { reason: result.reason, status: result.status };
};

export const personalityUpdateHandler = async (context: WorkflowContext) => {
  await ensureWorkflowStarted(context, WORKFLOW_PATH);

  // NOTICE: Return (never throw) on a guard match — a throw before the first step makes Upstash
  // re-enqueue the run, turning a "disable" guard into an infinite retry storm.
  const entryGuard = await checkGuard(context, WORKFLOW_PATH, {
    response: { processedUsers: 0 },
  });
  if (!entryGuard.result) return entryGuard.response;

  const parsePayloadStepName = 'memory:pipelines:personality:update:parse-payload';
  const parsePayloadGuard = await checkGuard(context, WORKFLOW_PATH, {
    response: { processedUsers: 0 },
    stepName: parsePayloadStepName,
  });
  if (!parsePayloadGuard.result) return parsePayloadGuard.response;

  const payload = await runStep(context, parsePayloadStepName, () =>
    workflowPayloadSchema.parse(context.requestPayload || {}),
  );

  const userIds = Array.from(new Set(payload.userIds || [])).filter(Boolean);
  if (userIds.length === 0) {
    throw new Error('No user IDs provided for personality update.');
  }

  let processedUsers = 0;

  for (const userId of userIds) {
    const hourlyCancellationStepName = `memory:pipelines:personality:update:users:${userId}:cancel-check:hourly`;
    const hourlyCancellationGuard = await checkGuard(context, WORKFLOW_PATH, {
      response: { processedUsers: 0 },
      stepName: hourlyCancellationStepName,
    });
    if (!hourlyCancellationGuard.result) return hourlyCancellationGuard.response;

    const hourlyCancelled = await runStep(context, hourlyCancellationStepName, () =>
      isHourlyMemoryExtractionCancelled(payload.hourlyTaskId),
    );
    if (hourlyCancelled) continue;

    const stepName = `memory:pipelines:personality:update:users:${userId}`;
    const guard = await checkGuard(context, WORKFLOW_PATH, {
      response: { processedUsers: 0 },
      stepName,
    });
    if (!guard.result) return guard.response;

    const extractionResult = (await runStep(context, stepName, () =>
      runPersonalityExtraction(userId, payload.hourlyTaskId),
    )) as PersonalityExtractionStepResult;

    // A round that produced no revision says so in the log: `no_new_material` means the stored
    // cursor already covers the conversation, `no_change` means new material resolved to the same
    // document. Neither reaches the retention step below, because no version was written.
    if (extractionResult.status === 'skipped') {
      console.info('[personality-update] no revision written', {
        reason: extractionResult.reason,
        userId,
      });
    }

    // Retention pruning runs as its own durable step after a persisted round,
    // and only on the fixed version window (HISTORY_PRUNE_EVERY_N_VERSIONS),
    // so the hourly workflow does not scan every user every hour.
    if (extractionResult.status === 'persisted') {
      const pruneStepName = `memory:pipelines:personality:update:users:${userId}:prune-histories`;
      await runStep(context, pruneStepName, () =>
        prunePersonalityHistories(userId, extractionResult.version),
      );
    }

    processedUsers += 1;
  }

  return {
    message: 'User personality processed via workflow.',
    processedUsers,
  };
};

// NOTICE: Serve-side flow control governs this workflow's own step-continuation messages so they
// carry a flow-control key instead of falling into the shared "$" (unbound) bucket, which floods
// when steps retry. Parallelism is a conservative global cap.
export const personalityUpdateWorkflowOptions = {
  flowControl: {
    key: 'memory-user-memory.pipelines.personality.update',
    parallelism: 4,
  },
};
