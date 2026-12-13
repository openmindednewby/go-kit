package tenant_test

import (
	"context"
	"errors"
	"testing"

	"github.com/openmindednewby/go-kit/tenant"
)

func TestFromContext_WithScope_ReturnsScope(t *testing.T) {
	ctx := tenant.WithScope(context.Background(), tenant.NewScope("tenant-a"))

	got, err := tenant.FromContext(ctx)

	if err != nil || got.ID() != "tenant-a" {
		t.Fatalf("FromContext = %q, %v; want tenant-a, nil", got.ID(), err)
	}
}

func TestFromContext_WithoutScope_ReturnsErrMissing(t *testing.T) {
	ctx := context.Background()

	_, err := tenant.FromContext(ctx)

	if !errors.Is(err, tenant.ErrMissing) {
		t.Fatalf("err = %v, want ErrMissing", err)
	}
}

func TestFromContext_WithEmptyScopeID_ReturnsErrMissing(t *testing.T) {
	ctx := tenant.WithScope(context.Background(), tenant.NewScope(""))

	_, err := tenant.FromContext(ctx)

	if !errors.Is(err, tenant.ErrMissing) {
		t.Fatalf("err = %v, want ErrMissing", err)
	}
}
