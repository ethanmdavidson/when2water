package database

import (
	"github.com/prometheus/client_golang/prometheus"
)

type metrics struct {
	// app-specific metrics
	locationPageTime    prometheus.Summary
	insertDatapointTime prometheus.Summary
	insertLocationTime  prometheus.Summary

	// sqlite metrics (might pull these out into their own module if they end up being useful)
	pageCount prometheus.GaugeFunc
	pageSize  prometheus.GaugeFunc
	cacheSize prometheus.GaugeFunc
}

func (h *Handler) initMetrics() metrics {
	result := metrics{
		locationPageTime: prometheus.NewSummary(prometheus.SummaryOpts{
			Name:       "db_location_page_time",
			Help:       "A summary of location page load time in seconds",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
		}),
		insertDatapointTime: prometheus.NewSummary(prometheus.SummaryOpts{
			Name:       "db_datapoint_ins_time",
			Help:       "A summary of datapoint insert time in seconds",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
		}),
		insertLocationTime: prometheus.NewSummary(prometheus.SummaryOpts{
			Name:       "db_location_ins_time",
			Help:       "A summary of tracked_location insert time in seconds",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
		}),
		pageCount: prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "db_page_count",
			Help: "Number of pages (see page_count pragma)",
		}, func() float64 {
			result := 0.0
			if h != nil && h.db != nil {
				err := h.db.Get(&result, `pragma page_count`)
				if err != nil {
					h.obs.ReportError(err, "Could not get page_size metric")
				}
			}
			return result
		}),
		pageSize: prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "db_page_size",
			Help: "Size of pages (see page_size pragma)",
		}, func() float64 {
			result := 0.0
			if h != nil && h.db != nil {
				err := h.db.Get(&result, `pragma page_size`)
				if err != nil {
					h.obs.ReportError(err, "Could not get page_size metric")
				}
			}
			return result
		}),
		cacheSize: prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "db_cache_size",
			Help: "Max number of pages in cache (see cache_size pragma)",
		}, func() float64 {
			result := 0.0
			if h != nil && h.db != nil {
				err := h.db.Get(&result, `pragma cache_size`)
				if err != nil {
					h.obs.ReportError(err, "Could not get page_size metric")
				}
			}
			return result
		}),
	}
	h.obs.Prom.MustRegister(result.locationPageTime)
	h.obs.Prom.MustRegister(result.insertDatapointTime)
	h.obs.Prom.MustRegister(result.insertLocationTime)
	h.obs.Prom.MustRegister(result.pageCount)
	h.obs.Prom.MustRegister(result.pageSize)
	h.obs.Prom.MustRegister(result.cacheSize)

	return result
}
