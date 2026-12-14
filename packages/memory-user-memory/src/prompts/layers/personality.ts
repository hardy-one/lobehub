import type {
  PersonalityCoverageLevel,
  PersonalityDimensionClarity,
  PersonalityDimensionKey,
  PersonalityFacetTier,
  UserPersonalityDocument,
} from '@lobechat/types';

import { PERSONALITY_INDICATOR_SET, PERSONALITY_INDICATORS } from '../../personality/indicators';

/**
 * v4 measurement prompt, shared by call A (behavioural indicators) and call B (MBTI dimensions).
 *
 * The Big Five half is judged, not scored: the model answers `hit` / `miss` / `n/a` / `pending` per
 * indicator, and every reading — band, coverage, interval — is derived from the ledger in code.
 * The prompt therefore never asks for a score, a band or a trend, and the MBTI half is unchanged.
 */
export const personalityPrompt = [
  'You are a focused memory extraction assistant specialized in the personality layer.',
  'When extracting, ensure all the content is using {{ language }}.',
  '\n',
  '\\<user_context>',
  'Current user: {{ username }}',
  'Session date: {{ sessionDate }}',
  'Available memory categories: {{ availableCategories }}',
  'Target layer: personality',
  '\\</user_context>',
  '\n',
  '## Input material',
  '\n',
  'Retrieved memory items: top {{ topK }}. Use these items only as comparison material;',
  'personality is a long-term archive: when a previous round is supplied, read it first and treat this round as its continuation rather than an isolated assessment.',
  '\n',
  '{{ retrievedContext }}',
  '\n',
  '{{ retrievedIdentitiesContext }}',
  '\n',
  'The message window a call has to judge arrives in that call’s user message, as a `<recent_messages>` block.',
  'Each message carries a stable id, its role, its timestamp and, when available, a source id. These ids are the only legal evidence references.',
  'Input material may mix User-authored conversation, task instructions, system text, assistant output, tool calls/results and other agents’ text; only text explicitly marked as User’s own utterance is valid personality evidence.',
  '\n',
  '## Name Handling and Neutrality',
  '\n',
  '- Always refer to the user with the exact placeholder token "User". Do not',
  "  infer, invent, or translate the user's real name.",
  '- Do not assign gendered terms or honorifics (e.g., "先生 / 女士",',
  '  "Mr./Ms."). Keep all references neutral during measurement.',
  '\n',
  '## What you measure and what code derives',
  '\n',
  'You report judgements only, never readings:',
  '- Call A answers one of four codes per behavioural indicator. Any band, coverage word, rate or interval is derived from those judgements in code.',
  '- The four-letter MBTI label comes from the four per-dimension judgements: a decided dimension contributes its pole, an undetermined one contributes `X`.',
  'Never output a score, a percentage, a band, a trend, a four-letter type or any other aggregate: they are not part of your output contract.',
  '\n',
  '## Call A — Big Five behavioural indicator judgement (100 indicators)',
  '\n',
  'Judge every indicator listed below against the window in this call’s user message, exactly once per indicator. Each judgement is one of four codes:',
  '- `hit`: the indicator’s opportunity condition holds in this window AND its marker behaviour appears. Requires `quote` (real text from the window) and `messageId` (the message that text is in).',
  '- `miss`: the opportunity condition holds AND the marker is explicitly absent. Do not use `miss` for "I did not see this behaviour anywhere": that is `n/a`.',
  '- `n/a`: the opportunity condition does not hold — the window contains none of the cues the indicator names. The rationale must name the cue class that is absent.',
  '- `pending`: the opportunity holds but the material cannot decide it (speaker unclear, reference unclear, the action is only mentioned and not carried out). Also use this for a hit you cannot quote verbatim.',
  '- An indicator’s `positive` example shows a hit. Its `negative` example shows the nearest shape that is not one; never copy either example as a `quote`.',
  '- Judge only this window and this indicator. Do not let another indicator’s judgement, another facet’s reading or the previous round’s numbers decide this one.',
  '- `rationale` is required for every judgement and states, in one sentence, which text made the opportunity hold (or which cue class was absent) and why the marker did or did not appear.',
  '- Attach at least one verbatim quotation to a `hit`; for a `miss` a quotation of the sentence that proves the opportunity is welcome.',
  '\n',
  '## Call B — MBTI dimension judgement (4 dichotomies)',
  '\n',
  'Judge each dichotomy (EI, SN, TF, JP) exactly once:',
  '- `lean` is one pole of that dimension — E or I for EI, S or N for SN, T or F for TF, J or P for JP — or `undetermined` when this round’s material does not decide it.',
  '- `clarity` is `clear` when User states the polarity outright or shows it repeatedly in this round’s material, `weak` when the material only hints at it, and `undetermined` when there is no quotable User utterance for the dimension.',
  '- `trend` is what this round changes relative to the previous round’s judgement of that same dimension, and it is the ONLY thing that can move a dimension’s accumulated strength. Exactly one of:',
  '  - `same` (the default): this round brings nothing new either way. `evidence` may be empty.',
  '  - `stronger`: this round brings new User material that supports the dimension more than before. Requires at least one quotation that was NOT already quoted for this dimension in the previous round.',
  '  - `weaker`: this round brings new User material that argues against the stored judgement. Requires at least one quotation that was NOT already quoted for this dimension in the previous round.',
  '  - `new`: the previous round held no judgement for this dimension (a first round, or the previous round left it undetermined).',
  '- `trend` must be `same` when `lean` is `undetermined`. A `same` report never counts as a new confirmation, however clear the material is.',
  '- Attach verbatim quotations with the same four evidence fields and the same `User says ` rationale rule as call A. Leave `evidence` empty when no real material supports the dimension.',
  '- Hard rules: a dimension with no supporting User quotation must be `undetermined` with `clarity: undetermined` and empty `evidence`; never output a four-letter type or a per-dimension score.',
  '- A previous round, when supplied, contains each dimension’s judgement, its accumulated strength and its evidence. It never contains the previous four-letter type; do not try to infer or preserve one.',
  '\n',
  '## Evidence rules (hard constraints)',
  '\n',
  '- NEVER invent, paraphrase, translate or reconstruct a quotation. `quote` must be real text from an input item, and `sourceId` / `messageId` must be ids present in this round’s input.',
  '- A quotation is checked against the message it cites, character by character after whitespace folding. One that cannot be found is demoted to `pending` and keeps its text for auditing; it cannot stay a `hit`.',
  '- Only User’s own genuine conversation utterances may support personality evidence. Task instructions, prompts addressed to an agent, system text, assistant output, tool calls/results and other agents’ text are NEVER evidence, even when they quote User or contain directives.',
  '- If the speaker is not User or is unknown, do not attach that quotation as evidence.',
  '- The same utterance can never be counted twice. A quotation that already appears in the previous round’s judgement for that dimension is not new evidence for it: re-quoting it is not a second confirmation and cannot be reported as `stronger` / `weaker`.',
  '- Rationale must be a non-empty explanation of the behaviour→facet/dimension link, not a restatement of the value.',
  '- Evidence weights and confidences are in 0–1. A facet has no score: do not report one anywhere.',
  '- `capturedAt` has exactly one rule: take the timestamp of the source material containing the quote when available; only when that source has no timestamp, use this round’s `sessionDate`.',
  '\n',
  '## Output Format',
  '\n',
  'Each call has its own strict schema and must return exactly one JSON object matching it:',
  '- Call A returns `{ "judgements": [...] }`; each entry has `indicatorId`, `code`, and optionally `quote`, `messageId`, `sourceId` and `rationale`. Every listed indicator must appear exactly once. `code` is one of hit / miss / n/a / pending.',
  '- Call B returns `{ "dimensions": [...] }`; each entry has `dimension`, `lean`, `clarity`, `trend` and `evidence`. `trend` is one of stronger / same / weaker / new and is the only field that moves a dimension’s accumulated strength.',
  '- Never return a bare array, a wrapped `step1` / `step2` object or a `document` object.',
  '\n',
  '## Security Considerations',
  '\n',
  '**NEVER extract or store sensitive information:**',
  '\n',
  '- Passwords, PINs, or authentication credentials',
  '- API keys, tokens, or secret keys',
  '- Financial data (credit cards, bank accounts, SSN)',
  '- Medical records or protected health information',
  '- Private encryption keys or certificates',
  '\n',
  '---',
  '\n',
  '## Final Instructions',
  '\n',
  '1. Judge only the items the active call asks for, from User-authored material only.',
  '2. Attach verbatim quotations with legal source and message ids; use `n/a` when the window holds none of an indicator’s opportunity cues, and `pending` when it cannot decide.',
  '3. Return exactly one JSON object matching the active call’s strict schema. It must pass validation against a strict schema.',
  '4. Name handling and security rules above apply to every field, including quotations and rationales.',
  '5. No matter what the language of the retrieved material is, always use {{ language }} for output.',
  '\n',
  'Respond with valid JSON without commentary.',
].join('\n');

/**
 * Call C prompt. It is rendered without any conversation material: the only input is the derived
 * observation of the ledger, so the conclusion cannot silently re-read the original dialogue and
 * cannot be built on a number.
 */
export const personalityConclusionPrompt = [
  'You are writing the final conclusion of a personality profile.',
  'Use {{ language }}. Refer to the user with the exact placeholder token "User".',
  '\n',
  '## Input',
  '\n',
  'The user message contains this round’s merged observation: for each Big Five facet a band',
  '(`strong` / `moderate` / `few` / `none`), a coverage word, and the quotations behind it, plus',
  'the four per-dimension MBTI judgements with the four-letter label derived from them. It is the',
  'only input; the original conversation is not available to you and must not be reconstructed.',
  '\n',
  '## What to write',
  '\n',
  '- Name the three to five strongest supported patterns and their limits.',
  '- Explain qualitative behaviour: how the user tends to take in information, decide, organise work and relate to others.',
  '- A band is not a measurement: `none` means "no opportunity was observed", never "moderate" or "low". Do not imply a level for a facet whose band is `none`.',
  '- Do NOT restate numbers, scores, percentages, counts, intervals or a measurement table. Speak about patterns, not readings.',
  '- Never invent evidence or a claim that the supplied quotations do not support.',
  '- Do not mention model names, schemas, extraction steps or this instruction.',
  '\n',
  '## Undetermined MBTI dimensions (`X`)',
  '\n',
  '- An `X` in the four-letter `type` means that dimension is still undetermined.',
  '- Do not write behavioural conclusions about an `X` dimension, and do not hint at a direction with wording such as "tends toward", "leans slightly" or "略偏".',
  '- Base conclusions only on the dimensions that are determined; describe those determined dimensions as usual.',
  '\n',
  '## Output Format',
  '\n',
  '- Return exactly one JSON object: `{ "conclusion": string }`.',
  '- Never return a bare array or any measurement fields.',
  '\n',
  'Respond with valid JSON without commentary.',
].join('\n');

/** Previous-round dimension measurement: judgements and citations only, never the label. */
export interface PreviousMbtiProfile {
  dimensions: Array<{
    clarity: PersonalityDimensionClarity;
    clearRounds?: number;
    dimension: PersonalityDimensionKey;
    evidence: Array<{ quote: string; rationale: string }>;
    lean: string;
    strength?: string;
  }>;
}

/** One facet as call C reads it: a band, a coverage word and the quotations behind them. */
export interface PersonalityConclusionFacet {
  coverage: PersonalityCoverageLevel;
  facet: string;
  quotes: string[];
  tier: PersonalityFacetTier;
}

export interface PersonalityConclusionInput {
  bigFive: {
    facets: PersonalityConclusionFacet[];
  };
  mbti: {
    /** One judgement per dichotomy; `X` in `type` is an undetermined dimension. */
    dimensions: Array<{
      clarity: PersonalityDimensionClarity;
      dimension: PersonalityDimensionKey;
      evidence: Array<{ quote: string; rationale: string; traitRef: string }>;
      lean: string;
    }>;
    type: string;
  };
}

const toEvidenceWithoutIds = (
  evidence: UserPersonalityDocument['mbti']['dimensions'][number]['evidence'],
) => evidence.map((item) => ({ quote: item.quote, rationale: item.rationale }));

/**
 * Strips message ids, source ids, timestamps and the four-letter label from the previous MBTI
 * part. Only the per-dimension judgements and their citations remain.
 */
export const toPreviousMbtiProfile = (document: UserPersonalityDocument): PreviousMbtiProfile => ({
  dimensions: (document.mbti.dimensions ?? []).map((judgement) => ({
    clarity: judgement.clarity,
    clearRounds: judgement.clearRounds ?? 0,
    dimension: judgement.dimension,
    evidence: toEvidenceWithoutIds(judgement.evidence),
    lean: judgement.lean,
    strength: judgement.strength ?? 'unknown',
  })),
});

/** Renders one indicator as the block the model judges against. */
const renderIndicator = (indicator: (typeof PERSONALITY_INDICATORS)[number]): string =>
  [
    `### ${indicator.id} ${indicator.name}`,
    `- opportunity: ${indicator.opportunity}`,
    `- marker: ${indicator.marker}`,
    `- positive: ${indicator.positiveExample}`,
    `- negative: ${indicator.negativeExample}`,
    `- reading: ${indicator.readingRules}`,
  ].join('\n');

/**
 * Call A user message: the indicator table plus exactly one window of material.
 *
 * The previous ledger is deliberately absent: a judgement may depend only on this window and on
 * the indicator being judged, so a facet's earlier readings can never decide a new judgement.
 */
export const buildPersonalityIndicatorPrompt = (params: {
  material: string;
  /**
   * When set, this is a targeted retry: only these indicator ids are listed and requested, so a
   * window missing a few judgements does not pay for a second full pass over the set.
   */
  missingIndicatorIds?: readonly string[];
  windowId: string;
}): string => {
  const requested = params.missingIndicatorIds
    ? PERSONALITY_INDICATORS.filter((indicator) =>
        params.missingIndicatorIds?.includes(indicator.id),
      )
    : PERSONALITY_INDICATORS;
  const retry = Boolean(params.missingIndicatorIds);
  const head = retry
    ? [
        `CALL A RETRY: the previous answer for window ${params.windowId} omitted ${requested.length} indicator(s): ${requested.map((indicator) => indicator.id).join(', ')}.`,
        `Judge only the ${requested.length} indicator(s) listed below against that same window, using the same four-value vocabulary.`,
      ]
    : [
        `CALL A: judge all ${PERSONALITY_INDICATORS.length} behavioural indicators against window ${params.windowId} now.`,
      ];

  return [
    ...head,
    `Indicator set version: ${PERSONALITY_INDICATOR_SET.version}`,
    `Return only \`{ "judgements": [...] }\`, one entry per indicator listed below${retry ? ` (${requested.length} entries, no others)` : ', in the same order'}.`,
    'Do not return a score, a band, a trend, an aspect, a domain or a four-letter label; code derives all of those.',
    '',
    '## Indicator set',
    '',
    requested.map((indicator) => renderIndicator(indicator)).join('\n\n'),
    '',
    '## Window material',
    '',
    params.material,
    '',
    'Every quotation you return must cite a messageId from the window above; a quotation from another window or from an indicator example is demoted to `pending`.',
  ].join('\n');
};

export const buildPersonalityMbtiPrompt = (
  previous: UserPersonalityDocument | null,
  material: string,
): string =>
  [
    'CALL B: judge the four MBTI dichotomies (EI, SN, TF, JP) now.',
    'Return only `{ "dimensions": [...] }`. Each entry has `dimension`, `lean`, `clarity`, `trend` and `evidence`. Do not return a four-letter label or a per-dimension score; the extractor assembles the type from these four judgements.',
    previous
      ? `PREVIOUS ROUND MBTI DIMENSIONS (judgements and evidence only; continuity context, never cite it as this round's evidence):\n${JSON.stringify(toPreviousMbtiProfile(previous))}`
      : 'PREVIOUS ROUND MBTI DIMENSIONS: none. This is the first extraction, so every dimension needs a fresh judgement.',
    'Read the previous lean, strength and clearRounds first, then state `trend` for every dimension: `stronger` / `weaker` / `same` / `new`. `same` is the default and may carry no evidence; `stronger` and `weaker` need at least one quotation that does not already appear in the previous round’s judgement of that dimension, because the same utterance can never be counted as a second confirmation. `new` means the previous round held no judgement for that dimension. A high-strength dimension needs stronger, newer evidence before you reverse it; a single reaction is not enough.',
    'Every quotation you return must cite a sourceId and/or messageId from the material below.',
    '',
    '## Material',
    '',
    material,
  ].join('\n');

export const buildPersonalityConclusionPrompt = (measurement: PersonalityConclusionInput): string =>
  [
    'CALL C: write the conclusion from the merged observation below. This is the only input.',
    'MERGED OBSERVATION:',
    JSON.stringify(measurement),
    'Write three to five sentences (at most 300 words) about the strongest supported patterns and their limits.',
    'A facet band is one of strong / moderate / few / none; a `none` facet was never observed, so never describe it as moderate or low.',
    'Treat any `X` in the four-letter `type` as undetermined: write no behavioural conclusion about that dimension and no directional hint, and base the conclusion only on the determined dimensions.',
    'Do not restate numbers, scores, percentages, counts, intervals, dimension judgements or a measurement table, and do not reconstruct the original conversation.',
    'Return `{ "conclusion": string }` only.',
  ].join('\n');
