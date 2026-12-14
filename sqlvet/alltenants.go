package sqlvet

import (
	"go/ast"
	"strings"
)

const allTenantsName = "AllTenants"

// AllTenants marks a query that reads or writes every tenant on purpose; sqlvet skips its tenant check when reason is non-empty.
func AllTenants(reason, query string) string {
	_ = reason
	return query
}

func allTenantsMarker(expr ast.Expr, consts map[string]string) (marked, reasoned bool) {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 2 || calleeName(call.Fun) != allTenantsName {
		return false, false
	}
	reason, folded := fold(call.Args[0], consts)
	return true, folded && strings.TrimSpace(reason) != ""
}

func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	default:
		return ""
	}
}
