package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_WithModulesConfigAndForeignTable_ReportsCrossModule(t *testing.T) {
	dir := t.TempDir()
	config := "modules:\n  - dir: orders\n    schema: orders\n  - dir: billing\n    schema: billing\n"
	if err := os.WriteFile(filepath.Join(dir, configName), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "orders"), 0o750); err != nil {
		t.Fatal(err)
	}
	query := "SELECT id FROM billing.invoices WHERE tenant_id = $1;\n"
	if err := os.WriteFile(filepath.Join(dir, "orders", "q.sql"), []byte(query), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer

	code := run([]string{"-config", filepath.Join(dir, configName), dir}, &out)

	if code != exitFindings || !strings.Contains(out.String(), "crossmodule") {
		t.Fatalf("code = %d out = %q; want %d and one crossmodule finding", code, out.String(), exitFindings)
	}
}
