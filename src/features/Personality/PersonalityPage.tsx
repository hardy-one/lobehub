'use client';

import { ActionIcon, Flexbox, Icon, Tag, toast } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { RefreshCwIcon } from 'lucide-react';
import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';

import NavHeader from '@/features/NavHeader';
import WideScreenContainer from '@/features/WideScreenContainer';
import WideScreenButton from '@/features/WideScreenContainer/WideScreenButton';

import {
  PersonalityEmpty,
  PersonalityError,
  PersonalitySkeleton,
} from './components/PersonalityState';
import { styles } from './style';
import { usePersonality } from './usePersonality';

/**
 * Entry shell: owns the route, the header and the load / empty / error states.
 * The MBTI, Big Five, evidence and history sections mount inside the ready
 * branch once their views land.
 */
const PersonalityPage = () => {
  const { t } = useTranslation('memory');
  const { error, isRefreshing, profile, refresh, retry, status } = usePersonality();

  const handleRefresh = useCallback(async () => {
    try {
      await refresh();
      toast.success(t('personality.refreshed'));
    } catch {
      toast.error(t('personality.error.refresh'));
    }
  }, [refresh, t]);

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
          <WideScreenContainer gap={24} paddingBlock={28}>
            <section className={stylex.props(styles.card).className}>
              <div className={stylex.props(styles.hero).className}>
                <div style={{ alignItems: 'center', display: 'flex', gap: 20 }}>
                  <div className={stylex.props(styles.typeLetters).className}>
                    {profile.document.mbti.type}
                  </div>
                  <Tag size={'small'}>{t('personality.version', { version: profile.version })}</Tag>
                </div>
              </div>
            </section>
          </WideScreenContainer>
        )}
      </div>
    </Flexbox>
  );
};

export default PersonalityPage;
