// @vitest-environment node
import { expect, it } from 'vitest';

import { sharedPwaWorkboxConfig } from '../sharedRendererConfig';

it('does not precache HTML or fall back to an unprecached navigation shell', () => {
  expect(sharedPwaWorkboxConfig.globPatterns).toEqual(['**/*.{js,css,woff2}']);
  expect(sharedPwaWorkboxConfig.navigateFallback).toBeNull();
});
