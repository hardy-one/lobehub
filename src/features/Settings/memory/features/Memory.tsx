'use client';

import { type UserMemoryEffort, type UserMemorySettings } from '@lobechat/types';
import { Flexbox, Icon, Switch, Tooltip } from '@lobehub/ui';
import { Form, type FormGroupItem, useForm, useWatch } from '@lobehub/ui/form';
import isEqual from 'fast-deep-equal';
import { CircleHelpIcon } from 'lucide-react';
import { type ComponentProps, memo } from 'react';
import { useTranslation } from 'react-i18next';

import AutoSaveHint from '@/components/Editor/AutoSaveHint';
import MemorySkeleton from '@/components/Skeleton/Settings/tabs/Memory';
import { FORM_STYLE } from '@/const/layoutTokens';
import LevelSlider from '@/features/ModelSwitchPanel/components/ControlsForm/LevelSlider';
import { SettingsSearchAnchor } from '@/features/SettingsSearch/anchor';
import { usePermission } from '@/hooks/usePermission';
import { useSaveState } from '@/hooks/useSaveState';
import { serverConfigSelectors, useServerConfigStore } from '@/store/serverConfig';
import { useUserStore } from '@/store/user';
import { labPreferSelectors, settingsSelectors } from '@/store/user/selectors';

const MEMORY_EFFORT_LEVELS: readonly UserMemoryEffort[] = ['low', 'medium', 'high'];

interface PersonalityAnalysisSwitchProps extends Omit<ComponentProps<typeof Switch>, 'checked'> {
  /** Whether the parent「enable memory」switch is on; the sub-switch renders off while it is not. */
  parentEnabled?: boolean;
}

/**
 * The sub-switch reads as off while the parent switch is off, without rewriting what the user
 * stored: the form value arrives as `value` and is masked at render time only. Turning memory back
 * on therefore restores the user's own choice, which is also what the server reads — memory off
 * means analysis off there, but a stored `true` comes back into effect when memory returns.
 */
const PersonalityAnalysisSwitch = ({
  parentEnabled = true,
  value,
  ...rest
}: PersonalityAnalysisSwitchProps) => (
  <Switch {...rest} checked={parentEnabled && value !== false} />
);

const MemorySetting = memo(() => {
  const { t } = useTranslation('setting');
  const { allowed: canManageMemory, reason } = usePermission('manage_settings');
  const memory = useUserStore(settingsSelectors.currentMemorySettings, isEqual);
  const memoryEnabled = useUserStore(settingsSelectors.memoryEnabled);
  const nightlyReviewEnabled = useUserStore(labPreferSelectors.enableNightlyReview);
  const enableBusinessFeatures = useServerConfigStore(serverConfigSelectors.enableBusinessFeatures);
  const enableNightlyReview = useServerConfigStore(serverConfigSelectors.enableNightlyReview);
  const [setSettings, updateLab, isUserStateInit] = useUserStore((s) => [
    s.setSettings,
    s.updateLab,
    s.isUserStateInit,
  ]);
  const { status: saveStatus, lastSavedAt, save, retry } = useSaveState();
  const memoryValues: UserMemorySettings = {
    ...memory,
    enabled: memoryEnabled,
    // Opt-out contract: an absent value means the user still allows personality analysis.
    personalityAnalysis: memory.personalityAnalysis !== false,
  };
  const form = useForm({
    initialValues: memoryValues,
    values: memoryValues,
    onValuesChange: (values) => {
      if (!canManageMemory) return;

      save(() => setSettings({ memory: values }));
    },
  });

  // The sub-switch only matters while memory itself is on.
  const personalityAnalysisEnabled = useWatch(form, 'enabled') !== false;

  if (!isUserStateInit) return <MemorySkeleton.Body />;

  const memorySettings: FormGroupItem<UserMemorySettings> = {
    children: [
      {
        children: <Switch disabled={!canManageMemory} />,
        desc: t('memory.enabled.desc'),
        label: (
          <Flexbox horizontal align={'center'} gap={4}>
            {t('memory.enabled.title')}
            {reason && (
              <Tooltip title={reason}>
                <Icon icon={CircleHelpIcon} style={{ cursor: 'help' }} />
              </Tooltip>
            )}
          </Flexbox>
        ),
        layout: 'horizontal',
        minWidth: undefined,
        name: 'enabled',
      },
      {
        children: (
          <PersonalityAnalysisSwitch
            disabled={!canManageMemory || !personalityAnalysisEnabled}
            parentEnabled={personalityAnalysisEnabled}
          />
        ),
        desc: t('memory.personalityAnalysis.desc'),
        label: t('memory.personalityAnalysis.title'),
        layout: 'horizontal',
        minWidth: undefined,
        name: 'personalityAnalysis',
      },
      {
        children: (
          <Tooltip title={reason}>
            <LevelSlider<UserMemoryEffort>
              defaultValue="medium"
              disabled={!canManageMemory}
              levels={MEMORY_EFFORT_LEVELS}
              style={{ minWidth: 160 }}
              value={memory.effort}
              marks={{
                0: t('memory.effort.level.low'),
                1: t('memory.effort.level.medium'),
                2: t('memory.effort.level.high'),
              }}
              onChange={(value) => {
                if (!canManageMemory) return;

                save(() => setSettings({ memory: { effort: value } }));
              }}
            />
          </Tooltip>
        ),
        desc: t('memory.effort.desc'),
        label: t('memory.effort.title'),
        layout: 'horizontal',
        minWidth: undefined,
      },
      // Shown where the deployment registers the nightly review cron.
      ...(enableNightlyReview
        ? [
            {
              children: (
                <Switch
                  checked={nightlyReviewEnabled}
                  onChange={(next: boolean) => {
                    save(() => updateLab({ enableNightlyReview: next }));
                  }}
                />
              ),
              desc: (
                <Flexbox>
                  <span>{t('memory.nightlyReview.desc')}</span>
                  <span>
                    {enableBusinessFeatures
                      ? t('memory.nightlyReview.note')
                      : t('memory.nightlyReview.selfHostedNote')}
                  </span>
                </Flexbox>
              ),
              label: (
                <SettingsSearchAnchor id={'memory-nightly-review'}>
                  {t('memory.nightlyReview.title')}
                </SettingsSearchAnchor>
              ),
              layout: 'horizontal' as const,
              minWidth: undefined,
            },
          ]
        : []),
    ],
    extra: <AutoSaveHint lastUpdatedTime={lastSavedAt} saveStatus={saveStatus} onRetry={retry} />,
    title: t('memory.title'),
  };

  return (
    <Form
      collapsible={false}
      form={form}
      items={[memorySettings]}
      itemsType={'group'}
      variant={'filled'}
      {...FORM_STYLE}
    />
  );
});

export default MemorySetting;
