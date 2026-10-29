// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { AnspireImpl } from './index';

const createMockResponse = (body: object, ok = true, status = 200, statusText = 'OK') =>
  ({
    ok,
    status,
    statusText,
    json: vi.fn().mockResolvedValue(body),
    text: vi.fn().mockResolvedValue(JSON.stringify(body)),
  }) as unknown as Response;

describe('AnspireImpl', () => {
  let impl: AnspireImpl;

  beforeEach(() => {
    impl = new AnspireImpl();
    vi.stubGlobal('fetch', vi.fn());
    process.env.ANSPIRE_API_KEY = 'test-anspire-key';
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    delete process.env.ANSPIRE_API_KEY;
  });

  describe('query', () => {
    it('should map an 0-1 score to the 0-3 scale and set authority to -1', async () => {
      vi.mocked(fetch).mockResolvedValueOnce(
        createMockResponse({
          results: [
            {
              content: 'Example content',
              score: 0.95,
              title: 'Example Title',
              url: 'https://example.com/page',
            },
          ],
        }),
      );

      const result = await impl.query('test query');

      expect(result.resultNumbers).toBe(1);
      expect(result.results[0]).toMatchObject({
        authority: -1,
        content: 'Example content',
        engines: ['anspire'],
        parsedUrl: 'example.com',
        score: 2.85,
        title: 'Example Title',
        url: 'https://example.com/page',
      });
    });

    it('should map missing score and authority to -1', async () => {
      vi.mocked(fetch).mockResolvedValueOnce(
        createMockResponse({
          results: [
            {
              content: 'No score content',
              title: 'No Score',
              url: 'https://example.com/no-score',
            },
          ],
        }),
      );

      const result = await impl.query('test query');

      expect(result.results[0]).toMatchObject({ authority: -1, score: -1 });
    });
  });
});
