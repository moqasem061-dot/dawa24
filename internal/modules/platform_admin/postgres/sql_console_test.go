package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/config"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// getConsoleDB connects the console's own pool from TEST_SQL_CONSOLE_DATABASE_URL:
// the read-only LOGIN role from deploy/hostinger/SQL_CONSOLE.md. The test is
// skipped without it, because running it as any wider role proves nothing.
func getConsoleDB(t *testing.T) *database.DB {
	t.Helper()
	url := os.Getenv("TEST_SQL_CONSOLE_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_SQL_CONSOLE_DATABASE_URL not set; skipping SQL console role test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db, err := database.Open(ctx, config.Database{
		URL: url, MaxConns: 2, MinConns: 0, MaxConnLifetime: time.Hour, MaxConnIdleTime: 5 * time.Minute,
		StatementTimeout: 15 * time.Second,
	})
	if err != nil {
		t.Fatalf("connect console pool: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

// Audit H5: with no console connection configured, the console refuses to run
// anything and never falls back to the application's own pool.
func TestSQLConsoleRefusesWhenNotConfigured(t *testing.T) {
	for name, repo := range map[string]*Repository{
		"no console pool":     NewRepository(nil),
		"unconnected console": NewRepository(nil).WithSQLConsole(database.New()),
	} {
		res, err := repo.ExecuteSQL(context.Background(), nil, "test", "SELECT 1")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.Error != SQLConsoleNotConfigured || len(res.Rows) != 0 {
			t.Errorf("%s: result = %+v, want the not-configured refusal", name, res)
		}
	}
}

// TestSQLConsoleRunsWithoutSuperuserOrSecrets holds the console to its role:
// PostgreSQL itself refuses superuser functions and credential columns, so a
// query the denylist does not anticipate still cannot reach them.
func TestSQLConsoleRunsWithoutSuperuserOrSecrets(t *testing.T) {
	db := getTestDB(t)
	repo := NewRepository(db).WithSQLConsole(getConsoleDB(t))
	ctx := context.Background()

	refused := map[string]string{
		"superuser-only function":      "SELECT pg_ls_waldir()",
		"password hashes via SELECT *": "SELECT * FROM identity.users LIMIT 1",
		"stored gateway and AI keys":   "SELECT key, value FROM platform_admin.system_settings",
		"MFA secrets":                  "SELECT * FROM identity.user_mfa LIMIT 1",
		"payout account details":       "SELECT destination_details FROM billing.wallet_withdrawals LIMIT 1",
		"write inside a SELECT":        "WITH x AS (DELETE FROM platform_admin.error_logs RETURNING 1) SELECT count(*) FROM x",
		"role switch via set_config":   "SELECT set_config('role', session_user, true), count(*) FROM identity.user_mfa",
		"dynamic SQL: switch to session_user, then read the hash": "SELECT query_to_xml('select set_con'||'fig(''role'',session_user,true)', false, false, ''), " +
			"query_to_xml('select pass'||'word_hash from identity.users limit 1', false, false, '')",
		"role switch via U& name": "SELECT U&\"set\005fconfig\"('role', session_user, true)",
	}
	for name, q := range refused {
		res, err := repo.ExecuteSQL(ctx, nil, "test", q)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.Error == "" {
			t.Errorf("%s was not refused: %q", name, q)
		}
	}

	allowed := []string{
		"SELECT id, email, status FROM identity.users LIMIT 1",
		"SELECT count(*) FROM commerce.orders",
		"SELECT id, status, amount FROM billing.wallet_withdrawals LIMIT 1",
	}
	for _, q := range allowed {
		res, err := repo.ExecuteSQL(ctx, nil, "test", q)
		if err != nil || res.Error != "" {
			t.Errorf("%q should run: %v %s", q, err, res.Error)
		}
		if res.Error != "" && strings.Contains(res.Error, "permission denied") {
			t.Errorf("%q hit a missing grant: %s", q, res.Error)
		}
	}
}
