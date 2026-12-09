import type { UserPersonalityDocument, UserPersonalityProfileDiff } from '@lobechat/types';
import { index, integer, jsonb, text, uniqueIndex, varchar } from 'drizzle-orm/pg-core';

import { createNanoId } from '../../utils/idGenerator';
import { timestamps, timestamptz, varchar255 } from '../_helpers';
import { hardySchema } from '../hardy';
import { users } from '../user';

export const userPersonalityProfiles = hardySchema.table(
  'user_personality_profiles',
  {
    id: varchar255('id')
      .$defaultFn(() => createNanoId(18)())
      .primaryKey(),

    userId: text('user_id').references(() => users.id, { onDelete: 'cascade' }),

    version: integer('version').notNull().default(1),

    /** Current MBTI + Big Five document. Extraction metadata stays in `metadata`, not JSONB document. */
    document: jsonb('document').$type<UserPersonalityDocument>().notNull(),

    /** `model` / `promptVersion` are stored here, one copy per row. */
    metadata: jsonb('metadata').$type<Record<string, unknown>>(),

    /**
     * 当前无运行时读取者，不参与 visibleMemoryState / 对话注入，仅作未来接入的标记位。
     * The column only mirrors the "state is a column" shape of the other memory tables.
     */
    state: text('state').default('persistent'),

    capturedAt: timestamptz('captured_at').notNull().defaultNow(),

    ...timestamps,
  },
  (table) => [
    uniqueIndex('user_personality_profiles_user_id_unique').on(table.userId),
    index('user_personality_profiles_user_id_index').on(table.userId),
  ],
);

export const userPersonalityProfileHistories = hardySchema.table(
  'user_personality_profile_histories',
  {
    id: varchar255('id')
      .$defaultFn(() => createNanoId(18)())
      .primaryKey(),

    userId: text('user_id').references(() => users.id, { onDelete: 'cascade' }),
    profileId: varchar('profile_id', { length: 255 }).references(() => userPersonalityProfiles.id, {
      onDelete: 'cascade',
    }),

    /** Full snapshot at this revision; rollback restores this JSONB document. */
    document: jsonb('document').$type<UserPersonalityDocument>().notNull(),
    diff: jsonb('diff').$type<UserPersonalityProfileDiff[]>(),
    reasoning: text('reasoning'),
    editedBy: varchar255('edited_by').default('agent'),

    memoryIds: jsonb('memory_ids').$type<string[]>(),
    sourceIds: jsonb('source_ids').$type<string[]>(),
    /** This revision stores its own `model` / `promptVersion`; sources use the columns above. */
    metadata: jsonb('metadata').$type<Record<string, unknown>>(),

    previousVersion: integer('previous_version'),
    nextVersion: integer('next_version'),

    capturedAt: timestamptz('captured_at').notNull().defaultNow(),

    ...timestamps,
  },
  (table) => [
    index('user_personality_profile_histories_profile_id_index').on(table.profileId),
    index('user_personality_profile_histories_user_id_index').on(table.userId),
  ],
);
