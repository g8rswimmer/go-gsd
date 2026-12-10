package metrics

import (
	"sort"
	"time"
)

// This file holds the numbers a sprint retrospective looks at. Like the rest of
// the package it is pure: the store loads each ticket's place in the sprint and
// its history, and these functions turn them into figures.
//
// Definitions (the retro screen shows the same words):
//   - Committed: in the sprint when it started; points are those at the start.
//   - Added: joined after the start and not removed.
//   - Removed: left after the start. Removed work is neither completed nor carried.
//   - Say/do ratio: points at the start of committed tickets that were completed,
//     over the committed points.
//   - Carry-over rate: points not completed (and not removed) over committed plus
//     added points.
//   - Scope added %: added points over committed points.
//
// Unestimated tickets count as zero points in every ratio and are listed.

// SprintTicket is one ticket's place in a sprint, with its history.
type SprintTicket struct {
	Ticket    Ticket
	Committed bool
	AddedAt   *time.Time
	RemovedAt *time.Time
	// StartPoints is the estimate frozen when the sprint began (or when the
	// ticket was added).
	StartPoints *int
	// Points is what the ticket counts for now: frozen at close for a closed
	// sprint, the live estimate for a running one.
	Points    *int
	Completed bool
	// Carried is how many times the ticket has been moved on at the end of a
	// sprint; Destination is where this sprint's end sent it ("" if unknown).
	Carried     int
	Destination string
}

func (t SprintTicket) removed() bool { return t.RemovedAt != nil }

// counted is the points a ticket counts for in totals: zero if unestimated. An
// added ticket falls back to the estimate it had when it joined.
func (t SprintTicket) counted() int {
	switch {
	case t.Points != nil:
		return *t.Points
	case !t.Committed && t.StartPoints != nil:
		return *t.StartPoints
	}
	return 0
}

// removedPoints is what a removed ticket was worth: its last estimate, else the
// one it joined with.
func (t SprintTicket) removedPoints() int {
	if t.Points != nil {
		return *t.Points
	}
	return pts(t.StartPoints)
}

func pts(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// Amount is a number of tickets and their points.
type Amount struct {
	Count  int `json:"count"`
	Points int `json:"points"`
}

func (a *Amount) add(points int) {
	a.Count++
	a.Points += points
}

// Figures are the totals of one sprint. They are all the ratios need, so the
// trend over past sprints can be built from a single query per sprint.
type Figures struct {
	Committed Amount `json:"committed"`
	// DeliveredCommitted counts committed tickets that completed, at their
	// points at the start of the sprint.
	DeliveredCommitted Amount `json:"delivered_committed"`
	Added              Amount `json:"added"`
	Removed            Amount `json:"removed"`
	Completed          Amount `json:"completed"`
	NotCompleted       Amount `json:"not_completed"`
}

// Ratio is a figure that may not exist (nothing was committed).
type Ratio struct {
	Points *float64 `json:"points"`
	Count  *float64 `json:"count"`
}

func ratio(num, den int) *float64 {
	if den <= 0 {
		return nil
	}
	v := round2(float64(num) / float64(den))
	return &v
}

// SayDo is delivered commitments over commitments.
func (f Figures) SayDo() Ratio {
	return Ratio{Points: ratio(f.DeliveredCommitted.Points, f.Committed.Points), Count: ratio(f.DeliveredCommitted.Count, f.Committed.Count)}
}

// CarryOver is unfinished work over committed plus added.
func (f Figures) CarryOver() Ratio {
	return Ratio{
		Points: ratio(f.NotCompleted.Points, f.Committed.Points+f.Added.Points),
		Count:  ratio(f.NotCompleted.Count, f.Committed.Count+f.Added.Count),
	}
}

// ScopeAdded is added work over the commitment.
func (f Figures) ScopeAdded() Ratio {
	return Ratio{Points: ratio(f.Added.Points, f.Committed.Points), Count: ratio(f.Added.Count, f.Committed.Count)}
}

// SprintFigures totals a sprint's tickets.
func SprintFigures(ts []SprintTicket) Figures {
	var f Figures
	for _, t := range ts {
		if t.Committed {
			f.Committed.add(pts(t.StartPoints))
		}
		switch {
		case t.removed():
			f.Removed.add(t.removedPoints())
			continue
		case t.Completed:
			f.Completed.add(t.counted())
			if t.Committed {
				f.DeliveredCommitted.add(pts(t.StartPoints))
			}
		default:
			f.NotCompleted.add(t.counted())
		}
		if !t.Committed {
			f.Added.add(t.counted())
		}
	}
	return f
}

// ScopeDay is the work that joined or left a sprint on one day.
type ScopeDay struct {
	Date          string `json:"date"`
	Added         int    `json:"added"`
	AddedPoints   int    `json:"added_points"`
	Removed       int    `json:"removed"`
	RemovedPoints int    `json:"removed_points"`
}

// Scope is how the plan moved during the sprint.
type Scope struct {
	Added   Amount `json:"added"`
	Removed Amount `json:"removed"`
	// NetReestimate is the change in points of committed tickets that stayed.
	NetReestimate int `json:"net_reestimate"`
	// AddedPercent is added points over committed points; absent with no commitment.
	AddedPercent *float64   `json:"added_percent"`
	Timeline     []ScopeDay `json:"timeline"`
}

// ScopeChange summarises the scope movement and when it happened. The added
// figure is everything that joined after the start, including work that was
// later removed, so a flurry of changes is visible.
func ScopeChange(ts []SprintTicket) Scope {
	out := Scope{Timeline: []ScopeDay{}}
	days := map[string]*ScopeDay{}
	on := func(at time.Time) *ScopeDay {
		k := Day(at).Format(DateLayout)
		if days[k] == nil {
			days[k] = &ScopeDay{Date: k}
		}
		return days[k]
	}
	committed := 0
	for _, t := range ts {
		if t.Committed {
			committed += pts(t.StartPoints)
			if !t.removed() {
				out.NetReestimate += t.counted() - pts(t.StartPoints)
			}
		}
		p := t.counted()
		if t.removed() {
			p = t.removedPoints()
		}
		if !t.Committed && t.AddedAt != nil {
			out.Added.add(p)
			d := on(*t.AddedAt)
			d.Added++
			d.AddedPoints += p
		}
		if t.removed() {
			out.Removed.add(p)
			d := on(*t.RemovedAt)
			d.Removed++
			d.RemovedPoints += p
		}
	}
	out.AddedPercent = ratio(out.Added.Points, committed)
	for _, d := range days {
		out.Timeline = append(out.Timeline, *d)
	}
	sort.Slice(out.Timeline, func(i, j int) bool { return out.Timeline[i].Date < out.Timeline[j].Date })
	return out
}

// LaneRow is the time the sprint's tickets spent in one status.
type LaneRow struct {
	StatusTime
	// Share is this status's part of all the time in the sprint, 0 to 1.
	Share float64 `json:"share"`
}

// SprintWindowOf is the range of days the sprint covers and the instant its
// numbers end at: the close for a closed sprint, now for a running one.
func SprintWindowOf(w SprintWindow, now time.Time) (Range, time.Time) {
	end := now
	if w.ClosedAt != nil {
		end = *w.ClosedAt
	}
	if end.Before(w.StartedAt) {
		end = w.StartedAt
	}
	return Range{From: Day(w.StartedAt), To: Day(end)}, end
}

// SprintInput builds the report input over a sprint's tickets for the existing
// flow computations. Removed tickets are left out: their time after leaving is
// not the sprint's.
func SprintInput(ts []SprintTicket, statuses map[int64]Status, cycle map[int64]bool, end time.Time) Input {
	in := Input{Statuses: statuses, CycleStatus: cycle, Now: end, Tickets: make([]Ticket, 0, len(ts))}
	for _, t := range ts {
		if !t.removed() {
			in.Tickets = append(in.Tickets, t.Ticket)
		}
	}
	return in
}

// TimeInLane is the existing time-in-status computation over only the sprint's
// tickets and the sprint's days, with each status's share of the time.
func TimeInLane(in Input, r Range) []LaneRow {
	rows := TimeInStatus(in, r)
	var total float64
	for _, s := range rows {
		total += s.TotalDays
	}
	out := make([]LaneRow, len(rows))
	for i, s := range rows {
		out[i] = LaneRow{StatusTime: s}
		if total > 0 {
			out[i].Share = round2(s.TotalDays / total)
		}
	}
	return out
}

const slowestShown = 5

// Cycle is the cycle time of the tickets that finished during the sprint.
type Cycle struct {
	Summary  Summary  `json:"summary"`
	Slowest  []Sample `json:"slowest"`
	Excluded int      `json:"excluded"`
}

// SprintCycle measures cycle time over the tickets resolved in the range and
// keeps the slowest few. Excluded counts those that never entered a cycle status.
func SprintCycle(in Input, r Range) Cycle {
	d := CycleTimes(in, r)
	slow := append([]Sample(nil), d.Samples...)
	sort.SliceStable(slow, func(i, j int) bool {
		if slow[i].Days != slow[j].Days {
			return slow[i].Days > slow[j].Days
		}
		return slow[i].Key < slow[j].Key
	})
	if len(slow) > slowestShown {
		slow = slow[:slowestShown]
	}
	// Samples carry rolling statistics for the control chart; here they only
	// need to say what was slow.
	for i := range slow {
		slow[i].Average, slow[i].Lower, slow[i].Upper = 0, 0, 0
	}
	return Cycle{Summary: d.Summary, Slowest: slow, Excluded: d.Excluded}
}

// PersonLoad is what one person finished and still has open in the sprint.
type PersonLoad struct {
	AssigneeID  *int64 `json:"assignee_id"`
	Name        string `json:"name"`
	DoneCount   int    `json:"done_count"`
	DonePoints  int    `json:"done_points"`
	OpenCount   int    `json:"open_count"`
	OpenPoints  int    `json:"open_points"`
	Unestimated int    `json:"unestimated"`
}

// SprintWorkload spreads the sprint's work (removed tickets excluded) over the
// people holding it, to show imbalance.
func SprintWorkload(ts []SprintTicket) []PersonLoad {
	by := map[int64]*PersonLoad{}
	var unassigned *PersonLoad
	for _, t := range ts {
		if t.removed() {
			continue
		}
		var row *PersonLoad
		if t.Ticket.AssigneeID == nil {
			if unassigned == nil {
				unassigned = &PersonLoad{Name: "Unassigned"}
			}
			row = unassigned
		} else {
			row = by[*t.Ticket.AssigneeID]
			if row == nil {
				id := *t.Ticket.AssigneeID
				row = &PersonLoad{AssigneeID: &id, Name: t.Ticket.Assignee}
				by[id] = row
			}
		}
		if t.Points == nil && t.StartPoints == nil {
			row.Unestimated++
		}
		if t.Completed {
			row.DoneCount++
			row.DonePoints += t.counted()
		} else {
			row.OpenCount++
			row.OpenPoints += t.counted()
		}
	}
	out := []PersonLoad{}
	for _, r := range by {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].DonePoints+out[i].OpenPoints, out[j].DonePoints+out[j].OpenPoints
		if a != b {
			return a > b
		}
		return out[i].Name < out[j].Name
	})
	if unassigned != nil {
		out = append(out, *unassigned)
	}
	return out
}

// TypeShare is finished work of one type.
type TypeShare struct {
	Type   string `json:"type"`
	Count  int    `json:"count"`
	Points int    `json:"points"`
}

// Mix is what kind of work the sprint finished.
type Mix struct {
	Done []TypeShare `json:"done"`
	// BugsCreated counts bugs in the sprint that were reported after it began.
	BugsCreated int `json:"bugs_created"`
	BugsDone    int `json:"bugs_done"`
}

// WorkMix groups the finished work by type and counts the bugs that arrived
// during the sprint.
func WorkMix(ts []SprintTicket, started time.Time) Mix {
	by := map[string]*TypeShare{}
	out := Mix{Done: []TypeShare{}}
	for _, t := range ts {
		if t.removed() {
			continue
		}
		if t.Ticket.Type == "bug" && !t.Ticket.CreatedAt.Before(started) {
			out.BugsCreated++
		}
		if !t.Completed {
			continue
		}
		if t.Ticket.Type == "bug" {
			out.BugsDone++
		}
		s := by[t.Ticket.Type]
		if s == nil {
			s = &TypeShare{Type: t.Ticket.Type}
			by[t.Ticket.Type] = s
		}
		s.Count++
		s.Points += t.counted()
	}
	for _, s := range by {
		out.Done = append(out.Done, *s)
	}
	sort.Slice(out.Done, func(i, j int) bool {
		if out.Done[i].Count != out.Done[j].Count {
			return out.Done[i].Count > out.Done[j].Count
		}
		return out.Done[i].Type < out.Done[j].Type
	})
	return out
}

// TicketRow is one line of the sprint's ticket lists.
type TicketRow struct {
	Key            string `json:"key"`
	Title          string `json:"title"`
	Type           string `json:"type"`
	Status         string `json:"status"`
	StatusCategory string `json:"status_category"`
	Assignee       string `json:"assignee"`
	Points         *int   `json:"points"`
	// Group is committed, added, or removed.
	Group     string     `json:"group"`
	Completed bool       `json:"completed"`
	AddedAt   *time.Time `json:"added_at"`
	RemovedAt *time.Time `json:"removed_at"`
	// DaysInStatus is how long an unfinished ticket has sat where it is.
	DaysInStatus *float64 `json:"days_in_status"`
	Carried      int      `json:"carried"`
	Destination  string   `json:"destination"`
}

// TicketRows lists the sprint's tickets in a stable order: unfinished first
// within each group, then by key.
func TicketRows(ts []SprintTicket, statuses map[int64]Status, end time.Time) []TicketRow {
	out := make([]TicketRow, 0, len(ts))
	for _, t := range ts {
		st := statuses[t.Ticket.StatusID]
		row := TicketRow{
			Key: t.Ticket.Key, Title: t.Ticket.Title, Type: t.Ticket.Type,
			Status: st.Name, StatusCategory: st.Category, Assignee: t.Ticket.Assignee,
			Points: t.Points, Group: "committed", Completed: t.Completed && !t.removed(),
			AddedAt: t.AddedAt, RemovedAt: t.RemovedAt, Carried: t.Carried, Destination: t.Destination,
		}
		if row.Points == nil && !t.Committed {
			row.Points = t.StartPoints
		}
		switch {
		case t.removed():
			row.Group = "removed"
		case !t.Committed:
			row.Group = "added"
		}
		if !row.Completed && !t.removed() {
			since := t.Ticket.CreatedAt
			if n := len(t.Ticket.Moves); n > 0 {
				since = t.Ticket.Moves[n-1].At
			}
			d := round2(daysOf(end.Sub(since)))
			if d < 0 {
				d = 0
			}
			row.DaysInStatus = &d
		}
		out = append(out, row)
	}
	order := map[string]int{"committed": 0, "added": 1, "removed": 2}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if order[a.Group] != order[b.Group] {
			return order[a.Group] < order[b.Group]
		}
		if a.Completed != b.Completed {
			return !a.Completed
		}
		return a.Key < b.Key
	})
	return out
}

// Unestimated lists the keys of tickets that count as zero points, so the gap
// is visible.
func Unestimated(ts []SprintTicket) []string {
	out := []string{}
	for _, t := range ts {
		if !t.removed() && t.Points == nil && t.StartPoints == nil {
			out = append(out, t.Ticket.Key)
		}
	}
	sort.Strings(out)
	return out
}

// PastSprint is a closed sprint's totals, for the trend.
type PastSprint struct {
	ID          int64
	Name        string
	CompletedAt time.Time
	Figures     Figures
}

// TrendRow is one closed sprint in the trend, oldest first.
type TrendRow struct {
	SprintID   int64    `json:"sprint_id"`
	Name       string   `json:"name"`
	SayDo      *float64 `json:"say_do"`
	CarryOver  *float64 `json:"carry_over"`
	ScopeAdded *float64 `json:"scope_added"`
	Velocity   int      `json:"velocity"`
}

// TrendSprints is how many closed sprints the trend shows.
const TrendSprints = 6

// Trend reads a sprint against its own history: the last TrendSprints closed
// sprints that ended no later than upTo (the zero time means no limit).
func Trend(past []PastSprint, upTo time.Time) []TrendRow {
	sorted := append([]PastSprint(nil), past...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].CompletedAt.Before(sorted[j].CompletedAt) })
	rows := []TrendRow{}
	for _, p := range sorted {
		if !upTo.IsZero() && p.CompletedAt.After(upTo) {
			continue
		}
		rows = append(rows, TrendRow{
			SprintID: p.ID, Name: p.Name,
			SayDo: p.Figures.SayDo().Points, CarryOver: p.Figures.CarryOver().Points, ScopeAdded: p.Figures.ScopeAdded().Points,
			Velocity: p.Figures.Completed.Points,
		})
	}
	if len(rows) > TrendSprints {
		rows = rows[len(rows)-TrendSprints:]
	}
	return rows
}
