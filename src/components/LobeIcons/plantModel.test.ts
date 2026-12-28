import { describe, expect, it } from 'vitest';

import { getPlantModel } from './plantModel';

describe('getPlantModel', () => {
  it.each(['maple', 'sage', 'fern', 'moss'] as const)('recognizes the %s routing model', (name) => {
    expect(getPlantModel(`group/${name}`)).toBe(name);
    expect(getPlantModel(`GROUP/${name.toUpperCase()}`)).toBe(name);
    // Magpie's bare model IDs drop the group/ prefix.
    expect(getPlantModel(name)).toBe(name);
    expect(getPlantModel(name.toUpperCase())).toBe(name);
  });

  it.each([
    undefined,
    '',
    'fnlp/moss-moon-003-sft',
    'provider/sage',
    'provider/moss',
    'moss-1',
    'maple-preview',
    'group/maple-preview',
    'group/sage/other',
    'other/group/fern',
    'group/moss-1',
    'group/toString',
    'group/__proto__',
    '__proto__',
    'toString',
    'gpt-4o',
    'claude-sonnet-4',
  ])('preserves the default icon resolution for %s', (model) => {
    expect(getPlantModel(model)).toBeUndefined();
  });
});
