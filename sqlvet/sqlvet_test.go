package sqlvet_test

import (
	"strings"
	"testing"

	"github.com/openmindednewby/go-kit/sqlvet"
)

func TestCheckSQL_WithQueryWithoutTenant_ReportsTenantPredicate(t *testing.T) {
	src := "-- name: List :many\nSELECT id FROM s.items\nWHERE user_sub = $1;\n"

	findings := sqlvet.CheckSQL("q.sql", []byte(src))

	if len(findings) != 1 || findings[0].Line != 2 || !strings.Contains(findings[0].String(), "tenantpredicate") {
		t.Fatalf("findings = %v; want one tenantpredicate at line 2", findings)
	}
}

func TestCheckSQL_WithTenantPredicate_ReportsNothing(t *testing.T) {
	src := "SELECT id FROM s.items WHERE tenant_id = $1;\nSELECT 1;\n"

	findings := sqlvet.CheckSQL("q.sql", []byte(src))

	if len(findings) != 0 {
		t.Fatalf("findings = %v; want none", findings)
	}
}

func TestCheckGo_WithConcatenatedQueryWithoutTenant_ReportsLine(t *testing.T) {
	src := "package infra\n\nconst cols = `id`\n\nconst q = `SELECT ` + cols +\n\t` FROM s.items WHERE user_sub = $1`\n"

	findings, err := sqlvet.CheckGo("r.go", []byte(src))

	if err != nil || len(findings) != 1 || findings[0].Line != 5 {
		t.Fatalf("findings = %v, err = %v; want one at line 5", findings, err)
	}
}

func TestCheckGo_WithConcatenatedQueryWithTenant_ReportsNothing(t *testing.T) {
	src := "package infra\n\nconst cols = `id`\n\nconst q = `SELECT ` + cols + ` FROM s.items WHERE tenant_id = $1`\n"

	findings, err := sqlvet.CheckGo("r.go", []byte(src))

	if err != nil || len(findings) != 0 {
		t.Fatalf("findings = %v, err = %v; want none", findings, err)
	}
}
