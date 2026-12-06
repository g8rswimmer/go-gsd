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

// ticketSpec describes one demo ticket. due is days from today (nil for none);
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
		parent: 1, status: "QA/Testing", comment: "Ready for QA.", component: "API", due: days(-1), age: 3, ticks: 2},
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
		parent: 1, status: "In Progress", component: "API", due: days(-2), age: 5, ticks: 1},
}

var webTickets = []ticketSpec{
	{typ: domain.TypeStory, title: "New landing page", desc: "Hero, features, and a sign-up link.",
		priority: domain.PriorityMedium, assignee: MaintainerEmail, reporter: MaintainerEmail, points: pts(5), labels: []string{"design"},
		status: "In Progress", component: "Marketing site", due: days(4), age: 3},
	{typ: domain.TypeBug, title: "Footer links return 404", desc: "Found while checking the sitemap.",
		priority: domain.PriorityHigh, assignee: ContributorEmail, reporter: ViewerEmail, labels: []string{"content"},
		status: "Code Review", component: "Marketing site", due: days(-1), age: 2},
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

	gsd, err := st.CreateProject(ctx, orgID, "GSD", "Get Shit Done", teamID("Platform"), id(AdminEmail))
	if err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, gsd.ID, id(MaintainerEmail), domain.ProjectMaintainer); err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, gsd.ID, id(ContributorEmail), domain.ProjectContributor); err != nil {
		return err
	}
	web, err := st.CreateProject(ctx, orgID, "WEB", "Website", teamID("Web"), id(MaintainerEmail))
	if err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, web.ID, id(ContributorEmail), domain.ProjectContributor); err != nil {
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

	logger.Info("demo data loaded", "users", len(users), "projects", 2, "password", DemoPassword)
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
			if err := st.ShiftTicketHistory(ctx, p.ID, t.Number, time.Duration(sp.age)*24*time.Hour); err != nil {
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
