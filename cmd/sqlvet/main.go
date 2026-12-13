package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/openmindednewby/go-kit/sqlvet"
)

var skipDirs = map[string]bool{"vendor": true, "testdata": true, "migrations": true, "node_modules": true}

func main() {
	roots := os.Args[1:]
	if len(roots) == 0 {
		roots = []string{"."}
	}
	var findings []sqlvet.Finding
	for _, root := range roots {
		found, err := walk(root)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		findings = append(findings, found...)
	}
	for _, f := range findings {
		fmt.Println(f.String())
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
}

func walk(root string) ([]sqlvet.Finding, error) {
	var findings []sqlvet.Finding
	err := filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		base := d.Name()
		if d.IsDir() {
			if name != root && (skipDirs[base] || strings.HasPrefix(base, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		found, err := checkFile(name, base)
		findings = append(findings, found...)
		return err
	})
	return findings, err
}

func checkFile(name, base string) ([]sqlvet.Finding, error) {
	isSQL := strings.HasSuffix(base, ".sql")
	isGo := strings.HasSuffix(base, ".go") && !strings.HasSuffix(base, "_test.go")
	if !isSQL && !isGo {
		return nil, nil
	}
	src, err := os.ReadFile(filepath.Clean(name))
	if err != nil {
		return nil, fmt.Errorf("sqlvet: read %s: %w", name, err)
	}
	if isSQL {
		return sqlvet.CheckSQL(filepath.ToSlash(name), src), nil
	}
	return sqlvet.CheckGo(filepath.ToSlash(name), src)
}
