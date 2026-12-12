package nomapreflect_test

import (
	"testing"

	"github.com/openmindednewby/go-kit/lint/nomapreflect"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestNoMapReflect_WithCopierImport_Reported(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), nomapreflect.New(), "example.com/svc/internal/book/app/bad", "example.com/svc/internal/book/app/good")
}
