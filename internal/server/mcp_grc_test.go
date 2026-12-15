package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPRiskAndCompliance(t *testing.T) {
	h, pool := newAPIWithPool(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	admin := devLogin(t, h, "admin@example.com")
	alice := devLogin(t, h, "alice@example.com")
	var me struct{ User struct{ ID string } }
	alice.do("GET", "/api/v1/me", "", &me)
	admin.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS","type":"management-system"}`, nil)
	admin.do("PUT", "/api/v1/spaces/ISMS/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"admin"}`, nil)
	if code := admin.do("POST", "/api/v1/framework-library/iso27001-2022", "", nil); code != http.StatusOK {
		t.Fatalf("install framework: %d", code)
	}

	s := mcpSession(t, srv.URL, newToken(t, alice, false))
	names := toolNames(t, s)
	for _, n := range []string{"assess_risk", "decide_risk_acceptance", "get_risk_matrix", "update_control", "link_control", "get_soa", "set_applicability", "get_annual_wheel"} {
		if !slices.Contains(names, n) {
			t.Fatalf("missing %s in %v", n, names)
		}
	}
	if slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "crm_") }) {
		t.Fatalf("CRM tools outside CRM spaces: %v", names)
	}

	var created struct{ Key string }
	call(t, s, "create_item", map[string]any{"space": "ISMS", "type": "risk", "title": "Ransomware on file servers"}, &created)
	var matrix struct{ Likelihood []any }
	if text, _ := call(t, s, "get_risk_matrix", nil, &matrix); len(matrix.Likelihood) < 3 {
		t.Fatalf("matrix: %s", text)
	}
	type riskOut struct {
		Likelihood, Impact, InherentScore int
		Treatment, TreatmentPlan          string
		Owner                             struct{ Email string }
		Acceptance                        struct{ Status string }
		CanDecide                         bool
	}
	var risk riskOut
	if text, isErr := call(t, s, "assess_risk", map[string]any{"key": created.Key, "likelihood": 3, "impact": 4, "owner": "me", "treatment": "mitigate"}, &risk); isErr ||
		risk.InherentScore != 12 || risk.Owner.Email != "alice@example.com" {
		t.Fatalf("assess: %s", text)
	}
	if text, isErr := call(t, s, "assess_risk", map[string]any{"key": created.Key, "treatmentPlan": "Offline backups"}, &risk); isErr ||
		risk.Likelihood != 3 || risk.Treatment != "mitigate" || risk.TreatmentPlan != "Offline backups" || risk.Owner.Email == "" {
		t.Fatalf("partial assess: %s", text)
	}
	if text, isErr := call(t, s, "assess_risk", map[string]any{"key": created.Key, "likelihood": 0}, nil); !isErr || !strings.Contains(text, "together") {
		t.Fatalf("unpaired likelihood: %s", text)
	}

	// Controls, requirements and the SoA.
	type controlOut struct {
		ID, Ref, Status, Effectiveness string
		Requirements                   []struct{ Ref string }
		Links                          []struct{ Kind, ItemKey string }
	}
	var c controlOut
	if text, isErr := call(t, s, "create_control", map[string]any{"space": "ISMS", "ref": "C-01", "title": "Backups",
		"requirements": []string{"iso27001-2022:A.8.13"}}, &c); isErr || c.Status != "planned" || len(c.Requirements) != 1 {
		t.Fatalf("create control: %s", text)
	}
	if text, isErr := call(t, s, "update_control", map[string]any{"control": "c-01", "space": "ISMS", "status": "implemented",
		"effectiveness": "effective", "lastTestedAt": "2026-11-01", "addRequirements": []string{"iso27001-2022:A.5.15"}}, &c); isErr ||
		c.Status != "implemented" || len(c.Requirements) != 2 || c.Ref != "C-01" {
		t.Fatalf("update control: %s", text)
	}
	if text, isErr := call(t, s, "update_control", map[string]any{"control": c.ID, "removeRequirements": []string{"iso27001-2022:A.5.15"}}, &c); isErr || len(c.Requirements) != 1 || c.Effectiveness != "effective" {
		t.Fatalf("unmap requirement: %s", text)
	}
	if text, isErr := call(t, s, "update_control", map[string]any{"control": c.ID, "addRequirements": []string{"iso27001-2022:Z.9"}}, nil); !isErr {
		t.Fatalf("unknown requirement: %s", text)
	}
	if text, isErr := call(t, s, "link_control", map[string]any{"control": "C-01", "space": "ISMS", "kind": "mitigates", "item": created.Key}, &c); isErr ||
		len(c.Links) != 1 || c.Links[0].ItemKey != created.Key {
		t.Fatalf("link control: %s", text)
	}
	var item struct{ Controls []any }
	if call(t, s, "get_item", map[string]any{"key": created.Key}, &item); len(item.Controls) != 1 {
		t.Fatal("risk does not show its control")
	}
	type soaOut struct {
		Summary      struct{ Covered, NotApplicable int }
		Requirements []struct{ Ref, Coverage string }
	}
	var soa soaOut
	if text, _ := call(t, s, "get_soa", map[string]any{"space": "ISMS", "framework": "iso27001-2022", "coverage": "covered"}, &soa); soa.Summary.Covered != 1 ||
		len(soa.Requirements) != 1 || soa.Requirements[0].Ref != "A.8.13" {
		t.Fatalf("soa: %s", text)
	}
	if text, isErr := call(t, s, "set_applicability", map[string]any{"space": "ISMS", "framework": "iso27001-2022", "requirement": "A.5.1", "applicable": false}, nil); !isErr {
		t.Fatalf("not applicable without reason: %s", text)
	}
	if text, isErr := call(t, s, "set_applicability", map[string]any{"space": "ISMS", "framework": "iso27001-2022", "requirement": "a.5.1", "applicable": false,
		"justification": "Covered by the group policy"}, nil); isErr {
		t.Fatalf("set applicability: %s", text)
	}
	if call(t, s, "get_soa", map[string]any{"space": "ISMS", "framework": "iso27001-2022"}, &soa); soa.Summary.NotApplicable != 1 || len(soa.Requirements) != 93 {
		t.Fatalf("soa after: %+v", soa.Summary)
	}
	for _, n := range []string{"list_frameworks", "compliance_overview", "list_pending_approvals"} {
		if text, isErr := call(t, s, n, nil, nil); isErr || !strings.Contains(text, "{") {
			t.Fatalf("%s: %s", n, text)
		}
	}
	var reqs struct {
		Requirements []struct{ Requirement string }
	}
	if call(t, s, "search_requirements", map[string]any{"query": "A.8.13"}, &reqs); len(reqs.Requirements) == 0 || reqs.Requirements[0].Requirement != "iso27001-2022:A.8.13" {
		t.Fatalf("requirements: %+v", reqs)
	}

	// Acceptance.
	if text, isErr := call(t, s, "assess_risk", map[string]any{"key": created.Key, "treatment": "accept", "residualLikelihood": 1, "residualImpact": 1}, &risk); isErr ||
		risk.Acceptance.Status != "pending" || !risk.CanDecide {
		t.Fatalf("accept: %s", text)
	}
	if text, isErr := call(t, s, "decide_risk_acceptance", map[string]any{"key": created.Key, "approve": true, "note": "Backups tested"}, &risk); isErr || risk.Acceptance.Status != "approved" {
		t.Fatalf("decide: %s", text)
	}

	// Recurring work and the annual wheel.
	if text, isErr := call(t, s, "create_recurrence", map[string]any{"space": "ISMS", "title": "Management review", "type": "task", "category": "Reviews",
		"rule": "FREQ=YEARLY;BYMONTH=11;BYMONTHDAY=15", "startDate": "2026-11-15"}, nil); isErr {
		t.Fatalf("recurrence: %s", text)
	}
	var wheel struct {
		Events []struct{ Title, Category string }
	}
	if text, _ := call(t, s, "get_annual_wheel", map[string]any{"year": 2027, "space": "ISMS", "category": "reviews"}, &wheel); len(wheel.Events) == 0 || wheel.Events[0].Title != "Management review" {
		t.Fatalf("wheel: %s", text)
	}
	if text, _ := call(t, s, "list_recurrences", map[string]any{"space": "ISMS"}, nil); !strings.Contains(text, "Management review") {
		t.Fatalf("recurrences: %s", text)
	}

	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE source = 'mcp' AND actor_id = $1 AND (action LIKE 'risk.%' OR action LIKE 'control%')`, me.User.ID).Scan(&n); err != nil || n < 3 {
		t.Fatalf("audit: %d %v", n, err)
	}
}

func TestMCPCRM(t *testing.T) {
	h, pool := newAPIWithPool(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	root := devLogin(t, h, "admin@example.com")
	sales := devLogin(t, h, "sales@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	id := func(c *apiClient) string {
		var me struct{ User struct{ ID string } }
		c.do("GET", "/api/v1/me", "", &me)
		return me.User.ID
	}
	salesID, viewerID := id(sales), id(viewer)

	// In no CRM space: no CRM tools, and calling one fails.
	s := mcpSession(t, srv.URL, newToken(t, sales, false))
	if names := toolNames(t, s); slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "crm_") }) {
		t.Fatalf("CRM tools without a role: %v", names)
	}
	if res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "crm_list_deals", Arguments: map[string]any{}}); err == nil && !res.IsError {
		t.Fatal("CRM tool ran without a role")
	}

	root.do("POST", "/api/v1/spaces", `{"key":"SALES","name":"Sales","type":"crm"}`, nil)
	member := func(space, userID, role string) {
		t.Helper()
		if code := root.do("PUT", "/api/v1/spaces/"+space+"/members", `{"principalType":"user","principalId":"`+userID+`","role":"`+role+`"}`, nil); code >= 300 {
			t.Fatalf("add member: %d", code)
		}
	}
	member("SALES", salesID, "editor")
	member("SALES", viewerID, "viewer")

	s = mcpSession(t, srv.URL, newToken(t, sales, false))
	names := toolNames(t, s)
	for _, n := range []string{"crm_pipeline", "crm_list_deals", "crm_save_deal", "crm_save_activity", "crm_get_organization"} {
		if !slices.Contains(names, n) {
			t.Fatalf("editor misses %s: %v", n, names)
		}
	}
	var org struct{ ID, Name string }
	if text, isErr := call(t, s, "crm_save_organization", map[string]any{"name": "Nordic Freight AB", "website": "nordicfreight.example"}, &org); isErr || org.ID == "" {
		t.Fatalf("org: %s", text)
	}
	var contact struct {
		ID           string
		Organization struct{ Name string }
	}
	if text, isErr := call(t, s, "crm_save_contact", map[string]any{"name": "Lena Ek", "email": "lena@nordicfreight.example", "organization": "nordic freight ab"}, &contact); isErr ||
		contact.Organization.Name != "Nordic Freight AB" {
		t.Fatalf("contact: %s", text)
	}
	var stages struct{ Stages []struct{ Name string } }
	call(t, s, "crm_pipeline", nil, &stages)
	if len(stages.Stages) < 3 {
		t.Fatalf("stages: %+v", stages)
	}
	var deal struct {
		ID, Status string
		Value      float64
		Stage      struct{ Name string }
		Contact    struct{ Name string }
		Owner      struct{ Email string }
	}
	if text, isErr := call(t, s, "crm_save_deal", map[string]any{"title": "Fleet tracking", "value": 120000, "stage": stages.Stages[1].Name,
		"organization": "Nordic Freight AB", "contact": "lena@nordicfreight.example"}, &deal); isErr ||
		deal.Stage.Name != stages.Stages[1].Name || deal.Contact.Name != "Lena Ek" || deal.Owner.Email != "sales@example.com" {
		t.Fatalf("deal: %s", text)
	}
	if text, isErr := call(t, s, "crm_save_deal", map[string]any{"id": deal.ID, "stage": "No such stage"}, nil); !isErr || !strings.Contains(text, "stages are") {
		t.Fatalf("bad stage: %s", text)
	}
	if text, isErr := call(t, s, "crm_save_activity", map[string]any{"kind": "call", "subject": "Follow up on pricing", "due": "2027-01-10", "deal": deal.ID}, nil); isErr {
		t.Fatalf("activity: %s", text)
	}
	if text, isErr := call(t, s, "crm_save_deal", map[string]any{"id": deal.ID, "status": "won"}, &deal); isErr || deal.Status != "won" {
		t.Fatalf("won: %s", text)
	}
	var deals struct{ Deals []struct{ Title string } }
	if text, _ := call(t, s, "crm_list_deals", map[string]any{"owner": "me", "status": "won"}, &deals); len(deals.Deals) != 1 {
		t.Fatalf("deals: %s", text)
	}
	var full struct {
		Contacts       []any
		Deals          []any
		OpenActivities []struct{ Subject string }
	}
	if text, _ := call(t, s, "crm_get_organization", map[string]any{"organization": "Nordic Freight AB"}, &full); len(full.Contacts) != 1 || len(full.Deals) != 1 || len(full.OpenActivities) != 1 {
		t.Fatalf("org view: %s", text)
	}
	var withActs struct{ Activities []any }
	if call(t, s, "crm_get_deal", map[string]any{"id": deal.ID}, &withActs); len(withActs.Activities) != 1 {
		t.Fatal("deal activities")
	}

	// Changes are audited as made through MCP by the user.
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE source = 'mcp' AND actor_id = $1 AND action LIKE 'crm.%'`, salesID).Scan(&n); err != nil || n < 5 {
		t.Fatalf("audit: %d %v", n, err)
	}

	// A CRM viewer reads but cannot change, and neither can a read-only token.
	vs := mcpSession(t, srv.URL, newToken(t, viewer, false))
	if names := toolNames(t, vs); !slices.Contains(names, "crm_list_deals") || slices.Contains(names, "crm_save_deal") {
		t.Fatalf("viewer tools: %v", names)
	}
	if text, _ := call(t, vs, "crm_list_organizations", map[string]any{"query": "nordic"}, nil); !strings.Contains(text, "Nordic Freight AB") {
		t.Fatalf("viewer reads: %s", text)
	}
	if res, err := vs.CallTool(t.Context(), &mcp.CallToolParams{Name: "crm_save_deal", Arguments: map[string]any{"title": "x"}}); err == nil && !res.IsError {
		t.Fatal("viewer saved a deal")
	}
	if names := toolNames(t, mcpSession(t, srv.URL, newToken(t, sales, true))); slices.Contains(names, "crm_save_deal") || !slices.Contains(names, "crm_get_deal") {
		t.Fatalf("read-only CRM tools: %v", names)
	}

	// With several CRM spaces, tools need the space, and each space keeps
	// its own records.
	root.do("POST", "/api/v1/spaces", `{"key":"NORTH","name":"North","type":"crm"}`, nil)
	member("NORTH", salesID, "editor")
	if text, isErr := call(t, s, "crm_list_organizations", nil, nil); !isErr || !strings.Contains(text, "NORTH, SALES") {
		t.Fatalf("no space with two CRM spaces: %s", text)
	}
	var orgs struct{ Organizations []any }
	if text, isErr := call(t, s, "crm_list_organizations", map[string]any{"space": "north"}, &orgs); isErr || len(orgs.Organizations) != 0 {
		t.Fatalf("NORTH orgs: %s", text)
	}
	if text, isErr := call(t, s, "crm_save_contact", map[string]any{"space": "NORTH", "name": "Per", "organization": "Nordic Freight AB"}, nil); !isErr {
		t.Fatalf("NORTH contact at a SALES org: %s", text)
	}
	if text, isErr := call(t, s, "crm_pipeline", map[string]any{"space": "PROD"}, nil); !isErr || !strings.Contains(text, "not a CRM space") {
		t.Fatalf("unknown space: %s", text)
	}

	// Leaving the space takes the tools away again.
	root.do("DELETE", "/api/v1/spaces/SALES/members/user/"+viewerID, "", nil)
	if names := toolNames(t, mcpSession(t, srv.URL, newToken(t, viewer, false))); slices.Contains(names, "crm_list_deals") {
		t.Fatalf("tools after revoke: %v", names)
	}
}

// User-type custom fields take "me", an email address or a name through MCP,
// like the assignee does.
func TestMCPUserFieldsByEmailOrMe(t *testing.T) {
	h, _ := newAPIWithPool(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	admin := devLogin(t, h, "admin@example.com")
	alice := devLogin(t, h, "alice@example.com")
	var me struct{ User struct{ ID string } }
	alice.do("GET", "/api/v1/me", "", &me)
	var adminMe struct{ User struct{ ID string } }
	admin.do("GET", "/api/v1/me", "", &adminMe)
	admin.do("POST", "/api/v1/spaces", `{"key":"VM","name":"Vendors","type":"vendors"}`, nil)
	admin.do("PUT", "/api/v1/spaces/VM/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"editor"}`, nil)

	s := mcpSession(t, srv.URL, newToken(t, alice, false))
	var created struct{ Key, StatusName string }
	if text, isErr := call(t, s, "create_item", map[string]any{"space": "VM", "type": "vendor", "title": "Acme", "status": "Active",
		"fields": map[string]any{"services": "Hosting", "criticality": "High", "vendor_owner": "me", "last_assessed": "2026-01-10",
			"vendor_contact": "sales@acme.example"}}, &created); isErr || created.StatusName != "Active" {
		t.Fatalf("create with owner me: %s", text)
	}
	type itemOut struct{ Fields map[string]any }
	var it itemOut
	call(t, s, "get_item", map[string]any{"key": created.Key}, &it)
	if it.Fields["vendor_owner"] != me.User.ID || it.Fields["vendor_contact"] != "sales@acme.example" {
		t.Fatalf("fields after create: %v", it.Fields)
	}
	if text, isErr := call(t, s, "update_item", map[string]any{"key": created.Key, "fields": map[string]any{"vendor_owner": "admin@example.com"}}, nil); isErr {
		t.Fatalf("update owner by email: %s", text)
	}
	call(t, s, "get_item", map[string]any{"key": created.Key}, &it)
	if it.Fields["vendor_owner"] != adminMe.User.ID {
		t.Fatalf("owner after update: %v", it.Fields)
	}
	if text, isErr := call(t, s, "update_item", map[string]any{"key": created.Key, "fields": map[string]any{"vendor_owner": "nobody@example.com"}}, nil); !isErr ||
		!strings.Contains(text, "Vendor owner") {
		t.Fatalf("unknown owner: %s", text)
	}

	// A contract in a contracts space links to the vendor with contract_for.
	admin.do("POST", "/api/v1/spaces", `{"key":"CM","name":"Contracts","type":"contracts"}`, nil)
	admin.do("PUT", "/api/v1/spaces/CM/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"editor"}`, nil)
	var contract struct{ Key string }
	if text, isErr := call(t, s, "create_item", map[string]any{"space": "CM", "type": "contract", "title": "Acme hosting",
		"fields": map[string]any{"counterparty": "Acme", "contract_owner": "me"}}, &contract); isErr {
		t.Fatalf("create contract: %s", text)
	}
	if text, isErr := call(t, s, "link_items", map[string]any{"key": contract.Key, "type": "contract_for", "target": created.Key}, nil); isErr {
		t.Fatalf("link contract: %s", text)
	}
	var vendor struct {
		Links []struct{ Type, ItemKey string }
	}
	call(t, s, "get_item", map[string]any{"key": created.Key}, &vendor)
	if !slices.ContainsFunc(vendor.Links, func(l struct{ Type, ItemKey string }) bool {
		return l.Type == "contract_for" && l.ItemKey == contract.Key
	}) {
		t.Fatalf("vendor links: %+v", vendor.Links)
	}
}
