import type { PersonalityCognitiveFunction } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import {
  applyTypeHysteresis,
  deriveStackFromType,
  deriveTypeFromStack,
  describeFunctionStackDerivation,
  isRetainedTypeWithinSwitchMargin,
  PERSONALITY_MBTI_TYPES,
  PERSONALITY_TYPE_STACKS,
  PersonalityStackError,
  validateFunctionStack,
} from './personalityStack';

const types = PERSONALITY_MBTI_TYPES;

const strengthsForStack = (
  stack: readonly PersonalityCognitiveFunction[],
): Record<PersonalityCognitiveFunction, number> =>
  Object.fromEntries(
    stack.map((functionName, index) => [functionName, [5, 4.5, 4, 3.5, 3, 2.5, 2, 1.5][index]]),
  ) as Record<PersonalityCognitiveFunction, number>;

describe('deriveTypeFromStack', () => {
  it.each(types)('derives %s from its canonical stack', (type) => {
    const stack = PERSONALITY_TYPE_STACKS[type];
    const derived = deriveTypeFromStack(strengthsForStack(stack));

    expect(derived.type).toBe(type);
    expect(derived.positions).toEqual(deriveStackFromType(type));
  });

  it('derives ESTJ when Te is strongest and Si is the strongest legal auxiliary', () => {
    const derived = deriveTypeFromStack({
      Fe: 3.7,
      Fi: 3.5,
      Ne: 4.1,
      Ni: 3.1,
      Se: 2.2,
      Si: 3.5,
      Te: 4.2,
      Ti: 3.8,
    });

    expect(derived.type).toBe('ESTJ');
    expect(derived.dominant).toBe('Te');
    expect(derived.auxiliary).toBe('Si');
    expect(derived.positions).toEqual([
      { function: 'Te', position: 1 },
      { function: 'Si', position: 2 },
      { function: 'Ne', position: 3 },
      { function: 'Fi', position: 4 },
      { function: 'Ti', position: 5 },
      { function: 'Se', position: 6 },
      { function: 'Ni', position: 7 },
      { function: 'Fe', position: 8 },
    ]);
  });

  it('rejects a strength map that cannot produce a valid stack', () => {
    expect(() =>
      deriveTypeFromStack({
        Fe: 1,
        Fi: 2,
        Ne: 3,
        Ni: 4,
        Se: 5,
        Si: 6,
        Te: 7,
      }),
    ).toThrow(PersonalityStackError);

    expect(() =>
      deriveTypeFromStack({
        Fe: Number.NaN,
        Fi: 2,
        Ne: 3,
        Ni: 4,
        Se: 5,
        Si: 6,
        Te: 7,
        Ti: 8,
      }),
    ).toThrow(/non-finite|Missing/);
  });
});

describe('validateFunctionStack', () => {
  it.each(types)('accepts the canonical %s stack', (type) => {
    expect(validateFunctionStack(deriveStackFromType(type)).type).toBe(type);
  });

  it('rejects positions 1 and 2 with the same attitude', () => {
    const stack = [
      { function: 'Te' as const, position: 1 },
      { function: 'Ne' as const, position: 2 },
      { function: 'Si' as const, position: 3 },
      { function: 'Fi' as const, position: 4 },
      { function: 'Ti' as const, position: 5 },
      { function: 'Se' as const, position: 6 },
      { function: 'Ni' as const, position: 7 },
      { function: 'Fe' as const, position: 8 },
    ];

    expect(() => validateFunctionStack(stack)).toThrow(/opposite attitudes/);
  });

  it('rejects positions 1 and 2 with the same judging/perceiving role', () => {
    const stack = deriveStackFromType('ESTJ').map((item) => {
      if (item.position === 2) return { ...item, function: 'Ti' as const };
      if (item.position === 5) return { ...item, function: 'Si' as const };
      return item;
    });

    expect(() => validateFunctionStack(stack)).toThrow(/alternate judging and perceiving/);
  });

  it('rejects positions 3-8 that do not match the type implied by positions 1-2', () => {
    const stack = deriveStackFromType('ESTJ').map((item) => {
      if (item.position === 3) return { ...item, function: 'Fi' as const };
      if (item.position === 4) return { ...item, function: 'Ne' as const };
      return item;
    });

    expect(() => validateFunctionStack(stack)).toThrow(/does not match/);
  });

  it('rejects duplicate positions and duplicate functions', () => {
    const duplicatePosition = deriveStackFromType('INTJ').map((item) =>
      item.position === 8 ? { ...item, position: 7 } : item,
    );
    expect(() => validateFunctionStack(duplicatePosition)).toThrow(
      /Position 7 is used more than once/,
    );

    const duplicateFunction = deriveStackFromType('INTJ').map((item) =>
      item.position === 8 ? { ...item, function: 'Ni' as const } : item,
    );
    expect(() => validateFunctionStack(duplicateFunction)).toThrow(/Ni is used more than once/);
  });
});

describe('describeFunctionStackDerivation', () => {
  it('records measured strengths and the derived positions', () => {
    const strengths = {
      Fe: 3.7,
      Fi: 3.5,
      Ne: 4.1,
      Ni: 3.1,
      Se: 2.2,
      Si: 3.5,
      Te: 4.2,
      Ti: 3.8,
    };
    const derived = deriveTypeFromStack(strengths);
    const narrative = describeFunctionStackDerivation(derived, strengths);

    expect(narrative).toContain('Te (4.2) is dominant');
    expect(narrative).toContain('Si (3.5)');
    expect(narrative).toContain('ESTJ');
    expect(narrative).toContain('Te(1) Si(2) Ne(3) Fi(4) Ti(5) Se(6) Ni(7) Fe(8)');
    expect(narrative).toContain('strengths are preserved verbatim');
  });
});
/** The stored ISTJ baseline: Si 5 / Te 4. */
const storedIstjStrengths: Record<PersonalityCognitiveFunction, number> = {
  Fe: 1,
  Fi: 3,
  Ne: 2,
  Ni: 0.5,
  Se: 1.5,
  Si: 5,
  Te: 4,
  Ti: 1,
};

describe('applyTypeHysteresis', () => {
  it('derives the type directly when there is no previous revision', () => {
    const strengths = { ...storedIstjStrengths, Si: 4, Te: 5 };
    const derived = deriveTypeFromStack(strengths);
    const { derivation, typeSwitch } = applyTypeHysteresis(derived, strengths, null);

    expect(derived.type).toBe('ESTJ');
    expect(derivation.type).toBe('ESTJ');
    expect(typeSwitch).toBeNull();
  });

  it('keeps ISTJ when ESTJ only leads by one point', () => {
    const strengths = { ...storedIstjStrengths, Si: 4, Te: 5 };
    const { derivation, typeSwitch } = applyTypeHysteresis(
      deriveTypeFromStack(strengths),
      strengths,
      'ISTJ',
    );

    expect(derivation.type).toBe('ISTJ');
    expect(derivation.dominant).toBe('Si');
    expect(derivation.positions).toEqual(deriveStackFromType('ISTJ'));
    expect(typeSwitch).toMatchObject({ applied: false, from: 'ISTJ', to: 'ESTJ' });
    expect(typeSwitch?.reason).toContain('1-point lead');
    expect(typeSwitch?.reason).toContain('below the 2-point minimum');
  });

  it('switches to ESTJ when Te leads Si by three points', () => {
    const strengths = { ...storedIstjStrengths, Si: 2, Te: 5 };
    const { derivation, typeSwitch } = applyTypeHysteresis(
      deriveTypeFromStack(strengths),
      strengths,
      'ISTJ',
    );

    expect(derivation.type).toBe('ESTJ');
    expect(derivation.positions).toEqual(deriveStackFromType('ESTJ'));
    expect(typeSwitch).toMatchObject({ applied: true, from: 'ISTJ', to: 'ESTJ' });
    expect(typeSwitch?.reason).toContain('3-point lead');
  });

  it('records a keep when the strengths still derive the stored type', () => {
    const strengths = storedIstjStrengths;
    const { derivation, typeSwitch } = applyTypeHysteresis(
      deriveTypeFromStack(strengths),
      strengths,
      'ISTJ',
    );

    expect(derivation.type).toBe('ISTJ');
    expect(typeSwitch).toMatchObject({ applied: false, from: 'ISTJ', to: 'ISTJ' });
    expect(typeSwitch?.reason).toContain('still derive it');
  });
});

describe('isRetainedTypeWithinSwitchMargin', () => {
  const retained = deriveTypeFromStack(storedIstjStrengths);

  it('accepts a retained stack whose successor leads by less than the margin', () => {
    const strengths = { ...storedIstjStrengths, Si: 4, Te: 5 };

    expect(
      isRetainedTypeWithinSwitchMargin(deriveTypeFromStack(strengths), retained, strengths),
    ).toBe(true);
  });

  it('rejects a retained stack whose successor clears the margin', () => {
    const strengths = { ...storedIstjStrengths, Si: 2, Te: 5 };

    expect(
      isRetainedTypeWithinSwitchMargin(deriveTypeFromStack(strengths), retained, strengths),
    ).toBe(false);
  });
});
