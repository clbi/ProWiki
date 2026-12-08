package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestCRMErasure erases a contact (GDPR right to erasure): the person
// disappears from records, links and the audit history, deal figures stay,
// and the erasure is logged without personal data.
func TestCRMErasure(t *testing.T) {
	h, pool := newAPIWithPool(t)
	ctx := context.Background()
	root := devLogin(t, h, "admin@example.com")
	editor := devLogin(t, h, "sales@example.com")
	var me struct{ User struct{ ID string } }
	editor.do("GET", "/api/v1/me", "", &me)
	for _, body := range []string{`{"key":"SALES","name":"Sales","type":"crm"}`, `{"key":"PRIV","name":"Privacy","type":"product"}`} {
		if code := root.do("POST", "/api/v1/spaces", body, nil); code != http.StatusCreated {
			t.Fatalf("create space: %d", code)
		}
	}
	root.do("PUT", "/api/v1/spaces/SALES/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"editor"}`, nil)
	root.do("POST", "/api/v1/spaces/PRIV/items", `{"type":"task","title":"Erasure request"}`, nil)
	const base = "/api/v1/spaces/SALES/crm"

	var org, lena, kim struct{ ID string }
	root.do("POST", base+"/organizations", `{"name":"Nordic Freight AB","notes":"Main contact Lena Ek"}`, &org)
	root.do("POST", base+"/contacts", `{"name":"Lena Ek","email":"lena@nordic.example","phone":"+46 70 123 45 67","notes":"Likes golf","organizationId":"`+org.ID+`"}`, &lena)
	root.do("POST", base+"/contacts", `{"name":"Kim Berg","notes":"Colleague of Lena Ek, mail lena@nordic.example"}`, &kim)
	var deal struct{ ID string }
	if code := root.do("POST", base+"/deals", `{"title":"Fleet tracking for Lena Ek","value":120000,"contactId":"`+lena.ID+`","notes":"Call +46 70 123 45 67"}`, &deal); code != http.StatusCreated {
		t.Fatalf("deal: %d", code)
	}
	root.do("PATCH", base+"/contacts/"+lena.ID, `{"jobTitle":"CFO"}`, nil)
	var own, shared struct{ ID string }
	root.do("POST", base+"/activities", `{"kind":"note","subject":"Private chat","notes":"About her family","contactId":"`+lena.ID+`"}`, &own)
	root.do("POST", base+"/activities", `{"kind":"call","subject":"Demo with Lena Ek","dealId":"`+deal.ID+`","contactId":"`+lena.ID+`"}`, &shared)

	// Entries from before CRM spaces have no space; a deal's audit entry
	// can spell her phone number differently; an assistant run that used
	// the CRM can name her.
	for _, q := range []struct {
		space any
		after string
	}{
		{nil, `{"title":"Fleet tracking for Lena  Ek"}`},
		{nil, `{"notes":"Ring +46-70-1234567"}`},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO audit_log (actor_type, source, action, object_type, object_id, space_id, after)
			VALUES ('system', 'system', 'crm.deal.update', 'crm_deal', $1, $2, $3)`, deal.ID, q.space, q.after); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ai_runs (provider, model, status, prompt, tool_calls)
		VALUES ('test', 'test', 'completed', 'Draft a mail to Lena Ek', '[{"name":"crm_get_contact","input":{"email":"lena@nordic.example"}}]')`); err != nil {
		t.Fatal(err)
	}
	// Someone with no way into this CRM asked about a namesake in their
	// own; that run is not about her and stays.
	outsider := devLogin(t, h, "north@example.com")
	var out struct{ User struct{ ID string } }
	outsider.do("GET", "/api/v1/me", "", &out)
	const namesake = "Call Lena Ek at Northwind"
	if _, err := pool.Exec(ctx, `INSERT INTO ai_runs (user_id, provider, model, status, prompt, tool_calls)
		VALUES ($1, 'test', 'test', 'completed', $2, '[{"name":"crm_list_contacts","input":{"space":"NORTH"}}]')`, out.User.ID, namesake); err != nil {
		t.Fatal(err)
	}

	// Only space admins erase, and a case reference is required.
	if code := editor.do("GET", base+"/contacts/"+lena.ID+"/erasure", "", nil); code != http.StatusForbidden {
		t.Fatalf("editor previews: %d", code)
	}
	if code := editor.do("POST", base+"/contacts/"+lena.ID+"/erasure", `{"caseReference":"DSR-1"}`, nil); code != http.StatusForbidden {
		t.Fatalf("editor erases: %d", code)
	}
	if code := root.do("POST", base+"/contacts/"+lena.ID+"/erasure", `{"caseReference":" "}`, nil); code != http.StatusBadRequest {
		t.Fatalf("no case reference: %d", code)
	}
	if code := root.do("POST", base+"/contacts/"+lena.ID+"/erasure", `{"caseReference":"DSR-1","requestItem":"PRIV-99"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown request item: %d", code)
	}

	type counts struct {
		ActivitiesDeleted, LinksRemoved, TextsScrubbed, AssistantRunsScrubbed, AuditEntriesRedacted int
	}
	var preview counts
	if code := root.do("GET", base+"/contacts/"+lena.ID+"/erasure", "", &preview); code != http.StatusOK {
		t.Fatalf("preview: %d", code)
	}
	// 1 own activity; deal + shared activity links; deal, shared activity,
	// org notes and Kim's notes hold her name, and so does one assistant run.
	if preview.ActivitiesDeleted != 1 || preview.LinksRemoved != 2 || preview.TextsScrubbed != 4 || preview.AssistantRunsScrubbed != 1 ||
		preview.AuditEntriesRedacted < 9 {
		t.Fatalf("preview: %+v", preview)
	}

	var e struct {
		ID, CaseReference string
		RequestItem       *struct{ Key string }
		ErasedBy          *struct{ ID string }
		counts
	}
	if code := root.do("POST", base+"/contacts/"+lena.ID+"/erasure", `{"caseReference":"DSR-1","requestItem":"priv-1"}`, &e); code != http.StatusCreated {
		t.Fatalf("erase: %d", code)
	}
	if e.CaseReference != "DSR-1" || e.RequestItem == nil || e.RequestItem.Key != "PRIV-1" || e.ErasedBy == nil || e.counts != preview {
		t.Fatalf("erasure: %+v (preview %+v)", e, preview)
	}

	// The contact and their own activity are gone; the deal keeps its value.
	if code := root.do("GET", base+"/contacts/"+lena.ID, "", nil); code != http.StatusNotFound {
		t.Fatalf("contact still there: %d", code)
	}
	var d struct {
		Title   string
		Value   float64
		Notes   string
		Contact *struct{ ID string }
	}
	root.do("GET", base+"/deals/"+deal.ID, "", &d)
	if d.Title != "Fleet tracking for [erased]" || d.Value != 120000 || d.Notes != "Call [erased]" || d.Contact != nil {
		t.Fatalf("deal: %+v", d)
	}
	var k struct{ Notes string }
	root.do("GET", base+"/contacts/"+kim.ID, "", &k)
	if k.Notes != "Colleague of [erased], mail [erased]" {
		t.Fatalf("Kim's notes: %q", k.Notes)
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM crm_activities WHERE id = $1`, own.ID).Scan(&n)
	if n != 0 {
		t.Fatal("own activity kept")
	}

	// Nothing about her is left in the database, the audit log included.
	for _, needle := range []string{"Lena", "lena@", "123 45 67", "70-1234567", "golf", "her family", "CFO"} {
		var hits int
		if err := pool.QueryRow(ctx, `SELECT
				(SELECT count(*) FROM audit_log WHERE before::text ILIKE $1 OR after::text ILIKE $1 OR metadata::text ILIKE $1) +
				(SELECT count(*) FROM crm_deals WHERE title ILIKE $1 OR notes ILIKE $1) +
				(SELECT count(*) FROM crm_activities WHERE subject ILIKE $1 OR notes ILIKE $1) +
				(SELECT count(*) FROM crm_contacts WHERE name ILIKE $1 OR notes ILIKE $1 OR email ILIKE $1) +
				(SELECT count(*) FROM crm_organizations WHERE notes ILIKE $1) +
				(SELECT count(*) FROM ai_runs WHERE (prompt ILIKE $1 OR tool_calls::text ILIKE $1) AND prompt <> $2) +
				(SELECT count(*) FROM security_events WHERE details::text ILIKE $1)`, "%"+needle+"%", namesake).Scan(&hits); err != nil {
			t.Fatal(err)
		}
		if hits != 0 {
			t.Errorf("%q still found %d times", needle, hits)
		}
	}
	var kept bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ai_runs WHERE prompt = $1)`, namesake).Scan(&kept); err != nil || !kept {
		t.Fatalf("a run about a namesake elsewhere was scrubbed: %v", err)
	}
	// Who did what and when stays: the contact's entries are there, values gone.
	var entries int
	pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE object_id = $1 AND after = '{"erased": true}'::jsonb`, lena.ID).Scan(&entries)
	if entries != 2 {
		t.Fatalf("contact audit entries: %d", entries)
	}
	// The audit log is still append-only outside an erasure.
	if _, err := pool.Exec(ctx, `UPDATE audit_log SET after = NULL WHERE object_id = $1`, lena.ID); err == nil {
		t.Fatal("audit log accepted an update")
	}

	// The erasure is logged: in the erasure list, the audit log and the
	// security log, and on the request item.
	var list struct {
		Erasures []struct{ CaseReference string }
	}
	if code := root.do("GET", base+"/erasures", "", &list); code != http.StatusOK || len(list.Erasures) != 1 || list.Erasures[0].CaseReference != "DSR-1" {
		t.Fatalf("erasures: %d %+v", code, list)
	}
	if code := editor.do("GET", base+"/erasures", "", nil); code != http.StatusForbidden {
		t.Fatalf("editor reads erasures: %d", code)
	}
	var sec int
	pool.QueryRow(ctx, `SELECT count(*) FROM security_events WHERE event = 'crm.contact.erase'`).Scan(&sec)
	if sec != 1 {
		t.Fatalf("security log: %d", sec)
	}
	var comments struct {
		Comments []struct{ Body json.RawMessage }
	}
	root.do("GET", "/api/v1/items/PRIV-1/comments", "", &comments)
	if len(comments.Comments) != 1 || !strings.Contains(string(comments.Comments[0].Body), "case DSR-1") {
		t.Fatalf("request comment: %+v", comments)
	}
}
