'use client';

import { RunCommandInspector } from '@lobechat/shared-tool-ui/inspectors';
import type { BuiltinInspectorProps } from '@lobechat/types';
import { memo } from 'react';

import { type AntigravityRunCommandArgs, normalizeAntigravityRunCommandArgs } from './utils';

export const ANTIGRAVITY_RUN_COMMAND_LABEL_KEY = 'builtins.antigravity.apiName.run_command';

const AntigravityRunCommandInspector = memo<BuiltinInspectorProps<AntigravityRunCommandArgs>>(
  (props) => (
    <RunCommandInspector
      {...props}
      args={normalizeAntigravityRunCommandArgs(props.args)}
      partialArgs={normalizeAntigravityRunCommandArgs(props.partialArgs)}
      translationKey={ANTIGRAVITY_RUN_COMMAND_LABEL_KEY}
    />
  ),
);

AntigravityRunCommandInspector.displayName = 'AntigravityRunCommandInspector';

export default AntigravityRunCommandInspector;
