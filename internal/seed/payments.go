package seed

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// The Payments project (PLT) is the Phase 4 demo: eight weeks of history across
// three closed sprints and one running, with a deliberate bottleneck (work waits
// in Code Review five days on average, against about two in In Progress).
//
// Every number the reports show for it can be worked out from the table below.
// The tests check them against values computed by hand; docs/demos/phase-4.md
// lists the same values. Days are offsets from today (UTC midnight), and every
// move happens at 09:00 UTC.

// pltTicket is one ticket. gaps are the days spent in To Do, In Progress, Code
// Review, and QA/Testing before moving on; a QA gap of 0 skips QA. stop, when
// set, is the status the ticket is still in.
type pltTicket struct {
	n       int // 1-based, in creation order after the two epics
	title   string
	typ     domain.TicketType
	points  int // -1 means unestimated
	sprint  int // the sprint it was planned into; 0 for the backlog
	created int
	gaps    [4]int
	stop    string
}

var pltTickets = []pltTicket{
	{1, "Payment form validation", domain.TypeStory, 5, 1, -50, [4]int{2, 2, 5, 1}, ""},
	{2, "Saved cards list", domain.TypeStory, 3, 1, -50, [4]int{3, 2, 4, 1}, ""},
	{3, "Tokenize card numbers", domain.TypeStory, 5, 1, -49, [4]int{2, 1, 6, 0}, ""},
	{4, "Order summary page", domain.TypeStory, 8, 1, -50, [4]int{4, 3, 5, 1}, ""},
	{5, "Currency formatting bug", domain.TypeBug, 2, 1, -49, [4]int{3, 2, 4, 0}, ""},
	{6, "Receipt email template", domain.TypeTask, 3, 1, -49, [4]int{5, 3, 4, 0}, ""},
	{7, "Refund endpoint", domain.TypeStory, 5, 1, -50, [4]int{6, 5, 9, 0}, ""},
	{8, "Address autocomplete", domain.TypeStory, 3, 1, -49, [4]int{14, 3, 5, 0}, ""},
	{9, "Apple Pay button", domain.TypeStory, 5, 2, -38, [4]int{2, 2, 6, 1}, ""},
	{10, "Declined card messaging", domain.TypeStory, 3, 2, -38, [4]int{3, 1, 5, 0}, ""},
	{11, "Split payments", domain.TypeStory, 8, 2, -37, [4]int{2, 3, 4, 1}, ""},
	{12, "3-D Secure challenge", domain.TypeStory, 5, 2, -37, [4]int{4, 2, 5, 0}, ""},
	{13, "Tax rounding bug", domain.TypeBug, 3, 2, -37, [4]int{4, 4, 4, 0}, ""},
	{14, "Invoice PDF export", domain.TypeStory, 2, 2, -37, [4]int{6, 2, 7, 0}, ""},
	{15, "Wallet balance widget", domain.TypeStory, 5, 3, -26, [4]int{2, 2, 5, 1}, ""},
	{16, "Retry failed charges", domain.TypeStory, 3, 3, -26, [4]int{3, 1, 4, 0}, ""},
	{17, "Webhook signature check", domain.TypeStory, 8, 3, -26, [4]int{3, 2, 6, 1}, ""},
	{18, "Checkout timeout bug", domain.TypeBug, 5, 3, -25, [4]int{4, 3, 5, 0}, ""},
	{19, "Promo code field", domain.TypeStory, 3, 3, -25, [4]int{4, 2, 5, 0}, ""},
	{20, "Subscription upgrade flow", domain.TypeStory, 8, 3, -25, [4]int{6, 4, 6, 0}, ""},
	{21, "Usage-based billing", domain.TypeStory, 3, 3, -25, [4]int{9, 2, 6, 1}, ""},
	{22, "Chargeback dashboard", domain.TypeStory, 5, 4, -14, [4]int{2, 2, 5, 1}, ""},
	{23, "Payout schedule", domain.TypeStory, 3, 4, -14, [4]int{3, 2, 6, 0}, ""},
	{24, "Fee calculator", domain.TypeStory, 3, 4, -13, [4]int{2, 3, 0, 0}, "Code Review"},
	{25, "Dispute evidence upload", domain.TypeStory, 5, 4, -13, [4]int{4, 2, 0, 0}, "Code Review"},
	{26, "Ledger export", domain.TypeTask, 3, 4, -13, [4]int{4, 0, 0, 0}, "In Progress"},
	{27, "Rate limiting on charges", domain.TypeTask, 2, 4, -13, [4]int{0, 0, 0, 0}, "To Do"},
	{28, "Duplicate charge bug", domain.TypeBug, 2, 4, -6, [4]int{1, 1, 0, 0}, "Code Review"},
	{29, "Saved receipts search", domain.TypeStory, 5, 5, -40, [4]int{0, 0, 0, 0}, "To Do"},
	{30, "Multi-currency payouts", domain.TypeStory, 3, 5, -35, [4]int{0, 0, 0, 0}, "To Do"},
	{31, "Tipping at checkout", domain.TypeStory, 8, 0, -30, [4]int{0, 0, 0, 0}, "To Do"},
	{32, "Fix rounding on refunds", domain.TypeBug, 2, 0, -20, [4]int{0, 0, 0, 0}, "To Do"},
	{33, "Gift card support", domain.TypeStory, 5, 0, -15, [4]int{0, 0, 0, 0}, "To Do"},
	{34, "Receipt dark mode", domain.TypeTask, 3, 0, -10, [4]int{0, 0, 0, 0}, "To Do"},
	{35, "Investigate slow checkout", domain.TypeTask, -1, 0, -5, [4]int{0, 0, 0, 0}, "To Do"},
	{36, "Audit payment logs", domain.TypeTask, -1, 0, -3, [4]int{0, 0, 0, 0}, "To Do"},
}

// pltStep is a ticket entering a status on a day.
type pltStep struct {
	status string
	day    int
}

func (t pltTicket) steps() []pltStep {
	out := []pltStep{{"To Do", t.created}}
	add := func(status string, gap int) bool {
		out = append(out, pltStep{status, out[len(out)-1].day + gap})
		return t.stop == status
	}
	if t.stop == "To Do" {
		return out
	}
	if add("In Progress", t.gaps[0]) || add("Code Review", t.gaps[1]) {
		return out
	}
	if t.gaps[3] > 0 {
		if add("QA/Testing", t.gaps[2]) {
			return out
		}
		add("Done", t.gaps[3])
	} else {
		add("Done", t.gaps[2])
	}
	return out
}

// doneDay is the day the ticket finishes, or false if it is still open.
func (t pltTicket) doneDay() (int, bool) {
	s := t.steps()
	if last := s[len(s)-1]; last.status == "Done" {
		return last.day, true
	}
	return 0, false
}

var (
	// Sprints 1-3 are closed and 4 is running; each is two weeks. Sprint 5 is planned.
	pltSprintDays = map[int][2]int{1: {-48, -36}, 2: {-36, -24}, 3: {-24, -12}, 4: {-12, 2}}
	// Tickets whose due date was pushed later.
	pltDeferred = map[int]bool{3: true, 9: true, 14: true, 20: true, 22: true}
	// How far each finished ticket's due date falls from the day it finished.
	pltDuePattern = [8]int{2, 0, -2, 1, -1, 3, 0, -1}
	// Due dates of the tickets still open.
	pltOpenDue = map[int]int{24: -3, 25: 3, 26: 6}
)

func (t pltTicket) assignee() string {
	if t.n > 28 {
		return ""
	}
	return [3]string{MaintainerEmail, ContributorEmail, AdminEmail}[t.n%3]
}

func (t pltTicket) component() string {
	switch {
	case t.n > 28:
		return ""
	case t.n%2 == 1:
		return "Payments API"
	}
	return "Checkout UI"
}

// epic is the 1-based epic a ticket belongs to, or 0.
func (t pltTicket) epic() int {
	switch {
	case t.n > 28:
		return 0
	case t.n%3 == 0:
		return 1
	case t.n%3 == 1:
		return 2
	}
	return 0
}

// finalDue is the due date the ticket ends up with, as a day offset.
func (t pltTicket) finalDue() (int, bool) {
	if d, ok := t.doneDay(); ok {
		if pltDeferred[t.n] {
			return d + 1, true
		}
		return d + pltDuePattern[(t.n-1)%8], true
	}
	d, ok := pltOpenDue[t.n]
	return d, ok
}

// pltEvent is something that happens to a ticket on a day, applied in order.
type pltEvent struct {
	day  int
	rank int // within a day: joining a sprint, then moves, then re-estimates
	t    pltTicket
	kind string // join, move, estimate
	to   string
}

// loadPaymentsDemo builds the PLT project. It must run after the users and
// teams exist.
func loadPaymentsDemo(ctx context.Context, st *store.Store, orgID int64, teamID func(string) *int64, id func(string) int64) error {
	proj, err := st.CreateProject(ctx, orgID, "PLT", "Payments", teamID("Platform"), id(AdminEmail), domain.BoardScrum)
	if err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, proj.ID, id(MaintainerEmail), domain.ProjectMaintainer); err != nil {
		return err
	}
	if err := st.SetProjectMember(ctx, orgID, proj.ID, id(ContributorEmail), domain.ProjectContributor); err != nil {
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
	componentID := map[string]int64{}
	for name, team := range map[string]string{"Payments API": "Platform", "Checkout UI": "Web"} {
		c, err := st.CreateComponent(ctx, orgID, proj.ID, name, teamID(team))
		if err != nil {
			return err
		}
		componentID[name] = c.ID
	}

	midnight := time.Now().UTC().Truncate(24 * time.Hour)
	at := func(day, hour int) time.Time { return midnight.AddDate(0, 0, day).Add(time.Duration(hour) * time.Hour) }
	date := func(day int) string { return midnight.AddDate(0, 0, day).Format("2006-01-02") }

	// The epics come first, so the tickets are PLT-3 onward.
	var epics [2]domain.Ticket
	for i, title := range []string{"Checkout flow", "Payments platform"} {
		if epics[i], err = st.CreateTicket(ctx, store.CreateTicketInput{
			OrgID: orgID, ProjectID: proj.ID, ActorID: id(AdminEmail), Type: domain.TypeEpic, Title: title, Priority: domain.PriorityHigh,
		}); err != nil {
			return err
		}
		if err := st.StampTicket(ctx, proj.ID, epics[i].Number, at(-52, 9), []time.Time{at(-52, 9)}); err != nil {
			return err
		}
	}

	made := map[int]domain.Ticket{}
	for _, t := range pltTickets {
		in := store.CreateTicketInput{
			OrgID: orgID, ProjectID: proj.ID, ActorID: id(AdminEmail),
			Type: t.typ, Title: t.title, Priority: domain.PriorityMedium,
		}
		if t.points >= 0 {
			p := t.points
			if t.n == 24 {
				p = 3 // re-estimated to 5 mid-sprint
			}
			in.Points = &p
		}
		if e := t.epic(); e > 0 {
			k := epics[e-1].Key
			in.ParentKey = &k
		}
		if a := t.assignee(); a != "" {
			v := id(a)
			in.AssigneeID = &v
		}
		if c := t.component(); c != "" {
			v := componentID[c]
			in.ComponentID = &v
		}
		if d, ok := t.finalDue(); ok {
			if pltDeferred[t.n] {
				d -= 3 // it starts out earlier; the due date moves later while the work is under way
			}
			s := date(d)
			in.DueDate = &s
		}
		if made[t.n], err = st.CreateTicket(ctx, in); err != nil {
			return fmt.Errorf("create %q: %w", t.title, err)
		}
	}

	names := []string{"Sprint 1", "Sprint 2", "Sprint 3", "Sprint 4", "Sprint 5"}
	goals := []string{"Take a card payment end to end", "Wallets and 3-D Secure", "Reliability of charges", "Disputes and payouts", ""}
	var sprints [5]domain.Sprint
	for i := range sprints {
		if sprints[i], err = st.CreateSprint(ctx, orgID, proj.ID, names[i], goals[i], nil, nil); err != nil {
			return err
		}
	}

	var events []pltEvent
	for _, t := range pltTickets {
		for _, s := range t.steps()[1:] {
			events = append(events, pltEvent{day: s.day, rank: 1, t: t, kind: "move", to: s.status})
		}
	}
	events = append(events,
		pltEvent{day: -8, rank: 2, t: pltTickets[23], kind: "estimate"}, // PLT-26 grows from 3 to 5 points
		pltEvent{day: -6, rank: 0, t: pltTickets[27], kind: "join"},     // a late bug joins sprint 4
	)
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].day != events[j].day {
			return events[i].day < events[j].day
		}
		return events[i].rank < events[j].rank
	})

	actorFor := func(t pltTicket) int64 {
		if a := t.assignee(); a != "" {
			return id(a)
		}
		return id(AdminEmail)
	}
	applied := 0
	applyThrough := func(day int, sprint domain.Sprint) error {
		for ; applied < len(events) && events[applied].day <= day; applied++ {
			ev := events[applied]
			num := made[ev.t.n].Number
			switch ev.kind {
			case "move":
				if _, err := st.TransitionTicket(ctx, proj.ID, num, actorFor(ev.t), statusID[ev.to]); err != nil {
					return fmt.Errorf("move %s to %q: %w", made[ev.t.n].Key, ev.to, err)
				}
				if ev.to == "In Progress" && pltDeferred[ev.t.n] {
					d, _ := ev.t.finalDue()
					if _, err := st.UpdateTicket(ctx, orgID, proj.ID, num, actorFor(ev.t), store.TicketPatch{
						DueDate: domain.Optional[string]{Set: true, Valid: true, Value: date(d)}}, nil); err != nil {
						return err
					}
				}
			case "estimate":
				if _, err := st.UpdateTicket(ctx, orgID, proj.ID, num, id(MaintainerEmail), store.TicketPatch{
					Points: domain.Optional[int]{Set: true, Valid: true, Value: 5}}, nil); err != nil {
					return err
				}
			case "join":
				if _, err := st.RankTicket(ctx, orgID, proj.ID, num, id(MaintainerEmail), store.RankInput{SprintSet: true, SprintID: &sprint.ID}); err != nil {
					return err
				}
			}
		}
		return nil
	}

	added := map[int64]time.Time{}
	for k := 1; k <= 4; k++ {
		sp := sprints[k-1]
		for _, t := range pltTickets {
			if t.sprint == k && t.n != 28 {
				if _, err := st.RankTicket(ctx, orgID, proj.ID, made[t.n].Number, id(MaintainerEmail), store.RankInput{SprintSet: true, SprintID: &sp.ID}); err != nil {
					return err
				}
			}
		}
		days := pltSprintDays[k]
		if _, err := st.StartSprint(ctx, orgID, sp.ID, ptr(date(days[0])), ptr(date(days[1]))); err != nil {
			return err
		}
		through := days[1]
		if k == 4 {
			through = 0
			added[made[28].ID] = at(-6, 10)
		}
		if err := applyThrough(through, sp); err != nil {
			return err
		}
		stamp := store.SprintStamp{StartedAt: at(days[0], 8), EndsOn: midnight.AddDate(0, 0, days[1])}
		if k < 4 {
			if _, err := st.CompleteSprint(ctx, orgID, sp.ID, id(MaintainerEmail), store.CompleteDest{Kind: store.DestSprint, SprintID: sprints[k].ID}); err != nil {
				return err
			}
			done := at(days[1], 7)
			stamp.CompletedAt = &done
		} else {
			stamp.Added = added
		}
		if err := st.StampSprint(ctx, sp.ID, stamp); err != nil {
			return err
		}
	}
	// Two backlog items are already planned into the next sprint.
	for _, t := range pltTickets {
		if t.sprint == 5 {
			if _, err := st.RankTicket(ctx, orgID, proj.ID, made[t.n].Number, id(MaintainerEmail), store.RankInput{SprintSet: true, SprintID: &sprints[4].ID}); err != nil {
				return err
			}
		}
	}

	// Last, give every ticket its exact timeline: created, then each move at 09:00.
	for _, t := range pltTickets {
		var moves []time.Time
		for _, s := range t.steps() {
			moves = append(moves, at(s.day, 9))
		}
		created := at(t.created, 9)
		if err := st.StampTicket(ctx, proj.ID, made[t.n].Number, created, moves); err != nil {
			return fmt.Errorf("stamp %s: %w", made[t.n].Key, err)
		}
	}
	return nil
}
