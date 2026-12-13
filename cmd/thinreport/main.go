package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/openmindednewby/go-kit/thin"
)

const kitModule = "github.com/openmindednewby/go-kit"

type listedPackage struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	Imports    []string
	Module     *struct{ Path, Dir string }
}

func main() {
	out := flag.String("o", "thin-report.json", "report file")
	flag.Parse()
	if err := run(*out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(out string) error {
	own, err := goList("./...")
	if err != nil || len(own) == 0 || own[0].Module == nil {
		return errors.Join(errors.New("thinreport: go list ./... found no module packages"), err)
	}
	listed, kitPaths, err := describe(own)
	if err != nil {
		return err
	}
	kit, err := kitLines(kitPaths)
	if err != nil {
		return err
	}
	report := thin.Build(own[0].Module.Path, listed, kit)
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("thinreport: encode: %w", err)
	}
	if err := os.WriteFile(out, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("thinreport: write %s: %w", out, err)
	}
	fmt.Printf("thinreport: own %d, generated %d, go-kit %d lines over %d packages -> %s\n",
		report.OwnLines, report.GeneratedLines, report.KitLines, len(report.Packages), out)
	if len(report.Violations) > 0 {
		return errors.New(strings.Join(report.Violations, "\n"))
	}
	return nil
}

func describe(own []listedPackage) ([]thin.Listed, []string, error) {
	var listed []thin.Listed
	kitSeen := map[string]bool{}
	var kitPaths []string
	for _, p := range own {
		rel, err := filepath.Rel(p.Module.Dir, p.Dir)
		if err != nil {
			return nil, nil, fmt.Errorf("thinreport: %s: %w", p.ImportPath, err)
		}
		item := thin.Listed{Rel: strings.TrimPrefix(filepath.ToSlash(rel), ".")}
		for _, f := range p.GoFiles {
			lines, generated, err := countPath(filepath.Join(p.Dir, f))
			if err != nil {
				return nil, nil, err
			}
			if generated {
				item.GeneratedLines += lines
			} else {
				item.OwnLines += lines
			}
		}
		for _, imp := range p.Imports {
			if strings.HasPrefix(imp, kitModule+"/") {
				item.KitImports = append(item.KitImports, imp)
				if !kitSeen[imp] {
					kitSeen[imp] = true
					kitPaths = append(kitPaths, imp)
				}
			}
		}
		listed = append(listed, item)
	}
	return listed, kitPaths, nil
}

func kitLines(paths []string) (map[string]int, error) {
	lines := map[string]int{}
	if len(paths) == 0 {
		return lines, nil
	}
	pkgs, err := goList(paths...)
	if err != nil {
		return nil, err
	}
	for _, p := range pkgs {
		for _, f := range p.GoFiles {
			n, _, err := countPath(filepath.Join(p.Dir, f))
			if err != nil {
				return nil, err
			}
			lines[p.ImportPath] += n
		}
	}
	return lines, nil
}

func countPath(name string) (int, bool, error) {
	src, err := os.ReadFile(filepath.Clean(name))
	if err != nil {
		return 0, false, fmt.Errorf("thinreport: read %s: %w", name, err)
	}
	lines, generated := thin.CountFile(src)
	return lines, generated, nil
}

func goList(patterns ...string) ([]listedPackage, error) {
	cmd := exec.Command("go", append([]string{"list", "-json"}, patterns...)...)
	cmd.Stderr = os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("thinreport: go list %v: %w", patterns, err)
	}
	var pkgs []listedPackage
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	for {
		var p listedPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return pkgs, nil
		} else if err != nil {
			return nil, fmt.Errorf("thinreport: decode go list: %w", err)
		}
		pkgs = append(pkgs, p)
	}
}
