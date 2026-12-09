'use client';

import { Button, confirmModal, Tag, Text, toast } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { useTranslation } from 'react-i18next';

import type { PersonalityProfileView } from '../contract';
import { getStateLabelKey } from '../i18nKeys';
import { styles } from '../style';
import { formatDateTime } from '../useTraitDescriptor';

const headerStyles = stylex.create({
  actions: {
    alignItems: 'center',
    display: 'flex',
    flexShrink: 0,
    gap: 8,
  },
});

/** State and last update, plus the profile's own one-paragraph conclusion under a heading. */
const ProfileHeader = ({
  profile,
  isDeleting,
  onDelete,
}: {
  isDeleting?: boolean;
  onDelete: () => Promise<void>;
  profile: PersonalityProfileView;
}) => {
  const { t } = useTranslation('memory');

  const confirmDelete = () =>
    confirmModal({
      cancelText: t('cancel', { ns: 'common' }),
      content: t('personality.delete.confirm'),
      okButtonProps: { danger: true },
      okText: t('personality.delete.action'),
      title: t('personality.delete.title'),
      onOk: async () => {
        try {
          await onDelete();
          toast.success(t('personality.delete.success'));
        } catch (error) {
          toast.error(t('personality.delete.error'));
          throw error;
        }
      },
    });

  return (
    <section className={stylex.props(styles.card).className}>
      <div className={stylex.props(styles.metaRow).className}>
        <Tag color={'green'} size={'small'}>
          {t(getStateLabelKey(profile.state))}
        </Tag>
        <Text fontSize={12} type={'secondary'}>
          {t('personality.generatedAt', { time: formatDateTime(profile.updatedAt) })}
        </Text>
        <div className={stylex.props(headerStyles.actions).className}>
          <Button danger loading={isDeleting} size={'small'} onClick={confirmDelete}>
            {t('personality.delete.action')}
          </Button>
        </div>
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
