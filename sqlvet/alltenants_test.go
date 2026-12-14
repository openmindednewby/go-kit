package sqlvet_test

import (
	"strings"
	"testing"

	"github.com/openmindednewby/go-kit/sqlvet"
)

func TestCheckGo_WithAllTenantsMarkerAndReason_ReportsNothing(t *testing.T) {
	src := "package jobs\n\nimport \"github.com/openmindednewby/go-kit/sqlvet\"\n\nvar q = sqlvet.AllTenants(\"sweep scans every tenant\", `SELECT id FROM s.items`)\n"

	findings, err := sqlvet.CheckGo("j.go", []byte(src))

	if err != nil || len(findings) != 0 {
		t.Fatalf("findings = %v, err = %v; want none", findings, err)
	}
}

func TestCheckGo_WithAllTenantsMarkerWithoutReason_ReportsMissingReason(t *testing.T) {
	src := "package jobs\n\nimport \"github.com/openmindednewby/go-kit/sqlvet\"\n\nvar q = sqlvet.AllTenants(\" \", `SELECT id FROM s.items`)\n"

	findings, err := sqlvet.CheckGo("j.go", []byte(src))

	if err != nil || len(findings) != 1 || findings[0].Line != 5 || !strings.Contains(findings[0].String(), "alltenants") {
		t.Fatalf("findings = %v, err = %v; want one alltenants finding at line 5", findings, err)
	}
}

func TestCheckGo_WithAllTenantsMarkerOnForeignTable_ReportsCrossModule(t *testing.T) {
	src := "package jobs\n\nimport \"github.com/openmindednewby/go-kit/sqlvet\"\n\nvar q = sqlvet.AllTenants(\"sweep scans every tenant\", `SELECT id FROM other.items`)\n"
	checker := sqlvet.NewModuleChecker([]sqlvet.Module{{Dir: "internal/jobs", Schema: "jobs"}, {Dir: "internal/other", Schema: "other"}})

	findings, err := checker.CheckGo("internal/jobs/j.go", []byte(src))

	if err != nil || len(findings) != 1 || findings[0].Rule != sqlvet.RuleCrossModule {
		t.Fatalf("findings = %v, err = %v; want one crossmodule finding", findings, err)
	}
}

func TestAllTenants_WithQuery_ReturnsQueryUnchanged(t *testing.T) {
	query := "SELECT id FROM s.items"

	got := sqlvet.AllTenants("sweep scans every tenant", query)

	if got != query {
		t.Fatalf("AllTenants = %q; want %q", got, query)
	}
}
