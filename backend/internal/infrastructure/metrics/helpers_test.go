package metrics

import (
	"testing"

	"learnflow_backend/internal/shared/testutil"

	"github.com/prometheus/client_golang/prometheus"
)

func sample(t *testing.T, reg *prometheus.Registry, name string, labels map[string]string) (value float64, ok bool) {
	t.Helper()

	return testutil.MetricValue(t, reg, name, labels)
}

func familyNames(t *testing.T, reg *prometheus.Registry) map[string]bool {
	t.Helper()

	return testutil.MetricNames(t, reg)
}
