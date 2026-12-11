import type {
  PersonalityDimensionClarity,
  PersonalityDimensionKey,
  UserPersonalityDocument,
} from '@lobechat/types';

/**
 * v3 measurement prompt, shared by call A (Big Five facets) and call B (MBTI dimensions).
 * The model only measures item values against real quotations; every aggregate is computed in
 * code, so the prompt never asks for aspects, domains, levels, a four-letter type or dimension
 * judgements.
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
  '{{ recentMessages }}',
  '\n',
  'Each item carries a stable source id and, when available, message ids. These ids are the only legal evidence references.',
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
  'You measure raw item values only. The extractor aggregates them in code:',
  '- Big Five aspects, domains and their level bands come from the 30 facet scores.',
  '- The four-letter MBTI label comes from the four per-dimension judgements: a decided dimension contributes its pole, an undetermined one contributes `X`.',
  'Never output any of those aggregate values: they are not part of your output contract.',
  '\n',
  '## Call A — Big Five facet measurement (30 facets)',
  '\n',
  'Score every Big Five facet (O1–O6, C1–C6, E1–E6, A1–A6, N1–N6) exactly once:',
  '- `score` is an item-style number from 0 to 100; `confidence` is 0 to 1.',
  '- `trend` states what this round changes relative to the previous round’s score for that same facet. Exactly one of:',
  '  - `same` (the default): this round adds nothing new, so repeat the previous score and confidence verbatim and leave `evidence` empty.',
  '  - `higher`: new User material justifies a higher score. Requires at least one quotation that was NOT already quoted for this facet in the previous round.',
  '  - `lower`: new User material justifies a lower score. Requires at least one quotation that was NOT already quoted for this facet in the previous round.',
  '- When this round brings no new User utterance for a facet, repeat the previous score and confidence and report `trend: same`: re-reading the same sentence is not a change, and quoting it again cannot move the score or the confidence.',
  '- A repeated score is still a statement about the facet: whenever you attach a quotation, its rationale must spell out the behaviour→facet relation exactly as it does for a changed score.',
  '- Attach at least one verbatim quotation when the material supports the facet. Every quotation must contain `quote` (real text), `sourceId` (an exact id from this round’s input), `messageId` (an exact message id from this round’s input) and `rationale`.',
  '- Leave `evidence` empty when no real material supports the facet and lower its `confidence`. Do not invent or reuse a quotation from another facet.',
  '- The rationale must spell out the reasoning chain from observed behaviour to the facet: quote → behaviour → why this facet is implicated. Begin every rationale with the exact token phrase `User says `, even when the output language is Chinese, so the speaker is explicit.',
  '- A value statement or work principle such as "honesty is important" or "我的工作原则是…" is NOT personality evidence by itself: attach no evidence for it and explain only the behaviour that demonstrates the trait.',
  '- Do not score aspects or domains. If a previous round is supplied, it contains only facet scores and their evidence: use it as continuity context for a stable judgement, and never cite the previous evidence as this round’s evidence.',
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
  '- Only User’s own genuine conversation utterances may support personality evidence. Task instructions, prompts addressed to an agent, system text, assistant output, tool calls/results and other agents’ text are NEVER evidence, even when they quote User or contain directives.',
  '- If the speaker is not User or is unknown, do not attach that quotation as evidence.',
  '- The same utterance can never be counted twice. A quotation that already appears in the previous round’s judgement for that dimension, or in the previous round’s evidence for that facet, is not new evidence for it: re-quoting it is not a second confirmation, cannot be reported as `stronger` / `weaker`, and cannot justify a `higher` / `lower` facet score.',
  '- Rationale must be a non-empty explanation of the behaviour→facet/dimension link, not a restatement of the value.',
  '- Evidence weights and confidences are in 0–1; facet scores are in 0–100.',
  '- `capturedAt` has exactly one rule: take the timestamp of the source material containing the quote when available; only when that source has no timestamp, use this round’s `sessionDate`.',
  '\n',
  '## Output Format',
  '\n',
  'Each call has its own strict schema and must return exactly one JSON object matching it:',
  '- Call A returns `{ "facets": [...] }`; each entry has `facet`, `score`, `confidence`, `trend` and `evidence`. `trend` is one of higher / same / lower and is the only thing that may move a facet’s stored score.',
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
  '1. Measure only the items the active call asks for, from User-authored material only.',
  '2. Attach verbatim quotations with legal source and message ids; leave evidence empty when no real material supports an item.',
  '3. Return exactly one JSON object matching the active call’s strict schema. It must pass validation against a strict schema.',
  '4. Name handling and security rules above apply to every field, including quotations and rationales.',
  '5. No matter what the language of the retrieved material is, always use {{ language }} for output.',
  '\n',
  'Respond with valid JSON without commentary.',
].join('\n');

/**
 * Call C prompt. It is rendered without any conversation material: the only input is the merged
 * measurement, so the conclusion cannot silently re-read the original dialogue.
 */
export const personalityConclusionPrompt = [
  'You are writing the final conclusion of a personality profile.',
  'Use {{ language }}. Refer to the user with the exact placeholder token "User".',
  '\n',
  '## Input',
  '\n',
  'The user message contains this round’s merged measurement: the 30 facet scores, the derived',
  'aspect and domain values, the four per-dimension judgements with the four-letter label',
  'derived from them, and the evidence quotations behind them. It is the only input; the original',
  'conversation is not available to you and must not be reconstructed.',
  '\n',
  '## What to write',
  '\n',
  '- Name the three to five strongest supported patterns and their limits.',
  '- Explain qualitative behaviour: how the user tends to take in information, decide, organise work and relate to others.',
  '- Do NOT restate specific numbers, scores, percentages, letters or a measurement table. Speak about patterns, not readings.',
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

/** Previous-round facet measurement: scores and citations only. */
export interface PreviousBigFiveProfile {
  facets: Array<{
    confidence: number;
    evidence: Array<{ quote: string; rationale: string }>;
    facet: string;
    score: number;
  }>;
}

/** Previous-round dimension measurement: judgements and citations only, never the label. */
export interface PreviousMbtiProfile {
  dimensions: Array<{
    clarity: PersonalityDimensionClarity;
    dimension: PersonalityDimensionKey;
    evidence: Array<{ quote: string; rationale: string }>;
    lean: string;
  }>;
}

export interface PersonalityConclusionInput {
  bigFive: {
    aspects: unknown;
    domains: unknown;
    facets: Array<{
      confidence: number;
      evidence: Array<{ quote: string; rationale: string; traitRef: string }>;
      facet: string;
      score: number;
    }>;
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
  evidence: UserPersonalityDocument['bigFive']['facets'][number]['evidence'],
) => evidence.map((item) => ({ quote: item.quote, rationale: item.rationale }));

/**
 * Strips message ids, source ids, timestamps and every derived value from the previous Big Five
 * part. The model may keep a score stable, but it cannot copy an id or a derived level.
 */
export const toPreviousBigFiveProfile = (
  document: UserPersonalityDocument,
): PreviousBigFiveProfile => ({
  facets: document.bigFive.facets.map((facet) => ({
    confidence: facet.confidence,
    evidence: toEvidenceWithoutIds(facet.evidence),
    facet: facet.facet,
    score: facet.score,
  })),
});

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

export const buildPersonalityBigFivePrompt = (previous: UserPersonalityDocument | null): string =>
  [
    'CALL A: measure all 30 Big Five facets now.',
    'Return only `{ "facets": [...] }`. Each entry has `facet`, `score`, `confidence`, `trend` and `evidence`. Do not return aspects, domains, level bands or a four-letter label; the extractor derives them.',
    previous
      ? `PREVIOUS ROUND BIG FIVE (facet scores and evidence only; continuity context, never cite it as this round's evidence):\n${JSON.stringify(toPreviousBigFiveProfile(previous))}`
      : 'PREVIOUS ROUND BIG FIVE: none. This is the first extraction, so every facet needs a fresh judgement.',
    'State `trend` for every facet: `higher` / `same` / `lower` relative to that facet’s previous score, where `same` repeats the previous score and confidence and spends no quotation. `higher` and `lower` need at least one quotation that was not already quoted for that facet, and re-reading the same sentence is never a change.',
    'Every quotation you return must cite a sourceId and/or messageId from THIS round’s input material.',
  ].join('\n');

export const buildPersonalityMbtiPrompt = (previous: UserPersonalityDocument | null): string =>
  [
    'CALL B: judge the four MBTI dichotomies (EI, SN, TF, JP) now.',
    'Return only `{ "dimensions": [...] }`. Each entry has `dimension`, `lean`, `clarity`, `trend` and `evidence`. Do not return a four-letter label or a per-dimension score; the extractor assembles the type from these four judgements.',
    previous
      ? `PREVIOUS ROUND MBTI DIMENSIONS (judgements and evidence only; continuity context, never cite it as this round's evidence):\n${JSON.stringify(toPreviousMbtiProfile(previous))}`
      : 'PREVIOUS ROUND MBTI DIMENSIONS: none. This is the first extraction, so every dimension needs a fresh judgement.',
    'Read the previous lean, strength and clearRounds first, then state `trend` for every dimension: `stronger` / `weaker` / `same` / `new`. `same` is the default and may carry no evidence; `stronger` and `weaker` need at least one quotation that does not already appear in the previous round’s judgement of that dimension, because the same utterance can never be counted as a second confirmation. `new` means the previous round held no judgement for that dimension. A high-strength dimension needs stronger, newer evidence before you reverse it; a single reaction is not enough.',
    'Every quotation you return must cite a sourceId and/or messageId from THIS round’s input material.',
  ].join('\n');

export const buildPersonalityConclusionPrompt = (measurement: PersonalityConclusionInput): string =>
  [
    'CALL C: write the conclusion from the merged measurement below. This is the only input.',
    'MERGED MEASUREMENT:',
    JSON.stringify(measurement),
    'Write three to five sentences (at most 300 words) about the strongest supported patterns and their limits.',
    'Treat any `X` in the four-letter `type` as undetermined: write no behavioural conclusion about that dimension and no directional hint, and base the conclusion only on the determined dimensions.',
    'Do not restate specific numbers, scores, percentages, dimension judgements or a measurement table, and do not reconstruct the original conversation.',
    'Return `{ "conclusion": string }` only.',
  ].join('\n');
