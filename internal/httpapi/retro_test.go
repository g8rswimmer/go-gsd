package httpapi

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

func (c *client) newRetro(sprintID int64) domain.Retro {
	c.t.Helper()
	return parse[domain.Retro](c.t, c.must(http.StatusCreated, "POST", fmt.Sprintf("/api/v1/sprints/%d/retro", sprintID), nil))
}

func (c *client) retro(id int64) domain.Retro {
	c.t.Helper()
	return parse[domain.Retro](c.t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/retros/%d", id), nil))
}

func TestRetroLifecycleAndPermissions(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createScrumProject("RET")
	maint := e.login("maint@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	admin.setRole("RET", maint.User.ID, domain.ProjectMaintainer)
	admin.setRole("RET", contrib.User.ID, domain.ProjectContributor)

	planned := admin.newSprint("RET", "Planned one")
	running := admin.newSprint("RET", "Running one")
	admin.startSprint(running.ID, inDays(7))

	// A sprint that has not started has nothing to look back on.
	maint.must(http.StatusBadRequest, "POST", fmt.Sprintf("/api/v1/sprints/%d/retro", planned.ID), nil)
	// Only maintainers and up start one.
	contrib.must(http.StatusForbidden, "POST", fmt.Sprintf("/api/v1/sprints/%d/retro", running.ID), nil)
	viewer.must(http.StatusForbidden, "POST", fmt.Sprintf("/api/v1/sprints/%d/retro", running.ID), nil)
	maint.must(http.StatusNotFound, "GET", fmt.Sprintf("/api/v1/sprints/%d/retro", running.ID), nil)

	r := maint.newRetro(running.ID)
	if r.State != domain.RetroCollecting || r.Facilitator.ID != maint.User.ID || r.Sprint.ID != running.ID ||
		r.Sprint.Name != "Running one" || r.DotsPerPerson != domain.DefaultDotsPerPerson || r.GoalResult != nil {
		t.Fatalf("new retro = %+v", r)
	}
	maint.must(http.StatusConflict, "POST", fmt.Sprintf("/api/v1/sprints/%d/retro", running.ID), nil)

	// It can be found from the sprint, the project, and by id, by anyone signed in.
	for name, c := range map[string]*client{"viewer": viewer, "contrib": contrib} {
		if got := parse[domain.Retro](t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/sprints/%d/retro", running.ID), nil)); got.ID != r.ID {
			t.Fatalf("%s found retro %d from the sprint", name, got.ID)
		}
		if got := c.retro(r.ID); got.ID != r.ID {
			t.Fatalf("%s read retro %d", name, got.ID)
		}
		list := parse[items[domain.Retro]](t, c.must(http.StatusOK, "GET", "/api/v1/projects/RET/retros", nil))
		if len(list.Items) != 1 || list.Items[0].ID != r.ID || list.Items[0].Sprint.Name != "Running one" {
			t.Fatalf("%s sees %+v", name, list.Items)
		}
	}

	// The sprint goal check.
	goal := fmt.Sprintf("/api/v1/retros/%d/goal", r.ID)
	contrib.must(http.StatusForbidden, "PUT", goal, map[string]any{"result": "met"})
	maint.must(http.StatusBadRequest, "PUT", goal, map[string]any{"result": "great"})
	got := parse[domain.Retro](t, maint.must(http.StatusOK, "PUT", goal, map[string]any{"result": "partly", "note": "Onboarding slipped"}))
	if got.GoalResult == nil || *got.GoalResult != domain.GoalPartly || got.GoalNote != "Onboarding slipped" || got.Version <= r.Version {
		t.Fatalf("goal check = %+v", got)
	}
	cleared := parse[domain.Retro](t, maint.must(http.StatusOK, "PUT", goal, map[string]any{"result": nil, "note": ""}))
	if cleared.GoalResult != nil {
		t.Fatalf("cleared goal = %+v", cleared)
	}

	// Delete.
	contrib.must(http.StatusForbidden, "DELETE", fmt.Sprintf("/api/v1/retros/%d", r.ID), nil)
	maint.must(http.StatusNoContent, "DELETE", fmt.Sprintf("/api/v1/retros/%d", r.ID), nil)
	maint.must(http.StatusNotFound, "GET", fmt.Sprintf("/api/v1/retros/%d", r.ID), nil)
	// ...and the sprint can have a new one.
	maint.newRetro(running.ID)
}

func TestRetroForAClosedSprintAndSettings(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createScrumProject("SET")
	contrib := e.login("contrib@example.com", domain.RoleMember)
	admin.setRole("SET", contrib.User.ID, domain.ProjectContributor)

	// Settings start at the defaults, and only maintainers change them.
	base := "/api/v1/projects/SET/retro-settings"
	def := parse[domain.RetroSettings](t, contrib.must(http.StatusOK, "GET", base, nil))
	if def != domain.DefaultRetroSettings() {
		t.Fatalf("default settings = %+v", def)
	}
	contrib.must(http.StatusForbidden, "PUT", base, map[string]any{"action_due_days": 7})
	admin.must(http.StatusBadRequest, "PUT", base, map[string]any{"action_due_days": 0})
	admin.must(http.StatusBadRequest, "PUT", base, map[string]any{"action_due_days": 91})
	admin.must(http.StatusBadRequest, "PUT", base, map[string]any{"dots_per_person": 11})
	got := parse[domain.RetroSettings](t, admin.must(http.StatusOK, "PUT", base, map[string]any{"action_due_days": 7, "dots_per_person": 5}))
	if got.ActionDueDays != 7 || got.DotsPerPerson != 5 || !got.PulseEnabled {
		t.Fatalf("settings = %+v", got) // pulse_enabled was not sent, so it stays on
	}
	if again := parse[domain.RetroSettings](t, contrib.must(http.StatusOK, "GET", base, nil)); again != got {
		t.Fatalf("settings did not stick: %+v", again)
	}

	// A closed sprint can have a retro, which takes the vote budget current at creation.
	sp := admin.newSprint("SET", "Done one")
	admin.startSprint(sp.ID, inDays(1))
	admin.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", sp.ID), map[string]any{"destination": "backlog"})
	r := admin.newRetro(sp.ID)
	if r.Sprint.State != "closed" || r.DotsPerPerson != 5 {
		t.Fatalf("retro of a closed sprint = %+v", r)
	}
	// Changing the setting later does not change a retro already started.
	admin.must(http.StatusOK, "PUT", base, map[string]any{"dots_per_person": 2})
	if again := admin.retro(r.ID); again.DotsPerPerson != 5 {
		t.Fatalf("started retro's dots changed to %d", again.DotsPerPerson)
	}
}

func (c *client) retroData(id int64) store.RetroData {
	c.t.Helper()
	return parse[store.RetroData](c.t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/retros/%d/data", id), nil))
}

// TestRetroDataOfAClosedSprint works the numbers out by hand: a sprint that
// committed A 5, B 3, C 8 and D 2 points; re-estimated B to 5; lost D; gained E
// (3 points) and F (no estimate); finished A, B and E; and carried C and F on.
func TestRetroDataOfAClosedSprint(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createScrumProject("RDT")
	viewer := e.login("viewer@example.com", domain.RoleMember)
	sts := admin.statuses("RDT")
	mk := func(title, typ string, points any) domain.Ticket {
		return admin.createTicket("RDT", map[string]any{"title": title, "type": typ, "points": points})
	}
	a, b, c, d := mk("A", "story", 5), mk("B", "bug", 3), mk("C", "story", 8), mk("D", "story", 2)
	sp := admin.newSprint("RDT", "Sprint one")
	for _, k := range []string{a.Key, b.Key, c.Key, d.Key} {
		admin.place(k, map[string]any{"sprint_id": sp.ID})
	}
	admin.startSprint(sp.ID, inDays(7))
	admin.moveTo(a.Key, "In Progress", sts)
	admin.must(http.StatusOK, "PATCH", "/api/v1/tickets/"+b.Key, map[string]any{"points": 5})
	admin.place(d.Key, map[string]any{"sprint_id": nil}) // removed
	ee, f := mk("E", "bug", 3), mk("F", "task", nil)
	admin.place(ee.Key, map[string]any{"sprint_id": sp.ID}) // added
	admin.place(f.Key, map[string]any{"sprint_id": sp.ID})
	admin.moveTo(a.Key, "Done", sts)
	admin.moveTo(b.Key, "Done", sts)
	admin.moveTo(ee.Key, "Done", sts)

	// While the sprint runs the numbers are live.
	r := admin.newRetro(sp.ID)
	live := admin.retroData(r.ID)
	if live.Frozen || live.Figures.Completed.Count != 3 || live.Figures.NotCompleted.Count != 2 {
		t.Fatalf("live data = %+v", live.Figures)
	}
	if live.Velocity.Completed != 13 || live.Velocity.Sprints != 0 {
		t.Errorf("a first sprint has no history: %+v", live.Velocity)
	}

	admin.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", sp.ID), map[string]any{"destination": "backlog"})
	data := viewer.retroData(r.ID) // everyone signed in can read it
	f0 := data.Figures
	if f0.Committed.Count != 4 || f0.Committed.Points != 18 || f0.DeliveredCommitted.Points != 8 || f0.DeliveredCommitted.Count != 2 {
		t.Errorf("commitment = %+v delivered %+v", f0.Committed, f0.DeliveredCommitted)
	}
	if f0.Added.Count != 2 || f0.Added.Points != 3 || f0.Removed.Count != 1 || f0.Removed.Points != 2 ||
		f0.Completed.Points != 13 || f0.NotCompleted.Points != 8 || f0.NotCompleted.Count != 2 {
		t.Errorf("figures = %+v", f0)
	}
	if got := data.SayDo.Points; got == nil || *got != 0.44 {
		t.Errorf("say/do = %v, want 0.44 (8 of 18)", got)
	}
	if got := data.CarryOver.Points; got == nil || *got != 0.38 {
		t.Errorf("carry-over = %v, want 0.38 (8 of 21)", got)
	}
	if data.Scope.NetReestimate != 2 || data.Scope.Added.Count != 2 || len(data.Scope.Timeline) != 1 {
		t.Errorf("scope = %+v", data.Scope)
	}
	if len(data.Unestimated) != 1 || data.Unestimated[0] != f.Key {
		t.Errorf("unestimated = %v", data.Unestimated)
	}

	// The lists: unfinished work says how often it has been carried and where it went.
	rows := map[string]struct {
		group, dest string
		carried     int
		done        bool
	}{}
	for _, tk := range data.Tickets {
		rows[tk.Key] = struct {
			group, dest string
			carried     int
			done        bool
		}{tk.Group, tk.Destination, tk.Carried, tk.Completed}
	}
	if len(rows) != 6 || rows[a.Key].group != "committed" || !rows[a.Key].done || rows[d.Key].group != "removed" || rows[f.Key].group != "added" {
		t.Errorf("rows = %+v", rows)
	}
	if rows[c.Key].carried != 1 || rows[c.Key].dest != "Backlog" || rows[f.Key].carried != 1 || rows[a.Key].carried != 0 {
		t.Errorf("carried = %+v", rows)
	}

	// The other views are about this sprint's own tickets.
	if len(data.Workload) == 0 || data.Mix.BugsDone != 2 || len(data.Lanes) == 0 || data.Cycle.Summary.Count != 1 {
		t.Errorf("workload %d bugs done %d lanes %d cycle %+v", len(data.Workload), data.Mix.BugsDone, len(data.Lanes), data.Cycle.Summary)
	}
	if len(data.Progress.Days) == 0 || data.Progress.Committed != 18 || len(data.Flow.Dates) == 0 {
		t.Errorf("progress %+v flow %d", data.Progress.Committed, len(data.Flow.Dates))
	}

	// The trend reads the sprint against its own history, from the same
	// definitions: its last row is this sprint.
	if n := len(data.Trend); n != 1 || data.Trend[0].SprintID != sp.ID || data.Trend[0].Velocity != 13 ||
		data.Trend[0].SayDo == nil || *data.Trend[0].SayDo != *data.SayDo.Points ||
		data.Trend[0].CarryOver == nil || *data.Trend[0].CarryOver != *data.CarryOver.Points {
		t.Errorf("trend = %+v", data.Trend)
	}

	// Another sprint shows the first one in its history.
	g := mk("G", "story", 3)
	sp2 := admin.newSprint("RDT", "Sprint two")
	admin.place(g.Key, map[string]any{"sprint_id": sp2.ID})
	admin.startSprint(sp2.ID, inDays(7))
	r2 := admin.newRetro(sp2.ID)
	two := admin.retroData(r2.ID)
	if two.Velocity.Sprints != 1 || two.Velocity.TrailingAverage != 13 || len(two.Trend) != 1 || two.Trend[0].SprintID != sp.ID {
		t.Errorf("history = %+v trend %+v", two.Velocity, two.Trend)
	}
	if two.Figures.Committed.Points != 3 || two.Figures.Completed.Count != 0 {
		t.Errorf("sprint two = %+v", two.Figures)
	}

	admin.must(http.StatusNotFound, "GET", "/api/v1/retros/999999/data", nil)
}
