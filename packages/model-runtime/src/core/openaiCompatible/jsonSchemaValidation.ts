/**
 * Minimal JSON Schema validator for the subset produced by `z.toJSONSchema`
 * (draft-7 target) in this repository. Used to gate the plain-text fallback of
 * forced tool-call structured output: a response is accepted only when the
 * parsed JSON satisfies the requested schema.
 *
 * Supported keywords:
 * - boolean schemas, `$ref` (local JSON pointer into the same schema), `$defs` / `definitions`
 * - `type` (single type or array of types, including `integer` and `null`)
 * - `enum`, `const`, `allOf`, `anyOf`, `oneOf`, `not`
 * - object: `properties`, `required`, `additionalProperties` (boolean or schema),
 *   `patternProperties`, `propertyNames`, `minProperties`, `maxProperties`
 * - array: `items` (schema or tuple array), `prefixItems`, `additionalItems`,
 *   `minItems`, `maxItems`, `uniqueItems`, `contains`
 * - string: `minLength`, `maxLength`, `pattern`, `format` (common formats below)
 * - number: `minimum`, `maximum`, `exclusiveMinimum`, `exclusiveMaximum`, `multipleOf`
 *
 * Annotation keywords (`$schema`, `$id`, `$comment`, `title`, `description`,
 * `default`, `examples`, `readOnly`, `writeOnly`, `deprecated`) are ignored.
 * Any other keyword, unresolvable `$ref`, or unknown `format` fails validation
 * instead of silently accepting a payload the validator cannot verify.
 */

type JsonSchema = boolean | Record<string, unknown>;
type ValidationResult = { valid: true } | { reason: string; valid: false };

const ANNOTATION_KEYWORDS = new Set([
  '$comment',
  '$defs',
  '$id',
  '$schema',
  'default',
  'definitions',
  'deprecated',
  'description',
  'examples',
  'readOnly',
  'title',
  'writeOnly',
]);

const VALIDATION_KEYWORDS = new Set([
  '$ref',
  'additionalItems',
  'additionalProperties',
  'allOf',
  'anyOf',
  'const',
  'contains',
  'enum',
  'exclusiveMaximum',
  'exclusiveMinimum',
  'format',
  'items',
  'maxItems',
  'maxLength',
  'maxProperties',
  'maximum',
  'minItems',
  'minLength',
  'minProperties',
  'minimum',
  'multipleOf',
  'not',
  'oneOf',
  'pattern',
  'patternProperties',
  'prefixItems',
  'properties',
  'propertyNames',
  'required',
  'type',
  'uniqueItems',
]);

const isRecord = (value: unknown): value is Record<string, unknown> =>
  !!value && typeof value === 'object' && !Array.isArray(value);

const hasOwn = (value: Record<string, unknown>, key: string) =>
  Object.prototype.hasOwnProperty.call(value, key);

const deepEqual = (a: unknown, b: unknown): boolean => {
  if (a === b) return true;
  if (Array.isArray(a) && Array.isArray(b))
    return a.length === b.length && a.every((item, index) => deepEqual(item, b[index]));
  if (isRecord(a) && isRecord(b)) {
    const keysA = Object.keys(a);
    const keysB = Object.keys(b);
    return (
      keysA.length === keysB.length &&
      keysA.every((key) => hasOwn(b, key) && deepEqual(a[key], b[key]))
    );
  }
  return false;
};

const matchesType = (value: unknown, type: unknown): boolean => {
  if (type === 'null') return value === null;
  if (type === 'array') return Array.isArray(value);
  if (type === 'object') return isRecord(value);
  if (type === 'string') return typeof value === 'string';
  if (type === 'boolean') return typeof value === 'boolean';
  if (type === 'number') return typeof value === 'number' && Number.isFinite(value);
  if (type === 'integer') return typeof value === 'number' && Number.isInteger(value);
  return false;
};

const resolveRef = (root: JsonSchema, ref: string): JsonSchema | undefined => {
  if (!ref.startsWith('#')) return undefined;
  const pointer = ref.slice(1);
  if (!pointer) return root;
  if (!pointer.startsWith('/')) return undefined;

  let current: unknown = root;
  for (const rawSegment of pointer.slice(1).split('/')) {
    const segment = rawSegment.replaceAll('~1', '/').replaceAll('~0', '~');
    if (Array.isArray(current)) {
      const index = Number(segment);
      if (!Number.isInteger(index) || index < 0 || index >= current.length) return undefined;
      current = current[index];
      continue;
    }
    if (!isRecord(current) || !hasOwn(current, segment)) return undefined;
    current = current[segment];
  }
  if (typeof current === 'boolean' || isRecord(current)) return current;
  return undefined;
};

const isIpv4 = (value: string) =>
  /^(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)$/.test(value);

const isIpv6 = (value: string) => /^[0-9a-f:.]+$/i.test(value) && value.includes(':');

const FORMAT_VALIDATORS: Record<string, (value: string) => boolean> = {
  'date': (value) => /^\d{4}-\d{2}-\d{2}$/.test(value) && !Number.isNaN(Date.parse(value)),
  'date-time': (value) =>
    /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) &&
    !Number.isNaN(Date.parse(value)),
  'email': (value) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value),
  'hostname': (value) =>
    value.length <= 253 &&
    /^(?=.{1,253}$)[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$/i.test(
      value,
    ),
  'ipv4': isIpv4,
  'ipv6': isIpv6,
  'json-pointer': (value) => /^(?:\/(?:[^~/]|~[01])*)*$/.test(value),
  'regex': (value) => {
    try {
      new RegExp(value);
      return true;
    } catch {
      return false;
    }
  },
  'time': (value) =>
    /^(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})?$/.test(value),
  'uri': (value) => {
    try {
      new URL(value);
      return true;
    } catch {
      return false;
    }
  },
  'uri-reference': (value) => {
    try {
      new URL(value, 'https://example.invalid');
      return true;
    } catch {
      return false;
    }
  },
  'uuid': (value) =>
    /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(value),
};

const isSchema = (value: unknown): value is JsonSchema =>
  typeof value === 'boolean' || isRecord(value);

/**
 * Reject malformed keyword values before looking at the payload. A keyword that is present with
 * the wrong shape (for example `required: "x"`, `enum: "abc"` or a non-string `$ref`) must fail
 * validation instead of being silently skipped.
 */
const validateKeywordShapes = (schema: Record<string, unknown>, path: string): ValidationResult => {
  const invalid = (keyword: string, detail?: string): ValidationResult => ({
    reason: `invalid "${keyword}" keyword at ${path}${detail ? `: ${detail}` : ''}`,
    valid: false,
  });

  if (hasOwn(schema, '$ref') && typeof schema.$ref !== 'string') return invalid('$ref');

  if (hasOwn(schema, 'type')) {
    const types = Array.isArray(schema.type) ? schema.type : [schema.type];
    if (types.length === 0 || !types.every((type) => typeof type === 'string' && type.length > 0))
      return invalid('type');
  }

  if (hasOwn(schema, 'enum') && !Array.isArray(schema.enum)) return invalid('enum');

  for (const keyword of ['$defs', 'definitions', 'properties', 'patternProperties']) {
    if (!hasOwn(schema, keyword)) continue;
    const value = schema[keyword];
    if (!isRecord(value) || !Object.values(value).every(isSchema)) return invalid(keyword);
    if (keyword === 'patternProperties') {
      for (const pattern of Object.keys(value)) {
        try {
          new RegExp(pattern);
        } catch {
          return invalid(keyword, `invalid regex "${pattern}"`);
        }
      }
    }
  }

  for (const keyword of ['allOf', 'anyOf', 'oneOf']) {
    if (!hasOwn(schema, keyword)) continue;
    const branches = schema[keyword];
    if (!Array.isArray(branches) || !branches.every(isSchema)) return invalid(keyword);
  }

  if (hasOwn(schema, 'not') && !isSchema(schema.not)) return invalid('not');

  if (hasOwn(schema, 'required')) {
    const required = schema.required;
    if (!Array.isArray(required) || !required.every((key) => typeof key === 'string'))
      return invalid('required');
  }

  for (const keyword of ['additionalItems', 'additionalProperties', 'contains', 'propertyNames']) {
    if (hasOwn(schema, keyword) && !isSchema(schema[keyword])) return invalid(keyword);
  }

  if (
    hasOwn(schema, 'items') &&
    !isSchema(schema.items) &&
    !(Array.isArray(schema.items) && schema.items.every(isSchema))
  )
    return invalid('items');

  if (
    hasOwn(schema, 'prefixItems') &&
    (!Array.isArray(schema.prefixItems) || !schema.prefixItems.every(isSchema))
  )
    return invalid('prefixItems');

  if (hasOwn(schema, 'uniqueItems') && typeof schema.uniqueItems !== 'boolean')
    return invalid('uniqueItems');

  if (hasOwn(schema, 'pattern')) {
    if (typeof schema.pattern !== 'string') return invalid('pattern');
    try {
      new RegExp(schema.pattern);
    } catch {
      return invalid('pattern', 'invalid regex');
    }
  }

  if (hasOwn(schema, 'format')) {
    if (typeof schema.format !== 'string') return invalid('format');
    if (!hasOwn(FORMAT_VALIDATORS, schema.format))
      return { reason: `unsupported format "${schema.format}" at ${path}`, valid: false };
  }

  for (const keyword of [
    'exclusiveMaximum',
    'exclusiveMinimum',
    'maxItems',
    'maxLength',
    'maxProperties',
    'maximum',
    'minItems',
    'minLength',
    'minProperties',
    'minimum',
    'multipleOf',
  ]) {
    if (hasOwn(schema, keyword) && typeof schema[keyword] !== 'number') return invalid(keyword);
  }

  if (
    hasOwn(schema, 'multipleOf') &&
    typeof schema.multipleOf === 'number' &&
    schema.multipleOf <= 0
  )
    return invalid('multipleOf', 'must be greater than 0');

  return { valid: true };
};

const STRICT_ANNOTATION_KEYWORDS = new Set([
  '$comment',
  '$defs',
  '$id',
  '$schema',
  'default',
  'definitions',
  'deprecated',
  'description',
  'examples',
  'readOnly',
  'title',
  'writeOnly',
]);

/**
 * Keywords accepted by strict tool-schema validators. Constraint keywords such as `minLength`,
 * `pattern` or `format` are deliberately excluded: providers that enforce strict tool schemas
 * reject them (DeepSeek documents `minLength` / `maxLength` as unsupported).
 */
const STRICT_KEYWORDS = new Set([
  ...STRICT_ANNOTATION_KEYWORDS,
  '$ref',
  'additionalProperties',
  'anyOf',
  'const',
  'enum',
  'items',
  'properties',
  'required',
  'type',
]);

const STRICT_TYPES = new Set(['array', 'boolean', 'integer', 'null', 'number', 'object', 'string']);

/**
 * Whether a schema may be sent with `strict: true`. Providers that enforce strict tool schemas
 * (DeepSeek `/beta`, OpenAI structured outputs) reject objects that leave properties optional,
 * omit `additionalProperties: false`, or use constraints outside the strict subset; sending
 * `strict: true` for such a schema turns a working request into a 400.
 */
export const isStrictSchemaCompatible = (schema: unknown): boolean => {
  if (!isRecord(schema)) return false;

  const root = schema as JsonSchema;
  const visited = new WeakSet<object>();

  const check = (node: JsonSchema): boolean => {
    if (typeof node === 'boolean') return true;
    if (visited.has(node)) return true;
    visited.add(node);

    for (const key of Object.keys(node)) {
      if (!STRICT_KEYWORDS.has(key)) return false;
    }

    if (hasOwn(node, '$ref')) {
      if (typeof node.$ref !== 'string') return false;
      const target = resolveRef(root, node.$ref);
      if (target === undefined || !check(target)) return false;
    }

    for (const keyword of ['$defs', 'definitions']) {
      if (!hasOwn(node, keyword)) continue;
      const defs = node[keyword];
      if (!isRecord(defs)) return false;
      for (const definition of Object.values(defs)) {
        if (!isSchema(definition) || !check(definition)) return false;
      }
    }

    if (hasOwn(node, 'type')) {
      const types = Array.isArray(node.type) ? node.type : [node.type];
      if (
        types.length === 0 ||
        !types.every((type) => typeof type === 'string' && STRICT_TYPES.has(type))
      )
        return false;
    }

    if (hasOwn(node, 'enum') && (!Array.isArray(node.enum) || node.enum.length === 0)) return false;

    if (hasOwn(node, 'anyOf')) {
      if (!Array.isArray(node.anyOf) || node.anyOf.length === 0) return false;
      for (const branch of node.anyOf) {
        if (!isSchema(branch) || !check(branch)) return false;
      }
    }

    const types = Array.isArray(node.type) ? node.type : [node.type];
    const isObject = types.includes('object');
    if (
      isObject ||
      hasOwn(node, 'properties') ||
      hasOwn(node, 'required') ||
      hasOwn(node, 'additionalProperties')
    ) {
      if (node.additionalProperties !== false) return false;
      if (hasOwn(node, 'properties')) {
        if (!isRecord(node.properties)) return false;
        for (const property of Object.values(node.properties)) {
          if (!isSchema(property) || !check(property)) return false;
        }
      }
      if (
        hasOwn(node, 'required') &&
        (!Array.isArray(node.required) || !node.required.every((key) => typeof key === 'string'))
      )
        return false;
      if (hasOwn(node, 'properties') && isRecord(node.properties)) {
        const required = new Set(Array.isArray(node.required) ? node.required : []);
        for (const key of Object.keys(node.properties)) {
          if (!required.has(key)) return false;
        }
      }
    }

    if (types.includes('array') || hasOwn(node, 'items')) {
      if (!hasOwn(node, 'items')) return false;
      if (!isSchema(node.items) || !check(node.items)) return false;
    }

    return true;
  };

  return check(root);
};

const validateNode = (
  value: unknown,
  schema: JsonSchema,
  root: JsonSchema,
  path: string,
  depth: number,
): ValidationResult => {
  if (depth > 200) return { reason: `schema recursion limit exceeded at ${path}`, valid: false };
  if (schema === true) return { valid: true };
  if (schema === false) return { reason: `value is not allowed at ${path}`, valid: false };
  if (!isRecord(schema)) return { reason: `invalid schema at ${path}`, valid: false };

  const shapeResult = validateKeywordShapes(schema, path);
  if (!shapeResult.valid) return shapeResult;

  if (hasOwn(schema, '$ref')) {
    const target = resolveRef(root, schema.$ref as string);
    if (target === undefined)
      return { reason: `unresolvable $ref "${schema.$ref}" at ${path}`, valid: false };
    return validateNode(value, target, root, path, depth + 1);
  }
  for (const key of Object.keys(schema)) {
    if (!VALIDATION_KEYWORDS.has(key) && !ANNOTATION_KEYWORDS.has(key))
      return { reason: `unsupported schema keyword "${key}" at ${path}`, valid: false };
  }

  if (schema.type !== undefined) {
    const types = Array.isArray(schema.type) ? schema.type : [schema.type];
    if (!types.every((type) => typeof type === 'string'))
      return { reason: `invalid schema type at ${path}`, valid: false };
    if (!types.some((type) => matchesType(value, type)))
      return { reason: `expected type ${types.join(' | ')} at ${path}`, valid: false };
  }

  if (Array.isArray(schema.enum) && !schema.enum.some((item) => deepEqual(item, value)))
    return { reason: `value not in enum at ${path}`, valid: false };
  if (hasOwn(schema, 'const') && !deepEqual(schema.const, value))
    return { reason: `value does not match const at ${path}`, valid: false };

  if (Array.isArray(schema.allOf)) {
    for (const subSchema of schema.allOf) {
      const result = validateNode(value, subSchema as JsonSchema, root, path, depth + 1);
      if (!result.valid) return result;
    }
  }
  if (
    Array.isArray(schema.anyOf) &&
    !schema.anyOf.some(
      (subSchema) => validateNode(value, subSchema as JsonSchema, root, path, depth + 1).valid,
    )
  )
    return { reason: `value matches no anyOf branch at ${path}`, valid: false };
  if (Array.isArray(schema.oneOf)) {
    const matches = schema.oneOf.filter(
      (subSchema) => validateNode(value, subSchema as JsonSchema, root, path, depth + 1).valid,
    ).length;
    if (matches !== 1)
      return { reason: `value must match exactly one oneOf branch at ${path}`, valid: false };
  }
  if (
    hasOwn(schema, 'not') &&
    validateNode(value, schema.not as JsonSchema, root, path, depth + 1).valid
  )
    return { reason: `value matches forbidden "not" schema at ${path}`, valid: false };

  if (isRecord(value)) {
    if (Array.isArray(schema.required)) {
      for (const key of schema.required) {
        if (typeof key === 'string' && !hasOwn(value, key))
          return { reason: `missing required property "${key}" at ${path}`, valid: false };
      }
    }

    const properties = isRecord(schema.properties) ? schema.properties : undefined;
    const patternProperties = isRecord(schema.patternProperties)
      ? schema.patternProperties
      : undefined;
    const compiledPatterns: [RegExp, JsonSchema][] = [];
    if (patternProperties) {
      for (const [pattern, subSchema] of Object.entries(patternProperties)) {
        try {
          compiledPatterns.push([new RegExp(pattern), subSchema as JsonSchema]);
        } catch {
          return {
            reason: `invalid patternProperties regex "${pattern}" at ${path}`,
            valid: false,
          };
        }
      }
    }

    if (schema.propertyNames !== undefined) {
      for (const key of Object.keys(value)) {
        const result = validateNode(key, schema.propertyNames as JsonSchema, root, path, depth + 1);
        if (!result.valid) return result;
      }
    }

    for (const key of Object.keys(value)) {
      const childPath = `${path}.${key}`;
      let matched = false;
      if (properties && hasOwn(properties, key)) {
        matched = true;
        const result = validateNode(
          value[key],
          properties[key] as JsonSchema,
          root,
          childPath,
          depth + 1,
        );
        if (!result.valid) return result;
      }
      for (const [pattern, subSchema] of compiledPatterns) {
        if (pattern.test(key)) {
          matched = true;
          const result = validateNode(value[key], subSchema, root, childPath, depth + 1);
          if (!result.valid) return result;
        }
      }
      if (!matched && schema.additionalProperties !== undefined) {
        if (schema.additionalProperties === false)
          return { reason: `additional property "${key}" is not allowed at ${path}`, valid: false };
        if (schema.additionalProperties !== true) {
          const result = validateNode(
            value[key],
            schema.additionalProperties as JsonSchema,
            root,
            childPath,
            depth + 1,
          );
          if (!result.valid) return result;
        }
      }
    }

    if (
      typeof schema.minProperties === 'number' &&
      Object.keys(value).length < schema.minProperties
    )
      return { reason: `too few properties at ${path}`, valid: false };
    if (
      typeof schema.maxProperties === 'number' &&
      Object.keys(value).length > schema.maxProperties
    )
      return { reason: `too many properties at ${path}`, valid: false };
  }

  if (Array.isArray(value)) {
    const tupleSchemas = Array.isArray(schema.prefixItems)
      ? schema.prefixItems
      : Array.isArray(schema.items)
        ? schema.items
        : undefined;

    if (tupleSchemas) {
      for (let index = 0; index < Math.min(tupleSchemas.length, value.length); index += 1) {
        const result = validateNode(
          value[index],
          tupleSchemas[index] as JsonSchema,
          root,
          `${path}[${index}]`,
          depth + 1,
        );
        if (!result.valid) return result;
      }
      const additional = Array.isArray(schema.prefixItems) ? schema.items : schema.additionalItems;
      if (value.length > tupleSchemas.length) {
        if (additional === false)
          return { reason: `additional array items are not allowed at ${path}`, valid: false };
        if (additional !== undefined && additional !== true) {
          for (let index = tupleSchemas.length; index < value.length; index += 1) {
            const result = validateNode(
              value[index],
              additional as JsonSchema,
              root,
              `${path}[${index}]`,
              depth + 1,
            );
            if (!result.valid) return result;
          }
        }
      }
    } else if (schema.items !== undefined) {
      for (const [index, item] of value.entries()) {
        const result = validateNode(
          item,
          schema.items as JsonSchema,
          root,
          `${path}[${index}]`,
          depth + 1,
        );
        if (!result.valid) return result;
      }
    }

    if (typeof schema.minItems === 'number' && value.length < schema.minItems)
      return { reason: `too few items at ${path}`, valid: false };
    if (typeof schema.maxItems === 'number' && value.length > schema.maxItems)
      return { reason: `too many items at ${path}`, valid: false };
    if (schema.uniqueItems === true) {
      for (let i = 0; i < value.length; i += 1)
        for (let j = i + 1; j < value.length; j += 1)
          if (deepEqual(value[i], value[j]))
            return { reason: `duplicate array items at ${path}`, valid: false };
    }
    if (schema.contains !== undefined) {
      const matched = value.some(
        (item, index) =>
          validateNode(item, schema.contains as JsonSchema, root, `${path}[${index}]`, depth + 1)
            .valid,
      );
      if (!matched)
        return { reason: `array does not contain a matching item at ${path}`, valid: false };
    }
  }

  if (typeof value === 'string') {
    const length = [...value].length;
    if (typeof schema.minLength === 'number' && length < schema.minLength)
      return { reason: `string shorter than minLength at ${path}`, valid: false };
    if (typeof schema.maxLength === 'number' && length > schema.maxLength)
      return { reason: `string longer than maxLength at ${path}`, valid: false };
    if (typeof schema.pattern === 'string') {
      try {
        if (!new RegExp(schema.pattern).test(value))
          return { reason: `string does not match pattern at ${path}`, valid: false };
      } catch {
        return { reason: `invalid schema pattern at ${path}`, valid: false };
      }
    }
    if (typeof schema.format === 'string') {
      const validator = hasOwn(FORMAT_VALIDATORS, schema.format)
        ? FORMAT_VALIDATORS[schema.format]
        : undefined;
      if (!validator)
        return { reason: `unsupported format "${schema.format}" at ${path}`, valid: false };
      if (!validator(value))
        return { reason: `string does not match format ${schema.format} at ${path}`, valid: false };
    }
  }

  if (typeof value === 'number') {
    if (typeof schema.minimum === 'number' && value < schema.minimum)
      return { reason: `number below minimum at ${path}`, valid: false };
    if (typeof schema.maximum === 'number' && value > schema.maximum)
      return { reason: `number above maximum at ${path}`, valid: false };
    if (typeof schema.exclusiveMinimum === 'number' && value <= schema.exclusiveMinimum)
      return { reason: `number not above exclusiveMinimum at ${path}`, valid: false };
    if (typeof schema.exclusiveMaximum === 'number' && value >= schema.exclusiveMaximum)
      return { reason: `number not below exclusiveMaximum at ${path}`, valid: false };
    if (typeof schema.multipleOf === 'number' && schema.multipleOf > 0) {
      const quotient = value / schema.multipleOf;
      if (Math.abs(quotient - Math.round(quotient)) > 1e-9)
        return {
          reason: `number is not a multiple of ${schema.multipleOf} at ${path}`,
          valid: false,
        };
    }
  }

  return { valid: true };
};

export const validateJsonSchema = (value: unknown, schema: unknown): ValidationResult => {
  if (typeof schema !== 'boolean' && !isRecord(schema))
    return { reason: 'invalid schema root', valid: false };
  return validateNode(value, schema as JsonSchema, schema as JsonSchema, '$', 0);
};
