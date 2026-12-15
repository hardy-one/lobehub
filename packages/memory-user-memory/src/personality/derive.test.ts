import type {
  PersonalityBigFiveFacet,
  PersonalityEvidenceLedger,
  PersonalityIndicatorCode,
  PersonalityIndicatorJudgement,
  PersonalityLedgerWindow,
} from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import {
  applyFacetFreezes,
  betaInterval,
  betaQuantile,
  deriveFacetCoverageRatio,
  deriveFacetObservation,
  deriveFacetObservations,
  deriveFacetReading,
  estimateFacetConsistency,
  evaluateFacetConvergence,
  intervalOverlapRatio,
  PERSONALITY_CONVERGENCE,
  PERSONALITY_DIRECTION_MIN_EFFECTIVE,
} from './derive';
import { PERSONALITY_INDICATOR_IDS_BY_FACET } from './indicators';

const collectedAt = '2026-12-06T09:00:00.000Z';

const entry = (
  indicatorId: string,
  code: PersonalityIndicatorCode,
  messageId: string | undefined,
  index: number,
): PersonalityIndicatorJudgement => ({
  code,
  collectedAt,
  facet: indicatorId.slice(0, 2) as PersonalityBigFiveFacet,
  indicatorId,
  indicatorSetVersion: 'bigfive-1',
  ...(messageId ? { messageId } : {}),
  polarity: code === 'hit' ? 'marker' : code === 'miss' ? 'counter' : null,
  windowId: `w-${index}`,
});

const ledgerWindow = (
  windowId: string,
  entries: PersonalityIndicatorJudgement[],
): PersonalityLedgerWindow => ({
  collectedAt,
  entries,
  firstMessageId: 'msg_1',
  indicatorSetVersion: 'bigfive-1',
  lastMessageId: 'msg_1',
  messageIds: ['msg_1'],
  sourceIds: ['topic_1'],
  windowId,
});

const ledgerOf = (windows: PersonalityLedgerWindow[]): PersonalityEvidenceLedger => ({
  indicatorSetVersion: 'bigfive-1',
  rolledWindowIds: [],
  rollup: {},
  version: 1,
  windows,
});

/** Fills a facet with `count` judgements of one code, one distinct message each. */
const fill = (
  facet: PersonalityBigFiveFacet,
  code: PersonalityIndicatorCode,
  count: number,
  windowIndex = 0,
) => {
  const ids = [...(PERSONALITY_INDICATOR_IDS_BY_FACET[facet] ?? [])];
  const entries: PersonalityIndicatorJudgement[] = [];
  let factIndex = 0;

  while (entries.length < count) {
    const indicatorId = ids[entries.length % ids.length] as string;
    entries.push(
      entry(indicatorId, code, `msg_${facet}_${code}_${windowIndex}_${factIndex}`, windowIndex),
    );
    factIndex += 1;
  }

  return entries;
};

describe('beta interval', () => {
  it('matches the design’s n = 12 band at half and half', () => {
    const [low, high] = betaInterval(6, 6);

    expect(low).toBeCloseTo(0.251, 2);
    expect(high).toBeCloseTo(0.749, 2);
    // Width 0.497: the number the convergence threshold is derived from, not ±0.25 of width.
    expect(high - low).toBeLessThanOrEqual(0.5);
  });

  it('narrows as decisions accumulate and stays inside [0, 1]', () => {
    const small = betaInterval(5, 5);
    const large = betaInterval(50, 50);

    expect(large[1] - large[0]).toBeLessThan(small[1] - small[0]);
    expect(large[0]).toBeGreaterThan(0);
    expect(large[1]).toBeLessThan(1);
  });

  it('is defined at n = 0 and carries no direction', () => {
    const [low, high] = betaInterval(0, 0);

    expect(low).toBeGreaterThan(0);
    expect(high).toBeLessThan(1);
    expect(low).toBeLessThan(0.5);
    expect(high).toBeGreaterThan(0.5);
  });

  it('rejects a probability outside (0, 1)', () => {
    expect(() => betaQuantile(0, 1, 1)).toThrow(RangeError);
    expect(() => betaQuantile(1, 1, 1)).toThrow(RangeError);
  });
});

describe('facet observation', () => {
  it('keeps n/a and pending out of the denominator', () => {
    const ledger = ledgerOf([
      ledgerWindow('w-0', [
        ...fill('C4', 'hit', 5),
        ...fill('C4', 'miss', 3, 1),
        ...fill('C4', 'n/a', 40, 2),
        ...fill('C4', 'pending', 4, 3),
      ]),
    ]);

    const observation = deriveFacetObservation(ledger, 'C4');
    const reading = deriveFacetReading(ledger, 'C4');

    expect(observation).toMatchObject({ hit: 5, miss: 3, n: 8, nA: 40, pending: 4 });
    // 5 / (5 + 3), not 5 / 52.
    expect(reading.hitRate).toBeCloseTo(0.625, 6);
  });

  it('reports "no data" rather than a midpoint when no opportunity was observed', () => {
    const observation = deriveFacetObservation(ledgerOf([]), 'E5');

    expect(observation).toMatchObject({
      coverage: 'none',
      hit: 0,
      n: 0,
      nA: 0,
      tier: 'none',
    });
    expect(deriveFacetReading(ledgerOf([]), 'E5').hitRate).toBeNull();
    // A facet with no evidence is not "moderate": the four bands have no middle default.
    expect(observation.tier).not.toBe('moderate');
  });

  it('counts one utterance once per indicator', () => {
    const duplicate = entry('C4-a', 'hit', 'msg_same', 0);
    const ledger = ledgerOf([
      ledgerWindow('w-0', [duplicate, { ...duplicate, code: 'hit', windowId: 'w-1' }]),
    ]);

    const observation = deriveFacetObservation(ledger, 'C4');
    expect(observation.hit).toBe(1);
    expect(observation.n).toBe(1);
  });

  it('adds folded counts back in', () => {
    const ledger: PersonalityEvidenceLedger = {
      ...ledgerOf([]),
      rollup: {
        'C4-a': {
          firstSeenAt: collectedAt,
          hit: 4,
          lastSeenAt: collectedAt,
          miss: 2,
          nA: 7,
          pending: 1,
        },
      },
    };

    expect(deriveFacetObservation(ledger, 'C4')).toMatchObject({ hit: 4, miss: 2, n: 6, nA: 7 });
  });

  it('bands a facet by effective count, not by a stored score', () => {
    const none = deriveFacetObservation(
      ledgerOf([ledgerWindow('w-0', [...fill('C4', 'hit', 2)])]),
      'C4',
    );
    const moderate = deriveFacetObservation(
      ledgerOf([ledgerWindow('w-0', [...fill('C4', 'hit', 5), ...fill('C4', 'miss', 3, 1)])]),
      'C4',
    );

    expect(none.tier).toBe('none');
    expect(moderate.tier).toBe('moderate');
    // There is no numeric reading anywhere in the observation contract.
    expect(Object.keys(moderate).sort()).toEqual([
      'answeredIndicators',
      'coverage',
      'facet',
      'hit',
      'miss',
      'n',
      'nA',
      'pending',
      'tier',
      'totalIndicators',
    ]);
  });

  it('needs a frozen facet and n >= 60 before calling a facet clearly present', () => {
    const ledger = ledgerOf([
      ledgerWindow('w-0', [...fill('C4', 'hit', PERSONALITY_DIRECTION_MIN_EFFECTIVE)]),
      ledgerWindow('w-1', [...fill('C4', 'miss', 1, 1)]),
    ]);

    expect(deriveFacetObservation(ledger, 'C4').tier).toBe('moderate');

    const frozen = applyFacetFreezes(ledger, {
      atVersion: 1,
      collectedAt,
    });
    // Freezing also needs the dispersion check, which one window cannot estimate.
    expect(frozen.frozen?.C4).toBeUndefined();

    const withFreeze: PersonalityEvidenceLedger = {
      ...ledger,
      frozen: {
        C4: {
          answeredIndicators: 4,
          atVersion: 1,
          collectedAt,
          indicatorSetVersion: 'bigfive-1',
          interval: [0.6, 0.9],
          n: 61,
          totalIndicators: 4,
        },
      },
    };

    expect(deriveFacetObservation(withFreeze, 'C4').tier).toBe('strong');
  });

  it('needs n >= 60 before saying "rarely observed"', () => {
    const small = deriveFacetObservation(
      ledgerOf([ledgerWindow('w-0', [...fill('C4', 'miss', 10)])]),
      'C4',
    );
    const large = deriveFacetObservation(
      ledgerOf([ledgerWindow('w-0', [...fill('C4', 'miss', PERSONALITY_DIRECTION_MIN_EFFECTIVE)])]),
      'C4',
    );

    expect(small.tier).toBe('moderate');
    expect(large.tier).toBe('few');
  });

  it('describes coverage in words and covers all thirty facets', () => {
    const ledger = ledgerOf([ledgerWindow('w-0', [...fill('C4', 'n/a', 2)])]);

    expect(deriveFacetCoverageRatio(ledger, 'C4')).toBe(0);
    expect(deriveFacetObservation(ledger, 'C4').coverage).toBe('none');

    const covered = ledgerOf([
      ledgerWindow('w-0', [
        entry('C4-a', 'hit', 'm1', 0),
        entry('C4-b', 'miss', 'm2', 0),
        entry('C4-c', 'miss', 'm3', 0),
      ]),
    ]);
    expect(deriveFacetObservation(covered, 'C4').coverage).toBe('most');
    expect(deriveFacetObservations(covered)).toHaveLength(30);
  });
});

describe('situational consistency', () => {
  it('cannot estimate dispersion from a single window', () => {
    const ledger = ledgerOf([ledgerWindow('w-0', [...fill('C4', 'hit', 5)])]);

    expect(estimateFacetConsistency(ledger, 'C4')).toMatchObject({ icc1: null, spread: null });
    expect(estimateFacetConsistency(null, 'C4').windows).toBe(0);
  });

  it('reports a larger spread for a strongly situation-dependent facet', () => {
    const stable = ledgerOf([
      ledgerWindow('w-0', [entry('C4-a', 'hit', 'a', 0), entry('C4-b', 'miss', 'b', 0)]),
      ledgerWindow('w-1', [entry('C4-a', 'hit', 'c', 1), entry('C4-b', 'miss', 'd', 1)]),
      ledgerWindow('w-2', [entry('C4-a', 'hit', 'e', 2), entry('C4-b', 'miss', 'f', 2)]),
    ]);
    const variable = ledgerOf([
      ledgerWindow('w-0', [entry('C4-a', 'hit', 'a', 0), entry('C4-b', 'hit', 'b', 0)]),
      ledgerWindow('w-1', [entry('C4-a', 'miss', 'c', 1), entry('C4-b', 'miss', 'd', 1)]),
      ledgerWindow('w-2', [entry('C4-a', 'hit', 'e', 2), entry('C4-b', 'hit', 'f', 2)]),
    ]);

    const stableSpread = estimateFacetConsistency(stable, 'C4').spread as number;
    const variableSpread = estimateFacetConsistency(variable, 'C4').spread as number;

    expect(stableSpread).toBeLessThan(variableSpread);
    expect(variableSpread).toBeGreaterThan(PERSONALITY_CONVERGENCE.maxSpread);
  });
});

describe('convergence', () => {
  const convergedLedger = () =>
    ledgerOf([
      ledgerWindow('w-0', [...fill('C4', 'hit', 6), ...fill('C4', 'miss', 6, 1)]),
      ledgerWindow('w-1', [...fill('C4', 'hit', 6, 2), ...fill('C4', 'miss', 6, 3)]),
      ledgerWindow('w-2', [...fill('C4', 'hit', 6, 4), ...fill('C4', 'miss', 6, 5)]),
    ]);

  it('reports every condition separately', () => {
    const result = evaluateFacetConvergence(convergedLedger(), 'C4', {
      previous: { atVersion: 1, hit: 12, interval: [0.3, 0.7], miss: 12, n: 24 },
    });

    expect(result.checks.coverage).toBe(true);
    expect(result.checks.effectiveCount).toBe(true);
    expect(result.checks.intervalWidth).toBe(true);
    expect(result.checks.pendingRate).toBe(true);
    expect(result.checks.spread).toBe(true);
    expect(result.checks.stability).toBe(true);
    expect(result.converged).toBe(true);
    expect(result.reason).toBeNull();
  });

  it('does not freeze without a second independent measurement', () => {
    const result = evaluateFacetConvergence(convergedLedger(), 'C4');

    expect(result.checks.stability).toBe(false);
    expect(result.converged).toBe(false);
    expect(result.reason).toContain('stability');
  });

  it('rejects a facet that lacks coverage or effective count', () => {
    const thin = ledgerOf([ledgerWindow('w-0', [...fill('C4', 'hit', 2)])]);
    const result = evaluateFacetConvergence(thin, 'C4', {
      previous: { atVersion: 1, hit: 12, interval: [0.2, 0.8], miss: 12, n: 24 },
    });

    expect(result.checks.coverage).toBe(false);
    expect(result.checks.effectiveCount).toBe(false);
    expect(result.converged).toBe(false);
  });

  it('rejects a facet whose pending rate is too high', () => {
    const ledger = ledgerOf([
      ledgerWindow('w-0', [
        ...fill('C4', 'hit', 6),
        ...fill('C4', 'miss', 6, 1),
        ...fill('C4', 'pending', 6, 2),
      ]),
      ledgerWindow('w-1', [...fill('C4', 'pending', 6, 3)]),
      ledgerWindow('w-2', [...fill('C4', 'pending', 6, 4)]),
    ]);

    const result = evaluateFacetConvergence(ledger, 'C4', {
      previous: { atVersion: 1, hit: 12, interval: [0.3, 0.7], miss: 12, n: 24 },
    });
    expect(result.checks.pendingRate).toBe(false);
    expect(result.converged).toBe(false);
  });

  it('measures interval overlap as a share of the narrower interval', () => {
    expect(intervalOverlapRatio([0.2, 0.6], [0.4, 0.8])).toBeCloseTo(0.5, 6);
    expect(intervalOverlapRatio([0.2, 0.3], [0.5, 0.6])).toBe(0);
    expect(intervalOverlapRatio([0.5, 0.5], [0.4, 0.6])).toBe(1);
  });
});

describe('freezing', () => {
  it('freezes only a facet that converged and records the reading it froze at', () => {
    const ledger = ledgerOf([
      ledgerWindow('w-0', [...fill('C4', 'hit', 6), ...fill('C4', 'miss', 6, 1)]),
      ledgerWindow('w-1', [...fill('C4', 'hit', 6, 2), ...fill('C4', 'miss', 6, 3)]),
      ledgerWindow('w-2', [...fill('C4', 'hit', 6, 4), ...fill('C4', 'miss', 6, 5)]),
    ]);

    const noSecondReading = applyFacetFreezes(ledger, { atVersion: 1, collectedAt });
    expect(noSecondReading.frozen?.C4).toBeUndefined();

    const withBaseline: PersonalityEvidenceLedger = {
      ...ledger,
      facetIntervals: {
        C4: { atVersion: 0, hit: 12, interval: [0.3, 0.7], miss: 12, n: 24 },
      },
    };
    const frozen = applyFacetFreezes(withBaseline, {
      atVersion: 1,
      collectedAt,
    });

    expect(frozen.frozen?.C4).toMatchObject({
      atVersion: 1,
      indicatorSetVersion: 'bigfive-1',
      n: 36,
      totalIndicators: 4,
    });
    expect(frozen.frozen?.C4?.interval[0]).toBeLessThan(frozen.frozen?.C4?.interval[1] as number);
  });
  it('freezes on the second stable round using the interval persisted by the previous round', () => {
    const stableWindow = (index: number) =>
      ledgerWindow(`w-${index}`, [
        ...fill('C4', 'hit', 22, index * 2),
        ...fill('C4', 'miss', 2, index * 2 + 1),
      ]);

    const roundOne = applyFacetFreezes(ledgerOf([stableWindow(0), stableWindow(1)]), {
      atVersion: 1,
      collectedAt,
    });
    expect(roundOne.frozen?.C4).toBeUndefined();
    expect(roundOne.facetIntervals?.C4).toMatchObject({ atVersion: 1, n: 48 });

    const roundTwo = applyFacetFreezes(
      {
        ...ledgerOf([stableWindow(0), stableWindow(1), stableWindow(2)]),
        facetIntervals: roundOne.facetIntervals,
      },
      { atVersion: 2, collectedAt },
    );

    expect(roundTwo.frozen?.C4).toMatchObject({ atVersion: 2, n: 72 });
    expect(roundTwo.facetIntervals?.C4).toMatchObject({ atVersion: 2, n: 72 });
    expect(deriveFacetObservation(roundTwo, 'C4').tier).toBe('strong');
  });

  it('does not freeze a facet with only one round of data', () => {
    const ledger = ledgerOf([
      ledgerWindow('w-0', [...fill('C4', 'hit', 22), ...fill('C4', 'miss', 2, 1)]),
      ledgerWindow('w-1', [...fill('C4', 'hit', 22, 2), ...fill('C4', 'miss', 2, 3)]),
      ledgerWindow('w-2', [...fill('C4', 'hit', 22, 4), ...fill('C4', 'miss', 2, 5)]),
    ]);

    const frozen = applyFacetFreezes(ledger, { atVersion: 1, collectedAt });

    expect(frozen.frozen?.C4).toBeUndefined();
    expect(frozen.facetIntervals?.C4).toMatchObject({ atVersion: 1, n: 72 });
  });

  it('does not freeze when the two rounds’ intervals do not overlap', () => {
    const missWindow = (index: number) =>
      ledgerWindow(`w-m${index}`, [
        ...fill('C4', 'miss', 22, index * 2),
        ...fill('C4', 'miss', 2, index * 2 + 1),
      ]);
    const hitWindow = (index: number) =>
      ledgerWindow(`w-h${index}`, [
        ...fill('C4', 'hit', 22, 10 + index * 2),
        ...fill('C4', 'miss', 2, 11 + index * 2),
      ]);

    const roundOne = applyFacetFreezes(ledgerOf([missWindow(0), missWindow(1), missWindow(2)]), {
      atVersion: 1,
      collectedAt,
    });
    expect(roundOne.frozen?.C4).toBeUndefined();
    expect(roundOne.facetIntervals?.C4).toBeDefined();

    const drifted = {
      ...ledgerOf([
        missWindow(0),
        missWindow(1),
        missWindow(2),
        hitWindow(0),
        hitWindow(1),
        hitWindow(2),
      ]),
      facetIntervals: roundOne.facetIntervals,
    };
    const roundTwo = applyFacetFreezes(drifted, { atVersion: 2, collectedAt });

    expect(roundTwo.frozen?.C4).toBeUndefined();
    const convergence = evaluateFacetConvergence(drifted, 'C4', {
      previous: roundOne.facetIntervals?.C4,
    });
    expect(convergence.checks.stability).toBe(false);
  });

  it('never freezes a facet on carried-over rounds with no new evidence', () => {
    const stableWindow = (index: number) =>
      ledgerWindow(`w-${index}`, [
        ...fill('C4', 'hit', 22, index * 2),
        ...fill('C4', 'miss', 2, index * 2 + 1),
      ]);
    let ledger = applyFacetFreezes(ledgerOf([stableWindow(0), stableWindow(1)]), {
      atVersion: 1,
      collectedAt,
    });
    expect(ledger.frozen?.C4).toBeUndefined();

    // Carried-over rounds re-run the same freeze pass on the same ledger; the basis never changes.
    for (let version = 2; version <= 6; version += 1) {
      ledger = applyFacetFreezes(ledger, { atVersion: version, collectedAt });
      expect(ledger.frozen?.C4).toBeUndefined();
    }
  });

  it('freezes on the next round only after a new window changes the evidence counts', () => {
    const stableWindow = (index: number) =>
      ledgerWindow(`w-${index}`, [
        ...fill('C4', 'hit', 22, index * 2),
        ...fill('C4', 'miss', 2, index * 2 + 1),
      ]);
    let ledger = applyFacetFreezes(ledgerOf([stableWindow(0), stableWindow(1)]), {
      atVersion: 1,
      collectedAt,
    });
    for (let version = 2; version <= 4; version += 1) {
      ledger = applyFacetFreezes(ledger, { atVersion: version, collectedAt });
    }
    expect(ledger.frozen?.C4).toBeUndefined();

    const withNewWindow: PersonalityEvidenceLedger = {
      ...ledger,
      windows: [...ledger.windows, stableWindow(2)],
    };
    const roundAfterNewWindow = applyFacetFreezes(withNewWindow, {
      atVersion: 5,
      collectedAt,
    });

    expect(roundAfterNewWindow.frozen?.C4).toMatchObject({ atVersion: 5, n: 72 });
  });
});
