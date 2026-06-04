package db

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RunMigrations applies any *.up.sql files in migrationsDir that have not yet
// been recorded in the schema_migrations tracking table.
//
// On first run against a DB that was pre-seeded by Docker init scripts (which
// have no tracking records), it bootstraps the table by marking every existing
// migration as already applied without re-executing them — identified by
// checking whether the tenants table already exists.
func RunMigrations(d *DB, migrationsDir string) error {
	// Ensure the tracking table exists.
	if _, err := d.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    VARCHAR(255) PRIMARY KEY,
			applied_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
		)
	`); err != nil {
		return fmt.Errorf("migrations: create tracking table: %w", err)
	}

	// Collect *.up.sql files sorted lexicographically.
	entries, err := os.ReadDir(migrationsDir)
	if err != nil {
		return fmt.Errorf("migrations: cannot read dir %q: %w", migrationsDir, err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".up.sql") {
			files = append(files, filepath.Join(migrationsDir, e.Name()))
		}
	}
	sort.Strings(files)

	if len(files) == 0 {
		return nil
	}

	// Load already-applied versions.
	applied, err := appliedVersions(d)
	if err != nil {
		return err
	}

	// Bootstrap: if the DB was pre-seeded by Docker init scripts the tracking
	// table is empty but the schema is already fully up to date.  Detect this
	// by checking whether the core "tenants" table exists.  If it does, mark
	// every migration file as applied without executing it so future runs only
	// pick up genuinely new files.
	if len(applied) == 0 && coreSchemaExists(d) {
		for _, f := range files {
			name := filepath.Base(f)
			if _, err := d.Exec(
				`INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING`, name,
			); err != nil {
				return fmt.Errorf("migrations: bootstrap record %q: %w", name, err)
			}
		}
		return nil
	}

	// Normal path: apply only files not yet recorded.
	for _, f := range files {
		name := filepath.Base(f)
		if applied[name] {
			continue
		}

		sql, err := os.ReadFile(f)
		if err != nil {
			return fmt.Errorf("migrations: read %q: %w", name, err)
		}

		tx, err := d.Begin()
		if err != nil {
			return fmt.Errorf("migrations: begin tx for %q: %w", name, err)
		}
		if _, err := tx.Exec(string(sql)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migrations: apply %q: %w", name, err)
		}
		if _, err := tx.Exec(
			`INSERT INTO schema_migrations (version) VALUES ($1)`, name,
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migrations: record %q: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migrations: commit %q: %w", name, err)
		}
	}
	return nil
}

func appliedVersions(d *DB) (map[string]bool, error) {
	rows, err := d.Query(`SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("migrations: query applied: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var v string
		if rows.Scan(&v) == nil {
			out[v] = true
		}
	}
	return out, rows.Err()
}

// coreSchemaExists returns true only when the DB has been fully seeded with ALL
// known migrations. We check for a column from the last migration (024) so that
// a docker-compose DB pre-seeded with only migrations 001-014 does NOT trigger
// the bootstrap — those remaining migrations must still be applied by the runner.
func coreSchemaExists(d *DB) bool {
	var exists bool
	_ = d.QueryRow(`
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema = 'public'
			  AND table_name   = 'tenant_webhooks'
			  AND column_name  = 'encrypted_signing_secret'
		)
	`).Scan(&exists)
	return exists
}
