import {
  deriveFacetObservations,
  readPersonalityEvidenceLedger,
} from '@lobechat/memory-user-memory';
import type { PersonalityFacetObservation } from '@lobechat/types';
import { TRPCError } from '@trpc/server';
import { z } from 'zod';

import {
  UserPersonalityInvalidCursorError,
  UserPersonalityModel,
  UserPersonalityProfileNotFoundError,
  UserPersonalityVersionNotFoundError,
} from '@/database/models/userMemory/personality';
import { authedProcedure, router } from '@/libs/trpc/lambda';
import { serverDatabase } from '@/libs/trpc/lambda/middleware';

/**
 * Personality is personal-scope data: the owner is always `ctx.userId`, and a
 * workspace-scoped request is refused instead of falling back to some member.
 */
const personalityProcedure = authedProcedure.use(serverDatabase).use(async (opts) => {
  if (opts.ctx.workspaceId) {
    throw new TRPCError({
      code: 'FORBIDDEN',
      message: 'Personality is available only in personal scope',
    });
  }

  return opts.next({
    ctx: {
      personalityModel: new UserPersonalityModel(opts.ctx.serverDB, opts.ctx.userId),
    },
  });
});

const historyInput = z
  .object({
    cursor: z.string().trim().min(1).optional(),
    limit: z.number().int().min(1).max(50).default(20),
  })
  .strict();

const historyDetailInput = z.object({ id: z.string().trim().min(1).max(255) }).strict();

const rollbackInput = z.object({ toVersion: z.number().int().positive() }).strict();

type Metadata = Record<string, unknown> | null;
type Pending = Record<string, { lean: string; rounds: number }>;
type TypeSwitch = {
  applied: boolean;
  dimension: string;
  from: string;
  reason: string;
  to: string;
};

export interface PersonalityMetadataView {
  pending: Pending;
  typeSwitch: TypeSwitch | null;
}

/**
 * Read-only view of the two extraction states the page needs. A JSONB metadata
 * bag written by an older build (or by hand) can be missing either field, so
 * drop malformed values instead of throwing inside a profile read.
 */
export const readPersonalityMetadataView = (metadata: Metadata): PersonalityMetadataView => {
  const pending: Pending = {};
  const source = metadata?.pending;

  if (source && typeof source === 'object' && !Array.isArray(source)) {
    for (const [dimension, value] of Object.entries(source as Record<string, unknown>)) {
      if (!value || typeof value !== 'object' || Array.isArray(value)) continue;
      const { lean, rounds } = value as { lean?: unknown; rounds?: unknown };
      if (typeof lean === 'string' && typeof rounds === 'number' && Number.isInteger(rounds)) {
        pending[dimension] = { lean, rounds };
      }
    }
  }

  const rawSwitch = metadata?.typeSwitch;
  let typeSwitch: TypeSwitch | null = null;
  if (rawSwitch && typeof rawSwitch === 'object' && !Array.isArray(rawSwitch)) {
    const candidate = rawSwitch as Record<string, unknown>;
    if (
      typeof candidate.dimension === 'string' &&
      typeof candidate.from === 'string' &&
      typeof candidate.to === 'string' &&
      typeof candidate.reason === 'string'
    ) {
      typeSwitch = {
        applied: candidate.applied === true,
        dimension: candidate.dimension,
        from: candidate.from,
        reason: candidate.reason,
        to: candidate.to,
      };
    }
  }

  return { pending, typeSwitch };
};

/**
 * Big Five readings derived from the row's evidence ledger. A row written before the ledger existed
 * has no observations at all — not zeroed ones — so the page can tell "nothing observed yet" from
 * the retired 0–100 readings it must never render again.
 */
export const readPersonalityObservations = (
  metadata: Metadata,
): PersonalityFacetObservation[] | undefined => {
  const ledger = readPersonalityEvidenceLedger(metadata?.evidenceLedger);
  if (!ledger) return undefined;

  return deriveFacetObservations(ledger);
};

export const personalityRouter = router({
  getHistoryDetail: personalityProcedure.input(historyDetailInput).query(async ({ ctx, input }) => {
    const item = await ctx.personalityModel.getHistoryDetail(input.id);

    if (!item) {
      throw new TRPCError({ code: 'NOT_FOUND', message: 'Personality history was not found' });
    }

    return {
      item: { ...item, metadataState: readPersonalityMetadataView(item.metadata) },
    };
  }),

  getProfile: personalityProcedure.query(async ({ ctx }) => {
    const profile = await ctx.personalityModel.getProfile();
    const observations = profile ? readPersonalityObservations(profile.metadata) : undefined;

    return {
      profile: profile
        ? {
            ...profile,
            metadataState: readPersonalityMetadataView(profile.metadata),
            ...(observations ? { observations } : {}),
          }
        : null,
    };
  }),

  listHistory: personalityProcedure.input(historyInput).query(async ({ ctx, input }) => {
    try {
      return await ctx.personalityModel.listHistory(input);
    } catch (error) {
      if (error instanceof UserPersonalityInvalidCursorError) {
        throw new TRPCError({ code: 'BAD_REQUEST', message: 'Invalid history cursor' });
      }
      throw error;
    }
  }),
  /** Clear the caller's current profile and its whole revision history. */
  delete: personalityProcedure.mutation(async ({ ctx }) => {
    await ctx.personalityModel.delete();

    return { success: true };
  }),

  rollback: personalityProcedure.input(rollbackInput).mutation(async ({ ctx, input }) => {
    try {
      return await ctx.personalityModel.rollback(input.toVersion);
    } catch (error) {
      if (error instanceof UserPersonalityVersionNotFoundError) {
        throw new TRPCError({
          code: 'NOT_FOUND',
          message: `Personality version ${input.toVersion} was not found`,
        });
      }
      if (error instanceof UserPersonalityProfileNotFoundError) {
        throw new TRPCError({
          code: 'NOT_FOUND',
          message: 'Personality profile was not found',
        });
      }
      throw error;
    }
  }),
});

export type PersonalityRouter = typeof personalityRouter;
