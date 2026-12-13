package scaffold_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openmindednewby/go-kit/scaffold"
)

func TestGenerate_WithOptions_WritesLayoutWithNames(t *testing.T) {
	dir := t.TempDir()
	opts := scaffold.Options{Module: "example.com/ledger", Service: "ledger-api", Feature: "entries", KitVersion: "v1.2.3", Dir: dir}

	err := scaffold.Generate(opts)

	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for _, rel := range []string{"cmd/ledger-api/main.go", "internal/entries/domain/name.go", "internal/entries/app/service.go", "internal/entries/infra/migrations.go", "internal/entries/web/router.go", "Makefile", ".golangci.yml"} {
		if _, statErr := os.Stat(filepath.Join(dir, rel)); statErr != nil {
			t.Errorf("missing %s: %v", rel, statErr)
		}
	}
	mod, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	if !strings.Contains(string(mod), "module example.com/ledger") || !strings.Contains(string(mod), "go-kit v1.2.3") {
		t.Fatalf("go.mod = %s; want module and kit version", mod)
	}
}

func TestGenerate_WithExistingNonEmptyDir_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := scaffold.Generate(scaffold.Options{Module: "example.com/x", Service: "x", Feature: "y", KitVersion: "v0.0.1", Dir: dir})

	if err == nil {
		t.Fatal("Generate into a non-empty dir: want error")
	}
}
