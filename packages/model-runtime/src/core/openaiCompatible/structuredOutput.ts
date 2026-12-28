import debug from 'debug';

const log = debug('lobe-model-runtime:structured-output');

/** An upstream structured-output response cannot satisfy the required tool-call contract. */
export class StructuredOutputError extends Error {
  /**
   * Protocol-level diagnostics (provider, model, finish reason, response
   * shape) plus, in this self-hosted build, a bounded excerpt of the malformed
   * JSON arguments so failures can be debugged from logs.
   *
   * Privacy note: upstream open source must restore the metadata-only
   * treatment; carrying model-generated text is allowed here only because the
   * instance is self-hosted and the owner explicitly opted in.
   */
  context?: Record<string, unknown>;

  /** Machine-readable failure reason, kept separate from the message for classifiers. */
  reason: string;

  constructor(reason: string, context?: Record<string, unknown>) {
    super(`Invalid structured output: ${reason}`);
    this.name = 'StructuredOutputError';
    this.reason = reason;
    this.context = context;
  }
}

/**
 * Protocol-level facts that explain why a tool-call response was rejected.
 *
 * This self-hosted build additionally carries the parser message and a bounded
 * excerpt around the JSON syntax error. Restore the metadata-only behavior
 * before contributing this back upstream.
 */
export interface StructuredToolArgumentsContext {
  /** Chat Completions `finish_reason`, Responses `status`, or Ollama `done_reason`. */
  finishReason?: null | string;
  /** Responses API `incomplete_details.reason`; `max_output_tokens` means truncated. */
  incompleteReason?: null | string;
  /** Whether the provider reported that generation stopped at a token limit. */
  truncated?: boolean;
}

const withArgumentsLength = (value: unknown, context: StructuredToolArgumentsContext) => ({
  ...context,
  ...(typeof value === 'string' ? { argumentsLength: value.length } : {}),
});

/**
 * V8 reports malformed JSON as `... at position N`, sometimes followed by
 * `(line L column C)`. Engines that only expose a line/column (for example
 * Gecko) are converted back to an offset against the same source text. A
 * message without a recognizable position yields `undefined` instead of
 * throwing: the diagnostic must never mask the structured-output failure.
 */
const extractJsonErrorPosition = (error: unknown, source: string): number | undefined => {
  if (!(error instanceof Error) || typeof error.message !== 'string') return undefined;

  const positionMatch = /at position (\d+)/.exec(error.message);
  if (positionMatch) {
    const position = Number(positionMatch[1]);
    return Number.isSafeInteger(position) ? position : undefined;
  }

  const lineColumnMatch = /at line (\d+) column (\d+)/.exec(error.message);
  if (!lineColumnMatch) return undefined;

  const line = Number(lineColumnMatch[1]);
  const column = Number(lineColumnMatch[2]);
  if (!Number.isSafeInteger(line) || !Number.isSafeInteger(column) || line < 1 || column < 1) {
    return undefined;
  }

  let lineStart = 0;
  for (let currentLine = 1; currentLine < line; currentLine += 1) {
    const lineBreak = source.indexOf('\n', lineStart);
    if (lineBreak === -1) return undefined;
    lineStart = lineBreak + 1;
  }
  return lineStart + column - 1;
};

/** The code unit at `position`, or `undefined` when the position is out of range. */
const charCodeAtPosition = (source: string, position: number | undefined) => {
  if (position === undefined || position < 0 || position >= source.length) return undefined;
  return source.charCodeAt(position);
};

/** Opt-in switch for attaching model text to a structured-output diagnostic. */
const jsonSnippetsEnabled = (): boolean =>
  typeof process !== 'undefined' && process.env?.DEBUG_STRUCTURED_OUTPUT === '1';

const JSON_ERROR_SNIPPET_CONTEXT_RADIUS = 300;
const JSON_ERROR_SNIPPET_FALLBACK_LENGTH = 600;
const JSON_ERROR_SNIPPET_MAX_LENGTH = 700;
const JSON_ERROR_SNIPPET_MARKER = '<<<HERE>>>';

/** Guarantee the diagnostic never grows the log line beyond the agreed budget. */
const clampJsonErrorSnippet = (snippet: string) =>
  snippet.length <= JSON_ERROR_SNIPPET_MAX_LENGTH
    ? snippet
    : `${snippet.slice(0, JSON_ERROR_SNIPPET_MAX_LENGTH - 1)}…`;

/**
 * Excerpt around the parser-reported offset with `<<<HERE>>>` inserted exactly
 * at the failure point. When the engine reports no usable position the excerpt
 * degrades to the head of the arguments instead of disappearing.
 */
const buildJsonErrorSnippet = (source: string, position: number | undefined): string => {
  if (position === undefined || position < 0 || position > source.length) {
    if (!source) return JSON_ERROR_SNIPPET_MARKER;
    const head = source.slice(0, JSON_ERROR_SNIPPET_FALLBACK_LENGTH);
    return head.length < source.length ? `${head}…` : head;
  }

  const start = Math.max(0, position - JSON_ERROR_SNIPPET_CONTEXT_RADIUS);
  const end = Math.min(source.length, position + JSON_ERROR_SNIPPET_CONTEXT_RADIUS);
  const snippet = [
    source.slice(start, position),
    JSON_ERROR_SNIPPET_MARKER,
    source.slice(position, end),
  ].join('');
  return clampJsonErrorSnippet(snippet);
};

const JSON_ERROR_MESSAGE_MAX_LENGTH = 300;

/**
 * Keep the parser's error category while dropping the excerpt of the input that
 * V8 echoes back (`Unexpected token 'x', "...secret..." is not valid JSON`).
 * Unexpected shapes are length-capped so a diagnostic can still never dump a
 * whole response into the logs.
 */
const sanitizeJsonErrorMessage = (message: string): string => {
  const marker = 'is not valid JSON';
  let cleaned = message;

  if (cleaned.includes(marker)) {
    const markerIndex = cleaned.lastIndexOf(marker);
    const head = cleaned.slice(0, markerIndex);
    // V8 separates the category from the excerpt with `, ` (optionally followed
    // by `...`). The excerpt can itself contain quotes, so slice to the last one.
    const separator = /,\s*(?:\.\.\.)?"/.exec(head);
    const firstQuote =
      separator === null ? head.indexOf('"') : separator.index + separator[0].length - 1;
    const lastQuote = head.lastIndexOf('"');

    if (firstQuote !== -1 && lastQuote > firstQuote) {
      const prefix = head.slice(0, firstQuote).replace(/[\s,.]*$/, '');
      cleaned = `${prefix} ${cleaned.slice(markerIndex)}`;
    }
  }

  cleaned = cleaned.replaceAll(/\s+/g, ' ').trim();
  if (!cleaned) return 'invalid JSON';
  return cleaned.length <= JSON_ERROR_MESSAGE_MAX_LENGTH
    ? cleaned
    : `${cleaned.slice(0, JSON_ERROR_MESSAGE_MAX_LENGTH - 1)}…`;
};

/** JSON syntax error location plus a bounded, log-safe excerpt for debugging. */
const withJsonErrorDiagnostics = (
  source: string,
  error: unknown,
  context: StructuredToolArgumentsContext,
) => {
  const scanned = scanJsonValue(source);
  // The parser's own offset is exact when the engine reports one; the scan is the same text read by
  // us, so it covers the engines whose error carries no position at all.
  const jsonErrorPosition =
    extractJsonErrorPosition(error, source) ?? scanned.problem ?? scanned.end;
  const charCode = charCodeAtPosition(source, jsonErrorPosition);
  const jsonErrorMessage =
    error instanceof Error && typeof error.message === 'string'
      ? sanitizeJsonErrorMessage(error.message)
      : undefined;
  return {
    ...withArgumentsLength(source, context),
    ...(jsonErrorPosition === undefined ? {} : { jsonErrorPosition }),
    ...(charCode === undefined ? {} : { charCodeAtPosition: charCode }),
    ...(jsonErrorMessage === undefined ? {} : { jsonErrorMessage }),
    // The excerpt is model-generated text. It is attached only when the operator asks for it, so a
    // default deployment logs offsets and codes but never the conversation the model was reading.
    ...(jsonSnippetsEnabled()
      ? { jsonErrorSnippet: buildJsonErrorSnippet(source, jsonErrorPosition) }
      : {}),
  };
};

const isJsonObject = (value: unknown): value is Record<string, unknown> =>
  !!value && typeof value === 'object' && !Array.isArray(value);

type JsonSchemaCheck = { valid: true } | { reason: string; valid: false };

const resolveJsonSchemaRef = (root: unknown, ref: string): unknown => {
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
    if (!isJsonObject(current) || !Object.prototype.hasOwnProperty.call(current, segment)) {
      return undefined;
    }
    current = current[segment];
  }
  return current;
};

const jsonValuesEqual = (left: unknown, right: unknown): boolean => {
  if (left === right) return true;
  if (Array.isArray(left) && Array.isArray(right)) {
    return (
      left.length === right.length &&
      left.every((item, index) => jsonValuesEqual(item, right[index]))
    );
  }
  if (isJsonObject(left) && isJsonObject(right)) {
    const keys = Object.keys(left);
    return (
      keys.length === Object.keys(right).length &&
      keys.every(
        (key) =>
          Object.prototype.hasOwnProperty.call(right, key) &&
          jsonValuesEqual(left[key], right[key]),
      )
    );
  }
  return false;
};

const matchesJsonSchemaType = (value: unknown, type: string): boolean => {
  switch (type) {
    case 'null': {
      return value === null;
    }
    case 'array': {
      return Array.isArray(value);
    }
    case 'object': {
      return isJsonObject(value);
    }
    case 'string': {
      return typeof value === 'string';
    }
    case 'boolean': {
      return typeof value === 'boolean';
    }
    case 'number': {
      return typeof value === 'number' && Number.isFinite(value);
    }
    case 'integer': {
      return typeof value === 'number' && Number.isInteger(value);
    }
    default: {
      return false;
    }
  }
};

const MAX_JSON_SCHEMA_DEPTH = 32;
const MAX_JSON_SCHEMA_CHECKS = 512;

const validateJsonSchemaNode = (
  value: unknown,
  schema: unknown,
  root: unknown,
  path: string,
  depth: number,
  budget: { remaining: number },
): JsonSchemaCheck => {
  if (depth > MAX_JSON_SCHEMA_DEPTH || budget.remaining <= 0) {
    return { reason: `${path}: JSON schema validation limit exceeded`, valid: false };
  }
  budget.remaining -= 1;

  if (schema === true || schema === undefined) return { valid: true };
  if (schema === false) return { reason: `${path}: value is not allowed`, valid: false };
  if (!isJsonObject(schema)) return { reason: `${path}: invalid JSON schema`, valid: false };

  if ('$ref' in schema) {
    if (typeof schema.$ref !== 'string') return { reason: `${path}: invalid $ref`, valid: false };
    const target = resolveJsonSchemaRef(root, schema.$ref);
    if (target === undefined) return { reason: `${path}: unresolved $ref`, valid: false };
    const resolved = validateJsonSchemaNode(value, target, root, path, depth + 1, budget);
    if (!resolved.valid) return resolved;
  }

  if ('type' in schema) {
    const types = Array.isArray(schema.type) ? schema.type : [schema.type];
    if (
      types.length === 0 ||
      !types.some((type) => typeof type === 'string' && matchesJsonSchemaType(value, type))
    ) {
      return { reason: `${path}: type mismatch`, valid: false };
    }
  }

  if ('enum' in schema) {
    if (!Array.isArray(schema.enum)) return { reason: `${path}: invalid enum`, valid: false };
    if (!schema.enum.some((candidate) => jsonValuesEqual(value, candidate))) {
      return { reason: `${path}: value is not one of the allowed enum values`, valid: false };
    }
  }

  if ('const' in schema && !jsonValuesEqual(value, schema.const)) {
    return { reason: `${path}: value does not match const`, valid: false };
  }

  for (const keyword of ['allOf', 'anyOf', 'oneOf'] as const) {
    if (!(keyword in schema)) continue;
    const branches = schema[keyword];
    if (!Array.isArray(branches) || branches.length === 0) {
      return { reason: `${path}: invalid ${keyword}`, valid: false };
    }
    const results = branches.map((branch) =>
      validateJsonSchemaNode(value, branch, root, path, depth + 1, budget),
    );
    if (keyword === 'allOf' && !results.every((result) => result.valid)) {
      return results.find((result) => !result.valid)!;
    }
    if (keyword === 'anyOf' && !results.some((result) => result.valid)) {
      return { reason: `${path}: no anyOf branch matched`, valid: false };
    }
    if (keyword === 'oneOf' && results.filter((result) => result.valid).length !== 1) {
      return { reason: `${path}: expected exactly one oneOf branch`, valid: false };
    }
  }

  if (
    'not' in schema &&
    validateJsonSchemaNode(value, schema.not, root, path, depth + 1, budget).valid
  ) {
    return { reason: `${path}: matched a forbidden schema`, valid: false };
  }

  if (isJsonObject(value)) {
    const keys = Object.keys(value);
    const properties = isJsonObject(schema.properties) ? schema.properties : {};

    if ('required' in schema) {
      if (!Array.isArray(schema.required)) {
        return { reason: `${path}: invalid required`, valid: false };
      }
      for (const key of schema.required) {
        if (typeof key !== 'string') return { reason: `${path}: invalid required`, valid: false };
        if (!Object.prototype.hasOwnProperty.call(value, key)) {
          return { reason: `${path}: missing required property "${key}"`, valid: false };
        }
      }
    }

    for (const [key, propertySchema] of Object.entries(properties)) {
      if (!Object.prototype.hasOwnProperty.call(value, key)) continue;
      const result = validateJsonSchemaNode(
        value[key],
        propertySchema,
        root,
        `${path}.${key}`,
        depth + 1,
        budget,
      );
      if (!result.valid) return result;
    }

    const extras = keys.filter((key) => !Object.prototype.hasOwnProperty.call(properties, key));
    if (schema.additionalProperties === false && extras.length > 0) {
      return { reason: `${path}: unexpected properties`, valid: false };
    }
    if (isJsonObject(schema.additionalProperties)) {
      for (const key of extras) {
        const result = validateJsonSchemaNode(
          value[key],
          schema.additionalProperties,
          root,
          `${path}.${key}`,
          depth + 1,
          budget,
        );
        if (!result.valid) return result;
      }
    }
    if (typeof schema.minProperties === 'number' && keys.length < schema.minProperties) {
      return { reason: `${path}: too few properties`, valid: false };
    }
    if (typeof schema.maxProperties === 'number' && keys.length > schema.maxProperties) {
      return { reason: `${path}: too many properties`, valid: false };
    }
  }

  if (Array.isArray(value)) {
    if (Array.isArray(schema.prefixItems)) {
      for (let index = 0; index < Math.min(value.length, schema.prefixItems.length); index += 1) {
        const result = validateJsonSchemaNode(
          value[index],
          schema.prefixItems[index],
          root,
          `${path}[${index}]`,
          depth + 1,
          budget,
        );
        if (!result.valid) return result;
      }
    }
    if (Array.isArray(schema.items)) {
      for (let index = 0; index < Math.min(value.length, schema.items.length); index += 1) {
        const result = validateJsonSchemaNode(
          value[index],
          schema.items[index],
          root,
          `${path}[${index}]`,
          depth + 1,
          budget,
        );
        if (!result.valid) return result;
      }
    } else if (schema.items !== undefined && !Array.isArray(schema.prefixItems)) {
      for (let index = 0; index < value.length; index += 1) {
        const result = validateJsonSchemaNode(
          value[index],
          schema.items,
          root,
          `${path}[${index}]`,
          depth + 1,
          budget,
        );
        if (!result.valid) return result;
      }
    }
    if (typeof schema.minItems === 'number' && value.length < schema.minItems) {
      return { reason: `${path}: too few items`, valid: false };
    }
    if (typeof schema.maxItems === 'number' && value.length > schema.maxItems) {
      return { reason: `${path}: too many items`, valid: false };
    }
    if (schema.uniqueItems === true) {
      for (let left = 0; left < value.length; left += 1) {
        for (let right = left + 1; right < value.length; right += 1) {
          if (jsonValuesEqual(value[left], value[right])) {
            return { reason: `${path}: duplicate array items`, valid: false };
          }
        }
      }
    }
  }

  if (typeof value === 'string') {
    if (typeof schema.minLength === 'number' && value.length < schema.minLength) {
      return { reason: `${path}: string is too short`, valid: false };
    }
    if (typeof schema.maxLength === 'number' && value.length > schema.maxLength) {
      return { reason: `${path}: string is too long`, valid: false };
    }
    if (typeof schema.pattern === 'string') {
      try {
        if (!new RegExp(schema.pattern).test(value)) {
          return { reason: `${path}: string does not match pattern`, valid: false };
        }
      } catch {
        return { reason: `${path}: invalid pattern`, valid: false };
      }
    }
  }

  if (typeof value === 'number') {
    if (typeof schema.minimum === 'number' && value < schema.minimum) {
      return { reason: `${path}: number is below minimum`, valid: false };
    }
    if (typeof schema.maximum === 'number' && value > schema.maximum) {
      return { reason: `${path}: number is above maximum`, valid: false };
    }
    if (typeof schema.exclusiveMinimum === 'number' && value <= schema.exclusiveMinimum) {
      return { reason: `${path}: number is not above exclusiveMinimum`, valid: false };
    }
    if (typeof schema.exclusiveMaximum === 'number' && value >= schema.exclusiveMaximum) {
      return { reason: `${path}: number is not below exclusiveMaximum`, valid: false };
    }
    if (typeof schema.multipleOf === 'number' && schema.multipleOf > 0) {
      const quotient = value / schema.multipleOf;
      if (Math.abs(quotient - Math.round(quotient)) > 1e-9) {
        return {
          reason: `${path}: number is not a multiple of ${schema.multipleOf}`,
          valid: false,
        };
      }
    }
  }

  return { valid: true };
};

/**
 * Validate a parsed value against the JSON Schema subset used by forced
 * tool-call structured output. Only the constraints the runtime understands are
 * enforced; an unsupported or malformed schema fails closed.
 */
export const validateJsonSchemaValue = (value: unknown, schema: unknown): JsonSchemaCheck =>
  validateJsonSchemaNode(value, schema, schema, '$', 0, { remaining: MAX_JSON_SCHEMA_CHECKS });

const MAX_RECOVERY_STEPS = 4;

/**
 * Where the first complete JSON value in `source` ends, or the offset that made the text unusable
 * when it never completes.
 *
 * `JSON.parse` reports failures differently on each engine — V8 spells out `at position N`,
 * JavaScriptCore and others do not — so neither recovery nor diagnostics can lean on the message.
 * One pass that tracks container depth, string state and escapes reads the same on every runtime.
 */
const scanJsonValue = (source: string): { end?: number; problem?: number } => {
  const start = source.search(/\S/);
  if (start === -1) return { problem: 0 };

  const first = source[start];
  if (first !== '{' && first !== '[') return { problem: start };

  const stack: string[] = [];
  let escaped = false;
  let inString = false;

  for (let index = start; index < source.length; index += 1) {
    const char = source[index]!;
    if (inString) {
      if (escaped) escaped = false;
      else if (char === '\\') escaped = true;
      else if (char === '"') inString = false;
      continue;
    }
    if (char === '"') {
      inString = true;
      continue;
    }
    if (char === '{' || char === '[') {
      stack.push(char);
      continue;
    }
    if (char === '}' || char === ']') {
      const open = stack.pop();
      if (!open || (char === '}' ? open !== '{' : open !== '[')) return { problem: index };
      if (stack.length === 0) return { end: index + 1 };
    }
  }

  return { problem: source.length };
};

/**
 * Apply one conservative repair. Only a trailing run after a complete JSON value and a leading
 * closing brace are trusted; malformed content is never rewritten into a different JSON value.
 *
 * The parser error is deliberately not consulted: matching its wording ties recovery to one engine,
 * which is how this step silently stopped working outside Node.
 */
const applySingleRecoveryStep = (candidate: string): string | undefined => {
  const { end } = scanJsonValue(candidate);
  if (end !== undefined && end < candidate.length && candidate.slice(end).trim() !== '') {
    return candidate.slice(0, end);
  }

  const trimmed = candidate.trimStart();
  if (trimmed.startsWith('}')) {
    const braceIndex = candidate.length - trimmed.length;
    return candidate.slice(0, braceIndex) + candidate.slice(braceIndex + 1);
  }

  return undefined;
};

export const parseStructuredToolArguments = (
  value: unknown,
  context: StructuredToolArgumentsContext = {},
): Record<string, unknown> => {
  let parsed = value;
  if (typeof value === 'string') {
    try {
      parsed = JSON.parse(value);
    } catch (error) {
      // Self-hosted build: attach a bounded snippet and the parser message so a
      // malformed response is diagnosable from logs. Never attach the full
      // arguments; large payloads would overwhelm the log. Restore the
      // metadata-only behavior before contributing this upstream.
      const invalidJson = () =>
        new StructuredOutputError(
          'invalid JSON in tool arguments',
          withJsonErrorDiagnostics(value, error, context),
        );

      if (context.truncated !== true) {
        let candidate = value;
        let steps = 0;

        while (steps < MAX_RECOVERY_STEPS) {
          const nextCandidate = applySingleRecoveryStep(candidate);
          if (nextCandidate === undefined || nextCandidate === candidate) break;

          candidate = nextCandidate;
          steps += 1;

          try {
            parsed = JSON.parse(candidate);
            if (isJsonObject(parsed)) {
              log('structured output: recovered after %d conservative repair step(s)', steps);
              return parsed;
            }
          } catch {
            // The next iteration reads the text again; the parser message is engine-specific.
          }
        }
      }
      throw invalidJson();
    }
  }
  if (!isJsonObject(parsed)) {
    throw new StructuredOutputError(
      'JSON object required for tool arguments',
      withArgumentsLength(value, context),
    );
  }
  return parsed as Record<string, unknown>;
};

/** Parse schema output, tolerating one fenced JSON block without repairing its contents. */
export const parseStructuredOutputText = (value: unknown): unknown => {
  if (typeof value !== 'string' || !value.trim()) {
    throw new StructuredOutputError('missing JSON response text');
  }
  try {
    return JSON.parse(value);
  } catch {
    // Some compatible providers wrap a valid response in Markdown despite json_schema.
    // Only standalone fence lines delimit blocks; JSON strings may contain backticks.
    const fences = [...value.matchAll(/^[ \t]*```([^\r\n]*)\r?$/gm)];
    if (
      fences.length === 2 &&
      ['', 'json'].includes(fences[0][1].trim().toLowerCase()) &&
      fences[1][1].trim() === ''
    ) {
      const contents = value.slice(fences[0].index! + fences[0][0].length, fences[1].index);
      try {
        return JSON.parse(contents);
      } catch {
        // Preserve the same explicit failure and never include private response text.
      }
    }
    throw new StructuredOutputError('invalid JSON response text');
  }
};
