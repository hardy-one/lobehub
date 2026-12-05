'use client';

import { Empty, Skeleton, Text } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { FingerprintIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import AsyncError from '@/components/AsyncError';
import WideScreenContainer from '@/features/WideScreenContainer';

import { styles } from '../style';

export const PersonalitySkeleton = () => {
  const { t } = useTranslation('memory');

  return (
    <div aria-busy={true} aria-label={t('personality.loading')} role={'status'}>
      <WideScreenContainer gap={24} paddingBlock={28}>
        <div className={stylex.props(styles.card).className}>
          <div style={{ alignItems: 'center', display: 'flex', gap: 20 }}>
            <Skeleton height={44} radius={8} width={132} />
            <div style={{ display: 'flex', flex: 1, flexDirection: 'column', gap: 8 }}>
              <Skeleton height={14} radius={6} width={'32%'} />
              <Skeleton height={14} radius={6} width={'56%'} />
            </div>
          </div>
          <div className={stylex.props(styles.dimensionGrid).className}>
            {[0, 1, 2, 3].map((index) => (
              <Skeleton height={64} key={index} radius={8} width={'100%'} />
            ))}
          </div>
        </div>
        <div className={stylex.props(styles.layout).className}>
          <div className={stylex.props(styles.main).className}>
            <div className={stylex.props(styles.card).className}>
              <Skeleton height={18} radius={6} width={'28%'} />
              {[0, 1, 2, 3, 4].map((index) => (
                <Skeleton height={34} key={index} radius={6} width={'100%'} />
              ))}
            </div>
          </div>
          <div className={stylex.props(styles.aside).className}>
            <Skeleton height={20} radius={6} width={'50%'} />
            {[0, 1, 2].map((index) => (
              <Skeleton height={62} key={index} radius={8} width={'100%'} />
            ))}
          </div>
        </div>
      </WideScreenContainer>
    </div>
  );
};

export const PersonalityEmpty = () => {
  const { t } = useTranslation('memory');

  return (
    <WideScreenContainer paddingBlock={48}>
      <Empty
        description={t('personality.empty.description')}
        icon={<FingerprintIcon size={28} />}
        title={t('personality.empty.title')}
        type={'page'}
      />
      <Text
        align={'center'}
        fontSize={12}
        style={{ display: 'block', marginBlockStart: 8 }}
        type={'secondary'}
      >
        {t('personality.empty.hint')}
      </Text>
    </WideScreenContainer>
  );
};

export const PersonalityError = ({ error, onRetry }: { error: unknown; onRetry: () => void }) => {
  const { t } = useTranslation('memory');

  return (
    <WideScreenContainer paddingBlock={48}>
      <AsyncError
        description={t('personality.error.description')}
        error={error}
        title={t('personality.error.title')}
        variant={'page'}
        onRetry={onRetry}
      />
    </WideScreenContainer>
  );
};
