import { readFileSync } from 'node:fs';
import path from 'node:path';

import { describe, expect, it } from 'vitest';

const root = path.resolve(import.meta.dirname, '../../../..');
const mobileHtml = readFileSync(path.join(root, 'index.mobile.html'), 'utf8');

describe('index.mobile.html', () => {
  it('uses scheme-aware theme-color and safe area in the PWA shell', () => {
    expect(mobileHtml).toContain(
      '<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover" />',
    );
    expect(mobileHtml).toContain(
      '<meta name="theme-color" content="#f8f8f8" media="(prefers-color-scheme: light)" />',
    );
    expect(mobileHtml).toContain(
      '<meta name="theme-color" content="#1a1b1d" media="(prefers-color-scheme: dark)" />',
    );
    expect(mobileHtml).toContain('color-scheme: light;');
    expect(mobileHtml).toContain('background-color: #f8f8f8;');
    expect(mobileHtml).toContain(
      "var themeColor = resolvedTheme === 'dark' ? '#1a1b1d' : '#f8f8f8';",
    );
  });
});
