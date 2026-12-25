package keycloakadmin_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

func (r kcRig) tokenRequest(t *testing.T, form url.Values) (int, string) {
	t.Helper()
	form.Set("client_id", kcClient)
	form.Set("client_secret", kcClientKey)
	res, err := http.PostForm(r.realm.Issuer()+"/protocol/openid-connect/token", form)
	if err != nil {
		t.Fatalf("token request: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	var answer struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
		t.Fatalf("token answer: %v", err)
	}
	return res.StatusCode, answer.RefreshToken
}

func (r kcRig) refresh(t *testing.T, token string) int {
	t.Helper()
	status, _ := r.tokenRequest(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}})
	return status
}

func (r kcRig) changesEndSessions(t *testing.T) {
	for name, change := range map[string]func(id string) error{
		"set-password":    func(id string) error { return r.kc.SetPassword(t.Context(), scope, id, "Second-1234") },
		"change-password": func(id string) error { return r.kc.ChangePassword(t.Context(), scope, id, "First-1234", "Second-1234") },
		"switch-off-and-on": func(id string) error {
			if err := r.kc.SetEnabled(t.Context(), scope, id, false); err != nil {
				return err
			}
			return r.kc.SetEnabled(t.Context(), scope, id, true)
		},
	} {
		email := name + "@example.test"
		id := r.create(t, scope, email)
		_, token := r.tokenRequest(t, url.Values{"grant_type": {"password"}, "username": {email}, "password": {"First-1234"}, "scope": {"openid"}})
		before := r.refresh(t, token)

		err := change(id)

		if after := r.refresh(t, token); err != nil || before != http.StatusOK || after != http.StatusBadRequest {
			t.Errorf("%s: err %v, refresh %d before and %d after; want nil, 200, then 400", name, err, before, after)
		}
	}
}
