// @vitest-environment happy-dom
import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

const state = vi.hoisted(() => {
  const idle = { retryable: false, status: 'idle' as const };
  const created: {
    api: Record<string, any>;
    kind: 'oneshot' | 'realtime';
    snapshot: { current: { errorCode?: string; retryable: boolean; status: 'error' | 'idle' } };
  }[] = [];
  const makeClient = (kind: 'oneshot' | 'realtime') => {
    const snapshot: {
      current: { errorCode?: string; retryable: boolean; status: 'error' | 'idle' };
    } = { current: idle };
    const api = {
      cancel: vi.fn(async () => {}),
      dispose: vi.fn(async () => {}),
      getSnapshot: vi.fn(() => snapshot.current),
      prefetch: vi.fn(async () => {}),
      start: vi.fn(async () => {}),
      stop: vi.fn(async () => {}),
      subscribe: vi.fn(() => () => {}),
    };
    created.push({ api, kind, snapshot });

    return api;
  };

  return {
    created,
    createRealtimeAsrSession: undefined as undefined | ((signal: AbortSignal) => Promise<unknown>),
    idle,
    makeClient,
  };
});
vi.mock('@/store/serverConfig', () => ({
  useServerConfigStore: (selector: (store: any) => unknown) =>
    selector({ serverConfig: { voiceDictationMode: 'auto' } }),
}));
vi.mock('@/services/asr', () => ({ asrService: { transcribeAudio: vi.fn() } }));
vi.mock('@lobehub/ui', () => ({ toast: { info: vi.fn() } }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: () => 'fallback' }) }));
vi.mock('./audio', () => ({
  BrowserAudioWorkletCapture: { create: vi.fn() },
  requestDictationMicrophone: vi.fn(),
}));
vi.mock('./editor', () => ({ LexicalDictationEditor: class {} }));
vi.mock('./resolveAsrModel', () => ({ resolveAsrModel: () => ({ model: 'm', provider: 'p' }) }));
vi.mock('./service', async () => {
  const { RealtimeDictationError } = await import('./contract');

  return {
    createRealtimeAsrSession: vi.fn(async (signal: AbortSignal) => {
      if (state.createRealtimeAsrSession) return state.createRealtimeAsrSession(signal);
      throw new RealtimeDictationError('PROVIDER_NOT_CONFIGURED', false);
    }),
  };
});
vi.mock('./client', () => ({
  RealtimeDictationClient: class {
    constructor() {
      return state.makeClient('realtime') as any;
    }
  },
}));
vi.mock('./oneshotClient', () => ({
  OneshotDictationClient: class {
    constructor() {
      return state.makeClient('oneshot') as any;
    }
  },
}));

const { useDictation } = await import('./useDictation');

describe('useDictation client switching', () => {
  it('resubscribes to the one-shot client after the admission fallback', async () => {
    // The editor has to be stable: a new object every render rebuilds both clients.
    const editor = {} as any;
    const { result } = renderHook(() => useDictation(editor));
    const before = result.current.client!.subscribe;

    await act(async () => {
      await result.current.client!.prefetch();
    });

    // A fresh subscribe identity is what makes React drop the realtime subscription; a stable
    // forwarding wrapper left the UI attached to the client it mounted with.
    expect(result.current.client!.subscribe).not.toBe(before);

    const oneshot = state.created.findLast((entry) => entry.kind === 'oneshot')!.api;
    result.current.client!.subscribe(() => {});
    expect(oneshot.subscribe).toHaveBeenCalled();
  });

  it('starts only the one-shot client when prefetch and start share a delayed fallback probe', async () => {
    state.created.length = 0;
    const editor = {} as any;
    const { result } = renderHook(() => useDictation(editor));
    const realtime = state.created.find((entry) => entry.kind === 'realtime')!.api;
    const oneshot = state.created.find((entry) => entry.kind === 'oneshot')!.api;

    const { RealtimeDictationError } = await import('./contract');
    let rejectProbe!: (error: unknown) => void;
    state.createRealtimeAsrSession = () =>
      new Promise((_resolve, reject) => {
        rejectProbe = reject;
      });

    let prefetch!: Promise<void>;
    let start!: Promise<void>;
    await act(async () => {
      prefetch = result.current.client!.prefetch();
      start = result.current.client!.start();
      rejectProbe(new RealtimeDictationError('PROVIDER_NOT_CONFIGURED', false));
      await Promise.all([prefetch, start]);
    });

    expect(realtime.start).not.toHaveBeenCalled();
    expect(realtime.dispose).toHaveBeenCalledTimes(1);
    expect(oneshot.start).toHaveBeenCalledTimes(1);
    state.createRealtimeAsrSession = undefined;
  });

  it('does not start anything when the user cancels while the probe is pending', async () => {
    state.created.length = 0;
    const editor = {} as any;
    const { result } = renderHook(() => useDictation(editor));
    const realtime = state.created.find((entry) => entry.kind === 'realtime')!.api;
    const oneshot = state.created.find((entry) => entry.kind === 'oneshot')!.api;

    const { RealtimeDictationError } = await import('./contract');
    let rejectProbe!: (error: unknown) => void;
    state.createRealtimeAsrSession = () =>
      new Promise((_resolve, reject) => {
        rejectProbe = reject;
      });

    let starting!: Promise<void>;
    await act(async () => {
      starting = result.current.client!.start();
      await Promise.resolve();
      await result.current.client!.stop();
      rejectProbe(new RealtimeDictationError('PROVIDER_NOT_CONFIGURED', false));
      await starting;
    });

    expect(realtime.start).not.toHaveBeenCalled();
    expect(oneshot.start).not.toHaveBeenCalled();
    state.createRealtimeAsrSession = undefined;
  });

  it('switches to one-shot when the WebSocket handshake times out after admission succeeds', async () => {
    state.created.length = 0;
    state.createRealtimeAsrSession = async () => ({});
    const editor = {} as any;
    const { result } = renderHook(() => useDictation(editor));
    const realtime = state.created.find((entry) => entry.kind === 'realtime')!;
    const oneshot = state.created.find((entry) => entry.kind === 'oneshot')!;

    realtime.snapshot.current = {
      errorCode: 'PROVIDER_TIMEOUT',
      retryable: true,
      status: 'error',
    };

    await act(async () => {
      await result.current.client!.start();
    });

    expect(realtime.api.dispose).toHaveBeenCalledTimes(1);
    expect(oneshot.api.start).toHaveBeenCalledTimes(1);
    state.createRealtimeAsrSession = undefined;
  });

  it('does not switch to one-shot for account-level errors', async () => {
    state.created.length = 0;
    state.createRealtimeAsrSession = async () => ({});
    const editor = {} as any;
    const { result } = renderHook(() => useDictation(editor));
    const realtime = state.created.find((entry) => entry.kind === 'realtime')!;
    const oneshot = state.created.find((entry) => entry.kind === 'oneshot')!;

    realtime.snapshot.current = {
      errorCode: 'AUTH_FAILED',
      retryable: false,
      status: 'error',
    };

    await act(async () => {
      await result.current.client!.start();
    });

    expect(realtime.api.dispose).not.toHaveBeenCalled();
    expect(oneshot.api.start).not.toHaveBeenCalled();
    expect(result.current.client!.getSnapshot()).toMatchObject({
      errorCode: 'AUTH_FAILED',
      status: 'error',
    });
    state.createRealtimeAsrSession = undefined;
  });
});
