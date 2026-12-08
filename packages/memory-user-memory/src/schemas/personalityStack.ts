import type {
  PersonalityCognitiveFunction,
  PersonalityDimensionJudgement,
  PersonalityDimensionKey,
} from '@lobechat/types';
import {
  PERSONALITY_COGNITIVE_FUNCTIONS,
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

export const PERSONALITY_TYPE_STACKS: Record<
  PersonalityMbtiTypeName,
  readonly PersonalityCognitiveFunction[]
> = {
  ENFJ: ['Fe', 'Ni', 'Se', 'Ti', 'Fi', 'Ne', 'Si', 'Te'],
  ENFP: ['Ne', 'Fi', 'Te', 'Si', 'Ni', 'Fe', 'Ti', 'Se'],
  ENTJ: ['Te', 'Ni', 'Se', 'Fi', 'Ti', 'Ne', 'Si', 'Fe'],
  ENTP: ['Ne', 'Ti', 'Fe', 'Si', 'Ni', 'Te', 'Fi', 'Se'],
  ESFJ: ['Fe', 'Si', 'Ne', 'Ti', 'Fi', 'Se', 'Ni', 'Te'],
  ESFP: ['Se', 'Fi', 'Te', 'Ni', 'Si', 'Fe', 'Ti', 'Ne'],
  ESTJ: ['Te', 'Si', 'Ne', 'Fi', 'Ti', 'Se', 'Ni', 'Fe'],
  ESTP: ['Se', 'Ti', 'Fe', 'Ni', 'Si', 'Te', 'Fi', 'Ne'],
  INFJ: ['Ni', 'Fe', 'Ti', 'Se', 'Ne', 'Fi', 'Te', 'Si'],
  INFP: ['Fi', 'Ne', 'Si', 'Te', 'Fe', 'Ni', 'Se', 'Ti'],
  INTJ: ['Ni', 'Te', 'Fi', 'Se', 'Ne', 'Ti', 'Fe', 'Si'],
  INTP: ['Ti', 'Ne', 'Si', 'Fe', 'Te', 'Ni', 'Se', 'Fi'],
  ISFJ: ['Si', 'Fe', 'Ti', 'Ne', 'Se', 'Fi', 'Te', 'Ni'],
  ISFP: ['Fi', 'Se', 'Ni', 'Te', 'Fe', 'Si', 'Ne', 'Ti'],
  ISTJ: ['Si', 'Te', 'Fi', 'Ne', 'Se', 'Ti', 'Fe', 'Ni'],
  ISTP: ['Ti', 'Se', 'Ni', 'Fe', 'Te', 'Si', 'Ne', 'Fi'],
};

export type PersonalityFunctionStrengths = Partial<Record<PersonalityCognitiveFunction, number>>;

export interface PersonalityFunctionPosition {
  function: PersonalityCognitiveFunction;
  position: number;
}

export interface DerivedPersonalityStack {
  auxiliary: PersonalityCognitiveFunction;
  dominant: PersonalityCognitiveFunction;
  positions: PersonalityFunctionPosition[];
  reasoning: string;
  type: PersonalityMbtiTypeName;
}

export type PersonalityStackErrorCode =
  | 'duplicate-function'
  | 'duplicate-position'
  | 'invalid-position'
  | 'missing-function'
  | 'missing-strength'
  | 'not-alternating'
  | 'same-attitude'
  | 'unknown-function'
  | 'wrong-stack';

export class PersonalityStackError extends Error {
  constructor(
    message: string,
    readonly code: PersonalityStackErrorCode,
  ) {
    super(message);
    this.name = 'PersonalityStackError';
  }
}

const EXTRAVERTED_FUNCTIONS = new Set<PersonalityCognitiveFunction>(['Se', 'Ne', 'Te', 'Fe']);
const JUDGING_FUNCTIONS = new Set<PersonalityCognitiveFunction>(['Te', 'Ti', 'Fe', 'Fi']);
const FUNCTION_ORDER = new Map(
  PERSONALITY_COGNITIVE_FUNCTIONS.map((functionName, index) => [functionName, index]),
);

export const isExtravertedFunction = (functionName: PersonalityCognitiveFunction): boolean =>
  EXTRAVERTED_FUNCTIONS.has(functionName);

export const isJudgingFunction = (functionName: PersonalityCognitiveFunction): boolean =>
  JUDGING_FUNCTIONS.has(functionName);

const isCognitiveFunction = (value: string): value is PersonalityCognitiveFunction =>
  FUNCTION_ORDER.has(value as PersonalityCognitiveFunction);

const functionLetter = (functionName: PersonalityCognitiveFunction): string => functionName[0];

const assertStrength = (
  strengths: PersonalityFunctionStrengths,
  functionName: PersonalityCognitiveFunction,
): number => {
  const strength = strengths[functionName];
  if (typeof strength !== 'number' || !Number.isFinite(strength)) {
    throw new PersonalityStackError(
      `Missing or non-finite strength for cognitive function ${functionName}.`,
      'missing-strength',
    );
  }
  return strength;
};

const typeFromDominantAuxiliary = (
  dominant: PersonalityCognitiveFunction,
  auxiliary: PersonalityCognitiveFunction,
): PersonalityMbtiTypeName => {
  const attitude = isExtravertedFunction(dominant) ? 'E' : 'I';
  const perceiving = isJudgingFunction(dominant) ? auxiliary : dominant;
  const judging = isJudgingFunction(dominant) ? dominant : auxiliary;
  const extraverted = isExtravertedFunction(dominant) ? dominant : auxiliary;
  const orientation = isJudgingFunction(extraverted) ? 'J' : 'P';

  return `${attitude}${functionLetter(perceiving)}${functionLetter(judging)}${orientation}` as PersonalityMbtiTypeName;
};

export const deriveStackFromType = (type: PersonalityMbtiTypeName): PersonalityFunctionPosition[] =>
  PERSONALITY_TYPE_STACKS[type].map((functionName, index) => ({
    function: functionName,
    position: index + 1,
  }));

/**
 * Validates a supplied eight-position stack. Positions 1 and 2 must be opposite attitudes and
 * one judging plus one perceiving function; all eight positions must match the canonical stack
 * of the type uniquely implied by positions 1 and 2.
 */
export const validateFunctionStack = (
  positions: readonly PersonalityFunctionPosition[],
): DerivedPersonalityStack => {
  if (positions.length !== 8) {
    throw new PersonalityStackError(
      `A function stack must contain exactly 8 positions, received ${positions.length}.`,
      'wrong-stack',
    );
  }

  const byPosition = new Map<number, PersonalityCognitiveFunction>();
  const seenFunctions = new Set<PersonalityCognitiveFunction>();
  for (const item of positions) {
    if (!isCognitiveFunction(item.function)) {
      throw new PersonalityStackError(
        `Unknown cognitive function ${String(item.function)}.`,
        'unknown-function',
      );
    }
    if (!Number.isInteger(item.position) || item.position < 1 || item.position > 8) {
      throw new PersonalityStackError(
        `Position must be an integer from 1 to 8, received ${String(item.position)}.`,
        'invalid-position',
      );
    }
    if (byPosition.has(item.position)) {
      throw new PersonalityStackError(
        `Position ${item.position} is used more than once.`,
        'duplicate-position',
      );
    }
    if (seenFunctions.has(item.function)) {
      throw new PersonalityStackError(
        `Cognitive function ${item.function} is used more than once.`,
        'duplicate-function',
      );
    }
    byPosition.set(item.position, item.function);
    seenFunctions.add(item.function);
  }

  const dominant = byPosition.get(1);
  const auxiliary = byPosition.get(2);
  if (!dominant || !auxiliary) {
    throw new PersonalityStackError(
      'A function stack must define positions 1 and 2.',
      'missing-function',
    );
  }
  if (isExtravertedFunction(dominant) === isExtravertedFunction(auxiliary)) {
    throw new PersonalityStackError(
      `Positions 1 and 2 must have opposite attitudes, received ${dominant} and ${auxiliary}.`,
      'same-attitude',
    );
  }
  if (isJudgingFunction(dominant) === isJudgingFunction(auxiliary)) {
    throw new PersonalityStackError(
      `Positions 1 and 2 must alternate judging and perceiving, received ${dominant} and ${auxiliary}.`,
      'not-alternating',
    );
  }

  const type = typeFromDominantAuxiliary(dominant, auxiliary);
  const canonical = PERSONALITY_TYPE_STACKS[type];
  const deviations = canonical
    .map((functionName, index) =>
      byPosition.get(index + 1) === functionName
        ? null
        : `position ${index + 1} must be ${functionName} for ${type}`,
    )
    .filter(Boolean);
  if (deviations.length > 0) {
    throw new PersonalityStackError(
      `Positions 1 and 2 imply ${type}, but the stack does not match: ${deviations.join('; ')}.`,
      'wrong-stack',
    );
  }

  return {
    auxiliary,
    dominant,
    positions: deriveStackFromType(type),
    reasoning: '',
    type,
  };
};

const formatStrength = (strength: number): string =>
  Number.isInteger(strength)
    ? String(strength)
    : strength.toFixed(2).replace(/0+$/, '').replace(/\.$/, '');

/**
 * Human-readable derivation narrative. It records the measured Step 1 strengths so a reader can
 * verify that only positions were derived and no strength was recomputed.
 */
export const describeFunctionStackDerivation = (
  derivation: DerivedPersonalityStack,
  strengths: PersonalityFunctionStrengths,
): string => {
  const { dominant, auxiliary, type, positions } = derivation;
  const dominantStrength = assertStrength(strengths, dominant);
  const auxiliaryStrength = assertStrength(strengths, auxiliary);
  const extraverted = isExtravertedFunction(dominant) ? dominant : auxiliary;
  const stack = positions.map((item) => `${item.function}(${item.position})`).join(' ');

  return [
    `Function-stack derivation from the Step 1 strengths: strongest function ${dominant} (${formatStrength(dominantStrength)}) is dominant, giving ${isExtravertedFunction(dominant) ? 'E' : 'I'}.`,
    `Auxiliary is the strongest candidate with the opposite attitude and the opposite judging/perceiving role: ${auxiliary} (${formatStrength(auxiliaryStrength)}).`,
    `The extraverted function among positions 1-2 is ${extraverted} (${isJudgingFunction(extraverted) ? 'judging' : 'perceiving'}), so the four-letter type is ${type}.`,
    `Positions 1-8 follow the canonical ${type} stack: ${stack} (dominant, auxiliary, tertiary, inferior | opposite-attitude shadow functions).`,
    `Step 1 strengths are preserved verbatim; only positions were derived.`,
  ].join(' ');
};

/** Consecutive clear rounds a differing letter needs before it replaces the stored one. */
export const PERSONALITY_DIMENSION_SWITCH_ROUNDS = 2;

/** A revision is too thin to keep a type once this many of the four dimensions are `X`. */
export const PERSONALITY_INSUFFICIENT_UNKNOWN_DIMENSIONS = 3;

/** Shared contract for rebuilding judgements from a legacy type; see `@lobechat/types`. */
export { dimensionsFromLegacyType } from '@lobechat/types';
const STACK_SIZE = 8;

/**
 * A letter that cleared nothing yet: it differs from the stored one and waits for
 * `PERSONALITY_DIMENSION_SWITCH_ROUNDS` consecutive rounds, keyed by dimension.
 */
export type PersonalityDimensionPending = Record<string, { lean: string; rounds: number }>;

/** The previous revision this round is resolved against; every field is optional. */
export interface PersonalityDimensionPrevious {
  /** The previous revision's own judgements; they win over the letters implied by `type`. */
  dimensions?: PersonalityDimensionJudgement[];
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
  /** The four dimensions after this round, in `PERSONALITY_DIMENSION_KEYS` order. */
  dimensions: PersonalityDimensionJudgement[];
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
  const resolved: PersonalityDimensionJudgement[] = [];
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
        resolved.push({ clarity: 'weak', dimension, lean: storedLetter as string });
      } else {
        resolved.push({
          clarity: 'undetermined',
          dimension,
          lean: PERSONALITY_UNDETERMINED_LEAN,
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
          dimension,
          lean: PERSONALITY_UNDETERMINED_LEAN,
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
        dimension,
        lean: storedIsLetter ? (storedLetter as string) : lean,
      });
      continue;
    }

    if (storedIsLetter && lean === storedLetter) {
      resolved.push({ clarity: 'clear', dimension, lean });
      continue;
    }

    if (storedIsLetter) {
      const rounds =
        (carriedPending[dimension]?.lean === lean ? (carriedPending[dimension]?.rounds ?? 0) : 0) +
        1;

      if (rounds < PERSONALITY_DIMENSION_SWITCH_ROUNDS) {
        pending[dimension] = { lean, rounds };
        resolved.push({ clarity: 'weak', dimension, lean: storedLetter as string });
        continue;
      }

      changes.push({
        dimension,
        from: storedLetter as string,
        reason: `${rounds} consecutive clear rounds report ${lean}.`,
        to: lean,
      });
      resolved.push({ clarity: 'clear', dimension, lean });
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
    resolved.push({ clarity: 'clear', dimension, lean });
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

export interface DeterminedPersonalityStack {
  /** The leading positions every completion of the type agrees on. */
  positions: PersonalityFunctionPosition[];
  /** The first position the type does not pin down (1-based); `null` when all eight are known. */
  undeterminedFrom: null | number;
}

/** Every sixteen-type name a four-letter type with `X` placeholders can stand for. */
const typeCandidates = (type: string): PersonalityMbtiTypeName[] => {
  if (type.length !== PERSONALITY_DIMENSION_KEYS.length) {
    throw new RangeError(`An MBTI type is four letters long, received ${JSON.stringify(type)}.`);
  }

  let prefixes = [''];
  for (const [index, dimension] of PERSONALITY_DIMENSION_KEYS.entries()) {
    const letter = type[index] as string;
    const poles = PERSONALITY_DIMENSION_POLES[dimension];
    const allowed =
      letter === PERSONALITY_UNKNOWN_MBTI_LETTER
        ? [...poles]
        : poles.includes(letter)
          ? [letter]
          : null;

    if (!allowed) {
      throw new RangeError(
        `${JSON.stringify(letter)} is not a ${dimension} pole, so ${JSON.stringify(type)} is not an MBTI type.`,
      );
    }
    prefixes = prefixes.flatMap((prefix) => allowed.map((pole) => `${prefix}${pole}`));
  }

  return prefixes.filter(isPersonalityMbtiTypeName);
};

/**
 * The part of the eight-function stack a type with undetermined dimensions still fixes.
 *
 * Every completion of the type is enumerated and the positions they share from position 1 onward
 * are kept, so `ISTJ` yields all eight, `ISXJ` yields position 1 only, and `IXTJ` (whose two
 * completions disagree on the dominant function) yields none. Positions after the first
 * disagreement are never claimed, even where two completions happen to agree again.
 */
export const resolveDeterminedStack = (type: string): DeterminedPersonalityStack => {
  const stacks = typeCandidates(type).map((name) => PERSONALITY_TYPE_STACKS[name]);
  const positions: PersonalityFunctionPosition[] = [];

  for (let index = 0; index < STACK_SIZE; index += 1) {
    const functionName = stacks[0]?.[index];
    if (!functionName) break;
    if (!stacks.every((stack) => stack[index] === functionName)) break;
    positions.push({ function: functionName, position: index + 1 });
  }

  return {
    positions,
    undeterminedFrom: positions.length === STACK_SIZE ? null : positions.length + 1,
  };
};
