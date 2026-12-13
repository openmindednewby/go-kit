package telemetry_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openmindednewby/go-kit/telemetry"
	"github.com/prometheus/client_golang/prometheus"
)

func TestRegister_WithServiceCollector_ServesItOnMetrics(t *testing.T) {
	metrics := telemetry.NewMetrics()
	imbalance := prometheus.NewGauge(prometheus.GaugeOpts{Name: "ledger_imbalance_minor_units", Help: "Ledger imbalance."})
	imbalance.Set(7)

	err := metrics.Register(imbalance)

	scrape := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if err != nil || !strings.Contains(scrape.Body.String(), "ledger_imbalance_minor_units 7") {
		t.Fatalf("err = %v, metrics missing ledger_imbalance_minor_units 7:\n%s", err, scrape.Body.String())
	}
}

func TestRegister_WithDuplicateName_ReturnsError(t *testing.T) {
	metrics := telemetry.NewMetrics()
	duplicate := prometheus.NewCounter(prometheus.CounterOpts{Name: "http_server_request_duration_seconds", Help: "Clash."})

	err := metrics.Register(duplicate)

	if err == nil {
		t.Fatal("err = nil; want a registration error for a name the kit already serves")
	}
}
