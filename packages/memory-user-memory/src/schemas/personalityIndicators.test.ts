import { describe, expect, it } from 'vitest';

import { indicatorJudgementStepSchema, toIndicatorJudgementDrafts } from './personalityIndicators';

const judgement = {
  code: 'hit' as const,
  indicatorId: 'C4-a',
  messageId: 'msg_1',
  quote: 'quoted text',
  rationale: 'the opportunity held and the marker appeared',
};

describe('indicator judgement contract', () => {
  it('accepts one four-value judgement per indicator', () => {
    const parsed = indicatorJudgementStepSchema.parse({ judgements: [judgement] });

    expect(toIndicatorJudgementDrafts(parsed)).toEqual([
      {
        code: 'hit',
        indicatorId: 'C4-a',
        messageId: 'msg_1',
        quote: 'quoted text',
        rationale: 'the opportunity held and the marker appeared',
      },
    ]);
  });

  it('rejects a fifth value', () => {
    expect(() =>
      indicatorJudgementStepSchema.parse({
        judgements: [{ ...judgement, code: 'moderate' }],
      }),
    ).toThrow();
  });

  it('rejects the retired score-shaped output', () => {
    expect(() =>
      indicatorJudgementStepSchema.parse({
        facets: [{ facet: 'C4', score: 72, trend: 'higher' }],
      }),
    ).toThrow();
  });

  it('requires a rationale, so a judgement can be reviewed afterwards', () => {
    expect(() =>
      indicatorJudgementStepSchema.parse({ judgements: [{ ...judgement, rationale: '  ' }] }),
    ).toThrow();
  });

  it('keeps a quotation optional: a hit without one is demoted later, not dropped', () => {
    const { quote: _quote, ...withoutQuote } = judgement;
    const parsed = indicatorJudgementStepSchema.parse({ judgements: [withoutQuote] });

    expect(toIndicatorJudgementDrafts(parsed)[0]?.quote).toBeUndefined();
  });
});
