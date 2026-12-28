CREATE TABLE IF NOT EXISTS "hardy"."user_personality_profile_histories" (
	"id" varchar(255) PRIMARY KEY NOT NULL,
	"user_id" text,
	"profile_id" varchar(255),
	"document" jsonb NOT NULL,
	"diff" jsonb,
	"reasoning" text,
	"edited_by" varchar(255) DEFAULT 'agent',
	"memory_ids" jsonb,
	"source_ids" jsonb,
	"metadata" jsonb,
	"previous_version" integer,
	"next_version" integer,
	"captured_at" timestamp with time zone DEFAULT now() NOT NULL,
	"accessed_at" timestamp with time zone DEFAULT now() NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE IF NOT EXISTS "hardy"."user_personality_profiles" (
	"id" varchar(255) PRIMARY KEY NOT NULL,
	"user_id" text,
	"version" integer DEFAULT 1 NOT NULL,
	"document" jsonb NOT NULL,
	"metadata" jsonb,
	"state" text DEFAULT 'persistent',
	"captured_at" timestamp with time zone DEFAULT now() NOT NULL,
	"accessed_at" timestamp with time zone DEFAULT now() NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
ALTER TABLE "hardy"."user_personality_profile_histories" DROP CONSTRAINT IF EXISTS "user_personality_profile_histories_user_id_users_id_fk";--> statement-breakpoint
ALTER TABLE "hardy"."user_personality_profile_histories" ADD CONSTRAINT "user_personality_profile_histories_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "hardy"."user_personality_profile_histories" DROP CONSTRAINT IF EXISTS "user_personality_profile_histories_profile_id_user_personality_profiles_id_fk";--> statement-breakpoint
ALTER TABLE "hardy"."user_personality_profile_histories" ADD CONSTRAINT "user_personality_profile_histories_profile_id_user_personality_profiles_id_fk" FOREIGN KEY ("profile_id") REFERENCES "hardy"."user_personality_profiles"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "hardy"."user_personality_profiles" DROP CONSTRAINT IF EXISTS "user_personality_profiles_user_id_users_id_fk";--> statement-breakpoint
ALTER TABLE "hardy"."user_personality_profiles" ADD CONSTRAINT "user_personality_profiles_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
CREATE INDEX IF NOT EXISTS "user_personality_profile_histories_profile_id_index" ON "hardy"."user_personality_profile_histories" USING btree ("profile_id");--> statement-breakpoint
CREATE INDEX IF NOT EXISTS "user_personality_profile_histories_user_id_index" ON "hardy"."user_personality_profile_histories" USING btree ("user_id");--> statement-breakpoint
CREATE UNIQUE INDEX IF NOT EXISTS "user_personality_profiles_user_id_unique" ON "hardy"."user_personality_profiles" USING btree ("user_id");--> statement-breakpoint
CREATE INDEX IF NOT EXISTS "user_personality_profiles_user_id_index" ON "hardy"."user_personality_profiles" USING btree ("user_id");