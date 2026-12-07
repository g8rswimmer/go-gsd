package metrics

import (
	"math"
	"testing"
	"time"
)

// The fixtures below were worked out by hand. Each comment shows the arithmetic
// so a failure can be checked against the page, not against the code.

const (
	stBacklog int64 = iota + 1
	stToDo
	stProgress
	stReview
	stDone
)

func statuses() map[int64]Status {
	return map[int64]Status{
		stBacklog:  {ID: stBacklog, Name: "Backlog", Category: "todo", Position: 0},
		stToDo:     {ID: stToDo, Name: "To Do", Category: "todo", Position: 1},
		stProgress: {ID: stProgress, Name: "In Progress", Category: "in_progress", Position: 2},
		stReview:   {ID: stReview, Name: "Code Review", Category: "in_progress", Position: 3},
		stDone:     {ID: stDone, Name: "Done", Category: "done", Position: 4},
	}
}

// at builds a UTC time in January 2026 (Jan 5 is a Monday).
func at(day, hour int) time.Time { return time.Date(2026, 1, day, hour, 0, 0, 0, time.UTC) }

func ptr[T any](v T) *T { return &v }

func close2(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.0051 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func mv(day, hour int, status int64) Move { return Move{At: at(day, hour), StatusID: status} }

// flowFixture is seven tickets, "now" being Jan 15 00:00.
//
//	A  created Jan 5 09:00, In Progress Jan 6 09:00, Review Jan 8 09:00, Done Jan 9 09:00
//	   lead 4d, cycle 3d (Jan 6 09:00 to Jan 9 09:00)
//	B  created Jan 5 12:00, In Progress Jan 7 12:00, Review Jan 12 12:00, Done Jan 14 12:00
//	   lead 9d, cycle 7d
//	C  created Jan 6 00:00, In Progress Jan 7 00:00, Done Jan 8 00:00
//	   lead 2d, cycle 1d
//	D  created Jan 7 06:00, In Progress Jan 8 06:00, Review Jan 9 06:00, back to In Progress
//	   Jan 10 06:00, Review Jan 11 06:00, Done Jan 12 06:00: lead 5d, cycle 4d (the first entry counts)
//	E  created Jan 8 00:00, In Progress Jan 9 00:00, still open: 5 points, Alice
//	F  created Jan 9 00:00, never moved, still open: unestimated, unassigned
//	G  created straight into Done on Jan 10 00:00: lead 0d, never in a cycle status
func flowFixture() Input {
	alice := int64(1)
	return Input{
		Statuses:    statuses(),
		CycleStatus: map[int64]bool{stProgress: true, stReview: true},
		Now:         at(15, 0),
		Tickets: []Ticket{
			{ID: 1, Key: "T-1", Title: "A", Type: "story", CreatedAt: at(5, 9), ResolvedAt: ptr(at(9, 9)), StatusID: stDone,
				Moves: []Move{mv(5, 9, stToDo), mv(6, 9, stProgress), mv(8, 9, stReview), mv(9, 9, stDone)}},
			{ID: 2, Key: "T-2", Title: "B", Type: "story", CreatedAt: at(5, 12), ResolvedAt: ptr(at(14, 12)), StatusID: stDone,
				Moves: []Move{mv(5, 12, stToDo), mv(7, 12, stProgress), mv(12, 12, stReview), mv(14, 12, stDone)}},
			{ID: 3, Key: "T-3", Title: "C", Type: "bug", CreatedAt: at(6, 0), ResolvedAt: ptr(at(8, 0)), StatusID: stDone,
				Moves: []Move{mv(6, 0, stToDo), mv(7, 0, stProgress), mv(8, 0, stDone)}},
			{ID: 4, Key: "T-4", Title: "D", Type: "story", CreatedAt: at(7, 6), ResolvedAt: ptr(at(12, 6)), StatusID: stDone,
				Moves: []Move{mv(7, 6, stToDo), mv(8, 6, stProgress), mv(9, 6, stReview), mv(10, 6, stProgress), mv(11, 6, stReview), mv(12, 6, stDone)}},
			{ID: 5, Key: "T-5", Title: "E", Type: "task", CreatedAt: at(8, 0), StatusID: stProgress, Points: ptr(5), AssigneeID: &alice, Assignee: "Alice",
				Moves: []Move{mv(8, 0, stToDo), mv(9, 0, stProgress)}},
			{ID: 6, Key: "T-6", Title: "F", Type: "task", CreatedAt: at(9, 0), StatusID: stToDo,
				Moves: []Move{mv(9, 0, stToDo)}},
			{ID: 7, Key: "T-7", Title: "G", Type: "task", CreatedAt: at(10, 0), ResolvedAt: ptr(at(10, 0)), StatusID: stDone,
				Moves: []Move{mv(10, 0, stDone)}},
		},
	}
}

// Jan 5 to Jan 18 is 14 days: two buckets, Jan 5-11 and Jan 12-18.
var flowRange = Range{From: Day(at(5, 0)), To: Day(at(18, 0))}

func TestWindow(t *testing.T) {
	// 20% of the items, odd, at least 5, and never more than there are.
	for _, c := range []struct{ n, want int }{
		{0, 0}, {1, 1}, {2, 1}, {4, 3}, {5, 5}, {6, 5}, {24, 5}, {25, 5}, {30, 7}, {45, 9}, {50, 11}, {100, 21},
	} {
		if got := Window(c.n); got != c.want {
			t.Errorf("Window(%d) = %d, want %d", c.n, got, c.want)
		}
	}
}

func TestCycleTimeAndControlChart(t *testing.T) {
	d := CycleTimes(flowFixture(), flowRange)

	// Resolved in order: C (1d, Jan 8), A (3d, Jan 9), D (4d, Jan 12), B (7d, Jan 14).
	want := []struct {
		key  string
		days float64
	}{{"T-3", 1}, {"T-1", 3}, {"T-4", 4}, {"T-2", 7}}
	if len(d.Samples) != len(want) {
		t.Fatalf("%d samples, want %d", len(d.Samples), len(want))
	}
	for i, w := range want {
		if d.Samples[i].Key != w.key || d.Samples[i].Days != w.days {
			t.Errorf("sample %d = %s %.2f, want %s %.2f", i, d.Samples[i].Key, d.Samples[i].Days, w.key, w.days)
		}
	}
	if d.Excluded != 1 {
		t.Errorf("excluded = %d, want 1 (G was never in a cycle status)", d.Excluded)
	}

	// Mean (1+3+4+7)/4 = 3.75. Median (3+4)/2 = 3.5. 85th percentile: rank
	// ceil(0.85*4) = 4, so 7. Population deviation: squares 7.5625+0.5625+0.0625+10.5625
	// = 18.75, over 4 = 4.6875, root 2.165.
	s := d.Summary
	if s.Count != 4 {
		t.Errorf("count = %d", s.Count)
	}
	close2(t, "mean", s.Mean, 3.75)
	close2(t, "median", s.Median, 3.5)
	close2(t, "p85", s.P85, 7)
	close2(t, "min", s.Min, 1)
	close2(t, "max", s.Max, 7)
	close2(t, "std dev", s.StdDev, 2.17)

	// Four items: 20% is 0, so the window is 5, capped at 4 and made odd: 3.
	if d.Window != 3 {
		t.Fatalf("window = %d, want 3", d.Window)
	}
	// Centred windows of up to 3: [1,3], [1,3,4], [3,4,7], [4,7].
	rolling := []struct{ avg, lower, upper float64 }{
		{2, 1, 3},          // mean 2, sd 1
		{2.67, 1.42, 3.91}, // mean 2.667, sd sqrt(4.667/3) = 1.247
		{4.67, 2.97, 6.37}, // mean 4.667, sd sqrt(8.667/3) = 1.700
		{5.5, 4, 7},        // mean 5.5, sd 1.5
	}
	for i, w := range rolling {
		close2(t, "average", d.Samples[i].Average, w.avg)
		close2(t, "lower", d.Samples[i].Lower, w.lower)
		close2(t, "upper", d.Samples[i].Upper, w.upper)
	}
}

func TestCycleTimeHonoursTheConfiguredStatuses(t *testing.T) {
	// If only Code Review starts the clock, the clock starts at the first
	// Code Review entry: A Jan 8 09:00 to Jan 9 09:00 = 1d; B Jan 12 12:00 to
	// Jan 14 12:00 = 2d; D Jan 9 06:00 to Jan 12 06:00 = 3d; C never reviewed.
	in := flowFixture()
	in.CycleStatus = map[int64]bool{stReview: true}
	d := CycleTimes(in, flowRange)
	got := map[string]float64{}
	for _, s := range d.Samples {
		got[s.Key] = s.Days
	}
	if len(got) != 3 || got["T-1"] != 1 || got["T-2"] != 2 || got["T-4"] != 3 {
		t.Errorf("cycle times = %v, want T-1:1 T-2:2 T-4:3", got)
	}
	if d.Excluded != 2 {
		t.Errorf("excluded = %d, want 2 (C and G never reached review)", d.Excluded)
	}
}

func TestLeadTime(t *testing.T) {
	d := LeadTimes(flowFixture(), flowRange)
	// By resolution: C 2d (Jan 8), A 4d (Jan 9), G 0d (Jan 10), D 5d (Jan 12), B 9d (Jan 14).
	// Mean 20/5 = 4, median 4, 85th percentile rank ceil(4.25) = 5 so 9,
	// deviations -4 -2 0 1 5: squares 46, over 5 = 9.2, root 3.03.
	keys := []string{"T-3", "T-1", "T-7", "T-4", "T-2"}
	for i, k := range keys {
		if d.Samples[i].Key != k {
			t.Errorf("sample %d = %s, want %s", i, d.Samples[i].Key, k)
		}
	}
	close2(t, "mean", d.Summary.Mean, 4)
	close2(t, "median", d.Summary.Median, 4)
	close2(t, "p85", d.Summary.P85, 9)
	close2(t, "std dev", d.Summary.StdDev, 3.03)
	if d.Window != 5 {
		t.Errorf("window = %d, want 5", d.Window)
	}
}

func TestRangeOnlyCountsWhatResolvedInIt(t *testing.T) {
	// Jan 9 only: A resolved Jan 9 09:00.
	d := CycleTimes(flowFixture(), Range{From: Day(at(9, 0)), To: Day(at(9, 0))})
	if len(d.Samples) != 1 || d.Samples[0].Key != "T-1" {
		t.Errorf("samples = %+v, want just T-1", d.Samples)
	}
	if empty := CycleTimes(flowFixture(), Range{From: Day(at(1, 0)), To: Day(at(3, 0))}); len(empty.Samples) != 0 || empty.Samples == nil || empty.Window != 0 {
		t.Errorf("an empty range should give an empty, non-nil list: %+v", empty)
	}
}

func TestBucketsEndOnTheLastDay(t *testing.T) {
	bs := Buckets(flowRange)
	if len(bs) != 2 || bs[0].Start != "2026-01-05" || bs[0].End != "2026-01-11" || bs[1].Start != "2026-01-12" || bs[1].End != "2026-01-18" {
		t.Errorf("buckets = %+v", bs)
	}
	// 10 days need two buckets; they end on the last day and begin before the range.
	bs = Buckets(Range{From: Day(at(9, 0)), To: Day(at(18, 0))})
	if len(bs) != 2 || bs[0].Start != "2026-01-05" || bs[1].End != "2026-01-18" {
		t.Errorf("10-day buckets = %+v", bs)
	}
}

func TestThroughput(t *testing.T) {
	// Jan 5-11: A (Jan 9), C (Jan 8), G (Jan 10) = 3. Jan 12-18: B (Jan 14), D (Jan 12) = 2.
	got := Throughput(flowFixture(), flowRange)
	if len(got) != 2 || got[0].Count != 3 || got[1].Count != 2 {
		t.Errorf("throughput = %+v, want 3 then 2", got)
	}
}

func TestCreatedVersusResolved(t *testing.T) {
	// Created Jan 5-11: all seven. Created Jan 12-18: none.
	// Resolved: 3 then 2. Differences: +4, then -2. Cumulative: 4, 2.
	got := CreatedVsResolved(flowFixture(), flowRange)
	want := []FlowBucket{{Created: 7, Resolved: 3, Diff: 4, Cumulative: 4}, {Created: 0, Resolved: 2, Diff: -2, Cumulative: 2}}
	for i, w := range want {
		g := got[i]
		if g.Created != w.Created || g.Resolved != w.Resolved || g.Diff != w.Diff || g.Cumulative != w.Cumulative {
			t.Errorf("bucket %d = %+v, want %+v", i, g, w)
		}
	}
}

func TestTimeInStatusFindsTheBottleneck(t *testing.T) {
	// Now is Jan 15 00:00, so an open interval runs to then.
	//
	//	To Do:       A 1d, B 2d, C 1d, D 1d, E 1d (Jan 8 to 9), F 6d (Jan 9 to 15) = 12d over 6 visits, 2.00 each
	//	In Progress: A 2d, B 5d, C 1d, D 1d+1d, E 6d (Jan 9 to 15) = 16d over 6 visits, 2.67 each
	//	Code Review: A 1d, B 2d, D 1d+1d = 5d over 4 visits, 1.25 each
	//	Done: only ever the last, open interval, which does not count
	got := TimeInStatus(flowFixture(), flowRange)
	want := map[string]struct {
		visits     int
		total, avg float64
		bottleneck bool
	}{
		"To Do":       {6, 12, 2, false},
		"In Progress": {6, 16, 2.67, true},
		"Code Review": {4, 5, 1.25, false},
	}
	if len(got) != len(want) {
		t.Fatalf("statuses = %+v", got)
	}
	for _, g := range got {
		w, ok := want[g.Status]
		if !ok {
			t.Errorf("unexpected status %q", g.Status)
			continue
		}
		if g.Visits != w.visits || g.Bottleneck != w.bottleneck {
			t.Errorf("%s = %+v, want visits %d bottleneck %v", g.Status, g, w.visits, w.bottleneck)
		}
		close2(t, g.Status+" total", g.TotalDays, w.total)
		close2(t, g.Status+" avg", g.AvgDays, w.avg)
	}
	// Ordered as the workflow is.
	if got[0].Status != "To Do" || got[1].Status != "In Progress" || got[2].Status != "Code Review" {
		t.Errorf("order = %v %v %v", got[0].Status, got[1].Status, got[2].Status)
	}
}

func TestBottleneckNeedsEnoughVisits(t *testing.T) {
	// One ticket that sat in review for 30 days is an anecdote, not a bottleneck.
	in := Input{Statuses: statuses(), Now: at(31, 0), Tickets: []Ticket{
		{ID: 1, Key: "X-1", CreatedAt: at(1, 0), StatusID: stReview, Moves: []Move{mv(1, 0, stToDo), mv(2, 0, stReview)}},
	}}
	for _, s := range TimeInStatus(in, Range{From: Day(at(1, 0)), To: Day(at(31, 0))}) {
		if s.Bottleneck {
			t.Errorf("%s flagged with %d visit(s)", s.Status, s.Visits)
		}
	}
}

func TestTimeInStatusIsClippedToTheRange(t *testing.T) {
	// Only Jan 9 counts: A is in In Progress from Jan 6 09:00 until Jan 8 09:00
	// (outside) and in Code Review Jan 8 09:00 to Jan 9 09:00 (9h inside), then Done.
	in := flowFixture()
	in.Tickets = in.Tickets[:1]
	for _, s := range TimeInStatus(in, Range{From: Day(at(9, 0)), To: Day(at(9, 0))}) {
		if s.Status == "Code Review" {
			close2(t, "review days", s.TotalDays, 0.38) // 9h = 0.375d
		}
		if s.Status == "In Progress" {
			t.Errorf("In Progress should be outside the range: %+v", s)
		}
	}
}

func TestCumulativeFlow(t *testing.T) {
	cfd := CumulativeFlow(flowFixture(), flowRange)
	if len(cfd.Dates) != 14 || cfd.Dates[0] != "2026-01-05" || cfd.Dates[13] != "2026-01-18" {
		t.Fatalf("dates = %v", cfd.Dates)
	}
	counts := func(day int) map[string]int {
		out := map[string]int{}
		for _, s := range cfd.Series {
			out[s.Status] = s.Counts[day-5]
		}
		return out
	}
	// End of Jan 8: A in Code Review (Jan 8 09:00), B in Progress, C Done (Jan 8 00:00),
	// D in Progress (Jan 8 06:00), E To Do (created Jan 8 00:00). F and G do not exist yet.
	got := counts(8)
	for status, n := range map[string]int{"Backlog": 0, "To Do": 1, "In Progress": 2, "Code Review": 1, "Done": 1} {
		if got[status] != n {
			t.Errorf("Jan 8 %s = %d, want %d", status, got[status], n)
		}
	}
	// End of Jan 18: A, B, C, D, G Done; E In Progress; F To Do.
	got = counts(18)
	for status, n := range map[string]int{"To Do": 1, "In Progress": 1, "Code Review": 0, "Done": 5} {
		if got[status] != n {
			t.Errorf("Jan 18 %s = %d, want %d", status, got[status], n)
		}
	}
	// Every day, the bands add up to the tickets that existed by then.
	exist := map[int]int{5: 2, 6: 3, 7: 4, 8: 5, 9: 6, 10: 7, 11: 7}
	for d, want := range exist {
		sum := 0
		for _, n := range counts(d) {
			sum += n
		}
		if sum != want {
			t.Errorf("Jan %d total = %d, want %d", d, sum, want)
		}
	}
	if cfd.Series[0].Status != "Backlog" || cfd.Series[len(cfd.Series)-1].Status != "Done" {
		t.Errorf("series should follow the workflow order: %+v", cfd.Series)
	}
}

func TestAverageAge(t *testing.T) {
	// Now is Jan 15 00:00. E (created Jan 8 00:00) is 7d old, in progress.
	// F (created Jan 9 00:00) is 6d old, to do. Mean and median 6.5.
	age := AverageAge(flowFixture())
	if age.Count != 2 {
		t.Fatalf("count = %d", age.Count)
	}
	close2(t, "mean", age.MeanDays, 6.5)
	close2(t, "median", age.MedianDays, 6.5)
	if len(age.ByStatus) != 2 || age.ByStatus[0].Status != "To Do" || age.ByStatus[0].Count != 1 {
		t.Errorf("by status = %+v", age.ByStatus)
	}
	close2(t, "to do avg", age.ByStatus[0].AvgDays, 6)
	close2(t, "progress max", age.ByStatus[1].MaxDays, 7)
	if age.Oldest[0].Key != "T-5" || age.Oldest[1].Key != "T-6" {
		t.Errorf("oldest = %+v", age.Oldest)
	}
}

func TestWorkload(t *testing.T) {
	got := Workload(flowFixture())
	if len(got) != 2 {
		t.Fatalf("rows = %+v", got)
	}
	a, u := got[0], got[1]
	if a.Name != "Alice" || a.Open != 1 || a.InProgress != 1 || a.OpenPoints != 5 || a.Unestimated != 0 {
		t.Errorf("alice = %+v", a)
	}
	if u.Name != "Unassigned" || u.AssigneeID != nil || u.Open != 1 || u.InProgress != 0 || u.OpenPoints != 0 || u.Unestimated != 1 {
		t.Errorf("unassigned = %+v", u)
	}
}

func TestVelocityTrailingAverage(t *testing.T) {
	// Completed: 10, 20, 15, 25. Trailing average over the last three sprints
	// (fewer at the start): 10, (10+20)/2 = 15, (10+20+15)/3 = 15, (20+15+25)/3 = 20.
	mk := func(id int64, day, completed int) SprintIn {
		return SprintIn{ID: id, CompletedAt: at(day, 0), CompletedPoints: completed}
	}
	// Deliberately out of order: the report sorts by completion.
	got := Velocity([]SprintIn{mk(3, 15, 15), mk(1, 5, 10), mk(4, 20, 25), mk(2, 10, 20)})
	want := []float64{10, 15, 15, 20}
	for i, w := range want {
		if got[i].SprintID != int64(i+1) {
			t.Errorf("row %d is sprint %d", i, got[i].SprintID)
		}
		close2(t, "trailing average", got[i].TrailingAverage, w)
	}
}

// sprintFixture: a sprint started Jan 5 08:00 and ending Jan 9, closed Jan 9 17:00.
//
//	P  5 points, committed, Done Jan 7 12:00
//	Q  3 points, committed, Done Jan 9 09:00
//	S  4 points, committed, removed Jan 8 10:00
//	R  2 points, added Jan 7 10:00, re-estimated to 4 on Jan 8 12:00, never done
func sprintFixture() (SprintWindow, []Membership, map[int64]Ticket) {
	w := SprintWindow{StartedAt: at(5, 8), EndsOn: ptr("2026-01-09"), ClosedAt: ptr(at(9, 17))}
	members := []Membership{
		{TicketID: 1, Committed: true, From: at(5, 8)},
		{TicketID: 2, Committed: true, From: at(5, 8)},
		{TicketID: 3, Committed: true, From: at(5, 8), To: ptr(at(8, 10))},
		{TicketID: 4, From: at(7, 10)},
	}
	tickets := map[int64]Ticket{
		1: {ID: 1, Points: ptr(5), Moves: []Move{mv(1, 0, stToDo), mv(7, 12, stDone)}},
		2: {ID: 2, Points: ptr(3), Moves: []Move{mv(1, 0, stToDo), mv(9, 9, stDone)}},
		3: {ID: 3, Points: ptr(4), Moves: []Move{mv(1, 0, stToDo)}},
		4: {ID: 4, Points: ptr(4), Moves: []Move{mv(7, 9, stToDo)},
			PointChanges: []PointChange{{At: at(8, 12), Old: ptr(2), New: ptr(4)}}},
	}
	return w, members, tickets
}

func TestSprintProgress(t *testing.T) {
	w, members, tickets := sprintFixture()
	p := SprintProgress(w, members, tickets, statuses(), at(20, 0))
	// Committed at the start: P 5 + Q 3 + S 4 = 12. Five days, Jan 5 to 9.
	// Ideal falls 3 a day: 12, 9, 6, 3, 0.
	if p.Committed != 12 {
		t.Errorf("committed = %d, want 12", p.Committed)
	}
	// End of day: scope, completed, remaining.
	//	Jan 5: P Q S = 12, none done = 12
	//	Jan 6: same
	//	Jan 7: P Q S R(2) = 14, P done (5) = 9 remaining
	//	Jan 8: S gone; P Q R(4, re-estimated at noon) = 12, 5 done = 7
	//	Jan 9: Q done as well = 12, 8 done = 4
	want := []struct {
		date                        string
		scope, completed, remaining int
		ideal                       float64
	}{
		{"2026-01-05", 12, 0, 12, 12}, {"2026-01-06", 12, 0, 12, 9}, {"2026-01-07", 14, 5, 9, 6},
		{"2026-01-08", 12, 5, 7, 3}, {"2026-01-09", 12, 8, 4, 0},
	}
	if len(p.Days) != len(want) {
		t.Fatalf("%d days, want %d: %+v", len(p.Days), len(want), p.Days)
	}
	for i, w := range want {
		d := p.Days[i]
		if d.Date != w.date || d.Scope != w.scope || d.Completed != w.completed || d.Remaining != w.remaining {
			t.Errorf("day %d = %+v, want %+v", i, d, w)
		}
		if d.Ideal == nil {
			t.Errorf("day %d has no ideal", i)
			continue
		}
		close2(t, w.date+" ideal", *d.Ideal, w.ideal)
	}
}

func TestSprintProgressWithoutAnEndDateHasNoIdealLine(t *testing.T) {
	w, members, tickets := sprintFixture()
	w.EndsOn = nil
	for _, d := range SprintProgress(w, members, tickets, statuses(), at(20, 0)).Days {
		if d.Ideal != nil {
			t.Fatalf("ideal on %s with no end date", d.Date)
		}
	}
}

func TestSprintProgressOfARunningSprintStopsToday(t *testing.T) {
	w, members, tickets := sprintFixture()
	w.ClosedAt = nil
	// Now is Jan 7 15:00: the chart runs Jan 5 to Jan 7 only.
	days := SprintProgress(w, members, tickets, statuses(), at(7, 15)).Days
	if len(days) != 3 || days[2].Date != "2026-01-07" || days[2].Remaining != 9 {
		t.Errorf("days = %+v", days)
	}
}

func TestPointsAreReplayedNotJustRead(t *testing.T) {
	tk := Ticket{Points: ptr(8), PointChanges: []PointChange{
		{At: at(6, 0), Old: nil, New: ptr(3)},
		{At: at(8, 0), Old: ptr(3), New: ptr(8)},
	}}
	for _, c := range []struct {
		at   time.Time
		want int
	}{{at(5, 0), 0}, {at(7, 0), 3}, {at(9, 0), 8}} {
		if got := pointsAt(tk, c.at); got != c.want {
			t.Errorf("points at %v = %d, want %d", c.at, got, c.want)
		}
	}
}

func TestCompletionRateAndDeferrals(t *testing.T) {
	alpha, beta := int64(1), int64(2)
	due := func(day int) *time.Time { return ptr(Day(at(day, 0))) }
	in := Input{Statuses: statuses(), Now: at(15, 0), Tickets: []Ticket{
		{ID: 1, Project: "P", TeamID: &alpha, Team: "Alpha", Due: due(10), ResolvedAt: ptr(at(9, 9))},  // on time
		{ID: 2, Project: "P", TeamID: &alpha, Team: "Alpha", Due: due(10), ResolvedAt: ptr(at(12, 9))}, // late
		{ID: 3, Project: "P", TeamID: &alpha, Team: "Alpha", Due: due(11)},                             // overdue
		{ID: 4, Project: "Q", TeamID: &beta, Team: "Beta", Due: due(20)},                               // upcoming
		{ID: 5, Project: "Q", TeamID: &beta, Team: "Beta", Due: due(12), ResolvedAt: ptr(at(12, 23))},  // on time: same day
		{ID: 6, Project: "Q", Due: nil}, // no due date
	}}
	deferrals := []Deferral{
		{TicketID: 2, At: at(8, 0)}, {TicketID: 2, At: at(9, 0)}, {TicketID: 4, At: at(10, 0)},
		{TicketID: 1, At: time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)}, // before the range
		{TicketID: 99, At: at(10, 0)},                                   // not in scope
	}
	r := Range{From: Day(at(1, 0)), To: Day(at(31, 0))}

	// By team. Alpha: 3 due; 1 on time, 1 late, 1 overdue; rate 1/3 = 0.33; 2 deferrals.
	// Beta: 2 due; 1 on time, 1 upcoming; rate 1/1 = 1; 1 deferral.
	rows := CompletionRate(in, r, "team", deferrals)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	a, b := rows[0], rows[1]
	if a.Group != "Alpha" || a.Due != 3 || a.OnTime != 1 || a.Late != 1 || a.Overdue != 1 || a.Upcoming != 0 || a.Deferrals != 2 {
		t.Errorf("alpha = %+v", a)
	}
	close2(t, "alpha rate", *a.Rate, 0.33)
	if b.Group != "Beta" || b.Due != 2 || b.OnTime != 1 || b.Upcoming != 1 || b.Deferrals != 1 {
		t.Errorf("beta = %+v", b)
	}
	close2(t, "beta rate", *b.Rate, 1)

	// By project: P has Alpha's three, Q has Beta's two.
	byProject := CompletionRate(in, r, "project", deferrals)
	if len(byProject) != 2 || byProject[0].Group != "P" || byProject[0].Due != 3 || byProject[1].Group != "Q" || byProject[1].Due != 2 {
		t.Errorf("by project = %+v", byProject)
	}

	// A range with nothing due has no rate to report rather than a divide by zero.
	if rows := CompletionRate(in, Range{From: Day(at(25, 0)), To: Day(at(26, 0))}, "team", nil); len(rows) != 0 {
		t.Errorf("rows = %+v", rows)
	}
	only := CompletionRate(Input{Now: at(15, 0), Tickets: []Ticket{{ID: 4, Team: "Beta", Due: due(20)}}}, r, "team", nil)
	if only[0].Rate != nil {
		t.Errorf("rate = %v, want none when nothing has come due", *only[0].Rate)
	}
}
