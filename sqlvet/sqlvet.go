package sqlvet

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
)

var (
	statement   = regexp.MustCompile(`(?is)^\s*(SELECT|WITH|INSERT|UPDATE|DELETE)\b`)
	tableRef    = regexp.MustCompile(`(?i)\b(FROM|UPDATE|INTO|JOIN)\s+[a-z_"]`)
	tenantRef   = regexp.MustCompile(`(?i)\btenant_id\b`)
	lineComment = regexp.MustCompile(`--[^\n]*`)
)

type Finding struct {
	File string
	Line int
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: tenantpredicate: query reads or writes a table without a tenant_id predicate", f.File, f.Line)
}

func Unscoped(query string) bool {
	q := lineComment.ReplaceAllString(query, "")
	return statement.MatchString(q) && tableRef.MatchString(q) && !tenantRef.MatchString(q)
}

func CheckSQL(name string, src []byte) []Finding {
	var findings []Finding
	line := 1
	for stmt := range strings.SplitSeq(string(src), ";") {
		start := line + leadingNewlines(stmt)
		if Unscoped(stmt) {
			findings = append(findings, Finding{File: name, Line: start})
		}
		line += strings.Count(stmt, "\n")
	}
	return findings
}

func CheckGo(name string, src []byte) ([]Finding, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("sqlvet: parse %s: %w", name, err)
	}
	consts := fileConsts(file)
	var findings []Finding
	ast.Inspect(file, func(n ast.Node) bool {
		expr, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		if _, isIdent := expr.(*ast.Ident); isIdent {
			return true
		}
		value, folded := fold(expr, consts)
		if !folded {
			return true
		}
		if Unscoped(value) {
			findings = append(findings, Finding{File: name, Line: fset.Position(expr.Pos()).Line})
		}
		return false
	})
	return findings, nil
}

func leadingNewlines(stmt string) int {
	trimmed := strings.TrimLeft(stmt, " \t\r\n")
	head := stmt[:len(stmt)-len(trimmed)]
	for strings.HasPrefix(trimmed, "--") {
		end := strings.Index(trimmed, "\n")
		if end < 0 {
			break
		}
		rest := strings.TrimLeft(trimmed[end:], " \t\r\n")
		head += trimmed[:len(trimmed)-len(rest)]
		trimmed = rest
	}
	return strings.Count(head, "\n")
}

func fileConsts(file *ast.File) map[string]string {
	consts := map[string]string{}
	for changed := true; changed; {
		changed = false
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, ident := range spec.Names {
				if _, done := consts[ident.Name]; done || i >= len(spec.Values) {
					continue
				}
				if value, folded := fold(spec.Values[i], consts); folded {
					consts[ident.Name] = value
					changed = true
				}
			}
			return true
		})
	}
	return consts
}

func fold(expr ast.Expr, consts map[string]string) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(e.Value)
		return value, err == nil
	case *ast.Ident:
		value, ok := consts[e.Name]
		return value, ok
	case *ast.ParenExpr:
		return fold(e.X, consts)
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		left, okLeft := fold(e.X, consts)
		right, okRight := fold(e.Y, consts)
		return left + right, okLeft && okRight
	default:
		return "", false
	}
}
