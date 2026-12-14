import { PERSONALITY_INDICATOR_CODES, PERSONALITY_INDICATOR_SET_VERSION } from '@lobechat/types';
import { z } from 'zod';

import type { PersonalityIndicatorJudgementDraft } from '../personality/ledger';

const NonEmptyString = z.string().trim().min(1);

/**
 * Call A — one window's behavioural-indicator judgements.
 *
 * The schema fixes the four-value vocabulary and requires a rationale per judgement. It does not
 * accept a score, a band or a trend: those have no field here, so a model that still answers in the
 * old shape fails validation instead of silently passing. Quotation checks that need the material —
 * is the cited message in this window, is the quote verbatim, is the speaker User — run after this
 * schema, in `buildLedgerWindow`, because only that layer still holds the messages.
 */
export const indicatorJudgementStepSchema = z
  .object({
    judgements: z
      .array(
        z.object({
          code: z.enum(PERSONALITY_INDICATOR_CODES),
          indicatorId: NonEmptyString,
          messageId: z.string().optional(),
          quote: z.string().optional(),
          rationale: NonEmptyString,
          sourceId: z.string().optional(),
        }),
      )
      .min(1),
  })
  .describe(
    `Call A — one window's four-value judgements against indicator set ${PERSONALITY_INDICATOR_SET_VERSION}`,
  );

export type IndicatorJudgementStep = z.infer<typeof indicatorJudgementStepSchema>;

/** One model judgement as the ledger builder reads it. */
export const toIndicatorJudgementDrafts = (
  step: IndicatorJudgementStep,
): PersonalityIndicatorJudgementDraft[] =>
  step.judgements.map((judgement) => ({
    code: judgement.code,
    indicatorId: judgement.indicatorId.trim(),
    ...(judgement.messageId ? { messageId: judgement.messageId } : {}),
    ...(judgement.quote ? { quote: judgement.quote } : {}),
    rationale: judgement.rationale,
    ...(judgement.sourceId ? { sourceId: judgement.sourceId } : {}),
  }));
