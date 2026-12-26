import type { SearchQuery, UniformSearchResponse } from '@lobechat/types';
import { ActionIcon } from '@lobehub/ui';
import { uniq } from 'es-toolkit/compat';
import { XIcon } from 'lucide-react';
import { memo } from 'react';
import { useTranslation } from 'react-i18next';

import { useChatStore } from '@/store/chat';
import { chatToolSelectors } from '@/store/chat/selectors';

import SearchBar from '../../../components/SearchBar';
import SearchView from './SearchView';

interface SearchQueryViewProps {
  args: SearchQuery;
  editing: boolean;
  messageId: string;
  pluginState?: UniformSearchResponse;
  setEditing: (editing: boolean) => void;
}

const SearchQueryView = memo<SearchQueryViewProps>(
  ({ messageId, args, pluginState, setEditing, editing }) => {
    const loading = useChatStore(chatToolSelectors.isSearXNGSearching(messageId));
    const searchResults = pluginState?.results || [];

    const { t } = useTranslation(['common', 'plugin']);

    const engines = uniq(searchResults.flatMap((result) => result.engines));
    const defaultEngines = engines.length > 0 ? engines : args.searchEngines || [];
    const isImageToImage = Boolean(args?.image);
    const isTextToImage = !isImageToImage && (args?.searchCategories?.includes('images') ?? false);
    const label = isImageToImage
      ? t('builtins.lobe-web-browsing.search.imageToImage', { ns: 'plugin' })
      : isTextToImage
        ? t('builtins.lobe-web-browsing.search.textToImage', { ns: 'plugin' })
        : undefined;
    const placeholderText =
      isImageToImage && !args?.query
        ? t('builtins.lobe-web-browsing.search.byReferenceImage', { ns: 'plugin' })
        : undefined;
    const defaultQuery = args?.query || '';

    return editing ? (
      <SearchBar
        defaultEngines={defaultEngines}
        defaultQuery={defaultQuery}
        messageId={messageId}
        searchAddon={
          <ActionIcon
            icon={XIcon}
            title={t('cancel')}
            variant={'outlined'}
            onClick={() => setEditing(false)}
          />
        }
        onSearch={() => setEditing(false)}
      />
    ) : (
      <SearchView
        defaultEngines={defaultEngines}
        defaultQuery={defaultQuery}
        label={label}
        placeholderText={placeholderText}
        resultsNumber={searchResults.length}
        searching={loading || !pluginState}
        onEditingChange={setEditing}
      />
    );
  },
);

export default SearchQueryView;
