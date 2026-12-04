package graphsync

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/clbi/prowiki/internal/testdb"
)

// fakeGraph serves the token endpoint and the Graph calls the syncer makes.
func fakeGraph(t *testing.T, groups map[string][]string, userGroups map[string][]string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var tokens atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/tenant-1/oauth2/v2.0/token":
			_ = r.ParseForm()
			if r.Form.Get("client_secret") != "secret" || r.Form.Get("grant_type") != "client_credentials" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":"invalid_client","error_description":"bad secret\nmore"}`)
				return
			}
			tokens.Add(1)
			_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":3600}`)
			return
		case r.Header.Get("Authorization") != "Bearer tok":
			w.WriteHeader(http.StatusUnauthorized)
			return
		case r.Header.Get("ConsistencyLevel") != "eventual":
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var ids []string
		var ok bool
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1.0/"), "/")
		switch {
		case len(parts) == 4 && parts[0] == "groups" && parts[2] == "transitiveMembers":
			ids, ok = groups[parts[1]]
		case len(parts) == 4 && parts[0] == "users" && parts[2] == "transitiveMemberOf":
			ids, ok = userGroups[parts[1]]
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"Request_ResourceNotFound","message":"gone"}}`)
			return
		}
		// One id per page, to exercise paging.
		page := 0
		if p := r.URL.Query().Get("page"); p != "" {
			page = int(p[0] - '0')
		}
		body := map[string]any{"value": []any{}}
		if page < len(ids) {
			body["value"] = []any{map[string]string{"id": ids[page]}}
			if page+1 < len(ids) {
				q := r.URL.Query()
				q.Set("page", string(rune('0'+page+1)))
				body["@odata.nextLink"] = srv.URL + r.URL.Path + "?" + q.Encode()
			}
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv, &tokens
}

func newSyncer(srv *httptest.Server) *Syncer {
	s := &Syncer{Providers: []Provider{{ID: "entra", TenantID: "tenant-1", ClientID: "app", ClientSecret: "secret"}},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), LoginURL: srv.URL, GraphURL: srv.URL + "/v1.0", HTTP: srv.Client()}
	return s
}

func TestUserGroups(t *testing.T) {
	srv, tokens := fakeGraph(t, nil, map[string][]string{"oid-1": {"g1", "g2", "g3"}})
	s := newSyncer(srv)
	ctx := context.Background()
	got, err := s.UserGroups(ctx, "entra", "oid-1")
	if err != nil || !slices.Equal(got, []string{"g1", "g2", "g3"}) {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := s.UserGroups(ctx, "entra", "oid-1"); err != nil || tokens.Load() != 1 {
		t.Fatalf("token not cached: %d %v", tokens.Load(), err)
	}
	if _, err := s.UserGroups(ctx, "keycloak", "oid-1"); err == nil {
		t.Fatal("unknown provider accepted")
	}
	if !s.Enabled("entra") || s.Enabled("keycloak") {
		t.Fatal("Enabled")
	}
	bad := newSyncer(srv)
	bad.Providers[0].ClientSecret = "wrong"
	if _, err := bad.UserGroups(ctx, "entra", "oid-1"); err == nil || !strings.Contains(err.Error(), "invalid_client bad secret") {
		t.Fatalf("bad secret: %v", err)
	}
}

func TestNextLinkMustStayOnGraph(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":3600}`)
			return
		}
		_, _ = io.WriteString(w, `{"value":[{"id":"a"}],"@odata.nextLink":"https://evil.example/steal"}`)
	}))
	defer srv.Close()
	s := newSyncer(srv)
	if _, err := s.UserGroups(context.Background(), "entra", "x"); err == nil {
		t.Fatal("followed a foreign next link")
	}
}

func TestSync(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	user := func(email, oid string) string {
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO users (email, display_name) VALUES ($1, $1) RETURNING id`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if oid != "" {
			if _, err := pool.Exec(ctx, `INSERT INTO user_identities (provider, subject, user_id) VALUES ('entra', $1, $2)`, oid, id); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	group := func(name string, external ...string) string {
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO groups (name) VALUES ($1) RETURNING id`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		for _, e := range external {
			if _, err := pool.Exec(ctx, `INSERT INTO group_mappings (provider, external_group, group_id) VALUES ('entra', $1, $2)`, e, id); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	member := func(g, u, source string) {
		if _, err := pool.Exec(ctx, `INSERT INTO group_members (group_id, user_id, source) VALUES ($1, $2, $3)`, g, u, source); err != nil {
			t.Fatal(err)
		}
	}
	members := func(g string) []string {
		rows, _ := pool.Query(ctx, `SELECT u.email || ':' || m.source FROM group_members m JOIN users u ON u.id = m.user_id
			WHERE m.group_id = $1 ORDER BY 1`, g)
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			out = append(out, s)
		}
		return out
	}

	ada := user("ada@example.com", "oid-ada")
	bob := user("bob@example.com", "oid-bob")
	user("cy@example.com", "oid-cy")
	local := user("local@example.com", "")
	if _, err := pool.Exec(ctx, `UPDATE users SET status = 'disabled' WHERE email = 'cy@example.com'`); err != nil {
		t.Fatal(err)
	}
	eng := group("Engineering", "g-eng", "g-ops")
	sec := group("Security", "g-sec")
	gone := group("Gone", "g-gone")
	member(eng, bob, "idp")     // left Entra group: removed
	member(eng, local, "local") // local rows are kept
	member(gone, ada, "idp")    // group lookup fails: kept

	srv, _ := fakeGraph(t, map[string][]string{
		"g-eng": {"oid-ada", "oid-unknown"},
		"g-ops": {"oid-cy"},
		"g-sec": {"oid-bob", "oid-ada"},
	}, nil)
	s := newSyncer(srv)
	s.Pool = pool
	st := s.Sync(ctx)
	if st.OK || !strings.Contains(st.Error, "g-gone") || st.Groups != 2 || st.Added != 3 || st.Removed != 1 {
		t.Fatalf("status %+v", st)
	}
	if got := members(eng); !slices.Equal(got, []string{"ada@example.com:idp", "local@example.com:local"}) {
		t.Fatalf("eng %v", got)
	}
	if got := members(sec); !slices.Equal(got, []string{"ada@example.com:idp", "bob@example.com:idp"}) {
		t.Fatalf("sec %v", got)
	}
	if got := members(gone); !slices.Equal(got, []string{"ada@example.com:idp"}) {
		t.Fatalf("gone %v", got)
	}
	last, err := LastStatus(ctx, pool)
	if err != nil || last == nil || last.Added != 3 {
		t.Fatalf("last %+v %v", last, err)
	}
	// A second run changes nothing.
	if st := s.Sync(ctx); st.Added != 0 || st.Removed != 0 {
		t.Fatalf("second run %+v", st)
	}
	var audits int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'group.sync'`).Scan(&audits)
	if audits == 0 {
		t.Fatal("no audit entries")
	}
}
