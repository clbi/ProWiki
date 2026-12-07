package server

import (
	"net/http"
	"testing"
)

type riskJSON struct {
	Likelihood    *int
	InherentScore *int
	InherentLevel *struct{ Name string }
	ResidualScore *int
	ResidualLevel *struct{ Name string }
	AboveAppetite bool
	Treatment     string
	Acceptance    struct {
		Status    string
		DecidedBy *struct{ ID string }
		Note      string
	}
	CanDecide  bool
	NeedsAdmin bool
}

func TestRisks(t *testing.T) {
	h := newAPI(t)
	admin := devLogin(t, h, "admin@example.com")
	ciso := devLogin(t, h, "ciso@example.com")
	analyst := devLogin(t, h, "analyst@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	ids := map[string]string{}
	for name, c := range map[string]*apiClient{"ciso": ciso, "analyst": analyst} {
		var me struct{ User struct{ ID string } }
		c.do("GET", "/api/v1/me", "", &me)
		ids[name] = me.User.ID
	}
	ciso.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS","type":"management-system"}`, nil)
	ciso.do("PUT", "/api/v1/spaces/ISMS/members", `{"principalType":"user","principalId":"`+ids["analyst"]+`","role":"editor"}`, nil)
	ciso.do("POST", "/api/v1/spaces/ISMS/items", `{"type":"risk","title":"Ransomware on file servers"}`, nil)
	ciso.do("POST", "/api/v1/spaces/ISMS/items", `{"type":"task","title":"Not a risk"}`, nil)

	// Default 5x5 matrix; only admins change it.
	var mx struct {
		Matrix struct {
			Likelihood []string
			Appetite   int
		}
		CanEdit bool
	}
	analyst.do("GET", "/api/v1/risk-matrix", "", &mx)
	if len(mx.Matrix.Likelihood) != 5 || mx.Matrix.Appetite != 9 || mx.CanEdit {
		t.Fatalf("matrix: %+v", mx)
	}
	matrix := `{"likelihood":["Low","Medium","High","Very high"],"impact":["Low","Medium","High","Very high"],` +
		`"levels":[{"name":"Low","color":"#16a34a","min":1},{"name":"Medium","color":"#eab308","min":4},{"name":"High","color":"#dc2626","min":9}],` +
		`"appetite":6,"approver":"space_admin"}`
	if code := ciso.do("PUT", "/api/v1/risk-matrix", matrix, nil); code != http.StatusForbidden {
		t.Fatalf("non-admin saves matrix: %d", code)
	}
	if code := admin.do("PUT", "/api/v1/risk-matrix", `{"likelihood":["a","b"],"impact":["a","b"]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("2x2 matrix: %d", code)
	}
	if code := admin.do("PUT", "/api/v1/risk-matrix", matrix, nil); code != http.StatusOK {
		t.Fatalf("save 4x4: %d", code)
	}

	// The item view carries the risk; non-risk items refuse risk data.
	var view struct{ Risk *riskJSON }
	analyst.do("GET", "/api/v1/items/ISMS-1", "", &view)
	if view.Risk == nil || view.Risk.InherentScore != nil {
		t.Fatalf("empty risk on view: %+v", view.Risk)
	}
	if code := analyst.do("PUT", "/api/v1/items/ISMS-2/risk", `{}`, nil); code != http.StatusBadRequest {
		t.Fatalf("risk on a task: %d", code)
	}
	if code := analyst.do("PUT", "/api/v1/items/ISMS-1/risk", `{"likelihood":5,"impact":2}`, nil); code != http.StatusBadRequest {
		t.Fatalf("score outside matrix: %d", code)
	}
	var risk riskJSON
	analyst.do("PUT", "/api/v1/items/ISMS-1/risk", `{"category":"Security","ownerId":"`+ids["ciso"]+`","likelihood":3,"impact":4,`+
		`"treatment":"mitigate","residualLikelihood":2,"residualImpact":3,"reviewDate":"2027-06-01"}`, &risk)
	if *risk.InherentScore != 12 || risk.InherentLevel.Name != "High" || *risk.ResidualScore != 6 || risk.ResidualLevel.Name != "Medium" ||
		risk.AboveAppetite || risk.Acceptance.Status != "" {
		t.Fatalf("assessed risk: %+v", risk)
	}
	// Shrinking the matrix below used scores is refused.
	small := `{"likelihood":["L","M","H"],"impact":["L","M","H"],"levels":[{"name":"Low","color":"#16a34a","min":1},{"name":"High","color":"#dc2626","min":5}],"appetite":4,"approver":"space_admin"}`
	if code := admin.do("PUT", "/api/v1/risk-matrix", small, nil); code != http.StatusBadRequest {
		t.Fatalf("shrink matrix: %d", code)
	}

	// Accepting within appetite: the space admin decides, and is notified.
	analyst.do("PUT", "/api/v1/items/ISMS-1/risk", `{"likelihood":3,"impact":4,"treatment":"accept","residualLikelihood":2,"residualImpact":3}`, &risk)
	if risk.Acceptance.Status != "pending" || risk.CanDecide || risk.NeedsAdmin {
		t.Fatalf("pending acceptance for analyst: %+v", risk)
	}
	var in inbox
	ciso.do("GET", "/api/v1/notifications", "", &in)
	if in.Unread == 0 || in.Notifications[0].Kind != "updated" {
		t.Fatalf("ciso not asked to approve: %+v", in)
	}
	if code := analyst.do("POST", "/api/v1/items/ISMS-1/risk/decision", `{"approve":true}`, nil); code != http.StatusForbidden {
		t.Fatalf("editor approves: %d", code)
	}
	if code := ciso.do("POST", "/api/v1/items/ISMS-1/risk/decision", `{"approve":true,"note":"Backups tested monthly"}`, &risk); code != http.StatusOK ||
		risk.Acceptance.Status != "approved" || risk.Acceptance.Note != "Backups tested monthly" {
		t.Fatalf("approve: %d %+v", code, risk)
	}
	if code := ciso.do("POST", "/api/v1/items/ISMS-1/risk/decision", `{"approve":true}`, nil); code != http.StatusBadRequest {
		t.Fatalf("decide twice: %d", code)
	}
	// Saving without changing scores keeps the approval.
	analyst.do("PUT", "/api/v1/items/ISMS-1/risk", `{"likelihood":3,"impact":4,"treatment":"accept","residualLikelihood":2,"residualImpact":3,"treatmentPlan":"none"}`, &risk)
	if risk.Acceptance.Status != "approved" {
		t.Fatalf("approval lost on unrelated edit: %+v", risk)
	}

	// Above appetite: only an admin decides.
	analyst.do("PUT", "/api/v1/items/ISMS-1/risk", `{"likelihood":3,"impact":4,"treatment":"accept","residualLikelihood":3,"residualImpact":3}`, &risk)
	if risk.Acceptance.Status != "pending" || !risk.NeedsAdmin || !risk.AboveAppetite {
		t.Fatalf("above appetite: %+v", risk)
	}
	if code := ciso.do("POST", "/api/v1/items/ISMS-1/risk/decision", `{"approve":true}`, nil); code != http.StatusForbidden {
		t.Fatalf("space admin approves above appetite: %d", code)
	}
	admin.do("POST", "/api/v1/items/ISMS-1/risk/decision", `{"approve":false,"note":"Reduce further"}`, &risk)
	if risk.Acceptance.Status != "rejected" {
		t.Fatalf("reject: %+v", risk)
	}

	// The register and heat map show visible risks only.
	var reg struct {
		Risks []struct {
			Key      string
			SpaceKey string
		}
		Heat struct{ Inherent, Residual [][]int }
	}
	if code := analyst.do("GET", "/api/v1/risks", "", &reg); code != http.StatusOK {
		t.Fatalf("register status %d", code)
	}
	if len(reg.Risks) != 1 || reg.Risks[0].Key != "ISMS-1" || reg.Heat.Inherent[2][3] != 1 || reg.Heat.Residual[2][2] != 1 {
		t.Fatalf("register: %+v", reg)
	}
	outsider.do("GET", "/api/v1/risks", "", &reg)
	if len(reg.Risks) != 0 {
		t.Fatalf("outsider sees risks: %+v", reg.Risks)
	}
	if code := outsider.do("GET", "/api/v1/risks?space=ISMS", "", nil); code != http.StatusNotFound {
		t.Fatalf("outsider filters by space: %d", code)
	}
}

// A risk assessment is a change to its item: it shows in the item's
// history and in the activity feed.
func TestRiskAssessmentIsAnItemChange(t *testing.T) {
	h := newAPI(t)
	ciso := devLogin(t, h, "ciso@example.com")
	ciso.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS","type":"management-system"}`, nil)
	ciso.do("POST", "/api/v1/spaces/ISMS/items", `{"type":"risk","title":"Ransomware on file servers"}`, nil)
	if code := ciso.do("PUT", "/api/v1/items/ISMS-1/risk", `{"likelihood":3,"impact":4,"treatment":"mitigate"}`, nil); code != http.StatusOK {
		t.Fatalf("assess: %d", code)
	}

	var hist struct {
		History []struct{ Changes []struct{ Field string } }
	}
	ciso.do("GET", "/api/v1/items/ISMS-1/history", "", &hist)
	fields := map[string]bool{}
	for _, e := range hist.History {
		for _, c := range e.Changes {
			fields[c.Field] = true
		}
	}
	for _, f := range []string{"risk.likelihood", "risk.impact", "risk.treatment"} {
		if !fields[f] {
			t.Errorf("history lacks %s: %v", f, fields)
		}
	}

	var feed struct {
		Entries []struct{ Action, ItemKey string }
	}
	ciso.do("GET", "/api/v1/activity", "", &feed)
	found := false
	for _, e := range feed.Entries {
		found = found || (e.Action == "risk.update" && e.ItemKey == "ISMS-1")
	}
	if !found {
		t.Fatalf("activity feed lacks the assessment: %+v", feed.Entries)
	}
}
