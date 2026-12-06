package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func newTestServer(db Pinger) http.Handler {
	static := fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}, "app.js": {Data: []byte("js")}}
	return New(Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Ping: db, Version: "test", Static: static})
}

func do(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHealthz(t *testing.T) {
	rec := do(newTestServer(fakePinger{}), "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestReadyz(t *testing.T) {
	if rec := do(newTestServer(fakePinger{}), "/readyz"); rec.Code != http.StatusOK {
		t.Fatalf("ready status = %d", rec.Code)
	}
	if rec := do(newTestServer(fakePinger{err: errors.New("down")}), "/readyz"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unready status = %d", rec.Code)
	}
}

func TestVersion(t *testing.T) {
	rec := do(newTestServer(fakePinger{}), "/api/v1/version")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"test"`) {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
}

func TestUnknownAPIPathIsJSON404(t *testing.T) {
	rec := do(newTestServer(fakePinger{}), "/api/v1/nope")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Header().Get("Content-Type"), "json") {
		t.Fatalf("status = %d type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestStaticAndSPAFallback(t *testing.T) {
	h := newTestServer(fakePinger{})
	if rec := do(h, "/app.js"); rec.Body.String() != "js" {
		t.Fatalf("asset body = %q", rec.Body)
	}
	for _, p := range []string{"/", "/board/GSD-1"} {
		if rec := do(h, p); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "app") {
			t.Fatalf("%s: status = %d body = %q", p, rec.Code, rec.Body)
		}
	}
}
