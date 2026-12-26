'use client';

import type { BuiltinInspectorProps } from '@lobechat/types';
import { cx } from '@lobehub/ui';
import { cssVar } from '@lobehub/ui/stylex/cssVar.stylex';
import * as stylex from '@stylexjs/stylex';
import { ImageIcon } from 'lucide-react';
import { memo } from 'react';
import { useTranslation } from 'react-i18next';

import { highlightTextStyles, inspectorTextStyles, shinyTextStyles } from '@/styles';

import { WebBrowsingApiName } from '../../../types';

const styles = stylex.create({
  icon: {
    color: cssVar.colorTextDescription,
    flexShrink: 0,
  },
  summary: {
    overflow: 'hidden',
    display: 'inline-block',
    maxWidth: '320px',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
  },
});

interface FetchImageArgs {
  url?: string;
  urls?: string[];
}

export const FetchImageInspector = memo<BuiltinInspectorProps<FetchImageArgs>>(
  ({ apiName, args, partialArgs, isArgumentsStreaming }) => {
    const { t } = useTranslation('plugin');
    const isMulti = apiName === WebBrowsingApiName.fetchMultiImage;
    const label = t(
      isMulti
        ? 'builtins.lobe-web-browsing.apiName.fetchMultiImage'
        : 'builtins.lobe-web-browsing.apiName.fetchSingleImage',
    );

    const url = args?.url || partialArgs?.url;
    const urls = args?.urls ?? partialArgs?.urls;
    const hasSummary = isMulti ? Boolean(urls?.length) : Boolean(url);

    return (
      <div className={inspectorTextStyles.root} style={{ flexWrap: 'wrap', gap: 4 }}>
        <ImageIcon className={stylex.props(styles.icon).className} size={'1em'} />
        <span className={cx(isArgumentsStreaming && shinyTextStyles.shinyText)}>
          {label}
          {hasSummary ? ':' : ''}
        </span>
        {hasSummary && isMulti && (
          <span className={highlightTextStyles.gold}>({urls!.length})</span>
        )}
        {hasSummary && !isMulti && (
          <span className={cx(highlightTextStyles.gold, stylex.props(styles.summary).className)}>
            {url}
          </span>
        )}
      </div>
    );
  },
);

FetchImageInspector.displayName = 'FetchImageInspector';

export default FetchImageInspector;
