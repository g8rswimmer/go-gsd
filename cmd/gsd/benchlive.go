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

// runBenchLive measures the grooming live stream: it opens one stream per
// simulated person on a single session, has the facilitator change the session
// round after round, and times how long each person's stream takes to hear of it.
// It also times the votes the people cast while all the streams are open. It
// fails if any stream misses a change, any call fails, or the 95th percentile
// of the fan-out is over the limit. With --refetch each person also reads the
// session again on every event, as the web page does, so the cost of everyone
// doing so at once shows too. Uses the LOAD project and accounts (see
// `gsd seed-load`).
func runBenchLive(args []string) error {
	fs := flag.NewFlagSet("bench-live", flag.ContinueOnError)
	base := fs.String("url", envOr("GSD_URL", "http://localhost:8080"), "the server's address")
	users := fs.Int("users", 30, "simulated people, each holding one live stream (1 to 40)")
	rounds := fs.Int("rounds", 20, "how many times the facilitator changes the session")
	limit := fs.Duration("fanout-p95", time.Second, "the limit for how long a change takes to reach a stream (95th percentile)")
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

	// A session with three tickets, running, with the facilitator's first ticket open.
	var list struct {
		Items []struct {
			Key string `json:"key"`
		} `json:"items"`
	}
	if err := b.mustJSON(admin, "GET", "/projects/"+store.LoadProjectKey+"/tickets?limit=3", nil, http.StatusOK, &list); err != nil {
		return err
	}
	if len(list.Items) < 3 {
		return fmt.Errorf("the %s project needs at least 3 tickets", store.LoadProjectKey)
	}
	keys := []string{list.Items[0].Key, list.Items[1].Key, list.Items[2].Key}
	var sess struct {
		ID int64 `json:"id"`
	}
	name := fmt.Sprintf("Live bench %d", time.Now().UnixNano())
	if err := b.mustJSON(admin, "POST", "/projects/"+store.LoadProjectKey+"/grooming-sessions", map[string]string{"name": name}, http.StatusCreated, &sess); err != nil {
		return err
	}
	path := fmt.Sprintf("/grooming-sessions/%d", sess.ID)
	defer func() { // leave nothing behind
		_, _, _, _ = b.call(admin, "POST", path+"/close", nil) // best effort: the run is over either way
		_, _, _, _ = b.call(admin, "DELETE", path, nil)
	}()
	if err := b.mustJSON(admin, "POST", path+"/tickets", map[string]any{"keys": keys}, http.StatusOK, nil); err != nil {
		return err
	}
	if err := b.mustJSON(admin, "POST", path+"/start", nil, http.StatusOK, nil); err != nil {
		return err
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
									d, status, _, err := b.call(p, "GET", path, nil)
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
		key := keys[r%len(keys)]
		// A change by the facilitator: every stream should hear of it.
		t0 := time.Now()
		if _, status, body, err := b.call(admin, "POST", path+"/tickets/"+key+"/open", nil); err != nil || status != http.StatusOK {
			return fmt.Errorf("open %s: HTTP %d %v %s", key, status, err, body)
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

		// Everyone votes at once, with all the streams open.
		var wg sync.WaitGroup
		var mu sync.Mutex
		for i, p := range people {
			wg.Add(1)
			go func(i int, p *person) {
				defer wg.Done()
				card := []int{1, 2, 3, 5, 8, 13}[i%6]
				d, status, _, err := b.call(p, "PUT", path+"/tickets/"+key+"/vote", map[string]int{"points": card})
				mu.Lock()
				defer mu.Unlock()
				if err != nil || status != http.StatusOK {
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
	fmt.Printf("\n%-34s %7s %9s %9s %9s\n", "", "count", "p50", "p95", "max")
	fmt.Printf("%-34s %7d %9s %9s %9s\n", "change reaching a stream", len(fan), ms(pct(fan, .5)), ms(pct(fan, .95)), ms(pct(fan, 1)))
	fmt.Printf("%-34s %7d %9s %9s %9s\n", "vote while all streams are open", len(votes), ms(pct(votes, .5)), ms(pct(votes, .95)), ms(pct(votes, 1)))
	refetchMu.Lock()
	sort.Slice(refetches, func(i, j int) bool { return refetches[i] < refetches[j] })
	if *refetch {
		fmt.Printf("%-34s %7d %9s %9s %9s\n", "session refetch after an event", len(refetches), ms(pct(refetches, .5)), ms(pct(refetches, .95)), ms(pct(refetches, 1)))
	}
	nRefetchErrs := refetchErrs
	refetchMu.Unlock()
	fmt.Printf("\n%d changes missed by a stream, %d votes failed, %d refetches failed\n", missed, voteErrs, nRefetchErrs)
	switch {
	case missed > 0:
		return fmt.Errorf("%d changes never reached a stream", missed)
	case voteErrs > 0:
		return fmt.Errorf("%d votes failed", voteErrs)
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
