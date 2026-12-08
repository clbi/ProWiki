package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/sysconfig"
	"github.com/clbi/prowiki/internal/testdb"
)

// A superadmin turns off space types: members no longer see or create
// them, superadmins still can, and existing spaces keep working.
func TestDisabledSpaceTypes(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: 8 * time.Hour, DevMode: true, DefaultRole: "member",
		BootstrapAdminEmail: "root@example.com", MembersCanCreateSpaces: true, AttachmentMaxBytes: 25 << 20, SecretKey: "k"}
	sys := sysconfig.New(cfg, func(string) string { return "" }, pool, log)
	if err := sys.Load(ctx); err != nil {
		t.Fatal(err)
	}
	svc := auth.NewService(cfg, pool, log)
	svc.SetSystem(sys)
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: svc, Frontend: http.NotFoundHandler(), Version: "test", BaseURL: cfg.BaseURL, System: sys})
	root := devLogin(t, h, "root@example.com")
	ann := devLogin(t, h, "ann@example.com")

	if code := ann.do("POST", "/api/v1/spaces", `{"name":"Help","key":"HELP","type":"support"}`, nil); code != http.StatusCreated {
		t.Fatalf("create support before: %d", code)
	}

	for _, bad := range []string{`{"disabledSpaceTypes":["nope"]}`, `{"disabledSpaceTypes":[""]}`, `{"disabledSpaceTypes":"support"}`} {
		if code := root.do("PUT", "/api/v1/admin/system-settings", bad, nil); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, code)
		}
	}
	var view struct{ DisabledSpaceTypes []string }
	if code := root.do("PUT", "/api/v1/admin/system-settings", `{"disabledSpaceTypes":["support","general"]}`, &view); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if len(view.DisabledSpaceTypes) != 2 {
		t.Fatalf("saved: %+v", view)
	}
	if code := ann.do("GET", "/api/v1/admin/system-settings", "", nil); code != http.StatusForbidden {
		t.Fatalf("member reads settings: %d", code)
	}

	type typeInfo struct {
		Key                 string
		Disabled, Creatable bool
	}
	types := func(c *apiClient) map[string]typeInfo {
		var out struct{ Types []typeInfo }
		if code := c.do("GET", "/api/v1/space-types", "", &out); code != 200 {
			t.Fatalf("space types: %d", code)
		}
		m := map[string]typeInfo{}
		for _, x := range out.Types {
			m[x.Key] = x
		}
		return m
	}
	if m := types(ann); !m["support"].Disabled || m["support"].Creatable || m["general"].Creatable || !m["product"].Creatable || m["product"].Disabled {
		t.Fatalf("member types: %+v", m)
	}
	if m := types(root); !m["support"].Disabled || !m["support"].Creatable {
		t.Fatalf("superadmin types: %+v", m)
	}

	// Members cannot create disabled types, including the default type.
	for _, body := range []string{`{"name":"Help 2","key":"HELP2","type":"support"}`, `{"name":"Misc","key":"MISC"}`} {
		if code := ann.do("POST", "/api/v1/spaces", body, nil); code != http.StatusForbidden {
			t.Fatalf("member creates %s: %d", body, code)
		}
	}
	if code := ann.do("POST", "/api/v1/spaces", `{"name":"Team","key":"TEAM","type":"team"}`, nil); code != http.StatusCreated {
		t.Fatalf("member creates team: %d", code)
	}
	if code := root.do("POST", "/api/v1/spaces", `{"name":"Desk","key":"DESK","type":"support"}`, nil); code != http.StatusCreated {
		t.Fatalf("superadmin creates support: %d", code)
	}
	// The existing support space still works.
	if code := ann.do("GET", "/api/v1/spaces/HELP", "", nil); code != 200 {
		t.Fatalf("existing support space: %d", code)
	}
}
