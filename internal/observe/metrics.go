package observe

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// PrometheusServer runs a basic webserver for serving prometheus metrics.
// It will only have one endpoint (/metrics). This function blocks until
// the server encounters an error or the context is cancelled.
func PrometheusServer(obs *Observer, ctx context.Context, port string) {
	if port == "" {
		port = "4444"
	}
	obs.Log.Info().Msgf("Starting prometheus server on port %s", port)
	http.Handle("/metrics", promhttp.HandlerFor(obs.Prom, promhttp.HandlerOpts{
		EnableOpenMetrics: true,
	}))
	server := &http.Server{Addr: ":" + port, Handler: nil}
	crashed := make(chan error, 1)
	go func() {
		err := server.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			crashed <- err
		}
	}()

	select {
	case <-ctx.Done():
		obs.Log.Info().Msg("Prometheus context is finished")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			obs.ReportError(err, "Prometheus server did not shut down gracefully")
		}
	case err := <-crashed:
		obs.ReportError(err, "Prometheus server has crashed")
	}
	obs.Log.Info().Msg("Prometheus job is exiting")
}
