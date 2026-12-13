package sqlvet

import (
	"path/filepath"
	"strings"
)

// Module maps a source directory, slash-separated, to the database schema its queries own.
type Module struct {
	Dir    string
	Schema string
}

// ModuleChecker reports a query in one module's directory that names a table in another module's schema.
type ModuleChecker struct {
	modules []Module
	schemas map[string]bool
}

// NewModuleChecker returns a ModuleChecker for the given module directories and their schemas.
func NewModuleChecker(modules []Module) ModuleChecker {
	schemas := make(map[string]bool, len(modules))
	for _, m := range modules {
		schemas[strings.ToLower(m.Schema)] = true
	}
	return ModuleChecker{modules: modules, schemas: schemas}
}

func (c ModuleChecker) CheckSQL(name string, src []byte) []Finding {
	own, ok := c.ownSchema(name)
	if !ok {
		return nil
	}
	return scanSQL(name, src, RuleCrossModule, func(q string) bool { return c.foreign(own, q) })
}

func (c ModuleChecker) CheckGo(name string, src []byte) ([]Finding, error) {
	own, ok := c.ownSchema(name)
	if !ok {
		return nil, nil
	}
	return scanGo(name, src, RuleCrossModule, func(q string) bool { return c.foreign(own, q) })
}

func (c ModuleChecker) ownSchema(name string) (string, bool) {
	path := "/" + strings.TrimPrefix(filepath.ToSlash(name), "./")
	best := ""
	schema := ""
	for _, m := range c.modules {
		dir := "/" + strings.Trim(strings.TrimPrefix(filepath.ToSlash(m.Dir), "./"), "/") + "/"
		if strings.Contains(path, dir) && len(dir) > len(best) {
			best = dir
			schema = strings.ToLower(m.Schema)
		}
	}
	return schema, best != ""
}

func (c ModuleChecker) foreign(own, query string) bool {
	q := lineComment.ReplaceAllString(query, "")
	if !statement.MatchString(q) {
		return false
	}
	for _, table := range tableRef.FindAllStringSubmatch(q, -1) {
		schema, _, qualified := strings.Cut(normalizeTable(table[1]), ".")
		if qualified && schema != own && c.schemas[schema] {
			return true
		}
	}
	return false
}
