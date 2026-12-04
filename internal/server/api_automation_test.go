package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/automation"
	"github.com/clbi/prowiki/internal/gitlab"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/outbound"
	"github.com/clbi/prowiki/internal/webhooks"
)

func drain(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	w := jobs.NewWorker(pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	w.Handle(items.JobItemEvent, automation.HandleItemEvent(pool))
	w.Handle(gitlab.JobDelivery, gitlab.HandleDelivery(pool))
	w.Handle(webhooks.JobDelivery, webhooks.HandleDelivery(pool))
	w.Handle(outbound.JobSend, (&outbound.Sender{Pool: pool, AllowPrivate: true}).Handle())
	if err := w.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var failed int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE done_at IS NULL AND kind NOT IN ('notify.email', 'webhook.send')`).Scan(&failed); err != nil || failed != 0 {
		var msg *string
		_ = pool.QueryRow(context.Background(), `SELECT last_error FROM jobs WHERE done_at IS NULL AND kind NOT IN ('notify.email', 'webhook.send') LIMIT 1`).Scan(&msg)
		t.Fatalf("unfinished jobs: %d %v %v", failed, err, msg)
	}
}

func hook(h http.Handler, id, token, event, uuid, body string) int {
	r := httptest.NewRequest("POST", "/hooks/gitlab/"+id, strings.NewReader(body))
	r.Header.Set("X-Gitlab-Token", token)
	r.Header.Set("X-Gitlab-Event", event)
	if uuid != "" {
		r.Header.Set("X-Gitlab-Event-UUID", uuid)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec.Code
}

func TestAutomationRules(t *testing.T) {
	h, pool := newAPIWithPool(t)
	admin := devLogin(t, h, "pm@example.com")
	admin.do("POST", "/api/v1/spaces", `{"key":"PROD","name":"Product","type":"product"}`, nil)

	if code := admin.do("POST", "/api/v1/spaces/PROD/automation/rules", `{"name":"x","trigger":"item.created","condition":"type =","actions":[{"type":"add_label","label":"triage"}]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad condition: %d", code)
	}
	if code := admin.do("POST", "/api/v1/spaces/PROD/automation/rules", `{"name":"Triage bugs","enabled":true,"trigger":"item.created","condition":"type = bug","actions":[{"type":"add_label","label":"triage"},{"type":"assign","user":"reporter"},{"type":"transition","status":"Selected"}]}`, nil); code != http.StatusCreated {
		t.Fatalf("create rule: %d", code)
	}
	// Rules that move items back and forth stop after a few rounds.
	admin.do("POST", "/api/v1/spaces/PROD/automation/rules", `{"name":"Ping","enabled":true,"trigger":"item.transitioned","toStatus":"Selected","actions":[{"type":"transition","status":"Backlog"}]}`, nil)
	admin.do("POST", "/api/v1/spaces/PROD/automation/rules", `{"name":"Pong","enabled":true,"trigger":"item.transitioned","toStatus":"Backlog","actions":[{"type":"transition","status":"Selected"}]}`, nil)

	admin.do("POST", "/api/v1/spaces/PROD/items", `{"type":"bug","title":"Crash"}`, nil)
	admin.do("POST", "/api/v1/spaces/PROD/items", `{"type":"story","title":"Feature"}`, nil)
	drain(t, pool)

	var bug itemViewResp
	admin.do("GET", "/api/v1/items/PROD-1", "", &bug)
	if len(bug.Item.Labels) != 1 || bug.Item.Assignee == nil {
		t.Fatalf("bug after rule: %+v", bug.Item)
	}
	var story itemViewResp
	admin.do("GET", "/api/v1/items/PROD-2", "", &story)
	if len(story.Item.Labels) != 0 {
		t.Fatalf("story should not match: %+v", story.Item)
	}
	var runs struct {
		Runs []struct{ RuleName, Outcome string }
	}
	if code := admin.do("GET", "/api/v1/spaces/PROD/automation/runs", "", &runs); code != 200 || len(runs.Runs) < 4 {
		t.Fatalf("runs: %d %+v", code, runs)
	}
	var skipped bool
	for _, r := range runs.Runs {
		skipped = skipped || (r.RuleName == "Triage bugs" && r.Outcome == "skipped")
	}
	if !skipped {
		t.Fatalf("expected a skipped run for the story: %+v", runs)
	}
}

func TestGitLabWebhooks(t *testing.T) {
	h, pool := newAPIWithPool(t)
	admin := devLogin(t, h, "pm@example.com")
	other := devLogin(t, h, "other@example.com")
	admin.do("POST", "/api/v1/spaces", `{"key":"PROD","name":"Product","type":"product"}`, nil)
	admin.do("POST", "/api/v1/spaces/PROD/items", `{"type":"story","title":"Pay with Swish"}`, nil)

	var in struct{ ID, WebhookURL, Secret string }
	if code := admin.do("POST", "/api/v1/spaces/PROD/integrations/gitlab", `{"name":"shop","url":"https://gitlab.example.com/shop"}`, &in); code != http.StatusCreated || in.Secret == "" || in.WebhookURL != "http://prowiki.test/hooks/gitlab/"+in.ID {
		t.Fatalf("create integration: %d %+v", code, in)
	}
	if code := other.do("GET", "/api/v1/spaces/PROD/integrations/gitlab", "", nil); code != http.StatusNotFound {
		t.Fatalf("outsider list: %d", code)
	}
	var rules struct{ Rules []struct{ Trigger string } }
	admin.do("GET", "/api/v1/spaces/PROD/automation/rules", "", &rules)
	if len(rules.Rules) != 4 {
		t.Fatalf("default rules: %+v", rules)
	}

	project := `"project":{"path_with_namespace":"acme/shop","web_url":"https://gitlab.example.com/acme/shop"}`
	push := `{"object_kind":"push","before":"0000000000000000000000000000000000000000","after":"abc","ref":"refs/heads/feature/prod-1-swish",` + project +
		`,"user_name":"Dev","commits":[{"id":"abc123456789","message":"PROD-1 add Swish client\n\nmore","url":"https://gitlab.example.com/c/abc"}]}`
	if code := hook(h, in.ID, "wrong", "Push Hook", "u1", push); code != http.StatusUnauthorized {
		t.Fatalf("bad token: %d", code)
	}
	if code := hook(h, in.ID, in.Secret, "Push Hook", "u1", push); code != http.StatusAccepted {
		t.Fatalf("push: %d", code)
	}
	if code := hook(h, in.ID, in.Secret, "Push Hook", "u1", push); code != http.StatusAccepted {
		t.Fatalf("duplicate: %d", code)
	}
	drain(t, pool)
	var view struct {
		Item          itemResp
		ExternalLinks []struct{ Kind, State string }
	}
	admin.do("GET", "/api/v1/items/PROD-1", "", &view)
	if view.Item.StatusName != "In progress" || len(view.ExternalLinks) != 2 {
		t.Fatalf("after push: %+v", view)
	}

	mr := func(action, state string) string {
		return `{"object_kind":"merge_request",` + project + `,"user":{"name":"Dev"},"object_attributes":{"iid":7,"title":"Swish payments","description":"Closes PROD-1","source_branch":"feature/prod-1-swish","state":"` + state + `","action":"` + action + `","url":"https://gitlab.example.com/acme/shop/-/merge_requests/7"}}`
	}
	hook(h, in.ID, in.Secret, "Merge Request Hook", "u2", mr("open", "opened"))
	pipeline := `{"object_kind":"pipeline",` + project + `,"user":{"name":"Dev"},"object_attributes":{"id":99,"ref":"feature/prod-1-swish","status":"failed"},"merge_request":{"iid":7}}`
	hook(h, in.ID, in.Secret, "Pipeline Hook", "u3", pipeline)
	hook(h, in.ID, in.Secret, "Merge Request Hook", "u4", mr("merge", "merged"))
	drain(t, pool)

	admin.do("GET", "/api/v1/items/PROD-1", "", &view)
	if view.Item.StatusName != "Done" || len(view.ExternalLinks) != 4 {
		t.Fatalf("after merge: %+v", view)
	}
	var comments struct{ Comments []struct{ Author *struct{} } }
	admin.do("GET", "/api/v1/items/PROD-1/comments", "", &comments)
	if len(comments.Comments) != 1 || comments.Comments[0].Author != nil {
		t.Fatalf("pipeline comment: %+v", comments)
	}

	var deliveries struct {
		Deliveries []struct{ ID, Status, Result string }
	}
	admin.do("GET", "/api/v1/spaces/PROD/integrations/gitlab/"+in.ID+"/deliveries", "", &deliveries)
	if len(deliveries.Deliveries) != 4 {
		t.Fatalf("deliveries: %+v", deliveries)
	}
	for _, d := range deliveries.Deliveries {
		if d.Status != "processed" {
			t.Errorf("delivery %s: %s %s", d.ID, d.Status, d.Result)
		}
	}
	if code := admin.do("POST", "/api/v1/spaces/PROD/integrations/gitlab/"+in.ID+"/deliveries/"+deliveries.Deliveries[0].ID+"/replay", "", nil); code != http.StatusAccepted {
		t.Fatalf("replay: %d", code)
	}
	drain(t, pool)

	// Unrelated events are stored but ignored.
	hook(h, in.ID, in.Secret, "Push Hook", "u5", `{"object_kind":"push","before":"a","after":"b","ref":"refs/heads/main",`+project+`,"commits":[]}`)
	drain(t, pool)
	admin.do("GET", "/api/v1/spaces/PROD/integrations/gitlab/"+in.ID+"/deliveries", "", &deliveries)
	if deliveries.Deliveries[0].Status != "ignored" {
		t.Fatalf("ignored: %+v", deliveries.Deliveries[0])
	}
	if code := admin.do("DELETE", "/api/v1/spaces/PROD/integrations/gitlab/"+in.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code := hook(h, in.ID, in.Secret, "Push Hook", "u6", push); code != http.StatusUnauthorized {
		t.Fatalf("hook after delete: %d", code)
	}
}
