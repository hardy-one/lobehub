import { estimateTextTokens } from '@lobechat/token-estimator';
import {
  BIG_FIVE_DOMAIN_DESCRIPTIONS,
  BIG_FIVE_FACET_LABELS,
  COGNITIVE_FUNCTION_DESCRIPTIONS,
  MBTI_TYPE_DESCRIPTIONS,
  PERSONALITY_BIG_FIVE_FACETS,
  type PersonalityBigFiveDomain,
  type PersonalityBigFiveDomainLevel,
  type PersonalityMbtiTypeName,
  type UserPersonalityDocument,
} from '@lobechat/types';
import debug from 'debug';

import { BaseFirstUserContentProvider } from '../base/BaseFirstUserContentProvider';
import { type PipelineContext, type ProcessorOptions } from '../types';

const log = debug('context-engine:provider:PersonalityInjector');

/**
 * Hard ceiling for the rendered block. The v3 render sends measurements and the conclusion only:
 * the type with its description, eight function strengths with their descriptions, five domain
 * scores with band and description, thirty facet scores and the conclusion. It never sends evidence,
 * so a complete profile lands around 1.1k tokens.
 */
export const PERSONALITY_INJECTION_MAX_TOKENS = 1200;

const BIG_FIVE_DOMAIN_LABELS = {
  A: 'Agreeableness',
  C: 'Conscientiousness',
  E: 'Extraversion',
  N: 'Neuroticism',
  O: 'Openness',
} as const;

/** Rendering order of the five domains, matching the injected facet groups. */
const BIG_FIVE_DOMAIN_ORDER: readonly PersonalityBigFiveDomain[] = ['O', 'C', 'E', 'A', 'N'];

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

export type PersonalityInjectionSectionName =
  'bigFive' | 'conclusion' | 'facets' | 'mbti' | 'source';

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

/**
 * `document.mbti.type` is a template literal over the eight letters, which also admits combinations
 * that never occur. The description record only covers the sixteen real types, so an unknown type
 * renders without a description instead of inventing one.
 */
const readTypeDescription = (type: UserPersonalityDocument['mbti']['type']): string | undefined =>
  Object.hasOwn(MBTI_TYPE_DESCRIPTIONS, type)
    ? MBTI_TYPE_DESCRIPTIONS[type as PersonalityMbtiTypeName]
    : undefined;

/**
 * #86 derives the band during extraction and persists it on the domain. Older documents have no
 * `level`; the injection layer must not backfill it from `score`, so a missing level simply renders
 * the score without a band and without a description.
 */
const readDomainLevel = (item: {
  level?: PersonalityBigFiveDomainLevel;
}): PersonalityBigFiveDomainLevel | undefined => {
  const { level } = item;
  return level === 'high' || level === 'low' || level === 'medium' ? level : undefined;
};

const renderSourceSection = (profile: UserPersonalityInjectionSnapshot): string =>
  [
    `<user_personality source="人格档案 (personality profile)" capturedAt="${formatCapturedAt(profile.capturedAt)}" version="${profile.version}">`,
    'This is a historical personality snapshot captured at the time and version above. It can age; use it as background, not as live state.',
  ].join('\n');

/** The strength is the measurement; the description explains what the function judges by. */
const renderMbtiSection = (document: UserPersonalityDocument): string => {
  const functions = [...document.mbti.cognitiveFunctions].sort(
    (left, right) => left.position - right.position,
  );
  const description = readTypeDescription(document.mbti.type);
  const lines = ['## MBTI', `- Type: ${document.mbti.type}`];

  if (description) lines.push(`- Description: ${description}`);

  if (functions.length > 0) {
    lines.push('- Function stack:');
    for (const item of functions) {
      lines.push(
        `  ${item.position}. ${item.function} (strength ${item.strength}) — ${COGNITIVE_FUNCTION_DESCRIPTIONS[item.function]}`,
      );
    }
  }

  return lines.join('\n');
};

/** One line per domain: score / 100 — band — description. */
const renderBigFiveSection = (document: UserPersonalityDocument): string => {
  const domains = new Map(document.bigFive.domains.map((item) => [item.domain, item]));
  const lines = BIG_FIVE_DOMAIN_ORDER.map((domain) => {
    const label = BIG_FIVE_DOMAIN_LABELS[domain];
    const item = domains.get(domain);

    if (item === undefined) return `- ${label} (${domain}): not available`;

    const level = readDomainLevel(item);

    if (level === undefined) return `- ${label} (${domain}): ${item.score}/100`;

    return `- ${label} (${domain}): ${item.score}/100 — ${level} — ${BIG_FIVE_DOMAIN_DESCRIPTIONS[domain][level]}`;
  });

  return ['## Big Five', ...lines].join('\n');
};

/** Thirty facet scores, grouped O / C / E / A / N and named, so a facet reads without a legend. */
const renderFacetSection = (document: UserPersonalityDocument): string => {
  const scores = new Map(document.bigFive.facets.map((item) => [item.facet, item.score]));
  const lines: string[] = ['## Big Five facets'];

  for (const domain of BIG_FIVE_DOMAIN_ORDER) {
    const domainLines = PERSONALITY_BIG_FIVE_FACETS.filter((facet) =>
      facet.startsWith(domain),
    ).flatMap((facet) => {
      const score = scores.get(facet);

      return score === undefined ? [] : [`  ${BIG_FIVE_FACET_LABELS[facet]}: ${score}`];
    });

    if (domainLines.length === 0) continue;

    lines.push(`${domain} (${BIG_FIVE_DOMAIN_LABELS[domain]})`, ...domainLines);
  }

  // A document with no facet scores renders nothing rather than a bare header.
  return lines.length === 1 ? '' : lines.join('\n');
};

const renderConclusionSection = (document: UserPersonalityDocument): string =>
  document.conclusion.trim() ? ['## Conclusion', document.conclusion].join('\n') : '';

/**
 * A profile without facet evidence is not a personality observation, so nothing is injected.
 * Evidence now lives only on the facet that quotes it; the document has no evidence array.
 */
export const hasPersonalityEvidence = (document: UserPersonalityDocument): boolean =>
  document.bigFive.facets.some((facet) => facet.evidence.length > 0);

interface RenderedSection {
  content: string;
  name: PersonalityInjectionSectionName;
}

const buildSections = (profile: UserPersonalityInjectionSnapshot): RenderedSection[] => {
  const { document } = profile;

  const sections: RenderedSection[] = [
    { content: renderSourceSection(profile), name: 'source' },
    { content: renderMbtiSection(document), name: 'mbti' },
    { content: renderBigFiveSection(document), name: 'bigFive' },
    { content: renderFacetSection(document), name: 'facets' },
    { content: renderConclusionSection(document), name: 'conclusion' },
  ];

  return sections.filter((section) => section.content.length > 0);
};

/**
 * Render the persisted personality profile with a fixed template. Every section is always emitted
 * in full; the caller decides whether the total fits its budget. Evidence is never rendered, only
 * the measurements it supports.
 */
export const renderPersonalityInjection = (
  profile: UserPersonalityInjectionSnapshot,
  options: { maxTokens?: number } = {},
): PersonalityInjectionRenderResult | null => {
  if (!hasPersonalityEvidence(profile.document)) return null;

  const maxTokens = options.maxTokens ?? PERSONALITY_INJECTION_MAX_TOKENS;
  const rendered = buildSections(profile);
  // The opening tag in the source section wraps the whole block, so the close must be emitted even
  // though no section renders anymore (the old evidence section used to carry it).
  const content = [...rendered.map((section) => section.content), '</user_personality>'].join(
    '\n\n',
  );
  const sections: PersonalityInjectionSection[] = rendered.map(({ content, name }) => ({
    name,
    tokens: estimateTextTokens(content),
  }));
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
      // block keeps every request working; trimming it here would silently drop measurements.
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
