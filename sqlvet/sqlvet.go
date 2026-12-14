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
	tableRef    = regexp.MustCompile(`(?i)\b(?:FROM|UPDATE|INTO|JOIN)\s+("?[a-z_][a-z0-9_$]*"?(?:\s*\.\s*"?[a-z_][a-z0-9_$]*"?)?)`)
	tenantRef   = regexp.MustCompile(`(?i)\btenant_id\b`)
	lineComment = regexp.MustCompile(`--[^\n]*`)
)

const (
	RuleTenantPredicate = "tenantpredicate"
	RuleCrossModule     = "crossmodule"
	RuleAllTenants      = "alltenants"
)

type Finding struct {
	File string
	Line int
	Rule string
}

func (f Finding) String() string {
	if f.Rule == RuleCrossModule {
		return fmt.Sprintf("%s:%d: crossmodule: query names a table in another module's schema", f.File, f.Line)
	}
	if f.Rule == RuleAllTenants {
		return fmt.Sprintf("%s:%d: alltenants: AllTenants marker needs a non-empty constant reason", f.File, f.Line)
	}
	return fmt.Sprintf("%s:%d: tenantpredicate: query reads or writes a table without a tenant_id predicate", f.File, f.Line)
}

// Checker reports queries without a tenant_id predicate unless every table they touch is listed as tenantless.
type Checker struct {
	tenantless map[string]bool
}

// NewChecker returns a Checker that passes queries touching only the given schema-qualified tenantless tables.
func NewChecker(tenantless []string) Checker {
	set := make(map[string]bool, len(tenantless))
	for _, table := range tenantless {
		set[normalizeTable(table)] = true
	}
	return Checker{tenantless: set}
}

func Unscoped(query string) bool { return Checker{}.Unscoped(query) }

func CheckSQL(name string, src []byte) []Finding { return Checker{}.CheckSQL(name, src) }

func CheckGo(name string, src []byte) ([]Finding, error) { return Checker{}.CheckGo(name, src) }

func (c Checker) Unscoped(query string) bool {
	q := lineComment.ReplaceAllString(query, "")
	if !statement.MatchString(q) || tenantRef.MatchString(q) {
		return false
	}
	tables := tableRef.FindAllStringSubmatch(q, -1)
	for _, table := range tables {
		if !c.tenantless[normalizeTable(table[1])] {
			return true
		}
	}
	return false
}

func (c Checker) CheckSQL(name string, src []byte) []Finding {
	return scanSQL(name, src, RuleTenantPredicate, c.Unscoped)
}

func (c Checker) CheckGo(name string, src []byte) ([]Finding, error) {
	return scanGo(name, src, RuleTenantPredicate, c.Unscoped)
}

func scanSQL(name string, src []byte, rule string, flagged func(string) bool) []Finding {
	var findings []Finding
	line := 1
	for stmt := range strings.SplitSeq(string(src), ";") {
		start := line + leadingNewlines(stmt)
		if flagged(stmt) {
			findings = append(findings, Finding{File: name, Line: start, Rule: rule})
		}
		line += strings.Count(stmt, "\n")
	}
	return findings
}

func scanGo(name string, src []byte, rule string, flagged func(string) bool) ([]Finding, error) {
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
		if marked, reasoned := allTenantsMarker(expr, consts); marked && rule == RuleTenantPredicate {
			if !reasoned {
				findings = append(findings, Finding{File: name, Line: fset.Position(expr.Pos()).Line, Rule: RuleAllTenants})
			}
			return false
		}
		value, folded := fold(expr, consts)
		if !folded {
			return true
		}
		if flagged(value) {
			findings = append(findings, Finding{File: name, Line: fset.Position(expr.Pos()).Line, Rule: rule})
		}
		return false
	})
	return findings, nil
}

func normalizeTable(name string) string {
	return strings.ToLower(strings.NewReplacer(`"`, "", " ", "", "\t", "", "\n", "").Replace(name))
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
