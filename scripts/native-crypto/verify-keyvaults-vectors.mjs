#!/usr/bin/env node
/**
 * Verifies every deterministic test vector in
 * `docs/development/native-migration-assets/keyvaults-vectors.json` against the
 * unmodified baseline `apps/server/src/modules/KeyVaultsEncrypt/index.ts` and
 * cross-checks AES-GCM outputs with `node:crypto`.
 *
 * Zero external dependencies: runs directly on Node.js (>= 22.15 / 24.x) without node_modules.
 *
 * Usage:
 *   node scripts/native-crypto/verify-keyvaults-vectors.mjs             # Verify all vectors in JSON
 *   node scripts/native-crypto/verify-keyvaults-vectors.mjs --generate  # Regenerate JSON then verify
 *   node scripts/native-crypto/verify-keyvaults-vectors.mjs --json      # Emit machine-readable JSON report
 */

import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import path from 'node:path';

import { writeVectorDocument } from './generate-keyvaults-vectors.mjs';
import {
  KeyVaultsGateKeeper,
  REPO_ROOT,
  VECTORS_PATH,
  encryptDeterministicWithGateKeeper,
  getKeyVaultsSecrets,
  isKeyVaultsSecretBearerToken,
  nodeCryptoDecrypt,
  nodeCryptoEncrypt,
  splitWire,
  withEnv,
} from './keyvaults-runtime.mjs';

async function verifyVector(v) {
  const { operation, keys, ivHex, input, expected } = v;

  switch (operation) {
    case 'encrypt_decrypt': {
      const gkCiphertext = await encryptDeterministicWithGateKeeper(
        keys.activeSecretBase64,
        keys.fallbackSecretBase64,
        input.plaintext,
        ivHex,
      );
      assert.equal(gkCiphertext, expected.ciphertext, 'KeyVaultsGateKeeper.encrypt() mismatch');

      const ncCiphertext = nodeCryptoEncrypt(keys.activeSecretBase64, input.plaintext, ivHex);
      assert.equal(ncCiphertext, expected.ciphertext, 'node:crypto createCipheriv mismatch');

      const parts = splitWire(gkCiphertext);
      assert.equal(parts.ivHex, expected.ivHex, 'ivHex segment mismatch');
      assert.equal(parts.authTagHex, expected.authTagHex, 'authTagHex segment mismatch');
      assert.equal(parts.ciphertextHex, expected.ciphertextHex, 'ciphertextHex segment mismatch');
      assert.equal(parts.ivHex.length, 24, 'IV hex must be 24 chars (12 bytes)');
      assert.equal(parts.authTagHex.length, 32, 'AuthTag hex must be 32 chars (16 bytes)');

      const gkDecrypted = await withEnv(
        keys.activeSecretBase64,
        keys.fallbackSecretBase64,
        async () => {
          const gk = await KeyVaultsGateKeeper.initWithEnvKey();
          return gk.decrypt(expected.ciphertext);
        },
      );
      assert.deepEqual(gkDecrypted, expected.decryptResult, 'KeyVaultsGateKeeper.decrypt() mismatch');

      const ncPlaintext = nodeCryptoDecrypt(keys.activeSecretBase64, expected.ciphertext);
      assert.equal(ncPlaintext, expected.decryptResult.plaintext, 'node:crypto decrypt mismatch');
      return `AES-${keys.activeKeyBytes * 8}-GCM encrypt+decrypt byte-exact (GateKeeper + node:crypto)`;
    }

    case 'decrypt_fallback': {
      const recomputedGk = await encryptDeterministicWithGateKeeper(
        keys.fallbackSecretBase64,
        null,
        input.plaintextForGeneration,
        ivHex,
      );
      assert.equal(
        recomputedGk,
        input.ciphertext,
        'Fallback ciphertext recomputation mismatch (GateKeeper)',
      );
      const recomputedNc = nodeCryptoEncrypt(
        keys.fallbackSecretBase64,
        input.plaintextForGeneration,
        ivHex,
      );
      assert.equal(
        recomputedNc,
        input.ciphertext,
        'Fallback ciphertext recomputation mismatch (node:crypto)',
      );

      const activeOnlyRes = await withEnv(keys.activeSecretBase64, null, async () => {
        const gk = await KeyVaultsGateKeeper.initWithEnvKey();
        return gk.decrypt(input.ciphertext);
      });
      assert.deepEqual(
        activeOnlyRes,
        expected.activeOnlyDecryptResult,
        'Active-only decrypt did not fail as expected',
      );

      const rotatingRes = await withEnv(
        keys.activeSecretBase64,
        keys.fallbackSecretBase64,
        async () => {
          const gk = await KeyVaultsGateKeeper.initWithEnvKey();
          return gk.decrypt(input.ciphertext);
        },
      );
      assert.deepEqual(rotatingRes, expected.decryptResult, 'Fallback decrypt result mismatch');
      return `active(${keys.activeKeyBytes}B) failed -> fallback(${keys.fallbackKeyBytes}B) succeeded, wasAuthentic=true`;
    }

    case 'encrypt_uses_active_only': {
      const gkCiphertext = await encryptDeterministicWithGateKeeper(
        keys.activeSecretBase64,
        keys.fallbackSecretBase64,
        input.plaintext,
        ivHex,
      );
      assert.equal(gkCiphertext, expected.ciphertext, 'Active encrypt mismatch (GateKeeper)');
      const ncCiphertext = nodeCryptoEncrypt(keys.activeSecretBase64, input.plaintext, ivHex);
      assert.equal(ncCiphertext, expected.ciphertext, 'Active encrypt mismatch (node:crypto)');

      const decActive = await withEnv(keys.activeSecretBase64, null, async () => {
        const gk = await KeyVaultsGateKeeper.initWithEnvKey();
        return gk.decrypt(expected.ciphertext);
      });
      assert.deepEqual(decActive, expected.decryptWithActiveOnlyResult);

      const decFallback = await withEnv(keys.fallbackSecretBase64, null, async () => {
        const gk = await KeyVaultsGateKeeper.initWithEnvKey();
        return gk.decrypt(expected.ciphertext);
      });
      assert.deepEqual(decFallback, expected.decryptWithFallbackOnlyResult);
      return 'encrypt() always uses activeAesKey; fallback-only rejects with wasAuthentic=false';
    }

    case 'decrypt_expect_error': {
      await withEnv(keys.activeSecretBase64, keys.fallbackSecretBase64, async () => {
        const gk = await KeyVaultsGateKeeper.initWithEnvKey();
        await assert.rejects(() => gk.decrypt(input.ciphertext), {
          message: expected.errorMessage,
        });
      });
      return `threw "${expected.errorMessage}"`;
    }

    case 'decrypt_unauthentic': {
      if (keys.ciphertextOriginSecretBase64 && ivHex && input.plaintextForGeneration !== undefined) {
        const recomputed = await encryptDeterministicWithGateKeeper(
          keys.ciphertextOriginSecretBase64,
          null,
          input.plaintextForGeneration,
          ivHex,
        );
        assert.equal(recomputed, input.ciphertext, 'Origin ciphertext recomputation mismatch');
      }

      const res = await withEnv(keys.activeSecretBase64, keys.fallbackSecretBase64, async () => {
        const gk = await KeyVaultsGateKeeper.initWithEnvKey();
        return gk.decrypt(input.ciphertext);
      });
      assert.deepEqual(res, expected.decryptResult, 'Unauthentic decrypt result mismatch');

      let ncFailed = false;
      try {
        nodeCryptoDecrypt(keys.activeSecretBase64, input.ciphertext);
      } catch {
        ncFailed = true;
      }
      assert.equal(ncFailed, true, 'Expected node:crypto decryption to also fail');
      return 'returned { plaintext: "", wasAuthentic: false } (node:crypto also rejected)';
    }

    case 'decrypt_authentic': {
      const res = await withEnv(keys.activeSecretBase64, keys.fallbackSecretBase64, async () => {
        const gk = await KeyVaultsGateKeeper.initWithEnvKey();
        return gk.decrypt(input.ciphertext);
      });
      assert.deepEqual(res, expected.decryptResult, 'Authentic decrypt result mismatch');

      const ncPlaintext = nodeCryptoDecrypt(keys.activeSecretBase64, input.ciphertext);
      assert.equal(ncPlaintext, expected.decryptResult.plaintext, 'node:crypto decrypt mismatch');
      return 'decrypted authentic plaintext (GateKeeper + node:crypto)';
    }

    case 'init_expect_error': {
      await withEnv(
        input.env.KEY_VAULTS_SECRET,
        input.env.KEY_VAULTS_FALLBACK_SECRET,
        async () => {
          await assert.rejects(
            () => KeyVaultsGateKeeper.initWithEnvKey(),
            (err) => {
              assert.ok(err instanceof Error);
              assert.ok(
                err.message.includes(expected.errorContains),
                `Expected error containing ${JSON.stringify(expected.errorContains)}, got ${JSON.stringify(err.message)}`,
              );
              return true;
            },
          );
        },
      );
      return `initWithEnvKey() threw error containing "${expected.errorContains}"`;
    }

    case 'secret_resolution_and_bearer': {
      await withEnv(
        input.env.KEY_VAULTS_SECRET,
        input.env.KEY_VAULTS_FALLBACK_SECRET,
        async () => {
          const secrets = getKeyVaultsSecrets();
          assert.equal(secrets.active ?? null, expected.secrets.active);
          assert.equal(secrets.fallback ?? null, expected.secrets.fallback);
          assert.equal(
            isKeyVaultsSecretBearerToken(input.authorizationHeader),
            expected.isBearerTokenValid,
          );
          if (expected.initThrows) {
            await assert.rejects(
              () => KeyVaultsGateKeeper.initWithEnvKey(),
              (err) => err instanceof Error && err.message.includes(expected.initErrorContains),
            );
          } else {
            const gk = await KeyVaultsGateKeeper.initWithEnvKey();
            assert.ok(gk instanceof KeyVaultsGateKeeper);
          }
        },
      );
      return 'getKeyVaultsSecrets/isKeyVaultsSecretBearerToken matched expected';
    }

    case 'whitespace_secret_semantics': {
      await withEnv(keys.activeSecretBase64, keys.fallbackSecretBase64, async () => {
        const secrets = getKeyVaultsSecrets();
        assert.equal(secrets.active, expected.resolvedActiveSecret);
        assert.equal(
          isKeyVaultsSecretBearerToken(input.trimmedBearerHeader),
          expected.trimmedBearerValid,
        );
        assert.equal(
          isKeyVaultsSecretBearerToken(input.untrimmedBearerHeader),
          expected.untrimmedBearerValid,
        );
        const gk = await KeyVaultsGateKeeper.initWithEnvKey();
        const res = await gk.decrypt(input.ciphertext);
        assert.deepEqual(res, expected.decryptResult);
      });
      return 'untrimmed active preserved; base64 decode ignores whitespace; decrypt wasAuthentic=true';
    }

    case 'get_user_key_vaults': {
      const origConsoleError = console.error;
      const loggedErrors = [];
      console.error = (...args) => loggedErrors.push(args);

      try {
        for (const sub of input.cases) {
          const active =
            'activeSecretOverride' in sub ? sub.activeSecretOverride : keys.activeSecretBase64;
          if (sub.ivHex && sub.plaintextForGeneration !== undefined) {
            const recomputed = await encryptDeterministicWithGateKeeper(
              keys.activeSecretBase64,
              null,
              sub.plaintextForGeneration,
              sub.ivHex,
            );
            assert.equal(
              recomputed,
              sub.encryptedKeyVaults,
              `Sub-case ${sub.name} ciphertext mismatch`,
            );
          }
          const result = await withEnv(active, null, async () =>
            KeyVaultsGateKeeper.getUserKeyVaults(sub.encryptedKeyVaults, 'test-user'),
          );
          assert.deepEqual(result, sub.expectedObject, `Sub-case ${sub.name} return mismatch`);
        }
        assert.equal(
          loggedErrors.length,
          1,
          'Expected exactly 1 console.error for non-JSON payload',
        );
      } finally {
        console.error = origConsoleError;
      }
      return `all ${input.cases.length} getUserKeyVaults sub-cases matched`;
    }

    default:
      throw new Error(`Unknown vector operation: ${operation}`);
  }
}

async function main() {
  const args = new Set(process.argv.slice(2));
  const isGenerate = args.has('--generate');
  const isJsonOutput = args.has('--json');

  if (isGenerate) {
    const doc = await writeVectorDocument();
    if (!isJsonOutput) {
      console.log(
        `Generated ${doc.vectors.length} deterministic vectors -> ${path.relative(REPO_ROOT, VECTORS_PATH)} (Node ${process.version})`,
      );
    }
  }

  const raw = readFileSync(VECTORS_PATH, 'utf8');
  const doc = JSON.parse(raw);
  assert.ok(Array.isArray(doc.vectors) && doc.vectors.length > 0, 'vectors array must be non-empty');
  assert.equal(doc.vectorCount, doc.vectors.length, 'vectorCount must equal vectors.length');

  const results = [];
  let passed = 0;
  let failed = 0;
  const byCategory = {};

  for (const v of doc.vectors) {
    byCategory[v.category] ??= { total: 0, passed: 0, failed: 0 };
    byCategory[v.category].total += 1;

    try {
      const detail = await verifyVector(v);
      passed += 1;
      byCategory[v.category].passed += 1;
      results.push({ id: v.id, category: v.category, status: 'PASS', detail });
      if (!isJsonOutput) {
        console.log(`[PASS] ${v.id} (${v.category}) — ${detail}`);
      }
    } catch (err) {
      failed += 1;
      byCategory[v.category].failed += 1;
      const message = err instanceof Error ? err.message : String(err);
      results.push({ id: v.id, category: v.category, status: 'FAIL', error: message });
      if (!isJsonOutput) {
        console.error(`[FAIL] ${v.id} (${v.category}) — ${message}`);
      }
    }
  }

  const summary = {
    nodeVersion: process.version,
    baselineCommit: doc.baselineCommit,
    vectorsFile: path.relative(REPO_ROOT, VECTORS_PATH),
    total: doc.vectors.length,
    passed,
    failed,
    byCategory,
    results,
  };

  if (isJsonOutput) {
    console.log(JSON.stringify(summary, null, 2));
  } else {
    console.log('');
    console.log(
      `Summary: ${passed}/${doc.vectors.length} vectors passed, ${failed} failed (Node ${process.version})`,
    );
    for (const [cat, stats] of Object.entries(byCategory)) {
      console.log(`  - ${cat}: ${stats.passed}/${stats.total} passed`);
    }
  }

  if (failed > 0 || passed !== doc.vectors.length) {
    process.exit(1);
  }
}

await main();
