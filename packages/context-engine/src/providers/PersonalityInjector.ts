import { estimateTextTokens } from '@lobechat/token-estimator';
import {
  BIG_FIVE_DOMAIN_DESCRIPTIONS,
  BIG_FIVE_FACET_LABELS,
  COGNITIVE_FUNCTION_DESCRIPTIONS,
  MBTI_TYPE_DESCRIPTIONS,
  PERSONALITY_BIG_FIVE_FACETS,
  PERSONALITY_FACET_DOMAINS,
  type PersonalityBigFiveDomain,
  type PersonalityBigFiveDomainLevel,
  type PersonalityMbtiTypeName,
  type UserPersonalityDocument,
} from '@lobechat/types';
import debug from 'debug';

import { BaseFirstUserContentProvider } from '../base/BaseFirstUserContentProvider';
import { type PipelineContext, type ProcessorOptions } from '../types';

const log = debug('context-engine:provider:PersonalityInjector');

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
    ? MBTI_TYPE_DESCRIPTIONS[type as PersonalityMbtiTypeName].en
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
        `  ${item.position}. ${item.function} (strength ${item.strength}) — ${COGNITIVE_FUNCTION_DESCRIPTIONS[item.function].en}`,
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

    return `- ${label} (${domain}): ${item.score}/100 — ${level} — ${BIG_FIVE_DOMAIN_DESCRIPTIONS[domain][level].en}`;
  });

  return ['## Big Five', ...lines].join('\n');
};

/** Thirty facet scores, grouped O / C / E / A / N and named, so a facet reads without a legend. */
const renderFacetSection = (document: UserPersonalityDocument): string => {
  const scores = new Map(document.bigFive.facets.map((item) => [item.facet, item.score]));
  const lines: string[] = ['## Big Five facets'];

  for (const domain of BIG_FIVE_DOMAIN_ORDER) {
    const domainLines = PERSONALITY_BIG_FIVE_FACETS.filter(
      (facet) => PERSONALITY_FACET_DOMAINS[facet] === domain,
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
 * Render the persisted personality profile with a fixed template. Every section is a fixed-size
 * measurement list except the conclusion, whose length is bounded by the extraction prompt
 * (at most 300 words) rather than by this renderer, so the whole block is always emitted.
 * Evidence is never rendered, only the measurements it supports.
 */
export const renderPersonalityInjection = (
  profile: UserPersonalityInjectionSnapshot,
): PersonalityInjectionRenderResult | null => {
  if (!hasPersonalityEvidence(profile.document)) return null;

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

  return { content, sections };
};

/**
 * Injects the persisted personality profile as a separate historical-snapshot block after user
 * memories. Its length is bounded where the content is generated, so it is always emitted in full.
 */
export class PersonalityInjector extends BaseFirstUserContentProvider {
  readonly name = 'PersonalityInjector';

  constructor(
    private config: UserPersonalityConfig,
    options: ProcessorOptions = {},
  ) {
    super(options);
  }

  protected buildContent(_context: PipelineContext): string | null {
    if (this.config.enabled === false) return null;

    const { profile } = this.config;
    if (!profile || !hasPersonalityEvidence(profile.document)) return null;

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
}
