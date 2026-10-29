import { describe, expect, it } from 'vitest';

import seoRoutes, { renderRobotsTxt } from './seoRoutes';

describe('renderRobotsTxt', () => {
  it('serializes the rules the way Next.js wrote robots.txt', () => {
    const text = renderRobotsTxt('https://app.example.com');

    expect(
      text.startsWith(
        'User-Agent: Facebot\nUser-Agent: facebookexternalhit\nAllow: /marketplace/*\n\n',
      ),
    ).toBe(true);
    expect(text).toContain(
      'User-Agent: *\nAllow: /\nAllow: /share/t/\nAllow: /share/page/\nAllow: /share/artifact/\nAllow: /share/file/\nDisallow: /api/*',
    );
    expect(text).toContain('Disallow: /a/*\n\nHost: https://app.example.com\n');
  });
});

describe('seoRoutes', () => {
  it('serves robots.txt as text with a day of caching', async () => {
    const response = await seoRoutes.request('/robots.txt');

    expect(response.headers.get('content-type')).toMatch(/^text\/plain/);
    expect(response.headers.get('cache-control')).toBe('public, max-age=86400');
    expect(await response.text()).toContain('Disallow: /signin');
  });

  it('serves the web app manifest', async () => {
    const response = await seoRoutes.request('/manifest.webmanifest');

    expect(response.headers.get('content-type')).toBe('application/manifest+json');
    const manifest = await response.json();
    expect(manifest).toMatchObject({ display: 'standalone', start_url: '/' });
    expect(manifest.icons).toHaveLength(2);
    expect(
      manifest.icons?.map(({ purpose, sizes }: { purpose: string; sizes: string }) => ({
        purpose,
        sizes,
      })),
    ).toEqual([
      { purpose: 'any', sizes: '192x192' },
      { purpose: 'any', sizes: '512x512' },
    ]);
    expect(manifest.color_scheme_dark).toEqual({
      background_color: '#1a1b1d',
      theme_color: '#1a1b1d',
    });
  });
});
