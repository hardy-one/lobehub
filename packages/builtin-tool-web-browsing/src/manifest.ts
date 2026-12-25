import type { BuiltinToolManifest } from '@lobechat/types';

import { CRAWL_MAX_URLS } from './const';
import { buildSearchApiSpec } from './resolveManifest';
import { systemPrompt } from './systemRole';
import { WebBrowsingApiName } from './types';

export { resolveWebBrowsingManifest } from './resolveManifest';

export const WebBrowsingManifest: BuiltinToolManifest = {
  api: [
    {
      ...buildSearchApiSpec(),
      maxCallsPerOperation: 10,
      name: WebBrowsingApiName.search,
    },
    {
      description: 'Crawl one absolute http(s) HTML/text webpage URL.',
      name: WebBrowsingApiName.crawlSinglePage,
      parameters: {
        additionalProperties: false,
        properties: {
          offset: {
            description:
              'Omit on first read. To continue a truncated page without saving it again, use the 1-based line number in the result, including 1.',
            minimum: 1,
            type: 'integer',
          },
          url: {
            description: 'Absolute http(s) URL to crawl',
            type: 'string',
          },
        },
        required: ['url'],
        type: 'object',
      },
    },
    {
      description: 'Crawl multiple absolute http(s) HTML/text webpage URLs.',
      name: WebBrowsingApiName.crawlMultiPages,
      parameters: {
        additionalProperties: false,
        properties: {
          urls: {
            items: {
              description: 'Absolute http(s) URL to crawl',
              type: 'string',
            },
            maxItems: CRAWL_MAX_URLS,
            minItems: 1,
            type: 'array',
          },
        },
        required: ['urls'],
        type: 'object',
      },
    },
  ],
  identifier: 'lobe-web-browsing',
  meta: {
    avatar: '🌐',
    description:
      'Search the web for current information and crawl web pages to extract content. Supports automatic engine selection, categories, and time ranges.',
    readme:
      'Search the web for current information and crawl web pages to extract content. Supports automatic engine selection, categories, and time ranges for comprehensive research.',
    title: 'Web Browsing',
  },
  systemRole: systemPrompt(),
  type: 'builtin',
};
