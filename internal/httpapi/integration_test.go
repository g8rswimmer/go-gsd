package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// These tests run the real router against a real Postgres. They are skipped
// unless GSD_TEST_DATABASE_URL is set. Each test gets its own org, so tests do
// not interfere with each other or with other packages.

const testPassword = "correct-horse-battery"

type env struct {
	t     *testing.T
	st    *store.Store
	srv   *httptest.Server
	orgID int64
	hash  string
}

func newEnv(t *testing.T, opts ...func(*Deps)) *env {
	t.Helper()
	url := os.Getenv("GSD_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("GSD_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	slug := fmt.Sprintf("t-%d", time.Now().UnixNano())
	orgID, err := st.EnsureOrg(ctx, slug, slug)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	deps := Deps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Ping:   st, Store: st, OrgID: orgID, Version: "test",
	}
	for _, o := range opts {
		o(&deps)
	}
	h := New(deps)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &env{t: t, st: st, srv: srv, orgID: orgID, hash: hash}
}

func (e *env) user(email string, role domain.Role) domain.User {
	e.t.Helper()
	u, err := e.st.CreateUser(context.Background(), e.orgID, email, strings.Split(email, "@")[0], e.hash, role)
	if err != nil {
		e.t.Fatal(err)
	}
	return u
}

type client struct {
	t    *testing.T
	base string
	http *http.Client
	User domain.User
}

func (e *env) anon() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: e.t, base: e.srv.URL, http: &http.Client{Jar: jar}}
}

// login creates the user (if needed) and returns a logged-in client.
func (e *env) login(email string, role domain.Role) *client {
	e.t.Helper()
	u := e.user(email, role)
	c := e.anon()
	c.User = u
	c.must(http.StatusOK, "POST", "/api/v1/auth/login", map[string]string{"email": email, "password": testPassword})
	return c
}

func (c *client) do(method, path string, body any, hdr ...string) (*http.Response, []byte) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp, out
}

// must performs the request and fails unless the status is want.
func (c *client) must(want int, method, path string, body any, hdr ...string) []byte {
	c.t.Helper()
	resp, out := c.do(method, path, body, hdr...)
	if resp.StatusCode != want {
		c.t.Fatalf("%s %s = %d, want %d: %s", method, path, resp.StatusCode, want, out)
	}
	return out
}

func parse[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return v
}

type items[T any] struct {
	Items      []T    `json:"items"`
	NextCursor *int64 `json:"next_cursor"`
}

func (c *client) createProject(key string) domain.Project {
	c.t.Helper()
	return parse[domain.Project](c.t, c.must(http.StatusCreated, "POST", "/api/v1/projects",
		map[string]any{"key": key, "name": key + " project"}))
}

func (c *client) createTicket(key string, body map[string]any) domain.Ticket {
	c.t.Helper()
	return parse[domain.Ticket](c.t, c.must(http.StatusCreated, "POST", "/api/v1/projects/"+key+"/tickets", body))
}

func (c *client) statuses(key string) map[string]int64 {
	c.t.Helper()
	r := parse[struct {
		Statuses []domain.Status `json:"statuses"`
	}](c.t, c.must(http.StatusOK, "GET", "/api/v1/projects/"+key+"/workflow", nil))
	m := map[string]int64{}
	for _, s := range r.Statuses {
		m[s.Name] = s.ID
	}
	return m
}

func (c *client) setRole(key string, userID int64, role domain.ProjectRole) {
	c.t.Helper()
	c.must(http.StatusNoContent, "PUT", fmt.Sprintf("/api/v1/projects/%s/members/%d", key, userID), map[string]any{"role": role})
}

func TestAuthFlow(t *testing.T) {
	e := newEnv(t)
	e.user("ann@example.com", domain.RoleMember)
	c := e.anon()

	if resp, _ := c.do("GET", "/api/v1/me", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /me = %d", resp.StatusCode)
	}

	// Wrong password and unknown email are indistinguishable.
	r1, b1 := c.do("POST", "/api/v1/auth/login", map[string]string{"email": "ann@example.com", "password": "nope-nope-nope"})
	r2, b2 := c.do("POST", "/api/v1/auth/login", map[string]string{"email": "ghost@example.com", "password": "nope-nope-nope"})
	if r1.StatusCode != 401 || r2.StatusCode != 401 {
		t.Fatalf("bad logins = %d, %d", r1.StatusCode, r2.StatusCode)
	}
	if parse[map[string]any](t, b1)["detail"] != parse[map[string]any](t, b2)["detail"] {
		t.Error("login errors reveal whether the email exists")
	}
	if ct := r1.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("error content type = %q", ct)
	}

	// Email matching is case-insensitive.
	resp, body := c.do("POST", "/api/v1/auth/login", map[string]string{"email": " ANN@example.com ", "password": testPassword})
	if resp.StatusCode != 200 {
		t.Fatalf("login = %d %s", resp.StatusCode, body)
	}
	var cookie *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == sessionCookie {
			cookie = ck
		}
	}
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie = %+v", cookie)
	}
	if strings.Contains(string(body), "password") {
		t.Error("login response leaks password data")
	}

	me := parse[domain.User](t, c.must(200, "GET", "/api/v1/me", nil))
	if me.Email != "ann@example.com" || me.Role != domain.RoleMember {
		t.Fatalf("me = %+v", me)
	}

	c.must(204, "POST", "/api/v1/auth/logout", nil)
	if resp, _ := c.do("GET", "/api/v1/me", nil); resp.StatusCode != 401 {
		t.Fatalf("/me after logout = %d", resp.StatusCode)
	}
}

func TestCrossOriginMutationRejected(t *testing.T) {
	e := newEnv(t)
	e.user("ann@example.com", domain.RoleMember)
	c := e.anon()
	login := map[string]string{"email": "ann@example.com", "password": testPassword}

	if resp, _ := c.do("POST", "/api/v1/auth/login", login, "Origin", "https://evil.example"); resp.StatusCode != 403 {
		t.Fatalf("cross-origin login = %d", resp.StatusCode)
	}
	if resp, _ := c.do("POST", "/api/v1/auth/login", login, "Origin", e.srv.URL); resp.StatusCode != 200 {
		t.Fatalf("same-origin login = %d", resp.StatusCode)
	}
}

func TestAdminOnlyEndpoints(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	member := e.login("m@example.com", domain.RoleMember)

	newUser := map[string]any{"email": "new@example.com", "name": "New", "password": testPassword}
	member.must(403, "POST", "/api/v1/users", newUser)
	member.must(403, "POST", "/api/v1/teams", map[string]any{"name": "Core"})

	created := parse[domain.User](t, admin.must(201, "POST", "/api/v1/users", newUser))
	if created.Role != domain.RoleMember {
		t.Errorf("default role = %q", created.Role)
	}
	admin.must(409, "POST", "/api/v1/users", newUser)
	admin.must(400, "POST", "/api/v1/users", map[string]any{"email": "x@example.com", "name": "X", "password": "short"})
	admin.must(400, "POST", "/api/v1/users", map[string]any{"email": "not-an-email", "name": "X", "password": testPassword})
	admin.must(400, "POST", "/api/v1/users", map[string]any{"email": "y@example.com", "name": "Y", "password": testPassword, "role": "owner"})

	// The new account can log in.
	e.anon().must(200, "POST", "/api/v1/auth/login", map[string]string{"email": "new@example.com", "password": testPassword})

	team := parse[domain.Team](t, admin.must(201, "POST", "/api/v1/teams", map[string]any{"name": "Core"}))
	admin.must(409, "POST", "/api/v1/teams", map[string]any{"name": "core"})
	admin.must(204, "POST", fmt.Sprintf("/api/v1/teams/%d/members", team.ID), map[string]any{"user_id": created.ID})
	admin.must(204, "POST", fmt.Sprintf("/api/v1/teams/%d/members", team.ID), map[string]any{"user_id": created.ID}) // idempotent
	admin.must(404, "POST", fmt.Sprintf("/api/v1/teams/%d/members", team.ID), map[string]any{"user_id": 999999})
	teams := parse[items[domain.Team]](t, member.must(200, "GET", "/api/v1/teams", nil)) // anyone may read
	if len(teams.Items) != 1 || len(teams.Items[0].Members) != 1 {
		t.Fatalf("teams = %+v", teams)
	}
	member.must(403, "DELETE", fmt.Sprintf("/api/v1/teams/%d/members/%d", team.ID, created.ID), nil)
	admin.must(204, "DELETE", fmt.Sprintf("/api/v1/teams/%d/members/%d", team.ID, created.ID), nil)
	admin.must(404, "DELETE", fmt.Sprintf("/api/v1/teams/%d/members/%d", team.ID, created.ID), nil)

	users := parse[items[domain.User]](t, member.must(200, "GET", "/api/v1/users", nil))
	if len(users.Items) != 3 {
		t.Errorf("users = %d", len(users.Items))
	}
}

func TestProjectPermissions(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	maint := e.login("maint@example.com", domain.RoleMember)
	admin := e.login("admin@example.com", domain.RoleAdmin)

	owner.must(400, "POST", "/api/v1/projects", map[string]any{"key": "gsd", "name": "x"})
	owner.must(400, "POST", "/api/v1/projects", map[string]any{"key": "G", "name": "x"})
	owner.must(400, "POST", "/api/v1/projects", map[string]any{"key": "GSD", "name": " "})
	p := owner.createProject("GSD")
	owner.must(409, "POST", "/api/v1/projects", map[string]any{"key": "GSD", "name": "dup"})

	// The creator is the project admin; everyone else is a viewer.
	list := func(c *client) map[string]string {
		r := parse[items[struct {
			Key      string `json:"key"`
			YourRole string `json:"your_role"`
		}]](t, c.must(200, "GET", "/api/v1/projects", nil))
		m := map[string]string{}
		for _, it := range r.Items {
			m[it.Key] = it.YourRole
		}
		return m
	}
	if got := list(owner)["GSD"]; got != "project_admin" {
		t.Errorf("owner role = %q", got)
	}
	if got := list(viewer)["GSD"]; got != "viewer" {
		t.Errorf("viewer role = %q", got)
	}
	if got := list(admin)["GSD"]; got != "admin" {
		t.Errorf("org admin role = %q", got)
	}

	// Viewers can read everything but mutate nothing.
	tk := owner.createTicket("GSD", map[string]any{"title": "First"})
	viewer.must(200, "GET", "/api/v1/projects/GSD", nil)
	viewer.must(200, "GET", "/api/v1/projects/GSD/tickets", nil)
	viewer.must(200, "GET", "/api/v1/tickets/GSD-1", nil)
	viewer.must(200, "GET", "/api/v1/tickets/GSD-1/history", nil)
	st := owner.statuses("GSD")
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/v1/projects/GSD/tickets", map[string]any{"title": "nope"}},
		{"PATCH", "/api/v1/tickets/GSD-1", map[string]any{"title": "nope"}},
		{"POST", "/api/v1/tickets/GSD-1/transition", map[string]any{"status_id": st["Done"]}},
		{"POST", "/api/v1/tickets/GSD-1/comments", map[string]any{"body": "nope"}},
		{"DELETE", "/api/v1/tickets/GSD-1", nil},
		{"PUT", fmt.Sprintf("/api/v1/projects/GSD/members/%d", viewer.User.ID), map[string]any{"role": "contributor"}},
		{"DELETE", fmt.Sprintf("/api/v1/projects/GSD/members/%d", owner.User.ID), nil},
	} {
		viewer.must(403, tc.method, tc.path, tc.body)
	}
	if got := parse[domain.Ticket](t, owner.must(200, "GET", "/api/v1/tickets/GSD-1", nil)); got.Title != tk.Title {
		t.Fatalf("ticket changed by a viewer: %+v", got)
	}

	// Contributors edit any ticket (even ones they did not create) but cannot delete or manage.
	owner.setRole("GSD", contrib.User.ID, domain.ProjectContributor)
	contrib.must(200, "PATCH", "/api/v1/tickets/GSD-1", map[string]any{"title": "Edited by contributor"})
	contrib.must(200, "POST", "/api/v1/tickets/GSD-1/transition", map[string]any{"status_id": st["In Progress"]})
	contrib.must(201, "POST", "/api/v1/tickets/GSD-1/comments", map[string]any{"body": "hi"})
	contrib.must(403, "DELETE", "/api/v1/tickets/GSD-1", nil)
	contrib.must(403, "PUT", fmt.Sprintf("/api/v1/projects/GSD/members/%d", viewer.User.ID), map[string]any{"role": "contributor"})

	// Maintainers delete tickets but still cannot manage membership.
	owner.setRole("GSD", maint.User.ID, domain.ProjectMaintainer)
	maint.must(403, "PUT", fmt.Sprintf("/api/v1/projects/GSD/members/%d", viewer.User.ID), map[string]any{"role": "contributor"})
	maint.must(204, "DELETE", "/api/v1/tickets/GSD-1", nil)

	// Org admins act without any project role.
	admin.must(201, "POST", "/api/v1/projects/GSD/tickets", map[string]any{"title": "By org admin"})

	// Permissions are per project: a role in GSD gives nothing in OTHER.
	other := viewer.createProject("OTHER")
	_ = other
	contrib.must(403, "POST", "/api/v1/projects/OTHER/tickets", map[string]any{"title": "nope"})

	// Membership management and the last-admin guard.
	members := parse[items[domain.ProjectMember]](t, viewer.must(200, "GET", "/api/v1/projects/GSD/members", nil))
	if len(members.Items) != 3 {
		t.Fatalf("members = %+v", members.Items)
	}
	owner.must(400, "PUT", fmt.Sprintf("/api/v1/projects/GSD/members/%d", owner.User.ID), map[string]any{"role": "contributor"})
	owner.must(400, "DELETE", fmt.Sprintf("/api/v1/projects/GSD/members/%d", owner.User.ID), nil)
	owner.must(400, "PUT", fmt.Sprintf("/api/v1/projects/GSD/members/%d", contrib.User.ID), map[string]any{"role": "king"})
	owner.must(400, "PUT", "/api/v1/projects/GSD/members/999999", map[string]any{"role": "contributor"})
	owner.must(204, "DELETE", fmt.Sprintf("/api/v1/projects/GSD/members/%d", contrib.User.ID), nil)
	contrib.must(403, "POST", "/api/v1/projects/GSD/tickets", map[string]any{"title": "now a viewer"})
	owner.must(404, "DELETE", fmt.Sprintf("/api/v1/projects/GSD/members/%d", contrib.User.ID), nil)
	_ = p
}

func TestTicketLifecycleAndHistory(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	assignee := e.user("assignee@example.com", domain.RoleMember)
	c.createProject("GSD")
	st := c.statuses("GSD")

	// Defaults, numbering, normalization.
	t1 := c.createTicket("GSD", map[string]any{"title": "  Fix login  ", "labels": []string{"Bug", "auth", "bug"}})
	if t1.Key != "GSD-1" || t1.Title != "Fix login" || t1.Type != domain.TypeTask || t1.Priority != domain.PriorityMedium ||
		t1.Status.Name != "Backlog" || t1.Status.Category != domain.CategoryTodo || t1.Reporter.ID != c.User.ID || t1.ResolvedAt != nil {
		t.Fatalf("created ticket = %+v", t1)
	}
	if strings.Join(t1.Labels, ",") != "auth,bug" {
		t.Errorf("labels = %v", t1.Labels)
	}
	t2 := c.createTicket("GSD", map[string]any{"title": "Second", "type": "story", "priority": "high", "points": 5,
		"assignee_id": assignee.ID, "status_id": st["To Do"]})
	if t2.Key != "GSD-2" || t2.Status.Name != "To Do" || t2.Assignee == nil || t2.Assignee.ID != assignee.ID || *t2.Points != 5 {
		t.Fatalf("second ticket = %+v", t2)
	}

	// Validation failures.
	for name, body := range map[string]map[string]any{
		"empty title":      {"title": "  "},
		"long title":       {"title": strings.Repeat("x", 256)},
		"bad type":         {"title": "x", "type": "saga"},
		"bad priority":     {"title": "x", "priority": "urgent"},
		"negative points":  {"title": "x", "points": -1},
		"huge points":      {"title": "x", "points": 5000},
		"unknown field":    {"title": "x", "color": "red"},
		"unknown assignee": {"title": "x", "assignee_id": 999999},
		"foreign status":   {"title": "x", "status_id": 999999},
		"empty label":      {"title": "x", "labels": []string{" "}},
	} {
		if resp, out := c.do("POST", "/api/v1/projects/GSD/tickets", body); resp.StatusCode != 400 {
			t.Errorf("%s: status %d: %s", name, resp.StatusCode, out)
		}
	}
	c.must(404, "GET", "/api/v1/projects/NOPE/tickets", nil)
	c.must(404, "GET", "/api/v1/tickets/GSD-99", nil)
	c.must(400, "GET", "/api/v1/tickets/garbage", nil)

	// Field edits record one event per changed field; no-op edits record none.
	resp, body := c.do("PATCH", "/api/v1/tickets/GSD-1", map[string]any{
		"title": "Fix login redirect", "priority": "high", "assignee_id": assignee.ID, "points": 3,
		"description": "Redirect loops on expired sessions.", "labels": []string{"auth"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("patch = %d %s", resp.StatusCode, body)
	}
	etag1 := resp.Header.Get("ETag")
	upd := parse[domain.Ticket](t, body)
	if upd.Title != "Fix login redirect" || upd.Priority != domain.PriorityHigh || *upd.Points != 3 || upd.Assignee.ID != assignee.ID ||
		strings.Join(upd.Labels, ",") != "auth" || !upd.UpdatedAt.After(t1.UpdatedAt) {
		t.Fatalf("patched ticket = %+v", upd)
	}
	c.must(200, "PATCH", "/api/v1/tickets/GSD-1", map[string]any{"title": "Fix login redirect", "priority": "high"}) // no-op
	// Null clears nullable fields.
	cleared := parse[domain.Ticket](t, c.must(200, "PATCH", "/api/v1/tickets/GSD-1", map[string]any{"assignee_id": nil, "points": nil}))
	if cleared.Assignee != nil || cleared.Points != nil {
		t.Fatalf("null did not clear: %+v", cleared)
	}
	c.must(400, "PATCH", "/api/v1/tickets/GSD-1", map[string]any{"title": nil})
	c.must(400, "PATCH", "/api/v1/tickets/GSD-1", map[string]any{"type": "saga"})
	c.must(400, "PATCH", "/api/v1/tickets/GSD-1", map[string]any{"assignee_id": 999999})

	// Optimistic concurrency: a stale ETag is refused and changes nothing.
	c.must(412, "PATCH", "/api/v1/tickets/GSD-1", map[string]any{"title": "stale write"}, "If-Match", etag1)
	if got := parse[domain.Ticket](t, c.must(200, "GET", "/api/v1/tickets/GSD-1", nil)); got.Title != "Fix login redirect" {
		t.Fatalf("stale write applied: %q", got.Title)
	}
	c.must(400, "PATCH", "/api/v1/tickets/GSD-1", map[string]any{"title": "x"}, "If-Match", "garbage")
	current, _ := c.do("GET", "/api/v1/tickets/GSD-1", nil)
	c.must(200, "PATCH", "/api/v1/tickets/GSD-1", map[string]any{"title": "fresh write"}, "If-Match", current.Header.Get("ETag"))

	// Transitions: resolved_at follows the done category, and reopening clears it.
	c.must(400, "POST", "/api/v1/tickets/GSD-1/transition", map[string]any{"status_id": 999999})
	c.must(400, "POST", "/api/v1/tickets/GSD-1/transition", map[string]any{})
	for _, name := range []string{"In Progress", "Code Review"} {
		got := parse[domain.Ticket](t, c.must(200, "POST", "/api/v1/tickets/GSD-1/transition", map[string]any{"status_id": st[name]}))
		if got.Status.Name != name || got.ResolvedAt != nil {
			t.Fatalf("after %s: %+v", name, got)
		}
	}
	c.must(200, "POST", "/api/v1/tickets/GSD-1/transition", map[string]any{"status_id": st["Code Review"]}) // same status: no event
	done := parse[domain.Ticket](t, c.must(200, "POST", "/api/v1/tickets/GSD-1/transition", map[string]any{"status_id": st["Done"]}))
	if done.Status.Category != domain.CategoryDone || done.ResolvedAt == nil {
		t.Fatalf("done ticket = %+v", done)
	}
	reopened := parse[domain.Ticket](t, c.must(200, "POST", "/api/v1/tickets/GSD-1/transition", map[string]any{"status_id": st["In Progress"]}))
	if reopened.ResolvedAt != nil {
		t.Fatalf("reopened ticket still resolved: %+v", reopened)
	}
	// A ticket created directly in a done status is born resolved.
	born := c.createTicket("GSD", map[string]any{"title": "Already done", "status_id": st["Done"]})
	if born.ResolvedAt == nil {
		t.Errorf("ticket created in Done has no resolved_at")
	}

	// Comments.
	c.must(400, "POST", "/api/v1/tickets/GSD-1/comments", map[string]any{"body": "  "})
	c.must(201, "POST", "/api/v1/tickets/GSD-1/comments", map[string]any{"body": "First!"})
	c.must(201, "POST", "/api/v1/tickets/GSD-1/comments", map[string]any{"body": "Second"})
	comments := parse[items[domain.Comment]](t, c.must(200, "GET", "/api/v1/tickets/GSD-1/comments", nil))
	if len(comments.Items) != 2 || comments.Items[0].Body != "First!" || comments.Items[0].Author.ID != c.User.ID {
		t.Fatalf("comments = %+v", comments.Items)
	}

	// History is complete and ordered: created, initial status, field changes, transitions, comments.
	events := parse[items[domain.Event]](t, c.must(200, "GET", "/api/v1/tickets/GSD-1/history", nil)).Items
	var kinds []string
	for _, ev := range events {
		switch ev.Type {
		case domain.EventFieldChanged:
			kinds = append(kinds, "field:"+ev.Field)
		case domain.EventStatusChanged:
			from := "-"
			if ev.From != nil {
				from = ev.From.Name
			}
			kinds = append(kinds, "status:"+from+">"+ev.To.Name)
		default:
			kinds = append(kinds, ev.Type)
		}
	}
	got := strings.Join(kinds, " ")
	want := "created status:->Backlog " +
		"field:title field:priority field:assignee field:points field:description field:labels " + // first PATCH
		"field:assignee field:points " + // null clears
		"field:title " + // fresh write
		"status:Backlog>In Progress status:In Progress>Code Review status:Code Review>Done status:Done>In Progress " +
		"comment_added comment_added"
	if !sameFields(got, want, 6) {
		t.Fatalf("history:\n got %s\nwant %s", got, want)
	}
	for _, ev := range events {
		if ev.Actor.ID != c.User.ID || ev.At.IsZero() {
			t.Fatalf("event missing actor or time: %+v", ev)
		}
		if ev.Type == domain.EventFieldChanged && ev.Field == "title" && ev.Old == "" {
			t.Errorf("title event lacks old value: %+v", ev)
		}
	}

	// Delete removes the ticket and its history.
	c.must(204, "DELETE", "/api/v1/tickets/GSD-2", nil)
	c.must(404, "GET", "/api/v1/tickets/GSD-2", nil)
	c.must(404, "DELETE", "/api/v1/tickets/GSD-2", nil)
}

// sameFields compares the space-separated words of got and want, treating the
// run of n field:* words starting at the third word as an unordered set (field
// event order within one PATCH is not part of the contract).
func sameFields(got, want string, n int) bool {
	g, w := strings.Fields(got), strings.Fields(want)
	if len(g) != len(w) || len(g) < 2+n {
		return false
	}
	gs, ws := append([]string(nil), g[2:2+n]...), append([]string(nil), w[2:2+n]...)
	sort.Strings(gs)
	sort.Strings(ws)
	return strings.Join(g[:2], " ") == strings.Join(w[:2], " ") &&
		strings.Join(gs, " ") == strings.Join(ws, " ") &&
		strings.Join(g[2+n:], " ") == strings.Join(w[2+n:], " ")
}

func TestListFiltersAndPagination(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	other := e.user("other@example.com", domain.RoleMember)
	c.createProject("GSD")
	st := c.statuses("GSD")

	c.createTicket("GSD", map[string]any{"title": "Login page", "type": "story", "labels": []string{"auth"}, "assignee_id": c.User.ID})
	c.createTicket("GSD", map[string]any{"title": "Logout 100% broken", "type": "bug", "labels": []string{"auth", "browser"}, "assignee_id": other.ID, "status_id": st["In Progress"]})
	c.createTicket("GSD", map[string]any{"title": "Docs", "description": "Write the LOGIN guide", "labels": []string{"docs"}})
	c.createTicket("GSD", map[string]any{"title": "Charts", "status_id": st["Done"]})
	c.createTicket("GSD", map[string]any{"title": "Under_score"})

	keys := func(query string) string {
		r := parse[items[domain.Ticket]](t, c.must(200, "GET", "/api/v1/projects/GSD/tickets"+query, nil))
		var ks []string
		for _, tk := range r.Items {
			ks = append(ks, tk.Key)
		}
		return strings.Join(ks, ",")
	}
	for query, want := range map[string]string{
		"":                                       "GSD-5,GSD-4,GSD-3,GSD-2,GSD-1", // newest first
		"?type=bug":                              "GSD-2",
		"?label=auth":                            "GSD-2,GSD-1",
		"?label=AUTH":                            "GSD-2,GSD-1",
		"?q=login":                               "GSD-3,GSD-1", // title or description, case-insensitive
		"?q=100%25":                              "GSD-2",       // % is literal, not a wildcard
		"?q=%25":                                 "GSD-2",
		"?q=_":                                   "GSD-5",
		fmt.Sprintf("?status_id=%d", st["Done"]): "GSD-4",
		fmt.Sprintf("?assignee_id=%d", other.ID): "GSD-2",
		"?type=story&label=auth":                 "GSD-1",
		"?q=nothing-matches":                     "",
	} {
		if got := keys(query); got != want {
			t.Errorf("list%s = %q, want %q", query, got, want)
		}
	}
	for _, bad := range []string{"?type=saga", "?status_id=abc", "?limit=0", "?limit=500", "?after=-1"} {
		c.must(400, "GET", "/api/v1/projects/GSD/tickets"+bad, nil)
	}

	// Cursor pagination walks every ticket exactly once.
	var seen []string
	cursor := ""
	for pages := 0; pages < 10; pages++ {
		r := parse[items[domain.Ticket]](t, c.must(200, "GET", "/api/v1/projects/GSD/tickets?limit=2"+cursor, nil))
		for _, tk := range r.Items {
			seen = append(seen, tk.Key)
		}
		if r.NextCursor == nil {
			break
		}
		cursor = fmt.Sprintf("&after=%d", *r.NextCursor)
	}
	if strings.Join(seen, ",") != "GSD-5,GSD-4,GSD-3,GSD-2,GSD-1" {
		t.Fatalf("paginated = %v", seen)
	}
}

func TestParentRules(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createProject("GSD")
	c.createProject("WEB")

	epic := c.createTicket("GSD", map[string]any{"title": "Epic", "type": "epic"})
	story := c.createTicket("GSD", map[string]any{"title": "Story", "type": "story", "parent_key": epic.Key})
	if story.ParentKey == nil || *story.ParentKey != epic.Key {
		t.Fatalf("story parent = %v", story.ParentKey)
	}
	sub := c.createTicket("GSD", map[string]any{"title": "Sub", "type": "sub-task", "parent_key": strings.ToLower(story.Key)})
	foreign := c.createTicket("WEB", map[string]any{"title": "Elsewhere"})

	post := func(body map[string]any) int {
		resp, _ := c.do("POST", "/api/v1/projects/GSD/tickets", body)
		return resp.StatusCode
	}
	for name, body := range map[string]map[string]any{
		"sub-task without parent":   {"title": "x", "type": "sub-task"},
		"epic with parent":          {"title": "x", "type": "epic", "parent_key": story.Key},
		"sub-task under epic":       {"title": "x", "type": "sub-task", "parent_key": epic.Key},
		"sub-task as parent":        {"title": "x", "type": "task", "parent_key": sub.Key},
		"parent in another project": {"title": "x", "parent_key": foreign.Key},
		"unknown parent":            {"title": "x", "parent_key": "GSD-99"},
		"malformed parent":          {"title": "x", "parent_key": "nope"},
	} {
		if got := post(body); got != 400 {
			t.Errorf("%s: status %d, want 400", name, got)
		}
	}

	patch := func(key string, body map[string]any) int {
		resp, _ := c.do("PATCH", "/api/v1/tickets/"+key, body)
		return resp.StatusCode
	}
	if got := patch(story.Key, map[string]any{"parent_key": story.Key}); got != 400 {
		t.Errorf("self parent = %d", got)
	}
	if got := patch(story.Key, map[string]any{"type": "epic"}); got != 400 { // has a parent, and a sub-task child
		t.Errorf("story to epic = %d", got)
	}
	if got := patch(story.Key, map[string]any{"type": "sub-task"}); got != 400 { // has a sub-task child
		t.Errorf("story with children to sub-task = %d", got)
	}
	if got := patch(sub.Key, map[string]any{"parent_key": nil}); got != 400 { // sub-task needs a parent
		t.Errorf("sub-task parent cleared = %d", got)
	}
	if got := patch(story.Key, map[string]any{"parent_key": nil}); got != 200 {
		t.Errorf("clearing a story's parent = %d", got)
	}
	got := parse[domain.Ticket](t, c.must(200, "GET", "/api/v1/tickets/"+story.Key, nil))
	if got.ParentKey != nil {
		t.Errorf("parent not cleared: %v", *got.ParentKey)
	}
}

func TestConcurrentTicketCreationGetsUniqueNumbers(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createProject("GSD")

	const n = 20
	var wg sync.WaitGroup
	keys := make(chan string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tk := c.createTicket("GSD", map[string]any{"title": fmt.Sprintf("T%d", i)})
			keys <- tk.Key
		}(i)
	}
	wg.Wait()
	close(keys)
	seen := map[string]bool{}
	for k := range keys {
		if seen[k] {
			t.Fatalf("duplicate key %s", k)
		}
		seen[k] = true
	}
	for i := 1; i <= n; i++ {
		if !seen[fmt.Sprintf("GSD-%d", i)] {
			t.Errorf("gap: GSD-%d missing", i)
		}
	}
}

func TestUnauthenticatedAccessIsRefusedEverywhere(t *testing.T) {
	e := newEnv(t)
	c := e.anon()
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/me"}, {"GET", "/api/v1/users"}, {"POST", "/api/v1/users"},
		{"GET", "/api/v1/teams"}, {"GET", "/api/v1/projects"}, {"POST", "/api/v1/projects"},
		{"GET", "/api/v1/projects/GSD"}, {"GET", "/api/v1/projects/GSD/tickets"},
		{"POST", "/api/v1/projects/GSD/tickets"}, {"GET", "/api/v1/tickets/GSD-1"},
		{"PATCH", "/api/v1/tickets/GSD-1"}, {"DELETE", "/api/v1/tickets/GSD-1"},
		{"POST", "/api/v1/tickets/GSD-1/transition"}, {"GET", "/api/v1/tickets/GSD-1/comments"},
		{"POST", "/api/v1/tickets/GSD-1/comments"}, {"GET", "/api/v1/tickets/GSD-1/history"},
	} {
		if resp, _ := c.do(tc.method, tc.path, nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want 401", tc.method, tc.path, resp.StatusCode)
		}
	}
	// Public endpoints stay public.
	c.must(200, "GET", "/api/v1/version", nil)
	c.must(200, "GET", "/healthz", nil)
}

func TestExpiredSessionIsRejected(t *testing.T) {
	e := newEnv(t)
	u := e.user("ann@example.com", domain.RoleMember)
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.CreateSession(context.Background(), u.ID, hash, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	c := e.anon()
	resp, _ := c.do("GET", "/api/v1/me", nil, "Cookie", sessionCookie+"="+token)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired session = %d", resp.StatusCode)
	}
}
