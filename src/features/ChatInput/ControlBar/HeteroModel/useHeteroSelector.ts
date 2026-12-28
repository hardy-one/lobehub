import type {
  HeterogeneousAgentMode,
  HeterogeneousProviderConfig,
  HeterogeneousReasoningEffort,
  HeterogeneousSpeedMode,
  HeterogeneousTopicPin,
  HeteroSelection,
  HeteroSelectorCapability,
  ListHeterogeneousAgentModelsParams,
} from '@lobechat/types';
import { applyHeteroSelection, HETEROGENEOUS_AGENT_DEFAULT_SELECTION } from '@lobechat/types';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { buildSelectorView, resolveModelSwitchSelection } from './selectorView';
import { useTargetModelCatalog } from './useTargetModelCatalog';
import { useThinkingLevels } from './useThinkingLevels';

export interface UseHeteroSelectorParams {
  agentId?: string;
  capability: HeteroSelectorCapability;
  /**
   * Also load a catalog model list: the creative selector lists models itself,
   * while the simple menu leaves that to `ModelCatalogSelector`.
   */
  listCatalogModels?: boolean;
  modelLocked?: string;
  open: boolean;
  patch: (selection: HeteroSelection) => Promise<void>;
  provider: HeterogeneousProviderConfig;
  topicPin?: HeterogeneousTopicPin;
  topicScoped?: boolean;
}

/** The view and the pick handler both heterogeneous selector styles render from. */
export const useHeteroSelector = ({
  agentId,
  capability,
  listCatalogModels = false,
  modelLocked,
  open,
  patch,
  provider,
  topicPin,
  topicScoped,
}: UseHeteroSelectorParams) => {
  const { t } = useTranslation('chat');
  const { cwd, data, deviceId, isLoading, targetReady } = useTargetModelCatalog({
    agentId,
    enabled:
      !!capability.speed ||
      provider.type === 'antigravity' ||
      (listCatalogModels && capability.model?.source === 'catalog'),
    open,
    type: provider.type as ListHeterogeneousAgentModelsParams['type'],
  });
  const models = data?.models;

  const probesLevels = capability.effort?.source === 'runtime';
  // Only probe while the menu is open on a target that can answer: the probe
  // costs a CLI process start, and a device target keeps the static list.
  const { levels: runtimeEffortLevels } = useThinkingLevels({
    cwd,
    deviceId,
    enabled: open && probesLevels && targetReady,
    provider,
    type: provider.type as ListHeterogeneousAgentModelsParams['type'],
  });

  /**
   * Picks not yet saved, layered over the stored config. After a save lands the
   * store applies its reply and refetches the config; a pick made meanwhile would
   * otherwise be overwritten by that older value and snap back. Saves run one at
   * a time, each carrying every pick of the burst, so a stale base cannot drop one.
   */
  const [unsaved, setUnsaved] = useState<HeteroSelection>();
  const queue = useRef<{ next?: HeteroSelection; overlay?: HeteroSelection; running: boolean }>({
    running: false,
  });
  const latestPatch = useRef(patch);
  latestPatch.current = patch;

  const shownProvider = useMemo(
    () => (unsaved ? { ...provider, ...applyHeteroSelection(provider, unsaved) } : provider),
    [provider, unsaved],
  );

  const flush = useCallback(async () => {
    const state = queue.current;
    if (state.running || !state.next) return;
    state.running = true;
    const selection = state.next;
    state.next = undefined;
    try {
      await latestPatch.current(selection);
    } catch {
      // The store reports a failed save; the stored value shows again below.
    } finally {
      state.running = false;
      if (state.next) void flush();
      else {
        // Every pick has landed, reply and refetch included: show the store again.
        state.overlay = undefined;
        setUnsaved(undefined);
      }
    }
  }, []);

  const write = useCallback(
    (selection: HeteroSelection) => {
      const state = queue.current;
      state.overlay = { ...state.overlay, ...selection };
      state.next = state.overlay;
      setUnsaved(state.overlay);
      void flush();
    },
    [flush],
  );

  // A different Agent or topic starts clean.
  useEffect(
    () => () => {
      queue.current = { running: false };
    },
    [agentId],
  );

  // A level the model does not serve would be clamped by the CLI, leaving the
  // menu claiming a setting the run never used — drop it once we know better.
  const effort = capability.effort?.resolve(shownProvider);
  useEffect(() => {
    if (!runtimeEffortLevels || !effort || effort === HETEROGENEOUS_AGENT_DEFAULT_SELECTION)
      return;
    if (runtimeEffortLevels.includes(effort)) return;

    write({ effort: HETEROGENEOUS_AGENT_DEFAULT_SELECTION });
  }, [effort, runtimeEffortLevels, write]);

  const view = useMemo(
    () =>
      buildSelectorView({
        capability,
        modelLocked,
        models,
        provider: shownProvider,
        runtimeEffortLevels,
        t,
        topicPin,
        topicScoped,
      }),
    [
      capability,
      modelLocked,
      models,
      runtimeEffortLevels,
      shownProvider,
      t,
      topicPin,
      topicScoped,
    ],
  );

  const select = useCallback(
    (key: string, value: string) => {
      if (key === 'model' && modelLocked) return;
      if (key === 'model' && capability.model) {
        const selection = resolveModelSwitchSelection({
          capability: { ...capability, model: capability.model },
          effort: view.legacyEffort ?? capability.effort?.resolve(shownProvider),
          models: models ?? [],
          speed: view.speed,
          value,
        });
        return write(view.legacyEffort ? { effort: view.legacyEffort, ...selection } : selection);
      }

      if (key === 'mode') return write({ mode: value as HeterogeneousAgentMode });
      if (key === 'speed') return write({ speed: value as HeterogeneousSpeedMode });

      write({
        effort: value as HeterogeneousReasoningEffort,
        ...(view.legacyEffort ? { model: view.model } : {}),
      });
    },
    [
      capability,
      modelLocked,
      models,
      shownProvider,
      view.legacyEffort,
      view.model,
      view.speed,
      write,
    ],
  );

  return { isLoading, models, select, view };
};
