import { mkdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';

import type {
  PersonalityBigFiveFacet,
  PersonalityFacetObservation,
  UserPersonalityDocument,
} from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { MessagesEngine } from '../../engine/messages/MessagesEngine';
import type { MessagesEngineParams } from '../../engine/messages/types';
import type { PipelineContext } from '../../types';
import { renderPersonalityInjection } from '../PersonalityInjector';
import { UserMemoryInjector, type UserMemoryInjectorConfig } from '../UserMemoryInjector';

const EVIDENCE = {
  capturedAt: new Date('2026-11-20T10:00:00.000Z'),
  messageIds: ['msg-1'],
  quote: 'Rewrote the plan twice before the first commit.',
  rationale: 'Shows a preference for settling the structure up front.',
  sourceIds: ['source-1'],
  traitRef: 'bigFive.facets.O1',
  weight: 0.9,
};

const FACETS: PersonalityBigFiveFacet[] = ['O1', 'C1'];

const document: UserPersonalityDocument = {
  bigFive: {
    domains: [
      { confidence: 0.56, domain: 'O', level: 'high', score: 67 },
      { confidence: 0.78, domain: 'C', level: 'medium', score: 55 },
      { confidence: 0.42, domain: 'E', level: 'low', score: 30 },
      { confidence: 0.68, domain: 'A', level: 'high', score: 76 },
      { confidence: 0.67, domain: 'N', level: 'medium', score: 50 },
    ],
    facets: FACETS.map((facet, index) => ({
      confidence: 0.7,
      evidence: facet === 'O1' ? [EVIDENCE] : [],
      facet,
      score: 72 - index * 12,
    })),
  },
  conclusion: 'A calm, methodical operator.',
  mbti: {
    dimensions: (
      [
        ['EI', 'I'],
        ['SN', 'S'],
        ['TF', 'T'],
        ['JP', 'J'],
      ] as const
    ).map(([dimension, lean]) => ({ clarity: 'clear' as const, dimension, evidence: [], lean })),
    type: 'ISTJ',
  },
};

const profile = {
  capturedAt: new Date('2026-11-21T08:30:00.000Z'),
  document,
  version: 3,
};

/** The block the profile renders to: the injected text itself, which this change must not touch. */
const personalityBlock = renderPersonalityInjection(profile)!.content;

const memories = {
  contexts: [{ description: 'Works on a compiler', id: 'ctx-1', title: 'work' }],
  identities: [
    { description: 'Compiler engineer', id: 'id-1', role: 'Engineer', type: 'professional' },
  ],
  persona: { narrative: 'A compiler engineer who plans before coding.', tagline: 'Planner' },
  preferences: [{ conclusionDirectives: 'Answer with a plan first', id: 'pref-1' }],
};

const evidenceDir = process.env.LOBE491_EVIDENCE_DIR;

/** Delivery evidence is written only when a directory is named; the assertions never depend on it. */
const writeEvidence = (name: string, content: string) => {
  if (!evidenceDir) return;
  mkdirSync(evidenceDir, { recursive: true });
  writeFileSync(path.join(evidenceDir, name), content);
};

const createContext = (messages: any[] = []): PipelineContext => ({
  initialState: { messages: [], model: 'gpt-4', provider: 'openai' },
  isAborted: false,
  messages,
  metadata: { maxTokens: 4096, model: 'gpt-4' },
});

const inject = async (config: UserMemoryInjectorConfig): Promise<string> => {
  const result = await new UserMemoryInjector(config).process(
    createContext([
      { content: 'System prompt', id: 'sys-1', role: 'system' },
      { content: 'Hello', id: 'user-1', role: 'user' },
    ]),
  );
  const injection = result.messages.find((message) => message.meta?.systemInjection === true);

  return typeof injection?.content === 'string' ? injection.content : '';
};

const createParams = (overrides: Partial<MessagesEngineParams> = {}): MessagesEngineParams => ({
  messages: [
    { content: 'Hello', createdAt: 1, id: 'msg-1', role: 'user', updatedAt: 1 },
  ] as MessagesEngineParams['messages'],
  model: 'gpt-4',
  provider: 'openai',
  ...overrides,
});

const messageText = (content: unknown): string => {
  if (typeof content === 'string') return content;
  if (Array.isArray(content))
    return content
      .filter((part): part is { text: string; type: 'text' } => part?.type === 'text')
      .map((part) => part.text)
      .join('\n');

  return '';
};

/** Positions of the six sections, read from the rendered block rather than from a fixture. */
const sectionOrder = (content: string): number[] =>
  [
    '<instruction>',
    '<persona',
    '<user_personality ',
    '<identities',
    '<contexts',
    '<preferences',
  ].map((tag) => content.indexOf(tag));

describe('personality profile inside the user memory block', () => {
  const full = () => ({ memories, personality: { enabled: true, profile } });

  it('renders the sections in the order instruction → persona → personality → identities → contexts → preferences', async () => {
    const content = await inject(full());
    const positions = sectionOrder(content);

    expect(positions.every((position) => position >= 0)).toBe(true);
    expect([...positions].sort((left, right) => left - right)).toEqual(positions);
    expect(content.match(/<user_memory>/g)).toHaveLength(1);
    expect(content.match(/<user_personality /g)).toHaveLength(1);
  });

  it('keeps the rest of the block byte-identical when the personality switch is off', async () => {
    const on = await inject(full());
    const off = await inject({ memories, personality: { enabled: false, profile } });

    expect(off).not.toContain('<user_personality');
    // The profile plus the newline that joins it to the next section is the whole difference.
    expect(on.replace(`${personalityBlock}\n`, '')).toBe(off);
  });

  it('injects instruction and profile for a user who has a profile but no memory rows', async () => {
    const content = await inject({ personality: { enabled: true, profile } });

    expect(content).toContain('<instruction>');
    expect(content).toContain('<user_personality ');
    expect(content).not.toContain('<persona');
    expect(content).not.toContain('<identities');
    expect(content.trimEnd().endsWith('</user_memory>')).toBe(true);
  });

  it('injects the profile text itself, unwrapped and unchanged', async () => {
    const content = await inject(full());
    const start = content.indexOf('<user_personality ');
    const end = content.indexOf('</user_personality>') + '</user_personality>'.length;

    expect(content.slice(start, end)).toBe(personalityBlock);
  });

  it('injects nothing when neither a memory row nor a profile is available', async () => {
    expect(await inject({})).toBe('');
    expect(await inject({ memories: { contexts: [], preferences: [] } })).toBe('');
  });

  it('keeps the memory-only block free of an empty personality section', async () => {
    const content = await inject({ memories });

    expect(content).toContain('<user_memory>');
    expect(content).not.toContain('<user_personality');
  });

  describe('context replay', () => {
    const run = (overrides: Partial<MessagesEngineParams> = {}) =>
      new MessagesEngine(createParams(overrides)).process();

    /** Run the turn once to capture its snapshot, then replay it as the next turn receives it. */
    const replay = async (userMemory: MessagesEngineParams['userMemory']) => {
      const first = await run({ contextReplay: { invocationId: 'a1' }, userMemory });
      const snapshot = first.metadata.contextReplaySnapshot!;
      const next = await run({
        contextReplay: { invocationId: 'a2' },
        messages: [
          { content: 'u1', id: 'u1', role: 'user' } as MessagesEngineParams['messages'][number],
          {
            content: 'EARLIER ANSWER',
            id: 'a1',
            metadata: { contextReplay: snapshot },
            role: 'assistant',
          } as MessagesEngineParams['messages'][number],
        ],
        userMemory,
      });

      return { messages: next.messages, snapshot };
    };

    const segment = (messages: Awaited<ReturnType<typeof replay>>['messages']): string =>
      messageText(
        messages.find((message) => messageText(message.content).includes('<user_memory>'))?.content,
      );

    const withProfile = {
      enabled: true,
      memories,
      personality: { enabled: true, profile },
    };

    it('renders one UserMemoryInjector segment and no PersonalityInjector segment', async () => {
      const { messages, snapshot } = await replay(withProfile);
      const rendered = JSON.stringify(messages);

      expect(snapshot.changes.map((change) => change.key)).toContain('UserMemoryInjector');
      expect(JSON.stringify(snapshot)).not.toContain('PersonalityInjector');
      expect(rendered).toContain('source=\\"UserMemoryInjector\\"');
      expect(rendered).not.toContain('PersonalityInjector');
      expect(rendered).toContain('user_personality');
    });

    /**
     * Snapshots written before the profile moved into the memory block stored the profile as a
     * `PersonalityInjector` change of its own. Replaying that change would inject the block a
     * second time, so it is skipped while reading — and only while reading.
     */
    it('skips a retired PersonalityInjector change and leaves the stored snapshot untouched', async () => {
      const first = await run({ contextReplay: { invocationId: 'a1' }, userMemory: withProfile });
      const captured = first.metadata.contextReplaySnapshot!;
      const legacy = {
        ...captured,
        changes: [
          ...captured.changes,
          {
            key: 'PersonalityInjector',
            messages: [{ content: personalityBlock, id: 'legacy:0', role: 'user' as const }],
            sourceIds: [],
          },
        ],
      };
      const storedBefore = JSON.stringify(legacy);
      const answer = {
        content: 'EARLIER ANSWER',
        id: 'a1',
        metadata: { contextReplay: legacy },
        role: 'assistant',
      } as MessagesEngineParams['messages'][number];

      const next = await run({
        contextReplay: { invocationId: 'a2' },
        messages: [
          { content: 'u1', id: 'u1', role: 'user' } as MessagesEngineParams['messages'][number],
          answer,
        ],
        userMemory: withProfile,
      });

      const rendered = JSON.stringify(next.messages);

      // Before the fix this was two: the historical block plus the replayed legacy change.
      expect(rendered.match(/<user_personality /g)).toHaveLength(1);
      expect(rendered).not.toContain('source=\\"PersonalityInjector\\"');
      // Skipping is a read-side filter: the snapshot the turn was replayed from is unchanged.
      expect(JSON.stringify(legacy)).toBe(storedBefore);
      expect(JSON.stringify(answer.metadata?.contextReplay)).toBe(storedBefore);
    });

    /** Both entries read an omitted switch the same way: on, unless it is explicitly `false`. */
    it('injects the profile when the personality switch is undefined at both entries', async () => {
      // Entry 1: the injector's own switch.
      expect(await inject({ enabled: true, personality: { profile } })).toContain(
        '<user_personality ',
      );

      // Entry 2: the engine's gate, which decides whether the provider is built at all.
      const engine = await run({ userMemory: { enabled: true, personality: { profile } } });

      expect(JSON.stringify(engine.messages)).toContain('<user_personality ');
    });

    it('dumps the three switch scenarios as the final message sequence', async () => {
      const on = segment((await replay(withProfile)).messages);
      const off = segment(
        (
          await replay({
            ...withProfile,
            personality: { enabled: false, profile },
          })
        ).messages,
      );
      const profileOnly = segment(
        (await replay({ enabled: true, personality: { enabled: true, profile } })).messages,
      );

      expect(sectionOrder(on).every((position) => position >= 0)).toBe(true);
      expect(off).not.toContain('<user_personality');
      // Same memories, personality switch off: everything but the section itself is unchanged.
      expect(on.replace(`${personalityBlock}\n`, '')).toBe(off);
      expect(profileOnly).toContain('<instruction>');
      expect(profileOnly).toContain('<user_personality ');
      expect(profileOnly).not.toContain('<identities');

      const start = on.indexOf('<user_personality ');
      const end = on.indexOf('</user_personality>') + '</user_personality>'.length;

      writeEvidence('A-segment-personality-on.txt', on);
      writeEvidence('B-segment-personality-off.txt', off);
      writeEvidence('C-segment-profile-only.txt', profileOnly);
      writeEvidence('current-personality-block.txt', on.slice(start, end));
      writeEvidence(
        'A-final-messages.json',
        JSON.stringify((await replay(withProfile)).messages, null, 2),
      );
    });
  });
});

describe('personality injection gate', () => {
  const ledgerObservation: PersonalityFacetObservation = {
    answeredIndicators: 3,
    coverage: 'half',
    facet: 'C4',
    hit: 5,
    miss: 2,
    n: 7,
    nA: 1,
    pending: 0,
    tier: 'moderate',
    totalIndicators: 4,
  };

  const ledgerDocument: UserPersonalityDocument = {
    bigFive: { aspects: [], domains: [], facets: [] },
    conclusion: 'A methodical operator who records decisions before acting.',
    mbti: document.mbti,
  };

  const ledgerProfile = {
    capturedAt: new Date('2026-11-21T08:30:00.000Z'),
    document: ledgerDocument,
    observations: [ledgerObservation],
    version: 4,
  };

  const emptyDocument: UserPersonalityDocument = {
    ...document,
    bigFive: {
      ...document.bigFive,
      facets: document.bigFive.facets.map((facet) => ({ ...facet, evidence: [] })),
    },
  };

  it('injects a ledger-based profile whose facets carry no document evidence', async () => {
    const content = await inject({ personality: { enabled: true, profile: ledgerProfile } });

    expect(content).toContain('<user_personality ');
    expect(content).toContain('## Big Five');
    expect(content).toContain('## MBTI');
    expect(content).toContain('C4');
  });

  it('still injects a legacy profile that carries document evidence', async () => {
    const content = await inject({ personality: { enabled: true, profile } });

    expect(content).toContain('<user_personality ');
    expect(content).toContain('## MBTI');
  });

  it('injects nothing when neither document evidence nor ledger evidence exists', async () => {
    const noDocumentEvidence = {
      ...profile,
      document: emptyDocument,
    };

    expect(await inject({ personality: { enabled: true, profile: noDocumentEvidence } })).toBe('');

    const zeroLedger = {
      ...ledgerProfile,
      document: emptyDocument,
      observations: [{ ...ledgerObservation, hit: 0, n: 0, miss: 0, nA: 0, tier: 'none' as const }],
    };
    expect(await inject({ personality: { enabled: true, profile: zeroLedger } })).toBe('');
  });
});
