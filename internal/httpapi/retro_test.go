package httpapi

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/g8rswimmer/go-gsd/internal/domain"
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
