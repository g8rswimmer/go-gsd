package httpapi

import (
	"bytes"
	"net/http"
	"runtime"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Reports replay a project's whole history, which takes a few hundred
// milliseconds at 50,000 tickets and holds the CPU while it does. They answer the
// same for everyone who may view the project, and they are "as of today" at day
// granularity, so identical requests share one answer for a short while, and at
// most a few are computed at once so that boards and tickets stay quick while
// someone opens every report.
//
// A change made through this server shows in the next report: every successful write
// bumps a version that is part of the cache key. The time limit only bounds how long
// another server instance's changes can go unseen.

const maxCachedReports = 256

// reportSlots is how many reports may be computed at once: a quarter of the CPUs the
// process may use, at least one and at most four, so reports leave the rest of the
// machine to boards and tickets. (Go sizes GOMAXPROCS from the container's CPU limit.)
func reportSlots() int { return min(4, max(1, runtime.GOMAXPROCS(0)/4)) }

type cachedResponse struct {
	status  int
	header  http.Header
	body    []byte
	expires time.Time
}

type reportCache struct {
	version func() uint64 // changes whenever anything is written
	ttl     time.Duration
	now     func() time.Time
	mu      sync.Mutex
	items   map[string]cachedResponse
	group   singleflight.Group
	slots   chan struct{}
}

func newReportCache(ttl time.Duration, version func() uint64) *reportCache {
	return &reportCache{version: version, ttl: ttl, now: time.Now, items: map[string]cachedResponse{}, slots: make(chan struct{}, reportSlots())}
}

// bufferedWriter records a response so it can be replayed to everyone waiting on it.
type bufferedWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *bufferedWriter) Header() http.Header         { return b.header }
func (b *bufferedWriter) WriteHeader(code int)        { b.status = code }
func (b *bufferedWriter) Write(p []byte) (int, error) { return b.body.Write(p) }

// wrap serves GETs through the cache. ttl <= 0 turns the cache off but keeps the
// limit on how many reports are computed at once.
func (c *reportCache) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		key := strconv.FormatUint(c.version(), 10) + " " + r.URL.RequestURI()
		if c.ttl > 0 {
			c.mu.Lock()
			hit, ok := c.items[key]
			c.mu.Unlock()
			if ok && c.now().Before(hit.expires) {
				send(w, hit)
				return
			}
		}
		v, _, _ := c.group.Do(key, func() (any, error) {
			select {
			case c.slots <- struct{}{}:
				defer func() { <-c.slots }()
			case <-r.Context().Done():
				return cachedResponse{status: http.StatusServiceUnavailable, header: http.Header{}, body: []byte(`{"detail":"cancelled"}`)}, nil
			}
			bw := &bufferedWriter{header: http.Header{}, status: http.StatusOK}
			next.ServeHTTP(bw, r)
			resp := cachedResponse{status: bw.status, header: bw.header, body: bw.body.Bytes(), expires: c.now().Add(c.ttl)}
			if c.ttl > 0 && resp.status == http.StatusOK {
				c.store(key, resp)
			}
			return resp, nil
		})
		send(w, v.(cachedResponse))
	})
}

func (c *reportCache) store(key string, resp cachedResponse) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) >= maxCachedReports {
		now := c.now()
		for k, it := range c.items {
			if !now.Before(it.expires) {
				delete(c.items, k)
			}
		}
		if len(c.items) >= maxCachedReports {
			return
		}
	}
	c.items[key] = resp
}

func send(w http.ResponseWriter, resp cachedResponse) {
	for k, vs := range resp.header {
		w.Header()[k] = append([]string(nil), vs...)
	}
	w.WriteHeader(resp.status)
	_, _ = w.Write(resp.body)
}
