import { estimateTextTokens } from '@lobechat/token-estimator';
import type { PersonalityBigFiveDomainLevel, UserPersonalityDocument } from '@lobechat/types';
import debug from 'debug';

import { BaseFirstUserContentProvider } from '../base/BaseFirstUserContentProvider';
import { type PipelineContext, type ProcessorOptions } from '../types';

const log = debug('context-engine:provider:PersonalityInjector');

export const PERSONALITY_INJECTION_MAX_TOKENS = 800;

const BIG_FIVE_DOMAIN_LABELS = {
  A: 'Agreeableness',
  C: 'Conscientiousness',
  E: 'Extraversion',
  N: 'Neuroticism',
  O: 'Openness',
} as const;

export interface UserPersonalityInjectionSnapshot {
  capturedAt: Date | number | string;
  document: UserPersonalityDocument;
  userId?: string;
  version: number;
}

export interface UserPersonalityConfig {
  enabled?: boolean;
  /**
   * Hard ceiling for the rendered block. Exceeding it skips the whole block and logs a warning;
   * content is never trimmed.
   */
  maxTokens?: number;
  profile?: UserPersonalityInjectionSnapshot;
}

export type PersonalityInjectionSectionName = 'bigFive' | 'conclusion' | 'mbti' | 'source';

export interface PersonalityInjectionSection {
  name: PersonalityInjectionSectionName;
  tokens: number;
}

export interface PersonalityInjectionRenderResult {
  content: string;
  sections: PersonalityInjectionSection[];
  totalTokens: number;
}

export interface PersonalityInjectionBudgetDetails {
  largestSection: PersonalityInjectionSection;
  maxTokens: number;
  sections: PersonalityInjectionSection[];
  totalTokens: number;
}

export class PersonalityInjectionBudgetError extends Error {
  readonly code = 'PERSONALITY_INJECTION_BUDGET_EXCEEDED';

  constructor(readonly details: PersonalityInjectionBudgetDetails) {
    const counts = details.sections
      .map((section) => `${section.name}=${section.tokens}`)
      .join(', ');

    super(
      `Personality injection exceeds the ${details.maxTokens}-token budget ` +
        `(${details.totalTokens} tokens). Per-section tokens: ${counts}. ` +
        `Largest section: ${details.largestSection.name} (${details.largestSection.tokens} tokens). ` +
        'The block is not trimmed; shorten the source profile instead.',
    );
    this.name = 'PersonalityInjectionBudgetError';
  }
}

const formatCapturedAt = (value: UserPersonalityInjectionSnapshot['capturedAt']): string => {
  const date = value instanceof Date ? value : new Date(value);
  return Number.isNaN(date.getTime()) ? String(value) : date.toISOString();
};

const renderMbtiSection = (document: UserPersonalityDocument): string => {
  const functions = [...document.mbti.cognitiveFunctions].sort(
    (left, right) => left.position - right.position,
  );
  const stack = functions.map((item) => `  ${item.position}. ${item.function}`).join('\n');

  return ['## MBTI', `- Type: ${document.mbti.type}`, '- Function stack:', stack].join('\n');
};

/**
 * #86 derives the band during extraction and persists it on the domain. Older documents have no
 * `level`; the injection layer must not backfill it from `score`, so a missing level is simply not
 * rendered.
 */
const readDomainLevel = (item: {
  level?: PersonalityBigFiveDomainLevel;
}): PersonalityBigFiveDomainLevel | undefined => {
  const { level } = item;
  return level === 'high' || level === 'low' || level === 'medium' ? level : undefined;
};

const renderBigFiveSection = (document: UserPersonalityDocument): string => {
  const domains = new Map(document.bigFive.domains.map((item) => [item.domain, item]));
  const lines = (['O', 'C', 'E', 'A', 'N'] as const).map((domain) => {
    const label = BIG_FIVE_DOMAIN_LABELS[domain];
    const item = domains.get(domain);

    if (item === undefined) return `- ${label} (${domain}): not available`;

    const level = readDomainLevel(item);
    const band = level ? ` — ${level}` : '';

    return `- ${label} (${domain}): ${item.score}/100${band}`;
  });

  return ['## Big Five', ...lines].join('\n');
};

/**
 * A profile without any trait evidence is not a personality observation, so nothing is injected.
 * Evidence now lives only on the facets and functions that quote it.
 */
export const hasPersonalityEvidence = (document: UserPersonalityDocument): boolean =>
  document.bigFive.facets.some((facet) => facet.evidence.length > 0) ||
  document.mbti.cognitiveFunctions.some((assessment) => assessment.evidence.length > 0);

/**
 * Render the persisted personality profile with a fixed template. Every section is always
 * emitted in full; the caller decides whether the total fits its budget.
 */
export const renderPersonalityInjection = (
  profile: UserPersonalityInjectionSnapshot,
  options: { maxTokens?: number } = {},
): PersonalityInjectionRenderResult | null => {
  const { document } = profile;
  if (!hasPersonalityEvidence(document)) return null;

  const maxTokens = options.maxTokens ?? PERSONALITY_INJECTION_MAX_TOKENS;
  const sectionContents: Record<PersonalityInjectionSectionName, string> = {
    bigFive: renderBigFiveSection(document),
    conclusion: ['## Conclusion', document.conclusion].join('\n'),
    mbti: renderMbtiSection(document),
    source: [
      `<user_personality source="人格档案 (personality profile)" capturedAt="${formatCapturedAt(profile.capturedAt)}" version="${profile.version}">`,
      'This is a historical personality snapshot captured at the time and version above. It can age; use it as background, not as live state.',
    ].join('\n'),
  };

  const content = [
    sectionContents.source,
    sectionContents.mbti,
    sectionContents.bigFive,
    sectionContents.conclusion,
  ].join('\n\n');

  const sections: PersonalityInjectionSection[] = (
    ['source', 'mbti', 'bigFive', 'conclusion'] as const
  ).map((name) => ({ name, tokens: estimateTextTokens(sectionContents[name]) }));
  const totalTokens = estimateTextTokens(content);

  if (totalTokens > maxTokens) {
    const largestSection = sections.reduce((largest, section) =>
      section.tokens > largest.tokens ? section : largest,
    );

    throw new PersonalityInjectionBudgetError({
      largestSection,
      maxTokens,
      sections,
      totalTokens,
    });
  }

  return { content, sections, totalTokens };
};

/**
 * Injects the persisted personality profile as a separate historical-snapshot block after user
 * memories. It never trims: an oversized profile is skipped as a whole so the request can proceed.
 */
export class PersonalityInjector extends BaseFirstUserContentProvider {
  readonly name = 'PersonalityInjector';

  private readonly logger?: ProcessorOptions['logger'];

  constructor(
    private config: UserPersonalityConfig,
    options: ProcessorOptions = {},
  ) {
    super(options);
    this.logger = options.logger;
  }

  protected buildContent(_context: PipelineContext): string | null {
    if (this.config.enabled === false) return null;

    const { profile } = this.config;
    if (!profile || !hasPersonalityEvidence(profile.document)) return null;

    try {
      const rendered = renderPersonalityInjection(profile, { maxTokens: this.config.maxTokens });
      if (!rendered) return null;

      log(
        'Personality snapshot prepared: version=%d, tokens=%d',
        profile.version,
        rendered.totalTokens,
      );

      return rendered.content;
    } catch (error) {
      // A historical profile can outgrow the budget after extraction rules change. Skipping the
      // block keeps every request working; trimming it here would silently drop persisted evidence.
      if (!(error instanceof PersonalityInjectionBudgetError)) throw error;

      this.warnBudgetExceeded(error.details, profile);
      return null;
    }
  }

  private warnBudgetExceeded(
    details: PersonalityInjectionBudgetDetails,
    profile: UserPersonalityInjectionSnapshot,
  ): void {
    const perSection = details.sections
      .map((section) => `${section.name}=${section.tokens} tokens`)
      .join(', ');
    const message =
      `skipped personality injection (version=${profile.version}, ` +
      `capturedAt=${formatCapturedAt(profile.capturedAt)}, userId=${profile.userId ?? 'unknown'}): ` +
      `the rendered block exceeds the ${details.maxTokens}-token ` +
      `budget (total=${details.totalTokens} tokens; per-section ${perSection}; ` +
      `largest=${details.largestSection.name}:${details.largestSection.tokens} tokens). ` +
      'The whole block was skipped, not trimmed.';

    if (this.logger) {
      this.logger(message, 'warn');
      return;
    }

    console.warn(`[PersonalityInjector] ${message}`);
  }
}
