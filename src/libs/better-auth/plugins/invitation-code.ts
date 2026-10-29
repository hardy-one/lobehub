import { APIError, createAuthMiddleware } from 'better-auth/api';
import { type BetterAuthPlugin } from 'better-auth/types';

import {
  INVITATION_CODE_COOKIE,
  INVITATION_CODE_COOKIE_MAX_AGE,
  INVITATION_CODE_INVALID_CODE,
  INVITATION_CODE_INVALID_MESSAGE,
  INVITATION_CODE_REQUIRED_CODE,
  INVITATION_CODE_REQUIRED_MESSAGE,
} from '@/libs/better-auth/invitation-code';
import {
  INVITATION_CODE_HEADER,
  isInvitationCodeRequired,
  isInvitationCodeValid,
} from '@/libs/better-auth/utils/invitation-code';
import {
  INVITATION_GRANT_TTL_MS,
  type LinkInvitationState,
  readInvitationState,
  stripInvitationState,
  withInvitationState,
} from '@/libs/better-auth/utils/magic-link-invitation-state';

const MAGIC_LINK_REQUEST_PATH = '/sign-in/magic-link';
const MAGIC_LINK_VERIFY_PATH = '/magic-link/verify';
const SOCIAL_SIGN_IN_PATH = '/sign-in/social';
const DEFAULT_AUTH_BASE_PATH = '/api/auth';
/**
 * How a verified click hands its decision to the account-creation hook. The value is the signed
 * callback URL from the link, so a caller cannot mint one, and the redirect never carries it.
 */
const CLICK_DECISION_HEADER = 'x-lobe-invitation-click';
const DEFAULT_APP_ERROR_PATH = '/auth-error';

interface RequestLikeContext {
  body?: Record<string, unknown>;
  context: {
    baseURL?: string;
    internalAdapter: {
      findUserByEmail: (email: string) => Promise<{ user: { id: string } } | null>;
    };
    options: { basePath?: string };
  };
  headers?: Headers;
  path?: string;
  query?: Record<string, unknown>;
}

const getAuthBasePath = (context: RequestLikeContext) =>
  (context.context.options.basePath ?? DEFAULT_AUTH_BASE_PATH).replace(/\/$/, '') ||
  DEFAULT_AUTH_BASE_PATH;

const readCookie = (headers: Headers | undefined, name: string): string | undefined => {
  const raw = headers?.get('cookie');
  if (!raw) return undefined;

  for (const part of raw.split(';')) {
    const separator = part.indexOf('=');
    if (separator === -1) continue;
    if (part.slice(0, separator).trim() !== name) continue;

    const value = part.slice(separator + 1).trim();
    try {
      return decodeURIComponent(value);
    } catch {
      return value;
    }
  }

  return undefined;
};

/**
 * The code a request is carrying. A header wins because that is how API clients
 * present it; the cookie is the browser's copy, bound to the request that
 * started the flow.
 */
const readInvitationCode = (context: Pick<RequestLikeContext, 'headers'> | null | undefined) =>
  context?.headers?.get(INVITATION_CODE_HEADER)?.trim() ||
  readCookie(context?.headers, INVITATION_CODE_COOKIE);

/** Turn the auth base URL into an app URL, preserving a deployment sub-path. */
const getAppUrl = (context: RequestLikeContext, path: string) => {
  const base = new URL(context.context.baseURL ?? 'http://localhost');
  const basePath = getAuthBasePath(context);
  const appPrefix = base.pathname.endsWith(basePath)
    ? base.pathname.slice(0, -basePath.length)
    : '';

  return new URL(`${appPrefix}${path}`, base.origin);
};

const errorRedirect = (context: RequestLikeContext, code: string) => {
  const errorUrl = getAppUrl(context, DEFAULT_APP_ERROR_PATH);
  errorUrl.searchParams.set('error', code);

  return errorUrl.toString();
};

const callbackUrlOf = (value: unknown): string =>
  typeof value === 'string' && value ? value : '/';

const emailOf = (body: Record<string, unknown> | undefined): string | undefined => {
  const email = body?.email;

  return typeof email === 'string' && email.trim() ? email.trim() : undefined;
};

/**
 * The decision a magic-link *request* takes for its own link. The request knows the address, so it
 * is the only leg that can tell an existing account from a new one without reading the pending
 * token — which is why the token table no longer has to store raw tokens.
 */
const decideLinkState = async (
  context: RequestLikeContext,
  email: string | undefined,
  code: string | undefined,
): Promise<LinkInvitationState | undefined> => {
  if (!email) return undefined;

  const existing = await context.context.internalAdapter.findUserByEmail(email);
  if (existing?.user) return 'existing';

  return code && isInvitationCodeValid(code) ? 'invited' : 'required';
};

/**
 * Restricts account creation to holders of a code from `AUTH_INVITATION_CODES`.
 * Unset means the gate is off and sign-up stays open.
 *
 * The gate sits on the account-creation hook rather than on individual
 * endpoints, so it covers every self-serve path that can create a user —
 * email/password, magic link, OTP, passkey — and every provider callback. A provider that
 * accepts anybody is not a second gate we may defer to: the deployment's invitation list stays
 * authoritative at the moment the account is created, whatever path arrived there.
 *
 * Magic link is the one flow with two legs. The request leg is a POST that can carry
 * `x-invitation-code`; the verification leg is a browser GET. The request leg therefore signs what
 * it decided into the link's callback URL, so the click can be honoured on any device — the browser
 * that opens the mail does not need the cookie the sender had. The cookie is kept as the retry
 * path: a link minted without a code (`required`) can still be completed by a click that presents
 * a valid code, and the token stays untouched until a click is actually accepted.
 */
export const invitationCode = (): BetterAuthPlugin => ({
  id: 'invitation-code',
  init() {
    return {
      options: {
        databaseHooks: {
          user: {
            create: {
              before: async (user, context) => {
                if (!isInvitationCodeRequired()) return { data: user };

                const create = context as null | RequestLikeContext;
                // A magic-link click already had its code checked when the link was requested, and
                // the verification hook hands the signed proof over. The grant has to name this
                // address and still be inside its window; every other path needs a code.
                const grant =
                  create?.path === MAGIC_LINK_VERIFY_PATH
                    ? readInvitationState(create.headers?.get(CLICK_DECISION_HEADER))
                    : undefined;
                const invited =
                  grant?.state === 'invited' &&
                  !grant.expired &&
                  grant.email === user.email?.trim().toLowerCase();
                if (invited) return { data: user };

                const code = readInvitationCode(create);

                if (!code) {
                  throw new APIError('FORBIDDEN', {
                    code: INVITATION_CODE_REQUIRED_CODE,
                    message: INVITATION_CODE_REQUIRED_MESSAGE,
                  });
                }

                if (!isInvitationCodeValid(code)) {
                  throw new APIError('FORBIDDEN', {
                    code: INVITATION_CODE_INVALID_CODE,
                    message: INVITATION_CODE_INVALID_MESSAGE,
                  });
                }

                return { data: user };
              },
            },
          },
        },
      },
    };
  },
  hooks: {
    before: [
      {
        matcher: (context) => context.path === MAGIC_LINK_REQUEST_PATH,
        handler: createAuthMiddleware(async (context) => {
          if (!isInvitationCodeRequired()) return;

          const raw = context.headers?.get(INVITATION_CODE_HEADER)?.trim();
          // No code on the request is allowed: an existing account does not need
          // one, and refusing here would reveal whether the address is known.
          if (raw && !isInvitationCodeValid(raw)) {
            throw new APIError('FORBIDDEN', {
              code: INVITATION_CODE_INVALID_CODE,
              message: INVITATION_CODE_INVALID_MESSAGE,
            });
          }

          const email = emailOf(context.body as Record<string, unknown> | undefined);
          const state = await decideLinkState(context, email, raw);
          if (!state || !email) return;

          const body = context.body as Record<string, unknown> | undefined;
          if (!body) return;

          // The grant names the address and expires on its own: a link minted for one address
          // must not register another, and an old link must stop granting.
          body.callbackURL = withInvitationState(callbackUrlOf(body.callbackURL), {
            email,
            expiresAt: Date.now() + INVITATION_GRANT_TTL_MS,
            state,
          });
        }),
      },
      {
        matcher: (context) => context.path === MAGIC_LINK_VERIFY_PATH,
        handler: createAuthMiddleware(async (context) => {
          if (!isInvitationCodeRequired()) return;

          const callbackURL = callbackUrlOf(context.query?.callbackURL);
          const decision = readInvitationState(callbackURL);

          if (decision.tampered) {
            // A rewritten link is treated as a missing one: the endpoint never sees the token, so
            // nothing is consumed and the person can ask for a fresh link.
            throw context.redirect(errorRedirect(context, INVITATION_CODE_REQUIRED_CODE));
          }

          if (decision.expired) {
            // The request leg signed this, but its window is over: the link is as good as one
            // that never carried a code, and the token stays spendable with a fresh one.
            throw context.redirect(errorRedirect(context, INVITATION_CODE_REQUIRED_CODE));
          }

          if (decision.state === 'invited' || decision.state === 'existing') {
            // The endpoint reads the callback URL before it creates the account, so the decision
            // travels beside it: the link's own signed URL goes on the request, and the redirect
            // the browser lands on is left without it.
            const headers = new Headers(context.headers ?? undefined);
            headers.set(CLICK_DECISION_HEADER, callbackURL);
            if (context.query) context.query.callbackURL = stripInvitationState(callbackURL);

            return { context: { headers } };
          }

          // Invalid or expired links are the endpoint's business; it reports
          // INVALID_TOKEN without creating anything.
          const code = readInvitationCode(context);
          if (code && isInvitationCodeValid(code)) {
            if (context.query) context.query.callbackURL = stripInvitationState(callbackURL);

            return;
          }

          // Throwing before the endpoint runs keeps the one-time token intact,
          // so the same link can be retried once the code is supplied.
          throw context.redirect(
            errorRedirect(
              context,
              code ? INVITATION_CODE_INVALID_CODE : INVITATION_CODE_REQUIRED_CODE,
            ),
          );
        }),
      },
    ],
    after: [
      {
        // A before hook cannot add a response header to a successful call (the
        // endpoint's own headers replace it), so the cookie is attached here.
        matcher: (context) =>
          context.path === MAGIC_LINK_REQUEST_PATH || context.path === SOCIAL_SIGN_IN_PATH,
        handler: createAuthMiddleware(async (context) => {
          if (!isInvitationCodeRequired()) return;

          const code = context.headers?.get(INVITATION_CODE_HEADER)?.trim();
          if (!code || !isInvitationCodeValid(code)) return;

          context.setCookie(INVITATION_CODE_COOKIE, code, {
            httpOnly: true,
            maxAge: INVITATION_CODE_COOKIE_MAX_AGE,
            path: getAuthBasePath(context),
            sameSite: 'lax',
            secure: (context.context.baseURL ?? '').startsWith('https://'),
          });
        }),
      },
    ],
  },
});
