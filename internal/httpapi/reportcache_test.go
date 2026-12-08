package httpapi

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func get(c http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestReportCacheReusesAndExpires(t *testing.T) {
	var calls atomic.Int32
	c := newReportCache(time.Minute, func() uint64 { return 0 })
	clock := &fakeClock{t: time.Unix(5000, 0)}
	c.now = clock.now
	h := c.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"n":` + r.URL.Query().Get("project") + `}`))
	}))

	first := get(h, "/metrics/cfd?project=1")
	second := get(h, "/metrics/cfd?project=1")
	if calls.Load() != 1 || first.Body.String() != second.Body.String() || second.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("calls = %d, bodies %q / %q", calls.Load(), first.Body, second.Body)
	}
	if get(h, "/metrics/cfd?project=2").Body.String() == first.Body.String() {
		t.Fatal("a different query got the same answer")
	}
	clock.advance(61 * time.Second)
	get(h, "/metrics/cfd?project=1")
	if calls.Load() != 3 {
		t.Fatalf("calls after expiry = %d, want 3", calls.Load())
	}
}

// A change made through the server shows in the next report, however fresh the cached one is.
func TestReportCacheIsInvalidatedByWrites(t *testing.T) {
	var calls atomic.Int32
	var version atomic.Uint64
	h := newReportCache(time.Hour, version.Load).wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	get(h, "/x")
	get(h, "/x")
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1 before any write", calls.Load())
	}
	version.Add(1)
	get(h, "/x")
	get(h, "/x")
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2 after a write", calls.Load())
	}
}

func TestReportCacheKeepsErrorsOut(t *testing.T) {
	var calls atomic.Int32
	h := newReportCache(time.Minute, func() uint64 { return 0 }).wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "bad range", http.StatusBadRequest)
	}))
	for i := 0; i < 3; i++ {
		if rec := get(h, "/metrics/cfd?from=x"); rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d", rec.Code)
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("an error was cached: %d calls", calls.Load())
	}
}

func TestReportCacheOffStillComputes(t *testing.T) {
	var calls atomic.Int32
	h := newReportCache(0, func() uint64 { return 0 }).wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	get(h, "/x")
	get(h, "/x")
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2 with the cache off", calls.Load())
	}
}

// Many people asking for the same report at once cause one computation, and
// different reports never run more than reportSlots() at a time.
func TestReportCacheCoalescesAndBounds(t *testing.T) {
	var calls, running, peak atomic.Int32
	release := make(chan struct{})
	h := newReportCache(time.Minute, func() uint64 { return 0 }).wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		<-release
		running.Add(-1)
	}))

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ { // ten people, one report
		wg.Add(1)
		go func() { defer wg.Done(); get(h, "/same") }()
	}
	for i := 0; i < 6; i++ { // and six different reports (more than there are slots)
		wg.Add(1)
		go func() { defer wg.Done(); get(h, "/other"+string(rune('a'+i))) }()
	}
	deadline := time.Now().Add(2 * time.Second)
	for int(running.Load()) < reportSlots() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond) // let any extra computation start, if it is going to
	if got := int(running.Load()); got != reportSlots() {
		t.Errorf("%d computing at once, want exactly %d", got, reportSlots())
	}
	close(release)
	wg.Wait()
	if int(peak.Load()) > reportSlots() {
		t.Errorf("peak concurrency %d, limit %d", peak.Load(), reportSlots())
	}
	if calls.Load() != 7 { // /same once, six others once each
		t.Errorf("computations = %d, want 7", calls.Load())
	}
}
