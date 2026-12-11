import type {
  PersonalityBigFiveFacet,
  PersonalityFacetTrend,
  UserPersonalityDocument,
} from '@lobechat/types';
import { describe, expect, it, vi } from 'vitest';

import {
  bigFiveOutput,
  createRuntime,
  derivedDomain,
  dimensionsOutput,
  extractorFor,
  messageIds,
  options,
  previousFacetScore,
  previousMessageId,
  previousProfile,
  previousSourceId,
  rereadOptions,
} from './personality.testUtils';

vi.mock('@lobechat/context-engine', () => ({
  renderPlaceholderTemplate: (template: string, values: Record<string, unknown>) =>
    template.replaceAll(/\{\{\s*(\w+)\s*\}\}/g, (_match, key: string) => {
      const value = values[key];
      if (Array.isArray(value)) return value.join(', ');
      return value === undefined || value === null ? '' : String(value);
    }),
}));

describe('Big Five facet trend contract', () => {
  /** The runtime every facet test shares: O1 is the only facet under test, the rest repeat. */
  const trendRuntime = (
    previous: UserPersonalityDocument,
    args: {
      cite?: (
        facet: PersonalityBigFiveFacet,
      ) => undefined | { messageId: string; sourceId: string };
      score?: (facet: PersonalityBigFiveFacet) => number;
      trend?: (facet: PersonalityBigFiveFacet) => PersonalityFacetTrend;
    },
  ) =>
    createRuntime({
      bigFive: () =>
        bigFiveOutput({
          cite: args.cite,
          score: args.score ?? ((facet) => previousFacetScore(previous, facet)),
          trend: args.trend ?? ((facet) => (facet === 'O1' ? 'higher' : 'same')),
        }),
      mbti: () => dimensionsOutput(),
    });

  const rereadO1 = () => ({ messageId: previousMessageId, sourceId: previousSourceId });

  it('holds a facet when a legacy row re-quotes the quotation it already counted', async () => {
    const previous = previousProfile();
    const previousFacet = previous.bigFive.facets.find((item) => item.facet === 'O1')!;
    const previousDomain = derivedDomain(previous, 'O');
    const { runtime } = trendRuntime(previous, {
      cite: (facet) => (facet === 'O1' ? rereadO1() : undefined),
      score: (facet) => (facet === 'O1' ? 74 : previousFacetScore(previous, facet)),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...rereadOptions,
      previousProfile: previous,
    });

    const stored = result.document.bigFive.facets.find((item) => item.facet === 'O1')!;
    const domain = result.document.bigFive.domains.find((item) => item.domain === 'O')!;

    // A row written before `metadata.facetConfirmation` existed falls back to the previous
    // document's evidence, so the re-read quotation is already counted and 74 is not adopted.
    expect(result.sources.bigFive).toBe('fresh');
    expect(stored.score).toBe(previousFacet.score);
    expect(stored.confidence).toBe(previousFacet.confidence);
    expect(stored.evidence[0]?.quote).toBe('previous quote for O1');
    expect(domain.score).toBe(previousDomain.score);
    expect(result.warnings.join(' ')).toContain('O1');
    expect(result.facetConfirmation.O1?.counted).toEqual([`m:${previousMessageId}`]);
  });

  it('never moves a facet when three consecutive rounds re-quote the counted quotation', async () => {
    const previous = previousProfile();
    const first = previous.bigFive.facets.find((item) => item.facet === 'O1')!;
    const { runtime } = trendRuntime(previous, {
      cite: (facet) => (facet === 'O1' ? rereadO1() : undefined),
      score: (facet) => (facet === 'O1' ? 74 : previousFacetScore(previous, facet)),
    });
    const extractor = extractorFor(runtime);

    let profile = previous;
    let facetConfirmation: PersonalityV3ExtractorOptions['previousFacetConfirmation'] = {};

    for (let round = 0; round < 3; round += 1) {
      const result = await extractor.structuredCall({
        ...rereadOptions,
        previousFacetConfirmation: facetConfirmation,
        previousProfile: profile,
      });
      const stored = result.document.bigFive.facets.find((item) => item.facet === 'O1')!;

      expect(stored.score).toBe(first.score);
      expect(stored.confidence).toBe(first.confidence);
      expect(result.warnings.join(' ')).toContain('already counted');

      profile = result.document;
      facetConfirmation = result.facetConfirmation;
    }
  });

  it('adopts a higher score only when the facet brings a quotation it has not counted', async () => {
    const previous = previousProfile();
    const previousDomain = derivedDomain(previous, 'O');
    const { runtime } = trendRuntime(previous, {
      score: (facet) => (facet === 'O1' ? 74 : previousFacetScore(previous, facet)),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousFacetConfirmation: { O1: { counted: [`m:${previousMessageId}`] } },
      previousProfile: previous,
    });

    const stored = result.document.bigFive.facets.find((item) => item.facet === 'O1')!;

    // The quotation is this round's own (`msg_round_current`), so it is new evidence and the
    // stated trend is honoured: the model's score and confidence are stored and the fingerprint
    // joins the facet window.
    expect(stored.score).toBe(74);
    expect(stored.confidence).toBe(0.6);
    expect(result.facetConfirmation.O1?.counted).toEqual([
      `m:${previousMessageId}`,
      `m:${messageIds[0]}`,
    ]);
    expect(result.document.bigFive.domains.find((item) => item.domain === 'O')!.score).not.toBe(
      previousDomain.score,
    );
  });

  it('carries the previous score, confidence and evidence on a same round', async () => {
    const previous = previousProfile();
    const previousFacet = previous.bigFive.facets.find((item) => item.facet === 'O1')!;
    const previousDomain = derivedDomain(previous, 'O');
    // Call B states nothing this round either, so the only warnings a `same` round can produce
    // would be a broken facet trend.
    const { runtime } = createRuntime({
      bigFive: () =>
        bigFiveOutput({
          score: () => 90,
          trend: () => 'same',
        }),
      mbti: () => dimensionsOutput({ trend: 'same' }),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousFacetConfirmation: { O1: { counted: [`m:${previousMessageId}`] } },
      previousProfile: previous,
    });

    const stored = result.document.bigFive.facets.find((item) => item.facet === 'O1')!;

    expect(stored.score).toBe(previousFacet.score);
    expect(stored.confidence).toBe(previousFacet.confidence);
    expect(stored.evidence[0]?.quote).toBe('previous quote for O1');
    expect(result.document.bigFive.domains.find((item) => item.domain === 'O')!.score).toBe(
      previousDomain.score,
    );
    // The round decided nothing, so the quotation it re-read stays available and is not spent.
    expect(result.facetConfirmation.O1?.counted).toEqual([`m:${previousMessageId}`]);
    expect(result.warnings).toEqual([]);
  });

  it('downgrades a higher trend whose quotations were all counted before', async () => {
    const previous = previousProfile();
    const previousFacet = previous.bigFive.facets.find((item) => item.facet === 'O1')!;
    const { runtime } = trendRuntime(previous, {
      cite: (facet) => (facet === 'O1' ? rereadO1() : undefined),
      score: (facet) => (facet === 'O1' ? 74 : previousFacetScore(previous, facet)),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...rereadOptions,
      previousFacetConfirmation: { O1: { counted: [`m:${previousMessageId}`] } },
      previousProfile: previous,
    });

    const stored = result.document.bigFive.facets.find((item) => item.facet === 'O1')!;

    expect(stored.score).toBe(previousFacet.score);
    expect(result.warnings.join(' ')).toContain('O1: trend higher');
    expect(result.warnings.join(' ')).toContain('read as same');
  });

  it('does not re-add the document evidence to a facet the metadata already tracks', async () => {
    const previous = previousProfile();
    const { runtime } = trendRuntime(previous, {
      score: (facet) => (facet === 'O1' ? 74 : previousFacetScore(previous, facet)),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      // A tracked facet whose window is still empty is "nothing spent yet": the baseline is the
      // metadata entry alone. The previous document's own evidence is NOT merged back in, which is
      // what keeps an evicted fingerprint from returning through the document.
      previousFacetConfirmation: { O1: { counted: [] } },
      previousProfile: previous,
    });

    const stored = result.document.bigFive.facets.find((item) => item.facet === 'O1')!;

    expect(stored.score).toBe(74);
    expect(result.facetConfirmation.O1?.counted).toEqual([`m:${messageIds[0]}`]);
  });

  it('adopts a first measurement whatever trend it states and counts its quotations', async () => {
    const { runtime } = createRuntime({
      bigFive: () =>
        bigFiveOutput({
          score: (facet) => (facet === 'O1' ? 74 : 40),
          trend: (facet) => (facet === 'O1' ? 'lower' : 'higher'),
        }),
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime).structuredCall(options);

    const stored = result.document.bigFive.facets.find((item) => item.facet === 'O1')!;

    // There is no previous facet to compare against, so the trend does not participate and the
    // measured value is stored as it stands.
    expect(stored.score).toBe(74);
    expect(result.facetConfirmation.O1?.counted).toEqual([`m:${messageIds[0]}`]);
  });

  it('keeps a quotation a same round only re-read available to the round that moves the score', async () => {
    const previous = previousProfile();
    const facetConfirmation = { O1: { counted: [`m:${previousMessageId}`] } };
    const { runtime } = trendRuntime(previous, {
      score: (facet) => (facet === 'O1' ? 74 : previousFacetScore(previous, facet)),
      trend: (facet) => (facet === 'O1' ? 'same' : 'same'),
    });
    const extractor = extractorFor(runtime);

    const held = await extractor.structuredCall({
      ...options,
      previousFacetConfirmation: facetConfirmation,
      previousProfile: previous,
    });
    expect(held.document.bigFive.facets.find((item) => item.facet === 'O1')!.score).toBe(
      previousFacetScore(previous, 'O1'),
    );
    expect(held.facetConfirmation.O1?.counted).toEqual([`m:${previousMessageId}`]);

    const moved = trendRuntime(previous, {
      score: (facet) => (facet === 'O1' ? 74 : previousFacetScore(previous, facet)),
    });
    const result = await extractorFor(moved.runtime).structuredCall({
      ...options,
      previousFacetConfirmation: held.facetConfirmation,
      previousProfile: held.document,
    });

    // The `same` round spent nothing, so the very same quotation can still justify a change.
    expect(result.document.bigFive.facets.find((item) => item.facet === 'O1')!.score).toBe(74);
  });

  it('keeps the derived domain score and level when a facet is held at the 59 boundary', async () => {
    const previous = previousProfile();
    previous.bigFive.facets = previous.bigFive.facets.map((facet) => ({ ...facet, score: 59 }));

    const { runtime } = trendRuntime(previous, {
      cite: (facet) => (facet === 'O1' ? rereadO1() : undefined),
      score: (facet) => (facet === 'O1' ? 100 : 59),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...rereadOptions,
      previousFacetConfirmation: { O1: { counted: [`m:${previousMessageId}`] } },
      previousProfile: previous,
    });

    const domain = result.document.bigFive.domains.find((item) => item.domain === 'O')!;

    // Adopting 100 for O1 would have moved O to 66 and flipped medium → high; holding 59 keeps the
    // domain at 59 and therefore inside the medium band (low < 40 ≤ medium < 60 ≤ high).
    expect(domain.score).toBe(59);
    expect(domain.level).toBe('medium');
  });
});
