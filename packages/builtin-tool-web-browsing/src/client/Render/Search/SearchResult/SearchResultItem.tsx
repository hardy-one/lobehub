import { isDesktop } from '@lobechat/const';
import { ICON_SIZE } from '@lobechat/const/iconSize';
import { RENDERER_HANDLED_LINK_ATTR } from '@lobechat/desktop-bridge';
import type { UniformSearchResult } from '@lobechat/types';
import { Block, Flexbox, Text } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import type { CSSProperties, MouseEvent } from 'react';
import { memo } from 'react';

import WebFavicon from '@/components/WebFavicon';
import { useGlobalStore } from '@/store/global';

const styles = stylex.create({
  link: {
    display: 'flex',
    color: 'initial',
  },
  container: {
    cursor: 'pointer',
    flex: '1',
    height: '100%',
    padding: '8px',
    fontSize: '12px',
    color: 'initial',
  },
});

export type SearchResultItemProps = UniformSearchResult & { style?: CSSProperties };

export const getHostname = (url?: string) => {
  if (!url) return '';

  try {
    return new URL(url).hostname.replace('www.', '');
  } catch {
    return '';
  }
};

export const WebResultCard = memo<SearchResultItemProps>(({ url, title, style }) => {
  const host = getHostname(url);
  const openInBrowserTab = useGlobalStore((s) => s.openInBrowserTab);

  // Only claim the click when this onClick will actually handle it. Otherwise the
  // anchor's default behavior — and the desktop preload's external-link branch —
  // opens the system browser.
  const handlesClick = isDesktop;

  const handleClick = (event: MouseEvent<HTMLAnchorElement>) => {
    if (!handlesClick) return;

    event.preventDefault();
    openInBrowserTab(url);
  };

  return (
    <a
      {...(handlesClick ? { [RENDERER_HANDLED_LINK_ATTR]: 'true' } : {})}
      className={stylex.props(styles.link).className}
      href={url}
      target={'_blank'}
      onClick={handleClick}
    >
      <Block
        clickable
        className={stylex.props(styles.container).className}
        gap={2}
        justify={'space-between'}
        style={style}
        variant={'outlined'}
      >
        <Text ellipsis={{ rows: 2 }}>{title}</Text>
        <Flexbox horizontal align={'center'} gap={4}>
          {host && (
            <>
              <WebFavicon size={ICON_SIZE.xs} title={title} url={url} />
              <Text ellipsis type={'secondary'}>
                {host}
              </Text>
            </>
          )}
        </Flexbox>
      </Block>
    </a>
  );
});

export default WebResultCard;
