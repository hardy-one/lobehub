'use client';

import type { IEditor } from '@lobehub/editor';
import { toast } from '@lobehub/ui';
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';

import { asrService } from '@/services/asr';
import { useServerConfigStore } from '@/store/serverConfig';

import { BrowserAudioWorkletCapture, requestDictationMicrophone } from './audio';
import { type DictationCancelReason, RealtimeDictationClient } from './client';
import type {
  RealtimeAsrSessionResponse,
  RealtimeDictationErrorCode,
  RealtimeDictationSnapshot,
} from './contract';
import { RealtimeDictationError } from './contract';
import { LexicalDictationEditor } from './editor';
import { OneshotDictationClient } from './oneshotClient';
import { resolveAsrModel } from './resolveAsrModel';
import { createRealtimeAsrSession } from './service';

const createSocket = (url: string) => new WebSocket(url);
const FALLBACK_SNAPSHOT: RealtimeDictationSnapshot = { retryable: false, status: 'idle' };
const getFallbackSnapshot = () => FALLBACK_SNAPSHOT;
const subscribeFallback = () => () => undefined;

/** Public surface shared by the realtime and oneshot implementations. */
export interface DictationClient {
  cancel: (reason?: DictationCancelReason) => Promise<void>;
  dispose: () => Promise<void>;
  getSnapshot: () => RealtimeDictationSnapshot;
  prefetch: () => Promise<void>;
  start: () => Promise<void>;
  stop: () => Promise<void>;
  subscribe: (listener: () => void) => () => void;
}

// Codes that mean the realtime transport itself is unusable, while one-shot transcription —
// which goes through the tRPC `asr.transcribe` endpoint instead — can still work. `AUTH_FAILED`,
// `PROVIDER_BILLING_BLOCKED` and `SESSION_LIMIT_EXCEEDED` are deliberately absent: they reflect
// account-level conditions that would fail one-shot just as well.
const FALLBACK_CODES = new Set<RealtimeDictationErrorCode>([
  'INTERNAL_ERROR',
  'NETWORK_DISCONNECTED',
  'PROTOCOL_ERROR',
  'PROVIDER_CAPACITY',
  'PROVIDER_DISCONNECTED',
  'PROVIDER_NOT_CONFIGURED',
  'PROVIDER_REGION_UNAVAILABLE',
  'PROVIDER_TIMEOUT',
  'PROVIDER_UNAVAILABLE',
  'SESSION_EXPIRED',
  'SESSION_CREATE_FAILED',
  'WORKER_RESTART',
]);

const isFallbackCode = (code: RealtimeDictationErrorCode | undefined): boolean =>
  code !== undefined && FALLBACK_CODES.has(code);

export const shouldFallbackToOneshot = (error: unknown): boolean =>
  error instanceof RealtimeDictationError && isFallbackCode(error.code);

export interface DictationProbeResult {
  fallback: boolean;
  probed: boolean;
  session?: RealtimeAsrSessionResponse;
}

/**
 * First stage of `auto`: ask the admission endpoint which transport is usable
 * before a press. It never constructs a socket; a successful session is reused
 * by the realtime client so prefetch costs no extra network round trip.
 */
export const probeRealtimeAdmission = async (
  createSession: (signal: AbortSignal) => Promise<unknown>,
  signal: AbortSignal,
): Promise<DictationProbeResult> => {
  try {
    const session = (await createSession(signal)) as RealtimeAsrSessionResponse;
    return { fallback: false, probed: true, session };
  } catch (error) {
    return { fallback: shouldFallbackToOneshot(error), probed: true };
  }
};

interface DictationClients {
  oneshot: OneshotDictationClient;
  realtime: RealtimeDictationClient;
}

/**
 * The admission probe's session is good for one start: it backs the first socket and nothing
 * else. Handing the same one out twice reconnects a session the gateway already knows.
 */
export const takeProbedSession = (
  probe: { session?: RealtimeAsrSessionResponse } | undefined,
): RealtimeAsrSessionResponse | undefined => {
  const session = probe?.session;
  if (session && probe) probe.session = undefined;

  return session;
};

export const useDictation = (editor?: IEditor) => {
  const serverMode = useServerConfigStore((s) => s.serverConfig.voiceDictationMode ?? 'auto');
  const { t } = useTranslation('chat');
  const editorAdapter = useMemo(
    () => (editor ? new LexicalDictationEditor(editor) : undefined),
    [editor],
  );
  const probeRef = useRef<
    { promise: Promise<DictationProbeResult>; signal?: AbortController } | undefined
  >(undefined);
  const clients = useMemo<DictationClients | undefined>(() => {
    if (!editorAdapter) return undefined;

    const oneshot = new OneshotDictationClient({
      createCapture: BrowserAudioWorkletCapture.create,
      editor: editorAdapter,
      requestMicrophone: requestDictationMicrophone,
      resolveModel: resolveAsrModel,
      transcribe: async (input, signal) => (await asrService.transcribeAudio(input, signal)).text,
    });
    const realtime = new RealtimeDictationClient({
      createCapture: BrowserAudioWorkletCapture.create,
      createSession: async (signal) => {
        const probe = await probeRef.current?.promise;

        return takeProbedSession(probe) ?? createRealtimeAsrSession(signal);
      },
      createWebSocket: createSocket,
      editor: editorAdapter,
      requestMicrophone: requestDictationMicrophone,
    });
    return { oneshot, realtime };
  }, [editorAdapter]);

  // An `auto` decision survives the whole hover → press → stop lifecycle and
  // resets only when the deployment mode or editor changes.
  const [activeMode, setActiveMode] = useState(serverMode);
  useEffect(() => setActiveMode(serverMode), [serverMode, clients]);
  const fallbackNotified = useRef(false);
  useEffect(() => {
    fallbackNotified.current = false;
    return () => {
      probeRef.current?.signal?.abort();
      probeRef.current = undefined;
    };
  }, [activeMode, clients]);

  const active = useMemo(() => {
    if (!clients) return undefined;
    return activeMode === 'oneshot' ? clients.oneshot : clients.realtime;
  }, [activeMode, clients]);
  const activeRef = useRef<DictationClient | undefined>(active);
  activeRef.current = active;
  const activeModeRef = useRef(activeMode);
  activeModeRef.current = activeMode;
  /** Bumped by stop/cancel/dispose so a probe still in flight cannot start a session after. */
  const generationRef = useRef(0);
  // `useSyncExternalStore` resubscribes only when the subscribe function changes, so this
  // identity has to follow the active client. A stable forwarding wrapper would leave the UI
  // attached to the client that was active on mount.
  const subscribe = useCallback(
    (listener: () => void) => active?.subscribe(listener) ?? (() => undefined),
    [active],
  );
  const getSnapshot = useCallback(() => active?.getSnapshot() ?? FALLBACK_SNAPSHOT, [active]);

  useEffect(
    () => () => {
      if (!clients) return;
      void clients.realtime.dispose();
      void clients.oneshot.dispose();
    },
    [clients],
  );

  const notifyFallback = useCallback(() => {
    if (fallbackNotified.current) return;
    fallbackNotified.current = true;
    toast.info(t('voiceDictation.fallbackToOneshot'));
  }, [t]);

  const wrappedClient = useMemo<DictationClient | undefined>(() => {
    if (!clients) return undefined;

    /**
     * Ask the admission endpoint once per lifecycle and share the answer between hover
     * and press. Touch devices and mobile never hover, so `auto` cannot rely on
     * `prefetch` having run — and `RealtimeDictationClient.start()` swallows its own
     * failures, which means a missing probe surfaces an error instead of a fallback.
     */
    const ensureProbe = () => {
      if (!probeRef.current?.promise) {
        const controller = new AbortController();
        probeRef.current = {
          promise: probeRealtimeAdmission(createRealtimeAsrSession, controller.signal),
          signal: controller,
        };
      }
      return probeRef.current.promise;
    };

    // Hover (`prefetch`) and press (`start`) can reach the fallback decision together. One
    // promise keeps them from disposing the realtime client twice, and the mode switches
    // before the await so the second caller sees the decision as already taken.
    let switching: Promise<void> | undefined;
    const switchToOneshot = (): Promise<void> => {
      switching ??= (async () => {
        activeRef.current = clients.oneshot;
        setActiveMode('oneshot');
        notifyFallback();
        await clients.realtime.dispose();
      })();

      return switching;
    };

    return {
      cancel: (...args) => {
        generationRef.current += 1;
        return activeRef.current?.cancel(...args) ?? Promise.resolve();
      },
      dispose: (...args) => {
        generationRef.current += 1;
        return activeRef.current?.dispose(...args) ?? Promise.resolve();
      },
      getSnapshot,
      prefetch: async () => {
        const current = activeRef.current;
        if (!current || current === clients.oneshot) return;
        if (activeMode !== 'auto') {
          await current.prefetch();
          return;
        }
        const generation = generationRef.current;
        const probe = await ensureProbe();
        if (generation !== generationRef.current) return;
        if (probe.fallback) {
          await switchToOneshot();
          return;
        }
        if (!probe.session && activeRef.current === current) await current.prefetch();
      },
      start: async () => {
        const current = activeRef.current;
        if (!current) return;
        if (current === clients.oneshot || activeMode !== 'auto') {
          await current.start();
          return;
        }
        const generation = generationRef.current;
        const probe = await ensureProbe();
        if (generation !== generationRef.current) return;

        if (probe.fallback) {
          // Hover and press can share the probe; whichever resumes first switches, and the
          // other reuses that same switch instead of starting the rejected realtime client.
          await switchToOneshot();
          if (generation !== generationRef.current) return;
          await clients.oneshot.start();
          return;
        }

        // The probe ran while a mode or editor change could have replaced the active client;
        // start whatever is active now, never the client this call captured.
        if (activeModeRef.current !== 'auto' || activeRef.current !== current) {
          await activeRef.current?.start();
          return;
        }
        try {
          await current.start();
        } catch (error) {
          if (generation !== generationRef.current) return;
          if (!shouldFallbackToOneshot(error)) throw error;
          await switchToOneshot();
          if (generation === generationRef.current) await clients.oneshot.start();
          return;
        }
        if (generation !== generationRef.current) return;
        const snapshot = current.getSnapshot();
        if (snapshot.status !== 'error' || !isFallbackCode(snapshot.errorCode)) return;

        await switchToOneshot();
        if (generation === generationRef.current) await clients.oneshot.start();
      },
      stop: (...args) => {
        generationRef.current += 1;
        return activeRef.current?.stop(...args) ?? Promise.resolve();
      },
      subscribe,
    };
  }, [activeMode, clients, getSnapshot, notifyFallback, subscribe]);

  const snapshot = useSyncExternalStore(
    wrappedClient?.subscribe ?? subscribeFallback,
    wrappedClient?.getSnapshot ?? getFallbackSnapshot,
    getFallbackSnapshot,
  );

  return { client: wrappedClient, ...snapshot };
};
