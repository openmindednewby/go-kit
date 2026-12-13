package seqlog_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackage_WithoutConsumerNames_HasNoFinoraName(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	sqlFiles, _ := filepath.Glob("migrations/*.sql")
	var named []string

	for _, f := range append(files, sqlFiles...) {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		body, readErr := os.ReadFile(f)
		if readErr != nil {
			t.Fatalf("read %s: %v", f, readErr)
		}
		if strings.Contains(strings.ToLower(string(body)), "finora") {
			named = append(named, f)
		}
	}

	if len(files) == 0 || len(named) > 0 {
		t.Fatalf("source files %v name the consumer (NO-IP-LEAK-1): %v", files, named)
	}
}
