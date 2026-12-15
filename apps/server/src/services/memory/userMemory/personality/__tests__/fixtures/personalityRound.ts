import { emptyPersonalityEvidenceLedger } from '@lobechat/memory-user-memory';
import type { PersonalityEvidenceLedger, UserPersonalityDocument } from '@lobechat/types';

import type { PersonalityExtractionOutcome } from '../../service';

/**
 * The round fixture every personality service test builds on: one valid document, the material
 * shape a round receives, and the extractor outcome that produced it.
 *
 * Kept out of the test files because two suites need it — the service behaviour suite and the
 * material cursor suite — and a copy in each would drift.
 */
export const document: UserPersonalityDocument = {
  bigFive: {
    aspects: [
      { aspect: 'O-Intellect', confidence: 0.7, score: 60 },
      { aspect: 'O-OpennessToExperience', confidence: 0.7, score: 60 },
      { aspect: 'C-Orderliness', confidence: 0.7, score: 60 },
      { aspect: 'C-Productivity', confidence: 0.7, score: 60 },
      { aspect: 'E-Assertiveness', confidence: 0.7, score: 60 },
      { aspect: 'E-Enthusiasm', confidence: 0.7, score: 60 },
      { aspect: 'A-Compassion', confidence: 0.7, score: 60 },
      { aspect: 'A-Politeness', confidence: 0.7, score: 60 },
      { aspect: 'N-Emotionality', confidence: 0.7, score: 60 },
      { aspect: 'N-Withdrawal', confidence: 0.7, score: 60 },
    ],
    domains: ['O', 'C', 'E', 'A', 'N'].map((domain) => ({
      confidence: 0.7,
      domain: domain as 'O' | 'C' | 'E' | 'A' | 'N',
      level: 'high' as const,
      score: 60,
    })),
    facets: ['O', 'C', 'E', 'A', 'N'].flatMap((domain) =>
      [1, 2, 3, 4, 5, 6].map((index) => ({
        confidence: 0.7,
        evidence: [
          {
            capturedAt: new Date('2026-01-15T08:00:00.000Z'),
            messageIds: ['msg-1'],
            quote: 'User says: 我习惯先把边界写清楚再推进。',
            rationale: 'User states that the scope is defined before acting.',
            sourceIds: ['topic-1'],
            traitRef: `bigFive.facets.${domain}${index}`,
            weight: 1,
          },
        ],
        facet: `${domain}${index}` as UserPersonalityDocument['bigFive']['facets'][number]['facet'],
        score: 60,
      })),
    ),
  },
  conclusion: 'Example conclusion derived from the supplied conversation.',
  mbti: {
    dimensions: (
      [
        ['EI', 'I'],
        ['SN', 'N'],
        ['TF', 'T'],
        ['JP', 'J'],
      ] as const
    ).map(([dimension, lean]) => ({ clarity: 'clear', dimension, evidence: [], lean })),
    type: 'INTJ',
  },
};

/** The same document with one facet score moved, so a round counts as a real change. */
export const documentWithFacetScore = (score: number): UserPersonalityDocument => ({
  ...document,
  bigFive: {
    ...document.bigFive,
    facets: document.bigFive.facets.map((facet) =>
      facet.facet === 'O1' ? { ...facet, score } : facet,
    ),
  },
});

/** Renders `count` User-role messages, the material shape `formatRecentMessages` produces. */
export const userMessages = (count: number): string =>
  `<recent_messages count="${count}">\n${Array.from(
    { length: count },
    (_, index) =>
      `<message id="msg-${index + 1}" role="user" created_at="2026-01-15T08:00:0${index}.000Z">我习惯先把边界写清楚再推进。</message>`,
  ).join('\n')}\n</recent_messages>`;

/** A round's material, comfortably above the three-message floor. */
export const input = {
  messageIds: ['msg-1', 'msg-2', 'msg-3', 'msg-4', 'msg-5'],
  recentMessages: userMessages(5),
  sessionDate: '2026-01-15T08:00:00.000Z',
  sourceIds: ['topic-1'],
  userMessageCount: 5,
};

export const outcomeOf = (
  overrides: Partial<PersonalityExtractionOutcome> = {},
): PersonalityExtractionOutcome => ({
  confirmation: {
    EI: { counted: ['m:msg-1'] },
    JP: { counted: ['m:msg-1'] },
    SN: { counted: ['m:msg-1'] },
    TF: { counted: ['m:msg-1'] },
  },
  dimensions: document.mbti.dimensions,
  document,
  indicatorWindows: { failed: [], status: 'complete', succeeded: 1, total: 1 },
  insufficientDimensions: false,
  ledger: emptyPersonalityEvidenceLedger(),
  pending: {},
  reasoning: document.conclusion,
  sources: { bigFive: 'fresh', mbti: 'fresh' },
  typeSwitch: null,
  warnings: [],
  ...overrides,
});

/** One ledger window, so a round can be shown to add evidence without changing the document. */
export const ledgerWithWindow = (
  collectedAt = '2026-01-15T08:00:00.000Z',
): PersonalityEvidenceLedger => ({
  ...emptyPersonalityEvidenceLedger(),
  windows: [
    {
      collectedAt,
      entries: [
        {
          code: 'n/a',
          collectedAt,
          facet: 'O1',
          indicatorId: 'O1-a',
          indicatorSetVersion: 'bigfive-1',
          polarity: null,
          windowId: 'w-1',
        },
      ],
      firstMessageId: 'msg-1',
      indicatorSetVersion: 'bigfive-1',
      lastMessageId: 'msg-1',
      messageIds: ['msg-1'],
      sourceIds: ['topic-1'],
      windowId: 'w-1',
    },
  ],
});
