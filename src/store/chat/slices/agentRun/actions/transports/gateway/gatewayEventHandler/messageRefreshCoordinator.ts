import type { ConversationContext, UIChatMessage } from '@lobechat/types';
import debug from 'debug';
import isEqual from 'fast-deep-equal';

import { readConversationMessages } from '@/helpers/conversationMessageRead';
import type { ChatStore } from '@/store/chat/store';
import { messageMapKey } from '@/store/chat/utils/messageMapKey';

const log = debug('lobe-client:message-refresh');

/**
 * Events arrive in short bursts (parallel tools, a step hand-off, an
 * intervention and its acknowledgement). Wait briefly before the leading read
 * so the burst becomes one request; a request that arrives while a read is in
 * flight opens one trailing read after it instead of one read per event.
 */
export const MESSAGE_REFRESH_COALESCE_MS = 32;

export interface MessageSnapshotDelta {
  added: string[];
  changed: boolean;
  removed: string[];
  reordered: boolean;
  unchanged: number;
  updated: string[];
}

/**
 * Classify what one authoritative conversation snapshot changes in the client
 * list. This is the client-side half of incremental sync: additions, edits
 * (including a tool row's plugin state), deletions and reordering are distinct
 * outcomes, while an identical snapshot settles without a write.
 */
export const diffMessageSnapshot = (
  current: UIChatMessage[],
  incoming: UIChatMessage[],
): MessageSnapshotDelta => {
  const currentById = new Map(current.map((message) => [message.id, message]));
  const incomingById = new Map(incoming.map((message) => [message.id, message]));

  const added = incoming.filter((message) => !currentById.has(message.id)).map((m) => m.id);
  const removed = current.filter((message) => !incomingById.has(message.id)).map((m) => m.id);
  const updated = incoming
    .filter((message) => {
      const previous = currentById.get(message.id);
      return previous !== undefined && !isEqual(previous, message);
    })
    .map((message) => message.id);

  const currentCommon = current.filter((message) => incomingById.has(message.id));
  const incomingCommon = incoming.filter((message) => currentById.has(message.id));
  const reordered =
    currentCommon.length === incomingCommon.length &&
    currentCommon.some((message, index) => message.id !== incomingCommon[index].id);

  return {
    added,
    changed: added.length > 0 || removed.length > 0 || updated.length > 0 || reordered,
    removed,
    reordered,
    unchanged: incoming.length - added.length - updated.length,
    updated,
  };
};

export interface MessageRefreshOptions {
  /** The terminal read must not wait out the coalescing window. */
  immediate?: boolean;
  /** A newer operation owns the conversation, so this read must not replace its list. */
  isSuperseded?: () => boolean;
  /** Diagnostic label for DEBUG=lobe-client:message-refresh. */
  reason: string;
  /** Mid-stream reads skip Work-summary assembly and graft rendered works back. */
  skipWorks?: boolean;
}

interface PendingRefresh {
  options: MessageRefreshOptions;
  reject: (reason?: unknown) => void;
  resolve: (messages: UIChatMessage[] | undefined) => void;
}

export interface MessageRefreshStats {
  applied: number;
  batches: number;
  coalesced: number;
  reads: number;
  requested: number;
  unchanged: number;
}

interface MessageRefreshCoordinatorOptions {
  coalesceMs?: number;
  context: ConversationContext;
  getCurrentMessages: () => UIChatMessage[];
  read: (options: { skipWorks: boolean }) => Promise<UIChatMessage[]>;
  replaceMessages: (messages: UIChatMessage[], options: { preserveWorks?: boolean }) => void;
}

/**
 * One refresh coordinator per store + conversation. Every gateway event routes
 * through it, so handlers for the same topic share the request window instead
 * of each starting a full-topic read.
 */
export const createMessageRefreshCoordinator = ({
  context,
  coalesceMs = MESSAGE_REFRESH_COALESCE_MS,
  getCurrentMessages,
  read,
  replaceMessages,
}: MessageRefreshCoordinatorOptions) => {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let inFlight: Promise<void> | undefined;
  let pending: PendingRefresh[] = [];
  let snapshotGeneration = 0;
  const stats: MessageRefreshStats = {
    applied: 0,
    batches: 0,
    coalesced: 0,
    reads: 0,
    requested: 0,
    unchanged: 0,
  };

  const clearTimer = () => {
    if (timer === undefined) return;
    clearTimeout(timer);
    timer = undefined;
  };

  const startRead = (): Promise<void> => {
    if (inFlight) return inFlight;
    if (pending.length === 0) return Promise.resolve();

    clearTimer();
    const batch = pending;
    pending = [];
    const batchGeneration = snapshotGeneration;
    const readSkipWorks = batch.every(({ options }) => options.skipWorks === true);

    stats.batches += 1;
    stats.coalesced += Math.max(0, batch.length - 1);

    inFlight = (async () => {
      let messages: UIChatMessage[] | undefined;
      let error: unknown;

      try {
        stats.reads += 1;
        messages = await read({ skipWorks: readSkipWorks });
      } catch (readError) {
        error = readError;
      }

      // A pushed `message_patch` / `uiMessages` snapshot is newer than this
      // read. Do not let the older DB view overwrite it.
      const stale = snapshotGeneration !== batchGeneration;
      const superseded = batch.some(({ options }) => options.isSuperseded?.());

      if (error !== undefined) {
        log(
          '[refresh] failed | topic=%s | reasons=%s | batch=%d | reads=%d',
          context.topicId,
          batch.map(({ options }) => options.reason).join(','),
          batch.length,
          stats.reads,
        );
        for (const item of batch) item.reject(error);
      } else if (stale || superseded) {
        log(
          '[refresh] dropped | topic=%s | stale=%s | superseded=%s | reasons=%s',
          context.topicId,
          stale,
          superseded,
          batch.map(({ options }) => options.reason).join(','),
        );
        for (const item of batch) item.resolve(undefined);
      } else if (messages) {
        const delta = diffMessageSnapshot(getCurrentMessages(), messages);
        if (delta.changed) stats.applied += 1;
        else stats.unchanged += 1;

        log(
          '[refresh] applied | topic=%s | reasons=%s | batch=%d | reads=%d | added=%d | updated=%d | removed=%d | reordered=%s',
          context.topicId,
          batch.map(({ options }) => options.reason).join(','),
          batch.length,
          stats.reads,
          delta.added.length,
          delta.updated.length,
          delta.removed.length,
          delta.reordered,
        );

        replaceMessages(messages, { preserveWorks: readSkipWorks ? true : undefined });
        for (const item of batch) item.resolve(messages);
      } else {
        for (const item of batch) item.resolve(undefined);
      }

      inFlight = undefined;

      // Requests that arrived while this read was running cannot be satisfied
      // by its snapshot. They already paid the wait, so start their one shared
      // trailing read immediately instead of waiting another coalescing window.
      if (pending.length > 0) void startRead();
    })();

    return inFlight;
  };

  const schedule = (immediate: boolean) => {
    if (inFlight) return;
    if (immediate) {
      void startRead();
      return;
    }
    if (timer !== undefined) return;
    timer = setTimeout(() => {
      timer = undefined;
      void startRead();
    }, coalesceMs);
  };

  const refresh = (options: MessageRefreshOptions): Promise<UIChatMessage[] | undefined> => {
    stats.requested += 1;
    const promise = new Promise<UIChatMessage[] | undefined>((resolve, reject) => {
      pending.push({ options, reject, resolve });
    });
    schedule(options.immediate === true);
    return promise;
  };

  return {
    /**
     * Tell the coordinator that an event-applied snapshot became the client
     * source of truth, so an older in-flight DB read cannot replace it.
     */
    notePushedSnapshot: () => {
      snapshotGeneration += 1;
    },
    /** No read running, nothing queued and no coalescing window open. */
    isIdle: () => timer === undefined && inFlight === undefined && pending.length === 0,
    refresh,
    stats: () => ({ ...stats }),
  };
};

export type MessageRefreshCoordinator = ReturnType<typeof createMessageRefreshCoordinator>;

const coordinators = new WeakMap<() => ChatStore, Map<string, MessageRefreshCoordinator>>();

/**
 * Conversations one store keeps a coordinator for. A gateway handler recreates its coordinator on
 * demand, so an old conversation only pays one extra read; holding every conversation of a long
 * session instead keeps a closure, its stats and its buffers alive for the life of the tab.
 */
const MAX_CACHED_COORDINATORS = 32;

/** Drop the oldest idle coordinators until the cache is back within its bound. */
const evictIdleCoordinators = (byConversation: Map<string, MessageRefreshCoordinator>) => {
  if (byConversation.size <= MAX_CACHED_COORDINATORS) return;

  for (const [key, coordinator] of byConversation) {
    if (byConversation.size <= MAX_CACHED_COORDINATORS) return;
    if (coordinator.isIdle()) byConversation.delete(key);
  }
};

/**
 * Reuse one coordinator for all gateway handlers attached to one store and
 * conversation. A second handler for the same topic joins the first one's
 * read instead of issuing a duplicate full-topic query.
 */
export const getMessageRefreshCoordinator = (
  get: () => ChatStore,
  context: ConversationContext,
): MessageRefreshCoordinator => {
  let byConversation = coordinators.get(get);
  if (!byConversation) {
    byConversation = new Map();
    coordinators.set(get, byConversation);
  }

  const key = messageMapKey(context);
  const existing = byConversation.get(key);
  if (existing) return existing;

  const coordinator = createMessageRefreshCoordinator({
    context,
    getCurrentMessages: () => get().dbMessagesMap[key] ?? [],
    read: ({ skipWorks }) =>
      readConversationMessages(skipWorks ? { ...context, skipWorks: true } : context),
    replaceMessages: (messages, { preserveWorks }) => {
      get().replaceMessages(messages, { context, preserveWorks });
    },
  });
  byConversation.set(key, coordinator);
  evictIdleCoordinators(byConversation);
  return coordinator;
};
