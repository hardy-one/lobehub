package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Legacy Drizzle bookkeeping, pinned to the frozen baseline commit 5270b46b30a
// and the N-0.4 report (docs/development/native-migration-db-schema-baseline.md).
// The counts come from each chain's meta/_journal.json (the authoritative list;
// orphan SQL files on disk are not part of the chain) and the latest hash is
// sha256 of the last journal entry's SQL file.
const (
	legacyUpstreamTable = "drizzle.__drizzle_migrations"
	legacyForkTable     = "drizzle.__lobehub_fork_migrations"

	legacyUpstreamCount    = 250
	legacyUpstreamLastHash = "dcc5d03882383b68216e93eec3348dda013f870421d9c194b1e1a775717208d9" // 0249_topic_analyses_add_review.sql
	legacyForkCount        = 3
	legacyForkLastHash     = "593b13a5f36c4437ed23473991b5fddd1a4a396cb13ffc59dbf8e0be23aff7f5" // 0002_messages_personality_cursor_index.sql
)

// ErrLegacyBridge is wrapped by every rejection of the Drizzle legacy bridge.
var ErrLegacyBridge = errors.New("migrate: legacy drizzle bridge rejected")

type legacyChain struct {
	table        string
	label        string
	wantCount    int
	wantLastHash string
}

func legacyChains() [2]legacyChain {
	return [2]legacyChain{
		{
			table:        legacyUpstreamTable,
			label:        "upstream chain",
			wantCount:    legacyUpstreamCount,
			wantLastHash: legacyUpstreamLastHash,
		},
		{
			table:        legacyForkTable,
			label:        "fork chain",
			wantCount:    legacyForkCount,
			wantLastHash: legacyForkLastHash,
		},
	}
}

// detectLegacyDrizzle decides whether the database was built by the legacy
// Drizzle chains and should have its baseline stamped instead of executed.
//
// It never writes: every rejection returns ErrLegacyBridge before goose touches
// the database, so a mismatched legacy database is not silently converted.
func detectLegacyDrizzle(ctx context.Context, db *sql.DB, mode LegacyBridgeMode) (bool, error) {
	switch mode {
	case LegacyBridgeAuto, LegacyBridgeDisabled, LegacyBridgeRequired:
	default:
		return false, fmt.Errorf("migrate: unknown legacy bridge mode %d", mode)
	}
	if mode == LegacyBridgeDisabled {
		return false, nil
	}

	upstream, err := drizzleTableExists(ctx, db, legacyUpstreamTable)
	if err != nil {
		return false, err
	}
	fork, err := drizzleTableExists(ctx, db, legacyForkTable)
	if err != nil {
		return false, err
	}

	switch {
	case upstream && fork:
		if err := validateLegacyDrizzle(ctx, db); err != nil {
			return false, err
		}
		return true, nil
	case !upstream && !fork:
		if mode == LegacyBridgeRequired {
			return false, fmt.Errorf("%w: %s and %s are both missing; a complete legacy Drizzle history is required",
				ErrLegacyBridge, legacyUpstreamTable, legacyForkTable)
		}
		return false, nil
	default:
		missing, present := legacyForkTable, legacyUpstreamTable
		if !upstream {
			missing, present = legacyUpstreamTable, legacyForkTable
		}
		return false, fmt.Errorf("%w: partial legacy drizzle history: %s exists but %s is missing",
			ErrLegacyBridge, present, missing)
	}
}

func drizzleTableExists(ctx context.Context, db *sql.DB, table string) (bool, error) {
	var exists bool
	if err := db.QueryRowContext(ctx,
		"SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil {
		return false, fmt.Errorf("migrate: check legacy table %s: %w", table, err)
	}
	return exists, nil
}

func validateLegacyDrizzle(ctx context.Context, db *sql.DB) error {
	for _, chain := range legacyChains() {
		if err := validateLegacyChain(ctx, db, chain); err != nil {
			return err
		}
	}
	return nil
}

func validateLegacyChain(ctx context.Context, db *sql.DB, chain legacyChain) error {
	// Identifiers are package constants, never user input.
	query := fmt.Sprintf(`SELECT count(*),
       count(*) FILTER (WHERE hash IS NULL OR btrim(hash) = ''),
       (SELECT hash FROM %s ORDER BY id DESC LIMIT 1)
FROM %s`, chain.table, chain.table)

	var (
		count       int64
		emptyHashes int64
		lastHash    sql.NullString
	)
	if err := db.QueryRowContext(ctx, query).Scan(&count, &emptyHashes, &lastHash); err != nil {
		return fmt.Errorf("migrate: read %s (%s): %w", chain.table, chain.label, err)
	}

	switch {
	case count != int64(chain.wantCount):
		return fmt.Errorf("%w: %s (%s) has %d records, expected %d",
			ErrLegacyBridge, chain.table, chain.label, count, chain.wantCount)
	case emptyHashes != 0:
		return fmt.Errorf("%w: %s (%s) has %d records without a hash; expected every record to carry a sha256",
			ErrLegacyBridge, chain.table, chain.label, emptyHashes)
	case !lastHash.Valid || lastHash.String != chain.wantLastHash:
		got := "<null>"
		if lastHash.Valid {
			got = lastHash.String
		}
		return fmt.Errorf("%w: %s (%s) latest hash is %q, expected %q",
			ErrLegacyBridge, chain.table, chain.label, got, chain.wantLastHash)
	}
	return nil
}
