import { estimateTextTokens } from '@lobechat/token-estimator';
import {
  BIG_FIVE_DOMAIN_DESCRIPTIONS,
  BIG_FIVE_FACET_LABELS,
  COGNITIVE_FUNCTION_DESCRIPTIONS,
  dimensionsFromLegacyType,
  MBTI_TYPE_DESCRIPTIONS,
  normalizePersonalityDocument,
  PERSONALITY_BIG_FIVE_FACETS,
  PERSONALITY_COGNITIVE_FUNCTIONS,
  PERSONALITY_DIMENSION_KEYS,
  PERSONALITY_FACET_DOMAINS,
  PERSONALITY_UNDETERMINED_LEAN,
  PERSONALITY_UNKNOWN_MBTI_LETTER,
  type PersonalityBigFiveDomain,
  type PersonalityBigFiveDomainLevel,
  type PersonalityCognitiveFunction,
  type PersonalityMbtiTypeName,
  type UserPersonalityDimensionJudgement,
  type UserPersonalityDocument,
} from '@lobechat/types';
/**
 * Rendering of the persisted personality profile. The block is a section of `<user_memory>`, which
 * `UserMemoryInjector` composes through `promptUserMemory`; this module owns the text only.
 */
const BIG_FIVE_DOMAIN_LABELS = {
  A: 'Agreeableness',
  C: 'Conscientiousness',
  E: 'Extraversion',
  N: 'Neuroticism',
  O: 'Openness',
} as const;

/** Rendering order of the five domains, matching the injected facet groups. */
const BIG_FIVE_DOMAIN_ORDER: readonly PersonalityBigFiveDomain[] = ['O', 'C', 'E', 'A', 'N'];

/** Canonical function order for a fully determined type; rendering only, no strength is read. */
const TYPE_STACKS: Record<string, readonly PersonalityCognitiveFunction[]> = {
  ENFJ: ['Fe', 'Ni', 'Se', 'Ti', 'Fi', 'Ne', 'Si', 'Te'],
  ENFP: ['Ne', 'Fi', 'Te', 'Si', 'Ni', 'Fe', 'Ti', 'Se'],
  ENTJ: ['Te', 'Ni', 'Se', 'Fi', 'Ti', 'Ne', 'Si', 'Fe'],
  ENTP: ['Ne', 'Ti', 'Fe', 'Si', 'Ni', 'Te', 'Fi', 'Se'],
  ESFJ: ['Fe', 'Si', 'Ne', 'Ti', 'Fi', 'Se', 'Ni', 'Te'],
  ESFP: ['Se', 'Fi', 'Te', 'Ni', 'Si', 'Fe', 'Ti', 'Ne'],
  ESTJ: ['Te', 'Si', 'Ne', 'Fi', 'Ti', 'Se', 'Ni', 'Fe'],
  ESTP: ['Se', 'Ti', 'Fe', 'Ni', 'Si', 'Te', 'Fi', 'Ne'],
  INFJ: ['Ni', 'Fe', 'Ti', 'Se', 'Ne', 'Fi', 'Te', 'Si'],
  INFP: ['Fi', 'Ne', 'Si', 'Te', 'Fe', 'Ni', 'Se', 'Ti'],
  INTJ: ['Ni', 'Te', 'Fi', 'Se', 'Ne', 'Ti', 'Fe', 'Si'],
  INTP: ['Ti', 'Ne', 'Si', 'Fe', 'Te', 'Ni', 'Se', 'Fi'],
  ISFJ: ['Si', 'Fe', 'Ti', 'Ne', 'Se', 'Fi', 'Te', 'Ni'],
  ISFP: ['Fi', 'Se', 'Ni', 'Te', 'Fe', 'Si', 'Ne', 'Ti'],
  ISTJ: ['Si', 'Te', 'Fi', 'Ne', 'Se', 'Ti', 'Fe', 'Ni'],
  ISTP: ['Ti', 'Se', 'Ni', 'Fe', 'Te', 'Si', 'Ne', 'Fi'],
};

/**
 * Positions every completion of `type` agrees on. An `X` leaves its pole open; where completions
 * disagree we stop and name the alternatives instead of claiming a function that was not decided.
 */
const determinedFunctionStack = (
  type: string,
): {
  alternatives?: PersonalityCognitiveFunction[];
  positions: PersonalityFunctionPositionView[];
} => {
  const completions = Object.keys(TYPE_STACKS).filter((name) =>
    PERSONALITY_DIMENSION_KEYS.every(
      (dimension, index) =>
        type[index] === PERSONALITY_UNKNOWN_MBTI_LETTER || name[index] === type[index],
    ),
  );
  const stacks = completions.map((name) => TYPE_STACKS[name]);
  const positions: PersonalityFunctionPositionView[] = [];

  for (let index = 0; index < 8; index += 1) {
    const candidates = [...new Set(stacks.map((stack) => stack[index]).filter(Boolean))].sort(
      (a, b) =>
        PERSONALITY_COGNITIVE_FUNCTIONS.indexOf(a as PersonalityCognitiveFunction) -
        PERSONALITY_COGNITIVE_FUNCTIONS.indexOf(b as PersonalityCognitiveFunction),
    );
    if (candidates.length !== 1) {
      return { alternatives: candidates, positions };
    }
    positions.push({
      function: candidates[0] as PersonalityCognitiveFunction,
      position: index + 1,
    });
  }

  return { positions };
};

interface PersonalityFunctionPositionView {
  function: PersonalityCognitiveFunction;
  position: number;
}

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

export const formatCapturedAt = (value: UserPersonalityInjectionSnapshot['capturedAt']): string => {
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

/** The dimension letter reads as a plain label; `undetermined` is not a pole and says so. */
const DIMENSION_LEAN_LABELS: Record<string, string> = {
  E: 'Extraversion',
  F: 'Feeling',
  I: 'Introversion',
  J: 'Judging',
  N: 'Intuition',
  P: 'Perceiving',
  S: 'Sensing',
  T: 'Thinking',
  [PERSONALITY_UNDETERMINED_LEAN]: 'Undetermined',
};

/**
 * One renderer for all four dimensions. `undetermined` is not a pole, so it renders alone;
 * `weak` marks the lean as weakly evidenced, and `clear` keeps the plain letter and label.
 */
const renderDimensionJudgement = (
  dimension: string,
  judgement: UserPersonalityDimensionJudgement,
): string => {
  if (judgement.clarity === 'undetermined' || judgement.lean === PERSONALITY_UNDETERMINED_LEAN) {
    return `- ${dimension}: Undetermined`;
  }

  const label = DIMENSION_LEAN_LABELS[judgement.lean] ?? 'Undetermined';
  const suffix = judgement.clarity === 'weak' ? ' (weak evidence)' : '';

  return `- ${dimension}: ${judgement.lean} — ${label}${suffix}`;
};

/** Renders the MBTI facts without any function strength: order, name and one explanation line. */
const renderMbtiSection = (rawDocument: UserPersonalityDocument): string => {
  const document = normalizePersonalityDocument(rawDocument);
  const type = document.mbti.type;
  const hasUnknown = type.includes(PERSONALITY_UNKNOWN_MBTI_LETTER);
  const lines = ['## MBTI', `- Type: ${type}`];

  const fallback = dimensionsFromLegacyType(type);
  const judgements = new Map(
    (document.mbti.dimensions ?? fallback).map((item) => [item.dimension, item]),
  );
  const decided: string[] = [];
  const open: string[] = [];

  for (const dimension of PERSONALITY_DIMENSION_KEYS) {
    const judgement = judgements.get(dimension);
    if (!judgement) continue;
    lines.push(renderDimensionJudgement(dimension, judgement));
    if (judgement.lean === PERSONALITY_UNDETERMINED_LEAN) open.push(dimension);
    else decided.push(`${dimension}=${judgement.lean}`);
  }

  // A type with X is not one of the sixteen: describe only what is actually determined.
  if (hasUnknown) {
    lines.push(
      `- Description: ${decided.length > 0 ? decided.join(', ') : 'no dimension determined'}; undetermined: ${open.join(', ') || 'none'}.`,
    );
  } else {
    const description = readTypeDescription(type);
    if (description) lines.push(`- Description: ${description}`);
  }

  const { alternatives, positions } = determinedFunctionStack(type);
  if (positions.length > 0) {
    lines.push('- Function stack:');
    for (const item of positions) {
      lines.push(
        `  ${item.position}. ${item.function} — ${COGNITIVE_FUNCTION_DESCRIPTIONS[item.function].en}`,
      );
    }
    if (alternatives && alternatives.length > 1) {
      lines.push(`  ${positions.length + 1}. Undetermined: ${alternatives.join(' or ')}`);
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
