import { type UserMemoryData } from '@lobechat/prompts';
import { promptUserMemory } from '@lobechat/prompts';
import debug from 'debug';

import { BaseFirstUserContentProvider } from '../base/BaseFirstUserContentProvider';
import { type Message, type PipelineContext, type ProcessorOptions } from '../types';
import {
  formatCapturedAt,
  hasLedgerEvidence,
  hasPersonalityEvidence,
  renderPersonalityInjection,
  type UserPersonalityConfig,
} from './PersonalityInjector';

declare module '../types' {
  interface PipelineContextMetadataOverrides {
    userMemoryInjected?: boolean;
  }
}

const log = debug('context-engine:provider:UserMemoryInjector');
const messageText = (content: Message['content']): string =>
  typeof content === 'string'
    ? content
    : content
        .filter((part) => part.type === 'text')
        .map((part) => part.text)
        .join('\n');

export interface UserMemoryInjectorConfig {
  enabled?: boolean;
  /** User memories data */
  memories?: UserMemoryData;
  /**
   * Persisted personality profile. It renders as a sub-section of the same `<user_memory>` block,
   * right after `<persona>`, so a profile and the memories it complements travel together.
   */
  personality?: UserPersonalityConfig;
}

export interface MemoryContext {
  /** Effective memory effort for the current request */
  effort?: 'high' | 'low' | 'medium';
}

/**
 * User Memory Injector
 * Responsible for injecting user memories into context before the first user message.
 * The personality profile is one section of that block, not a block of its own, so a run renders
 * at most one memory segment no matter which of the two switches is on.
 */
export class UserMemoryInjector extends BaseFirstUserContentProvider {
  readonly name = 'UserMemoryInjector';

  /** The block `buildContent` rendered for this run, or null when there was nothing to inject. */
  private injectedContent: string | null = null;

  constructor(
    private config: UserMemoryInjectorConfig,
    options: ProcessorOptions = {},
  ) {
    super(options);
  }

  /**
   * Render the profile once so the same gate decides both what is injected and what is logged.
   * Nothing is rendered when the personality switch is off or when neither the legacy document nor
   * the derived evidence ledger holds evidence.
   *
   * The switch is opt-out: `undefined` means on, only an explicit `false` turns it off.
   * `MessagesEngine` gates the same envelope before it builds this provider, so both entries read
   * an omitted flag the same way.
   */
  private renderPersonality(config?: UserPersonalityConfig): string | null {
    if (!config || config.enabled === false) return null;

    const { profile } = config;
    if (
      !profile ||
      (!hasPersonalityEvidence(profile.document) && !hasLedgerEvidence(profile.observations))
    ) {
      return null;
    }

    const rendered = renderPersonalityInjection(profile);
    if (!rendered) return null;

    log(
      'Personality snapshot prepared: version=%d, capturedAt=%s, userId=%s',
      profile.version,
      formatCapturedAt(profile.capturedAt),
      profile.userId ?? 'unknown',
    );

    return rendered.content;
  }

  protected buildContent(_context: PipelineContext): string | null {
    this.injectedContent = null;
    if (this.config.enabled === false) return null;

    const { memories, personality } = this.config;
    const personalityContent = this.renderPersonality(personality);

    // Either switch alone is enough to render the block: the profile is a section of it.
    if (!memories && !personalityContent) return null;

    const content = promptUserMemory({ memories: memories ?? {}, personality: personalityContent });

    if (!content) {
      log('No user memories to inject');
      return null;
    }

    const hasPersona = !!(memories?.persona?.narrative || memories?.persona?.tagline);
    const identitiesCount = memories?.identities?.length || 0;
    const contextsCount = memories?.contexts?.length || 0;
    const preferencesCount = memories?.preferences?.length || 0;

    log(
      `User memories prepared: persona=${hasPersona}, personality=${!!personalityContent}, ${identitiesCount} identity(ies), ${contextsCount} context(s), ${preferencesCount} preference(s)`,
    );

    this.injectedContent = content;

    return content;
  }

  protected async doProcess(context: PipelineContext): Promise<PipelineContext> {
    const result = await super.doProcess(context);

    // Report what the request actually carries: a switched-off envelope, a config with no
    // renderable evidence, or a context without a user turn injects no block even though the
    // config may still hold memories or a profile.
    result.metadata.userMemoryInjected =
      !!this.injectedContent &&
      result.messages.some((message) =>
        messageText(message.content).includes(this.injectedContent!),
      );

    return result;
  }
}
