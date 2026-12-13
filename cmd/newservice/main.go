package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"

	"github.com/openmindednewby/go-kit/scaffold"
)

const kitModule = "github.com/openmindednewby/go-kit"

func main() {
	var o scaffold.Options
	flag.StringVar(&o.Module, "module", "", "Go module path of the new service")
	flag.StringVar(&o.Service, "service", "", "service name, used for cmd/<service>")
	flag.StringVar(&o.Feature, "feature", "", "first vertical slice, used for internal/<feature>")
	flag.StringVar(&o.Dir, "dir", "", "empty target directory")
	flag.StringVar(&o.KitVersion, "kit-version", buildKitVersion(), "go-kit version the service requires")
	flag.Parse()
	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("newservice: wrote %s (go-kit %s)\n", o.Dir, o.KitVersion)
}

func run(o scaffold.Options) error {
	if err := scaffold.Generate(o); err != nil {
		return err
	}
	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir = o.Dir
	tidy.Stdout, tidy.Stderr = os.Stdout, os.Stderr
	if err := tidy.Run(); err != nil {
		return fmt.Errorf("newservice: go mod tidy: %w", err)
	}
	return nil
}

func buildKitVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	if info.Main.Path == kitModule && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	for _, dep := range info.Deps {
		if dep.Path == kitModule {
			return dep.Version
		}
	}
	return ""
}
