import { mkdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';

import { estimateTextTokens } from '@lobechat/token-estimator';
import {
  BIG_FIVE_DOMAIN_DESCRIPTIONS,
  dimensionsFromLegacyType,
  MBTI_TYPE_DESCRIPTIONS,
  type PersonalityBigFiveFacet,
  type PersonalityMbtiType,
  type UserPersonalityDocument,
} from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { contextReplayProcessorScope } from '../../engine/messages/contextReplay';
import { MessagesEngine } from '../../engine/messages/MessagesEngine';
import type { MessagesEngineParams } from '../../engine/messages/types';
import {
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
  mbti: {
    dimensions: [
      { clarity: 'clear', dimension: 'EI', evidence: [], lean: 'E' },
      { clarity: 'clear', dimension: 'SN', evidence: [], lean: 'S' },
      { clarity: 'clear', dimension: 'TF', evidence: [], lean: 'T' },
      { clarity: 'clear', dimension: 'JP', evidence: [], lean: 'J' },
    ],
    type: 'ESTJ' as PersonalityMbtiType,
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

/** X render samples are written when a delivery directory is provided. */
const evidenceDir = process.env.LOBE505_EVIDENCE_DIR;
const writeSample = (name: string, content: string) => {
  if (!evidenceDir) return;
  mkdirSync(evidenceDir, { recursive: true });
  writeFileSync(path.join(evidenceDir, name), content);
};

const mbtiBlock = (type: PersonalityMbtiType): string => {
  const document = createDocument({
    conclusion: 'A calm, methodical operator.',
    mbti: {
      type,
      dimensions: dimensionsFromLegacyType(type).map((judgement) => ({
        ...judgement,
        evidence: [],
      })),
    },
  });
  const content = renderPersonalityInjection({
    capturedAt: new Date('2026-11-21T08:30:00.000Z'),
    document,
    version: 3,
  })!.content;

  return content.slice(content.indexOf('## MBTI'), content.indexOf('## Big Five')).trim();
};

describe('X rendering samples', () => {
  it('renders a complete type with eight functions and its 16-type description', () => {
    const block = mbtiBlock('ISTJ');

    expect(block).toContain(MBTI_TYPE_DESCRIPTIONS.ISTJ.en);
    expect(block.match(/^\s+\d\. /gm)).toHaveLength(8);
    expect(block).not.toMatch(/strength \d/);
    writeSample('X1-complete-ISTJ.txt', block);
  });

  it('renders a partial X type only up to the determined function, with a pending branch', () => {
    const block = mbtiBlock('ISXJ');

    expect(block).not.toContain(MBTI_TYPE_DESCRIPTIONS.ISTJ.en);
    expect(block).toContain('- TF: Undetermined');
    expect(block).toContain('  1. Si —');
    expect(block).toContain('  2. Undetermined: Te or Fe');
    expect(block).not.toContain('  3. ');
    expect(block).not.toMatch(/strength \d/);
    writeSample('X2-partial-ISXJ.txt', block);
  });

  it('renders an all-X type without a function stack or letters explained', () => {
    const block = mbtiBlock('XXXX');

    expect(block).toContain('- EI: Undetermined');
    expect(block).toContain('- SN: Undetermined');
    expect(block).toContain('- TF: Undetermined');
    expect(block).toContain('- JP: Undetermined');
    expect(block).toContain('no dimension determined');
    expect(block).not.toContain('- Function stack:');
    expect(block).not.toMatch(/strength \d/);
    writeSample('X3-all-XXXX.txt', block);
  });
});

describe('dimension clarity rendering', () => {
  const renderJudgement = (clarity: 'clear' | 'weak' | 'undetermined', lean = 'I'): string => {
    const document = createDocument({
      mbti: {
        type: 'ISTJ' as PersonalityMbtiType,
        dimensions: [
          { clarity, dimension: 'EI', evidence: [], lean },
          { clarity, dimension: 'SN', evidence: [], lean: 'S' },
          { clarity, dimension: 'TF', evidence: [], lean: 'T' },
          { clarity, dimension: 'JP', evidence: [], lean: 'J' },
        ],
      },
    });
    const content = renderPersonalityInjection(createProfile({ document }))!.content;
    return content.split('\n').find((line) => line.startsWith('- EI:'))!;
  };

  it('renders clear dimensions with no modifier', () => {
    expect(renderJudgement('clear')).toBe('- EI: I — Introversion');
  });

  it('marks weakly evidenced dimensions', () => {
    expect(renderJudgement('weak')).toBe('- EI: I — Introversion (weak evidence)');
    expect(renderJudgement('weak', 'E')).toBe('- EI: E — Extraversion (weak evidence)');
  });

  it('renders undetermined dimensions without claiming a pole', () => {
    expect(renderJudgement('undetermined', 'undetermined')).toBe('- EI: Undetermined');
    expect(renderJudgement('undetermined')).toBe('- EI: Undetermined');
  });
  it('keeps X type behaviour: full / determined-only / hidden', () => {
    expect(mbtiBlock('ISTJ')).toContain('- Function stack:');
    const partial = mbtiBlock('ISXJ');
    expect(partial).toContain('  1. Si —');
    expect(partial).not.toContain('  3. ');
    expect(mbtiBlock('XXXX')).not.toContain('- Function stack:');
  });
});

describe('personality profile rendering', () => {
  it('renders the v3 template: source, MBTI, five domains, thirty facets and the conclusion', () => {
    const rendered = renderPersonalityInjection(createProfile());

    expect(rendered).not.toBeNull();
    const { content, sections } = rendered!;
    // The block is a wrapper: one opening tag in the source section, one close at the very end.
    expect(content.match(/<user_personality /g)).toHaveLength(1);
    expect(content.trimEnd().endsWith('</user_personality>')).toBe(true);

    expect(content).toContain(
      '<user_personality source="人格档案 (personality profile)" capturedAt="2026-11-21T08:30:00.000Z" version="7">',
    );
    expect(content).toContain('This is a historical personality snapshot');

    // MBTI: the type, its English description, then the four dimension judgements.
    expect(content).toContain('- Type: ESTJ');
    expect(content).toContain(MBTI_TYPE_DESCRIPTIONS.ESTJ.en);
    expect(content).toContain('- EI: E — Extraversion');
    expect(content).toContain('- SN: S — Sensing');
    expect(content).toContain('- TF: T — Thinking');
    expect(content).toContain('- JP: J — Judging');
    expect(content).toContain('- Function stack:');
    expect(content).not.toMatch(/strength \d/);

    // Big Five: score / 100 — band — description, one line per domain.
    expect(content).toContain(
      `- Openness (O): 67/100 — high — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.O.high.en}`,
    );
    expect(content).toContain(
      `- Conscientiousness (C): 83/100 — high — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.C.high.en}`,
    );
    expect(content).toContain(
      `- Extraversion (E): 47/100 — medium — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.E.medium.en}`,
    );
    expect(content).toContain(
      `- Agreeableness (A): 76/100 — high — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.A.high.en}`,
    );
    expect(content).toContain(
      `- Neuroticism (N): 70/100 — high — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.N.high.en}`,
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
  });

  it('renders no evidence at all: no tag, no section, no quote, no rationale', () => {
    const content = renderPersonalityInjection(createProfile())!.content;

    expect(content).not.toContain('<evidence');
    expect(content).not.toContain('## Evidence');
    expect(content).not.toContain(QUOTE_MARKER);
    expect(content).not.toContain('The quote shows a behaviour');
    expect(content).not.toContain('bigFive.facets.');
  });

  /**
   * The block is not budgeted at render time: its length is bounded where the content is generated,
   * so the renderer must always emit everything. This fixed upper bound keeps that promise honest —
   * adding a section, a longer description or a loose conclusion cap pushes CI red.
   */
  it('renders the real-shaped ESTJ archive under a fixed upper bound', () => {
    const rendered = renderPersonalityInjection(createProfile())!;
    const totalTokens = estimateTextTokens(rendered.content);

    expect(totalTokens).toBeGreaterThanOrEqual(700);
    expect(totalTokens).toBeLessThan(1100);
  });

  it('returns null when none of the thirty facets carries evidence', () => {
    const profile = createProfile({ document: withoutFacetEvidence(createDocument()) });

    expect(renderPersonalityInjection(profile)).toBeNull();
  });

  it('keeps dimension evidence alone from opening the gate', () => {
    const base = createDocument();
    const document = withoutFacetEvidence({
      ...base,
      mbti: {
        ...base.mbti,
        dimensions: base.mbti.dimensions.map((item) => ({
          ...item,
          evidence: [evidenceFor(`mbti.dimensions.${item.dimension}`)],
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
      `- Openness (O): 95/100 — low — ${BIG_FIVE_DOMAIN_DESCRIPTIONS.O.low.en}`,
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
        userMemory: { enabled: true, personality: { enabled: true, profile } },
      }),
    ).process();
    const injection = result.messages.find((message) =>
      messageText(message.content).includes('<user_personality'),
    );
    const content = messageText(injection?.content);

    expect(content).toContain('<user_personality');
    expect(content).toContain('Openness (O): 67/100');
    expect(content).not.toMatch(/\d+\/100 — (high|low|medium)/);
    expect(content).not.toContain(BIG_FIVE_DOMAIN_DESCRIPTIONS.O.high.en);
  });

  it('does not inject when the independent flag is off, even if a profile is present', async () => {
    const result = await new MessagesEngine(
      createParams({
        userMemory: { enabled: true, personality: { enabled: false, profile: createProfile() } },
      }),
    ).process();

    expect(JSON.stringify(result.messages)).not.toContain('<user_personality');
  });

  it('does not inject an empty profile', async () => {
    const result = await new MessagesEngine(
      createParams({
        userMemory: {
          enabled: true,
          personality: {
            enabled: true,
            profile: createProfile({ document: withoutFacetEvidence(createDocument()) }),
          },
        },
      }),
    ).process();

    expect(JSON.stringify(result.messages)).not.toContain('<user_personality');
  });

  it('renders the profile inside the user-memory block, after the persona and before identities', async () => {
    const result = await new MessagesEngine(
      createParams({
        userMemory: {
          enabled: true,
          memories: {
            contexts: [{ description: 'Works on a compiler', id: 'ctx-1', title: 'work' }],
            experiences: [],
            identities: [{ description: 'Compiler engineer', id: 'id-1', type: 'professional' }],
            persona: { narrative: 'A compiler engineer.', tagline: 'Compiler engineer' },
            preferences: [],
          },
          personality: { enabled: true, profile: createProfile() },
        },
      }),
    ).process();

    const injections = result.messages.filter((message) =>
      messageText(message.content).includes('<user_memory>'),
    );
    const content = messageText(injections[0].content);

    // One block, and the profile travels inside it instead of as a segment of its own.
    expect(injections).toHaveLength(1);
    expect(content.match(/<user_memory>/g)).toHaveLength(1);
    expect(content.match(/<user_personality /g)).toHaveLength(1);
    expect(content.indexOf('<persona')).toBeLessThan(content.indexOf('<user_personality'));
    expect(content.indexOf('<user_personality')).toBeLessThan(content.indexOf('<identities'));
    expect(content.trimEnd().endsWith('</user_memory>')).toBe(true);
  });

  it('injects instruction and profile when the user has a profile but no memory rows', async () => {
    const result = await new MessagesEngine(
      createParams({
        userMemory: { enabled: true, personality: { enabled: true, profile: createProfile() } },
      }),
    ).process();

    const content = messageText(
      result.messages.find((message) => messageText(message.content).includes('<user_memory>'))
        ?.content,
    );

    expect(content).toContain('<instruction>');
    expect(content).toContain('<user_personality');
    expect(content).not.toContain('<identities');
  });

  it('no longer exists as a standalone replay provider', () => {
    // The profile is a section of the memory block, so replay only ever renders one segment for it.
    expect(contextReplayProcessorScope('PersonalityInjector')).toBeUndefined();
    expect(contextReplayProcessorScope('UserMemoryInjector')).toBe('session');
  });
});
