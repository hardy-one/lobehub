import type { BuiltinInspector, BuiltinRender } from '@lobechat/types';

import AntigravityRunCommandInspector from './RunCommandInspector';
import AntigravityRunCommandRender from './RunCommandRender';

export const AntigravityApiName = {
  runCommand: 'run_command',
} as const;

export const AntigravityInspectors: Record<string, BuiltinInspector> = {
  [AntigravityApiName.runCommand]: AntigravityRunCommandInspector as BuiltinInspector,
};

export const AntigravityRenders: Record<string, BuiltinRender> = {
  [AntigravityApiName.runCommand]: AntigravityRunCommandRender as BuiltinRender,
};
