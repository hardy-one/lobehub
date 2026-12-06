import type {
  PersonalityBigFiveAspect,
  PersonalityBigFiveDomain,
  PersonalityBigFiveFacet,
  PersonalityCognitiveFunction,
  PersonalityStepIIFacet,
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

const intjStrengths = {
  Fe: 2,
  Fi: 4,
  Ne: 3,
  Ni: 5,
  Se: 3.5,
  Si: 1.5,
  Te: 4.5,
  Ti: 2.5,
} as const;

const cognitiveFunctions = (['Ni', 'Te', 'Fi', 'Se', 'Ne', 'Ti', 'Fe', 'Si'] as const).map(
  (functionName, index) => ({
    confidence: 0.72,
    evidence: [
      evidence(
        `mbti.cognitiveFunctions.${functionName}`,
        `[示例引文 ${index + 1}] 我习惯先列出几种可能的解释，再选出最稳妥的一种。`,
        `[示例推理 ${index + 1}] 这句展示了先发散再收敛的信息处理方式，作为 ${functionName} 的候选证据；实际提取需替换为可核实原话。`,
      ),
    ],
    function: functionName satisfies PersonalityCognitiveFunction,
    position: index + 1,
    strength: intjStrengths[functionName],
  }),
);

const stepIIFacets = (
  [
    'abstract-concrete',
    'accommodating-assertive',
    'act-imagine',
    'adhoc-systematic',
    'administrator-entrepreneur',
    'aggressive-peaceful',
    'change-excitement-seeking',
    'compassionate-logical',
    'compliant-dominant',
    'considerate-forceful',
    'controlling-informative',
    'enjoy-abstract',
    'enthusiastic-quiet',
    'exhausting-relaxed',
    'inclusive-logical',
    'judicial-intellectual',
    'leisurely-busy',
    'literary-technical',
    'orderly-unrestricted',
    'reflective-reactive',
  ] as const
).map((pole, index) => ({
  confidence: 0.65,
  evidence: [
    evidence(
      `mbti.stepIIFacets.${pole}`,
      `[示例引文 ${index + 21}] 我会先把方案的边界条件写清楚，再决定要不要推进。`,
      `[示例推理 ${index + 21}] 这句话先限定边界再行动，对应 ${pole} 的一侧；实际提取需替换为可核实原话。`,
    ),
  ],
  pole: pole satisfies PersonalityStepIIFacet,
  strength: 0.6,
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

/** Contract golden case: 8 functions, 20 Step II facets, 5 domains, 30 facets, 10 aspects. */
export const personalityDocumentFixture: UserPersonalityDocument = {
  bigFive: {
    aspects: bigFiveAspects,
    domains: bigFiveDomains,
    facets: bigFiveFacets,
  },
  conclusion: '示例结论：这份文档只展示存储层形状，不代表对任何真实用户的判断。',
  evidence: [
    evidence(
      'bigFive.facets.C3',
      '[示例引文 71] 我上周把任务拆成小步骤，并在周五逐项核对结果。',
      '[示例推理 71] 拆步骤并逐项核对是达成目标后的坚持行为，指向 C3 的一个观测点。',
    ),
  ],
  mbti: {
    cognitiveFunctions,
    stepIIFacets,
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
    promptVersion: 'personality-extraction-v2',
  },
  state: 'persistent',
  updatedAt: capturedAt,
  userId: null,
  version: 1,
};
