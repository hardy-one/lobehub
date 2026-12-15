import type {
  PersonalityEvidenceLedger,
  PersonalityIndicatorCode,
  PersonalityIndicatorJudgement,
  PersonalityLedgerWindowFailure,
} from '@lobechat/types';
import {
  PERSONALITY_LEDGER_ROLLED_WINDOW_LIMIT,
  PERSONALITY_LEDGER_WINDOW_LIMIT,
} from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { deriveFacetObservation } from './derive';
import { PERSONALITY_INDICATOR_IDS } from './indicators';
import type { PersonalityIndicatorJudgementDraft } from './ledger';
import {
  appendLedgerWindow,
  buildIndicatorJudgement,
  buildLedgerWindow,
  checkIndicatorCoverage,
  emptyPersonalityEvidenceLedger,
  isIndicatorCoverageComplete,
  isLedgerVersionCompatible,
  normalizePersonalityQuoteText,
  PERSONALITY_QUOTE_STORAGE_LIMIT,
  polarityForCode,
  readPersonalityEvidenceLedger,
  recordWindowFailure,
  verifyIndicatorQuotation,
} from './ledger';
import type { PersonalityWindow } from './windows';

const collectedAt = '2026-12-06T09:00:00.000Z';
const windowMessage = {
  content: 'I wrote down what counts as done before I started, and I added a test afterwards.',
  createdAt: new Date('2026-12-06T08:00:00.000Z'),
  id: 'msg_1',
  role: 'user' as const,
  sourceId: 'topic_1',
};
const assistantMessage = {
  content: 'I can help you write that test.',
  createdAt: new Date('2026-12-06T08:01:00.000Z'),
  id: 'msg_2',
  role: 'assistant' as const,
  sourceId: 'topic_1',
};
const otherWindowMessage = {
  content: 'Another window said something else.',
  createdAt: new Date('2026-12-06T08:02:00.000Z'),
  id: 'msg_3',
  role: 'user' as const,
  sourceId: 'topic_2',
};

const window: PersonalityWindow = {
  extended: false,
  messages: [windowMessage, assistantMessage],
  partial: false,
  windowId: 'w-202612060801-msg_1',
};

const draft = (overrides: Partial<PersonalityIndicatorJudgementDraft> = {}) =>
  ({
    code: 'hit',
    indicatorId: 'C4-a',
    messageId: 'msg_1',
    quote: 'I wrote down what counts as done before I started',
    rationale: 'User says they wrote down what counts as done before starting.',
    ...overrides,
  }) satisfies PersonalityIndicatorJudgementDraft;

const fullDrafts = (
  code: PersonalityIndicatorCode = 'n/a',
  overrides: Partial<PersonalityIndicatorJudgementDraft> = {},
) =>
  PERSONALITY_INDICATOR_IDS.map((indicatorId) => ({
    code,
    indicatorId,
    rationale: `judgement for ${indicatorId}`,
    ...overrides,
  }));

const windowOf = (overrides: Partial<PersonalityWindow> = {}): PersonalityWindow => ({
  extended: false,
  messages: [windowMessage],
  partial: false,
  windowId: 'w-202612060800-msg_1',
  ...overrides,
});

describe('quotation verification', () => {
  it('accepts a verbatim quotation and reports how it matched', () => {
    expect(verifyIndicatorQuotation({ draft: draft(), windowMessages: window.messages })).toEqual({
      code: 'hit',
      quoteCheck: 'exact',
    });

    expect(
      verifyIndicatorQuotation({
        draft: draft({ quote: 'I wrote down\n what counts   as done before I started' }),
        windowMessages: window.messages,
      }),
    ).toEqual({ code: 'hit', quoteCheck: 'normalized' });
  });

  it('folds whitespace exactly the same way on both sides', () => {
    expect(normalizePersonalityQuoteText('  a\n b\t c  ')).toBe('a b c');
  });

  it('demotes a quotation that is nowhere in the cited message', () => {
    expect(
      verifyIndicatorQuotation({
        draft: draft({ quote: 'I never wrote this.' }),
        windowMessages: window.messages,
      }),
    ).toEqual({
      code: 'pending',
      downgradeReason: 'quote-not-found-in-source',
      quoteCheck: 'failed',
    });
  });

  it('demotes a hit with no quotation or no message id', () => {
    expect(
      verifyIndicatorQuotation({
        draft: draft({ quote: undefined }),
        windowMessages: window.messages,
      }),
    ).toEqual({ code: 'pending', downgradeReason: 'quote-not-found-in-source' });
    expect(
      verifyIndicatorQuotation({
        draft: draft({ messageId: undefined }),
        windowMessages: window.messages,
      }),
    ).toEqual({ code: 'pending', downgradeReason: 'quote-not-found-in-source' });
  });

  it('demotes a citation of an assistant message: only User text is evidence', () => {
    expect(
      verifyIndicatorQuotation({
        draft: draft({ messageId: 'msg_2', quote: 'I can help you write that test.' }),
        windowMessages: window.messages,
      }),
    ).toEqual({ code: 'pending', downgradeReason: 'quote-not-user-authored' });
  });

  it('tells a citation from another window apart from one that does not exist', () => {
    expect(
      verifyIndicatorQuotation({
        draft: draft({ messageId: 'msg_3', quote: 'Another window said something else.' }),
        roundMessages: [...window.messages, otherWindowMessage],
        windowMessages: window.messages,
      }),
    ).toEqual({ code: 'pending', downgradeReason: 'quote-from-other-window' });
    expect(
      verifyIndicatorQuotation({
        draft: draft({ messageId: 'msg_missing', quote: 'Whatever.' }),
        windowMessages: window.messages,
      }),
    ).toEqual({ code: 'pending', downgradeReason: 'quote-not-found-in-source' });
  });

  it('demotes a quotation copied from the indicator example', () => {
    expect(
      verifyIndicatorQuotation({
        draft: draft({
          quote: '这一步做完的标准是：30 个 facet 每个都有 ≥3 条指示，且没有一条靠『同上』省略。',
        }),
        windowMessages: window.messages,
      }),
    ).toEqual({
      code: 'pending',
      downgradeReason: 'quote-from-indicator-example',
      quoteCheck: 'failed',
    });
  });

  it('leaves miss, n/a and pending untouched', () => {
    for (const code of ['miss', 'n/a', 'pending'] as const) {
      expect(
        verifyIndicatorQuotation({
          draft: draft({ code }),
          windowMessages: window.messages,
        }),
      ).toEqual({ code });
    }
  });
});

describe('ledger entries', () => {
  it('maps the four codes to a polarity and marks hits with their quotation check', () => {
    expect(polarityForCode('hit')).toBe('marker');
    expect(polarityForCode('miss')).toBe('counter');
    expect(polarityForCode('n/a')).toBeNull();
    expect(polarityForCode('pending')).toBeNull();

    const entry = buildIndicatorJudgement({
      collectedAt,
      draft: draft(),
      windowId: window.windowId,
      windowMessages: window.messages,
    });

    expect(entry).toMatchObject({
      code: 'hit',
      facet: 'C4',
      indicatorSetVersion: 'bigfive-1',
      messageId: 'msg_1',
      polarity: 'marker',
      quoteCheck: 'exact',
      sourceId: 'topic_1',
      windowId: window.windowId,
    });
    // The facet is derived from the id, never trusted from the model.
    expect(entry.facet).toBe('C4');
  });

  it('truncates an over-long quotation and marks it', () => {
    const long = `${'a'.repeat(PERSONALITY_QUOTE_STORAGE_LIMIT)}b`;
    const entry = buildIndicatorJudgement({
      collectedAt,
      draft: draft({ quote: long }),
      windowId: window.windowId,
      windowMessages: [{ ...windowMessage, content: long }],
    });

    expect(entry.quote).toHaveLength(PERSONALITY_QUOTE_STORAGE_LIMIT);
    expect(entry.truncated).toBe(true);
  });

  it('rejects an unknown indicator id', () => {
    expect(() =>
      buildIndicatorJudgement({
        collectedAt,
        draft: draft({ indicatorId: 'C4-z' }),
        windowId: window.windowId,
        windowMessages: window.messages,
      }),
    ).toThrow(RangeError);
  });

  it('requires the window to cover the whole indicator set exactly once', () => {
    expect(() =>
      buildLedgerWindow({
        collectedAt,
        drafts: fullDrafts().filter((item) => item.indicatorId !== 'C4-a'),
        window: windowOf(),
      }),
    ).toThrow(/exactly once/);

    expect(() =>
      buildLedgerWindow({
        collectedAt,
        drafts: [...fullDrafts(), { code: 'n/a', indicatorId: 'C4-a', rationale: 'twice' }],
        window: windowOf(),
      }),
    ).toThrow(/duplicate/);

    expect(() =>
      buildLedgerWindow({
        collectedAt,
        drafts: [
          ...fullDrafts().filter((item) => item.indicatorId !== 'C4-a'),
          { code: 'n/a', indicatorId: 'C4-z', rationale: 'unknown' },
        ],
        window: windowOf(),
      }),
    ).toThrow(/unknown/);
  });

  it('records one entry per indicator in reading order', () => {
    const ledgerWindow = buildLedgerWindow({
      collectedAt,
      drafts: fullDrafts(),
      window: windowOf(),
    });

    expect(ledgerWindow.entries).toHaveLength(PERSONALITY_INDICATOR_IDS.length);
    expect(ledgerWindow.entries.map((entry) => entry.indicatorId)).toEqual([
      ...PERSONALITY_INDICATOR_IDS,
    ]);
    expect(ledgerWindow.indicatorSetVersion).toBe('bigfive-1');
    expect(ledgerWindow.messageIds).toEqual(['msg_1']);
    expect(ledgerWindow.sourceIds).toEqual(['topic_1']);
  });

  it('points a re-judged record at the timestamp it replaces', () => {
    const first = appendLedgerWindow(
      emptyPersonalityEvidenceLedger(),
      buildLedgerWindow({ collectedAt, drafts: fullDrafts(), window: windowOf() }),
    );
    const second = buildLedgerWindow({
      collectedAt: '2026-12-07T09:00:00.000Z',
      drafts: fullDrafts('hit', {
        messageId: 'msg_1',
        quote: 'I wrote down what counts as done before I started',
      }),
      previous: first,
      window: windowOf(),
    });

    expect(second.entries.find((entry) => entry.indicatorId === 'C4-a')?.supersedes).toBe(
      collectedAt,
    );
  });
});

describe('ledger storage', () => {
  const ledgerWindowAt = (at: string) => ({
    collectedAt: at,
    entries: PERSONALITY_INDICATOR_IDS.map<PersonalityIndicatorJudgement>((indicatorId) => ({
      code: 'hit',
      collectedAt: at,
      facet: indicatorId.slice(0, 2) as PersonalityIndicatorJudgement['facet'],
      indicatorId,
      indicatorSetVersion: 'bigfive-1',
      messageId: `msg_${indicatorId}`,
      polarity: 'marker',
      quote: 'quoted',
      windowId: `w-${at}`,
    })),
    firstMessageId: 'msg_1',
    indicatorSetVersion: 'bigfive-1',
    lastMessageId: 'msg_1',
    messageIds: ['msg_1'],
    sourceIds: ['topic_1'],
    windowId: `w-${at}`,
  });

  it('folds the oldest window into counts when the window limit is reached', () => {
    let ledger: PersonalityEvidenceLedger = emptyPersonalityEvidenceLedger();
    for (const at of ['2026-12-06', '2026-12-07', '2026-12-08']) {
      ledger = appendLedgerWindow(ledger, ledgerWindowAt(at), { windowLimit: 2 });
    }

    expect(ledger.windows).toHaveLength(2);
    expect(ledger.windows.map((item) => item.collectedAt)).toEqual(['2026-12-07', '2026-12-08']);
    // The folded window survives as counts, which is all a reading needs.
    expect(ledger.rollup['C4-a']).toEqual({
      firstSeenAt: '2026-12-06',
      hit: 1,
      lastSeenAt: '2026-12-06',
      miss: 0,
      nA: 0,
      pending: 0,
    });
  });

  it('replaces a window instead of duplicating it', () => {
    const once = appendLedgerWindow(emptyPersonalityEvidenceLedger(), ledgerWindowAt('2026-12-06'));
    const twice = appendLedgerWindow(once, ledgerWindowAt('2026-12-06'));

    expect(twice.windows).toHaveLength(1);
  });

  it('discards a re-judgement of a folded window without double counting', () => {
    const at = ['2026-12-06T09:00:00.000Z', '2026-12-07T09:00:00.000Z', '2026-12-08T09:00:00.000Z'];
    let ledger: PersonalityEvidenceLedger = emptyPersonalityEvidenceLedger();
    for (const collected of at) {
      ledger = appendLedgerWindow(ledger, ledgerWindowAt(collected), { windowLimit: 2 });
    }
    const before = deriveFacetObservation(ledger, 'C4');
    expect(ledger.windows).toHaveLength(2);
    expect(ledger.rollup['C4-a']).toMatchObject({ hit: 1, miss: 0 });

    const rejudged: PersonalityLedgerWindow = {
      ...ledgerWindowAt(at[0]!),
      entries: ledgerWindowAt(at[0]!).entries.map((entry) => ({
        ...entry,
        code: 'miss',
        polarity: 'counter',
      })),
    };
    const afterOnce = appendLedgerWindow(ledger, rejudged, { windowLimit: 2 });
    const afterTwice = appendLedgerWindow(afterOnce, rejudged, { windowLimit: 2 });

    // The folded window is dropped: its rolled-up counts and retained windows do not move.
    expect(afterOnce.rollup['C4-a']).toEqual(ledger.rollup['C4-a']);
    expect(afterTwice.rollup['C4-a']).toEqual(ledger.rollup['C4-a']);
    expect(afterOnce.windows).toEqual(ledger.windows);
    expect(afterOnce.lastWindowFailure).toMatchObject({
      reason: expect.stringContaining('folded'),
      windowId: ledgerWindowAt(at[0]!).windowId,
    });
    expect(deriveFacetObservation(afterOnce, 'C4')).toEqual(before);
    expect(deriveFacetObservation(afterTwice, 'C4')).toEqual(before);
    expect((afterOnce as unknown as Record<string, unknown>).rolledWindows).toBeUndefined();
  });

  it('discards a re-judgement of a folded window even with a newer timestamp', () => {
    const at = ['2026-12-06T09:00:00.000Z', '2026-12-07T09:00:00.000Z', '2026-12-08T09:00:00.000Z'];
    let ledger: PersonalityEvidenceLedger = emptyPersonalityEvidenceLedger();
    for (const collected of at) {
      ledger = appendLedgerWindow(ledger, ledgerWindowAt(collected), { windowLimit: 2 });
    }
    const foldedId = ledgerWindowAt(at[0]!).windowId;
    expect(ledger.rolledWindowIds).toContain(foldedId);
    const rollupBefore = ledger.rollup['C4-a'];

    const newerAt = '2026-12-09T09:00:00.000Z';
    const rejudged: PersonalityLedgerWindow = {
      ...ledgerWindowAt(newerAt),
      entries: ledgerWindowAt(newerAt).entries.map((entry) => ({
        ...entry,
        code: 'miss',
        polarity: 'counter',
        windowId: foldedId,
      })),
      windowId: foldedId,
    };
    const afterOnce = appendLedgerWindow(ledger, rejudged, { windowLimit: 2 });
    const afterTwice = appendLedgerWindow(afterOnce, rejudged, { windowLimit: 2 });

    expect(afterOnce.rollup['C4-a']).toEqual(rollupBefore);
    expect(afterTwice.rollup['C4-a']).toEqual(rollupBefore);
    expect(afterOnce.windows).toEqual(ledger.windows);
    expect(afterOnce.lastWindowFailure).toMatchObject({
      collectedAt: newerAt,
      reason: expect.stringContaining('folded'),
      windowId: foldedId,
    });
  });

  it('appends a window older than retained ones when its id was not folded', () => {
    let ledger: PersonalityEvidenceLedger = emptyPersonalityEvidenceLedger();
    ledger = appendLedgerWindow(ledger, ledgerWindowAt('2026-12-08T09:00:00.000Z'));
    ledger = appendLedgerWindow(ledger, ledgerWindowAt('2026-12-09T09:00:00.000Z'));
    ledger = appendLedgerWindow(ledger, ledgerWindowAt('2026-12-06T09:00:00.000Z'));

    expect(ledger.lastWindowFailure).toBeUndefined();
    expect(ledger.windows.map((item) => item.windowId)).toEqual([
      ledgerWindowAt('2026-12-06T09:00:00.000Z').windowId,
      ledgerWindowAt('2026-12-08T09:00:00.000Z').windowId,
      ledgerWindowAt('2026-12-09T09:00:00.000Z').windowId,
    ]);
    expect(ledger.rollup).toEqual({});
  });

  it('bounds folded window ids to the window limit in FIFO order', () => {
    let ledger: PersonalityEvidenceLedger = emptyPersonalityEvidenceLedger();
    for (const at of ['2026-12-06', '2026-12-07', '2026-12-08', '2026-12-09']) {
      ledger = appendLedgerWindow(ledger, ledgerWindowAt(at), { windowLimit: 2 });
    }

    expect(ledger.rolledWindowIds).toEqual(['w-2026-12-06', 'w-2026-12-07']);
    expect(ledger.rolledWindowIds.length).toBeLessThanOrEqual(2);
  });

  it('folds the oldest window id when the limit is reached', () => {
    let ledger: PersonalityEvidenceLedger = emptyPersonalityEvidenceLedger();
    for (const at of ['2026-12-06', '2026-12-07', '2026-12-08']) {
      ledger = appendLedgerWindow(ledger, ledgerWindowAt(at), { windowLimit: 2 });
    }

    expect(ledger.rolledWindowIds).toEqual(['w-2026-12-06']);
    expect(ledger.rolledWindowIds.length).toBeLessThanOrEqual(2);
    expect(ledger.rollup['C4-a']).toMatchObject({ hit: 1 });
  });

  it('keeps the ledger size independent of how many windows history folded', () => {
    const buildLedger = (count: number) => {
      let ledger: PersonalityEvidenceLedger = emptyPersonalityEvidenceLedger();
      for (let index = 0; index < count; index += 1) {
        const at = new Date(Date.UTC(2026, 11, 1, 0, index)).toISOString();
        ledger = appendLedgerWindow(ledger, ledgerWindowAt(at), { windowLimit: 2 });
      }
      return ledger;
    };

    const short = buildLedger(60);
    const long = buildLedger(80);

    expect(short.windows).toHaveLength(2);
    expect(long.windows).toHaveLength(2);
    expect(short.rolledWindowIds).toHaveLength(PERSONALITY_LEDGER_ROLLED_WINDOW_LIMIT);
    expect(long.rolledWindowIds).toHaveLength(PERSONALITY_LEDGER_ROLLED_WINDOW_LIMIT);

    expect(Object.keys(short.rollup)).toHaveLength(PERSONALITY_INDICATOR_IDS.length);
    expect(Object.keys(long.rollup)).toHaveLength(PERSONALITY_INDICATOR_IDS.length);
    expect(JSON.stringify(short)).not.toContain('rolledWindows');
    expect(JSON.stringify(short).length).toBe(JSON.stringify(long).length);
  });

  it('normalizes a stored ledger without rolledWindowIds to an empty list and caps ids', () => {
    const legacy = readPersonalityEvidenceLedger({
      indicatorSetVersion: 'bigfive-1',
      rollup: {},
      version: 1,
      windows: [],
    });
    expect(legacy?.rolledWindowIds).toEqual([]);

    const manyIds = Array.from({ length: 60 }, (_, index) => `w-${index}`);
    const read = readPersonalityEvidenceLedger({
      indicatorSetVersion: 'bigfive-1',
      rolledWindowIds: ['w-a', 'w-a', 42, ...manyIds],
      rollup: {},
      version: 1,
      windows: [],
    });
    expect(read?.rolledWindowIds.length).toBe(PERSONALITY_LEDGER_ROLLED_WINDOW_LIMIT);
    expect(new Set(read?.rolledWindowIds).size).toBe(read?.rolledWindowIds.length);
  });

  it('keeps every folded id for a 30-window batch and discards their replay', () => {
    const total = 30;
    const atOf = (index: number) => new Date(Date.UTC(2026, 11, 1, 0, index)).toISOString();
    const windows = Array.from({ length: total }, (_, index) => ledgerWindowAt(atOf(index)));
    let ledger: PersonalityEvidenceLedger = emptyPersonalityEvidenceLedger();
    for (const item of windows) ledger = appendLedgerWindow(ledger, item);

    const folded = total - PERSONALITY_LEDGER_WINDOW_LIMIT;
    expect(ledger.windows).toHaveLength(PERSONALITY_LEDGER_WINDOW_LIMIT);
    expect(ledger.rolledWindowIds).toHaveLength(folded);
    expect(ledger.rolledWindowIds.length).toBeLessThanOrEqual(
      PERSONALITY_LEDGER_ROLLED_WINDOW_LIMIT,
    );
    expect(new Set(ledger.rolledWindowIds)).toEqual(
      new Set(windows.slice(0, folded).map((item) => item.windowId)),
    );

    const rollupBefore = structuredClone(ledger.rollup);
    const observationBefore = deriveFacetObservation(ledger, 'C4');
    let replayed = ledger;
    for (const item of windows) replayed = appendLedgerWindow(replayed, item);

    expect(replayed.rollup).toEqual(rollupBefore);
    expect(replayed.rollup['C4-a']).toMatchObject({ hit: folded });
    expect(replayed.windows).toEqual(ledger.windows);
    expect(deriveFacetObservation(replayed, 'C4')).toEqual(observationBefore);
  });

  it('reads a stored ledger defensively', () => {
    const stored = {
      indicatorSetVersion: 'bigfive-1',
      rollup: {
        'C4-a': { firstSeenAt: 'x', hit: 2, lastSeenAt: 'y', miss: 1, nA: 3, pending: 0 },
        'C4-z': { hit: 9, miss: 9 },
      },
      version: 1,
      windows: [
        {
          collectedAt,
          entries: [
            {
              code: 'hit',
              collectedAt,
              indicatorId: 'C4-a',
              messageId: 'msg_1',
              quote: 'quoted',
              // A dirty facet is re-derived from the id, not trusted.
              facet: 'N1',
            },
            { code: 'bogus', collectedAt, indicatorId: 'C4-b' },
            { code: 'n/a', collectedAt, indicatorId: 'C4-z' },
          ],
          messageIds: ['msg_1'],
          sourceIds: ['topic_1'],
          windowId: 'w-1',
        },
        { collectedAt, entries: 'nope', windowId: 'w-2' },
        'not-a-window',
      ],
    };

    const ledger = readPersonalityEvidenceLedger(stored);

    expect(ledger?.windows).toHaveLength(1);
    expect(ledger?.windows[0]?.entries).toHaveLength(1);
    expect(ledger?.windows[0]?.entries[0]).toMatchObject({ facet: 'C4', polarity: 'marker' });
    expect(ledger?.rollup['C4-a']).toMatchObject({ hit: 2, miss: 1, nA: 3 });
    expect(ledger?.rollup['C4-z']).toBeUndefined();
  });

  it('rejects a value that is not a ledger at all', () => {
    expect(readPersonalityEvidenceLedger(null)).toBeNull();
    expect(readPersonalityEvidenceLedger({ version: 1 })).toBeNull();
    expect(readPersonalityEvidenceLedger('ledger')).toBeNull();
  });

  it('only extends a ledger written under the same reading contract', () => {
    expect(isLedgerVersionCompatible(emptyPersonalityEvidenceLedger())).toBe(true);
    expect(
      isLedgerVersionCompatible({
        ...emptyPersonalityEvidenceLedger(),
        indicatorSetVersion: 'bigfive-0',
      }),
    ).toBe(false);
    expect(isLedgerVersionCompatible(null)).toBe(false);
  });
});

describe('rejected windows', () => {
  const failure = (
    windowId: string,
    overrides: Partial<PersonalityLedgerWindowFailure> = {},
  ): PersonalityLedgerWindowFailure => ({
    collectedAt,
    duplicateIndicators: [],
    missingIndicators: ['N3-c'],
    reason: `Window ${windowId} did not cover the indicator set exactly once; missing: [N3-c].`,
    windowId,
    ...overrides,
  });

  it('reports which indicators an answer missed, repeated or invented', () => {
    expect(checkIndicatorCoverage(fullDrafts())).toEqual({
      duplicates: [],
      missing: [],
      unknown: [],
    });
    expect(
      checkIndicatorCoverage(fullDrafts().filter((item) => item.indicatorId !== 'N3-c')),
    ).toEqual({ duplicates: [], missing: ['N3-c'], unknown: [] });
    expect(
      checkIndicatorCoverage([
        ...fullDrafts(),
        { code: 'n/a', indicatorId: 'C4-a', rationale: 'twice' },
      ]),
    ).toEqual({ duplicates: ['C4-a'], missing: [], unknown: [] });
    expect(
      checkIndicatorCoverage([
        ...fullDrafts().filter((item) => item.indicatorId !== 'C4-a'),
        { code: 'n/a', indicatorId: 'C4-z', rationale: 'unknown' },
      ]),
    ).toEqual({ duplicates: [], missing: ['C4-a'], unknown: ['C4-z'] });

    expect(isIndicatorCoverageComplete({ duplicates: [], missing: [], unknown: [] })).toBe(true);
    expect(isIndicatorCoverageComplete({ duplicates: ['C4-a'], missing: [], unknown: [] })).toBe(
      false,
    );
    expect(isIndicatorCoverageComplete({ duplicates: [], missing: ['N3-c'], unknown: [] })).toBe(
      false,
    );
  });

  it('records a single lastWindowFailure that is overwritten by a newer failure', () => {
    const first = recordWindowFailure(
      emptyPersonalityEvidenceLedger(),
      failure('w-1', { duplicateIndicators: ['C4-a'], missingIndicators: [] }),
    );
    expect(first.windows).toHaveLength(0);
    expect(first.lastWindowFailure).toMatchObject({
      duplicateIndicators: ['C4-a'],
      missingIndicators: [],
      windowId: 'w-1',
    });

    const second = recordWindowFailure(
      first,
      failure('w-2', { collectedAt: '2026-12-07T09:00:00.000Z' }),
    );
    expect(second.lastWindowFailure).toEqual(
      failure('w-2', { collectedAt: '2026-12-07T09:00:00.000Z' }),
    );
    expect((second as unknown as Record<string, unknown>).failures).toBeUndefined();
  });

  it('reads the single failure audit back and ignores unknown legacy fields', () => {
    const stored = {
      failures: [{ windowId: 'w-legacy' }, 'nope'],
      lastWindowFailure: failure('w-2'),
      rolledWindows: { 'w-old': { collectedAt, entries: [] } },
      windows: [],
    };

    const read = readPersonalityEvidenceLedger(stored);

    expect(read?.lastWindowFailure).toEqual(failure('w-2'));
    expect(read?.windows).toHaveLength(0);
    expect((read as unknown as Record<string, unknown>).failures).toBeUndefined();
    expect((read as unknown as Record<string, unknown>).rolledWindows).toBeUndefined();
  });

  it('ignores legacy failures and rolledWindows without affecting derivation', () => {
    const stored = {
      failures: [{ consecutiveFailures: 3, windowId: 'w-legacy' }],
      indicatorSetVersion: 'bigfive-1',
      rolledWindows: {
        'w-old': { collectedAt, entries: [{ code: 'hit', indicatorId: 'C4-a' }] },
      },
      rollup: {},
      version: 1,
      windows: [],
    };

    const read = readPersonalityEvidenceLedger(stored);

    expect(read?.windows).toEqual([]);
    expect(read?.rollup).toEqual({});
    expect(read?.lastWindowFailure).toBeUndefined();
    expect(deriveFacetObservation(read, 'C4')).toMatchObject({
      hit: 0,
      miss: 0,
      n: 0,
      tier: 'none',
    });
  });
  it('reads persisted per-facet previous intervals back and drops malformed ones', () => {
    const stored = {
      ...emptyPersonalityEvidenceLedger(),
      facetIntervals: {
        C4: { atVersion: 2, interval: [0.4, 0.7], n: 24 },
        N1: { atVersion: 1, interval: [0.8, 0.2] },
        ZZ: { atVersion: 1, interval: [0.4, 0.7], n: 4 },
      },
    };

    const read = readPersonalityEvidenceLedger(stored);

    expect(read?.facetIntervals).toEqual({
      C4: { atVersion: 2, interval: [0.4, 0.7], n: 24 },
    });
  });
});
