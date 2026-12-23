package metrics

import (
	"context"
	"errors"
	"fmt"
	"learnflow_backend/internal/infrastructure/logger"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const serverShutdownTimeout = 5 * time.Second

// StartServer serves gatherer at GET /metrics on addr in the background, for processes that have no HTTP API of their
// own (the worker). It returns the function that stops the server; an empty addr starts nothing.
func StartServer(addr string, gatherer prometheus.Gatherer, log *logger.Logger) (stop func()) {
	if addr == "" {
		return func() {}
	}

	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(gatherer, promhttp.HandlerOpts{}))
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error(fmt.Errorf("metrics server: %w", err), map[string]any{"addr": addr})
		}
	}()

	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), serverShutdownTimeout)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			log.Error(fmt.Errorf("metrics server shutdown: %w", err), nil)
		}
	}
}
