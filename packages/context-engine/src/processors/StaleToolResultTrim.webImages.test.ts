import { describe, expect, it } from 'vitest';

import type { PipelineContext } from '../types';
import { StaleToolResultTrimProcessor } from './StaleToolResultTrim';

const createContext = (messages: any[]): PipelineContext => ({
  initialState: { messages: [] },
  isAborted: false,
  messages,
  metadata: {},
});

const toolMessage = (
  identifier: string,
  apiName: string,
  content: string,
  overrides?: Record<string, unknown>,
) => ({
  content,
  id: `tool-${apiName}`,
  plugin: { apiName, identifier },
  role: 'tool',
  tool_call_id: `call-${apiName}`,
  ...overrides,
});

const createProcessor = () =>
  new StaleToolResultTrimProcessor({ keepRecentMessages: 3, minTotalToolChars: 0 });

describe('StaleToolResultTrimProcessor web image fetches', () => {
  const T0 = Date.parse('2026-09-20T08:00:00Z');
  const images = (n: number) =>
    Array.from({ length: n }, (_, i) => ({ mediaType: 'image/png', url: `https://app/f/${i}` }));
  const fetched = (apiName: 'fetchSingleImage' | 'fetchMultiImage', n: number) =>
    toolMessage('lobe-web-browsing', apiName, `Viewed ${n} image(s):`, {
      pluginState: { images: images(n) },
    });
  const history = (
    apiName: 'fetchSingleImage' | 'fetchMultiImage',
    imageCount: number,
    gapMs: number,
  ) => [
    fetched(apiName, imageCount),
    { content: 'filler 1', id: 'f1', role: 'assistant' },
    { content: 'filler 2', id: 'f2', role: 'assistant' },
    { content: 'filler 3', id: 'f3', role: 'assistant' },
    { content: 'done', createdAt: T0, id: 'prev', role: 'assistant' },
    { content: 'next', createdAt: T0 + gapMs, id: 'trigger', role: 'user' },
  ];

  it.each(['fetchSingleImage', 'fetchMultiImage'] as const)(
    'drops old %s images and appends a re-call notice',
    async (apiName) => {
      const result = await createProcessor().process(createContext(history(apiName, 2, 600_000)));

      expect(result.messages[0].content).toBe(
        `Viewed 2 image(s):\n[2 image(s) from this ${apiName} result are no longer attached. Call ${apiName} again if you need to see them.]`,
      );
      expect((result.messages[0] as any).pluginState.images).toBeUndefined();
      expect(result.metadata.staleToolResultTrim?.byRule).toEqual({
        staleMessageImages: 1,
      });
    },
  );

  it('keeps the fetched images inside the recency window', async () => {
    const result = await createProcessor().process(createContext([fetched('fetchSingleImage', 1)]));

    expect((result.messages[0] as any).pluginState.images).toHaveLength(1);
  });
});
