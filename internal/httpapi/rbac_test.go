package httpapi

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// Access levels, lowest to highest. Org admins hold every project right.
const (
	lvPublic      = -1 // takes no session; authenticated by its own credential
	lvAnyone      = 0  // any signed-in person (including one with no project role)
	lvContributor = 1
	lvMaintainer  = 2
	lvProjectAdm  = 3
	lvOrgAdmin    = 4
)

type rule struct {
	level int
	// hidden: a person below the level is told "not found", so existence is not revealed.
	hidden bool
	// missing: the fixture's ticket is not what the route needs, so an allowed call may answer 404.
	missing bool
	// owner: the resource belongs to one person; others cannot see it, so only the owner is checked.
	owner bool
	// stream: a live stream never ends on its own, so only the anonymous refusal is exercised here;
	// its access and behaviour have their own tests.
	stream bool
}

// accessRules classifies every route. A route missing here fails
// TestRoutesAreClassified, so a new endpoint cannot ship without someone deciding who may call it.
// GET routes not listed are open to any signed-in person (everyone can view all projects).
var accessRules = map[string]rule{
	"GET /version":                              {level: lvPublic},
	"GET /tickets/{ticketKey}/epic-report":      {level: lvAnyone, missing: true}, // the fixture ticket is not an epic
	"POST /auth/login":                          {level: lvPublic},
	"POST /integrations/github/webhook":         {level: lvPublic},
	"POST /intake/tickets":                      {level: lvPublic},
	"POST /auth/logout":                         {level: lvAnyone, owner: true}, // ends the caller's own session
	"PATCH /me":                                 {level: lvAnyone},
	"PUT /me/password":                          {level: lvAnyone, owner: true}, // needs the caller's own password
	"POST /projects":                            {level: lvAnyone},
	"POST /notifications/read-all":              {level: lvAnyone},
	"POST /notifications/{notificationID}/read": {level: lvAnyone, owner: true},
	"POST /projects/{key}/filters":              {level: lvAnyone}, // personal filters; sharing one needs contributor
	"DELETE /filters/{filterID}":                {level: lvAnyone, owner: true},

	"POST /users":                             {level: lvOrgAdmin},
	"PATCH /users/{userID}":                   {level: lvOrgAdmin},
	"PUT /users/{userID}/password":            {level: lvOrgAdmin},
	"POST /users/{userID}/disable":            {level: lvOrgAdmin},
	"POST /users/{userID}/enable":             {level: lvOrgAdmin},
	"POST /teams":                             {level: lvOrgAdmin},
	"POST /teams/{teamID}/members":            {level: lvOrgAdmin, missing: true}, // an empty body names no user
	"DELETE /teams/{teamID}/members/{userID}": {level: lvOrgAdmin},
	"POST /reminders/run":                     {level: lvOrgAdmin},

	"PUT /projects/{key}/members/{userID}":            {level: lvProjectAdm},
	"DELETE /projects/{key}/members/{userID}":         {level: lvProjectAdm},
	"GET /projects/{key}/webhooks":                    {level: lvProjectAdm},
	"POST /projects/{key}/webhooks":                   {level: lvProjectAdm},
	"PATCH /webhooks/{webhookID}":                     {level: lvProjectAdm},
	"DELETE /webhooks/{webhookID}":                    {level: lvProjectAdm},
	"POST /webhooks/{webhookID}/test":                 {level: lvProjectAdm},
	"GET /webhooks/{webhookID}/deliveries":            {level: lvProjectAdm},
	"POST /webhook-deliveries/{deliveryID}/redeliver": {level: lvProjectAdm},
	"GET /projects/{key}/intake-tokens":               {level: lvProjectAdm},
	"POST /projects/{key}/intake-tokens":              {level: lvProjectAdm},
	"DELETE /intake-tokens/{tokenID}":                 {level: lvProjectAdm},

	"POST /projects/{key}/workflow/statuses":                         {level: lvMaintainer},
	"PATCH /projects/{key}/workflow/statuses/{statusID}":             {level: lvMaintainer},
	"DELETE /projects/{key}/workflow/statuses/{statusID}":            {level: lvMaintainer},
	"PUT /projects/{key}/workflow/order":                             {level: lvMaintainer},
	"PUT /projects/{key}/workflow/transitions":                       {level: lvMaintainer},
	"POST /projects/{key}/boards":                                    {level: lvMaintainer},
	"PATCH /boards/{boardID}":                                        {level: lvMaintainer},
	"DELETE /boards/{boardID}":                                       {level: lvMaintainer},
	"PUT /boards/{boardID}/columns":                                  {level: lvMaintainer},
	"PUT /boards/{boardID}/cycle-time-statuses":                      {level: lvMaintainer},
	"POST /projects/{key}/sprints":                                   {level: lvMaintainer},
	"GET /grooming-sessions/{sessionID}/events":                      {level: lvAnyone, stream: true},
	"GET /retros/{retroID}/events":                                   {level: lvAnyone, stream: true},
	"POST /sprints/{sprintID}/retro":                                 {level: lvMaintainer},
	"GET /sprints/{sprintID}/retro":                                  {level: lvAnyone, missing: true},
	"DELETE /retros/{retroID}":                                       {level: lvMaintainer},
	"PUT /retros/{retroID}/goal":                                     {level: lvMaintainer},
	"POST /retros/{retroID}/cards":                                   {level: lvContributor},
	"PATCH /retros/{retroID}/cards/{cardID}":                         {level: lvContributor, missing: true}, // a card is its author's until the reveal
	"DELETE /retros/{retroID}/cards/{cardID}":                        {level: lvContributor, missing: true},
	"PUT /retros/{retroID}/cards/{cardID}/repeat":                    {level: lvContributor, missing: true},
	"POST /retros/{retroID}/cards/{cardID}/merge":                    {level: lvMaintainer},
	"POST /retros/{retroID}/reveal":                                  {level: lvMaintainer},
	"PUT /retros/{retroID}/votes/{cardID}":                           {level: lvContributor, missing: true},
	"PUT /retros/{retroID}/pulse":                                    {level: lvContributor},
	"POST /retros/{retroID}/actions":                                 {level: lvMaintainer},
	"DELETE /retros/{retroID}/actions/{ticketKey}":                   {level: lvMaintainer, missing: true}, // the fixture ticket is not one of its actions
	"POST /retros/{retroID}/close":                                   {level: lvMaintainer},
	"PUT /projects/{key}/retro-settings":                             {level: lvMaintainer},
	"POST /projects/{key}/grooming-sessions":                         {level: lvMaintainer},
	"PATCH /grooming-sessions/{sessionID}":                           {level: lvMaintainer},
	"DELETE /grooming-sessions/{sessionID}":                          {level: lvMaintainer},
	"POST /grooming-sessions/{sessionID}/start":                      {level: lvMaintainer},
	"POST /grooming-sessions/{sessionID}/close":                      {level: lvMaintainer},
	"POST /grooming-sessions/{sessionID}/tickets":                    {level: lvMaintainer},
	"DELETE /grooming-sessions/{sessionID}/tickets/{ticketKey}":      {level: lvMaintainer},
	"POST /grooming-sessions/{sessionID}/tickets/{ticketKey}/move":   {level: lvMaintainer},
	"POST /grooming-sessions/{sessionID}/tickets/{ticketKey}/open":   {level: lvMaintainer},
	"PUT /grooming-sessions/{sessionID}/tickets/{ticketKey}/vote":    {level: lvContributor},
	"POST /grooming-sessions/{sessionID}/tickets/{ticketKey}/reveal": {level: lvMaintainer},
	"POST /grooming-sessions/{sessionID}/tickets/{ticketKey}/revote": {level: lvMaintainer},
	"POST /grooming-sessions/{sessionID}/tickets/{ticketKey}/accept": {level: lvMaintainer},
	"POST /grooming-sessions/{sessionID}/tickets/{ticketKey}/skip":   {level: lvMaintainer},
	"PATCH /sprints/{sprintID}":                                      {level: lvMaintainer},
	"DELETE /sprints/{sprintID}":                                     {level: lvMaintainer},
	"POST /sprints/{sprintID}/start":                                 {level: lvMaintainer},
	"POST /sprints/{sprintID}/complete":                              {level: lvMaintainer},
	"POST /projects/{key}/components":                                {level: lvMaintainer},
	"PATCH /components/{componentID}":                                {level: lvMaintainer},
	"DELETE /components/{componentID}":                               {level: lvMaintainer},
	"PUT /projects/{key}/templates/{type}":                           {level: lvMaintainer},
	"DELETE /projects/{key}/templates/{type}":                        {level: lvMaintainer},
	"PUT /projects/{key}/integrations/github":                        {level: lvMaintainer},
	"DELETE /projects/{key}/integrations/github":                     {level: lvMaintainer},

	"POST /projects/{key}/tickets":                   {level: lvContributor},
	"PATCH /tickets/{ticketKey}":                     {level: lvContributor},
	"POST /tickets/{ticketKey}/transition":           {level: lvContributor},
	"POST /tickets/{ticketKey}/rank":                 {level: lvContributor},
	"POST /tickets/{ticketKey}/comments":             {level: lvContributor},
	"POST /tickets/{ticketKey}/checklist":            {level: lvContributor},
	"PATCH /tickets/{ticketKey}/checklist/{itemID}":  {level: lvContributor},
	"DELETE /tickets/{ticketKey}/checklist/{itemID}": {level: lvContributor},
	"DELETE /tickets/{ticketKey}":                    {level: lvMaintainer}, // deleting a ticket is a maintainer's right (P4)
}

func serverRoutes(t *testing.T) []string {
	t.Helper()
	h := New(Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Ping: fakePinger{}})
	var out []string
	err := chi.Walk(h.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if p, ok := strings.CutPrefix(route, "/api/v1"); ok {
			out = append(out, method+" "+strings.TrimSuffix(p, "/"))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func ruleFor(route string) (rule, bool) {
	if r, ok := accessRules[route]; ok {
		return r, true
	}
	if strings.HasPrefix(route, "GET ") {
		return rule{level: lvAnyone}, true
	}
	return rule{}, false
}

// Every route is classified, and the table names no route that does not exist.
func TestRoutesAreClassified(t *testing.T) {
	served := map[string]bool{}
	for _, r := range serverRoutes(t) {
		served[r] = true
		if _, ok := ruleFor(r); !ok {
			t.Errorf("route %q has no access rule: decide who may call it and add it to accessRules", r)
		}
	}
	for r := range accessRules {
		if !served[r] {
			t.Errorf("accessRules names %q, which is not served", r)
		}
	}
}

type rbacFixture struct {
	params map[string]string
}

// fixture builds a fresh project with one of everything a route can name.
func (e *env) rbacFixture(t *testing.T, admin *client, n int, people map[string]*client) rbacFixture {
	t.Helper()
	key := fmt.Sprintf("R%d", 100+n)
	admin.must(http.StatusCreated, "POST", "/api/v1/projects", map[string]any{"key": key, "name": key, "method": "scrum"})
	for role, pr := range map[string]domain.ProjectRole{"contributor": domain.ProjectContributor, "maintainer": domain.ProjectMaintainer, "projadmin": domain.ProjectAdmin} {
		admin.setRole(key, people[role].User.ID, pr)
	}
	base := "/api/v1/projects/" + key
	tk := admin.createTicket(key, map[string]any{"title": "Fixture", "type": "task"})
	st := admin.statuses(key)
	var statusID int64
	for _, id := range st {
		statusID = id
		break
	}
	boards := parse[items[domain.Board]](t, admin.must(http.StatusOK, "GET", base+"/boards", nil)).Items
	sprint := parse[domain.Sprint](t, admin.must(http.StatusCreated, "POST", base+"/sprints", map[string]any{"name": "S"}))
	rs := admin.newSprint(key, "RS")
	admin.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/sprints/%d/start", rs.ID), map[string]any{"ends_on": inDays(7)})
	retro := parse[domain.Retro](t, admin.must(http.StatusCreated, "POST", fmt.Sprintf("/api/v1/sprints/%d/retro", rs.ID), nil))
	card := parse[domain.RetroBoard](t, admin.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/retros/%d/cards", retro.ID), map[string]any{"column": "keep", "body": "Fixture card"})).Cards[0]
	groom := admin.newGrooming(key, "G")
	admin.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/grooming-sessions/%d/tickets", groom.ID), map[string]any{"keys": []string{tk.Key}})
	comp := parse[domain.Component](t, admin.must(http.StatusCreated, "POST", base+"/components", map[string]any{"name": "C"}))
	team := parse[domain.Team](t, admin.must(http.StatusCreated, "POST", "/api/v1/teams", map[string]any{"name": fmt.Sprintf("T%d", n)}))
	hook := parse[domain.WebhookEndpoint](t, admin.must(http.StatusCreated, "POST", base+"/webhooks", map[string]any{"url": "https://example.com/h"}))
	admin.must(http.StatusAccepted, "POST", fmt.Sprintf("/api/v1/webhooks/%d/test", hook.ID), nil)
	deliveries := parse[items[domain.WebhookDelivery]](t, admin.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/webhooks/%d/deliveries", hook.ID), nil)).Items
	tok := parse[domain.IntakeToken](t, admin.must(http.StatusCreated, "POST", base+"/intake-tokens", map[string]any{"name": "ci"}))
	admin.must(http.StatusCreated, "POST", base+"/filters", map[string]any{"name": "mine", "params": map[string]string{"q": "x"}})
	filters := parse[items[domain.SavedFilter]](t, admin.must(http.StatusOK, "GET", base+"/filters", nil)).Items
	item := parse[domain.ChecklistItem](t, admin.must(http.StatusCreated, "POST", "/api/v1/tickets/"+tk.Key+"/checklist", map[string]any{"text": "do"}))
	other := e.user(fmt.Sprintf("other%d@example.com", n), domain.RoleMember)
	admin.setRole(key, other.ID, domain.ProjectContributor)
	admin.must(http.StatusNoContent, "POST", fmt.Sprintf("/api/v1/teams/%d/members", team.ID), map[string]any{"user_id": other.ID})
	admin.must(http.StatusOK, "PUT", base+"/templates/bug", map[string]any{"body": "What happened?"})
	if len(boards) == 0 || len(deliveries) == 0 || len(filters) == 0 {
		t.Fatalf("fixture incomplete: boards=%d deliveries=%d filters=%d", len(boards), len(deliveries), len(filters))
	}
	return rbacFixture{params: map[string]string{
		"key": key, "ticketKey": tk.Key, "userID": fmt.Sprint(other.ID), "teamID": fmt.Sprint(team.ID),
		"boardID": fmt.Sprint(boards[0].ID), "sprintID": fmt.Sprint(sprint.ID), "statusID": fmt.Sprint(statusID),
		"componentID": fmt.Sprint(comp.ID), "filterID": fmt.Sprint(filters[0].ID), "tokenID": fmt.Sprint(tok.ID),
		"webhookID": fmt.Sprint(hook.ID), "deliveryID": fmt.Sprint(deliveries[0].ID), "notificationID": "1",
		"itemID": fmt.Sprint(item.ID), "type": "bug", "sessionID": fmt.Sprint(groom.ID), "retroID": fmt.Sprint(retro.ID), "cardID": fmt.Sprint(card.ID),
	}}
}

func (f rbacFixture) path(route string) string {
	p := route
	for k, v := range f.params {
		p = strings.ReplaceAll(p, "{"+k+"}", v)
	}
	return "/api/v1" + p
}

// The access audit: for every route, each role below its level is refused and
// each role at or above it is let in. Every route gets a fresh project, so one
// call cannot change what the next one sees.
func TestAccessAudit(t *testing.T) {
	e := newEnv(t, integrations)
	admin := e.login("audit-admin@example.com", domain.RoleAdmin)
	people := map[string]*client{
		"viewer":      e.login("audit-viewer@example.com", domain.RoleMember),
		"contributor": e.login("audit-contrib@example.com", domain.RoleMember),
		"maintainer":  e.login("audit-maint@example.com", domain.RoleMember),
		"projadmin":   e.login("audit-padmin@example.com", domain.RoleMember),
		"orgadmin":    admin,
	}
	order := []struct {
		name  string
		level int
	}{{"viewer", lvAnyone}, {"contributor", lvContributor}, {"maintainer", lvMaintainer}, {"projadmin", lvProjectAdm}, {"orgadmin", lvOrgAdmin}}

	nextFixture := 1000
	for n, route := range serverRoutes(t) {
		rl, ok := ruleFor(route)
		if !ok || rl.level == lvPublic {
			continue
		}
		method, pattern, _ := strings.Cut(route, " ")
		t.Run(route, func(t *testing.T) {
			fx := e.rbacFixture(t, admin, n, people)
			body := any(map[string]any{})
			if method == "GET" || method == "DELETE" {
				body = nil
			}
			// Anonymous callers are always refused.
			if resp, _ := e.anon().do(method, fx.path(pattern), body); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("anonymous = %d, want 401", resp.StatusCode)
			}
			if rl.owner || rl.stream {
				return // refused for non-owners by being invisible; the owner paths have their own tests
			}
			for _, who := range order {
				call := fx
				if who.level >= rl.level { // an allowed call may change things, so it gets a fresh project
					nextFixture++
					call = e.rbacFixture(t, admin, nextFixture, people)
				}
				resp, out := people[who.name].do(method, call.path(pattern), body)
				switch {
				case who.level < rl.level:
					want := http.StatusForbidden
					if rl.hidden {
						want = http.StatusNotFound
					}
					if resp.StatusCode != want {
						t.Errorf("%s = %d, want %d (below the required level): %s", who.name, resp.StatusCode, want, out)
					}
				default:
					if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || (resp.StatusCode == http.StatusNotFound && !rl.missing) {
						t.Errorf("%s = %d, want the call allowed: %s", who.name, resp.StatusCode, out)
					}
				}
			}
		})
	}
}
