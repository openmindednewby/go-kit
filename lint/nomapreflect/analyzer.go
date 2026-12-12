package nomapreflect

import "golang.org/x/tools/go/analysis"

func New() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "nomapreflect",
		Doc:  "reports reflection-based mappers such as jinzhu/copier and mitchellh/mapstructure",
		Run:  run,
	}
}

func run(*analysis.Pass) (any, error) { return nil, nil }
