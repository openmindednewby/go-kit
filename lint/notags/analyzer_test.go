package notags_test

import (
	"testing"

	"github.com/openmindednewby/go-kit/lint/notags"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestNoTags_WithValidateTag_Reported(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), notags.New(), "example.com/svc/internal/book/web/bad", "example.com/svc/internal/book/web/good")
}
