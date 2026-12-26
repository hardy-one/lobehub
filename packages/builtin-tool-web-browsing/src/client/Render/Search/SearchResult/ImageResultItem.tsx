import { isDesktop } from '@lobechat/const';
import { ICON_SIZE } from '@lobechat/const/iconSize';
import { RENDERER_HANDLED_LINK_ATTR } from '@lobechat/desktop-bridge';
import { Block, Flexbox, Text } from '@lobehub/ui';
import { cssVar } from '@lobehub/ui/stylex/cssVar.stylex';
import * as stylex from '@stylexjs/stylex';
import { ImageOffIcon } from 'lucide-react';
import type { MouseEvent } from 'react';
import { memo, useMemo, useState } from 'react';

import WebFavicon from '@/components/WebFavicon';
import { useGlobalStore } from '@/store/global';

import type { SearchResultItemProps } from './SearchResultItem';
import { getHostname } from './SearchResultItem';

type ImageLoadState = 'loading' | 'loaded' | 'error';

const styles = stylex.create({
  link: {
    display: 'flex',
    color: 'initial',
  },
  card: {
    cursor: 'pointer',
    flex: '1',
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
  fallback: {
    position: 'absolute',
    top: 0,
    right: 0,
    bottom: 0,
    left: 0,
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: cssVar.colorFillSecondary,
    color: cssVar.colorTextQuaternary,
  },
  meta: {
    minWidth: 0,
    paddingInline: '4px',
    paddingBottom: '2px',
  },
  host: {
    height: '18px',
  },
});

const getImageSources = (thumbnail?: string, imgSrc?: string) => {
  const sources: string[] = [];

  if (thumbnail) sources.push(thumbnail);
  if (imgSrc && imgSrc !== thumbnail) sources.push(imgSrc);

  return sources;
};

const ImageResultItem = memo<SearchResultItemProps>((props) => {
  const { url, title, imageAlt, thumbnail, imgSrc, style } = props;
  const displayTitle = imageAlt || title;
  const sources = useMemo(() => getImageSources(thumbnail, imgSrc), [thumbnail, imgSrc]);
  const primarySrc = sources[0] ?? '';
  const [attempt, setAttempt] = useState<{
    index: number;
    src: string;
    status: ImageLoadState;
  }>(() => ({
    index: 0,
    src: primarySrc,
    status: primarySrc ? 'loading' : 'error',
  }));

  const isCurrentAttempt = sources[attempt.index] === attempt.src;
  const attemptIndex = isCurrentAttempt ? attempt.index : 0;
  const currentSrc = sources[attemptIndex] ?? '';
  const status: ImageLoadState = currentSrc
    ? isCurrentAttempt
      ? attempt.status
      : 'loading'
    : 'error';

  const openInBrowserTab = useGlobalStore((s) => s.openInBrowserTab);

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

  const handleLoad = () => {
    if (!currentSrc) return;

    setAttempt({ index: attemptIndex, src: currentSrc, status: 'loaded' });
  };

  const handleError = () => {
    if (!currentSrc) return;

    const nextIndex = attemptIndex + 1;
    const nextSrc = sources[nextIndex];

    if (nextSrc) {
      setAttempt({ index: nextIndex, src: nextSrc, status: 'loading' });
      return;
    }

    setAttempt({ index: attemptIndex, src: currentSrc, status: 'error' });
  };

  return (
    <a
      {...(handlesClick ? { [RENDERER_HANDLED_LINK_ATTR]: 'true' } : {})}
      className={stylex.props(styles.link).className}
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
        <div className={stylex.props(styles.media).className} data-testid={'image-result-media'}>
          {status === 'error' ? (
            <div
              aria-label={displayTitle}
              className={stylex.props(styles.fallback).className}
              data-testid={'image-result-placeholder'}
              role={'img'}
            >
              <ImageOffIcon aria-hidden size={ICON_SIZE.xxl} strokeWidth={1.5} />
            </div>
          ) : (
            <>
              {status === 'loading' && (
                <div aria-hidden className={stylex.props(styles.placeholder).className} />
              )}
              <img
                alt={displayTitle}
                className={stylex.props(styles.image).className}
                key={currentSrc}
                src={currentSrc}
                style={{ opacity: status === 'loaded' ? 1 : 0 }}
                onError={handleError}
                onLoad={handleLoad}
              />
            </>
          )}
        </div>
        <Flexbox className={stylex.props(styles.meta).className} gap={2}>
          <Text ellipsis={{ rows: 1 }} style={{ fontSize: 12 }}>
            {displayTitle}
          </Text>
          <Flexbox
            horizontal
            align={'center'}
            className={stylex.props(styles.host).className}
            gap={4}
          >
            {host && (
              <>
                <WebFavicon size={ICON_SIZE.xs} title={title} url={url} />
                <Text
                  ellipsis={{ rows: 1 }}
                  style={{ fontSize: 12, lineHeight: '18px' }}
                  type={'secondary'}
                >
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
