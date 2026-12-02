import debug from 'debug';

import { BaseProcessor } from '../base/BaseProcessor';
import type { Message, PipelineContext, ProcessorOptions } from '../types';

const log = debug('context-engine:provider:TimeReminderInjector');

/** Default cadence: remind again only when the next turn is >= 10 min later. */
const DEFAULT_INTERVAL_MS = 10 * 60 * 1000;

const REMINDER_TAG = '<current_time_reminder>';

export interface TimeReminderInjectorConfig {
  enabled?: boolean;
  intervalMs?: number;
  timezone?: string | null;
}

/**
 * Context-injection carriers are synthetic `role: user` messages (user memory,
 * expertise, ... — see BaseFirstUserContentProvider / BaseVirtualLastUserContentProvider).
 * They are stamped with `createdAt = Date.now()` and sit ahead of the real user
 * turns. Counting them as turns would anchor the reminder on a synthetic "now"
 * and hide the real turn's own timestamp.
 */
const isInjectionCarrier = (message: Message): boolean =>
  message.meta?.systemInjection === true ||
  message.meta?.virtualLastUser === true ||
  // AgentManagementContextInjector splices this delegation hint as a standalone
  // role:'user' message with createdAt=now, deliberately without systemInjection
  // (so it isn't merged by BaseFirstUserContentProvider). It is still synthetic.
  message.meta?.injectType === 'agent-mention-delegation';

/**
 * `Message.createdAt` is an epoch-milliseconds number on the canonical path,
 * but DB rehydrates and tests carry ISO strings or Date objects. Normalize
 * explicitly — `Date.parse(number)` coerces to a garbage string and yields NaN.
 */
const toEpochMs = (value: unknown): number | undefined => {
  if (typeof value === 'number' && Number.isFinite(value)) return value;
  if (value instanceof Date) return value.getTime();
  if (typeof value === 'string') {
    const t = Date.parse(value);
    return Number.isFinite(t) ? t : undefined;
  }
  return undefined;
};

const textOf = (content: Message['content']): string => {
  if (typeof content === 'string') return content;
  if (Array.isArray(content))
    return content
      .filter((part: any) => part?.type === 'text')
      .map((part: any) => part.text ?? '')
      .join('\n');
  return '';
};

/**
 * Prepend a block to a message body, before the user's own words. Self-contained
 * (no SYSTEM CONTEXT wrapper / context.instruction): a time snapshot is an
 * environment fact, not optional "context", and reads plainly at the head of
 * the turn. Handles string and multimodal content; for the latter it prepends
 * to the first text part, or inserts one at the front when there is none.
 */
const prependBlock = (message: Message, block: string): Message => {
  const current = message.content;
  if (typeof current === 'string') {
    return { ...message, content: `${block}\n\n${current}` };
  }
  if (Array.isArray(current)) {
    const firstTextIndex = current.findIndex((part: any) => part?.type === 'text');
    if (firstTextIndex !== -1) {
      const next = [...current];
      next[firstTextIndex] = {
        ...next[firstTextIndex],
        text: `${block}\n\n${next[firstTextIndex].text}`,
      };
      return { ...message, content: next };
    }
    return { ...message, content: [{ text: block, type: 'text' }, ...current] };
  }
  return message;
};

/**
 * Stamps the head of the current turn with an absolute time snapshot, so the
 * model keeps a sense of when each turn happened and how far apart turns are.
 *
 * Only the last real user turn is stamped. Earlier turns keep their reminder
 * through the context-replay snapshot: the coordinator captures each provider's
 * contribution per message and replays it verbatim, so a historical turn is
 * never rewritten. Re-stamping them here would inject a second copy on every
 * later invocation — the snapshot already carries the first one. This is also
 * why the processor is registered under `messageProviders` in
 * `contextReplayProcessorScope`: its contribution belongs to one message.
 *
 * The decision depends only on immutable data — the turn's own `createdAt` and
 * the previous real turn's — so a replayed prefix stays byte-identical as the
 * conversation grows. The content is that absolute instant, never a relative
 * "N minutes ago" that would drift between requests.
 *
 * Deliberately does NOT use BaseEveryUserContentProvider: its wrapWithSystemContext
 * adds a SYSTEM CONTEXT wrapper + "only required when the query relies on it"
 * instruction and appends to the tail. We want a bare `<current_time_reminder>`
 * block at the head of the turn instead.
 */
export class TimeReminderInjector extends BaseProcessor {
  readonly name = 'TimeReminderInjector';

  constructor(
    private config: TimeReminderInjectorConfig = {},
    options: ProcessorOptions = {},
  ) {
    super(options);
  }

  protected async doProcess(context: PipelineContext): Promise<PipelineContext> {
    if (!this.config.enabled) return this.markAsExecuted(context);

    // Fallback visibility: an unset zone renders UTC (server / bot runs have no
    // browser probe), and an invalid zone would silently drop every reminder.
    // Without these lines neither case leaves a trace in the operation log.
    if (!this.config.timezone) {
      log('timezone unset — falling back to UTC');
    } else if (!this.isValidTimezone(this.config.timezone)) {
      log('timezone %s is invalid — reminders skipped', this.config.timezone);
    }

    const cloned = this.cloneContext(context);
    const index = this.findLastRealUserTurn(cloned.messages);
    if (index === -1) return this.markAsExecuted(cloned);

    const message = cloned.messages[index];
    // A replayed wire history already carries the block; stamping again would
    // duplicate it inside the same turn.
    if (textOf(message.content).includes(REMINDER_TAG)) return this.markAsExecuted(cloned);

    const at = toEpochMs(message.createdAt);
    if (at === undefined) return this.markAsExecuted(cloned);

    const interval = this.config.intervalMs ?? DEFAULT_INTERVAL_MS;
    const previousAt = this.previousTurnAt(cloned.messages, index);
    if (previousAt !== undefined && at - previousAt < interval) {
      return this.markAsExecuted(cloned);
    }

    const stamp = this.formatTime(at);
    if (!stamp) return this.markAsExecuted(cloned); // invalid timezone — never abort the pipeline

    cloned.messages[index] = prependBlock(
      message,
      `${REMINDER_TAG}\nIt is ${stamp} (${this.config.timezone || 'UTC'}).\n</current_time_reminder>`,
    );
    cloned.metadata[`${this.name}InjectedCount`] = 1;
    return this.markAsExecuted(cloned);
  }

  private findLastRealUserTurn(messages: Message[]): number {
    for (let i = messages.length - 1; i >= 0; i--) {
      const message = messages[i];
      if (message.role !== 'user' || isInjectionCarrier(message)) continue;
      return i;
    }
    return -1;
  }

  private previousTurnAt(messages: Message[], from: number): number | undefined {
    for (let i = from - 1; i >= 0; i--) {
      const message = messages[i];
      if (message.role !== 'user' || isInjectionCarrier(message)) continue;
      return toEpochMs(message.createdAt);
    }
    return undefined;
  }

  private isValidTimezone(tz: string): boolean {
    try {
      new Intl.DateTimeFormat('en-US', { timeZone: tz });
      return true;
    } catch {
      return false;
    }
  }

  /** Format an epoch instant as `Fri 2026-11-20 16:37:03 +08:00`, or null on bad zone. */
  private formatTime(t: number): string | null {
    const tz = this.config.timezone || 'UTC';
    try {
      // Assemble from parts rather than relying on a locale's default layout:
      // Intl's sv-SE shortcut can omit the day field on some Node versions.
      const parts = new Intl.DateTimeFormat('en-US', {
        day: '2-digit',
        hour: '2-digit',
        hourCycle: 'h23',
        minute: '2-digit',
        month: '2-digit',
        second: '2-digit',
        timeZone: tz,
        timeZoneName: 'longOffset',
        weekday: 'short',
        year: 'numeric',
      }).formatToParts(new Date(t));
      const get = (type: Intl.DateTimeFormatPartTypes) =>
        parts.find((p) => p.type === type)?.value ?? '';
      // `longOffset` yields "GMT+08:00"; normalize to "+08:00" (and GMT to +00:00).
      const offset = get('timeZoneName').replace(/^GMT/, '') || '+00:00';
      return (
        `${get('weekday')} ${get('year')}-${get('month')}-${get('day')} ` +
        `${get('hour')}:${get('minute')}:${get('second')} ${offset}`
      );
    } catch {
      return null;
    }
  }
}
