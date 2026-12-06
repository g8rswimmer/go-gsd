package domain

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestParseTicketKey(t *testing.T) {
	tests := []struct {
		in      string
		key     string
		num     int64
		wantErr bool
	}{
		{"GSD-42", "GSD", 42, false},
		{"A1-1", "A1", 1, false},
		{"GSD-0", "", 0, true},
		{"GSD-", "", 0, true},
		{"gsd-1", "", 0, true},
		{"G-1", "", 0, true},
		{"GSD-01", "", 0, true},
		{"GSD-1-2", "", 0, true},
		{"", "", 0, true},
	}
	for _, tt := range tests {
		key, num, err := ParseTicketKey(tt.in)
		if (err != nil) != tt.wantErr || key != tt.key || num != tt.num {
			t.Errorf("ParseTicketKey(%q) = %q, %d, %v", tt.in, key, num, err)
		}
	}
}

func TestValidProjectKey(t *testing.T) {
	for k, want := range map[string]bool{"GSD": true, "WEB2": true, "AB": true, "A": false, "gsd": false, "1AB": false, "ABCDEFGHIJK": false, "AB-C": false} {
		if got := ValidProjectKey(k); got != want {
			t.Errorf("ValidProjectKey(%q) = %v, want %v", k, got, want)
		}
	}
}

func TestNormalizeLabels(t *testing.T) {
	got, err := NormalizeLabels([]string{" Bug ", "backend", "bug"})
	if err != nil || !reflect.DeepEqual(got, []string{"backend", "bug"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := NormalizeLabels([]string{" "}); err == nil {
		t.Error("empty label accepted")
	}
	if _, err := NormalizeLabels([]string{strings.Repeat("x", MaxLabelLen+1)}); err == nil {
		t.Error("long label accepted")
	}
	many := make([]string, MaxLabels+1)
	for i := range many {
		many[i] = string(rune('a' + i))
	}
	if _, err := NormalizeLabels(many); err == nil {
		t.Error("too many labels accepted")
	}
}

func TestValidate(t *testing.T) {
	if ValidateTitle("  ") == nil || ValidateTitle(strings.Repeat("x", MaxTitleLen+1)) == nil || ValidateTitle("ok") != nil {
		t.Error("ValidateTitle")
	}
	if ValidatePoints(-1) == nil || ValidatePoints(MaxPoints+1) == nil || ValidatePoints(5) != nil {
		t.Error("ValidatePoints")
	}
	if !ValidEmail("a@b.co") || ValidEmail("nope") || ValidEmail("a b@c.d") {
		t.Error("ValidEmail")
	}
}

func TestOptionalJSON(t *testing.T) {
	var p struct {
		A Optional[int]    `json:"a"`
		B Optional[string] `json:"b"`
		C Optional[int]    `json:"c"`
	}
	if err := json.Unmarshal([]byte(`{"a": null, "b": "x"}`), &p); err != nil {
		t.Fatal(err)
	}
	if !p.A.Set || p.A.Valid {
		t.Errorf("null: %+v", p.A)
	}
	if !p.B.Set || !p.B.Valid || p.B.Value != "x" {
		t.Errorf("value: %+v", p.B)
	}
	if p.C.Set {
		t.Errorf("absent should not be Set: %+v", p.C)
	}
}

func TestDefaultWorkflowHasEachCategory(t *testing.T) {
	seen := map[StatusCategory]bool{}
	for _, s := range DefaultWorkflow {
		seen[s.Category] = true
	}
	if !seen[CategoryTodo] || !seen[CategoryInProgress] || !seen[CategoryDone] {
		t.Fatalf("categories = %v", seen)
	}
}

func TestWorkflowAllows(t *testing.T) {
	wf := Workflow{
		Statuses: []Status{
			{ID: 1, Name: "Backlog"}, {ID: 2, Name: "In Progress"}, {ID: 3, Name: "Done"},
			{ID: 4, Name: "Parked", IsGlobalTarget: true},
		},
		Transitions: []Transition{{From: 1, To: 2}, {From: 2, To: 3}},
	}
	tests := []struct {
		from, to int64
		want     bool
		why      string
	}{
		{1, 2, true, "explicit transition"},
		{2, 3, true, "explicit transition"},
		{2, 1, false, "transitions are one-way"},
		{1, 3, false, "no transition"},
		{3, 3, true, "the same status is always allowed"},
		{1, 4, true, "global target from anywhere"},
		{3, 4, true, "global target from the last status"},
		{4, 1, false, "a global target is not a global source"},
		{1, 99, false, "unknown status"},
	}
	for _, tt := range tests {
		if got := wf.Allows(tt.from, tt.to); got != tt.want {
			t.Errorf("Allows(%d, %d) = %v, want %v (%s)", tt.from, tt.to, got, tt.want, tt.why)
		}
	}
}

func TestValidateDueDate(t *testing.T) {
	d, err := ValidateDueDate("2026-12-31")
	if err != nil || d.Year() != 2026 || d.Month() != 12 || d.Day() != 31 {
		t.Fatalf("got %v, %v", d, err)
	}
	for _, bad := range []string{"", "31/12/2026", "2026-13-01", "2026-02-30", "2026-1-1", "tomorrow", "2026-12-31T10:00:00Z"} {
		if _, err := ValidateDueDate(bad); err == nil {
			t.Errorf("ValidateDueDate(%q) accepted", bad)
		}
	}
}

func TestNormalizeChecklist(t *testing.T) {
	got, err := NormalizeChecklist([]string{" one ", "", "  ", "two"})
	if err != nil || !reflect.DeepEqual(got, []string{"one", "two"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := NormalizeChecklist(nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("nil checklist = %v, %v (want an empty, non-nil list)", got, err)
	}
	if _, err := NormalizeChecklist([]string{strings.Repeat("x", MaxChecklistText+1)}); err == nil {
		t.Error("long step accepted")
	}
	many := make([]string, MaxChecklistItems+1)
	for i := range many {
		many[i] = "step"
	}
	if _, err := NormalizeChecklist(many); err == nil {
		t.Error("too many steps accepted")
	}
}

func TestValidateFilterParams(t *testing.T) {
	ok := map[string]string{"type": "bug", "resolved": "false", "due": "overdue"}
	if err := ValidateFilterParams(ok); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]map[string]string{
		"empty":       {},
		"nil":         nil,
		"unknown key": {"password": "x"},
		"empty value": {"type": ""},
		"long value":  {"q": strings.Repeat("x", MaxFilterValueLen+1)},
	} {
		if err := ValidateFilterParams(p); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	tooMany := map[string]string{}
	for k := range FilterParamKeys {
		tooMany[k] = "v"
	}
	for i := 0; len(tooMany) <= MaxFilterParams; i++ {
		tooMany[fmt.Sprintf("x%d", i)] = "v"
	}
	if err := ValidateFilterParams(tooMany); err == nil {
		t.Error("too many params accepted")
	}
}
