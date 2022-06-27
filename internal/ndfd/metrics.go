package ndfd

import (
	"github.com/machinerychorus/when2water/internal/observe"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

type metrics struct {
	latency      prometheus.Summary
	responseSize prometheus.Summary
}

func initMetrics(obs *observe.Observer) metrics {
	result := metrics{
		latency: promauto.NewSummary(prometheus.SummaryOpts{
			Name:       "ndfd_latency",
			Help:       "A summary of NDFD API request latency in seconds",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
		}),
		responseSize: promauto.NewSummary(prometheus.SummaryOpts{
			Name:       "ndfd_resp_size",
			Help:       "A summary of NDFD API response size in bytes",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
		}),
	}
	obs.Prom.MustRegister(result.latency)
	obs.Prom.MustRegister(result.responseSize)
	return result
}
