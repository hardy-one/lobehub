// @vitest-environment node
import { describe, expect, it } from 'vitest';

import { lambdaRouter } from '.';
import { personalityRouter } from './personality';

describe('lambdaRouter personality registration', () => {
  it('mounts the personality router at the `personality` path', () => {
    const record = (lambdaRouter as any)._def.record as Record<string, any>;
    const procedures = (lambdaRouter as any)._def.procedures as Record<string, any>;

    expect(record.personality).toBeDefined();
    expect(Object.keys(procedures)).toEqual(
      expect.arrayContaining([
        'personality.getHistoryDetail',
        'personality.getProfile',
        'personality.listHistory',
        'personality.rollback',
      ]),
    );

    expect(Object.keys((personalityRouter as any)._def.procedures).sort()).toEqual([
      'getHistoryDetail',
      'getProfile',
      'listHistory',
      'rollback',
    ]);
  });
});
