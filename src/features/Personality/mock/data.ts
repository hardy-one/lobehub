import type {
  PersonalityBigFiveAspect,
  PersonalityBigFiveDomain,
  PersonalityBigFiveFacet,
  PersonalityCognitiveFunction,
  PersonalityMbtiType,
  PersonalityStepIIFacet,
  UserPersonalityDocument,
  UserPersonalityEvidence,
} from '@lobechat/types';

import type { PersonalityHistoryDetail, PersonalityProfileView } from '../contract';

/**
 * Demo data for the personality page. Every number and quote below is fabricated
 * for the UI task; the shapes follow `packages/types/src/userMemory/personality.ts`
 * and the `personality.*` wire contract. Replace the whole module with the TRPC
 * client when LOBE-430 lands.
 */

const capturedAt = new Date('2026-12-04T09:20:00.000Z');

const QUOTES = [
  'I usually sketch three or four possible futures before I commit to one, then pick the path with the fewest hidden dependencies.',
  'When a plan is vague I rewrite it as a sequence of checkpoints with an owner and a deadline.',
  'If a tool keeps lying to me I stop trusting the dashboard and check the raw logs myself.',
  'I care more about whether the thing survives contact with reality than whether it sounds elegant.',
  'I would rather ship a small working version on Friday than a perfect design that never leaves the doc.',
  'I keep a private list of the things I actually value, and I notice when a decision quietly violates it.',
  'A new environment is interesting for about ten minutes; after that I want the checklist that makes it repeatable.',
  'I get restless when a conversation circles the same point three times without producing a decision.',
  'I can hold an abstract model in my head for hours, but I need a concrete artifact before I believe it.',
  'I rehearse the awkward conversation in advance so I do not have to improvise the hard part.',
  'When someone proposes a process I ask what would have to be true for it to fail.',
  'I do not mind being wrong quickly if the correction arrives before I have built on top of it.',
  'I read the documentation before I touch the config, because guessing costs more than reading.',
  'I keep my calendar deliberately under-filled so there is room for the thing that actually matters.',
];

const evidence = (
  traitRef: string,
  quoteIndex: number,
  rationale: string,
  weight = 0.8,
  at: Date = capturedAt,
): UserPersonalityEvidence => ({
  capturedAt: at,
  messageIds: [`msg_demo_${String(quoteIndex).padStart(3, '0')}`],
  quote: QUOTES[quoteIndex - 1],
  rationale,
  sourceIds: [`src_demo_${String(quoteIndex).padStart(3, '0')}`],
  traitRef,
  weight,
});

const FUNCTION_EVIDENCE: Partial<Record<PersonalityCognitiveFunction, UserPersonalityEvidence[]>> =
  {
    Fe: [],
    Fi: [
      evidence(
        'mbti.cognitiveFunctions.Fi',
        6,
        'Names an internal value list and treats a decision that violates it as a problem — an inward, values-first check rather than a social one.',
        0.78,
      ),
      evidence(
        'mbti.cognitiveFunctions.Fi',
        14,
        'Protects unstructured time because it matters to them personally, not because a group expects it.',
        0.64,
      ),
    ],
    Ne: [
      evidence(
        'mbti.cognitiveFunctions.Ne',
        12,
        'Treats being wrong as acceptable while options are still open, which is an extraverted-intuition exploration move.',
        0.66,
      ),
    ],
    Ni: [
      evidence(
        'mbti.cognitiveFunctions.Ni',
        1,
        'Generates several futures first and then converges on one, the inward synthesis pattern attributed to Ni.',
        0.88,
        new Date('2026-12-04T09:18:00.000Z'),
      ),
      evidence(
        'mbti.cognitiveFunctions.Ni',
        9,
        'Holds an abstract model for a long time but waits for a concrete artifact — a long-horizon, single-thread intuition.',
        0.81,
      ),
      evidence(
        'mbti.cognitiveFunctions.Ni',
        10,
        'Rehearses a future conversation before it happens to protect the outcome they have already decided matters.',
        0.7,
      ),
    ],
    Se: [
      evidence(
        'mbti.cognitiveFunctions.Se',
        4,
        'Prefers a working artifact in the present over an idealized plan, a present-tense, concrete check.',
        0.61,
      ),
    ],
    Si: [],
    Te: [
      evidence(
        'mbti.cognitiveFunctions.Te',
        2,
        'Converts a vague plan into checkpoints, owners and deadlines — external, measurable organisation.',
        0.9,
      ),
      evidence(
        'mbti.cognitiveFunctions.Te',
        3,
        'Distrusts a summary layer and verifies against raw logs, prioritising a working system over appearances.',
        0.84,
      ),
      evidence(
        'mbti.cognitiveFunctions.Te',
        5,
        'Chooses the shipped, working version over the perfect draft, an outcome-first decision rule.',
        0.76,
      ),
    ],
    Ti: [
      evidence(
        'mbti.cognitiveFunctions.Ti',
        11,
        'Probes a proposed process for its failure conditions before accepting it — internal logical consistency checking.',
        0.69,
      ),
    ],
  };

const FUNCTION_STRENGTHS: Record<PersonalityCognitiveFunction, number> = {
  Fe: 1.4,
  Fi: 3.2,
  Ne: 2.6,
  Ni: 4.3,
  Se: 2.1,
  Si: 1.2,
  Te: 3.9,
  Ti: 2.4,
};

const FUNCTION_CONFIDENCE: Record<PersonalityCognitiveFunction, number> = {
  Fe: 0.61,
  Fi: 0.74,
  Ne: 0.68,
  Ni: 0.88,
  Se: 0.63,
  Si: 0.58,
  Te: 0.86,
  Ti: 0.66,
};

const buildFunctions = (
  order: PersonalityCognitiveFunction[],
  strengths: Record<PersonalityCognitiveFunction, number>,
) =>
  order.map((functionName, index) => ({
    confidence: FUNCTION_CONFIDENCE[functionName],
    evidence: FUNCTION_EVIDENCE[functionName] ?? [],
    function: functionName,
    position: index + 1,
    strength: strengths[functionName],
  }));

const STEP_II_STRENGTHS: Record<PersonalityStepIIFacet, number> = {
  'abstract-concrete': 3.9,
  'accommodating-assertive': 3.4,
  'act-imagine': 2.8,
  'adhoc-systematic': 3.6,
  'administrator-entrepreneur': 2.7,
  'aggressive-peaceful': 3.1,
  'change-excitement-seeking': 2.2,
  'compassionate-logical': 3.7,
  'compliant-dominant': 3.3,
  'considerate-forceful': 2.6,
  'controlling-informative': 3.5,
  'enjoy-abstract': 4.1,
  'enthusiastic-quiet': 2.1,
  'exhausting-relaxed': 1.8,
  'inclusive-logical': 3.2,
  'judicial-intellectual': 3.8,
  'leisurely-busy': 2.4,
  'literary-technical': 2.3,
  'orderly-unrestricted': 3.9,
  'reflective-reactive': 3.5,
};

const STEP_II_EVIDENCE: Partial<Record<PersonalityStepIIFacet, UserPersonalityEvidence[]>> = {
  'abstract-concrete': [
    evidence(
      'mbti.stepIIFacets.abstract-concrete',
      1,
      'Starts from several possible futures rather than one observed fact, so the abstract pole outweighs the concrete one.',
      0.79,
    ),
  ],
  'act-imagine': [
    evidence(
      'mbti.stepIIFacets.act-imagine',
      5,
      'Values the shipped artifact over the imagined ideal, leaning toward acting.',
      0.72,
    ),
  ],
  'adhoc-systematic': [
    evidence(
      'mbti.stepIIFacets.adhoc-systematic',
      2,
      'Rewrites vague plans as structured checkpoints instead of improvising, leaning systematic.',
      0.85,
    ),
  ],
  'administrator-entrepreneur': [
    evidence(
      'mbti.stepIIFacets.administrator-entrepreneur',
      13,
      'Reads before touching config and prefers repeatable procedure over opportunistic moves.',
      0.63,
    ),
  ],
  'change-excitement-seeking': [
    evidence(
      'mbti.stepIIFacets.change-excitement-seeking',
      7,
      'Wants a new environment to become repeatable quickly rather than staying novel.',
      0.58,
    ),
  ],
  'compassionate-logical': [
    evidence(
      'mbti.stepIIFacets.compassionate-logical',
      11,
      'Tests a proposal by its failure conditions, which is the logical pole of this pair.',
      0.74,
    ),
  ],
  'compliant-dominant': [
    evidence(
      'mbti.stepIIFacets.compliant-dominant',
      8,
      'Pushes a stalled conversation toward a decision instead of deferring to the group.',
      0.7,
    ),
  ],
  'controlling-informative': [
    evidence(
      'mbti.stepIIFacets.controlling-informative',
      3,
      'Checks raw logs to establish what is true rather than asserting control over the dashboard.',
      0.67,
    ),
  ],
  'enjoy-abstract': [
    evidence(
      'mbti.stepIIFacets.enjoy-abstract',
      9,
      'Says they enjoy holding abstract models for hours, the defining statement of this pole.',
      0.87,
    ),
  ],
  'enthusiastic-quiet': [
    evidence(
      'mbti.stepIIFacets.enthusiastic-quiet',
      14,
      'Keeps the calendar under-filled, leaning quiet over enthusiastic engagement.',
      0.6,
    ),
  ],
  'exhausting-relaxed': [
    evidence(
      'mbti.stepIIFacets.exhausting-relaxed',
      14,
      'Protects slack in the schedule, which reads as the relaxed side of this pair.',
      0.55,
    ),
  ],
  'inclusive-logical': [
    evidence(
      'mbti.stepIIFacets.inclusive-logical',
      2,
      'Sets explicit checkpoints and owners, the logical rather than inclusive side.',
      0.71,
    ),
  ],
  'judicial-intellectual': [
    evidence(
      'mbti.stepIIFacets.judicial-intellectual',
      11,
      'Judges a process by asking what would make it fail, leaning judicial over exploratory.',
      0.69,
    ),
  ],
  'leisurely-busy': [
    evidence(
      'mbti.stepIIFacets.leisurely-busy',
      8,
      'Restless when a discussion produces no decision, indicating the busy pole.',
      0.62,
    ),
  ],
  'literary-technical': [
    evidence(
      'mbti.stepIIFacets.literary-technical',
      3,
      'Reads raw logs over narrative summaries, leaning technical.',
      0.66,
    ),
  ],
  'orderly-unrestricted': [
    evidence(
      'mbti.stepIIFacets.orderly-unrestricted',
      13,
      'Documents and checklists before configuration changes, the orderly pole.',
      0.77,
    ),
  ],
  'reflective-reactive': [
    evidence(
      'mbti.stepIIFacets.reflective-reactive',
      10,
      'Rehearses a hard conversation in advance instead of reacting in the moment.',
      0.73,
    ),
  ],
};

interface DocConfig {
  conclusion: string;
  functionOrder: PersonalityCognitiveFunction[];
  functionStrengths: Record<PersonalityCognitiveFunction, number>;
  scores: Record<PersonalityBigFiveDomain, number>;
  stepIIStrengths: Record<PersonalityStepIIFacet, number>;
  type: PersonalityMbtiType;
}

const FACET_SCORES: Record<PersonalityBigFiveFacet, number> = {
  A1: 48,
  A2: 39,
  A3: 52,
  A4: 44,
  A5: 58,
  A6: 41,
  C1: 79,
  C2: 83,
  C3: 76,
  C4: 81,
  C5: 72,
  C6: 64,
  E1: 41,
  E2: 33,
  E3: 52,
  E4: 44,
  E5: 29,
  E6: 37,
  N1: 62,
  N2: 54,
  N3: 47,
  N4: 66,
  N5: 51,
  N6: 44,
  O1: 86,
  O2: 61,
  O3: 68,
  O4: 72,
  O5: 88,
  O6: 57,
};

const FACET_QUOTES: Partial<Record<PersonalityBigFiveFacet, [number, string]>> = {
  A1: [
    6,
    'Keeps a private values list, which implies a stable internal standard even when trust in others is moderate.',
  ],
  A3: [
    10,
    'Rehearses a difficult conversation to protect the other person from a badly improvised version.',
  ],
  A4: [8, 'Wants the group to reach a decision, but does not describe deferring to it.'],
  A5: [3, 'Prefers the version that survives contact with reality over the elegant-sounding one.'],
  C1: [
    13,
    'Reads the documentation before changing configuration, expecting to handle the task correctly.',
  ],
  C2: [2, 'Converts vague plans into checkpoints with owners and deadlines.'],
  C3: [2, 'Follows through on the checkpoint structure once it exists.'],
  C4: [5, 'Prefers shipping a working version on Friday to a perfect design that never ships.'],
  C5: [
    13,
    'Reads first because guessing costs more — a discipline statement rather than an aspiration.',
  ],
  C6: [11, 'Asks what would have to be true for a process to fail before committing to it.'],
  E1: [14, 'Keeps the calendar under-filled rather than filling it with social commitments.'],
  E2: [14, 'Protects unstructured time; describes little appetite for group activity.'],
  E3: [8, 'Pushes a stalled conversation toward a decision.'],
  E4: [5, 'Ships on Friday rather than waiting — a steady working pace rather than a burst.'],
  E6: [14, 'Deliberately quiet calendar suggests a lower baseline of cheerfulness in groups.'],
  N1: [3, 'Checks raw logs when a dashboard lies, a response to uncertainty about what is true.'],
  N3: [14, 'Keeps slack in the schedule, which may be a buffer against low mood.'],
  N4: [
    10,
    'Rehearses awkward conversations in advance, suggesting self-consciousness in social risk.',
  ],
  N5: [5, 'Prefers shipping early, but within a defined checkpoint plan rather than impulsively.'],
  O1: [1, 'Sketches three or four possible futures before committing.'],
  O2: [9, 'Holds abstract models for hours; no direct statement about art or aesthetics.'],
  O3: [6, 'Notices when a decision quietly violates a personal value.'],
  O4: [12, 'Accepts being wrong quickly if correction arrives early.'],
  O5: [1, 'Works comfortably with several competing models at once.'],
  O6: [13, 'Prefers documented procedure, which reads as conventional rather than liberal.'],
};

const ASPECT_SCORES: Record<PersonalityBigFiveAspect, number> = {
  'A-Compassion': 45,
  'A-Politeness': 51,
  'C-Orderliness': 78,
  'C-Productivity': 82,
  'E-Assertiveness': 49,
  'E-Enthusiasm': 34,
  'N-Emotionality': 60,
  'N-Withdrawal': 55,
  'O-Intellect': 84,
  'O-OpennessToExperience': 63,
};

const buildFacets = (scores: Record<PersonalityBigFiveFacet, number>) =>
  (Object.keys(scores) as PersonalityBigFiveFacet[]).map((facet) => {
    const quote = FACET_QUOTES[facet];
    return {
      confidence: 0.66,
      evidence: quote
        ? [
            evidence(
              `bigFive.facets.${facet}`,
              quote[0],
              quote[1],
              0.6 + (scores[facet] % 30) / 100,
            ),
          ]
        : [],
      facet,
      score: scores[facet],
    };
  });

const buildDocument = (config: DocConfig): UserPersonalityDocument => ({
  bigFive: {
    aspects: (Object.keys(ASPECT_SCORES) as PersonalityBigFiveAspect[]).map((aspect) => ({
      aspect,
      confidence: 0.68,
      score: ASPECT_SCORES[aspect],
    })),
    domains: (Object.keys(config.scores) as PersonalityBigFiveDomain[]).map((domain) => ({
      confidence: 0.72,
      domain,
      score: config.scores[domain],
    })),
    facets: buildFacets(FACET_SCORES),
  },
  conclusion: config.conclusion,
  evidence: [
    evidence(
      'document.conclusion',
      9,
      'Model remains abstract until an artifact exists — the sentence the overall conclusion is drawn from.',
      0.74,
    ),
  ],
  mbti: {
    cognitiveFunctions: buildFunctions(config.functionOrder, config.functionStrengths),
    stepIIFacets: (Object.keys(config.stepIIStrengths) as PersonalityStepIIFacet[]).map((pole) => ({
      confidence: 0.64,
      evidence: STEP_II_EVIDENCE[pole] ?? [],
      pole,
      strength: config.stepIIStrengths[pole],
    })),
    type: config.type,
  },
});

const INTJ_STRENGTHS = FUNCTION_STRENGTHS;

const INFJ_STRENGTHS: Record<PersonalityCognitiveFunction, number> = {
  ...FUNCTION_STRENGTHS,
  Fe: 3.6,
  Fi: 2.9,
  Te: 2.2,
  Ti: 2.8,
};

const CURRENT_DOCUMENT = buildDocument({
  conclusion:
    'Reads as an INTJ: long-range synthesis first, then measurable execution. Prefers documented procedure, verifies claims against raw data, and keeps social and emotional load deliberately low.',
  functionOrder: ['Ni', 'Te', 'Fi', 'Se', 'Ne', 'Ti', 'Fe', 'Si'],
  functionStrengths: INTJ_STRENGTHS,
  scores: { A: 46, C: 74, E: 38, N: 58, O: 82 },
  stepIIStrengths: STEP_II_STRENGTHS,
  type: 'INTJ',
});

const PREVIOUS_DOCUMENT = buildDocument({
  conclusion:
    'Leans INFJ in the early sample: strong pattern synthesis, values-led decisions, and a preference for harmony over explicit checkpoints. Execution style is still forming.',
  functionOrder: ['Ni', 'Fe', 'Ti', 'Se', 'Ne', 'Fi', 'Te', 'Si'],
  functionStrengths: INFJ_STRENGTHS,
  scores: { A: 44, C: 69, E: 35, N: 64, O: 71 },
  stepIIStrengths: {
    ...STEP_II_STRENGTHS,
    'compassionate-logical': 2.9,
  },
  type: 'INFJ',
});

const FIRST_DOCUMENT = buildDocument({
  conclusion:
    'First pass from 9 conversations: intuitive, reflective, and cautious about commitment. Too little delivery history to separate thinking from feeling.',
  functionOrder: ['Ni', 'Fe', 'Ti', 'Se', 'Ne', 'Fi', 'Te', 'Si'],
  functionStrengths: INFJ_STRENGTHS,
  scores: { A: 50, C: 62, E: 41, N: 61, O: 66 },
  stepIIStrengths: {
    ...STEP_II_STRENGTHS,
    'compassionate-logical': 2.4,
    'orderly-unrestricted': 3.1,
  },
  type: 'INFJ',
});

export const mockProfile: PersonalityProfileView = {
  document: CURRENT_DOCUMENT,
  metadata: { model: 'demo-model', promptVersion: 'personality-extraction-v3' },
  state: 'persistent',
  updatedAt: capturedAt,
  userId: 'user_demo',
  version: 3,
};

export const mockHistory: PersonalityHistoryDetail[] = [
  {
    createdAt: capturedAt,
    diff: [
      { after: 82, before: 71, path: 'bigFive.domains.O.score' },
      { after: 74, before: 69, path: 'bigFive.domains.C.score' },
      { after: 58, before: 64, path: 'bigFive.domains.N.score' },
      {
        after: 'Ni → Te → Fi → Se',
        before: 'Ni → Fe → Ti → Se',
        path: 'mbti.cognitiveFunctions',
      },
      {
        after: CURRENT_DOCUMENT.conclusion,
        before: PREVIOUS_DOCUMENT.conclusion,
        path: 'conclusion',
      },
    ],
    document: CURRENT_DOCUMENT,
    editedBy: null,
    id: 'personality_history_v3',
    memoryIds: ['mem_demo_001', 'mem_demo_009', 'mem_demo_010'],
    metadata: { model: 'demo-model', promptVersion: 'personality-extraction-v3' },
    nextVersion: 3,
    previousVersion: 2,
    reasoning:
      'Scheduled re-extraction after 42 new conversations. Three delivery threads added evidence for Te, which moved the auxiliary function from Fe to Te and raised Openness and Conscientiousness.',
    sourceIds: ['src_demo_001', 'src_demo_009', 'src_demo_010', 'src_demo_011', 'src_demo_012'],
  },
  {
    createdAt: new Date('2026-11-20T10:05:00.000Z'),
    diff: [
      { after: 'INTJ', before: 'INFJ', path: 'mbti.type' },
      { after: 44, before: 50, path: 'bigFive.domains.A.score' },
      { after: 2.9, before: 2.4, path: 'mbti.stepIIFacets.compassionate-logical' },
    ],
    document: PREVIOUS_DOCUMENT,
    editedBy: 'user',
    id: 'personality_history_v2',
    memoryIds: ['mem_demo_002', 'mem_demo_003'],
    metadata: { model: 'demo-model', promptVersion: 'personality-extraction-v2' },
    nextVersion: 2,
    previousVersion: 1,
    reasoning:
      'Manual correction after the profile described a harmony-first style that did not match the last month of delivery work. The user pointed at two threads where checkpoints, not consensus, decided the outcome.',
    sourceIds: ['src_demo_002', 'src_demo_003'],
  },
  {
    createdAt: new Date('2026-11-02T08:10:00.000Z'),
    diff: [],
    document: FIRST_DOCUMENT,
    editedBy: null,
    id: 'personality_history_v1',
    memoryIds: ['mem_demo_004'],
    metadata: { model: 'demo-model', promptVersion: 'personality-extraction-v1' },
    nextVersion: 1,
    previousVersion: null,
    reasoning: 'First extraction pass, from 9 conversations.',
    sourceIds: ['src_demo_004'],
  },
];
