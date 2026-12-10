package metrics

import (
	"testing"
	"time"
)

// retroFixture is a closed sprint, Jan 5 00:00 to Jan 16 00:00. Points are
// "start/end". Alice holds A, B, E; Bob holds C; F has no one.
//
//	A  story, committed 5/5, done Jan 9
//	B  bug (made Jan 1), committed 3/5, done Jan 12
//	C  story, committed 8/8, still in progress, carried once to "Sprint 2"
//	D  story, committed 2, removed Jan 8
//	E  bug (made Jan 8), added Jan 8 at 3/3, done Jan 10
//	F  task, added Jan 9, unestimated, still to do
func retroFixture() ([]SprintTicket, time.Time) {
	alice, bob := ptr(int64(1)), ptr(int64(2))
	mk := func(id int64, key, typ string, who *int64, name string, created time.Time, resolved *time.Time, status int64, moves ...Move) Ticket {
		return Ticket{ID: id, Key: key, Title: key, Type: typ, AssigneeID: who, Assignee: name, CreatedAt: created, ResolvedAt: resolved, StatusID: status, Moves: moves}
	}
	ts := []SprintTicket{
		{Ticket: mk(1, "A-1", "story", alice, "Alice", at(1, 0), ptr(at(9, 0)), stDone, mv(5, 0, stToDo), mv(6, 0, stProgress), mv(9, 0, stDone)),
			Committed: true, StartPoints: ptr(5), Points: ptr(5), Completed: true},
		{Ticket: mk(2, "A-2", "bug", alice, "Alice", at(1, 0), ptr(at(12, 0)), stDone, mv(5, 0, stToDo), mv(7, 0, stProgress), mv(12, 0, stDone)),
			Committed: true, StartPoints: ptr(3), Points: ptr(5), Completed: true},
		{Ticket: mk(3, "A-3", "story", ptr(int64(2)), "Bob", at(1, 0), nil, stProgress, mv(5, 0, stToDo), mv(6, 12, stProgress)),
			Committed: true, StartPoints: ptr(8), Points: ptr(8), Carried: 1, Destination: "Sprint 2"},
		{Ticket: mk(4, "A-4", "story", alice, "Alice", at(1, 0), nil, stToDo, mv(5, 0, stToDo)),
			Committed: true, StartPoints: ptr(2), Points: ptr(2), RemovedAt: ptr(at(8, 0))},
		{Ticket: mk(5, "A-5", "bug", alice, "Alice", at(8, 0), ptr(at(10, 0)), stDone, mv(8, 0, stToDo), mv(8, 12, stProgress), mv(10, 0, stDone)),
			AddedAt: ptr(at(8, 6)), StartPoints: ptr(3), Points: ptr(3), Completed: true},
		{Ticket: mk(6, "A-6", "task", nil, "", at(9, 0), nil, stToDo, mv(9, 0, stToDo)),
			AddedAt: ptr(at(9, 6))},
	}
	_ = bob
	return ts, at(16, 0)
}

func TestSprintFiguresAndRatios(t *testing.T) {
	ts, _ := retroFixture()
	f := SprintFigures(ts)
	// Committed: 5+3+8+2 = 18 points, 4 tickets. Delivered commitments use the
	// points at the start: A 5 + B 3 = 8, 2 tickets.
	want := Figures{
		Committed: Amount{4, 18}, DeliveredCommitted: Amount{2, 8},
		Added: Amount{2, 3}, Removed: Amount{1, 2},
		Completed: Amount{3, 13}, NotCompleted: Amount{2, 8},
	}
	if f != want {
		t.Fatalf("figures = %+v, want %+v", f, want)
	}
	sd, co, sa := f.SayDo(), f.CarryOver(), f.ScopeAdded()
	close2(t, "say/do points", *sd.Points, 0.44)      // 8/18
	close2(t, "say/do count", *sd.Count, 0.5)         // 2/4
	close2(t, "carry-over points", *co.Points, 0.38)  // 8/(18+3)
	close2(t, "carry-over count", *co.Count, 0.33)    // 2/(4+2)
	close2(t, "scope added points", *sa.Points, 0.17) // 3/18
	close2(t, "scope added count", *sa.Count, 0.5)    // 2/4
}

func TestRatiosAreAbsentWithNothingCommitted(t *testing.T) {
	var f Figures
	if r := f.SayDo(); r.Points != nil || r.Count != nil {
		t.Errorf("say/do with no commitment = %+v, want absent", r)
	}
	if r := f.CarryOver(); r.Points != nil {
		t.Errorf("carry-over of nothing = %+v, want absent", r)
	}
	if r := (SprintFigures(nil)).ScopeAdded(); r.Points != nil {
		t.Errorf("scope added of nothing = %+v, want absent", r)
	}
}

func TestScopeChange(t *testing.T) {
	ts, _ := retroFixture()
	s := ScopeChange(ts)
	if s.Added != (Amount{2, 3}) || s.Removed != (Amount{1, 2}) {
		t.Errorf("added %+v removed %+v", s.Added, s.Removed)
	}
	// Committed tickets that stayed: A 5-5, B 5-3 = +2, C 8-8.
	if s.NetReestimate != 2 {
		t.Errorf("net re-estimate = %d, want 2", s.NetReestimate)
	}
	close2(t, "added %", *s.AddedPercent, 0.17)
	if len(s.Timeline) != 2 {
		t.Fatalf("timeline = %+v", s.Timeline)
	}
	if d := s.Timeline[0]; d.Date != "2026-01-08" || d.Added != 1 || d.AddedPoints != 3 || d.Removed != 1 || d.RemovedPoints != 2 {
		t.Errorf("Jan 8 = %+v", d)
	}
	if d := s.Timeline[1]; d.Date != "2026-01-09" || d.Added != 1 || d.AddedPoints != 0 || d.Removed != 0 {
		t.Errorf("Jan 9 = %+v", d)
	}
}

func TestSprintTimeInLaneAndCycle(t *testing.T) {
	ts, end := retroFixture()
	w := SprintWindow{StartedAt: at(5, 0), ClosedAt: &end}
	r, until := SprintWindowOf(w, at(20, 0))
	if r.From != at(5, 0) || r.To != at(16, 0) || !until.Equal(end) {
		t.Fatalf("window = %v %v", r, until)
	}
	in := SprintInput(ts, statuses(), map[int64]bool{stProgress: true}, until)
	if len(in.Tickets) != 5 {
		t.Fatalf("removed ticket must not count: %d tickets", len(in.Tickets))
	}
	lanes := TimeInLane(in, r)
	// To Do: A 1 + B 2 + C 1.5 + E 0.5 + F 7 = 12 days, 5 visits.
	// In Progress: A 3 + B 5 + C 9.5 + E 1.5 = 19 days, 4 visits (avg 4.75).
	byName := map[string]LaneRow{}
	for _, l := range lanes {
		byName[l.Status] = l
	}
	close2(t, "to do days", byName["To Do"].TotalDays, 12)
	close2(t, "in progress days", byName["In Progress"].TotalDays, 19)
	close2(t, "in progress avg", byName["In Progress"].AvgDays, 4.75)
	close2(t, "to do share", byName["To Do"].Share, 0.39)
	close2(t, "in progress share", byName["In Progress"].Share, 0.61)
	if !byName["In Progress"].Bottleneck {
		t.Error("In Progress, with four visits, should be the bottleneck")
	}
	if _, ok := byName["Code Review"]; ok {
		t.Error("a status nobody entered should not appear")
	}

	c := SprintCycle(in, r)
	// First entry to In Progress until resolved: A 3d, B 5d, E 1.5d.
	if c.Summary.Count != 3 {
		t.Fatalf("cycle count = %d, want 3", c.Summary.Count)
	}
	close2(t, "median", c.Summary.Median, 3)
	if len(c.Slowest) != 3 || c.Slowest[0].Key != "A-2" || c.Slowest[0].Average != 0 {
		t.Errorf("slowest = %+v", c.Slowest)
	}
}

func TestSprintWorkloadAndMix(t *testing.T) {
	ts, _ := retroFixture()
	load := SprintWorkload(ts)
	if len(load) != 3 {
		t.Fatalf("workload = %+v", load)
	}
	// Alice finished A 5, B 5, E 3 (the removed D is left out); Bob has C open;
	// the unassigned F is last and unestimated.
	if a := load[0]; a.Name != "Alice" || a.DonePoints != 13 || a.DoneCount != 3 || a.OpenCount != 0 {
		t.Errorf("alice = %+v", a)
	}
	if b := load[1]; b.Name != "Bob" || b.OpenPoints != 8 || b.OpenCount != 1 {
		t.Errorf("bob = %+v", b)
	}
	if u := load[2]; u.Name != "Unassigned" || u.Unestimated != 1 || u.OpenCount != 1 {
		t.Errorf("unassigned = %+v", u)
	}

	m := WorkMix(ts, at(5, 0))
	// Two bugs finished (5 + 3 points) and one story (5); one bug was reported
	// after the start (E).
	if len(m.Done) != 2 || m.Done[0] != (TypeShare{"bug", 2, 8}) || m.Done[1] != (TypeShare{"story", 1, 5}) {
		t.Errorf("mix = %+v", m.Done)
	}
	if m.BugsCreated != 1 || m.BugsDone != 2 {
		t.Errorf("bugs created %d done %d", m.BugsCreated, m.BugsDone)
	}
	if got := Unestimated(ts); len(got) != 1 || got[0] != "A-6" {
		t.Errorf("unestimated = %v", got)
	}
}

func TestTicketRows(t *testing.T) {
	ts, end := retroFixture()
	rows := TicketRows(ts, statuses(), end)
	order := ""
	for _, r := range rows {
		order += r.Key + ":" + r.Group + " "
	}
	// Committed first (unfinished before finished), then added, then removed.
	if want := "A-3:committed A-1:committed A-2:committed A-6:added A-5:added A-4:removed "; order != want {
		t.Errorf("order = %q, want %q", order, want)
	}
	c := rows[0]
	if c.Carried != 1 || c.Destination != "Sprint 2" || c.DaysInStatus == nil {
		t.Fatalf("carried ticket = %+v", c)
	}
	// In Progress since Jan 6 12:00 until Jan 16 00:00.
	close2(t, "days in status", *c.DaysInStatus, 9.5)
	if rows[1].DaysInStatus != nil || rows[1].Points == nil {
		t.Errorf("a finished ticket has no wait: %+v", rows[1])
	}
	if rows[5].Completed {
		t.Error("a removed ticket is not completed")
	}
}

func TestTrendKeepsTheLastSixOldestFirst(t *testing.T) {
	var past []PastSprint
	for i := 1; i <= 8; i++ {
		past = append(past, PastSprint{
			ID: int64(i), Name: "S", CompletedAt: at(i, 0),
			Figures: Figures{Committed: Amount{1, 10}, DeliveredCommitted: Amount{1, i}, Completed: Amount{1, i}},
		})
	}
	// Given out of order on purpose.
	past[0], past[7] = past[7], past[0]
	rows := Trend(past, time.Time{})
	if len(rows) != 6 || rows[0].SprintID != 3 || rows[5].SprintID != 8 {
		t.Fatalf("trend = %+v", rows)
	}
	close2(t, "say/do of sprint 8", *rows[5].SayDo, 0.8)
	if rows[5].Velocity != 8 {
		t.Errorf("velocity = %d", rows[5].Velocity)
	}
	// Reading sprint 5 against its own history leaves out the later ones.
	if got := Trend(past, at(5, 0)); len(got) != 5 || got[4].SprintID != 5 {
		t.Errorf("up to sprint 5 = %+v", got)
	}
	// Nothing committed: the ratios are absent, not zero.
	if got := Trend([]PastSprint{{ID: 1, CompletedAt: at(1, 0)}}, time.Time{}); got[0].SayDo != nil || got[0].CarryOver != nil {
		t.Errorf("empty sprint = %+v", got[0])
	}
}
