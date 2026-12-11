import type {
  PersonalityDimensionClarity,
  PersonalityDimensionJudgement,
  PersonalityDimensionKey,
  PersonalityDimensionTrend,
} from '@lobechat/types';
import { PERSONALITY_DIMENSION_KEYS } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { readPersonalityConfirmation } from './personalityConfirmation';
import { type PersonalityDimensionReport, resolveTypeFromDimensions } from './personalityStack';

/** One quotation, tagged so consecutive rounds can cite genuinely new material. */
const quote = (dimension: PersonalityDimensionKey, tag: string) => ({
  messageId: `msg-${dimension}-${tag}`,
  quote: `User says the ${dimension} observation ${tag}.`,
  rationale: `User says this ${dimension} observation supports the dimension.`,
});

/** One round where all four dimensions are reported with the same clarity and trend. */
const four = (
  letters: string,
  clarity: PersonalityDimensionClarity = 'clear',
  trend?: PersonalityDimensionTrend,
  tag = 'r1',
): PersonalityDimensionReport[] =>
  PERSONALITY_DIMENSION_KEYS.map((dimension, index) => ({
    clarity,
    dimension,
    evidence: trend && trend !== 'same' ? [quote(dimension, tag)] : [],
    lean: letters[index] as string,
    trend,
  }));

/** One round with per-dimension clarity and trend, for the mixed-signal cases. */
const round = (
  entries: Array<
    [
      PersonalityDimensionKey,
      string,
      PersonalityDimensionClarity?,
      PersonalityDimensionTrend?,
      string?,
    ]
  >,
): PersonalityDimensionReport[] =>
  entries.map(([dimension, lean, clarity = 'clear', trend, tag = 'r1']) => ({
    clarity,
    dimension,
    evidence: trend && trend !== 'same' ? [quote(dimension, tag)] : [],
    lean,
    trend,
  }));

const judgementOf = (
  dimensions: readonly PersonalityDimensionJudgement[],
  dimension: PersonalityDimensionKey,
) => dimensions.find((item) => item.dimension === dimension);

describe('resolveTypeFromDimensions', () => {
  describe('the decision table', () => {
    it('carries a stored letter when the round reports undetermined for that dimension', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I'],
          ['SN', 'S'],
          ['TF', 'undetermined'],
          ['JP', 'J'],
        ]),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(judgementOf(result.dimensions, 'TF')).toEqual({
        clarity: 'weak',
        clearRounds: 0,
        dimension: 'TF',
        lastChangedVersion: null,
        lean: 'T',
        strength: 'weak',
      });
      expect(result.typeSwitch).toBeNull();
      expect(result.pending).toEqual({});
    });

    it('keeps X when the first revision reports undetermined for a dimension', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I'],
          ['SN', 'S'],
          ['TF', 'undetermined'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('ISXJ');
      expect(judgementOf(result.dimensions, 'TF')).toEqual({
        clarity: 'undetermined',
        clearRounds: 0,
        dimension: 'TF',
        lastChangedVersion: null,
        lean: 'undetermined',
        strength: 'unknown',
      });
    });

    it('keeps X when the previous revision also left that dimension X', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I'],
          ['SN', 'S'],
          ['TF', 'undetermined'],
          ['JP', 'J'],
        ]),
        previous: { type: 'ISXJ' },
      });

      expect(result.type).toBe('ISXJ');
      expect(judgementOf(result.dimensions, 'TF')).toEqual({
        clarity: 'undetermined',
        clearRounds: 0,
        dimension: 'TF',
        lastChangedVersion: null,
        lean: 'undetermined',
        strength: 'unknown',
      });
    });

    it('keeps a stored X when this round only has a weak signal', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I'],
          ['SN', 'S'],
          ['TF', 'F', 'weak'],
          ['JP', 'J'],
        ]),
        previous: { type: 'ISXJ' },
      });

      expect(result.type).toBe('ISXJ');
      expect(judgementOf(result.dimensions, 'TF')).toEqual({
        clarity: 'undetermined',
        clearRounds: 0,
        dimension: 'TF',
        lastChangedVersion: null,
        lean: 'undetermined',
        strength: 'unknown',
      });
      expect(result.typeSwitch).toBeNull();
    });
    it('accepts a weak F on the first revision because there is no stored X to protect', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I'],
          ['SN', 'S'],
          ['TF', 'F', 'weak'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      // With no previous revision, weak evidence is still adopted. The separate
      // "stored X stays X on a weak F" case above covers the rule-3 protection.
      expect(result.type).toBe('ISFJ');
      expect(judgementOf(result.dimensions, 'TF')).toEqual({
        clarity: 'weak',
        clearRounds: 0,
        dimension: 'TF',
        lastChangedVersion: null,
        lean: 'F',
        strength: 'weak',
      });
      expect(result.typeSwitch).toMatchObject({ dimension: 'TF', from: 'X', to: 'F' });
    });

    it('does not count carried letters as X or trigger the material floor', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'undetermined'],
          ['SN', 'undetermined'],
          ['TF', 'T'],
          ['JP', 'undetermined'],
        ]),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(result.dimensions.filter((item) => item.lean === 'X')).toHaveLength(0);
      expect(result.insufficientDimensions).toBe(false);
      expect(result.typeSwitch).toBeNull();
    });

    it('row 1 — an undetermined lean turns the dimension into X on a first revision', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'undetermined'],
          ['SN', 'S'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('XSTJ');
      expect(judgementOf(result.dimensions, 'EI')).toEqual({
        clarity: 'undetermined',
        clearRounds: 0,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'undetermined',
        strength: 'unknown',
      });
    });

    it('row 1 — an undetermined clarity is no signal even when it names a pole', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'E', 'undetermined'],
          ['SN', 'S'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('XSTJ');
    });

    it('row 2 — a weak signal carries the letter the previous revision stored', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'E', 'weak'],
          ['SN', 'S'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(judgementOf(result.dimensions, 'EI')).toEqual({
        clarity: 'weak',
        clearRounds: 0,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'I',
        strength: 'weak',
      });
      expect(result.typeSwitch).toBeNull();
    });

    it('row 3 — a stored X stays X when this round only has a weak signal', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'E', 'weak'],
          ['SN', 'S'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: { type: 'XSTJ' },
      });

      expect(result.type).toBe('XSTJ');
      expect(judgementOf(result.dimensions, 'EI')).toEqual({
        clarity: 'undetermined',
        clearRounds: 0,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'undetermined',
        strength: 'unknown',
      });
      expect(result.typeSwitch).toBeNull();
    });

    it('row 4 — a clear signal that agrees with the stored letter confirms it', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('ISTJ', 'clear', 'stronger'),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(judgementOf(result.dimensions, 'EI')).toEqual({
        clarity: 'clear',
        clearRounds: 2,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'I',
        strength: 'stable',
      });
      expect(result.pending).toEqual({});
      expect(result.typeSwitch).toBeNull();
    });

    it('row 5 — a clear but differing letter is held in pending, not applied', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('ESTJ', 'clear', 'stronger'),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(result.pending).toEqual({ EI: { lean: 'E', rounds: 1 } });
      expect(result.typeSwitch).toBeNull();
    });

    it('row 6 — a clear signal fills a dimension the previous revision left X', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('ESTJ', 'clear', 'stronger'),
        previous: { type: 'XSTJ' },
      });

      expect(result.type).toBe('ESTJ');
      expect(result.typeSwitch).toMatchObject({
        applied: true,
        dimension: 'EI',
        from: 'X',
        to: 'E',
      });
      expect(result.typeSwitch?.reason).toContain('left EI undetermined');
    });
  });

  describe('pending candidates', () => {
    it('commits only on the second consecutive round that reports the new letter', () => {
      const first = resolveTypeFromDimensions({
        dimensions: four('ESTJ', 'clear', 'stronger', 'r1'),
        previous: { type: 'ISTJ' },
      });
      const second = resolveTypeFromDimensions({
        dimensions: four('ESTJ', 'clear', 'stronger', 'r2'),
        previous: {
          confirmation: first.confirmation,
          pending: first.pending,
          type: first.type,
        },
      });

      expect(first.type).toBe('ISTJ');
      expect(second.type).toBe('ESTJ');
      expect(second.pending).toEqual({});
      expect(second.typeSwitch).toMatchObject({ dimension: 'EI', from: 'I', to: 'E' });
      expect(second.typeSwitch?.reason).toContain('2 consecutive clear rounds report E');
    });

    it('clears the candidate when the round goes back to the stored letter', () => {
      const first = resolveTypeFromDimensions({
        dimensions: four('ESTJ', 'clear', 'stronger', 'r1'),
        previous: { type: 'ISTJ' },
      });
      const back = resolveTypeFromDimensions({
        dimensions: four('ISTJ', 'clear', 'same'),
        previous: { confirmation: first.confirmation, pending: first.pending, type: 'ISTJ' },
      });

      expect(back.type).toBe('ISTJ');
      expect(back.pending).toEqual({});
      expect(back.typeSwitch).toBeNull();
    });

    it('holds every dimension that is still waiting after one round', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('ENFP', 'clear', 'stronger'),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(result.pending).toEqual({
        EI: { lean: 'E', rounds: 1 },
        JP: { lean: 'P', rounds: 1 },
        SN: { lean: 'N', rounds: 1 },
        TF: { lean: 'F', rounds: 1 },
      });
    });

    it('commits every dimension that holds its new letter for two rounds', () => {
      const first = resolveTypeFromDimensions({
        dimensions: four('ENFP', 'clear', 'stronger', 'r1'),
        previous: { type: 'ISTJ' },
      });
      const second = resolveTypeFromDimensions({
        dimensions: four('ENFP', 'clear', 'stronger', 'r2'),
        previous: {
          confirmation: first.confirmation,
          pending: first.pending,
          type: first.type,
        },
      });

      expect(second.type).toBe('ENFP');
      expect(second.pending).toEqual({});
      expect(second.typeSwitch).toMatchObject({ dimension: 'EI', from: 'I', to: 'E' });
      expect(second.typeSwitch?.reason).toContain('Type ISTJ → ENFP.');
      expect(second.typeSwitch?.reason).toContain('JP J → P');
    });

    it('drops a candidate the round no longer supports at all', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'E', 'weak'],
          ['SN', 'S'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: { pending: { EI: { lean: 'E', rounds: 1 } }, type: 'ISTJ' },
      });

      expect(result.pending).toEqual({});
    });
  });

  describe('material floor', () => {
    it('flags a revision with three undetermined dimensions', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'undetermined'],
          ['SN', 'undetermined'],
          ['TF', 'undetermined'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('XXXJ');
      expect(result.insufficientDimensions).toBe(true);
    });

    it('flags a revision with four undetermined dimensions', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('XXXX', 'undetermined'),
        previous: null,
      });

      expect(result.type).toBe('XXXX');
      expect(result.insufficientDimensions).toBe(true);
    });

    it('accepts a revision with two undetermined dimensions', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'undetermined'],
          ['SN', 'undetermined'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('XXTJ');
      expect(result.insufficientDimensions).toBe(false);
    });
  });

  describe('previous revisions', () => {
    it('takes a first revision as is, weak signals included', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I', 'weak'],
          ['SN', 'S', 'weak'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('ISTJ');
      expect(result.pending).toEqual({});
      expect(result.typeSwitch).toMatchObject({ dimension: 'EI', from: 'X', to: 'I' });
    });

    it('reads the stored letters from the previous judgements when there is no stored type', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('ESTJ', 'clear', 'stronger', 'r1'),
        previous: { dimensions: four('ISTJ') },
      });

      expect(result.type).toBe('ISTJ');
      expect(result.pending).toEqual({ EI: { lean: 'E', rounds: 1 } });
    });
  });

  describe('strength accumulation', () => {
    it('promotes a dimension to stable after two consecutive clear rounds in the same direction', () => {
      const first = resolveTypeFromDimensions({ dimensions: four('ISTJ'), previous: null });
      const second = resolveTypeFromDimensions({
        dimensions: four('ISTJ', 'clear', 'stronger', 'r2'),
        previous: {
          confirmation: first.confirmation,
          dimensions: first.dimensions,
          type: first.type,
        },
      });

      expect(judgementOf(first.dimensions, 'EI')).toMatchObject({
        clearRounds: 1,
        strength: 'tentative',
      });
      expect(judgementOf(second.dimensions, 'EI')).toEqual({
        clarity: 'clear',
        clearRounds: 2,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'I',
        strength: 'stable',
      });
    });

    it('keeps a single clear round tentative', () => {
      const result = resolveTypeFromDimensions({ dimensions: four('ISTJ'), previous: null });

      expect(judgementOf(result.dimensions, 'EI')).toEqual({
        clarity: 'clear',
        clearRounds: 1,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'I',
        strength: 'tentative',
      });
    });

    it('records only pending on the first round of a switch and commits tentative on the second', () => {
      const first = resolveTypeFromDimensions({
        dimensions: four('ESTJ', 'clear', 'stronger', 'r1'),
        previous: { type: 'ISTJ' },
      });
      const second = resolveTypeFromDimensions({
        dimensions: four('ESTJ', 'clear', 'stronger', 'r2'),
        previous: {
          confirmation: first.confirmation,
          dimensions: first.dimensions,
          pending: first.pending,
          type: first.type,
        },
      });

      expect(first.type).toBe('ISTJ');
      expect(first.pending).toEqual({ EI: { lean: 'E', rounds: 1 } });
      expect(judgementOf(first.dimensions, 'EI')).toEqual({
        clarity: 'weak',
        clearRounds: 0,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'I',
        strength: 'weak',
      });
      expect(second.type).toBe('ESTJ');
      expect(judgementOf(second.dimensions, 'EI')).toEqual({
        clarity: 'clear',
        clearRounds: 1,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'E',
        strength: 'tentative',
      });
    });
  });
});

describe('trend-driven accumulation', () => {
  /** The four judgements of one round, all stored as `stable` after two clear rounds. */
  const stableFour = (letters = 'ISTJ') => ({
    dimensions: four(letters).map((item) => ({
      ...item,
      clarity: 'clear' as const,
      clearRounds: 2,
      evidence: [quote(item.dimension, 'r1')],
      strength: 'stable' as const,
    })),
    type: letters,
  });

  const previousOf = (resolution: ReturnType<typeof resolveTypeFromDimensions>) => ({
    confirmation: resolution.confirmation,
    dimensions: resolution.dimensions,
    pending: resolution.pending,
    type: resolution.type,
  });

  it('does not raise clearRounds or strength when the same quotation is reported stronger five times', () => {
    // Two distinct quotations first, so the dimension is genuinely stable before the repeats.
    const first = resolveTypeFromDimensions({
      dimensions: four('ISTJ', 'clear', 'stronger', 'r1'),
      previous: null,
    });
    const second = resolveTypeFromDimensions({
      dimensions: four('ISTJ', 'clear', 'stronger', 'r2'),
      previous: previousOf(first),
    });

    expect(judgementOf(second.dimensions, 'EI')).toMatchObject({
      clearRounds: 2,
      strength: 'stable',
    });

    // Before the trend contract this window — the same conversation re-reported every hour — took
    // EI to clearRounds 7 / stable. The dedupe keeps it at the two rounds it actually earned.
    let latest = second;
    for (let round = 0; round < 5; round += 1) {
      latest = resolveTypeFromDimensions({
        dimensions: four('ISTJ', 'clear', 'stronger', 'r2'),
        previous: previousOf(latest),
      });

      expect(judgementOf(latest.dimensions, 'EI')).toMatchObject({
        clearRounds: 2,
        strength: 'stable',
      });
    }

    expect(latest.type).toBe('ISTJ');
    expect(latest.warnings.join(' ')).toContain('already counted');
    // The repeated quotation is still counted once, not once per round.
    expect(latest.confirmation.EI?.counted).toEqual(['m:msg-EI-r1', 'm:msg-EI-r2']);
  });

  it('promotes to stable only after two rounds each bring their own new quotation', () => {
    const first = resolveTypeFromDimensions({
      dimensions: four('ISTJ', 'clear', 'stronger', 'r1'),
      previous: null,
    });
    const second = resolveTypeFromDimensions({
      dimensions: four('ISTJ', 'clear', 'stronger', 'r2'),
      previous: previousOf(first),
    });

    expect(judgementOf(first.dimensions, 'EI')).toMatchObject({
      clearRounds: 1,
      strength: 'tentative',
    });
    expect(judgementOf(second.dimensions, 'EI')).toMatchObject({
      clearRounds: 2,
      strength: 'stable',
    });
    expect(second.warnings).toEqual([]);
  });

  /** One round whose EI report quotes `tags` with an explicit clarity and trend. */
  const eiRound = (params: {
    clarity: PersonalityDimensionClarity;
    lean?: string;
    tags: string[];
    trend: PersonalityDimensionTrend;
  }): PersonalityDimensionReport[] => [
    {
      clarity: params.clarity,
      dimension: 'EI',
      evidence: params.tags.map((tag) => quote('EI', tag)),
      lean: params.lean ?? 'I',
      trend: params.trend,
    },
    // The other three dimensions state nothing, so only EI can move.
    ...round([
      ['SN', 'S'],
      ['TF', 'T'],
      ['JP', 'J'],
    ]),
  ];

  /** A stored revision whose EI is one clear round in, so the next confirmation is observable. */
  const eiOneRoundIn = () => ({
    dimensions: four('ISTJ').map((item) =>
      item.dimension === 'EI'
        ? { ...item, clarity: 'clear' as const, clearRounds: 1, strength: 'tentative' as const }
        : item,
    ),
    type: 'ISTJ',
  });

  it('does not spend a same round’s quotation on the round that really confirms it', () => {
    // Round 1 re-reads the same conversation and states `same` while quoting X. Nothing was
    // decided, so X was not spent: a later round that cites it is bringing evidence, not a repeat.
    const sameRound = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'clear', tags: ['x'], trend: 'same' }),
      previous: eiOneRoundIn(),
    });

    expect(sameRound.confirmation.EI?.counted).toEqual([]);
    expect(sameRound.warnings).toEqual([]);
    expect(judgementOf(sameRound.dimensions, 'EI')).toMatchObject({
      clearRounds: 1,
      strength: 'tentative',
    });

    const confirmer = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'clear', tags: ['x'], trend: 'stronger' }),
      previous: previousOf(sameRound),
    });

    // Citing X again, now as a confirmation: it counts one clear round instead of reading as a
    // duplicate of a round that decided nothing.
    expect(judgementOf(confirmer.dimensions, 'EI')).toMatchObject({
      clearRounds: 2,
      strength: 'stable',
    });
    expect(confirmer.warnings).toEqual([]);
    expect(confirmer.confirmation.EI?.counted).toEqual(['m:msg-EI-x']);
  });

  it('counts a same round’s quotation only when the confirming round also brings a new one', () => {
    // The same two rounds, with the confirming round quoting X plus a genuinely new Y.
    const sameRound = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'clear', tags: ['x'], trend: 'same' }),
      previous: eiOneRoundIn(),
    });
    const confirmer = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'clear', tags: ['x', 'y'], trend: 'stronger' }),
      previous: previousOf(sameRound),
    });

    expect(judgementOf(confirmer.dimensions, 'EI')).toMatchObject({
      clearRounds: 2,
      strength: 'stable',
    });
    expect(confirmer.warnings).toEqual([]);
    expect(confirmer.confirmation.EI?.counted).toEqual(['m:msg-EI-x', 'm:msg-EI-y']);
  });

  it('counts a confirmation that re-cites the quotation a persisted same round stored', () => {
    // The shape a persisted revision really has: the `same` round kept quoting X, so the document
    // carries it for the reader, while `metadata.confirmation` says nothing was counted for EI.
    // The document is display state; only the metadata decides what was already spent.
    const previous = {
      confirmation: { EI: { counted: [] } },
      dimensions: four('ISTJ').map((item) =>
        item.dimension === 'EI'
          ? {
              ...item,
              clarity: 'clear' as const,
              clearRounds: 1,
              evidence: [quote('EI', 'x')],
              strength: 'tentative' as const,
            }
          : item,
      ),
      type: 'ISTJ',
    };

    const confirmer = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'clear', tags: ['x'], trend: 'stronger' }),
      previous,
    });

    // Citing X here is the confirmation the `same` round did not spend, not a duplicate.
    expect(judgementOf(confirmer.dimensions, 'EI')).toMatchObject({
      clearRounds: 2,
      strength: 'stable',
    });
    expect(confirmer.warnings).toEqual([]);
    expect(confirmer.confirmation.EI?.counted).toEqual(['m:msg-EI-x']);
  });

  it('keeps a same round’s quotation unspent through a stored-metadata round trip', () => {
    // The production shape: the round's confirmation is serialized into JSONB and read back before
    // the next round sees it, and the same round's quotation is stored on the document it wrote.
    const sameRound = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'clear', tags: ['x'], trend: 'same' }),
      previous: eiOneRoundIn(),
    });
    const stored = readPersonalityConfirmation(structuredClone(sameRound.confirmation));

    expect(stored.EI).toEqual({ counted: [] });

    const confirmer = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'clear', tags: ['x'], trend: 'stronger' }),
      previous: {
        confirmation: stored,
        dimensions: four('ISTJ').map((item) =>
          item.dimension === 'EI'
            ? {
                ...item,
                clarity: 'clear' as const,
                clearRounds: 1,
                evidence: [quote('EI', 'x')],
                strength: 'tentative' as const,
              }
            : item,
        ),
        pending: sameRound.pending,
        type: sameRound.type,
      },
    });

    expect(judgementOf(confirmer.dimensions, 'EI')).toMatchObject({
      clearRounds: 2,
      strength: 'stable',
    });
    expect(confirmer.warnings).toEqual([]);
  });

  it('does not pour the previous document’s evidence back into the counted window', () => {
    // The window is full and the document still quotes two older observations. They were evicted
    // from the window, so metadata no longer counts them; re-admitting them would both revive a
    // spent quotation and push the oldest counted ones out.
    const counted = Array.from({ length: 40 }, (_, index) => `m:msg-EI-c${index}`);
    const previous = {
      confirmation: { EI: { counted } },
      dimensions: four('ISTJ').map((item) =>
        item.dimension === 'EI'
          ? {
              ...item,
              clarity: 'clear' as const,
              clearRounds: 2,
              evidence: [quote('EI', 'evicted-1'), quote('EI', 'evicted-2')],
              strength: 'stable' as const,
            }
          : item,
      ),
      type: 'ISTJ',
    };

    const held = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'clear', tags: ['r-new'], trend: 'same' }),
      previous,
    });

    expect(held.confirmation.EI?.counted).toEqual(counted);
  });

  it('still degrades a stronger round that only re-cites a quotation it already counted', () => {
    // The other direction of the same rule: a quotation spent on a real confirmation may not
    // confirm the dimension a second time.
    const first = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'clear', tags: ['r1'], trend: 'stronger' }),
      previous: null,
    });
    expect(first.confirmation.EI?.counted).toEqual(['m:msg-EI-r1']);

    const repeated = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'clear', tags: ['r1'], trend: 'stronger' }),
      previous: previousOf(first),
    });

    expect(judgementOf(repeated.dimensions, 'EI')).toMatchObject({
      clearRounds: 1,
      strength: 'tentative',
    });
    expect(repeated.warnings.join(' ')).toContain('already counted');
    expect(repeated.confirmation.EI?.counted).toEqual(['m:msg-EI-r1']);
  });

  it('counts a pending candidate’s first quotation, so repeating it cannot flip the letter', () => {
    const first = resolveTypeFromDimensions({
      dimensions: four('ESTJ', 'clear', 'stronger', 'r1'),
      previous: { type: 'ISTJ' },
    });

    expect(first.pending).toEqual({ EI: { lean: 'E', rounds: 1 } });
    // A candidate was entered, so its quotation is spent: it cannot serve as the second round.
    expect(first.confirmation.EI?.counted).toEqual(['m:msg-EI-r1']);

    const repeated = resolveTypeFromDimensions({
      dimensions: four('ESTJ', 'clear', 'stronger', 'r1'),
      previous: previousOf(first),
    });

    expect(repeated.type).toBe('ISTJ');
    expect(repeated.typeSwitch).toBeNull();
    expect(repeated.pending).toEqual({ EI: { lean: 'E', rounds: 1 } });
    expect(repeated.confirmation.EI?.counted).toEqual(['m:msg-EI-r1']);
  });

  it('does not count the quotation of a round that could only hint', () => {
    // A hint is not a confirmation, so it spends nothing; the same sentence becoming clear is a
    // first confirmation rather than a duplicate of the hint.
    const hint = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'weak', tags: ['h'], trend: 'stronger' }),
      previous: eiOneRoundIn(),
    });
    expect(hint.confirmation.EI?.counted).toEqual([]);
    expect(judgementOf(hint.dimensions, 'EI')).toMatchObject({
      clearRounds: 1,
      strength: 'tentative',
    });

    const decided = resolveTypeFromDimensions({
      dimensions: eiRound({ clarity: 'clear', tags: ['h'], trend: 'stronger' }),
      previous: previousOf(hint),
    });

    expect(judgementOf(decided.dimensions, 'EI')).toMatchObject({
      clearRounds: 2,
      strength: 'stable',
    });
    expect(decided.warnings).toEqual([]);
    expect(decided.confirmation.EI?.counted).toEqual(['m:msg-EI-h']);
  });

  it('keeps a pending candidate when its second round repeats the first round’s quotation', () => {
    const first = resolveTypeFromDimensions({
      dimensions: four('ESTJ', 'clear', 'stronger', 'r1'),
      previous: { type: 'ISTJ' },
    });

    expect(first.pending).toEqual({ EI: { lean: 'E', rounds: 1 } });

    const repeated = resolveTypeFromDimensions({
      dimensions: four('ESTJ', 'clear', 'stronger', 'r1'),
      previous: previousOf(first),
    });

    // No new quotation means no new round: the count does not advance and the letter cannot flip.
    expect(repeated.type).toBe('ISTJ');
    expect(repeated.pending).toEqual({ EI: { lean: 'E', rounds: 1 } });
    expect(repeated.typeSwitch).toBeNull();
    expect(judgementOf(repeated.dimensions, 'EI')).toMatchObject({ lean: 'I', strength: 'weak' });

    const flipped = resolveTypeFromDimensions({
      dimensions: four('ESTJ', 'clear', 'stronger', 'r2'),
      previous: previousOf(repeated),
    });

    expect(flipped.type).toBe('ESTJ');
    expect(flipped.pending).toEqual({});
    expect(flipped.typeSwitch).toMatchObject({ dimension: 'EI', from: 'I', to: 'E' });
    expect(flipped.typeSwitch?.reason).toContain('2 consecutive clear rounds report E');
  });

  it('holds a stable dimension when the round brings no evidence', () => {
    const previous = {
      ...stableFour(),
      confirmation: {
        EI: { counted: ['m:msg-EI-r1'] },
        JP: { counted: ['m:msg-JP-r1'] },
        SN: { counted: ['m:msg-SN-r1'] },
        TF: { counted: ['m:msg-TF-r1'] },
      },
    };

    for (const dimensions of [
      // The model could not quote anything for EI this round, only a hint.
      round([
        ['EI', 'I', 'weak', 'same'],
        ['SN', 'S', 'clear', 'same'],
        ['TF', 'T', 'clear', 'same'],
        ['JP', 'J', 'clear', 'same'],
      ]),
      // The model left EI undetermined altogether.
      round([['EI', 'undetermined', 'undetermined', 'same']]),
    ]) {
      const held = resolveTypeFromDimensions({ dimensions, previous });

      // Regression: an evidence-free round used to rewrite stable/2 as weak/0.
      expect(judgementOf(held.dimensions, 'EI')).toMatchObject({
        clearRounds: 2,
        lean: 'I',
        strength: 'stable',
      });
      expect(held.type).toBe('ISTJ');
      expect(held.warnings).toEqual([]);
    }
  });

  it('never downgrades a stable dimension when the round repeats its letter without evidence', () => {
    const previous = {
      dimensions: four('ISTJ').map((item) =>
        item.dimension === 'EI'
          ? { ...item, clarity: 'clear' as const, clearRounds: 2, strength: 'stable' as const }
          : item,
      ),
      type: 'ISTJ',
    };
    const held = resolveTypeFromDimensions({
      dimensions: four('ISTJ', 'clear', 'same'),
      previous,
    });

    expect(judgementOf(held.dimensions, 'EI')).toMatchObject({
      clarity: 'clear',
      clearRounds: 2,
      lean: 'I',
      strength: 'stable',
    });
    expect(held.pending).toEqual({});
  });

  it('lowers clearRounds and strength one step on weaker without moving the letter', () => {
    const stable = {
      dimensions: four('ISTJ').map((item) =>
        item.dimension === 'EI'
          ? { ...item, clarity: 'clear' as const, clearRounds: 2, strength: 'stable' as const }
          : item,
      ),
      type: 'ISTJ',
    };

    const weakened = resolveTypeFromDimensions({
      dimensions: round([
        ['EI', 'E', 'clear', 'weaker', 'r1'],
        ['SN', 'S', 'clear', 'same'],
        ['TF', 'T', 'clear', 'same'],
        ['JP', 'J', 'clear', 'same'],
      ]),
      previous: stable,
    });

    expect(judgementOf(weakened.dimensions, 'EI')).toMatchObject({
      clearRounds: 1,
      lean: 'I',
      strength: 'tentative',
    });
    expect(weakened.type).toBe('ISTJ');
    expect(weakened.typeSwitch).toBeNull();

    const weakenedAgain = resolveTypeFromDimensions({
      dimensions: round([
        ['EI', 'E', 'clear', 'weaker', 'r2'],
        ['SN', 'S', 'clear', 'same'],
        ['TF', 'T', 'clear', 'same'],
        ['JP', 'J', 'clear', 'same'],
      ]),
      previous: previousOf(weakened),
    });

    expect(judgementOf(weakenedAgain.dimensions, 'EI')).toMatchObject({
      clearRounds: 0,
      lean: 'I',
      strength: 'weak',
    });

    const floored = resolveTypeFromDimensions({
      dimensions: round([
        ['EI', 'E', 'clear', 'weaker', 'r3'],
        ['SN', 'S', 'clear', 'same'],
        ['TF', 'T', 'clear', 'same'],
        ['JP', 'J', 'clear', 'same'],
      ]),
      previous: previousOf(weakenedAgain),
    });

    expect(judgementOf(floored.dimensions, 'EI')).toMatchObject({
      clearRounds: 0,
      lean: 'I',
      strength: 'weak',
    });
  });

  it('reads a new trend over an existing judgement as stronger and reports it', () => {
    const first = resolveTypeFromDimensions({
      dimensions: four('ISTJ', 'clear', 'stronger', 'r1'),
      previous: null,
    });
    const misfiled = resolveTypeFromDimensions({
      dimensions: four('ISTJ', 'clear', 'new', 'r2'),
      previous: previousOf(first),
    });

    expect(judgementOf(misfiled.dimensions, 'EI')).toMatchObject({
      clearRounds: 2,
      strength: 'stable',
    });
    expect(misfiled.warnings.join(' ')).toContain('trend new was reported');
  });

  it('takes new as the first determination over a stored X', () => {
    const result = resolveTypeFromDimensions({
      dimensions: round([
        ['EI', 'E', 'clear', 'new', 'r1'],
        ['SN', 'S', 'clear', 'new', 'r1'],
        ['TF', 'T', 'clear', 'new', 'r1'],
        ['JP', 'J', 'clear', 'new', 'r1'],
      ]),
      previous: { type: 'XSTJ' },
    });

    expect(result.type).toBe('ESTJ');
    expect(judgementOf(result.dimensions, 'EI')).toMatchObject({
      clearRounds: 1,
      lean: 'E',
      strength: 'tentative',
    });
    expect(result.typeSwitch).toMatchObject({ dimension: 'EI', from: 'X', to: 'E' });
  });

  it('falls back to the previous document’s evidence when metadata carries no confirmation', () => {
    // A row written before `metadata.confirmation` existed still dedupes against its own quotes.
    const previous = {
      dimensions: four('ISTJ').map((item) => ({
        ...item,
        clarity: 'clear' as const,
        clearRounds: 2,
        evidence: [quote(item.dimension, 'r1')],
        strength: 'stable' as const,
      })),
      type: 'ISTJ',
    };

    const repeated = resolveTypeFromDimensions({
      dimensions: four('ISTJ', 'clear', 'stronger', 'r1'),
      previous,
    });

    expect(judgementOf(repeated.dimensions, 'EI')).toMatchObject({
      clearRounds: 2,
      strength: 'stable',
    });
    expect(repeated.warnings.join(' ')).toContain('already counted');
    // Still spent: the fallback baseline is written back, so the legacy row keeps deduping.
    expect(repeated.confirmation.EI?.counted).toEqual(['m:msg-EI-r1']);
  });

  it('falls back per dimension when metadata confirms only some of them', () => {
    // A partially written row: SN has a counted window, EI has no entry at all. EI must still
    // dedupe against its document evidence; SN must not.
    const previous = {
      confirmation: { SN: { counted: ['m:msg-SN-r1'] } },
      dimensions: four('ISTJ').map((item) => ({
        ...item,
        clarity: 'clear' as const,
        clearRounds: 2,
        evidence: [quote(item.dimension, 'r1')],
        strength: 'stable' as const,
      })),
      type: 'ISTJ',
    };

    const repeated = resolveTypeFromDimensions({
      dimensions: four('ISTJ', 'clear', 'stronger', 'r1'),
      previous,
    });

    for (const dimension of PERSONALITY_DIMENSION_KEYS) {
      expect(judgementOf(repeated.dimensions, dimension)).toMatchObject({
        clearRounds: 2,
        strength: 'stable',
      });
    }
    // Both dimensions read as duplicates: EI through the document fallback, SN through metadata.
    expect(repeated.warnings.join(' ')).toContain('EI: trend stronger cited only');
    expect(repeated.warnings.join(' ')).toContain('SN: trend stronger cited only');
    expect(repeated.confirmation.EI?.counted).toEqual(['m:msg-EI-r1']);
    expect(repeated.confirmation.SN?.counted).toEqual(['m:msg-SN-r1']);
  });

  it('reports the same trend as a hold with no change', () => {
    const previous = stableFour();
    const held = resolveTypeFromDimensions({
      dimensions: round([
        ['EI', 'I', 'weak', 'same'],
        ['SN', 'S', 'weak', 'same'],
        ['TF', 'T', 'weak', 'same'],
        ['JP', 'J', 'weak', 'same'],
      ]),
      previous,
    });

    for (const dimension of PERSONALITY_DIMENSION_KEYS) {
      expect(judgementOf(held.dimensions, dimension)).toMatchObject({
        clarity: 'clear',
        clearRounds: 2,
        strength: 'stable',
      });
    }
    expect(held.warnings).toEqual([]);
  });
});
