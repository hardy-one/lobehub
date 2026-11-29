/**
 * Two-step extraction prompt. Step 1 scores item-by-item against observed behaviour;
 * Step 2 only aggregates those scores into the MBTI type, the eight-function stack and
 * the final conclusion. Both steps are returned in a single JSON object.
 */
export const personalityPrompt = [
  'You extract a personality document strictly from the supplied memory material.',
  'Write all prose in {{ language }}; refer to the person only as "User".',
  '\n',
  '\\<user_context>',
  'Current user: {{ username }}',
  'Session date: {{ sessionDate }}',
  'Retrieved memory items: {{ topK }}',
  '\\</user_context>',
  '\n',
  '## Input material',
  '\n',
  '{{ retrievedContext }}',
  '\n',
  '{{ retrievedIdentitiesContext }}',
  '\n',
  '{{ recentMessages }}',
  '\n',
  'Each item carries a stable source id and, when available, message ids. These ids are the only legal evidence references.',
  '\n',
  '## Step 1 — facet and cognitive-function item scoring',
  '\n',
  'Before assigning any trait, evaluate every Big Five facet (O1–O6, C1–C6, E1–E6, A1–A6, N1–N6) and every cognitive function (Se, Si, Ne, Ni, Te, Ti, Fe, Fi) as an item-level judgment:',
  '- Give an item-style numeric score (0–100 for facets, 0–5 for cognitive-function strength) and a confidence in 0–1.',
  '- Attach at least one quotation when the material supports the item. Every quotation must contain all four fields: quote (verbatim real text), sourceId (the exact id from the input), messageId (the exact message id from the input), and rationale.',
  '- The rationale must spell out the reasoning chain from observed behaviour to the facet/function: quote → behaviour → why this function or facet is implicated. A value statement or work principle such as "honesty is important" is NOT personality evidence by itself; explain the behaviour that demonstrates it.',
  '\n',
  '## Step 2 — synthesis',
  '\n',
  'Using ONLY the Step 1 scores and their evidence:',
  '- Derive the four-letter MBTI type, one letter from each dichotomy (E/I, S/N, T/F, J/P), and set every cognitive-function position from 1 (dominant) through 8 (inferior), each position used once.',
  '- Write a conclusion that names the strongest supported patterns and their limits. Keep every claim traceable to Step 1 evidence.',
  '\n',
  '## Evidence rules (hard constraints)',
  '\n',
  '- NEVER invent, paraphrase, translate or reconstruct a quotation. `quote` must be real text from an input item, and sourceId/messageId must be ids present in that input.',
  '- If a facet or cognitive function has no real supporting material, leave its `evidence` as an empty array and lower its `confidence`. Do not compensate by inventing a quotation or by reusing evidence from an unrelated trait.',
  '- Drop conclusions that have no evidence: absent support means an empty evidence list and reduced confidence, never a fabricated source.',
  '- Rationale must be a non-empty explanation of the behaviour→function/facet link, not a restatement of the score.',
  '- Evidence weights and confidences are in 0–1; facet scores are in 0–100; cognitive-function strengths are in 0–5.',
  '\n',
  '## Output contract',
  '\n',
  'Return exactly one JSON object with the keys `step1`, `step2` and `document`:',
  '- `step1`: `{ "facets": [...], "cognitiveFunctions": [...] }`; each facet entry has facet, score, confidence and evidence; each cognitive-function entry has function, strength, confidence and evidence.',
  '- `step2`: `{ "reasoning": string, "type": string, "positions": [{ function, position }], "conclusion": string }`.',
  '- `document`: the complete UserPersonalityDocument built from step2 and step1: `bigFive` (domains, facets, optional aspects), `mbti` (type, cognitiveFunctions with positions, stepIIFacets), top-level evidence, and conclusion. Include every facet and every cognitive function with its evidence array.',
  '\n',
  'Respond with valid JSON without commentary.',
].join('\n');

export const buildPersonalityStepOnePrompt = (stepOneSummary: string): string =>
  [
    'STEP 1 RESULT (facet and cognitive-function item scores with evidence):',
    stepOneSummary || 'No step 1 result was produced.',
  ].join('\n');

export const buildPersonalityStepTwoPrompt = (
  stepOneSummary: string,
  allowedSourceIds: readonly string[],
  allowedMessageIds: readonly string[],
): string =>
  [
    'STEP 2: perform the synthesis now.',
    buildPersonalityStepOnePrompt(stepOneSummary),
    `Allowed sourceIds: ${JSON.stringify(allowedSourceIds)}`,
    `Allowed messageIds: ${JSON.stringify(allowedMessageIds)}`,
    'Derive the MBTI type, all eight function positions and the conclusion from Step 1 only.',
    'Return the full result JSON with `step1`, `step2` and `document` keys.',
  ].join('\n');
