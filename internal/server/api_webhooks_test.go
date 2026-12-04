package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/clbi/prowiki/internal/outbound"
)

func inboundHook(h http.Handler, id, token, delivery, body string) int {
	r := httptest.NewRequest("POST", "/hooks/in/"+id, strings.NewReader(body))
	if token != "" {
		r.Header.Set("X-ProWiki-Token", token)
	}
	if delivery != "" {
		r.Header.Set("X-ProWiki-Delivery", delivery)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec.Code
}

func TestInboundWebhooks(t *testing.T) {
	h, pool := newAPIWithPool(t)
	admin := devLogin(t, h, "pm@example.com")
	member := devLogin(t, h, "dev@example.com")
	admin.do("POST", "/api/v1/spaces", `{"key":"OPS","name":"Operations","type":"product"}`, nil)

	// An incident type with a field for the external ticket id.
	var types struct {
		ItemTypes []struct{ Key, WorkflowID string }
	}
	admin.do("GET", "/api/v1/spaces/OPS/item-types", "", &types)
	wf := types.ItemTypes[0].WorkflowID
	if code := admin.do("POST", "/api/v1/spaces/OPS/item-types", `{"key":"incident","name":"Incident","color":"red","workflowId":"`+wf+`","level":0,
		"fields":[{"key":"ticket","name":"Ticket","type":"text"},{"key":"severity","name":"Severity","type":"text"}]}`, nil); code != http.StatusCreated {
		t.Fatalf("create type: %d", code)
	}

	// Validation.
	if code := admin.do("POST", "/api/v1/spaces/OPS/integrations/webhooks", `{"name":"x","mapping":{}}`, nil); code != http.StatusBadRequest {
		t.Fatalf("mapping without item: %d", code)
	}
	if code := admin.do("POST", "/api/v1/spaces/OPS/integrations/webhooks", `{"name":"x","mapping":{"itemKey":"a b"}}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad path: %d", code)
	}
	if code := admin.do("POST", "/api/v1/spaces/OPS/integrations/webhooks", `{"name":"x","mapping":{"itemKey":"k","fields":{"event":"a"}}}`, nil); code != http.StatusBadRequest {
		t.Fatalf("reserved variable: %d", code)
	}
	if code := member.do("POST", "/api/v1/spaces/OPS/integrations/webhooks", `{"name":"x","mapping":{"itemKey":"k"}}`, nil); code != http.StatusForbidden && code != http.StatusNotFound {
		t.Fatalf("non-admin create: %d", code)
	}

	var ep struct {
		ID, WebhookURL, Secret string
	}
	if code := admin.do("POST", "/api/v1/spaces/OPS/integrations/webhooks", `{"name":"Pager","mapping":{
		"event":"action",
		"itemKey":"incident.prowiki_key",
		"matchField":"ticket","matchPath":"incident.id",
		"fields":{"title":"incident.title","severity":"incident.severity","state":"incident.state"},
		"create":{"type":"incident","title":"Incident: {{title}}","events":["opened"],"field":"ticket"}}}`, &ep); code != http.StatusCreated || ep.Secret == "" ||
		ep.WebhookURL != "http://prowiki.test/hooks/in/"+ep.ID {
		t.Fatalf("create endpoint: %d %+v", code, ep)
	}

	// Rules: store severity on any call from this endpoint, comment and move on resolve.
	if code := admin.do("POST", "/api/v1/spaces/OPS/automation/rules", `{"name":"Severity","enabled":true,"trigger":"webhook.received","integrationId":"`+ep.ID+`",
		"actions":[{"type":"update","patch":{"fields":{"severity":"{{severity}}"}}}]}`, nil); code != http.StatusCreated {
		t.Fatalf("create rule: %d", code)
	}
	if code := admin.do("POST", "/api/v1/spaces/OPS/automation/rules", `{"name":"Resolve","enabled":true,"trigger":"webhook.received","event":"resolved",
		"actions":[{"type":"comment","text":"Resolved in {{webhook}}: {{title}}"},{"type":"transition","status":"Done"}]}`, nil); code != http.StatusCreated {
		t.Fatalf("create rule: %d", code)
	}
	if code := admin.do("POST", "/api/v1/spaces/OPS/automation/rules", `{"name":"Bad","trigger":"item.created","event":"x","actions":[{"type":"add_label","label":"a"}]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("event filter on item rule: %d", code)
	}

	// Authentication.
	if code := inboundHook(h, ep.ID, "wrong", "", `{}`); code != http.StatusUnauthorized {
		t.Fatalf("bad token: %d", code)
	}
	if code := inboundHook(h, ep.ID, "", "", `{}`); code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", code)
	}
	if code := inboundHook(h, ep.ID+"?token="+ep.Secret, "", "", `[]`); code != http.StatusAccepted {
		t.Fatalf("token in query: %d", code)
	}
	if code := inboundHook(h, ep.ID, ep.Secret, "", `not json`); code != http.StatusBadRequest {
		t.Fatalf("not json: %d", code)
	}

	// An opened incident that matches nothing creates an item.
	opened := `{"action":"opened","incident":{"id":"INC-77","title":"Checkout down","severity":"sev1","state":"open"}}`
	if code := inboundHook(h, ep.ID, ep.Secret, "d1", opened); code != http.StatusAccepted {
		t.Fatalf("opened: %d", code)
	}
	if code := inboundHook(h, ep.ID, ep.Secret, "d1", opened); code != http.StatusAccepted {
		t.Fatalf("duplicate: %d", code)
	}
	drain(t, pool)
	var it itemViewResp
	if code := admin.do("GET", "/api/v1/items/OPS-1", "", &it); code != 200 || it.Item.Title != "Incident: Checkout down" ||
		it.Item.Fields["ticket"] != "INC-77" || it.Item.Fields["severity"] != "sev1" {
		t.Fatalf("created item: %d %+v", code, it.Item)
	}

	// An update with an unknown event and no match is ignored.
	inboundHook(h, ep.ID, ep.Secret, "", `{"action":"updated","incident":{"id":"INC-99","title":"Other"}}`)
	// The ticket id finds the item; severity changes, the resolve rule is skipped.
	inboundHook(h, ep.ID, ep.Secret, "", `{"action":"updated","incident":{"id":"INC-77","title":"Checkout down","severity":"sev2"}}`)
	// The ProWiki key finds it too, and resolves it.
	inboundHook(h, ep.ID, ep.Secret, "", `{"action":"resolved","incident":{"id":"other","prowiki_key":"see OPS-1","title":"Checkout down","severity":"sev3"}}`)
	drain(t, pool)

	admin.do("GET", "/api/v1/items/OPS-1", "", &it)
	if it.Item.StatusName != "Done" || it.Item.Fields["severity"] != "sev3" {
		t.Fatalf("after updates: %+v", it.Item)
	}
	var comments struct {
		Comments []struct{ Body json.RawMessage }
	}
	admin.do("GET", "/api/v1/items/OPS-1/comments", "", &comments)
	if len(comments.Comments) != 1 || !strings.Contains(string(comments.Comments[0].Body), "Resolved in Pager: Checkout down") {
		t.Fatalf("comments: %+v", comments)
	}
	var count int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM items i JOIN spaces s ON s.id = i.space_id WHERE s.key = 'OPS'`).Scan(&count)
	if count != 1 {
		t.Fatalf("items: %d", count)
	}

	var deliveries struct {
		Deliveries []struct{ ID, Event, Status, Result string }
	}
	admin.do("GET", "/api/v1/spaces/OPS/integrations/webhooks/"+ep.ID+"/deliveries", "", &deliveries)
	if len(deliveries.Deliveries) != 5 {
		t.Fatalf("deliveries: %+v", deliveries)
	}
	got := map[string]string{}
	for _, d := range deliveries.Deliveries {
		got[d.Status] += d.Event + ";"
	}
	if !strings.Contains(got["ignored"], "updated;") || strings.Contains(got["processed"], "updated;updated") || !strings.Contains(got["processed"], "opened;") || !strings.Contains(got["processed"], "resolved;") {
		t.Fatalf("delivery statuses: %+v", deliveries)
	}

	// Replay and edit.
	if code := admin.do("POST", "/api/v1/spaces/OPS/integrations/webhooks/"+ep.ID+"/deliveries/"+deliveries.Deliveries[0].ID+"/replay", "", nil); code != http.StatusAccepted {
		t.Fatalf("replay: %d", code)
	}
	drain(t, pool)
	if code := admin.do("PUT", "/api/v1/spaces/OPS/integrations/webhooks/"+ep.ID, `{"name":"Pager","enabled":false,"mapping":{"itemKey":"key"}}`, nil); code != 200 {
		t.Fatalf("update: %d", code)
	}
	if code := inboundHook(h, ep.ID, ep.Secret, "", `{}`); code != http.StatusUnauthorized {
		t.Fatalf("disabled endpoint: %d", code)
	}
	if code := admin.do("DELETE", "/api/v1/spaces/OPS/integrations/webhooks/"+ep.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	var rules struct{ Rules []struct{ Name string } }
	admin.do("GET", "/api/v1/spaces/OPS/automation/rules", "", &rules)
	if len(rules.Rules) != 1 || rules.Rules[0].Name != "Resolve" {
		t.Fatalf("rules after delete: %+v", rules)
	}
}

func TestOutboundWebhooks(t *testing.T) {
	h, pool := newAPIWithPool(t)
	admin := devLogin(t, h, "pm@example.com")
	admin.do("POST", "/api/v1/spaces", `{"key":"PROD","name":"Product","type":"product"}`, nil)

	type call struct {
		event, delivery, signature string
		body                       []byte
	}
	var mu sync.Mutex
	var calls []call
	fail := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, call{r.Header.Get("X-ProWiki-Event"), r.Header.Get("X-ProWiki-Delivery"), r.Header.Get("X-ProWiki-Signature"), b})
		if r.Header.Get("X-ProWiki-Event") == "item.transitioned" && fail {
			fail = false
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()

	if code := admin.do("POST", "/api/v1/spaces/PROD/webhooks", `{"name":"x","url":"ftp://x","events":["item.created"]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad url: %d", code)
	}
	if code := admin.do("POST", "/api/v1/spaces/PROD/webhooks", `{"name":"x","url":"https://x.test","events":["nope"]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad event: %d", code)
	}
	var sub outbound.Subscription
	if code := admin.do("POST", "/api/v1/spaces/PROD/webhooks", `{"name":"Data warehouse","url":"`+srv.URL+`/in","events":["item.created","item.transitioned","item.commented","page.created"]}`, &sub); code != http.StatusCreated || sub.Secret == "" {
		t.Fatalf("create: %d %+v", code, sub)
	}

	admin.do("POST", "/api/v1/spaces/PROD/items", `{"type":"story","title":"Pay with Swish"}`, nil)
	if code := admin.do("POST", "/api/v1/items/PROD-1/transition", `{"status":"Selected"}`, nil); code != 200 {
		t.Fatalf("transition: %d", code)
	}
	admin.do("PATCH", "/api/v1/items/PROD-1", `{"title":"Pay with Swish and card"}`, nil) // not subscribed
	admin.do("POST", "/api/v1/items/PROD-1/comments", `{"body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello"}]}]}}`, nil)
	admin.do("POST", "/api/v1/spaces/PROD/pages", `{"title":"Runbook"}`, nil)
	drain(t, pool)

	mu.Lock()
	events := []string{}
	for _, c := range calls {
		events = append(events, c.event)
	}
	mu.Unlock()
	// The transitioned call failed once and is retried later.
	if strings.Join(events, ",") != "item.created,item.transitioned,item.commented,page.created" {
		t.Fatalf("events: %v", events)
	}
	c := calls[0]
	var env outbound.Envelope
	if err := json.Unmarshal(c.body, &env); err != nil || env.Event != "item.created" || env.Space != "PROD" || env.ID != c.delivery || env.Actor == nil {
		t.Fatalf("envelope: %v %+v", err, env)
	}
	if !strings.Contains(string(c.body), `"key": "PROD-1"`) {
		t.Fatalf("payload: %s", c.body)
	}
	// Verify the signature as a receiver would.
	parts := strings.Split(c.signature, ",")
	ts := strings.TrimPrefix(parts[0], "t=")
	m := hmac.New(sha256.New, []byte(sub.Secret))
	m.Write([]byte(ts + "."))
	m.Write(c.body)
	if parts[1] != "v1="+hex.EncodeToString(m.Sum(nil)) {
		t.Fatalf("signature %s does not verify", c.signature)
	}

	var sends struct {
		Sends []struct {
			ID, Event, Status string
			Attempts          int
			ResponseCode      *int
		}
	}
	admin.do("GET", "/api/v1/spaces/PROD/webhooks/"+sub.ID+"/sends", "", &sends)
	var retrying string
	for _, s := range sends.Sends {
		if s.Event == "item.transitioned" {
			retrying = s.Status
			if s.ResponseCode == nil || *s.ResponseCode != 503 {
				t.Fatalf("failed send: %+v", s)
			}
		}
	}
	if retrying != "retrying" || len(sends.Sends) != 4 {
		t.Fatalf("sends: %+v", sends)
	}
	// Make the retry due now and run it.
	_, _ = pool.Exec(context.Background(), `UPDATE jobs SET run_at = now() WHERE kind = 'webhook.send' AND done_at IS NULL`)
	drain(t, pool)
	admin.do("GET", "/api/v1/spaces/PROD/webhooks/"+sub.ID+"/sends", "", &sends)
	for _, s := range sends.Sends {
		if s.Status != "sent" {
			t.Fatalf("after retry: %+v", sends)
		}
	}

	// Ping, disable and delete.
	if code := admin.do("POST", "/api/v1/spaces/PROD/webhooks/"+sub.ID+"/ping", "", nil); code != http.StatusAccepted {
		t.Fatalf("ping: %d", code)
	}
	drain(t, pool)
	mu.Lock()
	last := calls[len(calls)-1].event
	mu.Unlock()
	if last != "ping" {
		t.Fatalf("last call: %s", last)
	}
	if code := admin.do("PUT", "/api/v1/spaces/PROD/webhooks/"+sub.ID, `{"name":"Data warehouse","url":"`+srv.URL+`/in","events":["item.created"],"enabled":false}`, nil); code != 200 {
		t.Fatalf("disable: %d", code)
	}
	admin.do("POST", "/api/v1/spaces/PROD/items", `{"type":"story","title":"Quiet"}`, nil)
	drain(t, pool)
	mu.Lock()
	n := len(calls)
	mu.Unlock()
	if n != 6 {
		t.Fatalf("disabled subscription was called: %d", n)
	}
	if code := admin.do("DELETE", "/api/v1/spaces/PROD/webhooks/"+sub.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
}
