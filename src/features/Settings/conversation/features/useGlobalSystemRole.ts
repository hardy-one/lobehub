import { useDebounceFn, useUnmount } from 'ahooks';
import { useEffect, useRef, useState } from 'react';

import { useSaveState } from '@/hooks/useSaveState';
import { useUserStore } from '@/store/user';
import { userGeneralSettingsSelectors } from '@/store/user/selectors';

type GlobalRoleField = 'globalSystemRoleAppend' | 'globalSystemRolePrepend';

/** Whitespace-only input is treated as unset, matching how the runtime composes the role. */
export const normalizeGlobalRole = (value: string) => (value.trim() ? value : '');

/**
 * Draft state and autosave wiring for the two global system role blocks.
 * Keeps the draft while a field is focused so the optimistic write of an
 * earlier debounced save cannot overwrite what the user is still typing.
 */
export const useGlobalSystemRole = () => {
  const storedPrepend = useUserStore(userGeneralSettingsSelectors.globalSystemRolePrepend) ?? '';
  const storedAppend = useUserStore(userGeneralSettingsSelectors.globalSystemRoleAppend) ?? '';
  const setSettings = useUserStore((s) => s.setSettings);
  const { status: saveStatus, lastSavedAt, save, retry } = useSaveState();

  const [prepend, setPrepend] = useState(storedPrepend);
  const [append, setAppend] = useState(storedAppend);
  const draft = useRef({ append: storedAppend, prepend: storedPrepend });
  const dirty = useRef({ append: false, prepend: false });

  useEffect(() => {
    if (dirty.current.prepend) return;
    draft.current.prepend = storedPrepend;
    setPrepend(storedPrepend);
  }, [storedPrepend]);

  useEffect(() => {
    if (dirty.current.append) return;
    draft.current.append = storedAppend;
    setAppend(storedAppend);
  }, [storedAppend]);

  const commit = (field: GlobalRoleField, raw: string) => {
    const isPrepend = field === 'globalSystemRolePrepend';
    const key = isPrepend ? 'prepend' : 'append';
    const value = normalizeGlobalRole(raw);
    const current = isPrepend ? storedPrepend : storedAppend;

    if (!dirty.current[key]) return;
    dirty.current[key] = false;
    if (value === current) return;

    void save(() => setSettings({ general: { [field]: value } }));
  };

  const { run: schedulePrepend, cancel: cancelPrepend } = useDebounceFn(
    (value: string) => commit('globalSystemRolePrepend', value),
    { wait: 600 },
  );
  const { run: scheduleAppend, cancel: cancelAppend } = useDebounceFn(
    (value: string) => commit('globalSystemRoleAppend', value),
    { wait: 600 },
  );

  const handlePrependChange = (value: string) => {
    draft.current.prepend = value;
    setPrepend(value);
    dirty.current.prepend = normalizeGlobalRole(value) !== storedPrepend;
    schedulePrepend(value);
  };

  const handlePrependBlur = () => {
    cancelPrepend();
    commit('globalSystemRolePrepend', draft.current.prepend);
  };

  const handleAppendChange = (value: string) => {
    draft.current.append = value;
    setAppend(value);
    dirty.current.append = normalizeGlobalRole(value) !== storedAppend;
    scheduleAppend(value);
  };

  const handleAppendBlur = () => {
    cancelAppend();
    commit('globalSystemRoleAppend', draft.current.append);
  };

  useUnmount(() => {
    cancelPrepend();
    cancelAppend();
    commit('globalSystemRolePrepend', draft.current.prepend);
    commit('globalSystemRoleAppend', draft.current.append);
  });

  return {
    append,
    handleAppendBlur,
    handleAppendChange,
    handlePrependBlur,
    handlePrependChange,
    lastSavedAt,
    prepend,
    retry,
    saveStatus,
  };
};
