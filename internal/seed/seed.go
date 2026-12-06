// Package seed loads the demo dataset used by `gsd seed` and the demo stack.
// It is cumulative across phases and idempotent: if the demo data is already
// present, it does nothing.
package seed

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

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

type ticketSpec struct {
	typ      domain.TicketType
	title    string
	desc     string
	priority domain.Priority
	assignee string // email
	reporter string // email
	points   *int
	labels   []string
	parent   int    // 1-based index into the project's earlier tickets; 0 for none
	status   string // target status name
	comment  string // optional comment from the assignee
}

func pts(n int) *int { return &n }

var gsdTickets = []ticketSpec{
	{typ: domain.TypeEpic, title: "MVP: tickets, boards, and metrics", desc: "Everything needed for the first release.",
		priority: domain.PriorityHigh, reporter: AdminEmail, labels: []string{"mvp"}, status: "In Progress"},
	{typ: domain.TypeStory, title: "Users can log in and out", desc: "Email and password login with a session cookie.",
		priority: domain.PriorityHigh, assignee: ContributorEmail, reporter: AdminEmail, points: pts(5), labels: []string{"auth"},
		parent: 1, status: "Done", comment: "Shipped with argon2id password hashing."},
	{typ: domain.TypeStory, title: "Create and edit tickets", desc: "Title, description, type, priority, assignee, points, and labels.",
		priority: domain.PriorityHigh, assignee: MaintainerEmail, reporter: AdminEmail, points: pts(8), labels: []string{"tickets"},
		parent: 1, status: "Code Review", comment: "PR is up; waiting on review."},
	{typ: domain.TypeSubtask, title: "Ticket history view", desc: "Show every change with who and when.",
		priority: domain.PriorityMedium, assignee: MaintainerEmail, reporter: MaintainerEmail, points: pts(3), labels: []string{"tickets"},
		parent: 3, status: "In Progress"},
	{typ: domain.TypeSubtask, title: "Comment thread on tickets", desc: "",
		priority: domain.PriorityMedium, assignee: ContributorEmail, reporter: MaintainerEmail, points: pts(2), labels: []string{"tickets"},
		parent: 3, status: "To Do"},
	{typ: domain.TypeStory, title: "Per-project permissions", desc: "Contributors, maintainers, and project admins; everyone else can view.",
		priority: domain.PriorityHighest, assignee: AdminEmail, reporter: AdminEmail, points: pts(5), labels: []string{"auth"},
		parent: 1, status: "QA/Testing", comment: "Ready for QA."},
	{typ: domain.TypeBug, title: "Session cookie not cleared on logout in Safari", desc: "Reproduces on Safari 17.",
		priority: domain.PriorityHigh, assignee: ContributorEmail, reporter: ViewerEmail, labels: []string{"auth", "browser"}, status: "To Do"},
	{typ: domain.TypeTask, title: "Write the operator guide", desc: "Install, configure, upgrade, and back up.",
		priority: domain.PriorityLow, reporter: AdminEmail, labels: []string{"docs"}, status: "Backlog"},
	{typ: domain.TypeTask, title: "Pick a charting library", desc: "Needed for the metrics pages.",
		priority: domain.PriorityMedium, reporter: MaintainerEmail, points: pts(1), labels: []string{"metrics"}, status: "Backlog"},
}

var webTickets = []ticketSpec{
	{typ: domain.TypeStory, title: "New landing page", desc: "Hero, features, and a sign-up link.",
		priority: domain.PriorityMedium, assignee: MaintainerEmail, reporter: MaintainerEmail, points: pts(5), labels: []string{"design"}, status: "In Progress"},
	{typ: domain.TypeBug, title: "Footer links return 404", desc: "",
		priority: domain.PriorityHigh, assignee: ContributorEmail, reporter: ViewerEmail, labels: []string{"content"}, status: "Code Review"},
	{typ: domain.TypeTask, title: "Add analytics", desc: "",
		priority: domain.PriorityLow, reporter: MaintainerEmail, status: "Backlog"},
	{typ: domain.TypeTask, title: "Update team photos", desc: "",
		priority: domain.PriorityLowest, assignee: ContributorEmail, reporter: MaintainerEmail, labels: []string{"content"}, status: "Done"},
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

	team, err := st.CreateTeam(ctx, orgID, "Platform")
	if err != nil && !errors.Is(err, store.ErrConflict) {
		return err
	}
	if err == nil {
		for _, e := range []string{AdminEmail, MaintainerEmail, ContributorEmail} {
			if err := st.AddTeamMember(ctx, orgID, team.ID, id(e)); err != nil {
				return err
			}
		}
	}

	var teamID *int64
	if team.ID != 0 {
		teamID = &team.ID
	}
	gsd, err := st.CreateProject(ctx, orgID, "GSD", "Get Shit Done", teamID, id(AdminEmail))
	if err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, gsd.ID, id(MaintainerEmail), domain.ProjectMaintainer); err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, gsd.ID, id(ContributorEmail), domain.ProjectContributor); err != nil {
		return err
	}
	web, err := st.CreateProject(ctx, orgID, "WEB", "Website", nil, id(MaintainerEmail))
	if err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, web.ID, id(ContributorEmail), domain.ProjectContributor); err != nil {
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
	logger.Info("demo data loaded", "users", len(users), "projects", 2, "password", DemoPassword)
	return nil
}

func loadTickets(ctx context.Context, st *store.Store, orgID int64, p domain.Project, specs []ticketSpec, id func(string) int64) error {
	statuses, err := st.ListStatuses(ctx, p.ID)
	if err != nil {
		return err
	}
	statusID := map[string]int64{}
	for _, s := range statuses {
		statusID[s.Name] = s.ID
	}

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
