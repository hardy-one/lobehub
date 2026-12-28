'use client';

import { Block } from '@lobehub/ui';
import { Form, type FormGroupItem, useForm } from '@lobehub/ui/form';
import { lazy, memo, Suspense } from 'react';
import { useTranslation } from 'react-i18next';

import AutoSaveHint from '@/components/Editor/AutoSaveHint';
import SkeletonBar from '@/components/Skeleton/Bar';
import { GlobalSystemRoleSectionSkeleton } from '@/components/Skeleton/Settings/tabs/Conversation';
import { FORM_STYLE } from '@/const/layoutTokens';
import { SettingsSearchAnchor } from '@/features/SettingsSearch/anchor';
import { useUserStore } from '@/store/user';

import { useGlobalSystemRole } from './useGlobalSystemRole';

const GlobalRoleEditor = lazy(() => import('./GlobalRoleEditor'));

const EditorFallback = () => (
  <Block padding={16} variant={'outlined'}>
    <SkeletonBar height={128} />
  </Block>
);

/**
 * One prepend and one append instruction wrapped around every conversational
 * agent's resolved system role. Stored in `user_settings.general` and edited
 * here; the runtime side owns where the blocks are injected.
 */
const GlobalSystemRole = memo(() => {
  const { t } = useTranslation('setting');
  const isUserStateInit = useUserStore((s) => s.isUserStateInit);
  const form = useForm();
  const {
    append,
    handleAppendBlur,
    handleAppendChange,
    handlePrependBlur,
    handlePrependChange,
    lastSavedAt,
    prepend,
    retry,
    saveStatus,
  } = useGlobalSystemRole();

  if (!isUserStateInit) return <GlobalSystemRoleSectionSkeleton />;

  const group: FormGroupItem = {
    children: [
      {
        children: (
          <Suspense fallback={<EditorFallback />}>
            <GlobalRoleEditor
              ariaLabel={t('settingConversation.globalSystemRole.prepend.title')}
              field={'prepend'}
              placeholder={t('settingConversation.globalSystemRole.prepend.placeholder')}
              value={prepend}
              onBlur={handlePrependBlur}
              onChange={handlePrependChange}
            />
          </Suspense>
        ),
        desc: t('settingConversation.globalSystemRole.prepend.desc'),
        label: (
          <SettingsSearchAnchor id={'conversation-global-system-role-prepend'}>
            {t('settingConversation.globalSystemRole.prepend.title')}
          </SettingsSearchAnchor>
        ),
        layout: 'vertical',
        minWidth: '100%',
      },
      {
        children: (
          <Suspense fallback={<EditorFallback />}>
            <GlobalRoleEditor
              ariaLabel={t('settingConversation.globalSystemRole.append.title')}
              field={'append'}
              placeholder={t('settingConversation.globalSystemRole.append.placeholder')}
              value={append}
              onBlur={handleAppendBlur}
              onChange={handleAppendChange}
            />
          </Suspense>
        ),
        desc: t('settingConversation.globalSystemRole.append.desc'),
        label: (
          <SettingsSearchAnchor id={'conversation-global-system-role-append'}>
            {t('settingConversation.globalSystemRole.append.title')}
          </SettingsSearchAnchor>
        ),
        layout: 'vertical',
        minWidth: '100%',
      },
    ],
    extra: <AutoSaveHint lastUpdatedTime={lastSavedAt} saveStatus={saveStatus} onRetry={retry} />,
    title: t('settingConversation.globalSystemRole.title'),
  };

  return (
    <Form
      collapsible={false}
      form={form}
      items={[group]}
      itemsType={'group'}
      variant={'filled'}
      {...FORM_STYLE}
    />
  );
});

GlobalSystemRole.displayName = 'GlobalSystemRole';

export default GlobalSystemRole;
