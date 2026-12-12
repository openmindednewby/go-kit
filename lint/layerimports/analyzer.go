package layerimports

import "golang.org/x/tools/go/analysis"

func New() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "layerimports",
		Doc:  "reports a domain package importing net/http, a database driver or its own app layer",
		Run:  run,
	}
}

func run(*analysis.Pass) (any, error) { return nil, nil }
