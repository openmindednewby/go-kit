package sqlvet_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openmindednewby/go-kit/sqlvet"
)

func kitModules() []sqlvet.Module {
	return []sqlvet.Module{
		{Dir: "ledger", Schema: "ledger"},
		{Dir: "idempotency", Schema: "platform"},
		{Dir: "inbox", Schema: "platform"},
	}
}

func TestCheckGo_WithQueryNamingAnotherModulesTable_ReportsCrossModule(t *testing.T) {
	checker := sqlvet.NewModuleChecker(kitModules())
	src := "package inbox\n\nconst q = `SELECT count(*) FROM ledger.entries WHERE account = $1`\n"

	findings, err := checker.CheckGo("inbox/peek.go", []byte(src))

	if err != nil || len(findings) != 1 || findings[0].Line != 3 || !strings.Contains(findings[0].String(), "crossmodule") {
		t.Fatalf("findings = %v, err = %v; want one crossmodule at line 3", findings, err)
	}
}

func TestCheckSQL_WithQueryNamingOwnSchemaTables_ReportsNothing(t *testing.T) {
	checker := sqlvet.NewModuleChecker(kitModules())
	src := "SELECT 1 FROM platform.inbox_events e JOIN platform.idempotency_keys k ON k.idem_key = e.event_id;\n"

	findings := checker.CheckSQL("inbox/q.sql", []byte(src))

	if len(findings) != 0 {
		t.Fatalf("findings = %v; want none, both tables are in the inbox module's schema", findings)
	}
}

func TestCheckSQL_WithFileOutsideEveryModule_ReportsNothing(t *testing.T) {
	checker := sqlvet.NewModuleChecker(kitModules())

	findings := checker.CheckSQL("tools/q.sql", []byte("SELECT 1 FROM ledger.entries;\n"))

	if len(findings) != 0 {
		t.Fatalf("findings = %v; want none for a file no module owns", findings)
	}
}

func TestCheckGo_WithKitModuleSources_ReportsNoCrossModuleTable(t *testing.T) {
	checker := sqlvet.NewModuleChecker(kitModules())
	var findings []sqlvet.Finding

	for _, module := range kitModules() {
		findings = append(findings, checkModuleSources(t, checker, module.Dir)...)
	}

	if len(findings) != 0 {
		t.Fatalf("findings = %v; want none, a kit module queries only its own schema", findings)
	}
}

func checkModuleSources(t *testing.T, checker sqlvet.ModuleChecker, dir string) []sqlvet.Finding {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", dir, "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("glob %s: %v, %d files; want the module sources", dir, err, len(files))
	}
	var findings []sqlvet.Finding
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(filepath.Clean(file))
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		found, err := checker.CheckGo(dir+"/"+filepath.Base(file), src)
		if err != nil {
			t.Fatalf("check %s: %v", file, err)
		}
		findings = append(findings, found...)
	}
	return findings
}
