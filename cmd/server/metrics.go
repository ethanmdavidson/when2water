/* Much of this code is copied from https://github.com/ansrivas/fiberprometheus */

//
// Copyright (c) 2021-present Ankur Srivastava and Contributors
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.
package main

import (
	"github.com/prometheus/client_golang/prometheus"
)

type metrics struct {
	requestsTotal   *prometheus.CounterVec
	requestDuration *prometheus.HistogramVec
}

func initMetrics(registry *prometheus.Registry) *metrics {
	result := metrics{
		requestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name:        "server_http_requests_total",
				Help:        "Count all http requests by status code, method and path.",
			},
			[]string{"status_code", "method", "path"},
		),
		requestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:        "server_http_request_duration_seconds",
			Help:        "Duration of all HTTP requests by status code, method and path.",
			Buckets: []float64{
				0.000001, // 1µs
				0.000003,
				0.000005,
				0.000008,
				0.00001, // 10µs
				0.00003,
				0.00005,
				0.00008,
				0.0001, // 100µs
				0.0003,
				0.0005,
				0.0008,
				0.001, // 1ms
				0.003,
				0.005,
				0.008,
				0.01, // 10ms
				0.03,
				0.05,
				0.08,
				0.1, // 100 ms
				0.3,
				0.5,
				0.8,
				1.0, // 1s
				5.0,
				10.0, // 10s
				15.0,
				30.0,
			},
		}, []string{"status_code", "method", "path"},
		),
	}

	registry.MustRegister(result.requestsTotal, result.requestDuration)

	return &result
}
