import { StructuredOutputError } from '@lobechat/model-runtime';
import { describe, expect, it, vi } from 'vitest';

import { deriveFacetObservation } from '../personality/derive';
import { PERSONALITY_INDICATOR_IDS } from '../personality/indicators';
import type { PersonalityMaterialMessage } from '../personality/windows';
import {
  buildPersonalityIndicatorPrompt,
  buildPersonalityMbtiPrompt,
  personalityPrompt,
} from '../prompts/layers/personality';
import { UserPersonalityDocumentSchema } from '../schemas/personality';
import { PERSONALITY_INDICATOR_WINDOW_RECOVERY, PersonalityExtractor } from './personality';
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
  type RuntimeCall,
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

    expect(calls.map((call) => call.name)).toEqual([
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

  it('sends one function tool and no response schema on every personality call', async () => {
    const { runtime, calls } = createRuntime({
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput(),
    });

    await extractorFor(runtime).structuredCall(options);

    expect(calls.map((call) => call.name).sort()).toEqual([
      'personality_conclusion',
      'personality_dimensions',
      'personality_indicators',
    ]);
    for (const call of calls) {
      expect(call.tools).toHaveLength(1);
      const tool = call.tools?.[0];
      expect(tool).toMatchObject({
        function: {
          description: expect.any(String),
          name: call.name,
          parameters: { type: 'object' },
        },
        type: 'function',
      });
      expect(tool).not.toHaveProperty('strict');
      expect(tool?.function.strict).toBe(false);
      expect(call).not.toHaveProperty('schema');
      expect(call).not.toHaveProperty('response_format');
      expect(call).not.toHaveProperty('strict');
    }
  });

  it('keeps call metadata and measurement/conclusion model targets', async () => {
    const measurement = createRuntime({
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput(),
    });
    const conclusion = createRuntime({
      conclusion: [() => ({ conclusion: 'User is deliberate and systems-oriented.' })],
    });
    const extractor = new PersonalityExtractor({
      agent: 'layer-personality',
      conclusionModel: 'conclusion-model',
      conclusionModelRuntime: conclusion.runtime,
      model: 'measurement-model',
      modelRuntime: measurement.runtime,
    });

    await extractor.structuredCall({
      ...options,
      parentMemoryTraceKey: 'trace-personality',
      taskId: 'task-personality',
      topicId: 'topic-personality',
    });

    const metadata = {
      parent_memory_trace_key: 'trace-personality',
      taskId: 'task-personality',
      topicId: 'topic-personality',
      trigger: 'memory',
    };
    expect(measurement.calls).toHaveLength(2);
    expect(measurement.calls.every((call) => call.model === 'measurement-model')).toBe(true);
    expect(
      measurement.calls.every((call) => JSON.stringify(call.metadata) === JSON.stringify(metadata)),
    ).toBe(true);
    expect(conclusion.calls).toHaveLength(1);
    expect(conclusion.calls[0]?.model).toBe('conclusion-model');
    expect(conclusion.calls[0]?.metadata).toEqual(metadata);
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

    const indicatorCalls = calls.filter((call) => call.name === 'personality_indicators');
    expect(indicatorCalls).toHaveLength(2);
    expect(result.ledger.windows).toHaveLength(2);
    expect(result.ledger.windows[0]?.entries).toHaveLength(PERSONALITY_INDICATOR_IDS.length);
    expect(result.ledger.windows[0]?.partial).toBeUndefined();
    expect(result.ledger.windows[1]?.partial).toBe(true);
  });

  it('aborts when the indicator half is incomplete on a first round', async () => {
    const { runtime, calls } = createRuntime({
      indicators: () => indicatorsOutput({ omit: ['C4-a'] }),
      mbti: () => dimensionsOutput(),
    });

    await expect(extractorFor(runtime).structuredCall(options)).rejects.toThrow(/aborted/i);
    expect(calls.some((call) => call.name === 'personality_conclusion')).toBe(false);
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

describe('window-level failure isolation', () => {
  const twoWindowRound = () => {
    const messages = makeMessages(30);

    return {
      material: {
        ...roundMaterial,
        messageIds: messages.map((message) => message.id),
        messages,
        sourceIds: ['source_multi', ...sourceIds],
      },
      messages,
    };
  };

  const indicatorCalls = (calls: RuntimeCall[]) =>
    calls.filter((call) => call.name === 'personality_indicators');

  it('exposes the recovery defaults: enabled, one targeted retry', () => {
    expect(PERSONALITY_INDICATOR_WINDOW_RECOVERY).toEqual({ enabled: true, retries: 1 });
  });

  it('rejects only the window that omitted an indicator and keeps the round fresh', async () => {
    const { material, messages } = twoWindowRound();
    let call = 0;
    const { runtime, calls } = createRuntime({
      indicators: () => {
        call += 1;
        return call === 2 ? indicatorsOutput({ omit: ['N3-c'] }) : indicatorsOutput();
      },
      mbti: () => dimensionsOutput({ messageId: messages[0]?.id }),
    });

    const result = await extractorFor(runtime, {
      indicatorWindowRecovery: { enabled: false },
    }).structuredCall({ material });

    // One answer per window and no retry beyond them: the switch really disables the recovery.
    expect(indicatorCalls(calls)).toHaveLength(2);
    expect(result.sources).toEqual({ bigFive: 'fresh', mbti: 'fresh' });
    expect(result.indicatorWindows).toMatchObject({ status: 'partial', succeeded: 1, total: 2 });

    const failure = result.indicatorWindows.failed[0];
    expect(failure).toMatchObject({
      duplicateIndicators: [],
      missingIndicators: ['N3-c'],
    });
    expect(failure?.windowId).toBeTruthy();
    expect(failure?.reason).toContain('missing: [N3-c]');

    // The landed window is in the ledger; the rejected one exists only as a failure record.
    expect(result.ledger.windows).toHaveLength(1);
    expect(result.ledger.windows[0]?.entries).toHaveLength(PERSONALITY_INDICATOR_IDS.length);
    expect(result.ledger.lastWindowFailure).toEqual(failure);
    expect(result.reasoning).toContain('1/2 judged, 1 rejected');
  });

  it('records a window whose tool arguments fail schema parsing', async () => {
    const { material, messages } = twoWindowRound();
    let call = 0;
    const { runtime } = createRuntime({
      indicators: () => {
        call += 1;
        return call === 2 ? { unexpected: true } : indicatorsOutput();
      },
      mbti: () => dimensionsOutput({ messageId: messages[0]?.id }),
    });

    const result = await extractorFor(runtime, {
      indicatorWindowRecovery: { enabled: false },
    }).structuredCall({ material });

    expect(result.indicatorWindows).toMatchObject({
      status: 'partial',
      succeeded: 1,
      total: 2,
    });
    expect(result.indicatorWindows.failed).toHaveLength(1);
    expect(result.ledger.windows).toHaveLength(1);
  });

  it('rejects a window that repeated an indicator without spending a retry', async () => {
    const { material, messages } = twoWindowRound();
    let call = 0;
    let repeatedCount = 0;
    const { runtime, calls } = createRuntime({
      indicators: () => {
        call += 1;
        if (call !== 2) return indicatorsOutput();
        const output = indicatorsOutput();
        const repeated = output.judgements.find((item) => item.indicatorId === 'N3-c');
        output.judgements.push({ ...(repeated as (typeof output.judgements)[number]) });
        repeatedCount = output.judgements.length;
        return output;
      },
      mbti: () => dimensionsOutput({ messageId: messages[0]?.id }),
    });

    const result = await extractorFor(runtime).structuredCall({ material });

    expect(repeatedCount).toBe(PERSONALITY_INDICATOR_IDS.length + 1);
    // A duplicate cannot be repaired by asking for missing ids, so no retry is spent on it.
    expect(indicatorCalls(calls)).toHaveLength(2);
    expect(result.indicatorWindows).toMatchObject({ status: 'partial', succeeded: 1, total: 2 });
    expect(result.indicatorWindows.failed[0]).toMatchObject({
      duplicateIndicators: ['N3-c'],
      missingIndicators: [],
    });
    expect(result.indicatorWindows.failed[0]?.reason).toContain('duplicate: [N3-c]');
    expect(result.ledger.windows).toHaveLength(1);
    expect(result.ledger.lastWindowFailure).toMatchObject({ windowId: expect.any(String) });
  });

  it('records the window only after the targeted retry also misses', async () => {
    const { material, messages } = twoWindowRound();
    let call = 0;
    const { runtime, calls } = createRuntime({
      indicators: () => {
        call += 1;
        return call === 1 ? indicatorsOutput() : indicatorsOutput({ omit: ['N3-c'] });
      },
      mbti: () => dimensionsOutput({ messageId: messages[0]?.id }),
    });

    const result = await extractorFor(runtime).structuredCall({ material });

    const retried = indicatorCalls(calls);
    expect(retried).toHaveLength(3);
    expect(userContent(retried[2] as (typeof retried)[number])).toContain('CALL A RETRY');
    expect(userContent(retried[2] as (typeof retried)[number])).toContain('### N3-c ');
    expect(userContent(retried[2] as (typeof retried)[number])).not.toContain('### C4-a ');

    expect(result.indicatorWindows).toMatchObject({ status: 'partial', succeeded: 1, total: 2 });
    expect(result.indicatorWindows.failed[0]).toMatchObject({
      missingIndicators: ['N3-c'],
    });
    expect(result.indicatorWindows.failed[0]?.reason).toContain('after 2 attempt(s)');
  });

  it('lands the window when the targeted retry answers the missing indicator', async () => {
    const { material, messages } = twoWindowRound();
    let call = 0;
    const { runtime, calls } = createRuntime({
      indicators: () => {
        call += 1;
        if (call === 2) return indicatorsOutput({ omit: ['N3-c'] });
        if (call === 3) {
          const full = indicatorsOutput();
          return {
            judgements: full.judgements.filter((item) => item.indicatorId === 'N3-c'),
          };
        }
        return indicatorsOutput();
      },
      mbti: () => dimensionsOutput({ messageId: messages[0]?.id }),
    });

    const result = await extractorFor(runtime).structuredCall({ material });

    const retried = indicatorCalls(calls);
    expect(retried).toHaveLength(3);
    expect(userContent(retried[2] as (typeof retried)[number])).toContain('CALL A RETRY');
    expect(userContent(retried[2] as (typeof retried)[number])).toContain('### N3-c ');
    expect(userContent(retried[2] as (typeof retried)[number])).not.toContain('### C4-a ');

    expect(result.indicatorWindows).toEqual({
      failed: [],
      status: 'complete',
      succeeded: 2,
      total: 2,
    });
    expect(result.ledger.windows).toHaveLength(2);
    expect(result.ledger.lastWindowFailure).toBeUndefined();
    expect(
      result.ledger.windows.every(
        (window) => window.entries.length === PERSONALITY_INDICATOR_IDS.length,
      ),
    ).toBe(true);
    expect(
      result.ledger.windows[1]?.entries.find((entry) => entry.indicatorId === 'N3-c'),
    ).toMatchObject({ code: 'n/a' });
  });

  it('records a window whose call failed outright and still judges the other one', async () => {
    const { material, messages } = twoWindowRound();
    let call = 0;
    const { runtime } = createRuntime({
      indicators: () => {
        call += 1;
        if (call === 2) throw new Error('upstream 500 while judging the window');
        return indicatorsOutput();
      },
      mbti: () => dimensionsOutput({ messageId: messages[0]?.id }),
    });

    const result = await extractorFor(runtime).structuredCall({ material });

    expect(result.indicatorWindows).toMatchObject({ status: 'partial', succeeded: 1, total: 2 });
    expect(result.indicatorWindows.failed[0]).toMatchObject({
      duplicateIndicators: [],
      missingIndicators: [],
    });
    expect(result.indicatorWindows.failed[0]?.reason).toContain('upstream 500');
    expect(result.ledger.windows).toHaveLength(1);
  });

  it('keeps a rejected window out of the denominator and apart from an all-n/a ledger', async () => {
    const { material, messages } = twoWindowRound();
    const first = messages[0] as PersonalityMaterialMessage;
    const hit = indicatorsOutput({
      code: (id) => (id === 'C4-a' ? 'hit' : 'n/a'),
      // A hit has to quote the message it cites; the window text is this fixture's own material.
      quote: (id) => (id === 'C4-a' ? { messageId: first.id, quote: first.content } : undefined),
    });
    let failedCall = 0;
    const failed = await extractorFor(
      createRuntime({
        indicators: () => {
          failedCall += 1;
          return failedCall === 1 ? hit : indicatorsOutput({ omit: ['N3-c'] });
        },
        mbti: () => dimensionsOutput({ messageId: messages[0]?.id }),
      }).runtime,
      { indicatorWindowRecovery: { enabled: false } },
    ).structuredCall({ material });

    const control = await extractorFor(
      createRuntime({
        indicators: () => hit,
        mbti: () => dimensionsOutput({ messageId: messages[0]?.id }),
      }).runtime,
    ).structuredCall({
      // The same messages the first window of the failed round judged.
      material: {
        ...material,
        messageIds: messages.slice(0, 25).map((message) => message.id),
        messages: messages.slice(0, 25),
      },
    });

    const allNA = await extractorFor(
      createRuntime({
        indicators: () => indicatorsOutput(),
        mbti: () => dimensionsOutput({ messageId: messages[0]?.id }),
      }).runtime,
    ).structuredCall({ material });

    const failedObs = deriveFacetObservation(failed.ledger, 'C4');
    const controlObs = deriveFacetObservation(control.ledger, 'C4');
    const allNAObs = deriveFacetObservation(allNA.ledger, 'C4');

    expect(failed.indicatorWindows.status).toBe('partial');
    expect(allNA.indicatorWindows).toEqual({
      failed: [],
      status: 'complete',
      succeeded: 2,
      total: 2,
    });
    // A rejected window contributes no decision and no `n/a`; the denominator is the landed window.
    expect(failedObs.hit).toBe(1);
    expect(failedObs.n).toBe(controlObs.n);
    expect(failedObs.hit).toBe(controlObs.hit);
    expect(failedObs.miss).toBe(controlObs.miss);
    expect(failedObs.nA).toBe(controlObs.nA);
    // An all-`n/a` round has twice the `n/a` count for the same facet and no rejection record, so
    // "this window failed" never reads as "the opportunity did not hold".
    expect(allNAObs.n).toBe(0);
    expect(allNAObs.nA).toBeGreaterThan(failedObs.nA);
    expect(allNA.ledger.lastWindowFailure).toBeUndefined();
    expect(failed.ledger.lastWindowFailure).toBeDefined();
  });

  it('keeps 9 of 10 windows when only one of them is short', async () => {
    const messages: PersonalityMaterialMessage[] = Array.from({ length: 200 }, (_, index) => ({
      content: `Message ${index} records the release checklist and the decision it settled.`,
      createdAt: new Date(Date.UTC(2026, 11, 6, 8, 0, index)),
      // One source per message keeps every window at exactly the nominal size.
      id: `msg_${String(index).padStart(4, '0')}_x`,
      role: 'user',
      sourceId: `source_ten_${index}`,
    }));
    const material = {
      ...roundMaterial,
      messageIds: [...messageIds, ...messages.map((message) => message.id)],
      messages,
      sourceIds: [...sourceIds, ...messages.map((message) => message.sourceId as string)],
    };
    let call = 0;
    const { runtime } = createRuntime({
      indicators: () => {
        call += 1;
        // The fourth window answers 99 of 100; the other nine answer the whole set.
        return call === 4 ? indicatorsOutput({ omit: ['N3-c'] }) : indicatorsOutput();
      },
      mbti: () => dimensionsOutput({ messageId: messages[0]?.id }),
    });

    const result = await extractorFor(runtime, {
      indicatorWindowRecovery: { enabled: false },
    }).structuredCall({ material });

    expect(result.indicatorWindows.status).toBe('partial');
    expect(result.indicatorWindows.succeeded).toBe(9);
    expect(result.indicatorWindows.total).toBe(10);
    expect(result.indicatorWindows.failed).toHaveLength(1);
    expect(result.indicatorWindows.failed[0]).toMatchObject({
      missingIndicators: ['N3-c'],
    });
    expect(result.indicatorWindows.failed[0]?.reason).toContain('missing: [N3-c]');
    expect(result.ledger.windows).toHaveLength(9);
    expect(result.ledger.lastWindowFailure).toBeDefined();
    expect(result.reasoning).toContain('9/10 judged, 1 rejected');
  });
  it('carries the previous ledger over when every window failed, keeping the rejection visible', async () => {
    const { material, messages } = twoWindowRound();
    const first = messages[0] as PersonalityMaterialMessage;
    const hit = indicatorsOutput({
      code: (id) => (id === 'C4-a' ? 'hit' : 'n/a'),
      quote: (id) => (id === 'C4-a' ? { messageId: first.id, quote: first.content } : undefined),
    });
    const settled = await extractorFor(
      createRuntime({
        indicators: () => hit,
        mbti: () => dimensionsOutput({ messageId: first.id }),
      }).runtime,
    ).structuredCall({ material });

    const allFailed = await extractorFor(
      createRuntime({
        indicators: () => indicatorsOutput({ omit: ['N3-c'] }),
        mbti: () => dimensionsOutput({ messageId: first.id }),
      }).runtime,
      { indicatorWindowRecovery: { enabled: false } },
    ).structuredCall({
      material,
      previousLedger: settled.ledger,
      previousProfile: settled.document,
    });

    // Nothing landed, so the half carries over instead of being written as an empty measurement.
    expect(allFailed.sources.bigFive).toBe('carried-over');
    expect(allFailed.indicatorWindows).toMatchObject({ status: 'failed', succeeded: 0, total: 2 });
    expect(allFailed.indicatorWindows.failed).toHaveLength(2);
    expect(allFailed.ledger.windows).toEqual(settled.ledger.windows);
    expect(allFailed.ledger.lastWindowFailure).toEqual(allFailed.indicatorWindows.failed[1]);
    expect(allFailed.reasoning).toContain('0/2 judged, 2 rejected');

    // The facet keeps its previous reading; a failed window is not an `n/a` judgement.
    const settledObs = deriveFacetObservation(settled.ledger, 'C4');
    const carriedObs = deriveFacetObservation(allFailed.ledger, 'C4');
    expect(carriedObs.hit).toBe(settledObs.hit);
    expect(carriedObs.nA).toBe(settledObs.nA);
    expect(carriedObs.n).toBe(settledObs.n);

    const allNA = await extractorFor(
      createRuntime({
        indicators: () => indicatorsOutput(),
        mbti: () => dimensionsOutput({ messageId: first.id }),
      }).runtime,
    ).structuredCall({ material });
    expect(deriveFacetObservation(allNA.ledger, 'C4').nA).toBeGreaterThan(carriedObs.nA);
    expect(allNA.ledger.lastWindowFailure).toBeUndefined();
  });
});

describe('conclusion call retry', () => {
  const callNames = (calls: RuntimeCall[], name: string) =>
    calls.filter((call) => call.name === name);

  it('retries only the conclusion call and reuses the completed A/B measurements', async () => {
    const { runtime, calls } = createRuntime({
      conclusion: [
        () => {
          throw new StructuredOutputError('no tool calls returned');
        },
        () => ({ conclusion: 'User is deliberate and systems-oriented.' }),
      ],
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime, {
      conclusionRecovery: { delaysMs: [] },
    }).structuredCall(options);

    // A judged its one window once and B ran once: the C retry never re-entered measurement.
    expect(callNames(calls, 'personality_indicators')).toHaveLength(1);
    expect(callNames(calls, 'personality_dimensions')).toHaveLength(1);
    expect(callNames(calls, 'personality_conclusion')).toHaveLength(2);
    expect(result.document.conclusion).toBe('User is deliberate and systems-oriented.');
    expect(result.sources).toEqual({ bigFive: 'fresh', mbti: 'fresh' });
    expect(result.ledger.windows).toHaveLength(1);
  });

  it('also retries a transient provider failure on the conclusion call', async () => {
    const { runtime, calls } = createRuntime({
      conclusion: [
        () => {
          throw Object.assign(new Error('503 Service Unavailable'), { status: 503 });
        },
        () => ({ conclusion: 'User is deliberate and systems-oriented.' }),
      ],
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime, {
      conclusionRecovery: { delaysMs: [] },
    }).structuredCall(options);

    expect(callNames(calls, 'personality_indicators')).toHaveLength(1);
    expect(callNames(calls, 'personality_dimensions')).toHaveLength(1);
    expect(callNames(calls, 'personality_conclusion')).toHaveLength(2);
    expect(result.document.conclusion).toBe('User is deliberate and systems-oriented.');
  });

  it('retries a conclusion that fails schema parsing without re-running measurements', async () => {
    const { runtime, calls } = createRuntime({
      conclusion: [() => ({}), () => ({ conclusion: 'User is deliberate and systems-oriented.' })],
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime, {
      conclusionRecovery: { delaysMs: [] },
    }).structuredCall(options);

    expect(callNames(calls, 'personality_indicators')).toHaveLength(1);
    expect(callNames(calls, 'personality_dimensions')).toHaveLength(1);
    expect(callNames(calls, 'personality_conclusion')).toHaveLength(2);
    expect(result.document.conclusion).toBe('User is deliberate and systems-oriented.');
  });
  it('throws when every conclusion attempt fails, without re-running the measurements', async () => {
    const fail = () => {
      throw new StructuredOutputError('no tool calls returned');
    };
    const { runtime, calls } = createRuntime({
      conclusion: [fail, fail, fail],
      indicators: () => indicatorsOutput(),
      mbti: () => dimensionsOutput(),
    });

    await expect(
      extractorFor(runtime, { conclusionRecovery: { delaysMs: [] } }).structuredCall(options),
    ).rejects.toThrow(StructuredOutputError);

    expect(callNames(calls, 'personality_indicators')).toHaveLength(1);
    expect(callNames(calls, 'personality_dimensions')).toHaveLength(1);
    expect(callNames(calls, 'personality_conclusion')).toHaveLength(3);
  });
});
