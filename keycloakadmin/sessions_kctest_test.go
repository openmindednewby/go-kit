package keycloakadmin_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

func (r kcRig) tokenRequest(t *testing.T, form url.Values) (int, tokens) {
	t.Helper()
	form.Set("client_id", kcClient)
	form.Set("client_secret", kcClientKey)
	res, err := http.PostForm(r.realm.Issuer()+"/protocol/openid-connect/token", form)
	if err != nil {
		t.Fatalf("token request: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	var answer tokens
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
		t.Fatalf("token answer: %v", err)
	}
	return res.StatusCode, answer
}

func (r kcRig) openSession(t *testing.T, email string) string {
	t.Helper()
	_, opened := r.tokenRequest(t, url.Values{"grant_type": {"password"}, "username": {email}, "password": {"First-1234"}, "scope": {"openid"}})
	return opened.RefreshToken
}

func (r kcRig) sessionCount(t *testing.T, id string) int {
	t.Helper()
	_, admin := r.tokenRequest(t, url.Values{"grant_type": {"client_credentials"}})
	endpoint := strings.Replace(r.realm.Issuer(), "/realms/", "/admin/realms/", 1) + "/users/" + id + "/sessions"
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		t.Fatalf("sessions request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+admin.AccessToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("sessions: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	var sessions []struct{ ID string }
	if err := json.NewDecoder(res.Body).Decode(&sessions); err != nil {
		t.Fatalf("sessions answer, status %d: %v", res.StatusCode, err)
	}
	return len(sessions)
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
		token := r.openSession(t, email)
		before := r.refresh(t, token)

		err := change(id)

		if after := r.refresh(t, token); err != nil || before != http.StatusOK || after != http.StatusBadRequest {
			t.Errorf("%s: err %v, refresh %d before and %d after; want nil, 200, then 400", name, err, before, after)
		}
	}
}

func (r kcRig) refusedChangeKeepsOnlyOtherSessions(t *testing.T) {
	id := r.create(t, scope, "refused@example.test")
	token := r.openSession(t, "refused@example.test")
	before := r.sessionCount(t, id)

	err := r.kc.ChangePassword(t.Context(), scope, id, "First-1234", "short")

	after, refreshed := r.sessionCount(t, id), r.refresh(t, token)
	if err == nil || before != 1 || after != 1 || refreshed != http.StatusOK {
		t.Fatalf("err %v, sessions %d then %d, refresh %d; want an error, 1 then 1, 200", err, before, after, refreshed)
	}
}
