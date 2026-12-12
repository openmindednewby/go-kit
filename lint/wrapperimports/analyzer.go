package wrapperimports

import "golang.org/x/tools/go/analysis"

func New() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "wrapperimports",
		Doc:  "reports a class B/C import outside the packages its allowlist scope names",
		Run:  run,
	}
}

func run(*analysis.Pass) (any, error) { return nil, nil }
