package seed

import (
	"context"
	"fmt"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// loadRetroDemo adds the Platform Ops project (OPS): three closed sprints, each
// with a closed retro, and a running fourth with none yet. It is the history the
// retro trends are drawn from, and it is a project of its own so that the other
// demos' numbers (Mobile App's first retro, Payments' reports) do not move.
//
// Over the three retros the team's follow-through improves (actions done late,
// then on time, then still under way), its pulse rises from 3.3 to 4.3, and two
// topics return: slow code reviews (in all three, ending as something to keep) and flaky deploys (first and
// last). Action due dates are kept clear of the reminder window, so no reminders
// are sent for them.
func loadRetroDemo(ctx context.Context, st *store.Store, orgID int64, teamID func(string) *int64, id func(string) int64) error {
	alice, bob, carol := id(AdminEmail), id(MaintainerEmail), id(ContributorEmail)
	proj, err := st.CreateProject(ctx, orgID, "OPS", "Platform Ops", teamID("Platform"), alice, domain.BoardScrum)
	if err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, proj.ID, bob, domain.ProjectMaintainer); err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, proj.ID, carol, domain.ProjectContributor); err != nil {
		return err
	}
	wf, err := st.GetWorkflow(ctx, proj.ID)
	if err != nil {
		return err
	}
	statusID := map[string]int64{}
	for _, s := range wf.Statuses {
		statusID[s.Name] = s.ID
	}
	move := func(number int64, status string, who int64) error {
		for _, step := range pathTo(status) {
			if _, err := st.TransitionTicket(ctx, proj.ID, number, who, statusID[step]); err != nil {
				return fmt.Errorf("move #%d to %q: %w", number, step, err)
			}
		}
		return nil
	}

	today := time.Now().UTC()
	mid := today.Truncate(24 * time.Hour)
	at := func(day, hour int) time.Time { return mid.AddDate(0, 0, day).Add(time.Duration(hour) * time.Hour) }
	date := func(day int) string { return mid.AddDate(0, 0, day).Format("2006-01-02") }

	type sprintSpec struct {
		name, goal string
		start, end int // days from today
		tickets    []struct {
			title  string
			points int
			done   bool
		}
	}
	ticket := func(title string, points int, done bool) struct {
		title  string
		points int
		done   bool
	} {
		return struct {
			title  string
			points int
			done   bool
		}{title, points, done}
	}
	specs := []sprintSpec{
		{"Sprint 1", "Stabilise the deploy pipeline", -45, -31, nil},
		{"Sprint 2", "Faster feedback on changes", -30, -16, nil},
		{"Sprint 3", "On-call that lets people sleep", -15, -2, nil},
	}
	specs[0].tickets = append(specs[0].tickets, ticket("Pin base images", 3, true), ticket("Cache the build", 5, true), ticket("Roll back script", 5, true), ticket("Canary deploys", 8, false))
	specs[1].tickets = append(specs[1].tickets, ticket("Review dashboard", 3, true), ticket("Lint in pre-commit", 2, true), ticket("Staging parity", 8, true), ticket("Flaky test quarantine", 5, false))
	specs[2].tickets = append(specs[2].tickets, ticket("Alert runbooks", 5, true), ticket("Pager rotation tool", 5, true), ticket("Noisy alert cleanup", 3, true), ticket("Incident template", 2, true))

	// What each retro said. A card with repeat set repeats the card at that
	// (retro, card) position of an earlier retro.
	type cardSpec struct {
		by     int64
		column string
		body   string
		repeat *[2]int // retro index, card index
		dots   map[int64]int
	}
	type actionSpec struct {
		title    string
		owner    int64
		due      int
		done     bool
		fromCard int // index of the card it came from, or -1
	}
	type retroSpec struct {
		goal    string
		note    string
		cards   []cardSpec
		pulse   [3]int // Alice, Bob, Carol
		actions []actionSpec
	}
	retros := []retroSpec{
		{"partly", "Deploys are steadier; canary slipped to the next sprint.",
			[]cardSpec{
				{alice, "keep", "Pinning the base images", nil, map[int64]int{bob: 1}},
				{bob, "stop", "Code reviews wait too long", nil, map[int64]int{alice: 2, bob: 2, carol: 2}},
				{carol, "stop", "Deploys that fail for no reason", nil, map[int64]int{alice: 1, carol: 1}},
				{carol, "start", "A rollback drill each sprint", nil, nil},
			},
			[3]int{3, 3, 4},
			[]actionSpec{
				{"Agree a one-day review target", bob, 7, true, 1},
				{"Write down the rollback steps", carol, -10, true, 3},
				{"Find the cause of the failing deploys", alice, 25, false, 2},
			}},
		{"met", "Feedback is faster and the staging parity work landed.",
			[]cardSpec{
				{alice, "keep", "The review dashboard", nil, map[int64]int{bob: 1}},
				{bob, "stop", "Reviews still sit for days", &[2]int{0, 1}, map[int64]int{alice: 2, bob: 1, carol: 3}},
				{carol, "keep", "Pairing on hard tickets", nil, map[int64]int{alice: 1}},
				{alice, "start", "Rotate who reviews first", nil, map[int64]int{bob: 1}},
			},
			[3]int{4, 3, 4},
			[]actionSpec{
				{"Add a review rota", bob, 6, true, 3},
				{"Show review age on the dashboard", carol, 5, true, 1},
				{"Quarantine the flaky tests", alice, 30, false, -1},
			}},
		{"met", "On-call is quieter. Reviews are faster but deploys still flake.",
			[]cardSpec{
				{alice, "keep", "The review rota is working", &[2]int{1, 1}, nil},
				{carol, "keep", "Pairing on hard tickets", &[2]int{1, 2}, map[int64]int{bob: 1}},
				{bob, "stop", "Deploys that fail for no reason, again", &[2]int{0, 2}, map[int64]int{alice: 2, bob: 2, carol: 2}},
				{carol, "start", "Alert only on what a person must act on", nil, map[int64]int{alice: 1, carol: 1}},
			},
			[3]int{4, 4, 5},
			[]actionSpec{
				{"Make deploys retry once, then page", bob, 12, false, 2},
				{"Delete alerts nobody acts on", carol, 20, false, 3},
			}},
	}

	cardIDs := make([][]int64, len(retros)) // card ids written, per retro
	for i, sp := range specs {
		sprint, err := st.CreateSprint(ctx, orgID, proj.ID, sp.name, sp.goal, nil, nil)
		if err != nil {
			return err
		}
		var made []domain.Ticket
		for _, t := range sp.tickets {
			p := t.points
			tk, err := st.CreateTicket(ctx, store.CreateTicketInput{
				OrgID: orgID, ProjectID: proj.ID, ActorID: alice, Type: domain.TypeStory, Title: t.title, Priority: domain.PriorityMedium, Points: &p,
			})
			if err != nil {
				return err
			}
			if _, err := st.RankTicket(ctx, orgID, proj.ID, tk.Number, bob, store.RankInput{SprintSet: true, SprintID: &sprint.ID}); err != nil {
				return err
			}
			made = append(made, tk)
		}
		if _, err := st.StartSprint(ctx, orgID, sprint.ID, ptr(date(sp.start)), ptr(date(sp.end))); err != nil {
			return err
		}
		for j, t := range sp.tickets {
			if t.done {
				if err := move(made[j].Number, "Done", carol); err != nil {
					return err
				}
			}
		}
		if _, err := st.CompleteSprint(ctx, orgID, sprint.ID, bob, store.CompleteDest{Kind: store.DestBacklog}); err != nil {
			return err
		}
		done := at(sp.end, 16)
		if err := st.StampSprint(ctx, sprint.ID, store.SprintStamp{StartedAt: at(sp.start, 8), EndsOn: mid.AddDate(0, 0, sp.end), CompletedAt: &done}); err != nil {
			return err
		}
		for j := range sp.tickets {
			if err := st.SpreadTicketHistory(ctx, proj.ID, made[j].Number, at(sp.end-1, 9), 2*24*time.Hour); err != nil {
				return err
			}
		}

		// The retro of that sprint, written and closed.
		rs := retros[i]
		retro, err := st.CreateRetro(ctx, orgID, sprint.ID, bob)
		if err != nil {
			return err
		}
		for _, c := range rs.cards {
			cid, err := st.AddRetroCard(ctx, orgID, retro.ID, c.by, c.column, c.body)
			if err != nil {
				return err
			}
			cardIDs[i] = append(cardIDs[i], cid)
		}
		for who, score := range map[int64]int{alice: rs.pulse[0], bob: rs.pulse[1], carol: rs.pulse[2]} {
			s := score
			if err := st.SetRetroPulse(ctx, orgID, retro.ID, who, &s); err != nil {
				return err
			}
		}
		if err := st.RevealRetro(ctx, orgID, retro.ID); err != nil {
			return err
		}
		for j, c := range rs.cards {
			if c.repeat != nil {
				of := cardIDs[c.repeat[0]][c.repeat[1]]
				if err := st.SetRetroCardRepeat(ctx, orgID, retro.ID, cardIDs[i][j], c.by, false, &of); err != nil {
					return err
				}
			}
			for who, dots := range c.dots {
				if err := st.SetRetroDots(ctx, orgID, retro.ID, cardIDs[i][j], who, dots); err != nil {
					return err
				}
			}
		}
		if _, err := st.SetRetroGoal(ctx, orgID, retro.ID, &rs.goal, rs.note); err != nil {
			return err
		}
		for _, a := range rs.actions {
			in := store.RetroActionInput{ActorID: bob, Title: a.title, Type: domain.TypeTask, AssigneeID: a.owner, DueDate: ptr(date(a.due))}
			if a.fromCard >= 0 {
				in.CardID = &cardIDs[i][a.fromCard]
			}
			if err := st.AddRetroAction(ctx, orgID, retro.ID, in, today); err != nil {
				return err
			}
		}
		acts, err := st.RetroActions(ctx, orgID, retro.ID, today)
		if err != nil {
			return err
		}
		for j, a := range rs.actions {
			if !a.done {
				continue
			}
			_, number, err := domain.ParseTicketKey(acts[j].Key)
			if err != nil {
				return err
			}
			if err := move(number, "Done", a.owner); err != nil {
				return err
			}
		}
		if err := st.CloseRetro(ctx, orgID, retro.ID, today); err != nil {
			return err
		}
	}

	// A fourth sprint is running, with no retro yet: the demo starts one.
	s4, err := st.CreateSprint(ctx, orgID, proj.ID, "Sprint 4", "Keep the pager quiet", ptr(date(-3)), ptr(date(10)))
	if err != nil {
		return err
	}
	for _, t := range []struct {
		title  string
		points int
	}{{"Deploy retry policy", 5}, {"Alert audit", 3}, {"Postmortem template", 2}} {
		p := t.points
		tk, err := st.CreateTicket(ctx, store.CreateTicketInput{
			OrgID: orgID, ProjectID: proj.ID, ActorID: alice, Type: domain.TypeStory, Title: t.title, Priority: domain.PriorityMedium, Points: &p,
		})
		if err != nil {
			return err
		}
		if _, err := st.RankTicket(ctx, orgID, proj.ID, tk.Number, bob, store.RankInput{SprintSet: true, SprintID: &s4.ID}); err != nil {
			return err
		}
	}
	_, err = st.StartSprint(ctx, orgID, s4.ID, ptr(date(-3)), ptr(date(10)))
	return err
}
