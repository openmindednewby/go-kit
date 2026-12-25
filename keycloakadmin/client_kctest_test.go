package keycloakadmin_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/openmindednewby/go-kit/kctest"
	"github.com/openmindednewby/go-kit/keycloakadmin"
	"github.com/openmindednewby/go-kit/tenant"
)

const (
	kcClient    = "kit-admin"
	kcClientKey = "kc-test-only-client-secret"
)

type kcRig struct {
	realm *kctest.Realm
	kc    *keycloakadmin.Client
}

func startRealm(t *testing.T) kcRig {
	t.Helper()
	realm := kctest.Start(t, "testdata/realm.json")
	base, _, _ := strings.Cut(realm.Issuer(), "/realms/")
	return kcRig{realm: realm, kc: keycloakadmin.New(keycloakadmin.Config{
		URL: base, Realm: "kit-admin-test", ClientID: kcClient, ClientSecret: kcClientKey, Roles: []string{"reader", "editor"},
	})}
}

func (r kcRig) create(t *testing.T, s tenant.Scope, email string) string {
	t.Helper()
	id, err := r.kc.CreateUser(t.Context(), s, keycloakadmin.NewUser{Email: email, FirstName: "Ann", LastName: "Example", Password: "First-1234"})
	if err != nil {
		t.Fatalf("create %s: %v", email, err)
	}
	return id
}

func (r kcRig) signIn(t *testing.T, email, password string) error {
	t.Helper()
	_, err := r.realm.TryToken(t.Context(), kctest.Login{ClientID: kcClient, ClientSecret: kcClientKey, Username: email, Password: password})
	return err
}

func (r kcRig) find(t *testing.T, s tenant.Scope, id string) keycloakadmin.User {
	t.Helper()
	users, err := r.kc.ListUsers(t.Context(), s)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	i := slices.IndexFunc(users, func(u keycloakadmin.User) bool { return u.ID == id })
	if i < 0 {
		t.Fatalf("user %s not in %+v", id, users)
	}
	return users[i]
}

func TestClient_WithRealKeycloak_ManagesTheUsersOfOneTenant(t *testing.T) {
	t.Parallel()
	rig := startRealm(t)

	t.Run("CreateUser_WithPassword_SignsInAndIsListed", rig.createdUserSignsIn)
	t.Run("CreateUser_WithTakenEmail_ReturnsErrUserExists", rig.takenEmailIsRefused)
	t.Run("ListUsers_WithOtherTenants_ReturnsOnlyOwnUsers", rig.listStaysInTenant)
	t.Run("SetRole_WithAnotherRole_ReplacesTheOldOne", rig.roleIsReplaced)
	t.Run("SetEnabled_WhenSwitchedOff_RefusesSignInUntilSwitchedOn", rig.switchedOffCannotSignIn)
	t.Run("SetPassword_WithNewPassword_ReplacesTheOldOne", rig.passwordIsReplaced)
	t.Run("ChangePassword_WithWrongThenRightCurrent_ChangesOnlyOnRight", rig.changeNeedsCurrent)
	t.Run("Changes_WhenPasswordOrSwitchChanges_EndEverySession", rig.changesEndSessions)
	t.Run("ChangePassword_WhenTheNewPasswordIsRefused_EndsOnlyItsOwnSession", rig.refusedChangeKeepsOnlyOtherSessions)
	t.Run("Changes_WithAnotherTenantsUser_ReturnErrUnknownUserAndChangeNothing", rig.otherTenantIsUnknown)
}

func (r kcRig) createdUserSignsIn(t *testing.T) {
	id := r.create(t, scope, "created@example.test")

	err := r.signIn(t, "created@example.test", "First-1234")

	got := r.find(t, scope, id)
	if err != nil || got.Email != "created@example.test" || got.FirstName != "Ann" || got.LastName != "Example" || !got.Enabled || len(got.Roles) != 0 {
		t.Fatalf("sign-in err %v, user %+v; want signed in and listed enabled without a role", err, got)
	}
}

func (r kcRig) takenEmailIsRefused(t *testing.T) {
	r.create(t, tenant.NewScope("t2"), "taken@example.test")

	_, err := r.kc.CreateUser(t.Context(), scope, keycloakadmin.NewUser{Email: "taken@example.test", Password: "First-1234"})

	if !errors.Is(err, keycloakadmin.ErrUserExists) {
		t.Fatalf("err %v; want ErrUserExists", err)
	}
}

func (r kcRig) listStaysInTenant(t *testing.T) {
	own, near := tenant.NewScope("list-1"), tenant.NewScope("list-11")
	id := r.create(t, own, "own@example.test")
	r.create(t, near, "near@example.test")

	users, err := r.kc.ListUsers(t.Context(), own)

	if err != nil || len(users) != 1 || users[0].ID != id {
		t.Fatalf("err %v, users %+v; want only own@example.test", err, users)
	}
}

func (r kcRig) roleIsReplaced(t *testing.T) {
	id := r.create(t, scope, "role@example.test")
	if err := r.kc.SetRole(t.Context(), scope, id, "reader"); err != nil {
		t.Fatalf("set reader: %v", err)
	}
	first := r.find(t, scope, id).Roles

	err := r.kc.SetRole(t.Context(), scope, id, "editor")

	repeated := r.kc.SetRole(t.Context(), scope, id, "editor")
	second := r.find(t, scope, id).Roles
	if err != nil || repeated != nil || !slices.Equal(first, []string{"reader"}) || !slices.Equal(second, []string{"editor"}) {
		t.Fatalf("err %v, repeated %v, roles %v then %v; want reader, then only editor", err, repeated, first, second)
	}
}

func (r kcRig) switchedOffCannotSignIn(t *testing.T) {
	id := r.create(t, scope, "switch@example.test")
	if err := r.kc.SetEnabled(t.Context(), scope, id, false); err != nil {
		t.Fatalf("switch off: %v", err)
	}
	off, refused := r.find(t, scope, id), r.signIn(t, "switch@example.test", "First-1234")

	err := r.kc.SetEnabled(t.Context(), scope, id, true)

	on, allowed := r.find(t, scope, id), r.signIn(t, "switch@example.test", "First-1234")
	if off.Enabled || refused == nil {
		t.Errorf("switched off: user %+v, sign-in err %v; want disabled and refused", off, refused)
	}
	if err != nil || !on.Enabled || allowed != nil || on.FirstName != "Ann" {
		t.Errorf("switched on: err %v, user %+v, sign-in err %v; want enabled, name kept, signed in", err, on, allowed)
	}
}

func (r kcRig) passwordIsReplaced(t *testing.T) {
	id := r.create(t, scope, "password@example.test")

	err := r.kc.SetPassword(t.Context(), scope, id, "Second-1234")

	old, fresh := r.signIn(t, "password@example.test", "First-1234"), r.signIn(t, "password@example.test", "Second-1234")
	if err != nil || old == nil || fresh != nil {
		t.Fatalf("err %v, old password %v, new password %v; want nil, refused, signed in", err, old, fresh)
	}
}

func (r kcRig) changeNeedsCurrent(t *testing.T) {
	id := r.create(t, scope, "change@example.test")

	wrong := r.kc.ChangePassword(t.Context(), scope, id, "Guess-0000", "Second-1234")
	kept := r.signIn(t, "change@example.test", "First-1234")
	right := r.kc.ChangePassword(t.Context(), scope, id, "First-1234", "Second-1234")

	fresh := r.signIn(t, "change@example.test", "Second-1234")
	if !errors.Is(wrong, keycloakadmin.ErrWrongPassword) || kept != nil || right != nil || fresh != nil {
		t.Fatalf("wrong %v, kept %v, right %v, new password %v; want ErrWrongPassword, then three nil", wrong, kept, right, fresh)
	}
}

func (r kcRig) otherTenantIsUnknown(t *testing.T) {
	owner, ctx := tenant.NewScope("t2"), t.Context()
	id := r.create(t, owner, "foreign@example.test")

	errs := map[string]error{
		"role": r.kc.SetRole(ctx, scope, id, "editor"), "enabled": r.kc.SetEnabled(ctx, scope, id, false),
		"set password":    r.kc.SetPassword(ctx, scope, id, "Second-1234"),
		"change password": r.kc.ChangePassword(ctx, scope, id, "First-1234", "Second-1234"),
		"no such user":    r.kc.SetEnabled(ctx, scope, "00000000-0000-0000-0000-000000000000", false),
		"empty id":        r.kc.SetEnabled(ctx, scope, "", false),
		"path as id":      r.kc.SetEnabled(ctx, scope, "..", false),
	}

	for call, err := range errs {
		if !errors.Is(err, keycloakadmin.ErrUnknownUser) {
			t.Errorf("%s: err %v; want ErrUnknownUser", call, err)
		}
	}
	got := r.find(t, owner, id)
	if err := r.signIn(t, "foreign@example.test", "First-1234"); err != nil || !got.Enabled || len(got.Roles) != 0 {
		t.Fatalf("sign-in err %v, user %+v; want the user unchanged", err, got)
	}
}
