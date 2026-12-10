package seed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

func TestRunLoadsDemoDataIdempotently(t *testing.T) {
	url := os.Getenv("GSD_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("GSD_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	slug := fmt.Sprintf("seed-%d", time.Now().UnixNano())
	orgID, err := st.EnsureOrg(ctx, slug, slug)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	if err := Run(ctx, st, orgID, logger); err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, st, orgID, logger); err != nil { // second run changes nothing
		t.Fatal(err)
	}

	// Every demo account can log in with the demo password.
	for _, u := range users {
		user, hash, err := st.UserForLogin(ctx, orgID, u.email)
		if err != nil || !auth.VerifyPassword(DemoPassword, hash) || user.Role != u.role {
			t.Errorf("demo login %s: user=%+v err=%v", u.email, user, err)
		}
	}

	// Roles match the demo script.
	gsd, err := st.ProjectByKey(ctx, orgID, "GSD")
	if err != nil {
		t.Fatal(err)
	}
	roleOf := func(email string) domain.ProjectRole {
		u, _, err := st.UserForLogin(ctx, orgID, email)
		if err != nil {
			t.Fatal(err)
		}
		r, err := st.ProjectRole(ctx, gsd.ID, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for email, want := range map[string]domain.ProjectRole{
		AdminEmail: domain.ProjectAdmin, MaintainerEmail: domain.ProjectMaintainer,
		ContributorEmail: domain.ProjectContributor, ViewerEmail: "",
	} {
		if got := roleOf(email); got != want {
			t.Errorf("GSD role of %s = %q, want %q", email, got, want)
		}
	}

	// Tickets exist across several statuses, have history, and Done ones are resolved.
	tickets, _, err := st.ListTickets(ctx, gsd.ID, store.TicketFilter{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	if len(tickets) != len(gsdTickets) {
		t.Fatalf("GSD tickets = %d, want %d", len(tickets), len(gsdTickets))
	}
	statuses := map[string]bool{}
	for _, tk := range tickets {
		statuses[tk.Status.Name] = true
		if (tk.Status.Category == domain.CategoryDone) != (tk.ResolvedAt != nil) {
			t.Errorf("%s: status %s but resolved_at=%v", tk.Key, tk.Status.Name, tk.ResolvedAt)
		}
	}
	if len(statuses) < 5 {
		t.Errorf("demo tickets cover only %d statuses: %v", len(statuses), statuses)
	}
	events, err := st.ListEvents(ctx, gsd.ID, 2) // "Users can log in and out" went Backlog to Done
	if err != nil || len(events) < 7 {
		t.Errorf("history of GSD-2: %d events, err %v", len(events), err)
	}
	web, err := st.ProjectByKey(ctx, orgID, "WEB")
	if err != nil {
		t.Fatal(err)
	}
	if wt, _, _ := st.ListTickets(ctx, web.ID, store.TicketFilter{}); len(wt) != len(webTickets) {
		t.Errorf("WEB tickets = %d", len(wt))
	}

	// Phase 7: Mobile App has a closed grooming session with history and a planned one ready to run,
	// and grooming did not move any estimate the earlier demos describe.
	mobile, err := st.ProjectByKey(ctx, orgID, "APP")
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := st.ListGroomingSessions(ctx, orgID, mobile.ID)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("APP grooming sessions = %+v, err %v", sessions, err)
	}
	planned, closed := sessions[0], sessions[1] // planned sorts before closed
	if planned.Name != "Backlog grooming" || planned.State != domain.GroomingPlanned || planned.TicketCount != 4 || planned.Facilitator.Name == "" {
		t.Errorf("planned session = %+v", planned)
	}
	if closed.Name != "Sprint 2 grooming" || closed.State != domain.GroomingClosed || closed.TicketCount != 4 ||
		closed.AcceptedCount != 3 || closed.SkippedCount != 1 || closed.AcceptedPoints != 24 {
		t.Errorf("closed session = %+v", closed)
	}
	detail, err := st.GroomingDetail(ctx, orgID, closed.ID, 0)
	if err != nil || len(detail.Tickets) != 4 || detail.Tickets[0].Round != 2 || detail.Tickets[3].State != domain.QueueSkipped {
		t.Errorf("closed session queue = %+v, err %v", detail.Tickets, err)
	}
	mobileTickets, _, err := st.ListTickets(ctx, mobile.ID, store.TicketFilter{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	for _, tk := range mobileTickets {
		for _, e := range []struct {
			title  string
			points int
		}{{"Cache recent items", 8}, {"Sync conflict rules", 13}, {"Offline banner", 3}} {
			if tk.Title == e.title && (tk.Points == nil || *tk.Points != e.points) {
				t.Errorf("%s points = %v, want %d", tk.Key, tk.Points, e.points)
			}
		}
		if tk.Title == "Accessibility audit" && tk.Points != nil {
			t.Errorf("the skipped ticket gained points: %v", *tk.Points)
		}
	}

	// Phase 2: the GSD board has a column over its WIP limit, and one exactly at its limit.
	boards, err := st.ListBoards(ctx, orgID, gsd.ID)
	if err != nil || len(boards) != 1 {
		t.Fatalf("GSD boards = %v, %v", boards, err)
	}
	view, err := st.BoardView(ctx, orgID, boards[0].ID, store.TicketFilter{})
	if err != nil {
		t.Fatal(err)
	}
	wip := map[string]domain.BoardColumnView{}
	for _, c := range view.Columns {
		wip[c.Name] = c
	}
	if c := wip["Code Review"]; !c.WIPExceeded || c.WIPCount != 3 || c.WIPLimit == nil || *c.WIPLimit != 2 {
		t.Errorf("Code Review should be over its limit of 2 with 3 tickets: %+v", c)
	}
	if c := wip["In Progress"]; c.WIPExceeded || c.WIPCount != 3 || c.WIPLimit == nil || *c.WIPLimit != 3 {
		t.Errorf("In Progress should sit exactly at its limit of 3: %+v", c)
	}
	if view.BacklogCount != 2 {
		t.Errorf("GSD backlog = %d, want 2", view.BacklogCount)
	}

	// Overdue work, due dates, components, and teams.
	overdue, _, err := st.ListTickets(ctx, gsd.ID, store.TicketFilter{Due: "overdue"})
	if err != nil || len(overdue) != 2 {
		t.Fatalf("overdue tickets = %d (%v), want 2 (GSD-6 and GSD-12); the done one must not count", len(overdue), err)
	}
	comps, err := st.ListComponents(ctx, gsd.ID)
	if err != nil || len(comps) != 3 {
		t.Fatalf("components = %v, %v", comps, err)
	}
	api, err := st.GetTicket(ctx, gsd.ID, 2)
	if err != nil || api.Component == nil || api.Component.Name != "API" || api.Team == nil || api.Team.Name != "Platform" {
		t.Errorf("GSD-2 component/team = %+v / %+v (%v)", api.Component, api.Team, err)
	}

	// Templates fed the checklists; some steps are ticked.
	tpls, err := st.ListTemplates(ctx, gsd.ID)
	if err != nil || len(tpls) != 2 {
		t.Fatalf("templates = %v, %v", tpls, err)
	}
	bug, err := st.GetTicket(ctx, gsd.ID, 7)
	if err != nil || len(bug.Checklist) != 3 || !bug.Checklist[0].Done || bug.Checklist[1].Done {
		t.Errorf("GSD-7 checklist = %+v (%v)", bug.Checklist, err)
	}

	// Time in stage: GSD-3 entered Code Review about six days ago.
	review, err := st.GetTicket(ctx, gsd.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(review.StatusSince); d < 5*24*time.Hour || d > 7*24*time.Hour {
		t.Errorf("GSD-3 has been in its stage for %v, want about 6 days", d)
	}

	// Saved filters: Carol sees her own plus the two shared; Dave sees only the shared ones.
	carol, _, _ := st.UserForLogin(ctx, orgID, ContributorEmail)
	dave, _, _ := st.UserForLogin(ctx, orgID, ViewerEmail)
	for who, want := range map[int64]int{carol.ID: 3, dave.ID: 2} {
		fs, err := st.ListSavedFilters(ctx, gsd.ID, who)
		if err != nil || len(fs) != want {
			t.Errorf("saved filters for user %d = %d (%v), want %d", who, len(fs), err, want)
		}
	}

	// Phase 3: the scrum project has a closed sprint with real history, a planned
	// sprint ready to start, and a ranked backlog.
	app, err := st.ProjectByKey(ctx, orgID, "APP")
	if err != nil {
		t.Fatal(err)
	}
	sprints, err := st.ListSprints(ctx, orgID, app.ID)
	if err != nil || len(sprints) != 2 || sprints[0].Name != "Sprint 2" || sprints[1].Name != "Sprint 1" {
		t.Fatalf("APP sprints = %+v (%v); want the planned one first, then the closed one", sprints, err)
	}
	next, done := sprints[0], sprints[1]
	if next.State != domain.SprintPlanned || next.TicketCount != 4 || next.Points != 26 || next.EndsOn == nil {
		t.Errorf("Sprint 2 = %+v; want a planned sprint with 4 tickets and 26 points, dated", next)
	}
	if done.State != domain.SprintClosed || *done.CommittedCount != 5 || *done.CommittedPoints != 20 ||
		*done.CompletedCount != 4 || *done.CompletedPoints != 13 {
		t.Errorf("Sprint 1 committed %d/%d, completed %d/%d; want 5/20 and 4/13", *done.CommittedCount, *done.CommittedPoints, *done.CompletedCount, *done.CompletedPoints)
	}
	if sc := done.Scope; sc.AddedCount != 1 || sc.AddedPoints != 3 || sc.RemovedCount != 0 || sc.ChangedCount != 1 || sc.ChangedDelta != 3 || !done.ScopeChanged {
		t.Errorf("Sprint 1 scope = %+v; want one late addition (3 points) and one re-estimate (+3)", sc)
	}
	if done.CompletedAt == nil || time.Since(*done.CompletedAt) < 12*time.Hour {
		t.Errorf("Sprint 1 completed %v; want it to have ended before today", done.CompletedAt)
	}
	appBoards, err := st.ListBoards(ctx, orgID, app.ID)
	if err != nil || len(appBoards) != 1 || appBoards[0].Type != domain.BoardScrum {
		t.Fatalf("APP boards = %+v (%v)", appBoards, err)
	}
	plan, err := st.PlanningView(ctx, orgID, app.ID, store.TicketFilter{}, 0, nil)
	if err != nil || plan.Backlog.Total != 7 || plan.Backlog.Points != 31 || len(plan.Sprints) != 1 {
		t.Fatalf("APP planning: backlog %d tickets / %d points, %d sprints (%v); want 7 / 31 and just the planned one", plan.Backlog.Total, plan.Backlog.Points, len(plan.Sprints), err)
	}
	idle, err := st.BoardView(ctx, orgID, appBoards[0].ID, store.TicketFilter{})
	if err != nil || idle.Sprint != nil || idle.BacklogCount != 7 {
		t.Errorf("APP board with no active sprint: sprint %+v, backlog %d (%v)", idle.Sprint, idle.BacklogCount, err)
	}
	epics, err := st.ListEpics(ctx, app.ID)
	if err != nil || len(epics) != 2 || epics[0].Title != "Onboarding" ||
		epics[0].TotalCount != 4 || epics[0].DoneCount != 2 || epics[0].TotalPoints != 21 || epics[0].RemainingPoints != 13 {
		t.Errorf("APP epics = %+v (%v)", epics, err)
	}
	lateTicket, err := st.GetTicket(ctx, app.ID, 7) // "Push token refresh" joined Sprint 1 late
	if err != nil || lateTicket.Sprint == nil || lateTicket.ScopeChange == nil || lateTicket.ScopeChange.Kind != "added" {
		t.Errorf("late ticket = sprint %+v, scope %+v (%v)", lateTicket.Sprint, lateTicket.ScopeChange, err)
	}

	// WEB has a strict workflow: a backlog ticket cannot jump straight to Done.
	wf, err := st.GetWorkflow(ctx, web.ID)
	if err != nil {
		t.Fatal(err)
	}
	var doneID int64
	for _, s := range wf.Statuses {
		if s.Name == "Done" {
			doneID = s.ID
		}
	}
	var te *store.TransitionError
	if _, err := st.TransitionTicket(ctx, web.ID, 3, carol.ID, doneID); !errors.As(err, &te) {
		t.Errorf("WEB-3 Backlog -> Done: err = %v, want a transition error", err)
	}
}
