// Package replay sends recorded GitHub webhook payloads to a go-gsd server, so
// the GitHub integration can be tried without a live repository, and runs a
// small receiver that shows go-gsd's outbound webhooks arriving.
package replay

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"text/template"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/integration"
)

//go:embed samples/*.json
var samples embed.FS

// Event describes one recorded payload.
type Event struct {
	Name   string // the name used on the command line
	GitHub string // the X-GitHub-Event header
}

var events = map[string]string{
	"pr-opened":   "pull_request",
	"pr-reopened": "pull_request",
	"pr-draft":    "pull_request",
	"pr-merged":   "pull_request",
	"pr-closed":   "pull_request",
	"push":        "push",
	"ping":        "ping",
}

// Names lists the available payloads.
func Names() []string {
	out := make([]string, 0, len(events))
	for n := range events {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Options fills in a payload.
type Options struct {
	Event  string // one of Names()
	Key    string // the ticket the pull request or commit names, such as GSD-42
	Repo   string // owner/name
	Number int    // the pull request number
	Branch string // defaults to feature/<key>-change
	Title  string // defaults to "<key>: <what changed>"
	Commit string // the commit message for a push; defaults to "<key>: work in progress"
}

func (o *Options) defaults() {
	if o.Repo == "" {
		o.Repo = "acme/app"
	}
	if o.Number == 0 {
		o.Number = 42
	}
	if o.Branch == "" {
		o.Branch = "feature/" + strings.ToLower(o.Key) + "-change"
	}
	if o.Title == "" {
		o.Title = o.Key + ": change"
	}
	if o.Commit == "" {
		o.Commit = o.Key + ": work in progress"
	}
}

func js(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Payload renders a recorded payload with the options filled in and returns it
// with the GitHub event name.
func Payload(o Options) (body []byte, githubEvent string, err error) {
	ghEvent, ok := events[o.Event]
	if !ok {
		return nil, "", fmt.Errorf("unknown event %q; choose from %s", o.Event, strings.Join(Names(), ", "))
	}
	o.defaults()
	raw, err := samples.ReadFile("samples/" + o.Event + ".json")
	if err != nil {
		return nil, "", err
	}
	if o.Key == "" && o.Event != "ping" {
		return nil, "", fmt.Errorf("a ticket key is required (for example GSD-42)")
	}
	tpl, err := template.New(o.Event).Delims("<<", ">>").Parse(string(raw))
	if err != nil {
		return nil, "", err
	}
	sha := hex.EncodeToString(sum(o.Key + o.Branch + o.Commit))[:7]
	var buf bytes.Buffer
	err = tpl.Execute(&buf, map[string]any{
		"Key": o.Key, "Repo": o.Repo, "Number": o.Number, "Branch": o.Branch, "SHA": sha,
		"TitleJSON": js(o.Title), "BranchJSON": js(o.Branch), "CommitJSON": js(o.Commit),
	})
	if err != nil {
		return nil, "", err
	}
	if !json.Valid(buf.Bytes()) {
		return nil, "", fmt.Errorf("the rendered payload is not valid JSON")
	}
	return buf.Bytes(), ghEvent, nil
}

func sum(s string) []byte {
	// A stable short id from the inputs, so replaying the same push gives the same commit.
	h := make([]byte, 8)
	for i, c := range []byte(s) {
		h[i%8] ^= c + byte(i)
	}
	return h
}

// Send posts the payload to url, signed with secret as GitHub signs. It returns
// the HTTP status and the response body.
func Send(ctx context.Context, url, secret string, o Options) (int, string, error) {
	body, ghEvent, err := Payload(o)
	if err != nil {
		return 0, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(url, "/")+"/api/v1/integrations/github/webhook", bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "GitHub-Hookshot/replay")
	req.Header.Set("X-GitHub-Event", ghEvent)
	req.Header.Set("X-GitHub-Delivery", hex.EncodeToString(id))
	req.Header.Set("X-Hub-Signature-256", integration.Sign(secret, body))
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, string(out), nil
}

// Receiver serves a page that prints each outbound webhook it gets, saying
// whether its signature checks out against secret.
func Receiver(addr, secret string, out io.Writer) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		sig := r.Header.Get("X-GSD-Signature")
		verdict := "no secret given, signature not checked"
		if secret != "" {
			verdict = "SIGNATURE INVALID"
			if integration.VerifySignature(secret, body, sig) {
				verdict = "signature ok"
			}
		}
		var pretty bytes.Buffer
		if json.Indent(&pretty, body, "  ", "  ") != nil {
			pretty.Write(body)
		}
		_, _ = fmt.Fprintf(out, "%s  %s  delivery %s  [%s]\n  %s\n\n", time.Now().Format("15:04:05"),
			r.Header.Get("X-GSD-Event"), r.Header.Get("X-GSD-Delivery"), verdict, pretty.String())
		w.WriteHeader(http.StatusNoContent)
	})
	return &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
}
