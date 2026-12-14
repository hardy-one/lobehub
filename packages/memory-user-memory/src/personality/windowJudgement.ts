/**
 * Window-level outcome shape for the Big Five indicator judgement.
 *
 * A round cuts its material into windows and judges each one on its own. This module owns what a
 * single window's answer becomes: the identifier set it must cover, the targeted retry that fills a
 * missing indicator, and the audit record a rejected window leaves behind. Keeping it apart from the
 * extractor is what makes the isolation explicit — one window's answer is either a `JudgedWindow` or
 * a `PersonalityLedgerWindowFailure`, never an exception that reaches the round.
 */

import type { PersonalityEvidenceLedger, PersonalityLedgerWindowFailure } from '@lobechat/types';

import type { IndicatorCoverageCheck, PersonalityIndicatorJudgementDraft } from './ledger';
import type { PersonalityWindow } from './windows';

/** One indicator judgement as the ledger builder reads it. */
export type IndicatorDraft = PersonalityIndicatorJudgementDraft;

/** One window that was judged and passed the coverage check. */
export interface JudgedWindow {
  drafts: IndicatorDraft[];
  window: PersonalityWindow;
}

/** The outcome of judging one window with its targeted retries: usable, or rejected with a record. */
export type WindowJudgementResult = JudgedWindow | { failure: PersonalityLedgerWindowFailure };

/** Builds the audit record a rejected window leaves behind. */
export const buildWindowFailure = (params: {
  attempts: number;
  collectedAt: string;
  coverage?: IndicatorCoverageCheck;
  kind: PersonalityLedgerWindowFailure['kind'];
  reason: string;
  windowId: string;
}): PersonalityLedgerWindowFailure => ({
  attempts: params.attempts,
  collectedAt: params.collectedAt,
  duplicateIndicators: params.coverage?.duplicates ?? [],
  kind: params.kind,
  missingIndicators: params.coverage?.missing ?? [],
  reason: params.reason,
  unknownIndicators: params.coverage?.unknown ?? [],
  windowId: params.windowId,
});

/**
 * Fills the indicators a first answer omitted with the retry's judgements. An indicator the first
 * answer already judged keeps that judgement: the retry was asked only for the missing ids.
 */
export const mergeMissingIndicatorDrafts = (
  existing: readonly IndicatorDraft[],
  topUp: readonly IndicatorDraft[],
): IndicatorDraft[] => {
  const seen = new Set(existing.map((draft) => draft.indicatorId));

  return [
    ...existing,
    ...topUp.filter((draft) => {
      if (seen.has(draft.indicatorId)) return false;
      seen.add(draft.indicatorId);
      return true;
    }),
  ];
};

/** The reason a window's answer could not become a ledger window, ids included. */
export const describeCoverage = (
  windowId: string,
  coverage: IndicatorCoverageCheck,
  attempts: number,
): string =>
  `Window ${windowId} did not cover the indicator set exactly once after ${attempts} attempt(s); ` +
  `duplicate: [${coverage.duplicates.join(', ')}], unknown: [${coverage.unknown.join(', ')}], ` +
  `missing: [${coverage.missing.join(', ')}].`;

/** Where this round's window judgements ended. Never silently "complete". */
export interface PersonalityIndicatorRoundSummary {
  /** One record per window this round rejected; each carries the ids that proved it. */
  failed: PersonalityLedgerWindowFailure[];
  /**
   * `complete` (every window landed), `partial` (some landed, some were rejected) or `failed` (no
   * window landed, so nothing was appended and the Big Five half carries over).
   */
  status: 'complete' | 'failed' | 'partial';
  /** Windows appended to the ledger this round. */
  succeeded: number;
  /** Windows the round tried to judge; `succeeded + failed.length`. */
  total: number;
}

/** What the indicator half produced, successful windows and rejections alike. */
export interface PersonalityIndicatorMeasurement {
  /** The previous ledger plus the windows that landed, plus this round's rejection records. */
  ledger: PersonalityEvidenceLedger;
  summary: PersonalityIndicatorRoundSummary;
}

export type IndicatorMeasurementOutcome =
  | { data: PersonalityIndicatorMeasurement; ok: true }
  | { data: PersonalityIndicatorMeasurement; ok: false; reason: string };
