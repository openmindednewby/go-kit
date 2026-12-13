package sse

import (
	"net/http"

	"github.com/openmindednewby/go-kit/auth"
)

type Resolver struct {
	StaffRoles []string
}

func (r Resolver) Audiences(req *http.Request, c auth.Claims) []string {
	return nil
}
