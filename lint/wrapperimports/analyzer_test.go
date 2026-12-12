package wrapperimports_test

import (
	"testing"

	"github.com/openmindednewby/go-kit/lint/wrapperimports"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestWrapperImports_WithPgxOutsideInfra_Reported(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), wrapperimports.New(), "example.com/svc/internal/book/app", "example.com/svc/internal/book/infra")
}
