// @vitest-environment happy-dom
import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

const state = vi.hoisted(() => {
  const idle = { retryable: false, status: 'idle' as const };
  const created: { api: Record<string, any>; kind: 'oneshot' | 'realtime' }[] = [];
  const makeClient = (kind: 'oneshot' | 'realtime') => {
    const api = {
      cancel: vi.fn(async () => {}),
      dispose: vi.fn(async () => {}),
      getSnapshot: () => idle,
      prefetch: vi.fn(async () => {}),
      start: vi.fn(async () => {}),
      stop: vi.fn(async () => {}),
      subscribe: vi.fn(() => () => {}),
    };
    created.push({ api, kind });

    return api;
  };

  return { created, idle, makeClient };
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
    createRealtimeAsrSession: vi.fn(async () => {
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
});
