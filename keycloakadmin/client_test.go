package keycloakadmin_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/openmindednewby/go-kit/keycloakadmin"
	"github.com/openmindednewby/go-kit/tenant"
)

const (
	fakeClientKey = "fake-client"
	userPath      = "/admin/realms/kit/users/u1"
	rolesPath     = userPath + "/role-mappings/realm"
)

var scope = tenant.NewScope("t1")

type answer struct {
	status int
	body   string
}

type fakeRealm struct {
	mu      sync.Mutex
	answers map[string]answer
	calls   []string
}

func (f *fakeRealm) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	key := r.Method + " " + r.URL.Path
	if strings.HasSuffix(r.URL.Path, "/token") {
		key = "TOKEN client_credentials"
		if strings.Contains(string(body), "grant_type=password") {
			key = "TOKEN password"
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, key+" "+string(body))
	got, ok := f.answers[key]
	if !ok {
		got = answer{status: http.StatusNotFound, body: `{}`}
	}
	w.WriteHeader(got.status)
	_, _ = w.Write([]byte(got.body))
}

func (f *fakeRealm) called(prefix string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func clientFor(t *testing.T, h http.Handler) *keycloakadmin.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return keycloakadmin.New(keycloakadmin.Config{URL: srv.URL, Realm: "kit", ClientID: "kit-admin", ClientSecret: fakeClientKey, Roles: []string{"reader", "editor"}})
}

func newFake(answers map[string]answer) *fakeRealm {
	all := map[string]answer{
		"TOKEN client_credentials": {http.StatusOK, `{"access_token":"admin-token"}`},
		"GET " + userPath:          {http.StatusOK, `{"id":"u1","username":"ann@example.test","enabled":true,"attributes":{"tenant_id":["t1"]}}`},
	}
	for key, a := range answers {
		all[key] = a
	}
	return &fakeRealm{answers: all}
}

func ann() keycloakadmin.NewUser {
	return keycloakadmin.NewUser{Email: "ann@example.test", FirstName: "Ann", LastName: "Example", Password: "Pass-1234-word"}
}

func TestCreateUser_WithoutURL_ReturnsErrNotConfigured(t *testing.T) {
	t.Parallel()
	kc := keycloakadmin.New(keycloakadmin.Config{})

	_, err := kc.CreateUser(t.Context(), scope, ann())

	if !errors.Is(err, keycloakadmin.ErrNotConfigured) {
		t.Fatalf("err %v; want ErrNotConfigured", err)
	}
}

func TestClient_WithoutTenant_RefusesEveryCallBeforeKeycloak(t *testing.T) {
	t.Parallel()
	realm := newFake(nil)
	kc := clientFor(t, realm)
	ctx, none := t.Context(), tenant.Scope{}
	_, createErr := kc.CreateUser(ctx, none, ann())
	_, listErr := kc.ListUsers(ctx, none)

	errs := map[string]error{
		"create": createErr, "list": listErr,
		"role": kc.SetRole(ctx, none, "u1", "reader"), "enabled": kc.SetEnabled(ctx, none, "u1", false),
		"set password": kc.SetPassword(ctx, none, "u1", "Next-1234-word"), "change password": kc.ChangePassword(ctx, none, "u1", "a", "b"),
	}

	for call, err := range errs {
		if !errors.Is(err, tenant.ErrMissing) {
			t.Errorf("%s: err %v; want tenant.ErrMissing", call, err)
		}
	}
	if calls := realm.called(""); len(calls) != 0 {
		t.Fatalf("calls %v; want none", calls)
	}
}

func TestCreateUser_WhenKeycloakRefuses_TellsAnExistingUserFromOtherRefusals(t *testing.T) {
	t.Parallel()
	for status, exists := range map[int]bool{http.StatusConflict: true, http.StatusBadRequest: false, http.StatusForbidden: false} {
		kc := clientFor(t, newFake(map[string]answer{"POST /admin/realms/kit/users": {status, `{}`}}))

		id, err := kc.CreateUser(t.Context(), scope, ann())

		if err == nil || id != "" || errors.Is(err, keycloakadmin.ErrUserExists) != exists {
			t.Errorf("status %d: id %q err %v; want an error, ErrUserExists %v", status, id, err, exists)
		}
	}
}

func TestCreateUser_WithoutLocation_ReturnsAnError(t *testing.T) {
	t.Parallel()
	kc := clientFor(t, newFake(map[string]answer{"POST /admin/realms/kit/users": {http.StatusCreated, ""}}))

	id, err := kc.CreateUser(t.Context(), scope, ann())

	if err == nil || id != "" {
		t.Fatalf("id %q err %v; want an error and no id", id, err)
	}
}

func TestChangePassword_WhenTheGrantIsRefused_ReturnsErrWrongPasswordOnlyForWrongCredentials(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		refusal answer
		wrong   bool
	}{
		"wrong password":    {answer{http.StatusUnauthorized, `{"error":"invalid_grant","error_description":"Invalid user credentials"}`}, true},
		"disabled user":     {answer{http.StatusBadRequest, `{"error":"invalid_grant","error_description":"Account disabled"}`}, false},
		"grant not allowed": {answer{http.StatusBadRequest, `{"error":"unauthorized_client"}`}, false},
		"wrong client key":  {answer{http.StatusUnauthorized, `{"error":"unauthorized_client"}`}, false},
		"server error":      {answer{http.StatusInternalServerError, `{}`}, false},
	} {
		realm := newFake(map[string]answer{"TOKEN password": c.refusal, "PUT " + userPath + "/reset-password": {http.StatusNoContent, ""}})
		kc := clientFor(t, realm)

		err := kc.ChangePassword(t.Context(), scope, "u1", "Guess-0000", "Next-1234-word")

		if err == nil || errors.Is(err, keycloakadmin.ErrWrongPassword) != c.wrong || len(realm.called("PUT")) != 0 {
			t.Errorf("%s: err %v, writes %v; want ErrWrongPassword %v and no write", name, err, realm.called("PUT"), c.wrong)
		}
	}
}

func TestSetRole_WithRoleOutsideTheConfig_ReturnsErrUnknownRoleBeforeKeycloak(t *testing.T) {
	t.Parallel()
	realm := newFake(nil)
	kc := clientFor(t, realm)

	err := kc.SetRole(t.Context(), scope, "u1", "auditor")

	if !errors.Is(err, keycloakadmin.ErrUnknownRole) || len(realm.called("")) != 0 {
		t.Fatalf("err %v, calls %v; want ErrUnknownRole and none", err, realm.called(""))
	}
}

func TestSetRole_WhenTheRealmLacksTheRole_KeepsTheOldRole(t *testing.T) {
	t.Parallel()
	realm := newFake(map[string]answer{
		"GET " + rolesPath:                {http.StatusOK, `[{"id":"r1","name":"reader"}]`},
		"GET " + rolesPath + "/available": {http.StatusOK, `[{"id":"r3","name":"auditor"}]`},
		"DELETE " + rolesPath:             {http.StatusNoContent, ""},
	})
	kc := clientFor(t, realm)

	err := kc.SetRole(t.Context(), scope, "u1", "editor")

	if err == nil || len(realm.called("DELETE")) != 0 {
		t.Fatalf("err %v, removals %v; want an error and none", err, realm.called("DELETE"))
	}
}

func TestSetRole_WhenAddingFails_LeavesNoOldRoleBehind(t *testing.T) {
	t.Parallel()
	realm := newFake(map[string]answer{
		"GET " + rolesPath:                {http.StatusOK, `[{"id":"r1","name":"reader"},{"id":"r9","name":"default-roles-kit"}]`},
		"GET " + rolesPath + "/available": {http.StatusOK, `[{"id":"r2","name":"editor"}]`},
		"DELETE " + rolesPath:             {http.StatusNoContent, ""},
		"POST " + rolesPath:               {http.StatusInternalServerError, ""},
	})
	kc := clientFor(t, realm)

	err := kc.SetRole(t.Context(), scope, "u1", "editor")

	removed := realm.called("DELETE")
	if err == nil || len(removed) != 1 || !strings.Contains(removed[0], "reader") || strings.Contains(removed[0], "default-roles-kit") {
		t.Fatalf("err %v, removals %v; want an error and only reader removed", err, removed)
	}
}

func TestClient_WhenEndingSessionsFails_ReturnsAnErrorExceptOnSwitchOn(t *testing.T) {
	t.Parallel()
	realm := newFake(map[string]answer{
		"TOKEN password": {http.StatusOK, `{"access_token":"user-token"}`}, "PUT " + userPath: {http.StatusNoContent, ""},
		"PUT " + userPath + "/reset-password": {http.StatusNoContent, ""}, "POST " + userPath + "/logout": {http.StatusInternalServerError, ""},
	})
	kc, ctx := clientFor(t, realm), t.Context()

	failed := map[string]error{
		"switch off": kc.SetEnabled(ctx, scope, "u1", false), "set password": kc.SetPassword(ctx, scope, "u1", "Next-1234-word"),
		"change password": kc.ChangePassword(ctx, scope, "u1", "Pass-1234-word", "Next-1234-word"),
	}
	switchOn := kc.SetEnabled(ctx, scope, "u1", true)

	for name, err := range failed {
		if err == nil {
			t.Errorf("%s: err nil; want an error", name)
		}
	}
	if switchOn != nil || len(realm.called("POST "+userPath+"/logout")) != len(failed) {
		t.Fatalf("switch on err %v, logouts %d; want nil and %d", switchOn, len(realm.called("POST "+userPath+"/logout")), len(failed))
	}
}

type pagedRealm struct{ total int }

func (p pagedRealm) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasSuffix(r.URL.Path, "/token"):
		_, _ = w.Write([]byte(`{"access_token":"admin-token"}`))
	case strings.HasSuffix(r.URL.Path, "/role-mappings/realm"):
		_, _ = w.Write([]byte(`[{"id":"r1","name":"reader"}]`))
	default:
		first, _ := strconv.Atoi(r.URL.Query().Get("first"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("max"))
		users := []map[string]any{}
		for i := first; i < min(first+limit, p.total); i++ {
			users = append(users, map[string]any{"id": fmt.Sprint(i), "enabled": true, "attributes": map[string][]string{"tenant_id": {"t" + strconv.Itoa(1+i%2)}}})
		}
		_ = json.NewEncoder(w).Encode(users)
	}
}

func TestListUsers_WithSeveralPagesAndForeignUsers_ReturnsEveryUserOfTheTenantOnly(t *testing.T) {
	t.Parallel()
	const total = 250
	kc := clientFor(t, pagedRealm{total: total})

	users, err := kc.ListUsers(t.Context(), scope)

	if err != nil || len(users) != total/2 {
		t.Fatalf("err %v, users %d; want %d", err, len(users), total/2)
	}
	for i, u := range users {
		if u.ID != strconv.Itoa(2*i) || len(u.Roles) != 1 || u.Roles[0] != "reader" {
			t.Fatalf("user %d is %+v; want id %d with role reader", i, u, 2*i)
		}
	}
}
