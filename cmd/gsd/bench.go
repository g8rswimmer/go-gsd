package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/cookiejar"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/store"
)

// runBench measures a running server the way a team uses it: many people, each
// pausing between actions, doing a mix of board, ticket, report, and write
// calls against the LOAD project (see `gsd seed-load`). It prints the response
// times per call and fails if a board interaction's 95th percentile is over
// the limit (NFR-1: 200 ms) or any call fails.
func runBench(args []string) error {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	base := fs.String("url", envOr("GSD_URL", "http://localhost:8080"), "the server's address")
	users := fs.Int("users", 30, "simulated people, each signed in as its own load account (1 to 40)")
	dur := fs.Duration("duration", 30*time.Second, "how long to measure")
	think := fs.Duration("think", 300*time.Millisecond, "average pause between one person's actions")
	limit := fs.Duration("board-p95", 200*time.Millisecond, "the limit for board interactions' 95th percentile")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *users < 1 || *users > store.LoadUsers {
		return fmt.Errorf("--users must be from 1 to %d", store.LoadUsers)
	}

	b := &bench{base: strings.TrimRight(*base, "/"), samples: map[string]*sampleSet{}}
	people := make([]*person, *users)
	for i := range people {
		p, err := b.signIn(store.LoadEmail(i + 1))
		if err != nil {
			return fmt.Errorf("sign in %s: %w (is the server up, and was `gsd seed-load` run?)", store.LoadEmail(i+1), err)
		}
		people[i] = p
	}
	if err := b.discover(people[0]); err != nil {
		return err
	}
	for i, p := range people { // each person works on their own slice of tickets, so they do not collide
		p.pool = b.pool.slice(i, len(people))
		p.rng = rand.New(rand.NewSource(int64(i) + 1))
	}

	fmt.Printf("Measuring %s with %d people for %s (think time about %s)...\n", b.base, len(people), *dur, *think)
	ctx, cancel := context.WithTimeout(context.Background(), *dur)
	defer cancel()
	var wg sync.WaitGroup
	for _, p := range people {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				p.act(b)
				select {
				case <-ctx.Done():
				case <-time.After(time.Duration(float64(*think) * (0.5 + p.rng.Float64()))):
				}
			}
		}()
	}
	wg.Wait()
	return b.report(*dur, *limit)
}

type bench struct {
	base    string
	mu      sync.Mutex
	samples map[string]*sampleSet
	pool    ticketPool
	boards  struct{ kanban, scrum int64 }
	status  map[string]int64
	sprint  int64
}

type sampleSet struct {
	board  bool
	d      []time.Duration
	errors int
	first  string
}

type person struct {
	http *http.Client
	pool ticketPool
	rng  *rand.Rand
	// where each of this person's tickets sits, for moving them back and forth
	state map[string]string
}

type ticketPool struct{ moving, backlog []string }

func (t ticketPool) slice(i, n int) ticketPool {
	var out ticketPool
	for j := i; j < len(t.moving); j += n {
		out.moving = append(out.moving, t.moving[j])
	}
	for j := i; j < len(t.backlog); j += n {
		out.backlog = append(out.backlog, t.backlog[j])
	}
	return out
}

func (b *bench) signIn(email string) (*person, error) {
	jar, _ := cookiejar.New(nil)
	p := &person{http: &http.Client{Jar: jar, Timeout: 30 * time.Second}, state: map[string]string{}}
	_, status, body, err := b.call(p, "POST", "/auth/login", map[string]string{"email": email, "password": LoadPassword})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d: %s", status, strings.TrimSpace(string(body)))
	}
	return p, nil
}

func (b *bench) call(p *person, method, path string, body any) (time.Duration, int, []byte, error) {
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, b.base+"/api/v1"+path, rd)
	if err != nil {
		return 0, 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	start := time.Now()
	resp, err := p.http.Do(req)
	if err != nil {
		return time.Since(start), 0, nil, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return time.Since(start), resp.StatusCode, out, nil
}

// discover finds the boards, statuses, and tickets the scenarios work with.
func (b *bench) discover(p *person) error {
	get := func(path string, v any) error {
		_, status, body, err := b.call(p, "GET", path, nil)
		if err != nil {
			return err
		}
		if status != http.StatusOK {
			return fmt.Errorf("GET %s = %d: %s", path, status, body)
		}
		return json.Unmarshal(body, v)
	}
	var boards struct {
		Items []struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"items"`
	}
	if err := get("/projects/"+store.LoadProjectKey+"/boards", &boards); err != nil {
		return err
	}
	for _, bd := range boards.Items {
		if bd.Type == "kanban" {
			b.boards.kanban = bd.ID
		} else {
			b.boards.scrum = bd.ID
		}
	}
	var wf struct {
		Statuses []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"statuses"`
	}
	if err := get("/projects/"+store.LoadProjectKey+"/workflow", &wf); err != nil {
		return err
	}
	b.status = map[string]int64{}
	for _, s := range wf.Statuses {
		b.status[s.Name] = s.ID
	}
	var sprints struct {
		Items []struct {
			ID    int64  `json:"id"`
			State string `json:"state"`
		} `json:"items"`
	}
	if err := get("/projects/"+store.LoadProjectKey+"/sprints", &sprints); err != nil {
		return err
	}
	for _, s := range sprints.Items {
		if s.State == "active" {
			b.sprint = s.ID
		}
	}
	if b.boards.kanban == 0 || b.boards.scrum == 0 || b.sprint == 0 || b.status["In Progress"] == 0 {
		return errors.New("the LOAD project is not as `gsd seed-load` makes it")
	}
	keys := func(query string) ([]string, error) {
		var r struct {
			Items []struct {
				Key    string `json:"key"`
				Sprint any    `json:"sprint"`
			} `json:"items"`
		}
		if err := get("/projects/"+store.LoadProjectKey+"/tickets?"+query, &r); err != nil {
			return nil, err
		}
		var out []string
		for _, it := range r.Items {
			if it.Sprint == nil {
				out = append(out, it.Key)
			}
		}
		return out, nil
	}
	var err error
	var plan struct {
		Backlog struct {
			Tickets []struct {
				Key string `json:"key"`
			} `json:"tickets"`
		} `json:"backlog"`
	}
	if err = get(fmt.Sprintf("/boards/%d/planning", b.boards.scrum), &plan); err != nil {
		return err
	}
	for _, t := range plan.Backlog.Tickets {
		b.pool.backlog = append(b.pool.backlog, t.Key)
	}
	for _, name := range []string{"In Progress", "Code Review"} { // earlier runs leave some in either
		more, err := keys(fmt.Sprintf("status_id=%d&limit=200", b.status[name]))
		if err != nil {
			return err
		}
		b.pool.moving = append(b.pool.moving, more...)
	}
	if len(b.pool.moving) < 40 || len(b.pool.backlog) < 40 {
		return fmt.Errorf("too few tickets to work with (%d moving, %d backlog)", len(b.pool.moving), len(b.pool.backlog))
	}
	return nil
}

type scenario struct {
	name   string
	weight int
	board  bool // a board interaction, held to the p95 limit
	run    func(b *bench, p *person) (path string, method string, body any)
}

func reportRange() string {
	to := time.Now().UTC()
	return fmt.Sprintf("project=%s&from=%s&to=%s", store.LoadProjectKey, to.AddDate(0, 0, -89).Format("2006-01-02"), to.Format("2006-01-02"))
}

var terms = []string{"login", "billing", "search", "exports", "notifications", "permissions", "reports", "imports"}

func scenarios(b *bench) []scenario {
	k := store.LoadProjectKey
	return []scenario{
		{"board: kanban board", 10, true, func(b *bench, _ *person) (string, string, any) {
			return fmt.Sprintf("/boards/%d/view", b.boards.kanban), "GET", nil
		}},
		{"board: sprint board", 10, true, func(b *bench, _ *person) (string, string, any) {
			return fmt.Sprintf("/boards/%d/view", b.boards.scrum), "GET", nil
		}},
		{"board: backlog and sprint planning", 6, true, func(b *bench, _ *person) (string, string, any) {
			return fmt.Sprintf("/boards/%d/planning", b.boards.scrum), "GET", nil
		}},
		{"board: move a card", 8, true, func(b *bench, p *person) (string, string, any) {
			key := p.pool.moving[p.rng.Intn(len(p.pool.moving))]
			to := "Code Review"
			if p.state[key] == "Code Review" {
				to = "In Progress"
			}
			p.state[key] = to
			return "/tickets/" + key + "/transition", "POST", map[string]any{"status_id": b.status[to]}
		}},
		{"board: rank a ticket", 4, true, func(b *bench, p *person) (string, string, any) {
			a, c := p.pool.backlog[p.rng.Intn(len(p.pool.backlog))], p.pool.backlog[p.rng.Intn(len(p.pool.backlog))]
			for a == c {
				c = p.pool.backlog[p.rng.Intn(len(p.pool.backlog))]
			}
			return "/tickets/" + a + "/rank", "POST", map[string]any{"before": c}
		}},
		{"tickets: filtered list", 8, false, func(b *bench, p *person) (string, string, any) {
			return fmt.Sprintf("/projects/%s/tickets?status_id=%d&limit=50", k, b.status["In Progress"]), "GET", nil
		}},
		{"tickets: list by assignee", 4, false, func(b *bench, p *person) (string, string, any) {
			return fmt.Sprintf("/projects/%s/tickets?assignee_id=%d&limit=50", k, 1+p.rng.Intn(100)), "GET", nil
		}},
		{"tickets: text search", 4, false, func(b *bench, p *person) (string, string, any) {
			return fmt.Sprintf("/projects/%s/tickets?q=%s&limit=50", k, terms[p.rng.Intn(len(terms))]), "GET", nil
		}},
		{"ticket: open one", 10, false, func(b *bench, p *person) (string, string, any) {
			return "/tickets/" + p.pool.moving[p.rng.Intn(len(p.pool.moving))], "GET", nil
		}},
		{"ticket: history", 4, false, func(b *bench, p *person) (string, string, any) {
			return "/tickets/" + p.pool.moving[p.rng.Intn(len(p.pool.moving))] + "/history", "GET", nil
		}},
		{"ticket: comments", 3, false, func(b *bench, p *person) (string, string, any) {
			return "/tickets/" + p.pool.moving[p.rng.Intn(len(p.pool.moving))] + "/comments", "GET", nil
		}},
		{"report: cycle time", 2, false, func(*bench, *person) (string, string, any) { return "/metrics/cycle-time?" + reportRange(), "GET", nil }},
		{"report: cumulative flow", 2, false, func(*bench, *person) (string, string, any) { return "/metrics/cfd?" + reportRange(), "GET", nil }},
		{"report: throughput", 2, false, func(*bench, *person) (string, string, any) { return "/metrics/throughput?" + reportRange(), "GET", nil }},
		{"report: time in status", 1, false, func(*bench, *person) (string, string, any) {
			return "/metrics/time-in-status?" + reportRange(), "GET", nil
		}},
		{"report: created vs resolved", 1, false, func(*bench, *person) (string, string, any) {
			return "/metrics/created-vs-resolved?" + reportRange(), "GET", nil
		}},
		{"report: workload", 1, false, func(*bench, *person) (string, string, any) { return "/metrics/workload?project=" + k, "GET", nil }},
		{"report: velocity", 1, false, func(*bench, *person) (string, string, any) { return "/metrics/velocity?project=" + k, "GET", nil }},
		{"report: sprint progress", 2, false, func(b *bench, _ *person) (string, string, any) {
			return fmt.Sprintf("/sprints/%d/progress", b.sprint), "GET", nil
		}},
		{"write: create a ticket", 3, false, func(b *bench, p *person) (string, string, any) {
			return "/projects/" + k + "/tickets", "POST", map[string]any{"title": "Bench ticket", "type": "task"}
		}},
		{"write: comment", 3, false, func(b *bench, p *person) (string, string, any) {
			return "/tickets/" + p.pool.moving[p.rng.Intn(len(p.pool.moving))] + "/comments", "POST", map[string]any{"body": "Bench comment"}
		}},
	}
}

var (
	scenarioList []scenario
	totalWeight  int
	scenarioOnce sync.Once
)

func (p *person) act(b *bench) {
	scenarioOnce.Do(func() {
		scenarioList = scenarios(b)
		for _, s := range scenarioList {
			totalWeight += s.weight
		}
	})
	n := p.rng.Intn(totalWeight)
	for _, s := range scenarioList {
		if n -= s.weight; n < 0 {
			path, method, body := s.run(b, p)
			d, status, out, err := b.call(p, method, path, body)
			var failed string
			switch {
			case err != nil:
				failed = err.Error()
			case status >= 400:
				failed = fmt.Sprintf("%s %s = %d: %s", method, path, status, strings.TrimSpace(string(out)))
			}
			b.record(s, d, failed)
			return
		}
	}
}

func (b *bench) record(s scenario, d time.Duration, failed string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	set := b.samples[s.name]
	if set == nil {
		set = &sampleSet{board: s.board}
		b.samples[s.name] = set
	}
	if failed != "" {
		set.errors++
		if set.first == "" {
			set.first = failed
		}
		return
	}
	set.d = append(set.d, d)
}

func pct(d []time.Duration, p float64) time.Duration {
	if len(d) == 0 {
		return 0
	}
	i := int(float64(len(d))*p+0.999999) - 1
	if i < 0 {
		i = 0
	}
	return d[i]
}

func (b *bench) report(dur, limit time.Duration) error {
	names := make([]string, 0, len(b.samples))
	for n := range b.samples {
		names = append(names, n)
	}
	sort.Strings(names)
	fmt.Printf("\n%-38s %7s %9s %9s %9s %9s %6s\n", "call", "count", "p50", "p95", "p99", "max", "errors")
	var total, errs int
	var all, boardAll []time.Duration
	for _, n := range names {
		s := b.samples[n]
		sort.Slice(s.d, func(i, j int) bool { return s.d[i] < s.d[j] })
		fmt.Printf("%-38s %7d %9s %9s %9s %9s %6d\n", n, len(s.d)+s.errors, ms(pct(s.d, .5)), ms(pct(s.d, .95)), ms(pct(s.d, .99)), ms(pct(s.d, 1)), s.errors)
		total += len(s.d) + s.errors
		errs += s.errors
		all = append(all, s.d...)
		if s.board {
			boardAll = append(boardAll, s.d...)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	sort.Slice(boardAll, func(i, j int) bool { return boardAll[i] < boardAll[j] })
	fmt.Printf("\n%d requests in %s (%.0f/s), %d errors\n", total, dur, float64(total)/dur.Seconds(), errs)
	fmt.Printf("all calls:                p50 %s  p95 %s  p99 %s\n", ms(pct(all, .5)), ms(pct(all, .95)), ms(pct(all, .99)))
	fmt.Printf("board interactions:       p50 %s  p95 %s  p99 %s  (limit p95 %s)\n", ms(pct(boardAll, .5)), ms(pct(boardAll, .95)), ms(pct(boardAll, .99)), limit)
	for _, n := range names {
		if s := b.samples[n]; s.errors > 0 {
			fmt.Printf("first failure in %q: %s\n", n, s.first)
		}
	}
	switch {
	case errs > 0:
		return fmt.Errorf("%d requests failed", errs)
	case pct(boardAll, .95) > limit:
		return fmt.Errorf("board interactions' 95th percentile %s is over the %s limit", ms(pct(boardAll, .95)), limit)
	}
	fmt.Println("PASS")
	return nil
}

func ms(d time.Duration) string { return fmt.Sprintf("%.1fms", float64(d.Microseconds())/1000) }
