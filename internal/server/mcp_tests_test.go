package server

import (
	"net/http/httptest"
	"testing"
)

// Test management through MCP: write a script, plan a cycle, record results
// and raise a bug, then read coverage.
func TestMCPTestManagement(t *testing.T) {
	h, _ := newAPIWithPool(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	admin := devLogin(t, h, "admin@example.com")
	alice := devLogin(t, h, "alice@example.com")
	var me struct{ User struct{ ID string } }
	alice.do("GET", "/api/v1/me", "", &me)
	admin.do("POST", "/api/v1/spaces", `{"key":"QA","name":"QA","type":"test"}`, nil)
	admin.do("POST", "/api/v1/spaces", `{"key":"APP","name":"App","type":"product"}`, nil)
	for _, k := range []string{"QA", "APP"} {
		admin.do("PUT", "/api/v1/spaces/"+k+"/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"editor"}`, nil)
	}
	s := mcpSession(t, srv.URL, newToken(t, alice, false))

	var story, tc, cycle struct{ Key string }
	call(t, s, "create_item", map[string]any{"space": "APP", "type": "story", "title": "Pay by card"}, &story)
	call(t, s, "create_item", map[string]any{"space": "QA", "type": "test-case", "title": "Card payment", "fields": map[string]any{"folder": "Billing/Payments"}}, &tc)
	if text, isErr := call(t, s, "link_items", map[string]any{"key": tc.Key, "type": "tests", "target": story.Key}, nil); isErr {
		t.Fatalf("link: %s", text)
	}
	if text, isErr := call(t, s, "save_test_steps", map[string]any{"key": tc.Key, "steps": []map[string]any{
		{"action": "Open invoice and click Pay", "expected": "Card form"}, {"action": "Pay", "data": "4242", "expected": "Receipt"}}}, nil); isErr {
		t.Fatalf("steps: %s", text)
	}
	call(t, s, "create_item", map[string]any{"space": "QA", "type": "test-cycle", "title": "Regression"}, &cycle)
	var added struct{ Added int }
	if text, _ := call(t, s, "add_to_test_cycle", map[string]any{"cycle": cycle.Key, "cases": []string{tc.Key}}, &added); added.Added != 1 {
		t.Fatalf("add: %s", text)
	}
	if text, isErr := call(t, s, "record_test_result", map[string]any{"cycle": cycle.Key, "case": story.Key, "status": "pass"}, nil); !isErr {
		t.Fatalf("recorded a result for a case not in the cycle: %s", text)
	}
	var run struct {
		Status  string
		Steps   []struct{ Status, Actual string }
		Defects []string
	}
	if text, _ := call(t, s, "record_test_result", map[string]any{"cycle": cycle.Key, "case": tc.Key,
		"steps": []map[string]any{{"status": "pass"}, {"status": "fail", "actual": "Timeout"}}}, &run); run.Status != "fail" || run.Steps[1].Actual != "Timeout" {
		t.Fatalf("result: %s", text)
	}
	if text, _ := call(t, s, "add_test_defect", map[string]any{"cycle": cycle.Key, "case": tc.Key, "title": "Card payment times out"}, &run); len(run.Defects) != 1 {
		t.Fatalf("defect: %s", text)
	}
	var cases struct {
		TestCases []struct{ Key, LastResult, Folder string }
	}
	if text, _ := call(t, s, "list_test_cases", map[string]any{"space": "QA", "folder": "Billing"}, &cases); len(cases.TestCases) != 1 || cases.TestCases[0].LastResult != "fail" {
		t.Fatalf("cases: %s", text)
	}
	var got struct {
		Steps      []struct{ Action string }
		Tests      []string
		Executions []struct{ Status string }
	}
	if text, _ := call(t, s, "get_test_case", map[string]any{"key": tc.Key}, &got); len(got.Steps) != 2 || len(got.Tests) != 1 || len(got.Executions) != 1 {
		t.Fatalf("case: %s", text)
	}
	var cyc struct {
		Results map[string]int
		Runs    []struct{ Case string }
	}
	if text, _ := call(t, s, "get_test_cycle", map[string]any{"key": cycle.Key}, &cyc); cyc.Results["fail"] != 1 || len(cyc.Runs) != 1 {
		t.Fatalf("cycle: %s", text)
	}
	var cycles struct {
		TestCycles []struct {
			Key       string
			TestCases int
		}
	}
	if text, _ := call(t, s, "list_test_cycles", map[string]any{"space": "QA"}, &cycles); len(cycles.TestCycles) != 1 || cycles.TestCycles[0].TestCases != 1 {
		t.Fatalf("cycles: %s", text)
	}
	var cov struct {
		TestCases []struct{ Key, LastResult string }
	}
	if text, _ := call(t, s, "get_test_coverage", map[string]any{"key": story.Key}, &cov); len(cov.TestCases) != 1 || cov.TestCases[0].LastResult != "fail" {
		t.Fatalf("coverage: %s", text)
	}
}
