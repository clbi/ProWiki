package server

import (
	"net/http"
	"testing"
)

func TestDiscoveryAPI(t *testing.T) {
	h := newAPI(t)
	owner := devLogin(t, h, "pm@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	if code := owner.do("POST", "/api/v1/spaces", `{"key":"PROD","name":"Product","type":"product"}`, nil); code != http.StatusCreated {
		t.Fatalf("create space: %d", code)
	}
	for _, body := range []string{
		`{"type":"idea","title":"Swish","fields":{"reach":500,"impact":2,"confidence":50,"effort":5}}`,
		`{"type":"idea","title":"Klarna","fields":{"reach":100,"impact":1,"confidence":80,"effort":2}}`,
		`{"type":"idea","title":"Unscored"}`,
	} {
		if code := owner.do("POST", "/api/v1/spaces/PROD/items", body, nil); code != http.StatusCreated {
			t.Fatalf("create idea: %d", code)
		}
	}
	owner.do("POST", "/api/v1/spaces/PROD/items", `{"type":"story","title":"Not an idea"}`, nil)

	var pf struct {
		Items []struct {
			Key   string
			Score *float64
		}
		Types  []struct{ Key string }
		Funnel []struct {
			Status string
			Count  int
		}
	}
	if code := owner.do("GET", "/api/v1/ideas?space=PROD", "", &pf); code != 200 || len(pf.Items) != 3 || pf.Items[0].Key != "PROD-1" ||
		*pf.Items[0].Score != 100 || pf.Items[2].Score != nil || len(pf.Types) != 1 || pf.Funnel[0].Status != "New" || pf.Funnel[0].Count != 3 {
		t.Fatalf("portfolio: %d %+v", code, pf)
	}
	// Ranking by score works in the query language too.
	var q struct{ Items []itemResp }
	if code := owner.do("GET", "/api/v1/spaces/PROD/items?q=type+%3D+idea+order+by+score+desc", "", &q); code != 200 || q.Items[0].Key != "PROD-1" {
		t.Fatalf("order by score: %d %+v", code, q)
	}
	if code := outsider.do("GET", "/api/v1/ideas", "", &pf); code != 200 || len(pf.Items) != 0 {
		t.Fatalf("outsider portfolio: %d %+v", code, pf)
	}

	// Screen, approve and promote.
	owner.do("PATCH", "/api/v1/items/PROD-2", `{"fields":{"personal_data":false,"security_impact":false,"regulatory_scope":true}}`, nil)
	if code := owner.do("POST", "/api/v1/items/PROD-2/promote", `{}`, nil); code != http.StatusBadRequest {
		t.Fatalf("promote unapproved: %d", code)
	}
	if code := owner.do("POST", "/api/v1/items/PROD-2/transition", `{"status":"Approved"}`, nil); code != 200 {
		t.Fatalf("approve: %d", code)
	}
	if code := outsider.do("POST", "/api/v1/items/PROD-2/promote", `{}`, nil); code != http.StatusNotFound {
		t.Fatalf("outsider promote: %d", code)
	}
	var epic struct{ Key, TypeKey, Title string }
	if code := owner.do("POST", "/api/v1/items/PROD-2/promote", `{"type":"epic"}`, &epic); code != http.StatusCreated || epic.TypeKey != "epic" || epic.Title != "Klarna" {
		t.Fatalf("promote: %d %+v", code, epic)
	}
	var idea itemViewResp
	owner.do("GET", "/api/v1/items/PROD-2", "", &idea)
	if idea.Item.StatusName != "Promoted" {
		t.Fatalf("idea status: %+v", idea.Item)
	}
	if code := owner.do("POST", "/api/v1/items/PROD-2/promote", `{}`, nil); code != http.StatusConflict {
		t.Fatalf("promote twice: %d", code)
	}

	// Discovery can be added to a space that lacks it.
	owner.do("POST", "/api/v1/spaces", `{"key":"OPS","name":"Ops","type":"team"}`, nil)
	if code := owner.do("POST", "/api/v1/spaces/OPS/discovery", "", nil); code != http.StatusCreated {
		t.Fatalf("enable discovery: %d", code)
	}
	if code := owner.do("POST", "/api/v1/spaces/OPS/discovery", "", nil); code != http.StatusConflict {
		t.Fatalf("enable twice: %d", code)
	}
}
