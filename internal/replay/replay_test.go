package replay

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEveryRecordedPayloadIsValidJSON(t *testing.T) {
	for _, name := range Names() {
		body, gh, err := Payload(Options{Event: name, Key: "GSD-42", Title: `GSD-42: fix "quotes" and \ slashes`})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var v map[string]any
		if err := json.Unmarshal(body, &v); err != nil {
			t.Errorf("%s: %v\n%s", name, err, body)
		}
		if gh == "" {
			t.Errorf("%s: no GitHub event name", name)
		}
	}
}

func TestPayloadsCarryTheTicketKeyAndState(t *testing.T) {
	for name, want := range map[string][2]string{
		"pr-opened": {`"state": "open"`, `"merged": false`},
		"pr-merged": {`"state": "closed"`, `"merged": true`},
		"pr-closed": {`"state": "closed"`, `"merged": false`},
		"pr-draft":  {`"draft": true`, `"state": "open"`},
	} {
		body, _, err := Payload(Options{Event: name, Key: "WEB-7"})
		if err != nil {
			t.Fatal(err)
		}
		s := string(body)
		if !strings.Contains(s, want[0]) || !strings.Contains(s, want[1]) || !strings.Contains(s, "WEB-7") {
			t.Errorf("%s payload wrong:\n%s", name, s)
		}
	}
	body, gh, _ := Payload(Options{Event: "push", Key: "GSD-3", Commit: "GSD-3: handle the \"edge\" case"})
	if gh != "push" || !strings.Contains(string(body), `refs/heads/feature/gsd-3-change`) {
		t.Errorf("push payload wrong: %s", body)
	}
}

func TestPayloadValidation(t *testing.T) {
	if _, _, err := Payload(Options{Event: "nope", Key: "GSD-1"}); err == nil {
		t.Error("an unknown event was accepted")
	}
	if _, _, err := Payload(Options{Event: "pr-opened"}); err == nil {
		t.Error("a missing key was accepted")
	}
	if _, _, err := Payload(Options{Event: "ping"}); err != nil {
		t.Errorf("ping needs no key: %v", err)
	}
}
