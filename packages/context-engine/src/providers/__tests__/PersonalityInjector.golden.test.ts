import type { PersonalityBigFiveFacet, UserPersonalityDocument } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { renderPersonalityInjection } from '../PersonalityInjector';

/**
 * Copy now ships in both interface languages. Injection must keep rendering the English source,
 * so this fixture locks the whole block byte for byte. The stored row here is a legacy one: it
 * still carries facet and domain scores, and the block must not render any of them — a profile
 * without an evidence ledger renders its MBTI block and its conclusion only.
 */
const FACETS: PersonalityBigFiveFacet[] = [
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
];

const document: UserPersonalityDocument = {
  bigFive: {
    domains: [
      { confidence: 0.56, domain: 'O', level: 'high', score: 67 },
      { confidence: 0.78, domain: 'C', level: 'medium', score: 83 },
      { confidence: 0.42, domain: 'E', level: 'low', score: 47 },
      { confidence: 0.68, domain: 'A', level: 'high', score: 76 },
      { confidence: 0.67, domain: 'N', level: 'medium', score: 70 },
    ],
    facets: FACETS.map((facet, index) => ({
      confidence: 0.7,
      evidence: [
        {
          capturedAt: new Date('2026-11-20T10:00:00.000Z'),
          messageIds: ['msg-1'],
          quote: `quote for ${facet}`,
          rationale: `rationale for ${facet}`,
          sourceIds: ['source-1'],
          traitRef: `bigFive.facets.${facet}`,
          weight: 0.9,
        },
      ],
      facet,
      score: 40 + index,
    })),
  },
  conclusion: 'A calm, methodical operator.',
  mbti: {
    dimensions: [
      { clarity: 'weak', dimension: 'EI', evidence: [], lean: 'I' },
      { clarity: 'weak', dimension: 'SN', evidence: [], lean: 'S' },
      { clarity: 'weak', dimension: 'TF', evidence: [], lean: 'T' },
      { clarity: 'weak', dimension: 'JP', evidence: [], lean: 'J' },
    ],
    type: 'ISTJ',
  },
};

const EXPECTED = `<user_personality source="人格档案 (personality profile)" capturedAt="2026-11-21T08:30:00.000Z" version="3">
This is a historical personality snapshot captured at the time and version above. It can age; use it as background, not as live state.

## MBTI
- Type: ISTJ
- EI: I — Introversion (weak evidence)
- SN: S — Sensing (weak evidence)
- TF: T — Thinking (weak evidence)
- JP: J — Judging (weak evidence)
- Description: Si dominant, Te auxiliary. Relies on precedent and established norms; executes through validated procedure and holds detail consistency. Verifies facts before adopting an unproven approach. Needs time to absorb sudden change; under stress, falls back on routine.
- Function stack:
  1. Si — Judges by prior experience and internal reference. Prefers methods already validated; requires detail and consistency. Needs time to adapt to sudden change.
  2. Te — Judges by external standards: data, rules, measurable results. Breaks goals into executable steps, tracks progress and priority. Low tolerance for redundant process and unclear requirements.
  3. Fi — Judges by personal value and felt authenticity. Holds a clear internal standard for what matters to the self. Says little unprompted, holds firm when a value is touched.
  4. Ne — Judges by possibility and association. Diverges from a single point into multiple directions and combinations. Low tolerance for the convergence and execution phase.
  5. Se — Judges by concrete, present information. Reacts quickly to situational detail and change; prefers acting and adjusting over planning. Low tolerance for long-horizon abstract planning.
  6. Ti — Judges by internal logical consistency. Defines terms before drawing conclusions. Sensitive to imprecise definition and gaps in reasoning; revises its own framework repeatedly.
  7. Fe — Judges by group atmosphere and others' expectations. Manages relationships actively, tends to preserve surface harmony. Sensitive to conflict and disapproval; may suppress own needs to hold alignment.
  8. Ni — Judges by long-term trajectory and underlying intent. Compresses information into a single sense of direction. Sensitive to scattered input and frequent interruption.

## Conclusion
A calm, methodical operator.

</user_personality>`;

/**
 * A ledger-based row: no facet scores at all, one derived observation per facet. The block is the
 * new contract — a band and a coverage word per facet, never a number.
 */
const OBSERVATIONS = [
  {
    answeredIndicators: 3,
    coverage: 'most' as const,
    facet: 'C4' as const,
    hit: 8,
    miss: 2,
    n: 10,
    nA: 4,
    pending: 1,
    tier: 'moderate' as const,
    totalIndicators: 4,
  },
  {
    answeredIndicators: 0,
    coverage: 'none' as const,
    facet: 'E5' as const,
    hit: 0,
    miss: 0,
    n: 0,
    nA: 12,
    pending: 0,
    tier: 'none' as const,
    totalIndicators: 3,
  },
];

const CJK = /[\u4E00-\u9FFF]/;

describe('PersonalityInjector copy language', () => {
  it('renders the same English block as before the copy became bilingual', () => {
    const rendered = renderPersonalityInjection({
      capturedAt: new Date('2026-11-21T08:30:00.000Z'),
      document,
      version: 3,
    });

    expect(rendered?.content).toBe(EXPECTED);
  });

  it('renders a ledger row as a band and a coverage word per facet', () => {
    const rendered = renderPersonalityInjection({
      capturedAt: new Date('2026-11-21T08:30:00.000Z'),
      document: {
        bigFive: { aspects: [], domains: [], facets: [] },
        conclusion: 'A calm, methodical operator.',
        mbti: document.mbti,
      },
      indicatorSetVersion: 'bigfive-1',
      observations: OBSERVATIONS,
      version: 4,
    });

    expect(rendered?.content).toContain('## Big Five');
    expect(rendered?.content).toContain(
      '- Achievement striving (C4): some evidence — most standards recorded',
    );
    expect(rendered?.content).toContain(
      '- Excitement-seeking (E5): no data (no opportunity observed yet) — no standard recorded',
    );
    // No score, percentage or count survives into the injected block.
    expect(rendered?.content).not.toContain('/100');
    expect(rendered?.content).not.toMatch(/\d+%/);
    expect(rendered?.content).not.toContain('judgement');
  });

  it('never renders the Chinese copy into the prompt', () => {
    const rendered = renderPersonalityInjection({
      capturedAt: new Date('2026-11-21T08:30:00.000Z'),
      document,
      version: 3,
    });

    // The only Chinese in the block is the source label; no description may carry any.
    const withoutLabel = rendered!.content.replace('人格档案 (personality profile)', '');

    expect(withoutLabel).not.toMatch(CJK);
  });
});
