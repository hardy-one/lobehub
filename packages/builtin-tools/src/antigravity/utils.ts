/**
 * Antigravity's `run_command` reports its input in PascalCase (`CommandLine`)
 * and the model-written step summary as `toolSummary`, where the shared
 * run-command surfaces read `command` / `description`. Normalize at render time
 * so the stored arguments keep the shape Antigravity wrote.
 */
export interface AntigravityRunCommandArgs {
  command?: string;
  CommandLine?: string | string[];
  description?: string;
  toolSummary?: string;
  WaitMsBeforeAsync?: number;
}

export interface AntigravityRunCommand {
  command: string;
  description?: string;
}

const readCommand = (value: unknown): string | undefined => {
  if (typeof value === 'string') return value.trim() ? value : undefined;
  // Some ACP agents send the command as an argv array.
  if (Array.isArray(value) && value.length > 0 && value.every((item) => typeof item === 'string')) {
    return value.join(' ');
  }
  return undefined;
};

const readText = (value: unknown): string | undefined =>
  typeof value === 'string' && value.trim() ? value.trim() : undefined;

export const normalizeAntigravityRunCommandArgs = (
  args?: AntigravityRunCommandArgs | null,
): AntigravityRunCommand => {
  const input = args ?? {};
  return {
    command: readCommand(input.CommandLine) ?? readCommand(input.command) ?? '',
    description: readText(input.toolSummary) ?? readText(input.description),
  };
};
