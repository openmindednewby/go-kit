package inbox_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/openmindednewby/go-kit/inbox"
)

func TestDeliver_WithSignedBodyReplayedUnderFreshEventID_ProcessesOnce(t *testing.T) {
	h, processed := handler(t)
	signature := sign(now, body)

	first := deliver(h, "evt-1", now, signature)
	replayed := deliver(h, "evt-forged", now, signature)

	if first != http.StatusOK || replayed != http.StatusOK || processed.Load() != 1 {
		t.Fatalf("codes %d, %d, processed %d; want 200, 200 and 1", first, replayed, processed.Load())
	}
}

func TestDeliver_WithPlantedEventIDBeforeRealEvent_ProcessesRealEvent(t *testing.T) {
	h, processed := handler(t)
	other := `{"type":"applicant.created"}`
	if code := deliverBody(h, "evt-real", other); code != http.StatusOK {
		t.Fatalf("planted delivery code %d; want 200", code)
	}

	code := deliver(h, "evt-real", now, sign(now, body))

	if code != http.StatusOK || processed.Load() != 2 {
		t.Fatalf("code %d, processed %d; want 200 and 2", code, processed.Load())
	}
}

func deliverBody(h http.Handler, id, payload string) int {
	req := httptest.NewRequest(http.MethodPost, "/webhooks/kyc", strings.NewReader(payload))
	req.Header.Set(inbox.HeaderEventID, id)
	req.Header.Set(inbox.HeaderTimestamp, strconv.FormatInt(now.Unix(), 10))
	req.Header.Set(inbox.HeaderSignature, sign(now, payload))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}
