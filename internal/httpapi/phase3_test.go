package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

func (c *client) createScrumProject(key string) domain.Project {
	c.t.Helper()
	return parse[domain.Project](c.t, c.must(http.StatusCreated, "POST", "/api/v1/projects",
		map[string]any{"key": key, "name": key + " project", "method": "scrum"}))
}

func (c *client) newSprint(key, name string) domain.Sprint {
	c.t.Helper()
	return parse[domain.Sprint](c.t, c.must(http.StatusCreated, "POST", "/api/v1/projects/"+key+"/sprints", map[string]any{"name": name}))
}

func (c *client) sprint(id int64) domain.Sprint {
	c.t.Helper()
	return parse[domain.Sprint](c.t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/sprints/%d", id), nil))
}

func (c *client) startSprint(id int64, endsOn string) domain.Sprint {
	c.t.Helper()
	return parse[domain.Sprint](c.t, c.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/sprints/%d/start", id), map[string]any{"ends_on": endsOn}))
}

// place ranks and/or moves a ticket.
func (c *client) place(ticketKey string, body map[string]any) domain.Ticket {
	c.t.Helper()
	return parse[domain.Ticket](c.t, c.must(http.StatusOK, "POST", "/api/v1/tickets/"+ticketKey+"/rank", body))
}

func (c *client) planning(boardID int64, query string) domain.PlanningView {
	c.t.Helper()
	return parse[domain.PlanningView](c.t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/boards/%d/planning%s", boardID, query), nil))
}

func keysOf(ts []domain.Ticket) string {
	var ks []string
	for _, t := range ts {
		ks = append(ks, t.Key)
	}
	return strings.Join(ks, ",")
}

func inDays(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }

func scrumBoard(t *testing.T, c *client, key string) domain.Board {
	t.Helper()
	for _, b := range c.boards(key) {
		if b.Type == domain.BoardScrum {
			return b
		}
	}
	t.Fatalf("project %s has no scrum board", key)
	return domain.Board{}
}

func TestProjectMethodChoosesTheDefaultBoard(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createProject("KAN")
	c.createScrumProject("SCR")
	if bs := c.boards("KAN"); len(bs) != 1 || bs[0].Type != domain.BoardKanban || bs[0].Name != "Kanban board" {
		t.Fatalf("kanban project boards = %+v", bs)
	}
	if bs := c.boards("SCR"); len(bs) != 1 || bs[0].Type != domain.BoardScrum || bs[0].Name != "Sprint board" || len(bs[0].Columns) != 5 || bs[0].Columns[0].Name != "To Do" {
		t.Fatalf("scrum project boards = %+v", bs)
	}
	// A scrum project has no Backlog stage: tickets start at To Do and show on the sprint board.
	if wf := c.workflow("SCR"); len(wf.Statuses) != 5 || wf.Statuses[0].Name != "To Do" {
		t.Fatalf("scrum workflow = %+v", wf.Statuses)
	}
	if tk := c.createTicket("SCR", map[string]any{"title": "First"}); tk.Status.Name != "To Do" {
		t.Fatalf("a new scrum ticket starts in %q", tk.Status.Name)
	}
	if wf := c.workflow("KAN"); len(wf.Statuses) != 6 || wf.Statuses[0].Name != "Backlog" {
		t.Fatalf("kanban workflow = %+v", wf.Statuses)
	}
	c.must(400, "POST", "/api/v1/projects", map[string]any{"key": "BAD", "name": "x", "method": "waterfall"})
	// A scrum board can be added to a kanban project, and vice versa.
	second := parse[domain.Board](t, c.must(201, "POST", "/api/v1/projects/KAN/boards", map[string]any{"name": "Sprint board", "type": "scrum"}))
	if second.Type != domain.BoardScrum {
		t.Fatalf("added board = %+v", second)
	}
	// Planning is for scrum boards only.
	c.must(400, "GET", fmt.Sprintf("/api/v1/boards/%d/planning", c.boards("KAN")[0].ID), nil)
}

func TestRankingOrdersTheBacklog(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	owner.createScrumProject("SCR")
	board := scrumBoard(t, owner, "SCR")
	for i := 1; i <= 5; i++ {
		owner.createTicket("SCR", map[string]any{"title": fmt.Sprintf("T%d", i)})
	}
	order := func() string { return keysOf(owner.planning(board.ID, "").Backlog.Tickets) }
	if got := order(); got != "SCR-1,SCR-2,SCR-3,SCR-4,SCR-5" {
		t.Fatalf("new tickets go to the bottom, in order: %s", got)
	}

	before, _ := owner.do("GET", "/api/v1/tickets/SCR-5", nil)
	owner.place("SCR-5", map[string]any{"before": "SCR-1"})
	if got := order(); got != "SCR-5,SCR-1,SCR-2,SCR-3,SCR-4" {
		t.Fatalf("before the top: %s", got)
	}
	owner.place("SCR-1", map[string]any{"after": "SCR-3"})
	if got := order(); got != "SCR-5,SCR-2,SCR-3,SCR-1,SCR-4" {
		t.Fatalf("after a middle ticket: %s", got)
	}
	owner.place("SCR-2", map[string]any{"after": "scr-4"}) // keys are case-insensitive; after the last
	if got := order(); got != "SCR-5,SCR-3,SCR-1,SCR-4,SCR-2" {
		t.Fatalf("after the bottom: %s", got)
	}
	owner.place("SCR-3", map[string]any{"before": "SCR-5"})
	if got := order(); got != "SCR-3,SCR-5,SCR-1,SCR-4,SCR-2" {
		t.Fatalf("before the first: %s", got)
	}
	// Ranks strictly increase down the list.
	var prev int64 = -1 << 62
	for _, tk := range owner.planning(board.ID, "").Backlog.Tickets {
		if tk.Rank <= prev {
			t.Fatalf("ranks not strictly increasing: %d after %d", tk.Rank, prev)
		}
		prev = tk.Rank
	}
	// Ranking is not editing: the ETag does not move.
	after, _ := owner.do("GET", "/api/v1/tickets/SCR-5", nil)
	if before.Header.Get("ETag") != after.Header.Get("ETag") {
		t.Error("ranking changed the ticket's ETag, which would make open edits stale")
	}
	// Re-ranking relative to the same place is stable.
	owner.place("SCR-3", map[string]any{"before": "SCR-5"})
	if got := order(); got != "SCR-3,SCR-5,SCR-1,SCR-4,SCR-2" {
		t.Fatalf("repeat: %s", got)
	}

	// Validation and permissions.
	owner.must(400, "POST", "/api/v1/tickets/SCR-1/rank", map[string]any{"before": "SCR-2", "after": "SCR-3"})
	owner.must(400, "POST", "/api/v1/tickets/SCR-1/rank", map[string]any{"before": "SCR-1"})
	owner.must(400, "POST", "/api/v1/tickets/SCR-1/rank", map[string]any{"before": "SCR-99"})
	owner.must(400, "POST", "/api/v1/tickets/SCR-1/rank", map[string]any{"before": "nope"})
	owner.createProject("OTH")
	owner.createTicket("OTH", map[string]any{"title": "Elsewhere"})
	owner.must(400, "POST", "/api/v1/tickets/SCR-1/rank", map[string]any{"before": "OTH-1"})
	owner.must(400, "POST", "/api/v1/tickets/SCR-1/rank", map[string]any{"sprint_id": 999999})
	owner.must(404, "POST", "/api/v1/tickets/SCR-99/rank", map[string]any{"before": "SCR-1"})
	viewer.must(403, "POST", "/api/v1/tickets/SCR-1/rank", map[string]any{"before": "SCR-2"})
}

func TestRankingSurvivesRunningOutOfRoom(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createScrumProject("SCR")
	board := scrumBoard(t, c, "SCR")
	c.createTicket("SCR", map[string]any{"title": "Anchor"})
	c.createTicket("SCR", map[string]any{"title": "Bottom"})

	// Each insert halves the gap between Anchor and its successor; 2^20 runs out
	// after about twenty, which forces the project's ranks to be renumbered.
	var want []string
	for i := 0; i < 30; i++ {
		tk := c.createTicket("SCR", map[string]any{"title": fmt.Sprintf("X%d", i)})
		c.place(tk.Key, map[string]any{"after": "SCR-1"})
		want = append([]string{tk.Key}, want...)
	}
	got := keysOf(c.planning(board.ID, "").Backlog.Tickets)
	expected := "SCR-1," + strings.Join(want, ",") + ",SCR-2"
	if got != expected {
		t.Fatalf("order after 30 insertions into one gap:\n got %s\nwant %s", got, expected)
	}
	// And the other direction, repeatedly inserting just before the same ticket.
	want = nil
	for i := 0; i < 25; i++ {
		tk := c.createTicket("SCR", map[string]any{"title": fmt.Sprintf("Y%d", i)})
		c.place(tk.Key, map[string]any{"before": "SCR-2"})
		want = append(want, tk.Key)
	}
	got = keysOf(c.planning(board.ID, "").Backlog.Tickets)
	if !strings.HasSuffix(got, strings.Join(want, ",")+",SCR-2") {
		t.Fatalf("order after 25 insertions before one ticket: %s", got)
	}
}

func TestSprintLifecycleAndPermissions(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	maint := e.login("maint@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	owner.createScrumProject("SCR")
	owner.setRole("SCR", contrib.User.ID, domain.ProjectContributor)
	owner.setRole("SCR", maint.User.ID, domain.ProjectMaintainer)
	url := "/api/v1/projects/SCR/sprints"

	// Only maintainers and up manage sprints.
	for _, c := range []*client{viewer, contrib} {
		c.must(403, "POST", url, map[string]any{"name": "Nope"})
	}
	sp := maint.newSprint("SCR", "Sprint 1")
	if sp.State != domain.SprintPlanned || sp.TicketCount != 0 || sp.CommittedCount != nil || sp.CompletedCount != nil || sp.ScopeChanged {
		t.Fatalf("new sprint = %+v", sp)
	}
	sprintURL := fmt.Sprintf("/api/v1/sprints/%d", sp.ID)
	for _, c := range []*client{viewer, contrib} {
		c.must(200, "GET", sprintURL, nil) // anyone may read
		c.must(403, "PATCH", sprintURL, map[string]any{"name": "Nope"})
		c.must(403, "DELETE", sprintURL, nil)
		c.must(403, "POST", sprintURL+"/start", map[string]any{"ends_on": inDays(7)})
		c.must(403, "POST", sprintURL+"/complete", map[string]any{"destination": "backlog"})
	}

	// Validation.
	maint.must(409, "POST", url, map[string]any{"name": "sprint 1"})
	maint.must(400, "POST", url, map[string]any{"name": " "})
	maint.must(400, "POST", url, map[string]any{"name": "Bad dates", "starts_on": "soon"})
	maint.must(400, "POST", url, map[string]any{"name": "Backwards", "starts_on": inDays(5), "ends_on": inDays(1)})
	maint.must(404, "GET", "/api/v1/sprints/999999", nil)

	// Edit a planned sprint.
	upd := parse[domain.Sprint](t, maint.must(200, "PATCH", sprintURL, map[string]any{"name": "Sprint One", "goal": "Ship the board", "starts_on": inDays(0), "ends_on": inDays(14)}))
	if upd.Name != "Sprint One" || upd.Goal != "Ship the board" || upd.StartsOn == nil || upd.EndsOn == nil {
		t.Fatalf("updated sprint = %+v", upd)
	}
	maint.must(400, "PATCH", sprintURL, map[string]any{"ends_on": inDays(-3)}) // before its start
	cleared := parse[domain.Sprint](t, maint.must(200, "PATCH", sprintURL, map[string]any{"ends_on": nil}))
	if cleared.EndsOn != nil {
		t.Fatalf("ends_on not cleared: %+v", cleared)
	}
	maint.must(200, "PATCH", sprintURL, map[string]any{"name": "Sprint One"}) // keeping its own name is fine
	other := maint.newSprint("SCR", "Other")
	maint.must(409, "PATCH", fmt.Sprintf("/api/v1/sprints/%d", other.ID), map[string]any{"name": "sprint one"}) // another sprint's name is not
}

func TestSprintListOrderAndDelete(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createScrumProject("SCR")
	s1 := c.newSprint("SCR", "S1")
	s2 := c.newSprint("SCR", "S2")
	s3 := c.newSprint("SCR", "S3")
	a := c.createTicket("SCR", map[string]any{"title": "A", "points": 3})
	b := c.createTicket("SCR", map[string]any{"title": "B", "points": 5})
	c.place(a.Key, map[string]any{"sprint_id": s2.ID})
	c.place(b.Key, map[string]any{"sprint_id": s2.ID})

	c.startSprint(s1.ID, inDays(7))
	list := func() string {
		var ns []string
		for _, sp := range parse[items[domain.Sprint]](t, c.must(200, "GET", "/api/v1/projects/SCR/sprints", nil)).Items {
			ns = append(ns, sp.Name+":"+sp.State)
		}
		return strings.Join(ns, ",")
	}
	if got := list(); got != "S1:active,S2:planned,S3:planned" {
		t.Fatalf("list = %s", got)
	}
	c.must(200, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", s1.ID), map[string]any{"destination": "backlog"})
	if got := list(); got != "S2:planned,S3:planned,S1:closed" {
		t.Fatalf("planned come before closed: %s", got)
	}

	// A planned sprint can be deleted; its tickets go back to the backlog with a history entry.
	full := c.sprint(s2.ID)
	if full.TicketCount != 2 || full.Points != 8 {
		t.Fatalf("S2 = %+v", full)
	}
	c.must(204, "DELETE", fmt.Sprintf("/api/v1/sprints/%d", s2.ID), nil)
	c.must(404, "GET", fmt.Sprintf("/api/v1/sprints/%d", s2.ID), nil)
	got := parse[domain.Ticket](t, c.must(200, "GET", "/api/v1/tickets/"+a.Key, nil))
	if got.Sprint != nil {
		t.Fatalf("ticket still in a deleted sprint: %+v", got.Sprint)
	}
	var moves []string
	for _, ev := range parse[items[domain.Event]](t, c.must(200, "GET", "/api/v1/tickets/"+a.Key+"/history", nil)).Items {
		if ev.Field == "sprint" {
			moves = append(moves, ev.Old+">"+ev.New)
		}
	}
	if strings.Join(moves, ",") != ">S2,S2>" {
		t.Fatalf("sprint history = %v", moves)
	}
	// Active and closed sprints cannot be deleted.
	c.startSprint(s3.ID, inDays(7))
	c.must(400, "DELETE", fmt.Sprintf("/api/v1/sprints/%d", s3.ID), nil)
	c.must(400, "DELETE", fmt.Sprintf("/api/v1/sprints/%d", s1.ID), nil)
	c.must(400, "PATCH", fmt.Sprintf("/api/v1/sprints/%d", s1.ID), map[string]any{"name": "History"})
}

func TestStartingASprint(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createScrumProject("SCR")
	s1 := c.newSprint("SCR", "S1")
	s2 := c.newSprint("SCR", "S2")
	for _, tk := range []struct {
		title  string
		points any
	}{{"A", 3}, {"B", 5}, {"C", nil}} {
		created := c.createTicket("SCR", map[string]any{"title": tk.title, "points": tk.points})
		c.place(created.Key, map[string]any{"sprint_id": s1.ID})
	}
	startURL := fmt.Sprintf("/api/v1/sprints/%d/start", s1.ID)

	// An end date is required, and dates must make sense.
	c.must(400, "POST", startURL, nil)
	c.must(400, "POST", startURL, map[string]any{"starts_on": inDays(5), "ends_on": inDays(1)})
	c.must(400, "POST", startURL, map[string]any{"ends_on": "someday"})
	c.must(400, "POST", fmt.Sprintf("/api/v1/sprints/%d/start", s2.ID), nil)
	c.must(400, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", s1.ID), map[string]any{"destination": "backlog"}) // not active yet

	started := c.startSprint(s1.ID, inDays(10))
	if started.State != domain.SprintActive || started.StartedAt == nil || started.StartsOn == nil || *started.StartsOn != inDays(0) || started.EndsOn == nil {
		t.Fatalf("started = %+v", started)
	}
	if started.CommittedCount == nil || *started.CommittedCount != 3 || started.CommittedPoints == nil || *started.CommittedPoints != 8 {
		t.Fatalf("commitment = %v tickets, %v points; want 3 and 8 (an unestimated ticket counts as 0)", started.CommittedCount, started.CommittedPoints)
	}
	if started.ScopeChanged || started.Scope.Any() {
		t.Fatalf("a fresh sprint has scope changes: %+v", started.Scope)
	}
	// The dates can be given when starting, and a start date earlier than today is kept.
	c.must(400, "POST", startURL, map[string]any{"ends_on": inDays(10)}) // already active

	// One active sprint at a time.
	resp, body := c.do("POST", fmt.Sprintf("/api/v1/sprints/%d/start", s2.ID), map[string]any{"ends_on": inDays(7)})
	if resp.StatusCode != 400 || !strings.Contains(string(body), "S1") {
		t.Fatalf("starting a second sprint = %d %s, want 400 naming the active one", resp.StatusCode, body)
	}
	// Tickets rank within an active sprint just as in the backlog.
	list := parse[domain.PlanningView](t, c.must(200, "GET", fmt.Sprintf("/api/v1/boards/%d/planning", scrumBoard(t, c, "SCR").ID), nil))
	if len(list.Sprints) != 2 || list.Sprints[0].Sprint.State != domain.SprintActive || list.Sprints[1].Sprint.State != domain.SprintPlanned {
		t.Fatalf("planning sprints = %+v", list.Sprints)
	}
}

func TestMidSprintScopeChangesAreFlagged(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	owner := c
	owner.createScrumProject("SCR")
	owner.setRole("SCR", contrib.User.ID, domain.ProjectContributor)
	s := c.newSprint("SCR", "S1")
	planned := c.newSprint("SCR", "Next")
	mk := func(title string, pts int) domain.Ticket {
		return c.createTicket("SCR", map[string]any{"title": title, "points": pts})
	}
	a, b, d := mk("A", 3), mk("B", 5), mk("D", 8)
	cc := mk("C", 2)
	for _, tk := range []domain.Ticket{a, b, cc} {
		c.place(tk.Key, map[string]any{"sprint_id": s.ID})
	}
	started := c.startSprint(s.ID, inDays(10))
	if *started.CommittedPoints != 10 {
		t.Fatalf("committed = %d", *started.CommittedPoints)
	}
	scopeEvents := func(key string) []string {
		var out []string
		for _, ev := range parse[items[domain.Event]](t, c.must(200, "GET", "/api/v1/tickets/"+key+"/history", nil)).Items {
			if ev.Type == domain.EventScopeChanged {
				if ev.Sprint == nil || *ev.Sprint != s.ID {
					t.Errorf("scope event not tied to the sprint: %+v", ev)
				}
				out = append(out, ev.Field+":"+ev.Old+">"+ev.New)
			}
		}
		return out
	}

	// Contributors may add to an active sprint: it is flagged, not blocked.
	added := contrib.place(d.Key, map[string]any{"sprint_id": s.ID})
	if added.ScopeChange == nil || added.ScopeChange.Kind != "added" || added.Sprint == nil || added.Sprint.ID != s.ID {
		t.Fatalf("added ticket = %+v / %+v", added.ScopeChange, added.Sprint)
	}
	sp := c.sprint(s.ID)
	if sp.Scope.AddedCount != 1 || sp.Scope.AddedPoints != 8 || !sp.ScopeChanged || sp.TicketCount != 4 || sp.Points != 18 {
		t.Fatalf("after adding D: %+v scope %+v", sp, sp.Scope)
	}
	if *sp.CommittedPoints != 10 || *sp.CommittedCount != 3 {
		t.Fatalf("the commitment must not change: %v / %v", *sp.CommittedCount, *sp.CommittedPoints)
	}
	if got := strings.Join(scopeEvents(d.Key), ","); got != "added:>8" {
		t.Fatalf("D scope events = %s", got)
	}
	// Untouched committed tickets carry no flag.
	if got := parse[domain.Ticket](t, c.must(200, "GET", "/api/v1/tickets/"+a.Key, nil)); got.ScopeChange != nil {
		t.Fatalf("an unchanged ticket is flagged: %+v", got.ScopeChange)
	}

	// Re-estimating a committed ticket flags it and records the change.
	rep := parse[domain.Ticket](t, c.must(200, "PATCH", "/api/v1/tickets/"+a.Key, map[string]any{"points": 5}))
	if rep.ScopeChange == nil || rep.ScopeChange.Kind != "repointed" || rep.ScopeChange.From == nil || *rep.ScopeChange.From != 3 {
		t.Fatalf("re-estimated ticket = %+v", rep.ScopeChange)
	}
	sp = c.sprint(s.ID)
	if sp.Scope.ChangedCount != 1 || sp.Scope.ChangedDelta != 2 {
		t.Fatalf("after re-estimating A: %+v", sp.Scope)
	}
	if got := strings.Join(scopeEvents(a.Key), ","); got != "points:3>5" {
		t.Fatalf("A scope events = %s", got)
	}
	// Setting it back removes the flag: scope is compared with the commitment.
	c.must(200, "PATCH", "/api/v1/tickets/"+a.Key, map[string]any{"points": 3})
	if got := parse[domain.Ticket](t, c.must(200, "GET", "/api/v1/tickets/"+a.Key, nil)); got.ScopeChange != nil {
		t.Fatalf("flag remains after restoring the estimate: %+v", got.ScopeChange)
	}
	if sp = c.sprint(s.ID); sp.Scope.ChangedCount != 0 {
		t.Fatalf("scope still shows a change: %+v", sp.Scope)
	}
	// Re-estimating an added ticket is part of its addition, not a second change.
	c.must(200, "PATCH", "/api/v1/tickets/"+d.Key, map[string]any{"points": 13})
	if sp = c.sprint(s.ID); sp.Scope.AddedPoints != 13 || sp.Scope.ChangedCount != 0 {
		t.Fatalf("after re-estimating the added ticket: %+v", sp.Scope)
	}

	// Removing a committed ticket is recorded and counted at its committed value.
	gone := c.place(b.Key, map[string]any{"sprint_id": nil})
	if gone.Sprint != nil || gone.ScopeChange != nil {
		t.Fatalf("removed ticket = %+v / %+v", gone.Sprint, gone.ScopeChange)
	}
	sp = c.sprint(s.ID)
	if sp.Scope.RemovedCount != 1 || sp.Scope.RemovedPoints != 5 || sp.TicketCount != 3 {
		t.Fatalf("after removing B: %+v (tickets %d)", sp.Scope, sp.TicketCount)
	}
	if got := strings.Join(scopeEvents(b.Key), ","); got != "removed:5>" {
		t.Fatalf("B scope events = %s", got)
	}
	// Putting it back undoes the removal.
	c.place(b.Key, map[string]any{"sprint_id": s.ID})
	if sp = c.sprint(s.ID); sp.Scope.RemovedCount != 0 || sp.TicketCount != 4 {
		t.Fatalf("after re-adding B: %+v", sp.Scope)
	}
	if got := parse[domain.Ticket](t, c.must(200, "GET", "/api/v1/tickets/"+b.Key, nil)); got.ScopeChange != nil {
		t.Fatalf("a re-added committed ticket is flagged as added: %+v", got.ScopeChange)
	}

	// Outside an active sprint nothing is flagged: backlog and planned sprints are free to change.
	free := mk("Free", 1)
	c.must(200, "PATCH", "/api/v1/tickets/"+free.Key, map[string]any{"points": 2})
	c.place(free.Key, map[string]any{"sprint_id": planned.ID})
	c.must(200, "PATCH", "/api/v1/tickets/"+free.Key, map[string]any{"points": 3})
	c.place(free.Key, map[string]any{"sprint_id": nil})
	for _, ev := range parse[items[domain.Event]](t, c.must(200, "GET", "/api/v1/tickets/"+free.Key+"/history", nil)).Items {
		if ev.Type == domain.EventScopeChanged {
			t.Fatalf("scope event for work outside an active sprint: %+v", ev)
		}
	}
	if sp = c.sprint(planned.ID); sp.ScopeChanged {
		t.Fatalf("a planned sprint reports scope changes: %+v", sp)
	}
}

func TestCompletingASprint(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	maint := e.login("maint@example.com", domain.RoleMember)
	owner.createScrumProject("SCR")
	owner.setRole("SCR", contrib.User.ID, domain.ProjectContributor)
	owner.setRole("SCR", maint.User.ID, domain.ProjectMaintainer)
	st := owner.statuses("SCR")

	setup := func(name string) (sprint domain.Sprint, done, doing, todo domain.Ticket) {
		sprint = owner.newSprint("SCR", name)
		mk := func(title string, pts int, status string) domain.Ticket {
			tk := owner.createTicket("SCR", map[string]any{"title": title, "points": pts, "status_id": st[status]})
			return owner.place(tk.Key, map[string]any{"sprint_id": sprint.ID})
		}
		done, doing, todo = mk(name+" done", 5, "Done"), mk(name+" doing", 3, "In Progress"), mk(name+" todo", 2, "To Do")
		owner.startSprint(sprint.ID, inDays(7))
		return
	}
	complete := func(c *client, id int64, body map[string]any) (int, []byte) {
		resp, out := c.do("POST", fmt.Sprintf("/api/v1/sprints/%d/complete", id), body)
		return resp.StatusCode, out
	}

	// ---- to the backlog
	s1, done, doing, todo := setup("S1")
	if code, _ := complete(contrib, s1.ID, map[string]any{"destination": "backlog"}); code != 403 {
		t.Fatalf("contributor completing = %d, want 403", code)
	}
	for name, body := range map[string]map[string]any{
		"no destination":             {},
		"unknown destination":        {"destination": "elsewhere"},
		"sprint without id":          {"destination": "sprint"},
		"new sprint without details": {"destination": "new_sprint"},
		"unknown sprint":             {"destination": "sprint", "sprint_id": 999999},
		"new sprint no name":         {"destination": "new_sprint", "new_sprint": map[string]any{"name": " "}},
	} {
		if code, out := complete(maint, s1.ID, body); code != 400 {
			t.Errorf("%s: %d %s", name, code, out)
		}
	}
	// Nothing changed after the failed attempts.
	if got := owner.sprint(s1.ID); got.State != domain.SprintActive || got.TicketCount != 3 {
		t.Fatalf("a refused completion changed the sprint: %+v", got)
	}
	code, out := complete(maint, s1.ID, map[string]any{"destination": "backlog"})
	if code != 200 {
		t.Fatalf("complete = %d %s", code, out)
	}
	res := parse[struct {
		Sprint       domain.Sprint  `json:"sprint"`
		Destination  *domain.Sprint `json:"destination"`
		CarriedCount int            `json:"carried_count"`
	}](t, out)
	sp := res.Sprint
	if sp.State != domain.SprintClosed || sp.CompletedAt == nil || res.CarriedCount != 2 || res.Destination != nil {
		t.Fatalf("result = %+v", res)
	}
	if *sp.CommittedCount != 3 || *sp.CommittedPoints != 10 || *sp.CompletedCount != 1 || *sp.CompletedPoints != 5 {
		t.Fatalf("frozen numbers: committed %d/%d, completed %d/%d; want 3/10 and 1/5",
			*sp.CommittedCount, *sp.CommittedPoints, *sp.CompletedCount, *sp.CompletedPoints)
	}
	get := func(key string) domain.Ticket {
		return parse[domain.Ticket](t, owner.must(200, "GET", "/api/v1/tickets/"+key, nil))
	}
	if g := get(done.Key); g.Sprint == nil || g.Sprint.ID != s1.ID || g.Sprint.State != domain.SprintClosed {
		t.Fatalf("a finished ticket should stay with its closed sprint: %+v", g.Sprint)
	}
	for _, tk := range []domain.Ticket{doing, todo} {
		if g := get(tk.Key); g.Sprint != nil || g.ScopeChange != nil {
			t.Fatalf("%s should be back in the backlog: %+v", tk.Key, g.Sprint)
		}
	}
	bl := owner.planning(scrumBoard(t, owner, "SCR").ID, "").Backlog
	if !strings.Contains(keysOf(bl.Tickets), doing.Key) || strings.Contains(keysOf(bl.Tickets), done.Key) {
		t.Fatalf("backlog after completing = %s", keysOf(bl.Tickets))
	}
	// A completed sprint is history.
	owner.must(400, "POST", "/api/v1/tickets/"+done.Key+"/rank", map[string]any{"sprint_id": nil})
	extra := owner.createTicket("SCR", map[string]any{"title": "Late"})
	owner.must(400, "POST", "/api/v1/tickets/"+extra.Key+"/rank", map[string]any{"sprint_id": s1.ID})
	if code, _ := complete(maint, s1.ID, map[string]any{"destination": "backlog"}); code != 400 {
		t.Fatalf("completing twice = %d", code)
	}
	// The frozen numbers survive later edits.
	owner.must(200, "PATCH", "/api/v1/tickets/"+done.Key, map[string]any{"points": 40})
	if got := owner.sprint(s1.ID); *got.CompletedPoints != 5 || got.Scope.ChangedCount != 0 {
		t.Fatalf("editing a finished ticket rewrote history: completed %d, scope %+v", *got.CompletedPoints, got.Scope)
	}
	var hist []string
	for _, ev := range parse[items[domain.Event]](t, owner.must(200, "GET", "/api/v1/tickets/"+doing.Key+"/history", nil)).Items {
		if ev.Field == "sprint" {
			hist = append(hist, ev.Old+">"+ev.New)
		}
	}
	if strings.Join(hist, ",") != ">S1,S1>" {
		t.Fatalf("carry-over history = %v", hist)
	}

	// ---- to an existing planned sprint
	s2, _, doing2, todo2 := setup("S2")
	next := owner.newSprint("SCR", "Next")
	owner.must(400, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", s2.ID), map[string]any{"destination": "sprint", "sprint_id": s2.ID}) // itself: active
	if code, out := complete(maint, s2.ID, map[string]any{"destination": "sprint", "sprint_id": next.ID}); code != 200 {
		t.Fatalf("complete to a sprint = %d %s", code, out)
	}
	for _, tk := range []domain.Ticket{doing2, todo2} {
		if g := get(tk.Key); g.Sprint == nil || g.Sprint.ID != next.ID {
			t.Fatalf("%s should be in %q: %+v", tk.Key, next.Name, g.Sprint)
		}
	}
	if got := owner.sprint(next.ID); got.TicketCount != 2 || got.State != domain.SprintPlanned || got.ScopeChanged {
		t.Fatalf("receiving sprint = %+v", got)
	}

	// ---- to a new sprint
	owner.startSprint(next.ID, inDays(7))
	if code, out := complete(maint, next.ID, map[string]any{"destination": "new_sprint", "new_sprint": map[string]any{"name": "S1"}}); code != 400 {
		t.Fatalf("a new sprint may not reuse a name: %d %s", code, out)
	}
	code, out = complete(maint, next.ID, map[string]any{"destination": "new_sprint", "new_sprint": map[string]any{"name": "Fresh", "goal": "Finish up", "ends_on": inDays(14)}})
	if code != 200 {
		t.Fatalf("complete to a new sprint = %d %s", code, out)
	}
	res = parse[struct {
		Sprint       domain.Sprint  `json:"sprint"`
		Destination  *domain.Sprint `json:"destination"`
		CarriedCount int            `json:"carried_count"`
	}](t, out)
	if res.Destination == nil || res.Destination.Name != "Fresh" || res.Destination.Goal != "Finish up" || res.Destination.State != domain.SprintPlanned || res.Destination.TicketCount != 2 || res.CarriedCount != 2 {
		t.Fatalf("new sprint result = %+v", res)
	}
}

func TestSubtasksMustBeFinishedBeforeCompleting(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createScrumProject("SCR")
	st := c.statuses("SCR")
	s := c.newSprint("SCR", "S1")
	story := c.createTicket("SCR", map[string]any{"title": "Story", "type": "story", "status_id": st["Done"]})
	sub := c.createTicket("SCR", map[string]any{"title": "Sub", "type": "sub-task", "parent_key": story.Key, "status_id": st["In Progress"]})
	c.place(story.Key, map[string]any{"sprint_id": s.ID})
	c.startSprint(s.ID, inDays(7))
	url := fmt.Sprintf("/api/v1/sprints/%d/complete", s.ID)

	resp, body := c.do("POST", url, map[string]any{"destination": "backlog"})
	if resp.StatusCode != 400 || !strings.Contains(string(body), story.Key) || !strings.Contains(string(body), "sub-task") {
		t.Fatalf("completing with a finished parent and an open sub-task = %d %s", resp.StatusCode, body)
	}
	if got := c.sprint(s.ID); got.State != domain.SprintActive {
		t.Fatalf("refused completion closed the sprint: %+v", got)
	}
	// An unfinished parent with open sub-tasks is simply carried over; only a finished parent blocks.
	c.move(story.Key, st["In Progress"])
	c.move(story.Key, st["Done"])
	c.move(sub.Key, st["Done"])
	c.must(200, "POST", url, map[string]any{"destination": "backlog"})
}

func TestScrumBoardShowsTheActiveSprint(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	c.createScrumProject("SCR")
	c.createProject("KAN")
	board := scrumBoard(t, c, "SCR")
	st := c.statuses("SCR")

	// With no sprint running the board is empty and says so.
	for i := 0; i < 3; i++ {
		c.createTicket("SCR", map[string]any{"title": fmt.Sprintf("Backlog %d", i), "status_id": st["To Do"]})
	}
	v := viewer.view(board.ID, "")
	if v.Sprint != nil || v.BacklogCount != 3 {
		t.Fatalf("idle board: sprint %+v, backlog %d", v.Sprint, v.BacklogCount)
	}
	for _, col := range v.Columns {
		if len(col.Tickets) != 0 || col.WIPCount != 0 {
			t.Fatalf("an idle scrum board shows tickets: %+v", col)
		}
	}

	// Start a sprint with two of the tickets: only those appear.
	s := c.newSprint("SCR", "S1")
	c.place("SCR-1", map[string]any{"sprint_id": s.ID})
	c.place("SCR-2", map[string]any{"sprint_id": s.ID})
	c.startSprint(s.ID, inDays(7))
	v = viewer.view(board.ID, "")
	if v.Sprint == nil || v.Sprint.Name != "S1" || v.Sprint.State != domain.SprintActive || v.BacklogCount != 1 {
		t.Fatalf("running board: sprint %+v, backlog %d", v.Sprint, v.BacklogCount)
	}
	todo := columnNamed(v, "To Do")
	if len(todo.Tickets) != 2 || todo.WIPCount != 2 {
		t.Fatalf("To Do shows %d tickets, WIP %d; want the sprint's 2", len(todo.Tickets), todo.WIPCount)
	}
	// Drag and drop is the same transition as on a kanban board.
	c.move("SCR-1", st["In Progress"])
	v = c.view(board.ID, "")
	if len(columnNamed(v, "In Progress").Tickets) != 1 || len(columnNamed(v, "To Do").Tickets) != 1 {
		t.Fatalf("after a move: %+v", v.Columns)
	}
	// Tickets finished long ago still show, since this is the sprint's own board (no 14-day window).
	done := c.createTicket("SCR", map[string]any{"title": "Old win", "status_id": st["Done"]})
	c.place(done.Key, map[string]any{"sprint_id": s.ID})
	p := parse[domain.Project](t, c.must(200, "GET", "/api/v1/projects/SCR", nil))
	if err := e.st.ShiftTicketHistory(context.Background(), p.ID, done.Number, 30*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if got := columnNamed(c.view(board.ID, ""), "Done"); len(got.Tickets) != 1 {
		t.Fatalf("Done column on a sprint board = %d tickets, want the old one too", len(got.Tickets))
	}
	// Filters still narrow the cards.
	if got := columnNamed(c.view(board.ID, "?q=Old"), "Done"); len(got.Tickets) != 1 || len(columnNamed(c.view(board.ID, "?q=Old"), "To Do").Tickets) != 0 {
		t.Fatalf("filtered sprint board wrong")
	}
	// The scope summary rides along on the board.
	c.place("SCR-3", map[string]any{"sprint_id": s.ID})
	if v = c.view(board.ID, ""); v.Sprint == nil || !v.Sprint.ScopeChanged || v.Sprint.Scope.AddedCount < 1 {
		t.Fatalf("board sprint scope = %+v", v.Sprint)
	}
	if card := columnNamed(v, "To Do"); card.Tickets == nil {
		t.Fatal("no cards")
	} else {
		var flagged int
		for _, tk := range card.Tickets {
			if tk.ScopeChange != nil && tk.ScopeChange.Kind == "added" {
				flagged++
			}
		}
		if flagged != 1 {
			t.Fatalf("cards flagged as added mid-sprint = %d, want 1", flagged)
		}
	}

	// After completion the board is idle again; a kanban board never has a sprint.
	c.must(200, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", s.ID), map[string]any{"destination": "backlog"})
	if v = c.view(board.ID, ""); v.Sprint != nil {
		t.Fatalf("board after completion: %+v", v.Sprint)
	}
	kv := c.view(c.boards("KAN")[0].ID, "")
	if kv.Sprint != nil {
		t.Fatalf("a kanban board reports a sprint: %+v", kv.Sprint)
	}
}

func TestPlanningView(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	c.createScrumProject("SCR")
	board := scrumBoard(t, c, "SCR")
	st := c.statuses("SCR")
	later := c.newSprint("SCR", "Later")
	now := c.newSprint("SCR", "Now")

	mk := func(title string, extra map[string]any) domain.Ticket {
		body := map[string]any{"title": title}
		for k, v := range extra {
			body[k] = v
		}
		return c.createTicket("SCR", body)
	}
	a := mk("Alpha", map[string]any{"points": 3, "type": "bug"})
	b := mk("Beta", map[string]any{"points": 5})
	cc := mk("Gamma", map[string]any{"points": 2, "type": "bug"})
	d := mk("Delta", map[string]any{"status_id": st["Done"], "points": 8}) // resolved: not in the backlog
	e2 := mk("Echo", nil)
	epic := mk("Big epic", map[string]any{"type": "epic", "points": 40}) // epics live in the epic panel, not the backlog
	c.place(a.Key, map[string]any{"sprint_id": now.ID})
	c.place(cc.Key, map[string]any{"sprint_id": later.ID})
	c.startSprint(now.ID, inDays(7))
	_, _ = d, epic

	pv := viewer.planning(board.ID, "") // anyone may read
	if len(pv.Sprints) != 2 || pv.Sprints[0].Sprint.Name != "Now" || pv.Sprints[1].Sprint.Name != "Later" {
		t.Fatalf("sprints = %+v", pv.Sprints)
	}
	if keysOf(pv.Sprints[0].Tickets) != a.Key || keysOf(pv.Sprints[1].Tickets) != cc.Key {
		t.Fatalf("sprint tickets: %s | %s", keysOf(pv.Sprints[0].Tickets), keysOf(pv.Sprints[1].Tickets))
	}
	if keysOf(pv.Backlog.Tickets) != b.Key+","+e2.Key || pv.Backlog.Total != 2 || pv.Backlog.Points != 5 {
		t.Fatalf("backlog = %s (total %d, points %d); resolved tickets, sprint tickets, and epics must be excluded", keysOf(pv.Backlog.Tickets), pv.Backlog.Total, pv.Backlog.Points)
	}

	// Filters narrow the tickets, never the sprints.
	f := c.planning(board.ID, "?type=bug")
	if len(f.Sprints) != 2 || keysOf(f.Sprints[0].Tickets) != a.Key || keysOf(f.Sprints[1].Tickets) != cc.Key || f.Backlog.Total != 0 {
		t.Fatalf("type=bug: sprints %d, backlog total %d", len(f.Sprints), f.Backlog.Total)
	}
	if got := c.planning(board.ID, "?q=echo").Backlog; keysOf(got.Tickets) != e2.Key {
		t.Fatalf("q=echo backlog = %s", keysOf(got.Tickets))
	}
	c.must(400, "GET", fmt.Sprintf("/api/v1/boards/%d/planning?type=saga", board.ID), nil)
	c.must(400, "GET", fmt.Sprintf("/api/v1/boards/%d/planning?after_rank=abc", board.ID), nil)

	// The backlog pages by rank.
	for i := 0; i < 5; i++ {
		mk(fmt.Sprintf("Filler %d", i), nil)
	}
	page1 := c.planning(board.ID, "?limit=3").Backlog
	if len(page1.Tickets) != 3 || page1.NextCursor == nil || page1.Total != 7 {
		t.Fatalf("page 1: %d tickets, cursor %v, total %d", len(page1.Tickets), page1.NextCursor, page1.Total)
	}
	var seen []string
	seen = append(seen, strings.Split(keysOf(page1.Tickets), ",")...)
	cursor := page1.NextCursor
	for pages := 0; cursor != nil && pages < 10; pages++ {
		pg := c.planning(board.ID, fmt.Sprintf("?limit=3&after_rank=%d", *cursor)).Backlog
		seen = append(seen, strings.Split(keysOf(pg.Tickets), ",")...)
		cursor = pg.NextCursor
	}
	if len(seen) != 7 {
		t.Fatalf("paging saw %d tickets: %v", len(seen), seen)
	}
	uniq := map[string]bool{}
	for _, k := range seen {
		uniq[k] = true
	}
	if len(uniq) != 7 {
		t.Fatalf("paging repeated tickets: %v", seen)
	}
}

func TestEpicProgress(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	c.createScrumProject("SCR")
	st := c.statuses("SCR")

	epic := c.createTicket("SCR", map[string]any{"title": "Epic one", "type": "epic"})
	empty := c.createTicket("SCR", map[string]any{"title": "Epic two", "type": "epic"})
	s1 := c.createTicket("SCR", map[string]any{"title": "Done story", "type": "story", "parent_key": epic.Key, "points": 5, "status_id": st["Done"]})
	c.createTicket("SCR", map[string]any{"title": "Open story", "type": "story", "parent_key": epic.Key, "points": 8})
	c.createTicket("SCR", map[string]any{"title": "Unestimated", "type": "story", "parent_key": epic.Key})
	c.createTicket("SCR", map[string]any{"title": "Sub of done", "type": "sub-task", "parent_key": s1.Key, "points": 2, "status_id": st["Done"]})
	c.createTicket("SCR", map[string]any{"title": "Sub open", "type": "sub-task", "parent_key": s1.Key, "points": 1})
	c.createTicket("SCR", map[string]any{"title": "Not in any epic", "points": 99})

	got := parse[items[domain.EpicProgress]](t, viewer.must(200, "GET", "/api/v1/projects/SCR/epics", nil)).Items
	if len(got) != 2 || got[0].Key != epic.Key || got[1].Key != empty.Key {
		t.Fatalf("epics = %+v", got)
	}
	ep := got[0]
	// 3 stories + 2 sub-tasks; done: the done story and its done sub-task.
	if ep.TotalCount != 5 || ep.DoneCount != 2 || ep.TotalPoints != 16 || ep.DonePoints != 7 || ep.RemainingPoints != 9 || ep.UnestimatedCount != 1 {
		t.Fatalf("epic progress = %+v", ep)
	}
	if z := got[1]; z.TotalCount != 0 || z.DoneCount != 0 || z.TotalPoints != 0 || z.UnestimatedCount != 0 {
		t.Fatalf("an empty epic = %+v", z)
	}
	c.must(404, "GET", "/api/v1/projects/NOPE/epics", nil)
}

func TestSprintFilterOnTheTicketList(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createScrumProject("SCR")
	s := c.newSprint("SCR", "S1")
	a := c.createTicket("SCR", map[string]any{"title": "In"})
	c.createTicket("SCR", map[string]any{"title": "Out"})
	c.place(a.Key, map[string]any{"sprint_id": s.ID})
	r := parse[items[domain.Ticket]](t, c.must(200, "GET", fmt.Sprintf("/api/v1/projects/SCR/tickets?sprint_id=%d", s.ID), nil))
	if keysOf(r.Items) != a.Key {
		t.Fatalf("sprint filter = %s", keysOf(r.Items))
	}
	c.must(400, "GET", "/api/v1/projects/SCR/tickets?sprint_id=abc", nil)
}
