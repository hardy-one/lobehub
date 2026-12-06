import { createHash } from 'node:crypto';

import type { UserPersonalityDocument } from '@lobechat/types';
import { describe, expect, it, vi } from 'vitest';

import { contextReplayProcessorScope } from '../../engine/messages/contextReplay';
import { MessagesEngine } from '../../engine/messages/MessagesEngine';
import type { MessagesEngineParams } from '../../engine/messages/types';
import {
  PersonalityInjectionBudgetError,
  PersonalityInjector,
  renderPersonalityInjection,
  type UserPersonalityInjectionSnapshot,
} from '../PersonalityInjector';

const evidence = (quote: string, weight: number, traitRef: string) => ({
  capturedAt: new Date('2026-11-20T10:00:00.000Z'),
  messageIds: [`msg-${quote}`],
  quote,
  rationale: `User says ${quote}`,
  sourceIds: [`source-${quote}`],
  traitRef,
  weight,
});

const createDocument = (
  overrides: Partial<UserPersonalityDocument> = {},
): UserPersonalityDocument => ({
  bigFive: {
    domains: [
      { confidence: 0.9, domain: 'O', level: 'high', score: 78 },
      { confidence: 0.8, domain: 'C', level: 'high', score: 64 },
      { confidence: 0.7, domain: 'E', level: 'low', score: 35 },
      { confidence: 0.8, domain: 'A', level: 'medium', score: 52 },
      { confidence: 0.9, domain: 'N', level: 'low', score: 22 },
    ],
    facets: [],
  },
  conclusion:
    'The user consistently prefers planning before acting and keeps a small, deliberate social circle. Their strongest pattern is long-horizon systems thinking, with low need for external validation.',
  evidence: [
    evidence('low-weight quote', 0.1, 'bigFive.facets.N1'),
    evidence('medium quote', 0.5, 'bigFive.facets.C2'),
    evidence('highest quote', 0.95, 'mbti.cognitiveFunctions.Ni'),
    evidence('third quote', 0.7, 'mbti.cognitiveFunctions.Te'),
    evidence('second quote', 0.9, 'mbti.type'),
    evidence('fourth quote', 0.3, 'bigFive.domains.O'),
  ],
  mbti: {
    cognitiveFunctions: [
      { confidence: 0.8, evidence: [], function: 'Se', position: 8, strength: 1 },
      { confidence: 0.8, evidence: [], function: 'Ni', position: 1, strength: 5 },
      { confidence: 0.8, evidence: [], function: 'Te', position: 2, strength: 4 },
      { confidence: 0.8, evidence: [], function: 'Fi', position: 3, strength: 3 },
      { confidence: 0.8, evidence: [], function: 'Ne', position: 4, strength: 3 },
      { confidence: 0.8, evidence: [], function: 'Ti', position: 5, strength: 2 },
      { confidence: 0.8, evidence: [], function: 'Fe', position: 6, strength: 2 },
      { confidence: 0.8, evidence: [], function: 'Si', position: 7, strength: 1 },
    ],
    stepIIFacets: [],
    type: 'INTJ',
  },
  ...overrides,
});

const createProfile = (
  overrides: Partial<UserPersonalityInjectionSnapshot> = {},
): UserPersonalityInjectionSnapshot => ({
  capturedAt: new Date('2026-11-21T08:30:00.000Z'),
  document: createDocument(),
  version: 7,
  ...overrides,
});

const createParams = (overrides: Partial<MessagesEngineParams> = {}): MessagesEngineParams => ({
  enableSystemDate: false,
  messages: [
    {
      content: 'Hello',
      createdAt: 1,
      id: 'msg-1',
      role: 'user',
      updatedAt: 1,
    },
  ] as MessagesEngineParams['messages'],
  model: 'gpt-4',
  provider: 'openai',
  ...overrides,
});

const messageText = (content: unknown): string => {
  if (typeof content === 'string') return content;
  if (Array.isArray(content)) {
    return content
      .filter((part): part is { text: string; type: 'text' } => part?.type === 'text')
      .map((part) => part.text)
      .join('\n');
  }

  return '';
};

describe('PersonalityInjector', () => {
  it('renders the fixed template and never emits more than five evidence items', () => {
    const rendered = renderPersonalityInjection(createProfile());

    expect(rendered).not.toBeNull();
    const { content, sections, totalTokens } = rendered!;

    expect(content).toContain(
      '<user_personality source="人格档案 (personality profile)" capturedAt="2026-11-21T08:30:00.000Z" version="7">',
    );
    expect(content).toContain('- Type: INTJ');
    expect(content.indexOf('  1. Ni')).toBeLessThan(content.indexOf('  2. Te'));
    expect(content.indexOf('  2. Te')).toBeLessThan(content.indexOf('  3. Fi'));
    expect(content.indexOf('  3. Fi')).toBeLessThan(content.indexOf('  4. Ne'));
    expect(content.indexOf('  4. Ne')).toBeLessThan(content.indexOf('  5. Ti'));
    expect(content.indexOf('  5. Ti')).toBeLessThan(content.indexOf('  6. Fe'));
    expect(content.indexOf('  6. Fe')).toBeLessThan(content.indexOf('  7. Si'));
    expect(content.indexOf('  7. Si')).toBeLessThan(content.indexOf('  8. Se'));
    expect(content).toContain('Openness (O): 78/100 — high');
    expect(content).toContain('Extraversion (E): 35/100 — low');
    expect(content).toContain('Agreeableness (A): 52/100 — medium');
    expect(content).toContain(createDocument().conclusion);

    const evidenceLines = content.split('\n').filter((line) => line.startsWith('<evidence'));
    expect(evidenceLines).toHaveLength(5);
    expect(evidenceLines[0]).toContain('highest quote');
    expect(evidenceLines[1]).toContain('second quote');
    expect(evidenceLines[2]).toContain('third quote');
    expect(evidenceLines[3]).toContain('medium quote');
    expect(evidenceLines[4]).toContain('fourth quote');
    expect(content).not.toContain('low-weight quote');

    expect(sections.map((section) => section.name)).toEqual([
      'source',
      'mbti',
      'bigFive',
      'conclusion',
      'evidence',
    ]);
    expect(totalTokens).toBeLessThanOrEqual(800);
    expect(totalTokens).toBeGreaterThan(0);
  });

  it('returns null when the profile has no evidence', () => {
    const profile = createProfile({ document: createDocument({ evidence: [] }) });

    expect(renderPersonalityInjection(profile)).toBeNull();
  });

  it('renders the persisted level verbatim instead of deriving a band from the score', () => {
    const profile = createProfile({
      document: createDocument({
        bigFive: {
          domains: [{ confidence: 0.9, domain: 'O', level: 'low', score: 95 }],
          facets: [],
        },
      }),
    });

    const content = renderPersonalityInjection(profile)!.content;

    expect(content).toContain('Openness (O): 95/100 — low');
    expect(content).not.toContain('95/100 — high');
  });

  it('renders a legacy profile without level and does not backfill a band', async () => {
    const legacyDomains = createDocument().bigFive.domains.map(({ domain, score, confidence }) => ({
      confidence,
      domain,
      score,
    })) as unknown as UserPersonalityDocument['bigFive']['domains'];
    const profile = createProfile({
      document: createDocument({ bigFive: { domains: legacyDomains, facets: [] } }),
    });

    const result = await new MessagesEngine(
      createParams({
        userMemory: { personality: { enabled: true, profile } },
      }),
    ).process();
    const injection = result.messages.find((message) =>
      messageText(message.content).includes('<user_personality'),
    );
    const content = messageText(injection?.content);

    expect(content).toContain('<user_personality');
    expect(content).toContain('Openness (O): 78/100');
    expect(content).not.toMatch(/\d+\/100 — (high|low|medium)/);
  });

  it('skips an over-budget profile without failing the request and logs a warn line', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const profile = createProfile({
      document: createDocument({ conclusion: 'oversized-conclusion '.repeat(500) }),
      userId: 'user-1',
    });

    try {
      const result = await new MessagesEngine(
        createParams({
          userMemory: {
            enabled: true,
            memories: {
              contexts: [{ description: 'Works on a compiler', id: 'ctx-1', title: 'work' }],
              experiences: [],
              preferences: [],
            },
            personality: { enabled: true, profile },
          },
        }),
      ).process();
      const serialized = JSON.stringify(result.messages);

      expect(serialized).not.toContain('<user_personality');
      expect(serialized).not.toContain('oversized-conclusion');
      // Other injectors keep running: skipping personality does not skip the memory block.
      expect(serialized).toContain('<user_memory>');

      expect(warn).toHaveBeenCalledTimes(1);
      const [message] = warn.mock.calls[0];

      expect(message).toContain('total=');
      expect(message).toContain('source=');
      expect(message).toContain('mbti=');
      expect(message).toContain('bigFive=');
      expect(message).toContain('conclusion=');
      expect(message).toContain('evidence=');
      expect(message).toContain('largest=conclusion');
      expect(message).toContain('version=7');
      expect(message).toContain('capturedAt=2026-11-21T08:30:00.000Z');
      expect(message).toContain('userId=user-1');
      expect(message).toContain('skipped, not trimmed');
    } finally {
      warn.mockRestore();
    }
  });

  it('keeps the within-budget payload byte-identical to the pre-fix renderer', () => {
    const legacyBandProfile = createProfile({
      document: createDocument({
        bigFive: {
          domains: [
            { confidence: 0.9, domain: 'O', level: 'high', score: 78 },
            { confidence: 0.8, domain: 'C', level: 'high', score: 64 },
            { confidence: 0.7, domain: 'E', level: 'low', score: 35 },
            { confidence: 0.8, domain: 'A', level: 'high', score: 52 },
            { confidence: 0.9, domain: 'N', level: 'low', score: 22 },
          ],
          facets: [],
        },
      }),
    });

    const content = renderPersonalityInjection(legacyBandProfile)!.content;

    expect(createHash('sha256').update(content).digest('hex')).toBe(
      '2c27a65452b7300499a0ca5b238c2cea905ae0e1bf8bedb881cc12462878f58e',
    );
  });

  it('deduplicates repeated quotes and renders them in a stable order', () => {
    const profile = createProfile({
      document: createDocument({
        evidence: [
          evidence('shared quote one', 1, 'bigFive.facets.A4'),
          evidence('shared quote one', 1, 'bigFive.facets.A1'),
          evidence('shared quote two', 1, 'bigFive.facets.A5'),
          evidence('shared quote two', 1, 'bigFive.facets.A2'),
          evidence('unique quote three', 1, 'bigFive.facets.A3'),
          evidence('unique quote four', 0.5, 'bigFive.facets.C1'),
        ],
      }),
    });

    const rendered = renderPersonalityInjection(profile);
    const content = rendered!.content;
    const evidenceLines = content.split('\n').filter((line) => line.startsWith('<evidence'));
    const quotes = evidenceLines.map((line) =>
      line.replaceAll(/^<evidence[^>]*>|<\/evidence>$/g, ''),
    );

    expect(evidenceLines).toHaveLength(4);
    expect(new Set(quotes).size).toBe(quotes.length);
    expect(quotes).toEqual([
      'shared quote one',
      'shared quote two',
      'unique quote three',
      'unique quote four',
    ]);
    expect(evidenceLines[0]).toContain('traitRef="bigFive.facets.A1"');
    expect(content).not.toContain('bigFive.facets.A4');
  });

  it('throws with per-section counts and the largest section instead of trimming', () => {
    const profile = createProfile({
      document: createDocument({ conclusion: 'oversized-conclusion '.repeat(500) }),
    });

    expect(() => renderPersonalityInjection(profile)).toThrow(PersonalityInjectionBudgetError);

    try {
      renderPersonalityInjection(profile);
    } catch (error) {
      const budgetError = error as PersonalityInjectionBudgetError;

      expect(budgetError.message).toContain('exceeds the 800-token budget');
      expect(budgetError.message).toContain('source=');
      expect(budgetError.message).toContain('mbti=');
      expect(budgetError.message).toContain('bigFive=');
      expect(budgetError.message).toContain('conclusion=');
      expect(budgetError.message).toContain('evidence=');
      expect(budgetError.details.largestSection.name).toBe('conclusion');
      expect(budgetError.message).toContain('Largest section: conclusion');
      expect(budgetError.message).toContain('not trimmed');
    }
  });

  it('does not inject when the independent flag is off, even if a profile is present', async () => {
    const result = await new MessagesEngine(
      createParams({
        userMemory: { personality: { enabled: false, profile: createProfile() } },
      }),
    ).process();

    expect(JSON.stringify(result.messages)).not.toContain('<user_personality');
  });

  it('does not inject an empty profile', async () => {
    const result = await new MessagesEngine(
      createParams({
        userMemory: {
          personality: {
            enabled: true,
            profile: createProfile({ document: createDocument({ evidence: [] }) }),
          },
        },
      }),
    ).process();

    expect(JSON.stringify(result.messages)).not.toContain('<user_personality');
  });

  it('appends the personality snapshot after the user-memory block', async () => {
    const result = await new MessagesEngine(
      createParams({
        userMemory: {
          enabled: true,
          memories: {
            contexts: [{ description: 'Works on a compiler', id: 'ctx-1', title: 'work' }],
            experiences: [],
            preferences: [],
          },
          personality: { enabled: true, profile: createProfile() },
        },
      }),
    ).process();

    const injection = result.messages.find((message) =>
      messageText(message.content).includes('<user_personality'),
    );
    const content = messageText(injection?.content);

    expect(content).toContain('<user_memory>');
    expect(content.indexOf('<user_memory>')).toBeLessThan(content.indexOf('<user_personality'));
  });

  it('is classified as a session provider for context replay', () => {
    const injector = new PersonalityInjector({});

    expect(injector.name).toBe('PersonalityInjector');
    expect(contextReplayProcessorScope(injector.name)).toBe('session');
  });
});
