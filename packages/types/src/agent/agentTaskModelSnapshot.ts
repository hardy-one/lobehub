import type { HeterogeneousTopicModel, LobeAgentAgencyConfig } from './agencyConfig';
import {
  getHeterogeneousTaskModelProvider,
  resolveHeterogeneousProviderTopicModel,
} from './agencyConfig';
import { HETEROGENEOUS_AGENT_DEFAULT_SELECTION } from './heteroSelectorCapabilities';

export interface AgentTaskModelSnapshot {
  modelOverrideProvider?: string | null;
  snapshot: HeterogeneousTopicModel | null;
}

/**
 * Resolves the model/provider snapshot a Task inherits from its Agent.
 *
 * Heterogeneous Agents keep their executable model selection in
 * `agencyConfig.heterogeneousProvider`; the Agent row's wrapper
 * `model`/`provider` columns are not CLI models and must not become Task pins.
 */
export const resolveAgentTaskModelSnapshot = (agent: {
  agencyConfig?: LobeAgentAgencyConfig | null;
  model?: string | null;
  provider?: string | null;
}): AgentTaskModelSnapshot => {
  const heterogeneousProvider = agent.agencyConfig?.heterogeneousProvider;
  if (!heterogeneousProvider) {
    return {
      snapshot:
        agent.model && agent.provider ? { model: agent.model, provider: agent.provider } : null,
    };
  }

  const modelOverrideProvider = getHeterogeneousTaskModelProvider(heterogeneousProvider);
  let snapshot: HeterogeneousTopicModel | null = null;

  if (heterogeneousProvider.authMode === 'api') {
    const binding = resolveHeterogeneousProviderTopicModel(heterogeneousProvider);
    const model = binding?.model?.trim();
    if (binding && model) snapshot = { model, provider: binding.provider };
  } else {
    const resolved = resolveHeterogeneousProviderTopicModel(heterogeneousProvider);
    const model =
      resolved?.model?.trim() ||
      heterogeneousProvider.model?.trim() ||
      HETEROGENEOUS_AGENT_DEFAULT_SELECTION;
    snapshot = { model, provider: heterogeneousProvider.type };
  }

  return {
    ...(modelOverrideProvider !== undefined ? { modelOverrideProvider } : {}),
    snapshot,
  };
};
