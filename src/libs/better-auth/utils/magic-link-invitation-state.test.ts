// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { authEnv } from '@/envs/auth';

import {
  INVITATION_GRANT_TTL_MS,
  readInvitationState,
  stripInvitationState,
  withInvitationState,
} from './magic-link-invitation-state';

vi.mock('@/envs/auth', () => ({
  authEnv: {
    AUTH_INVITATION_CODES: undefined as string | undefined,
    AUTH_SECRET: undefined as string | undefined,
  },
}));

const setAuthEnv = (env: { codes?: string; secret?: string }) => {
  Object.assign(authEnv, {
    AUTH_INVITATION_CODES: env.codes,
    AUTH_SECRET: env.secret,
  });
};

const grantFor = (email: string, overrides: { expiresAt?: number } = {}) => ({
  email,
  expiresAt: overrides.expiresAt ?? Date.now() + INVITATION_GRANT_TTL_MS,
  state: 'invited' as const,
});

describe('magic-link invitation state', () => {
  beforeEach(() => {
    setAuthEnv({ codes: 'CODE1' });
  });

  it.each([
    ['a space in a query value', '/chat?name=hello%20world'],
    ['a tilde in a query value', '/chat?filter=~latest'],
    ['several query parameters and a hash', '/chat?a=1&b=hello%20world&c=~x#section?y%20z'],
    ['an absolute URL', 'https://app.example.com/chat?name=hello%20world#frag'],
    [
      'a url with pre-existing decision params',
      '/chat?name=hello%20world&lobeInvitationState=existing',
    ],
  ])('should verify a link round-tripped from %s', (_label, callbackURL) => {
    const link = withInvitationState(callbackURL, grantFor('user@example.com'));
    const decision = readInvitationState(link);

    expect(decision).toMatchObject({
      email: 'user@example.com',
      expired: false,
      state: 'invited',
      tampered: false,
    });
  });

  it('should keep an absolute callback absolute and strip the decision back to the same url', () => {
    const callbackURL = 'https://app.example.com/chat?name=hello%20world#frag';
    const link = withInvitationState(callbackURL, grantFor('user@example.com'));

    expect(link.startsWith('https://app.example.com/chat?')).toBe(true);
    expect(stripInvitationState(link)).toBe('https://app.example.com/chat?name=hello+world#frag');
  });

  it('should sign with AUTH_SECRET when it is set', () => {
    setAuthEnv({ secret: 'test-secret' });

    const link = withInvitationState('/chat?name=hello%20world', grantFor('user@example.com'));
    const decision = readInvitationState(link);

    expect(decision).toMatchObject({ state: 'invited', tampered: false });
  });

  it('should still reject a link with a changed callback query', () => {
    const link = withInvitationState('/chat?name=hello%20world', grantFor('user@example.com'));
    const rewritten = link.replace('hello+world', 'other');

    expect(readInvitationState(rewritten).tampered).toBe(true);
  });

  it('should still reject a link with changed decision parameters', () => {
    const link = withInvitationState('/chat?name=hello%20world', grantFor('user@example.com'));
    const url = new URL(link, 'http://callback.invalid');
    url.searchParams.set('lobeInvitationEmail', 'other@example.com');

    expect(readInvitationState(url.toString()).tampered).toBe(true);
  });

  it('should reject a link with a rewritten state or signature', () => {
    const link = withInvitationState('/chat', grantFor('user@example.com'));

    const rewrittenState = new URL(link, 'http://callback.invalid');
    rewrittenState.searchParams.set('lobeInvitationState', 'existing');
    expect(readInvitationState(rewrittenState.toString()).tampered).toBe(true);

    const rewrittenSignature = new URL(link, 'http://callback.invalid');
    rewrittenSignature.searchParams.set('lobeInvitationSig', 'forged');
    expect(readInvitationState(rewrittenSignature.toString()).tampered).toBe(true);
  });

  it('should reject a forged signature even when the state is absent', () => {
    const forged = '/chat?lobeInvitationSig=forged';

    expect(readInvitationState(forged).tampered).toBe(true);
  });

  it('should report an expired link as genuine but expired', () => {
    const link = withInvitationState(
      '/chat?name=hello%20world',
      grantFor('user@example.com', { expiresAt: Date.now() - 1000 }),
    );

    expect(readInvitationState(link)).toMatchObject({ expired: true, tampered: false });
  });
});
