/**
 * @vitest-environment happy-dom
 */
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import SearchQueryView from './index';

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key.split('.').at(-1) || key }),
}));

vi.mock('@/hooks/useIsMobile', () => ({
  useIsMobile: () => false,
}));

vi.mock('@/store/chat', () => ({
  useChatStore: (selector: (state: { searching: boolean }) => unknown) =>
    selector({ searching: false }),
}));

vi.mock('@/store/chat/selectors', () => ({
  chatToolSelectors: {
    isSearXNGSearching: () => () => false,
  },
}));

vi.mock('../../../components/EngineAvatar', () => ({
  EngineAvatar: () => null,
  EngineAvatarGroup: () => <span data-testid="engines" />,
}));

const renderQuery = (args: any, editing = false) =>
  render(
    <SearchQueryView
      args={args}
      editing={editing}
      messageId={'message-1'}
      pluginState={{ costTime: 1, query: '', resultNumbers: 0, results: [] }}
      setEditing={vi.fn()}
    />,
  );

describe('SearchQueryView', () => {
  afterEach(() => cleanup());

  it('labels image-to-image search and shows a placeholder when the query is empty', () => {
    renderQuery({ image: { url: 'https://example.com/ref.png' } });

    expect(screen.getByText('imageToImage: byReferenceImage')).toBeTruthy();
  });

  it('labels text-to-image search and keeps the query', () => {
    renderQuery({ query: 'red fox', searchCategories: ['images'] });

    expect(screen.getByText('textToImage: red fox')).toBeTruthy();
  });

  it('renders only the query for ordinary web search without a label prefix', () => {
    const { container } = renderQuery({ query: 'plain search term' });
    const queryElement = container.querySelector('.anticon + span');

    expect(queryElement).toBeTruthy();
    expect(queryElement?.textContent).toBe('plain search term');
    expect(screen.queryByText(/search:/i)).toBeNull();
  });

  it('renders empty text for ordinary web search without a query', () => {
    const { container } = renderQuery({});
    const queryElement = container.querySelector('.anticon + span');

    expect(queryElement).toBeTruthy();
    expect(queryElement?.textContent).toBe('');
  });
});
