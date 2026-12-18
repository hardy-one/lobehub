'use client';

import type { UserPersonalityDocument } from '@lobechat/types';
import { ActionIcon, confirmModal, Flexbox, Icon, toast } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { RefreshCwIcon } from 'lucide-react';
import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';

import NavHeader from '@/features/NavHeader';
import WideScreenContainer from '@/features/WideScreenContainer';
import WideScreenButton from '@/features/WideScreenContainer/WideScreenButton';

import BigFiveView from './components/BigFiveView';
import EvidenceDrawer from './components/EvidenceDrawer';
import HistoryDetailDrawer from './components/HistoryDetailDrawer';
import HistoryTimeline from './components/HistoryTimeline';
import MbtiView from './components/MbtiView';
import {
  PersonalityEmpty,
  PersonalityError,
  PersonalitySkeleton,
} from './components/PersonalityState';
import ProfileHeader from './components/ProfileHeader';
import ViewTabs, { type PersonalityView } from './components/ViewTabs';
import type { TraitSelection } from './model';
import { styles } from './style';
import { usePersonality } from './usePersonality';

const PersonalityPage = () => {
  const { t } = useTranslation('memory');
  const {
    activeHistoryId,
    closeHistory,
    deleteProfile,
    detail: historyDetail,
    detailStatus,
    error,
    history,
    historyStatus,
    isRefreshing,
    isDeleting,
    isRollingBack,
    openHistory,
    profile,
    refresh,
    retry,
    retryDetail,
    retryHistory,
    rollback,
    status,
  } = usePersonality();

  const [view, setView] = useState<PersonalityView>('mbti');
  const [selection, setSelection] = useState<TraitSelection | null>(null);

  const handleRollback = useCallback(
    (version: number) => {
      confirmModal({
        cancelText: t('cancel', { ns: 'common' }),
        content: t('personality.history.rollbackConfirm'),
        okText: t('personality.history.rollbackOk'),
        title: t('personality.history.rollbackConfirmTitle', { version }),
        onOk: async () => {
          try {
            const nextVersion = await rollback(version);
            closeHistory();
            toast.success(t('personality.history.rollbackSuccess', { version: nextVersion }));
          } catch {
            toast.error(t('personality.history.rollbackError'));
          }
        },
      });
    },
    [closeHistory, rollback, t],
  );

  const handleRefresh = useCallback(async () => {
    try {
      await refresh();
      toast.success(t('personality.refreshed'));
    } catch {
      toast.error(t('personality.error.refresh'));
    }
  }, [refresh, t]);

  const document: UserPersonalityDocument | null = profile?.document ?? null;

  return (
    <Flexbox flex={1} height={'100%'} width={'100%'}>
      <NavHeader
        right={
          <div style={{ alignItems: 'center', display: 'flex', gap: 4 }}>
            <ActionIcon
              aria-label={t('personality.refresh')}
              icon={<Icon icon={RefreshCwIcon} />}
              loading={isRefreshing}
              title={t('personality.refresh')}
              onClick={handleRefresh}
            />
            <WideScreenButton />
          </div>
        }
      />

      <div className={stylex.props(styles.page).className}>
        {status === 'loading' && <PersonalitySkeleton />}
        {status === 'error' && <PersonalityError error={error} onRetry={() => void retry()} />}
        {status === 'ready' && !profile && <PersonalityEmpty />}
        {status === 'ready' && profile && (
          <WideScreenContainer gap={24} paddingBlock={28} style={{ paddingBottom: 96 }}>
            <ProfileHeader isDeleting={isDeleting} profile={profile} onDelete={deleteProfile} />
            <div className={stylex.props(styles.layout).className}>
              <div className={stylex.props(styles.main).className}>
                <ViewTabs value={view} onChange={setView} />
                {view === 'mbti' ? (
                  <>
                    <MbtiView
                      document={profile.document}
                      metadataState={profile.metadataState}
                      onSelect={setSelection}
                    />
                  </>
                ) : (
                  <BigFiveView observations={profile.observations} onSelect={setSelection} />
                )}
              </div>
              <HistoryTimeline
                activeId={activeHistoryId}
                currentVersion={profile.version}
                items={history}
                status={historyStatus}
                onRetry={retryHistory}
                onSelect={openHistory}
              />
            </div>
          </WideScreenContainer>
        )}
      </div>

      <EvidenceDrawer
        document={document}
        observations={profile?.observations}
        selection={selection}
        onClose={() => setSelection(null)}
      />
      <HistoryDetailDrawer
        currentVersion={profile?.version ?? 0}
        detail={historyDetail}
        isRollingBack={isRollingBack}
        open={Boolean(activeHistoryId)}
        status={detailStatus}
        onClose={closeHistory}
        onRetry={() => void retryDetail()}
        onRollback={handleRollback}
      />
    </Flexbox>
  );
};

export default PersonalityPage;
