package keycloakadmin_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestChangePassword_WhenTheCallerGivesUpDuringTheReset_StillEndsItsOwnSession(t *testing.T) {
	t.Parallel()
	const ownLogout = "POST /realms/kit/protocol/openid-connect/logout"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	realm := newFake(map[string]answer{
		"TOKEN password": {http.StatusOK, `{"access_token":"user-token","refresh_token":"own-refresh"}`},
		ownLogout:        {http.StatusNoContent, ""},
	})
	kc := clientFor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		realm.ServeHTTP(w, r)
		if strings.HasSuffix(r.URL.Path, "/reset-password") {
			cancel()
			<-r.Context().Done()
		}
	}))

	err := kc.ChangePassword(ctx, scope, "u1", "Pass-1234-word", "Next-1234-word")

	ended := realm.called(ownLogout)
	if err == nil || len(ended) != 1 || !strings.Contains(ended[0], "refresh_token=own-refresh") || len(realm.called("POST "+userPath+"/logout")) != 0 {
		t.Fatalf("err %v, calls %v; want an error and only the own session ended", err, realm.called(""))
	}
}
