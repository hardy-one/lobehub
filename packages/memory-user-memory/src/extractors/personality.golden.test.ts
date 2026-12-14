import { describe, expect, it, vi } from 'vitest';

import { PERSONALITY_INDICATOR_IDS } from '../personality/indicators';
import type { PersonalityMaterialMessage } from '../personality/windows';
import {
  buildPersonalityIndicatorPrompt,
  buildPersonalityMbtiPrompt,
  personalityPrompt,
} from '../prompts/layers/personality';
import { UserPersonalityDocumentSchema } from '../schemas/personality';
import {
  allContent,
  capturedAt,
  createRuntime,
  DIMENSION_LEANS,
  dimensionsOutput,
  ESFP_LEANS,
  ESTJ_LEANS,
  extractorFor,
  indicatorsOutput,
  messageIds,
  options,
  previousProfile,
  roundMaterial,
  sourceIds,
  userContent,
  windowMessage,
  windowText,
} from './personality.testUtils';

vi.mock('@lobechat/context-engine', () => ({
  renderPlaceholderTemplate: (template: string, values: Record<string, unknown>) =>
    template.replaceAll(/\{\{\s*(\w+)\s*\}\}/g, (_match, key: string) => {
      const value = values[key];
      if (Array.isArray(value)) return value.join(', ');
      return value === undefined || value === null ? '' : String(value);
    }),
}));

const stringify = (value: unknown) => JSON.stringify(value);

const makeMessages = (count: number): PersonalityMaterialMessage[] =>
  Array.from({ length: count }, (_, index) => ({
    content: `Message ${index} talks about the release plan and the checklist for it.`,
    createdAt: new Date(Date.UTC(2026, 11, 6, 8, 0, index)),
    id: `msg_${String(index).padStart(3, '0')}_x`,
    role: 'user',
    sourceId: 'source_multi',
  }));

describe('personality extraction v4 prompt contract', () => {
  it('asks for four-value indicator judgements and never for scores', () => {
    expect(personalityPrompt).toContain('Call A — Big Five behavioural indicator judgement');
    expect(personalityPrompt).not.toContain('Score every Big Five facet');
    expect(personalityPrompt).not.toContain('is an item-style number from 0 to 100');
    for (const code of ['`hit`', '`miss`', '`n/a`', '`pending`']) {
      expect(personalityPrompt).toContain(code);
    }
    expect(personalityPrompt).toContain('Never output a score, a percentage, a band, a trend');
    // The MBTI half is untouched: same four trends and the same per-dimension rules.
    for (const trend of ['`same`', '`stronger`', '`weaker`', '`new`']) {
      expect(personalityPrompt).toContain(trend);
    }
    expect(personalityPrompt).toContain('`trend` must be `same` when `lean` is `undetermined`');
    expect(personalityPrompt).toContain('The same utterance can never be counted twice');
  });

  it('renders the whole indicator set and one window into the Call A prompt', () => {
    const prompt = buildPersonalityIndicatorPrompt({ material: 'WINDOW', windowId: 'w-1' });

    for (const indicatorId of PERSONALITY_INDICATOR_IDS) {
      expect(prompt).toContain(`### ${indicatorId} `);
    }
    expect(prompt).toContain('WINDOW');
    expect(prompt).toContain('w-1');
    expect(prompt).toContain(
      'a quotation from another window or from an indicator example is demoted to `pending`',
    );
    // a judgement may depend only on this window and this indicator
    expect(prompt).not.toContain('PREVIOUS ROUND');
  });

  it('keeps the MBTI prompt contract and adds the material', () => {
    const prompt = buildPersonalityMbtiPrompt(null, 'WINDOW');

    expect(prompt).toContain('`stronger` / `weaker` / `same` / `new`');
    expect(prompt).toContain('PREVIOUS ROUND MBTI DIMENSIONS: none');
    expect(prompt).toContain('WINDOW');
  });
});

describe('indicator judgement → evidence ledger', () => {
  it('runs both measurements in parallel and writes the ledger instead of facet scores', async () => {
    const { runtime, calls, maxInFlight } = createRuntime({
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime).structuredCall(options);

    expect(calls.map((call) => call.schema?.name)).toEqual([
      'personality_indicators',
      'personality_dimensions',
      'personality_conclusion',
    ]);
    expect(maxInFlight()).toBe(2);
    expect(UserPersonalityDocumentSchema.safeParse(result.document).success).toBe(true);
    expect(result.sources).toEqual({ bigFive: 'fresh', mbti: 'fresh' });

    // No facet readings are written any more: the Big Five block is empty on purpose.
    expect(result.document.bigFive).toEqual({ aspects: [], domains: [], facets: [] });
    expect(stringify(result.document)).not.toMatch(/"score"|"level"|"aspect"/);

    // The ledger holds one judgement per indicator, and every reading is derived from it.
    expect(result.ledger.indicatorSetVersion).toBe('bigfive-1');
    expect(result.ledger.windows).toHaveLength(1);
    expect(result.ledger.windows[0]?.entries).toHaveLength(PERSONALITY_INDICATOR_IDS.length);
    expect(result.ledger.windows[0]?.entries.every((entry) => entry.code === 'n/a')).toBe(true);
    expect(stringify(result.ledger)).not.toMatch(/"score"|"hitRate"|"interval"/);

    const conclusionCall = calls[2];
    const conclusionText = allContent(conclusionCall);
    expect(conclusionText).toContain('MERGED OBSERVATION');
    expect(conclusionText).not.toContain(windowText);
    expect(conclusionText).not.toContain(messageIds[0] as string);
    expect(conclusionText).not.toContain('"score"');
  });

  it('keeps a hit whose quotation is verbatim in the message it cites', async () => {
    const { runtime } = createRuntime({
      indicators: () => indicatorsOutput({ code: (id) => (id === 'C4-a' ? 'hit' : 'n/a') }),
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime).structuredCall(options);
    const entry = result.ledger.windows[0]?.entries.find((item) => item.indicatorId === 'C4-a');

    expect(entry).toMatchObject({
      code: 'hit',
      facet: 'C4',
      messageId: messageIds[0],
      polarity: 'marker',
      quote: windowText,
      quoteCheck: 'exact',
    });
    // A hit is the only code that moves a facet towards its high end.
    const observation = result.ledger.windows[0]?.entries.filter((item) => item.code === 'hit');
    expect(observation).toHaveLength(1);
  });

  it('demotes a hit whose quotation cannot be located to pending and keeps the reason', async () => {
    const { runtime } = createRuntime({
      indicators: () =>
        indicatorsOutput({
          code: (id) => (id === 'C4-a' ? 'hit' : 'n/a'),
          quote: () => ({ messageId: messageIds[0], quote: 'I never said this sentence.' }),
        }),
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime).structuredCall(options);
    const entry = result.ledger.windows[0]?.entries.find((item) => item.indicatorId === 'C4-a');

    expect(entry).toMatchObject({
      code: 'pending',
      downgradeReason: 'quote-not-found-in-source',
      polarity: null,
      quote: 'I never said this sentence.',
      quoteCheck: 'failed',
    });
    // It is not turned into a miss: "cannot locate" is not "the behaviour was absent".
    expect(entry?.code).not.toBe('miss');
  });

  it('demotes a hit that quotes an indicator example instead of the user', async () => {
    const { runtime } = createRuntime({
      indicators: () =>
        indicatorsOutput({
          code: (id) => (id === 'C4-a' ? 'hit' : 'n/a'),
          quote: () => ({
            messageId: messageIds[0],
            quote: '这一步做完的标准是：30 个 facet 每个都有 ≥3 条指示，且没有一条靠『同上』省略。',
          }),
        }),
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime).structuredCall(options);
    const entry = result.ledger.windows[0]?.entries.find((item) => item.indicatorId === 'C4-a');

    expect(entry).toMatchObject({
      code: 'pending',
      downgradeReason: 'quote-from-indicator-example',
    });
  });

  it('demotes a hit with no quotation at all', async () => {
    const { runtime } = createRuntime({
      indicators: () =>
        indicatorsOutput({ code: (id) => (id === 'C4-a' ? 'hit' : 'n/a'), quote: () => ({}) }),
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime).structuredCall(options);
    const entry = result.ledger.windows[0]?.entries.find((item) => item.indicatorId === 'C4-a');

    expect(entry).toMatchObject({ code: 'pending', downgradeReason: 'quote-not-found-in-source' });
  });

  it('cuts the round into windows and judges every one of them', async () => {
    const messages = makeMessages(30);
    const { runtime, calls } = createRuntime({
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput({ messageId: messages[0]?.id }),
    });

    const result = await extractorFor(runtime).structuredCall({
      material: {
        ...roundMaterial,
        messageIds: messages.map((message) => message.id),
        messages,
        sourceIds: ['source_multi', ...sourceIds],
      },
    });

    const indicatorCalls = calls.filter((call) => call.schema?.name === 'personality_indicators');
    expect(indicatorCalls).toHaveLength(2);
    expect(result.ledger.windows).toHaveLength(2);
    expect(result.ledger.windows[0]?.entries).toHaveLength(PERSONALITY_INDICATOR_IDS.length);
    expect(result.ledger.windows[0]?.partial).toBeUndefined();
    expect(result.ledger.windows[1]?.partial).toBe(true);
    expect(result.ledger.windows[0]?.windowId).not.toBe(result.ledger.windows[1]?.windowId);
  });

  it('replaces the record of a re-judged window and keeps the earlier judgement as supersedes', async () => {
    const { runtime } = createRuntime({
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput(),
    });
    const extractor = extractorFor(runtime);
    const first = await extractor.structuredCall(options);

    const { runtime: secondRuntime } = createRuntime({
      indicators: () => indicatorsOutput({ code: (id) => (id === 'C4-a' ? 'hit' : 'n/a') }),
      mbti: () => dimensionsOutput(),
    });
    const second = await extractorFor(secondRuntime).structuredCall({
      ...options,
      previousLedger: first.ledger,
      previousProfile: first.document,
    });

    // One record per (indicatorId, windowId): the window was replaced, not duplicated.
    expect(second.ledger.windows).toHaveLength(1);
    const entry = second.ledger.windows[0]?.entries.find((item) => item.indicatorId === 'C4-a');
    expect(entry?.code).toBe('hit');
    expect(entry?.supersedes).toBe(
      first.ledger.windows[0]?.entries.find((item) => item.indicatorId === 'C4-a')?.collectedAt,
    );
  });

  it('aborts when the indicator half is incomplete on a first round', async () => {
    const { runtime, calls } = createRuntime({
      indicators: () => indicatorsOutput({ omit: ['C4-a'] }),
      mbti: () => dimensionsOutput(),
    });

    await expect(extractorFor(runtime).structuredCall(options)).rejects.toThrow(/aborted/i);
    expect(calls.some((call) => call.schema?.name === 'personality_conclusion')).toBe(false);
  });

  it('rejects an indicator id outside the set', async () => {
    const { runtime } = createRuntime({
      indicators: () => {
        const output = indicatorsOutput();
        output.judgements.push({
          code: 'n/a',
          indicatorId: 'C4-z',
          rationale: 'not in the set',
        });
        return output;
      },
      mbti: () => dimensionsOutput(),
    });

    await expect(extractorFor(runtime).structuredCall(options)).rejects.toThrow(/aborted/i);
  });

  it('carries the previous ledger over when the round has no structured messages', async () => {
    const { runtime } = createRuntime({
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput(),
    });
    const extractor = extractorFor(runtime);
    const first = await extractor.structuredCall(options);

    const { runtime: carriedRuntime } = createRuntime({
      mbti: () => dimensionsOutput(),
    });
    const carried = await extractorFor(carriedRuntime).structuredCall({
      material: { ...roundMaterial, messages: undefined },
      previousLedger: first.ledger,
      previousProfile: first.document,
    });

    expect(carried.sources.bigFive).toBe('carried-over');
    expect(carried.ledger).toEqual(first.ledger);
  });
});

describe('MBTI path (unchanged)', () => {
  it('assembles the type from the four judgements and keeps accumulated strength', async () => {
    const previous = previousProfile();
    previous.mbti.dimensions = previous.mbti.dimensions.map((item) =>
      item.dimension === 'EI'
        ? { ...item, clarity: 'clear', clearRounds: 2, lean: 'I', strength: 'stable' }
        : item,
    );

    const { runtime } = createRuntime({
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput(),
    });
    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: previous,
    });

    const ei = result.document.mbti.dimensions.find((item) => item.dimension === 'EI');

    expect(result.document.mbti.dimensions.map((item) => item.lean)).toEqual(['I', 'N', 'T', 'J']);
    expect(result.document.mbti.type).toBe('INTJ');
    expect(ei?.strength).toBe('stable');
    expect(ei?.clearRounds).toBe(3);
  });

  it('holds a differing letter for one clear round and switches on the second', async () => {
    const previous = previousProfile(); // INTJ
    let mbtiRound = 0;
    const { runtime, calls } = createRuntime({
      indicators: () => indicatorsOutput(),
      mbti: () =>
        dimensionsOutput({
          leans: ESTJ_LEANS,
          messageId: mbtiRound++ === 0 ? 'msg_round_current' : 'msg_round_next',
        }),
    });
    const extractor = extractorFor(runtime);

    const held = await extractor.structuredCall({ ...options, previousProfile: previous });
    expect(held.document.mbti.type).toBe('INTJ');
    expect(held.pending).toEqual({ EI: { lean: 'E', rounds: 1 }, SN: { lean: 'S', rounds: 1 } });
    expect(held.typeSwitch).toBeNull();

    const switched = await extractor.structuredCall({
      material: { ...roundMaterial, messageIds: [...messageIds, 'msg_round_next'] },
      previousConfirmation: held.confirmation,
      previousLedger: held.ledger,
      previousPending: held.pending,
      previousProfile: held.document,
    });

    expect(switched.document.mbti.type).toBe('ESTJ');
    expect(switched.typeSwitch).toMatchObject({
      applied: true,
      dimension: 'EI',
      from: 'I',
      to: 'E',
    });
    expect(UserPersonalityDocumentSchema.safeParse(switched.document).success).toBe(true);
    // Two rounds: two indicator calls, two dimension calls, two conclusions.
    expect(calls).toHaveLength(6);
  });

  it('advances a four-dimension INTJ → ESFP flip through pending across two rounds', async () => {
    const previous = previousProfile(); // INTJ
    let mbtiRound = 0;
    const { runtime } = createRuntime({
      indicators: () => indicatorsOutput(),
      mbti: () =>
        dimensionsOutput({
          leans: ESFP_LEANS,
          messageId: mbtiRound++ === 0 ? 'msg_round_current' : 'msg_round_next',
        }),
    });
    const extractor = extractorFor(runtime);

    const held = await extractor.structuredCall({ ...options, previousProfile: previous });
    expect(held.document.mbti.type).toBe('INTJ');
    expect(held.pending).toEqual({
      EI: { lean: 'E', rounds: 1 },
      SN: { lean: 'S', rounds: 1 },
      TF: { lean: 'F', rounds: 1 },
      JP: { lean: 'P', rounds: 1 },
    });

    const switched = await extractor.structuredCall({
      material: { ...roundMaterial, messageIds: [...messageIds, 'msg_round_next'] },
      previousConfirmation: held.confirmation,
      previousLedger: held.ledger,
      previousPending: held.pending,
      previousProfile: held.document,
    });

    expect(switched.document.mbti.type).toBe('ESFP');
    expect(switched.typeSwitch).toMatchObject({
      applied: true,
      dimension: 'EI',
      from: 'I',
      to: 'E',
    });
  });

  it('rebuilds judgements from a legacy four-letter type when the MBTI half fails', async () => {
    const previous = previousProfile();
    previous.mbti.dimensions = [];

    const { runtime } = createRuntime({
      indicators: () => indicatorsOutput(),
      mbti: () => {
        throw new Error('dimension call failed');
      },
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: previous,
    });

    expect(result.sources.mbti).toBe('carried-over');
    expect(result.document.mbti.type).toBe(previous.mbti.type);
    expect(result.document.mbti.dimensions).toHaveLength(4);
  });

  it('aborts when both measurement halves fail even with a previous profile', async () => {
    const { runtime } = createRuntime({
      indicators: () => {
        throw new Error('indicator call failed');
      },
      mbti: () => {
        throw new Error('dimension call failed');
      },
    });

    await expect(
      extractorFor(runtime).structuredCall({ ...options, previousProfile: previousProfile() }),
    ).rejects.toThrow(/aborted/i);
  });

  it('does not render the retired facet scores into either prompt', async () => {
    const { runtime, calls } = createRuntime({
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput(),
    });

    await extractorFor(runtime).structuredCall({ ...options, previousProfile: previousProfile() });

    expect(userContent(calls[0])).toContain('CALL A');
    expect(userContent(calls[0])).toContain(windowText);
    // Call A is window-only: the previous revision never enters the judgement.
    expect(userContent(calls[0])).not.toContain('msg_previous_round');
    expect(allContent(calls[1])).toContain('CALL B');
    expect(allContent(calls[1])).toContain(capturedAt.slice(0, 10));
    const callB = userContent(calls[1]);
    expect(callB).not.toContain('"score"');
    expect(allContent(calls[0])).not.toContain('"score"');
    expect(sourceIds[0] as string).toBeTruthy();
    expect(DIMENSION_LEANS.EI).toBe('I');
    expect(windowMessage.role).toBe('user');
  });
});
