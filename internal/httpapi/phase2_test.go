package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

func (c *client) workflow(key string) domain.Workflow {
	c.t.Helper()
	return parse[domain.Workflow](c.t, c.must(http.StatusOK, "GET", "/api/v1/projects/"+key+"/workflow", nil))
}

func statusByName(wf domain.Workflow, name string) domain.Status {
	for _, s := range wf.Statuses {
		if s.Name == name {
			return s
		}
	}
	panic("no status " + name)
}

func (c *client) boards(key string) []domain.Board {
	c.t.Helper()
	return parse[items[domain.Board]](c.t, c.must(http.StatusOK, "GET", "/api/v1/projects/"+key+"/boards", nil)).Items
}

func (c *client) view(boardID int64, query string) domain.BoardView {
	c.t.Helper()
	return parse[domain.BoardView](c.t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/boards/%d/view%s", boardID, query), nil))
}

func (c *client) move(ticketKey string, statusID int64) {
	c.t.Helper()
	c.must(http.StatusOK, "POST", "/api/v1/tickets/"+ticketKey+"/transition", map[string]any{"status_id": statusID})
}

func columnInputs(b domain.Board) []map[string]any {
	var out []map[string]any
	for _, c := range b.Columns {
		out = append(out, map[string]any{"id": c.ID, "name": c.Name, "wip_limit": c.WIPLimit, "status_ids": c.StatusIDs})
	}
	return out
}

func columnNamed(v domain.BoardView, name string) domain.BoardColumnView {
	for _, c := range v.Columns {
		if c.Name == name {
			return c
		}
	}
	panic("no column " + name)
}

func TestWorkflowEditing(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	maint := e.login("maint@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	owner.createProject("GSD")
	owner.setRole("GSD", contrib.User.ID, domain.ProjectContributor)
	owner.setRole("GSD", maint.User.ID, domain.ProjectMaintainer)

	wf := owner.workflow("GSD")
	if len(wf.Statuses) != 6 || len(wf.Transitions) != 0 {
		t.Fatalf("default workflow = %+v", wf)
	}
	for _, s := range wf.Statuses {
		if !s.IsGlobalTarget {
			t.Errorf("default status %q is not a global target", s.Name)
		}
	}

	// Only maintainers and up may configure; everyone can read.
	viewer.must(http.StatusOK, "GET", "/api/v1/projects/GSD/workflow", nil)
	blocked := []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/v1/projects/GSD/workflow/statuses", map[string]any{"name": "Blocked", "category": "in_progress"}},
		{"PATCH", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", wf.Statuses[1].ID), map[string]any{"name": "Nope"}},
		{"DELETE", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", wf.Statuses[1].ID), nil},
		{"PUT", "/api/v1/projects/GSD/workflow/order", map[string]any{"status_ids": []int64{}}},
		{"PUT", "/api/v1/projects/GSD/workflow/transitions", map[string]any{"transitions": []any{}}},
	}
	for _, tc := range blocked {
		viewer.must(403, tc.method, tc.path, tc.body)
		contrib.must(403, tc.method, tc.path, tc.body)
	}

	// Add, validate, rename.
	added := parse[domain.Status](t, maint.must(201, "POST", "/api/v1/projects/GSD/workflow/statuses",
		map[string]any{"name": "Blocked", "category": "in_progress"}))
	if added.Position != 6 || added.IsGlobalTarget {
		t.Fatalf("added status = %+v", added)
	}
	maint.must(409, "POST", "/api/v1/projects/GSD/workflow/statuses", map[string]any{"name": "blocked", "category": "todo"}) // names are unique (any case)
	maint.must(400, "POST", "/api/v1/projects/GSD/workflow/statuses", map[string]any{"name": "X", "category": "doing"})
	maint.must(400, "POST", "/api/v1/projects/GSD/workflow/statuses", map[string]any{"name": " ", "category": "todo"})
	renamed := parse[domain.Status](t, maint.must(200, "PATCH", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", added.ID), map[string]any{"name": "On Hold"}))
	if renamed.Name != "On Hold" {
		t.Fatalf("rename = %+v", renamed)
	}
	maint.must(409, "PATCH", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", added.ID), map[string]any{"name": "Done"})
	maint.must(404, "PATCH", "/api/v1/projects/GSD/workflow/statuses/999999", map[string]any{"name": "Ghost"})

	// A workflow keeps a done status.
	done := statusByName(wf, "Done")
	maint.must(400, "PATCH", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", done.ID), map[string]any{"category": "todo"})
	maint.must(400, "DELETE", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", done.ID), nil)

	// Changing category into or out of done fixes resolved_at on tickets already there.
	tk := owner.createTicket("GSD", map[string]any{"title": "Parked", "status_id": added.ID})
	if tk.ResolvedAt != nil {
		t.Fatal("ticket in an in-progress status is resolved")
	}
	maint.must(200, "PATCH", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", added.ID), map[string]any{"category": "done"})
	if got := parse[domain.Ticket](t, owner.must(200, "GET", "/api/v1/tickets/"+tk.Key, nil)); got.ResolvedAt == nil || got.Status.Category != domain.CategoryDone {
		t.Fatalf("ticket not resolved after its status became done: %+v", got)
	}
	// Now there are two done statuses, so the original can change.
	maint.must(200, "PATCH", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", added.ID), map[string]any{"category": "todo"})
	if got := parse[domain.Ticket](t, owner.must(200, "GET", "/api/v1/tickets/"+tk.Key, nil)); got.ResolvedAt != nil {
		t.Fatalf("ticket still resolved after its status left done: %+v", got)
	}

	// Deleting needs an empty status.
	maint.must(400, "DELETE", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", added.ID), nil) // Parked is in it
	owner.move(tk.Key, statusByName(wf, "To Do").ID)
	maint.must(204, "DELETE", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", added.ID), nil)
	maint.must(404, "DELETE", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", added.ID), nil)

	// Reordering: the first status is where new tickets start.
	wf = owner.workflow("GSD")
	var ids []int64
	for i := len(wf.Statuses) - 1; i >= 0; i-- { // reverse
		ids = append(ids, wf.Statuses[i].ID)
	}
	maint.must(204, "PUT", "/api/v1/projects/GSD/workflow/order", map[string]any{"status_ids": ids})
	reordered := owner.workflow("GSD")
	if reordered.Statuses[0].Name != "Done" || reordered.Statuses[5].Name != "Backlog" {
		t.Fatalf("order after reverse: %+v", reordered.Statuses)
	}
	if got := owner.createTicket("GSD", map[string]any{"title": "Starts first"}); got.Status.Name != "Done" {
		t.Fatalf("new ticket started in %q, want the first status", got.Status.Name)
	}
	maint.must(400, "PUT", "/api/v1/projects/GSD/workflow/order", map[string]any{"status_ids": ids[:3]})                          // missing statuses
	maint.must(400, "PUT", "/api/v1/projects/GSD/workflow/order", map[string]any{"status_ids": append(ids[:5:5], ids[0])})        // duplicate
	maint.must(400, "PUT", "/api/v1/projects/GSD/workflow/order", map[string]any{"status_ids": append(ids[:5:5], int64(999999))}) // foreign
}

func TestTransitionsAreEnforced(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createProject("GSD")
	wf := c.workflow("GSD")
	st := func(n string) int64 { return statusByName(wf, n).ID }
	patch := func(id int64, body map[string]any) {
		c.must(200, "PATCH", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", id), body)
	}

	// Tighten the workflow: nothing is a global target except To Do (so work can always be parked).
	for _, s := range wf.Statuses {
		patch(s.ID, map[string]any{"is_global_target": s.Name == "To Do"})
	}
	c.must(204, "PUT", "/api/v1/projects/GSD/workflow/transitions", map[string]any{"transitions": []map[string]int64{
		{"from_status_id": st("Backlog"), "to_status_id": st("To Do")},
		{"from_status_id": st("To Do"), "to_status_id": st("In Progress")},
		{"from_status_id": st("In Progress"), "to_status_id": st("Code Review")},
		{"from_status_id": st("Code Review"), "to_status_id": st("QA/Testing")},
		{"from_status_id": st("QA/Testing"), "to_status_id": st("Done")},
		{"from_status_id": st("Done"), "to_status_id": st("In Progress")}, // reopen
		{"from_status_id": st("Done"), "to_status_id": st("In Progress")}, // duplicates are ignored
	}})
	if got := c.workflow("GSD"); len(got.Transitions) != 6 {
		t.Fatalf("transitions = %d, want 6 after dedupe", len(got.Transitions))
	}

	tk := c.createTicket("GSD", map[string]any{"title": "Walk the workflow", "status_id": st("To Do")})
	try := func(to string) (int, string) {
		resp, body := c.do("POST", "/api/v1/tickets/"+tk.Key+"/transition", map[string]any{"status_id": st(to)})
		return resp.StatusCode, string(body)
	}
	if code, body := try("Done"); code != http.StatusConflict || !strings.Contains(body, `To Do`) || !strings.Contains(body, `Done`) {
		t.Fatalf("To Do -> Done = %d %s, want 409 naming both statuses", code, body)
	}
	if code, _ := try("Code Review"); code != http.StatusConflict {
		t.Fatalf("To Do -> Code Review = %d", code)
	}
	for _, step := range []string{"In Progress", "Code Review", "QA/Testing", "Done"} {
		if code, body := try(step); code != 200 {
			t.Fatalf("-> %s = %d %s", step, code, body)
		}
	}
	got := parse[domain.Ticket](t, c.must(200, "GET", "/api/v1/tickets/"+tk.Key, nil))
	if got.ResolvedAt == nil {
		t.Fatal("ticket in Done is not resolved")
	}
	// Reopen along the explicit transition clears resolved_at.
	if code, _ := try("In Progress"); code != 200 {
		t.Fatalf("reopen = %d", code)
	}
	if got := parse[domain.Ticket](t, c.must(200, "GET", "/api/v1/tickets/"+tk.Key, nil)); got.ResolvedAt != nil {
		t.Fatal("reopened ticket still resolved")
	}
	// A global target is reachable from anywhere; a backwards move without a transition is refused.
	if code, _ := try("To Do"); code != 200 {
		t.Fatalf("global target To Do = %d", code)
	}
	if code, _ := try("Backlog"); code != http.StatusConflict {
		t.Fatalf("To Do -> Backlog = %d", code)
	}
	// The same status is always a no-op, even with no transition.
	if code, _ := try("To Do"); code != 200 {
		t.Fatalf("same-status move = %d", code)
	}

	// Refused moves leave no trace in the history.
	events := parse[items[domain.Event]](t, c.must(200, "GET", "/api/v1/tickets/"+tk.Key+"/history", nil)).Items
	var moves int
	for _, ev := range events {
		if ev.Type == domain.EventStatusChanged {
			moves++
		}
	}
	// The initial status plus six accepted moves: In Progress, Code Review, QA/Testing,
	// Done, In Progress (reopen), To Do.
	if moves != 7 {
		t.Fatalf("status events = %d, want 7", moves)
	}

	// Creating a ticket directly in any status is not a transition and is allowed.
	c.createTicket("GSD", map[string]any{"title": "Born in review", "status_id": st("Code Review")})

	// Transition validation.
	c.must(400, "PUT", "/api/v1/projects/GSD/workflow/transitions", map[string]any{"transitions": []map[string]int64{{"from_status_id": st("Done"), "to_status_id": st("Done")}}})
	c.must(400, "PUT", "/api/v1/projects/GSD/workflow/transitions", map[string]any{"transitions": []map[string]int64{{"from_status_id": st("Done"), "to_status_id": 999999}}})
	c.must(204, "PUT", "/api/v1/projects/GSD/workflow/transitions", map[string]any{"transitions": []any{}})
	if got := c.workflow("GSD"); len(got.Transitions) != 0 {
		t.Fatalf("transitions not cleared: %+v", got.Transitions)
	}
}

func TestDefaultBoard(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	owner.createProject("GSD")
	wf := owner.workflow("GSD")
	st := func(n string) int64 { return statusByName(wf, n).ID }

	// Default board: one column per status except the backlog status.
	boards := owner.boards("GSD")
	if len(boards) != 1 || boards[0].Type != domain.BoardKanban || len(boards[0].Columns) != 5 || boards[0].Columns[0].Name != "To Do" {
		t.Fatalf("default boards = %+v", boards)
	}
	board := boards[0]

	for i, name := range []string{"Backlog item", "A", "B", "C"} {
		status := "Backlog"
		if i > 0 {
			status = "In Progress"
		}
		owner.createTicket("GSD", map[string]any{"title": name, "status_id": st(status)})
	}
	view := viewer.view(board.ID, "") // anyone can read a board
	if view.BacklogCount != 1 {
		t.Errorf("backlog count = %d", view.BacklogCount)
	}
	inProgress := columnNamed(view, "In Progress")
	if inProgress.WIPCount != 3 || inProgress.Total != 3 || len(inProgress.Tickets) != 3 || inProgress.WIPExceeded || inProgress.WIPLimit != nil {
		t.Fatalf("In Progress = %+v", inProgress)
	}
	if got := columnNamed(view, "To Do"); got.WIPLimit != nil || got.WIPExceeded {
		t.Errorf("a new board has WIP limits: %+v", got)
	}
}

func TestBoardConfiguration(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	owner.createProject("GSD")
	owner.setRole("GSD", contrib.User.ID, domain.ProjectContributor)
	wf := owner.workflow("GSD")
	st := func(n string) int64 { return statusByName(wf, n).ID }
	board := owner.boards("GSD")[0]
	colsURL := fmt.Sprintf("/api/v1/boards/%d/columns", board.ID)

	for i := 0; i < 3; i++ {
		owner.createTicket("GSD", map[string]any{"title": fmt.Sprintf("Work %d", i), "status_id": st("In Progress")})
	}
	owner.createTicket("GSD", map[string]any{"title": "Review me", "status_id": st("Code Review")})
	owner.createTicket("GSD", map[string]any{"title": "Waiting its turn", "status_id": st("To Do")})

	// Contributors and viewers cannot configure; the owner (project admin) can.
	for _, c := range []*client{contrib, viewer} {
		c.must(403, "PUT", colsURL, map[string]any{"columns": columnInputs(board)})
		c.must(403, "PATCH", fmt.Sprintf("/api/v1/boards/%d", board.ID), map[string]any{"name": "Nope"})
		c.must(403, "DELETE", fmt.Sprintf("/api/v1/boards/%d", board.ID), nil)
		c.must(403, "POST", "/api/v1/projects/GSD/boards", map[string]any{"name": "Nope"})
	}

	// Set a WIP limit below the current count: the warning shows, nothing is blocked.
	cols := columnInputs(board)
	for _, c := range cols {
		if c["name"] == "In Progress" {
			c["wip_limit"] = 2
		}
	}
	saved := parse[domain.Board](t, owner.must(200, "PUT", colsURL, map[string]any{"columns": cols}))
	if len(saved.Columns) != 5 {
		t.Fatalf("columns after save = %d", len(saved.Columns))
	}
	view := owner.view(board.ID, "")
	ip := columnNamed(view, "In Progress")
	if !ip.WIPExceeded || ip.WIPCount != 3 || ip.WIPLimit == nil || *ip.WIPLimit != 2 {
		t.Fatalf("In Progress WIP = %+v", ip)
	}
	if columnNamed(view, "Code Review").WIPExceeded {
		t.Error("a column without a limit warns")
	}
	// Moving into a column that is already over its limit still works.
	moved := owner.createTicket("GSD", map[string]any{"title": "One more"})
	owner.move(moved.Key, st("In Progress"))
	if got := columnNamed(owner.view(board.ID, ""), "In Progress"); got.WIPCount != 4 || !got.WIPExceeded {
		t.Fatalf("after one more move: %+v", got)
	}
	// Filters narrow the cards but never the WIP count.
	owner.createTicket("GSD", map[string]any{"title": "Bug in progress", "type": "bug", "status_id": st("In Progress")})
	filtered := owner.view(board.ID, "?type=bug")
	fip := columnNamed(filtered, "In Progress")
	if fip.Total != 1 || len(fip.Tickets) != 1 || fip.WIPCount != 5 {
		t.Fatalf("filtered In Progress = total %d, cards %d, wip %d", fip.Total, len(fip.Tickets), fip.WIPCount)
	}
	// Clearing the limit clears the warning.
	for _, c := range cols {
		c["wip_limit"] = nil
	}
	owner.must(200, "PUT", colsURL, map[string]any{"columns": cols})
	if columnNamed(owner.view(board.ID, ""), "In Progress").WIPExceeded {
		t.Error("warning remains after the limit was removed")
	}

	// Remap: merge Code Review and QA/Testing into "Review", reorder, rename, and unmap "To Do" (it joins the backlog).
	remap := []map[string]any{
		{"name": "Doing", "status_ids": []int64{st("In Progress")}, "id": colID(board, "In Progress")},
		{"name": "Review", "status_ids": []int64{st("Code Review"), st("QA/Testing")}, "id": colID(board, "Code Review")},
		{"name": "Finished", "status_ids": []int64{st("Done")}, "wip_limit": 5, "id": colID(board, "Done")},
		{"name": "Parked", "status_ids": []int64{st("Backlog")}}, // a new column
	}
	merged := parse[domain.Board](t, owner.must(200, "PUT", colsURL, map[string]any{"columns": remap}))
	if len(merged.Columns) != 4 || merged.Columns[0].Name != "Doing" || merged.Columns[3].Name != "Parked" || merged.Columns[1].StatusIDs[0] != st("Code Review") {
		t.Fatalf("merged = %+v", merged.Columns)
	}
	view = owner.view(board.ID, "")
	if got := columnNamed(view, "Review"); got.Total != 1 || len(got.StatusIDs) != 2 {
		t.Fatalf("merged column = %+v", got)
	}
	if view.BacklogCount != 1 { // the one ticket left in To Do
		t.Fatalf("backlog count after unmapping To Do = %d, want 1", view.BacklogCount)
	}
	backlog := parse[items[domain.Ticket]](t, owner.must(200, "GET", fmt.Sprintf("/api/v1/boards/%d/backlog", board.ID), nil)).Items
	if len(backlog) != 1 || backlog[0].Status.Name != "To Do" {
		t.Fatalf("backlog = %+v", backlog)
	}
	if got := parse[items[domain.Ticket]](t, owner.must(200, "GET", fmt.Sprintf("/api/v1/boards/%d/backlog?q=nothing-here", board.ID), nil)).Items; len(got) != 0 {
		t.Fatalf("filtered backlog = %+v", got)
	}

	// Validation.
	bad := map[string][]map[string]any{
		"status in two columns": {{"name": "A", "status_ids": []int64{st("Done")}}, {"name": "B", "status_ids": []int64{st("Done")}}},
		"empty column":          {{"name": "A", "status_ids": []int64{}}},
		"unnamed column":        {{"name": " ", "status_ids": []int64{st("Done")}}},
		"foreign status":        {{"name": "A", "status_ids": []int64{999999}}},
		"zero wip limit":        {{"name": "A", "status_ids": []int64{st("Done")}, "wip_limit": 0}},
		"huge wip limit":        {{"name": "A", "status_ids": []int64{st("Done")}, "wip_limit": 1000}},
		"foreign column id":     {{"id": 999999, "name": "A", "status_ids": []int64{st("Done")}}},
		"duplicate column id":   {{"id": merged.Columns[0].ID, "name": "A", "status_ids": []int64{st("Done")}}, {"id": merged.Columns[0].ID, "name": "B", "status_ids": []int64{st("To Do")}}},
	}
	for name, body := range bad {
		if resp, out := owner.do("PUT", colsURL, map[string]any{"columns": body}); resp.StatusCode != 400 {
			t.Errorf("%s: status %d: %s", name, resp.StatusCode, out)
		}
	}
	// A failed save changes nothing.
	if got := owner.boards("GSD")[0]; len(got.Columns) != 4 {
		t.Fatalf("failed save changed the board: %+v", got.Columns)
	}

	// More boards: create, rename, delete; the last one stays.
	second := parse[domain.Board](t, owner.must(201, "POST", "/api/v1/projects/GSD/boards", map[string]any{"name": "Review board"}))
	if len(second.Columns) != 5 {
		t.Fatalf("new board columns = %d", len(second.Columns))
	}
	owner.must(409, "POST", "/api/v1/projects/GSD/boards", map[string]any{"name": "review board"})
	owner.must(400, "POST", "/api/v1/projects/GSD/boards", map[string]any{"name": "Odd board", "type": "waterfall"})
	renamed := parse[domain.Board](t, owner.must(200, "PATCH", fmt.Sprintf("/api/v1/boards/%d", second.ID), map[string]any{"name": "QA board"}))
	if renamed.Name != "QA board" {
		t.Fatalf("renamed = %+v", renamed)
	}
	// Boards are independent: the second one still has the default mapping.
	if got := owner.view(second.ID, ""); got.BacklogCount != 0 || columnNamed(got, "To Do").Total != 1 {
		t.Fatalf("second board view = %+v", got)
	}
	owner.must(204, "DELETE", fmt.Sprintf("/api/v1/boards/%d", second.ID), nil)
	owner.must(404, "GET", fmt.Sprintf("/api/v1/boards/%d", second.ID), nil)
	owner.must(400, "DELETE", fmt.Sprintf("/api/v1/boards/%d", board.ID), nil)
}

func colID(b domain.Board, name string) int64 {
	for _, c := range b.Columns {
		if c.Name == name {
			return c.ID
		}
	}
	panic("no column " + name)
}

func TestDeletingAStatusRemovesEmptyColumns(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createProject("GSD")
	wf := c.workflow("GSD")
	board := c.boards("GSD")[0]

	c.must(204, "DELETE", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", statusByName(wf, "QA/Testing").ID), nil)
	after := c.boards("GSD")[0]
	if len(after.Columns) != len(board.Columns)-1 {
		t.Fatalf("columns = %d, want %d", len(after.Columns), len(board.Columns)-1)
	}
	for _, col := range after.Columns {
		if col.Name == "QA/Testing" {
			t.Fatal("column for the deleted status remains")
		}
	}
	// A multi-status column survives losing one of its statuses.
	cols := columnInputs(after)
	var merged []map[string]any
	for _, col := range cols {
		if col["name"] == "Code Review" {
			col["status_ids"] = []int64{statusByName(wf, "Code Review").ID, statusByName(wf, "In Progress").ID}
			merged = append(merged, col)
		} else if col["name"] != "In Progress" {
			merged = append(merged, col)
		}
	}
	c.must(200, "PUT", fmt.Sprintf("/api/v1/boards/%d/columns", board.ID), map[string]any{"columns": merged})
	c.must(204, "DELETE", fmt.Sprintf("/api/v1/projects/GSD/workflow/statuses/%d", statusByName(wf, "In Progress").ID), nil)
	final := c.boards("GSD")[0]
	var found bool
	for _, col := range final.Columns {
		if col.Name == "Code Review" {
			found = len(col.StatusIDs) == 1
		}
	}
	if !found {
		t.Fatalf("Code Review column after deleting one of its statuses: %+v", final.Columns)
	}
}

func TestBoardHidesOldDoneWorkAndCapsColumns(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	p := c.createProject("GSD")
	wf := c.workflow("GSD")
	board := c.boards("GSD")[0]
	done := statusByName(wf, "Done").ID

	fresh := c.createTicket("GSD", map[string]any{"title": "Finished today", "status_id": done})
	old := c.createTicket("GSD", map[string]any{"title": "Finished long ago", "status_id": done})
	if err := e.st.ShiftTicketHistory(context.Background(), p.ID, old.Number, 20*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	view := c.view(board.ID, "")
	col := columnNamed(view, "Done")
	if col.Total != 1 || len(col.Tickets) != 1 || col.Tickets[0].Key != fresh.Key {
		t.Fatalf("Done column shows %d cards (%+v); want only the recent one", len(col.Tickets), col.Tickets)
	}
	if col.WIPCount != 2 {
		t.Errorf("WIP count = %d; it counts all tickets in the column's statuses", col.WIPCount)
	}
	// The old ticket is still reachable in the list.
	c.must(200, "GET", "/api/v1/tickets/"+old.Key, nil)

	// Columns return at most BoardColumnCap cards but report the full total.
	todo := statusByName(wf, "To Do").ID
	for i := 0; i < store.BoardColumnCap+1; i++ {
		if _, err := e.st.CreateTicket(context.Background(), store.CreateTicketInput{
			OrgID: e.orgID, ProjectID: p.ID, ActorID: c.User.ID, Type: domain.TypeTask,
			Title: fmt.Sprintf("Bulk %d", i), Priority: domain.PriorityMedium, StatusID: &todo,
		}); err != nil {
			t.Fatal(err)
		}
	}
	got := columnNamed(c.view(board.ID, ""), "To Do")
	if len(got.Tickets) != store.BoardColumnCap || got.Total != store.BoardColumnCap+1 {
		t.Fatalf("To Do: %d cards, total %d; want %d cards, total %d", len(got.Tickets), got.Total, store.BoardColumnCap, store.BoardColumnCap+1)
	}
}

func TestBoardCardOrder(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createProject("GSD")
	board := c.boards("GSD")[0]
	todo := statusByName(c.workflow("GSD"), "To Do").ID
	for _, tc := range []struct{ title, prio string }{{"low one", "low"}, {"highest one", "highest"}, {"medium one", "medium"}, {"high one", "high"}} {
		c.createTicket("GSD", map[string]any{"title": tc.title, "priority": tc.prio, "status_id": todo})
	}
	var titles []string
	for _, tk := range columnNamed(c.view(board.ID, ""), "To Do").Tickets {
		titles = append(titles, tk.Title)
	}
	if got := strings.Join(titles, ","); got != "highest one,high one,medium one,low one" {
		t.Fatalf("card order = %s", got)
	}
}

func TestDueDatesAndDueFilters(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	c.createProject("GSD")
	wf := c.workflow("GSD")
	day := func(offset int) string { return time.Now().UTC().AddDate(0, 0, offset).Format("2006-01-02") }
	today := day(0)

	late := c.createTicket("GSD", map[string]any{"title": "Late", "due_date": day(-3)})
	lateDone := c.createTicket("GSD", map[string]any{"title": "Late but done", "due_date": day(-3), "status_id": statusByName(wf, "Done").ID})
	due := c.createTicket("GSD", map[string]any{"title": "Due today", "due_date": today})
	soon := c.createTicket("GSD", map[string]any{"title": "Due in 5 days", "due_date": day(5)})
	far := c.createTicket("GSD", map[string]any{"title": "Due in 20 days", "due_date": day(20)})
	none := c.createTicket("GSD", map[string]any{"title": "No due date"})
	if late.DueDate == nil || *late.DueDate != day(-3) || none.DueDate != nil {
		t.Fatalf("due dates: late=%v none=%v", late.DueDate, none.DueDate)
	}

	keys := func(query string) string {
		r := parse[items[domain.Ticket]](t, c.must(200, "GET", "/api/v1/projects/GSD/tickets?today="+today+query, nil))
		var ks []string
		for _, tk := range r.Items {
			ks = append(ks, tk.Key)
		}
		// Oldest first to keep the expectations readable.
		for i, j := 0, len(ks)-1; i < j; i, j = i+1, j-1 {
			ks[i], ks[j] = ks[j], ks[i]
		}
		return strings.Join(ks, ",")
	}
	join := func(ts ...domain.Ticket) string {
		var ks []string
		for _, tk := range ts {
			ks = append(ks, tk.Key)
		}
		return strings.Join(ks, ",")
	}
	for query, want := range map[string]string{
		"&due=overdue":            join(late), // resolved tickets are never overdue
		"&due=today":              join(due),
		"&due=week":               join(due, soon),
		"&due=has":                join(late, lateDone, due, soon, far),
		"&due=none":               join(none),
		"&resolved=true":          join(lateDone),
		"&resolved=false":         join(late, due, soon, far, none),
		"&due=has&resolved=false": join(late, due, soon, far),
	} {
		if got := keys(query); got != want {
			t.Errorf("list%s = %q, want %q", query, got, want)
		}
	}
	// "today" is the caller's date, not the server's: a different today shifts the result.
	r := parse[items[domain.Ticket]](t, c.must(200, "GET", "/api/v1/projects/GSD/tickets?due=overdue&today="+day(10), nil))
	if len(r.Items) != 3 { // late, due-today, and due-in-5-days are all past by then (the done one is resolved)
		t.Fatalf("overdue as of +10 days = %d, want 3", len(r.Items))
	}
	for _, bad := range []string{"?due=soonish", "?today=tomorrow", "?resolved=maybe"} {
		c.must(400, "GET", "/api/v1/projects/GSD/tickets"+bad, nil)
	}

	// Editing: set, change, clear. Each is one history entry; bad dates are refused.
	upd := parse[domain.Ticket](t, c.must(200, "PATCH", "/api/v1/tickets/"+none.Key, map[string]any{"due_date": day(2)}))
	if upd.DueDate == nil || *upd.DueDate != day(2) {
		t.Fatalf("set due date = %v", upd.DueDate)
	}
	c.must(200, "PATCH", "/api/v1/tickets/"+none.Key, map[string]any{"due_date": day(2)}) // unchanged
	c.must(200, "PATCH", "/api/v1/tickets/"+none.Key, map[string]any{"due_date": day(9)})
	cleared := parse[domain.Ticket](t, c.must(200, "PATCH", "/api/v1/tickets/"+none.Key, map[string]any{"due_date": nil}))
	if cleared.DueDate != nil {
		t.Fatalf("cleared due date = %v", cleared.DueDate)
	}
	for _, bad := range []any{"31/12/2026", "2026-13-01", "soon", ""} {
		c.must(400, "PATCH", "/api/v1/tickets/"+none.Key, map[string]any{"due_date": bad})
	}
	c.must(400, "POST", "/api/v1/projects/GSD/tickets", map[string]any{"title": "x", "due_date": "nope"})
	events := parse[items[domain.Event]](t, c.must(200, "GET", "/api/v1/tickets/"+none.Key+"/history", nil)).Items
	var due3 []string
	for _, ev := range events {
		if ev.Field == "due_date" {
			due3 = append(due3, ev.Old+">"+ev.New)
		}
	}
	if want := ">" + day(2) + "," + day(2) + ">" + day(9) + "," + day(9) + ">"; strings.Join(due3, ",") != want {
		t.Fatalf("due date history = %v, want %s", due3, want)
	}
}

func TestComponentsAndOwningTeams(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	owner := e.login("owner@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	owner.createProject("GSD")
	owner.createProject("WEB")
	owner.setRole("GSD", contrib.User.ID, domain.ProjectContributor)
	platform := parse[domain.Team](t, admin.must(201, "POST", "/api/v1/teams", map[string]any{"name": "Platform"}))
	growth := parse[domain.Team](t, admin.must(201, "POST", "/api/v1/teams", map[string]any{"name": "Growth"}))

	for _, c := range []*client{contrib, viewer} {
		c.must(403, "POST", "/api/v1/projects/GSD/components", map[string]any{"name": "API"})
	}
	api := parse[domain.Component](t, owner.must(201, "POST", "/api/v1/projects/GSD/components", map[string]any{"name": "API", "owner_team_id": platform.ID}))
	ui := parse[domain.Component](t, owner.must(201, "POST", "/api/v1/projects/GSD/components", map[string]any{"name": "UI"}))
	if api.OwnerTeam == nil || api.OwnerTeam.ID != platform.ID || ui.OwnerTeam != nil {
		t.Fatalf("components = %+v, %+v", api, ui)
	}
	owner.must(409, "POST", "/api/v1/projects/GSD/components", map[string]any{"name": "api"})
	owner.must(400, "POST", "/api/v1/projects/GSD/components", map[string]any{"name": "Bad", "owner_team_id": 999999})
	owner.must(400, "POST", "/api/v1/projects/GSD/components", map[string]any{"name": " "})
	webComp := parse[domain.Component](t, owner.must(201, "POST", "/api/v1/projects/WEB/components", map[string]any{"name": "API"})) // same name, other project
	viewer.must(200, "GET", "/api/v1/projects/GSD/components", nil)

	// Tickets pick up the owning team through their component.
	tk := contrib.createTicket("GSD", map[string]any{"title": "Slow endpoint", "component_id": api.ID})
	if tk.Component == nil || tk.Component.ID != api.ID || tk.Team == nil || tk.Team.ID != platform.ID {
		t.Fatalf("ticket component/team = %+v / %+v", tk.Component, tk.Team)
	}
	noTeam := contrib.createTicket("GSD", map[string]any{"title": "Button color", "component_id": ui.ID})
	if noTeam.Component == nil || noTeam.Team != nil {
		t.Fatalf("ticket in an unowned component = %+v / %+v", noTeam.Component, noTeam.Team)
	}
	plain := contrib.createTicket("GSD", map[string]any{"title": "No component"})
	if plain.Component != nil || plain.Team != nil {
		t.Fatalf("plain ticket = %+v / %+v", plain.Component, plain.Team)
	}
	contrib.must(400, "POST", "/api/v1/projects/GSD/tickets", map[string]any{"title": "x", "component_id": webComp.ID}) // another project's component
	contrib.must(400, "POST", "/api/v1/projects/GSD/tickets", map[string]any{"title": "x", "component_id": 999999})

	keys := func(query string) string {
		r := parse[items[domain.Ticket]](t, contrib.must(200, "GET", "/api/v1/projects/GSD/tickets"+query, nil))
		var ks []string
		for _, x := range r.Items {
			ks = append(ks, x.Key)
		}
		return strings.Join(ks, ",")
	}
	if got := keys(fmt.Sprintf("?component_id=%d", api.ID)); got != tk.Key {
		t.Errorf("component filter = %q", got)
	}
	if got := keys(fmt.Sprintf("?team_id=%d", platform.ID)); got != tk.Key {
		t.Errorf("team filter = %q", got)
	}
	if got := keys(fmt.Sprintf("?team_id=%d", growth.ID)); got != "" {
		t.Errorf("other team's filter = %q", got)
	}

	// Moving a component to another team moves its tickets' team with it: nothing is copied.
	moved := parse[domain.Component](t, owner.must(200, "PATCH", fmt.Sprintf("/api/v1/components/%d", api.ID), map[string]any{"owner_team_id": growth.ID}))
	if moved.OwnerTeam == nil || moved.OwnerTeam.ID != growth.ID {
		t.Fatalf("moved component = %+v", moved)
	}
	if got := parse[domain.Ticket](t, contrib.must(200, "GET", "/api/v1/tickets/"+tk.Key, nil)); got.Team == nil || got.Team.ID != growth.ID {
		t.Fatalf("ticket team after the component moved = %+v", got.Team)
	}
	owner.must(200, "PATCH", fmt.Sprintf("/api/v1/components/%d", api.ID), map[string]any{"owner_team_id": nil, "name": "Public API"})
	if got := parse[domain.Ticket](t, contrib.must(200, "GET", "/api/v1/tickets/"+tk.Key, nil)); got.Team != nil || got.Component.Name != "Public API" {
		t.Fatalf("after clearing the owner: %+v / %+v", got.Team, got.Component)
	}
	owner.must(409, "PATCH", fmt.Sprintf("/api/v1/components/%d", api.ID), map[string]any{"name": "ui"})
	owner.must(400, "PATCH", fmt.Sprintf("/api/v1/components/%d", api.ID), map[string]any{"owner_team_id": 999999})
	contrib.must(403, "PATCH", fmt.Sprintf("/api/v1/components/%d", api.ID), map[string]any{"name": "Nope"})
	contrib.must(403, "DELETE", fmt.Sprintf("/api/v1/components/%d", api.ID), nil)
	owner.must(404, "PATCH", "/api/v1/components/999999", map[string]any{"name": "Ghost"})

	// Changing a ticket's component is recorded; clearing it works; deleting the component clears it everywhere.
	contrib.must(200, "PATCH", "/api/v1/tickets/"+tk.Key, map[string]any{"component_id": ui.ID})
	contrib.must(200, "PATCH", "/api/v1/tickets/"+tk.Key, map[string]any{"component_id": nil})
	contrib.must(200, "PATCH", "/api/v1/tickets/"+tk.Key, map[string]any{"component_id": ui.ID})
	contrib.must(400, "PATCH", "/api/v1/tickets/"+tk.Key, map[string]any{"component_id": webComp.ID})
	events := parse[items[domain.Event]](t, contrib.must(200, "GET", "/api/v1/tickets/"+tk.Key+"/history", nil)).Items
	var comp []string
	for _, ev := range events {
		if ev.Field == "component" {
			comp = append(comp, ev.Old+">"+ev.New)
		}
	}
	if want := fmt.Sprintf("%d>%d,%d>,>%d", api.ID, ui.ID, ui.ID, ui.ID); strings.Join(comp, ",") != want {
		t.Fatalf("component history = %v, want %s", comp, want)
	}
	owner.must(204, "DELETE", fmt.Sprintf("/api/v1/components/%d", ui.ID), nil)
	if got := parse[domain.Ticket](t, contrib.must(200, "GET", "/api/v1/tickets/"+noTeam.Key, nil)); got.Component != nil {
		t.Fatalf("ticket kept a deleted component: %+v", got.Component)
	}
	if list := parse[items[domain.Component]](t, viewer.must(200, "GET", "/api/v1/projects/GSD/components", nil)).Items; len(list) != 1 || list[0].Name != "Public API" {
		t.Fatalf("components after delete = %+v", list)
	}
}

func TestTemplatesAndChecklists(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	owner.createProject("GSD")
	owner.setRole("GSD", contrib.User.ID, domain.ProjectContributor)

	tplURL := "/api/v1/projects/GSD/templates/bug"
	for _, c := range []*client{contrib, viewer} {
		c.must(403, "PUT", tplURL, map[string]any{"body": "x"})
		c.must(403, "DELETE", tplURL, nil)
	}
	owner.must(400, "PUT", "/api/v1/projects/GSD/templates/saga", map[string]any{"body": "x"})
	owner.must(400, "PUT", tplURL, map[string]any{"body": "  ", "checklist": []string{" "}}) // nothing to template
	owner.must(400, "PUT", tplURL, map[string]any{"checklist": []string{strings.Repeat("x", 201)}})
	tpl := parse[domain.Template](t, owner.must(200, "PUT", tplURL, map[string]any{
		"body": "What happened?\n\nWhat did you expect?", "checklist": []string{"Reproduce", " Write a failing test ", "", "Fix and verify"},
	}))
	if len(tpl.Checklist) != 3 || tpl.Checklist[1] != "Write a failing test" {
		t.Fatalf("template = %+v", tpl)
	}
	owner.must(200, "PUT", tplURL, map[string]any{"body": "What happened?\n\nWhat did you expect?", "checklist": tpl.Checklist}) // replace is fine
	if list := parse[items[domain.Template]](t, viewer.must(200, "GET", "/api/v1/projects/GSD/templates", nil)).Items; len(list) != 1 || list[0].Type != domain.TypeBug {
		t.Fatalf("templates = %+v", list)
	}

	steps := func(tk domain.Ticket) string {
		var out []string
		for _, it := range tk.Checklist {
			out = append(out, it.Text)
		}
		return strings.Join(out, "|")
	}
	// A bug with no description and no checklist gets both from the template.
	bug := contrib.createTicket("GSD", map[string]any{"title": "Crash on save", "type": "bug"})
	if !strings.HasPrefix(bug.Description, "What happened?") || steps(bug) != "Reproduce|Write a failing test|Fix and verify" {
		t.Fatalf("templated bug: %q / %s", bug.Description, steps(bug))
	}
	// An explicit description is kept; the checklist still comes from the template.
	own := contrib.createTicket("GSD", map[string]any{"title": "Crash on load", "type": "bug", "description": "My own words"})
	if own.Description != "My own words" || len(own.Checklist) != 3 {
		t.Fatalf("explicit description: %q / %s", own.Description, steps(own))
	}
	// An explicit checklist (even empty) replaces the template's.
	custom := contrib.createTicket("GSD", map[string]any{"title": "Crash on exit", "type": "bug", "checklist": []string{"One step"}})
	empty := contrib.createTicket("GSD", map[string]any{"title": "Crash on idle", "type": "bug", "checklist": []string{}})
	if steps(custom) != "One step" || len(empty.Checklist) != 0 {
		t.Fatalf("explicit checklists: %s / %v", steps(custom), empty.Checklist)
	}
	// Other types are unaffected.
	if task := contrib.createTicket("GSD", map[string]any{"title": "Plain task"}); task.Description != "" || len(task.Checklist) != 0 {
		t.Fatalf("task = %+v", task)
	}

	// Checklist editing: tick, rename, add, remove. History records it; the ETag does not move.
	before, _ := contrib.do("GET", "/api/v1/tickets/"+bug.Key, nil)
	first := bug.Checklist[0]
	ticked := parse[domain.ChecklistItem](t, contrib.must(200, "PATCH", fmt.Sprintf("/api/v1/tickets/%s/checklist/%d", bug.Key, first.ID), map[string]any{"done": true}))
	if !ticked.Done {
		t.Fatalf("ticked = %+v", ticked)
	}
	contrib.must(200, "PATCH", fmt.Sprintf("/api/v1/tickets/%s/checklist/%d", bug.Key, first.ID), map[string]any{"done": true}) // no change, no event
	contrib.must(200, "PATCH", fmt.Sprintf("/api/v1/tickets/%s/checklist/%d", bug.Key, first.ID), map[string]any{"done": false})
	contrib.must(200, "PATCH", fmt.Sprintf("/api/v1/tickets/%s/checklist/%d", bug.Key, first.ID), map[string]any{"text": "Reproduce on staging"})
	added := parse[domain.ChecklistItem](t, contrib.must(201, "POST", "/api/v1/tickets/"+bug.Key+"/checklist", map[string]any{"text": "  Tell support  "}))
	if added.Text != "Tell support" || added.Done {
		t.Fatalf("added = %+v", added)
	}
	contrib.must(204, "DELETE", fmt.Sprintf("/api/v1/tickets/%s/checklist/%d", bug.Key, bug.Checklist[2].ID), nil)
	after, _ := contrib.do("GET", "/api/v1/tickets/"+bug.Key, nil)
	if before.Header.Get("ETag") != after.Header.Get("ETag") {
		t.Error("ticking checklist steps changed the ticket's ETag, which would make other people's open edits stale")
	}
	got := parse[domain.Ticket](t, contrib.must(200, "GET", "/api/v1/tickets/"+bug.Key, nil))
	if steps(got) != "Reproduce on staging|Write a failing test|Tell support" {
		t.Fatalf("checklist now = %s", steps(got))
	}
	events := parse[items[domain.Event]](t, contrib.must(200, "GET", "/api/v1/tickets/"+bug.Key+"/history", nil)).Items
	var log []string
	for _, ev := range events {
		if ev.Field == "checklist" {
			log = append(log, ev.New)
		}
	}
	want := "checked: Reproduce|unchecked: Reproduce|renamed: Reproduce -> Reproduce on staging|added: Tell support|removed: Fix and verify"
	if strings.Join(log, "|") != want {
		t.Fatalf("checklist history:\n got %s\nwant %s", strings.Join(log, "|"), want)
	}

	// Permissions, validation, and scoping.
	viewer.must(403, "POST", "/api/v1/tickets/"+bug.Key+"/checklist", map[string]any{"text": "nope"})
	viewer.must(403, "PATCH", fmt.Sprintf("/api/v1/tickets/%s/checklist/%d", bug.Key, first.ID), map[string]any{"done": true})
	viewer.must(403, "DELETE", fmt.Sprintf("/api/v1/tickets/%s/checklist/%d", bug.Key, first.ID), nil)
	contrib.must(400, "POST", "/api/v1/tickets/"+bug.Key+"/checklist", map[string]any{"text": " "})
	contrib.must(400, "PATCH", fmt.Sprintf("/api/v1/tickets/%s/checklist/%d", bug.Key, first.ID), map[string]any{"text": ""})
	contrib.must(404, "PATCH", fmt.Sprintf("/api/v1/tickets/%s/checklist/%d", bug.Key, 999999), map[string]any{"done": true})
	contrib.must(404, "PATCH", fmt.Sprintf("/api/v1/tickets/%s/checklist/%d", own.Key, first.ID), map[string]any{"done": true}) // an item of another ticket
	contrib.must(404, "DELETE", fmt.Sprintf("/api/v1/tickets/%s/checklist/%d", own.Key, first.ID), nil)
	for i := len(got.Checklist); i < 50; i++ {
		contrib.must(201, "POST", "/api/v1/tickets/"+bug.Key+"/checklist", map[string]any{"text": fmt.Sprintf("step %d", i)})
	}
	contrib.must(400, "POST", "/api/v1/tickets/"+bug.Key+"/checklist", map[string]any{"text": "one too many"})

	// Deleting the template stops it applying, but tickets keep what they copied.
	owner.must(204, "DELETE", tplURL, nil)
	owner.must(404, "DELETE", tplURL, nil)
	if plain := contrib.createTicket("GSD", map[string]any{"title": "No template now", "type": "bug"}); plain.Description != "" || len(plain.Checklist) != 0 {
		t.Fatalf("bug after template deletion = %+v", plain)
	}
	if kept := parse[domain.Ticket](t, contrib.must(200, "GET", "/api/v1/tickets/"+own.Key, nil)); len(kept.Checklist) != 3 {
		t.Fatalf("ticket lost its checklist with the template: %+v", kept.Checklist)
	}
}

func TestSavedFilters(t *testing.T) {
	e := newEnv(t)
	owner := e.login("owner@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	maint := e.login("maint@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	owner.createProject("GSD")
	owner.setRole("GSD", contrib.User.ID, domain.ProjectContributor)
	owner.setRole("GSD", maint.User.ID, domain.ProjectMaintainer)
	url := "/api/v1/projects/GSD/filters"
	save := func(c *client, name string, shared bool, params map[string]string) *http.Response {
		resp, _ := c.do("POST", url, map[string]any{"name": name, "shared": shared, "params": params})
		return resp
	}
	names := func(c *client) string {
		var ns []string
		for _, f := range parse[items[domain.SavedFilter]](t, c.must(200, "GET", url, nil)).Items {
			ns = append(ns, f.Name)
		}
		return strings.Join(ns, ",")
	}

	// A viewer may keep personal filters (a preference), but cannot share them.
	mine := parse[domain.SavedFilter](t, viewer.must(201, "POST", url, map[string]any{"name": "My bugs", "params": map[string]string{"type": "bug", "assignee_id": "1"}}))
	if mine.Shared || !mine.Mine || mine.Params["type"] != "bug" || mine.Owner.ID != viewer.User.ID {
		t.Fatalf("personal filter = %+v", mine)
	}
	if resp := save(viewer, "Shared by viewer", true, map[string]string{"type": "bug"}); resp.StatusCode != 403 {
		t.Fatalf("viewer sharing = %d", resp.StatusCode)
	}
	if resp := save(contrib, "Open bugs", true, map[string]string{"type": "bug", "resolved": "false"}); resp.StatusCode != 201 {
		t.Fatalf("contributor sharing = %d", resp.StatusCode)
	}
	save(contrib, "Private to contrib", false, map[string]string{"label": "secret"})

	// Visibility: your own plus everyone's shared ones, personal first.
	if got := names(viewer); got != "My bugs,Open bugs" {
		t.Errorf("viewer sees %q", got)
	}
	if got := names(contrib); got != "Open bugs,Private to contrib" {
		t.Errorf("contributor sees %q", got)
	}
	if got := names(owner); got != "Open bugs" {
		t.Errorf("owner sees %q", got)
	}
	flagged := parse[items[domain.SavedFilter]](t, viewer.must(200, "GET", url, nil)).Items
	if !flagged[0].Mine || flagged[1].Mine {
		t.Errorf("mine flags: %+v", flagged)
	}

	// Validation.
	for name, body := range map[string]map[string]any{
		"no name":        {"name": " ", "params": map[string]string{"type": "bug"}},
		"no criteria":    {"name": "Empty", "params": map[string]string{}},
		"unknown key":    {"name": "Bad", "params": map[string]string{"password": "x"}},
		"empty value":    {"name": "Bad", "params": map[string]string{"type": ""}},
		"huge value":     {"name": "Bad", "params": map[string]string{"q": strings.Repeat("x", 201)}},
		"missing params": {"name": "Bad"},
	} {
		if resp, out := viewer.do("POST", url, body); resp.StatusCode != 400 {
			t.Errorf("%s: status %d: %s", name, resp.StatusCode, out)
		}
	}
	if resp := save(viewer, "my BUGS", false, map[string]string{"type": "bug"}); resp.StatusCode != 409 {
		t.Errorf("duplicate name (any case) = %d", resp.StatusCode)
	}
	if resp := save(contrib, "My bugs", false, map[string]string{"type": "bug"}); resp.StatusCode != 201 { // another user may reuse a name
		t.Errorf("same name, different owner = %d", resp.StatusCode)
	}

	// Deleting: owners delete their own; strangers cannot even see personal filters; shared ones
	// can be deleted by their owner or a maintainer, but not by another contributor.
	list := parse[items[domain.SavedFilter]](t, contrib.must(200, "GET", url, nil)).Items
	var shared, private domain.SavedFilter
	for _, f := range list {
		switch f.Name {
		case "Open bugs":
			shared = f
		case "Private to contrib":
			private = f
		}
	}
	viewer.must(404, "DELETE", fmt.Sprintf("/api/v1/filters/%d", private.ID), nil) // not visible to the viewer
	viewer.must(403, "DELETE", fmt.Sprintf("/api/v1/filters/%d", shared.ID), nil)  // visible but not theirs
	owner.must(204, "DELETE", fmt.Sprintf("/api/v1/filters/%d", shared.ID), nil)   // project admin may remove a shared one
	contrib.must(404, "DELETE", fmt.Sprintf("/api/v1/filters/%d", shared.ID), nil)
	contrib.must(204, "DELETE", fmt.Sprintf("/api/v1/filters/%d", private.ID), nil)
	save(contrib, "Team view", true, map[string]string{"label": "team"})
	list = parse[items[domain.SavedFilter]](t, maint.must(200, "GET", url, nil)).Items
	for _, f := range list {
		if f.Name == "Team view" {
			maint.must(204, "DELETE", fmt.Sprintf("/api/v1/filters/%d", f.ID), nil) // a maintainer may remove a shared filter
		}
	}
	viewer.must(204, "DELETE", fmt.Sprintf("/api/v1/filters/%d", mine.ID), nil)
	viewer.must(404, "DELETE", fmt.Sprintf("/api/v1/filters/%d", mine.ID), nil)
}

func TestEpicFilterAndStatusSince(t *testing.T) {
	e := newEnv(t)
	c := e.login("dev@example.com", domain.RoleMember)
	p := c.createProject("GSD")
	wf := c.workflow("GSD")

	epic := c.createTicket("GSD", map[string]any{"title": "Epic", "type": "epic"})
	other := c.createTicket("GSD", map[string]any{"title": "Other epic", "type": "epic"})
	story := c.createTicket("GSD", map[string]any{"title": "Story", "type": "story", "parent_key": epic.Key})
	sub := c.createTicket("GSD", map[string]any{"title": "Sub", "type": "sub-task", "parent_key": story.Key})
	c.createTicket("GSD", map[string]any{"title": "Elsewhere", "type": "story", "parent_key": other.Key})
	c.createTicket("GSD", map[string]any{"title": "Loose"})

	keys := func(query string) string {
		r := parse[items[domain.Ticket]](t, c.must(200, "GET", "/api/v1/projects/GSD/tickets"+query, nil))
		var ks []string
		for _, x := range r.Items {
			ks = append(ks, x.Key)
		}
		return strings.Join(ks, ",")
	}
	if got := keys("?epic=" + epic.Key); got != sub.Key+","+story.Key { // children and their sub-tasks, newest first
		t.Errorf("epic filter = %q, want %q", got, sub.Key+","+story.Key)
	}
	if got := keys("?epic=" + strings.ToLower(epic.Key)); got != sub.Key+","+story.Key {
		t.Errorf("lower-case epic filter = %q", got)
	}
	for _, bad := range []string{"?epic=nope", "?epic=WEB-1"} {
		c.must(400, "GET", "/api/v1/projects/GSD/tickets"+bad, nil)
	}

	// Time in status: status_since is when the ticket entered its current status.
	tk := parse[domain.Ticket](t, c.must(200, "GET", "/api/v1/tickets/"+story.Key, nil))
	if d := time.Since(tk.StatusSince); d < 0 || d > time.Minute {
		t.Fatalf("status_since for a new ticket = %v ago", d)
	}
	if err := e.st.ShiftTicketHistory(context.Background(), p.ID, story.Number, 72*time.Hour); err != nil {
		t.Fatal(err)
	}
	aged := parse[domain.Ticket](t, c.must(200, "GET", "/api/v1/tickets/"+story.Key, nil))
	if d := time.Since(aged.StatusSince); d < 71*time.Hour || d > 73*time.Hour {
		t.Fatalf("status_since after a 72h shift = %v ago", d)
	}
	moved := parse[domain.Ticket](t, c.must(200, "POST", "/api/v1/tickets/"+story.Key+"/transition", map[string]any{"status_id": statusByName(wf, "In Progress").ID}))
	if d := time.Since(moved.StatusSince); d < 0 || d > time.Minute {
		t.Fatalf("status_since right after a move = %v ago", d)
	}
	// Editing other fields does not restart the clock.
	c.must(200, "PATCH", "/api/v1/tickets/"+story.Key, map[string]any{"title": "Story, renamed"})
	if again := parse[domain.Ticket](t, c.must(200, "GET", "/api/v1/tickets/"+story.Key, nil)); !again.StatusSince.Equal(moved.StatusSince) {
		t.Fatalf("an edit changed status_since: %v -> %v", moved.StatusSince, again.StatusSince)
	}
}
