import { isDesktop } from '@lobechat/const';
import { ICON_SIZE } from '@lobechat/const/iconSize';
import { RENDERER_HANDLED_LINK_ATTR } from '@lobechat/desktop-bridge';
import { Block, Flexbox, Text } from '@lobehub/ui';
import { cssVar } from '@lobehub/ui/stylex/cssVar.stylex';
import * as stylex from '@stylexjs/stylex';
import type { MouseEvent } from 'react';
import { memo, useState } from 'react';

import WebFavicon from '@/components/WebFavicon';
import { useGlobalStore } from '@/store/global';

import type { SearchResultItemProps } from './SearchResultItem';
import { getHostname, WebResultCard } from './SearchResultItem';

type ImageLoadState = 'loading' | 'loaded' | 'error';

const styles = stylex.create({
  card: {
    cursor: 'pointer',
    height: '100%',
    padding: '4px',
    color: 'initial',
  },
  media: {
    position: 'relative',
    overflow: 'hidden',
    width: '152px',
    height: '96px',
    borderRadius: '8px',
    backgroundColor: cssVar.colorFillTertiary,
    flexShrink: 0,
  },
  image: {
    display: 'block',
    width: '100%',
    height: '100%',
    objectFit: 'cover',
  },
  placeholder: {
    position: 'absolute',
    top: 0,
    right: 0,
    bottom: 0,
    left: 0,
    backgroundColor: cssVar.colorFillTertiary,
  },
  meta: {
    paddingInline: '4px',
    paddingBottom: '2px',
  },
});

const ImageResultItem = memo<SearchResultItemProps>((props) => {
  const { url, title, thumbnail, imgSrc, style } = props;
  const imageSrc = thumbnail || imgSrc || '';
  const [imageState, setImageState] = useState<{ src: string; status: ImageLoadState }>({
    src: imageSrc,
    status: imageSrc ? 'loading' : 'error',
  });
  const status: ImageLoadState =
    imageState.src === imageSrc ? imageState.status : imageSrc ? 'loading' : 'error';

  const openInBrowserTab = useGlobalStore((s) => s.openInBrowserTab);

  if (status === 'error') return <WebResultCard {...props} />;

  const host = getHostname(url);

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
      href={url}
      rel={'noopener noreferrer'}
      target={'_blank'}
      onClick={handleClick}
    >
      <Block
        clickable
        className={stylex.props(styles.card).className}
        gap={4}
        style={style}
        variant={'outlined'}
      >
        <div className={stylex.props(styles.media).className}>
          {status === 'loading' && (
            <div aria-hidden className={stylex.props(styles.placeholder).className} />
          )}
          <img
            alt={title}
            className={stylex.props(styles.image).className}
            src={imageSrc}
            style={{ opacity: status === 'loaded' ? 1 : 0 }}
            onError={() => setImageState({ src: imageSrc, status: 'error' })}
            onLoad={() => setImageState({ src: imageSrc, status: 'loaded' })}
          />
        </div>
        <Flexbox className={stylex.props(styles.meta).className} gap={2}>
          <Text ellipsis={{ rows: 1 }} style={{ fontSize: 12 }}>
            {title}
          </Text>
          <Flexbox horizontal align={'center'} gap={4}>
            {host && (
              <>
                <WebFavicon size={ICON_SIZE.xs} title={title} url={url} />
                <Text ellipsis style={{ fontSize: 12 }} type={'secondary'}>
                  {host}
                </Text>
              </>
            )}
          </Flexbox>
        </Flexbox>
      </Block>
    </a>
  );
});

export default ImageResultItem;
