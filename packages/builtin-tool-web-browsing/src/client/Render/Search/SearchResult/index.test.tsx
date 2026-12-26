/**
 * @vitest-environment happy-dom
 */
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import SearchResult from './index';

vi.mock('@/hooks/useIsMobile', () => ({
  useIsMobile: () => false,
}));

vi.mock('@/store/chat', () => ({
  useChatStore: (selector: (state: { openToolUI: () => void; searching: boolean }) => unknown) =>
    selector({ openToolUI: vi.fn(), searching: false }),
}));

vi.mock('@/store/chat/selectors', () => ({
  chatToolSelectors: {
    isSearXNGSearching: () => () => false,
  },
}));

vi.mock('@/store/global', () => ({
  useGlobalStore: (selector: (state: { openInBrowserTab: () => void }) => unknown) =>
    selector({ openInBrowserTab: vi.fn() }),
}));

vi.mock('@/components/WebFavicon', () => ({
  default: () => <span data-testid="favicon" />,
}));

const renderResults = (results: any[]) =>
  render(
    <SearchResult
      args={{ query: 'red fox' }}
      editing={false}
      messageId={'message-1'}
      pluginState={{ costTime: 1, query: 'red fox', resultNumbers: results.length, results }}
      setEditing={vi.fn()}
    />,
  );

describe('SearchResult', () => {
  afterEach(() => cleanup());

  it('keeps the default stretch alignment when the batch contains image results', () => {
    const { container } = renderResults([
      {
        category: 'images',
        content: 'A red fox',
        engines: ['deepseek'],
        thumbnail: 'https://search-image.deepseeksvc.com/fox-thumb.png',
        title: 'Red fox',
        url: 'https://example.com/fox',
      },
      {
        category: 'general',
        content: 'Web result',
        engines: ['deepseek'],
        title: 'Plain web result',
        url: 'https://example.com/plain',
      },
    ]);

    expect(container.firstElementChild?.getAttribute('style')).not.toContain('--lobe-flex-align');
  });

  it('keeps the default alignment for ordinary web search results', () => {
    const { container } = renderResults([
      {
        category: 'general',
        content: 'Web result',
        engines: ['google'],
        title: 'Plain web result',
        url: 'https://example.com/plain',
      },
    ]);

    expect(container.firstElementChild?.getAttribute('style')).not.toContain('--lobe-flex-align');
  });

  it('keeps ShowMore as a direct child with its width intact', () => {
    const results = Array.from({ length: 6 }, (_, index) => ({
      category: index === 0 ? 'images' : 'general',
      content: `Result ${index}`,
      engines: ['deepseek'],
      thumbnail: index === 0 ? 'https://search-image.deepseeksvc.com/fox-thumb.png' : undefined,
      title: `Result ${index}`,
      url: `https://example.com/${index}`,
    }));

    const { container } = renderResults(results);
    const children = container.firstElementChild?.children;

    expect(children).toHaveLength(6);
    expect(children?.[5]?.textContent).toContain('viewMoreResults');
    expect(children?.[5]?.getAttribute('style')).toContain('min-width: 160px');
  });

  it('keeps the image card frame and shows a placeholder when the image fails', () => {
    const { container } = renderResults([
      {
        category: 'images',
        content: 'A red fox',
        engines: ['deepseek'],
        imgSrc: 'https://search-image.deepseeksvc.com/fox.png',
        title: 'Red fox',
        thumbnail: 'https://search-image.deepseeksvc.com/fox-thumb.png',
        url: 'https://example.com/fox',
      },
    ]);

    const image = screen.getByRole('img');
    expect(image.getAttribute('src')).toBe('https://search-image.deepseeksvc.com/fox-thumb.png');

    fireEvent.error(image);

    expect(container.querySelector('img')?.getAttribute('src')).toBe(
      'https://search-image.deepseeksvc.com/fox.png',
    );
    fireEvent.error(container.querySelector('img')!);

    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByTestId('image-result-media')).toBeTruthy();
    expect(screen.getByTestId('image-result-placeholder')).toBeTruthy();
    expect(screen.getByText('Red fox')).toBeTruthy();
    expect(screen.getByRole('link').getAttribute('href')).toBe('https://example.com/fox');
    expect(screen.getByTestId('favicon')).toBeTruthy();
  });

  it('retries with imgSrc after the thumbnail fails, then shows the placeholder', () => {
    const { container } = renderResults([
      {
        category: 'images',
        content: 'A red fox',
        engines: ['deepseek'],
        imgSrc: 'https://search-image.deepseeksvc.com/fox.png',
        title: 'Red fox',
        thumbnail: 'https://search-image.deepseeksvc.com/fox-thumb.png',
        url: 'https://example.com/fox',
      },
    ]);

    fireEvent.error(container.querySelector('img')!);

    const retriedImage = container.querySelector('img');
    expect(retriedImage?.getAttribute('src')).toBe('https://search-image.deepseeksvc.com/fox.png');
    expect(screen.getByTestId('image-result-media')).toBeTruthy();

    fireEvent.error(retriedImage!);

    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByTestId('image-result-media')).toBeTruthy();
    expect(screen.getByTestId('image-result-placeholder')).toBeTruthy();
  });

  it('shows the image placeholder immediately when an image result has no usable image URL', () => {
    const { container } = renderResults([
      {
        category: 'images',
        content: 'No preview',
        engines: ['deepseek'],
        title: 'No preview image',
        url: 'https://example.com/no-preview',
      },
    ]);

    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByTestId('image-result-media')).toBeTruthy();
    expect(screen.getByTestId('image-result-placeholder')).toBeTruthy();
    expect(screen.getByText('No preview image')).toBeTruthy();
    expect(screen.getByRole('link').getAttribute('href')).toBe('https://example.com/no-preview');
  });

  it('keeps ordinary web results as text cards without an image', () => {
    renderResults([
      {
        category: 'general',
        content: 'Web result',
        engines: ['google'],
        title: 'Plain web result',
        url: 'https://example.com/plain',
      },
    ]);

    expect(screen.queryByTestId('image-result-media')).toBeNull();
    expect(screen.queryByTestId('image-result-placeholder')).toBeNull();
    expect(screen.queryByRole('img')).toBeNull();
    expect(screen.getByText('Plain web result')).toBeTruthy();
    expect(screen.getByRole('link').getAttribute('href')).toBe('https://example.com/plain');
  });

  it('does not throw when an image result has an invalid source URL', () => {
    renderResults([
      {
        category: 'images',
        content: 'A red fox',
        engines: ['deepseek'],
        thumbnail: 'https://search-image.deepseeksvc.com/fox-thumb.png',
        title: 'Red fox',
        url: 'not a valid url',
      },
    ]);

    expect(screen.getByRole('img').getAttribute('src')).toBe(
      'https://search-image.deepseeksvc.com/fox-thumb.png',
    );
    expect(screen.getByText('Red fox')).toBeTruthy();
    expect(screen.queryByTestId('favicon')).toBeNull();

    fireEvent.error(screen.getByRole('img'));

    expect(document.querySelector('img')).toBeNull();
    expect(screen.getByTestId('image-result-media')).toBeTruthy();
    expect(screen.getByTestId('image-result-placeholder')).toBeTruthy();
    expect(screen.getByText('Red fox')).toBeTruthy();
    expect(screen.queryByTestId('favicon')).toBeNull();
  });

  it('prefers imageAlt over the source page title for the card title and alt text', () => {
    renderResults([
      {
        category: 'images',
        content: 'A minimal turntable on a wooden table',
        engines: ['deepseek'],
        imageAlt: 'Minimal turntable on a wooden table',
        imgSrc: 'https://search-image.deepseeksvc.com/turntable.png',
        title: 'Exclusive only',
        url: 'https://example.com/turntable',
      },
    ]);

    expect(screen.getByText('Minimal turntable on a wooden table')).toBeTruthy();
    expect(screen.queryByText('Exclusive only')).toBeNull();
    expect(screen.getByRole('img').getAttribute('alt')).toBe('Minimal turntable on a wooden table');
  });
});
