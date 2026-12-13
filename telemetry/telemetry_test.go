package telemetry_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openmindednewby/go-kit/telemetry"
	"github.com/openmindednewby/go-kit/telemetry/telemetrytest"
)

func TestRedact_WhenLogged_HidesValue(t *testing.T) {
	rec := telemetrytest.New()

	rec.Logger().Info("address added", "value", telemetry.Redact("bc1qsecretaddress"))

	line := strings.Join(rec.Lines(), "\n")
	if strings.Contains(line, "bc1qsecretaddress") || !strings.Contains(line, telemetry.RedactedText) {
		t.Fatalf("log line = %s", line)
	}
}

func TestRedact_WhenFormatted_HidesValue(t *testing.T) {
	value := telemetry.Redact("bc1qsecretaddress")

	got := value.String()

	if got != telemetry.RedactedText {
		t.Fatalf("String() = %q", got)
	}
}

func TestRecord_WithSpan_ReturnsNameAndAttributes(t *testing.T) {
	rec := telemetrytest.New()

	rec.Record("addressbook.add", map[string]string{"tenant": "t1", "outcome": "ok"})

	names, attrs := rec.SpanNames(), rec.SpanAttributes()
	if len(names) != 1 || names[0] != "addressbook.add" {
		t.Fatalf("names = %v", names)
	}
	if strings.Join(attrs, ",") != "outcome=ok,tenant=t1" {
		t.Fatalf("attributes = %v", attrs)
	}
}

func TestStart_WithLogInsideSpan_WritesSpanTraceID(t *testing.T) {
	rec := telemetrytest.New()
	logger := rec.Logger()

	ctx, end := telemetry.Start(context.Background(), logger, "addressbook.list", map[string]string{"outcome": "ok"})
	logger.InfoContext(ctx, "listed")
	end()

	var line map[string]any
	if err := json.Unmarshal([]byte(rec.Lines()[0]), &line); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if id, _ := line["trace_id"].(string); len(id) != 32 || id != telemetry.TraceID(ctx) {
		t.Fatalf("trace_id = %v, want the span trace id %q", line["trace_id"], telemetry.TraceID(ctx))
	}
	if names := rec.SpanNames(); len(names) != 1 || names[0] != "addressbook.list" {
		t.Fatalf("spans = %v", names)
	}
}

func TestLogger_WithoutSpan_WritesEmptyTraceID(t *testing.T) {
	rec := telemetrytest.New()

	rec.Logger().With("service", "kit").Info("started")

	if !strings.Contains(rec.Lines()[0], `"trace_id":""`) {
		t.Fatalf("line = %s, want an empty trace_id key", rec.Lines()[0])
	}
}

func TestHTTP_WithRequest_RecordsServerSpanAndDuration(t *testing.T) {
	rec := telemetrytest.New()
	metrics := telemetry.NewMetrics()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	handler := telemetry.HTTP(rec.Logger(), metrics)(mux)

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ping", nil))

	scrape := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	want := `http_server_request_duration_seconds_count{http_request_method="GET",http_response_status_code="418",http_route="GET /ping"} 1`
	if !strings.Contains(scrape.Body.String(), want) {
		t.Fatalf("metrics missing %s:\n%s", want, scrape.Body.String())
	}
	if names := rec.SpanNames(); len(names) != 1 || names[0] != "HTTP GET" {
		t.Fatalf("spans = %v, want [HTTP GET]", names)
	}
}

func TestHTTP_WithUnknownMethod_RecordsOtherMethodAndNoRawPath(t *testing.T) {
	rec := telemetrytest.New()
	metrics := telemetry.NewMetrics()
	handler := telemetry.HTTP(rec.Logger(), metrics)(http.NewServeMux())

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("FOO123", "/secret/raw-path-42", nil))

	scrape := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := scrape.Body.String()
	want := `http_server_request_duration_seconds_count{http_request_method="_OTHER",http_response_status_code="404",http_route="unmatched"} 1`
	if !strings.Contains(body, want) || strings.Contains(body, "FOO123") || strings.Contains(body, "raw-path-42") {
		t.Fatalf("metrics want %s and no raw method or path:\n%s", want, body)
	}
	if names, attrs := rec.SpanNames(), strings.Join(rec.SpanAttributes(), ","); len(names) != 1 || names[0] != "HTTP _OTHER" || strings.Contains(attrs, "FOO123") {
		t.Fatalf("spans = %v attrs = %s, want [HTTP _OTHER] without FOO123", names, attrs)
	}
}
