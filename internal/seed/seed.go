// Package seed loads the demo dataset used by `gsd seed` and the demo stack.
// It is cumulative across phases and idempotent: if the demo data is already
// present, it does nothing.
package seed

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// DemoPassword is the password of every demo account. Demo only.
const DemoPassword = "demo-password"

// Demo accounts.
const (
	AdminEmail       = "admin@demo.test"
	MaintainerEmail  = "bob@demo.test"
	ContributorEmail = "carol@demo.test"
	ViewerEmail      = "dave@demo.test"
)

type userSpec struct {
	email, name string
	role        domain.Role
}

var users = []userSpec{
	{AdminEmail, "Alice Admin", domain.RoleAdmin},
	{MaintainerEmail, "Bob Maintainer", domain.RoleMember},
	{ContributorEmail, "Carol Contributor", domain.RoleMember},
	{ViewerEmail, "Dave Viewer", domain.RoleMember},
}

// ticketSpec describes one demo ticket. due is days from today (nil for none; keep overdue ones at -3 or earlier so
// a one-day gap between server and viewer time zones cannot change them);
// age is how many days ago the ticket entered its current stage, so the board
// has believable time-in-stage values; ticks is how many checklist steps are done.
type ticketSpec struct {
	typ       domain.TicketType
	title     string
	desc      string
	priority  domain.Priority
	assignee  string // email
	reporter  string // email
	points    *int
	labels    []string
	parent    int    // 1-based index into the project's earlier tickets; 0 for none
	status    string // target status name
	comment   string // optional comment from the assignee
	component string
	due       *int
	age       int
	ticks     int
}

func pts(n int) *int  { return &n }
func days(n int) *int { return &n }

var gsdTickets = []ticketSpec{
	{typ: domain.TypeEpic, title: "MVP: tickets, boards, and metrics", desc: "Everything needed for the first release.",
		priority: domain.PriorityHigh, reporter: AdminEmail, labels: []string{"mvp"}, status: "In Progress", age: 20},
	{typ: domain.TypeStory, title: "Users can log in and out", desc: "Email and password login with a session cookie.",
		priority: domain.PriorityHigh, assignee: ContributorEmail, reporter: AdminEmail, points: pts(5), labels: []string{"auth"},
		parent: 1, status: "Done", comment: "Shipped with argon2id password hashing.", component: "API", due: days(-5), age: 9, ticks: 3},
	{typ: domain.TypeStory, title: "Create and edit tickets", desc: "Title, description, type, priority, assignee, points, and labels.",
		priority: domain.PriorityHigh, assignee: MaintainerEmail, reporter: AdminEmail, points: pts(8), labels: []string{"tickets"},
		parent: 1, status: "Code Review", comment: "PR is up; waiting on review.", component: "API", due: days(3), age: 6, ticks: 1},
	{typ: domain.TypeSubtask, title: "Ticket history view", desc: "Show every change with who and when.",
		priority: domain.PriorityMedium, assignee: MaintainerEmail, reporter: MaintainerEmail, points: pts(3), labels: []string{"tickets"},
		parent: 3, status: "In Progress", component: "API", age: 1},
	{typ: domain.TypeSubtask, title: "Comment thread on tickets", desc: "",
		priority: domain.PriorityMedium, assignee: ContributorEmail, reporter: MaintainerEmail, points: pts(2), labels: []string{"tickets"},
		parent: 3, status: "To Do", component: "Web UI", age: 2},
	{typ: domain.TypeStory, title: "Per-project permissions", desc: "Contributors, maintainers, and project admins; everyone else can view.",
		priority: domain.PriorityHighest, assignee: AdminEmail, reporter: AdminEmail, points: pts(5), labels: []string{"auth"},
		parent: 1, status: "QA/Testing", comment: "Ready for QA.", component: "API", due: days(-3), age: 3, ticks: 2},
	{typ: domain.TypeBug, title: "Session cookie not cleared on logout in Safari", desc: "Reproduces on Safari 17.",
		priority: domain.PriorityHigh, assignee: ContributorEmail, reporter: ViewerEmail, labels: []string{"auth", "browser"},
		status: "To Do", component: "Web UI", due: days(1), age: 4, ticks: 1},
	{typ: domain.TypeTask, title: "Write the operator guide", desc: "Install, configure, upgrade, and back up.",
		priority: domain.PriorityLow, reporter: AdminEmail, labels: []string{"docs"}, status: "Backlog", component: "Docs", age: 30},
	{typ: domain.TypeTask, title: "Pick a charting library", desc: "Needed for the metrics pages.",
		priority: domain.PriorityMedium, reporter: MaintainerEmail, points: pts(1), labels: []string{"metrics"}, status: "Backlog", age: 12},
	{typ: domain.TypeStory, title: "Board with drag and drop", desc: "Move cards between columns to change their stage.",
		priority: domain.PriorityHigh, assignee: ContributorEmail, reporter: AdminEmail, points: pts(5), labels: []string{"board"},
		parent: 1, status: "Code Review", comment: "Keyboard support is in too.", component: "Web UI", due: days(2), age: 2, ticks: 2},
	{typ: domain.TypeStory, title: "WIP limit warnings", desc: "Show when a column holds more work than its limit.",
		priority: domain.PriorityMedium, assignee: MaintainerEmail, reporter: AdminEmail, points: pts(3), labels: []string{"board"},
		parent: 1, status: "Code Review", component: "Web UI", due: days(0), age: 1, ticks: 0},
	{typ: domain.TypeStory, title: "Workflow editor", desc: "Add, rename, and reorder statuses; control which moves are allowed.",
		priority: domain.PriorityHigh, assignee: MaintainerEmail, reporter: AdminEmail, points: pts(8), labels: []string{"workflow"},
		parent: 1, status: "In Progress", component: "API", due: days(-4), age: 5, ticks: 1},
}

var webTickets = []ticketSpec{
	{typ: domain.TypeStory, title: "New landing page", desc: "Hero, features, and a sign-up link.",
		priority: domain.PriorityMedium, assignee: MaintainerEmail, reporter: MaintainerEmail, points: pts(5), labels: []string{"design"},
		status: "In Progress", component: "Marketing site", due: days(4), age: 3},
	{typ: domain.TypeBug, title: "Footer links return 404", desc: "Found while checking the sitemap.",
		priority: domain.PriorityHigh, assignee: ContributorEmail, reporter: ViewerEmail, labels: []string{"content"},
		status: "Code Review", component: "Marketing site", due: days(-3), age: 2},
	{typ: domain.TypeTask, title: "Add analytics", desc: "",
		priority: domain.PriorityLow, reporter: MaintainerEmail, status: "Backlog", age: 15},
	{typ: domain.TypeTask, title: "Update team photos", desc: "",
		priority: domain.PriorityLowest, assignee: ContributorEmail, reporter: MaintainerEmail, labels: []string{"content"},
		status: "Done", component: "Marketing site", age: 6},
}

// Run loads the demo dataset into the org.
func Run(ctx context.Context, st *store.Store, orgID int64, logger *slog.Logger) error {
	if _, err := st.ProjectByKey(ctx, orgID, "GSD"); err == nil {
		logger.Info("demo data already present; nothing to do")
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}

	hash, err := auth.HashPassword(DemoPassword)
	if err != nil {
		return err
	}
	byEmail := map[string]domain.User{}
	for _, u := range users {
		created, err := st.CreateUser(ctx, orgID, u.email, u.name, hash, u.role)
		if errors.Is(err, store.ErrConflict) {
			// A user from a previous partial run or the admin bootstrap.
			if created, err = st.UserByEmail(ctx, orgID, u.email); err != nil {
				return err
			}
		} else if err != nil {
			return fmt.Errorf("create %s: %w", u.email, err)
		}
		byEmail[u.email] = created
	}
	id := func(email string) int64 { return byEmail[email].ID }

	teams := map[string]domain.Team{}
	for name, members := range map[string][]string{
		"Platform": {AdminEmail, MaintainerEmail, ContributorEmail},
		"Web":      {MaintainerEmail, ContributorEmail},
	} {
		team, err := st.CreateTeam(ctx, orgID, name)
		if errors.Is(err, store.ErrConflict) {
			continue
		}
		if err != nil {
			return err
		}
		for _, e := range members {
			if err := st.AddTeamMember(ctx, orgID, team.ID, id(e)); err != nil {
				return err
			}
		}
		teams[name] = team
	}
	teamID := func(name string) *int64 {
		if t, ok := teams[name]; ok {
			return &t.ID
		}
		return nil
	}

	gsd, err := st.CreateProject(ctx, orgID, "GSD", "Get Shit Done", teamID("Platform"), id(AdminEmail), "")
	if err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, gsd.ID, id(MaintainerEmail), domain.ProjectMaintainer); err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, gsd.ID, id(ContributorEmail), domain.ProjectContributor); err != nil {
		return err
	}
	web, err := st.CreateProject(ctx, orgID, "WEB", "Website", teamID("Web"), id(MaintainerEmail), "")
	if err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, web.ID, id(ContributorEmail), domain.ProjectContributor); err != nil {
		return err
	}

	if err := loadScrumDemo(ctx, st, orgID, teamID, id); err != nil {
		return err
	}
	if err := loadPaymentsDemo(ctx, st, orgID, teamID, id); err != nil {
		return err
	}
	if err := loadRetroDemo(ctx, st, orgID, teamID, id); err != nil {
		return err
	}
	if err := configureGSD(ctx, st, orgID, gsd, teamID, id); err != nil {
		return err
	}
	if err := configureWEB(ctx, st, orgID, web, teamID, id); err != nil {
		return err
	}

	for _, set := range []struct {
		p       domain.Project
		tickets []ticketSpec
	}{{gsd, gsdTickets}, {web, webTickets}} {
		if err := loadTickets(ctx, st, orgID, set.p, set.tickets, id); err != nil {
			return err
		}
	}

	// Creating the demo tickets notified their assignees. That backlog is not news, so
	// start everyone with an empty inbox; the integrations demo then adds a few real ones.
	for _, u := range users {
		if _, err := st.MarkAllNotificationsRead(ctx, id(u.email)); err != nil {
			return err
		}
	}
	if err := loadIntegrationsDemo(ctx, st, orgID, gsd, web, id); err != nil {
		return err
	}

	// Saved filters: one personal, two shared with the project.
	for _, f := range []struct {
		owner  string
		name   string
		shared bool
		params map[string]string
	}{
		{ContributorEmail, "My open work", false, map[string]string{"assignee_id": fmt.Sprint(id(ContributorEmail)), "resolved": "false"}},
		{AdminEmail, "Bugs", true, map[string]string{"type": "bug"}},
		{MaintainerEmail, "Overdue", true, map[string]string{"due": "overdue"}},
	} {
		if _, err := st.CreateSavedFilter(ctx, orgID, gsd.ID, id(f.owner), f.name, f.shared, f.params); err != nil {
			return fmt.Errorf("saved filter %q: %w", f.name, err)
		}
	}

	logger.Info("demo data loaded", "users", len(users), "projects", 5, "password", DemoPassword)
	return nil
}

// configureGSD makes GSD a typical Kanban project: components with owning
// teams, templates, and WIP limits that the seeded work exceeds.
func configureGSD(ctx context.Context, st *store.Store, orgID int64, p domain.Project, teamID func(string) *int64, id func(string) int64) error {
	for _, c := range []struct {
		name string
		team string
	}{{"API", "Platform"}, {"Web UI", "Web"}, {"Docs", ""}} {
		if _, err := st.CreateComponent(ctx, orgID, p.ID, c.name, teamID(c.team)); err != nil {
			return fmt.Errorf("component %q: %w", c.name, err)
		}
	}
	for _, t := range []domain.Template{
		{Type: domain.TypeBug, Body: "What happened?\n\nWhat did you expect?\n\nSteps to reproduce:\n1. ",
			Checklist: []string{"Reproduce the problem", "Write a failing test", "Fix and verify"}},
		{Type: domain.TypeStory, Body: "As a ... I want ... so that ...",
			Checklist: []string{"Acceptance criteria agreed", "Tests written", "Docs updated"}},
	} {
		if err := st.SetTemplate(ctx, p.ID, t); err != nil {
			return err
		}
	}
	boards, err := st.ListBoards(ctx, orgID, p.ID)
	if err != nil {
		return err
	}
	b := boards[0]
	cols := make([]store.ColumnInput, len(b.Columns))
	for i, c := range b.Columns {
		col := c.ID
		cols[i] = store.ColumnInput{ID: &col, Name: c.Name, WIPLimit: c.WIPLimit, StatusIDs: c.StatusIDs}
		switch c.Name {
		case "In Progress":
			cols[i].WIPLimit = pts(3)
		case "Code Review":
			cols[i].WIPLimit = pts(2) // the seeded work puts three tickets here
		}
	}
	_, err = st.SetBoardColumns(ctx, orgID, b.ID, cols)
	return err
}

// configureWEB gives WEB a strict workflow so the demo can show moves being
// refused: work moves forward one stage at a time, can step back, and "Backlog"
// is reachable from anywhere.
func configureWEB(ctx context.Context, st *store.Store, orgID int64, p domain.Project, teamID func(string) *int64, id func(string) int64) error {
	if _, err := st.CreateComponent(ctx, orgID, p.ID, "Marketing site", teamID("Web")); err != nil {
		return err
	}
	wf, err := st.GetWorkflow(ctx, p.ID)
	if err != nil {
		return err
	}
	sid := map[string]int64{}
	for _, s := range wf.Statuses {
		sid[s.Name] = s.ID
		global := s.Name == "Backlog"
		if _, err := st.UpdateStatus(ctx, p.ID, s.ID, store.StatusPatch{Global: &global}); err != nil {
			return err
		}
	}
	var ts []domain.Transition
	for _, pair := range [][2]string{
		{"Backlog", "To Do"}, {"To Do", "In Progress"}, {"In Progress", "To Do"},
		{"In Progress", "Code Review"}, {"Code Review", "In Progress"},
		{"Code Review", "QA/Testing"}, {"QA/Testing", "In Progress"},
		{"QA/Testing", "Done"}, {"Done", "In Progress"},
	} {
		ts = append(ts, domain.Transition{From: sid[pair[0]], To: sid[pair[1]]})
	}
	return st.SetTransitions(ctx, p.ID, ts)
}

func loadTickets(ctx context.Context, st *store.Store, orgID int64, p domain.Project, specs []ticketSpec, id func(string) int64) error {
	wf, err := st.GetWorkflow(ctx, p.ID)
	if err != nil {
		return err
	}
	statusID := map[string]int64{}
	for _, s := range wf.Statuses {
		statusID[s.Name] = s.ID
	}
	components, err := st.ListComponents(ctx, p.ID)
	if err != nil {
		return err
	}
	componentID := map[string]int64{}
	for _, c := range components {
		componentID[c.Name] = c.ID
	}

	today := time.Now().UTC()
	created := make([]domain.Ticket, 0, len(specs))
	for _, sp := range specs {
		in := store.CreateTicketInput{
			OrgID: orgID, ProjectID: p.ID, ActorID: id(sp.reporter),
			Type: sp.typ, Title: sp.title, Description: sp.desc, Priority: sp.priority,
			Points: sp.points, Labels: sp.labels,
		}
		if sp.assignee != "" {
			a := id(sp.assignee)
			in.AssigneeID = &a
		}
		if sp.parent > 0 {
			k := created[sp.parent-1].Key
			in.ParentKey = &k
		}
		if sp.component != "" {
			c := componentID[sp.component]
			in.ComponentID = &c
		}
		if sp.due != nil {
			d := today.AddDate(0, 0, *sp.due).Format("2006-01-02")
			in.DueDate = &d
		}
		t, err := st.CreateTicket(ctx, in)
		if err != nil {
			return fmt.Errorf("create %q: %w", sp.title, err)
		}
		created = append(created, t)

		// Walk the ticket through the workflow so it has real history.
		actor := id(sp.reporter)
		if sp.assignee != "" {
			actor = id(sp.assignee)
		}
		for _, step := range pathTo(sp.status) {
			if _, err := st.TransitionTicket(ctx, p.ID, t.Number, actor, statusID[step]); err != nil {
				return fmt.Errorf("transition %s to %q: %w", t.Key, step, err)
			}
		}
		if sp.comment != "" {
			if _, err := st.AddComment(ctx, p.ID, t.Number, actor, sp.comment); err != nil {
				return err
			}
		}
		for i := 0; i < sp.ticks && i < len(t.Checklist); i++ {
			done := true
			if _, err := st.UpdateChecklistItem(ctx, p.ID, t.Number, actor, t.Checklist[i].ID, store.ChecklistPatch{Done: &done}); err != nil {
				return err
			}
		}
		if sp.age > 0 {
			// It entered its current stage age days ago, and each earlier stage two
			// days before that, so finished work has a lead time worth reporting.
			last := today.Add(-time.Duration(sp.age) * 24 * time.Hour)
			if err := st.SpreadTicketHistory(ctx, p.ID, t.Number, last, 2*24*time.Hour); err != nil {
				return err
			}
		}
	}
	return nil
}

// pathTo lists the statuses a ticket passes through from the first status to target.
func pathTo(target string) []string {
	var steps []string
	for i, s := range domain.DefaultWorkflow {
		if i == 0 {
			continue
		}
		steps = append(steps, s.Name)
		if s.Name == target {
			return steps
		}
	}
	return nil
}

// scrumTicket describes a ticket of the scrum demo project. epic is the 1-based
// number of its parent epic (0 for none).
type scrumTicket struct {
	typ      domain.TicketType
	title    string
	points   *int
	epic     int
	assignee string
	status   string // where it ends up before the sprint work below moves it
}

var appTickets = []scrumTicket{
	{typ: domain.TypeEpic, title: "Onboarding", status: "In Progress"},                                       // 1
	{typ: domain.TypeEpic, title: "Offline mode"},                                                            // 2
	{typ: domain.TypeStory, title: "Sign-up screen", points: pts(5), epic: 1, assignee: ContributorEmail},    // 3
	{typ: domain.TypeStory, title: "Email verification", points: pts(3), epic: 1, assignee: MaintainerEmail}, // 4
	{typ: domain.TypeStory, title: "Welcome tour", points: pts(5), epic: 1, assignee: ContributorEmail},      // 5
	{typ: domain.TypeBug, title: "Crash on rotate", points: pts(2), assignee: MaintainerEmail},               // 6
	{typ: domain.TypeTask, title: "Push token refresh", points: pts(3), assignee: ContributorEmail},          // 7
	{typ: domain.TypeStory, title: "Profile photo upload", points: pts(5), assignee: MaintainerEmail},        // 8
	{typ: domain.TypeStory, title: "Cache recent items", points: pts(8), epic: 2},                            // 9
	{typ: domain.TypeStory, title: "Sync conflict rules", points: pts(13), epic: 2},                          // 10
	{typ: domain.TypeStory, title: "Offline banner", points: pts(3), epic: 2},                                // 11
	{typ: domain.TypeStory, title: "Dark mode", points: pts(5)},                                              // 12
	{typ: domain.TypeTask, title: "Accessibility audit"},                                                     // 13
	{typ: domain.TypeStory, title: "Settings screen", points: pts(5)},                                        // 14
	{typ: domain.TypeTask, title: "Release notes page", points: pts(2)},                                      // 15
	{typ: domain.TypeStory, title: "Biometric login", points: pts(8), epic: 1},                               // 16
	{typ: domain.TypeTask, title: "Analytics events"},                                                        // 17
}

// loadScrumDemo creates "Mobile App", a scrum project with a ranked backlog, one
// closed sprint with real history (a late addition and a re-estimate during the
// sprint, finished work, and carried-over work), and a planned sprint that is
// ready to start.
func loadScrumDemo(ctx context.Context, st *store.Store, orgID int64, teamID func(string) *int64, id func(string) int64) error {
	app, err := st.CreateProject(ctx, orgID, "APP", "Mobile App", teamID("Platform"), id(AdminEmail), domain.BoardScrum)
	if err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, app.ID, id(MaintainerEmail), domain.ProjectMaintainer); err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, app.ID, id(ContributorEmail), domain.ProjectContributor); err != nil {
		return err
	}
	wf, err := st.GetWorkflow(ctx, app.ID)
	if err != nil {
		return err
	}
	statusID := map[string]int64{}
	for _, s := range wf.Statuses {
		statusID[s.Name] = s.ID
	}

	// All tickets first, in order, so the backlog starts ranked by creation.
	made := make([]domain.Ticket, len(appTickets))
	for i, sp := range appTickets {
		in := store.CreateTicketInput{
			OrgID: orgID, ProjectID: app.ID, ActorID: id(AdminEmail),
			Type: sp.typ, Title: sp.title, Priority: domain.PriorityMedium, Points: sp.points,
		}
		if sp.epic > 0 {
			k := made[sp.epic-1].Key
			in.ParentKey = &k
		}
		if sp.assignee != "" {
			a := id(sp.assignee)
			in.AssigneeID = &a
		}
		if made[i], err = st.CreateTicket(ctx, in); err != nil {
			return fmt.Errorf("create %q: %w", sp.title, err)
		}
	}
	num := func(n int) int64 { return made[n-1].Number }
	move := func(n int, status, actor string) error {
		for _, step := range pathTo(status) {
			if _, err := st.TransitionTicket(ctx, app.ID, num(n), id(actor), statusID[step]); err != nil {
				return fmt.Errorf("move #%d to %q: %w", n, step, err)
			}
		}
		return nil
	}
	put := func(n int, sprint *int64) error {
		_, err := st.RankTicket(ctx, orgID, app.ID, num(n), id(MaintainerEmail), store.RankInput{SprintSet: true, SprintID: sprint})
		return err
	}
	if err := move(1, "In Progress", AdminEmail); err != nil {
		return err
	}

	// Sprint 1 ran two weeks, a month ago.
	today := time.Now().UTC()
	s1, err := st.CreateSprint(ctx, orgID, app.ID, "Sprint 1", "Sign-up and the first crash fixes", nil, nil)
	if err != nil {
		return err
	}
	s2, err := st.CreateSprint(ctx, orgID, app.ID, "Sprint 2", "Finish onboarding", ptr(today.Format("2006-01-02")), ptr(today.AddDate(0, 0, 13).Format("2006-01-02")))
	if err != nil {
		return err
	}
	for _, n := range []int{3, 4, 5, 6, 8} {
		if err := put(n, &s1.ID); err != nil {
			return err
		}
	}
	if _, err := st.StartSprint(ctx, orgID, s1.ID, ptr(today.AddDate(0, 0, -14).Format("2006-01-02")), ptr(today.Format("2006-01-02"))); err != nil {
		return err
	}
	// Mid-sprint: a ticket joins late and another is re-estimated (FR-64).
	if err := put(7, &s1.ID); err != nil {
		return err
	}
	bigger := 8
	if _, err := st.UpdateTicket(ctx, orgID, app.ID, num(8), id(MaintainerEmail),
		store.TicketPatch{Points: domain.Optional[int]{Set: true, Valid: true, Value: bigger}}, nil); err != nil {
		return err
	}
	for _, f := range []struct {
		n      int
		status string
		who    string
	}{{3, "Done", ContributorEmail}, {4, "Done", MaintainerEmail}, {6, "Done", MaintainerEmail}, {7, "Done", ContributorEmail},
		{5, "In Progress", ContributorEmail}, {8, "In Progress", MaintainerEmail}} {
		if err := move(f.n, f.status, f.who); err != nil {
			return err
		}
	}
	// The unfinished work carries into Sprint 2.
	if _, err := st.CompleteSprint(ctx, orgID, s1.ID, id(MaintainerEmail), store.CompleteDest{Kind: store.DestSprint, SprintID: s2.ID}); err != nil {
		return err
	}
	// Two more tickets are planned into Sprint 2 from the backlog.
	for _, n := range []int{14, 16} {
		if err := put(n, &s2.ID); err != nil {
			return err
		}
	}
	// Give the closed sprint a past: it ran from 15 days ago until yesterday, a
	// ticket joined late, and each ticket's stages took two days apiece.
	mid := today.Truncate(24 * time.Hour)
	at := func(day, hour int) time.Time { return mid.AddDate(0, 0, day).Add(time.Duration(hour) * time.Hour) }
	done := at(-1, 7)
	if err := st.StampSprint(ctx, s1.ID, store.SprintStamp{
		StartedAt: at(-15, 8), EndsOn: mid.AddDate(0, 0, -1), CompletedAt: &done,
		Added: map[int64]time.Time{made[6].ID: at(-10, 10)},
	}); err != nil {
		return err
	}
	for _, f := range []struct{ n, lastDay int }{{3, -8}, {4, -9}, {6, -9}, {7, -8}, {5, -12}, {8, -14}} {
		if err := st.SpreadTicketHistory(ctx, app.ID, num(f.n), at(f.lastDay, 9), 2*24*time.Hour); err != nil {
			return err
		}
	}
	// Everything else was created over the weeks before.
	for i, t := range made {
		switch t.Number {
		case num(3), num(4), num(5), num(6), num(7), num(8):
			continue
		}
		if err := st.SpreadTicketHistory(ctx, app.ID, t.Number, at(-40+i, 9), 2*24*time.Hour); err != nil {
			return err
		}
	}
	return loadGroomingDemo(ctx, st, orgID, app, made, id)
}

// loadGroomingDemo adds two grooming sessions to Mobile App. One is closed and
// has real history (a second round, a skipped ticket); its accepted points equal
// the estimates the tickets already carry, so the backlog and sprint totals the
// earlier demos describe do not move. The other is planned, queued with
// tickets that still need estimates, ready to be started in the demo.
func loadGroomingDemo(ctx context.Context, st *store.Store, orgID int64, app domain.Project, made []domain.Ticket, id func(string) int64) error {
	num := func(n int) int64 { return made[n-1].Number }
	bob, carol, alice := id(MaintainerEmail), id(ContributorEmail), id(AdminEmail)

	closed, err := st.CreateGroomingSession(ctx, orgID, app.ID, bob, "Sprint 2 grooming")
	if err != nil {
		return err
	}
	if _, err := st.AddGroomingTickets(ctx, orgID, closed.ID, app.ID, []int64{num(9), num(10), num(11), num(13)}); err != nil {
		return err
	}
	if _, err := st.StartGroomingSession(ctx, orgID, closed.ID); err != nil {
		return err
	}
	vote := func(sessionID int64, n int, who int64, card int) error {
		c := &card
		if card == 0 {
			c = nil // "?"
		}
		return st.VoteGrooming(ctx, orgID, sessionID, app.ID, num(n), who, c)
	}
	// Each step: open the ticket, everyone votes, reveal, and either accept or go again.
	for _, r := range []struct {
		n      int
		rounds [][3]int // Alice, Bob, Carol (0 is "?")
		accept int      // 0 skips
	}{
		{9, [][3]int{{5, 8, 13}, {8, 8, 5}}, 8}, // no consensus, so a second round
		{10, [][3]int{{13, 8, 13}}, 13},
		{11, [][3]int{{3, 3, 3}}, 3},
		{13, [][3]int{{0, 3, 8}}, 0}, // too vague to estimate: skipped
	} {
		if err := st.OpenGroomingTicket(ctx, orgID, closed.ID, app.ID, num(r.n)); err != nil {
			return err
		}
		for i, round := range r.rounds {
			if i > 0 {
				if err := st.RevoteGrooming(ctx, orgID, closed.ID, app.ID, num(r.n)); err != nil {
					return err
				}
			}
			for j, who := range []int64{alice, bob, carol} {
				if err := vote(closed.ID, r.n, who, round[j]); err != nil {
					return err
				}
			}
			if err := st.RevealGrooming(ctx, orgID, closed.ID, app.ID, num(r.n)); err != nil {
				return err
			}
		}
		if r.accept == 0 {
			err = st.SkipGrooming(ctx, orgID, closed.ID, app.ID, num(r.n))
		} else {
			err = st.AcceptGrooming(ctx, orgID, closed.ID, app.ID, num(r.n), bob, r.accept)
		}
		if err != nil {
			return err
		}
	}
	if _, err := st.CloseGroomingSession(ctx, orgID, closed.ID); err != nil {
		return err
	}

	next, err := st.CreateGroomingSession(ctx, orgID, app.ID, bob, "Backlog grooming")
	if err != nil {
		return err
	}
	_, err = st.AddGroomingTickets(ctx, orgID, next.ID, app.ID, []int64{num(13), num(17), num(12), num(15)})
	return err
}

func ptr[T any](v T) *T { return &v }
