package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/store"
)

// runBenchLive measures a live stream, the grooming session's or a retro's: it
// opens one stream per simulated person, has the facilitator change the session
// (or add a card to the retro) round after round, and times how long each
// person's stream takes to hear of it. It also times what the people do at once
// while all the streams are open: votes in a session, cards in a retro. It
// fails if any stream misses a change, any call fails, or the 95th percentile
// of the fan-out is over the limit. With --refetch each person also reads the
// board again on every event, as the web page does, so the cost of everyone
// doing so at once shows too. Uses the LOAD project and accounts (see
// `gsd seed-load`).
func runBenchLive(args []string) error {
	fs := flag.NewFlagSet("bench-live", flag.ContinueOnError)
	base := fs.String("url", envOr("GSD_URL", "http://localhost:8080"), "the server's address")
	users := fs.Int("users", 30, "simulated people, each holding one live stream (1 to 40)")
	rounds := fs.Int("rounds", 20, "how many times the facilitator changes the session")
	limit := fs.Duration("fanout-p95", time.Second, "the limit for how long a change takes to reach a stream (95th percentile)")
	target := fs.String("target", "grooming", "what to watch: grooming or retro")
	refetch := fs.Bool("refetch", true, "have each person refetch the session after events, as the web page does (one read at a time, at most every 250 ms)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *users < 1 || *users > store.LoadUsers {
		return fmt.Errorf("--users must be from 1 to %d", store.LoadUsers)
	}
	if *rounds < 1 {
		return fmt.Errorf("--rounds must be at least 1")
	}
	if *target != "grooming" && *target != "retro" {
		return fmt.Errorf("--target must be grooming or retro")
	}

	b := &bench{base: strings.TrimRight(*base, "/"), samples: map[string]*sampleSet{}}
	admin, err := b.signIn(store.LoadEmail(0))
	if err != nil {
		return fmt.Errorf("sign in %s: %w (is the server up, and was `gsd seed-load` run?)", store.LoadEmail(0), err)
	}
	people := make([]*person, *users)
	for i := range people {
		if people[i], err = b.signIn(store.LoadEmail(i + 1)); err != nil {
			return fmt.Errorf("sign in %s: %w", store.LoadEmail(i+1), err)
		}
	}

	// What is watched, what a person re-reads on an event, what the facilitator
	// changes, and what everyone does at once.
	var path, readPath string
	var change func(round int) (int, []byte, error)
	var act func(i int, p *person, round int) (time.Duration, int, error)
	if *target == "retro" {
		var cleanup func()
		var err error
		if path, readPath, change, act, cleanup, err = b.setupRetroBench(admin); err != nil {
			return err
		}
		defer cleanup()
	} else {
		var cleanup func()
		var err error
		if path, readPath, change, act, cleanup, err = b.setupGroomingBench(admin); err != nil {
			return err
		}
		defer cleanup()
	}

	// One stream per person. Each notes when every "changed" event arrives.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	streams := make([]chan time.Time, len(people))
	var open sync.WaitGroup
	var refetchMu sync.Mutex
	var refetches []time.Duration
	var refetchErrs int
	for i, p := range people {
		streams[i] = make(chan time.Time, 1024)
		open.Add(1)
		go func(p *person, out chan time.Time) {
			once := sync.Once{}
			var pending, fetching atomic.Bool
			req, _ := http.NewRequestWithContext(ctx, "GET", b.base+"/api/v1"+path+"/events", nil)
			resp, err := (&http.Client{Jar: p.http.Jar}).Do(req) // no timeout: the stream is meant to stay open
			if err != nil || resp.StatusCode != http.StatusOK {
				once.Do(open.Done)
				close(out)
				return
			}
			defer resp.Body.Close()
			sc := bufio.NewScanner(resp.Body)
			for sc.Scan() {
				if strings.HasPrefix(sc.Text(), "event: changed") {
					select {
					case out <- time.Now():
					default:
					}
					if *refetch {
						pending.Store(true)
						if fetching.CompareAndSwap(false, true) {
							go func() { // off the reading loop, so it cannot delay the next event
								defer fetching.Store(false)
								for pending.Swap(false) { // as the web page does: one read at a time, changes meanwhile folded into one more
									d, status, _, err := b.call(p, "GET", readPath, nil)
									refetchMu.Lock()
									if err != nil || status != http.StatusOK {
										refetchErrs++
									} else {
										refetches = append(refetches, d)
									}
									refetchMu.Unlock()
									time.Sleep(250 * time.Millisecond) // and never more often than that
								}
							}()
						}
					}
					once.Do(open.Done) // the first event proves the stream is up
				}
			}
			once.Do(open.Done)
			close(out)
		}(p, streams[i])
	}
	open.Wait()
	settle := func() { // let a burst of events finish, then forget them
		time.Sleep(300 * time.Millisecond)
		for _, s := range streams {
			for len(s) > 0 {
				<-s
			}
		}
	}
	settle()

	fmt.Printf("Measuring %s with %d live streams over %d changes...\n", b.base, len(people), *rounds)
	var fan []time.Duration
	var missed int
	var votes []time.Duration
	var voteErrs int
	for r := 0; r < *rounds; r++ {
		// A change by the facilitator: every stream should hear of it.
		t0 := time.Now()
		if status, body, err := change(r); err != nil || status/100 != 2 {
			return fmt.Errorf("change %d: HTTP %d %v %s", r, status, err, body)
		}
		for _, s := range streams {
			select {
			case at, ok := <-s:
				if !ok {
					missed++
					continue
				}
				fan = append(fan, at.Sub(t0))
			case <-time.After(5 * time.Second):
				missed++
			}
		}
		settle()

		// Everyone acts at once, with all the streams open.
		var wg sync.WaitGroup
		var mu sync.Mutex
		for i, p := range people {
			wg.Add(1)
			go func(i int, p *person) {
				defer wg.Done()
				d, status, err := act(i, p, r)
				mu.Lock()
				defer mu.Unlock()
				if err != nil || status/100 != 2 {
					voteErrs++
					return
				}
				votes = append(votes, d)
			}(i, p)
		}
		wg.Wait()
		settle()
	}

	sort.Slice(fan, func(i, j int) bool { return fan[i] < fan[j] })
	sort.Slice(votes, func(i, j int) bool { return votes[i] < votes[j] })
	fmt.Printf("\n%-44s %7s %9s %9s %9s\n", "", "count", "p50", "p95", "max")
	fmt.Printf("%-44s %7d %9s %9s %9s\n", "change reaching a stream", len(fan), ms(pct(fan, .5)), ms(pct(fan, .95)), ms(pct(fan, 1)))
	fmt.Printf("%-44s %7d %9s %9s %9s\n", *target+" action while all streams are open", len(votes), ms(pct(votes, .5)), ms(pct(votes, .95)), ms(pct(votes, 1)))
	refetchMu.Lock()
	sort.Slice(refetches, func(i, j int) bool { return refetches[i] < refetches[j] })
	if *refetch {
		fmt.Printf("%-44s %7d %9s %9s %9s\n", "refetch after an event", len(refetches), ms(pct(refetches, .5)), ms(pct(refetches, .95)), ms(pct(refetches, 1)))
	}
	nRefetchErrs := refetchErrs
	refetchMu.Unlock()
	fmt.Printf("\n%d changes missed by a stream, %d actions failed, %d refetches failed\n", missed, voteErrs, nRefetchErrs)
	switch {
	case missed > 0:
		return fmt.Errorf("%d changes never reached a stream", missed)
	case voteErrs > 0:
		return fmt.Errorf("%d actions failed", voteErrs)
	case nRefetchErrs > 0:
		return fmt.Errorf("%d refetches failed", nRefetchErrs)
	case pct(fan, .95) > *limit:
		return fmt.Errorf("fan-out 95th percentile %s is over the %s limit", ms(pct(fan, .95)), *limit)
	}
	fmt.Println("PASS")
	return nil
}

// mustJSON makes a call, requires the status, and decodes the answer into out (if non-nil).
func (b *bench) mustJSON(p *person, method, path string, body any, want int, out any) error {
	_, status, raw, err := b.call(p, method, path, body)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	if status != want {
		return fmt.Errorf("%s %s = HTTP %d, want %d: %s", method, path, status, want, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// setupGroomingBench makes a running session of three tickets with the first
// open. The facilitator re-opens tickets in turn; everyone votes.
func (b *bench) setupGroomingBench(admin *person) (path, readPath string, change func(int) (int, []byte, error), act func(int, *person, int) (time.Duration, int, error), cleanup func(), err error) {
	var list struct {
		Items []struct {
			Key string `json:"key"`
		} `json:"items"`
	}
	if err = b.mustJSON(admin, "GET", "/projects/"+store.LoadProjectKey+"/tickets?limit=3", nil, http.StatusOK, &list); err != nil {
		return
	}
	if len(list.Items) < 3 {
		err = fmt.Errorf("the %s project needs at least 3 tickets", store.LoadProjectKey)
		return
	}
	keys := []string{list.Items[0].Key, list.Items[1].Key, list.Items[2].Key}
	var sess struct {
		ID int64 `json:"id"`
	}
	name := fmt.Sprintf("Live bench %d", time.Now().UnixNano())
	if err = b.mustJSON(admin, "POST", "/projects/"+store.LoadProjectKey+"/grooming-sessions", map[string]string{"name": name}, http.StatusCreated, &sess); err != nil {
		return
	}
	path = fmt.Sprintf("/grooming-sessions/%d", sess.ID)
	readPath = path
	cleanup = func() { // leave nothing behind
		_, _, _, _ = b.call(admin, "POST", path+"/close", nil) // best effort: the run is over either way
		_, _, _, _ = b.call(admin, "DELETE", path, nil)
	}
	if err = b.mustJSON(admin, "POST", path+"/tickets", map[string]any{"keys": keys}, http.StatusOK, nil); err != nil {
		cleanup()
		return
	}
	if err = b.mustJSON(admin, "POST", path+"/start", nil, http.StatusOK, nil); err != nil {
		cleanup()
		return
	}
	change = func(r int) (int, []byte, error) {
		_, status, body, err := b.call(admin, "POST", path+"/tickets/"+keys[r%len(keys)]+"/open", nil)
		return status, body, err
	}
	act = func(i int, p *person, r int) (time.Duration, int, error) {
		card := []int{1, 2, 3, 5, 8, 13}[i%6]
		d, status, _, err := b.call(p, "PUT", path+"/tickets/"+keys[r%len(keys)]+"/vote", map[string]int{"points": card})
		return d, status, err
	}
	return
}

// setupRetroBench starts a retro on a sprint of the LOAD project that has none.
// The facilitator writes a card; everyone writes a card at once.
func (b *bench) setupRetroBench(admin *person) (path, readPath string, change func(int) (int, []byte, error), act func(int, *person, int) (time.Duration, int, error), cleanup func(), err error) {
	var sprints struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	if err = b.mustJSON(admin, "GET", "/projects/"+store.LoadProjectKey+"/sprints", nil, http.StatusOK, &sprints); err != nil {
		return
	}
	var retro struct {
		ID int64 `json:"id"`
	}
	for _, sp := range sprints.Items {
		_, status, raw, cerr := b.call(admin, "POST", fmt.Sprintf("/sprints/%d/retro", sp.ID), nil)
		if cerr != nil {
			err = cerr
			return
		}
		if status == http.StatusCreated {
			err = json.Unmarshal(raw, &retro)
			break
		}
	}
	if err != nil || retro.ID == 0 {
		if err == nil {
			err = fmt.Errorf("every sprint of %s already has a retro; delete one, or reseed", store.LoadProjectKey)
		}
		return
	}
	path = fmt.Sprintf("/retros/%d", retro.ID)
	readPath = path + "/board"
	cleanup = func() { _, _, _, _ = b.call(admin, "DELETE", path, nil) }
	card := func(p *person, body string) (time.Duration, int, []byte, error) {
		return b.call(p, "POST", path+"/cards", map[string]string{"column": "keep", "body": body})
	}
	change = func(r int) (int, []byte, error) {
		_, status, body, err := card(admin, fmt.Sprintf("facilitator %d", r))
		return status, body, err
	}
	act = func(i int, p *person, r int) (time.Duration, int, error) {
		d, status, _, err := card(p, fmt.Sprintf("person %d round %d", i, r))
		return d, status, err
	}
	return
}
