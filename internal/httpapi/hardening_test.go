package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/replay"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func TestFailuresWindow(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	f := newFailures(3, time.Minute, clock.now)
	for i := 0; i < 2; i++ {
		f.record("a")
	}
	if _, blocked := f.blocked("a"); blocked {
		t.Fatal("blocked before the limit")
	}
	f.record("a")
	wait, blocked := f.blocked("a")
	if !blocked || wait <= 0 || wait > time.Minute {
		t.Fatalf("blocked = %v, wait = %v", blocked, wait)
	}
	if _, blocked := f.blocked("b"); blocked {
		t.Fatal("another key was blocked")
	}
	clock.advance(61 * time.Second)
	if _, blocked := f.blocked("a"); blocked {
		t.Fatal("still blocked after the window")
	}
	f.record("a")
	f.reset("a")
	f.record("a")
	if _, blocked := f.blocked("a"); blocked {
		t.Fatal("reset did not clear the count")
	}
}

func TestBucketsRefill(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	b := newBuckets(1, 3, clock.now) // one a second, three at once
	for i := 0; i < 3; i++ {
		if _, ok := b.take("k"); !ok {
			t.Fatalf("take %d refused inside the burst", i)
		}
	}
	wait, ok := b.take("k")
	if ok || wait <= 0 || wait > time.Second {
		t.Fatalf("fourth take: ok=%v wait=%v", ok, wait)
	}
	clock.advance(2 * time.Second)
	if _, ok := b.take("k"); !ok {
		t.Fatal("no token after two seconds")
	}
	if _, ok := b.take("other"); !ok {
		t.Fatal("another key shares the bucket")
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.7:5555"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 203.0.113.9")
	if got := (&limiters{}).clientIP(r); got != "10.0.0.7" {
		t.Errorf("without a trusted proxy = %q: the header is the client's to forge", got)
	}
	if got := (&limiters{trustProxy: true}).clientIP(r); got != "203.0.113.9" {
		t.Errorf("behind a proxy = %q, want the address the proxy saw", got)
	}
}

func limited(d *Deps) { d.Limits = Limits{Enabled: true} }

func TestLoginIsRateLimited(t *testing.T) {
	e := newEnv(t, limited)
	e.user("ann@example.com", domain.RoleMember)
	e.user("bob@example.com", domain.RoleMember)
	c := e.anon()
	bad := map[string]string{"email": "ann@example.com", "password": "wrong-wrong-wrong"}
	for i := 0; i < loginFailuresPerEmail; i++ {
		c.must(http.StatusUnauthorized, "POST", "/api/v1/auth/login", bad)
	}
	// The account is now locked for this window, even for the right password.
	resp, out := c.do("POST", "/api/v1/auth/login", map[string]string{"email": "ann@example.com", "password": testPassword})
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("after %d failures = %d (Retry-After %q): %s", loginFailuresPerEmail, resp.StatusCode, resp.Header.Get("Retry-After"), out)
	}
	// Someone else is unaffected.
	c.must(http.StatusOK, "POST", "/api/v1/auth/login", map[string]string{"email": "bob@example.com", "password": testPassword})
}

func TestLoginSuccessClearsFailures(t *testing.T) {
	e := newEnv(t, limited)
	e.user("ann@example.com", domain.RoleMember)
	c := e.anon()
	for round := 0; round < 3; round++ { // far more failures than allowed in total, but spread by successes
		for i := 0; i < loginFailuresPerEmail-1; i++ {
			c.must(http.StatusUnauthorized, "POST", "/api/v1/auth/login", map[string]string{"email": "ann@example.com", "password": "wrong-wrong-wrong"})
		}
		c.must(http.StatusOK, "POST", "/api/v1/auth/login", map[string]string{"email": "ann@example.com", "password": testPassword})
	}
}

func TestLoginLimitCountsUnknownEmails(t *testing.T) {
	e := newEnv(t, limited)
	c := e.anon()
	for i := 0; i < loginFailuresPerEmail; i++ {
		c.must(http.StatusUnauthorized, "POST", "/api/v1/auth/login", map[string]string{"email": "ghost@example.com", "password": "wrong-wrong-wrong"})
	}
	// An address that does not exist is limited exactly as one that does, so the limit reveals nothing.
	c.must(http.StatusTooManyRequests, "POST", "/api/v1/auth/login", map[string]string{"email": "ghost@example.com", "password": "wrong-wrong-wrong"})
}

func TestIntakeLimits(t *testing.T) {
	e := newEnv(t, integrations, limited)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	p := admin.createProject("LIM")
	tok := parse[domain.IntakeToken](t, admin.must(http.StatusCreated, "POST", "/api/v1/projects/"+p.Key+"/intake-tokens", map[string]any{"name": "ci"}))
	send := func(token string) *http.Response {
		resp, _ := e.anon().do("POST", "/api/v1/intake/tickets", map[string]any{"title": "x"}, "Authorization", "Bearer "+token)
		return resp
	}
	// A valid token has its own bucket: a burst is let through, then it is told to slow down.
	seen429 := false
	for i := 0; i < intakeBurst+5; i++ {
		switch r := send(tok.Token); r.StatusCode {
		case http.StatusCreated:
		case http.StatusTooManyRequests:
			seen429 = true
			if r.Header.Get("Retry-After") == "" {
				t.Fatal("429 without Retry-After")
			}
		default:
			t.Fatalf("intake = %d", r.StatusCode)
		}
	}
	if !seen429 {
		t.Fatal("a token sending faster than its bucket was never slowed")
	}
	// Guessing tokens is limited per address, and a good token from there is refused too until the window passes.
	for i := 0; i < tokenFailuresPerIP; i++ {
		if r := send("gsdi_not-a-real-token"); r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("bad token = %d", r.StatusCode)
		}
	}
	if r := send("gsdi_not-a-real-token"); r.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("after %d bad tokens = %d, want 429", tokenFailuresPerIP, r.StatusCode)
	}
}

func TestGitHubSignatureFailuresAreLimited(t *testing.T) {
	e := newEnv(t, integrations, limited)
	body, event, err := replay.Payload(replay.Options{Event: "ping"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < tokenFailuresPerIP; i++ {
		if st, _ := ghRaw(t, e, event, body, "sha256=00"); st != http.StatusUnauthorized {
			t.Fatalf("bad signature = %d", st)
		}
	}
	if st, _ := ghRaw(t, e, event, body, "sha256=00"); st != http.StatusTooManyRequests {
		t.Fatalf("after %d bad signatures = %d, want 429", tokenFailuresPerIP, st)
	}
}

func TestAPIRateLimitPerPerson(t *testing.T) {
	e := newEnv(t, func(d *Deps) { d.Limits = Limits{Enabled: true, APIPerMinute: 60} }) // burst 1*4+10 = 14
	ann := e.login("ann@example.com", domain.RoleMember)
	bob := e.login("bob@example.com", domain.RoleMember)
	limitedAt := 0
	for i := 1; i <= 40; i++ {
		if resp, _ := ann.do("GET", "/api/v1/me", nil); resp.StatusCode == http.StatusTooManyRequests {
			limitedAt = i
			break
		}
	}
	if limitedAt == 0 || limitedAt > 20 {
		t.Fatalf("limited at request %d, want a few over the burst", limitedAt)
	}
	bob.must(http.StatusOK, "GET", "/api/v1/me", nil) // someone else is unaffected
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t, func(d *Deps) { d.CookieSecure = true })
	c := e.login("ann@example.com", domain.RoleMember)
	resp, _ := c.do("GET", "/api/v1/me", nil)
	for h, want := range map[string]string{
		"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "same-origin",
		"Cache-Control": "no-store", "Strict-Transport-Security": "max-age=31536000",
	} {
		if got := resp.Header.Get(h); got != want {
			t.Errorf("%s = %q, want %q", h, got, want)
		}
	}
	if resp.Header.Get("X-Request-Id") == "" {
		t.Error("no X-Request-Id: a user's report cannot be matched to a log line")
	}
	csp := resp.Header.Get("Content-Security-Policy")
	for _, must := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'", "object-src 'none'"} {
		if !strings.Contains(csp, must) {
			t.Errorf("CSP lacks %q: %s", must, csp)
		}
	}
	if strings.Contains(csp, "script-src 'self' 'unsafe") || strings.Contains(csp, "unsafe-eval") {
		t.Errorf("CSP allows inline or eval scripts: %s", csp)
	}
	// Without HTTPS there is no HSTS: it would lock browsers out of a plain-HTTP install.
	plain := newEnv(t)
	r2, _ := plain.anon().do("GET", "/healthz", nil)
	if r2.Header.Get("Strict-Transport-Security") != "" {
		t.Error("HSTS sent on a plain-HTTP install")
	}
}

func TestMetricsEndpoint(t *testing.T) {
	const token = "0123456789abcdef-metrics"
	off := newEnv(t)
	if resp, _ := off.anon().do("GET", "/metrics", nil); resp.StatusCode == http.StatusOK {
		t.Fatal("/metrics is served without a token being configured")
	}

	e := newEnv(t, func(d *Deps) { d.MetricsToken = token })
	c := e.login("ann@example.com", domain.RoleMember)
	c.must(http.StatusOK, "GET", "/api/v1/projects", nil)
	c.must(http.StatusNotFound, "GET", "/api/v1/tickets/NOPE-1", nil)

	if resp, _ := e.anon().do("GET", "/metrics", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token = %d", resp.StatusCode)
	}
	if resp, _ := e.anon().do("GET", "/metrics", nil, "Authorization", "Bearer wrong"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d", resp.StatusCode)
	}
	resp, out := e.anon().do("GET", "/metrics", nil, "Authorization", "Bearer "+token)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("metrics = %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	body := string(out)
	for _, want := range []string{
		`gsd_build_info{version="test"} 1`,
		`gsd_http_requests_total{method="GET",route="/api/v1/projects",status="200"} 1`,
		`gsd_http_requests_total{method="GET",route="/api/v1/tickets/{ticketKey}",status="404"} 1`, // one series per route, not per ticket
		`gsd_http_request_duration_seconds_bucket{method="GET",route="/api/v1/projects",le="+Inf"} 1`,
		`gsd_http_request_duration_seconds_count{method="GET",route="/api/v1/projects"} 1`,
		`gsd_db_connections{state="max"}`,
		`gsd_jobs{state="pending"} 0`, // present even with no jobs, so an alert on it has a series to read
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics lack %q", want)
		}
	}
	if strings.Contains(body, "NOPE-1") {
		t.Error("metrics carry a ticket key as a label")
	}
}

// The report cache never hides a change made through the server.
func TestReportsShowChangesAtOnce(t *testing.T) {
	e := newEnv(t, func(d *Deps) { d.ReportCacheTTL = time.Hour })
	admin := e.login("admin@example.com", domain.RoleAdmin)
	p := admin.createProject("RPT")
	url := "/api/v1/metrics/workload?project=" + p.Key
	workload := func() string { return string(admin.must(http.StatusOK, "GET", url, nil)) }

	admin.createTicket(p.Key, map[string]any{"title": "one", "type": "task", "assignee_id": admin.User.ID, "points": 3})
	first := workload()
	if again := workload(); again != first {
		t.Fatal("an unchanged report differed between two reads")
	}
	admin.createTicket(p.Key, map[string]any{"title": "two", "type": "task", "assignee_id": admin.User.ID, "points": 5})
	if after := workload(); after == first {
		t.Fatalf("a new ticket did not show in the next report: %s", after)
	}
}
