import type { PersonalityBigFiveFacet, UserPersonalityDocument } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { renderPersonalityInjection } from '../PersonalityInjector';

/**
 * Copy now ships in both interface languages. Injection must keep rendering the English source,
 * so this fixture locks the whole block byte for byte: the expected text below was captured from
 * the renderer before the Chinese copy was added, and no character of it may change.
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
    cognitiveFunctions: [
      { confidence: 0.8, evidence: [], function: 'Si', position: 1, strength: 4.1 },
      { confidence: 0.8, evidence: [], function: 'Te', position: 2, strength: 3.9 },
      { confidence: 0.8, evidence: [], function: 'Fi', position: 3, strength: 3.4 },
      { confidence: 0.8, evidence: [], function: 'Ne', position: 4, strength: 2.6 },
    ],
    type: 'ISTJ',
  },
};

const EXPECTED = `<user_personality source="人格档案 (personality profile)" capturedAt="2026-11-21T08:30:00.000Z" version="3">
This is a historical personality snapshot captured at the time and version above. It can age; use it as background, not as live state.

## MBTI
- Type: ISTJ
- Description: Si dominant, Te auxiliary. Relies on precedent and established norms; executes through validated procedure and holds detail consistency. Verifies facts before adopting an unproven approach. Needs time to absorb sudden change; under stress, falls back on routine.
- Function stack:
  1. Si (strength 4.1) — Judges by prior experience and internal reference. Prefers methods already validated; requires detail and consistency. Needs time to adapt to sudden change.
  2. Te (strength 3.9) — Judges by external standards: data, rules, measurable results. Breaks goals into executable steps, tracks progress and priority. Low tolerance for redundant process and unclear requirements.
  3. Fi (strength 3.4) — Judges by personal value and felt authenticity. Holds a clear internal standard for what matters to the self. Says little unprompted, holds firm when a value is touched.
  4. Ne (strength 2.6) — Judges by possibility and association. Diverges from a single point into multiple directions and combinations. Low tolerance for the convergence and execution phase.

## Big Five
- Openness (O): 67/100 — high — Prefers new information, abstract concept and cross-domain association; low tolerance for routine and repetition; weighs multiple possibilities.
- Conscientiousness (C): 83/100 — medium — Keeps a basic plan, absorbs temporary adjustment; requires progress without rigidity.
- Extraversion (E): 47/100 — low — Waits to be approached, restrained in expression; sustained social contact drains and requires solitude to recover.
- Agreeableness (A): 76/100 — high — Accommodates and concedes, avoids open conflict; sensitive to others' emotional state, adjusts position readily.
- Neuroticism (N): 70/100 — medium — Fluctuation within common range; reacts to evident pressure, recovers quickly.

## Big Five facets
O (Openness)
  Imagination: 40
  Artistic interests: 41
  Emotionality: 42
  Adventurousness: 43
  Intellect: 44
  Liberalism: 45
C (Conscientiousness)
  Self-efficacy: 46
  Orderliness: 47
  Dutifulness: 48
  Achievement striving: 49
  Self-discipline: 50
  Cautiousness: 51
E (Extraversion)
  Friendliness: 52
  Gregariousness: 53
  Assertiveness: 54
  Activity level: 55
  Excitement-seeking: 56
  Cheerfulness: 57
A (Agreeableness)
  Trust: 58
  Morality: 59
  Altruism: 60
  Cooperation: 61
  Modesty: 62
  Sympathy: 63
N (Neuroticism)
  Anxiety: 64
  Anger: 65
  Depression: 66
  Self-consciousness: 67
  Immoderation: 68
  Vulnerability: 69

## Conclusion
A calm, methodical operator.

</user_personality>`;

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
