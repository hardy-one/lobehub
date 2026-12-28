import type { BotReplyLocale } from './platforms/const';

const DEFAULT_REPLY_LOCALE: BotReplyLocale = 'en-US';

interface OwnerBindingSystemStrings {
  cmdBindCleanupFailed: string;
  cmdBindCodeInvalid: string;
  cmdBindOnlyDm: string;
  cmdBindSaveFailed: string;
  cmdBindSenderUnavailable: string;
  cmdBindSuccess: string;
  cmdBindThrottled: string;
  cmdBindUnavailable: string;
  cmdBindUsage: string;
  dmPairingApplicantApproved: string;
  groupAdminRejected: string;
  groupAdminRoleMissing: string;
  groupPairingApplicantApproved: string;
  groupPairingCapacityExceeded: string;
  groupPairingCode: (code: string) => string;
  groupPairingUnavailable: string;
}

const SYSTEM_STRINGS: Partial<Record<BotReplyLocale, OwnerBindingSystemStrings>> = {
  'en-US': {
    cmdBindCodeInvalid:
      'That binding code is invalid or expired. Ask the bot owner to issue a fresh code in settings.',
    cmdBindCleanupFailed:
      'Your QQ account was saved as owner, but the code could not be cleared. Ask the bot owner to reissue a code; the current one expires within 15 minutes.',
    cmdBindOnlyDm:
      'Send `/bind <code>` in a private chat with the bot. For security, the code is checked only there.',
    cmdBindSaveFailed:
      'The code was accepted, but the owner ID could not be saved. Generate a fresh code in bot settings and try again.',
    cmdBindSenderUnavailable:
      "Couldn't read your QQ user ID from this message. Please send `/bind <code>` again in the private chat.",
    cmdBindSuccess: 'Owner binding is complete. This private account now owns the bot.',
    cmdBindThrottled: 'Too many binding attempts. Wait a few minutes before trying the code again.',
    cmdBindUnavailable:
      'Owner binding is temporarily unavailable. Please try again later or ask the bot owner to issue a new code.',
    cmdBindUsage: 'Usage: `/bind <code>`',
    dmPairingApplicantApproved: "You've been approved. Send your message again.",
    groupAdminRejected:
      'Only this QQ group’s owner or an administrator can use the bot under the current policy. Ask a group admin for access.',
    groupAdminRoleMissing:
      'QQ did not include this sender’s group role, so the bot cannot verify access. Ask a group owner or administrator to mention the bot again.',
    groupPairingApplicantApproved: 'This group is approved. You can mention the bot again.',
    groupPairingCapacityExceeded:
      'Too many groups are waiting for approval right now. Ask the bot owner to retry later.',
    groupPairingCode: (code) =>
      `This group is waiting for approval. Ask the bot owner to send /approve ${code} in a private chat with the bot. Code expires in 1 hour.`,
    groupPairingUnavailable:
      'Group approval is temporarily unavailable. Ask the bot owner to try again later.',
  },
  'zh-CN': {
    cmdBindCodeInvalid: '绑定码无效或已过期，请让机器人管理员在设置中重新签发。',
    cmdBindCleanupFailed:
      'QQ 账号已保存为机器人所有者，但未能清除绑定码。请让管理员重新签发，当前码会在 15 分钟内过期。',
    cmdBindOnlyDm: '请在与机器人的私聊中发送 `/bind <code>`。为确保安全，绑定码只会在私聊中校验。',
    cmdBindSaveFailed:
      '绑定码已通过校验，但未能保存所有者 ID。请在机器人设置中重新生成绑定码后再试。',
    cmdBindSenderUnavailable:
      '无法从这条消息中读取 QQ 用户 ID，请在私聊中重新发送 `/bind <code>`。',
    cmdBindSuccess: '所有者绑定完成。当前私聊账号已成为该机器人的所有者。',
    cmdBindThrottled: '绑定尝试次数过多，请稍后重试。',
    cmdBindUnavailable: '所有者绑定服务暂时不可用，请稍后重试，或让管理员重新签发绑定码。',
    cmdBindUsage: '用法：`/bind <code>`',
    dmPairingApplicantApproved: '已通过审批，请重新发送你的消息。',
    groupAdminRejected: '当前策略仅允许 QQ 群主或管理员使用机器人，请联系群管理员。',
    groupAdminRoleMissing:
      'QQ 未提供发送者的群内身份，机器人无法确认权限。请群主或管理员重新 @ 机器人。',
    groupPairingApplicantApproved: '该群已通过审批，请再次 @ 机器人。',
    groupPairingCapacityExceeded: '当前等待审批的群组过多，请让机器人管理员稍后重试。',
    groupPairingCode: (code) =>
      `该群尚未获批。请让机器人管理员在与机器人的私聊中发送 /approve ${code} 完成审批。配对码 1 小时后失效。`,
    groupPairingUnavailable: '群组审批暂时不可用，请让机器人管理员稍后重试。',
  },
};

const getSystemStrings = (lng: BotReplyLocale = DEFAULT_REPLY_LOCALE): OwnerBindingSystemStrings =>
  SYSTEM_STRINGS[lng] ?? SYSTEM_STRINGS[DEFAULT_REPLY_LOCALE]!;

export type OwnerBindingReplyKind =
  | 'cleanup-failed'
  | 'code-invalid'
  | 'dm-only'
  | 'save-failed'
  | 'sender-unavailable'
  | 'success'
  | 'throttled'
  | 'unavailable'
  | 'usage';

export function renderOwnerBindingReply(kind: OwnerBindingReplyKind, lng?: BotReplyLocale): string {
  const strings = getSystemStrings(lng);
  const replies: Record<OwnerBindingReplyKind, string> = {
    'cleanup-failed': strings.cmdBindCleanupFailed,
    'code-invalid': strings.cmdBindCodeInvalid,
    'dm-only': strings.cmdBindOnlyDm,
    'save-failed': strings.cmdBindSaveFailed,
    'sender-unavailable': strings.cmdBindSenderUnavailable,
    'success': strings.cmdBindSuccess,
    'throttled': strings.cmdBindThrottled,
    'unavailable': strings.cmdBindUnavailable,
    'usage': strings.cmdBindUsage,
  };
  return replies[kind];
}

export function renderQqGroupAdminRejected(roleMissing: boolean, lng?: BotReplyLocale): string {
  const strings = getSystemStrings(lng);
  return roleMissing ? strings.groupAdminRoleMissing : strings.groupAdminRejected;
}

export function renderGroupPairing(
  variant: 'capacity-exceeded' | 'code' | 'unavailable',
  lng?: BotReplyLocale,
  params?: { code?: string },
): string {
  const strings = getSystemStrings(lng);
  if (variant === 'code' && params?.code) return strings.groupPairingCode(params.code);
  if (variant === 'capacity-exceeded') return strings.groupPairingCapacityExceeded;
  return strings.groupPairingUnavailable;
}

export function renderPairingApplicantApproved(
  scope: 'dm' | 'guest' | 'group',
  lng?: BotReplyLocale,
): string {
  const strings = getSystemStrings(lng);
  return scope === 'group'
    ? strings.groupPairingApplicantApproved
    : strings.dmPairingApplicantApproved;
}
