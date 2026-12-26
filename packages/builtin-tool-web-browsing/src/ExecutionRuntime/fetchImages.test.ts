import { describe, expect, it, vi } from 'vitest';

import { FETCH_IMAGES_BATCH_SKIPPED_ERROR } from './fetchImages';
import { WebBrowsingExecutionRuntime } from './index';

describe('fetchSingleImage & fetchMultiImage', () => {
  const searchService = { crawlPages: vi.fn(), webSearch: vi.fn() };

  it('rejects malformed arguments and unknown keys before fetching', async () => {
    const resolveImages = vi.fn();
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });

    const cases: Array<[string, unknown, string]> = [
      ['fetchSingleImage', null, 'non-empty "url"'],
      ['fetchSingleImage', {}, 'non-empty "url"'],
      ['fetchSingleImage', { url: '   ' }, 'non-empty "url"'],
      ['fetchSingleImage', { foo: 'x', url: 'https://example.com/a.png' }, 'foo'],
      ['fetchMultiImage', null, 'non-empty "urls"'],
      ['fetchMultiImage', { urls: [] }, 'non-empty "urls"'],
      ['fetchMultiImage', { urls: ['https://example.com/a.png', 1] }, 'non-empty "urls"'],
      ['fetchMultiImage', { extra: 1, urls: ['https://example.com/a.png'] }, 'extra'],
    ];

    for (const [method, args, expected] of cases) {
      const result = await (runtime as any)[method](args);
      expect(result.success).toBe(false);
      expect(result.error).toMatchObject({ kind: 'stop', type: 'InvalidArguments' });
      expect(result.content).toContain(expected);
    }
    expect(resolveImages).not.toHaveBeenCalled();
  });

  it('rejects arguments that are not an object', async () => {
    const resolveImages = vi.fn();
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });

    expect((await runtime.fetchSingleImage('https://example.com/a.png')).success).toBe(false);
    expect((await runtime.fetchMultiImage(['https://example.com/a.png'])).success).toBe(false);
    expect(resolveImages).not.toHaveBeenCalled();
  });

  it('dedupes preserving first order and truncates to CRAWL_MAX_URLS with a notice', async () => {
    const resolveImages = vi.fn(async (urls: string[]) =>
      urls.map((sourceUrl, index) => ({
        bytes: 1024,
        fileId: `file_${index}`,
        mediaType: 'image/png',
        sourceUrl,
        url: `https://app/f/${index}`,
      })),
    );
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });

    const result = await runtime.fetchMultiImage({
      urls: [
        'https://example.com/1.png',
        'https://example.com/1.png',
        'https://example.com/2.png',
        'https://example.com/3.png',
        'https://example.com/4.png',
        'https://example.com/5.png',
        'https://example.com/6.png',
        'https://example.com/7.png',
        'https://example.com/8.png',
        'https://example.com/9.png',
        'https://example.com/10.png',
        'https://example.com/11.png',
        'https://example.com/12.png',
        'https://example.com/13.png',
        'https://example.com/14.png',
      ],
    });

    expect(resolveImages).toHaveBeenCalledWith(
      Array.from({ length: 12 }, (_, index) => `https://example.com/${index + 1}.png`),
    );
    expect(result.success).toBe(true);
    expect(
      result.content.startsWith(
        'Requested 15 image URLs (14 unique); viewing the first 12 unique images.',
      ),
    ).toBe(true);
    expect(result.content).toContain('Viewed 12 image(s):');
    expect(result.content).toContain(
      '[1] https://example.com/1.png -> attached as attached image #1 (image/png, file file_0)',
    );
    expect(result.content).toContain(
      '[12] https://example.com/12.png -> attached as attached image #12 (image/png, file file_11)',
    );
    expect(result.content).not.toContain('https://example.com/13.png');
    expect(result.content).toContain(
      'The attached images are listed in the order of the "attached image #N" markers above.',
    );
    expect(result.state).toEqual({
      images: Array.from({ length: 12 }, (_, index) => ({
        fileId: `file_${index}`,
        mediaType: 'image/png',
        url: `https://app/f/${index}`,
      })),
    });
  });

  it('processes up to CRAWL_MAX_URLS images without a truncation notice', async () => {
    const resolveImages = vi.fn(async (urls: string[]) =>
      urls.map((sourceUrl, index) => ({
        bytes: 1024,
        fileId: `file_${index}`,
        mediaType: 'image/png',
        sourceUrl,
        url: `https://app/f/${index}`,
      })),
    );
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });
    const urls = Array.from({ length: 6 }, (_, index) => `https://example.com/${index + 1}.png`);

    const result = await runtime.fetchMultiImage({ urls });

    expect(resolveImages).toHaveBeenCalledWith(urls);
    expect(result.success).toBe(true);
    expect(result.content.startsWith('Viewed 6 image(s):')).toBe(true);
    expect(result.content).not.toContain('Requested');
    expect(result.state).toEqual({
      images: Array.from({ length: 6 }, (_, index) => ({
        fileId: `file_${index}`,
        mediaType: 'image/png',
        url: `https://app/f/${index}`,
      })),
    });
  });

  it('views all unique images without a truncation notice when duplicates exceed CRAWL_MAX_URLS', async () => {
    const resolveImages = vi.fn(async (urls: string[]) =>
      urls.map((sourceUrl, index) => ({
        bytes: 1024,
        fileId: `file_${index}`,
        mediaType: 'image/png',
        sourceUrl,
        url: `https://app/f/${index}`,
      })),
    );
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });
    const uniqueUrls = [
      'https://example.com/1.png',
      'https://example.com/2.png',
      'https://example.com/3.png',
    ];
    const urls = Array.from({ length: 15 }, (_, index) => uniqueUrls[index % 3]);

    const result = await runtime.fetchMultiImage({ urls });

    expect(resolveImages).toHaveBeenCalledWith(uniqueUrls);
    expect(result.success).toBe(true);
    expect(result.content.startsWith('Viewed 3 image(s):')).toBe(true);
    expect(result.content).not.toContain('Requested');
    expect(result.content).toContain(
      '[1] https://example.com/1.png -> attached as attached image #1',
    );
    expect(result.content).toContain(
      '[3] https://example.com/3.png -> attached as attached image #3',
    );
  });

  it('keeps valid urls when others are invalid and aligns successes with state.images by source URL', async () => {
    const resolveImages = vi.fn(async (urls: string[]) => [
      {
        bytes: 1024,
        fileId: 'file_b',
        mediaType: 'image/jpeg',
        sourceUrl: urls[1],
        url: 'https://app/f/b',
      },
      {
        bytes: 1024,
        fileId: 'file_a',
        mediaType: 'image/png',
        sourceUrl: urls[0],
        url: 'https://app/f/a',
      },
    ]);
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });

    const result = await runtime.fetchMultiImage({
      urls: [
        'ftp://example.com/a.png',
        'https://example.com/a.png',
        'https://user@example.com/b.png',
        'https://example.com/b.png',
      ],
    });

    expect(resolveImages).toHaveBeenCalledWith([
      'https://example.com/a.png',
      'https://example.com/b.png',
    ]);
    expect(result.success).toBe(true);
    expect(result.content).toContain(
      '[1] ftp://example.com/a.png -> failed: only http(s) URLs are supported',
    );
    expect(result.content).toContain(
      '[2] https://example.com/a.png -> attached as attached image #1 (image/png, file file_a)',
    );
    expect(result.content).toContain(
      '[3] https://user@example.com/b.png -> failed: URLs with embedded credentials are not supported',
    );
    expect(result.content).toContain(
      '[4] https://example.com/b.png -> attached as attached image #2 (image/jpeg, file file_b)',
    );
    expect(result.state.images).toEqual([
      { fileId: 'file_a', mediaType: 'image/png', url: 'https://app/f/a' },
      { fileId: 'file_b', mediaType: 'image/jpeg', url: 'https://app/f/b' },
    ]);
  });

  it('returns success: false when no url is valid without calling the resolver', async () => {
    const resolveImages = vi.fn();
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });

    const result = await runtime.fetchSingleImage({ url: 'javascript:alert(1)' });

    expect(result.success).toBe(false);
    expect(result.state).toBeUndefined();
    expect(result.content).toContain('Viewed 0 image(s):');
    expect(result.content).toContain('only http(s) URLs are supported');
    expect(resolveImages).not.toHaveBeenCalled();
  });

  it('degrades to an explicit unsupported message when no resolver is injected', async () => {
    const runtime = new WebBrowsingExecutionRuntime({ searchService });

    const result = await runtime.fetchSingleImage({ url: 'https://example.com/a.png' });

    expect(result.success).toBe(false);
    expect(result.state).toBeUndefined();
    expect(result.content).toContain('Image fetching is not supported');
  });

  it('reports partial resolver failures and omits state when every image fails', async () => {
    const resolveImages = vi.fn(async (urls: string[]) => [
      { error: 'HTTP 404', sourceUrl: urls[0] },
      { fileId: 'file_ok', mediaType: 'image/webp', sourceUrl: urls[1], url: 'https://app/f/ok' },
    ]);
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });

    const partial = await runtime.fetchMultiImage({
      urls: ['https://example.com/missing.png', 'https://example.com/ok.webp'],
    });

    expect(partial.success).toBe(true);
    expect(partial.content).toContain('Viewed 1 image(s):');
    expect(partial.content).toContain('[1] https://example.com/missing.png -> failed: HTTP 404');
    expect(partial.content).toContain(
      '[2] https://example.com/ok.webp -> attached as attached image #1 (image/webp, file file_ok)',
    );
    expect(partial.state).toEqual({
      images: [{ fileId: 'file_ok', mediaType: 'image/webp', url: 'https://app/f/ok' }],
    });

    resolveImages.mockResolvedValueOnce([
      { error: 'unsupported image format', sourceUrl: 'https://example.com/a.png' },
    ]);
    const failed = await runtime.fetchSingleImage({ url: 'https://example.com/a.png' });

    expect(failed.success).toBe(false);
    expect(failed.state).toBeUndefined();
    expect(failed.content).toContain('Viewed 0 image(s):');
    expect(failed.content).toContain('unsupported image format');
  });

  it('rejects inline data URLs instead of persisting base64 in state.images', async () => {
    const resolveImages = vi.fn(async (urls: string[]) => [
      {
        mediaType: 'image/png',
        sourceUrl: urls[0],
        url: 'data:image/png;base64,AAA',
      },
    ]);
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });

    const result = await runtime.fetchSingleImage({ url: 'https://example.com/a.png' });

    expect(result.success).toBe(false);
    expect(result.content).toContain('images must be stored and attached by http(s) URL');
    expect(result.state).toBeUndefined();
  });

  it('renders server-reported batch budget skips without attaching them', async () => {
    const resolveImages = vi.fn(async (urls: string[]) =>
      urls.map((sourceUrl, index) =>
        index === 1
          ? { error: FETCH_IMAGES_BATCH_SKIPPED_ERROR, sourceUrl, url: sourceUrl }
          : {
              bytes: 1024,
              fileId: `file_${index}`,
              mediaType: 'image/png',
              sourceUrl,
              url: `https://app/f/${index}`,
            },
      ),
    );
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });
    const urls = ['https://example.com/0.png', 'https://example.com/1.png'];

    const result = await runtime.fetchMultiImage({ urls });

    expect(result.success).toBe(true);
    expect(result.state).toEqual({
      images: [{ fileId: 'file_0', mediaType: 'image/png', url: 'https://app/f/0' }],
    });
    expect(result.content).toContain(
      `[2] https://example.com/1.png -> ${FETCH_IMAGES_BATCH_SKIPPED_ERROR}`,
    );
    expect(result.content).toContain('Some images were skipped');
  });

  it('accounts for stored remote image byte sizes when budgeting a batch', async () => {
    const imageBase64Bytes = 4 * 1024 * 1024;
    const resolveImages = vi.fn(async (urls: string[]) =>
      urls.map((sourceUrl, index) => ({
        bytes: imageBase64Bytes,
        fileId: `file_${index}`,
        mediaType: 'image/png',
        sourceUrl,
        url: `https://app/f/${index}`,
      })),
    );
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });
    const urls = Array.from({ length: 5 }, (_, index) => `https://example.com/${index}.png`);

    const result = await runtime.fetchMultiImage({ urls });

    expect(result.state.images).toHaveLength(4);
    expect(result.content).toContain('Viewed 4 image(s):');
    expect(result.content).toContain(
      '[4] https://example.com/3.png -> attached as attached image #4 (image/png, file file_3)',
    );
    expect(result.content).toContain(
      '[5] https://example.com/4.png -> skipped: batch size budget exceeded (16 MB total); try fetching fewer or smaller images',
    );
  });

  it('handles a resolver throwing without leaking an uncaught error', async () => {
    const resolveImages = vi.fn().mockRejectedValue(new Error('network down'));
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });

    const result = await runtime.fetchSingleImage({ url: 'https://example.com/a.png' });

    expect(result.success).toBe(false);
    expect(result.state).toBeUndefined();
    expect(result.content).toContain('failed: network down');
  });
});
