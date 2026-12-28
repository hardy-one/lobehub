// @vitest-environment node
import { ModelProvider } from 'model-bank';
import OpenAI from 'openai';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { magpieModelKey, params } from './index';

const model = (over: Record<string, any>) => ({ object: 'model', ...over });

const serveModels = (data: any[]) => vi.fn().mockResolvedValue({ data, object: 'list' });

describe('magpieModelKey', () => {
  it('drops the provider prefix magpie puts on every id', () => {
    expect(magpieModelKey('workbuddy/kimi-k3-1')).toBe('kimi-k3-1');
    expect(magpieModelKey('anthropic/claude-opus-5.5')).toBe('claude-opus-5-5');
  });

  it('reads a version dot as magpie spells it, a dash', () => {
    expect(magpieModelKey('kimi-k3.1')).toBe('kimi-k3-1');
    expect(magpieModelKey('kimi-k2.7-code')).toBe('kimi-k2-7-code');
  });

  it('spells Fireworks p for a dot as a dash too', () => {
    expect(magpieModelKey('deepseek-v4p1')).toBe('deepseek-v4-1');
  });

  it('keeps a letter after the digits, so gpt-4o keeps its name', () => {
    expect(magpieModelKey('gpt-4o')).toBe('gpt-4o');
    expect(magpieModelKey('openai/gpt-4o-mini')).toBe('gpt-4o-mini');
  });

  it('takes a vendor snapshot date off', () => {
    expect(magpieModelKey('claude-opus-4-5-20251101')).toBe('claude-opus-4-5');
    expect(magpieModelKey('glm-4.6@20250501')).toBe('glm-4-6');
  });

  it('reduces spaces and underscores to one dash', () => {
    expect(magpieModelKey('GPT-6 Sol')).toBe('gpt-6-sol');
    expect(magpieModelKey('some_model')).toBe('some-model');
  });

  it('reads the model of a routing group, by either id magpie gives one', () => {
    expect(magpieModelKey('auto/claude-opus-5.5')).toBe('claude-opus-5-5');
    expect(magpieModelKey('group/auto-claude-opus-5-5')).toBe('claude-opus-5-5');
  });

  it('drops every prefix, not just one', () => {
    expect(magpieModelKey('remote/magpieai/openai/gpt-5.6-sol')).toBe('gpt-5-6-sol');
  });
});

describe('params', () => {
  it('registers as its own provider', () => {
    expect(params.provider).toBe(ModelProvider.Magpie);
  });

  it('points at the gateway on the loopback port', () => {
    expect(params.baseURL).toBe('http://127.0.0.1:3425/v1');
  });

  it('names LobeHub in the User-Agent the gateway counts callers by', () => {
    const client = params.customClient!.createClient!({ apiKey: 'placeholder-to-avoid-error' });

    expect(client).toBeInstanceOf(OpenAI);
    // The SDK keeps its headers on the client it builds.
    expect(
      (client['_options']?.defaultHeaders as Record<string, string | undefined> | undefined)?.[
        'User-Agent'
      ],
    ).toMatch(/^lobehub\//);
  });

  it('keeps a header it was handed, rather than overwriting it', () => {
    const client = params.customClient!.createClient!({
      apiKey: 'placeholder-to-avoid-error',
      defaultHeaders: { 'X-Trace': 'kept' },
    });

    expect(
      (client['_options']?.defaultHeaders as Record<string, string | undefined> | undefined)?.[
        'X-Trace'
      ],
    ).toBe('kept');
  });

  it('turns debug output on only when asked', () => {
    delete process.env.DEBUG_MAGPIE_CHAT_COMPLETION;
    delete process.env.DEBUG_MAGPIE_RESPONSES;
    expect(params.debug!.chatCompletion!()).toBe(false);
    expect(params.debug!.responses!()).toBe(false);

    process.env.DEBUG_MAGPIE_CHAT_COMPLETION = '1';
    process.env.DEBUG_MAGPIE_RESPONSES = '1';
    expect(params.debug!.chatCompletion!()).toBe(true);
    expect(params.debug!.responses!()).toBe(true);

    delete process.env.DEBUG_MAGPIE_CHAT_COMPLETION;
    delete process.env.DEBUG_MAGPIE_RESPONSES;
  });
});

describe('the model list magpie serves', () => {
  let listModels: ReturnType<typeof serveModels>;

  const load = async (data: any[] | { chat: any[]; nonChat: any[] }) => {
    const chat = Array.isArray(data) ? data : data.chat;
    const nonChat = Array.isArray(data) ? [] : data.nonChat;
    listModels = vi.fn().mockImplementation((options?: { query?: { kind?: string } }) =>
      Promise.resolve({
        data: options?.query?.kind ? nonChat : chat,
        object: 'list',
      }),
    );
    const client = { models: { list: listModels } } as any;

    return params.models!({ client } as any);
  };

  beforeEach(() => {
    listModels = serveModels([]);
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('keeps the id magpie serves, so a request goes to the model it listed', async () => {
    const cards = await load([
      model({ id: 'workbuddy/kimi-k3-1', display_name: 'Kimi K3.1' }),
      model({ id: 'openai/gpt-5.6-sol', display_name: 'GPT-5.6 Sol' }),
    ]);

    expect(cards.map((c) => c.id)).toEqual(['workbuddy/kimi-k3-1', 'openai/gpt-5.6-sol']);
  });

  it('takes magpie’s window over model-bank’s, the user being able to set it', async () => {
    const cards = await load([model({ context_length: 400_000, id: 'anthropic/claude-opus-5.5' })]);

    expect(cards[0].contextWindowTokens).toBe(400_000);
  });

  it('takes magpie’s reply limit as it is, having kept it within the window already', async () => {
    const cards = await load([
      model({ context_length: 200_000, id: 'openai/gpt-5.6-sol', max_output_tokens: 128_000 }),
    ]);

    expect(cards[0].maxOutput).toBe(128_000);
  });

  it('takes whether the model sees images from magpie, which the user can switch either way', async () => {
    const sees = await load([
      model({ id: 'openai/gpt-5.6-sol', modalities: { input: ['text', 'image'] } }),
    ]);
    expect(sees[0].vision).toBe(true);

    const blind = await load([
      model({ id: 'openai/gpt-5.6-sol', modalities: { input: ['text'] } }),
    ]);
    expect(blind[0].vision).toBe(false);
  });

  it('leaves vision unsaid for a model magpie says nothing about', async () => {
    const cards = await load([model({ id: 'someone/unknown-model-x' })]);

    expect(cards[0]).not.toHaveProperty('vision', true);
  });

  it('takes the other modalities magpie lists, sound and video among them', async () => {
    const cards = await load([
      model({
        id: 'google/gemini-omni-3',
        modalities: { input: ['text', 'image', 'audio', 'video'], output: ['text', 'image'] },
      }),
    ]);

    expect(cards[0]).toMatchObject({ audio: true, imageOutput: true, video: true, vision: true });
  });

  it('reads a modality magpie leaves out as one the model does not have', async () => {
    const cards = await load([
      model({ id: 'openai/gpt-5.6-sol', modalities: { input: ['text', 'image'] } }),
    ]);

    expect(cards[0].audio).toBe(false);
    expect(cards[0].video).toBe(false);
  });

  it('leaves sound unsaid when magpie lists no modalities', async () => {
    const cards = await load([model({ id: 'openai/gpt-5.6-sol' })]);

    expect(cards[0].audio).toBeUndefined();
  });

  it('reads magpie’s price, USD a token, as the USD a million model-bank prices in', async () => {
    const cards = await load([
      model({
        id: 'openai/gpt-5.6-sol',
        pricing: {
          completion: '0.00001',
          input_cache_read: '0.0000001',
          input_cache_write: '0.00000125',
          prompt: '0.000003',
        },
      }),
    ]);

    expect(cards[0].pricing).toEqual({
      currency: 'USD',
      units: [
        { name: 'textInput', rate: 3, strategy: 'fixed', unit: 'millionTokens' },
        { name: 'textOutput', rate: 10, strategy: 'fixed', unit: 'millionTokens' },
        { name: 'textInput_cacheRead', rate: 0.1, strategy: 'fixed', unit: 'millionTokens' },
        { name: 'textInput_cacheWrite', rate: 1.25, strategy: 'fixed', unit: 'millionTokens' },
      ],
    });
  });

  it('takes magpie’s price over model-bank’s, which is what the gateway bills', async () => {
    const cards = await load([
      model({ id: 'openai/gpt-5.6-sol', pricing: { completion: '0.00001', prompt: '0.000003' } }),
    ]);

    expect(cards[0].pricing?.units).toEqual([
      { name: 'textInput', rate: 3, strategy: 'fixed', unit: 'millionTokens' },
      { name: 'textOutput', rate: 10, strategy: 'fixed', unit: 'millionTokens' },
    ]);
  });

  it('keeps model-bank’s price when magpie gives none', async () => {
    const cards = await load([model({ id: 'openai/gpt-5.6-sol' })]);

    expect(cards[0].pricing?.units?.length).toBeGreaterThan(0);
  });

  it('reads magpie’s own price by the tier it names, what a request that size costs whole', async () => {
    const cards = await load([
      model({
        id: 'openai/gpt-6-luna',
        magpie_price: { input: 0.1, output: 0.5, tiers: [{ above: 272_000, input: 0.2 }] },
      }),
    ]);

    expect(cards[0].pricing).toEqual({
      currency: 'USD',
      units: [
        {
          mode: 'volume',
          name: 'textInput',
          strategy: 'tiered',
          tiers: [
            { rate: 0.1, upTo: 272_000 },
            { rate: 0.2, upTo: 'infinity' },
          ],
          unit: 'millionTokens',
        },
        {
          mode: 'volume',
          name: 'textOutput',
          strategy: 'tiered',
          tiers: [
            { rate: 0.5, upTo: 272_000 },
            // a tier naming no price for this one keeps the price below it
            { rate: 0.5, upTo: 'infinity' },
          ],
          unit: 'millionTokens',
        },
      ],
    });
  });

  it('reads magpie’s own price flat when it names no tier', async () => {
    const cards = await load([
      model({ id: 'openai/gpt-5.6-sol', magpie_price: { input: 3, output: 10 } }),
    ]);

    expect(cards[0].pricing?.units).toEqual([
      { name: 'textInput', rate: 3, strategy: 'fixed', unit: 'millionTokens' },
      { name: 'textOutput', rate: 10, strategy: 'fixed', unit: 'millionTokens' },
    ]);
  });

  it('takes magpie’s own price over the same price a token', async () => {
    const cards = await load([
      model({
        id: 'openai/gpt-5.6-sol',
        magpie_price: { input: 3, output: 10 },
        pricing: { completion: '0.00001', prompt: '0.000001' },
      }),
    ]);

    expect(cards[0].pricing?.units).toEqual([
      { name: 'textInput', rate: 3, strategy: 'fixed', unit: 'millionTokens' },
      { name: 'textOutput', rate: 10, strategy: 'fixed', unit: 'millionTokens' },
    ]);
  });

  it('reads search from either way magpie says the model searches', async () => {
    const cards = await load([
      model({ id: 'openai/gpt-5.6-sol', web_search: 'native' }),
      model({ id: 'workbuddy/kimi-k3-1', web_search: 'magpie' }),
    ]);

    expect(cards.map((c) => c.search)).toEqual([true, true]);
  });

  it('leaves search to model-bank when magpie says nothing', async () => {
    const cards = await load([model({ id: 'workbuddy/kimi-k3-1' })]);

    expect(cards[0].search).not.toBe(true);
  });

  it('leaves search off a model magpie lists only to embed', async () => {
    const cards = await load([
      model({ id: 'chatanywhere/text-embedding-3-small', web_search: 'magpie' }),
    ]);

    expect(cards[0].type).toBe('embedding');
    expect(cards[0].search).not.toBe(true);
  });

  it('takes the reasoning levels magpie kept', async () => {
    const cards = await load([
      model({ id: 'openai/gpt-5.6-sol', reasoning_levels: ['low', 'high'] }),
    ]);

    expect(cards[0].reasoning).toBe(true);
  });

  it('keeps the user switching reasoning off, rather than model-bank’s answer', async () => {
    const cards = await load([
      // model-bank says kimi-k3 thinks; the user turned it off in magpie.
      model({ id: 'moonshot/kimi-k3', reasoning: false }),
    ]);

    expect(cards[0].reasoning).toBe(false);
  });

  it('leaves reasoning to model-bank and the id when magpie says nothing', async () => {
    const cards = await load([model({ id: 'somelab/experimental-llm-v0' })]);

    expect(cards[0].reasoning).toBe(false);
  });

  it('reads tool calls from magpie, which answers for every model it serves', async () => {
    const cards = await load([
      // A group of the user's own: model-bank never saw the name, so nothing
      // else on the id would say the model takes tool calls.
      model({ id: 'group/my-fastest', tool_call: true }),
    ]);

    expect(cards[0].functionCall).toBe(true);
  });

  it('reads the params magpie accepts when it gives no flag', async () => {
    const cards = await load([
      model({ id: 'group/my-fastest', supported_parameters: ['tools', 'tool_choice'] }),
    ]);

    expect(cards[0].functionCall).toBe(true);
  });

  it('keeps a model magpie reports without tool calls off, model-bank notwithstanding', async () => {
    const cards = await load([
      // model-bank says kimi-k3 takes tool calls; magpie says this one does not.
      model({ id: 'moonshot/kimi-k3', tool_call: false }),
    ]);

    expect(cards[0].functionCall).toBe(false);
  });

  it('reads tool calls from model-bank when magpie says nothing', async () => {
    const cards = await load([model({ context_length: 1_000_000, id: 'moonshot/kimi-k3' })]);

    expect(cards[0].functionCall).toBe(true);
  });

  it('takes the effort spec from model-bank, which is what makes a level selectable', async () => {
    const cards = await load([
      model({ id: 'moonshot/kimi-k3', reasoning_levels: ['low', 'medium', 'high'] }),
    ]);

    // magpie's levels say the model thinks; the levels and default the vendor
    // accepts are only in model-bank.
    expect(cards[0].reasoning).toBe(true);
    expect(cards[0].settings?.reasoningEffort).toEqual({
      default: 'max',
      levels: ['low', 'high', 'max'],
    });
  });

  it('leaves the settings empty for a model model-bank does not know', async () => {
    const cards = await load([model({ id: 'somelab/experimental-llm-v0' })]);

    expect(cards[0].settings).toBeUndefined();
  });

  it('offers the gateway’s own levels when model-bank has no card for the model', async () => {
    const cards = await load([
      model({ id: 'somelab/experimental-llm-v0', reasoning_levels: ['low', 'high', 'max'] }),
    ]);

    // Nothing else in this deployment knows which strengths the model accepts, so the
    // gateway's list is the only one the settings page can offer.
    expect(cards[0].settings?.reasoningEffort).toEqual({ levels: ['low', 'high', 'max'] });
  });

  it('reads the gateway’s level objects and drops levels LobeHub does not know', async () => {
    const cards = await load([
      model({
        id: 'somelab/experimental-llm-v0',
        supported_reasoning_levels: [{ effort: 'high' }, { effort: 'turbo' }, { effort: 'low' }],
      }),
    ]);

    expect(cards[0].settings?.reasoningEffort).toEqual({ levels: ['low', 'high'] });
  });

  it('offers no thinking strength once the user turned thinking off in magpie', async () => {
    const cards = await load([
      model({ id: 'moonshot/kimi-k3', reasoning: false, reasoning_levels: ['low', 'high'] }),
    ]);

    // A level beside `reasoning: false` would let a choice be made that the
    // gateway pushes back up to its lowest thinking level.
    expect(cards[0].reasoning).toBe(false);
    expect(cards[0].settings?.reasoningEffort).toBeUndefined();
  });

  it('does not inherit model-bank reasoning params when magpie turns reasoning off', async () => {
    const cards = await load([model({ id: 'openai/gpt-5.6-sol', reasoning: false })]);

    expect(cards[0].reasoning).toBe(false);
    expect(cards[0].settings?.reasoningEffort).toBeUndefined();
    expect(cards[0].settings?.extendParams ?? []).not.toContain('reasoningMode');
    expect(cards[0].settings?.extendParams).toContain('textVerbosity');
  });

  it('keeps inheriting model-bank reasoning params when magpie leaves reasoning unsaid', async () => {
    const cards = await load([model({ id: 'openai/gpt-5.6-sol' })]);

    expect(cards[0].reasoning).toBe(true);
    expect(cards[0].settings?.reasoningEffort?.default).toBe('medium');
    expect(cards[0].settings?.extendParams).toContain('reasoningMode');
  });

  it('carries the params the vendor refuses, so the settings page hides them', async () => {
    const cards = await load([model({ id: 'moonshot/kimi-k3' })]);

    expect(cards[0].settings?.disabledParams).toEqual([
      'frequency_penalty',
      'presence_penalty',
      'temperature',
      'top_p',
    ]);
  });

  it('reaches a model-bank entry through the dot magpie spells as a dash', async () => {
    // `kimi-k3.1` is moonshot's; magpie serves it as `kimi-k3-1`.
    const cards = await load([model({ id: 'workbuddy/kimi-k3-1' })]);

    expect(cards[0].functionCall).toBeDefined();
  });

  it('reaches model-bank for a routing group too, the group serving that one model', async () => {
    // A group magpie found for kimi-k3, under the id it hands out. Asserting the
    // effort spec rather than tool calls keeps this about the lookup: tool
    // calls also come out true from the vendor keyword alone, so they pass
    // whether or not model-bank was reached.
    const cards = await load([model({ id: 'auto/kimi-k3' })]);

    expect(cards[0].settings?.reasoningEffort?.default).toBe('max');
  });

  it('finds no model-bank entry for a group of the user’s own, leaving the settings empty', async () => {
    const cards = await load([model({ id: 'group/my-fastest' })]);

    expect(cards[0].settings).toBeUndefined();
  });

  it('takes the name alone, the tag saying what a group is', async () => {
    const cards = await load([
      model({
        display_name: 'Claude Opus 5.5',
        id: 'group/auto-claude-opus-5-5',
        magpie_label: 'Claude Opus 5.5 · routing group',
      }),
    ]);

    expect(cards[0].displayName).toBe('Claude Opus 5.5');
  });

  it('keeps a label that says nothing extra, having no ` · ` to cut', async () => {
    const cards = await load([
      model({ id: 'somelab/experimental-llm-v0', magpie_label: 'experimental-llm-v0' }),
    ]);

    expect(cards[0].displayName).toBe('experimental-llm-v0');
  });

  it('keeps the provider magpie puts after the name, two vendors serving one model', async () => {
    const cards = await load([
      model({
        display_name: 'GPT-5.6 Sol',
        id: 'openai/gpt-5.6-sol',
        magpie_label: 'GPT-5.6 Sol · OpenAI',
      }),
      model({
        display_name: 'GPT-5.6 Sol',
        id: 'workbuddy/gpt-5.6-sol',
        magpie_label: 'GPT-5.6 Sol · WorkBuddy',
      }),
    ]);

    // Both rows sit under magpie, so the provider is the only thing telling the
    // two apart in the picker.
    expect(cards.map((c) => c.displayName)).toEqual([
      'GPT-5.6 Sol · OpenAI',
      'GPT-5.6 Sol · WorkBuddy',
    ]);
  });

  it('lists a model once though magpie repeats its row', async () => {
    const cards = await load([
      model({ display_name: 'GPT-5.6 Sol', id: 'openai/gpt-5.6-sol' }),
      model({ display_name: 'GPT-5.6 Sol', id: 'openai/gpt-5.6-sol' }),
    ]);

    expect(cards).toHaveLength(1);
  });

  it('keeps a bare id magpie lists beside the prefixed one, as the gateway chose to list both', async () => {
    const cards = await load([
      model({ display_name: 'GPT-5.6 Sol', id: 'openai/gpt-5.6-sol' }),
      model({ display_name: 'GPT-5.6 Sol', id: 'gpt-5.6-sol' }),
    ]);

    expect(cards.map((c) => c.id)).toEqual(['openai/gpt-5.6-sol', 'gpt-5.6-sol']);
  });

  it('keeps two providers serving one model apart, both ids carrying a prefix', async () => {
    const cards = await load([
      model({ display_name: 'GPT-5.6 Sol', id: 'openai/gpt-5.6-sol' }),
      model({ display_name: 'GPT-5.6 Sol', id: 'cpa/gpt-5.6-sol' }),
    ]);

    expect(cards.map((c) => c.id)).toEqual(['openai/gpt-5.6-sol', 'cpa/gpt-5.6-sol']);
  });

  it('asks for chat models plainly and non-chat kinds separately', async () => {
    await load([model({ id: 'openai/gpt-5.6-sol' })]);

    expect(listModels).toHaveBeenCalledTimes(2);

    const chatCall = listModels.mock.calls.find(([options]) => !options?.query?.kind)![0];
    expect(chatCall).toEqual({
      headers: { 'X-Magpie-Prices': '1' },
    });
    // magpie marks callers sending X-Magpie-Drawers as another magpie and
    // switches off bare model ids for them.
    expect(chatCall.headers).not.toHaveProperty('X-Magpie-Drawers');
    expect(chatCall.headers).not.toHaveProperty('X-Magpie-Deciders');

    const nonChatCall = listModels.mock.calls.find(([options]) => options?.query?.kind)![0];
    expect(nonChatCall.query.kind).toEqual(expect.stringContaining('image'));
    expect(nonChatCall.query.kind).toEqual(expect.not.stringContaining('chat'));
    expect(nonChatCall.headers).toMatchObject({
      'X-Magpie-Deciders': '1',
      'X-Magpie-Prices': '1',
    });
    expect(nonChatCall.headers).not.toHaveProperty('X-Magpie-Drawers');
    expect(nonChatCall.headers).not.toHaveProperty('X-Magpie-Videomakers');
  });

  it('keeps a bare chat id beside a same-named prefixed row when magpie lists both', async () => {
    const cards = await load([
      model({ id: 'kimi-k3.2-flash', magpie_label: 'kimi-k3.2-flash' }),
      model({ id: 'codex/kimi-k3.2-flash', magpie_label: 'kimi-k3.2-flash · Codex' }),
    ]);

    expect(cards.map((c) => c.id)).toEqual(['kimi-k3.2-flash', 'codex/kimi-k3.2-flash']);
  });

  it('keeps chat rows from the plain list and drops untyped rows from the kind list', async () => {
    const cards = await load({
      chat: [model({ id: 'moss' }), model({ id: 'group/hy4.1-flash' })],
      nonChat: [
        model({ id: 'workbuddy-ai/workbuddy-tts', kind: 'speech' }),
        model({ id: 'codex/codex-transcribe', kind: 'transcription' }),
        model({ id: 'opencode-go/qwen3-embedding-8b', kind: 'embedding' }),
        model({ id: 'moss' }),
      ],
    });

    expect(cards.map((c) => [c.id, c.type])).toEqual([
      ['moss', 'chat'],
      ['group/hy4.1-flash', 'chat'],
      ['workbuddy-ai/workbuddy-tts', 'tts'],
      ['codex/codex-transcribe', 'asr'],
      ['opencode-go/qwen3-embedding-8b', 'embedding'],
    ]);
  });

  it('files a drawer model as an image model, with a prompt to draw from', async () => {
    const cards = await load([
      model({
        id: 'qwen-token-plan/qwen-image-3.0-pro',
        kind: 'image',
        modalities: { input: ['text'], output: ['image'] },
      }),
    ]);

    expect(cards[0].type).toBe('image');
    expect(cards[0].parameters).toBeDefined();
  });

  it('reads every tier magpie names, not just the first boundary', async () => {
    const cards = await load([
      model({
        id: 'openai/gpt-6-astra',
        magpie_price: {
          input: 0.1,
          output: 0.5,
          tiers: [
            { above: 272_000, input: 0.2 },
            { above: 1_000_000, input: 0.4 },
          ],
        },
      }),
    ]);

    expect(cards[0].pricing?.units?.[0]).toEqual({
      mode: 'volume',
      name: 'textInput',
      strategy: 'tiered',
      tiers: [
        { rate: 0.1, upTo: 272_000 },
        { rate: 0.2, upTo: 1_000_000 },
        { rate: 0.4, upTo: 'infinity' },
      ],
      unit: 'millionTokens',
    });
  });

  it('files a video and a decision row by the kind magpie names', async () => {
    const cards = await load([
      model({
        id: 'grok/grok-imagine-video',
        kind: 'video',
        modalities: { input: ['text'], output: ['video'] },
      }),
      model({ id: 'opencode-zen/jev-1.13-free', kind: 'decision' }),
    ]);

    expect(cards.map((c) => [c.id, c.type])).toEqual([
      ['grok/grok-imagine-video', 'video'],
      ['opencode-zen/jev-1.13-free', 'decision'],
    ]);
  });

  const chatAndDrawerRows = () => [
    model({
      display_name: 'GPT Image 2',
      id: 'sapi-2/gpt-image-2',
      modalities: { input: ['text', 'image'], output: ['text'] },
    }),
    model({
      display_name: 'gpt-image-2',
      id: 'sapi-2/gpt-image-2',
      kind: 'image',
      modalities: { input: ['text'], output: ['image'] },
    }),
  ];

  it('keeps one card for a model listed as chat and as a drawer, as a chat that draws', async () => {
    const [chat, drawer] = chatAndDrawerRows();
    const cards = await load({ chat: [chat], nonChat: [drawer] });

    expect(cards).toHaveLength(1);
    // Staying a chat model keeps it in the conversation model list; `imageOutput` is what lets
    // the same card draw there instead of hiding it behind a separate image entry.
    expect(cards[0]).toMatchObject({ imageOutput: true, type: 'chat' });
    expect(cards[0].vision).toBe(true);
  });

  it('keeps the chat card whichever order the gateway lists the two rows in', async () => {
    const [chat, drawer] = chatAndDrawerRows();
    const cards = await load({ chat: [chat], nonChat: [drawer, chat] });

    expect(cards).toHaveLength(1);
    expect(cards[0]).toMatchObject({ imageOutput: true, type: 'chat' });
    expect(cards[0].vision).toBe(true);
  });

  it('marks a merged chat and drawer card as an explicit chat type', async () => {
    const [chat, drawer] = chatAndDrawerRows();
    const cards = await load({ chat: [chat], nonChat: [drawer] });

    expect((cards[0] as { explicitChatType?: boolean }).explicitChatType).toBe(true);
  });

  it('marks a row whose gateway kind is chat', async () => {
    const cards = await load([model({ id: 'openai/gpt-6-luna', kind: 'chat' })]);

    expect(cards[0].type).toBe('chat');
    expect((cards[0] as { explicitChatType?: boolean }).explicitChatType).toBe(true);
  });

  it('does not mark a card that only defaulted to chat', async () => {
    const cards = await load([model({ id: 'openai/gpt-6-luna' })]);

    expect(cards[0].type).toBe('chat');
    expect((cards[0] as { explicitChatType?: boolean }).explicitChatType).toBeUndefined();
  });
});
