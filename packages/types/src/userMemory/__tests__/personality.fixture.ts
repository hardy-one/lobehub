import type {
  PersonalityBigFiveAspect,
  PersonalityBigFiveDomain,
  PersonalityBigFiveFacet,
  UserPersonalityDocument,
  UserPersonalityEvidence,
  UserPersonalityProfile,
} from '../personality';

const capturedAt = new Date('2026-01-15T08:00:00.000Z');

const evidence = (traitRef: string, quote: string, rationale: string): UserPersonalityEvidence => ({
  capturedAt,
  messageIds: ['msg_example_001'],
  quote,
  rationale,
  sourceIds: ['source_example_001'],
  traitRef,
  weight: 1,
});

const dimensions = (
  [
    ['EI', 'I'],
    ['SN', 'N'],
    ['TF', 'T'],
    ['JP', 'J'],
  ] as const
).map(([dimension, lean], index) => ({
  clarity: 'clear' as const,
  dimension,
  evidence: [
    evidence(
      `mbti.dimensions.${dimension}`,
      `[示例判断 ${index + 1}] 我习惯先列出几种可能的解释，再选出最稳妥的一种。`,
      `[示例推理 ${index + 1}] 用户说这句话，展示出与 ${dimension} 的 ${lean} 极一致的判断方式；实际提取需替换为可核实原话。`,
    ),
  ],
  lean,
}));

const bigFiveDomains = (['O', 'C', 'E', 'A', 'N'] as const).map((domain) => ({
  confidence: 0.7,
  domain: domain satisfies PersonalityBigFiveDomain,
  level: 'medium' as const,
  score: 55,
}));

const facetIds = [
  'O1',
  'O2',
  'O3',
  'O4',
  'O5',
  'O6',
  'C1',
  'C2',
  'C3',
  'C4',
  'C5',
  'C6',
  'E1',
  'E2',
  'E3',
  'E4',
  'E5',
  'E6',
  'A1',
  'A2',
  'A3',
  'A4',
  'A5',
  'A6',
  'N1',
  'N2',
  'N3',
  'N4',
  'N5',
  'N6',
] as const;

const bigFiveFacets = facetIds.map((facet, index) => ({
  confidence: 0.64,
  evidence: [
    evidence(
      `bigFive.facets.${facet}`,
      `[示例引文 ${index + 41}] 这个月我按清单完成了所有复盘，并调整了下周的优先级。`,
      `[示例推理 ${index + 41}] 记录并调整优先级的行为指向 ${facet} 的一个观测点；实际提取需替换为可核实原话。`,
    ),
  ],
  facet: facet satisfies PersonalityBigFiveFacet,
  score: 0.58,
}));

const aspectIds = [
  'O-Intellect',
  'O-OpennessToExperience',
  'C-Orderliness',
  'C-Productivity',
  'E-Assertiveness',
  'E-Enthusiasm',
  'A-Compassion',
  'A-Politeness',
  'N-Emotionality',
  'N-Withdrawal',
] as const;

const bigFiveAspects = aspectIds.map((aspect) => ({
  aspect: aspect satisfies PersonalityBigFiveAspect,
  confidence: 0.62,
  score: 0.57,
}));

/** Contract golden case: 4 dimensions, 5 domains, 30 facets, 10 aspects. */
export const personalityDocumentFixture: UserPersonalityDocument = {
  bigFive: {
    aspects: bigFiveAspects,
    domains: bigFiveDomains,
    facets: bigFiveFacets,
  },
  conclusion: '示例结论：这份文档只展示存储层形状，不代表对任何真实用户的判断。',
  mbti: {
    dimensions,
    type: 'INTJ',
  },
};

/** Profile row example: state is a column; model / promptVersion live in metadata. */
export const personalityProfileRowFixture: UserPersonalityProfile = {
  accessedAt: capturedAt,
  capturedAt,
  createdAt: capturedAt,
  document: personalityDocumentFixture,
  id: 'personality_profile_example',
  metadata: {
    model: 'example-model-2026-01',
    promptVersion: 'personality-extraction',
  },
  state: 'persistent',
  updatedAt: capturedAt,
  userId: null,
  version: 1,
};
