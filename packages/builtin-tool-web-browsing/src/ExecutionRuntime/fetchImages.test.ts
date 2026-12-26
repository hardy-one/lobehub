import { describe, expect, it, vi } from 'vitest';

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

  it('dedupes preserving first order and truncates to the first four with a notice', async () => {
    const resolveImages = vi.fn(async (urls: string[]) =>
      urls.map((sourceUrl, index) => ({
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
      ],
    });

    expect(resolveImages).toHaveBeenCalledWith([
      'https://example.com/1.png',
      'https://example.com/2.png',
      'https://example.com/3.png',
      'https://example.com/4.png',
    ]);
    expect(result.success).toBe(true);
    expect(result.content.startsWith('Requested 6 images; viewing the first 4.')).toBe(true);
    expect(result.content).toContain('Viewed 4 image(s):');
    expect(result.content).toContain(
      '[1] https://example.com/1.png -> attached as image (image/png, file file_0)',
    );
    expect(result.content).toContain(
      '[4] https://example.com/4.png -> attached as image (image/png, file file_3)',
    );
    expect(result.content).toContain('in the order listed above');
    expect(result.state).toEqual({
      images: [0, 1, 2, 3].map((index) => ({
        fileId: `file_${index}`,
        mediaType: 'image/png',
        url: `https://app/f/${index}`,
      })),
    });
  });

  it('keeps valid urls when others are invalid and aligns successes with state.images by source URL', async () => {
    const resolveImages = vi.fn(async (urls: string[]) => [
      {
        fileId: 'file_b',
        mediaType: 'image/jpeg',
        sourceUrl: urls[1],
        url: 'https://app/f/b',
      },
      {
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
      '[2] https://example.com/a.png -> attached as image (image/png, file file_a)',
    );
    expect(result.content).toContain(
      '[3] https://user@example.com/b.png -> failed: URLs with embedded credentials are not supported',
    );
    expect(result.content).toContain(
      '[4] https://example.com/b.png -> attached as image (image/jpeg, file file_b)',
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
      '[2] https://example.com/ok.webp -> attached as image (image/webp, file file_ok)',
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

  it('accepts inline fallback images without a fileId', async () => {
    const resolveImages = vi.fn(async (urls: string[]) => [
      {
        mediaType: 'image/png',
        sourceUrl: urls[0],
        url: 'data:image/png;base64,AAA',
      },
    ]);
    const runtime = new WebBrowsingExecutionRuntime({ resolveImages, searchService });

    const result = await runtime.fetchSingleImage({ url: 'https://example.com/a.png' });

    expect(result.success).toBe(true);
    expect(result.content).toContain(
      '[1] https://example.com/a.png -> attached as image (image/png)',
    );
    expect(result.state).toEqual({
      images: [{ mediaType: 'image/png', url: 'data:image/png;base64,AAA' }],
    });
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
