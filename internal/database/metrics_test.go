package database

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestPageCountGauge(t *testing.T) {
	handler, conn := setupConnection()

	var result float64
	conn.Get(&result, `pragma page_count`)
	metricResult := testutil.ToFloat64(handler.metrics.pageCount)
	if metricResult != result {
		t.Errorf("page count is %f but metric reports %f", result, metricResult)
	}
}

func TestPageSizeGauge(t *testing.T) {
	handler, conn := setupConnection()

	var result float64
	conn.Get(&result, `pragma page_size`)
	metricResult := testutil.ToFloat64(handler.metrics.pageSize)
	if metricResult != result {
		t.Errorf("page size is %f but metric reports %f", result, metricResult)
	}
}

func TestCacheSizeGauge(t *testing.T) {
	handler, conn := setupConnection()

	var result float64
	conn.Get(&result, `pragma cache_size`)
	metricResult := testutil.ToFloat64(handler.metrics.cacheSize)
	if metricResult != result {
		t.Errorf("cache size is %f but metric reports %f", result, metricResult)
	}
}
