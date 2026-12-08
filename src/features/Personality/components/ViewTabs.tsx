'use client';

import { Tabs } from '@lobehub/ui';
import { memo } from 'react';
import { useTranslation } from 'react-i18next';

export type PersonalityView = 'bigFive' | 'mbti';

interface ViewTabsProps {
  onChange: (view: PersonalityView) => void;
  value: PersonalityView;
}

/** Same tab bar as the identities page, so both memory records switch the same way. */
const ViewTabs = memo<ViewTabsProps>(({ value, onChange }) => {
  const { t } = useTranslation('memory');

  return (
    <Tabs
      activeKey={value}
      items={[
        { key: 'mbti', label: t('personality.view.mbti') },
        { key: 'bigFive', label: t('personality.view.bigFive') },
      ]}
      onChange={(key) => onChange(key as PersonalityView)}
    />
  );
});

export default ViewTabs;
