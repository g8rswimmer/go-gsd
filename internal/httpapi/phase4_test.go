package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/metrics"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// base is midnight UTC twenty days ago: the fixtures hang their timelines off
// it so the numbers are the same whenever the tests run.
var base = metrics.Day(time.Now().UTC()).AddDate(0, 0, -20)

// at is day d of the fixtures, at the given hour.
func at(d, hour int) time.Time { return base.Add(time.Duration(d*24+hour) * time.Hour) }

func dayStr(d int) string { return base.AddDate(0, 0, d).Format(metrics.DateLayout) }

// step is a ticket entering a status.
type step struct {
	status string
	at     time.Time
}

// timeline creates a ticket, walks it through the steps with real transitions,
// then stamps the history with the given times, so the reports see exactly
// this timeline. The first step is the status it is created in.
func (c *client) timeline(e *env, project string, extra map[string]any, created time.Time, steps ...step) domain.Ticket {
	c.t.Helper()
	sts := c.statuses(project)
	body := map[string]any{"status_id": sts[steps[0].status]}
	for k, v := range extra {
		body[k] = v
	}
	tk := c.createTicket(project, body)
	for _, s := range steps[1:] {
		c.must(http.StatusOK, "POST", "/api/v1/tickets/"+tk.Key+"/transition", map[string]any{"status_id": sts[s.status]})
	}
	times := make([]time.Time, len(steps))
	for i, s := range steps {
		times[i] = s.at
	}
	p, err := e.st.ProjectByKey(context.Background(), e.orgID, project)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := e.st.StampTicket(context.Background(), p.ID, tk.Number, created, times); err != nil {
		c.t.Fatal(err)
	}
	return tk
}

func (c *client) report(path string, query ...string) []byte {
	c.t.Helper()
	q := url.Values{}
	for i := 0; i+1 < len(query); i += 2 {
		q.Add(query[i], query[i+1])
	}
	p := "/api/v1/" + path
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	return c.must(http.StatusOK, "GET", p, nil)
}

func fl(t *testing.T, name string, got, want float64) {
	t.Helper()
	if d := got - want; d > 0.0051 || d < -0.0051 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

// flowProject builds the project the flow tests share. Hand-computed:
//
//	A story  created d1 09:00 To Do, In Progress d2 09:00, Code Review d4 09:00, Done d5 09:00  lead 4d, cycle 3d
//	B bug    created d1 12:00 To Do, In Progress d3 12:00, Done d6 12:00                         lead 5d, cycle 3d
//	C story  created d2 00:00 To Do, Code Review d9 00:00 (still there)
//	D task   created d3 00:00 To Do (still there)
func flowProject(t *testing.T) (*env, *client) {
	e := newEnv(t)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("FLO")
	c.timeline(e, "FLO", map[string]any{"title": "A", "type": "story", "points": 3}, at(1, 9),
		step{"To Do", at(1, 9)}, step{"In Progress", at(2, 9)}, step{"Code Review", at(4, 9)}, step{"Done", at(5, 9)})
	c.timeline(e, "FLO", map[string]any{"title": "B", "type": "bug", "points": 5}, at(1, 12),
		step{"To Do", at(1, 12)}, step{"In Progress", at(3, 12)}, step{"Done", at(6, 12)})
	c.timeline(e, "FLO", map[string]any{"title": "C", "type": "story"}, at(2, 0),
		step{"To Do", at(2, 0)}, step{"Code Review", at(9, 0)})
	c.timeline(e, "FLO", map[string]any{"title": "D", "type": "task"}, at(3, 0),
		step{"To Do", at(3, 0)})
	return e, c
}

func TestFlowReportsFromRealHistory(t *testing.T) {
	_, c := flowProject(t)
	rng := []string{"project", "FLO", "from", dayStr(0), "to", dayStr(20)}

	// Cycle time: A 3d and B 3d (In Progress to Done); C and D are not resolved.
	cyc := parse[metrics.Distribution](t, c.report("metrics/cycle-time", rng...))
	if len(cyc.Samples) != 2 || cyc.Summary.Count != 2 {
		t.Fatalf("cycle samples = %+v", cyc.Samples)
	}
	fl(t, "cycle mean", cyc.Summary.Mean, 3)
	fl(t, "cycle sample", cyc.Samples[0].Days, 3)
	if cyc.Samples[0].Key != "FLO-1" || cyc.Samples[1].Key != "FLO-2" {
		t.Errorf("order = %s, %s (A resolved d5, B d6)", cyc.Samples[0].Key, cyc.Samples[1].Key)
	}

	// Lead time: A 4d, B 5d.
	lead := parse[metrics.Distribution](t, c.report("metrics/lead-time", rng...))
	fl(t, "lead mean", lead.Summary.Mean, 4.5)
	fl(t, "lead median", lead.Summary.Median, 4.5)

	// Throughput over 21 days: three buckets d0-6, d7-13, d14-20. Both finished on d5 and d6.
	tp := parse[struct {
		Buckets []metrics.ThroughputBucket `json:"buckets"`
	}](t, c.report("metrics/throughput", rng...)).Buckets
	if len(tp) != 3 || tp[0].Count != 2 || tp[1].Count != 0 || tp[2].Count != 0 || tp[0].Start != dayStr(0) || tp[2].End != dayStr(20) {
		t.Errorf("throughput = %+v", tp)
	}
	if tp[0].Points != 8 {
		t.Errorf("points finished = %d, want 3+5", tp[0].Points)
	}

	// Created vs resolved: all four created in bucket one, two resolved there.
	cvr := parse[struct {
		Buckets []metrics.FlowBucket `json:"buckets"`
	}](t, c.report("metrics/created-vs-resolved", rng...)).Buckets
	if cvr[0].Created != 4 || cvr[0].Resolved != 2 || cvr[0].Cumulative != 2 {
		t.Errorf("created vs resolved = %+v", cvr)
	}

	// Time in status: In Progress A d2 09:00 to d4 09:00 = 2d, B d3 12:00 to d6 12:00 = 3d.
	tis := parse[struct {
		Statuses   []metrics.StatusTime `json:"statuses"`
		Bottleneck *string              `json:"bottleneck"`
	}](t, c.report("metrics/time-in-status", rng...))
	var prog *metrics.StatusTime
	for i, s := range tis.Statuses {
		if s.Status == "In Progress" {
			prog = &tis.Statuses[i]
		}
	}
	if prog == nil || prog.Visits != 2 {
		t.Fatalf("statuses = %+v", tis.Statuses)
	}
	fl(t, "in progress total", prog.TotalDays, 5)
	fl(t, "in progress avg", prog.AvgDays, 2.5)
	if tis.Bottleneck != nil {
		t.Errorf("bottleneck = %q, but nothing has three visits", *tis.Bottleneck)
	}

	// CFD: end of d1 holds A and B, both in To Do. End of d6: A and B Done, C and D in To Do.
	cfd := parse[metrics.CFD](t, c.report("metrics/cfd", rng...))
	count := func(status string, day int) int {
		for _, s := range cfd.Series {
			if s.Status == status {
				return s.Counts[day]
			}
		}
		t.Fatalf("no series %q", status)
		return 0
	}
	if count("To Do", 0) != 0 || count("To Do", 1) != 2 || count("Done", 6) != 2 || count("To Do", 6) != 2 || count("Code Review", 4) != 1 {
		t.Errorf("cfd = %+v", cfd.Series)
	}
	if len(cfd.Dates) != 21 {
		t.Errorf("%d dates, want 21", len(cfd.Dates))
	}

	// Age and workload are about now: C and D are open.
	age := parse[metrics.Age](t, c.report("metrics/age", "project", "FLO"))
	if age.Count != 2 || len(age.ByStatus) != 2 {
		t.Errorf("age = %+v", age)
	}
	if age.Oldest[0].Key != "FLO-3" {
		t.Errorf("oldest = %s, want FLO-3 (created d2, before D on d3)", age.Oldest[0].Key)
	}
	wl := parse[struct {
		Rows []metrics.WorkloadRow `json:"rows"`
	}](t, c.report("metrics/workload", "project", "FLO")).Rows
	if len(wl) != 1 || wl[0].Name != "Unassigned" || wl[0].Open != 2 || wl[0].Unestimated != 2 {
		t.Errorf("workload = %+v", wl)
	}
}

func TestReportFilters(t *testing.T) {
	e, c := flowProject(t)
	c.createProject("FLQ")
	c.timeline(e, "FLQ", map[string]any{"title": "Other", "type": "task"}, at(1, 0),
		step{"To Do", at(1, 0)}, step{"In Progress", at(2, 0)}, step{"Done", at(5, 0)})
	type tp struct {
		Buckets []metrics.ThroughputBucket `json:"buckets"`
	}
	first := func(q ...string) int {
		return parse[tp](t, c.report("metrics/throughput", append([]string{"from", dayStr(0), "to", dayStr(20)}, q...)...)).Buckets[0].Count
	}
	if first() != 3 {
		t.Errorf("across projects = %d, want A, B, Other", first())
	}
	if first("project", "FLO") != 2 || first("project", "FLQ") != 1 || first("project", "FLO", "project", "FLQ") != 3 {
		t.Errorf("by project = %d %d %d", first("project", "FLO"), first("project", "FLQ"), first("project", "FLO", "project", "FLQ"))
	}
	if first("type", "bug") != 1 || first("type", "bug", "type", "task") != 2 || first("type", "story") != 1 {
		t.Errorf("by type = %d %d %d", first("type", "bug"), first("type", "bug", "type", "task"), first("type", "story"))
	}
	// The range bounds what resolved in it: only d5 holds A and Other.
	if n := parse[tp](t, c.report("metrics/throughput", "from", dayStr(5), "to", dayStr(5))).Buckets; len(n) != 1 || n[0].Count != 2 {
		t.Errorf("single day d5 = %+v", n)
	}

	for _, bad := range [][]string{
		{"project", "NOPE"}, {"from", "yesterday"}, {"to", "2026-13-40"},
		{"from", dayStr(10), "to", dayStr(5)}, {"from", "2020-01-01", "to", "2026-01-01"},
		{"type", "epic"}, {"type", "bogus"}, {"team", "abc"}, {"board_id", "x"}, {"group_by", "colour"},
	} {
		path := "/api/v1/metrics/completion-rate?" + func() string {
			q := url.Values{}
			for i := 0; i+1 < len(bad); i += 2 {
				q.Add(bad[i], bad[i+1])
			}
			return q.Encode()
		}()
		c.must(http.StatusBadRequest, "GET", path, nil)
	}
	c.must(http.StatusBadRequest, "GET", "/api/v1/metrics/velocity", nil)
	c.must(http.StatusBadRequest, "GET", "/api/v1/metrics/velocity?project=FLO&project=FLQ", nil)
}

func TestReportsAreReadableByEveryone(t *testing.T) {
	e, c := flowProject(t)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	for _, p := range []string{
		"metrics/throughput", "metrics/cycle-time", "metrics/lead-time", "metrics/cfd", "metrics/time-in-status",
		"metrics/created-vs-resolved", "metrics/age", "metrics/workload", "metrics/completion-rate", "metrics/deferrals",
		"metrics/velocity?project=FLO",
	} {
		viewer.must(http.StatusOK, "GET", "/api/v1/"+p, nil)
		e.anon().must(http.StatusUnauthorized, "GET", "/api/v1/"+p, nil)
	}
	_ = c
}

func TestCycleTimeStatusesAreConfigurable(t *testing.T) {
	e, c := flowProject(t)
	rng := []string{"project", "FLO", "from", dayStr(0), "to", dayStr(20)}
	board := c.boards("FLO")[0]
	sts := c.statuses("FLO")

	type cyc struct {
		metrics.Distribution
		Statuses []string `json:"cycle_time_statuses"`
	}
	got := parse[cyc](t, c.report("metrics/cycle-time", rng...))
	if len(got.Statuses) != 3 || got.Statuses[0] != "In Progress" || got.Statuses[2] != "QA/Testing" {
		t.Errorf("default statuses = %v, want the in-progress category", got.Statuses)
	}
	if len(board.CycleStatusIDs) != 0 {
		t.Errorf("a new board has configured statuses: %v", board.CycleStatusIDs)
	}

	put := func(cl *client, want int, ids ...int64) []byte {
		return cl.must(want, "PUT", fmt.Sprintf("/api/v1/boards/%d/cycle-time-statuses", board.ID), map[string]any{"status_ids": ids})
	}
	// Only Code Review starts the clock: A runs d4 09:00 to d5 09:00 = 1d, and B,
	// which never reached review, is left out and counted.
	updated := parse[domain.Board](t, put(c, http.StatusOK, sts["Code Review"]))
	if len(updated.CycleStatusIDs) != 1 || updated.CycleStatusIDs[0] != sts["Code Review"] {
		t.Errorf("board = %+v", updated)
	}
	got = parse[cyc](t, c.report("metrics/cycle-time", rng...))
	if len(got.Samples) != 1 || got.Samples[0].Key != "FLO-1" || got.Samples[0].Days != 1 || got.Excluded != 1 {
		t.Errorf("review-only cycle time = %+v excluded %d", got.Samples, got.Excluded)
	}
	if len(got.Statuses) != 1 || got.Statuses[0] != "Code Review" {
		t.Errorf("reported statuses = %v", got.Statuses)
	}
	// The setting survives a reload, and an empty list restores the default.
	if b := c.boards("FLO")[0]; len(b.CycleStatusIDs) != 1 {
		t.Errorf("not persisted: %+v", b)
	}
	put(c, http.StatusOK)
	if got = parse[cyc](t, c.report("metrics/cycle-time", rng...)); len(got.Samples) != 2 {
		t.Errorf("default restored, samples = %d, want 2", len(got.Samples))
	}

	// board_id picks another board's configuration for a single project.
	second := parse[domain.Board](t, c.must(http.StatusCreated, "POST", "/api/v1/projects/FLO/boards", map[string]any{"name": "Review view", "type": "kanban"}))
	c.must(http.StatusOK, "PUT", fmt.Sprintf("/api/v1/boards/%d/cycle-time-statuses", second.ID), map[string]any{"status_ids": []int64{sts["Code Review"]}})
	got = parse[cyc](t, c.report("metrics/cycle-time", append(rng, "board_id", fmt.Sprint(second.ID))...))
	if len(got.Samples) != 1 {
		t.Errorf("with the second board, samples = %d, want 1", len(got.Samples))
	}
	if got = parse[cyc](t, c.report("metrics/cycle-time", rng...)); len(got.Samples) != 2 {
		t.Errorf("the oldest board still governs by default, samples = %d", len(got.Samples))
	}

	// Validation and permissions.
	put(c, http.StatusBadRequest, 999999)
	put(c, http.StatusBadRequest, sts["Code Review"], sts["Code Review"])
	c.createProject("OTH")
	put(c, http.StatusBadRequest, c.statuses("OTH")["Done"])
	viewer := e.login("viewer@example.com", domain.RoleMember)
	put(viewer, http.StatusForbidden, sts["Code Review"])
	contrib := e.login("contrib@example.com", domain.RoleMember)
	c.setRole("FLO", contrib.User.ID, domain.ProjectContributor)
	put(contrib, http.StatusForbidden, sts["Code Review"])
	maint := e.login("maint@example.com", domain.RoleMember)
	c.setRole("FLO", maint.User.ID, domain.ProjectMaintainer)
	put(maint, http.StatusOK, sts["Code Review"])
	c.must(http.StatusNotFound, "PUT", "/api/v1/boards/999999/cycle-time-statuses", map[string]any{"status_ids": []int64{}})
}

func TestDeferralsAreRecorded(t *testing.T) {
	e := newEnv(t)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("DEF")
	patch := func(key string, body map[string]any) {
		c.must(http.StatusOK, "PATCH", "/api/v1/tickets/"+key, body)
	}
	deferrals := func(project string) []metrics.Deferral {
		return parse[struct {
			Items []metrics.Deferral `json:"items"`
		}](t, c.report("metrics/deferrals", "project", project)).Items
	}

	x := c.createTicket("DEF", map[string]any{"title": "Slippery"})
	patch(x.Key, map[string]any{"due_date": dayStr(10)}) // a first due date is not a deferral
	patch(x.Key, map[string]any{"due_date": dayStr(8)})  // earlier is not
	patch(x.Key, map[string]any{"due_date": dayStr(12)}) // later is
	patch(x.Key, map[string]any{"due_date": dayStr(12)}) // unchanged is not
	patch(x.Key, map[string]any{"due_date": nil})        // clearing is not
	patch(x.Key, map[string]any{"due_date": dayStr(3)})  // set again: not
	patch(x.Key, map[string]any{"due_date": dayStr(4)})  // later again: yes
	got := deferrals("DEF")
	if len(got) != 2 {
		t.Fatalf("deferrals = %+v, want two", got)
	}
	if got[0].Field != "due_date" || got[0].From != dayStr(3) || got[0].To != dayStr(4) || got[0].Key != x.Key {
		t.Errorf("newest = %+v", got[0])
	}
	if got[1].From != dayStr(8) || got[1].To != dayStr(12) {
		t.Errorf("older = %+v", got[1])
	}
	// The ticket's history shows each due-date change once, as a field change: the
	// deferral is report data and is not repeated there.
	hist := parse[items[domain.Event]](t, c.must(http.StatusOK, "GET", "/api/v1/tickets/"+x.Key+"/history", nil)).Items
	changes, deferred := 0, 0
	for _, ev := range hist {
		switch {
		case ev.Type == domain.EventDeferred:
			deferred++
		case ev.Type == domain.EventFieldChanged && ev.Field == "due_date":
			changes++
		}
	}
	if deferred != 0 || changes != 6 {
		t.Errorf("history has %d due-date changes and %d deferred events, want 6 and 0", changes, deferred)
	}

	// Sprints: leaving a running sprint unfinished is a deferral; finishing is not.
	c.createScrumProject("SPR")
	sts := c.statuses("SPR")
	mk := func(title string) domain.Ticket {
		return c.createTicket("SPR", map[string]any{"title": title, "points": 2})
	}
	p, q, r, planned := mk("P"), mk("Q"), mk("R"), mk("Planned only")
	s1, s2 := c.newSprint("SPR", "One"), c.newSprint("SPR", "Two")
	for _, k := range []string{p.Key, q.Key, r.Key} {
		c.place(k, map[string]any{"sprint_id": s1.ID})
	}
	c.place(planned.Key, map[string]any{"sprint_id": s2.ID})
	c.place(planned.Key, map[string]any{"sprint_id": nil}) // between planned sprints and the backlog: no deferral
	if len(deferrals("SPR")) != 0 {
		t.Fatalf("planning is not deferring: %+v", deferrals("SPR"))
	}
	c.startSprint(s1.ID, inDays(7))
	c.must(http.StatusOK, "POST", "/api/v1/tickets/"+q.Key+"/transition", map[string]any{"status_id": sts["Done"]})
	c.place(p.Key, map[string]any{"sprint_id": nil}) // unfinished, out of a running sprint: deferral
	c.place(q.Key, map[string]any{"sprint_id": nil}) // finished: not
	c.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", s1.ID), map[string]any{"destination": "backlog"})
	// R was unfinished and carried to the backlog: a deferral. Q is done and stays out.
	got = deferrals("SPR")
	if len(got) != 2 || got[0].Key != r.Key || got[1].Key != p.Key || got[0].Field != "sprint" || got[0].From != "One" {
		t.Fatalf("sprint deferrals = %+v, want R then P", got)
	}
	if got[0].To != "" || got[0].Actor == "" {
		t.Errorf("carried to the backlog: %+v", got[0])
	}
}

func TestCompletionRateByTeamAndProject(t *testing.T) {
	e := newEnv(t)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("CMP")
	team := parse[domain.Team](t, c.must(http.StatusCreated, "POST", "/api/v1/teams", map[string]any{"name": "Alpha"}))
	comp := parse[domain.Component](t, c.must(http.StatusCreated, "POST", "/api/v1/projects/CMP/components", map[string]any{"name": "API", "owner_team_id": team.ID}))
	sts := c.statuses("CMP")
	done := func(key string) {
		c.must(http.StatusOK, "POST", "/api/v1/tickets/"+key+"/transition", map[string]any{"status_id": sts["Done"]})
	}
	today := time.Now().UTC()
	w := c.createTicket("CMP", map[string]any{"title": "on time", "component_id": comp.ID, "due_date": today.AddDate(0, 0, 5).Format(metrics.DateLayout)})
	v := c.createTicket("CMP", map[string]any{"title": "late", "component_id": comp.ID, "due_date": today.AddDate(0, 0, -2).Format(metrics.DateLayout)})
	c.createTicket("CMP", map[string]any{"title": "overdue", "due_date": today.AddDate(0, 0, -3).Format(metrics.DateLayout)})
	c.createTicket("CMP", map[string]any{"title": "no due date"})
	done(w.Key)
	done(v.Key)
	c.must(http.StatusOK, "PATCH", "/api/v1/tickets/"+w.Key, map[string]any{"due_date": today.AddDate(0, 0, 6).Format(metrics.DateLayout)}) // a deferral

	rng := []string{"from", today.AddDate(0, 0, -10).Format(metrics.DateLayout), "to", today.AddDate(0, 0, 10).Format(metrics.DateLayout), "project", "CMP"}
	type result struct {
		GroupBy string                  `json:"group_by"`
		Rows    []metrics.CompletionRow `json:"rows"`
	}
	by := func(g string) result {
		return parse[result](t, c.report("metrics/completion-rate", append(rng, "group_by", g)...))
	}

	// Alpha owns API: on time (w, resolved before its due date) and late (v). Rate 1/2.
	// No team: one overdue ticket, nothing finished: rate 0 of 1. One deferral, on w.
	team1 := by("team")
	if team1.GroupBy != "team" || len(team1.Rows) != 2 {
		t.Fatalf("by team = %+v", team1)
	}
	alpha, none := team1.Rows[0], team1.Rows[1]
	if alpha.Group != "Alpha" || alpha.Due != 2 || alpha.OnTime != 1 || alpha.Late != 1 || alpha.Overdue != 0 || alpha.Deferrals != 1 {
		t.Errorf("alpha = %+v", alpha)
	}
	fl(t, "alpha rate", *alpha.Rate, 0.5)
	if none.Group != "No team" || none.Due != 1 || none.Overdue != 1 || none.OnTime != 0 || none.Deferrals != 0 {
		t.Errorf("no team = %+v", none)
	}
	fl(t, "no-team rate", *none.Rate, 0)

	proj := by("project")
	if len(proj.Rows) != 1 || proj.Rows[0].Group != "CMP" || proj.Rows[0].Due != 3 || proj.Rows[0].OnTime != 1 {
		t.Errorf("by project = %+v", proj.Rows)
	}
	// The team filter narrows to tickets whose component the team owns.
	only := parse[result](t, c.report("metrics/completion-rate", append(rng, "team", fmt.Sprint(team.ID))...))
	if len(only.Rows) != 1 || only.Rows[0].Group != "Alpha" {
		t.Errorf("team filter = %+v", only.Rows)
	}
}

func TestVelocityAndSprintReport(t *testing.T) {
	e := newEnv(t)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createScrumProject("VEL")
	sts := c.statuses("VEL")
	mk := func(title string, pts int) domain.Ticket {
		return c.createTicket("VEL", map[string]any{"title": title, "points": pts})
	}
	done := func(key string) {
		c.must(http.StatusOK, "POST", "/api/v1/tickets/"+key+"/transition", map[string]any{"status_id": sts["Done"]})
	}
	a, b, cc := mk("a", 3), mk("b", 5), mk("c", 2)
	s1 := c.newSprint("VEL", "S1")
	for _, k := range []string{a.Key, b.Key, cc.Key} {
		c.place(k, map[string]any{"sprint_id": s1.ID})
	}
	// Not started yet: nothing to chart or report.
	c.must(http.StatusBadRequest, "GET", fmt.Sprintf("/api/v1/sprints/%d/progress", s1.ID), nil)
	c.must(http.StatusBadRequest, "GET", fmt.Sprintf("/api/v1/sprints/%d/report", s1.ID), nil)
	c.startSprint(s1.ID, inDays(7))
	done(a.Key)
	done(b.Key)
	d := mk("d late", 4)
	c.place(d.Key, map[string]any{"sprint_id": s1.ID})
	removed := mk("e removed", 1)
	c.place(removed.Key, map[string]any{"sprint_id": s1.ID})
	c.place(removed.Key, map[string]any{"sprint_id": nil})

	// While running, the report follows the live tickets.
	live := parse[store.SprintReport](t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/sprints/%d/report", s1.ID), nil))
	if live.CompletedPoints != 8 || live.PushedBackPoints != 6 {
		t.Errorf("live report = %+v", live)
	}
	c.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", s1.ID), map[string]any{"destination": "backlog"})

	// Committed 3+5+2 = 10; finished a and b = 8.
	// Report: completed a, b (8 points); pushed back c (2) and d (4) = 6; added d (4); removed e (1).
	rep := parse[store.SprintReport](t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/sprints/%d/report", s1.ID), nil))
	keys := func(ts []store.SprintReportTicket) string {
		s := ""
		for _, t := range ts {
			s += t.Key + " "
		}
		return s
	}
	if keys(rep.Completed) != a.Key+" "+b.Key+" " || rep.CompletedPoints != 8 {
		t.Errorf("completed = %q %d", keys(rep.Completed), rep.CompletedPoints)
	}
	if keys(rep.PushedBack) != cc.Key+" "+d.Key+" " || rep.PushedBackPoints != 6 {
		t.Errorf("pushed back = %q %d", keys(rep.PushedBack), rep.PushedBackPoints)
	}
	if keys(rep.Added) != d.Key+" " || rep.AddedPoints != 4 || keys(rep.Removed) != removed.Key+" " || rep.RemovedPoints != 1 {
		t.Errorf("added %q %d removed %q %d", keys(rep.Added), rep.AddedPoints, keys(rep.Removed), rep.RemovedPoints)
	}
	if rep.Sprint.State != domain.SprintClosed || !rep.Sprint.ScopeChanged {
		t.Errorf("sprint = %+v", rep.Sprint)
	}

	vel := parse[struct {
		Window  int                   `json:"window"`
		Average float64               `json:"average"`
		Sprints []metrics.VelocityRow `json:"sprints"`
	}](t, c.report("metrics/velocity", "project", "VEL"))
	if len(vel.Sprints) != 1 || vel.Sprints[0].CommittedPoints != 10 || vel.Sprints[0].CompletedPoints != 8 || vel.Sprints[0].CompletedCount != 2 {
		t.Fatalf("velocity = %+v", vel)
	}
	fl(t, "trailing average", vel.Sprints[0].TrailingAverage, 8)
	fl(t, "average", vel.Average, 8)
	// A range that excludes the completion leaves nothing; without a project it is refused.
	empty := parse[struct {
		Sprints []metrics.VelocityRow `json:"sprints"`
	}](t, c.report("metrics/velocity", "project", "VEL", "from", "2000-01-01", "to", "2000-02-01"))
	if len(empty.Sprints) != 0 {
		t.Errorf("sprints = %+v", empty.Sprints)
	}

	// Burndown and burnup: today's scope was a, b, c, d = 14 (e left), done a and b = 8.
	prog := parse[struct {
		Committed int                 `json:"committed"`
		Days      []metrics.SprintDay `json:"days"`
	}](t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/sprints/%d/progress", s1.ID), nil))
	if prog.Committed != 10 || len(prog.Days) == 0 {
		t.Fatalf("progress = %+v", prog)
	}
	last := prog.Days[len(prog.Days)-1]
	if last.Scope != 14 || last.Completed != 8 || last.Remaining != 6 || last.Ideal == nil {
		t.Errorf("last day = %+v", last)
	}
	// A second sprint, still running, charts up to today.
	s2 := c.newSprint("VEL", "S2")
	c.place(cc.Key, map[string]any{"sprint_id": s2.ID})
	c.startSprint(s2.ID, inDays(14))
	p2 := parse[struct {
		Days []metrics.SprintDay `json:"days"`
	}](t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/sprints/%d/progress", s2.ID), nil))
	if n := len(p2.Days); n == 0 || p2.Days[n-1].Date != time.Now().UTC().Format(metrics.DateLayout) || p2.Days[n-1].Scope != 2 {
		t.Errorf("running sprint days = %+v", p2.Days)
	}
	c.must(http.StatusNotFound, "GET", "/api/v1/sprints/999999/progress", nil)
	c.must(http.StatusNotFound, "GET", "/api/v1/sprints/999999/report", nil)
}

func TestEpicReport(t *testing.T) {
	e := newEnv(t)
	c := e.login("admin@example.com", domain.RoleAdmin)
	c.createProject("EPC")
	sts := c.statuses("EPC")
	epic := c.createTicket("EPC", map[string]any{"title": "Big", "type": "epic"})
	child := func(title string, pts any) domain.Ticket {
		return c.createTicket("EPC", map[string]any{"title": title, "type": "story", "parent_key": epic.Key, "points": pts})
	}
	s1, _, _ := child("done", 3), child("open", 5), child("unsized", nil)
	c.must(http.StatusOK, "POST", "/api/v1/tickets/"+s1.Key+"/transition", map[string]any{"status_id": sts["Done"]})

	rep := parse[store.EpicReport](t, c.must(http.StatusOK, "GET", "/api/v1/tickets/"+epic.Key+"/epic-report", nil))
	if rep.Key != epic.Key || rep.TotalCount != 3 || rep.DoneCount != 1 || rep.TotalPoints != 8 || rep.DonePoints != 3 || rep.RemainingPoints != 5 || rep.UnestimatedCount != 1 {
		t.Errorf("progress = %+v", rep.EpicProgress)
	}
	if len(rep.Children) != 3 {
		t.Fatalf("children = %+v", rep.Children)
	}
	byStatus := map[string]store.EpicStatus{}
	for _, s := range rep.ByStatus {
		byStatus[s.Status] = s
	}
	if byStatus["Done"].Count != 1 || byStatus["Done"].Points != 3 {
		t.Errorf("by status = %+v", rep.ByStatus)
	}
	open := 0
	for _, s := range rep.ByStatus {
		if s.Status != "Done" {
			open += s.Count
		}
	}
	if open != 2 {
		t.Errorf("open tickets by status = %d, want 2", open)
	}
	// A ticket that is not an epic, and one that does not exist.
	c.must(http.StatusNotFound, "GET", "/api/v1/tickets/"+s1.Key+"/epic-report", nil)
	c.must(http.StatusNotFound, "GET", "/api/v1/tickets/EPC-99/epic-report", nil)
}
