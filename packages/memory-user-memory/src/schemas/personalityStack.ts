import type {
  PersonalityConfirmation,
  PersonalityDimensionConfirmation,
  PersonalityDimensionJudgement,
  PersonalityDimensionKey,
  PersonalityDimensionStrength,
  PersonalityDimensionTrend,
  PersonalityDimensionV3Fields,
  StoredPersonalityDimensionJudgement,
} from '@lobechat/types';
import {
  PERSONALITY_DIMENSION_KEYS,
  PERSONALITY_DIMENSION_POLES,
  PERSONALITY_UNDETERMINED_LEAN,
  PERSONALITY_UNKNOWN_MBTI_LETTER,
} from '@lobechat/types';

import {
  mergeCountedFingerprints,
  personalityEvidenceFingerprints,
  type PersonalityEvidenceFingerprintSource,
} from './personalityConfirmation';

/**
 * The eight-function stack of every MBTI type, in position order:
 * dominant, auxiliary, tertiary, inferior | opposite-attitude shadow functions.
 */
export const PERSONALITY_MBTI_TYPES = [
  'ENFJ',
  'ENFP',
  'ENTJ',
  'ENTP',
  'ESFJ',
  'ESFP',
  'ESTJ',
  'ESTP',
  'INFJ',
  'INFP',
  'INTJ',
  'INTP',
  'ISFJ',
  'ISFP',
  'ISTJ',
  'ISTP',
] as const;

export type PersonalityMbtiTypeName = (typeof PERSONALITY_MBTI_TYPES)[number];

/**
 * Narrows a stored four-letter type (typed as the four-position template literal) to the concrete
 * type names the stack table is keyed by. Stored documents are schema-validated, so this only
 * tells the type system what the contract already guarantees.
 */
export const isPersonalityMbtiTypeName = (value: string): value is PersonalityMbtiTypeName =>
  (PERSONALITY_MBTI_TYPES as readonly string[]).includes(value);

/** Consecutive clear rounds a differing letter needs before it replaces the stored one. */
export const PERSONALITY_DIMENSION_SWITCH_ROUNDS = 2;

/** A revision is too thin to keep a type once this many of the four dimensions are `X`. */
export const PERSONALITY_INSUFFICIENT_UNKNOWN_DIMENSIONS = 3;

/** Shared contract for rebuilding judgements from a legacy type; see `@lobechat/types`. */
export { dimensionsFromLegacyType } from '@lobechat/types';

/**
 * A letter that cleared nothing yet: it differs from the stored one and waits for
 * `PERSONALITY_DIMENSION_SWITCH_ROUNDS` consecutive rounds, keyed by dimension.
 */
export type PersonalityDimensionPending = Record<string, { lean: string; rounds: number }>;

/**
 * One round's report for one dimension: the model's judgement plus the two inputs the accumulation
 * rules need. `trend` is what changes `clearRounds` / `strength`; an omitted trend means `same`,
 * which is the correct reading for a half carried over from the previous revision.
 */
export interface PersonalityDimensionReport extends PersonalityDimensionJudgement {
  /** Quotations this round cites for the dimension; their fingerprints decide what is new. */
  evidence?: PersonalityEvidenceFingerprintSource[];
  trend?: PersonalityDimensionTrend;
}

/** The previous revision this round is resolved against; every field is optional. */
export interface PersonalityDimensionPrevious {
  /**
   * `metadata.confirmation` of the previous revision: the quotation fingerprints already counted
   * per dimension, and the dedupe baseline for a dimension it has an entry for — even an empty
   * window. The judgements' own evidence is only a fallback for a dimension it has no entry for.
   */
  confirmation?: PersonalityConfirmation;
  /** The previous revision's own judgements; they win over the letters implied by `type`. */
  dimensions?: Array<
    PersonalityDimensionJudgement &
      PersonalityDimensionV3Fields & { evidence?: PersonalityEvidenceFingerprintSource[] }
  >;
  pending?: PersonalityDimensionPending;
  /** The previous revision's four-letter type, possibly containing `X`. */
  type?: string;
}

export interface PersonalityDimensionSwitch {
  /** Always `true`: a held candidate is not a switch and stays `null` on the result instead. */
  applied: boolean;
  /** The dimension whose letter changed this round. */
  dimension: string;
  /** The letter that dimension carried before this round (`X` when undetermined). */
  from: string;
  /** Why the letters moved, quoting the rounds that decided it. */
  reason: string;
  /** The letter that dimension carries now. */
  to: string;
}

export interface PersonalityDimensionResolution {
  /**
   * The confirmation state to persist as `metadata.confirmation`: every dimension's counted
   * quotation fingerprints, previous ones first and capped by the confirmation window. Only the
   * quotations a round actually spent are appended — the ones behind an adopted statement or a
   * waiting candidate — so a round that decided nothing leaves the dimension's list unchanged.
   */
  confirmation: PersonalityConfirmation;
  /** The four dimensions after this round, in `PERSONALITY_DIMENSION_KEYS` order, with v3 strength fields. */
  dimensions: StoredPersonalityDimensionJudgement[];
  /** `true` when at least `PERSONALITY_INSUFFICIENT_UNKNOWN_DIMENSIONS` dimensions stayed genuinely undetermined. */
  insufficientDimensions: boolean;
  /** Carried-over candidates waiting for one more round. */
  pending: PersonalityDimensionPending;
  /** The resolved four-letter type; `X` marks a dimension never determined before or this round. */
  type: string;
  /** `null` unless a letter actually changed this round. */
  typeSwitch: null | PersonalityDimensionSwitch;
  /** What the code had to override because the model's statement broke the trend contract. */
  warnings: string[];
}

const isDimensionPole = (dimension: PersonalityDimensionKey, letter: string): boolean =>
  PERSONALITY_DIMENSION_POLES[dimension].includes(letter);

/**
 * The letters the previous revision carried, per dimension. A previous judgement is more specific
 * than the stored type, so it overrides the letter that `type` implies; an unusable entry keeps the
 * type's letter instead of inventing one.
 */
const storedLetters = (
  previous: null | PersonalityDimensionPrevious | undefined,
): Partial<Record<PersonalityDimensionKey, string>> => {
  const letters: Partial<Record<PersonalityDimensionKey, string>> = {};
  const storedType = previous?.type;

  if (storedType && storedType.length === PERSONALITY_DIMENSION_KEYS.length) {
    for (const [index, key] of PERSONALITY_DIMENSION_KEYS.entries()) {
      const letter = storedType[index];
      if (!letter) continue;
      if (letter === PERSONALITY_UNKNOWN_MBTI_LETTER || isDimensionPole(key, letter)) {
        letters[key] = letter;
      }
    }
  }

  for (const judgement of previous?.dimensions ?? []) {
    if (!isDimensionPole(judgement.dimension, judgement.lean)) {
      if (judgement.lean !== PERSONALITY_UNDETERMINED_LEAN) continue;
      letters[judgement.dimension] = PERSONALITY_UNKNOWN_MBTI_LETTER;
      continue;
    }
    letters[judgement.dimension] = judgement.lean;
  }

  return letters;
};

const formatResolvedType = (dimensions: readonly PersonalityDimensionJudgement[]): string =>
  dimensions
    .map((item) =>
      item.lean === PERSONALITY_UNDETERMINED_LEAN ? PERSONALITY_UNKNOWN_MBTI_LETTER : item.lean,
    )
    .join('');

/** One strength step down, floored at `weak`: `unknown` and `weak` both read `weak`. */
const weakenStrength = (strength: PersonalityDimensionStrength): PersonalityDimensionStrength => {
  if (strength === 'stable') return 'tentative';
  return 'weak';
};

const asStrength = (value: unknown): PersonalityDimensionStrength =>
  value === 'stable' || value === 'tentative' || value === 'weak' ? value : 'unknown';

/**
 * Resolves one round of per-dimension judgements against the previous revision.
 *
 * The letter is decided first, then the accumulation fields — and the accumulation only ever moves
 * on the `trend` the round states, never on `clarity` alone:
 *
 * 1. No usable statement for the dimension (`lean: undetermined`, `clarity: undetermined`, or a lean
 *    that is no pole of the dimension) → **hold**. The previous revision's `lean`, `clarity`,
 *    `strength` and `clearRounds` are carried verbatim; a hold never downgrades a `stable` dimension
 *    to `weak`, and it never counts as a round. `pending` is dropped, because a candidate has no
 *    support in this round's material. With no previous revision the round's own `weak` / `clear`
 *    judgement is still adopted as before — there is nothing to hold on to.
 * 2. `same` → the cumulative fields are carried and nothing else happens. The round spends no
 *    quotation: it decided nothing, so a quotation it only re-read stays available to the round
 *    that confirms the dimension with it. A hold does the same.
 * 3. `stronger`, agreeing with the stored letter, with at least one quotation that was never counted
 *    → `clearRounds + 1` and one strength step up (`weak → tentative → stable`, capped at `stable`).
 *    On a stored `X` this is the first determination: `clearRounds: 1`, `tentative`.
 * 4. `stronger` naming a different letter → recorded in `pending` and the stored letter is kept
 *    until `PERSONALITY_DIMENSION_SWITCH_ROUNDS` rounds each bring a quotation that was not already
 *    counted. Re-reporting the same candidate with the same quotation does not advance the count
 *    and cannot flip the letter; the commit starts at `clearRounds: 1`, `tentative`.
 * 5. `weaker` → `clearRounds - 1` (floor 0) and one strength step down (floor `weak`). The letter
 *    itself never moves on a weakening signal.
 * 6. `new` → first determination when the previous revision held no judgement (no previous revision,
 *    or `X`). A `new` report over an existing judgement is read as `stronger` and reported as a
 *    warning.
 *
 * A `stronger` / `weaker` whose quotations were all counted before is downgraded to `same` with a
 * warning: one utterance may never confirm a dimension twice, however many rounds quote it.
 *
 * `pending` survives across rounds and is reset when the reported letter changes, which is why the
 * result carries it back out: the caller passes it in again next round. A returned judgement's
 * `clarity` describes the stored letter, so a letter held against this round's evidence reports
 * `weak` while a letter this round supports reports its own clarity.
 *
 * Fewer than `PERSONALITY_INSUFFICIENT_UNKNOWN_DIMENSIONS` decided dimensions is only flagged, not
 * thrown: whether such a revision is stored is the service's decision.
 */
export const resolveTypeFromDimensions = ({
  dimensions,
  previous,
}: {
  dimensions: PersonalityDimensionReport[];
  previous?: null | PersonalityDimensionPrevious;
}): PersonalityDimensionResolution => {
  const stored = storedLetters(previous);
  const carriedPending = previous?.pending ?? {};
  const previousByDimension = new Map(
    (previous?.dimensions ?? []).map((judgement) => [judgement.dimension, judgement]),
  );
  const resolved: StoredPersonalityDimensionJudgement[] = [];
  const pending: PersonalityDimensionPending = {};
  const confirmation: PersonalityConfirmation = {};
  const warnings: string[] = [];
  const changes: {
    dimension: PersonalityDimensionKey;
    from: string;
    reason: string;
    to: string;
  }[] = [];

  for (const dimension of PERSONALITY_DIMENSION_KEYS) {
    const reported = dimensions.find((item) => item.dimension === dimension);
    const storedLetter = stored[dimension];
    const storedIsLetter =
      storedLetter !== undefined && storedLetter !== PERSONALITY_UNKNOWN_MBTI_LETTER;
    // The letter a hold / confirm / pending judgement reports; `X` when the revision never
    // determined the dimension. Narrowing it once keeps every write below typed as a letter.
    const storedLetterText = storedIsLetter
      ? (storedLetter as string)
      : PERSONALITY_UNKNOWN_MBTI_LETTER;
    const carried = previousByDimension.get(dimension);
    const candidate = carriedPending[dimension];
    const lean = reported?.lean ?? PERSONALITY_UNDETERMINED_LEAN;
    const isPole = isDimensionPole(dimension, lean);
    const decided =
      lean !== PERSONALITY_UNDETERMINED_LEAN && reported?.clarity !== 'undetermined' && isPole;

    // The dedupe baseline is `metadata.confirmation`, which is authoritative for this dimension as
    // soon as it has an entry there. The stored document's own evidence is display state: a `same`
    // round re-stores the quotations it merely re-read (see `buildDocumentBase`), so counting them
    // from the document again would un-spend what a round already spent and let the next `stronger`
    // round citing them be downgraded. Only a dimension without an entry — a row written before
    // this metadata existed, or a partially written one — falls back to its document evidence. The
    // fallback stays per dimension and never runs for a tracked one, so an evicted fingerprint
    // cannot return through the document either.
    const confirmed = previous?.confirmation?.[dimension];
    const counted = mergeCountedFingerprints(
      confirmed?.counted ?? [],
      confirmed ? [] : personalityEvidenceFingerprints(carried?.evidence ?? []),
    );
    const fresh = personalityEvidenceFingerprints(reported?.evidence ?? []);
    const hasNewFingerprint = fresh.some((fingerprint) => !counted.includes(fingerprint));
    // The baseline is what the dimension carries until this round spends a quotation on a decision
    // it actually takes (see `countFingerprints`). A round that decides nothing therefore keeps
    // every fingerprint it merely re-read available to the round that finally confirms it.
    confirmation[dimension] = { counted } satisfies PersonalityDimensionConfirmation;

    /**
     * Spends this round's quotations: they become counted, which stops a later round from reading
     * the same utterance as fresh evidence. Called by every path that adopts the round's statement
     * — a confirmation, a weakening, a first determination, and a candidate entering or holding
     * `pending`. `same` and every `hold` never call it: nothing was decided, so nothing is spent.
     */
    const countFingerprints = () => {
      confirmation[dimension] = {
        counted: mergeCountedFingerprints(counted, fresh),
      } satisfies PersonalityDimensionConfirmation;
    };

    /** Carries the previous revision's judgement verbatim: a hold moves nothing. */
    const hold = (): StoredPersonalityDimensionJudgement => {
      if (!storedIsLetter) {
        return {
          clarity: carried?.clarity ?? 'undetermined',
          clearRounds: carried?.clearRounds ?? 0,
          dimension,
          lastChangedVersion: null,
          lean: PERSONALITY_UNDETERMINED_LEAN,
          strength: carried ? asStrength(carried.strength) : 'unknown',
        };
      }

      return {
        clarity: carried?.clarity ?? 'weak',
        clearRounds: carried?.clearRounds ?? 0,
        dimension,
        lastChangedVersion: null,
        lean: storedLetterText,
        strength: carried ? asStrength(carried.strength) : 'weak',
      };
    };

    /**
     * Keeps a waiting candidate that this round still names but cannot confirm with a new
     * quotation, so a duplicate quotation does not restart the two-round count.
     */
    const keepCandidate = () => {
      if (candidate && candidate.lean === lean) pending[dimension] = candidate;
    };

    if (!decided) {
      // Rule 1: nothing was said about this dimension, so nothing may move.
      resolved.push(hold());
      continue;
    }

    if (!previous) {
      // A first revision has nothing to hold on to; its own judgement is taken as it stands.
      countFingerprints();

      if (reported?.clarity === 'weak') {
        changes.push({
          dimension,
          from: PERSONALITY_UNKNOWN_MBTI_LETTER,
          reason: `a weak signal filled it at ${lean}.`,
          to: lean,
        });
        resolved.push({
          clarity: 'weak',
          clearRounds: 0,
          dimension,
          lastChangedVersion: null,
          lean,
          strength: 'weak',
        });
        continue;
      }

      resolved.push({
        clarity: reported?.clarity ?? 'clear',
        clearRounds: 1,
        dimension,
        lastChangedVersion: null,
        lean,
        strength: 'tentative',
      });
      continue;
    }

    // The trend the model stated. A carried judgement states nothing, which reads as `same`.
    let trend: PersonalityDimensionTrend = reported?.trend ?? 'same';
    let duplicateQuotation = false;

    if ((trend === 'stronger' || trend === 'weaker') && !hasNewFingerprint) {
      warnings.push(
        `${dimension}: trend ${trend} cited only quotations that were already counted, so it was ` +
          'read as same and the accumulated strength was left unchanged.',
      );
      trend = 'same';
      duplicateQuotation = true;
    }

    if (trend === 'new' && (storedIsLetter || carried)) {
      warnings.push(
        `${dimension}: trend new was reported although the previous revision already held a ` +
          'judgement; it was read as stronger.',
      );
      trend = 'stronger';
    }

    if ((trend === 'new' || trend === 'stronger') && !storedIsLetter) {
      if (reported?.clarity !== 'clear') {
        // Only a clear statement may fill a dimension that was never determined.
        warnings.push(
          `${dimension}: trend ${trend} reported ${reported?.clarity ?? 'unknown'} clarity, which ` +
            'cannot determine the dimension; it stays undetermined.',
        );
        resolved.push(hold());
        continue;
      }

      countFingerprints();

      if (storedLetter === PERSONALITY_UNKNOWN_MBTI_LETTER) {
        changes.push({
          dimension,
          from: PERSONALITY_UNKNOWN_MBTI_LETTER,
          reason: `the previous revision left ${dimension} undetermined.`,
          to: lean,
        });
      }

      resolved.push({
        clarity: 'clear',
        clearRounds: 1,
        dimension,
        lastChangedVersion: null,
        lean,
        strength: 'tentative',
      });
      continue;
    }

    if (trend === 'new' || trend === 'stronger') {
      if (reported?.clarity !== 'clear') {
        // A hint is not a confirmation: only a clear statement may add a clear round.
        warnings.push(
          `${dimension}: trend ${trend} reported ${reported?.clarity ?? 'unknown'} clarity, so the ` +
            'accumulated strength was left unchanged.',
        );
        resolved.push(hold());
        continue;
      }

      countFingerprints();

      if (lean === storedLetter) {
        // Rule 3: a new quotation in the same direction confirms the stored letter.
        const seeded = carried?.clearRounds ?? 1;
        const clearRounds = seeded + 1;
        resolved.push({
          clarity: 'clear',
          clearRounds,
          dimension,
          lastChangedVersion: null,
          lean: storedLetterText,
          strength: clearRounds >= 2 ? 'stable' : 'tentative',
        });
        continue;
      }

      // Rule 4: a differing letter waits for a second round with its own new quotation.
      const rounds = (candidate?.lean === lean ? (candidate?.rounds ?? 0) : 0) + 1;

      if (rounds < PERSONALITY_DIMENSION_SWITCH_ROUNDS) {
        pending[dimension] = { lean, rounds };
        resolved.push({
          clarity: 'weak',
          clearRounds: 0,
          dimension,
          lastChangedVersion: null,
          lean: storedLetterText,
          strength: 'weak',
        });
        continue;
      }

      changes.push({
        dimension,
        from: storedLetterText,
        reason: `${rounds} consecutive clear rounds report ${lean}.`,
        to: lean,
      });
      resolved.push({
        clarity: 'clear',
        clearRounds: 1,
        dimension,
        lastChangedVersion: null,
        lean,
        strength: 'tentative',
      });
      continue;
    }

    if (trend === 'weaker') {
      if (!storedIsLetter) {
        warnings.push(
          `${dimension}: trend weaker was reported for a dimension with no stored judgement; it ` +
            'stays undetermined.',
        );
        resolved.push(hold());
        continue;
      }

      countFingerprints();

      // Rule 5: a weakening signal lowers the strength but never moves the letter.
      const clearRounds = Math.max(0, (carried?.clearRounds ?? 0) - 1);
      const previousStrength = carried ? asStrength(carried.strength) : 'weak';
      resolved.push({
        clarity: 'weak',
        clearRounds,
        dimension,
        lastChangedVersion: null,
        lean: storedLetterText,
        strength: weakenStrength(previousStrength),
      });
      continue;
    }

    // Rule 2: `same`. A waiting candidate stays only when this round named it again with a
    // quotation that was already counted: the count does not advance, and a duplicate quotation
    // cannot restart it either.
    if (duplicateQuotation) keepCandidate();
    resolved.push(hold());
  }

  const type = formatResolvedType(resolved);
  const unknownCount = resolved.filter(
    (item) => item.lean === PERSONALITY_UNDETERMINED_LEAN,
  ).length;
  const firstChange = changes[0];
  const storedType = PERSONALITY_DIMENSION_KEYS.map(
    (dimension) => stored[dimension] ?? PERSONALITY_UNKNOWN_MBTI_LETTER,
  ).join('');

  return {
    confirmation,
    dimensions: resolved,
    insufficientDimensions: unknownCount >= PERSONALITY_INSUFFICIENT_UNKNOWN_DIMENSIONS,
    pending,
    type,
    typeSwitch: firstChange
      ? {
          applied: true,
          dimension: firstChange.dimension,
          from: firstChange.from,
          reason: [
            `Type ${storedType} → ${type}.`,
            ...changes.map(
              (change) => `${change.dimension} ${change.from} → ${change.to}: ${change.reason}`,
            ),
          ].join(' '),
          to: firstChange.to,
        }
      : null,
    warnings,
  };
};
