package notags

import (
	"go/ast"
	"reflect"
	"strconv"

	"golang.org/x/tools/go/analysis"
)

var bannedKeys = []string{"validate", "binding"}

func New() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "notags",
		Doc:  "reports validation struct tags such as validate:\"required\"",
		Run:  run,
	}
}

func run(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		ast.Inspect(file, func(node ast.Node) bool {
			if structType, ok := node.(*ast.StructType); ok {
				reportFields(pass, structType.Fields)
			}
			return true
		})
	}
	return nil, nil
}

func reportFields(pass *analysis.Pass, fields *ast.FieldList) {
	for _, field := range fields.List {
		if field.Tag == nil {
			continue
		}
		tag, err := strconv.Unquote(field.Tag.Value)
		if err != nil {
			continue
		}
		for _, key := range bannedKeys {
			if _, found := reflect.StructTag(tag).Lookup(key); found {
				pass.Reportf(field.Tag.Pos(), "notags: validation tag %s on field %s", key, fieldName(field))
			}
		}
	}
}

func fieldName(field *ast.Field) string {
	if len(field.Names) == 0 {
		return "embedded"
	}
	return field.Names[0].Name
}
