import * as dotenv from 'dotenv';
import type { Config } from 'drizzle-kit';

// Read the .env file if it exists, or a file specified by the

// dotenv_config_path parameter that's passed to Node.js

dotenv.config();

const connectionString = process.env.DATABASE_URL!;

export default {
  dbCredentials: {
    url: connectionString,
  },
  dialect: 'postgresql',
  out: './packages/database/migrations',

  schema: [
    './packages/database/src/schemas/!(artifactDeployment|hardy|index).ts',
    // `personality` is a fork table (see `drizzle.fork.config.ts`); the barrel is
    // not scanned because it re-exports it.
    './packages/database/src/schemas/userMemories/!(index|personality|rowTypes.check).ts',
  ],
  strict: true,
} satisfies Config;
