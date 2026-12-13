package telemetry_test

import (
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
