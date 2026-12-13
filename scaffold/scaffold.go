package scaffold

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

//go:embed all:template
var files embed.FS

var (
	serviceName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	featureName = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
	ErrDirInUse = errors.New("scaffold: target directory is not empty")
)

type Options struct {
	Module     string
	Service    string
	Feature    string
	KitVersion string
	Dir        string
}

func Generate(o Options) error {
	if err := o.validate(); err != nil {
		return err
	}
	if entries, err := os.ReadDir(o.Dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%w: %s", ErrDirInUse, o.Dir)
	}
	return fs.WalkDir(files, "template", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return o.write(name)
	})
}

func (o Options) validate() error {
	switch {
	case o.Module == "" || o.KitVersion == "" || o.Dir == "":
		return errors.New("scaffold: module, kit version and dir are required")
	case !serviceName.MatchString(o.Service):
		return fmt.Errorf("scaffold: service %q must match %s", o.Service, serviceName)
	case !featureName.MatchString(o.Feature):
		return fmt.Errorf("scaffold: feature %q must match %s", o.Feature, featureName)
	}
	return nil
}

func (o Options) write(name string) error {
	src, err := files.ReadFile(name)
	if err != nil {
		return fmt.Errorf("scaffold: read %s: %w", name, err)
	}
	tmpl, err := template.New(path.Base(name)).Option("missingkey=error").Parse(string(src))
	if err != nil {
		return fmt.Errorf("scaffold: parse %s: %w", name, err)
	}
	var out bytes.Buffer
	if err := tmpl.Execute(&out, o); err != nil {
		return fmt.Errorf("scaffold: render %s: %w", name, err)
	}
	target := filepath.Join(o.Dir, filepath.FromSlash(o.targetPath(name)))
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return fmt.Errorf("scaffold: mkdir for %s: %w", target, err)
	}
	return os.WriteFile(target, out.Bytes(), 0o644)
}

func (o Options) targetPath(name string) string {
	rel := strings.TrimSuffix(strings.TrimPrefix(name, "template/"), ".tmpl")
	rel = strings.ReplaceAll(rel, "_service_", o.Service)
	return strings.ReplaceAll(rel, "_feature_", o.Feature)
}
