/**
 * Shared zero-dependency runtime helpers for loading the frozen baseline
 * `apps/server/src/modules/KeyVaultsEncrypt/index.ts` and cross-checking
 * AES-GCM vectors with `node:crypto`.
 */

import assert from 'node:assert/strict';
import { createCipheriv, createDecipheriv } from 'node:crypto';
import { registerHooks } from 'node:module';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

export const REPO_ROOT = path.resolve(__dirname, '../..');
export const KEYVAULTS_MODULE_PATH = path.join(
  REPO_ROOT,
  'apps/server/src/modules/KeyVaultsEncrypt/index.ts',
);
export const VECTORS_PATH = path.join(
  REPO_ROOT,
  'docs/development/native-migration-assets/keyvaults-vectors.json',
);
export const BASELINE_COMMIT = '5270b46b30a5f292569709f82eb5d4a1cdc14bda';

// Register minimal module hooks so Node can import the unmodified TypeScript module
// directly in a clean worktree without node_modules installed.
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@/config/db') {
      return {
        shortCircuit: true,
        url: 'data:text/javascript,export const getServerDBConfig = () => ({ KEY_VAULTS_SECRET: process.env.KEY_VAULTS_SECRET, KEY_VAULTS_FALLBACK_SECRET: process.env.KEY_VAULTS_FALLBACK_SECRET });',
      };
    }
    if (specifier === '@/types/user/settings') {
      return {
        shortCircuit: true,
        url: 'data:text/javascript,export {};',
      };
    }
    return nextResolve(specifier, context);
  },
});

const keyVaultsMod = await import(pathToFileURL(KEYVAULTS_MODULE_PATH).href);
export const { KeyVaultsGateKeeper, getKeyVaultsSecrets, isKeyVaultsSecretBearerToken } =
  keyVaultsMod;

// Fixed deterministic test keys (non-production test-only values)
export const KEYS = {
  KEY_16_ACTIVE: Buffer.from('000102030405060708090a0b0c0d0e0f', 'hex').toString('base64'),
  KEY_16_FALLBACK: Buffer.from('f0f1f2f3f4f5f6f7f8f9fafbfcfdfeff', 'hex').toString('base64'),
  KEY_24_ACTIVE: Buffer.from(
    '101112131415161718191a1b1c1d1e1f2021222324252627',
    'hex',
  ).toString('base64'),
  // Same 32-byte test keys used in apps/server/src/modules/KeyVaultsEncrypt/index.test.ts (L16, L41)
  KEY_32_ACTIVE: 'Q10pwdq00KXUu9R+c8A8p4PSlIRWi7KwgUophBtkHVk=',
  KEY_32_ROTATED: 'ofQiJCXLF8mYemwfMWLOHoHimlPu91YmLfU7YZ4lreQ=',
  KEY_32_THIRD: Buffer.from(
    '202122232425262728292a2b2c2d2e2f303132333435363738393a3b3c3d3e3f',
    'hex',
  ).toString('base64'),
  KEY_INVALID_5: Buffer.from('short').toString('base64'),
  KEY_INVALID_31: Buffer.alloc(31, 0xab).toString('base64'),
};

export async function withEnv(activeSecret, fallbackSecret, fn) {
  const prevActive = process.env.KEY_VAULTS_SECRET;
  const prevFallback = process.env.KEY_VAULTS_FALLBACK_SECRET;

  if (activeSecret === undefined || activeSecret === null) {
    delete process.env.KEY_VAULTS_SECRET;
  } else {
    process.env.KEY_VAULTS_SECRET = activeSecret;
  }

  if (fallbackSecret === undefined || fallbackSecret === null) {
    delete process.env.KEY_VAULTS_FALLBACK_SECRET;
  } else {
    process.env.KEY_VAULTS_FALLBACK_SECRET = fallbackSecret;
  }

  try {
    return await fn();
  } finally {
    if (prevActive === undefined) delete process.env.KEY_VAULTS_SECRET;
    else process.env.KEY_VAULTS_SECRET = prevActive;

    if (prevFallback === undefined) delete process.env.KEY_VAULTS_FALLBACK_SECRET;
    else process.env.KEY_VAULTS_FALLBACK_SECRET = prevFallback;
  }
}

/**
 * Encrypts plaintext using the real `KeyVaultsGateKeeper.encrypt()` while injecting a
 * deterministic 12-byte IV via `globalThis.crypto.getRandomValues`.
 */
export async function encryptDeterministicWithGateKeeper(
  activeSecret,
  fallbackSecret,
  plaintext,
  ivHex,
) {
  const ivBytes = Buffer.from(ivHex, 'hex');
  assert.equal(ivBytes.length, 12, `Fixed IV must be 12 bytes, got ${ivBytes.length}`);

  return withEnv(activeSecret, fallbackSecret, async () => {
    const gk = await KeyVaultsGateKeeper.initWithEnvKey();
    const originalGetRandomValues = globalThis.crypto.getRandomValues.bind(globalThis.crypto);
    let called = false;

    globalThis.crypto.getRandomValues = (typedArray) => {
      if (!called && typedArray instanceof Uint8Array && typedArray.length === 12) {
        called = true;
        typedArray.set(ivBytes);
        return typedArray;
      }
      return originalGetRandomValues(typedArray);
    };

    try {
      const ciphertext = await gk.encrypt(plaintext);
      assert.equal(called, true, 'KeyVaultsGateKeeper.encrypt() did not request a 12-byte IV');
      return ciphertext;
    } finally {
      globalThis.crypto.getRandomValues = originalGetRandomValues;
    }
  });
}

/**
 * Independent reference encryption using `node:crypto` OpenSSL AES-GCM
 * (`aes-128-gcm` / `aes-192-gcm` / `aes-256-gcm`) with 16-byte AuthTag.
 */
export function nodeCryptoEncrypt(secretBase64, plaintext, ivHex) {
  const rawKey = Buffer.from(secretBase64, 'base64');
  const algoMap = { 16: 'aes-128-gcm', 24: 'aes-192-gcm', 32: 'aes-256-gcm' };
  const algo = algoMap[rawKey.length];
  assert.ok(algo, `Unsupported key length for node:crypto: ${rawKey.length}`);

  const iv = Buffer.from(ivHex, 'hex');
  const cipher = createCipheriv(algo, rawKey, iv, { authTagLength: 16 });
  const encrypted = Buffer.concat([cipher.update(Buffer.from(plaintext, 'utf8')), cipher.final()]);
  const authTag = cipher.getAuthTag();
  return `${iv.toString('hex')}:${authTag.toString('hex')}:${encrypted.toString('hex')}`;
}

/**
 * Independent reference decryption using `node:crypto` OpenSSL AES-GCM
 * with explicit 16-byte authTagLength (matching WebCrypto default tagLength=128 and Go cipher.NewGCM).
 */
export function nodeCryptoDecrypt(secretBase64, wireCiphertext) {
  const rawKey = Buffer.from(secretBase64, 'base64');
  const algoMap = { 16: 'aes-128-gcm', 24: 'aes-192-gcm', 32: 'aes-256-gcm' };
  const algo = algoMap[rawKey.length];
  assert.ok(algo, `Unsupported key length for node:crypto: ${rawKey.length}`);

  const parts = wireCiphertext.split(':');
  if (parts.length !== 3) {
    throw new Error('Invalid encrypted data format');
  }
  const iv = Buffer.from(parts[0], 'hex');
  const authTag = Buffer.from(parts[1], 'hex');
  const encrypted = Buffer.from(parts[2], 'hex');

  const decipher = createDecipheriv(algo, rawKey, iv, { authTagLength: 16 });
  decipher.setAuthTag(authTag);
  const plaintextBuf = Buffer.concat([decipher.update(encrypted), decipher.final()]);
  return plaintextBuf.toString('utf8');
}

export function flipHexByte(hexStr, byteIndex, xorMask) {
  const buf = Buffer.from(hexStr, 'hex');
  buf[byteIndex] ^= xorMask;
  return buf.toString('hex');
}

export function splitWire(wire) {
  const [ivHex, authTagHex, ciphertextHex] = wire.split(':');
  return { ivHex, authTagHex, ciphertextHex };
}
