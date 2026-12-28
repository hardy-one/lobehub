import {
  type ImageSearchMode,
  type SearchParams,
  type UniformSearchResponse,
  type UniformSearchResult,
} from '@lobechat/types';
import { TRPCError } from '@trpc/server';
import debug from 'debug';
import urlJoin from 'url-join';

import { normalizeSearchAuthority } from '../../score';
import { type SearchServiceImpl } from '../type';
import { type DeepSeekSearchParameters, type DeepSeekSearchResponse } from './type';

const log = debug('lobe-search:DeepSeek');

/**
 * DeepSeek rejects queries longer than this (counted in Unicode characters)
 */
const MAX_QUERY_LENGTH = 128;

const TIME_RANGE_DAYS: Record<string, number> = { day: 1, month: 30, week: 7, year: 365 };

/**
 * DeepSeek has no time-range parameter; it filters by the `after:` query operator instead
 */
const getTimeRangeOperator = (searchTimeRange?: string): string | undefined => {
  const days = searchTimeRange ? TIME_RANGE_DAYS[searchTimeRange] : undefined;
  if (days === undefined) return;

  const after = new Date(Date.now() - days * 86_400 * 1000).toISOString().slice(0, 10);

  return `after:${after}`;
};

export const truncateDeepSeekQuery = (query: string, maxLength = MAX_QUERY_LENGTH): string =>
  Array.from(query.trim()).slice(0, maxLength).join('').trim();

/**
 * Build the query sent to DeepSeek: append the time-range operator and truncate the
 * user's query so the whole string stays within the length limit instead of failing with 400
 */
export const buildDeepSeekQuery = (query: string, params: SearchParams = {}): string => {
  const operator = getTimeRangeOperator(params.searchTimeRange);
  const suffix = operator ? ` ${operator}` : '';
  const base = truncateDeepSeekQuery(query, MAX_QUERY_LENGTH - suffix.length);

  return `${base}${suffix}`;
};

const getImageSearchMode = (params: SearchParams): ImageSearchMode | undefined => {
  if (params.image) return 'image_to_image';
  if (params.searchCategories?.includes('images')) return 'text_to_image';
};

const parseHostname = (url?: string): string => {
  if (!url) return '';

  try {
    return new URL(url).hostname;
  } catch {
    return '';
  }
};

/**
 * DeepSeek implementation of the search service
 * @see https://api-docs.deepseek.com/zh-cn/guides/search
 */
export class DeepSeekImpl implements SearchServiceImpl {
  // DeepSeek picks its own sources, so retrying without `searchEngines` would repeat the same request
  readonly useAutoSearchEngineSelection = true;

  private get apiKey(): string | undefined {
    // Fall back to the model provider key so a single DeepSeek key enables search too
    return process.env.DEEPSEEK_SEARCH_API_KEY || process.env.DEEPSEEK_API_KEY;
  }

  /**
   * Whether this provider has the credentials it needs. The service asks every
   * provider before it blames a failed search on the providers themselves: a
   * deployment with no key configured has to hear that, not "every provider
   * returned an error".
   */
  isConfigured(): boolean {
    return !!this.apiKey;
  }

  private get baseUrl(): string {
    return 'https://api.deepseek.com';
  }

  get imageSearchModes(): readonly ImageSearchMode[] {
    return this.apiKey ? ['text_to_image', 'image_to_image'] : [];
  }

  async query(query: string, params: SearchParams = {}): Promise<UniformSearchResponse> {
    const imageSearchMode = getImageSearchMode(params);
    log(
      'Starting DeepSeek query (query length: %d, timeRange: %s, mode: %s)',
      query.length,
      params.searchTimeRange,
      imageSearchMode || 'web',
    );
    const endpoint = urlJoin(this.baseUrl, '/v1/tools/search');

    let body: DeepSeekSearchParameters;

    if (imageSearchMode === 'text_to_image') {
      const truncatedQuery = truncateDeepSeekQuery(query);
      if (!truncatedQuery) {
        throw new TRPCError({
          code: 'BAD_REQUEST',
          message: 'Text-to-image search requires a non-empty query.',
        });
      }

      body = {
        count: 10,
        need_content: false,
        query: truncatedQuery,
        type: 'text_to_image',
      };
    } else if (imageSearchMode === 'image_to_image') {
      const image = params.image!;
      const serializedImage = image.url
        ? {
            ...(image.region ? { region: image.region } : {}),
            url: image.url,
          }
        : image.base64
          ? {
              ...(image.region ? { region: image.region } : {}),
              base64: image.base64,
            }
          : undefined;

      if (!serializedImage) {
        throw new TRPCError({
          code: 'BAD_REQUEST',
          message: 'Image-to-image search requires image.url or image.base64.',
        });
      }

      const truncatedQuery = query.trim() ? truncateDeepSeekQuery(query) : undefined;
      body = {
        count: 10,
        image: serializedImage,
        need_content: false,
        type: 'image_to_image',
        ...(truncatedQuery ? { query: truncatedQuery } : {}),
      };
    } else {
      body = {
        count: 10,
        need_content: false,
        query: buildDeepSeekQuery(query, params),
      };
    }

    let response: Response;
    const startAt = Date.now();
    let costTime: number;
    try {
      log('Sending request to endpoint: %s', endpoint);
      response = await fetch(endpoint, {
        body: JSON.stringify(body),
        headers: {
          'Authorization': this.apiKey ? `Bearer ${this.apiKey}` : '',
          'Content-Type': 'application/json',
        },
        method: 'POST',
      });
      log('Received response with status: %d', response.status);
      costTime = Date.now() - startAt;
    } catch (error) {
      log.extend('error')('DeepSeek fetch error: %o', error);
      throw new TRPCError({
        cause: error,
        code: 'SERVICE_UNAVAILABLE',
        message: 'Failed to connect to DeepSeek.',
      });
    }

    if (!response.ok) {
      const errorBody = await response.text();
      log.extend('error')(
        `DeepSeek request failed with status ${response.status}: %s`,
        errorBody.length > 200 ? `${errorBody.slice(0, 200)}...` : errorBody,
      );
      let upstreamMessage: string | undefined;
      try {
        const parsedError = JSON.parse(errorBody) as {
          error?: { message?: unknown };
          message?: unknown;
        };
        const candidate = parsedError.error?.message ?? parsedError.message;
        if (typeof candidate === 'string' && candidate.trim()) upstreamMessage = candidate.trim();
      } catch {
        upstreamMessage = response.statusText;
      }

      throw new TRPCError({
        cause: errorBody,
        code: 'SERVICE_UNAVAILABLE',
        message: `DeepSeek search failed (HTTP ${response.status}): ${upstreamMessage || response.statusText || 'Unknown error'}`,
      });
    }

    try {
      const deepseekResponse = (await response.json()) as DeepSeekSearchResponse;

      const mappedResults = (deepseekResponse.results || []).map((result): UniformSearchResult => {
        const common = {
          authority: normalizeSearchAuthority(result.authority),
          engines: ['deepseek'],
          parsedUrl: parseHostname(result.url),
          publishedDate: result.date || undefined,
          score:
            typeof result.rerank_score === 'number' && Number.isFinite(result.rerank_score)
              ? result.rerank_score
              : -1,
          url: result.url,
        };

        if (imageSearchMode) {
          return {
            ...common,
            category: 'images',
            content: result.snippet || result.summary || '',
            imgSrc: result.image?.url || result.image?.originurl || undefined,
            thumbnail: result.image?.thumbnail_url || undefined,
            title: result.title || result.image?.image_alt || '',
          };
        }

        return {
          ...common,
          category: 'general',
          // `summary` is the longer excerpt DeepSeek prepares for model reading
          content: result.summary || result.snippet || '',
          title: result.title || '',
        };
      });

      log('Mapped %d results to SearchResult format', mappedResults.length);

      return {
        costTime,
        query,
        resultNumbers: mappedResults.length,
        results: mappedResults,
      };
    } catch (error) {
      log.extend('error')('Error parsing DeepSeek response: %o', error);
      throw new TRPCError({
        cause: error,
        code: 'INTERNAL_SERVER_ERROR',
        message: 'Failed to parse DeepSeek response.',
      });
    }
  }
}
