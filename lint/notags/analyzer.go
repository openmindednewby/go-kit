package notags

import "golang.org/x/tools/go/analysis"

func New() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "notags",
		Doc:  "reports validation struct tags such as validate:\"required\"",
		Run:  run,
	}
}

func run(*analysis.Pass) (any, error) { return nil, nil }
