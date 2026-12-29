package demolimit

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openmindednewby/go-kit/auth"
)

func TestAllows_WithoutATenantInTheClaims_RefusesEvenWhenABlankTenantIsListed(t *testing.T) {
	t.Parallel()
	const route = "GET /v1/items"
	limit, err := New(Config{Role: "shop-demo", Tenants: []string{""}, Routes: []string{route}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/items", nil)
	req.Pattern = route

	allowed := limit.allows(auth.Claims{TenantID: "", Roles: []string{"shop-demo"}}, req)

	if allowed {
		t.Fatal("a caller without a tenant was allowed, want refused")
	}
}
