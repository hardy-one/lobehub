'use client';

import { Button, Drawer, Skeleton, Text } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { Undo2Icon } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { PersonalityHistoryDetail } from '../contract';
import { CLARITY_KEYS, DIMENSION_KEYS, DIMENSION_POLE_KEYS } from '../i18nKeys';
import { getDimensionJudgements, getMbtiDimensions, getPendingDimensions } from '../model';
import { styles } from '../style';
import { formatDateTime } from '../useTraitDescriptor';

export type HistoryDetailStatus = 'error' | 'idle' | 'loading' | 'ready';

interface HistoryDetailDrawerProps {
  currentVersion: number;
  detail: PersonalityHistoryDetail | null;
  isRollingBack: boolean;
  onClose: () => void;
  onRetry: () => void;
  onRollback: (version: number) => void;
  open: boolean;
  status: HistoryDetailStatus;
}

const renderValue = (value: unknown) => {
  if (value === null || value === undefined) return '—';
  if (typeof value === 'string') return value;
  if (typeof value === 'number' || typeof value === 'boolean') return String(value);
  return JSON.stringify(value);
};

const HistoryDetailDrawer = ({
  currentVersion,
  detail,
  isRollingBack,
  onClose,
  onRetry,
  onRollback,
  open,
  status,
}: HistoryDetailDrawerProps) => {
  const { t } = useTranslation('memory');
  const version = detail?.nextVersion ?? currentVersion;
  const canRollback = Boolean(detail) && version !== currentVersion;
  const pending = detail ? getPendingDimensions(detail.metadataState) : [];
  const dimensions = detail ? getMbtiDimensions(detail.document) : null;
  /** A revision written by the ledger chain carries one; earlier revisions have no readings left. */
  const hasLedger = detail ? Object.hasOwn(detail.metadata ?? {}, 'evidenceLedger') : false;

  return (
    <Drawer
      open={open}
      placement={'right'}
      title={t('personality.history.title', { version })}
      width={560}
      footer={
        canRollback ? (
          <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
            <Button
              danger
              icon={<Undo2Icon />}
              loading={isRollingBack}
              variant={'outline'}
              onClick={() => onRollback(version)}
            >
              {t('personality.history.rollback')}
            </Button>
          </div>
        ) : null
      }
      onClose={onClose}
    >
      {status === 'loading' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <Skeleton height={22} radius={6} width={'40%'} />
          <Skeleton height={94} radius={8} width={'100%'} />
          <Skeleton height={140} radius={8} width={'100%'} />
        </div>
      )}

      {status === 'error' && (
        <div className={stylex.props(styles.panelBox).className}>
          <Text type={'danger'}>{t('personality.history.loadError')}</Text>
          <Button size={'small'} onClick={onRetry}>
            {t('personality.history.retry')}
          </Button>
        </div>
      )}

      {status === 'ready' && detail && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 18 }}>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
            <Text fontSize={12} type={'secondary'}>
              {formatDateTime(detail.createdAt)}
            </Text>
            <Text fontSize={12} type={'secondary'}>
              {detail.editedBy === 'user'
                ? t('personality.history.byUser')
                : t('personality.history.bySystem')}
            </Text>
            <Text fontSize={12} type={'secondary'}>
              {t('personality.history.sources', { count: detail.sourceIds.length })}
            </Text>
          </div>

          {detail.reasoning && (
            <div>
              <Text fontSize={12} type={'secondary'}>
                {t('personality.history.reasoning')}
              </Text>
              <Text style={{ display: 'block', lineHeight: 1.6, marginBlockStart: 4 }}>
                {detail.reasoning}
              </Text>
            </div>
          )}

          <div>
            <Text strong>{t('personality.history.diff')}</Text>
            {detail.diff && detail.diff.length > 0 ? (
              <div>
                {detail.diff.map((entry) => (
                  <div className={stylex.props(styles.diffRow).className} key={entry.path}>
                    <Text code fontSize={12}>
                      {entry.path}
                    </Text>
                    <div className={stylex.props(styles.diffValue).className}>
                      {renderValue(entry.before)} → {renderValue(entry.after)}
                    </div>
                  </div>
                ))}
              </div>
            ) : (
              <Text
                fontSize={13}
                style={{ display: 'block', marginBlockStart: 6 }}
                type={'secondary'}
              >
                {t('personality.history.diffEmpty')}
              </Text>
            )}
          </div>

          <div>
            <Text strong>{t('personality.history.document')}</Text>
            <div
              className={stylex.props(styles.panelBox).className}
              style={{ marginBlockStart: 8 }}
            >
              {hasLedger ? (
                <>
                  <div style={{ alignItems: 'baseline', display: 'flex', gap: 10 }}>
                    <Text strong style={{ fontSize: 22 }}>
                      {detail.document.mbti.type}
                    </Text>
                    <Text fontSize={12} type={'secondary'}>
                      {getDimensionJudgements(detail.document)
                        .map((item) => (item.lean === 'undetermined' ? 'X' : item.lean))
                        .join(' · ')}
                    </Text>
                  </div>
                  {pending.length > 0 && (
                    <Text fontSize={12} style={{ lineHeight: 1.6 }} type={'secondary'}>
                      {t('personality.pending.notice', {
                        dimensions: pending.map((key) => t(DIMENSION_POLE_KEYS[key])).join(' / '),
                      })}
                    </Text>
                  )}
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
                    {dimensions &&
                      (Object.keys(dimensions) as Array<keyof typeof dimensions>).map((key) => (
                        <Text fontSize={12} key={key} type={'secondary'}>
                          {t(DIMENSION_KEYS[key])}: {t(CLARITY_KEYS[dimensions[key].clarity])}
                        </Text>
                      ))}
                  </div>
                  <Text fontSize={13} style={{ lineHeight: 1.6 }} type={'secondary'}>
                    {t('personality.history.ledgerReading')}
                  </Text>
                </>
              ) : (
                <Text fontSize={13} style={{ lineHeight: 1.6 }} type={'secondary'}>
                  {t('personality.history.legacyReading')}
                </Text>
              )}
            </div>
          </div>
        </div>
      )}
    </Drawer>
  );
};

export default HistoryDetailDrawer;
