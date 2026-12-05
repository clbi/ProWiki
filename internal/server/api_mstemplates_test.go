package server

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSpaceTemplates(t *testing.T) {
	h := newAPI(t)
	dpo := devLogin(t, h, "dpo@example.com")
	var list struct {
		Templates []struct {
			Key      string
			Includes []string
		}
	}
	if code := dpo.do("GET", "/api/v1/space-templates", "", &list); code != 200 || len(list.Templates) != 2 || list.Templates[1].Key != "pims" {
		t.Fatalf("list: %d %+v", code, list)
	}
	if code := dpo.do("POST", "/api/v1/spaces", `{"key":"GEN","name":"General","type":"general","template":"isms"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("template on general space: %d", code)
	}
	if code := dpo.do("POST", "/api/v1/spaces", `{"key":"MS","name":"MS","type":"management-system","template":"iso9001"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown template: %d", code)
	}
	for _, k := range []string{"ISMS", "PIMS"} {
		body := `{"key":"` + k + `","name":"` + k + `","type":"management-system","template":"` + strings.ToLower(k) + `"}`
		var e map[string]any
		if code := dpo.do("POST", "/api/v1/spaces", body, &e); code != http.StatusCreated {
			t.Log(e)
			t.Fatalf("create %s: %d", k, code)
		}
	}

	var types struct {
		ItemTypes []struct {
			Key       string
			DueInDays int
		}
	}
	dpo.do("GET", "/api/v1/spaces/PIMS/item-types", "", &types)
	keys := map[string]int{}
	for _, ty := range types.ItemTypes {
		keys[ty.Key] = ty.DueInDays
	}
	for _, k := range []string{"task", "nonconformity", "risk", "control-test", "ropa", "dpia", "dsr", "breach", "vendor"} {
		if _, ok := keys[k]; !ok {
			t.Fatalf("missing type %s: %+v", k, keys)
		}
	}
	if keys["breach"] != 3 || keys["dsr"] != 30 {
		t.Fatalf("due in days: %+v", keys)
	}
	var tree struct{ Pages []struct{ Title string } }
	dpo.do("GET", "/api/v1/spaces/ISMS/pages", "", &tree)
	if len(tree.Pages) < 15 || tree.Pages[0].Title != "Information security management system" {
		t.Fatalf("isms pages: %d %+v", len(tree.Pages), tree.Pages)
	}
	var recs struct{ Recurrences []struct{ Title string } }
	if dpo.do("GET", "/api/v1/spaces/PIMS/recurrences", "", &recs); len(recs.Recurrences) != 7 {
		t.Fatalf("recurrences: %+v", recs)
	}

	// A breach is due in 72 hours (3 days) unless a due date is given.
	var breach struct {
		Key     string
		DueDate *string
	}
	if code := dpo.do("POST", "/api/v1/spaces/PIMS/items", `{"type":"breach","title":"Laptop stolen","fields":{"aware_on":"`+time.Now().Format(time.DateOnly)+`"}}`, &breach); code != http.StatusCreated ||
		breach.DueDate == nil || *breach.DueDate != time.Now().AddDate(0, 0, 3).Format(time.DateOnly) {
		t.Fatalf("breach: %d %+v", code, breach)
	}
	// Notifying needs the risk assessment and notification date.
	if code := dpo.do("POST", "/api/v1/items/"+breach.Key+"/transition", `{"status":"Notified"}`, nil); code == 200 {
		t.Fatal("notified without assessment")
	}
	// A processing activity that likely needs a DPIA creates one.
	var ropa struct{ Key string }
	dpo.do("POST", "/api/v1/spaces/PIMS/items", `{"type":"ropa","title":"Newsletter","fields":{"role":"Controller","purpose":"Marketing"}}`, &ropa)
	if code := dpo.do("PATCH", "/api/v1/items/"+ropa.Key, `{"fields":{"dpia_needed":true}}`, nil); code != 200 {
		t.Fatalf("dpia answer: %d", code)
	}
	var dpias struct{ Items []struct{ Title string } }
	if dpo.do("GET", "/api/v1/spaces/PIMS/items?q=type+%3D+dpia", "", &dpias); len(dpias.Items) != 1 || dpias.Items[0].Title != "DPIA: Newsletter" {
		t.Fatalf("dpia: %+v", dpias)
	}
	// A processing activity can be created with just a type and a title, as
	// the quick-create form does; its required fields are filled in later.
	var quick struct {
		Key    string
		Fields map[string]any
	}
	if code := dpo.do("POST", "/api/v1/spaces/PIMS/items", `{"type":"ropa","title":"Payroll"}`, &quick); code != 201 || quick.Key == "" {
		t.Fatalf("quick-create ropa: %d %+v", code, quick)
	}
	// Every type with required fields, in both spaces, can be created with
	// just a title.
	withRequired := map[string]bool{}
	for _, space := range []string{"PIMS", "ISMS"} {
		var its struct {
			ItemTypes []struct {
				Key    string
				Fields []struct{ Required bool }
			}
		}
		dpo.do("GET", "/api/v1/spaces/"+space+"/item-types", "", &its)
		for _, ty := range its.ItemTypes {
			if !slices.ContainsFunc(ty.Fields, func(f struct{ Required bool }) bool { return f.Required }) {
				continue
			}
			withRequired[ty.Key] = true
			var e map[string]any
			if code := dpo.do("POST", "/api/v1/spaces/"+space+"/items", `{"type":"`+ty.Key+`","title":"Quick `+ty.Key+`"}`, &e); code != 201 {
				t.Fatalf("quick-create %s in %s: %d %v", ty.Key, space, code, e)
			}
		}
	}
	for _, k := range []string{"ropa", "breach", "vendor", "dsr", "nonconformity"} {
		if !withRequired[k] {
			t.Fatalf("%s has no required fields: %v", k, withRequired)
		}
	}
	if code := dpo.do("PATCH", "/api/v1/items/"+quick.Key, `{"fields":{"role":"Controller"}}`, nil); code != 200 {
		t.Fatalf("fill in one required field: %d", code)
	}
	if code := dpo.do("PATCH", "/api/v1/items/"+quick.Key, `{"fields":{"role":null}}`, nil); code != 400 {
		t.Fatalf("clear a required field: %d", code)
	}
}
