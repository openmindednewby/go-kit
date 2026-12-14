package sqlvet

import (
	"regexp"
	"strings"
)

var (
	word          = regexp.MustCompile(`(?i)[a-z_][a-z0-9_$]*`)
	insertColumns = regexp.MustCompile(`(?is)\bINTO\s+[a-z0-9_$."]+\s*\(([^)]*)\)`)
	tenantColumn  = regexp.MustCompile(`(?i)\btenant_id\b`)
)

var predicateOpeners = map[string]bool{"WHERE": true, "USING": true, "HAVING": true, "ON": true}

var predicateClosers = map[string]bool{
	"SELECT": true, "RETURNING": true, "ORDER": true, "GROUP": true, "LIMIT": true,
	"SET": true, "VALUES": true, "JOIN": true, "CONFLICT": true, "WINDOW": true,
}

func tenantScoped(query string) bool {
	for _, columns := range insertColumns.FindAllStringSubmatch(query, -1) {
		if tenantColumn.MatchString(columns[1]) {
			return true
		}
	}
	inPredicate := false
	for _, token := range word.FindAllString(query, -1) {
		keyword := strings.ToUpper(token)
		switch {
		case predicateOpeners[keyword]:
			inPredicate = true
		case predicateClosers[keyword]:
			inPredicate = false
		case inPredicate && strings.EqualFold(token, "tenant_id"):
			return true
		}
	}
	return false
}
