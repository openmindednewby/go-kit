package telemetry_test

import (
	"errors"
	"testing"

	"github.com/openmindednewby/go-kit/telemetry"
	"github.com/prometheus/client_golang/prometheus"
)

func TestRegister_WithUnboundedVariableLabel_ReturnsUnboundedLabelError(t *testing.T) {
	for _, label := range []string{"user_id", "sub", "address"} {
		t.Run(label, func(t *testing.T) {
			metrics := telemetry.NewMetrics()
			vec := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "orders_total", Help: "Orders."}, []string{"outcome", label})

			err := metrics.Register(vec)

			if !errors.Is(err, telemetry.ErrUnboundedLabel) {
				t.Fatalf("Register with label %q: err = %v; want ErrUnboundedLabel", label, err)
			}
		})
	}
}

func TestRegister_WithUnboundedConstLabel_ReturnsUnboundedLabelError(t *testing.T) {
	metrics := telemetry.NewMetrics()
	counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "logins_total", Help: "Logins.", ConstLabels: prometheus.Labels{"sub": "u-1"}})

	err := metrics.Register(counter)

	if !errors.Is(err, telemetry.ErrUnboundedLabel) {
		t.Fatalf("Register with const label sub: err = %v; want ErrUnboundedLabel", err)
	}
}

func TestRegister_WithBoundedLabels_Registers(t *testing.T) {
	metrics := telemetry.NewMetrics()
	bounded := []string{"pair", "market", "module", "outcome", "route", "method", "status"}
	vec := prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "work_seconds", Help: "Work."}, bounded)

	err := metrics.Register(vec)

	if err != nil {
		t.Fatalf("Register with labels %v: %v; want nil", bounded, err)
	}
}
