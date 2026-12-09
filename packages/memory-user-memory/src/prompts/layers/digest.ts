export interface ExistingConclusionDigestItem {
  description: string;
  state?: string | null;
  time?: string | Date | null;
}

const EMPTY_DIGEST_MESSAGE =
  'No existing conclusions for this layer. Treat the conversation as the first pass and extract new material.';

const NON_EMPTY_DIGEST_INSTRUCTIONS = [
  'Memory analysis is a long-running task: read these existing conclusions before deciding what changed.',
  'Prefer existing conclusions: when new material only restates one of them, do not add a parallel entry.',
  'When new material conflicts with an existing conclusion, say explicitly which one is superseded; never overwrite it silently.',
].join('\n');

const formatTime = (time: string | Date | null | undefined) => {
  if (!time) return 'unknown time';
  const date = time instanceof Date ? time : new Date(time);
  return Number.isNaN(date.getTime()) ? String(time) : date.toISOString();
};

/**
 * Renders the compact "existing conclusions" block shared by the identity and preference
 * prompts. Ids are deliberately omitted so the model reasons about content, not CRUD keys.
 */
export const renderExistingConclusionsDigest = (
  items: ExistingConclusionDigestItem[] = [],
): string => {
  const valid = items.filter((item) => item && item.description?.trim());
  if (valid.length === 0) return EMPTY_DIGEST_MESSAGE;

  const lines = valid.map(
    (item, index) =>
      `${index + 1}. [${item.state || 'active'}] ${item.description.trim()} (${formatTime(item.time)})`,
  );

  return [
    NON_EMPTY_DIGEST_INSTRUCTIONS,
    '',
    'Existing conclusions (state + one-line description + time):',
    ...lines,
  ].join('\n');
};
