import { createHmac, timingSafeEqual } from 'node:crypto';

import { authEnv } from '@/envs/auth';
import { parseInvitationCodes } from '@/libs/better-auth/utils/invitation-code';

/**
 * What the invitation gate decided when a magic link was requested.
 *
 * - `existing`: the address already has an account, so the link needs no code.
 * - `invited`: a new address, and the request carried a valid code.
 * - `required`: a new address, and the request carried no code.
 */
export type LinkInvitationState = 'existing' | 'invited' | 'required';

/** How long a decision stays usable. The emailed link itself lives this long. */
export const INVITATION_GRANT_TTL_MS = 15 * 60 * 1000;

/** What the request leg decided, and the account it decided it for. */
export interface InvitationGrant {
  email: string;
  expiresAt: number;
  state: LinkInvitationState;
}

export interface InvitationDecision {
  email?: string;
  expired: boolean;
  state?: LinkInvitationState;
  tampered: boolean;
}

const INVITATION_STATE_PARAM = 'lobeInvitationState';
const INVITATION_EMAIL_PARAM = 'lobeInvitationEmail';
const INVITATION_EXPIRES_PARAM = 'lobeInvitationExp';
const INVITATION_STATE_SIGNATURE_PARAM = 'lobeInvitationSig';
const RELATIVE_BASE = 'http://callback.invalid';

/**
 * The decision travels inside the callback URL of the emailed link, signed so a browser cannot
 * rewrite it. That is what makes a link minted with a valid code usable on another device: the
 * server can read the decision from the link itself instead of from a cookie that only the
 * requesting browser holds.
 *
 * The signature covers the address and the expiry as well as the decision: a link minted for one
 * address must not register another, and an old link must stop granting after its window. It uses
 * `AUTH_SECRET`. A deployment that left it unset but turned the gate on signs with the configured
 * codes instead: the gate is only on when the list is non-empty, and anyone who could derive that
 * key already holds a code. Without any key the decision is not attached at all, and the
 * verification leg falls back to requiring the code on the click.
 */
const signatureKey = (): string | undefined => {
  if (authEnv.AUTH_SECRET) return authEnv.AUTH_SECRET;

  const codes = parseInvitationCodes(authEnv.AUTH_INVITATION_CODES);

  return codes.length > 0 ? codes.toSorted().join('\u0000') : undefined;
};

const normalizeEmail = (email: string) => email.trim().toLowerCase();

const signatureFor = (grant: InvitationGrant, callbackURL: string): string | undefined => {
  const key = signatureKey();
  if (!key) return undefined;

  const payload = [grant.state, normalizeEmail(grant.email), grant.expiresAt, callbackURL].join(
    ':',
  );

  return createHmac('sha256', key).update(payload).digest('base64url');
};

const isAbsolute = (value: string) => /^https?:\/\//i.test(value);

const toReturnable = (url: URL, absolute: boolean) =>
  absolute ? url.toString() : `${url.pathname}${url.search}${url.hash}`;

const clearDecision = (url: URL) => {
  url.searchParams.delete(INVITATION_STATE_PARAM);
  url.searchParams.delete(INVITATION_EMAIL_PARAM);
  url.searchParams.delete(INVITATION_EXPIRES_PARAM);
  url.searchParams.delete(INVITATION_STATE_SIGNATURE_PARAM);
};

/**
 * The callback URL a signature covers: the link stripped of the decision parameters and
 * re-serialised the way `URLSearchParams` writes a query. Signing and verifying both pass through
 * here, so an original query that `URLSearchParams` rewrites (`%20` → `+`, `~` → `%7E`) still
 * verifies instead of looking like a rewritten link.
 */
const normalizeForSignature = (callbackURL: string): string => {
  const absolute = isAbsolute(callbackURL);
  const url = new URL(callbackURL, RELATIVE_BASE);
  clearDecision(url);

  return toReturnable(url, absolute);
};

/** Attach the signed decision to a callback URL. */
export const withInvitationState = (callbackURL: string, grant: InvitationGrant): string => {
  const signature = signatureFor(grant, normalizeForSignature(callbackURL));
  if (!signature) return callbackURL;

  const absolute = isAbsolute(callbackURL);
  const url = new URL(callbackURL, RELATIVE_BASE);
  url.searchParams.set(INVITATION_STATE_PARAM, grant.state);
  url.searchParams.set(INVITATION_EMAIL_PARAM, normalizeEmail(grant.email));
  url.searchParams.set(INVITATION_EXPIRES_PARAM, String(grant.expiresAt));
  url.searchParams.set(INVITATION_STATE_SIGNATURE_PARAM, signature);

  return toReturnable(url, absolute);
};

/** The callback URL without the decision parameters, for the redirect after an accepted click. */
export const stripInvitationState = (callbackURL: string): string => {
  const absolute = isAbsolute(callbackURL);
  const url = new URL(callbackURL, RELATIVE_BASE);
  if (!url.searchParams.has(INVITATION_STATE_PARAM)) return callbackURL;

  clearDecision(url);

  return toReturnable(url, absolute);
};

const signaturesMatch = (expected: string, received: string) => {
  const expectedBytes = Buffer.from(expected, 'utf8');
  const receivedBytes = Buffer.from(received, 'utf8');

  return (
    expectedBytes.length === receivedBytes.length && timingSafeEqual(expectedBytes, receivedBytes)
  );
};

/**
 * Read the decision back. `tampered` means the parameters were present but the signature does not
 * match, which is a rewritten link and must not be honoured. `expired` is a decision that was
 * genuine when it was signed but has outlived its window.
 */
export const readInvitationState = (
  callbackURL: unknown,
  now: number = Date.now(),
): InvitationDecision => {
  if (typeof callbackURL !== 'string' || !callbackURL) return { expired: false, tampered: false };

  const url = new URL(callbackURL, RELATIVE_BASE);
  const state = url.searchParams.get(INVITATION_STATE_PARAM);
  if (!state) {
    const hasInvitationParams = [
      INVITATION_EMAIL_PARAM,
      INVITATION_EXPIRES_PARAM,
      INVITATION_STATE_SIGNATURE_PARAM,
    ].some((name) => url.searchParams.has(name));

    return { expired: false, tampered: hasInvitationParams };
  }

  const email = url.searchParams.get(INVITATION_EMAIL_PARAM) ?? '';
  const expiresAt = Number(url.searchParams.get(INVITATION_EXPIRES_PARAM));
  const signature = url.searchParams.get(INVITATION_STATE_SIGNATURE_PARAM) ?? '';

  if (state !== 'existing' && state !== 'invited' && state !== 'required') {
    return { expired: false, tampered: true };
  }

  if (!email || !Number.isFinite(expiresAt)) return { expired: false, tampered: true };

  const expected = signatureFor({ email, expiresAt, state }, normalizeForSignature(callbackURL));

  if (!expected || !signaturesMatch(expected, signature)) return { expired: false, tampered: true };

  return { email: normalizeEmail(email), expired: now > expiresAt, state, tampered: false };
};
