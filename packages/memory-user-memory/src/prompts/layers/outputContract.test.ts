import { describe, expect, it } from 'vitest';

import { activityPrompt } from './activity';
import { contextPrompt } from './context';
import { experiencePrompt } from './experience';
import { identityPrompt } from './identity';
import { personalityPrompt } from './personality';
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
   * The personality prompt returns one object with step1/step2/document, not a bare array.
   */
  it('matches the personality two-step object schema', () => {
    expect({
      hasStepOneKey: personalityPrompt.includes('`step1`'),
      hasStepTwoKey: personalityPrompt.includes('`step2`'),
      hasDocumentKey: personalityPrompt.includes('`document`'),
      requestsBareArray: /Return (?:an|a JSON) \*{0,2}array/i.test(personalityPrompt),
      hasNameHandling: personalityPrompt.includes('## Name Handling and Neutrality'),
      hasSecurity: personalityPrompt.includes('## Security Considerations'),
      hasFinalInstructions: personalityPrompt.includes('## Final Instructions'),
      hasStrictSchema: personalityPrompt.includes('must pass validation against a strict schema'),
      hasAvailableCategories: personalityPrompt.includes('{{ availableCategories }}'),
    }).toEqual({
      hasStepOneKey: true,
      hasStepTwoKey: true,
      hasDocumentKey: true,
      requestsBareArray: false,
      hasNameHandling: true,
      hasSecurity: true,
      hasFinalInstructions: true,
      hasStrictSchema: true,
      hasAvailableCategories: true,
    });
  });
});
