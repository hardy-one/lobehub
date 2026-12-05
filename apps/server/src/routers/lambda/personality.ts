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

export const personalityRouter = router({
  getHistoryDetail: personalityProcedure.input(historyDetailInput).query(async ({ ctx, input }) => {
    const item = await ctx.personalityModel.getHistoryDetail(input.id);

    if (!item) {
      throw new TRPCError({ code: 'NOT_FOUND', message: 'Personality history was not found' });
    }

    return { item };
  }),

  getProfile: personalityProcedure.query(async ({ ctx }) => {
    const profile = await ctx.personalityModel.getProfile();

    return { profile: profile ?? null };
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
