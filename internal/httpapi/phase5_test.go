package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/integration"
	"github.com/g8rswimmer/go-gsd/internal/replay"
	"github.com/g8rswimmer/go-gsd/internal/secrets"
	"github.com/g8rswimmer/go-gsd/internal/store"
	"github.com/g8rswimmer/go-gsd/internal/worker"
)

const (
	ghSecret = "gh-test-secret"
	testKey  = "c2VjcmV0LWtleS1zZWNyZXQta2V5LXNlY3JldC1rZXk=" // 32 bytes
)

func integrations(d *Deps) {
	d.GitHubSecret = ghSecret
	box, err := secrets.New(testKey)
	if err != nil {
		panic(err)
	}
	d.Secrets = box
}

// ghSend delivers a recorded GitHub payload, signed, and returns the status and result.
func ghSend(t *testing.T, e *env, o replay.Options) (int, integration.Result) {
	t.Helper()
	body, event, err := replay.Payload(o)
	if err != nil {
		t.Fatal(err)
	}
	return ghRaw(t, e, event, body, integration.Sign(ghSecret, body))
}

func ghRaw(t *testing.T, e *env, event string, body []byte, signature string) (int, integration.Result) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/api/v1/integrations/github/webhook", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", event)
	req.Header.Set("X-Hub-Signature-256", signature)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var res integration.Result
	_ = json.Unmarshal(raw, &res)
	return resp.StatusCode, res
}

// pool opens a second connection to the test database for checks the API cannot make.
func (e *env) pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.New(context.Background(), os.Getenv("GSD_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func (c *client) setRules(key string, opened, merged string, all, reopen bool) {
	c.t.Helper()
	sts := c.statuses(key)
	body := map[string]any{"close_when_all_merged": all, "reopen_on_new_pr": reopen, "on_opened_status_id": nil, "on_merged_status_id": nil}
	if opened != "" {
		body["on_opened_status_id"] = sts[opened]
	}
	if merged != "" {
		body["on_merged_status_id"] = sts[merged]
	}
	c.must(http.StatusOK, "PUT", "/api/v1/projects/"+key+"/integrations/github", body)
}

func (c *client) statusOf(ticketKey string) string {
	c.t.Helper()
	return parse[domain.Ticket](c.t, c.must(http.StatusOK, "GET", "/api/v1/tickets/"+ticketKey, nil)).Status.Name
}

func (c *client) links(ticketKey string) []domain.ExternalLink {
	c.t.Helper()
	return parse[items[domain.ExternalLink]](c.t, c.must(http.StatusOK, "GET", "/api/v1/tickets/"+ticketKey+"/links", nil)).Items
}

func (c *client) history(ticketKey string) []domain.Event {
	c.t.Helper()
	return parse[items[domain.Event]](c.t, c.must(http.StatusOK, "GET", "/api/v1/tickets/"+ticketKey+"/history", nil)).Items
}

func (c *client) moveTo(ticketKey, status string, sts map[string]int64) {
	c.t.Helper()
	c.must(http.StatusOK, "POST", "/api/v1/tickets/"+ticketKey+"/transition", map[string]any{"status_id": sts[status]})
}

// ---- GitHub ----

func TestGitHubWebhookIsAuthenticated(t *testing.T) {
	// Not configured: the endpoint is off.
	off := newEnv(t)
	if code, _ := ghRaw(t, off, "ping", []byte(`{}`), "sha256=00"); code != http.StatusServiceUnavailable {
		t.Errorf("unconfigured webhook = %d, want 503", code)
	}

	e := newEnv(t, integrations)
	body, _, _ := replay.Payload(replay.Options{Event: "ping"})
	for name, sig := range map[string]string{
		"no signature":        "",
		"wrong secret":        integration.Sign("another-secret", body),
		"malformed":           "sha1=abc",
		"signature of a diff": integration.Sign(ghSecret, []byte("something else")),
	} {
		if code, _ := ghRaw(t, e, "ping", body, sig); code != http.StatusUnauthorized {
			t.Errorf("%s = %d, want 401", name, code)
		}
	}
	if code, res := ghRaw(t, e, "ping", body, integration.Sign(ghSecret, body)); code != http.StatusOK || res.Ignored != "pong" {
		t.Errorf("signed ping = %d %+v", code, res)
	}
	// Signed but not a payload we understand.
	bad := []byte(`{"action":"opened"}`)
	if code, _ := ghRaw(t, e, "pull_request", bad, integration.Sign(ghSecret, bad)); code != http.StatusBadRequest {
		t.Errorf("empty pull_request = %d, want 400", code)
	}
	if code, res := ghRaw(t, e, "star", []byte(`{}`), integration.Sign(ghSecret, []byte(`{}`))); code != http.StatusOK || res.Ignored == "" {
		t.Errorf("an unused event = %d %+v", code, res)
	}
	// It needs no session.
	if e.anon() == nil {
		t.Fatal()
	}
}

// The phase's exit criterion: a merged pull request naming a ticket moves it to Done.
func TestMergedPullRequestMovesTheTicketToDone(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("GSD")
	sts := c.statuses("GSD")
	tk := c.createTicket("GSD", map[string]any{"title": "Add login", "status_id": sts["To Do"]})
	other := c.createTicket("GSD", map[string]any{"title": "Untouched", "status_id": sts["To Do"]})
	c.setRules("GSD", "Code Review", "Done", false, false)

	// Opened: linked, and moved to Code Review.
	code, res := ghSend(t, e, replay.Options{Event: "pr-opened", Key: tk.Key, Number: 7})
	if code != http.StatusOK || len(res.Links) != 1 || res.Links[0].State != "open" || !res.Links[0].Changed {
		t.Fatalf("opened = %d %+v", code, res)
	}
	if len(res.Actions) != 1 || res.Actions[0].Action != "moved" || res.Actions[0].To != "Code Review" {
		t.Errorf("actions = %+v", res.Actions)
	}
	if got := c.statusOf(tk.Key); got != "Code Review" {
		t.Fatalf("status = %q, want Code Review", got)
	}
	links := c.links(tk.Key)
	if len(links) != 1 || links[0].Kind != "pull_request" || links[0].ExternalID != "acme/app#7" || links[0].State != "open" ||
		links[0].URL != "https://github.com/acme/app/pull/7" || links[0].Author != "octocat" {
		t.Errorf("links = %+v", links)
	}

	// Redelivery of the same event changes nothing: no second event, no second move.
	before := len(c.history(tk.Key))
	_, res = ghSend(t, e, replay.Options{Event: "pr-opened", Key: tk.Key, Number: 7})
	if len(res.Actions) != 0 || res.Links[0].Changed || len(c.history(tk.Key)) != before {
		t.Errorf("a redelivery changed things: %+v, history %d -> %d", res, before, len(c.history(tk.Key)))
	}

	// Merged: Done, and resolved.
	_, res = ghSend(t, e, replay.Options{Event: "pr-merged", Key: tk.Key, Number: 7})
	if len(res.Actions) != 1 || res.Actions[0].To != "Done" {
		t.Errorf("merged actions = %+v", res.Actions)
	}
	done := parse[domain.Ticket](t, c.must(http.StatusOK, "GET", "/api/v1/tickets/"+tk.Key, nil))
	if done.Status.Name != "Done" || done.ResolvedAt == nil {
		t.Errorf("after the merge: %q resolved %v", done.Status.Name, done.ResolvedAt)
	}
	if l := c.links(tk.Key); len(l) != 1 || l[0].State != "merged" {
		t.Errorf("links = %+v", l)
	}

	// History says who did it and what happened.
	var moved, linked int
	for _, ev := range c.history(tk.Key) {
		if ev.Type == domain.EventStatusChanged && ev.To != nil && ev.To.Name == "Done" && ev.Actor.Name == "GitHub" {
			moved++
		}
		if ev.Type == domain.EventLinked && ev.Field == "pull_request acme/app#7" {
			linked++
		}
	}
	if moved != 1 || linked != 2 {
		t.Errorf("history: %d moves by GitHub, %d link events (want 1 and 2 - opened and merged)", moved, linked)
	}
	if got := c.statusOf(other.Key); got != "To Do" {
		t.Errorf("an unrelated ticket moved to %q", got)
	}

	// A pull request that names no ticket, or one that does not exist, is ignored.
	if _, res := ghSend(t, e, replay.Options{Event: "pr-opened", Key: "GSD-999", Number: 8}); len(res.Links) != 0 || res.Ignored == "" {
		t.Errorf("a missing ticket: %+v", res)
	}
	if _, res := ghSend(t, e, replay.Options{Event: "pr-opened", Key: "ZZZ-1", Number: 9}); len(res.Links) != 0 {
		t.Errorf("an unknown project: %+v", res)
	}
}

func TestProjectsWithoutRulesOnlyLinkPullRequests(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("LNK")
	tk := c.createTicket("LNK", map[string]any{"title": "x"})
	rules := parse[struct {
		Rules domain.GitHubRules `json:"rules"`
		Ready bool               `json:"webhook_ready"`
	}](t, c.must(http.StatusOK, "GET", "/api/v1/projects/LNK/integrations/github", nil))
	if rules.Rules.Configured || !rules.Ready {
		t.Fatalf("rules = %+v", rules)
	}
	ghSend(t, e, replay.Options{Event: "pr-opened", Key: tk.Key})
	_, res := ghSend(t, e, replay.Options{Event: "pr-merged", Key: tk.Key})
	if len(res.Actions) != 0 || c.statusOf(tk.Key) != "Backlog" {
		t.Errorf("a project with no rules moved a ticket: %+v, now %q", res.Actions, c.statusOf(tk.Key))
	}
	if l := c.links(tk.Key); len(l) != 1 || l[0].State != "merged" {
		t.Errorf("links = %+v", l)
	}
	// Setting then clearing the rules goes back to links only.
	c.setRules("LNK", "", "Done", false, false)
	c.must(http.StatusNoContent, "DELETE", "/api/v1/projects/LNK/integrations/github", nil)
	if r := parse[struct {
		Rules domain.GitHubRules `json:"rules"`
	}](t, c.must(http.StatusOK, "GET", "/api/v1/projects/LNK/integrations/github", nil)); r.Rules.Configured {
		t.Errorf("rules after clearing = %+v", r.Rules)
	}
}

func TestPullRequestRulesNeverMoveWorkBackwards(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("FWD")
	sts := c.statuses("FWD")
	c.setRules("FWD", "Code Review", "Done", false, false)

	// Already in QA: an opened PR does not pull it back to Code Review.
	qa := c.createTicket("FWD", map[string]any{"title": "in QA", "status_id": sts["QA/Testing"]})
	ghSend(t, e, replay.Options{Event: "pr-opened", Key: qa.Key, Number: 1})
	if got := c.statusOf(qa.Key); got != "QA/Testing" {
		t.Errorf("an opened PR moved a ticket from QA/Testing to %q", got)
	}
	// A draft does not count as opened; marking it ready does.
	draft := c.createTicket("FWD", map[string]any{"title": "drafty", "status_id": sts["In Progress"]})
	ghSend(t, e, replay.Options{Event: "pr-draft", Key: draft.Key, Number: 2})
	if got := c.statusOf(draft.Key); got != "In Progress" {
		t.Errorf("a draft PR moved the ticket to %q", got)
	}
	ghSend(t, e, replay.Options{Event: "pr-opened", Key: draft.Key, Number: 2})
	if got := c.statusOf(draft.Key); got != "Code Review" {
		t.Errorf("a PR marked ready left the ticket in %q", got)
	}
	// A merged PR on a ticket that is already done does nothing.
	fin := c.createTicket("FWD", map[string]any{"title": "done already", "status_id": sts["Done"]})
	n := len(c.history(fin.Key))
	_, res := ghSend(t, e, replay.Options{Event: "pr-merged", Key: fin.Key, Number: 3})
	if len(res.Actions) != 0 || len(c.history(fin.Key)) != n+1 { // just the link event
		t.Errorf("merged on a done ticket: %+v, history %d -> %d", res.Actions, n, len(c.history(fin.Key)))
	}
	// A PR closed without merging does not finish anything.
	closed := c.createTicket("FWD", map[string]any{"title": "abandoned", "status_id": sts["To Do"]})
	ghSend(t, e, replay.Options{Event: "pr-opened", Key: closed.Key, Number: 4})
	ghSend(t, e, replay.Options{Event: "pr-closed", Key: closed.Key, Number: 4})
	if got := c.statusOf(closed.Key); got != "Code Review" {
		t.Errorf("a closed, unmerged PR left the ticket in %q", got)
	}
	if l := c.links(closed.Key); l[0].State != "closed" {
		t.Errorf("link state = %q", l[0].State)
	}
}

func TestCloseWhenAllPullRequestsAreMerged(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("ALL")
	sts := c.statuses("ALL")
	c.setRules("ALL", "Code Review", "Done", true, false)
	tk := c.createTicket("ALL", map[string]any{"title": "two PRs", "status_id": sts["In Progress"]})

	ghSend(t, e, replay.Options{Event: "pr-opened", Key: tk.Key, Number: 1})
	ghSend(t, e, replay.Options{Event: "pr-opened", Key: tk.Key, Number: 2})
	_, res := ghSend(t, e, replay.Options{Event: "pr-merged", Key: tk.Key, Number: 1})
	if len(res.Actions) != 1 || res.Actions[0].Action != "skipped" || !strings.Contains(res.Actions[0].Reason, "1 other pull request") {
		t.Errorf("first merge = %+v", res.Actions)
	}
	if got := c.statusOf(tk.Key); got != "Code Review" {
		t.Fatalf("after the first merge: %q, want Code Review", got)
	}
	_, res = ghSend(t, e, replay.Options{Event: "pr-merged", Key: tk.Key, Number: 2})
	if len(res.Actions) != 1 || res.Actions[0].Action != "moved" {
		t.Errorf("second merge = %+v", res.Actions)
	}
	if got := c.statusOf(tk.Key); got != "Done" {
		t.Errorf("after both merged: %q, want Done", got)
	}
}

func TestANewPullRequestReopensWhatTheIntegrationFinished(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("REO")
	sts := c.statuses("REO")
	c.setRules("REO", "Code Review", "Done", false, true)

	// Finished by the integration: a follow-up PR reopens it.
	auto := c.createTicket("REO", map[string]any{"title": "auto", "status_id": sts["In Progress"]})
	ghSend(t, e, replay.Options{Event: "pr-opened", Key: auto.Key, Number: 1})
	ghSend(t, e, replay.Options{Event: "pr-merged", Key: auto.Key, Number: 1})
	if c.statusOf(auto.Key) != "Done" {
		t.Fatal("not done")
	}
	_, res := ghSend(t, e, replay.Options{Event: "pr-opened", Key: auto.Key, Number: 2})
	if len(res.Actions) != 1 || res.Actions[0].Action != "reopened" || c.statusOf(auto.Key) != "Code Review" {
		t.Errorf("reopen = %+v, status %q", res.Actions, c.statusOf(auto.Key))
	}
	if tk := parse[domain.Ticket](t, c.must(http.StatusOK, "GET", "/api/v1/tickets/"+auto.Key, nil)); tk.ResolvedAt != nil {
		t.Error("a reopened ticket is still resolved")
	}

	// Finished by a person: it stays finished.
	human := c.createTicket("REO", map[string]any{"title": "human", "status_id": sts["In Progress"]})
	c.moveTo(human.Key, "Done", sts)
	_, res = ghSend(t, e, replay.Options{Event: "pr-opened", Key: human.Key, Number: 3})
	if len(res.Actions) != 1 || res.Actions[0].Action != "skipped" || c.statusOf(human.Key) != "Done" {
		t.Errorf("a person's finish was undone: %+v, status %q", res.Actions, c.statusOf(human.Key))
	}

	// Without the option, nothing reopens.
	c.setRules("REO", "Code Review", "Done", false, false)
	if _, res := ghSend(t, e, replay.Options{Event: "pr-opened", Key: human.Key, Number: 4}); len(res.Actions) != 0 {
		t.Errorf("reopened with the option off: %+v", res.Actions)
	}
}

func TestPullRequestRulesRespectTheWorkflow(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("WFL")
	sts := c.statuses("WFL")
	c.setRules("WFL", "Code Review", "Done", false, false)
	// Forbid every move out of To Do: the workflow now refuses what the rule asks for.
	c.must(http.StatusNoContent, "PUT", "/api/v1/projects/WFL/workflow/transitions", map[string]any{"transitions": []map[string]int64{
		{"from_status_id": sts["In Progress"], "to_status_id": sts["Code Review"]},
	}})
	for _, name := range []string{"Backlog", "To Do", "In Progress", "Code Review", "QA/Testing", "Done"} {
		c.must(http.StatusOK, "PATCH", fmt.Sprintf("/api/v1/projects/WFL/workflow/statuses/%d", sts[name]), map[string]any{"is_global_target": false})
	}
	tk := c.createTicket("WFL", map[string]any{"title": "stuck", "status_id": sts["To Do"]})
	code, res := ghSend(t, e, replay.Options{Event: "pr-opened", Key: tk.Key})
	if code != http.StatusOK || len(res.Actions) != 1 || res.Actions[0].Action != "skipped" || !strings.Contains(res.Actions[0].Reason, "workflow") {
		t.Errorf("= %d %+v", code, res.Actions)
	}
	if c.statusOf(tk.Key) != "To Do" || len(c.links(tk.Key)) != 1 {
		t.Error("the link should be recorded even when the move is refused")
	}
}

func TestBranchesAndCommitsAreLinked(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("GIT")
	a := c.createTicket("GIT", map[string]any{"title": "A"})
	b := c.createTicket("GIT", map[string]any{"title": "B"})

	// A push to a branch named for A, whose commit names B.
	_, res := ghSend(t, e, replay.Options{Event: "push", Key: a.Key, Commit: b.Key + ": also fix this\n\nbody text"})
	kinds := map[string]string{}
	for _, l := range res.Links {
		kinds[l.Ticket+" "+l.Kind] = l.State
	}
	if len(res.Links) != 2 || kinds[a.Key+" branch"] != "active" || kinds[b.Key+" commit"] != "active" {
		t.Fatalf("links = %+v", res.Links)
	}
	al := c.links(a.Key)
	if len(al) != 1 || al[0].Kind != "branch" || al[0].Title != "feature/"+strings.ToLower(a.Key)+"-change" || !strings.HasPrefix(al[0].URL, "https://github.com/acme/app/tree/") {
		t.Errorf("A's links = %+v", al)
	}
	bl := c.links(b.Key)
	if len(bl) != 1 || bl[0].Kind != "commit" || bl[0].Title != b.Key+": also fix this" || !strings.HasPrefix(bl[0].ExternalID, "acme/app@") {
		t.Errorf("B's links = %+v", bl)
	}
	// Pushing again records nothing new.
	if _, res := ghSend(t, e, replay.Options{Event: "push", Key: a.Key, Commit: b.Key + ": also fix this\n\nbody text"}); res.Links[0].Changed || res.Links[1].Changed {
		t.Errorf("a repeat push reported changes: %+v", res.Links)
	}
	// A push naming nothing is ignored.
	body := []byte(`{"ref":"refs/heads/main","commits":[{"id":"abc1234","message":"tidy up"}],"repository":{"full_name":"acme/app"}}`)
	if code, res := ghRaw(t, e, "push", body, integration.Sign(ghSecret, body)); code != http.StatusOK || res.Ignored == "" || len(res.Links) != 0 {
		t.Errorf("an unrelated push = %d %+v", code, res)
	}
	// Deleting the branch marks it.
	del := []byte(fmt.Sprintf(`{"ref":"feature/%s-change","ref_type":"branch","repository":{"full_name":"acme/app"}}`, strings.ToLower(a.Key)))
	if code, _ := ghRaw(t, e, "delete", del, integration.Sign(ghSecret, del)); code != http.StatusOK {
		t.Fatal(code)
	}
	if l := c.links(a.Key); l[0].State != "deleted" {
		t.Errorf("branch state after delete = %q", l[0].State)
	}
}

func TestGitHubRulePermissions(t *testing.T) {
	e := newEnv(t, integrations)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("PRM")
	sts := admin.statuses("PRM")
	viewer := e.login("viewer@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	admin.setRole("PRM", contrib.User.ID, domain.ProjectContributor)
	body := map[string]any{"on_merged_status_id": sts["Done"]}

	viewer.must(http.StatusOK, "GET", "/api/v1/projects/PRM/integrations/github", nil) // reading is open
	for name, cl := range map[string]*client{"viewer": viewer, "contributor": contrib} {
		cl.must(http.StatusForbidden, "PUT", "/api/v1/projects/PRM/integrations/github", body)
		cl.must(http.StatusForbidden, "DELETE", "/api/v1/projects/PRM/integrations/github", nil)
		_ = name
	}
	maint := e.login("maint@example.com", domain.RoleMember)
	admin.setRole("PRM", maint.User.ID, domain.ProjectMaintainer)
	maint.must(http.StatusOK, "PUT", "/api/v1/projects/PRM/integrations/github", body)

	// Validation.
	admin.must(http.StatusBadRequest, "PUT", "/api/v1/projects/PRM/integrations/github", map[string]any{"on_merged_status_id": 99999})
	admin.must(http.StatusBadRequest, "PUT", "/api/v1/projects/PRM/integrations/github", map[string]any{"close_when_all_merged": true})
	admin.must(http.StatusBadRequest, "PUT", "/api/v1/projects/PRM/integrations/github", map[string]any{"reopen_on_new_pr": true})
	admin.createProject("OTH")
	admin.must(http.StatusBadRequest, "PUT", "/api/v1/projects/PRM/integrations/github", map[string]any{"on_merged_status_id": admin.statuses("OTH")["Done"]})
}

// ---- outbound webhooks ----

type hookCatcher struct {
	srv  *httptest.Server
	mu   sync.Mutex
	got  []caught
	fail func(n int) int // status to answer with for the nth request (1-based); 0 means 204
}

type caught struct {
	header http.Header
	body   []byte
}

func newCatcher(t *testing.T) *hookCatcher {
	t.Helper()
	h := &hookCatcher{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.got = append(h.got, caught{r.Header.Clone(), body})
		n := len(h.got)
		h.mu.Unlock()
		if h.fail != nil {
			if code := h.fail(n); code != 0 {
				w.WriteHeader(code)
				_, _ = w.Write([]byte("nope"))
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *hookCatcher) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.got)
}

func (h *hookCatcher) events() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, g := range h.got {
		out = append(out, g.header.Get("X-GSD-Event"))
	}
	return out
}

func (e *env) worker(allowPrivate bool) *worker.Worker {
	box, _ := secrets.New(testKey)
	return &worker.Worker{
		Store: e.st, OrgID: e.orgID, Secrets: box, AllowPrivate: allowPrivate,
		Backoff: []time.Duration{time.Millisecond},
	}
}

// drain runs the worker until several passes in a row find nothing to do, which
// gives retries time to wait out their (millisecond) backoff. The job table is
// shared with other tests, so it cannot simply wait for it to be empty.
func (e *env) drain(t *testing.T, w *worker.Worker) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	idle := 0
	for time.Now().Before(deadline) {
		did, err := w.Step(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if did == 0 {
			if idle++; idle >= 4 {
				return
			}
		} else {
			idle = 0
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the worker did not finish")
}

func (c *client) addHook(project string, url string, events []string) domain.WebhookEndpoint {
	c.t.Helper()
	return parse[domain.WebhookEndpoint](c.t, c.must(http.StatusCreated, "POST", "/api/v1/projects/"+project+"/webhooks", map[string]any{"url": url, "events": events}))
}

func (c *client) deliveries(id int64) []domain.WebhookDelivery {
	c.t.Helper()
	return parse[items[domain.WebhookDelivery]](c.t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/webhooks/%d/deliveries", id), nil)).Items
}

func TestOutboundWebhooksAreSignedAndCarryTheEvent(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("HOK")
	sts := c.statuses("HOK")
	old := c.createTicket("HOK", map[string]any{"title": "before the endpoint"})
	c.must(http.StatusCreated, "POST", "/api/v1/tickets/"+old.Key+"/comments", map[string]any{"body": "old news"})

	catch := newCatcher(t)
	ep := c.addHook("HOK", catch.srv.URL, nil)
	if !strings.HasPrefix(ep.Secret, "whsec_") || !ep.Active {
		t.Fatalf("endpoint = %+v", ep)
	}
	w := e.worker(true)
	e.drain(t, w)
	if catch.count() != 0 {
		t.Fatalf("an endpoint received %d events from before it existed", catch.count())
	}

	tk := c.createTicket("HOK", map[string]any{"title": "Ship it", "assignee_id": c.User.ID})
	c.moveTo(tk.Key, "In Progress", sts)
	c.must(http.StatusCreated, "POST", "/api/v1/tickets/"+tk.Key+"/comments", map[string]any{"body": "looks good to me"})
	e.drain(t, w)

	got := catch.events()
	want := map[string]int{"ticket.created": 1, "ticket.status_changed": 2, "ticket.commented": 1}
	have := map[string]int{}
	for _, g := range got {
		have[g]++
	}
	for k, n := range want {
		if have[k] != n {
			t.Errorf("%s delivered %d times, want %d (all: %v)", k, have[k], n, got)
		}
	}
	for _, g := range catch.got {
		if sig := g.header.Get("X-GSD-Signature"); sig != integration.Sign(ep.Secret, g.body) || !integration.VerifySignature(ep.Secret, g.body, sig) {
			t.Errorf("bad signature on %s", g.header.Get("X-GSD-Event"))
		}
		if g.header.Get("X-GSD-Delivery") == "" || g.header.Get("X-GSD-Timestamp") == "" || g.header.Get("Content-Type") != "application/json" {
			t.Errorf("headers = %v", g.header)
		}
		var p struct {
			Event  string `json:"event"`
			Actor  domain.UserRef
			Ticket struct {
				Key, Title, Status, Assignee string
			}
			Change struct {
				FromStatus string `json:"from_status"`
				ToStatus   string `json:"to_status"`
				Excerpt    string `json:"excerpt"`
			}
			Project string
		}
		if err := json.Unmarshal(g.body, &p); err != nil {
			t.Fatal(err)
		}
		if p.Ticket.Key != tk.Key || p.Project != "HOK" || p.Actor.ID != c.User.ID {
			t.Errorf("payload = %s", g.body)
		}
		switch p.Event {
		case "ticket.status_changed":
			if p.Change.ToStatus == "In Progress" && p.Change.FromStatus == "" {
				t.Errorf("a move should say where from: %s", g.body)
			}
		case "ticket.commented":
			if p.Change.Excerpt != "looks good to me" {
				t.Errorf("comment excerpt = %q", p.Change.Excerpt)
			}
		}
	}
	// The log shows each as delivered.
	for _, d := range c.deliveries(ep.ID) {
		if d.Status != "delivered" || d.Attempts != 1 || d.ResponseCode == nil || *d.ResponseCode != 204 {
			t.Errorf("delivery = %+v", d)
		}
	}
	// The secret is not shown again.
	for _, list := range parse[struct {
		Items []domain.WebhookEndpoint `json:"items"`
	}](t, c.must(http.StatusOK, "GET", "/api/v1/projects/HOK/webhooks", nil)).Items {
		if list.Secret != "" {
			t.Error("the secret was listed")
		}
	}
	// And is not stored in the clear.
	var sealed []byte
	if err := e.pool(t).QueryRow(context.Background(), `SELECT secret_enc FROM webhook_endpoints WHERE id = $1`, ep.ID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte(ep.Secret)) || len(sealed) == 0 {
		t.Error("the signing secret is stored in the clear")
	}
}

func TestOutboundWebhooksCanSubscribeToEventsAndBeSwitchedOff(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("SUB")
	sts := c.statuses("SUB")
	catch := newCatcher(t)
	ep := c.addHook("SUB", catch.srv.URL, []string{"ticket.status_changed"})
	w := e.worker(true)

	tk := c.createTicket("SUB", map[string]any{"title": "x"})
	c.must(http.StatusCreated, "POST", "/api/v1/tickets/"+tk.Key+"/comments", map[string]any{"body": "hi"})
	c.moveTo(tk.Key, "Done", sts)
	e.drain(t, w)
	for _, ev := range catch.events() {
		if ev != "ticket.status_changed" {
			t.Errorf("received %s, which was not subscribed to", ev)
		}
	}
	if catch.count() != 2 { // the initial status, then the move
		t.Errorf("%d deliveries, want 2", catch.count())
	}

	// Switched off: nothing more goes out.
	c.must(http.StatusOK, "PATCH", fmt.Sprintf("/api/v1/webhooks/%d", ep.ID), map[string]any{"active": false})
	c.moveTo(tk.Key, "To Do", sts)
	e.drain(t, w)
	if catch.count() != 2 {
		t.Errorf("a switched-off endpoint received an event: %d", catch.count())
	}
	// Changing the events back to all, and on again, resumes.
	c.must(http.StatusOK, "PATCH", fmt.Sprintf("/api/v1/webhooks/%d", ep.ID), map[string]any{"active": true, "events": []string{}})
	c.must(http.StatusCreated, "POST", "/api/v1/tickets/"+tk.Key+"/comments", map[string]any{"body": "again"})
	e.drain(t, w)
	if catch.count() != 3 {
		t.Errorf("after switching back on: %d deliveries, want 3", catch.count())
	}
	// A delete takes the endpoint and its log.
	c.must(http.StatusNoContent, "DELETE", fmt.Sprintf("/api/v1/webhooks/%d", ep.ID), nil)
	c.must(http.StatusNotFound, "GET", fmt.Sprintf("/api/v1/webhooks/%d/deliveries", ep.ID), nil)
}

func TestFailedDeliveriesAreRetriedThenGiveUp(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("RTY")

	// Flaky: fails twice, then succeeds.
	flaky := newCatcher(t)
	flaky.fail = func(n int) int {
		if n <= 2 {
			return http.StatusServiceUnavailable
		}
		return 0
	}
	ep := c.addHook("RTY", flaky.srv.URL, []string{"ticket.created"})
	c.createTicket("RTY", map[string]any{"title": "flaky"})
	w := e.worker(true)
	e.drain(t, w)
	ds := c.deliveries(ep.ID)
	if len(ds) != 1 || ds[0].Status != "delivered" || ds[0].Attempts != 3 {
		t.Fatalf("flaky = %+v", ds)
	}

	// Dead: always fails, so it is given up on after the attempts run out.
	dead := newCatcher(t)
	dead.fail = func(int) int { return http.StatusInternalServerError }
	ep2 := c.addHook("RTY", dead.srv.URL, []string{"ticket.created"})
	c.createTicket("RTY", map[string]any{"title": "dead"})
	e.drain(t, w)
	var failed domain.WebhookDelivery
	for _, d := range c.deliveries(ep2.ID) {
		failed = d
	}
	if failed.Status != "failed" || failed.Attempts != 6 || !strings.Contains(failed.Error, "500") || !strings.Contains(failed.Error, "nope") {
		t.Errorf("dead = %+v", failed)
	}
	if dead.count() != 6 {
		t.Errorf("the dead endpoint was tried %d times, want 6", dead.count())
	}

	// A failed delivery can be sent again once the endpoint recovers.
	dead.fail = nil
	c.must(http.StatusAccepted, "POST", fmt.Sprintf("/api/v1/webhook-deliveries/%d/redeliver", failed.ID), nil)
	e.drain(t, w)
	for _, d := range c.deliveries(ep2.ID) {
		if d.ID == failed.ID && (d.Status != "delivered" || d.Attempts != 1) {
			t.Errorf("after redelivery = %+v", d)
		}
	}
	c.must(http.StatusNotFound, "POST", "/api/v1/webhook-deliveries/999999/redeliver", nil)
}

func TestWebhooksCannotReachPrivateAddressesUnlessAllowed(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("SSR")
	catch := newCatcher(t) // listens on 127.0.0.1
	ep := c.addHook("SSR", catch.srv.URL, []string{"ticket.created"})
	c.createTicket("SSR", map[string]any{"title": "x"})

	strict := e.worker(false)
	strict.Backoff = []time.Duration{time.Millisecond}
	e.drain(t, strict)
	if catch.count() != 0 {
		t.Fatal("a webhook reached a loopback address")
	}
	ds := c.deliveries(ep.ID)
	if len(ds) != 1 || ds[0].Status != "failed" || !strings.Contains(ds[0].Error, "private or internal") {
		t.Errorf("delivery = %+v", ds)
	}
	// With the operator's say-so, it goes through.
	c.must(http.StatusAccepted, "POST", fmt.Sprintf("/api/v1/webhook-deliveries/%d/redeliver", ds[0].ID), nil)
	e.drain(t, e.worker(true))
	if catch.count() != 1 {
		t.Errorf("allowed delivery count = %d", catch.count())
	}
}

func TestWebhookTestPingAndValidation(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("PNG")
	catch := newCatcher(t)
	ep := c.addHook("PNG", catch.srv.URL, nil)
	c.must(http.StatusAccepted, "POST", fmt.Sprintf("/api/v1/webhooks/%d/test", ep.ID), nil)
	e.drain(t, e.worker(true))
	if ev := catch.events(); len(ev) != 1 || ev[0] != "ping" {
		t.Errorf("events = %v", ev)
	}

	post := func(body map[string]any) int {
		resp, _ := c.do("POST", "/api/v1/projects/PNG/webhooks", body)
		return resp.StatusCode
	}
	for name, body := range map[string]map[string]any{
		"not a url":     {"url": "hello"},
		"ftp":           {"url": "ftp://example.com/x"},
		"credentials":   {"url": "https://user:pass@example.com/hook"},
		"no host":       {"url": "https:///path"},
		"unknown event": {"url": "https://example.com/h", "events": []string{"ticket.exploded"}},
		"too long":      {"url": "https://example.com/" + strings.Repeat("a", 2100)},
		"missing url":   {},
		"unknown field": {"url": "https://example.com/h", "color": "red"},
	} {
		if code := post(body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	c.must(http.StatusBadRequest, "PATCH", fmt.Sprintf("/api/v1/webhooks/%d", ep.ID), map[string]any{"url": "nope"})
}

func TestWebhookSecretsNeedAnEncryptionKey(t *testing.T) {
	e := newEnv(t) // no key
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("KEY")
	c.must(http.StatusServiceUnavailable, "POST", "/api/v1/projects/KEY/webhooks", map[string]any{"url": "https://example.com/h"})
	list := parse[struct {
		CanEncrypt bool `json:"can_encrypt"`
	}](t, c.must(http.StatusOK, "GET", "/api/v1/projects/KEY/webhooks", nil))
	if list.CanEncrypt {
		t.Error("can_encrypt without a key")
	}
}

func TestWebhookAndTokenManagementIsForProjectAdmins(t *testing.T) {
	e := newEnv(t, integrations)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("ADM")
	ep := admin.addHook("ADM", "https://example.com/h", nil)
	tok := parse[domain.IntakeToken](t, admin.must(http.StatusCreated, "POST", "/api/v1/projects/ADM/intake-tokens", map[string]any{"name": "ci"}))

	maint := e.login("maint@example.com", domain.RoleMember)
	admin.setRole("ADM", maint.User.ID, domain.ProjectMaintainer)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	for name, cl := range map[string]*client{"maintainer": maint, "viewer": viewer} {
		for _, r := range []struct {
			method, path string
			body         any
		}{
			{"GET", "/api/v1/projects/ADM/webhooks", nil},
			{"POST", "/api/v1/projects/ADM/webhooks", map[string]any{"url": "https://example.com/x"}},
			{"PATCH", fmt.Sprintf("/api/v1/webhooks/%d", ep.ID), map[string]any{"active": false}},
			{"DELETE", fmt.Sprintf("/api/v1/webhooks/%d", ep.ID), nil},
			{"POST", fmt.Sprintf("/api/v1/webhooks/%d/test", ep.ID), nil},
			{"GET", fmt.Sprintf("/api/v1/webhooks/%d/deliveries", ep.ID), nil},
			{"GET", "/api/v1/projects/ADM/intake-tokens", nil},
			{"POST", "/api/v1/projects/ADM/intake-tokens", map[string]any{"name": "x"}},
			{"DELETE", fmt.Sprintf("/api/v1/intake-tokens/%d", tok.ID), nil},
		} {
			cl.must(http.StatusForbidden, r.method, r.path, r.body)
		}
		_ = name
	}
}

func TestEventTailerFansOutEachEventOnce(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("TLR")
	ep := c.addHook("TLR", "https://example.com/h", nil)
	tk := c.createTicket("TLR", map[string]any{"title": "x"}) // created + initial status
	c.must(http.StatusCreated, "POST", "/api/v1/tickets/"+tk.Key+"/comments", map[string]any{"body": "hi"})

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 3; j++ {
				if _, err := e.st.FanOutEvents(context.Background(), 200); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if n := len(c.deliveries(ep.ID)); n != 3 {
		t.Errorf("%d deliveries from concurrent tailers, want 3 (created, initial status, comment)", n)
	}
}

// ---- the job queue ----

func TestEachJobIsClaimedByExactlyOneWorker(t *testing.T) {
	e := newEnv(t, integrations)
	ctx := context.Background()
	const n = 40
	for i := 0; i < n; i++ {
		if _, err := e.st.EnqueueJob(ctx, "test.job", map[string]int{"i": i}, time.Time{}, 3); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	seen := map[int64]int{}
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				j, err := e.st.ClaimJob(ctx)
				if err != nil {
					t.Error(err)
					return
				}
				if j == nil {
					return
				}
				if j.Kind == "test.job" {
					mu.Lock()
					seen[j.ID]++
					mu.Unlock()
				}
				_ = e.st.FinishJob(ctx, j.ID)
			}
		}()
	}
	wg.Wait()
	if len(seen) < n {
		t.Fatalf("%d jobs claimed, want at least %d", len(seen), n)
	}
	for id, c := range seen {
		if c != 1 {
			t.Errorf("job %d was claimed %d times", id, c)
		}
	}
}

func TestJobsWaitForTheirTimeAndRetryWithBackoff(t *testing.T) {
	e := newEnv(t, integrations)
	ctx := context.Background()
	// Drain whatever other tests left so this one sees only its own job.
	for {
		j, err := e.st.ClaimJob(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if j == nil {
			break
		}
		_ = e.st.FinishJob(ctx, j.ID)
	}
	id, err := e.st.EnqueueJob(ctx, "later", nil, time.Now().Add(time.Hour), 2)
	if err != nil {
		t.Fatal(err)
	}
	if j, _ := e.st.ClaimJob(ctx); j != nil && j.ID == id {
		t.Fatal("a job due in an hour was claimed now")
	}
	id2, _ := e.st.EnqueueJob(ctx, "retry", nil, time.Time{}, 2)
	j, _ := e.st.ClaimJob(ctx)
	if j == nil || j.ID != id2 || j.Attempts != 1 {
		t.Fatalf("claimed %+v", j)
	}
	if final, err := e.st.RetryJob(ctx, j.ID, "boom", time.Hour); err != nil || final {
		t.Fatalf("first failure: final=%v err=%v", final, err)
	}
	if j, _ := e.st.ClaimJob(ctx); j != nil && j.ID == id2 {
		t.Fatal("a job waiting out its backoff was claimed")
	}
	if final, _ := e.st.RetryJob(ctx, id2, "boom again", 0); final {
		// attempts is still 1 here (the second claim never happened), so it is not final yet
		t.Fatal("final too early")
	}
	j, _ = e.st.ClaimJob(ctx)
	if j == nil || j.ID != id2 || j.Attempts != 2 {
		t.Fatalf("reclaimed %+v", j)
	}
	if final, _ := e.st.RetryJob(ctx, j.ID, "last", 0); !final {
		t.Error("the last attempt did not finish the job")
	}
}

// ---- notifications ----

func (c *client) notifications(query string) (items []domain.Notification, unread int, next *int64) {
	c.t.Helper()
	r := parse[struct {
		Items  []domain.Notification `json:"items"`
		Unread int                   `json:"unread"`
		Next   *int64                `json:"next_cursor"`
	}](c.t, c.must(http.StatusOK, "GET", "/api/v1/notifications"+query, nil))
	return r.Items, r.Unread, r.Next
}

func TestAssignmentNotifications(t *testing.T) {
	e := newEnv(t)
	alice := e.login("alice@example.com", domain.RoleAdmin)
	bob := e.login("bob@example.com", domain.RoleMember)
	alice.createProject("NTF")

	// Assigned on creation.
	tk := alice.createTicket("NTF", map[string]any{"title": "Review the thing", "assignee_id": bob.User.ID})
	ns, unread, _ := bob.notifications("")
	if len(ns) != 1 || unread != 1 || ns[0].Type != "assigned" || ns[0].Ticket.Key != tk.Key || ns[0].Actor.ID != alice.User.ID || ns[0].ReadAt != nil {
		t.Fatalf("bob's notifications = %+v (unread %d)", ns, unread)
	}
	// Assigning yourself tells nobody.
	alice.createTicket("NTF", map[string]any{"title": "mine", "assignee_id": alice.User.ID})
	if ns, _, _ := alice.notifications(""); len(ns) != 0 {
		t.Errorf("alice was notified of her own assignment: %+v", ns)
	}
	// Reassigning to someone notifies them, and an edit that leaves it alone does not.
	other := alice.createTicket("NTF", map[string]any{"title": "later"})
	alice.must(http.StatusOK, "PATCH", "/api/v1/tickets/"+other.Key, map[string]any{"assignee_id": bob.User.ID})
	alice.must(http.StatusOK, "PATCH", "/api/v1/tickets/"+other.Key, map[string]any{"title": "later, renamed"})
	if ns, _, _ := bob.notifications(""); len(ns) != 2 {
		t.Errorf("bob has %d notifications, want 2", len(ns))
	}
	// Unassigning notifies nobody.
	alice.must(http.StatusOK, "PATCH", "/api/v1/tickets/"+other.Key, map[string]any{"assignee_id": nil})
	if _, unread, _ := bob.notifications(""); unread != 2 {
		t.Errorf("unread = %d", unread)
	}
}

func TestCommentAndMentionNotifications(t *testing.T) {
	e := newEnv(t)
	alice := e.login("alice@example.com", domain.RoleAdmin)
	bob := e.login("bob@example.com", domain.RoleMember)
	carol := e.login("carol@example.com", domain.RoleMember)
	dave := e.login("dave@example.com", domain.RoleMember)
	alice.createProject("CMT")
	alice.setRole("CMT", carol.User.ID, domain.ProjectContributor)
	// Alice reported it; bob is assigned.
	tk := alice.createTicket("CMT", map[string]any{"title": "Discuss", "assignee_id": bob.User.ID})
	bob.notifications("") // (the assignment)

	comment := func(cl *client, body string) {
		cl.must(http.StatusCreated, "POST", "/api/v1/tickets/"+tk.Key+"/comments", map[string]any{"body": body})
	}
	// Carol comments: the assignee and the reporter hear about it; she does not.
	comment(carol, "I have thoughts")
	for name, cl := range map[string]*client{"alice (reporter)": alice, "bob (assignee)": bob} {
		ns, _, _ := cl.notifications("")
		if len(ns) == 0 || ns[0].Type != "commented" || ns[0].Actor.ID != carol.User.ID || !strings.Contains(string(ns[0].Data), "I have thoughts") {
			t.Errorf("%s: %+v", name, ns)
		}
	}
	if ns, _, _ := carol.notifications(""); len(ns) != 0 {
		t.Errorf("the author was notified of her own comment: %+v", ns)
	}
	if ns, _, _ := dave.notifications(""); len(ns) != 0 {
		t.Errorf("a bystander was notified: %+v", ns)
	}

	// A mention reaches the named person; they are told once, as a mention, even if
	// they are also the assignee. An email address is not a mention.
	comment(carol, "@dave please look, and @bob too. cc @nobody, see mail dave@example.com")
	dns, _, _ := dave.notifications("")
	if len(dns) != 1 || dns[0].Type != "mentioned" || dns[0].Ticket.Key != tk.Key {
		t.Fatalf("dave's notifications = %+v", dns)
	}
	bns, _, _ := bob.notifications("")
	if bns[0].Type != "mentioned" {
		t.Errorf("bob (assignee and mentioned) got %q first, want mentioned", bns[0].Type)
	}
	mentionsOfBob := 0
	for _, n := range bns {
		if n.Type == "mentioned" || (n.Type == "commented" && strings.Contains(string(n.Data), "@dave")) {
			mentionsOfBob++
		}
	}
	if mentionsOfBob != 1 {
		t.Errorf("bob was told %d times about the one comment", mentionsOfBob)
	}
	// Ambiguous names reach nobody: two people share the part before the @.
	sams := []*client{e.login("sam@one.example", domain.RoleMember), e.login("sam@two.example", domain.RoleMember)}
	comment(carol, "@sam which of you?")
	for _, cl := range sams {
		email := cl.User.Email
		if ns, _, _ := cl.notifications(""); len(ns) != 0 {
			t.Errorf("%s was notified by an ambiguous mention", email)
		}
	}
}

func TestReadingNotifications(t *testing.T) {
	e := newEnv(t)
	alice := e.login("alice@example.com", domain.RoleAdmin)
	bob := e.login("bob@example.com", domain.RoleMember)
	carol := e.login("carol@example.com", domain.RoleMember)
	alice.createProject("RDN")
	for i := 0; i < 5; i++ {
		alice.createTicket("RDN", map[string]any{"title": fmt.Sprintf("t%d", i), "assignee_id": bob.User.ID})
	}
	all, unread, _ := bob.notifications("")
	if len(all) != 5 || unread != 5 || all[0].ID < all[4].ID {
		t.Fatalf("notifications = %d, unread %d (newest first?)", len(all), unread)
	}
	// Paging.
	first, _, next := bob.notifications("?limit=2")
	if len(first) != 2 || next == nil || *next != first[1].ID {
		t.Fatalf("first page = %+v, next %v", first, next)
	}
	second, _, next2 := bob.notifications(fmt.Sprintf("?limit=2&before=%d", *next))
	if len(second) != 2 || second[0].ID >= first[1].ID || next2 == nil {
		t.Errorf("second page = %+v", second)
	}
	last, _, next3 := bob.notifications(fmt.Sprintf("?limit=2&before=%d", *next2))
	if len(last) != 1 || next3 != nil {
		t.Errorf("last page = %+v next %v", last, next3)
	}
	// Reading one.
	bob.must(http.StatusNoContent, "POST", fmt.Sprintf("/api/v1/notifications/%d/read", all[0].ID), nil)
	bob.must(http.StatusNoContent, "POST", fmt.Sprintf("/api/v1/notifications/%d/read", all[0].ID), nil) // again is fine
	if _, unread, _ := bob.notifications(""); unread != 4 {
		t.Errorf("unread = %d, want 4", unread)
	}
	if un, _, _ := bob.notifications("?unread=true"); len(un) != 4 {
		t.Errorf("unread list = %d", len(un))
	}
	// Not someone else's.
	carol.must(http.StatusNotFound, "POST", fmt.Sprintf("/api/v1/notifications/%d/read", all[1].ID), nil)
	if _, unread, _ := bob.notifications(""); unread != 4 {
		t.Error("carol marked bob's notification read")
	}
	// All of them.
	r := parse[struct{ Marked int }](t, bob.must(http.StatusOK, "POST", "/api/v1/notifications/read-all", nil))
	if r.Marked != 4 {
		t.Errorf("marked = %d, want 4", r.Marked)
	}
	if _, unread, _ := bob.notifications(""); unread != 0 {
		t.Errorf("unread = %d after read-all", unread)
	}
	for _, q := range []string{"?limit=0", "?limit=500", "?limit=x", "?before=-1", "?before=x"} {
		bob.must(http.StatusBadRequest, "GET", "/api/v1/notifications"+q, nil)
	}
	e.anon().must(http.StatusUnauthorized, "GET", "/api/v1/notifications", nil)
}

func TestSystemAccountsAreNotPeople(t *testing.T) {
	e := newEnv(t, integrations)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("SYS")
	tk := c.createTicket("SYS", map[string]any{"title": "x"})
	c.setRules("SYS", "", "Done", false, false)
	ghSend(t, e, replay.Options{Event: "pr-merged", Key: tk.Key}) // creates the GitHub account

	users := parse[items[domain.User]](t, c.must(http.StatusOK, "GET", "/api/v1/users", nil)).Items
	for _, u := range users {
		if strings.HasSuffix(u.Email, "@system.invalid") {
			t.Errorf("system account %s appears among the people", u.Email)
		}
	}
	// It cannot sign in, whatever is tried.
	for _, pw := range []string{"", "!", "password", testPassword} {
		resp, _ := e.anon().do("POST", "/api/v1/auth/login", map[string]string{"email": "github@system.invalid", "password": pw})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("the GitHub account logged in with %q: %d", pw, resp.StatusCode)
		}
	}
	// It is never notified, even if assigned.
	bot, err := e.st.SystemUser(context.Background(), e.orgID, store.SystemGitHub)
	if err != nil {
		t.Fatal(err)
	}
	c.must(http.StatusOK, "PATCH", "/api/v1/tickets/"+tk.Key, map[string]any{"assignee_id": bot.ID})
	if ns, err := e.st.ListNotifications(context.Background(), bot.ID, false, 0, 10); err != nil || len(ns) != 0 {
		t.Errorf("the system account was notified: %+v %v", ns, err)
	}
}

// ---- reminders ----

func TestRemindersAndEscalation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	admin := e.login("admin@example.com", domain.RoleAdmin)
	bob := e.login("bob@example.com", domain.RoleMember)
	maint := e.login("maint@example.com", domain.RoleMember)
	admin.createProject("REM")
	admin.setRole("REM", maint.User.ID, domain.ProjectMaintainer)
	sts := admin.statuses("REM")

	now := time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC)
	day := func(offset int) string { return now.AddDate(0, 0, offset).Format("2006-01-02") }
	mk := func(title string, assignee *client, due string) domain.Ticket {
		body := map[string]any{"title": title, "due_date": due}
		if assignee != nil {
			body["assignee_id"] = assignee.User.ID
		}
		return admin.createTicket("REM", body)
	}
	today := mk("due today", bob, day(0))
	tomorrow := mk("due tomorrow", bob, day(1))
	late1 := mk("one day late", bob, day(-1))
	later := mk("a week away", bob, day(7))            // not yet
	nobody := mk("overdue, no assignee", nil, day(-9)) // no one to remind; escalates
	veryLate := mk("long overdue", bob, day(-5))       // escalates
	finished := mk("late but done", bob, day(-4))
	admin.moveTo(finished.Key, "Done", sts)
	_ = later

	res, err := e.st.RunReminders(ctx, e.orgID, now, 3)
	if err != nil {
		t.Fatal(err)
	}
	// Bob gets one digest naming the due and the overdue tickets, not one per ticket.
	bobNotes, _, _ := bob.notifications("?unread=true")
	var digest *domain.Notification
	for i := range bobNotes {
		if bobNotes[i].Type == "reminder" {
			if digest != nil {
				t.Fatal("bob got more than one reminder digest")
			}
			digest = &bobNotes[i]
		}
	}
	if digest == nil || digest.Ticket != nil {
		t.Fatalf("bob's notifications = %+v", bobNotes)
	}
	var data struct {
		Due     []struct{ Key string }
		Overdue []struct {
			Key      string
			DaysOver int `json:"days_overdue"`
		}
	}
	if err := json.Unmarshal(digest.Data, &data); err != nil {
		t.Fatal(err)
	}
	dueKeys, overdue := map[string]bool{}, map[string]int{}
	for _, d := range data.Due {
		dueKeys[d.Key] = true
	}
	for _, d := range data.Overdue {
		overdue[d.Key] = d.DaysOver
	}
	if len(dueKeys) != 2 || !dueKeys[today.Key] || !dueKeys[tomorrow.Key] {
		t.Errorf("due = %v, want today and tomorrow", dueKeys)
	}
	if len(overdue) != 2 || overdue[late1.Key] != 1 || overdue[veryLate.Key] != 5 {
		t.Errorf("overdue = %v, want one day late (1) and long overdue (5)", overdue)
	}
	if res.Reminders != 1 || res.Tickets != 4 {
		t.Errorf("result = %+v, want 1 person and 4 tickets", res)
	}
	// Escalation: the two tickets overdue by 3+ days go to the maintainer (not the
	// assignee, who has their own reminder), once, in one digest.
	mNotes, _, _ := maint.notifications("")
	var esc *domain.Notification
	for i := range mNotes {
		if mNotes[i].Type == "escalation" {
			esc = &mNotes[i]
		}
	}
	if esc == nil {
		t.Fatalf("the maintainer's notifications = %+v", mNotes)
	}
	var edata struct {
		Tickets []struct{ Key, Assignee string }
	}
	_ = json.Unmarshal(esc.Data, &edata)
	escKeys := map[string]string{}
	for _, tk := range edata.Tickets {
		escKeys[tk.Key] = tk.Assignee
	}
	if len(escKeys) != 2 || escKeys[veryLate.Key] != "bob" && escKeys[veryLate.Key] != bob.User.Name || escKeys[nobody.Key] != "" {
		t.Errorf("escalated = %v", escKeys)
	}
	if res.Escalations < 1 || res.Escalated != 2 {
		t.Errorf("result = %+v, want 2 tickets escalated", res)
	}
	// The project's admin (who created it) answers for it too; the assignee does not
	// get an escalation about their own ticket.
	var adminGot bool
	ans, _, _ := admin.notifications("")
	for _, n := range ans {
		adminGot = adminGot || n.Type == "escalation"
	}
	if !adminGot {
		t.Error("the project admin was not escalated to")
	}
	for _, n := range bobNotes {
		if n.Type == "escalation" {
			t.Error("the assignee was escalated to about their own ticket")
		}
	}

	// Running again the same day sends nothing: reminded once per ticket, and throttled.
	again, err := e.st.RunReminders(ctx, e.orgID, now.Add(3*time.Hour), 3)
	if err != nil {
		t.Fatal(err)
	}
	if again != (store.ReminderResult{}) {
		t.Errorf("a second pass the same day sent %+v", again)
	}

	// A new overdue ticket the same day waits for tomorrow (one digest a day).
	fresh := mk("overdue, found later", bob, day(-1))
	if r, _ := e.st.RunReminders(ctx, e.orgID, now.Add(5*time.Hour), 3); r.Reminders != 0 {
		t.Errorf("a second digest the same day: %+v", r)
	}
	next, err := e.st.RunReminders(ctx, e.orgID, now.AddDate(0, 0, 1), 3)
	if err != nil {
		t.Fatal(err)
	}
	// Tomorrow: the new ticket is named, and the ones already reminded are not. Tickets
	// that were due today are now a day late and get their one overdue reminder.
	if next.Reminders != 1 {
		t.Fatalf("next day = %+v", next)
	}
	top, _, _ := bob.notifications("?limit=1")
	var nd struct {
		Due, Overdue []struct{ Key string }
	}
	_ = json.Unmarshal(top[0].Data, &nd)
	got := map[string]bool{}
	for _, d := range nd.Overdue {
		got[d.Key] = true
	}
	if !got[fresh.Key] || !got[today.Key] || got[veryLate.Key] || got[late1.Key] {
		t.Errorf("tomorrow's overdue = %v; want the new ticket and yesterday's due-today, not the ones already reminded", got)
	}
	// Finishing a ticket stops reminders about it.
	admin.moveTo(tomorrow.Key, "Done", sts)
	if r, _ := e.st.RunReminders(ctx, e.orgID, now.AddDate(0, 0, 2), 3); r.Tickets > 0 {
		for _, n := range func() []domain.Notification { ns, _, _ := bob.notifications("?limit=1"); return ns }() {
			if strings.Contains(string(n.Data), tomorrow.Key) {
				t.Errorf("reminded about a finished ticket: %s", n.Data)
			}
		}
	}
}

// A maintainer who is the assignee is not escalated to about their own ticket, but the
// project's other owners are.
func TestEscalationSkipsTheAssignee(t *testing.T) {
	e := newEnv(t)
	alice := e.login("alice@example.com", domain.RoleAdmin) // project admin by creating it
	bob := e.login("bob@example.com", domain.RoleMember)
	alice.createProject("OWN")
	alice.setRole("OWN", bob.User.ID, domain.ProjectMaintainer)
	past := time.Now().UTC().AddDate(0, 0, -10).Format("2006-01-02")
	alicesTicket := alice.createTicket("OWN", map[string]any{"title": "alice's", "due_date": past, "assignee_id": alice.User.ID})
	bobsTicket := alice.createTicket("OWN", map[string]any{"title": "bob's", "due_date": past, "assignee_id": bob.User.ID})

	res := parse[store.ReminderResult](t, alice.must(http.StatusOK, "POST", "/api/v1/reminders/run", nil))
	if res.Escalated != 2 {
		t.Fatalf("result = %+v", res)
	}
	escalated := func(cl *client) map[string]bool {
		out := map[string]bool{}
		ns, _, _ := cl.notifications("")
		for _, n := range ns {
			if n.Type != "escalation" {
				continue
			}
			var d struct{ Tickets []struct{ Key string } }
			_ = json.Unmarshal(n.Data, &d)
			for _, tk := range d.Tickets {
				out[tk.Key] = true
			}
		}
		return out
	}
	if a := escalated(alice); !a[bobsTicket.Key] || a[alicesTicket.Key] {
		t.Errorf("alice was escalated %v: want bob's ticket only", a)
	}
	if b := escalated(bob); !b[alicesTicket.Key] || b[bobsTicket.Key] {
		t.Errorf("bob was escalated %v: want alice's ticket only", b)
	}
}

func TestEscalationFallsBackToOrgAdminsAndRemindersCanBeRunByAdmins(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	root := e.login("root@example.com", domain.RoleAdmin) // an org admin who is not in the project
	member := e.login("member@example.com", domain.RoleMember)
	admin.createProject("ESC")
	// Nobody in the project is a maintainer or admin. The API will not let a project lose
	// its last admin, so set the case up directly.
	if _, err := e.pool(t).Exec(context.Background(),
		`DELETE FROM project_members WHERE project_id = (SELECT id FROM projects WHERE org_id = $1 AND key = 'ESC')`, e.orgID); err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().AddDate(0, 0, -10).Format("2006-01-02")
	admin.createTicket("ESC", map[string]any{"title": "ancient", "due_date": past, "assignee_id": member.User.ID})

	res := parse[store.ReminderResult](t, admin.must(http.StatusOK, "POST", "/api/v1/reminders/run", nil))
	if res.Reminders != 1 || res.Escalated != 1 {
		t.Errorf("result = %+v", res)
	}
	ns, _, _ := root.notifications("")
	if len(ns) != 1 || ns[0].Type != "escalation" {
		t.Errorf("the org admin's notifications = %+v (escalation falls back to org admins)", ns)
	}
	// An empty list is an empty array in the notification's data, never null.
	mine, _, _ := member.notifications("")
	var digest *domain.Notification
	for i := range mine {
		if mine[i].Type == "reminder" {
			digest = &mine[i]
		}
	}
	if digest == nil || !strings.Contains(string(digest.Data), `"due":[]`) || strings.Contains(string(digest.Data), "null") {
		t.Errorf("the assignee's reminder = %+v", digest)
	}
	member.must(http.StatusForbidden, "POST", "/api/v1/reminders/run", nil)
	e.anon().must(http.StatusUnauthorized, "POST", "/api/v1/reminders/run", nil)
}

// ---- intake ----

func (e *env) intake(token string, body any) (int, map[string]json.RawMessage) {
	e.t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/api/v1/intake/tickets", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	var out map[string]json.RawMessage
	_ = json.Unmarshal(b, &out)
	return resp.StatusCode, out
}

func (e *env) newToken(c *client, project, name string) string {
	e.t.Helper()
	return parse[domain.IntakeToken](e.t, c.must(http.StatusCreated, "POST", "/api/v1/projects/"+project+"/intake-tokens", map[string]any{"name": name})).Token
}

func ticketOf(t *testing.T, out map[string]json.RawMessage) domain.Ticket {
	t.Helper()
	var tk domain.Ticket
	if err := json.Unmarshal(out["ticket"], &tk); err != nil {
		t.Fatal(err)
	}
	return tk
}

func TestIntakeCreatesTicketsWithAToken(t *testing.T) {
	e := newEnv(t, integrations)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("INT")
	token := e.newToken(admin, "INT", "monitoring")
	if !strings.HasPrefix(token, "gsdi_") {
		t.Fatalf("token = %q", token)
	}
	team := parse[domain.Team](t, admin.must(http.StatusCreated, "POST", "/api/v1/teams", map[string]any{"name": "Ops"}))
	admin.must(http.StatusCreated, "POST", "/api/v1/projects/INT/components", map[string]any{"name": "API", "owner_team_id": team.ID})
	devc := e.login("dev@example.com", domain.RoleMember)
	dev := devc.User

	code, out := e.intake(token, map[string]any{
		"title": "  Disk almost full on db-1  ", "description": "92% used", "type": "bug", "priority": "high",
		"labels": []string{"Ops", "disk"}, "due_date": "2031-01-02", "points": 2, "component": "api", "assignee": dev.Email,
	})
	if code != http.StatusCreated {
		t.Fatalf("status = %d: %v", code, out)
	}
	tk := ticketOf(t, out)
	if tk.Title != "Disk almost full on db-1" || tk.Type != "bug" || tk.Priority != "high" || tk.Reporter.Name != "Intake API" ||
		tk.Component == nil || tk.Component.Name != "API" || tk.Assignee == nil || tk.Assignee.ID != dev.ID || tk.DueDate == nil || *tk.DueDate != "2031-01-02" {
		t.Errorf("ticket = %+v", tk)
	}
	if string(out["duplicate"]) != "false" || string(out["occurrences"]) != "1" {
		t.Errorf("response = %v", out)
	}
	// The assignee was told, and the ticket is in the project like any other.
	if ns, _, _ := devc.notifications(""); len(ns) != 1 || ns[0].Type != "assigned" {
		t.Errorf("the assignee's notifications = %+v", ns)
	}
	if got := parse[domain.Ticket](t, admin.must(http.StatusOK, "GET", "/api/v1/tickets/"+tk.Key, nil)); got.Key != tk.Key {
		t.Errorf("got %s", got.Key)
	}
	// The token shows up in the list without its secret, and records use.
	list := parse[items[domain.IntakeToken]](t, admin.must(http.StatusOK, "GET", "/api/v1/projects/INT/intake-tokens", nil)).Items
	if len(list) != 1 || list[0].Token != "" || list[0].LastUsedAt == nil || list[0].Name != "monitoring" {
		t.Errorf("tokens = %+v", list)
	}
	// Minimal request: defaults.
	if code, out := e.intake(token, map[string]any{"title": "just a title"}); code != http.StatusCreated || ticketOf(t, out).Type != "task" {
		t.Errorf("minimal = %d %v", code, out)
	}
}

func TestIntakeRejectsBadCredentialsAndInput(t *testing.T) {
	e := newEnv(t, integrations)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("BAD")
	admin.createProject("OTH")
	token := e.newToken(admin, "BAD", "t")

	for name, tok := range map[string]string{"none": "", "garbage": "gsdi_nope", "wrong prefix": "Bearer", "a session-like value": "abc"} {
		if code, _ := e.intake(tok, map[string]any{"title": "x"}); code != http.StatusUnauthorized {
			t.Errorf("%s = %d, want 401", name, code)
		}
	}
	for name, body := range map[string]map[string]any{
		"no title":          {"description": "x"},
		"blank title":       {"title": "   "},
		"epic":              {"title": "x", "type": "epic"},
		"sub-task":          {"title": "x", "type": "sub-task"},
		"unknown type":      {"title": "x", "type": "chore"},
		"unknown priority":  {"title": "x", "priority": "urgent"},
		"huge points":       {"title": "x", "points": 99999},
		"bad date":          {"title": "x", "due_date": "soon"},
		"unknown component": {"title": "x", "component": "nope"},
		"unknown assignee":  {"title": "x", "assignee": "nobody@example.com"},
		"bad on_duplicate":  {"title": "x", "dedupe_key": "k", "on_duplicate": "merge"},
		"on_duplicate only": {"title": "x", "on_duplicate": "group"},
		"long key":          {"title": "x", "dedupe_key": strings.Repeat("k", 300)},
		"unknown field":     {"title": "x", "project": "OTH"},
	} {
		if code, _ := e.intake(token, body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	// A token only writes to its own project, whatever the body says.
	code, out := e.intake(token, map[string]any{"title": "stays here"})
	if code != http.StatusCreated || !strings.HasPrefix(ticketOf(t, out).Key, "BAD-") {
		t.Errorf("= %d %v", code, out)
	}
	// Revoked tokens stop working at once.
	list := parse[items[domain.IntakeToken]](t, admin.must(http.StatusOK, "GET", "/api/v1/projects/BAD/intake-tokens", nil)).Items
	admin.must(http.StatusNoContent, "DELETE", fmt.Sprintf("/api/v1/intake-tokens/%d", list[0].ID), nil)
	if code, _ := e.intake(token, map[string]any{"title": "x"}); code != http.StatusUnauthorized {
		t.Errorf("a revoked token = %d", code)
	}
	admin.must(http.StatusNotFound, "DELETE", fmt.Sprintf("/api/v1/intake-tokens/%d", list[0].ID), nil)
	admin.must(http.StatusBadRequest, "POST", "/api/v1/projects/BAD/intake-tokens", map[string]any{"name": ""})
}

func TestIntakeDeduplicates(t *testing.T) {
	e := newEnv(t, integrations)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("DUP")
	sts := admin.statuses("DUP")
	token := e.newToken(admin, "DUP", "alerts")

	// Skip (the default): a repeat returns the existing ticket and adds nothing.
	_, first := e.intake(token, map[string]any{"title": "Disk full", "dedupe_key": "disk:db-1"})
	a := ticketOf(t, first)
	code, again := e.intake(token, map[string]any{"title": "Disk full (again)", "dedupe_key": "disk:db-1"})
	if code != http.StatusOK || string(again["duplicate"]) != "true" || ticketOf(t, again).Key != a.Key || string(again["occurrences"]) != "1" {
		t.Fatalf("skip = %d %v", code, again)
	}
	list := parse[items[domain.Ticket]](t, admin.must(http.StatusOK, "GET", "/api/v1/projects/DUP/tickets", nil))
	if len(list.Items) != 1 {
		t.Errorf("%d tickets after a skipped repeat, want 1", len(list.Items))
	}

	// Group: the repeat is recorded on the ticket.
	_, g1 := e.intake(token, map[string]any{"title": "Latency", "dedupe_key": "lat", "on_duplicate": "group"})
	b := ticketOf(t, g1)
	for i := 2; i <= 3; i++ {
		code, g := e.intake(token, map[string]any{"title": "Latency", "description": fmt.Sprintf("p99 = %dms", i*100), "dedupe_key": "lat", "on_duplicate": "group"})
		if code != http.StatusOK || string(g["occurrences"]) != fmt.Sprint(i) {
			t.Fatalf("group %d = %d %v", i, code, g)
		}
	}
	comments := parse[items[domain.Comment]](t, admin.must(http.StatusOK, "GET", "/api/v1/tickets/"+b.Key+"/comments", nil)).Items
	if len(comments) != 2 || comments[0].Author.Name != "Intake API" || !strings.Contains(comments[1].Body, "occurrence 3") || !strings.Contains(comments[1].Body, "p99 = 300ms") {
		t.Errorf("comments = %+v", comments)
	}
	if list := parse[items[domain.Ticket]](t, admin.must(http.StatusOK, "GET", "/api/v1/projects/DUP/tickets", nil)); len(list.Items) != 2 {
		t.Errorf("%d tickets, want 2 (one per key)", len(list.Items))
	}

	// Once the first is resolved, the same key opens a new ticket: the problem is back.
	admin.moveTo(a.Key, "Done", sts)
	code, back := e.intake(token, map[string]any{"title": "Disk full", "dedupe_key": "disk:db-1"})
	if code != http.StatusCreated || ticketOf(t, back).Key == a.Key || string(back["duplicate"]) != "false" {
		t.Errorf("after resolving = %d %v", code, back)
	}
	// Keys are per project: the same key elsewhere is not a repeat.
	admin.createProject("DU2")
	other := e.newToken(admin, "DU2", "alerts")
	if code, out := e.intake(other, map[string]any{"title": "Disk full", "dedupe_key": "disk:db-1"}); code != http.StatusCreated || string(out["duplicate"]) != "false" {
		t.Errorf("another project = %d %v", code, out)
	}
}

func TestConcurrentIntakeWithOneKeyCreatesOneTicket(t *testing.T) {
	e := newEnv(t, integrations)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("RAC")
	token := e.newToken(admin, "RAC", "storm")

	var wg sync.WaitGroup
	var mu sync.Mutex
	created, dupes := 0, 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _ := e.intake(token, map[string]any{"title": "Alert storm", "dedupe_key": "storm", "on_duplicate": "group"})
			mu.Lock()
			defer mu.Unlock()
			switch code {
			case http.StatusCreated:
				created++
			case http.StatusOK:
				dupes++
			default:
				t.Errorf("status %d", code)
			}
		}()
	}
	wg.Wait()
	if created != 1 || dupes != 11 {
		t.Errorf("created %d, duplicates %d; want 1 and 11", created, dupes)
	}
	list := parse[items[domain.Ticket]](t, admin.must(http.StatusOK, "GET", "/api/v1/projects/RAC/tickets", nil))
	if len(list.Items) != 1 {
		t.Fatalf("%d tickets", len(list.Items))
	}
	var occ int
	if err := e.pool(t).QueryRow(context.Background(), `SELECT t.occurrences FROM tickets t JOIN projects p ON p.id = t.project_id WHERE p.org_id = $1 AND p.key = 'RAC'`, e.orgID).Scan(&occ); err != nil || occ != 12 {
		t.Errorf("occurrences = %d (%v), want 12", occ, err)
	}
}

func TestKeysInHistoryAndLinksReadableByEveryone(t *testing.T) {
	e := newEnv(t, integrations)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("RDR")
	tk := admin.createTicket("RDR", map[string]any{"title": "x"})
	ghSend(t, e, replay.Options{Event: "pr-opened", Key: tk.Key})
	viewer := e.login("viewer@example.com", domain.RoleMember)
	if l := viewer.links(tk.Key); len(l) != 1 {
		t.Errorf("links = %+v", l)
	}
	viewer.must(http.StatusNotFound, "GET", "/api/v1/tickets/RDR-99/links", nil)
	// Events carry the new type through the history endpoint.
	found := false
	for _, ev := range viewer.history(tk.Key) {
		if ev.Type == domain.EventLinked && ev.Field == "pull_request acme/app#42" && ev.New == "open" && ev.Old == "" {
			found = true
		}
	}
	if !found {
		t.Error("the link is not in the ticket's history")
	}
	_ = base64.StdEncoding
}
