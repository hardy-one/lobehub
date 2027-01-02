'use client';

import { RunCommandRender } from '@lobechat/shared-tool-ui/renders';
import type { BuiltinRenderProps } from '@lobechat/types';
import { memo } from 'react';

import { type AntigravityRunCommandArgs, normalizeAntigravityRunCommandArgs } from './utils';

const AntigravityRunCommandRender = memo<BuiltinRenderProps<AntigravityRunCommandArgs>>((props) => (
  <RunCommandRender {...props} args={normalizeAntigravityRunCommandArgs(props.args)} />
));

AntigravityRunCommandRender.displayName = 'AntigravityRunCommandRender';

export default AntigravityRunCommandRender;
