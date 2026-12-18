'use client';

import { ICON_SIZE } from '@lobechat/const/iconSize';
import { Button, Empty, Skeleton, Tag, Text } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { HistoryIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { PersonalityHistoryItem } from '../contract';
import { styles } from '../style';
import type { PersonalityLoadStatus } from '../usePersonality';
import { formatDateTime } from '../useTraitDescriptor';

interface HistoryTimelineProps {
  activeId: string | null;
  currentVersion: number;
  items: PersonalityHistoryItem[];
  onRetry: () => void;
  onSelect: (id: string) => void;
  status: PersonalityLoadStatus;
}

const HistoryTimeline = ({
  activeId,
  currentVersion,
  items,
  onRetry,
  onSelect,
  status,
}: HistoryTimelineProps) => {
  const { t } = useTranslation('memory');

  return (
    <aside
      aria-label={t('personality.timeline.title')}
      className={stylex.props(styles.aside).className}
    >
      <div style={{ alignItems: 'center', display: 'flex', justifyContent: 'space-between' }}>
        <h3 className={stylex.props(styles.title).className}>{t('personality.timeline.title')}</h3>
      </div>

      {status === 'loading' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
          {[0, 1, 2].map((index) => (
            <Skeleton height={62} key={index} radius={8} width={'100%'} />
          ))}
        </div>
      )}

      {status === 'error' && (
        <div className={stylex.props(styles.panelBox).className}>
          <Text fontSize={13} type={'danger'}>
            {t('personality.timeline.loadError')}
          </Text>
          <Button size={'small'} onClick={onRetry}>
            {t('personality.timeline.retry')}
          </Button>
        </div>
      )}

      {status === 'ready' && items.length === 0 && (
        <Empty icon={<HistoryIcon size={ICON_SIZE.xl} />} title={t('personality.timeline.empty')} />
      )}

      {status === 'ready' &&
        items.map((item) => {
          const version = item.nextVersion ?? (item.previousVersion ?? 0) + 1;
          const isCurrent = version === currentVersion;
          const active = item.id === activeId;
          return (
            <button
              aria-current={isCurrent ? 'true' : undefined}
              key={item.id}
              type={'button'}
              className={
                stylex.props(styles.historyItem, active && styles.historyItemActive).className
              }
              onClick={() => onSelect(item.id)}
            >
              <div
                style={{ alignItems: 'center', display: 'flex', justifyContent: 'space-between' }}
              >
                <Text strong>{t('personality.timeline.item', { version })}</Text>
                {isCurrent && (
                  <Tag color={'green'} size={'small'}>
                    {t('personality.timeline.current')}
                  </Tag>
                )}
              </div>
              <Text fontSize={12} type={'secondary'}>
                {formatDateTime(item.createdAt, 'YYYY-MM-DD HH:mm')}
              </Text>
              {item.document?.mbti?.type ? (
                <Text fontSize={12} type={'secondary'}>
                  {t('personality.history.type', { type: item.document.mbti.type })}
                </Text>
              ) : null}
              <Text fontSize={12} type={'secondary'}>
                {item.editedBy === 'user'
                  ? t('personality.history.byUser')
                  : t('personality.history.bySystem')}
                {' · '}
                {t('personality.history.sources', { count: item.sourceIds.length })}
              </Text>
            </button>
          );
        })}
    </aside>
  );
};

export default HistoryTimeline;
