/**
 * SDK types whose OpenAI-compatible endpoint speaks the Responses API contract.
 * Shared by the provider settings UI and the server runtime so both read the
 * switch the same way. Plain strings on purpose: this module imports nothing,
 * so it resolves from every workspace.
 */
export const RESPONSE_API_SUPPORTED_SDK_TYPES = ['openai', 'router'] as const;

export const isResponsesApiSupportedSdkType = (sdkType?: string | null): boolean =>
  !!sdkType && (RESPONSE_API_SUPPORTED_SDK_TYPES as readonly string[]).includes(sdkType);
