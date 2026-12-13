package telemetry

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
)

// ErrUnboundedLabel reports a collector whose metric carries a label outside the bounded set.
var ErrUnboundedLabel = errors.New("telemetry: metric label outside the bounded set")

var (
	descLabels     = regexp.MustCompile(`constLabels: \{(.*)\}, variableLabels: \{(.*)\}\}$`)
	constLabelName = regexp.MustCompile(`(?:^|,)([a-zA-Z_][a-zA-Z0-9_]*)=`)
)

func bounded(label string) bool {
	switch label {
	case "pair", "market", "module", "outcome", "route", "method", "status":
		return true
	default:
		return false
	}
}

func checkLabels(c prometheus.Collector) error {
	descs := make(chan *prometheus.Desc)
	go func() {
		c.Describe(descs)
		close(descs)
	}()
	var err error
	for desc := range descs {
		if err == nil {
			err = checkDesc(desc)
		}
	}
	return err
}

func checkDesc(desc *prometheus.Desc) error {
	parts := descLabels.FindStringSubmatch(desc.String())
	if parts == nil {
		return fmt.Errorf("%w: cannot read the labels of %s", ErrUnboundedLabel, desc)
	}
	var names []string
	for _, match := range constLabelName.FindAllStringSubmatch(parts[1], -1) {
		names = append(names, match[1])
	}
	for _, name := range strings.Split(parts[2], ",") {
		if name = strings.TrimSuffix(strings.TrimPrefix(name, "c("), ")"); name != "" {
			names = append(names, name)
		}
	}
	for _, name := range names {
		if !bounded(name) {
			return fmt.Errorf("%w: %q on %s", ErrUnboundedLabel, name, desc)
		}
	}
	return nil
}
