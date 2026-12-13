package main

import (
	"github.com/openmindednewby/go-kit/lint/notags"
	"golang.org/x/tools/go/analysis/multichecker"
)

func main() {
	multichecker.Main(notags.New())
}
