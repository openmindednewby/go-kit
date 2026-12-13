package thin

import (
	"bytes"
	"fmt"
	"regexp"
)

var (
	layout    = regexp.MustCompile(`^(cmd|api)(/.*)?$|^internal/[^/]+/(domain|app|infra|web)(/.*)?$`)
	generated = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)
)

type Listed struct {
	Rel            string
	OwnLines       int
	GeneratedLines int
	KitImports     []string
}

type Package struct {
	Path           string   `json:"path"`
	OwnLines       int      `json:"own_lines"`
	GeneratedLines int      `json:"generated_lines"`
	KitLines       int      `json:"kit_lines"`
	KitImports     []string `json:"kit_imports"`
}

type Report struct {
	Module         string    `json:"module"`
	Packages       []Package `json:"packages"`
	OwnLines       int       `json:"own_lines"`
	GeneratedLines int       `json:"generated_lines"`
	KitLines       int       `json:"kit_lines"`
	Violations     []string  `json:"violations"`
}

func Allowed(rel string) bool { return layout.MatchString(rel) }

func CountFile(src []byte) (int, bool) {
	lines := 0
	for line := range bytes.SplitSeq(src, []byte("\n")) {
		if len(bytes.TrimSpace(line)) > 0 {
			lines++
		}
	}
	return lines, generated.Match(src)
}

func Build(module string, pkgs []Listed, kit map[string]int) Report {
	report := Report{Module: module, Packages: []Package{}, Violations: []string{}}
	kitSeen := map[string]bool{}
	for _, p := range pkgs {
		pkg := Package{Path: p.Rel, OwnLines: p.OwnLines, GeneratedLines: p.GeneratedLines, KitImports: p.KitImports}
		for _, imp := range p.KitImports {
			pkg.KitLines += kit[imp]
			if !kitSeen[imp] {
				kitSeen[imp] = true
				report.KitLines += kit[imp]
			}
		}
		report.Packages = append(report.Packages, pkg)
		report.OwnLines += p.OwnLines
		report.GeneratedLines += p.GeneratedLines
		if !Allowed(p.Rel) {
			report.Violations = append(report.Violations, fmt.Sprintf(
				"thinservice: %s is outside cmd/, api/, internal/<module>/{domain,app,infra,web}; generic code belongs in go-kit (THIN-SERVICE-1)", displayRel(p.Rel)))
		}
	}
	return report
}

func displayRel(rel string) string {
	if rel == "" {
		return "the module root"
	}
	return rel
}
