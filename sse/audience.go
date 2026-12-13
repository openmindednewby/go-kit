package sse

import (
	"net/http"
	"slices"

	"github.com/openmindednewby/go-kit/auth"
)

type Resolver struct {
	StaffRoles []string
}

// Audiences returns user:<sub> and staff:<role> for each listed staff role in the token; the request never widens it.
func (r Resolver) Audiences(_ *http.Request, c auth.Claims) []string {
	if c.Subject == "" {
		return nil
	}
	out := []string{"user:" + c.Subject}
	for _, role := range c.Roles {
		staff := "staff:" + role
		if slices.Contains(r.StaffRoles, role) && !slices.Contains(out, staff) {
			out = append(out, staff)
		}
	}
	return out
}
