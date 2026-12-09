import type {
  PersonalityDimensionJudgement,
  PersonalityDimensionKey,
  PersonalityDimensionV3Fields,
  StoredPersonalityDimensionJudgement,
} from '@lobechat/types';
import {
  PERSONALITY_DIMENSION_KEYS,
  PERSONALITY_DIMENSION_POLES,
  PERSONALITY_UNDETERMINED_LEAN,
  PERSONALITY_UNKNOWN_MBTI_LETTER,
} from '@lobechat/types';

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

/** The previous revision this round is resolved against; every field is optional. */
export interface PersonalityDimensionPrevious {
  /** The previous revision's own judgements; they win over the letters implied by `type`. */
  dimensions?: Array<PersonalityDimensionJudgement & PersonalityDimensionV3Fields>;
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

/**
 * Resolves one round of per-dimension judgements against the previous revision.
 *
 * Every dimension is decided on its own, first matching rule wins:
 *
 * 1. The round reports `lean: undetermined`, `clarity: undetermined`, or a lean that is no pole of
 *    that dimension → carry the stored letter as a `weak` judgement; only an `X` (or no previous
 *    revision) stays `X`. A letter held this way is not a new determination: it does not count
 *    towards `insufficientDimensions`, produce a `typeSwitch`, or change `pending`.
 * 2. `weak` with a stored letter → the stored letter is carried; a weak signal never moves one.
 * 3. `weak` with a stored `X` → X stays; only `clear` can fill an undetermined dimension. With no
 *    previous revision at all, this round's weak letter is still taken as is.
 * 4. `clear` and equal to the stored letter → confirmed.
 * 5. `clear`, different, and a stored letter → recorded in `pending` and the stored letter is kept
 *    until `PERSONALITY_DIMENSION_SWITCH_ROUNDS` consecutive rounds report the same new letter.
 * 6. `clear` with a stored `X` (or none) → taken as is.
 *
 * `pending` survives across rounds and is reset when the reported letter changes, which is why the
 * result carries it back out: the caller passes it in again next round. A returned judgement's
 * `clarity` describes the stored letter, so a letter held against this round's evidence reports
 * `weak` while a letter this round supports reports its own clarity.
 *
 * Strength accumulates on the resolved judgement: a `clear` that agrees with the stored letter
 * carries `(previous clearRounds ?? 1) + 1` rounds (`stable` from 2, else `tentative`); any other
 * `clear` outcome (first determination, filling `X`, or a committed switch) starts at
 * `tentative` with 1 round; a held or carried letter is `weak` with 0; genuinely undetermined is
 * `unknown` with 0. `lastChangedVersion` stays `null` here — the service owns revision numbering.
 *
 * Fewer than `PERSONALITY_INSUFFICIENT_UNKNOWN_DIMENSIONS` decided dimensions is only flagged, not
 * thrown: whether such a revision is stored is the service's decision.
 */
export const resolveTypeFromDimensions = ({
  dimensions,
  previous,
}: {
  dimensions: PersonalityDimensionJudgement[];
  previous?: null | PersonalityDimensionPrevious;
}): PersonalityDimensionResolution => {
  const stored = storedLetters(previous);
  const carriedPending = previous?.pending ?? {};
  const previousByDimension = new Map(
    (previous?.dimensions ?? []).map((judgement) => [judgement.dimension, judgement]),
  );
  const resolved: StoredPersonalityDimensionJudgement[] = [];
  const pending: PersonalityDimensionPending = {};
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
    const lean = reported?.lean ?? PERSONALITY_UNDETERMINED_LEAN;
    const decided =
      lean !== PERSONALITY_UNDETERMINED_LEAN &&
      reported?.clarity !== 'undetermined' &&
      isDimensionPole(dimension, lean);

    if (!decided) {
      if (storedIsLetter) {
        resolved.push({
          clarity: 'weak',
          clearRounds: 0,
          dimension,
          lastChangedVersion: null,
          lean: storedLetter as string,
          strength: 'weak',
        });
      } else {
        resolved.push({
          clarity: 'undetermined',
          clearRounds: 0,
          dimension,
          lastChangedVersion: null,
          lean: PERSONALITY_UNDETERMINED_LEAN,
          strength: 'unknown',
        });
      }
      continue;
    }

    if (reported?.clarity === 'weak') {
      if (storedLetter === PERSONALITY_UNKNOWN_MBTI_LETTER) {
        // X means no determination has ever been made. A weak signal cannot make one; only a
        // clear judgement below may fill it, and it must not be recorded as a switch here.
        resolved.push({
          clarity: 'undetermined',
          clearRounds: 0,
          dimension,
          lastChangedVersion: null,
          lean: PERSONALITY_UNDETERMINED_LEAN,
          strength: 'unknown',
        });
        continue;
      }
      if (storedLetter === undefined) {
        changes.push({
          dimension,
          from: PERSONALITY_UNKNOWN_MBTI_LETTER,
          reason: `a weak signal filled it at ${lean}.`,
          to: lean,
        });
      }
      resolved.push({
        clarity: 'weak',
        clearRounds: 0,
        dimension,
        lastChangedVersion: null,
        lean: storedIsLetter ? (storedLetter as string) : lean,
        strength: 'weak',
      });
      continue;
    }

    if (storedIsLetter && lean === storedLetter) {
      const clearRounds = (previousByDimension.get(dimension)?.clearRounds ?? 1) + 1;
      resolved.push({
        clarity: 'clear',
        clearRounds,
        dimension,
        lastChangedVersion: null,
        lean,
        strength: clearRounds >= 2 ? 'stable' : 'tentative',
      });
      continue;
    }

    if (storedIsLetter) {
      const rounds =
        (carriedPending[dimension]?.lean === lean ? (carriedPending[dimension]?.rounds ?? 0) : 0) +
        1;

      if (rounds < PERSONALITY_DIMENSION_SWITCH_ROUNDS) {
        pending[dimension] = { lean, rounds };
        resolved.push({
          clarity: 'weak',
          clearRounds: 0,
          dimension,
          lastChangedVersion: null,
          lean: storedLetter as string,
          strength: 'weak',
        });
        continue;
      }

      changes.push({
        dimension,
        from: storedLetter as string,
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
  };
};
