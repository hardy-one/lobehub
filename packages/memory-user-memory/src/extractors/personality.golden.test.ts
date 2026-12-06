import type { ModelRuntime, OpenAIChatMessage } from '@lobechat/model-runtime';
import {
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_DOMAINS,
  PERSONALITY_BIG_FIVE_FACETS,
  PERSONALITY_COGNITIVE_FUNCTIONS,
  type UserPersonalityDocument,
  type UserPersonalityEvidence,
} from '@lobechat/types';
import { describe, expect, it, vi } from 'vitest';

import { personalityDocumentFixture } from '../../../types/src/userMemory/__tests__/personality.fixture';
import { buildPersonalityStepTwoPrompt, personalityPrompt } from '../prompts/layers/personality';
import {
  parseUserPersonalityDocumentSafe,
  UserPersonalityDocumentSchema,
} from '../schemas/personality';
import { PersonalityExtractor } from './personality';
import { validatePersonalityOutput } from './personalityValidation';

vi.mock('@lobechat/context-engine', () => ({
  renderPlaceholderTemplate: (template: string) => template,
}));

const sourceIds = ['source_example_001'];
const messageIds = ['msg_example_001'];

const buildOutput = (
  overrides: Partial<{
    confidence: number;
    score: number;
    strength: number;
    weight: number;
    sourceId: string;
    messageId: string;
  }> = {},
) => {
  const document = structuredClone(personalityDocumentFixture);
  document.bigFive.facets = document.bigFive.facets.map((facet) => ({
    ...facet,
    confidence: overrides.confidence ?? facet.confidence,
    score: overrides.score ?? facet.score,
    evidence: facet.evidence.map((evidence) => ({
      ...evidence,
      messageIds: [overrides.messageId ?? messageIds[0]],
      sourceIds: [overrides.sourceId ?? sourceIds[0]],
      weight: overrides.weight ?? evidence.weight,
    })),
  }));
  document.mbti.cognitiveFunctions = document.mbti.cognitiveFunctions.map((assessment) => ({
    ...assessment,
    strength: overrides.strength ?? assessment.strength,
  }));
  return document;
};

/** Step 1's own evidence shape: one sourceId/messageId per quotation, ISO capturedAt. */
const stepOneEvidence = (evidence: UserPersonalityEvidence) => ({
  capturedAt: evidence.capturedAt.toISOString(),
  messageId: evidence.messageIds[0],
  quote: evidence.quote,
  rationale: evidence.rationale,
  sourceId: evidence.sourceIds[0],
  traitRef: evidence.traitRef,
});

const step1 = (document: UserPersonalityDocument) => ({
  aspects: PERSONALITY_BIG_FIVE_ASPECTS.map((aspect, index) => ({
    aspect,
    confidence: 0.65,
    score: 60 + index,
  })),
  facets: document.bigFive.facets.map((facet) => ({
    confidence: facet.confidence,
    evidence: facet.evidence.map(stepOneEvidence),
    facet: facet.facet,
    score: facet.score,
  })),
  cognitiveFunctions: document.mbti.cognitiveFunctions.map((assessment) => ({
    confidence: assessment.confidence,
    evidence: assessment.evidence.map(stepOneEvidence),
    function: assessment.function,
    strength: assessment.strength,
  })),
});

const step2 = (document: UserPersonalityDocument) => ({
  conclusion: document.conclusion,
  document,
  positions: document.mbti.cognitiveFunctions.map((assessment, index) => ({
    function: assessment.function,
    position: index + 1,
  })),
  reasoning: 'Synthesized from step 1 item scores only.',
  type: document.mbti.type,
});

const createRuntime = (document: UserPersonalityDocument) => {
  const calls: OpenAIChatMessage[][] = [];
  const generateObject = vi
    .fn()
    .mockResolvedValueOnce(step1(document))
    .mockResolvedValueOnce(step2(document));
  const runtime = { generateObject } as unknown as ModelRuntime;
  return { calls, runtime };
};

/** Prefixes every rationale with an explicit User attribution, as the extractor prompt requires. */
const withUserAttribution = (document: UserPersonalityDocument): UserPersonalityDocument => {
  const clone = structuredClone(document);
  const attribute = <T extends { rationale: string }>(evidence: T) => ({
    ...evidence,
    rationale: `User says ${evidence.rationale}`,
  });
  clone.bigFive.facets = clone.bigFive.facets.map((facet) => ({
    ...facet,
    evidence: facet.evidence.map(attribute),
  }));
  clone.mbti.cognitiveFunctions = clone.mbti.cognitiveFunctions.map((assessment) => ({
    ...assessment,
    evidence: assessment.evidence.map(attribute),
  }));
  return clone;
};

/** The shape Step 2 produces once evidence is no longer its responsibility. */
const withoutEvidence = (document: UserPersonalityDocument): UserPersonalityDocument => {
  const clone = structuredClone(document);
  clone.bigFive.facets = clone.bigFive.facets.map((facet) => ({ ...facet, evidence: [] }));
  clone.mbti.cognitiveFunctions = clone.mbti.cognitiveFunctions.map((assessment) => ({
    ...assessment,
    evidence: [],
  }));
  return clone;
};

const createTwoStepRuntime = (stepOneOutput: unknown, stepTwoDocument: UserPersonalityDocument) => {
  const generateObject = vi
    .fn()
    .mockResolvedValueOnce(stepOneOutput)
    .mockResolvedValueOnce(step2(stepTwoDocument));
  return { generateObject } as unknown as ModelRuntime;
};

const options = {
  language: 'English',
  messageIds,
  retrievedContexts: [
    '<user_memories><user_memories_activity id="source_example_001">I broke the release into small steps and checked each one.</user_memories_activity></user_memories>',
  ],
  retrievedIdentitiesContext: '<user_memories_identities />',
  recentMessages:
    '<recent_messages id="msg_example_001">I checked each step before moving on.</recent_messages>',
  sourceIds,
};

describe('personality extraction golden case', () => {
  it('two-step prompt requires item scoring, synthesis and anti-fabrication rules', () => {
    expect(personalityPrompt).toContain('## Step 1 — facet and cognitive-function item scoring');
    expect(personalityPrompt).toContain('quote (verbatim real text), sourceId');
    expect(personalityPrompt).toContain('messageId');
    expect(personalityPrompt).toContain('rationale');
    expect(personalityPrompt).toContain(
      'leave its `evidence` as an empty array and lower its `confidence`',
    );
    expect(personalityPrompt).toContain('NEVER invent');
    expect(personalityPrompt).toContain('value statement or work principle');
    expect(personalityPrompt).toContain('behaviour→function/facet');
    expect(personalityPrompt).toContain('1 (dominant) through 8 (inferior)');
    expect(personalityPrompt).toContain('Step 2.1 — dominant');
    expect(personalityPrompt).toContain('highest-strength function is position 1');
    expect(personalityPrompt).toContain('opposite attitude');
    expect(personalityPrompt).toContain('Step 2.5 — hard check');
    expect(personalityPrompt).not.toContain('set every cognitive-function position from 1');
    expect(personalityPrompt).toContain('400 tokens');
    expect(personalityPrompt).toContain('about 500 Chinese characters');
    expect(personalityPrompt).toContain('3–5 points');
    expect(personalityPrompt).toContain('do not restate every facet');
    expect(personalityPrompt).toContain('Only User’s own genuine conversation utterances');
    expect(personalityPrompt).toContain('capturedAt');
    expect(personalityPrompt).toContain('"aspects"');
    expect(buildPersonalityStepTwoPrompt('summary', sourceIds, messageIds)).toContain(
      JSON.stringify(sourceIds),
    );
    expect(buildPersonalityStepTwoPrompt('summary', sourceIds, messageIds)).toContain(
      'Do not output type, positions, cognitive functions or evidence',
    );
  });

  it('extractor calls the model twice and returns a schema-valid document', async () => {
    const document = withUserAttribution(buildOutput());
    const { runtime } = createRuntime(document);
    const extractor = new PersonalityExtractor({
      agent: 'layer-personality',
      model: 'gpt-mock',
      modelRuntime: runtime,
    });

    const result: UserPersonalityDocument = await extractor.structuredCall(options);

    expect(runtime.generateObject).toHaveBeenCalledTimes(2);
    expect(UserPersonalityDocumentSchema.safeParse(result).success).toBe(true);
    expect(result.mbti.type).toBe('INTJ');
    expect(result.bigFive.facets).toHaveLength(30);
    expect(result.mbti.cognitiveFunctions).toHaveLength(8);
    expect(result.bigFive.aspects).toHaveLength(10);
    expect(new Set(result.bigFive.aspects?.map((aspect) => aspect.aspect))).toEqual(
      new Set(PERSONALITY_BIG_FIVE_ASPECTS),
    );
  });

  it('passes non-empty strict schemas to both generateObject calls', async () => {
    const document = withUserAttribution(buildOutput());
    const { runtime } = createRuntime(document);
    const extractor = new PersonalityExtractor({
      agent: 'layer-personality',
      model: 'gpt-mock',
      modelRuntime: runtime,
    });

    await extractor.structuredCall(options);

    const calls = runtime.generateObject.mock.calls;
    expect(calls).toHaveLength(2);
    for (const [payload] of calls) {
      const schema = (payload as { schema?: { name?: string; strict?: boolean; schema?: object } })
        .schema;
      expect(schema?.name).toBeTruthy();
      expect(schema?.strict).toBe(true);
      expect(Object.keys(schema?.schema ?? {}).length).toBeGreaterThan(0);
    }
    const stepTwoDocument = (
      (calls[1][0] as { schema?: { schema?: { properties?: Record<string, unknown> } } }).schema
        ?.schema?.properties?.document as { properties?: Record<string, unknown> } | undefined
    )?.properties;
    expect(stepTwoDocument).toBeDefined();
    expect(Object.keys(stepTwoDocument ?? {})).toContain('bigFive');
    // Step 2 never generates MBTI: the type and the eight positions come from the Step 1 strengths.
    expect(Object.keys(stepTwoDocument ?? {})).not.toContain('mbti');
    expect(calls[0][0]).toMatchObject({
      schema: { name: 'personality_step1', strict: true },
    });
  });

  it('derives type and positions from Step 1 strengths instead of Step 2 output', async () => {
    const document = withUserAttribution(buildOutput());
    const misleadingSynthesis = structuredClone(document);
    misleadingSynthesis.mbti.type = 'ENFP';
    misleadingSynthesis.mbti.cognitiveFunctions = misleadingSynthesis.mbti.cognitiveFunctions.map(
      (assessment, index) => ({ ...assessment, position: 8 - index }),
    );
    const runtime = createTwoStepRuntime(step1(document), misleadingSynthesis);
    const extractor = new PersonalityExtractor({
      agent: 'layer-personality',
      model: 'gpt-mock',
      modelRuntime: runtime,
    });

    const result = await extractor.structuredCall(options);

    expect(result.mbti.type).toBe('INTJ');
    expect(result.mbti.cognitiveFunctions.map((item) => item.function)).toEqual([
      'Ni',
      'Te',
      'Fi',
      'Se',
      'Ne',
      'Ti',
      'Fe',
      'Si',
    ]);
    expect(extractor.lastSynthesis?.reasoning).toContain('Ni');
    expect(extractor.lastSynthesis?.reasoning).toContain('Te');
    expect(extractor.lastSynthesis?.reasoning).toContain('INTJ');
  });

  it('rejects a document whose type, positions and strengths disagree', () => {
    const wrongType = buildOutput();
    wrongType.mbti.type = 'ESTJ';
    expect(UserPersonalityDocumentSchema.safeParse(wrongType).success).toBe(false);

    const swappedPositions = buildOutput();
    swappedPositions.mbti.cognitiveFunctions[0].position = 2;
    swappedPositions.mbti.cognitiveFunctions[1].position = 1;
    expect(UserPersonalityDocumentSchema.safeParse(swappedPositions).success).toBe(false);
  });

  it('derives every Big Five domain level from its score', async () => {
    const document = withUserAttribution(buildOutput());
    const { runtime } = createRuntime(document);
    const extractor = new PersonalityExtractor({
      agent: 'layer-personality',
      model: 'gpt-mock',
      modelRuntime: runtime,
    });

    const result = await extractor.structuredCall(options);

    for (const domain of result.bigFive.domains) {
      expect(domain.level).toBe(domain.score < 40 ? 'low' : domain.score < 60 ? 'medium' : 'high');
    }
  });

  it('derives ESTJ from the real measured profile when Step 2 echoes the old INTJ stack', async () => {
    const realStrengths = {
      Fe: 3.5,
      Fi: 4.1,
      Ne: 3.6,
      Ni: 2.8,
      Se: 2.2,
      Si: 3.8,
      Te: 4.2,
      Ti: 3.8,
    } as const;
    const document = withUserAttribution(buildOutput());
    document.mbti.cognitiveFunctions = document.mbti.cognitiveFunctions.map((assessment) => ({
      ...assessment,
      strength: realStrengths[assessment.function],
    }));
    const stepTwoDocument = structuredClone(document);
    stepTwoDocument.mbti.type = 'INTJ';

    const runtime = createTwoStepRuntime(step1(document), stepTwoDocument);
    const extractor = new PersonalityExtractor({
      agent: 'layer-personality',
      model: 'gpt-mock',
      modelRuntime: runtime,
    });

    const result = await extractor.structuredCall(options);

    expect(result.mbti.type).toBe('ESTJ');
    expect(result.mbti.cognitiveFunctions.map((item) => item.function)).toEqual([
      'Te',
      'Si',
      'Ne',
      'Fi',
      'Ti',
      'Se',
      'Ni',
      'Fe',
    ]);
    for (const assessment of result.mbti.cognitiveFunctions) {
      expect(assessment.strength).toBe(realStrengths[assessment.function]);
    }
    for (const domain of result.bigFive.domains) {
      expect(domain.level).toBe(domain.score < 40 ? 'low' : domain.score < 60 ? 'medium' : 'high');
    }
  });

  it('validates every evidence reference against this round input IDs', () => {
    const valid = parseUserPersonalityDocumentSafe(buildOutput(), { messageIds, sourceIds });
    expect(valid.success).toBe(true);

    const badSource = parseUserPersonalityDocumentSafe(
      buildOutput({ sourceId: 'source_not_in_input' }),
      { messageIds, sourceIds },
    );
    expect(badSource.success).toBe(false);
    expect(badSource.error?.issues[0]?.message).toContain('outside this extraction round');

    const badMessage = parseUserPersonalityDocumentSafe(
      buildOutput({ messageId: 'message_not_in_input' }),
      { messageIds, sourceIds },
    );
    expect(badMessage.success).toBe(false);
  });

  it('rejects empty rationale and empty quote', () => {
    const document = buildOutput();
    document.bigFive.facets[0].evidence[0].rationale = '   ';
    expect(UserPersonalityDocumentSchema.safeParse(document).success).toBe(false);

    const second = buildOutput();
    second.bigFive.facets[0].evidence[0].quote = '';
    expect(UserPersonalityDocumentSchema.safeParse(second).success).toBe(false);
  });

  it('rejects a document with no Big Five aspects', () => {
    const noAspects = buildOutput();
    noAspects.bigFive.aspects = [];
    expect(UserPersonalityDocumentSchema.safeParse(noAspects).success).toBe(false);
    expect(parseUserPersonalityDocumentSafe(noAspects, { messageIds, sourceIds }).success).toBe(
      false,
    );
  });

  it('rejects duplicated or missing Big Five aspects but accepts the complete set', () => {
    const valid = buildOutput();
    const validResult = UserPersonalityDocumentSchema.safeParse(valid);
    expect(validResult.success).toBe(true);
    expect(new Set(valid.bigFive.aspects.map((aspect) => aspect.aspect)).size).toBe(10);

    const duplicateAspect = buildOutput();
    duplicateAspect.bigFive.aspects[9].aspect = duplicateAspect.bigFive.aspects[0].aspect;
    const duplicateAspectResult = UserPersonalityDocumentSchema.safeParse(duplicateAspect);
    expect(duplicateAspectResult.success).toBe(false);
    expect(
      duplicateAspectResult.error?.issues.some((issue) => issue.message.includes('duplicate')),
    ).toBe(true);

    const missingAspect = buildOutput();
    missingAspect.bigFive.aspects[0].aspect = missingAspect.bigFive.aspects[1].aspect;
    const missingAspectResult = UserPersonalityDocumentSchema.safeParse(missingAspect);
    expect(missingAspectResult.success).toBe(false);
    expect(
      missingAspectResult.error?.issues.some((issue) => issue.message.includes('missing')),
    ).toBe(true);
  });

  it('requires complete unique facet, domain and cognitive-function sets', () => {
    const validResult = UserPersonalityDocumentSchema.safeParse(buildOutput());
    expect(validResult.success).toBe(true);

    const duplicateFacet = buildOutput();
    duplicateFacet.bigFive.facets[29].facet = duplicateFacet.bigFive.facets[0].facet;
    const duplicateFacetResult = UserPersonalityDocumentSchema.safeParse(duplicateFacet);
    expect(duplicateFacetResult.success).toBe(false);
    expect(
      duplicateFacetResult.error?.issues.some((issue) => issue.message.includes('duplicate')),
    ).toBe(true);

    const missingFacet = buildOutput();
    missingFacet.bigFive.facets = missingFacet.bigFive.facets.slice(0, 29);
    const missingFacetResult = UserPersonalityDocumentSchema.safeParse(missingFacet);
    expect(missingFacetResult.success).toBe(false);
    expect(missingFacetResult.error?.issues.some((issue) => issue.code === 'too_small')).toBe(true);

    const duplicateDomain = buildOutput();
    duplicateDomain.bigFive.domains[1].domain = duplicateDomain.bigFive.domains[0].domain;
    const duplicateDomainResult = UserPersonalityDocumentSchema.safeParse(duplicateDomain);
    expect(duplicateDomainResult.success).toBe(false);
    expect(
      duplicateDomainResult.error?.issues.some((issue) => issue.message.includes('duplicate')),
    ).toBe(true);

    const missingDomain = buildOutput();
    missingDomain.bigFive.domains = missingDomain.bigFive.domains.slice(0, 4);
    expect(UserPersonalityDocumentSchema.safeParse(missingDomain).success).toBe(false);

    const duplicateFunction = buildOutput();
    duplicateFunction.mbti.cognitiveFunctions[7].function =
      duplicateFunction.mbti.cognitiveFunctions[0].function;
    const duplicateFunctionResult = UserPersonalityDocumentSchema.safeParse(duplicateFunction);
    expect(duplicateFunctionResult.success).toBe(false);
    expect(
      duplicateFunctionResult.error?.issues.some((issue) => issue.message.includes('duplicate')),
    ).toBe(true);

    const missingFunction = buildOutput();
    missingFunction.mbti.cognitiveFunctions = missingFunction.mbti.cognitiveFunctions.slice(0, 7);
    expect(UserPersonalityDocumentSchema.safeParse(missingFunction).success).toBe(false);

    expect(new Set(PERSONALITY_BIG_FIVE_FACETS).size).toBe(30);
    expect(new Set(PERSONALITY_BIG_FIVE_DOMAINS).size).toBe(5);
    expect(new Set(PERSONALITY_COGNITIVE_FUNCTIONS).size).toBe(8);
  });

  it('drops evidence whose rationale does not attribute the quote to User', () => {
    const document = buildOutput();
    const source = document.bigFive.facets[0].evidence[0];
    const misattributed = {
      ...source,
      rationale: 'The task instructions demand verification artifacts.',
    };
    const agentInstruction = {
      ...source,
      rationale:
        'User requests specific verification artifacts for a handoff, as instructed to Codex.',
    };
    document.bigFive.facets[0].evidence = [misattributed];
    document.mbti.cognitiveFunctions[0].evidence = [agentInstruction];

    const validated = parseUserPersonalityDocumentSafe(document, { messageIds, sourceIds });
    expect(validated.success).toBe(true);
    expect(validated.data?.bigFive.facets[0].evidence).toEqual([]);
    expect(validated.data?.mbti.cognitiveFunctions[0].evidence).toEqual([]);
    expect(validated.data?.bigFive.facets[0].confidence).toBeLessThanOrEqual(0.2);
  });

  it('keeps evidence that explicitly attributes the quote to User', () => {
    const document = buildOutput();
    const attributed = {
      ...document.bigFive.facets[0].evidence[0],
      rationale: 'User says they check each step before moving on, showing deliberate sequencing.',
    };
    document.bigFive.facets[0].evidence = [attributed];

    const validated = parseUserPersonalityDocumentSafe(document, { messageIds, sourceIds });
    expect(validated.success).toBe(true);
    expect(validated.data?.bigFive.facets[0].evidence).toEqual([attributed]);
  });

  it('enforces strength, score, confidence and weight boundaries', () => {
    expect(UserPersonalityDocumentSchema.safeParse(buildOutput({ strength: 6 })).success).toBe(
      false,
    );
    expect(UserPersonalityDocumentSchema.safeParse(buildOutput({ score: 101 })).success).toBe(
      false,
    );
    expect(UserPersonalityDocumentSchema.safeParse(buildOutput({ confidence: 1.5 })).success).toBe(
      false,
    );
    expect(UserPersonalityDocumentSchema.safeParse(buildOutput({ weight: -0.1 })).success).toBe(
      false,
    );
  });

  it('inherits Step 1 evidence per trait when Step 2 returns empty evidence', async () => {
    const document = withUserAttribution(buildOutput());
    const stepOneDocument = structuredClone(document);
    const stepTwoDocument = withoutEvidence(document);
    const runtime = createTwoStepRuntime(step1(stepOneDocument), stepTwoDocument);
    const extractor = new PersonalityExtractor({
      agent: 'layer-personality',
      model: 'gpt-mock',
      modelRuntime: runtime,
    });

    const result = await extractor.structuredCall(options);

    const stepOneFacet = (facet: string) =>
      stepOneDocument.bigFive.facets.find((item) => item.facet === facet)?.evidence[0];
    const stepOneFunction = (functionName: string) =>
      stepOneDocument.mbti.cognitiveFunctions.find((item) => item.function === functionName)
        ?.evidence[0];

    for (const facet of result.bigFive.facets) {
      const source = stepOneFacet(facet.facet);
      expect(facet.evidence).toHaveLength(1);
      expect(facet.evidence[0]?.quote).toBe(source?.quote);
      expect(facet.evidence[0]?.traitRef).toBe(`bigFive.facets.${facet.facet}`);
    }
    for (const assessment of result.mbti.cognitiveFunctions) {
      const source = stepOneFunction(assessment.function);
      expect(assessment.evidence).toHaveLength(1);
      expect(assessment.evidence[0]?.quote).toBe(source?.quote);
      expect(assessment.evidence[0]?.traitRef).toBe(
        `mbti.cognitiveFunctions.${assessment.function}`,
      );
    }
    // Every inherited citation stays traceable through the trait it supports.
    const inherited = [
      ...result.bigFive.facets.flatMap((facet) => facet.evidence),
      ...result.mbti.cognitiveFunctions.flatMap((assessment) => assessment.evidence),
    ];
    expect(inherited).toHaveLength(30 + 8);
    expect(new Set(inherited.map((evidence) => evidence.traitRef)).size).toBe(38);
    expect(inherited.every((evidence) => evidence.quote.trim().length > 0)).toBe(true);
    expect(UserPersonalityDocumentSchema.safeParse(result).success).toBe(true);
  });

  it('ignores any Step 2 evidence and keeps the Step 1 inheritance', async () => {
    const document = withUserAttribution(buildOutput());
    const stepTwoDocument = structuredClone(document);
    const stepTwoOnlyQuote = 'Step 2 must not supply evidence.';
    stepTwoDocument.bigFive.facets[0].evidence = [
      { ...document.bigFive.facets[0].evidence[0], quote: stepTwoOnlyQuote },
    ];

    const runtime = createTwoStepRuntime(step1(document), stepTwoDocument);
    const extractor = new PersonalityExtractor({
      agent: 'layer-personality',
      model: 'gpt-mock',
      modelRuntime: runtime,
    });

    const result = await extractor.structuredCall(options);

    const facet = result.bigFive.facets.find(
      (item) => item.facet === document.bigFive.facets[0].facet,
    );
    expect(facet?.evidence[0]?.quote).not.toBe(stepTwoOnlyQuote);
    expect(facet?.evidence[0]?.quote).toBe(document.bigFive.facets[0].evidence[0].quote);
  });

  it('fails the extraction when neither step produced evidence', async () => {
    const document = withUserAttribution(buildOutput());
    const empty = withoutEvidence(document);
    const runtime = createTwoStepRuntime(step1(empty), empty);
    const extractor = new PersonalityExtractor({
      agent: 'layer-personality',
      model: 'gpt-mock',
      modelRuntime: runtime,
    });

    await expect(extractor.structuredCall(options)).rejects.toThrow(/no .*evidence/i);
    expect(runtime.generateObject).toHaveBeenCalledTimes(2);
  });

  it('drops and downgrades unsupported conclusions instead of keeping fabricated evidence', () => {
    const document = buildOutput();
    document.bigFive.facets[0].evidence = [
      {
        ...document.bigFive.facets[0].evidence[0],
        rationale: '   ',
      },
    ];
    document.bigFive.facets[0].confidence = 0.95;
    document.bigFive.facets[0].score = 95;

    const validated = validatePersonalityOutput(
      { step1: step1(document), step2: step2(document) },
      {
        messageIds,
        sourceIds,
      },
    );
    const facet = validated.bigFive.facets[0];
    expect(facet.evidence).toEqual([]);
    expect(facet.confidence).toBeLessThanOrEqual(0.2);
    expect(UserPersonalityDocumentSchema.safeParse(validated).success).toBe(true);
  });
});
