package sse_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/openmindednewby/go-kit/auth"
	"github.com/openmindednewby/go-kit/sse"
)

func spoofed() *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/v1/stream?audience=user:mallory&audience=staff:admin", nil)
	req.Header.Set("X-Audience", "user:mallory")
	return req
}

func TestAudiences_WithSpoofedQueryAndHeader_ReturnsOnlyTokenSubject(t *testing.T) {
	r := sse.Resolver{StaffRoles: []string{"ops"}}

	got := r.Audiences(spoofed(), auth.Claims{Subject: "alice"})

	if !slices.Equal(got, []string{"user:alice"}) {
		t.Fatalf("Audiences = %v; want [user:alice]", got)
	}
}

func TestAudiences_WithStaffRoleInToken_AddsStaffAudienceOnly(t *testing.T) {
	r := sse.Resolver{StaffRoles: []string{"ops", "compliance"}}

	got := r.Audiences(spoofed(), auth.Claims{Subject: "bob", Roles: []string{"offline_access", "ops"}})

	if !slices.Equal(got, []string{"user:bob", "staff:ops"}) {
		t.Fatalf("Audiences = %v; want [user:bob staff:ops]", got)
	}
}
