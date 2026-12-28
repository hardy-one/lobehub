import { beforeEach, describe, expect, it, vi } from 'vitest';

// Get mocked module
import { authEnv } from '@/envs/auth';
import {
  INVITATION_GRANT_TTL_MS,
  withInvitationState,
} from '@/libs/better-auth/utils/magic-link-invitation-state';

import { invitationCode } from './invitation-code';

vi.mock('@/envs/auth', () => ({
  authEnv: {
    AUTH_INVITATION_CODES: undefined as string | undefined,
  },
}));

const setCodes = (value?: string) => {
  (authEnv as { AUTH_INVITATION_CODES: string | undefined }).AUTH_INVITATION_CODES = value;
};

interface CreateUserContext {
  headers?: Headers;
  path?: string;
}

/** The account-creation gate, as Better Auth invokes it. */
const getCreateBefore = () => {
  const result = invitationCode().init!({} as never) as unknown as {
    options: {
      databaseHooks: {
        user: {
          create: {
            before: (
              user: Record<string, unknown>,
              context: CreateUserContext | null,
            ) => Promise<unknown>;
          };
        };
      };
    };
  };

  return result.options.databaseHooks.user.create.before;
};

const USER = { email: 'user@example.com' };

/** A grant the request leg would have signed for `email`, valid for the link's window. */
const grantFor = (email: string, overrides: { expiresAt?: number } = {}) => ({
  email,
  expiresAt: overrides.expiresAt ?? Date.now() + INVITATION_GRANT_TTL_MS,
  state: 'invited' as const,
});

const signUpContext = (
  options: { code?: string; cookie?: string; click?: string; path?: string } = {},
) => ({
  headers: new Headers({
    ...(options.code ? { 'x-invitation-code': options.code } : {}),
    ...(options.cookie ? { cookie: options.cookie } : {}),
    ...(options.click ? { 'x-lobe-invitation-click': options.click } : {}),
  }),
  path: options.path ?? '/sign-up/email',
});

const getErrorCode = async (run: () => Promise<unknown>) => {
  try {
    await run();
    return undefined;
  } catch (error) {
    return (error as { body?: { code?: string } }).body?.code;
  }
};

describe('invitationCode plugin', () => {
  beforeEach(() => {
    setCodes(undefined);
  });

  it('should create the account while the gate is off', async () => {
    const before = getCreateBefore();

    await expect(before(USER, signUpContext())).resolves.toEqual({ data: USER });
  });

  it('should accept a code sent on the request', async () => {
    setCodes('CODE1,CODE2');
    const before = getCreateBefore();

    await expect(before(USER, signUpContext({ code: 'CODE2' }))).resolves.toEqual({ data: USER });
  });

  it('should accept the code the magic-link request stored in the browser', async () => {
    setCodes('CODE1');
    const before = getCreateBefore();
    const context = signUpContext({
      cookie: 'lobe-invitation-code=CODE1',
      path: '/magic-link/verify',
    });

    await expect(before(USER, context)).resolves.toEqual({ data: USER });
  });

  it('should refuse an invalid code carried by the cookie', async () => {
    setCodes('CODE1');
    const before = getCreateBefore();
    const context = signUpContext({
      cookie: 'lobe-invitation-code=CODE2',
      path: '/magic-link/verify',
    });

    expect(await getErrorCode(() => before(USER, context))).toBe('INVALID_INVITATION_CODE');
  });

  it('should refuse a creation without a code', async () => {
    setCodes('CODE1');
    const before = getCreateBefore();

    expect(await getErrorCode(() => before(USER, signUpContext()))).toBe(
      'INVITATION_CODE_REQUIRED',
    );
    await expect(before(USER, null)).resolves.toEqual({ data: USER });
  });

  it('should refuse a creation with an unconfigured code', async () => {
    setCodes('CODE1');
    const before = getCreateBefore();

    expect(await getErrorCode(() => before(USER, signUpContext({ code: 'CODE2' })))).toBe(
      'INVALID_INVITATION_CODE',
    );
  });

  it.each(['/sign-up/email', '/magic-link/verify'])(
    'should refuse a built-in registration without a code on %s',
    async (path) => {
      setCodes('CODE1');
      const before = getCreateBefore();

      expect(await getErrorCode(() => before(USER, signUpContext({ path })))).toBe(
        'INVITATION_CODE_REQUIRED',
      );
    },
  );

  it.each([
    '/sign-in/social',
    '/email-otp/verify-email',
    '/callback/:id',
    '/oauth2/callback/:providerId',
  ])('should allow a creation without a code on %s', async (path) => {
    setCodes('CODE1');
    const before = getCreateBefore();

    await expect(before(USER, signUpContext({ path }))).resolves.toEqual({ data: USER });
  });

  it.each(['/callback/:id', '/oauth2/callback/:providerId'])(
    'should accept a provider callback that carries a code on %s',
    async (path) => {
      setCodes('CODE1');
      const before = getCreateBefore();

      await expect(before(USER, signUpContext({ code: 'CODE1', path }))).resolves.toEqual({
        data: USER,
      });
    },
  );

  it('should accept the signed decision a verified magic-link click hands over', async () => {
    setCodes('CODE1');
    const before = getCreateBefore();
    const click = withInvitationState('/', grantFor(USER.email));

    await expect(
      before(USER, signUpContext({ click, path: '/magic-link/verify' })),
    ).resolves.toEqual({ data: USER });
  });

  it('should not let a grant minted for one address register another', async () => {
    setCodes('CODE1');
    const before = getCreateBefore();
    const click = withInvitationState('/', grantFor('someone-else@example.com'));

    expect(
      await getErrorCode(() => before(USER, signUpContext({ click, path: '/magic-link/verify' }))),
    ).toBe('INVITATION_CODE_REQUIRED');
  });

  it('should not accept a grant past its window', async () => {
    setCodes('CODE1');
    const before = getCreateBefore();
    const click = withInvitationState('/', grantFor(USER.email, { expiresAt: Date.now() - 1000 }));

    expect(
      await getErrorCode(() => before(USER, signUpContext({ click, path: '/magic-link/verify' }))),
    ).toBe('INVITATION_CODE_REQUIRED');
  });

  it('should not accept a decision the caller wrote itself', async () => {
    setCodes('CODE1');
    const before = getCreateBefore();
    const forged = '/?lobeInvitationState=invited&lobeInvitationSig=forged';

    expect(
      await getErrorCode(() =>
        before(USER, signUpContext({ click: forged, path: '/magic-link/verify' })),
      ),
    ).toBe('INVITATION_CODE_REQUIRED');

    // The same value on another path is not a magic-link click at all.
    const click = withInvitationState('/', grantFor(USER.email));
    await expect(
      before(USER, signUpContext({ click, path: '/oauth2/callback/:providerId' })),
    ).resolves.toEqual({ data: USER });
  });

  it('should not attach an invitation-cookie hook to social sign-in', () => {
    const after = invitationCode().hooks?.after ?? [];
    const matchesSocial = after.some((hook) =>
      (hook.matcher as (context: { path: string }) => boolean)({ path: '/sign-in/social' }),
    );

    expect(matchesSocial).toBe(false);
  });
});
