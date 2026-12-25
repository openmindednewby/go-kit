package keycloakadmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"

	"github.com/openmindednewby/go-kit/tenant"
)

type role struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SetRole makes name the user's only role out of Config.Roles; if adding it fails the user is left without one, so repeat the call.
func (c *Client) SetRole(ctx context.Context, scope tenant.Scope, userID, name string) error {
	if !slices.Contains(c.cfg.Roles, name) {
		return ErrUnknownRole
	}
	s, _, err := c.openUser(ctx, scope, userID)
	if err != nil {
		return err
	}
	held, err := s.managedRoles(ctx, userID)
	if err != nil {
		return err
	}
	isWanted := func(r role) bool { return r.Name == name }
	var add []role
	if !slices.ContainsFunc(held, isWanted) {
		if add, err = s.assignable(ctx, userID, name); err != nil {
			return err
		}
	}
	if err := s.changeRoles(ctx, http.MethodDelete, userID, slices.DeleteFunc(held, isWanted)); err != nil {
		return err
	}
	return s.changeRoles(ctx, http.MethodPost, userID, add)
}

// SetEnabled switches the user on or off; switching off also ends every session, but an access token already issued lives until it expires.
// An error may come after the user was switched off, when ending the sessions failed, so repeat the call.
func (c *Client) SetEnabled(ctx context.Context, scope tenant.Scope, userID string, enabled bool) error {
	s, stored, err := c.openUser(ctx, scope, userID)
	if err != nil {
		return err
	}
	var full map[string]any
	if err := json.Unmarshal(stored, &full); err != nil {
		return fmt.Errorf("keycloakadmin: read user: %w", err)
	}
	full["enabled"] = enabled
	_, err = s.do(ctx, call{step: "write user", method: http.MethodPut, resource: userResource(userID), body: full, want: http.StatusNoContent}, nil)
	if err != nil || enabled {
		return err
	}
	return s.endSessions(ctx, userID)
}

// SetPassword replaces the user's password without asking for the current one and ends every session of the user.
// An error may come after the password was replaced, when ending the sessions failed, so repeat the call.
func (c *Client) SetPassword(ctx context.Context, scope tenant.Scope, userID, password string) error {
	s, _, err := c.openUser(ctx, scope, userID)
	if err != nil {
		return err
	}
	return s.resetPassword(ctx, userID, password)
}

// ChangePassword checks current with a password grant, then sets next; a refused current password is ErrWrongPassword.
// It ends every session of the user, the caller's own included, so the user signs in again with next.
// An error may come after the password was replaced, when ending the sessions failed; then repeat with next as current.
// When Keycloak refuses next, only the session opened to check current is ended.
func (c *Client) ChangePassword(ctx context.Context, scope tenant.Scope, userID, current, next string) error {
	s, stored, err := c.openUser(ctx, scope, userID)
	if err != nil {
		return err
	}
	var user representation
	if err := json.Unmarshal(stored, &user); err != nil {
		return fmt.Errorf("keycloakadmin: read user: %w", err)
	}
	granted, err := c.grant(ctx, url.Values{"grant_type": {"password"}, "username": {user.Username}, "password": {current}, "scope": {"openid"}})
	if err != nil {
		return err
	}
	if err := s.resetPassword(ctx, userID, next); err != nil {
		return errors.Join(err, c.endGrant(context.WithoutCancel(ctx), granted))
	}
	return nil
}

func (c *Client) openUser(ctx context.Context, scope tenant.Scope, userID string) (session, json.RawMessage, error) {
	s, err := c.open(ctx, scope)
	if err != nil {
		return session{}, nil, err
	}
	if userID == "" || userID == "." || userID == ".." {
		return session{}, nil, ErrUnknownUser
	}
	var stored json.RawMessage
	_, err = s.do(ctx, call{step: "read user", method: http.MethodGet, resource: userResource(userID), want: http.StatusOK}, &stored)
	if hasStatus(err, http.StatusNotFound) {
		return session{}, nil, ErrUnknownUser
	}
	if err != nil {
		return session{}, nil, err
	}
	var user representation
	if err := json.Unmarshal(stored, &user); err != nil {
		return session{}, nil, fmt.Errorf("keycloakadmin: read user: %w", err)
	}
	if user.ID != userID || !user.in(scope) {
		return session{}, nil, ErrUnknownUser
	}
	return s, stored, nil
}

func (s session) endSessions(ctx context.Context, userID string) error {
	_, err := s.do(ctx, call{step: "end sessions", method: http.MethodPost, resource: userResource(userID) + "/logout", want: http.StatusNoContent}, nil)
	return err
}

func (s session) resetPassword(ctx context.Context, userID, password string) error {
	_, err := s.do(ctx, call{step: "reset password", method: http.MethodPut, resource: userResource(userID) + "/reset-password", body: passwordOf(password), want: http.StatusNoContent}, nil)
	if err != nil {
		return err
	}
	return s.endSessions(ctx, userID)
}

func (s session) managedRoles(ctx context.Context, userID string) ([]role, error) {
	var held []role
	if _, err := s.do(ctx, call{step: "read roles", method: http.MethodGet, resource: rolesResource(userID), want: http.StatusOK}, &held); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(held, func(r role) bool { return !slices.Contains(s.client.cfg.Roles, r.Name) }), nil
}

func (s session) assignable(ctx context.Context, userID, name string) ([]role, error) {
	var available []role
	if _, err := s.do(ctx, call{step: "read available roles", method: http.MethodGet, resource: rolesResource(userID) + "/available", want: http.StatusOK}, &available); err != nil {
		return nil, err
	}
	i := slices.IndexFunc(available, func(r role) bool { return r.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("keycloakadmin: realm %s has no assignable role %s", s.client.cfg.Realm, name)
	}
	return available[i : i+1], nil
}

func (s session) changeRoles(ctx context.Context, method, userID string, roles []role) error {
	if len(roles) == 0 {
		return nil
	}
	_, err := s.do(ctx, call{step: "change roles", method: method, resource: rolesResource(userID), body: roles, want: http.StatusNoContent}, nil)
	return err
}

func userResource(userID string) string { return "users/" + url.PathEscape(userID) }

func rolesResource(userID string) string { return userResource(userID) + "/role-mappings/realm" }
