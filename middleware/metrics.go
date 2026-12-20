package middleware

import (
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"sync/atomic"
	"time"
)

// Metrics counts requests, errors and response times in memory, with
// atomic counters and a fixed set of labels (method and status class, never
// the path), so it costs a few nanoseconds per request and its memory never
// grows. It is off unless you add it; foundation adds it when
// METRICS_ENABLED=true. Serve Handler in the Prometheus text format.
type Metrics struct {
	start    time.Time
	inFlight atomic.Int64
	counts   [len(metricMethods)][6]atomic.Int64 // method x status class (1xx..5xx, other)
	buckets  [len(latencyBuckets) + 1]atomic.Int64
	sumMicro atomic.Int64
}

var metricMethods = [...]string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "OTHER"}

// latencyBuckets are upper bounds in seconds.
var latencyBuckets = [...]float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}

// NewMetrics makes an empty set of counters.
func NewMetrics() *Metrics { return &Metrics{start: time.Now()} }

func methodIndex(m string) int {
	for i, x := range metricMethods[:len(metricMethods)-1] {
		if x == m {
			return i
		}
	}
	return len(metricMethods) - 1
}

// Middleware counts every request that passes through it. Long streams
// (SSE, WebSocket) count when they end.
func (m *Metrics) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		m.inFlight.Add(1)
		rec := &recorder{ResponseWriter: w}
		defer func() {
			m.inFlight.Add(-1)
			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}
			class := status/100 - 1
			if class < 0 || class > 4 {
				class = 5
			}
			m.counts[methodIndex(r.Method)][class].Add(1)
			d := time.Since(start)
			m.sumMicro.Add(d.Microseconds())
			i := 0
			for i < len(latencyBuckets) && d.Seconds() > latencyBuckets[i] {
				i++
			}
			m.buckets[i].Add(1)
		}()
		next.ServeHTTP(rec, r)
	})
}

// Write prints the counters in the Prometheus text format.
func (m *Metrics) Write(w io.Writer) {
	fmt.Fprintln(w, "# HELP arves_http_requests_total Requests by method and status class.")
	fmt.Fprintln(w, "# TYPE arves_http_requests_total counter")
	classes := [...]string{"1xx", "2xx", "3xx", "4xx", "5xx", "other"}
	var errors int64
	for mi, method := range metricMethods {
		for ci, class := range classes {
			n := m.counts[mi][ci].Load()
			if n == 0 {
				continue
			}
			if ci == 4 {
				errors += n
			}
			fmt.Fprintf(w, "arves_http_requests_total{method=%q,code=%q} %d\n", method, class, n)
		}
	}
	fmt.Fprintln(w, "# HELP arves_http_errors_total Responses with a 5xx status.")
	fmt.Fprintln(w, "# TYPE arves_http_errors_total counter")
	fmt.Fprintf(w, "arves_http_errors_total %d\n", errors)
	fmt.Fprintln(w, "# HELP arves_http_request_duration_seconds Time to answer a request.")
	fmt.Fprintln(w, "# TYPE arves_http_request_duration_seconds histogram")
	var total int64
	for i, le := range latencyBuckets {
		total += m.buckets[i].Load()
		fmt.Fprintf(w, "arves_http_request_duration_seconds_bucket{le=%q} %d\n", strconv.FormatFloat(le, 'f', -1, 64), total)
	}
	total += m.buckets[len(latencyBuckets)].Load()
	fmt.Fprintf(w, "arves_http_request_duration_seconds_bucket{le=\"+Inf\"} %d\n", total)
	fmt.Fprintf(w, "arves_http_request_duration_seconds_sum %g\n", float64(m.sumMicro.Load())/1e6)
	fmt.Fprintf(w, "arves_http_request_duration_seconds_count %d\n", total)
	fmt.Fprintln(w, "# TYPE arves_http_in_flight gauge")
	fmt.Fprintf(w, "arves_http_in_flight %d\n", m.inFlight.Load())
	fmt.Fprintln(w, "# TYPE arves_goroutines gauge")
	fmt.Fprintf(w, "arves_goroutines %d\n", runtime.NumGoroutine())
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	fmt.Fprintln(w, "# TYPE arves_heap_bytes gauge")
	fmt.Fprintf(w, "arves_heap_bytes %d\n", ms.HeapAlloc)
	fmt.Fprintln(w, "# TYPE arves_uptime_seconds gauge")
	fmt.Fprintf(w, "arves_uptime_seconds %d\n", int64(time.Since(m.start).Seconds()))
}

// Handler serves the metrics. With token set it needs
// "Authorization: Bearer <token>"; without, only requests from this machine
// (loopback) get them, so the numbers never leak to the internet by
// mistake.
func (m *Metrics) Handler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !metricsAllowed(r, token) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		w.Header().Set("Cache-Control", "no-store")
		m.Write(w)
	})
}
