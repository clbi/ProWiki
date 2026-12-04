package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/recurrences"
)

type recurrenceJSON struct {
	ID       string
	Title    string
	RRule    string
	Active   bool
	Upcoming []string
	Recent   []struct {
		DueDate string
		ItemKey *string
		Done    bool
	}
}

func TestRecurrences(t *testing.T) {
	h, pool := newAPIWithPool(t)
	ciso := devLogin(t, h, "ciso@example.com")
	outsider := devLogin(t, h, "outsider@example.com")
	var me struct{ User struct{ ID string } }
	ciso.do("GET", "/api/v1/me", "", &me)
	ciso.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS","type":"management-system"}`, nil)
	now := time.Now().UTC()
	todayS := now.Format(time.DateOnly)

	// Preview a schedule.
	var prev struct {
		RRule string
		Dates []string
	}
	if code := ciso.do("POST", "/api/v1/schedule-preview", `{"rrule":"freq=monthly;interval=3","startDate":"`+todayS+`"}`, &prev); code != 200 ||
		prev.RRule != "FREQ=MONTHLY;INTERVAL=3" || len(prev.Dates) != 6 || prev.Dates[0] != todayS {
		t.Fatalf("preview: %d %+v", code, prev)
	}
	if code := ciso.do("POST", "/api/v1/schedule-preview", `{"rrule":"FREQ=HOURLY","startDate":"`+todayS+`"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("bad preview: %d", code)
	}

	// A monthly review due today creates its first item right away.
	var rec recurrenceJSON
	body := `{"title":"Access review {{month}} {{year}}","type":"task","category":"Reviews","rrule":"FREQ=WEEKLY","startDate":"` + todayS +
		`","leadDays":3,"ownerId":"` + me.User.ID + `","active":true,"description":"Review all admin accounts."}`
	if code := ciso.do("POST", "/api/v1/spaces/ISMS/recurrences", body, &rec); code != http.StatusCreated || rec.Upcoming[0] != todayS {
		t.Fatalf("create: %d %+v", code, rec)
	}
	if code := ciso.do("POST", "/api/v1/spaces/ISMS/recurrences", strings.Replace(body, `"type":"task"`, `"type":"nope"`, 1), nil); code != http.StatusBadRequest {
		t.Fatalf("unknown type: %d", code)
	}
	var list struct {
		Recurrences []recurrenceJSON
		CanEdit     bool
	}
	ciso.do("GET", "/api/v1/spaces/ISMS/recurrences", "", &list)
	if len(list.Recurrences) != 1 || len(list.Recurrences[0].Recent) != 1 || list.Recurrences[0].Recent[0].DueDate != todayS {
		t.Fatalf("list: %+v", list)
	}
	firstKey := *list.Recurrences[0].Recent[0].ItemKey
	var item struct {
		Item struct {
			Title    string
			DueDate  *string
			Assignee *struct{ ID string }
			Labels   []string
		}
	}
	ciso.do("GET", "/api/v1/items/"+firstKey, "", &item)
	if item.Item.Title != "Access review "+now.Format("January 2006") || item.Item.DueDate == nil || *item.Item.DueDate != todayS ||
		item.Item.Assignee == nil || item.Item.Assignee.ID != me.User.ID {
		t.Fatalf("item: %+v", item)
	}
	var run struct{ Created int }
	ciso.do("POST", "/api/v1/recurrences/"+rec.ID+"/run", "", &run)
	if run.Created != 0 {
		t.Fatalf("second run created %d", run.Created)
	}
	// The scheduler creates the next one when it comes within the lead time.
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	next := now.AddDate(0, 0, 5)
	if n, err := recurrences.Generate(context.Background(), pool, log, next); err != nil || n != 1 {
		t.Fatalf("generate: %d %v", n, err)
	}
	if n, _ := recurrences.Generate(context.Background(), pool, log, next); n != 0 {
		t.Fatalf("generate twice: %d", n)
	}

	// Control tests: scheduling creates a test item linked as evidence;
	// closing it with a result updates the control.
	var c struct {
		ID             string
		TestsScheduled bool
		LastTestedAt   *string
		Effectiveness  string
		Links          []struct {
			Kind    string
			ItemKey *string
		}
	}
	if code := ciso.do("POST", "/api/v1/spaces/ISMS/controls", `{"ref":"C-01","title":"Backups","status":"implemented","testFrequencyMonths":6,"scheduleTests":true}`, &c); code != http.StatusCreated ||
		!c.TestsScheduled || len(c.Links) != 1 || c.Links[0].Kind != "evidence" {
		t.Fatalf("control with tests: %d %+v", code, c)
	}
	testKey := *c.Links[0].ItemKey
	var testItem struct {
		Item struct{ TypeKey, Title string }
	}
	ciso.do("GET", "/api/v1/items/"+testKey, "", &testItem)
	if testItem.Item.TypeKey != "control-test" || !strings.HasPrefix(testItem.Item.Title, "Test C-01 Backups") {
		t.Fatalf("test item: %+v", testItem)
	}
	ciso.do("GET", "/api/v1/spaces/ISMS/recurrences", "", &list)
	var testRec string
	for _, r := range list.Recurrences {
		if r.RRule == "FREQ=MONTHLY;INTERVAL=6" {
			testRec = r.ID
		}
	}
	if code := ciso.do("DELETE", "/api/v1/recurrences/"+testRec, "", nil); code != http.StatusBadRequest {
		t.Fatalf("delete control recurrence: %d", code)
	}
	ciso.do("PATCH", "/api/v1/items/"+testKey, `{"fields":{"result":"Fail"}}`, nil)
	for _, s := range []string{"Review", "Closed"} {
		if code := ciso.do("POST", "/api/v1/items/"+testKey+"/transition", `{"status":"`+s+`"}`, nil); code != 200 {
			t.Fatalf("transition %s: %d", s, code)
		}
	}
	drain(t, pool)
	ciso.do("GET", "/api/v1/controls/"+c.ID, "", &c)
	if c.LastTestedAt == nil || *c.LastTestedAt != todayS || c.Effectiveness != "ineffective" {
		t.Fatalf("after test: %+v", c)
	}
	// Turning scheduling off pauses the recurrence.
	ciso.do("PUT", "/api/v1/controls/"+c.ID, `{"ref":"C-01","title":"Backups","status":"implemented","testFrequencyMonths":6,"scheduleTests":false}`, &c)
	if c.TestsScheduled {
		t.Fatalf("tests still scheduled")
	}

	// The wheel shows occurrences and review dates to members only.
	var page struct{ ID string }
	ciso.do("POST", "/api/v1/spaces/ISMS/pages", `{"title":"Security policy"}`, &page)
	review := time.Date(now.Year(), 11, 15, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	ciso.do("PUT", "/api/v1/pages/"+page.ID+"/properties", `{"reviewDate":"`+review+`"}`, nil)
	var wheel struct {
		Year   int
		Events []struct {
			Date, Title, Category, Kind string
			ItemKey                     *string
			Planned, Done               bool
		}
	}
	if code := ciso.do("GET", "/api/v1/wheel", "", &wheel); code != 200 {
		t.Fatalf("wheel status %d", code)
	}
	kinds := map[string]int{}
	for _, e := range wheel.Events {
		kinds[e.Kind]++
		if e.Kind == "recurrence" && e.Date == todayS && e.Category == "Reviews" && (e.Planned || e.ItemKey == nil) {
			t.Fatalf("existing occurrence shown as planned: %+v", e)
		}
	}
	if wheel.Year != now.Year() || kinds["page_review"] != 1 || kinds["recurrence"] < 2 {
		t.Fatalf("wheel: %+v", kinds)
	}
	outsider.do("GET", "/api/v1/wheel", "", &wheel)
	if len(wheel.Events) != 0 {
		t.Fatalf("outsider wheel: %+v", wheel.Events)
	}
	if code := outsider.do("GET", "/api/v1/wheel?space=ISMS", "", nil); code != http.StatusNotFound {
		t.Fatalf("outsider space wheel: %d", code)
	}
}
