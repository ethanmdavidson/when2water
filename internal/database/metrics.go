package database

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	locationPageTime = promauto.NewSummary(prometheus.SummaryOpts{
		Name:       "db_location_page_time",
		Help:       "A summary of location page load time in seconds",
		Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
	})
	insertDatapointTime = promauto.NewSummary(prometheus.SummaryOpts{
		Name:       "db_datapoint_ins_time",
		Help:       "A summary of datapoint insert time in seconds",
		Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
	})
	insertLocationTime = promauto.NewSummary(prometheus.SummaryOpts{
		Name:       "db_location_ins_time",
		Help:       "A summary of tracked_location insert time in seconds",
		Objectives: map[float64]float64{0.5: 0.05, 0.9: 0.01, 0.99: 0.001},
	})
)
