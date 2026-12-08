package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type scimClient struct {
	t     *testing.T
	h     http.Handler
	token string
}

func (c scimClient) do(method, path, body string, out any) int {
	c.t.Helper()
	r := httptest.NewRequest(method, "/scim/v2"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/scim+json")
	if c.token != "" {
		r.Header.Set("Authorization", "Bearer "+c.token)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, r)
	if out != nil && rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			c.t.Fatalf("%s %s: %v: %s", method, path, err, rec.Body)
		}
	}
	return rec.Code
}

type scimList struct {
	TotalResults int              `json:"totalResults"`
	Resources    []map[string]any `json:"Resources"`
}

func TestSCIMProvisioning(t *testing.T) {
	h := newAPI(t)
	admin := devLogin(t, h, "admin@example.com")
	alice := devLogin(t, h, "alice@example.com")

	// Tokens are admin-only and required.
	if code := alice.do("POST", "/api/v1/admin/scim/tokens", `{"name":"Entra"}`, nil); code != http.StatusForbidden {
		t.Fatalf("member created a token: %d", code)
	}
	var created struct{ Secret string }
	if code := admin.do("POST", "/api/v1/admin/scim/tokens", `{"name":"Entra"}`, &created); code != http.StatusCreated || !strings.HasPrefix(created.Secret, "pws_") {
		t.Fatalf("create token: %d", code)
	}
	if code := (scimClient{t: t, h: h}).do("GET", "/Users", "", nil); code != 401 {
		t.Fatalf("no token: %d", code)
	}
	if code := (scimClient{t: t, h: h, token: "pwt_personal"}).do("GET", "/Users", "", nil); code != 401 {
		t.Fatalf("wrong token: %d", code)
	}
	c := scimClient{t: t, h: h, token: created.Secret}
	var cfg map[string]any
	if code := c.do("GET", "/ServiceProviderConfig", "", &cfg); code != 200 || cfg["patch"].(map[string]any)["supported"] != true {
		t.Fatalf("config: %d %v", code, cfg)
	}

	// Entra looks for an existing user first, finds alice and takes her over.
	var list scimList
	c.do("GET", `/Users?filter=userName+eq+%22Alice%40example.com%22`, "", &list)
	if list.TotalResults != 1 || list.Resources[0]["userName"] != "alice@example.com" {
		t.Fatalf("filter: %+v", list)
	}
	aliceID := list.Resources[0]["id"].(string)
	if code := c.do("PATCH", "/Users/"+aliceID, `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[
		{"op":"Replace","path":"externalId","value":"aad-alice"},{"op":"Replace","path":"name.givenName","value":"Alice"},
		{"op":"Replace","path":"name.familyName","value":"Andersson"}]}`, nil); code != 200 {
		t.Fatalf("patch alice: %d", code)
	}

	// A new user.
	var bob map[string]any
	if code := c.do("POST", "/Users", `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"externalId":"aad-bob","userName":"bob@example.com",
		"active":true,"displayName":"Bob Berg","emails":[{"primary":true,"type":"work","value":"bob@example.com"}],
		"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Payments"}}`, &bob); code != 201 || bob["displayName"] != "Bob Berg" {
		t.Fatalf("create bob: %d %v", code, bob)
	}
	bobID := bob["id"].(string)
	if code := c.do("POST", "/Users", `{"userName":"bob@example.com"}`, nil); code != 409 {
		t.Fatalf("duplicate: %d", code)
	}
	c.do("GET", `/Users?filter=externalId+eq+%22aad-alice%22`, "", &list)
	if list.TotalResults != 1 || list.Resources[0]["displayName"] != "Alice Andersson" {
		t.Fatalf("external id filter: %+v", list)
	}
	if code := c.do("GET", "/Users?filter=title+sw+%22x%22", "", nil); code != 400 {
		t.Fatalf("unsupported filter: %d", code)
	}

	// A local group with the same name is taken over with its space role.
	var grp struct{ ID string }
	if code := admin.do("POST", "/api/v1/groups", `{"name":"Payments team"}`, &grp); code != 201 {
		t.Fatalf("local group: %d", code)
	}
	admin.do("POST", "/api/v1/spaces", `{"key":"PAY","name":"Payments","type":"product"}`, nil)
	admin.do("PUT", "/api/v1/spaces/PAY/members", `{"principalType":"group","principalId":"`+grp.ID+`","role":"editor"}`, nil)
	var g map[string]any
	if code := c.do("POST", "/Groups", `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:Group"],"displayName":"Payments team","externalId":"aad-pay","members":[]}`, &g); code != 201 || g["id"] != grp.ID {
		t.Fatalf("group: %d %v", code, g)
	}
	if code := c.do("PATCH", "/Groups/"+grp.ID, `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[
		{"op":"Add","path":"members","value":[{"value":"`+bobID+`"},{"value":"`+aliceID+`"}]}]}`, nil); code != 204 {
		t.Fatalf("add members: %d", code)
	}
	bobClient := devLogin(t, h, "bob@example.com")
	if code := bobClient.do("GET", "/api/v1/spaces/PAY", "", nil); code != 200 {
		t.Fatalf("bob gets the group's space role: %d", code)
	}
	if code := c.do("PATCH", "/Groups/"+grp.ID, `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[
		{"op":"Remove","path":"members[value eq \"`+aliceID+`\"]"}]}`, nil); code != 204 {
		t.Fatalf("remove member: %d", code)
	}
	c.do("GET", "/Groups/"+grp.ID, "", &g)
	if ms := g["members"].([]any); len(ms) != 1 || ms[0].(map[string]any)["value"] != bobID {
		t.Fatalf("members: %v", g["members"])
	}
	c.do("GET", `/Groups?filter=displayName+eq+%22payments+team%22&excludedAttributes=members`, "", &list)
	if list.TotalResults != 1 || list.Resources[0]["members"] != nil {
		t.Fatalf("group filter: %+v", list)
	}

	// Disabling signs bob out and blocks him.
	if code := c.do("PATCH", "/Users/"+bobID, `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"Replace","path":"active","value":"False"}]}`, nil); code != 200 {
		t.Fatalf("disable: %d", code)
	}
	if code := bobClient.do("GET", "/api/v1/me", "", nil); code != 401 {
		t.Fatalf("disabled user still signed in: %d", code)
	}
	// Deprovisioning by active:false reaches the security log.
	if findEvent(securityEvents(t, admin, "limit=200"), "user.disable") == nil {
		t.Fatal("SCIM deactivation is not in the security log")
	}

	// Deleting a group keeps it and its space role, without SCIM members.
	if code := c.do("DELETE", "/Groups/"+grp.ID, "", nil); code != 204 {
		t.Fatalf("delete group: %d", code)
	}
	g = nil
	c.do("GET", "/Groups/"+grp.ID, "", &g)
	if len(g["members"].([]any)) != 0 || g["externalId"] != nil {
		t.Fatalf("deprovisioned group: %v", g)
	}
	if code := c.do("DELETE", "/Users/"+aliceID, "", nil); code != 204 {
		t.Fatalf("delete user: %d", code)
	}
	if code := c.do("GET", "/Users/not-a-uuid", "", nil); code != 404 {
		t.Fatalf("bad id: %d", code)
	}
	if code := alice.do("GET", "/api/v1/me", "", nil); code != 401 {
		t.Fatalf("deleted user still signed in: %d", code)
	}
}

// TestSCIMSuperadminGuard: provisioning cannot take a superadmin's account
// away (a new email would receive the password reset), and a new email
// ends the user's sessions and pending password links.
func TestSCIMSuperadminGuard(t *testing.T) {
	h, pool := newAPIWithPool(t)
	ctx := t.Context()
	boss := devLogin(t, h, "boss@example.com")
	alice := devLogin(t, h, "alice@example.com")
	if _, err := pool.Exec(ctx, `UPDATE users SET global_role = 'superadmin' WHERE email = 'boss@example.com'`); err != nil {
		t.Fatal(err)
	}
	var created struct{ Secret string }
	if code := boss.do("POST", "/api/v1/admin/scim/tokens", `{"name":"Entra"}`, &created); code != http.StatusCreated {
		t.Fatalf("create token: %d", code)
	}
	c := scimClient{t: t, h: h, token: created.Secret}
	id := func(email string) string {
		var list scimList
		c.do("GET", `/Users?filter=userName+eq+%22`+strings.ReplaceAll(email, "@", "%40")+`%22`, "", &list)
		if list.TotalResults != 1 {
			t.Fatalf("find %s: %+v", email, list)
		}
		return list.Resources[0]["id"].(string)
	}
	bossID, aliceID := id("boss@example.com"), id("alice@example.com")
	patch := func(user, ops string) int {
		return c.do("PATCH", "/Users/"+user, `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[`+ops+`]}`, nil)
	}

	for name, ops := range map[string]string{
		"new email":  `{"op":"Replace","path":"emails[type eq \"work\"].value","value":"evil@attacker.example"}`,
		"userName":   `{"op":"Replace","path":"userName","value":"evil@attacker.example"}`,
		"deactivate": `{"op":"Replace","path":"active","value":false}`,
	} {
		if code := patch(bossID, ops); code != http.StatusForbidden {
			t.Fatalf("%s of a superadmin: %d", name, code)
		}
	}
	if code := c.do("DELETE", "/Users/"+bossID, "", nil); code != http.StatusForbidden {
		t.Fatalf("delete a superadmin: %d", code)
	}
	if code := patch(bossID, `{"op":"Replace","path":"displayName","value":"The Boss"}`); code != http.StatusOK {
		t.Fatalf("rename a superadmin: %d", code)
	}
	var email, status string
	pool.QueryRow(ctx, `SELECT email, status FROM users WHERE id = $1`, bossID).Scan(&email, &status)
	if email != "boss@example.com" || status != "active" {
		t.Fatalf("superadmin changed: %s %s", email, status)
	}
	if code := boss.do("GET", "/api/v1/me", "", nil); code != http.StatusOK {
		t.Fatalf("superadmin signed out: %d", code)
	}

	// Anyone else's new address signs them out and expires their links.
	if _, err := pool.Exec(ctx, `INSERT INTO password_tokens (token_hash, user_id, purpose, expires_at)
		VALUES ('\x01', $1, 'reset', now() + interval '1 hour')`, aliceID); err != nil {
		t.Fatal(err)
	}
	if code := patch(aliceID, `{"op":"Replace","path":"userName","value":"alice.a@example.com"}`); code != http.StatusOK {
		t.Fatalf("new email for alice: %d", code)
	}
	if code := alice.do("GET", "/api/v1/me", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("alice still signed in: %d", code)
	}
	var live int
	pool.QueryRow(ctx, `SELECT count(*) FROM password_tokens WHERE user_id = $1 AND expires_at > now()`, aliceID).Scan(&live)
	if live != 0 {
		t.Fatalf("reset link still valid")
	}
}
