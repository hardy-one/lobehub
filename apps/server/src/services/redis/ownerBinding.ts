import { RedisKeys } from '@/server/modules/Redis';

import { getRedisServiceClient } from './client';

export const OWNER_BINDING_TTL_SECONDS = 15 * 60;

/** Wrong codes one sender may spend before the current code stops accepting them from it. */
export const OWNER_BINDING_SENDER_MAX_ATTEMPTS = 5;

/** Bot-wide ceiling on wrong codes per short window, so a flood cannot trial at line rate. */
export const OWNER_BINDING_GLOBAL_MAX_ATTEMPTS = 20;
export const OWNER_BINDING_GLOBAL_WINDOW_SECONDS = 60;

/**
 * Claim the current code, counting wrong guesses against the sender and, over a short window,
 * against the bot. Counters live inside the code's own record, so a code issued later starts
 * clean, and the counting stays atomic with the claim.
 *
 * ARGV: code, sender id, sender ceiling, global ceiling, window millis, now millis.
 * Returns 1 claimed, 0 invalid, -1 already claimed, -2 throttled.
 */
const CLAIM_SCRIPT = `
local raw = redis.call('GET', KEYS[1])
if not raw then return 0 end
local state = cjson.decode(raw)
local now = tonumber(ARGV[6])
if not state.globalResetAt or now >= state.globalResetAt then
  state.global = 0
  state.globalResetAt = now + tonumber(ARGV[5])
end
local attempts = state.attempts or {}
local senderAttempts = attempts[ARGV[2]] or 0
if senderAttempts >= tonumber(ARGV[3]) or state.global >= tonumber(ARGV[4]) then return -2 end

local ttl = redis.call('PTTL', KEYS[1])
if ttl <= 0 then return 0 end

if state.code ~= ARGV[1] then
  attempts[ARGV[2]] = senderAttempts + 1
  state.attempts = attempts
  state.global = state.global + 1
  redis.call('SET', KEYS[1], cjson.encode(state), 'PX', ttl)
  return 0
end
if state.claimed then return -1 end
state.claimed = true
state.attempts = {}
redis.call('SET', KEYS[1], cjson.encode(state), 'PX', ttl)
return 1
`;

const COMPLETE_SCRIPT = `
local raw = redis.call('GET', KEYS[1])
if not raw then return 0 end
local state = cjson.decode(raw)
if state.code ~= ARGV[1] or not state.claimed then return 0 end
return redis.call('DEL', KEYS[1])
`;

const RELEASE_SCRIPT = `
local raw = redis.call('GET', KEYS[1])
if not raw then return 0 end
local state = cjson.decode(raw)
if state.code ~= ARGV[1] or not state.claimed then return 0 end
local ttl = redis.call('PTTL', KEYS[1])
if ttl <= 0 then return 0 end
state.claimed = false
redis.call('SET', KEYS[1], cjson.encode(state), 'PX', ttl)
return 1
`;

type OwnerBindingClaimResult = 'claimed' | 'invalid' | 'throttled' | 'unavailable';
type OwnerBindingCompleteResult = 'consumed' | 'invalid' | 'unavailable';

export const ownerBinding = {
  /** Store the bot's only current owner code, replacing any prior code. */
  async issue(platform: string, applicationId: string, code: string): Promise<number | null> {
    try {
      const redis = await getRedisServiceClient('ownerBinding');
      if (!redis) return null;

      const expiresAt = Date.now() + OWNER_BINDING_TTL_SECONDS * 1000;
      const result = await redis.set(
        RedisKeys.ownerBinding.code(platform, applicationId),
        JSON.stringify({ attempts: {}, claimed: false, code, global: 0 }),
        { ex: OWNER_BINDING_TTL_SECONDS },
      );
      return result === 'OK' ? expiresAt : null;
    } catch (error) {
      console.error('[redis:owner-binding] Failed to issue code:', error);
      return null;
    }
  },

  /** Claim the current code while the corresponding provider update is persisted. */
  async claim(
    platform: string,
    applicationId: string,
    code: string,
    senderId: string,
  ): Promise<OwnerBindingClaimResult> {
    try {
      const redis = await getRedisServiceClient('ownerBinding');
      if (!redis) return 'unavailable';

      const result = await redis.eval<number>(
        CLAIM_SCRIPT,
        1,
        RedisKeys.ownerBinding.code(platform, applicationId),
        code,
        senderId,
        OWNER_BINDING_SENDER_MAX_ATTEMPTS,
        OWNER_BINDING_GLOBAL_MAX_ATTEMPTS,
        OWNER_BINDING_GLOBAL_WINDOW_SECONDS * 1000,
        Date.now(),
      );
      if (result === 1) return 'claimed';
      if (result === -2) return 'throttled';

      return result === 0 || result === -1 ? 'invalid' : 'unavailable';
    } catch (error) {
      console.error('[redis:owner-binding] Failed to claim code:', error);
      return 'unavailable';
    }
  },

  /** Consume the claimed code after the provider update has succeeded. */
  async complete(
    platform: string,
    applicationId: string,
    code: string,
  ): Promise<OwnerBindingCompleteResult> {
    try {
      const redis = await getRedisServiceClient('ownerBinding');
      if (!redis) return 'unavailable';

      const result = await redis.eval<number>(
        COMPLETE_SCRIPT,
        1,
        RedisKeys.ownerBinding.code(platform, applicationId),
        code,
      );
      return result === 1 ? 'consumed' : 'invalid';
    } catch (error) {
      console.error('[redis:owner-binding] Failed to complete code:', error);
      return 'unavailable';
    }
  },

  /** Release a claimed code if the provider update failed. */
  async release(platform: string, applicationId: string, code: string): Promise<void> {
    try {
      const redis = await getRedisServiceClient('ownerBinding');
      if (!redis) return;

      await redis.eval<number>(
        RELEASE_SCRIPT,
        1,
        RedisKeys.ownerBinding.code(platform, applicationId),
        code,
      );
    } catch (error) {
      console.error('[redis:owner-binding] Failed to release code claim:', error);
    }
  },
};
