package httpapi

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/metrics"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

const (
	defaultReportDays = 84 // twelve weeks
	maxReportDays     = 366
	maxDeferralsShown = 200
	velocitySprints   = 12
)

// reportQuery is the parsed filter shared by the flow reports (FR-35).
type reportQuery struct {
	filter  store.MetricsFilter
	rng     metrics.Range
	ranged  bool // from or to was given explicitly
	groupBy string
	now     time.Time
	// projects are the keys asked for, echoed back.
	projects []string
}

// reportScope is echoed back so a page can show what it is looking at.
type reportScope struct {
	From     string   `json:"from"`
	To       string   `json:"to"`
	Projects []string `json:"projects"`
}

func (q reportQuery) scope() reportScope {
	return reportScope{From: q.rng.From.Format(metrics.DateLayout), To: q.rng.To.Format(metrics.DateLayout), Projects: q.projects}
}

func (s *Server) parseReportQuery(w http.ResponseWriter, r *http.Request) (reportQuery, bool) {
	v := r.URL.Query()
	q := reportQuery{now: time.Now().UTC(), groupBy: "team"}
	today := metrics.Day(q.now)

	q.rng.To = today
	if raw := v.Get("to"); raw != "" {
		t, err := time.Parse(metrics.DateLayout, raw)
		if err != nil {
			problem(w, http.StatusBadRequest, "to must be a date like 2026-01-31")
			return q, false
		}
		q.rng.To, q.ranged = t, true
	}
	q.rng.From = q.rng.To.AddDate(0, 0, 1-defaultReportDays)
	if raw := v.Get("from"); raw != "" {
		t, err := time.Parse(metrics.DateLayout, raw)
		if err != nil {
			problem(w, http.StatusBadRequest, "from must be a date like 2026-01-01")
			return q, false
		}
		q.rng.From, q.ranged = t, true
	}
	if q.rng.From.After(q.rng.To) {
		problem(w, http.StatusBadRequest, "from must not be after to")
		return q, false
	}
	if q.rng.Days() > maxReportDays {
		problem(w, http.StatusBadRequest, fmt.Sprintf("the date range can span at most %d days", maxReportDays))
		return q, false
	}

	for _, key := range v["project"] {
		p, err := s.Store.ProjectByKey(r.Context(), s.OrgID, key)
		if err != nil {
			problem(w, http.StatusBadRequest, fmt.Sprintf("unknown project %q", key))
			return q, false
		}
		q.filter.ProjectIDs = append(q.filter.ProjectIDs, p.ID)
		q.projects = append(q.projects, p.Key)
	}
	if raw := v.Get("team"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			problem(w, http.StatusBadRequest, "team must be a team id")
			return q, false
		}
		q.filter.TeamID = &id
	}
	for _, t := range v["type"] {
		if !domain.TicketType(t).Valid() || domain.TicketType(t) == domain.TypeEpic {
			problem(w, http.StatusBadRequest, fmt.Sprintf("type %q is not a ticket type the reports cover", t))
			return q, false
		}
		q.filter.Types = append(q.filter.Types, t)
	}
	if raw := v.Get("board_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			problem(w, http.StatusBadRequest, "board_id must be a board id")
			return q, false
		}
		q.filter.BoardID = &id
	}
	switch g := v.Get("group_by"); g {
	case "":
	case "team", "project":
		q.groupBy = g
	default:
		problem(w, http.StatusBadRequest, "group_by must be team or project")
		return q, false
	}
	return q, true
}

// flowReport serves a report computed from ticket histories.
func (s *Server) flowReport(compute func(in metrics.Input, q reportQuery) any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.parseReportQuery(w, r)
		if !ok {
			return
		}
		in, err := s.Store.MetricsInput(r.Context(), s.OrgID, q.filter, q.now)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, compute(in, q))
	}
}

func (s *Server) reportRoutes() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"throughput": s.flowReport(func(in metrics.Input, q reportQuery) any {
			b := metrics.Throughput(in, q.rng)
			return map[string]any{"range": q.scope(), "buckets": b}
		}),
		"cycle-time": s.flowReport(func(in metrics.Input, q reportQuery) any {
			return struct {
				Range    reportScope `json:"range"`
				Statuses []string    `json:"cycle_time_statuses"`
				metrics.Distribution
			}{q.scope(), cycleStatusNames(in), metrics.CycleTimes(in, q.rng)}
		}),
		"lead-time": s.flowReport(func(in metrics.Input, q reportQuery) any {
			return struct {
				Range reportScope `json:"range"`
				metrics.Distribution
			}{q.scope(), metrics.LeadTimes(in, q.rng)}
		}),
		"cfd": s.flowReport(func(in metrics.Input, q reportQuery) any {
			return struct {
				Range reportScope `json:"range"`
				metrics.CFD
			}{q.scope(), metrics.CumulativeFlow(in, q.rng)}
		}),
		"time-in-status": s.flowReport(func(in metrics.Input, q reportQuery) any {
			rows := metrics.TimeInStatus(in, q.rng)
			var bottleneck *string
			for _, r := range rows {
				if r.Bottleneck {
					name := r.Status
					bottleneck = &name
				}
			}
			return map[string]any{"range": q.scope(), "statuses": rows, "bottleneck": bottleneck, "min_visits": metrics.MinBottleneckVisits}
		}),
		"created-vs-resolved": s.flowReport(func(in metrics.Input, q reportQuery) any {
			return map[string]any{"range": q.scope(), "buckets": metrics.CreatedVsResolved(in, q.rng)}
		}),
		"age": s.flowReport(func(in metrics.Input, q reportQuery) any {
			return metrics.AverageAge(in)
		}),
		"workload": s.flowReport(func(in metrics.Input, q reportQuery) any {
			return map[string]any{"rows": metrics.Workload(in)}
		}),
	}
}

// cycleStatusNames lists, in workflow order, the distinct names of the statuses
// that start the cycle-time clock.
func cycleStatusNames(in metrics.Input) []string {
	pos := map[string]int{}
	for id := range in.CycleStatus {
		st := in.Statuses[id]
		if p, seen := pos[st.Name]; !seen || st.Position < p {
			pos[st.Name] = st.Position
		}
	}
	names := make([]string, 0, len(pos))
	for n := range pos {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if pos[names[i]] != pos[names[j]] {
			return pos[names[i]] < pos[names[j]]
		}
		return names[i] < names[j]
	})
	return names
}

func (s *Server) completionRate(w http.ResponseWriter, r *http.Request) {
	q, ok := s.parseReportQuery(w, r)
	if !ok {
		return
	}
	in, err := s.Store.MetricsInput(r.Context(), s.OrgID, q.filter, q.now)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	deferrals, err := s.Store.Deferrals(r.Context(), s.OrgID, q.filter, q.rng.From, q.rng.To)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"range": q.scope(), "group_by": q.groupBy,
		"rows": metrics.CompletionRate(in, q.rng, q.groupBy, deferrals),
	})
}

func (s *Server) deferrals(w http.ResponseWriter, r *http.Request) {
	q, ok := s.parseReportQuery(w, r)
	if !ok {
		return
	}
	items, err := s.Store.Deferrals(r.Context(), s.OrgID, q.filter, q.rng.From, q.rng.To)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	total := len(items)
	if total > maxDeferralsShown {
		items = items[:maxDeferralsShown]
	}
	writeJSON(w, http.StatusOK, map[string]any{"range": q.scope(), "total": total, "items": items})
}

// velocity needs one project, because a sprint belongs to one.
func (s *Server) velocity(w http.ResponseWriter, r *http.Request) {
	q, ok := s.parseReportQuery(w, r)
	if !ok {
		return
	}
	if len(q.filter.ProjectIDs) != 1 {
		problem(w, http.StatusBadRequest, "velocity is per project: give exactly one project")
		return
	}
	sprints, err := s.Store.ListSprints(r.Context(), s.OrgID, q.filter.ProjectIDs[0])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var closed []metrics.SprintIn
	for _, sp := range sprints {
		if sp.State != domain.SprintClosed || sp.CompletedAt == nil {
			continue
		}
		if d := metrics.Day(*sp.CompletedAt); q.ranged && (d.Before(q.rng.From) || d.After(q.rng.To)) {
			continue
		}
		closed = append(closed, metrics.SprintIn{
			ID: sp.ID, Name: sp.Name, StartsOn: sp.StartsOn, EndsOn: sp.EndsOn, CompletedAt: *sp.CompletedAt,
			CommittedPoints: deref(sp.CommittedPoints), CompletedPoints: deref(sp.CompletedPoints),
			CommittedCount: deref(sp.CommittedCount), CompletedCount: deref(sp.CompletedCount),
		})
	}
	rows := metrics.Velocity(closed)
	if len(rows) > velocitySprints {
		rows = rows[len(rows)-velocitySprints:]
	}
	var avg float64
	if n := len(rows); n > 0 {
		avg = rows[n-1].TrailingAverage
	}
	writeJSON(w, http.StatusOK, map[string]any{"sprints": rows, "average": avg, "window": metrics.VelocityWindow})
}

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func (s *Server) sprintProgress(w http.ResponseWriter, r *http.Request) {
	sp, _, ok := s.loadSprint(w, r)
	if !ok {
		return
	}
	in, _, err := s.Store.SprintProgressInput(r.Context(), s.OrgID, sp.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := metrics.SprintProgress(in.Window, in.Members, in.Tickets, in.Statuses, time.Now().UTC())
	writeJSON(w, http.StatusOK, map[string]any{"sprint": sp, "committed": p.Committed, "days": p.Days})
}

func (s *Server) sprintReport(w http.ResponseWriter, r *http.Request) {
	sp, _, ok := s.loadSprint(w, r)
	if !ok {
		return
	}
	rep, err := s.Store.SprintReport(r.Context(), s.OrgID, sp.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) epicReport(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok {
		return
	}
	rep, err := s.Store.EpicReport(r.Context(), p.ID, number)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) setCycleStatuses(w http.ResponseWriter, r *http.Request) {
	b, p, ok := s.loadBoard(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	var req struct {
		StatusIDs []int64 `json:"status_ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	updated, err := s.Store.SetBoardCycleStatuses(r.Context(), s.OrgID, b.ID, req.StatusIDs)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}
