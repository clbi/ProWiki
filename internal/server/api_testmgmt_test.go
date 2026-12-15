package server

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/testdb"
)

type testRunOut struct {
	ID         string
	Status     string
	Case       struct{ Key string }
	ExecutedBy *struct{ DisplayName string }
	Steps      []struct{ Action, Expected, Status, Actual string }
	Defects    []struct{ Key, TypeKey string }
}

func TestTestManagementSpace(t *testing.T) {
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member", BootstrapAdminEmail: "admin@example.com"}
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: auth.NewService(cfg, pool, log), Frontend: http.NotFoundHandler(), Version: "test",
		MembersCanCreateSpaces: true, BaseURL: cfg.BaseURL})
	admin := devLogin(t, h, "admin@example.com")
	tester := devLogin(t, h, "tester@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	id := func(c *apiClient) string {
		var me struct{ User struct{ ID string } }
		c.do("GET", "/api/v1/me", "", &me)
		return me.User.ID
	}

	if code := admin.do("POST", "/api/v1/spaces", `{"key":"QA","name":"QA","type":"test"}`, nil); code != http.StatusCreated {
		t.Fatalf("create space: %d", code)
	}
	admin.do("PUT", "/api/v1/spaces/QA/members", `{"principalType":"user","principalId":"`+id(tester)+`","role":"editor"}`, nil)
	admin.do("PUT", "/api/v1/spaces/QA/members", `{"principalType":"user","principalId":"`+id(viewer)+`","role":"viewer"}`, nil)
	var types struct{ ItemTypes []struct{ Key string } }
	admin.do("GET", "/api/v1/spaces/QA/item-types", "", &types)
	var keys []string
	for _, ty := range types.ItemTypes {
		keys = append(keys, ty.Key)
	}
	for _, k := range []string{"test-case", "test-cycle", "test-plan", "bug"} {
		if !strings.Contains(","+strings.Join(keys, ",")+",", ","+k+",") {
			t.Fatalf("types %v lack %s", keys, k)
		}
	}

	// A story in a product space that the test case tests.
	admin.do("POST", "/api/v1/spaces", `{"key":"APP","name":"App","type":"product"}`, nil)
	admin.do("PUT", "/api/v1/spaces/APP/members", `{"principalType":"user","principalId":"`+id(tester)+`","role":"viewer"}`, nil)
	var story struct{ Key string }
	admin.do("POST", "/api/v1/spaces/APP/items", `{"type":"story","title":"Sign in with SSO"}`, &story)

	var tc, plan, cycle struct{ Key string }
	if code := tester.do("POST", "/api/v1/spaces/QA/items", `{"type":"test-case","title":"SSO sign-in works","fields":{"folder":"Login/SSO"}}`, &tc); code != http.StatusCreated {
		t.Fatalf("create test case: %d", code)
	}
	if code := tester.do("POST", "/api/v1/items/"+tc.Key+"/links", `{"type":"tests","target":"`+story.Key+`"}`, nil); code != http.StatusOK {
		t.Fatalf("link: %d", code)
	}
	var steps struct{ Steps []struct{ Action string } }
	if code := tester.do("PUT", "/api/v1/items/"+tc.Key+"/test-steps", `{"steps":[{"action":"Open the sign-in page","data":"","expected":"SSO button shows"},{"action":"","data":"","expected":""},{"action":"Click SSO","data":"user@example.com","expected":"Signed in"}]}`, &steps); code != http.StatusOK || len(steps.Steps) != 2 {
		t.Fatalf("save steps: %d %+v", code, steps)
	}
	if code := viewer.do("PUT", "/api/v1/items/"+tc.Key+"/test-steps", `{"steps":[]}`, nil); code != http.StatusForbidden {
		t.Fatalf("viewer saved steps: %d", code)
	}
	if code := tester.do("PUT", "/api/v1/items/"+tc.Key+"/test-steps", `{"steps":[{"action":"","data":"x","expected":""}]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("step without action: %d", code)
	}

	tester.do("POST", "/api/v1/spaces/QA/items", `{"type":"test-plan","title":"Release 2.0"}`, &plan)
	if code := tester.do("POST", "/api/v1/spaces/QA/items", `{"type":"test-cycle","title":"Regression 2.0","parent":"`+plan.Key+`","fields":{"environment":"Staging"}}`, &cycle); code != http.StatusCreated {
		t.Fatalf("create cycle: %d", code)
	}
	var added struct {
		Added int
		Runs  []testRunOut
	}
	if code := tester.do("POST", "/api/v1/items/"+cycle.Key+"/test-runs", `{"cases":["`+tc.Key+`","`+tc.Key+`"]}`, &added); code != http.StatusOK || added.Added != 1 || len(added.Runs) != 1 {
		t.Fatalf("add cases: %d %+v", code, added)
	}
	if code := tester.do("POST", "/api/v1/items/"+cycle.Key+"/test-runs", `{"cases":["`+story.Key+`"]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("added a story as a test case: %d", code)
	}
	run := added.Runs[0]
	if run.Status != "not_executed" || len(run.Steps) != 2 || run.Steps[0].Status != "not_executed" {
		t.Fatalf("new run %+v", run)
	}

	// Executing step by step: one pass leaves it in progress, a failure fails it.
	if code := viewer.do("PATCH", "/api/v1/test-runs/"+run.ID, `{"status":"pass"}`, nil); code != http.StatusForbidden {
		t.Fatalf("viewer recorded a result: %d", code)
	}
	var out testRunOut
	tester.do("PATCH", "/api/v1/test-runs/"+run.ID, `{"steps":[{"status":"pass"}]}`, &out)
	if out.Status != "in_progress" || out.ExecutedBy == nil {
		t.Fatalf("after one step %+v", out)
	}
	tester.do("PATCH", "/api/v1/test-runs/"+run.ID, `{"steps":[{"status":"pass"},{"status":"fail","actual":"Error 500"}]}`, &out)
	if out.Status != "fail" || out.Steps[1].Actual != "Error 500" {
		t.Fatalf("after failure %+v", out)
	}
	// Changing the script later does not change the executed run.
	tester.do("PUT", "/api/v1/items/"+tc.Key+"/test-steps", `{"steps":[{"action":"Only step","data":"","expected":""}]}`, nil)

	// Raise a bug from the failure.
	if code := tester.do("POST", "/api/v1/test-runs/"+run.ID+"/defects", `{}`, &out); code != http.StatusOK || len(out.Defects) != 1 || out.Defects[0].TypeKey != "bug" {
		t.Fatalf("raise bug: %d %+v", code, out)
	}
	if len(out.Steps) != 2 {
		t.Fatalf("script change reached the run: %+v", out.Steps)
	}
	var bug struct{ Item struct{ Title string } }
	tester.do("GET", "/api/v1/items/"+out.Defects[0].Key, "", &bug)
	if bug.Item.Title != "Failed: SSO sign-in works" {
		t.Fatalf("bug %+v", bug)
	}

	var cycles struct {
		Cycles []struct {
			Key, Environment string
			Plan             *struct{ Key string }
			Total            int
			Counts           map[string]int
		}
	}
	viewer.do("GET", "/api/v1/spaces/QA/test-cycles", "", &cycles)
	if len(cycles.Cycles) != 1 || cycles.Cycles[0].Total != 1 || cycles.Cycles[0].Counts["fail"] != 1 || cycles.Cycles[0].Plan == nil ||
		cycles.Cycles[0].Plan.Key != plan.Key || cycles.Cycles[0].Environment != "Staging" {
		t.Fatalf("cycles %+v", cycles)
	}
	var cases struct {
		Cases []struct {
			Key, Folder string
			Steps       int
			Covers      []struct{ Key string }
			LastRun     *struct{ Status, CycleKey string }
		}
	}
	tester.do("GET", "/api/v1/spaces/QA/test-cases", "", &cases)
	if len(cases.Cases) != 1 || cases.Cases[0].Folder != "Login/SSO" || cases.Cases[0].Steps != 1 || len(cases.Cases[0].Covers) != 1 ||
		cases.Cases[0].LastRun == nil || cases.Cases[0].LastRun.Status != "fail" || cases.Cases[0].LastRun.CycleKey != cycle.Key {
		t.Fatalf("cases %+v", cases)
	}
	// The viewer is not in APP, so the story is left out.
	viewer.do("GET", "/api/v1/spaces/QA/test-cases", "", &cases)
	if len(cases.Cases) != 1 || len(cases.Cases[0].Covers) != 0 {
		t.Fatalf("viewer cases %+v", cases)
	}
	// The story shows its coverage to those who see the test case.
	var cov struct {
		Cases []struct {
			Key     string
			LastRun *struct{ Status string }
		}
	}
	tester.do("GET", "/api/v1/items/"+story.Key+"/test-coverage", "", &cov)
	if len(cov.Cases) != 1 || cov.Cases[0].Key != tc.Key || cov.Cases[0].LastRun.Status != "fail" {
		t.Fatalf("coverage %+v", cov)
	}
	cov.Cases = nil
	admin.do("PUT", "/api/v1/spaces/APP/members", `{"principalType":"user","principalId":"`+id(viewer)+`","role":"viewer"}`, nil)
	var history struct{ Runs []testRunOut }
	viewer.do("GET", "/api/v1/items/"+tc.Key+"/test-runs", "", &history)
	if len(history.Runs) != 1 || history.Runs[0].Status != "fail" {
		t.Fatalf("history %+v", history)
	}
	// Someone outside the test space sees neither the coverage nor the run.
	outsider := devLogin(t, h, "outsider@example.com")
	admin.do("PUT", "/api/v1/spaces/APP/members", `{"principalType":"user","principalId":"`+id(outsider)+`","role":"viewer"}`, nil)
	outsider.do("GET", "/api/v1/items/"+story.Key+"/test-coverage", "", &cov)
	if len(cov.Cases) != 0 {
		t.Fatalf("outsider coverage %+v", cov)
	}
	if code := outsider.do("PATCH", "/api/v1/test-runs/"+run.ID, `{"status":"pass"}`, nil); code != http.StatusNotFound {
		t.Fatalf("outsider run: %d", code)
	}

	// Remove the defect, then the run.
	tester.do("DELETE", "/api/v1/test-runs/"+run.ID+"/defects/"+out.Defects[0].Key, "", &out)
	if len(out.Defects) != 0 {
		t.Fatalf("defect still there %+v", out)
	}
	if code := tester.do("DELETE", "/api/v1/test-runs/"+run.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("remove run: %d", code)
	}
}
