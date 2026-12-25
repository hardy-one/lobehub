export interface GlobalSystemRoleConfig {
  /** Text appended after every conversational agent's own resolved role. */
  globalSystemRoleAppend?: string;
  /** Text prepended before every conversational agent's own resolved role. */
  globalSystemRolePrepend?: string;
}

/**
 * Compose an agent's resolved system role with the user's global instructions.
 *
 * Empty or whitespace-only global blocks are treated as unset. When neither block
 * is configured the original value is returned untouched (including `undefined` or
 * `''`), so callers never see stray separators. Non-empty blocks are trimmed and
 * joined with the agent's own role in the fixed order:
 *
 *   Prepend + agent systemRole + Append
 *
 * This composes only the global layer. Callers that add runtime follow-ups such
 * as the user's reply-language preference should append them after this result.
 */
export function composeSystemRoleWithGlobals(
  systemRole: string,
  globals: GlobalSystemRoleConfig,
): string;
export function composeSystemRoleWithGlobals(
  systemRole: string | undefined,
  globals: GlobalSystemRoleConfig,
): string | undefined;
export function composeSystemRoleWithGlobals(
  systemRole: string | undefined,
  globals: GlobalSystemRoleConfig,
): string | undefined {
  const prepend = globals.globalSystemRolePrepend?.trim();
  const append = globals.globalSystemRoleAppend?.trim();

  if (!prepend && !append) return systemRole;

  return [prepend, systemRole, append].filter((part): part is string => !!part).join('\n\n');
}
