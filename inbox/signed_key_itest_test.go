package inbox_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/clock"
	"github.com/openmindednewby/go-kit/inbox"
	"github.com/openmindednewby/go-kit/pgtest"
)

const window = 5 * time.Minute

type rig struct {
	db      *pgtest.DB
	clock   *clock.Fake
	handler http.Handler
	mu      sync.Mutex
	events  []inbox.Event
}

func newRig(t *testing.T, bodyEventID func([]byte) string) *rig {
	t.Helper()
	r := &rig{db: pgtest.New(t, inbox.Migrations()), clock: &clock.Fake{At: now}}
	cfg := inbox.Config{Provider: "kyc", Secret: secret, Clock: r.clock, Window: window, BodyEventID: bodyEventID}
	r.handler = inbox.Handler(inbox.NewStore(r.db.Pool()), cfg, func(_ context.Context, e inbox.Event) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.events = append(r.events, e)
		return nil
	})
	return r
}

func (r *rig) send(headerID string, signedAt time.Time, payload string) int {
	req := httptest.NewRequest(http.MethodPost, "/webhooks/kyc", strings.NewReader(payload))
	req.Header.Set(inbox.HeaderEventID, headerID)
	req.Header.Set(inbox.HeaderTimestamp, strconv.FormatInt(signedAt.Unix(), 10))
	req.Header.Set(inbox.HeaderSignature, sign(signedAt, payload))
	rec := httptest.NewRecorder()
	r.handler.ServeHTTP(rec, req)
	return rec.Code
}

func (r *rig) processed() []inbox.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]inbox.Event(nil), r.events...)
}

func jsonID(body []byte) string {
	var v struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	return v.ID
}

func TestDeliver_WithSameBodyAtNewSignedTime_ProcessesBoth(t *testing.T) {
	r := newRig(t, nil)
	later := now.Add(time.Minute)

	first := r.send("evt-1", now, body)
	resent := r.send("evt-1", later, body)

	if first != http.StatusOK || resent != http.StatusOK || len(r.processed()) != 2 {
		t.Fatalf("codes %d, %d, processed %d; want 200, 200 and 2", first, resent, len(r.processed()))
	}
}

func TestDeliver_WithoutBodyEventID_PassesNoUnsignedHeaderIDToProcess(t *testing.T) {
	r := newRig(t, nil)

	code := r.send("evt-from-header", now, body)

	got := r.processed()
	if code != http.StatusOK || len(got) != 1 || got[0].ID != "" {
		t.Fatalf("code %d, events %+v; want 200 and one event with empty ID", code, got)
	}
}

func TestDeliver_WithBodyEventID_PassesSignedBodyIDToProcess(t *testing.T) {
	r := newRig(t, jsonID)
	payload := `{"id":"evt-signed","type":"applicant.reviewed"}`

	code := r.send("evt-from-header", now, payload)

	got := r.processed()
	if code != http.StatusOK || len(got) != 1 || got[0].ID != "evt-signed" {
		t.Fatalf("code %d, events %+v; want 200 and one event with ID evt-signed", code, got)
	}
}

func TestDeliver_WithReplayAtEdgeOfWindow_ProcessesOnce(t *testing.T) {
	r := newRig(t, nil)
	if code := r.send("evt-1", now, body); code != http.StatusOK {
		t.Fatalf("first delivery code %d; want 200", code)
	}
	r.clock.Set(now.Add(window))

	code := r.send("evt-1", now, body)

	if code != http.StatusOK || len(r.processed()) != 1 {
		t.Fatalf("code %d, processed %d; want 200 and 1", code, len(r.processed()))
	}
}

func TestDeliver_WithRowSignedBeforeWindowPlusMargin_PrunesIt(t *testing.T) {
	r := newRig(t, nil)
	if code := r.send("evt-1", now, body); code != http.StatusOK {
		t.Fatalf("first delivery code %d; want 200", code)
	}
	later := now.Add(window + time.Hour)
	r.clock.Set(later)

	code := r.send("evt-2", later, `{"type":"applicant.created"}`)

	rows := r.db.Count(t, "SELECT count(*) FROM inbox_events WHERE signed_at < $1", later)
	if code != http.StatusOK || rows != 0 {
		t.Fatalf("code %d, old rows %d; want 200 and 0", code, rows)
	}
}
