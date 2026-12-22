package metrics

import (
	"errors"
	"fmt"
	"learnflow_backend/internal/infrastructure/logger"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// failureLogInterval keeps a failing source from logging on every scrape: each collector logs at most once per interval.
const failureLogInterval = time.Minute

// collectFailures counts failed scrape-time refreshes and logs them, rate limited per collector.
type collectFailures struct {
	counter *prometheus.CounterVec
	log     *logger.Logger
	mu      sync.Mutex
	logged  map[string]time.Time
}

// newCollectFailures returns the failure recorder; the counter is shared by all collectors on reg.
func newCollectFailures(reg prometheus.Registerer, log *logger.Logger) *collectFailures {
	return &collectFailures{counter: collectErrors(reg), log: log, logged: map[string]time.Time{}}
}

func (f *collectFailures) record(collector string, err error) {
	f.counter.WithLabelValues(collector).Inc()
	if f.log == nil {
		return
	}

	f.mu.Lock()
	due := time.Since(f.logged[collector]) >= failureLogInterval
	if due {
		f.logged[collector] = time.Now()
	}
	f.mu.Unlock()

	if due {
		f.log.Error(fmt.Errorf("metrics: %s refresh failed: %w", collector, err), map[string]any{"collector": collector})
	}
}

// collectErrors returns the shared counter of failed scrape-time refreshes, registering it on first use with reg.
func collectErrors(reg prometheus.Registerer) *prometheus.CounterVec {
	counter := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "metrics_collect_errors_total", Help: "Failed scrape-time refreshes of the backlog and business metrics.",
	}, []string{"collector"})

	if err := reg.Register(counter); err != nil {
		var already prometheus.AlreadyRegisteredError
		if errors.As(err, &already) {
			if existing, ok := already.ExistingCollector.(*prometheus.CounterVec); ok {
				return existing
			}
		}
		panic(err)
	}

	return counter
}
