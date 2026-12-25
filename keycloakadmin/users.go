package keycloakadmin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"

	"golang.org/x/sync/errgroup"

	"github.com/openmindednewby/go-kit/tenant"
)

const (
	pageSize      = 100
	parallelRoles = 8
)

// NewUser is a user to create; the email is also the username.
type NewUser struct {
	Email     string
	FirstName string
	LastName  string
	Password  string
}

// User is one user of the tenant; Roles holds the user's roles out of Config.Roles.
type User struct {
	ID        string
	Email     string
	FirstName string
	LastName  string
	Enabled   bool
	Roles     []string
}

type credential struct {
	Type      string `json:"type"`
	Value     string `json:"value"`
	Temporary bool   `json:"temporary"`
}

type representation struct {
	ID          string              `json:"id,omitempty"`
	Username    string              `json:"username"`
	Email       string              `json:"email"`
	FirstName   string              `json:"firstName,omitempty"`
	LastName    string              `json:"lastName,omitempty"`
	Enabled     bool                `json:"enabled"`
	Attributes  map[string][]string `json:"attributes,omitempty"`
	Credentials []credential        `json:"credentials,omitempty"`
}

func (r representation) in(scope tenant.Scope) bool {
	return slices.Equal(r.Attributes[tenantAttribute], []string{scope.ID()})
}

func passwordOf(value string) credential {
	return credential{Type: "password", Value: value}
}

// CreateUser creates an enabled user in the scope's tenant, without a role, and returns its Keycloak id.
func (c *Client) CreateUser(ctx context.Context, scope tenant.Scope, u NewUser) (string, error) {
	s, err := c.open(ctx, scope)
	if err != nil {
		return "", err
	}
	header, err := s.do(ctx, call{step: "create user", method: http.MethodPost, resource: "users", want: http.StatusCreated, body: representation{
		Username: u.Email, Email: u.Email, FirstName: u.FirstName, LastName: u.LastName, Enabled: true,
		Attributes:  map[string][]string{tenantAttribute: {scope.ID()}},
		Credentials: []credential{passwordOf(u.Password)},
	}}, nil)
	if hasStatus(err, http.StatusConflict) {
		return "", ErrUserExists
	}
	if err != nil {
		return "", err
	}
	id := path.Base(header.Get("Location"))
	if id == "." || id == "/" {
		return "", errors.New("keycloakadmin: create user: no user id in Location")
	}
	return id, nil
}

// ListUsers returns every user of the scope's tenant in username order; it makes one extra Keycloak call per user for the roles.
func (c *Client) ListUsers(ctx context.Context, scope tenant.Scope) ([]User, error) {
	s, err := c.open(ctx, scope)
	if err != nil {
		return nil, err
	}
	var users []User
	for first := 0; ; first += pageSize {
		var page []representation
		if _, err := s.do(ctx, call{step: "list users", method: http.MethodGet, resource: listQuery(scope, first), want: http.StatusOK}, &page); err != nil {
			return nil, err
		}
		for _, r := range page {
			if r.in(scope) {
				users = append(users, User{ID: r.ID, Email: r.Email, FirstName: r.FirstName, LastName: r.LastName, Enabled: r.Enabled})
			}
		}
		if len(page) < pageSize {
			break
		}
	}
	return users, s.fillRoles(ctx, users)
}

func listQuery(scope tenant.Scope, first int) string {
	return "users?" + url.Values{
		"briefRepresentation": {"false"}, "first": {strconv.Itoa(first)}, "max": {strconv.Itoa(pageSize)},
		"q": {tenantAttribute + `:"` + scope.ID() + `"`},
	}.Encode()
}

func (s session) fillRoles(ctx context.Context, users []User) error {
	if len(s.client.cfg.Roles) == 0 {
		return nil
	}
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(parallelRoles)
	for i := range users {
		group.Go(func() error {
			held, err := s.managedRoles(ctx, users[i].ID)
			for _, r := range held {
				users[i].Roles = append(users[i].Roles, r.Name)
			}
			return err
		})
	}
	return group.Wait()
}
