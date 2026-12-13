package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/openmindednewby/go-kit/sqlvet"
	"go.yaml.in/yaml/v3"
)

const (
	configName   = ".sqlvet.yml"
	exitFindings = 1
	exitConfig   = 2
)

type tenantlessTable struct {
	Table  string `yaml:"table"`
	Reason string `yaml:"reason"`
}

type moduleSchema struct {
	Dir    string `yaml:"dir"`
	Schema string `yaml:"schema"`
}

type config struct {
	Tenantless []tenantlessTable `yaml:"tenantless"`
	Modules    []moduleSchema    `yaml:"modules"`
}

func loadConfig(path string) ([]string, []sqlvet.Module, error) {
	src, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("sqlvet: read %s: %w", path, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(src))
	decoder.KnownFields(true)
	var cfg config
	if err := decoder.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, nil, fmt.Errorf("sqlvet: parse %s: %w", path, err)
	}
	tables := make([]string, 0, len(cfg.Tenantless))
	for _, entry := range cfg.Tenantless {
		if strings.TrimSpace(entry.Table) == "" || strings.TrimSpace(entry.Reason) == "" {
			return nil, nil, fmt.Errorf("sqlvet: %s: tenantless table %q needs a table name and a reason", path, entry.Table)
		}
		tables = append(tables, entry.Table)
	}
	modules := make([]sqlvet.Module, 0, len(cfg.Modules))
	for _, entry := range cfg.Modules {
		if strings.TrimSpace(entry.Dir) == "" || strings.TrimSpace(entry.Schema) == "" {
			return nil, nil, fmt.Errorf("sqlvet: %s: module %q needs a dir and a schema", path, entry.Dir)
		}
		modules = append(modules, sqlvet.Module{Dir: entry.Dir, Schema: entry.Schema})
	}
	return tables, modules, nil
}
