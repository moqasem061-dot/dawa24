package integration_test

import (
	"context"
	"sort"
	"strings"
	"testing"
)

// rlsAllowlist names the tables with an organization_id column that are allowed
// to lack tenant row-level security, and why. A table is added here only by a
// reviewed decision; the list is what keeps the next unprotected table from
// slipping in unnoticed (audit M4, M5).
var rlsAllowlist = map[string]string{
	// System-only by design: they are reached only through AsSystem code
	// (assistant, Telegram and WhatsApp linking) and never by a tenant session.
	"assistant.exports":         "system-only: export files are fetched by token, not by tenant",
	"assistant.pending_actions": "system-only: assistant confirmations",
	"telegram.link_tokens":      "system-only: one-time linking tokens",
	"whatsapp.link_tokens":      "system-only: one-time linking tokens",
	// Known gap, deliberately left: about thirty call sites mix request-tenant
	// and AsSystem contexts. A policy needs verifying against a database before
	// it is added (migration 274 notes the reason). Remove this entry with the
	// migration that fixes it.
	"platform.import_runs": "pending: policy must be verified against a real database first (audit M5)",
}

// TestEveryTenantTableHasForcedRLSAndNoOpenPolicy fails when a table with an
// organization_id column lacks row-level security, lacks FORCE, or carries a
// policy whose condition is simply true (which, policies being OR-ed, voids the
// others).
func TestEveryTenantTableHasForcedRLSAndNoOpenPolicy(t *testing.T) {
	db := connectTestDB(t)
	if db == nil {
		return
	}
	ctx := context.Background()

	rows, err := db.Pool().Query(ctx, `
		SELECT n.nspname || '.' || c.relname,
		       c.relrowsecurity,
		       c.relforcerowsecurity,
		       COALESCE((SELECT array_agg(p.polname ORDER BY p.polname)
		                   FROM pg_policy p
		                  WHERE p.polrelid = c.oid
		                    AND (pg_get_expr(p.polqual, p.polrelid) = 'true'
		                         OR pg_get_expr(p.polwithcheck, p.polrelid) = 'true')), '{}')
		  FROM pg_class c
		  JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE c.relkind IN ('r', 'p')
		   AND n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
		   AND EXISTS (SELECT 1 FROM pg_attribute a
		                WHERE a.attrelid = c.oid AND a.attname = 'organization_id'
		                  AND a.attnum > 0 AND NOT a.attisdropped)
		 ORDER BY 1`)
	if err != nil {
		t.Fatalf("read catalogue: %v", err)
	}
	defer rows.Close()

	var problems []string
	for rows.Next() {
		var name string
		var enabled, forced bool
		var open []string
		if err := rows.Scan(&name, &enabled, &forced, &open); err != nil {
			t.Fatal(err)
		}
		if _, ok := rlsAllowlist[name]; ok {
			continue
		}
		switch {
		case !enabled:
			problems = append(problems, name+": row-level security is not enabled")
		case !forced:
			problems = append(problems, name+": row-level security is not FORCEd")
		}
		if len(open) > 0 {
			problems = append(problems, name+": policy with a true condition: "+strings.Join(open, ", "))
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		t.Fatalf("tenant tables without proper RLS (add a tenant_visible policy, or an allowlist entry with a reason):\n  %s",
			strings.Join(problems, "\n  "))
	}
}

// An allowlist entry for a table that no longer exists or no longer needs it is
// noise that hides the next real gap, so entries are checked too.
func TestRLSAllowlistEntriesStillApply(t *testing.T) {
	db := connectTestDB(t)
	if db == nil {
		return
	}
	for name := range rlsAllowlist {
		var exists, protected bool
		err := db.Pool().QueryRow(context.Background(), `
			SELECT true, c.relrowsecurity AND c.relforcerowsecurity
			  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			 WHERE n.nspname || '.' || c.relname = $1`, name).Scan(&exists, &protected)
		if err != nil {
			t.Logf("allowlisted table %s does not exist here; remove it from the allowlist if it was dropped", name)
			continue
		}
		if protected && !strings.HasPrefix(rlsAllowlist[name], "system-only") {
			t.Errorf("%s now has forced RLS; remove it from the allowlist", name)
		}
	}
}
