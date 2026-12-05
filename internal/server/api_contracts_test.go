package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/config"
	"github.com/clbi/prowiki/internal/contracts"
	"github.com/clbi/prowiki/internal/testdb"
)

func TestContractSpace(t *testing.T) {
	pool := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{BaseURL: "http://prowiki.test", SessionTTL: time.Hour, DevMode: true, DefaultRole: "member", BootstrapAdminEmail: "admin@example.com"}
	h := New(Deps{Log: log, DB: pool, Pool: pool, Auth: auth.NewService(cfg, pool, log), Frontend: http.NotFoundHandler(), Version: "test",
		MembersCanCreateSpaces: true, BaseURL: cfg.BaseURL})
	admin := devLogin(t, h, "admin@example.com")
	owner := devLogin(t, h, "owner@example.com")
	var me struct{ User struct{ ID string } }
	owner.do("GET", "/api/v1/me", "", &me)

	var created map[string]any
	if code := admin.do("POST", "/api/v1/spaces", `{"key":"AVT","name":"Contracts","type":"contracts"}`, &created); code != http.StatusCreated {
		t.Fatalf("create space: %d %v", code, created)
	}
	admin.do("PUT", "/api/v1/spaces/AVT/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"editor"}`, nil)
	var types struct{ ItemTypes []struct{ Key string } }
	admin.do("GET", "/api/v1/spaces/AVT/item-types", "", &types)
	keys := []string{}
	for _, ty := range types.ItemTypes {
		keys = append(keys, ty.Key)
	}
	if strings.Join(keys, ",") != "task,contract" && strings.Join(keys, ",") != "contract,task" {
		t.Fatalf("types %v", keys)
	}
	var pagesOut struct{ Pages []struct{ Title string } }
	admin.do("GET", "/api/v1/spaces/AVT/pages", "", &pagesOut)
	if len(pagesOut.Pages) != 2 {
		t.Fatalf("pages %+v", pagesOut)
	}
	var recs struct{ Recurrences []struct{ Title string } }
	admin.do("GET", "/api/v1/spaces/AVT/recurrences", "", &recs)
	if len(recs.Recurrences) != 1 {
		t.Fatalf("recurrences %+v", recs)
	}

	// A supplier in another space.
	admin.do("POST", "/api/v1/spaces", `{"key":"LEV","name":"Suppliers","type":"general"}`, nil)
	admin.do("PUT", "/api/v1/spaces/LEV/members", `{"principalType":"user","principalId":"`+me.User.ID+`","role":"viewer"}`, nil)
	var vendor struct{ Key string }
	admin.do("POST", "/api/v1/spaces/LEV/items", `{"type":"task","title":"Acme Hosting AB"}`, &vendor)

	today := time.Now().UTC()
	date := func(days int) string { return today.AddDate(0, 0, days).Format(time.DateOnly) }
	create := func(title, fields string) string {
		var it struct{ Key string }
		if code := admin.do("POST", "/api/v1/spaces/AVT/items", `{"type":"contract","title":"`+title+`","fields":{`+fields+`}}`, &it); code != http.StatusCreated {
			t.Fatalf("create %s: %d", title, code)
		}
		return it.Key
	}
	move := func(c *apiClient, key, status string) int {
		return c.do("POST", "/api/v1/items/"+key+"/transition", `{"status":"`+status+`"}`, nil)
	}
	activate := func(key string) {
		for _, s := range []string{"In review", "Awaiting approval", "Active"} {
			if code := move(admin, key, s); code != http.StatusOK {
				t.Fatalf("move %s to %s: %d", key, s, code)
			}
		}
	}

	// Ends in 100 days with 3 months notice: the notice deadline is about
	// ten days away, inside the default 60-day reminder window.
	hosting := create("Hosting agreement", fmt.Sprintf(`"counterparty":"Acme Hosting AB","contract_owner":%q,"start_date":%q,"end_date":%q,"notice_months":3,"value":120000,"currency":"SEK"`,
		me.User.ID, date(-265), date(100)))
	// Only space admins approve.
	move(owner, hosting, "In review")
	move(owner, hosting, "Awaiting approval")
	if code := move(owner, hosting, "Active"); code == http.StatusOK {
		t.Fatal("an editor approved a contract")
	}
	activate(hosting)
	if code := admin.do("POST", "/api/v1/items/"+hosting+"/links", `{"type":"contract_for","target":"`+vendor.Key+`"}`, nil); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("link: %d", code)
	}
	renewing := create("Office lease", fmt.Sprintf(`"counterparty":"Fastighets AB","start_date":%q,"end_date":%q,"auto_renew":true,"renewal_months":12`, date(-400), date(-1)))
	activate(renewing)
	ended := create("Old license", fmt.Sprintf(`"counterparty":"Soft AB","start_date":%q,"end_date":%q`, date(-400), date(-2)))
	activate(ended)
	far := create("Cleaning", fmt.Sprintf(`"counterparty":"Clean AB","start_date":%q,"end_date":%q,"notice_months":1`, date(-10), date(400)))
	activate(far)

	var reg struct {
		Contracts []struct {
			Key, Status, Attention string
			NoticeDeadline         *string
			Owner                  *struct{ ID string }
			Vendors                []struct{ Key, Title string }
		}
	}
	if code := owner.do("GET", "/api/v1/spaces/AVT/contracts", "", &reg); code != http.StatusOK || len(reg.Contracts) != 4 {
		t.Fatalf("register %d %+v", code, reg)
	}
	byKey := map[string]int{}
	for i, c := range reg.Contracts {
		byKey[c.Key] = i
	}
	h0 := reg.Contracts[byKey[hosting]]
	wantDeadline := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 100).AddDate(0, -3, 0).Format(time.DateOnly)
	if h0.Attention != "notice" || h0.NoticeDeadline == nil || *h0.NoticeDeadline != wantDeadline || h0.Owner == nil || h0.Owner.ID != me.User.ID ||
		len(h0.Vendors) != 1 || h0.Vendors[0].Key != vendor.Key {
		t.Fatalf("hosting row %+v", h0)
	}
	if reg.Contracts[byKey[far]].Attention != "" {
		t.Fatalf("far contract needs attention: %+v", reg.Contracts[byKey[far]])
	}

	n, err := contracts.Remind(context.Background(), pool, log, today)
	if err != nil || n != 3 {
		t.Fatalf("remind: %d %v", n, err)
	}
	status := func(key string) (string, map[string]any) {
		var v struct {
			Item struct {
				StatusName string
				Fields     map[string]any
			}
		}
		admin.do("GET", "/api/v1/items/"+key, "", &v)
		return v.Item.StatusName, v.Item.Fields
	}
	if s, _ := status(hosting); s != "Expiring" {
		t.Fatalf("hosting is %s", s)
	}
	if s, f := status(renewing); s != "Active" || f["end_date"] != today.AddDate(0, 0, -1).AddDate(0, 12, 0).Format(time.DateOnly) {
		t.Fatalf("lease is %s %v", s, f)
	}
	if s, _ := status(ended); s != "Expired" {
		t.Fatalf("license is %s", s)
	}
	if s, _ := status(far); s != "Active" {
		t.Fatalf("cleaning is %s", s)
	}

	// The owner gets one reminder, however often the check runs.
	countReminders := func() int {
		var inbox struct{ Notifications []struct{ Kind, Body string } }
		owner.do("GET", "/api/v1/notifications", "", &inbox)
		c := 0
		for _, x := range inbox.Notifications {
			if x.Kind == "reminder" {
				if !strings.Contains(x.Body, wantDeadline) {
					t.Fatalf("reminder body %q", x.Body)
				}
				c++
			}
		}
		return c
	}
	if c := countReminders(); c != 1 {
		t.Fatalf("reminders %d", c)
	}
	if n, err := contracts.Remind(context.Background(), pool, log, today); err != nil || n != 0 {
		t.Fatalf("second run: %d %v", n, err)
	}
	if c := countReminders(); c != 1 {
		t.Fatalf("reminders after second run %d", c)
	}

	// A later end date takes the contract out of the reminder window.
	admin.do("PATCH", "/api/v1/items/"+hosting, `{"fields":{"end_date":"`+date(500)+`"}}`, nil)
	contracts.Remind(context.Background(), pool, log, today)
	if s, _ := status(hosting); s != "Active" {
		t.Fatalf("hosting after new end date is %s", s)
	}

	// Notice deadlines and end dates are on the annual wheel.
	var wheel struct {
		Events []struct{ Kind, Title, Date string }
	}
	admin.do("GET", fmt.Sprintf("/api/v1/wheel?space=AVT&year=%d", today.Year()), "", &wheel)
	kinds := map[string]int{}
	for _, e := range wheel.Events {
		kinds[e.Kind]++
	}
	if kinds["contract_end"] == 0 {
		t.Fatalf("wheel %+v", wheel.Events)
	}
}
