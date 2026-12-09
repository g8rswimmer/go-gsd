package httpapi

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// A small Prometheus exposition: request counts and latencies by route, the
// background job queue, and the connection pool. Hand-written because that is
// all the MVP needs and it keeps the dependency list short.

var latencyBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type routeKey struct{ method, route string }
type countKey struct {
	method, route string
	status        int
}
type latency struct {
	counts []uint64 // cumulative per bucket is computed at write time
	sum    float64
	n      uint64
}

type promMetrics struct {
	mu       sync.Mutex
	requests map[countKey]uint64
	latency  map[routeKey]*latency
	inFlight atomic.Int64
	started  time.Time
}

func newPromMetrics() *promMetrics {
	return &promMetrics{requests: map[countKey]uint64{}, latency: map[routeKey]*latency{}, started: time.Now()}
}

func (m *promMetrics) observe(method, route string, status int, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests[countKey{method, route, status}]++
	l := m.latency[routeKey{method, route}]
	if l == nil {
		l = &latency{counts: make([]uint64, len(latencyBuckets))}
		m.latency[routeKey{method, route}] = l
	}
	secs := d.Seconds()
	for i, b := range latencyBuckets {
		if secs <= b {
			l.counts[i]++
			break
		}
	}
	l.sum += secs
	l.n++
}

// instrument records every request under the route pattern it matched, so
// /tickets/GSD-1 and /tickets/GSD-2 are one series.
func (m *promMetrics) instrument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		start := time.Now()
		m.inFlight.Add(1)
		defer m.inFlight.Add(-1)
		next.ServeHTTP(ww, r)
		route := "other" // the web UI's files and unknown paths
		if rc := chi.RouteContext(r.Context()); rc != nil {
			if p := rc.RoutePattern(); p != "" && p != "/*" {
				route = p
			}
		}
		if strings.HasSuffix(route, "/events") {
			return // a live stream lasts as long as its viewer stays; its duration says nothing about latency
		}
		status := ww.Status()
		if status == 0 {
			status = http.StatusOK
		}
		m.observe(r.Method, route, status, time.Since(start))
	})
}

func esc(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s)
}

func (s *Server) metricsHandler(m *promMetrics) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.MetricsToken)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="gsd-metrics"`)
			problem(w, http.StatusUnauthorized, "present the metrics token as Authorization: Bearer ...")
			return
		}
		var b strings.Builder
		b.WriteString("# HELP gsd_build_info The running version.\n# TYPE gsd_build_info gauge\n")
		fmt.Fprintf(&b, "gsd_build_info{version=\"%s\"} 1\n", esc(s.Version))
		b.WriteString("# HELP gsd_start_time_seconds When the server started, in Unix time.\n# TYPE gsd_start_time_seconds gauge\n")
		fmt.Fprintf(&b, "gsd_start_time_seconds %d\n", m.started.Unix())
		b.WriteString("# HELP gsd_http_requests_in_flight Requests being served now.\n# TYPE gsd_http_requests_in_flight gauge\n")
		fmt.Fprintf(&b, "gsd_http_requests_in_flight %d\n", m.inFlight.Load())

		m.mu.Lock()
		counts := make([]countKey, 0, len(m.requests))
		for k := range m.requests {
			counts = append(counts, k)
		}
		sort.Slice(counts, func(i, j int) bool {
			a, c := counts[i], counts[j]
			return a.route+a.method+strconv.Itoa(a.status) < c.route+c.method+strconv.Itoa(c.status)
		})
		b.WriteString("# HELP gsd_http_requests_total Requests served, by route pattern and status.\n# TYPE gsd_http_requests_total counter\n")
		for _, k := range counts {
			fmt.Fprintf(&b, "gsd_http_requests_total{method=\"%s\",route=\"%s\",status=\"%d\"} %d\n", k.method, esc(k.route), k.status, m.requests[k])
		}
		keys := make([]routeKey, 0, len(m.latency))
		for k := range m.latency {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i].route+keys[i].method < keys[j].route+keys[j].method })
		b.WriteString("# HELP gsd_http_request_duration_seconds Time to serve a request, by route pattern.\n# TYPE gsd_http_request_duration_seconds histogram\n")
		for _, k := range keys {
			l := m.latency[k]
			var cum uint64
			for i, le := range latencyBuckets {
				cum += l.counts[i]
				fmt.Fprintf(&b, "gsd_http_request_duration_seconds_bucket{method=\"%s\",route=\"%s\",le=\"%g\"} %d\n", k.method, esc(k.route), le, cum)
			}
			fmt.Fprintf(&b, "gsd_http_request_duration_seconds_bucket{method=\"%s\",route=\"%s\",le=\"+Inf\"} %d\n", k.method, esc(k.route), l.n)
			fmt.Fprintf(&b, "gsd_http_request_duration_seconds_sum{method=\"%s\",route=\"%s\"} %g\n", k.method, esc(k.route), l.sum)
			fmt.Fprintf(&b, "gsd_http_request_duration_seconds_count{method=\"%s\",route=\"%s\"} %d\n", k.method, esc(k.route), l.n)
		}
		m.mu.Unlock()

		if s.Store != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if jobs, err := s.Store.JobCounts(ctx); err == nil {
				for _, st := range []string{"pending", "running", "done", "failed"} { // a state with no jobs is zero, not absent
					if _, ok := jobs[st]; !ok {
						jobs[st] = 0
					}
				}
				b.WriteString("# HELP gsd_jobs Background jobs by state (pending, running, done, failed).\n# TYPE gsd_jobs gauge\n")
				states := make([]string, 0, len(jobs))
				for st := range jobs {
					states = append(states, st)
				}
				sort.Strings(states)
				for _, st := range states {
					fmt.Fprintf(&b, "gsd_jobs{state=\"%s\"} %d\n", esc(st), jobs[st])
				}
			}
			inUse, idle, max := s.Store.PoolStats()
			b.WriteString("# HELP gsd_db_connections Database connections: in use, idle, and the pool's maximum.\n# TYPE gsd_db_connections gauge\n")
			fmt.Fprintf(&b, "gsd_db_connections{state=\"in_use\"} %d\ngsd_db_connections{state=\"idle\"} %d\ngsd_db_connections{state=\"max\"} %d\n", inUse, idle, max)
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(b.String()))
	}
}
