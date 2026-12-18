#!/usr/bin/env node
/**
 * Deterministic generator for `docs/development/native-migration-assets/keyvaults-vectors.json`.
 *
 * Every ciphertext is produced by the real unmodified `KeyVaultsGateKeeper.encrypt()`
 * from baseline `5270b46b30a` with fixed 12-byte IVs and cross-verified with `node:crypto`.
 *
 * Usage:
 *   node scripts/native-crypto/generate-keyvaults-vectors.mjs
 */

import assert from 'node:assert/strict';
import { mkdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  BASELINE_COMMIT,
  KEYS,
  KeyVaultsGateKeeper,
  REPO_ROOT,
  VECTORS_PATH,
  encryptDeterministicWithGateKeeper,
  flipHexByte,
  nodeCryptoEncrypt,
  splitWire,
  withEnv,
} from './keyvaults-runtime.mjs';

export async function generateVectorDocument() {
  const vectors = [];

  async function addRoundtripVector({ id, category, description, activeSecret, ivHex, plaintext }) {
    const rawKey = Buffer.from(activeSecret, 'base64');
    const ciphertext = await encryptDeterministicWithGateKeeper(
      activeSecret,
      null,
      plaintext,
      ivHex,
    );
    const refCiphertext = nodeCryptoEncrypt(activeSecret, plaintext, ivHex);
    assert.equal(
      ciphertext,
      refCiphertext,
      `WebCrypto vs node:crypto mismatch while generating ${id}`,
    );

    const decrypted = await withEnv(activeSecret, null, async () => {
      const gk = await KeyVaultsGateKeeper.initWithEnvKey();
      return gk.decrypt(ciphertext);
    });
    assert.deepEqual(decrypted, { plaintext, wasAuthentic: true });

    const parts = splitWire(ciphertext);
    vectors.push({
      id,
      category,
      operation: 'encrypt_decrypt',
      description,
      sourceRef: [
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L9-L22',
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L73-L91',
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L93-L148',
      ],
      generationMethod:
        'Real KeyVaultsGateKeeper.encrypt() with fixed 12-byte IV injected via crypto.getRandomValues + independent node:crypto createCipheriv cross-check',
      keys: {
        activeSecretBase64: activeSecret,
        activeKeyBytes: rawKey.length,
        fallbackSecretBase64: null,
        fallbackKeyBytes: null,
      },
      ivHex,
      input: { plaintext },
      expected: {
        ciphertext,
        ivHex: parts.ivHex,
        authTagHex: parts.authTagHex,
        ciphertextHex: parts.ciphertextHex,
        decryptResult: { plaintext, wasAuthentic: true },
      },
    });

    return ciphertext;
  }

  // 1. 16-byte key (AES-128-GCM) roundtrips
  await addRoundtripVector({
    id: 'rt-128-json',
    category: 'roundtrip_16',
    description:
      '16-byte (AES-128-GCM) key encrypt->decrypt roundtrip with JSON UserKeyVaults payload',
    activeSecret: KEYS.KEY_16_ACTIVE,
    ivHex: '00112233445566778899aabb',
    plaintext: '{"openai":{"apiKey":"sk-test-128"}}',
  });

  await addRoundtripVector({
    id: 'rt-128-empty',
    category: 'roundtrip_16',
    description:
      '16-byte (AES-128-GCM) key roundtrip with empty plaintext producing empty 3rd segment (ivHex:tagHex:)',
    activeSecret: KEYS.KEY_16_ACTIVE,
    ivHex: '101112131415161718191a1b',
    plaintext: '',
  });

  // 2. 24-byte key (AES-192-GCM) roundtrips
  await addRoundtripVector({
    id: 'rt-192-json',
    category: 'roundtrip_24',
    description:
      '24-byte (AES-192-GCM) key encrypt->decrypt roundtrip with JSON UserKeyVaults payload',
    activeSecret: KEYS.KEY_24_ACTIVE,
    ivHex: '202122232425262728292a2b',
    plaintext: '{"anthropic":{"apiKey":"sk-ant-192","baseURL":"https://api.anthropic.com"}}',
  });

  await addRoundtripVector({
    id: 'rt-192-utf8',
    category: 'roundtrip_24',
    description: '24-byte (AES-192-GCM) key roundtrip with multi-byte UTF-8 (CJK, emoji, Greek)',
    activeSecret: KEYS.KEY_24_ACTIVE,
    ivHex: '303132333435363738393a3b',
    plaintext: '{"custom":"密钥测试-🔑-αβγ"}',
  });

  // 3. 32-byte key (AES-256-GCM) roundtrips
  const rt256AsciiWire = await addRoundtripVector({
    id: 'rt-256-ascii',
    category: 'roundtrip_32',
    description:
      '32-byte (AES-256-GCM) key roundtrip matching index.test.ts:L16,L30 key and ASCII plaintext',
    activeSecret: KEYS.KEY_32_ACTIVE,
    ivHex: '404142434445464748494a4b',
    plaintext: 'sensitive user data',
  });

  await addRoundtripVector({
    id: 'rt-256-json-unicode',
    category: 'roundtrip_32',
    description:
      '32-byte (AES-256-GCM) key roundtrip with realistic UserKeyVaults JSON containing Unicode and newline',
    activeSecret: KEYS.KEY_32_ACTIVE,
    ivHex: '505152535455565758595a5b',
    plaintext:
      '{"openai":{"apiKey":"sk-proj-abc_123","baseURL":"https://example.com/v1"},"notes":"中文密钥🔐\\nline2"}',
  });

  await addRoundtripVector({
    id: 'rt-256-empty',
    category: 'roundtrip_32',
    description:
      '32-byte (AES-256-GCM) key roundtrip with empty plaintext producing empty 3rd segment (ivHex:tagHex:)',
    activeSecret: KEYS.KEY_32_ACTIVE,
    ivHex: '606162636465666768696a6b',
    plaintext: '',
  });

  // 4. Fallback rotation & precedence scenarios
  const fb32Iv = '707172737475767778797a7b';
  const fb32Plaintext = 'fallback-data';
  const fb32Ciphertext = await encryptDeterministicWithGateKeeper(
    KEYS.KEY_32_ACTIVE,
    null,
    fb32Plaintext,
    fb32Iv,
  );
  vectors.push({
    id: 'fb-32-to-32-decrypt',
    category: 'fallback',
    operation: 'decrypt_fallback',
    description:
      'Active 32-byte key fails to decrypt legacy ciphertext; fallback 32-byte key succeeds with wasAuthentic=true',
    sourceRef: [
      'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L62-L67',
      'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L124-L147',
      'apps/server/src/modules/KeyVaultsEncrypt/index.test.ts:L38-L55',
    ],
    generationMethod:
      'Ciphertext encrypted by real KeyVaultsGateKeeper.encrypt() using fallbackSecretBase64 with fixed 12-byte IV + node:crypto cross-check',
    keys: {
      activeSecretBase64: KEYS.KEY_32_ROTATED,
      activeKeyBytes: 32,
      fallbackSecretBase64: KEYS.KEY_32_ACTIVE,
      fallbackKeyBytes: 32,
    },
    ivHex: fb32Iv,
    input: {
      encryptedBy: 'fallback',
      plaintextForGeneration: fb32Plaintext,
      ciphertext: fb32Ciphertext,
    },
    expected: {
      activeOnlyDecryptResult: { plaintext: '', wasAuthentic: false },
      decryptResult: { plaintext: fb32Plaintext, wasAuthentic: true },
    },
  });

  const fb16To32Iv = '808182838485868788898a8b';
  const fb16To32Plaintext = '{"provider":"legacy-128"}';
  const fb16To32Ciphertext = await encryptDeterministicWithGateKeeper(
    KEYS.KEY_16_FALLBACK,
    null,
    fb16To32Plaintext,
    fb16To32Iv,
  );
  vectors.push({
    id: 'fb-16-to-32-cross-size',
    category: 'fallback',
    operation: 'decrypt_fallback',
    description:
      'Cross-key-size rotation: 32-byte active key fails, 16-byte fallback key succeeds with wasAuthentic=true',
    sourceRef: [
      'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L9-L22',
      'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L62-L67',
      'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L124-L147',
    ],
    generationMethod:
      'Ciphertext encrypted by real KeyVaultsGateKeeper.encrypt() using 16-byte fallbackSecretBase64 with fixed 12-byte IV + node:crypto cross-check',
    keys: {
      activeSecretBase64: KEYS.KEY_32_ROTATED,
      activeKeyBytes: 32,
      fallbackSecretBase64: KEYS.KEY_16_FALLBACK,
      fallbackKeyBytes: 16,
    },
    ivHex: fb16To32Iv,
    input: {
      encryptedBy: 'fallback',
      plaintextForGeneration: fb16To32Plaintext,
      ciphertext: fb16To32Ciphertext,
    },
    expected: {
      activeOnlyDecryptResult: { plaintext: '', wasAuthentic: false },
      decryptResult: { plaintext: fb16To32Plaintext, wasAuthentic: true },
    },
  });

  const fbEncryptActiveIv = '909192939495969798999a9b';
  const fbEncryptActivePlaintext = 'active-data';
  const fbEncryptActiveWire = await encryptDeterministicWithGateKeeper(
    KEYS.KEY_32_ROTATED,
    KEYS.KEY_32_ACTIVE,
    fbEncryptActivePlaintext,
    fbEncryptActiveIv,
  );
  vectors.push({
    id: 'fb-encrypt-always-uses-active',
    category: 'fallback',
    operation: 'encrypt_uses_active_only',
    description:
      'When both active and fallback are configured, encrypt() always uses activeAesKey; fallback-only gatekeeper cannot decrypt it',
    sourceRef: [
      'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L73-L91',
      'apps/server/src/modules/KeyVaultsEncrypt/index.test.ts:L50-L54',
    ],
    generationMethod:
      'Encrypted by real KeyVaultsGateKeeper.encrypt() with both active and fallback configured and fixed 12-byte IV + node:crypto cross-check',
    keys: {
      activeSecretBase64: KEYS.KEY_32_ROTATED,
      activeKeyBytes: 32,
      fallbackSecretBase64: KEYS.KEY_32_ACTIVE,
      fallbackKeyBytes: 32,
    },
    ivHex: fbEncryptActiveIv,
    input: { plaintext: fbEncryptActivePlaintext },
    expected: {
      ciphertext: fbEncryptActiveWire,
      ...splitWire(fbEncryptActiveWire),
      decryptWithActiveOnlyResult: { plaintext: fbEncryptActivePlaintext, wasAuthentic: true },
      decryptWithFallbackOnlyResult: { plaintext: '', wasAuthentic: false },
    },
  });

  const fbBothFailIv = 'a0a1a2a3a4a5a6a7a8a9aaab';
  const fbBothFailPlaintext = 'unrelated-secret-data';
  const fbBothFailWire = await encryptDeterministicWithGateKeeper(
    KEYS.KEY_32_THIRD,
    null,
    fbBothFailPlaintext,
    fbBothFailIv,
  );
  vectors.push({
    id: 'fb-both-keys-fail',
    category: 'fallback',
    operation: 'decrypt_unauthentic',
    description:
      'Ciphertext encrypted by a third unrelated key fails both active and fallback decryption and returns plaintext="" with wasAuthentic=false',
    sourceRef: ['apps/server/src/modules/KeyVaultsEncrypt/index.ts:L124-L147'],
    generationMethod:
      'Ciphertext encrypted by real KeyVaultsGateKeeper.encrypt() using unrelated 32-byte key with fixed 12-byte IV',
    keys: {
      activeSecretBase64: KEYS.KEY_32_ROTATED,
      activeKeyBytes: 32,
      fallbackSecretBase64: KEYS.KEY_32_ACTIVE,
      fallbackKeyBytes: 32,
      ciphertextOriginSecretBase64: KEYS.KEY_32_THIRD,
    },
    ivHex: fbBothFailIv,
    input: {
      plaintextForGeneration: fbBothFailPlaintext,
      ciphertext: fbBothFailWire,
    },
    expected: {
      decryptResult: { plaintext: '', wasAuthentic: false },
    },
  });

  // 5. Invalid format inputs (throws vs returns wasAuthentic=false)
  const formatThrowCases = [
    {
      id: 'fmt-empty-string',
      description:
        'Empty ciphertext string (1 segment after split(":")) throws Invalid encrypted data format',
      ciphertext: '',
    },
    {
      id: 'fmt-no-colon',
      description:
        'Single segment without ":" (mirrors index.test.ts:L109) throws Invalid encrypted data format',
      ciphertext: 'invalid-format',
    },
    {
      id: 'fmt-two-parts',
      description:
        'Two ":"-separated segments (missing ciphertext part) throws Invalid encrypted data format',
      ciphertext: '404142434445464748494a4b:00112233445566778899aabbccddeeff',
    },
    {
      id: 'fmt-four-parts',
      description: 'Four ":"-separated segments (extra colon) throws Invalid encrypted data format',
      ciphertext: 'aa:bb:cc:dd',
    },
  ];

  for (const tc of formatThrowCases) {
    vectors.push({
      id: tc.id,
      category: 'invalid_format',
      operation: 'decrypt_expect_error',
      description: tc.description,
      sourceRef: [
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L94-L97',
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L120-L122',
        'apps/server/src/modules/KeyVaultsEncrypt/index.test.ts:L108-L112',
      ],
      generationMethod:
        'Static malformed format input verified against real KeyVaultsGateKeeper.decrypt()',
      keys: {
        activeSecretBase64: KEYS.KEY_32_ACTIVE,
        activeKeyBytes: 32,
        fallbackSecretBase64: null,
        fallbackKeyBytes: null,
      },
      ivHex: null,
      input: { ciphertext: tc.ciphertext },
      expected: { throws: true, errorMessage: 'Invalid encrypted data format' },
    });
  }

  const baseParts = splitWire(rt256AsciiWire);
  const formatUnauthenticCases = [
    {
      id: 'fmt-three-parts-non-hex',
      description:
        'Three ":"-separated non-hex segments (mirrors index.test.ts:L82) do NOT throw; returns wasAuthentic=false',
      ciphertext: 'invalid:encrypted:data',
      ivHex: null,
    },
    {
      id: 'fmt-three-parts-empty-segments',
      description:
        'Three empty segments "::" (split length === 3) do NOT throw; returns wasAuthentic=false',
      ciphertext: '::',
      ivHex: null,
    },
    {
      id: 'fmt-three-parts-short-tag',
      description:
        'Valid 12-byte IV and ciphertext with 15-byte truncated authTag (30 hex chars) returns wasAuthentic=false',
      ciphertext: `${baseParts.ivHex}:${baseParts.authTagHex.slice(0, 30)}:${baseParts.ciphertextHex}`,
      ivHex: baseParts.ivHex,
    },
    {
      id: 'fmt-three-parts-short-iv',
      description:
        '11-byte truncated IV (22 hex chars) with valid authTag and ciphertext returns wasAuthentic=false',
      ciphertext: `${baseParts.ivHex.slice(0, 22)}:${baseParts.authTagHex}:${baseParts.ciphertextHex}`,
      ivHex: baseParts.ivHex.slice(0, 22),
    },
  ];

  for (const tc of formatUnauthenticCases) {
    vectors.push({
      id: tc.id,
      category: 'invalid_format',
      operation: 'decrypt_unauthentic',
      description: tc.description,
      sourceRef: [
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L99-L113',
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L124-L147',
        'apps/server/src/modules/KeyVaultsEncrypt/index.test.ts:L81-L87',
      ],
      generationMethod:
        'Derived from real KeyVaultsGateKeeper ciphertext or static 3-part input, verified against real KeyVaultsGateKeeper.decrypt()',
      keys: {
        activeSecretBase64: KEYS.KEY_32_ACTIVE,
        activeKeyBytes: 32,
        fallbackSecretBase64: null,
        fallbackKeyBytes: null,
      },
      ivHex: tc.ivHex,
      input: { ciphertext: tc.ciphertext },
      expected: { decryptResult: { plaintext: '', wasAuthentic: false } },
    });
  }

  // 6. Authentication failures (wrong tag, tampered ciphertext, tampered IV, wrong key)
  const authFailureCases = [
    {
      id: 'auth-tampered-tag',
      description:
        'Valid rt-256-ascii ciphertext with last byte of 16-byte GCM authTag flipped (XOR 0xff) fails authentication',
      activeSecret: KEYS.KEY_32_ACTIVE,
      ciphertext: `${baseParts.ivHex}:${flipHexByte(baseParts.authTagHex, 15, 0xff)}:${baseParts.ciphertextHex}`,
      ivHex: baseParts.ivHex,
    },
    {
      id: 'auth-tampered-ciphertext',
      description:
        'Valid rt-256-ascii ciphertext with first byte of ciphertext flipped (XOR 0x01) fails GCM authentication',
      activeSecret: KEYS.KEY_32_ACTIVE,
      ciphertext: `${baseParts.ivHex}:${baseParts.authTagHex}:${flipHexByte(baseParts.ciphertextHex, 0, 0x01)}`,
      ivHex: baseParts.ivHex,
    },
    {
      id: 'auth-tampered-iv',
      description:
        'Valid rt-256-ascii ciphertext with first byte of 12-byte IV flipped (XOR 0x01) fails GCM authentication',
      activeSecret: KEYS.KEY_32_ACTIVE,
      ciphertext: `${flipHexByte(baseParts.ivHex, 0, 0x01)}:${baseParts.authTagHex}:${baseParts.ciphertextHex}`,
      ivHex: flipHexByte(baseParts.ivHex, 0, 0x01),
    },
    {
      id: 'auth-wrong-key-no-fallback',
      description:
        'Untampered rt-256-ascii ciphertext decrypted with a different 32-byte key (no fallback) returns wasAuthentic=false',
      activeSecret: KEYS.KEY_32_ROTATED,
      ciphertext: rt256AsciiWire,
      ivHex: baseParts.ivHex,
    },
  ];

  for (const tc of authFailureCases) {
    vectors.push({
      id: tc.id,
      category: 'auth_failure',
      operation: 'decrypt_unauthentic',
      description: tc.description,
      sourceRef: [
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L104-L113',
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L124-L147',
      ],
      generationMethod:
        'Mutated from real KeyVaultsGateKeeper.encrypt() rt-256-ascii ciphertext; verified against both KeyVaultsGateKeeper.decrypt() and node:crypto',
      keys: {
        activeSecretBase64: tc.activeSecret,
        activeKeyBytes: 32,
        fallbackSecretBase64: null,
        fallbackKeyBytes: null,
      },
      ivHex: tc.ivHex,
      input: { baseVectorId: 'rt-256-ascii', ciphertext: tc.ciphertext },
      expected: { decryptResult: { plaintext: '', wasAuthentic: false } },
    });
  }

  // 7. Key validation & trim / blank / dedup semantics
  vectors.push(
    {
      id: 'key-missing-active',
      category: 'key_validation',
      operation: 'init_expect_error',
      description: 'Empty KEY_VAULTS_SECRET throws not-set error during initWithEnvKey()',
      sourceRef: [
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L24-L34',
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L54-L61',
        'apps/server/src/modules/KeyVaultsEncrypt/index.test.ts:L89-L98',
      ],
      generationMethod: 'Verified directly against real KeyVaultsGateKeeper.initWithEnvKey()',
      keys: {
        activeSecretBase64: '',
        activeKeyBytes: 0,
        fallbackSecretBase64: null,
        fallbackKeyBytes: null,
      },
      ivHex: null,
      input: { env: { KEY_VAULTS_SECRET: '', KEY_VAULTS_FALLBACK_SECRET: null } },
      expected: { throws: true, errorContains: '`KEY_VAULTS_SECRET` is not set' },
    },
    {
      id: 'key-blank-active-disables-fallback',
      category: 'key_validation',
      operation: 'secret_resolution_and_bearer',
      description:
        'Whitespace-only KEY_VAULTS_SECRET disables fallback completely (getKeyVaultsSecrets -> undefined/undefined, initWithEnvKey throws, bearer check returns false)',
      sourceRef: [
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L24-L43',
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L54-L61',
        'apps/server/src/modules/KeyVaultsEncrypt/index.test.ts:L65-L79',
      ],
      generationMethod:
        'Verified directly against real getKeyVaultsSecrets(), isKeyVaultsSecretBearerToken(), and KeyVaultsGateKeeper.initWithEnvKey()',
      keys: {
        activeSecretBase64: '   \t\n  ',
        activeKeyBytes: 0,
        fallbackSecretBase64: KEYS.KEY_32_ACTIVE,
        fallbackKeyBytes: 32,
      },
      ivHex: null,
      input: {
        env: {
          KEY_VAULTS_SECRET: '   \t\n  ',
          KEY_VAULTS_FALLBACK_SECRET: KEYS.KEY_32_ACTIVE,
        },
        authorizationHeader: `Bearer ${KEYS.KEY_32_ACTIVE}`,
      },
      expected: {
        secrets: { active: null, fallback: null },
        isBearerTokenValid: false,
        initThrows: true,
        initErrorContains: '`KEY_VAULTS_SECRET` is not set',
      },
    },
    {
      id: 'key-invalid-len-active-5',
      category: 'key_validation',
      operation: 'init_expect_error',
      description:
        'Base64 active secret decoding to 5 bytes ("c2hvcnQ=") is rejected by importAesKey()',
      sourceRef: [
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L9-L19',
        'apps/server/src/modules/KeyVaultsEncrypt/index.test.ts:L100-L106',
      ],
      generationMethod: 'Verified directly against real KeyVaultsGateKeeper.initWithEnvKey()',
      keys: {
        activeSecretBase64: KEYS.KEY_INVALID_5,
        activeKeyBytes: 5,
        fallbackSecretBase64: null,
        fallbackKeyBytes: null,
      },
      ivHex: null,
      input: { env: { KEY_VAULTS_SECRET: KEYS.KEY_INVALID_5, KEY_VAULTS_FALLBACK_SECRET: null } },
      expected: {
        throws: true,
        errorContains:
          '`KEY_VAULTS_SECRET` must be 16, 24, or 32 bytes (128, 192, or 256 bits) when base64 decoded, got 5 bytes.',
      },
    },
    {
      id: 'key-invalid-len-active-31',
      category: 'key_validation',
      operation: 'init_expect_error',
      description: 'Base64 active secret decoding to 31 bytes (boundary below 32) is rejected',
      sourceRef: ['apps/server/src/modules/KeyVaultsEncrypt/index.ts:L9-L19'],
      generationMethod: 'Verified directly against real KeyVaultsGateKeeper.initWithEnvKey()',
      keys: {
        activeSecretBase64: KEYS.KEY_INVALID_31,
        activeKeyBytes: 31,
        fallbackSecretBase64: null,
        fallbackKeyBytes: null,
      },
      ivHex: null,
      input: { env: { KEY_VAULTS_SECRET: KEYS.KEY_INVALID_31, KEY_VAULTS_FALLBACK_SECRET: null } },
      expected: {
        throws: true,
        errorContains:
          '`KEY_VAULTS_SECRET` must be 16, 24, or 32 bytes (128, 192, or 256 bits) when base64 decoded, got 31 bytes.',
      },
    },
    {
      id: 'key-invalid-len-fallback-5',
      category: 'key_validation',
      operation: 'init_expect_error',
      description:
        'Invalid 5-byte fallback secret is eagerly rejected at initWithEnvKey() even when active secret is valid',
      sourceRef: [
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L9-L19',
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L62-L66',
        'apps/server/src/modules/KeyVaultsEncrypt/index.test.ts:L57-L63',
      ],
      generationMethod: 'Verified directly against real KeyVaultsGateKeeper.initWithEnvKey()',
      keys: {
        activeSecretBase64: KEYS.KEY_32_ACTIVE,
        activeKeyBytes: 32,
        fallbackSecretBase64: KEYS.KEY_INVALID_5,
        fallbackKeyBytes: 5,
      },
      ivHex: null,
      input: {
        env: {
          KEY_VAULTS_SECRET: KEYS.KEY_32_ACTIVE,
          KEY_VAULTS_FALLBACK_SECRET: KEYS.KEY_INVALID_5,
        },
      },
      expected: {
        throws: true,
        errorContains:
          '`KEY_VAULTS_FALLBACK_SECRET` must be 16, 24, or 32 bytes (128, 192, or 256 bits) when base64 decoded, got 5 bytes.',
      },
    },
    {
      id: 'key-dedup-same-fallback',
      category: 'key_validation',
      operation: 'secret_resolution_and_bearer',
      description:
        'When KEY_VAULTS_FALLBACK_SECRET equals KEY_VAULTS_SECRET, getKeyVaultsSecrets() deduplicates fallback to undefined',
      sourceRef: ['apps/server/src/modules/KeyVaultsEncrypt/index.ts:L24-L43'],
      generationMethod:
        'Verified directly against real getKeyVaultsSecrets() and isKeyVaultsSecretBearerToken()',
      keys: {
        activeSecretBase64: KEYS.KEY_32_ACTIVE,
        activeKeyBytes: 32,
        fallbackSecretBase64: KEYS.KEY_32_ACTIVE,
        fallbackKeyBytes: 32,
      },
      ivHex: null,
      input: {
        env: {
          KEY_VAULTS_SECRET: KEYS.KEY_32_ACTIVE,
          KEY_VAULTS_FALLBACK_SECRET: KEYS.KEY_32_ACTIVE,
        },
        authorizationHeader: `Bearer ${KEYS.KEY_32_ACTIVE}`,
      },
      expected: {
        secrets: { active: KEYS.KEY_32_ACTIVE, fallback: null },
        isBearerTokenValid: true,
        initThrows: false,
      },
    },
  );

  // 8. Edge cases & helper semantics
  const spacedSecret = `  ${KEYS.KEY_32_ACTIVE}  `;
  vectors.push(
    {
      id: 'edge-whitespace-wrapped-secret',
      category: 'edge_case',
      operation: 'whitespace_secret_semantics',
      description:
        'trim() is only a blank guard in getKeyVaultsSecrets(): raw untrimmed string is kept for Bearer comparison, while Buffer.from(secret, "base64") ignores whitespace so AES-GCM decryption still succeeds',
      sourceRef: [
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L9-L10',
        'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L24-L43',
      ],
      generationMethod:
        'Verified against real getKeyVaultsSecrets(), isKeyVaultsSecretBearerToken(), and KeyVaultsGateKeeper.decrypt() using rt-256-ascii ciphertext',
      keys: {
        activeSecretBase64: spacedSecret,
        activeKeyBytes: 32,
        fallbackSecretBase64: null,
        fallbackKeyBytes: null,
      },
      ivHex: baseParts.ivHex,
      input: {
        ciphertext: rt256AsciiWire,
        trimmedBearerHeader: `Bearer ${KEYS.KEY_32_ACTIVE}`,
        untrimmedBearerHeader: `Bearer ${spacedSecret}`,
      },
      expected: {
        resolvedActiveSecret: spacedSecret,
        decryptResult: { plaintext: 'sensitive user data', wasAuthentic: true },
        trimmedBearerValid: false,
        untrimmedBearerValid: true,
      },
    },
    {
      id: 'edge-uppercase-hex-ciphertext',
      category: 'edge_case',
      operation: 'decrypt_authentic',
      description:
        'Uppercase hex wire format (IV:TAG:CT) decrypts successfully because Buffer.from(..., "hex") is case-insensitive',
      sourceRef: ['apps/server/src/modules/KeyVaultsEncrypt/index.ts:L99-L115'],
      generationMethod:
        'Derived by uppercasing real rt-256-ascii ciphertext; verified against real KeyVaultsGateKeeper.decrypt() and node:crypto',
      keys: {
        activeSecretBase64: KEYS.KEY_32_ACTIVE,
        activeKeyBytes: 32,
        fallbackSecretBase64: null,
        fallbackKeyBytes: null,
      },
      ivHex: baseParts.ivHex.toUpperCase(),
      input: { ciphertext: rt256AsciiWire.toUpperCase() },
      expected: { decryptResult: { plaintext: 'sensitive user data', wasAuthentic: true } },
    },
  );

  // getUserKeyVaults helper vectors
  const validVaultJsonIv = 'b0b1b2b3b4b5b6b7b8b9babb';
  const validVaultJsonWire = await encryptDeterministicWithGateKeeper(
    KEYS.KEY_32_ACTIVE,
    null,
    '{"openai":"sk-test"}',
    validVaultJsonIv,
  );
  const nonJsonIv = 'c0c1c2c3c4c5c6c7c8c9cacb';
  const nonJsonWire = await encryptDeterministicWithGateKeeper(
    KEYS.KEY_32_ACTIVE,
    null,
    'not-json',
    nonJsonIv,
  );
  const emptyPlaintextVaultIv = 'd0d1d2d3d4d5d6d7d8d9dadb';
  const emptyPlaintextVaultWire = await encryptDeterministicWithGateKeeper(
    KEYS.KEY_32_ACTIVE,
    null,
    '',
    emptyPlaintextVaultIv,
  );

  vectors.push({
    id: 'helper-get-user-key-vaults',
    category: 'helper_semantics',
    operation: 'get_user_key_vaults',
    description:
      'KeyVaultsGateKeeper.getUserKeyVaults handles null (skips env check), valid JSON, empty plaintext, unauthentic ciphertext, and invalid JSON plaintext',
    sourceRef: [
      'apps/server/src/modules/KeyVaultsEncrypt/index.ts:L150-L170',
      'apps/server/src/modules/KeyVaultsEncrypt/index.test.ts:L114-L150',
    ],
    generationMethod:
      'Ciphertexts generated by real KeyVaultsGateKeeper.encrypt() with fixed 12-byte IVs; verified against KeyVaultsGateKeeper.getUserKeyVaults()',
    keys: {
      activeSecretBase64: KEYS.KEY_32_ACTIVE,
      activeKeyBytes: 32,
      fallbackSecretBase64: null,
      fallbackKeyBytes: null,
    },
    ivHex: validVaultJsonIv,
    input: {
      cases: [
        {
          name: 'null_input_without_env_secret',
          encryptedKeyVaults: null,
          activeSecretOverride: null,
          expectedObject: {},
        },
        {
          name: 'empty_string_without_env_secret',
          encryptedKeyVaults: '',
          activeSecretOverride: null,
          expectedObject: {},
        },
        {
          name: 'valid_json_payload',
          encryptedKeyVaults: validVaultJsonWire,
          ivHex: validVaultJsonIv,
          plaintextForGeneration: '{"openai":"sk-test"}',
          expectedObject: { openai: 'sk-test' },
        },
        {
          name: 'empty_plaintext_payload',
          encryptedKeyVaults: emptyPlaintextVaultWire,
          ivHex: emptyPlaintextVaultIv,
          plaintextForGeneration: '',
          expectedObject: {},
        },
        {
          name: 'unauthentic_wrong_key',
          encryptedKeyVaults: validVaultJsonWire,
          activeSecretOverride: KEYS.KEY_32_ROTATED,
          expectedObject: {},
        },
        {
          name: 'non_json_plaintext_logs_and_returns_empty',
          encryptedKeyVaults: nonJsonWire,
          ivHex: nonJsonIv,
          plaintextForGeneration: 'not-json',
          expectedObject: {},
        },
      ],
    },
    expected: { allCasesMatch: true },
  });

  return {
    schemaVersion: '1.0.0',
    baselineCommit: BASELINE_COMMIT,
    sourceModule: 'apps/server/src/modules/KeyVaultsEncrypt/index.ts',
    algorithm: 'AES-GCM (128/192/256-bit keys, 12-byte IV, 16-byte AuthTag, empty AAD)',
    wireFormat: '<ivHex:24>:<authTagHex:32>:<ciphertextHex:2*len(utf8(plaintext))>',
    generation: {
      runtime:
        'Node.js Web Crypto API (crypto.subtle) via unmodified apps/server/src/modules/KeyVaultsEncrypt/index.ts, cross-verified with node:crypto createCipheriv/createDecipheriv',
      nodeVersion: process.version,
      ivStrategy:
        'Fixed 12-byte deterministic IVs injected into globalThis.crypto.getRandomValues during KeyVaultsGateKeeper.encrypt() so every ciphertext is real, byte-exact, and reproducible',
      generateCommand: 'node scripts/native-crypto/verify-keyvaults-vectors.mjs --generate',
      verifyCommand: 'node scripts/native-crypto/verify-keyvaults-vectors.mjs',
    },
    vectorCount: vectors.length,
    vectors,
  };
}

export async function writeVectorDocument() {
  const doc = await generateVectorDocument();
  mkdirSync(path.dirname(VECTORS_PATH), { recursive: true });
  writeFileSync(VECTORS_PATH, `${JSON.stringify(doc, null, 2)}\n`, 'utf8');
  return doc;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const doc = await writeVectorDocument();
  console.log(
    `Generated ${doc.vectors.length} deterministic vectors -> ${path.relative(REPO_ROOT, VECTORS_PATH)} (Node ${process.version})`,
  );
}
