import { describe, expect, it } from 'vitest';

import { activityPrompt } from './activity';
import { contextPrompt } from './context';
import { experiencePrompt } from './experience';
import { identityPrompt } from './identity';
import {
  buildPersonalityConclusionPrompt,
  personalityConclusionPrompt,
  personalityPrompt,
} from './personality';
import { preferencePrompt } from './preference';

/**
 * @example
 * All memory-list prompts instruct the model to return `{ "memories": [...] }`.
 */
describe('memory layer prompt output contracts', () => {
  /**
   * @example
   * An empty extraction is returned as `{ "memories": [] }`, never `[]`.
   */
  it.each([
    ['activity', activityPrompt],
    ['context', contextPrompt],
    ['experience', experiencePrompt],
    ['preference', preferencePrompt],
  ])('%s prompt matches the memory-list schema', (_layer, prompt) => {
    /**
     * @example
     * `{ "memories": [] }` is present while contradictory bare-array instructions are absent.
     */
    expect({
      hasEmptyObjectExample: prompt.includes('{ "memories": [] }'),
      hasMemoryLayerField: prompt.includes('memoryLayer'),
      requestsBareArray: /Return (?:an|a JSON) \*{0,2}array/i.test(prompt),
    }).toEqual({
      hasEmptyObjectExample: true,
      hasMemoryLayerField: false,
      requestsBareArray: false,
    });
  });

  /**
   * @example
   * Identity actions are direct root properties.
   */
  it('matches the identity actions schema', () => {
    /**
     * @example
     * The prompt contains `{ "add": [], "update": [], "remove": [] }` without a wrapper.
     */
    expect({
      hasActionsExample: identityPrompt.includes('{ "add": [], "update": [], "remove": [] }'),
      hasLegacyWrapper: identityPrompt.includes('withIdentities'),
      hasUnexpectedActionsWrapper: identityPrompt.includes('{ "actions":'),
    }).toEqual({
      hasActionsExample: true,
      hasLegacyWrapper: false,
      hasUnexpectedActionsWrapper: false,
    });
  });

  /**
   * @example
   * The measurement prompt asks for one call's raw items, not a wrapped step/document object.
   */
  it('matches the personality three-call contract', () => {
    expect({
      hasBigFiveCall: personalityPrompt.includes('Call A — Big Five facet measurement'),
      hasMbtiCall: personalityPrompt.includes('Call B — cognitive-function measurement'),
      forbidsDerivedOutput: personalityPrompt.includes(
        'Never output any of those aggregate values',
      ),
      requestsBareArray: /Return (?:an|a JSON) \*{0,2}array/i.test(personalityPrompt),
      hasNameHandling: personalityPrompt.includes('## Name Handling and Neutrality'),
      hasSecurity: personalityPrompt.includes('## Security Considerations'),
      hasFinalInstructions: personalityPrompt.includes('## Final Instructions'),
      hasStrictSchema: personalityPrompt.includes('must pass validation against a strict schema'),
      hasAvailableCategories: personalityPrompt.includes('{{ availableCategories }}'),
    }).toEqual({
      hasBigFiveCall: true,
      hasMbtiCall: true,
      forbidsDerivedOutput: true,
      requestsBareArray: false,
      hasNameHandling: true,
      hasSecurity: true,
      hasFinalInstructions: true,
      hasStrictSchema: true,
      hasAvailableCategories: true,
    });
  });

  /**
   * @example
   * Call C reads the merged measurement only, so its prompt carries no conversation placeholder.
   */
  it('keeps the personality conclusion prompt off the raw conversation', () => {
    expect({
      forbidsNumbers: personalityConclusionPrompt.includes('Do NOT restate specific numbers'),
      hasTokenCeiling: personalityConclusionPrompt.includes('200 tokens'),
      leaksRecentMessages: personalityConclusionPrompt.includes('{{ recentMessages }}'),
      leaksRetrievedContext: personalityConclusionPrompt.includes('{{ retrievedContext }}'),
      requestsBareArray: /Return (?:an|a JSON) \*{0,2}array/i.test(personalityConclusionPrompt),
    }).toEqual({
      forbidsNumbers: true,
      hasTokenCeiling: false,
      leaksRecentMessages: false,
      leaksRetrievedContext: false,
      requestsBareArray: false,
    });

    expect(
      buildPersonalityConclusionPrompt({
        bigFive: { aspects: [], domains: [], facets: [] },
        mbti: { cognitiveFunctions: [], type: 'INTJ' },
      }),
    ).toContain('Write three to five sentences (at most 300 words)');
  });
});
