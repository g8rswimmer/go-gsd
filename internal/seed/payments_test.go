package seed

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/metrics"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// These are the numbers the Payments demo (PLT) must produce. They were worked
// out by hand from the timeline table in payments.go, not read from the code:
// the table defines every ticket's days in each status, so each figure below
// is a sum someone can redo on paper. docs/demos/phase-4.md lists the same.

func near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if d := got - want; d > 0.0051 || d < -0.0051 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func TestPaymentsDemoMatchesTheHandComputedFixture(t *testing.T) {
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
	slug := fmt.Sprintf("plt-%d", time.Now().UnixNano())
	orgID, err := st.EnsureOrg(ctx, slug, slug)
	if err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, st, orgID, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	plt, err := st.ProjectByKey(ctx, orgID, "PLT")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	today := metrics.Day(now)
	day := func(d int) time.Time { return today.AddDate(0, 0, d) }
	// Yesterday is the last day: tickets still open then do not add a sliver of time that changes by the hour.
	rng := metrics.Range{From: day(-83), To: day(-1)}
	in, err := st.MetricsInput(ctx, orgID, store.MetricsFilter{ProjectIDs: []int64{plt.ID}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Tickets) != 36 {
		t.Fatalf("%d tickets (epics excluded), want 36", len(in.Tickets))
	}

	// Cycle time: 23 tickets finished. Each is In Progress to Done: for example PLT-3 (ticket 1)
	// spends 2 days in progress, 5 in review, and 1 in QA = 8.
	cyc := metrics.CycleTimes(in, rng)
	wantCycle := []float64{8, 7, 7, 6, 9, 7, 14, 6, 8, 9, 8, 7, 8, 9, 5, 8, 9, 7, 8, 10, 9, 8, 8}
	if len(cyc.Samples) != len(wantCycle) || cyc.Excluded != 0 {
		t.Fatalf("%d cycle samples (excluded %d), want %d", len(cyc.Samples), cyc.Excluded, len(wantCycle))
	}
	for i, w := range wantCycle {
		if cyc.Samples[i].Days != w {
			t.Errorf("cycle sample %d = %v, want %v (by resolution order)", i, cyc.Samples[i].Days, w)
		}
	}
	// Sum 185 over 23 = 8.04; middle value 8; rank ceil(0.85*23) = 20 gives 9; spread 1.71.
	s := cyc.Summary
	near(t, "cycle mean", s.Mean, 8.04)
	near(t, "cycle median", s.Median, 8)
	near(t, "cycle p85", s.P85, 9)
	near(t, "cycle min", s.Min, 5)
	near(t, "cycle max", s.Max, 14)
	near(t, "cycle std dev", s.StdDev, 1.71)
	if cyc.Window != 5 {
		t.Errorf("window = %d, want 5 (20%% of 23 is 4, raised to the minimum of 5)", cyc.Window)
	}

	// Lead time adds the days waiting in To Do: mean 12.22, median 11, p85 16, 8 to 22.
	lead := metrics.LeadTimes(in, rng)
	near(t, "lead mean", lead.Summary.Mean, 12.22)
	near(t, "lead median", lead.Summary.Median, 11)
	near(t, "lead p85", lead.Summary.P85, 16)
	near(t, "lead min", lead.Summary.Min, 8)
	near(t, "lead max", lead.Summary.Max, 22)
	near(t, "lead std dev", lead.Summary.StdDev, 3.56)

	// Throughput in the twelve seven-day buckets ending yesterday, and the points they carry.
	tp := metrics.Throughput(in, rng)
	wantCount := []int{0, 0, 0, 0, 0, 0, 6, 2, 6, 2, 4, 3}
	wantPoints := []int{0, 0, 0, 0, 0, 0, 26, 8, 26, 8, 24, 11}
	if len(tp) != 12 {
		t.Fatalf("%d buckets", len(tp))
	}
	for i := range tp {
		if tp[i].Count != wantCount[i] || tp[i].Points != wantPoints[i] {
			t.Errorf("bucket %d (%s to %s) = %d tickets / %d points, want %d / %d",
				i, tp[i].Start, tp[i].End, tp[i].Count, tp[i].Points, wantCount[i], wantPoints[i])
		}
	}
	wantCreated := []int{0, 0, 0, 0, 4, 4, 7, 2, 7, 2, 7, 3}
	for i, b := range metrics.CreatedVsResolved(in, rng) {
		if b.Created != wantCreated[i] || b.Resolved != wantCount[i] {
			t.Errorf("created vs resolved bucket %d = %d/%d, want %d/%d", i, b.Created, b.Resolved, wantCreated[i], wantCount[i])
		}
	}

	// Time in status, and the bottleneck: Code Review, 5.34 days per visit against 2.58 in progress.
	want := map[string]struct {
		visits     int
		total, avg float64
	}{
		"To Do": {36, 274.63, 7.63}, "In Progress": {27, 69.63, 2.58}, "Code Review": {26, 138.88, 5.34}, "QA/Testing": {9, 9, 1},
	}
	bottleneck := ""
	for _, r := range metrics.TimeInStatus(in, rng) {
		w, ok := want[r.Status]
		if !ok {
			t.Errorf("unexpected status %q", r.Status)
			continue
		}
		if r.Visits != w.visits {
			t.Errorf("%s visits = %d, want %d", r.Status, r.Visits, w.visits)
		}
		near(t, r.Status+" total", r.TotalDays, w.total)
		near(t, r.Status+" avg", r.AvgDays, w.avg)
		if r.Bottleneck {
			bottleneck = r.Status
		}
	}
	if bottleneck != "Code Review" {
		t.Errorf("bottleneck = %q, want Code Review", bottleneck)
	}

	// Cumulative flow on three days. Index is the day's offset from the range start.
	cfd := metrics.CumulativeFlow(in, rng)
	at := func(status string, d int) int {
		for _, sr := range cfd.Series {
			if sr.Status == status {
				return sr.Counts[d+83]
			}
		}
		return -1
	}
	for _, c := range []struct {
		day                          int
		todo, progress, review, done int
	}{{-30, 3, 2, 5, 7}, {-10, 9, 2, 3, 19}, {-1, 9, 1, 3, 23}} {
		if at("To Do", c.day) != c.todo || at("In Progress", c.day) != c.progress || at("Code Review", c.day) != c.review || at("Done", c.day) != c.done {
			t.Errorf("CFD on day %d = todo %d, progress %d, review %d, done %d; want %d/%d/%d/%d", c.day,
				at("To Do", c.day), at("In Progress", c.day), at("Code Review", c.day), at("Done", c.day), c.todo, c.progress, c.review, c.done)
		}
	}

	// Workload: the open work of each person. The two unestimated tickets sit in the backlog.
	type load struct{ open, progress, points, unest int }
	wantLoad := map[string]load{"Bob Maintainer": {2, 1, 7, 0}, "Carol Contributor": {2, 2, 7, 0}, "Alice Admin": {1, 1, 3, 0}, "Unassigned": {8, 0, 26, 2}}
	for _, r := range metrics.Workload(in) {
		if w, ok := wantLoad[r.Name]; !ok || (load{r.Open, r.InProgress, r.OpenPoints, r.Unestimated}) != w {
			t.Errorf("workload %s = %+v, want %+v", r.Name, r, wantLoad[r.Name])
		}
	}

	// Velocity: three closed sprints. Committed 34, 34, 37; completed 26, 32, 26.
	sprints, err := st.ListSprints(ctx, orgID, plt.ID)
	if err != nil {
		t.Fatal(err)
	}
	var closed []metrics.SprintIn
	for _, sp := range sprints {
		if sp.State == domain.SprintClosed {
			closed = append(closed, metrics.SprintIn{
				ID: sp.ID, Name: sp.Name, CompletedAt: *sp.CompletedAt,
				CommittedPoints: *sp.CommittedPoints, CompletedPoints: *sp.CompletedPoints,
				CommittedCount: *sp.CommittedCount, CompletedCount: *sp.CompletedCount,
			})
		}
	}
	vel := metrics.Velocity(closed)
	type v struct {
		committed, completed, committedCount, completedCount int
		avg                                                  float64
	}
	wantVel := []v{{34, 26, 8, 6, 26}, {34, 32, 8, 7, 29}, {37, 26, 8, 6, 28}}
	if len(vel) != 3 {
		t.Fatalf("%d closed sprints, want 3", len(vel))
	}
	for i, w := range wantVel {
		g := vel[i]
		if g.CommittedPoints != w.committed || g.CompletedPoints != w.completed || g.CommittedCount != w.committedCount || g.CompletedCount != w.completedCount {
			t.Errorf("%s = %+v, want %+v", g.Name, g, w)
		}
		near(t, g.Name+" trailing average", g.TrailingAverage, w.avg)
	}

	// Sprint 4's burndown: committed 32 points; day by day, scope, done.
	var s4 domain.Sprint
	for _, sp := range sprints {
		if sp.Name == "Sprint 4" {
			s4 = sp
		}
	}
	pin, _, err := st.SprintProgressInput(ctx, orgID, s4.ID)
	if err != nil {
		t.Fatal(err)
	}
	prog := metrics.SprintProgress(pin.Window, pin.Members, pin.Tickets, pin.Statuses, now)
	if prog.Committed != 32 {
		t.Errorf("sprint 4 committed = %d, want 32", prog.Committed)
	}
	wantDays := [][2]int{{32, 0}, {32, 0}, {32, 0}, {32, 8}, {34, 8}, {34, 11}, {36, 11}, {36, 11}, {36, 16}, {36, 19}, {36, 19}, {36, 19}, {36, 19}}
	if len(prog.Days) != len(wantDays) {
		t.Fatalf("%d burndown days, want %d", len(prog.Days), len(wantDays))
	}
	for i, w := range wantDays {
		d := prog.Days[i]
		if d.Scope != w[0] || d.Completed != w[1] || d.Remaining != w[0]-w[1] {
			t.Errorf("sprint 4 day %s = scope %d done %d remaining %d, want %d/%d/%d", d.Date, d.Scope, d.Completed, d.Remaining, w[0], w[1], w[0]-w[1])
		}
	}

	// The sprint report for sprint 3: two tickets pushed back, 11 points.
	var s3 domain.Sprint
	for _, sp := range sprints {
		if sp.Name == "Sprint 3" {
			s3 = sp
		}
	}
	rep, err := st.SprintReport(ctx, orgID, s3.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.PushedBack) != 2 || rep.PushedBackPoints != 11 || rep.CompletedPoints != 26 || len(rep.Completed) != 6 {
		t.Errorf("sprint 3 report: %d pushed back (%d pts), %d completed (%d pts)", len(rep.PushedBack), rep.PushedBackPoints, len(rep.Completed), rep.CompletedPoints)
	}

	// Completion against due dates (range ends today) and deferrals: 5 due dates pushed later and 5 carry-overs.
	crng := metrics.Range{From: day(-83), To: day(0)}
	deferrals, err := st.Deferrals(ctx, orgID, store.MetricsFilter{ProjectIDs: []int64{plt.ID}}, crng.From, crng.To)
	if err != nil {
		t.Fatal(err)
	}
	if len(deferrals) != 10 {
		t.Errorf("%d deferrals, want 10", len(deferrals))
	}
	type row struct{ due, onTime, late, overdue, deferrals int }
	for group, want := range map[string]row{"Platform": {12, 7, 5, 0, 4}, "Web": {12, 9, 2, 1, 6}} {
		found := false
		for _, r := range metrics.CompletionRate(in, crng, "team", deferrals) {
			if r.Group != group {
				continue
			}
			found = true
			if (row{r.Due, r.OnTime, r.Late, r.Overdue, r.Deferrals}) != want {
				t.Errorf("%s = %+v, want %+v", group, r, want)
			}
		}
		if !found {
			t.Errorf("no completion row for %s", group)
		}
	}
	byProject := metrics.CompletionRate(in, crng, "project", deferrals)
	if len(byProject) != 1 || byProject[0].Due != 24 || byProject[0].OnTime != 16 || byProject[0].Late != 7 || byProject[0].Overdue != 1 || byProject[0].Rate == nil {
		t.Fatalf("by project = %+v", byProject)
	}
	near(t, "completion rate", *byProject[0].Rate, 0.67)

	// Epics: Checkout flow 7 of 9 done (31 of 38 points), Payments platform 8 of 10 (35 of 42).
	epics, err := st.ListEpics(ctx, plt.ID)
	if err != nil || len(epics) != 2 {
		t.Fatalf("epics = %+v (%v)", epics, err)
	}
	for _, e := range epics {
		var total, done, tp, dp, rem int
		switch e.Title {
		case "Checkout flow":
			total, done, tp, dp, rem = 9, 7, 38, 31, 7
		case "Payments platform":
			total, done, tp, dp, rem = 10, 8, 42, 35, 7
		default:
			t.Errorf("unexpected epic %q", e.Title)
		}
		if e.TotalCount != total || e.DoneCount != done || e.TotalPoints != tp || e.DonePoints != dp || e.RemainingPoints != rem || e.UnestimatedCount != 0 {
			t.Errorf("%s = %+v", e.Title, e)
		}
	}
}
