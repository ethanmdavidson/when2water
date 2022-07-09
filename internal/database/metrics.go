package database

import (
	"github.com/prometheus/client_golang/prometheus"
)

type metrics struct {
	// app-specific metrics
	locationPageDuration    prometheus.Summary
	insertDatapointDuration prometheus.Summary
	insertLocationDuration  prometheus.Summary
	housekeepingDuration    prometheus.Summary
	trackedLocationCount    prometheus.GaugeFunc //these gauges run `select count()`, so I will probably end up
	datapointCount          prometheus.GaugeFunc // removing them, but it should be fine in the loader for now

	// sqlite metrics (might pull these out into their own module if they end up being useful)
	pageCount prometheus.GaugeFunc
	pageSize  prometheus.GaugeFunc
	cacheSize prometheus.GaugeFunc
}

func (b *SQLiteBus) initMetrics() *metrics {
	result := metrics{
		locationPageDuration: prometheus.NewSummary(prometheus.SummaryOpts{
			Name:       "db_location_page_duration",
			Help:       "A summary of location page load duration in seconds",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
		}),
		insertDatapointDuration: prometheus.NewSummary(prometheus.SummaryOpts{
			Name:       "db_datapoint_ins_duration",
			Help:       "A summary of datapoint insert duration in seconds",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
		}),
		insertLocationDuration: prometheus.NewSummary(prometheus.SummaryOpts{
			Name:       "db_location_ins_duration",
			Help:       "A summary of tracked_location insert duration in seconds",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
		}),
		housekeepingDuration: prometheus.NewSummary(prometheus.SummaryOpts{
			Name:       "db_housekeeping_duration",
			Help:       "A summary of housekeeping duration in seconds",
			Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
		}),
		trackedLocationCount: prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "db_location_count",
			Help: "Number of rows in tracked_location table",
		}, func() float64 {
			result := 0.0
			if b != nil && b.db != nil {
				_ = b.db.Get(&result, `select count() from tracked_location`)
			}
			return result
		}),
		datapointCount: prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "db_datapoint_count",
			Help: "Number of rows in datapoint table",
		}, func() float64 {
			result := 0.0
			if b != nil && b.db != nil {
				_ = b.db.Get(&result, `select count() from datapoint`)
			}
			return result
		}),
		pageCount: prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "db_page_count",
			Help: "Number of pages (see page_count pragma)",
		}, func() float64 {
			result := 0.0
			if b != nil && b.db != nil {
				_ = b.db.Get(&result, `pragma page_count`)
			}
			return result
		}),
		pageSize: prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "db_page_size",
			Help: "Size of pages (see page_size pragma)",
		}, func() float64 {
			result := 0.0
			if b != nil && b.db != nil {
				_ = b.db.Get(&result, `pragma page_size`)
			}
			return result
		}),
		cacheSize: prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name: "db_cache_size",
			Help: "Max number of pages in cache (see cache_size pragma)",
		}, func() float64 {
			result := 0.0
			if b != nil && b.db != nil {
				_ = b.db.Get(&result, `pragma cache_size`)
			}
			return result
		}),
	}
	b.obs.Prom.MustRegister(
		result.locationPageDuration,
		result.insertDatapointDuration,
		result.insertLocationDuration,
		result.housekeepingDuration,
		result.trackedLocationCount,
		result.datapointCount,
		result.pageCount,
		result.pageSize,
		result.cacheSize)

	return &result
}
