package inbox_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmindednewby/go-kit/clock"
	"github.com/openmindednewby/go-kit/inbox"
	"github.com/openmindednewby/go-kit/pgtest"
)

var (
	secret = []byte("inbox-test-secret")
	now    = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
)

const body = `{"type":"applicant.reviewed"}`

func sign(ts time.Time, payload string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strconv.FormatInt(ts.Unix(), 10) + "." + payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func handler(t *testing.T) (http.Handler, *atomic.Int32) {
	t.Helper()
	db := pgtest.New(t, inbox.Migrations())
	var processed atomic.Int32
	cfg := inbox.Config{Provider: "kyc", Secret: secret, Clock: &clock.Fake{At: now}, Window: 5 * time.Minute}
	h := inbox.Handler(inbox.NewStore(db.Pool()), cfg, func(context.Context, inbox.Event) error {
		processed.Add(1)
		return nil
	})
	return h, &processed
}

func deliver(h http.Handler, id string, ts time.Time, signature string) int {
	req := httptest.NewRequest(http.MethodPost, "/webhooks/kyc", strings.NewReader(body))
	req.Header.Set(inbox.HeaderEventID, id)
	req.Header.Set(inbox.HeaderTimestamp, strconv.FormatInt(ts.Unix(), 10))
	req.Header.Set(inbox.HeaderSignature, signature)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestDeliver_WithDuplicateEventID_ProcessesOnce(t *testing.T) {
	h, processed := handler(t)

	first := deliver(h, "evt-1", now, sign(now, body))
	second := deliver(h, "evt-1", now, sign(now, body))

	if first != http.StatusOK || second != http.StatusOK || processed.Load() != 1 {
		t.Fatalf("codes %d, %d, processed %d; want 200, 200 and 1", first, second, processed.Load())
	}
}

func TestDeliver_WithBadSignature_Returns401WithoutEffect(t *testing.T) {
	h, processed := handler(t)

	code := deliver(h, "evt-2", now, sign(now, `{"type":"tampered"}`))

	if code != http.StatusUnauthorized || processed.Load() != 0 {
		t.Fatalf("code %d, processed %d; want 401 and 0", code, processed.Load())
	}
}

func TestDeliver_WithTimestampOutsideWindow_Returns401WithoutEffect(t *testing.T) {
	h, processed := handler(t)
	stale := now.Add(-6 * time.Minute)

	code := deliver(h, "evt-3", stale, sign(stale, body))

	if code != http.StatusUnauthorized || processed.Load() != 0 {
		t.Fatalf("code %d, processed %d; want 401 and 0", code, processed.Load())
	}
}
