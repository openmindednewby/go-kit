package layerimports_test

import (
	"testing"

	"github.com/openmindednewby/go-kit/lint/layerimports"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestLayerImports_WithDomainImportingInfra_Reported(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), layerimports.New(), "example.com/svc/internal/book/domain", "example.com/svc/internal/book/app")
}
