package sqlvet_test

import (
	"testing"

	"github.com/openmindednewby/go-kit/sqlvet"
)

func TestUnscoped_WithTenantOnlyInSelectList_ReportsQuery(t *testing.T) {
	query := "SELECT client_id, chain, tenant_id, user_sub FROM wallets.withdrawals WHERE client_id = $1"

	unscoped := sqlvet.Unscoped(query)

	if !unscoped {
		t.Fatalf("Unscoped(%q) = false; want true", query)
	}
}

func TestUnscoped_WithTenantOnlyInReturning_ReportsQuery(t *testing.T) {
	query := "UPDATE s.items SET name = $2 WHERE id = $1 RETURNING tenant_id"

	unscoped := sqlvet.Unscoped(query)

	if !unscoped {
		t.Fatalf("Unscoped(%q) = false; want true", query)
	}
}

func TestUnscoped_WithTenantOnlyInSubquerySelectList_ReportsQuery(t *testing.T) {
	query := "SELECT id FROM s.items WHERE owner IN (SELECT tenant_id FROM s.owners)"

	unscoped := sqlvet.Unscoped(query)

	if !unscoped {
		t.Fatalf("Unscoped(%q) = false; want true", query)
	}
}

func TestUnscoped_WithTenantOnlyInConflictTarget_ReportsQuery(t *testing.T) {
	query := "INSERT INTO s.items (id) SELECT id FROM s.drafts ON CONFLICT (tenant_id, id) DO NOTHING"

	unscoped := sqlvet.Unscoped(query)

	if !unscoped {
		t.Fatalf("Unscoped(%q) = false; want true", query)
	}
}

func TestUnscoped_WithTenantInJoinOn_PassesQuery(t *testing.T) {
	query := "SELECT i.id FROM s.items i JOIN s.owners o ON o.tenant_id = i.tenant_id AND o.id = i.owner WHERE i.id = $1"

	unscoped := sqlvet.Unscoped(query)

	if unscoped {
		t.Fatalf("Unscoped(%q) = true; want false", query)
	}
}

func TestUnscoped_WithTenantInWhereAfterAnd_PassesQuery(t *testing.T) {
	query := "SELECT id FROM s.items WHERE id = $1 AND s.items.tenant_id = $2"

	unscoped := sqlvet.Unscoped(query)

	if unscoped {
		t.Fatalf("Unscoped(%q) = true; want false", query)
	}
}

func TestUnscoped_WithTenantInInsertTargetColumns_PassesQuery(t *testing.T) {
	query := "INSERT INTO s.items (id, tenant_id, name) VALUES ($1, $2, $3)"

	unscoped := sqlvet.Unscoped(query)

	if unscoped {
		t.Fatalf("Unscoped(%q) = true; want false", query)
	}
}
