import { isSSRFBlockedError, ssrfSafeFetch } from '@lobechat/ssrf-safe-fetch';
import { readBlobWithLimit } from '@lobechat/utils/imageToBase64';

export const MAX_SEARCH_IMAGE_BYTES = 5 * 1024 * 1024;
export const SEARCH_IMAGE_FETCH_TIMEOUT_MS = 15_000;

export type SupportedImageMediaType = 'image/gif' | 'image/jpeg' | 'image/png' | 'image/webp';

const PNG_MAGIC = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);

const WEB_IMAGE_URL_ERROR_MESSAGES = new Set([
  'image URLs with embedded credentials are not supported',
  'invalid image URL',
  'only http(s) image URLs are supported',
]);

export const sniffImageMediaType = (buffer: Buffer): SupportedImageMediaType | undefined => {
  if (buffer.length >= 3 && buffer[0] === 0xff && buffer[1] === 0xd8 && buffer[2] === 0xff) {
    return 'image/jpeg';
  }
  if (buffer.length >= PNG_MAGIC.length && buffer.subarray(0, PNG_MAGIC.length).equals(PNG_MAGIC)) {
    return 'image/png';
  }
  if (
    buffer.length >= 12 &&
    buffer.subarray(0, 4).toString('ascii') === 'RIFF' &&
    buffer.subarray(8, 12).toString('ascii') === 'WEBP'
  ) {
    return 'image/webp';
  }
  if (buffer.length >= 4 && buffer.subarray(0, 4).toString('ascii') === 'GIF8') {
    return 'image/gif';
  }
};

export const validateWebImageUrl = (url: string): string | undefined => {
  let parsed: URL;
  try {
    parsed = new URL(url);
  } catch {
    return 'invalid image URL';
  }

  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    return 'only http(s) image URLs are supported';
  }
  if (parsed.username || parsed.password) {
    return 'image URLs with embedded credentials are not supported';
  }
};

export const validateWebImageBuffer = (
  buffer: Buffer,
  maxBytes: number = MAX_SEARCH_IMAGE_BYTES,
): SupportedImageMediaType => {
  if (buffer.byteLength === 0) throw new Error('empty image response');
  if (buffer.byteLength > maxBytes) {
    throw new RangeError(`image exceeds the ${maxBytes}-byte download limit`);
  }

  const mediaType = sniffImageMediaType(buffer);
  if (!mediaType) {
    throw new Error('unsupported image format (only JPEG, PNG, WebP, and GIF are supported)');
  }

  return mediaType;
};

export interface DownloadWebImageOptions {
  maxBytes?: number;
  /** Names the caller in the large-allocation log. */
  op?: string;
  timeoutMs?: number;
}

export const downloadImage = async (
  url: string,
  {
    maxBytes = MAX_SEARCH_IMAGE_BYTES,
    op = 'downloadSearchImage',
    timeoutMs = SEARCH_IMAGE_FETCH_TIMEOUT_MS,
  }: DownloadWebImageOptions = {},
): Promise<{ buffer: Buffer; mediaType: SupportedImageMediaType }> => {
  const urlError = validateWebImageUrl(url);
  if (urlError) throw new Error(urlError);

  const response = await ssrfSafeFetch(
    url,
    { signal: AbortSignal.timeout(timeoutMs) },
    { maxContentLength: maxBytes + 1 },
  );

  if (!response.ok) {
    await response.body?.cancel().catch(() => {});
    throw new Error(`HTTP ${response.status}`);
  }

  const blob = await readBlobWithLimit(response, maxBytes, op);
  const buffer = Buffer.from(await blob.arrayBuffer());
  const mediaType = validateWebImageBuffer(buffer, maxBytes);

  return { buffer, mediaType };
};

/** Whether the error, or a wrapped `cause`, is an AbortSignal timeout. */
export const isImageDownloadTimeout = (error: unknown): boolean => {
  const seen = new Set<unknown>();
  let current: unknown = error;
  while (current && typeof current === 'object' && !seen.has(current)) {
    seen.add(current);
    const { name } = current as { name?: unknown };
    if (name === 'TimeoutError' || name === 'AbortError') return true;
    current = (current as { cause?: unknown }).cause;
  }
  return false;
};

/**
 * Per-image download failure text. Fetch errors never echo the request URL
 * (which can carry credentials or tokens) except for our own validation messages.
 */
export const describeWebImageFetchError = (error: unknown): string => {
  if (error instanceof RangeError) return error.message;
  if (isSSRFBlockedError(error)) return 'image URL is blocked by SSRF protection';
  if (isImageDownloadTimeout(error)) return 'image download timed out after 15s';

  if (error instanceof Error) {
    if (error.message.startsWith('unsupported image format')) return error.message;
    if (WEB_IMAGE_URL_ERROR_MESSAGES.has(error.message)) return error.message;
    if (/^HTTP \d+$/.test(error.message)) return error.message;
  }

  return 'failed to fetch image';
};
