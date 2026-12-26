// @vitest-environment node
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import {
  createWebImageResolver,
  MAX_WEB_IMAGE_BYTES,
  sniffImageMediaType,
  webImageKey,
} from '../storeWebImages';

const uploadFromBuffer = vi.hoisted(() => vi.fn());
const fetchMock = vi.hoisted(() => vi.fn());

vi.mock('@lobechat/ssrf-safe-fetch', () => ({ ssrfSafeFetch: fetchMock }));

vi.mock('@/server/services/file', () => ({
  FileService: vi.fn().mockImplementation(function () {
    return { uploadFromBuffer };
  }),
}));

vi.mock('../resolveWorkspaceScope', () => ({
  resolveContentWorkspaceId: vi.fn().mockResolvedValue('ws_1'),
}));

const PNG_MAGIC = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
const jpeg = Buffer.concat([Buffer.from([0xff, 0xd8, 0xff, 0xe0]), Buffer.alloc(16)]);
const png = Buffer.concat([PNG_MAGIC, Buffer.alloc(16)]);
const webp = Buffer.concat([
  Buffer.from('RIFF'),
  Buffer.alloc(4),
  Buffer.from('WEBP'),
  Buffer.alloc(8),
]);
const gif = Buffer.concat([Buffer.from('GIF89a'), Buffer.alloc(16)]);
const html = Buffer.from('<!doctype html><html><body>error</body></html>');
const svg = Buffer.from('<svg xmlns="http://www.w3.org/2000/svg"></svg>');
const avif = Buffer.concat([
  Buffer.from([0, 0, 0, 0x1c]),
  Buffer.from('ftypavif'),
  Buffer.alloc(8),
]);

const imageResponse = (buffer: Buffer, contentType = 'image/png', contentLength?: number) =>
  new Response(new Uint8Array(buffer), {
    headers: {
      'content-length': String(contentLength ?? buffer.length),
      'content-type': contentType,
    },
  });

describe('sniffImageMediaType', () => {
  it('recognizes JPEG, PNG, WebP, and GIF by magic bytes', () => {
    expect(sniffImageMediaType(jpeg)).toBe('image/jpeg');
    expect(sniffImageMediaType(png)).toBe('image/png');
    expect(sniffImageMediaType(webp)).toBe('image/webp');
    expect(sniffImageMediaType(gif)).toBe('image/gif');
  });

  it('rejects HTML, SVG, AVIF, and empty buffers', () => {
    expect(sniffImageMediaType(html)).toBeUndefined();
    expect(sniffImageMediaType(svg)).toBeUndefined();
    expect(sniffImageMediaType(avif)).toBeUndefined();
    expect(sniffImageMediaType(Buffer.alloc(0))).toBeUndefined();
  });
});

describe('webImageKey', () => {
  it('uses a URL hash without leaking query parameters', () => {
    const key = webImageKey(
      'https://images.example.com/a/path.png?token=secret&signature=xyz',
      'image/png',
      new Date('2026-12-26T08:00:00Z'),
    );

    expect(key).toMatch(/^files\/2026-12-26\/web-image-[\da-f]{12}\.png$/);
    expect(key).not.toContain('token');
    expect(key).not.toContain('secret');
    expect(
      webImageKey(
        'https://images.example.com/a/path.png?other=1',
        'image/png',
        new Date('2026-12-26T08:00:00Z'),
      ),
    ).toBe(key);
  });
});

describe('createWebImageResolver', () => {
  beforeEach(() => {
    uploadFromBuffer.mockResolvedValue({
      fileId: 'file_1',
      key: 'files/key',
      url: 'https://app/f/file_1',
    });
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('accepts an octet-stream response when the magic bytes are a supported image', async () => {
    fetchMock.mockResolvedValue(imageResponse(png, 'application/octet-stream'));
    const resolve = createWebImageResolver({});

    const [result] = await resolve(['https://images.example.com/a.png']);

    expect(result).toMatchObject({
      mediaType: 'image/png',
      sourceUrl: 'https://images.example.com/a.png',
    });
    expect(result.url).toMatch(/^data:image\/png;base64,/);
    expect(result.error).toBeUndefined();
    expect(fetchMock).toHaveBeenCalledWith(
      'https://images.example.com/a.png',
      { signal: expect.any(AbortSignal) },
      { maxContentLength: MAX_WEB_IMAGE_BYTES + 1 },
    );
  });

  it('uploads with a stable key and message ref when a database user is available', async () => {
    fetchMock.mockResolvedValue(imageResponse(jpeg, 'image/jpeg'));
    const resolve = createWebImageResolver({ serverDB: {} as any, userId: 'user_1' });

    const [result] = await resolve(['https://images.example.com/a.jpg?token=secret']);

    expect(result).toEqual({
      fileId: 'file_1',
      mediaType: 'image/jpeg',
      sourceUrl: 'https://images.example.com/a.jpg?token=secret',
      url: 'https://app/f/file_1',
    });
    const [buffer, mediaType, key, beforeRecord, options] = uploadFromBuffer.mock.calls[0];
    expect(buffer).toBeInstanceOf(Buffer);
    expect(mediaType).toBe('image/jpeg');
    expect(key).toMatch(/^files\/\d{4}-\d{2}-\d{2}\/web-image-[\da-f]{12}\.jpg$/);
    expect(key).not.toContain('token');
    expect(beforeRecord).toBeUndefined();
    expect(options).toEqual({ ref: { type: 'message' } });
  });

  it('rejects unsupported formats even when the Content-Type claims an image', async () => {
    for (const body of [html, svg, avif]) {
      fetchMock.mockResolvedValueOnce(imageResponse(body, 'image/png'));
      const resolve = createWebImageResolver({});
      const [result] = await resolve(['https://images.example.com/not-image']);

      expect(result.error).toContain('unsupported image format');
      expect(result.url).toBeUndefined();
    }
    expect(uploadFromBuffer).not.toHaveBeenCalled();
  });

  it('rejects images over the size limit', async () => {
    fetchMock.mockResolvedValue(imageResponse(png, 'image/png', MAX_WEB_IMAGE_BYTES + 1));
    const resolve = createWebImageResolver({ serverDB: {} as any, userId: 'user_1' });

    const [result] = await resolve(['https://images.example.com/large.png']);

    expect(result.error).toContain('download limit');
    expect(uploadFromBuffer).not.toHaveBeenCalled();
  });

  it('reports HTTP errors without throwing', async () => {
    fetchMock.mockResolvedValue(new Response('missing', { status: 404 }));
    const resolve = createWebImageResolver({});

    const [result] = await resolve(['https://images.example.com/missing.png']);

    expect(result.error).toBe('HTTP 404');
  });

  it('keeps partial results when one image fails', async () => {
    fetchMock
      .mockRejectedValueOnce(new Error('network down'))
      .mockResolvedValueOnce(imageResponse(webp, 'image/webp'));
    const resolve = createWebImageResolver({});

    const results = await resolve([
      'https://images.example.com/fail.webp',
      'https://images.example.com/ok.webp',
    ]);

    expect(results).toEqual([
      { error: 'network down', sourceUrl: 'https://images.example.com/fail.webp' },
      {
        mediaType: 'image/webp',
        sourceUrl: 'https://images.example.com/ok.webp',
        url: expect.stringMatching(/^data:image\/webp;base64,/),
      },
    ]);
  });

  it('refuses image fetching for share visitors', async () => {
    const resolve = createWebImageResolver({
      agentShareVisitor: { shareId: 'share_1' },
      serverDB: {} as any,
      userId: 'owner_1',
    });

    const [result] = await resolve(['https://images.example.com/a.png']);

    expect(result.error).toContain('unavailable for share visitors');
    expect(fetchMock).not.toHaveBeenCalled();
    expect(uploadFromBuffer).not.toHaveBeenCalled();
  });
});
