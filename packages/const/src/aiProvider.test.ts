import { describe, expect, it } from 'vitest';

import { isResponsesApiSupportedSdkType, RESPONSE_API_SUPPORTED_SDK_TYPES } from './aiProvider';

describe('isResponsesApiSupportedSdkType', () => {
  it('should list openai and router as the supported sdk types', () => {
    expect(RESPONSE_API_SUPPORTED_SDK_TYPES).toEqual(['openai', 'router']);
  });

  it.each(['openai', 'router'])('should accept %s', (sdkType) => {
    expect(isResponsesApiSupportedSdkType(sdkType)).toBe(true);
  });

  it.each(['anthropic', 'google', 'azure', 'openai-responses', '', undefined, null])(
    'should reject %s',
    (sdkType) => {
      expect(isResponsesApiSupportedSdkType(sdkType)).toBe(false);
    },
  );
});
