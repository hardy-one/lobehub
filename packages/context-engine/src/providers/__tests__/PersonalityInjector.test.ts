import {
  BIG_FIVE_DOMAIN_DESCRIPTIONS,
  MBTI_TYPE_DESCRIPTIONS,
  type PersonalityBigFiveFacet,
  type UserPersonalityDocument,
} from '@lobechat/types';
import { describe, expect, it, vi } from 'vitest';

import { contextReplayProcessorScope } from '../../engine/messages/contextReplay';
import { MessagesEngine } from '../../engine/messages/MessagesEngine';
import type { MessagesEngineParams } from '../../engine/messages/types';
import {
  PERSONALITY_INJECTION_MAX_TOKENS,
  PersonalityInjectionBudgetError,
  PersonalityInjector,
  renderPersonalityInjection,
  type UserPersonalityInjectionSnapshot,
} from '../PersonalityInjector';

/** Marker shared by every stored quote, so a render that leaks evidence is easy to catch. */
const QUOTE_MARKER = 'verbatim-quote-marker';

const evidenceFor = (traitRef: string) => ({
  capturedAt: new Date('2026-11-20T10:00:00.000Z'),
  messageIds: ['msg-1'],
  quote: `${QUOTE_MARKER} for ${traitRef}`,
  rationale: `The quote shows a behaviour that maps to ${traitRef}.`,
  sourceIds: ['source-1'],
  traitRef,
  weight: 0.9,
});

/**
 * A real-shaped archive: ESTJ with O67 / C83 / E47 / A76 / N70 and thirty facet scores, taken from a
 * profile the extractor produced before the v3 contract landed. Scores are measurements, so they are
 * what the renderer is expected to survive.
 */
const FACET_SCORES: Record<PersonalityBigFiveFacet, number> = {
  O1: 72,
  O2: 70,
  O3: 60,
  O4: 67,
  O5: 58,
  O6: 75,
  C1: 92,
  C2: 85,
  C3: 82,
  C4: 83,
  C5: 74,
  C6: 80,
  E1: 48,
  E2: 38,
  E3: 55,
  E4: 44,
  E5: 47,
  E6: 50,
  A1: 78,
  A2: 76,
  A3: 80,
  A4: 82,
  A5: 70,
  A6: 68,
  N1: 69,
  N2: 77,
  N3: 68,
  N4: 65,
  N5: 66,
  N6: 72,
};

const createDocument = (
  overrides: Partial<UserPersonalityDocument> = {},
): UserPersonalityDocument => ({
  bigFive: {
    domains: [
      { confidence: 0.56, domain: 'O', level: 'high', score: 67 },
      { confidence: 0.78, domain: 'C', level: 'high', score: 83 },
      { confidence: 0.42, domain: 'E', level: 'medium', score: 47 },
      { confidence: 0.68, domain: 'A', level: 'high', score: 76 },
      { confidence: 0.67, domain: 'N', level: 'high', score: 70 },
    ],
    facets: (Object.keys(FACET_SCORES) as PersonalityBigFiveFacet[]).map((facet) => ({
      confidence: 0.7,
      evidence: [evidenceFor(`bigFive.facets.${facet}`)],
      facet,
      score: FACET_SCORES[facet],
    })),
  },
  conclusion:
    'User 的资料显示，较突出的模式是条理性、计划性与按优先级推进任务，同时表现出对新想法的兴趣、对他人感受的体察，以及较明显的压力反应。认知功能分数中，Te 最高（4.2），Fi 次之（4.1），Si 与 Ti 均为 3.8；这些分数来自有限的工作对话，应视为初步倾向，不能单独确定稳定的人格类型。',
  // Deliberately out of stack order: the renderer owns the position sort.
  mbti: {
    cognitiveFunctions: [
      { confidence: 0.48, evidence: [], function: 'Ni', position: 7, strength: 2.8 },
      { confidence: 0.74, evidence: [], function: 'Ti', position: 5, strength: 3.8 },
      { confidence: 0.82, evidence: [], function: 'Te', position: 1, strength: 4.2 },
      { confidence: 0.68, evidence: [], function: 'Fe', position: 8, strength: 3.5 },
      { confidence: 0.7, evidence: [], function: 'Si', position: 2, strength: 3.8 },
      { confidence: 0.8, evidence: [], function: 'Fi', position: 4, strength: 4.1 },
      { confidence: 0.38, evidence: [], function: 'Se', position: 6, strength: 2.2 },
      { confidence: 0.69, evidence: [], function: 'Ne', position: 3, strength: 3.6 },
    ],
    type: 'ESTJ',
  },
  ...overrides,
});

/** The v3 gate reads the facet evidence only; a profile without it is not an observation. */
const withoutFacetEvidence = (document: UserPersonalityDocument): UserPersonalityDocument => ({
  ...document,
  bigFive: {
    ...document.bigFive,
    facets: document.bigFive.facets.map((facet) => ({ ...facet, evidence: [] })),
  },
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

const facetLines = (content: string): string[] =>
  content.split('\n').filter((line) => /^ {2}\S.*: \d+$/.test(line));

describe('PersonalityInjector', () => {
  it('renders the v3 template: source, MBTI, five domains, thirty facets and the conclusion', () => {
    const rendered = renderPersonalityInjection(createProfile());

    expect(rendered).not.toBeNull();
    const { content, sections, totalTokens } = rendered!;
    // The block is a wrapper: one opening tag in the source section, one close at the very end.
    expect(content.match(/<user_personality /g)).toHaveLength(1);
    expect(content.trimEnd().endsWith('</user_personality>')).toBe(true);

    expect(content).toContain(
      '<user_personality source="人格档案 (personality profile)" capturedAt="2026-11-21T08:30:00.000Z" version="7">',
    );
    expect(content).toContain('This is a historical personality snapshot');

    // MBTI: the type, its English description, then the eight functions by position.
    expect(content).toContain('- Type: ESTJ');
    expect(content).toContain(MBTI_TYPE_DESCRIPTIONS.ESTJ);
    expect(content).toContain('  1. Te (strength 4.2)');
    expect(content).toContain('  8. Fe (strength 3.5)');
    for (const position of [1, 2, 3, 4, 5, 6, 7]) {
      expect(content.indexOf(`  ${position}. `)).toBeLessThan(
        content.indexOf(`  ${position + 1}. `),
      );
    }

    // Big Five: score / 100 — band — description, one line per domain.
    expect(content).toContain(
      `- Openness (O): 67/100 — high — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.O.high}`,
    );
    expect(content).toContain(
      `- Conscientiousness (C): 83/100 — high — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.C.high}`,
    );
    expect(content).toContain(
      `- Extraversion (E): 47/100 — medium — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.E.medium}`,
    );
    expect(content).toContain(
      `- Agreeableness (A): 76/100 — high — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.A.high}`,
    );
    expect(content).toContain(
      `- Neuroticism (N): 70/100 — high — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.N.high}`,
    );

    // Thirty facets, named and grouped O / C / E / A / N.
    expect(facetLines(content)).toHaveLength(30);
    expect(content).toContain('  Self-efficacy: 92');
    expect(content).toContain('  Vulnerability: 72');
    const groups = [
      'O (Openness)',
      'C (Conscientiousness)',
      'E (Extraversion)',
      'A (Agreeableness)',
      'N (Neuroticism)',
    ];
    for (const [index, group] of groups.entries()) {
      expect(content).toContain(group);
      if (index > 0) {
        expect(content.indexOf(groups[index - 1])).toBeLessThan(content.indexOf(group));
      }
    }

    expect(content).toContain(createDocument().conclusion);

    expect(sections.map((section) => section.name)).toEqual([
      'source',
      'mbti',
      'bigFive',
      'facets',
      'conclusion',
    ]);
    expect(totalTokens).toBeGreaterThan(0);
  });

  it('renders no evidence at all: no tag, no section, no quote, no rationale', () => {
    const content = renderPersonalityInjection(createProfile())!.content;

    expect(content).not.toContain('<evidence');
    expect(content).not.toContain('## Evidence');
    expect(content).not.toContain(QUOTE_MARKER);
    expect(content).not.toContain('The quote shows a behaviour');
    expect(content).not.toContain('bigFive.facets.');
  });

  it('renders the real-shaped ESTJ archive inside the 1200-token budget', () => {
    const rendered = renderPersonalityInjection(createProfile())!;

    expect(PERSONALITY_INJECTION_MAX_TOKENS).toBe(1200);
    expect(rendered.totalTokens).toBeGreaterThanOrEqual(900);
    expect(rendered.totalTokens).toBeLessThanOrEqual(PERSONALITY_INJECTION_MAX_TOKENS);
  });

  it('returns null when none of the thirty facets carries evidence', () => {
    const profile = createProfile({ document: withoutFacetEvidence(createDocument()) });

    expect(renderPersonalityInjection(profile)).toBeNull();
  });

  it('keeps function evidence alone from opening the gate', () => {
    const base = createDocument();
    const document = withoutFacetEvidence({
      ...base,
      mbti: {
        ...base.mbti,
        cognitiveFunctions: base.mbti.cognitiveFunctions.map((item) => ({
          ...item,
          evidence: [evidenceFor(`mbti.cognitiveFunctions.${item.function}`)],
        })),
      },
    });

    expect(renderPersonalityInjection(createProfile({ document }))).toBeNull();
  });

  it('renders the persisted level verbatim instead of deriving a band from the score', () => {
    const profile = createProfile({
      document: createDocument({
        bigFive: {
          domains: [{ confidence: 0.9, domain: 'O', level: 'low', score: 95 }],
          facets: createDocument().bigFive.facets,
        },
      }),
    });

    const content = renderPersonalityInjection(profile)!.content;

    expect(content).toContain(
      `- Openness (O): 95/100 — low — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.O.low}`,
    );
    expect(content).not.toContain('95/100 — high');
  });

  it('renders a legacy profile without level and does not backfill a band or a description', async () => {
    const legacyDomains = createDocument().bigFive.domains.map(({ domain, score, confidence }) => ({
      confidence,
      domain,
      score,
    })) as unknown as UserPersonalityDocument['bigFive']['domains'];
    const profile = createProfile({
      document: createDocument({
        bigFive: { domains: legacyDomains, facets: createDocument().bigFive.facets },
      }),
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
    expect(content).toContain('Openness (O): 67/100');
    expect(content).not.toMatch(/\d+\/100 — (high|low|medium)/);
    expect(content).not.toContain(BIG_FIVE_DOMAIN_DESCRIPTIONS.O.high);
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
      expect(message).toContain('facets=');
      expect(message).toContain('conclusion=');
      expect(message).toContain('largest=conclusion');
      expect(message).toContain('version=7');
      expect(message).toContain('capturedAt=2026-11-21T08:30:00.000Z');
      expect(message).toContain('userId=user-1');
      expect(message).toContain('skipped, not trimmed');
    } finally {
      warn.mockRestore();
    }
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

      expect(budgetError.message).toContain('exceeds the 1200-token budget');
      expect(budgetError.message).toContain('source=');
      expect(budgetError.message).toContain('mbti=');
      expect(budgetError.message).toContain('bigFive=');
      expect(budgetError.message).toContain('facets=');
      expect(budgetError.message).toContain('conclusion=');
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
            profile: createProfile({ document: withoutFacetEvidence(createDocument()) }),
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
