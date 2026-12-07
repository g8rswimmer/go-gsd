// Package metrics turns ticket histories into the flow and sprint reports.
//
// Everything here is a pure function of the data it is given: no database, no
// clock (callers pass Now). That keeps each report testable against a small
// hand-computed fixture. The store package loads the histories.
//
// Conventions that hold throughout:
//   - Days are UTC calendar days. A ticket "resolved on Jan 9" was resolved
//     between Jan 9 00:00 and Jan 10 00:00 UTC.
//   - Durations are reported in days (a float rounded to two places).
//   - Epics are containers, not work items, and are left out by the loader.
//   - Buckets are runs of seven days that end on the report's end date, so a
//     given date range always produces the same buckets.
package metrics

import (
	"math"
	"sort"
	"time"
)

const (
	// DateLayout is how dates travel in the API.
	DateLayout = "2006-01-02"
	// MinBottleneckVisits is how many times a status must have been entered
	// before it can be called the bottleneck, so one slow ticket is not one.
	MinBottleneckVisits = 3
	// VelocityWindow is how many sprints the trailing average spans.
	VelocityWindow = 3
	day            = 24 * time.Hour
)

// Status is one workflow status, as the reports need it.
type Status struct {
	ID       int64
	Name     string
	Category string // todo, in_progress, done
	Position int
}

// Move is a ticket entering a status. The first move of a ticket is its creation.
type Move struct {
	At       time.Time
	StatusID int64
}

// PointChange is a change of a ticket's story points.
type PointChange struct {
	At       time.Time
	Old, New *int
}

// Ticket is one ticket with the history the reports replay.
type Ticket struct {
	ID         int64
	Key        string
	Title      string
	Type       string
	Project    string
	TeamID     *int64
	Team       string
	AssigneeID *int64
	Assignee   string
	Points     *int
	Due        *time.Time // a date, at UTC midnight
	CreatedAt  time.Time
	ResolvedAt *time.Time
	StatusID   int64

	Moves        []Move // ascending
	PointChanges []PointChange
}

// Input is everything a report needs to know about the tickets in scope.
type Input struct {
	Tickets  []Ticket
	Statuses map[int64]Status
	// CycleStatus holds the statuses whose first entry starts the cycle-time
	// clock (FR-55), from every board involved.
	CycleStatus map[int64]bool
	Now         time.Time
}

// Range is an inclusive range of UTC days.
type Range struct{ From, To time.Time }

// Day truncates t to its UTC calendar day.
func Day(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (r Range) contains(t time.Time) bool {
	return !t.Before(r.From) && t.Before(r.To.Add(day))
}

// Days is how many calendar days the range spans.
func (r Range) Days() int { return int(r.To.Sub(r.From)/day) + 1 }

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func daysOf(d time.Duration) float64 { return d.Hours() / 24 }

// ---- statistics ----

// Summary describes a set of durations, in days.
type Summary struct {
	Count  int     `json:"count"`
	Mean   float64 `json:"mean"`
	Median float64 `json:"median"`
	P85    float64 `json:"p85"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
	StdDev float64 `json:"std_dev"`
}

func summarize(values []float64) Summary {
	n := len(values)
	if n == 0 {
		return Summary{}
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mean, sd := meanSD(values)
	median := sorted[n/2]
	if n%2 == 0 {
		median = (sorted[n/2-1] + sorted[n/2]) / 2
	}
	// Nearest-rank percentile: the smallest value with at least 85% at or below.
	p85 := sorted[int(math.Ceil(0.85*float64(n)))-1]
	return Summary{
		Count: n, Mean: round2(mean), Median: round2(median), P85: round2(p85),
		Min: round2(sorted[0]), Max: round2(sorted[n-1]), StdDev: round2(sd),
	}
}

// meanSD returns the mean and the population standard deviation.
func meanSD(values []float64) (mean, sd float64) {
	if len(values) == 0 {
		return 0, 0
	}
	for _, v := range values {
		mean += v
	}
	mean /= float64(len(values))
	for _, v := range values {
		sd += (v - mean) * (v - mean)
	}
	return mean, math.Sqrt(sd / float64(len(values)))
}

// Window is the rolling-average window for n items (FR-59): 20% of them, odd,
// at least 5, but never more than the items there are.
func Window(n int) int {
	if n <= 0 {
		return 0
	}
	w := n / 5
	if w < 5 {
		w = 5
	}
	if w%2 == 0 {
		w++
	}
	if w > n {
		w = n
		if w%2 == 0 {
			w--
		}
	}
	return w
}

// ---- cycle time, lead time, control chart ----

// Sample is one resolved ticket's duration, with its rolling statistics.
type Sample struct {
	Key        string    `json:"key"`
	Title      string    `json:"title"`
	Type       string    `json:"type"`
	ResolvedAt time.Time `json:"resolved_at"`
	Days       float64   `json:"days"`
	// Rolling mean and one standard deviation either side, over a window of
	// Window(n) samples centred on this one (shorter at the ends).
	Average float64 `json:"average"`
	Lower   float64 `json:"lower"`
	Upper   float64 `json:"upper"`
}

// Distribution is a set of samples with its summary; it drives the control chart.
type Distribution struct {
	Samples []Sample `json:"samples"`
	Summary Summary  `json:"summary"`
	Window  int      `json:"window"`
	// Excluded counts resolved tickets left out because they never entered a
	// cycle-time status (cycle time only).
	Excluded int `json:"excluded"`
}

func distribution(samples []Sample, excluded int) Distribution {
	sort.SliceStable(samples, func(i, j int) bool {
		if !samples[i].ResolvedAt.Equal(samples[j].ResolvedAt) {
			return samples[i].ResolvedAt.Before(samples[j].ResolvedAt)
		}
		return samples[i].Key < samples[j].Key
	})
	days := make([]float64, len(samples))
	for i, s := range samples {
		days[i] = s.Days
	}
	d := Distribution{Samples: samples, Summary: summarize(days), Window: Window(len(samples)), Excluded: excluded}
	if d.Samples == nil {
		d.Samples = []Sample{}
	}
	radius := d.Window / 2
	for i := range d.Samples {
		lo, hi := max(0, i-radius), min(len(days)-1, i+radius)
		mean, sd := meanSD(days[lo : hi+1])
		d.Samples[i].Days = round2(d.Samples[i].Days)
		d.Samples[i].Average = round2(mean)
		d.Samples[i].Lower = round2(math.Max(0, mean-sd))
		d.Samples[i].Upper = round2(mean + sd)
	}
	return d
}

// CycleStart is when a ticket first entered a cycle-time status.
func (in Input) CycleStart(t Ticket) (time.Time, bool) {
	for _, m := range t.Moves {
		if in.CycleStatus[m.StatusID] {
			return m.At, true
		}
	}
	return time.Time{}, false
}

// CycleTimes measures, for tickets resolved in the range, the time from first
// entering a cycle-time status to being resolved (FR-29, FR-34, FR-55).
func CycleTimes(in Input, r Range) Distribution {
	var samples []Sample
	excluded := 0
	for _, t := range in.Tickets {
		if t.ResolvedAt == nil || !r.contains(*t.ResolvedAt) {
			continue
		}
		start, ok := in.CycleStart(t)
		if !ok {
			excluded++
			continue
		}
		samples = append(samples, sampleOf(t, daysOf(t.ResolvedAt.Sub(start))))
	}
	return distribution(samples, excluded)
}

// LeadTimes measures creation to resolution for tickets resolved in the range
// (FR-30). It is also the "resolution time" report (FR-58).
func LeadTimes(in Input, r Range) Distribution {
	var samples []Sample
	for _, t := range in.Tickets {
		if t.ResolvedAt == nil || !r.contains(*t.ResolvedAt) {
			continue
		}
		samples = append(samples, sampleOf(t, daysOf(t.ResolvedAt.Sub(t.CreatedAt))))
	}
	return distribution(samples, 0)
}

func sampleOf(t Ticket, days float64) Sample {
	return Sample{Key: t.Key, Title: t.Title, Type: t.Type, ResolvedAt: *t.ResolvedAt, Days: days}
}

// ---- buckets: throughput, created vs resolved ----

// Bucket is seven days, start and end inclusive.
type Bucket struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Buckets splits the range into runs of seven days ending on r.To. The first
// bucket may begin before r.From, so every bucket is a full week.
func Buckets(r Range) []Bucket {
	n := (r.Days() + 6) / 7
	out := make([]Bucket, n)
	for i := range out {
		end := r.To.Add(-time.Duration(n-1-i) * 7 * day)
		out[i] = Bucket{Start: end.Add(-6 * day).Format(DateLayout), End: end.Format(DateLayout)}
	}
	return out
}

// bucketIndex finds the bucket holding t, or -1.
func bucketIndex(r Range, t time.Time) int {
	n := (r.Days() + 6) / 7
	first := r.To.Add(-time.Duration(n)*7*day + day) // start of the first bucket
	d := Day(t)
	if d.Before(first) || d.After(r.To) {
		return -1
	}
	return int(d.Sub(first) / (7 * day))
}

// ThroughputBucket is the work finished in one bucket.
type ThroughputBucket struct {
	Bucket
	Count  int `json:"count"`
	Points int `json:"points"`
}

// Throughput counts tickets resolved per bucket (FR-33).
func Throughput(in Input, r Range) []ThroughputBucket {
	bs := Buckets(r)
	out := make([]ThroughputBucket, len(bs))
	for i, b := range bs {
		out[i].Bucket = b
	}
	for _, t := range in.Tickets {
		if t.ResolvedAt == nil {
			continue
		}
		if i := bucketIndex(r, *t.ResolvedAt); i >= 0 {
			out[i].Count++
			if t.Points != nil {
				out[i].Points += *t.Points
			}
		}
	}
	return out
}

// FlowBucket compares tickets created with tickets resolved in one bucket.
type FlowBucket struct {
	Bucket
	Created  int `json:"created"`
	Resolved int `json:"resolved"`
	// Diff is created minus resolved here; Cumulative runs it across buckets.
	Diff       int `json:"diff"`
	Cumulative int `json:"cumulative"`
}

// CreatedVsResolved is the FR-58 report: a growing gap means a growing backlog.
func CreatedVsResolved(in Input, r Range) []FlowBucket {
	bs := Buckets(r)
	out := make([]FlowBucket, len(bs))
	for i, b := range bs {
		out[i].Bucket = b
	}
	for _, t := range in.Tickets {
		if i := bucketIndex(r, t.CreatedAt); i >= 0 {
			out[i].Created++
		}
		if t.ResolvedAt != nil {
			if i := bucketIndex(r, *t.ResolvedAt); i >= 0 {
				out[i].Resolved++
			}
		}
	}
	run := 0
	for i := range out {
		out[i].Diff = out[i].Created - out[i].Resolved
		run += out[i].Diff
		out[i].Cumulative = run
	}
	return out
}

// ---- time in status ----

// StatusTime is how long tickets spent in a status.
type StatusTime struct {
	Status    string  `json:"status"`
	Category  string  `json:"category"`
	Visits    int     `json:"visits"`
	TotalDays float64 `json:"total_days"`
	AvgDays   float64 `json:"avg_days"`
	// Bottleneck marks the in-progress status where work waits longest per visit.
	Bottleneck bool `json:"bottleneck"`
}

// TimeInStatus sums the intervals tickets spent in each status, clipped to the
// range and to now, and flags the bottleneck (FR-32). Statuses are grouped by
// name so projects with the same stage names combine. A ticket still sitting in
// a done status is not "in" it for this purpose.
func TimeInStatus(in Input, r Range) []StatusTime {
	type acc struct {
		name, category string
		position       int
		visits         int
		total          time.Duration
	}
	byName := map[string]*acc{}
	end := minTime(in.Now, r.To.Add(day))
	for _, t := range in.Tickets {
		for i, m := range t.Moves {
			st, ok := in.Statuses[m.StatusID]
			if !ok {
				continue
			}
			last := i == len(t.Moves)-1
			if last && st.Category == "done" {
				continue
			}
			from, to := maxTime(m.At, r.From), end
			if !last {
				to = minTime(t.Moves[i+1].At, end)
			}
			if !to.After(from) {
				continue
			}
			a := byName[st.Name]
			if a == nil {
				a = &acc{name: st.Name, category: st.Category, position: st.Position}
				byName[st.Name] = a
			}
			a.position = min(a.position, st.Position)
			a.visits++
			a.total += to.Sub(from)
		}
	}
	out := make([]StatusTime, 0, len(byName))
	var rows []*acc
	for _, a := range byName {
		rows = append(rows, a)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].position != rows[j].position {
			return rows[i].position < rows[j].position
		}
		return rows[i].name < rows[j].name
	})
	best, bestAvg := -1, 0.0
	for i, a := range rows {
		avg := daysOf(a.total) / float64(a.visits)
		out = append(out, StatusTime{
			Status: a.name, Category: a.category, Visits: a.visits,
			TotalDays: round2(daysOf(a.total)), AvgDays: round2(avg),
		})
		if a.category == "in_progress" && a.visits >= MinBottleneckVisits && avg > bestAvg {
			best, bestAvg = i, avg
		}
	}
	if best >= 0 {
		out[best].Bottleneck = true
	}
	return out
}

// ---- cumulative flow ----

// CFDSeries is the number of tickets in one status on each day.
type CFDSeries struct {
	Status   string `json:"status"`
	Category string `json:"category"`
	Counts   []int  `json:"counts"`
}

// CFD is the cumulative flow diagram (FR-31): how many tickets sat in each
// status at the end of each day. A widening band is a pile-up.
type CFD struct {
	Dates  []string    `json:"dates"`
	Series []CFDSeries `json:"series"`
}

// CumulativeFlow counts tickets per status at the end of every day in the range.
func CumulativeFlow(in Input, r Range) CFD {
	n := r.Days()
	out := CFD{Dates: make([]string, n), Series: []CFDSeries{}}
	for i := range out.Dates {
		out.Dates[i] = r.From.Add(time.Duration(i) * day).Format(DateLayout)
	}
	idx := map[string]int{}
	type meta struct {
		name, category string
		position       int
	}
	var order []meta
	for _, st := range in.Statuses {
		if _, seen := idx[st.Name]; !seen {
			idx[st.Name] = len(order)
			order = append(order, meta{st.Name, st.Category, st.Position})
		} else if o := &order[idx[st.Name]]; st.Position < o.position {
			o.position = st.Position
		}
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].position != order[j].position {
			return order[i].position < order[j].position
		}
		return order[i].name < order[j].name
	})
	for i, o := range order {
		idx[o.name] = i
		out.Series = append(out.Series, CFDSeries{Status: o.name, Category: o.category, Counts: make([]int, n)})
	}
	for _, t := range in.Tickets {
		for d := 0; d < n; d++ {
			end := r.From.Add(time.Duration(d+1) * day)
			if sid, ok := statusAt(t, end); ok {
				if st, known := in.Statuses[sid]; known {
					out.Series[idx[st.Name]].Counts[d]++
				}
			}
		}
	}
	return out
}

// statusAt is the status a ticket was in just before instant at.
func statusAt(t Ticket, at time.Time) (int64, bool) {
	var id int64
	found := false
	for _, m := range t.Moves {
		if !m.At.Before(at) {
			break
		}
		id, found = m.StatusID, true
	}
	return id, found
}

// pointsAt is a ticket's story points just before instant at, replayed from
// its point changes: the latest change before then, else the first change
// after (its old value), else the current value.
func pointsAt(t Ticket, at time.Time) int {
	var v *int
	known := false
	for _, c := range t.PointChanges {
		if !c.At.Before(at) {
			if !known {
				v, known = c.Old, true
			}
			break
		}
		v, known = c.New, true
	}
	if !known {
		v = t.Points
	}
	if v == nil {
		return 0
	}
	return *v
}

// ---- age and workload (snapshots of now) ----

// AgeRow is the unresolved tickets in one status.
type AgeRow struct {
	Status  string  `json:"status"`
	Count   int     `json:"count"`
	AvgDays float64 `json:"avg_days"`
	MaxDays float64 `json:"max_days"`
}

// AgedTicket is one unresolved ticket and how old it is.
type AgedTicket struct {
	Key    string  `json:"key"`
	Title  string  `json:"title"`
	Status string  `json:"status"`
	Days   float64 `json:"days"`
}

// Age is the average-age report (FR-58): how long unresolved work has existed.
type Age struct {
	Count      int          `json:"count"`
	MeanDays   float64      `json:"mean_days"`
	MedianDays float64      `json:"median_days"`
	ByStatus   []AgeRow     `json:"by_status"`
	Oldest     []AgedTicket `json:"oldest"`
}

const oldestShown = 10

// AverageAge reports the age of every unresolved ticket as of Now.
func AverageAge(in Input) Age {
	type acc struct {
		pos  int
		days []float64
	}
	by := map[string]*acc{}
	var all []float64
	var aged []AgedTicket
	for _, t := range in.Tickets {
		if t.ResolvedAt != nil {
			continue
		}
		st := in.Statuses[t.StatusID]
		age := daysOf(in.Now.Sub(t.CreatedAt))
		all = append(all, age)
		a := by[st.Name]
		if a == nil {
			a = &acc{pos: st.Position}
			by[st.Name] = a
		}
		a.days = append(a.days, age)
		aged = append(aged, AgedTicket{Key: t.Key, Title: t.Title, Status: st.Name, Days: round2(age)})
	}
	sum := summarize(all)
	out := Age{Count: len(all), MeanDays: sum.Mean, MedianDays: sum.Median, ByStatus: []AgeRow{}, Oldest: []AgedTicket{}}
	names := make([]string, 0, len(by))
	for n := range by {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if by[names[i]].pos != by[names[j]].pos {
			return by[names[i]].pos < by[names[j]].pos
		}
		return names[i] < names[j]
	})
	for _, n := range names {
		s := summarize(by[n].days)
		out.ByStatus = append(out.ByStatus, AgeRow{Status: n, Count: s.Count, AvgDays: s.Mean, MaxDays: s.Max})
	}
	sort.SliceStable(aged, func(i, j int) bool {
		if aged[i].Days != aged[j].Days {
			return aged[i].Days > aged[j].Days
		}
		return aged[i].Key < aged[j].Key
	})
	if len(aged) > oldestShown {
		aged = aged[:oldestShown]
	}
	if len(aged) > 0 {
		out.Oldest = aged
	}
	return out
}

// WorkloadRow is one person's open work.
type WorkloadRow struct {
	AssigneeID  *int64 `json:"assignee_id"`
	Name        string `json:"name"`
	Open        int    `json:"open"`
	InProgress  int    `json:"in_progress"`
	OpenPoints  int    `json:"open_points"`
	Unestimated int    `json:"unestimated"`
}

// Workload is the user-workload report (FR-58): open work per assignee now.
func Workload(in Input) []WorkloadRow {
	rows := map[int64]*WorkloadRow{}
	var unassigned *WorkloadRow
	for _, t := range in.Tickets {
		if t.ResolvedAt != nil {
			continue
		}
		var row *WorkloadRow
		if t.AssigneeID == nil {
			if unassigned == nil {
				unassigned = &WorkloadRow{Name: "Unassigned"}
			}
			row = unassigned
		} else {
			row = rows[*t.AssigneeID]
			if row == nil {
				id := *t.AssigneeID
				row = &WorkloadRow{AssigneeID: &id, Name: t.Assignee}
				rows[id] = row
			}
		}
		row.Open++
		if in.Statuses[t.StatusID].Category == "in_progress" {
			row.InProgress++
		}
		if t.Points == nil {
			row.Unestimated++
		} else {
			row.OpenPoints += *t.Points
		}
	}
	out := []WorkloadRow{}
	for _, r := range rows {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Open != out[j].Open {
			return out[i].Open > out[j].Open
		}
		return out[i].Name < out[j].Name
	})
	if unassigned != nil {
		out = append(out, *unassigned)
	}
	return out
}

// ---- sprints: velocity, burndown/burnup ----

// SprintIn is a closed sprint's frozen numbers.
type SprintIn struct {
	ID              int64
	Name            string
	StartsOn        *string
	EndsOn          *string
	CompletedAt     time.Time
	CommittedPoints int
	CompletedPoints int
	CommittedCount  int
	CompletedCount  int
}

// VelocityRow is one closed sprint.
type VelocityRow struct {
	SprintID        int64     `json:"sprint_id"`
	Name            string    `json:"name"`
	StartsOn        *string   `json:"starts_on"`
	EndsOn          *string   `json:"ends_on"`
	CompletedAt     time.Time `json:"completed_at"`
	CommittedPoints int       `json:"committed_points"`
	CompletedPoints int       `json:"completed_points"`
	CommittedCount  int       `json:"committed_count"`
	CompletedCount  int       `json:"completed_count"`
	// TrailingAverage is the mean of completed points over this sprint and the
	// VelocityWindow-1 before it.
	TrailingAverage float64 `json:"trailing_average"`
}

// Velocity lists closed sprints, oldest first, with the trailing average (FR-27).
func Velocity(sprints []SprintIn) []VelocityRow {
	sorted := append([]SprintIn(nil), sprints...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].CompletedAt.Before(sorted[j].CompletedAt) })
	out := make([]VelocityRow, len(sorted))
	for i, s := range sorted {
		lo := max(0, i-VelocityWindow+1)
		sum := 0
		for _, p := range sorted[lo : i+1] {
			sum += p.CompletedPoints
		}
		out[i] = VelocityRow{
			SprintID: s.ID, Name: s.Name, StartsOn: s.StartsOn, EndsOn: s.EndsOn, CompletedAt: s.CompletedAt,
			CommittedPoints: s.CommittedPoints, CompletedPoints: s.CompletedPoints,
			CommittedCount: s.CommittedCount, CompletedCount: s.CompletedCount,
			TrailingAverage: round2(float64(sum) / float64(i+1-lo)),
		}
	}
	return out
}

// Membership is a ticket's time in a sprint: from when it joined (the sprint's
// start for committed tickets) until it left, if it did.
type Membership struct {
	TicketID  int64
	Committed bool
	From      time.Time
	To        *time.Time
}

// SprintWindow is the sprint being charted.
type SprintWindow struct {
	StartedAt time.Time
	EndsOn    *string
	// ClosedAt is when a completed sprint ended; nil while it is running.
	ClosedAt *time.Time
}

// SprintDay is one day of the burndown and burnup charts.
type SprintDay struct {
	Date      string `json:"date"`
	Scope     int    `json:"scope"`
	Completed int    `json:"completed"`
	Remaining int    `json:"remaining"`
	// Ideal is the straight line from the commitment to zero at the end date;
	// absent when the sprint has no end date.
	Ideal *float64 `json:"ideal"`
}

// Progress is a sprint's day-by-day burndown and burnup (FR-28, FR-57).
type Progress struct {
	Committed int         `json:"committed"`
	Days      []SprintDay `json:"days"`
}

// SprintProgress replays the sprint's tickets to find, at the end of each day,
// the points in scope, the points completed, and the points remaining. Scope
// follows tickets added and removed during the sprint and re-estimates.
func SprintProgress(w SprintWindow, members []Membership, tickets map[int64]Ticket, statuses map[int64]Status, now time.Time) Progress {
	first := Day(w.StartedAt)
	last := Day(now)
	if w.ClosedAt != nil {
		last = Day(*w.ClosedAt)
	}
	if last.Before(first) {
		last = first
	}
	committed := 0
	for _, m := range members {
		if m.Committed {
			committed += pointsAt(tickets[m.TicketID], w.StartedAt)
		}
	}
	var end time.Time
	if w.EndsOn != nil {
		if t, err := time.Parse(DateLayout, *w.EndsOn); err == nil {
			end = t
		}
	}
	out := Progress{Committed: committed}
	for d := first; !d.After(last); d = d.Add(day) {
		dayEnd := d.Add(day)
		var scope, done int
		for _, m := range members {
			if !m.From.Before(dayEnd) || (m.To != nil && m.To.Before(dayEnd)) {
				continue
			}
			t := tickets[m.TicketID]
			p := pointsAt(t, dayEnd)
			scope += p
			if sid, ok := statusAt(t, dayEnd); ok && statuses[sid].Category == "done" {
				done += p
			}
		}
		row := SprintDay{Date: d.Format(DateLayout), Scope: scope, Completed: done, Remaining: scope - done}
		if !end.IsZero() {
			span := end.Sub(first) / day
			v := 0.0
			if left := end.Sub(d) / day; span > 0 && left > 0 {
				v = round2(float64(committed) * float64(left) / float64(span))
			}
			row.Ideal = &v
		}
		out.Days = append(out.Days, row)
	}
	return out
}

// ---- completion rate and deferrals ----

// Deferral is one slip of planned work (FR-50).
type Deferral struct {
	TicketID int64     `json:"-"`
	Key      string    `json:"key"`
	Title    string    `json:"title"`
	Field    string    `json:"field"` // due_date or sprint
	From     string    `json:"from"`
	To       string    `json:"to"`
	At       time.Time `json:"at"`
	Actor    string    `json:"actor"`
}

// CompletionRow is how one team or project did against its due dates.
type CompletionRow struct {
	Group string `json:"group"`
	// Due counts tickets whose due date falls in the range.
	Due      int `json:"due"`
	OnTime   int `json:"on_time"`
	Late     int `json:"late"`
	Overdue  int `json:"overdue"`
	Upcoming int `json:"upcoming"`
	// Rate is on-time over everything whose due date has passed or that has
	// been finished: on_time / (on_time + late + overdue). Absent when nothing
	// has come due.
	Rate      *float64 `json:"rate"`
	Deferrals int      `json:"deferrals"`
}

// CompletionRate is the FR-49 report. groupBy is "team" or "project". Deferrals
// are counted for the tickets in scope whose slip happened in the range.
func CompletionRate(in Input, r Range, groupBy string, deferrals []Deferral) []CompletionRow {
	group := func(t Ticket) string {
		if groupBy == "project" {
			return t.Project
		}
		if t.Team == "" {
			return "No team"
		}
		return t.Team
	}
	rows := map[string]*CompletionRow{}
	row := func(g string) *CompletionRow {
		if rows[g] == nil {
			rows[g] = &CompletionRow{Group: g}
		}
		return rows[g]
	}
	today := Day(in.Now)
	byID := map[int64]Ticket{}
	for _, t := range in.Tickets {
		byID[t.ID] = t
		if t.Due == nil || !r.contains(*t.Due) {
			continue
		}
		c := row(group(t))
		c.Due++
		switch {
		case t.ResolvedAt != nil && !Day(*t.ResolvedAt).After(*t.Due):
			c.OnTime++
		case t.ResolvedAt != nil:
			c.Late++
		case t.Due.Before(today):
			c.Overdue++
		default:
			c.Upcoming++
		}
	}
	for _, d := range deferrals {
		t, ok := byID[d.TicketID]
		if !ok || !r.contains(d.At) {
			continue
		}
		row(group(t)).Deferrals++
	}
	out := make([]CompletionRow, 0, len(rows))
	for _, c := range rows {
		if den := c.OnTime + c.Late + c.Overdue; den > 0 {
			v := round2(float64(c.OnTime) / float64(den))
			c.Rate = &v
		}
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return out
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
