package kctest

import "testing"

type Login struct {
	ClientID     string
	ClientSecret string
	Username     string
	Password     string
	TOTPSecret   string
}

type Realm struct {
	issuer string
}

func Start(t testing.TB, realmExportPath string) *Realm {
	t.Helper()
	if testing.Short() {
		t.Skip("kctest: Keycloak realm test skipped in -short")
	}
	t.Fatalf("kctest: not implemented (realm %s)", realmExportPath)
	return nil
}

func (r *Realm) Issuer() string { return r.issuer }

func (r *Realm) JWKSURL() string { return "" }

func (r *Realm) Token(t testing.TB, _ Login) string {
	t.Helper()
	t.Fatal("kctest: not implemented")
	return ""
}
