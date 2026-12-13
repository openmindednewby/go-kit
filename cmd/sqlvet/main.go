package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/openmindednewby/go-kit/sqlvet"
)

var skipDirs = map[string]bool{"vendor": true, "testdata": true, "migrations": true, "node_modules": true}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}

func run(args []string, out io.Writer) int {
	flags := flag.NewFlagSet("sqlvet", flag.ContinueOnError)
	flags.SetOutput(out)
	configPath := flags.String("config", configName, "YAML file listing tenantless tables, each with a reason")
	if err := flags.Parse(args); err != nil {
		return exitConfig
	}
	tenantless, modules, err := loadConfig(*configPath)
	if err != nil {
		_, _ = fmt.Fprintln(out, err)
		return exitConfig
	}
	checker := checkers{sqlvet.NewChecker(tenantless), sqlvet.NewModuleChecker(modules)}
	roots := flags.Args()
	if len(roots) == 0 {
		roots = []string{"."}
	}
	var findings []sqlvet.Finding
	for _, root := range roots {
		found, err := walk(checker, root)
		if err != nil {
			_, _ = fmt.Fprintln(out, err)
			return exitConfig
		}
		findings = append(findings, found...)
	}
	for _, f := range findings {
		_, _ = fmt.Fprintln(out, f.String())
	}
	if len(findings) > 0 {
		return exitFindings
	}
	return 0
}

func walk(checker fileChecker, root string) ([]sqlvet.Finding, error) {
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
		found, err := checkFile(checker, name, base)
		findings = append(findings, found...)
		return err
	})
	return findings, err
}

func checkFile(checker fileChecker, name, base string) ([]sqlvet.Finding, error) {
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
		return checker.CheckSQL(filepath.ToSlash(name), src), nil
	}
	return checker.CheckGo(filepath.ToSlash(name), src)
}
