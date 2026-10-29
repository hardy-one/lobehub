import { type LobeChatDatabase } from '@lobechat/database';
import debug from 'debug';
import urlJoin from 'url-join';

import { FileModel } from '@/database/models/file';
import { fileEnv } from '@/envs/file';
import { getRedisConfig } from '@/envs/redis';
import { initializeRedis, isRedisEnabled } from '@/server/modules/Redis';
import { FileS3 } from '@/server/modules/S3';

import type { FileServiceImpl, PreSignedUpload } from './type';

const log = debug('lobe-file:s3');

const PRESIGNED_PREVIEW_CACHE_SAFETY_SECONDS = 60;
/**
 * Ceiling for how long one presigned preview URL is reused. Every re-sign rewrites
 * the `X-Amz-*` query on that file's entry in stored conversation history, which
 * breaks the provider's prefix cache from that message onward. Provider caches are
 * measured in hours to days (DeepSeek documents "a few hours to a few days"), so a
 * short ceiling would churn URLs in exactly the sessions that are cheapest to keep
 * warm. Never longer than the provider cache can plausibly live, so the link is not
 * refreshed far past the point any of it still pays off.
 */
const PRESIGNED_PREVIEW_CACHE_MAX_SECONDS = 86_400;
const PRESIGNED_PREVIEW_CACHE_KEY_PREFIX = 'file:presigned-preview:';

interface PresignedPreviewCacheEntry {
  expiresAt: number;
  url: string;
}

const presignedPreviewUrlCache = new Map<string, PresignedPreviewCacheEntry>();

/**
 * Origins whose objects this server can read through its own storage client.
 * `S3_INTERNAL_ENDPOINT` differs from `S3_ENDPOINT` only for server-side
 * requests, but a presigned URL is always signed against the public endpoint,
 * so both are matched. Resolved per call so configuration changes stay visible.
 */
const getSelfStorageOrigins = () =>
  new Set(
    [fileEnv.S3_ENDPOINT, fileEnv.S3_INTERNAL_ENDPOINT]
      .map((endpoint) => (endpoint ? parseOrigin(endpoint)?.origin : undefined))
      .filter((origin): origin is string => Boolean(origin)),
  );

function parseOrigin(url: string): URL | undefined {
  try {
    return new URL(url);
  } catch {
    return undefined;
  }
}

const createPresignedPreviewCacheKey = (key: string, expiresIn: number) =>
  `${PRESIGNED_PREVIEW_CACHE_KEY_PREFIX}${expiresIn}:${key}`;

const getPresignedPreviewCacheTtlSeconds = (expiresInSeconds: number) =>
  Math.min(
    Math.max(expiresInSeconds - PRESIGNED_PREVIEW_CACHE_SAFETY_SECONDS, 0),
    PRESIGNED_PREVIEW_CACHE_MAX_SECONDS,
  );

/**
 * S3-based file service implementation
 */
export class S3StaticFileImpl implements FileServiceImpl {
  private readonly s3: FileS3;
  private readonly db: LobeChatDatabase;

  constructor(db: LobeChatDatabase) {
    this.db = db;
    this.s3 = new FileS3();
  }

  async deleteFile(key: string) {
    return this.s3.deleteFile(key);
  }

  async deleteFiles(keys: string[]) {
    return this.s3.deleteFiles(keys);
  }

  async listFileKeys(prefix: string, limit?: number): Promise<string[]> {
    return this.s3.listFileKeys(prefix, limit);
  }

  async listFileObjects(prefix: string, limit?: number) {
    return this.s3.listFileObjects(prefix, limit);
  }

  async getFileContent(key: string, byteLength?: number): Promise<string> {
    return byteLength === undefined
      ? this.s3.getFileContent(key)
      : this.s3.getFileContent(key, byteLength);
  }

  async getFileByteArray(key: string): Promise<Uint8Array> {
    return this.s3.getFileByteArray(key);
  }

  async createPreSignedUrl(key: string): Promise<string> {
    return this.s3.createPreSignedUrl(key);
  }

  async createPreSignedUpload(
    key: string,
    options?: { private?: boolean },
  ): Promise<PreSignedUpload> {
    return options
      ? this.s3.createPreSignedUpload(key, undefined, options)
      : this.s3.createPreSignedUpload(key);
  }

  async getFileMetadata(key: string): Promise<{ contentLength: number; contentType?: string }> {
    return this.s3.getFileMetadata(key);
  }

  async createPreSignedUrlForPreview(key: string, expiresIn?: number): Promise<string> {
    return this.s3.createPreSignedUrlForPreview(key, expiresIn);
  }

  async createPreSignedUrlForDownload(
    key: string,
    fileName: string,
    expiresIn?: number,
  ): Promise<string> {
    return this.s3.createPreSignedUrlForDownload(key, fileName, expiresIn);
  }

  private async getStorageKeyFromUrl(url: string): Promise<string> {
    if (!url.startsWith('http://') && !url.startsWith('https://')) return url;

    const extractedKey = await this.getKeyFromFullUrl(url);
    if (!extractedKey) {
      throw new Error('Key not found from url: ' + url);
    }

    return extractedKey;
  }

  async createDownloadUrl(url: string, fileName: string, expiresIn?: number): Promise<string> {
    const key = await this.getStorageKeyFromUrl(url);

    return this.createPreSignedUrlForDownload(key, fileName, expiresIn);
  }

  private async getCachedPreSignedUrlForPreview(key: string, expiresIn?: number): Promise<string> {
    const expiresInSeconds = expiresIn ?? fileEnv.S3_PREVIEW_URL_EXPIRE_IN;
    const cacheKey = createPresignedPreviewCacheKey(key, expiresInSeconds);
    const ttlSeconds = getPresignedPreviewCacheTtlSeconds(expiresInSeconds);
    const now = Date.now();
    const cached = presignedPreviewUrlCache.get(cacheKey);

    if (cached && cached.expiresAt > now) {
      return cached.url;
    }

    try {
      const redisConfig = getRedisConfig();
      const redis = isRedisEnabled(redisConfig) ? await initializeRedis(redisConfig) : null;
      const cachedUrl = await redis?.get(cacheKey);

      if (cachedUrl) {
        if (ttlSeconds > 0) {
          presignedPreviewUrlCache.set(cacheKey, {
            expiresAt: now + ttlSeconds * 1000,
            url: cachedUrl,
          });
        }

        return cachedUrl;
      }
    } catch (error) {
      log('Failed to read presigned preview URL cache from Redis: %O', error);
    }

    const url = await this.createPreSignedUrlForPreview(key, expiresIn);

    if (ttlSeconds > 0) {
      presignedPreviewUrlCache.set(cacheKey, {
        expiresAt: now + ttlSeconds * 1000,
        url,
      });

      try {
        const redisConfig = getRedisConfig();
        const redis = isRedisEnabled(redisConfig) ? await initializeRedis(redisConfig) : null;
        await redis?.set(cacheKey, url, { ex: ttlSeconds });
      } catch (error) {
        log('Failed to write presigned preview URL cache to Redis: %O', error);
      }
    }

    return url;
  }

  async createCachedPreSignedUrlForPreview(
    url?: string | null,
    expiresIn?: number,
  ): Promise<string> {
    if (!url) return '';

    const key = await this.getStorageKeyFromUrl(url);

    return await this.getCachedPreSignedUrlForPreview(key, expiresIn);
  }

  async uploadContent(path: string, content: string) {
    return this.s3.uploadContent(path, content);
  }

  async getFullFileUrl(url?: string | null, expiresIn?: number): Promise<string> {
    if (!url) return '';

    const key = await this.getStorageKeyFromUrl(url);

    // If bucket is not set public read, or S3_PUBLIC_DOMAIN is not configured,
    // reuse the same presigned preview URL briefly so repeated chat turns keep
    // stable media URLs and can reuse provider-side prefix caches.
    const publicUrlBase = fileEnv.S3_SET_ACL ? fileEnv.S3_PUBLIC_DOMAIN : undefined;
    if (!publicUrlBase) {
      return await this.getCachedPreSignedUrlForPreview(key, expiresIn);
    }

    if (fileEnv.S3_ENABLE_PATH_STYLE) {
      return urlJoin(publicUrlBase, fileEnv.S3_BUCKET!, key);
    }

    return urlJoin(publicUrlBase, key);
  }

  /**
   * Objects behind one of the server's own storage origins, or behind the
   * `/f/{fileId}` proxy, are read straight from storage. Everything else (user
   * pasted URLs, provider callbacks) stays on the caller's HTTP transport, so
   * SSRF protection there is unaffected.
   */
  async readObjectByUrl(url: string): Promise<Uint8Array | undefined> {
    if (!this.isOwnStorageUrl(url)) return undefined;

    const key = await this.getKeyFromFullUrl(url);
    if (!key) return undefined;

    return this.getFileByteArray(key);
  }

  private isOwnStorageUrl(url: string): boolean {
    const origin = parseOrigin(url);
    if (!origin) return false;

    // The proxy path carries the file id, so the origin alone decides; there is
    // no bucket to match against and `getKeyFromFullUrl` resolves the record.
    if (origin.pathname.startsWith('/f/')) return true;

    if (!getSelfStorageOrigins().has(origin.origin)) return false;

    // Path style keeps the bucket in the path; virtual-host style puts it in
    // the hostname, which the origin check above cannot see.
    return (
      !fileEnv.S3_ENABLE_PATH_STYLE ||
      !fileEnv.S3_BUCKET ||
      origin.pathname.startsWith(`/${fileEnv.S3_BUCKET}/`)
    );
  }

  async getKeyFromFullUrl(url: string): Promise<string | null> {
    try {
      const urlObject = new URL(url);
      const { pathname } = urlObject;

      // Case 1: File proxy URL pattern /f/{fileId} - query database for S3 key
      if (pathname.startsWith('/f/')) {
        const fileId = pathname.slice(3); // Remove '/f/' prefix
        const file = await FileModel.getFileById(this.db, fileId);
        return file?.url ?? null;
      }

      // Case 2: Legacy S3 URL - extract key from pathname
      if (fileEnv.S3_ENABLE_PATH_STYLE) {
        if (!fileEnv.S3_BUCKET) {
          return pathname.startsWith('/') ? pathname.slice(1) : pathname;
        }
        const bucketPrefix = `/${fileEnv.S3_BUCKET}/`;
        if (pathname.startsWith(bucketPrefix)) {
          return pathname.slice(bucketPrefix.length);
        }
        return pathname.startsWith('/') ? pathname.slice(1) : pathname;
      }

      // Virtual-hosted-style: path is /<key>
      return pathname.slice(1);
    } catch {
      // If url is not a valid URL, return null
      return null;
    }
  }

  async uploadMedia(key: string, buffer: Buffer): Promise<{ key: string }> {
    await this.s3.uploadMedia(key, buffer);
    return { key };
  }

  async uploadBuffer(
    key: string,
    buffer: Buffer,
    contentType: string,
    options?: { abortSignal?: AbortSignal; private?: boolean },
  ): Promise<{ key: string }> {
    await this.s3.uploadBuffer(key, buffer, contentType, undefined, options);
    return { key };
  }

  async uploadStream(
    key: string,
    chunks: AsyncIterable<string | Uint8Array>,
    contentType: string,
    options?: { abortSignal?: AbortSignal; private?: boolean },
  ): Promise<{ key: string; size: number }> {
    const { size } = await this.s3.uploadStream(key, chunks, contentType, options);
    return { key, size };
  }
}
