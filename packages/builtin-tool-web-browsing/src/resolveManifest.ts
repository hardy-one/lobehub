import type { BuiltinManifestResolver, ImageSearchMode } from '@lobechat/types';

import { WebBrowsingManifest } from './manifest';
import { WebBrowsingApiName } from './types';

const SEARCH_CATEGORY_OPTIONS = ['general', 'images', 'news', 'science', 'videos'];

const IMAGE_RESULT_GUIDANCE =
  "For image results, `title` is the source page title, `imageAlt` is the image's own alt description, `content` is the result summary, `imgSrc` is the display image URL, and `url` is the source page. Pick suitable images by title, `imageAlt`, and summary, then show a few relevant images in Markdown (`![](imgSrc)`) with the source `url` credited instead of only listing web links; you do not need to view every image. When the summary is not enough to judge visual details (such as color, background, composition, or style) or candidates are hard to choose between, use `fetchSingleImage` to view one image or `fetchMultiImage` to view up to 12 candidates and compare them before showing them to the user. `imgSrc` links are temporary (~7 days), so use them as-is and do not promise permanence.";

export const buildSearchApiSpec = (modes?: readonly ImageSearchMode[]) => {
  const knownModes = modes !== undefined;
  const textToImage = !knownModes || modes.includes('text_to_image');
  const imageToImage = !knownModes || modes.includes('image_to_image');
  const includeImagesCategory = textToImage;

  let description = `Search the web with automatic engine selection. Supports web search, text-to-image search with searchCategories: ["images"], and image-to-image search with image.ref (preferred; use an image ref from <files_info>) or image.url (a public image URL). Search results may carry a score (0-3, where 1.5 or above marks a high-quality hit) and an authority (0-4, where 3 or above marks a highly authoritative source); when sources conflict, prefer the higher-authority one. ${IMAGE_RESULT_GUIDANCE}`;

  if (modes !== undefined) {
    if (textToImage && imageToImage) {
      description = `Search the web with automatic engine selection. Supports web search, text-to-image search with searchCategories: ["images"], and image-to-image search with image.ref (preferred; use an image ref from <files_info>) or image.url (a public image URL). Search results may carry a score (0-3, where 1.5 or above marks a high-quality hit) and an authority (0-4, where 3 or above marks a highly authoritative source); when sources conflict, prefer the higher-authority one. ${IMAGE_RESULT_GUIDANCE}`;
    } else if (textToImage) {
      description = `Search the web with automatic engine selection. Supports web search and text-to-image search with searchCategories: ["images"]. Image-to-image search is not supported: when the user supplies an image, extract its visual features and search with text. Search results may carry a score (0-3, where 1.5 or above marks a high-quality hit) and an authority (0-4, where 3 or above marks a highly authoritative source); when sources conflict, prefer the higher-authority one. ${IMAGE_RESULT_GUIDANCE}`;
    } else if (imageToImage) {
      description = `Search the web with automatic engine selection. Supports web search and image-to-image search with image.ref (preferred; use an image ref from <files_info>) or image.url (a public image URL). Text-to-image search is not supported, so do not rely on searchCategories: ["images"] to find images. Search results may carry a score (0-3, where 1.5 or above marks a high-quality hit) and an authority (0-4, where 3 or above marks a highly authoritative source); when sources conflict, prefer the higher-authority one. ${IMAGE_RESULT_GUIDANCE}`;
    } else {
      description =
        'Search the web with automatic engine selection. Image search is not enabled in this environment, so use web search only and do not pass image-search parameters. Search results may carry a score (0-3, where 1.5 or above marks a high-quality hit) and an authority (0-4, where 3 or above marks a highly authoritative source); when sources conflict, prefer the higher-authority one.';
    }
  } else {
    description +=
      ' Image-search availability depends on enabled server providers. If a requested mode returns ImageSearchNotSupported, stop retrying it and switch to a supported mode or explain how to enable a provider with image-search support.';
  }

  const properties: Record<string, any> = {
    query: {
      description:
        'Non-empty keywords for web search and text-to-image search; for image-to-image search, a short optional supporting description.',
      type: 'string',
    },
  };

  if (imageToImage) {
    properties.image = {
      additionalProperties: false,
      description:
        'Reference image for image-to-image search. Prefer ref from <files_info>; otherwise provide a public image URL. Optionally include normalized crop bounds in region.',
      properties: {
        ref: {
          description: 'Image ref from <files_info>, such as msg_abc123.image_1.',
          type: 'string',
        },
        region: {
          additionalProperties: false,
          properties: {
            x_max: { maximum: 1, minimum: 0, type: 'number' },
            x_min: { maximum: 1, minimum: 0, type: 'number' },
            y_max: { maximum: 1, minimum: 0, type: 'number' },
            y_min: { maximum: 1, minimum: 0, type: 'number' },
          },
          type: 'object',
        },
        url: {
          description: 'Public http(s) image URL. Do not use a private or local URL.',
          type: 'string',
        },
      },
      type: 'object',
    };
  }

  properties.searchCategories = {
    description: 'Optional categories',
    items: {
      enum: includeImagesCategory
        ? SEARCH_CATEGORY_OPTIONS
        : SEARCH_CATEGORY_OPTIONS.filter((category) => category !== 'images'),
      type: 'string',
    },
    type: 'array',
  };
  properties.searchTimeRange = {
    description: 'Optional time range',
    enum: ['anytime', 'day', 'week', 'month', 'year'],
    type: 'string',
  };

  return {
    description,
    parameters: {
      additionalProperties: false,
      properties,
      required: ['query'],
      type: 'object',
    },
  };
};

export const resolveWebBrowsingManifest: BuiltinManifestResolver = (context) => {
  if (context.searchImageModes === undefined) return WebBrowsingManifest;

  return {
    ...WebBrowsingManifest,
    api: WebBrowsingManifest.api.map((api) =>
      api.name === WebBrowsingApiName.search
        ? { ...api, ...buildSearchApiSpec(context.searchImageModes) }
        : api,
    ),
  };
};
