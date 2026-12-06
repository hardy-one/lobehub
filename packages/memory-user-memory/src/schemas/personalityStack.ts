import type { PersonalityCognitiveFunction } from '@lobechat/types';
import { PERSONALITY_COGNITIVE_FUNCTIONS } from '@lobechat/types';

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
  | 'no-valid-combination'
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

const compareByStrength = (
  strengths: PersonalityFunctionStrengths,
  left: PersonalityCognitiveFunction,
  right: PersonalityCognitiveFunction,
): number => {
  const strengthDelta = assertStrength(strengths, right) - assertStrength(strengths, left);
  if (strengthDelta !== 0) return strengthDelta;
  return (FUNCTION_ORDER.get(left) ?? 0) - (FUNCTION_ORDER.get(right) ?? 0);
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

const isValidAuxiliary = (
  dominant: PersonalityCognitiveFunction,
  auxiliary: PersonalityCognitiveFunction,
): boolean =>
  isExtravertedFunction(dominant) !== isExtravertedFunction(auxiliary) &&
  isJudgingFunction(dominant) !== isJudgingFunction(auxiliary);

export const deriveStackFromType = (type: PersonalityMbtiTypeName): PersonalityFunctionPosition[] =>
  PERSONALITY_TYPE_STACKS[type].map((functionName, index) => ({
    function: functionName,
    position: index + 1,
  }));

/**
 * Derives the four-letter type and the complete eight-function stack from the eight Step 1
 * strengths. The strongest function is dominant; the auxiliary is the strongest function with
 * the opposite attitude and the opposite judging/perceiving role. Type and positions always
 * come from this single source.
 */
export const deriveTypeFromStack = (
  strengths: PersonalityFunctionStrengths,
): DerivedPersonalityStack => {
  for (const functionName of PERSONALITY_COGNITIVE_FUNCTIONS) {
    assertStrength(strengths, functionName);
  }

  const ordered = [...PERSONALITY_COGNITIVE_FUNCTIONS].sort((left, right) =>
    compareByStrength(strengths, left, right),
  );

  for (const dominant of ordered) {
    const auxiliaryCandidates = ordered.filter(
      (candidate) => candidate !== dominant && isValidAuxiliary(dominant, candidate),
    );

    for (const auxiliary of auxiliaryCandidates) {
      const type = typeFromDominantAuxiliary(dominant, auxiliary);
      const stack = PERSONALITY_TYPE_STACKS[type];
      if (stack[0] !== dominant || stack[1] !== auxiliary) continue;

      const positions = deriveStackFromType(type);
      return {
        auxiliary,
        dominant,
        positions,
        reasoning: '',
        type,
      };
    }
  }

  throw new PersonalityStackError(
    'No dominant/auxiliary combination satisfied the MBTI stack rules.',
    'no-valid-combination',
  );
};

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
