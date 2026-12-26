/**
 * @vitest-environment happy-dom
 */
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import { WebBrowsingApiName } from '../../../types';
import FetchImageInspector from './index';

const renderInspector = (props: Record<string, unknown> = {}) =>
  render(
    <FetchImageInspector
      apiName={WebBrowsingApiName.fetchSingleImage}
      args={{}}
      identifier={'lobe-web-browsing'}
      {...(props as any)}
    />,
  );

describe('FetchImageInspector', () => {
  afterEach(() => cleanup());

  it('shows the single image label and a truncated url summary', () => {
    const url = `https://images.example.com/${'a'.repeat(500)}.png`;
    renderInspector({ args: { url } });

    expect(screen.getByText(/builtins\.lobe-web-browsing\.apiName\.fetchSingleImage/)).toBeTruthy();
    expect(screen.getByText(url)).toBeTruthy();
  });

  it('shows the multi image label and the image count', () => {
    renderInspector({
      apiName: WebBrowsingApiName.fetchMultiImage,
      args: {
        urls: [
          'https://example.com/1.png',
          'https://example.com/2.png',
          'https://example.com/3.png',
        ],
      },
    });

    expect(screen.getByText(/builtins\.lobe-web-browsing\.apiName\.fetchMultiImage/)).toBeTruthy();
    expect(screen.getByText('(3)')).toBeTruthy();
  });

  it('shows the label without a summary while arguments stream in', () => {
    renderInspector({ args: {}, isArgumentsStreaming: true });

    expect(screen.getByText('builtins.lobe-web-browsing.apiName.fetchSingleImage')).toBeTruthy();
  });
});
