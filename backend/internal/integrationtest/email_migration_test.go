package integrationtest

import (
	"context"
	"strings"
	"testing"

	"streampass/backend/internal/infrastructure/postgres"
)

func TestEmailMigrationPreservesConflictingLegacyAccounts(t *testing.T) {
	db := StartPostgres(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `
		DROP INDEX users_normalized_email_uidx;
		DELETE FROM schema_migrations WHERE filename = '0019_normalized_email.up.sql';
		INSERT INTO users (id, email, password_hash, created_at, updated_at) VALUES
			('legacy-1', 'user@example.test', 'mock', now(), now()),
			('legacy-2', 'User@example.test', 'mock', now(), now());
	`); err != nil {
		t.Fatal(err)
	}
	if err := postgres.Migrate(ctx, db); err == nil || !strings.Contains(err.Error(), "duplicate email groups") {
		t.Fatalf("expected a safe duplicate guard, got %v", err)
	}
	var rows int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("expected both legacy accounts to remain: count=%d, error=%v", rows, err)
	}
}
