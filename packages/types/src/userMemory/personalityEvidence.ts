/**
 * Behavioural-evidence contract for the Big Five half of the personality layer.
 *
 * The Big Five is no longer a set of stored 0–100 facet readings. An extraction round judges a
 * fixed, versioned indicator set against one message window and records `hit` / `miss` / `n/a` /
 * `pending` per indicator in an evidence ledger under `metadata.evidenceLedger`. Every reading is
 * derived from that ledger on demand, so nothing here carries a score.
 *
 * These types describe the persisted ledger plus the derived observation the renderers consume.
 * They are intentionally free of any rendering or model-call detail.
 */

import type { PersonalityBigFiveFacet } from './personality';

/**
 * Version of the behavioural indicator set the ledger was written against.
 *
 * A judgement is only comparable with another judgement of the same version: the version changes
 * whenever an indicator's opportunity condition or reading boundary changes, and across versions
 * the ledger is not comparable at all. The current text is the set the LOBE-564 retest measured;
 * that retest did not clear its pre-registered gate, so the set stays at its first version rather
 * than claiming a cleaner second one.
 */
export const PERSONALITY_INDICATOR_SET_VERSION = 'bigfive-1';

/** Structure version of the ledger itself, independent of the indicator-set version. */
export const PERSONALITY_LEDGER_VERSION = 1;

/**
 * How many windows keep their per-indicator entries. Older windows are folded into `rollup`, which
 * keeps the four counts per indicator: enough to recompute any reading, not enough to reopen a
 * quotation. The bound is what keeps the JSONB column read and rewritten on every round small.
 */
export const PERSONALITY_LEDGER_WINDOW_LIMIT = 12;

/**
 * How many rejected-window records the ledger keeps. Same reasoning as the window bound: the
 * records exist for audit, not as a growing log.
 */
export const PERSONALITY_LEDGER_FAILURE_LIMIT = 12;

/**
 * How many consecutive rounds one window may fail before it is abandoned. Without this bound a
 * window the model keeps missing an indicator for would hold the material cursor forever; once
 * abandoned it stops blocking the cursor while its audit record is kept.
 */
export const PERSONALITY_LEDGER_FAILURE_ABANDON_LIMIT = 3;
/**
 * The four judgement values. There is no fifth and no numeric form of them:
 *
 * - `hit`: the opportunity held and the marker appeared, with a quotation that machine-checked
 *   against the message it cites.
 * - `miss`: the opportunity held and the marker was explicitly absent.
 * - `n/a`: the opportunity did not hold in this window — nothing in it matched the indicator's
 *   opportunity condition. It never enters the hit-rate denominator.
 * - `pending`: the opportunity held but the evidence could not decide it, including a `hit` whose
 *   quotation failed verification.
 */
export type PersonalityIndicatorCode = 'hit' | 'miss' | 'n/a' | 'pending';

/** The four codes, in reporting order. */
export const PERSONALITY_INDICATOR_CODES = [
  'hit',
  'miss',
  'n/a',
  'pending',
] as const satisfies readonly PersonalityIndicatorCode[];

/**
 * Which direction a judgement pushes when it is derived. `hit` pushes towards the high end of the
 * indicator's facet (`marker`), `miss` pushes away from it (`counter`), and the two codes that
 * decide nothing carry no polarity.
 */
export type PersonalityIndicatorPolarity = 'counter' | 'marker';

/** How a `hit` quotation was located in its source message. */
export type PersonalityQuoteCheck = 'exact' | 'failed' | 'normalized';

/** Why a `hit` was demoted to `pending` before it was written. */
export type PersonalityDowngradeReason =
  | 'quote-from-indicator-example'
  | 'quote-from-other-window'
  | 'quote-not-found-in-source'
  | 'quote-not-user-authored';

/** One recorded judgement. The ledger's smallest unit. */
export interface PersonalityIndicatorJudgement {
  /** The judged `(indicatorId, windowId)` pair decides this record's identity. */
  code: PersonalityIndicatorCode;
  /** Model or human coder that made the judgement; auditing only. */
  coderId?: string;
  /** When the judgement was written (not when the quotation was said). ISO 8601. */
  collectedAt: string;
  /** Set when a `hit` was demoted; the original quotation and message id are kept either way. */
  downgradeReason?: PersonalityDowngradeReason;
  /** Facet the indicator belongs to; stored so derivations never slice the id. */
  facet: PersonalityBigFiveFacet;
  /** Indicator id, `<facet>-<letter>`, e.g. `C4-a`. */
  indicatorId: string;
  /** Version of the indicator set this judgement was made against. */
  indicatorSetVersion: string;
  /** Id of the message the quotation came from. Required for `hit`. */
  messageId?: string;
  /** Derived direction; `null` for `n/a` and `pending`. */
  polarity: PersonalityIndicatorPolarity | null;
  /** Verbatim quotation. Required for `hit`; `miss` may carry the sentence that proved the opportunity. */
  quote?: string;
  quoteCheck?: PersonalityQuoteCheck;
  /** One line explaining why this code was chosen; auditing and dual-coding only. */
  rationale?: string;
  /** Source (topic) id of the quotation. Required for `hit`. */
  sourceId?: string;
  /** `collectedAt` of the record this one replaces, when the same unit was judged again. */
  supersedes?: string;
  /** The quotation was longer than the storage cap and was cut. */
  truncated?: boolean;
  /** Window this judgement belongs to. */
  windowId: string;
}

/** One message window and the judgements it produced. */
export interface PersonalityLedgerWindow {
  collectedAt: string;
  /** Entries in indicator-set order; one per indicator of the set. */
  entries: PersonalityIndicatorJudgement[];
  /** The window carried more messages than the nominal size and was extended to finish a topic. */
  extended?: boolean;
  firstMessageId: string | null;
  indicatorSetVersion: string;
  lastMessageId: string | null;
  /** Message ids the window was built from; a citation outside them is not this window's evidence. */
  messageIds: string[];
  /** A frozen facet was not re-judged in this window. A provenance marker, not a fifth code. */
  notRejudged?: boolean;
  /** The window held fewer messages than the nominal size. */
  partial?: boolean;
  /** Source (topic) ids the window's messages came from. */
  sourceIds: string[];
  /** `w-<YYYYMMDDHHmm>-<last message id, 8 chars>`; deterministic, so it can be recomputed. */
  windowId: string;
}

/** Why one window's answer could not become a ledger window. */
export type PersonalityLedgerWindowFailureKind =
  /** The answer did not name every indicator of the set exactly once. */
  | 'indicator-coverage'
  /** The call failed, or its answer did not parse against the judgement schema. */
  | 'judgement-rejected';

/**
 * One window this round could not use.
 *
 * It is deliberately not a `PersonalityLedgerWindow`: a rejected window has no entries, so it can
 * never enter a hit-rate denominator and is never mistaken for a window whose opportunities did
 * not hold (`n/a`). The record exists so the rejection stays auditable in the persisted ledger
 * instead of disappearing with the run that hit it.
 */
export interface PersonalityLedgerWindowFailure {
  /** Set once the window was abandoned; it no longer blocks the material cursor. */
  abandoned?: boolean;
  /** Why the window was abandoned; kept for audit alongside the original reason. */
  abandonedReason?: string;
  /** Model answers spent on this window before it was given up. */
  attempts: number;
  /** When the window was given up, ISO 8601. */
  collectedAt: string;
  /** How many consecutive rounds this window has failed, starting at 1. */
  consecutiveFailures?: number;
  /** Indicator ids the answer named more than once. */
  duplicateIndicators: string[];
  /** When this window first failed, ISO 8601; unchanged by later failures. */
  firstFailedAt?: string;
  kind: PersonalityLedgerWindowFailureKind;
  /** Indicator ids the answer never named; empty when the whole answer was unusable. */
  missingIndicators: string[];
  /** Human-readable reason, kept verbatim in the run log and the history row. */
  reason: string;
  /** Indicator ids the answer named that the set does not contain. */
  unknownIndicators: string[];
  windowId: string;
}
/** Counts of one indicator after its window was folded away. */
export interface PersonalityLedgerRollupEntry {
  firstSeenAt: string;
  hit: number;
  lastSeenAt: string;
  miss: number;
  nA: number;
  pending: number;
}

/** One folded window's per-indicator contribution, kept so a re-judgement can subtract it. */
export interface PersonalityLedgerRolledWindow {
  collectedAt: string;
  /** One record per judgement the window contributed to `rollup`. */
  entries: Array<{ code: PersonalityIndicatorCode; indicatorId: string }>;
}

/**
 * A facet that met every convergence condition. It records the reading it froze at — interval,
 * effective count and coverage — because that is the evidence that the freeze was earned. A frozen
 * facet is no longer judged in every window; it is re-opened when a new judgement moves it.
 */
export interface PersonalityFrozenFacet {
  /** How many indicators had at least one `hit` / `miss`. */
  answeredIndicators: number;
  /** Revision whose round froze the facet. */
  atVersion: number;
  collectedAt: string;
  indicatorSetVersion: string;
  /** `[low, high]` of the posterior interval at freeze time. */
  interval: [number, number];
  n: number;
  previousInterval?: [number, number];
  previousN?: number;
  /** Re-opened: the freeze was withdrawn, with the reading it was withdrawn from. */
  revisedAt?: string;
  revisionReason?: string;
  /** Indicators in the facet's set. */
  totalIndicators: number;
}

/**
 * A facet's derived reading from the previous persisted round. Stored only to compare against the
 * current round's interval when deciding whether the facet has stabilised; it is never a score input.
 */
export interface PersonalityFacetIntervalRecord {
  /** Revision whose round derived this interval. */
  atVersion: number;
  /** `hit` count at that round; part of the evidence basis `stability` compares. */
  hit?: number;
  /** `[low, high]` of the posterior interval derived at that round. */
  interval: [number, number];
  /** `miss` count at that round; part of the evidence basis `stability` compares. */
  miss?: number;
  /** Effective decisions (`hit + miss`) at that round. */
  n: number;
  /** `n/a` count at that round; an unchanged basis means no new evidence. */
  nA?: number;
  /** `pending` count at that round; an unchanged basis means no new evidence. */
  pending?: number;
}
/**
 * The evidence ledger, persisted as `metadata.evidenceLedger`.
 *
 * It holds judgements, counts and the previous round's interval baseline (`facetIntervals`, used
 * only to check whether a facet has stabilised). No hit rate or score is ever written back: readings
 * are derived on demand from judgements and counts.
 */
export interface PersonalityEvidenceLedger {
  /**
   * Per-facet derived interval from the last round, the baseline `stability` compares this round
   * against. Written by `applyFacetFreezes`; never read as a score.
   */
  facetIntervals?: Partial<Record<PersonalityBigFiveFacet, PersonalityFacetIntervalRecord>>;
  /**
   * Windows whose judgement was rejected, oldest first. A failed window has no entries, so it can
   * neither enter nor shrink a hit-rate denominator; the record keeps the rejection auditable, and
   * a later successful judgement of the same window drops it. Derivation never reads this list.
   */
  failures?: PersonalityLedgerWindowFailure[];
  frozen?: Partial<Record<PersonalityBigFiveFacet, PersonalityFrozenFacet>>;
  indicatorSetVersion: string;
  /**
   * Quotation fingerprints inherited from a row's legacy `metadata.facetConfirmation`, read as
   * already-consumed messages. Fingerprints are not turned into judgements: they carry no
   * indicator, no code and no window, so converting them would be inventing evidence.
   */
  legacyConsumedMessages?: string[];
  /**
   * Per-window contributions already folded into `rollup`, keyed by windowId. Re-judging a folded
   * window subtracts its old contribution before the new judgement lands, so one
   * `(windowId, indicatorId)` pair is counted once no matter how often it is re-judged.
   */
  rolledWindows?: Record<string, PersonalityLedgerRolledWindow>;
  rollup: Record<string, PersonalityLedgerRollupEntry>;
  version: number;
  windows: PersonalityLedgerWindow[];
}

/** Four presentation bands of one facet. Internal conditions live in the derivation module. */
export type PersonalityFacetTier = 'few' | 'moderate' | 'none' | 'strong';

/** Textual coverage band of one facet: how much of its indicator set has ever been answered. */
export type PersonalityCoverageLevel = 'few' | 'half' | 'most' | 'none';

/**
 * One facet's derived observation. It is the whole contract the page and the injector read: a
 * band, a coverage word and counts that a person can audit. No hit rate, interval or score.
 */
export interface PersonalityFacetObservation {
  /** Indicators with at least one `hit` / `miss`. */
  answeredIndicators: number;
  /** Textual band of `answeredIndicators / totalIndicators`. */
  coverage: PersonalityCoverageLevel;
  facet: PersonalityBigFiveFacet;
  /** Deduplicated by `(indicatorId, messageId)` per §6.2: one utterance is one opportunity. */
  hit: number;
  /** Misses deduplicated the same way. */
  miss: number;
  /** Effective decisions: `hit + miss`. Zero means the hit rate is undefined, not 0.5. */
  n: number;
  /** Windows in which the opportunity did not hold. Never part of a denominator. */
  nA: number;
  pending: number;
  /** Four-band presentation value; `none` means "no data", never "moderate". */
  tier: PersonalityFacetTier;
  /** Indicators in the facet's set. */
  totalIndicators: number;
}
