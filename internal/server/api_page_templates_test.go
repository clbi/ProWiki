package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

type templateJSON struct {
	ID         string
	Scope      string
	Name       string
	Title      string
	Body       json.RawMessage
	Properties struct {
		Status               string
		Classification       string
		ReviewIntervalMonths *int
	}
}

type propsJSON struct {
	Owner                *struct{ ID string }
	Status               string
	Classification       string
	ReviewDate           *string
	ReviewIntervalMonths *int
	ReviewDue            bool
	LastReviewedAt       *string
	Custom               map[string]string
}

func TestPageTemplatesAndProperties(t *testing.T) {
	h := newAPI(t)
	admin := devLogin(t, h, "admin@example.com") // global admin (bootstrap)
	owner := devLogin(t, h, "ciso@example.com")
	editor := devLogin(t, h, "writer@example.com")
	viewer := devLogin(t, h, "reader@example.com")
	ids := map[string]string{}
	for name, c := range map[string]*apiClient{"owner": owner, "editor": editor, "viewer": viewer} {
		var me struct{ User struct{ ID string } }
		c.do("GET", "/api/v1/me", "", &me)
		ids[name] = me.User.ID
	}
	owner.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS"}`, nil)
	owner.do("POST", "/api/v1/spaces", `{"key":"OTHER","name":"Other"}`, nil)
	owner.do("PUT", "/api/v1/spaces/ISMS/members", `{"principalType":"user","principalId":"`+ids["editor"]+`","role":"editor"}`, nil)
	owner.do("PUT", "/api/v1/spaces/ISMS/members", `{"principalType":"user","principalId":"`+ids["viewer"]+`","role":"viewer"}`, nil)

	// Built-in templates are listed and read-only.
	var list struct {
		Templates       []templateJSON
		CanManage       bool
		CanManageGlobal bool
	}
	editor.do("GET", "/api/v1/spaces/ISMS/templates", "", &list)
	if len(list.Templates) != 6 || list.Templates[0].ID != "builtin-policy" || list.CanManage || list.CanManageGlobal {
		t.Fatalf("templates for editor: %+v", list)
	}
	if code := owner.do("PUT", "/api/v1/templates/builtin-policy", `{"name":"x"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("change builtin: %d", code)
	}

	// Space admins make space templates; only global admins make global ones.
	tmplBody := `{"name":"Supplier assessment","description":"Vendor review","title":"Supplier: {{space}} {{date}}",` +
		`"body":` + doc(txt("Assessed by {{user}}")) + `,"properties":{"status":"in_review","classification":"confidential","reviewIntervalMonths":6,"custom":{"Framework":"ISO 27001"}}}`
	var tmpl templateJSON
	if code := owner.do("POST", "/api/v1/spaces/ISMS/templates", tmplBody, &tmpl); code != http.StatusCreated || tmpl.Scope != "space" {
		t.Fatalf("create space template: %d %+v", code, tmpl)
	}
	if code := owner.do("POST", "/api/v1/spaces/ISMS/templates", tmplBody, nil); code != http.StatusConflict {
		t.Fatalf("duplicate name: %d", code)
	}
	if code := editor.do("POST", "/api/v1/spaces/ISMS/templates", `{"name":"Mine"}`, nil); code != http.StatusForbidden {
		t.Fatalf("editor creates template: %d", code)
	}
	if code := owner.do("POST", "/api/v1/spaces/ISMS/templates", `{"name":"Everywhere","global":true}`, nil); code != http.StatusForbidden {
		t.Fatalf("space admin creates global template: %d", code)
	}
	admin.do("POST", "/api/v1/spaces", `{"key":"ADM","name":"Admin"}`, nil)
	var global templateJSON
	if code := admin.do("POST", "/api/v1/spaces/ADM/templates", `{"name":"Company memo","global":true,"title":"Memo"}`, &global); code != http.StatusCreated || global.Scope != "global" {
		t.Fatalf("global template: %d %+v", code, global)
	}
	owner.do("GET", "/api/v1/spaces/OTHER/templates", "", &list)
	if len(list.Templates) != 7 || list.Templates[0].Name != "Company memo" {
		t.Fatalf("other space sees global, not ISMS templates: %+v", list.Templates)
	}

	// A page from the template gets its title, body and properties.
	var pg struct {
		ID         string
		Title      string
		Body       json.RawMessage
		Properties propsJSON
	}
	if code := editor.do("POST", "/api/v1/spaces/ISMS/pages", `{"templateId":"`+tmpl.ID+`"}`, &pg); code != http.StatusCreated {
		t.Fatalf("create from template: %d", code)
	}
	today := time.Now().Format(time.DateOnly)
	if pg.Title != "Supplier: ISMS "+today || !strings.Contains(string(pg.Body), "Assessed by writer@example.com") {
		t.Fatalf("instantiated page: %q %s", pg.Title, pg.Body)
	}
	editor.do("GET", "/api/v1/pages/"+pg.ID, "", &pg)
	want := time.Now().AddDate(0, 6, 0).Format(time.DateOnly)
	p := pg.Properties
	if p.Owner == nil || p.Owner.ID != ids["editor"] || p.Status != "in_review" || p.Classification != "confidential" ||
		p.ReviewDate == nil || *p.ReviewDate != want || p.Custom["Framework"] != "ISO 27001" {
		t.Fatalf("template properties: %+v", p)
	}
	if code := editor.do("POST", "/api/v1/spaces/OTHER/pages", `{"templateId":"`+tmpl.ID+`"}`, nil); code == http.StatusCreated {
		t.Fatal("template from another space must not be usable")
	}
	var adr struct{ Title string }
	editor.do("POST", "/api/v1/spaces/ISMS/pages", `{"templateId":"builtin-adr","title":"ADR: Use Postgres"}`, &adr)
	if adr.Title != "ADR: Use Postgres" {
		t.Fatalf("explicit title: %q", adr.Title)
	}

	// Editors set properties; viewers cannot.
	var props propsJSON
	if code := editor.do("PUT", "/api/v1/pages/"+pg.ID+"/properties", `{"ownerId":"`+ids["viewer"]+`","status":"approved","classification":"internal",`+
		`"reviewDate":"2020-01-31","reviewIntervalMonths":12,"custom":{"Standard":"ISO 27701"," ":""}}`, &props); code != http.StatusOK {
		t.Fatalf("set properties: %d", code)
	}
	if props.Owner.ID != ids["viewer"] || !props.ReviewDue || len(props.Custom) != 1 {
		t.Fatalf("properties: %+v", props)
	}
	if code := editor.do("PUT", "/api/v1/pages/"+pg.ID+"/properties", `{"status":"published"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad status: %d", code)
	}
	if code := viewer.do("PUT", "/api/v1/pages/"+pg.ID+"/properties", `{"status":"draft"}`, nil); code != http.StatusForbidden {
		t.Fatalf("viewer sets properties: %d", code)
	}

	// Reviewing moves the review date forward by the interval.
	editor.do("POST", "/api/v1/pages/"+pg.ID+"/review", "", &props)
	if props.ReviewDue || props.ReviewDate == nil || *props.ReviewDate != time.Now().AddDate(1, 0, 0).Format(time.DateOnly) || props.LastReviewedAt == nil {
		t.Fatalf("after review: %+v", props)
	}

	// The register lists visible pages with properties.
	var reg struct {
		Pages []struct {
			ID     string
			Title  string
			Status string
		}
	}
	viewer.do("GET", "/api/v1/spaces/ISMS/page-register", "", &reg)
	if len(reg.Pages) != 2 || reg.Pages[0].Title != "ADR: Use Postgres" || reg.Pages[1].Status != "approved" {
		t.Fatalf("register: %+v", reg)
	}

	// Deleting a template keeps pages made from it.
	if code := owner.do("DELETE", "/api/v1/templates/"+tmpl.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete template: %d", code)
	}
	if code := editor.do("GET", "/api/v1/pages/"+pg.ID, "", nil); code != http.StatusOK {
		t.Fatalf("page after template delete: %d", code)
	}
}
