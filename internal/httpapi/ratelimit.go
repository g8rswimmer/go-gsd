package httpapi

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limits configures abuse protection. The zero value turns every limit off.
type Limits struct {
	Enabled bool
	// TrustProxy takes the client address from the last X-Forwarded-For entry,
	// which is the address a single trusted reverse proxy saw. Leave it off when
	// clients connect directly: the header is theirs to forge.
	TrustProxy bool
	// APIPerMinute caps requests per signed-in person; 0 means no cap.
	APIPerMinute int
	// Now replaces the clock in tests.
	Now func() time.Time
}

// The limits on guessing credentials. Only failures count, so a person who types
// their password right is never slowed down, and a script that is let in is
// governed by its own bucket instead.
const (
	loginFailuresPerEmail = 10
	loginFailuresPerIP    = 40
	failureWindow         = 15 * time.Minute

	tokenFailuresPerIP = 20 // bad intake tokens and bad webhook signatures
	tokenFailureWindow = time.Minute

	intakeBurst         = 30 // per token
	intakePerSecond     = 2.0
	apiBurstMultiplier  = 4 // a person may spend four minutes' worth at once
	maxTrackedKeys      = 50000
	maxFailureKeyLength = 256
)

// failures counts failed attempts per key in a fixed window.
type failures struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	now    func() time.Time
	m      map[string]*failure
}

type failure struct {
	count int
	start time.Time
}

func newFailures(max int, window time.Duration, now func() time.Time) *failures {
	return &failures{max: max, window: window, now: now, m: map[string]*failure{}}
}

// blocked reports whether key has used up its failures, and for how much longer.
func (f *failures) blocked(key string) (time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.m[key]
	if e == nil {
		return 0, false
	}
	if left := e.start.Add(f.window).Sub(f.now()); left > 0 {
		return left, e.count >= f.max
	}
	delete(f.m, key)
	return 0, false
}

func (f *failures) record(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	if len(f.m) >= maxTrackedKeys {
		for k, e := range f.m { // forget what has expired; under attack this is bounded work per call
			if !e.start.Add(f.window).After(now) {
				delete(f.m, k)
			}
		}
		if len(f.m) >= maxTrackedKeys {
			return
		}
	}
	e := f.m[key]
	if e == nil || !e.start.Add(f.window).After(now) {
		e = &failure{start: now}
		f.m[key] = e
	}
	e.count++
}

func (f *failures) reset(key string) {
	f.mu.Lock()
	delete(f.m, key)
	f.mu.Unlock()
}

// buckets is a token bucket per key.
type buckets struct {
	mu    sync.Mutex
	rate  float64 // tokens per second
	burst float64
	now   func() time.Time
	m     map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newBuckets(perSecond float64, burst int, now func() time.Time) *buckets {
	return &buckets{rate: perSecond, burst: float64(burst), now: now, m: map[string]*bucket{}}
}

// take spends one token, or says how long until there is one.
func (b *buckets) take(key string) (time.Duration, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	e := b.m[key]
	if e == nil {
		if len(b.m) >= maxTrackedKeys {
			for k, o := range b.m { // a bucket idle long enough to refill is the same as no bucket
				if now.Sub(o.last).Seconds()*b.rate >= b.burst {
					delete(b.m, k)
				}
			}
		}
		e = &bucket{tokens: b.burst, last: now}
		b.m[key] = e
	}
	e.tokens = math.Min(b.burst, e.tokens+now.Sub(e.last).Seconds()*b.rate)
	e.last = now
	if e.tokens >= 1 {
		e.tokens--
		return 0, true
	}
	return time.Duration((1 - e.tokens) / b.rate * float64(time.Second)), false
}

// limiters are the server's rate limits; every one is nil when limits are off.
type limiters struct {
	loginEmail *failures
	loginIP    *failures
	tokenIP    *failures // intake tokens and GitHub signatures
	intake     *buckets
	api        *buckets
	trustProxy bool
}

func newLimiters(l Limits) *limiters {
	if !l.Enabled {
		return &limiters{}
	}
	now := l.Now
	if now == nil {
		now = time.Now
	}
	out := &limiters{
		loginEmail: newFailures(loginFailuresPerEmail, failureWindow, now),
		loginIP:    newFailures(loginFailuresPerIP, failureWindow, now),
		tokenIP:    newFailures(tokenFailuresPerIP, tokenFailureWindow, now),
		intake:     newBuckets(intakePerSecond, intakeBurst, now),
		trustProxy: l.TrustProxy,
	}
	if l.APIPerMinute > 0 {
		out.api = newBuckets(float64(l.APIPerMinute)/60, l.APIPerMinute/60*apiBurstMultiplier+10, now)
	}
	return out
}

// clientIP is the address a request came from.
func (l *limiters) clientIP(r *http.Request) string {
	if l.trustProxy {
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			parts := strings.Split(fwd, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return truncate(ip)
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return truncate(r.RemoteAddr)
	}
	return host
}

func truncate(s string) string {
	if len(s) > maxFailureKeyLength {
		return s[:maxFailureKeyLength]
	}
	return s
}

// tooMany answers 429 and says when to try again.
func tooMany(w http.ResponseWriter, wait time.Duration, what string) {
	secs := int(math.Ceil(wait.Seconds()))
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	problem(w, http.StatusTooManyRequests, what+": try again in "+wait.Round(time.Second).String())
}

// limitAPI caps how fast one signed-in person can call the API.
func (s *Server) limitAPI(next http.Handler) http.Handler {
	if s.limits.api == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wait, ok := s.limits.api.take(strconv.FormatInt(userFrom(r.Context()).ID, 10)); !ok {
			tooMany(w, wait, "too many requests")
			return
		}
		next.ServeHTTP(w, r)
	})
}
