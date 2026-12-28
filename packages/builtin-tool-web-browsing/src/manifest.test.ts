import { expect, it } from 'vitest';

import { WebBrowsingManifest } from './manifest';
import { WebBrowsingApiName } from './types';

it('documents the unified score and authority scales and the -1 unknown meaning', () => {
  const search = WebBrowsingManifest.api.find((api) => api.name === WebBrowsingApiName.search);

  expect(search?.description).toContain(
    'Search results may carry a score and an authority: score 0-3 is relevance (1.5 or above is a high-quality hit) and authority 0-4 is source-site authority (3 or above is highly authoritative); -1 for either means not provided by the search provider, so rely on result order and content instead. When sources conflict, prefer the higher-authority one.',
  );
  expect(search?.description).not.toContain('score (0-3');
});

it('limits web search to 10 calls per operation across rephrased queries', () => {
  const search = WebBrowsingManifest.api.find((api) => api.name === WebBrowsingApiName.search);

  expect(search?.maxCallsPerOperation).toBe(10);
  expect(search?.parameters.additionalProperties).toBe(false);
});

it('exposes 1-based offset paging on crawlSinglePage and forbids extra parameters', () => {
  const crawlSingle = WebBrowsingManifest.api.find(
    (api) => api.name === WebBrowsingApiName.crawlSinglePage,
  );

  expect(crawlSingle?.parameters.additionalProperties).toBe(false);
  expect(crawlSingle?.parameters.properties?.offset).toMatchObject({
    minimum: 1,
    type: 'integer',
  });
});

it('distinguishes temporary cached image links from direct origin links', () => {
  expect(WebBrowsingManifest.systemRole).toContain('DeepSeek links expire in about 7 days');
  expect(WebBrowsingManifest.systemRole).toContain('link directly to origin hosts');
  expect(WebBrowsingManifest.systemRole).toContain('search again if an image fails to load');
});
