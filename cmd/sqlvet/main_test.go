package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const ledgerQuery = "SELECT sum(amount) FROM finora.entries JOIN finora.holds ON holds.id = entries.hold_id;\n"

func writeTree(t *testing.T, config string, sql string) string {
	t.Helper()
	dir := t.TempDir()
	if config != "" {
		if err := os.WriteFile(filepath.Join(dir, configName), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "q.sql"), []byte(sql), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRun_WithListedTenantlessTables_ReportsNothing(t *testing.T) {
	config := "tenantless:\n  - table: finora.entries\n    reason: ledger rows belong to the single operator\n  - table: finora.holds\n    reason: holds belong to the single operator\n"
	dir := writeTree(t, config, ledgerQuery)
	var out bytes.Buffer

	code := run([]string{"-config", filepath.Join(dir, configName), dir}, &out)

	if code != 0 || out.Len() != 0 {
		t.Fatalf("code = %d out = %q; want 0 and no findings", code, out.String())
	}
}

func TestRun_WithOneTableUnlisted_ReportsTenantPredicate(t *testing.T) {
	config := "tenantless:\n  - table: finora.entries\n    reason: ledger rows belong to the single operator\n"
	dir := writeTree(t, config, ledgerQuery)
	var out bytes.Buffer

	code := run([]string{"-config", filepath.Join(dir, configName), dir}, &out)

	if code != 1 || !strings.Contains(out.String(), "q.sql:1: tenantpredicate") {
		t.Fatalf("code = %d out = %q; want 1 and a tenantpredicate finding at q.sql:1", code, out.String())
	}
}

func TestRun_WithoutConfig_ReportsTenantPredicate(t *testing.T) {
	dir := writeTree(t, "", ledgerQuery)
	var out bytes.Buffer

	code := run([]string{"-config", filepath.Join(dir, configName), dir}, &out)

	if code != 1 || !strings.Contains(out.String(), "tenantpredicate") {
		t.Fatalf("code = %d out = %q; want 1 and a tenantpredicate finding", code, out.String())
	}
}

func TestRun_WithEntryWithoutReason_FailsConfig(t *testing.T) {
	config := "tenantless:\n  - table: finora.entries\n"
	dir := writeTree(t, config, ledgerQuery)
	var out bytes.Buffer

	code := run([]string{"-config", filepath.Join(dir, configName), dir}, &out)

	if code != 2 || !strings.Contains(out.String(), "finora.entries") || !strings.Contains(out.String(), "reason") {
		t.Fatalf("code = %d out = %q; want 2 naming finora.entries and the missing reason", code, out.String())
	}
}

func TestRun_WithUnknownConfigField_FailsConfig(t *testing.T) {
	config := "tenantles:\n  - table: finora.entries\n    reason: typo in the key\n"
	dir := writeTree(t, config, ledgerQuery)
	var out bytes.Buffer

	code := run([]string{"-config", filepath.Join(dir, configName), dir}, &out)

	if code != 2 {
		t.Fatalf("code = %d out = %q; want 2 for an unknown config key", code, out.String())
	}
}
