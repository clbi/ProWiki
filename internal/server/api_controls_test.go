package server

import (
	"net/http"
	"strings"
	"testing"
)

type controlJSON struct {
	ID           string
	Ref          string
	Status       string
	TestOverdue  bool
	NextTestDue  *string
	Requirements []struct{ Ref, FrameworkKey string }
	Links        []struct {
		ID, Kind, Title string
		ItemKey         *string
	}
}

type soaJSON struct {
	Rows []struct {
		ID, Ref    string
		Applicable bool
		Coverage   string
		Controls   []struct{ Ref string }
	}
	Summary struct{ Total, Applicable, Covered, Partial, Gap, NotApplicable int }
	CanEdit bool
}

func TestControls(t *testing.T) {
	h := newAPI(t)
	admin := devLogin(t, h, "admin@example.com")
	ciso := devLogin(t, h, "ciso@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	var vm struct{ User struct{ ID string } }
	viewer.do("GET", "/api/v1/me", "", &vm)
	ciso.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS","type":"management-system"}`, nil)
	ciso.do("PUT", "/api/v1/spaces/ISMS/members", `{"principalType":"user","principalId":"`+vm.User.ID+`","role":"viewer"}`, nil)
	ciso.do("POST", "/api/v1/spaces/ISMS/items", `{"type":"risk","title":"Ransomware"}`, nil)

	// Library: only admins install; install twice is an update.
	var lib struct {
		Frameworks []struct {
			Key       string
			Installed bool
		}
	}
	ciso.do("GET", "/api/v1/framework-library", "", &lib)
	if len(lib.Frameworks) != 4 {
		t.Fatalf("library: %+v", lib)
	}
	if code := ciso.do("POST", "/api/v1/framework-library/iso27001-2022", "", nil); code != http.StatusForbidden {
		t.Fatalf("non-admin installs: %d", code)
	}
	var imp struct {
		Framework struct {
			Key              string
			RequirementCount int
		}
		Result struct{ Added, Updated, Removed int }
	}
	if code := admin.do("POST", "/api/v1/framework-library/iso27001-2022", "", &imp); code != 200 || imp.Framework.RequirementCount != 93 || imp.Result.Added != 93 {
		t.Fatalf("install: %d %+v", code, imp)
	}
	admin.do("POST", "/api/v1/framework-library/iso27001-2022", "", &imp)
	if imp.Result.Updated != 93 || imp.Result.Added != 0 {
		t.Fatalf("reinstall: %+v", imp)
	}
	if code := admin.do("POST", "/api/v1/framework-library/nope", "", nil); code != http.StatusNotFound {
		t.Fatalf("unknown library: %d", code)
	}
	// CSV import of an internal framework.
	csv := `{"format":"csv","key":"internal","name":"Internal policy","content":"ref,title\nP1,Passwords\nP2,Backups\n"}`
	if code := admin.do("POST", "/api/v1/frameworks/import", csv, &imp); code != 200 || imp.Framework.RequirementCount != 2 {
		t.Fatalf("csv import: %d %+v", code, imp)
	}
	if code := admin.do("POST", "/api/v1/frameworks/import", `{"format":"yaml","content":"key: x\n"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad yaml: %d", code)
	}

	var reqs struct {
		Requirements []struct{ ID, Ref, FrameworkKey string }
	}
	ciso.do("GET", "/api/v1/requirements?q=access%20control&framework=iso27001-2022", "", &reqs)
	if len(reqs.Requirements) != 1 || reqs.Requirements[0].Ref != "A.5.15" {
		t.Fatalf("search: %+v", reqs)
	}
	accessReq := reqs.Requirements[0].ID
	ciso.do("GET", "/api/v1/requirements?q=backup", "", &reqs)
	var backupReq, p2Req string
	for _, r := range reqs.Requirements {
		switch r.Ref {
		case "A.8.13":
			backupReq = r.ID
		case "P2":
			p2Req = r.ID
		}
	}
	if backupReq == "" || p2Req == "" {
		t.Fatalf("backup search: %+v", reqs)
	}

	// Controls: editors create, viewers read.
	var c controlJSON
	body := `{"ref":"C-01","title":"Access reviews","status":"implemented","effectiveness":"effective","testFrequencyMonths":6,"lastTestedAt":"2020-01-01","requirementIds":["` + accessReq + `"]}`
	if code := viewer.do("POST", "/api/v1/spaces/ISMS/controls", body, nil); code != http.StatusForbidden {
		t.Fatalf("viewer creates: %d", code)
	}
	if code := ciso.do("POST", "/api/v1/spaces/ISMS/controls", body, &c); code != http.StatusCreated || len(c.Requirements) != 1 || !c.TestOverdue || c.NextTestDue == nil || *c.NextTestDue != "2020-07-01" {
		t.Fatalf("create: %d %+v", code, c)
	}
	if code := ciso.do("POST", "/api/v1/spaces/ISMS/controls", body, nil); code != http.StatusConflict {
		t.Fatalf("duplicate ref: %d", code)
	}
	var backup controlJSON
	ciso.do("POST", "/api/v1/spaces/ISMS/controls", `{"ref":"C-02","title":"Backups","status":"in_progress","requirementIds":["`+backupReq+`","`+p2Req+`"]}`, &backup)
	if code := ciso.do("PUT", "/api/v1/controls/"+backup.ID, `{"ref":"C-02","title":"Backups","requirementIds":["00000000-0000-0000-0000-000000000000"]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown requirement: %d", code)
	}

	// Links: mitigates a risk; the item shows the control.
	if code := ciso.do("POST", "/api/v1/controls/"+backup.ID+"/links", `{"kind":"mitigates","item":"ISMS-1"}`, &backup); code != 200 || len(backup.Links) != 1 || backup.Links[0].Title != "Ransomware" {
		t.Fatalf("link: %d %+v", code, backup)
	}
	if code := ciso.do("POST", "/api/v1/controls/"+backup.ID+"/links", `{"kind":"policy","item":"ISMS-1"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("policy to item: %d", code)
	}
	if code := ciso.do("POST", "/api/v1/controls/"+backup.ID+"/links", `{"kind":"evidence","item":"NOPE-9"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("missing item: %d", code)
	}
	var item struct{ Controls []struct{ Ref, Kind string } }
	viewer.do("GET", "/api/v1/items/ISMS-1", "", &item)
	if len(item.Controls) != 1 || item.Controls[0].Ref != "C-02" || item.Controls[0].Kind != "mitigates" {
		t.Fatalf("item controls: %+v", item)
	}

	// SoA: covered, partial, gap and not applicable.
	var soa soaJSON
	if code := viewer.do("GET", "/api/v1/spaces/ISMS/soa?framework=iso27001-2022", "", &soa); code != 200 || soa.CanEdit {
		t.Fatalf("soa: %d", code)
	}
	if soa.Summary.Total != 93 || soa.Summary.Covered != 1 || soa.Summary.Partial != 1 || soa.Summary.Gap != 91 {
		t.Fatalf("summary: %+v", soa.Summary)
	}
	var physical string
	for _, r := range soa.Rows {
		if r.Ref == "A.7.1" {
			physical = r.ID
		}
	}
	if code := ciso.do("PUT", "/api/v1/spaces/ISMS/soa/"+physical, `{"applicable":false}`, nil); code != http.StatusBadRequest {
		t.Fatalf("exclusion without reason: %d", code)
	}
	if code := ciso.do("PUT", "/api/v1/spaces/ISMS/soa/"+physical, `{"applicable":false,"justification":"No own premises; cloud only."}`, nil); code != http.StatusNoContent {
		t.Fatalf("exclude: %d", code)
	}
	ciso.do("GET", "/api/v1/spaces/ISMS/soa?framework=iso27001-2022", "", &soa)
	if soa.Summary.NotApplicable != 1 || soa.Summary.Applicable != 92 || soa.Summary.Gap != 90 {
		t.Fatalf("after exclusion: %+v", soa.Summary)
	}
	rec := ciso.download("/api/v1/spaces/ISMS/soa.csv?framework=iso27001-2022")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "A.7.1,Physical security perimeters,7 Physical controls,No,No own premises; cloud only.,not applicable,") ||
		!strings.Contains(rec.Body.String(), "C-01 Access reviews (implemented)") {
		t.Fatalf("csv: %d %s", rec.Code, rec.Body.String()[:200])
	}

	// Overview across visible spaces.
	var ov struct {
		Postures []struct {
			SpaceKey, FrameworkKey string
			Controls, TestsOverdue int
		}
	}
	viewer.do("GET", "/api/v1/compliance", "", &ov)
	if len(ov.Postures) != 2 || ov.Postures[0].FrameworkKey != "iso27001-2022" || ov.Postures[0].TestsOverdue != 1 || ov.Postures[0].Controls != 2 {
		t.Fatalf("overview: %+v", ov)
	}
	outsider.do("GET", "/api/v1/compliance", "", &ov)
	if len(ov.Postures) != 0 {
		t.Fatalf("outsider overview: %+v", ov)
	}
	if code := outsider.do("GET", "/api/v1/controls/"+backup.ID, "", nil); code != http.StatusNotFound {
		t.Fatalf("outsider reads control: %d", code)
	}

	// Deleting a framework drops its mappings.
	if code := admin.do("DELETE", "/api/v1/frameworks/internal", "", nil); code != http.StatusNoContent {
		t.Fatalf("delete framework: %d", code)
	}
	ciso.do("GET", "/api/v1/controls/"+backup.ID, "", &backup)
	if len(backup.Requirements) != 1 {
		t.Fatalf("mapping after delete: %+v", backup.Requirements)
	}
	if code := ciso.do("DELETE", "/api/v1/controls/"+backup.ID+"/links/"+backup.Links[0].ID, "", &backup); code != 200 || len(backup.Links) != 0 {
		t.Fatalf("unlink: %d %+v", code, backup)
	}
}
