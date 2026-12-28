import {
  isResponsesApiSupportedSdkType,
  RESPONSE_API_SUPPORTED_SDK_TYPES,
} from '@lobechat/const/aiProvider';

import { type AiProviderSettings } from '@/types/aiProvider';

export { isResponsesApiSupportedSdkType, RESPONSE_API_SUPPORTED_SDK_TYPES };

interface NormalizeProviderSettingsParams {
  nextSettings?: AiProviderSettings;
  previousSettings?: AiProviderSettings;
}

export const normalizeProviderSettings = ({
  nextSettings,
  previousSettings,
}: NormalizeProviderSettingsParams): AiProviderSettings | undefined => {
  const mergedSettings = {
    ...previousSettings,
    ...nextSettings,
  };

  const sdkType = mergedSettings.sdkType;

  if (isResponsesApiSupportedSdkType(sdkType)) {
    return {
      ...mergedSettings,
      supportResponsesApi: true,
    };
  }

  const { supportResponsesApi: _removedSupportResponsesApi, ...restSettings } = mergedSettings;

  if (Object.keys(restSettings).length === 0) return undefined;

  return restSettings;
};
