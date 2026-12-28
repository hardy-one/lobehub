/**
 * Wrap `load` so it runs at most once and every caller shares the first attempt.
 *
 * A rejected attempt is forgotten rather than cached: a failed chunk fetch is a transient
 * condition, and a memoised rejection would make every later caller inherit it without a retry.
 */
export const loadOnce = (load: () => Promise<unknown>): (() => Promise<void>) => {
  let pending: Promise<void> | undefined;

  return () => {
    pending ??= load().then(
      () => undefined,
      (error) => {
        pending = undefined;
        throw error;
      },
    );

    return pending;
  };
};
