package attachments

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeGraph is an in-memory Graph with one site, two document libraries,
// upload sessions and downloads that redirect to another host.
type fakeGraph struct {
	mu       sync.Mutex
	files    map[string][]byte // drive id + "/" + path
	sessions map[string]*bytes.Buffer
	tokens   int
	graph    *httptest.Server
	download *httptest.Server
	t        *testing.T
}

func newFakeGraph(t *testing.T) *fakeGraph {
	g := &fakeGraph{files: map[string][]byte{}, sessions: map[string]*bytes.Buffer{}, t: t}
	g.download = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("bearer token sent to the download host")
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if r.URL.Path == "/upload" {
			g.chunk(w, r)
			return
		}
		b, ok := g.files[r.URL.Query().Get("f")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	g.graph = httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(func() { g.graph.Close(); g.download.Close() })
	return g
}

func (g *fakeGraph) config() SharePointConfig {
	return SharePointConfig{TenantID: "tenant", ClientID: "client", ClientSecret: "secret", SiteURL: "https://contoso.sharepoint.com/sites/Pro%20Wiki",
		Folder: "ProWiki", GraphURL: g.graph.URL + "/v1.0", LoginURL: g.graph.URL}
}

func (g *fakeGraph) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.URL.Path == "/tenant/oauth2/v2.0/token" {
		_ = r.ParseForm()
		if r.PostForm.Get("client_secret") != "secret" || r.PostForm.Get("grant_type") != "client_credentials" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":"AADSTS7000215: Invalid client secret provided.\nTrace"}`))
			return
		}
		g.tokens++
		_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
		return
	}
	if r.Header.Get("Authorization") != "Bearer tok" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	p := strings.TrimPrefix(r.URL.EscapedPath(), "/v1.0")
	switch {
	case p == "/sites/contoso.sharepoint.com:/sites/Pro%20Wiki:":
		_, _ = w.Write([]byte(`{"id":"site1"}`))
	case p == "/sites/site1/drive":
		_, _ = w.Write([]byte(`{"id":"docs"}`))
	case p == "/sites/site1/drives":
		_, _ = w.Write([]byte(`{"value":[{"id":"docs","name":"Documents","webUrl":"https://contoso.sharepoint.com/sites/ProWiki/Shared%20Documents"},` +
			`{"id":"arch","name":"Archive","webUrl":"https://contoso.sharepoint.com/sites/ProWiki/Arkiv"}]}`))
	case strings.HasPrefix(p, "/drives/"):
		rest := strings.TrimPrefix(p, "/drives/")
		drive, item, _ := strings.Cut(rest, "/root:/")
		path, action, _ := strings.Cut(item, ":/")
		key := drive + "/" + path
		switch {
		case r.Method == http.MethodPut && action == "content":
			b, _ := io.ReadAll(r.Body)
			g.files[key] = b
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"x"}`))
		case r.Method == http.MethodPost && action == "createUploadSession":
			g.sessions[key] = &bytes.Buffer{}
			_, _ = fmt.Fprintf(w, `{"uploadUrl":%q}`, g.download.URL+"/upload?f="+key)
		case r.Method == http.MethodGet && action == "content":
			if _, ok := g.files[key]; !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":{"code":"itemNotFound","message":"The resource could not be found."}}`))
				return
			}
			http.Redirect(w, r, g.download.URL+"/dl?f="+key, http.StatusFound)
		case r.Method == http.MethodDelete && action == "":
			if _, ok := g.files[key]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			delete(g.files, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unexpected "+r.Method+" "+p, http.StatusBadRequest)
		}
	default:
		http.Error(w, "unexpected "+p, http.StatusNotFound)
	}
}

// chunk takes one upload session request; the caller holds mu.
func (g *fakeGraph) chunk(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("f")
	buf := g.sessions[key]
	if r.Method == http.MethodDelete {
		delete(g.sessions, key)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var start, end, total int
	if _, err := fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &total); err != nil || buf == nil || start != buf.Len() {
		http.Error(w, "bad range "+r.Header.Get("Content-Range"), http.StatusBadRequest)
		return
	}
	if (end-start+1)%(320<<10) != 0 && end+1 != total {
		http.Error(w, "chunk not a multiple of 320 KiB", http.StatusBadRequest)
		return
	}
	b, _ := io.ReadAll(r.Body)
	if strconv.Itoa(len(b)) != strconv.Itoa(end-start+1) {
		http.Error(w, "length", http.StatusBadRequest)
		return
	}
	buf.Write(b)
	if buf.Len() == total {
		g.files[key] = buf.Bytes()
		delete(g.sessions, key)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "big"})
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func TestSharePoint(t *testing.T) {
	ctx := context.Background()
	g := newFakeGraph(t)
	sp, err := NewSharePoint(g.config())
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(ctx, sp); err != nil {
		t.Fatalf("check: %v", err)
	}
	if err := sp.Put(ctx, "attachments/a1", "text/plain", []byte("hello sharepoint")); err != nil {
		t.Fatal(err)
	}
	if string(g.files["docs/ProWiki/attachments/a1"]) != "hello sharepoint" {
		t.Fatalf("files: %v", g.files)
	}
	rc, err := sp.Get(ctx, "attachments/a1")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if string(b) != "hello sharepoint" {
		t.Fatalf("get: %q", b)
	}
	// Large files go through an upload session in 320 KiB multiples.
	old := uploadChunk
	uploadChunk = 320 << 10
	defer func() { uploadChunk = old }()
	big := bytes.Repeat([]byte("0123456789abcdef"), (simpleUploadMax+100_000)/16)
	if err := sp.Put(ctx, "attachments/big", "application/octet-stream", big); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(g.files["docs/ProWiki/attachments/big"], big) {
		t.Fatalf("big file: %d bytes stored", len(g.files["docs/ProWiki/attachments/big"]))
	}
	if err := sp.Delete(ctx, "attachments/a1"); err != nil {
		t.Fatal(err)
	}
	if err := sp.Delete(ctx, "attachments/a1"); err != nil {
		t.Fatalf("delete missing: %v", err)
	}
	if _, err := sp.Get(ctx, "attachments/a1"); err == nil || !strings.Contains(err.Error(), "itemNotFound") {
		t.Fatalf("get missing: %v", err)
	}
	if g.tokens != 1 {
		t.Fatalf("token fetched %d times", g.tokens)
	}

	// A named library is looked up by name or by the last part of its URL.
	cfg := g.config()
	cfg.Library = "arkiv"
	sp2, _ := NewSharePoint(cfg)
	if err := sp2.Put(ctx, "attachments/a2", "text/plain", []byte("x")); err != nil || g.files["arch/ProWiki/attachments/a2"] == nil {
		t.Fatalf("library: %v", err)
	}
	cfg.Library = "Nope"
	sp3, _ := NewSharePoint(cfg)
	if err := Check(ctx, sp3); err == nil || !strings.Contains(err.Error(), `no document library named "Nope"`) {
		t.Fatalf("missing library: %v", err)
	}
	cfg = g.config()
	cfg.ClientSecret = "wrong"
	sp4, _ := NewSharePoint(cfg)
	if err := Check(ctx, sp4); err == nil || !strings.Contains(err.Error(), "invalid_client AADSTS7000215") {
		t.Fatalf("wrong secret: %v", err)
	}
	if _, err := NewSharePoint(SharePointConfig{TenantID: "t", ClientID: "c", ClientSecret: "s", SiteURL: "http://insecure"}); err == nil {
		t.Fatal("http site accepted")
	}
}
