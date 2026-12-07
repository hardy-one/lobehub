'use client';

import { Tag, Text } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { useTranslation } from 'react-i18next';

import type { PersonalityProfileView } from '../contract';
import { getStateLabelKey } from '../i18nKeys';
import { styles } from '../style';
import { formatDateTime } from '../useTraitDescriptor';

/** State and last update, plus the profile's own one-paragraph conclusion under a heading. */
const ProfileHeader = ({ profile }: { profile: PersonalityProfileView }) => {
  const { t } = useTranslation('memory');

  return (
    <section className={stylex.props(styles.card).className}>
      <div className={stylex.props(styles.metaRow).className}>
        <Tag color={'green'} size={'small'}>
          {t(getStateLabelKey(profile.state))}
        </Tag>
        <Text fontSize={12} type={'secondary'}>
          {t('personality.generatedAt', { time: formatDateTime(profile.updatedAt) })}
        </Text>
      </div>
      {profile.document.conclusion && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          <h3 className={stylex.props(styles.title).className}>{t('personality.conclusion')}</h3>
          <Text style={{ lineHeight: 1.6 }}>{profile.document.conclusion}</Text>
        </div>
      )}
    </section>
  );
};

export default ProfileHeader;
