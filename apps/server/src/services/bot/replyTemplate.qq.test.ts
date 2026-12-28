import { describe, expect, it } from 'vitest';

import {
  renderGroupPairing,
  renderOwnerBindingReply,
  renderPairingApplicantApproved,
  renderQqGroupAdminRejected,
  renderWhoami,
} from './replyTemplate';

describe('QQ owner binding and group replies', () => {
  it('directs QQ owners to the private bind flow instead of editing userId', () => {
    const text = renderWhoami(
      { isOperator: false, ownerBindingEnabled: true, userId: 'qq-user-openid' },
      'zh-CN',
    );

    expect(text).toContain('/bind <code>');
    expect(text).toContain('私聊');
    expect(text).not.toContain('把它填到');
  });

  it('renders localized owner-binding and group approval replies', () => {
    expect(renderOwnerBindingReply('dm-only', 'en-US')).toContain('/bind <code>');
    expect(renderOwnerBindingReply('throttled', 'zh-CN')).toContain('次数过多');
    expect(renderQqGroupAdminRejected(true, 'en-US')).toContain('group role');
    expect(renderGroupPairing('code', 'en-US', { code: 'ABC123' })).toContain('/approve ABC123');
    expect(renderPairingApplicantApproved('group', 'zh-CN')).toContain('该群已通过审批');
  });
});
