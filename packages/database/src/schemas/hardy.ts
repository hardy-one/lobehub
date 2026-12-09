import { pgSchema } from 'drizzle-orm/pg-core';

/**
 * Fork-owned tables live in their own schema so a table or index name can never
 * collide with one upstream adds to `public`. The Drizzle configs keep the two
 * migration chains apart: `drizzle.config.ts` must not scan these schema files,
 * and `drizzle.fork.config.ts` must not scan upstream ones.
 */
export const hardySchema = pgSchema('hardy');
