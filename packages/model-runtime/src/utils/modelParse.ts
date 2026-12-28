import type { ChatModelCard } from '@lobechat/types';
import type {
  AIBaseModelCard,
  AiFullModelCard,
  AiModelSettings,
  AiModelType,
  ExtendParamsType,
  LobeDefaultAiModelListItem,
  Pricing,
} from 'model-bank';
import { AiModelTypeSchema, ModelProvider } from 'model-bank';

import type { ModelProviderKey } from '../types';
import { EMBEDDING_MODEL_KEYWORDS } from './modelTypeKeywords';

export { EMBEDDING_MODEL_KEYWORDS } from './modelTypeKeywords';

export interface ModelProcessorConfig {
  excludeKeywords?: readonly string[]; // Do not add tags to models that match
  functionCallKeywords?: readonly string[];
  imageOutputKeywords?: readonly string[];
  reasoningKeywords?: readonly string[];
  searchKeywords?: readonly string[];
  videoKeywords?: readonly string[];
  visionKeywords?: readonly string[];
}

// Default keyword: any model ID containing -search is considered to support internet search
const DEFAULT_SEARCH_KEYWORDS = ['-search'] as const;

// Model capability tag keyword configuration
export const MODEL_LIST_CONFIGS = {
  anthropic: {
    functionCallKeywords: ['claude'],
    reasoningKeywords: ['-3-7', '3.7', '-4'],
    visionKeywords: ['claude'],
  },
  comfyui: {
    // ComfyUI models are image generation models, no chat capabilities
    functionCallKeywords: [],
    reasoningKeywords: [],
    visionKeywords: [],
  },
  deepseek: {
    functionCallKeywords: ['v3', 'v4', 'r1', 'deepseek-chat'],
    reasoningKeywords: ['r1', 'deepseek-reasoner', 'v3.', 'v4'],
    visionKeywords: ['ocr'],
  },
  google: {
    excludeKeywords: ['tts'],
    // Nano Banana ids (`gemini-nano-banana-2.1`, `nano-banana-pro-preview`) lack `-image-` but are
    // native image-output models with thinking and no function calling. Search is limited to the
    // versioned `gemini-nano-banana-*` ids, the only aliases the runtime sends Google Search for
    // (`supportsGoogleSearchOnImageResponseModel`).
    functionCallKeywords: ['gemini', '!-image-', '!nano-banana', 'gemma-4'],
    imageOutputKeywords: ['-image-', 'nano-banana'],
    reasoningKeywords: ['thinking', '-2.5-', '!-image-', '-3-', 'gemma-4', 'nano-banana'],
    searchKeywords: ['-search', '!-image-', 'gemma-4', 'gemini-nano-banana'],
    videoKeywords: ['-2.5-', '!-image-', '-3-'],
    visionKeywords: ['gemini', 'learnlm', 'gemma-4'],
  },
  inclusionai: {
    functionCallKeywords: ['ling-'],
    reasoningKeywords: ['ring-'],
    visionKeywords: ['ming-'],
  },
  internlm: {
    functionCallKeywords: ['internlm', 'intern-s'],
    reasoningKeywords: ['intern-s'],
    visionKeywords: ['internvl', 'intern-s'],
  },
  llama: {
    functionCallKeywords: ['llama-3.2', 'llama-3.3', 'llama-4'],
    reasoningKeywords: [],
    visionKeywords: ['llava'],
  },
  longcat: {
    functionCallKeywords: ['longcat'],
    reasoningKeywords: ['thinking'],
    visionKeywords: ['omni'],
  },
  minimax: {
    functionCallKeywords: ['minimax'],
    reasoningKeywords: ['-m'],
    visionKeywords: ['-vl', 'Text-01', '-m3'],
  },
  mistral: {
    functionCallKeywords: ['mistral', 'ministral', 'pixtral'],
    reasoningKeywords: ['magistral'],
    visionKeywords: ['magistral', 'pixtral', 'ministral', 'mistral'],
  },
  moonshot: {
    functionCallKeywords: ['moonshot', 'kimi'],
    reasoningKeywords: ['thinking', 'k2.5', 'k2.6', 'k2.7', 'kimi-k3'],
    visionKeywords: [
      'vision',
      'kimi-latest',
      'kimi-thinking-preview',
      'k2.5',
      'k2.6',
      'k2.7',
      'kimi-k3',
    ],
  },
  openai: {
    excludeKeywords: ['audio'],
    functionCallKeywords: ['4o', '4.1', 'o3', 'o4', 'oss', '-5'],
    reasoningKeywords: ['o1', 'o3', 'o4', 'oss', '-5'],
    visionKeywords: ['4o', '4.1', 'o4', '-5'],
  },
  qwen: {
    functionCallKeywords: [
      'qwen-max',
      'qwen-plus',
      'qwen-turbo',
      'qwen-long',
      'qwen1.5',
      'qwen2',
      'qwen2.5',
      'qwen3',
    ],
    reasoningKeywords: ['qvq', 'qwq', 'qwen3', '!-instruct-', '!-coder-'],
    visionKeywords: ['qvq', '-vl', '-omni', 'qwen3.'],
  },
  replicate: {
    imageOutputKeywords: [
      'flux',
      'stable-diffusion',
      'sdxl',
      'ideogram',
      'canny',
      'depth',
      'fill',
      'redux',
    ],
  },
  v0: {
    functionCallKeywords: ['v0'],
    reasoningKeywords: ['v0-1.5'],
    visionKeywords: ['v0'],
  },
  volcengine: {
    functionCallKeywords: ['seed'],
    reasoningKeywords: ['thinking', 'seed', 'ui-tars'],
    visionKeywords: ['vision', '-m', 'seed', 'ui-tars'],
  },
  wenxin: {
    functionCallKeywords: ['ernie-5', 'ernie-x1', 'pro', 'ernie-4.5-21b-a3b-thinking'],
    reasoningKeywords: ['thinking', 'ernie-x', 'ernie-4.5-vl-28b-a3b'],
    visionKeywords: ['-vl', 'ernie-5.0', 'picocr', 'qianfan-composition'],
  },
  xai: {
    functionCallKeywords: ['grok'],
    reasoningKeywords: ['mini', 'grok-4', 'grok-code-fast', '!non-reasoning'],
    visionKeywords: ['vision', 'grok-4'],
  },
  xiaomimimo: {
    excludeKeywords: ['tts'],
    functionCallKeywords: ['mimo'],
    reasoningKeywords: ['mimo'],
    // mimo-v2.5 (non-pro) is natively omni-modal; match the exact id
    // without also catching mimo-v2.5-pro, which is text-only.
    visionKeywords: ['omni', 're:^mimo-v2\\.5$'],
  },
  zeroone: {
    functionCallKeywords: ['fc'],
    visionKeywords: ['vision'],
  },
  zhipu: {
    functionCallKeywords: ['glm-4', 'glm-z1', 'glm-5'],
    reasoningKeywords: ['glm-zero', 'glm-z1', 'glm-4.', 'glm-5'],
    visionKeywords: ['re:glm-4(\\.\\d)?v'],
  },
} as const;

// Model owner (provider) keyword configuration
export const MODEL_OWNER_DETECTION_CONFIG = {
  anthropic: ['claude'],
  comfyui: ['comfyui/'], // ComfyUI models detection - all ComfyUI models have comfyui/ prefix
  deepseek: ['deepseek'],
  google: ['gemini', 'imagen', 'gemma'],
  inclusionai: ['ling-', 'ming-', 'ring-'],
  internlm: ['internvl', 'internlm', 'intern-'],
  llama: ['llama', 'llava'],
  longcat: ['longcat'],
  minimax: ['minimax'],
  mistral: ['mistral', 'ministral', 'magistral', 'pixtral'],
  moonshot: ['moonshot', 'kimi'],
  openai: ['o1', 'o3', 'o4', 'gpt-'],
  qwen: ['qwen', 'qwq', 'qvq'],
  replicate: [],
  v0: ['v0'],
  volcengine: ['doubao'],
  wenxin: ['ernie', 'qianfan'],
  xai: ['grok'],
  xiaomimimo: ['mimo-'],
  zeroone: ['yi-'],
  zhipu: ['glm'],
} as const;

export {
  isDeepSeekThinkingEligibleModel,
  isDeepSeekV4FamilyModel,
} from '../providers/deepseek/modelId';

// Image model keyword configuration
export const IMAGE_MODEL_KEYWORDS = [
  'dall-e',
  'dalle',
  'midjourney',
  'stable-diffusion',
  'sd',
  'flux',
  'imagen',
  'firefly',
  'cogview',
  'wanxiang',
  'DESCRIBE',
  'UPSCALE',
  '!gemini', // Exclude gemini models, they are chat models even if they contain -image
  '-image',
  '^V3',
  '^V_2',
  '^V_1',
] as const;

const AI_MODEL_TYPE_SET = new Set<AiModelType>(AiModelTypeSchema.options);

interface BusinessModelConfigModule {
  loadModels: () => Promise<LobeDefaultAiModelListItem[]>;
}

const normalizeModelType = (value: unknown): AiModelType | undefined => {
  if (typeof value !== 'string') return undefined;

  const normalized = value.toLowerCase() as AiModelType;

  if (AI_MODEL_TYPE_SET.has(normalized)) {
    return normalized;
  }

  return undefined;
};

/**
 * Detect whether a keyword list matches a model ID (supports multiple matching patterns)
 * @param modelId Model ID (lowercase)
 * @param keywords Keyword list, supports the following prefixes:
 *   - ^ prefix: match only at the start of model ID
 *   - ! prefix: exclude match, highest priority
 *   - re: prefix: regular expression match (supports !re: for regex exclusion)
 *   - no prefix: contains match (default behavior)
 * @returns Whether it matches (exclusion logic takes priority)
 */
const isKeywordListMatch = (modelId: string, keywords: readonly string[]): boolean => {
  const matchKeyword = (keyword: string): boolean => {
    const rawKeyword = keyword.startsWith('!') ? keyword.slice(1) : keyword;

    if (rawKeyword.startsWith('re:')) {
      try {
        return new RegExp(rawKeyword.slice(3)).test(modelId);
      } catch {
        return false;
      }
    }

    if (rawKeyword.startsWith('^')) {
      return modelId.startsWith(rawKeyword.slice(1));
    }

    return modelId.includes(rawKeyword);
  };

  // First check exclusion rules (starting with exclamation mark, including !re:)
  const excludeKeywords = keywords.filter((keyword) => keyword.startsWith('!'));
  const includeKeywords = keywords.filter((keyword) => !keyword.startsWith('!'));

  for (const excludeKeyword of excludeKeywords) {
    if (matchKeyword(excludeKeyword)) {
      return false;
    }
  }

  // Check inclusion rules
  return includeKeywords.some((keyword) => matchKeyword(keyword));
};

/**
 * Find the corresponding local model configuration based on provider type
 * @param modelId Model ID
 * @param provider Provider type
 * @returns Matching local model configuration
 */
/**
 * Return the exact model ID followed by IDs without one or more provider namespaces.
 * Aggregators commonly expose `deepseek/deepseek-v4-flash`, while model-bank stores
 * the card as `deepseek-v4-flash`. Keep the original ID for requests and lookup only.
 */
const getModelIdCandidates = (modelId: string): string[] => {
  const normalizedModelId = modelId.toLowerCase();
  const candidates = [normalizedModelId];
  let slashIndex = normalizedModelId.indexOf('/');

  while (slashIndex !== -1 && slashIndex < normalizedModelId.length - 1) {
    candidates.push(normalizedModelId.slice(slashIndex + 1));
    slashIndex = normalizedModelId.indexOf('/', slashIndex + 1);
  }

  return Array.from(new Set(candidates));
};

const findModelById = <T extends { id: string }>(
  models: readonly T[],
  modelId: string,
): T | undefined => {
  for (const candidate of getModelIdCandidates(modelId)) {
    const model = models.find((item) => item.id.toLowerCase() === candidate);
    if (model) return model;
  }

  return undefined;
};

/** Find a provider-specific model, falling back to a same-ID alias when needed. */
const findKnownModelByProvider = async (
  modelId: string,
  provider: ModelProviderKey | keyof typeof MODEL_LIST_CONFIGS,
): Promise<AIBaseModelCard | null> => {
  try {
    const modules = await import('model-bank');
    if (!(provider in modules)) return null;

    const providerModels = modules[provider as keyof typeof modules] as AIBaseModelCard[];
    return Array.isArray(providerModels) ? (findModelById(providerModels, modelId) ?? null) : null;
  } catch {
    return null;
  }
};

export const findKnownModel = async (
  modelId: string,
  provider: ModelProviderKey | keyof typeof MODEL_LIST_CONFIGS | undefined,
  builtinModels?: readonly AIBaseModelCard[],
): Promise<AIBaseModelCard | null> => {
  const models = builtinModels ?? ((await (await import('model-bank')).loadModels?.()) || []);
  const providerModel = provider ? await findKnownModelByProvider(modelId, provider) : null;
  const exactModelId = modelId.toLowerCase();
  const exactBuiltinModel = models.find((model) => model.id.toLowerCase() === exactModelId);

  if (providerModel?.id.toLowerCase() === exactModelId) return providerModel;
  if (exactBuiltinModel) return exactBuiltinModel;

  return providerModel ?? findModelById(models, modelId) ?? null;
};

/**
 * Detect the provider type of a single model
 * @param modelId Model ID
 * @returns Detected provider configuration key name, defaults to 'openai'
 */
export const detectModelProvider = (modelId: string): keyof typeof MODEL_LIST_CONFIGS => {
  const lowerModelId = modelId.toLowerCase();

  for (const [provider, keywords] of Object.entries(MODEL_OWNER_DETECTION_CONFIG)) {
    const hasKeyword = isKeywordListMatch(lowerModelId, keywords);

    if (hasKeyword && provider in MODEL_LIST_CONFIGS) {
      return provider as keyof typeof MODEL_LIST_CONFIGS;
    }
  }

  return 'openai';
};

/**
 * Convert timestamp to date string
 * @param timestamp Timestamp (seconds)
 * @returns Formatted date string (YYYY-MM-DD)
 */
const formatTimestampToDate = (timestamp: number): string | undefined => {
  if (timestamp === null || timestamp === undefined || Number.isNaN(timestamp)) return undefined;

  // Support both second-level and millisecond-level timestamps:
  // - If millisecond-level (>= 1e12), use as milliseconds directly;
  // - Otherwise treat as seconds, need to *1000 to convert to milliseconds
  const msTimestamp = timestamp > 1e12 ? timestamp : timestamp * 1000;
  const date = new Date(msTimestamp);

  // Validate parsing result and year range (only accept 4-digit years to avoid exceeding varchar(10) YYYY-MM-DD)
  const year = date.getUTCFullYear();
  if (year < 1000 || year > 9999) return undefined;

  const dateStr = date.toISOString().split('T')[0]; // YYYY-MM-DD
  return dateStr.length === 10 ? dateStr : undefined;
};

/**
 * Process releasedAt field
 * @param model Model object
 * @param knownModel Known model configuration
 * @returns Processed releasedAt value
 */
const processReleasedAt = (model: any, knownModel?: any): string | undefined => {
  if (knownModel?.releasedAt) return knownModel.releasedAt;

  // Check model.created first
  if (model.created !== undefined && model.created !== null) {
    // Check if it's in timestamp format
    if (typeof model.created === 'number' && model.created > 1_630_000_000) {
      // AiHubMix incorrect timestamp is 1626777600
      return formatTimestampToDate(model.created);
    }
    // If created is a string and already in date format, return directly
    if (typeof model.created === 'string') {
      // Anthropic: if it's '2025-02-19T00:00:00Z', only take the date part
      if (/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/.test(model.created)) {
        return model.created.split('T')[0];
      }
      return model.created;
    }
  }

  // Fall back to original logic
  return model.releasedAt ?? undefined;
};

/**
 * Process model display name
 * @param displayName Original display name
 * @returns Processed display name
 */
const processDisplayName = (displayName: string): string => {
  if (displayName.includes('Gemini 3.1 Flash Image Preview')) {
    return displayName.replace('Gemini 3.1 Flash Image Preview', 'Nano Banana 2');
  }

  // If it contains "Gemini 2.5 Flash Image Preview", replace the corresponding part with "Nano Banana"
  if (displayName.includes('Gemini 2.5 Flash Image Preview')) {
    return displayName.replace('Gemini 2.5 Flash Image Preview', 'Nano Banana');
  }

  return displayName;
};

const mergeExtendParams = (
  modelExtendParams?: ReadonlyArray<ExtendParamsType>,
  knownExtendParams?: ReadonlyArray<ExtendParamsType>,
  options?: { includeKnownExtendParams?: boolean },
): ExtendParamsType[] | undefined => {
  const includeKnown = options?.includeKnownExtendParams ?? true;

  const combined = [
    ...(includeKnown ? (knownExtendParams ?? []) : []),
    ...(modelExtendParams ?? []),
  ];

  if (combined.length === 0) return undefined;

  return Array.from(new Set(combined));
};

const mergeSettings = (
  modelSettings?: AiModelSettings,
  knownSettings?: AiModelSettings,
  options?: { includeKnownExtendParams?: boolean; includeSearchSettings?: boolean },
): AiModelSettings | undefined => {
  if (!modelSettings && !knownSettings) return undefined;

  const merged: AiModelSettings = {};

  if (knownSettings) {
    Object.assign(merged, knownSettings);
  }

  if (modelSettings) {
    Object.assign(merged, modelSettings);
  }

  const extendParams = mergeExtendParams(
    modelSettings?.extendParams,
    knownSettings?.extendParams,
    options,
  );
  if (extendParams) {
    merged.extendParams = extendParams;
  } else {
    delete merged.extendParams;
  }

  // The effort control used to be an extend param, so it follows the same rule:
  // inherit the known model's control only where its extend params are inherited.
  const reasoningEffort =
    modelSettings?.reasoningEffort ??
    ((options?.includeKnownExtendParams ?? true) ? knownSettings?.reasoningEffort : undefined);
  if (reasoningEffort) {
    merged.reasoningEffort = reasoningEffort;
  } else {
    delete merged.reasoningEffort;
  }

  const includeSearchSettings = options?.includeSearchSettings ?? true;

  if (includeSearchSettings) {
    const searchImpl = modelSettings?.searchImpl ?? knownSettings?.searchImpl;
    if (searchImpl) {
      merged.searchImpl = searchImpl;
    } else {
      delete merged.searchImpl;
    }

    const searchProvider = modelSettings?.searchProvider ?? knownSettings?.searchProvider;
    if (searchProvider) {
      merged.searchProvider = searchProvider;
    } else {
      delete merged.searchProvider;
    }
  } else {
    delete merged.searchImpl;
    delete merged.searchProvider;
  }

  return Object.keys(merged).length > 0 ? merged : undefined;
};

/**
 * Get the local configuration of the model provider
 * @param provider Model provider
 * @returns Local configuration of the model provider
 */
const getProviderLocalConfig = async (
  provider?: ModelProviderKey,
): Promise<AiFullModelCard[] | null> => {
  if (!provider) return null;

  if (provider === ModelProvider.LobeHub) {
    const { loadModels } =
      (await import('@lobechat/business-model-bank/model-config')) as BusinessModelConfigModule;
    const models = await loadModels();
    return models.filter((model) => model.providerId === ModelProvider.LobeHub);
  }

  try {
    const modules = (await import('model-bank')) as unknown as Record<
      ModelProviderKey,
      AiFullModelCard[] | undefined
    >;

    return modules[provider] ?? null;
  } catch {
    // If configuration file doesn't exist or import fails, keep as null
    return null;
  }
};

/**
 * Get model local configuration
 * @param providerLocalConfig Local configuration of the model provider
 * @param model Model object
 * @returns Model local configuration
 */
const getModelLocalEnableConfig = (
  providerLocalConfig: any[],
  model: { id: string },
): any | null => {
  // If providerid is provided and has local configuration, try to get the model's enabled status from it
  let providerLocalModelConfig = null;
  if (providerLocalConfig && Array.isArray(providerLocalConfig)) {
    providerLocalModelConfig = findModelById(providerLocalConfig, model.id) ?? null;
  }
  return providerLocalModelConfig;
};

/**
 * Common logic for processing model cards
 */
interface ProcessModelCardOptions {
  includeKnownExtendParams?: boolean;
  includeSearchSettings?: boolean;
  /**
   * Read a field the incoming card carries before model-bank's.
   *
   * The card is the provider's own answer about the models it serves, and for a
   * gateway it is the gateway's user who set the window, the reply limit and
   * which modalities a model takes. model-bank's card says what the model
   * usually is, so it only fills what the card leaves unsaid.
   */
  preferCardValues?: boolean;
}

const processModelCard = (
  model: { [key: string]: any; id: string },
  config: ModelProcessorConfig,
  knownModel?: any,
  options?: ProcessModelCardOptions,
): ChatModelCard | undefined => {
  const preferCard = options?.preferCardValues ?? false;

  /** The card's value when it is the preferred source, model-bank's otherwise. */
  const pick = <T>(cardValue: T | undefined, knownValue: T | undefined): T | undefined =>
    preferCard ? (cardValue ?? knownValue) : (knownValue ?? cardValue);

  const {
    functionCallKeywords = [],
    visionKeywords = [],
    reasoningKeywords = [],
    excludeKeywords = [],
    searchKeywords = DEFAULT_SEARCH_KEYWORDS,
    imageOutputKeywords = [],
    videoKeywords = [],
  } = config;

  const isExcludedModel = isKeywordListMatch(model.id.toLowerCase(), excludeKeywords);
  const normalizedModelType = normalizeModelType(model.type);
  const modelType =
    normalizedModelType ||
    knownModel?.type ||
    (isKeywordListMatch(
      model.id.toLowerCase(),
      IMAGE_MODEL_KEYWORDS.map((k) => k.toLowerCase()),
    )
      ? 'image'
      : isKeywordListMatch(
            model.id.toLowerCase(),
            EMBEDDING_MODEL_KEYWORDS.map((k) => k.toLowerCase()),
          )
        ? 'embedding'
        : 'chat');

  // image model can't find parameters
  if (modelType === 'image' && !model.parameters && !knownModel?.parameters) {
    return undefined;
  }

  const mergedSettings = mergeSettings(model.settings, knownModel?.settings, options);

  const formatPricing = (
    pricing?: Partial<Omit<Pricing, 'units'>> & {
      cachedInput?: number;
      input?: number;
      output?: number;
      units?: Pricing['units'];
      writeCacheInput?: number;
    },
  ): Pricing | undefined => {
    if (!pricing || typeof pricing !== 'object') return undefined;

    const metadata: Partial<Omit<Pricing, 'units'>> = {
      ...(pricing.approximatePricePerImage !== undefined && {
        approximatePricePerImage: pricing.approximatePricePerImage,
      }),
      ...(pricing.approximatePricePerVideo !== undefined && {
        approximatePricePerVideo: pricing.approximatePricePerVideo,
      }),
      ...(pricing.audioTokensPerSecond !== undefined && {
        audioTokensPerSecond: pricing.audioTokensPerSecond,
      }),
      ...(pricing.currency !== undefined && { currency: pricing.currency }),
    };

    if (Array.isArray(pricing.units)) return { ...metadata, units: pricing.units };

    const { input, output, cachedInput, writeCacheInput } = pricing;
    if (
      typeof input !== 'number' &&
      typeof output !== 'number' &&
      typeof cachedInput !== 'number' &&
      typeof writeCacheInput !== 'number'
    ) {
      return undefined;
    }

    const units: Pricing['units'] = [];
    if (typeof input === 'number') {
      units.push({
        name: 'textInput',
        rate: input,
        strategy: 'fixed',
        unit: 'millionTokens',
      });
    }
    if (typeof output === 'number') {
      units.push({
        name: 'textOutput',
        rate: output,
        strategy: 'fixed',
        unit: 'millionTokens',
      });
    }
    if (typeof cachedInput === 'number') {
      units.push({
        name: 'textInput_cacheRead',
        rate: cachedInput,
        strategy: 'fixed',
        unit: 'millionTokens',
      });
    }
    if (typeof writeCacheInput === 'number') {
      units.push({
        name: 'textInput_cacheWrite',
        rate: writeCacheInput,
        strategy: 'fixed',
        unit: 'millionTokens',
      });
    }

    return { ...metadata, units };
  };

  const ability = (
    cardValue: boolean | undefined,
    knownValue: boolean | undefined,
    keywords: readonly string[],
  ): boolean =>
    pick(cardValue, knownValue) ??
    ((isKeywordListMatch(model.id.toLowerCase(), keywords) && !isExcludedModel) || false);

  return {
    ...(model.sdkType ? { sdkType: model.sdkType } : {}),
    // No keyword says a model takes sound, and nothing but the card tells this
    // one apart from a model that does not: unsaid stays unsaid.
    audio: pick(model.audio, knownModel?.abilities?.audio),
    contextWindowTokens:
      pick(model.contextWindowTokens, knownModel?.contextWindowTokens) ?? undefined,
    description: knownModel?.description ?? model.description ?? '',
    displayName: processDisplayName(pick(model.displayName, knownModel?.displayName) ?? model.id),
    enabled: model?.enabled || false,
    functionCall: ability(
      model.functionCall,
      knownModel?.abilities?.functionCall,
      functionCallKeywords,
    ),
    id: model.id,
    imageOutput: ability(
      model.imageOutput,
      knownModel?.abilities?.imageOutput,
      imageOutputKeywords,
    ),
    maxOutput: pick(model.maxOutput, knownModel?.maxOutput) ?? undefined,
    pricing: pick(formatPricing(model?.pricing), formatPricing(knownModel?.pricing)) ?? undefined,
    reasoning: ability(model.reasoning, knownModel?.abilities?.reasoning, reasoningKeywords),
    releasedAt: processReleasedAt(model, knownModel),
    search: ability(model.search, knownModel?.abilities?.search, searchKeywords),
    type: modelType,
    // current, only image model use the parameters field
    ...(modelType === 'image' && {
      parameters: knownModel?.parameters ?? model.parameters,
    }),
    ...(mergedSettings ? { settings: mergedSettings } : {}),
    video: ability(model.video, knownModel?.abilities?.video, videoKeywords),
    vision: ability(model.vision, knownModel?.abilities?.vision, visionKeywords),
  };
};

/**
 * Process model list for a single provider
 * @param modelList Model list
 * @param config Provider configuration
 * @param provider Provider type (optional, used to prioritize matching corresponding local configuration, will only attempt to override enabled from local configuration when provider is provided)
 * @returns Processed model card list
 */
export const processModelList = async (
  modelList: Array<{ id: string; sdkType?: ChatModelCard['sdkType'] }>,
  config: ModelProcessorConfig,
  provider?: ModelProviderKey,
): Promise<ChatModelCard[]> => {
  const { loadModels } = await import('model-bank');
  const builtinModels = await loadModels();

  // If provider is provided, try to get the local configuration for that provider
  const providerLocalConfig = await getProviderLocalConfig(provider);

  return Promise.all(
    modelList.map(async (model) => {
      if (!model?.id) {
        return undefined;
      }

      const knownModel = await findKnownModel(model.id, provider, builtinModels);
      const processedModel = processModelCard(model, config, knownModel);

      // If provider is provided and has local configuration, try to get the model's enabled status from it
      const providerLocalModelConfig = getModelLocalEnableConfig(
        providerLocalConfig as any[],
        model,
      );

      // If model is found in local configuration, use its enabled status
      if (
        processedModel &&
        providerLocalModelConfig &&
        typeof providerLocalModelConfig.enabled === 'boolean'
      ) {
        processedModel.enabled = providerLocalModelConfig.enabled;
      }

      return processedModel;
    }),
  ).then((results) => results.filter((result) => !!result));
};

/**
 * Process model list for mixed providers
 * @param modelList Model list
 * @param providerid Optional provider ID, used to get its local configuration file
 * @param options Optional processing options
 * @returns Processed model card list
 */
export const processMultiProviderModelList = async (
  modelList: Array<{ id: string; reasoning?: boolean; sdkType?: ChatModelCard['sdkType'] }>,
  providerid?: ModelProviderKey,
  options?: Pick<ProcessModelCardOptions, 'preferCardValues'>,
): Promise<ChatModelCard[]> => {
  const { loadModels } =
    (await import('@lobechat/business-model-bank/model-config')) as BusinessModelConfigModule;
  const builtinModels = await loadModels();

  // If providerid is provided, try to get the local configuration for that provider
  const providerLocalConfig = await getProviderLocalConfig(providerid);

  return Promise.all(
    modelList.map(async (model) => {
      const detectedProvider = detectModelProvider(model.id);
      const config = MODEL_LIST_CONFIGS[detectedProvider];

      const knownModel = await findKnownModel(model.id, detectedProvider, builtinModels);

      const cardDisablesReasoning =
        (options?.preferCardValues ?? false) && model.reasoning === false;
      const includeKnownExtendParams =
        !cardDisablesReasoning &&
        (providerid === 'aihubmix' ||
          providerid === 'lobebase' ||
          providerid === 'newapi' ||
          detectedProvider === 'openai' ||
          detectedProvider === 'google');
      const includeSearchSettings =
        providerid === 'aihubmix' || providerid === 'lobebase' || providerid === 'newapi';

      // If providerid is provided and has local configuration, try to get the model's enabled status from it
      const providerLocalModelConfig = getModelLocalEnableConfig(
        providerLocalConfig as any[],
        model,
      );

      const processedModel = processModelCard(model, config, knownModel, {
        includeKnownExtendParams,
        includeSearchSettings,
        preferCardValues: options?.preferCardValues,
      });

      if (processedModel && includeSearchSettings && providerLocalModelConfig?.settings) {
        const localSettings = providerLocalModelConfig.settings as AiModelSettings | undefined;
        const searchImpl = localSettings?.searchImpl;
        const searchProvider = localSettings?.searchProvider;

        if (searchImpl || searchProvider) {
          const updatedSettings: AiModelSettings = processedModel.settings
            ? { ...processedModel.settings }
            : ({} as AiModelSettings);

          if (searchImpl) {
            updatedSettings.searchImpl = searchImpl;
          }

          if (searchProvider) {
            updatedSettings.searchProvider = searchProvider;
          }

          processedModel.settings =
            Object.keys(updatedSettings).length > 0 ? updatedSettings : undefined;
        }
      }

      // If model is found in local configuration, use its enabled status
      if (
        processedModel &&
        providerLocalModelConfig &&
        typeof providerLocalModelConfig.enabled === 'boolean'
      ) {
        processedModel.enabled = providerLocalModelConfig.enabled;
      }

      return processedModel;
    }),
  ).then((results) => results.filter((result) => !!result));
};
