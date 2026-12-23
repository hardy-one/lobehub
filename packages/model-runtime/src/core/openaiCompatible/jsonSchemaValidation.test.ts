// @vitest-environment node
import { describe, expect, it } from 'vitest';
import { z } from 'zod';

import { isStrictSchemaCompatible, validateJsonSchema } from './jsonSchemaValidation';

describe('validateJsonSchema', () => {
  const schema = {
    additionalProperties: false,
    properties: {
      count: { minimum: 0, type: 'integer' },
      kind: { enum: ['a', 'b'], type: 'string' },
      nested: {
        additionalProperties: false,
        properties: { ok: { type: 'boolean' } },
        required: ['ok'],
        type: 'object',
      },
      tags: { items: { minLength: 1, type: 'string' }, type: 'array' },
      title: { maxLength: 5, type: 'string' },
    },
    required: ['title', 'kind'],
    type: 'object',
  };

  it('accepts a value that satisfies the schema', () => {
    expect(
      validateJsonSchema(
        { count: 2, kind: 'a', nested: { ok: true }, tags: ['x'], title: 'done' },
        schema,
      ),
    ).toEqual({ valid: true });
  });

  it.each([
    ['missing required property', { kind: 'a' }],
    ['extra property', { kind: 'a', title: 'done', unexpected: true }],
    ['wrong type', { kind: 'a', title: 42 }],
    ['enum mismatch', { kind: 'c', title: 'done' }],
    ['number below minimum', { count: -1, kind: 'a', title: 'done' }],
    ['string too long', { kind: 'a', title: 'too long' }],
    ['nested violation', { kind: 'a', nested: { ok: 'yes' }, title: 'done' }],
  ])('rejects %s', (_label, value) => {
    expect(validateJsonSchema(value, schema)).toMatchObject({ valid: false });
  });

  it('supports the draft-7 output of z.toJSONSchema', () => {
    const zodSchema = z.object({
      email: z.string().email(),
      id: z.string().uuid(),
      kind: z.enum(['x', 'y']),
      maybe: z.string().nullable(),
      score: z.number().min(0).max(1).optional(),
      tags: z.array(z.string()).min(1),
      url: z.string().url(),
    });
    const jsonSchema = z.toJSONSchema(zodSchema, { target: 'draft-7' });
    const valid = {
      email: 'a@example.com',
      id: '123e4567-e89b-42d3-a456-426614174000',
      kind: 'x',
      maybe: null,
      tags: ['one'],
      url: 'https://example.com',
    };

    expect(validateJsonSchema(valid, jsonSchema)).toEqual({ valid: true });
    expect(validateJsonSchema({ ...valid, maybe: 1 }, jsonSchema)).toMatchObject({
      valid: false,
    });
    expect(validateJsonSchema({ ...valid, url: 'not a url' }, jsonSchema)).toMatchObject({
      valid: false,
    });
  });

  it('supports local $ref, oneOf, const, tuples and uniqueItems', () => {
    const refSchema = {
      $defs: { name: { minLength: 1, type: 'string' } },
      properties: {
        name: { $ref: '#/$defs/name' },
        pair: {
          additionalItems: false,
          items: [{ type: 'string' }, { const: 1, type: 'integer' }],
          maxItems: 2,
          type: 'array',
        },
        values: { items: { type: 'string' }, type: 'array', uniqueItems: true },
      },
      type: 'object',
    };

    expect(
      validateJsonSchema({ name: 'ok', pair: ['a', 1], values: ['a', 'b'] }, refSchema),
    ).toEqual({ valid: true });
    expect(validateJsonSchema({ name: '', pair: ['a', 1] }, refSchema)).toMatchObject({
      valid: false,
    });
    expect(validateJsonSchema({ pair: ['a', 2] }, refSchema)).toMatchObject({ valid: false });
    expect(validateJsonSchema({ values: ['a', 'a'] }, refSchema)).toMatchObject({ valid: false });
    expect(
      validateJsonSchema(1, { oneOf: [{ const: 1, type: 'number' }, { type: 'number' }] }),
    ).toMatchObject({ valid: false });
  });

  it('fails validation on unsupported schema keywords instead of accepting blindly', () => {
    expect(validateJsonSchema({ a: 1 }, { dependentRequired: { a: ['b'] } })).toMatchObject({
      valid: false,
    });
    expect(validateJsonSchema({}, { $ref: '#/$defs/missing' })).toMatchObject({ valid: false });
  });
  it.each([
    ['non-string $ref', { $ref: 123 }, {}],
    ['prototype format constructor', { format: 'constructor' }, 'x'],
    ['prototype format toString', { format: 'toString' }, 'x'],
    ['non-string format', { format: 123 }, 'x'],
    ['non-array required', { required: 'x' }, { x: 1 }],
    ['non-string required entry', { required: ['x', 1] }, { x: 1 }],
    ['non-array enum', { enum: 'abc' }, 'a'],
    ['non-record properties', { properties: [] }, {}],
    ['non-string pattern', { pattern: 123 }, 'x'],
    ['non-number minLength', { minLength: '1' }, 'x'],
    ['non-array allOf', { allOf: {} }, 1],
    ['non-schema property', { properties: { x: 'string' } }, { x: 1 }],
  ])('fails closed on malformed keyword values (%s)', (_label, malformedSchema, value) => {
    expect(validateJsonSchema(value, malformedSchema)).toMatchObject({ valid: false });
  });
});

describe('isStrictSchemaCompatible', () => {
  const compatibleSchema = {
    additionalProperties: false,
    properties: {
      nested: {
        additionalProperties: false,
        properties: { ok: { type: 'boolean' } },
        required: ['ok'],
        type: 'object',
      },
      title: { type: 'string' },
    },
    required: ['nested', 'title'],
    type: 'object',
  };

  it('accepts a schema whose objects close and require every property', () => {
    expect(isStrictSchemaCompatible(compatibleSchema)).toBe(true);
    expect(isStrictSchemaCompatible({ ...compatibleSchema, anyOf: [compatibleSchema] })).toBe(true);
  });

  it.each([
    [
      'optional property',
      {
        additionalProperties: false,
        properties: { optional: { type: 'string' } },
        required: [],
        type: 'object',
      },
    ],
    [
      'missing additionalProperties: false',
      {
        properties: { title: { type: 'string' } },
        required: ['title'],
        type: 'object',
      },
    ],
    [
      'unsupported minLength constraint',
      {
        additionalProperties: false,
        properties: { title: { minLength: 1, type: 'string' } },
        required: ['title'],
        type: 'object',
      },
    ],
    [
      'unsupported nested constraint',
      {
        additionalProperties: false,
        properties: {
          tags: { items: { maxLength: 5, type: 'string' }, type: 'array' },
        },
        required: ['tags'],
        type: 'object',
      },
    ],
    [
      'unsupported pattern/format',
      {
        additionalProperties: false,
        properties: { when: { format: 'date-time', type: 'string' } },
        required: ['when'],
        type: 'object',
      },
    ],
  ])('rejects %s', (_label, incompatibleSchema) => {
    expect(isStrictSchemaCompatible(incompatibleSchema)).toBe(false);
  });
});
