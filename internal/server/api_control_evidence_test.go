package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/controls"
)

type evidenceControlJSON struct {
	ID                      string
	EvidenceFrequencyMonths *int
	LastEvidenceAt          *string
	NextEvidenceDue         *string
	EvidenceOverdue         bool
}

// Evidence reminders: a control with an evidence interval is overdue
// without evidence, its owner is reminded once per due date, and attaching
// a file or linking an evidence item starts a new interval.
func TestControlEvidence(t *testing.T) {
	h, pool := newAPIWithPool(t)
	ciso := devLogin(t, h, "ciso@example.com")
	owner := devLogin(t, h, "owner@example.com")
	viewer := devLogin(t, h, "viewer@example.com")
	var om, vm struct{ User struct{ ID string } }
	owner.do("GET", "/api/v1/me", "", &om)
	viewer.do("GET", "/api/v1/me", "", &vm)
	ciso.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS","type":"management-system"}`, nil)
	ciso.do("PUT", "/api/v1/spaces/ISMS/members", `{"principalType":"user","principalId":"`+om.User.ID+`","role":"editor"}`, nil)
	ciso.do("PUT", "/api/v1/spaces/ISMS/members", `{"principalType":"user","principalId":"`+vm.User.ID+`","role":"viewer"}`, nil)

	var c evidenceControlJSON
	if code := ciso.do("POST", "/api/v1/spaces/ISMS/controls", `{"ref":"C-01","title":"Backups","status":"implemented","ownerId":"`+om.User.ID+`","evidenceFrequencyMonths":0}`, nil); code != http.StatusBadRequest {
		t.Fatalf("interval 0: %d", code)
	}
	if code := ciso.do("POST", "/api/v1/spaces/ISMS/controls", `{"ref":"C-01","title":"Backups","status":"implemented","ownerId":"`+om.User.ID+`","evidenceFrequencyMonths":3}`, &c); code != http.StatusCreated ||
		!c.EvidenceOverdue || c.NextEvidenceDue != nil || c.LastEvidenceAt != nil {
		t.Fatalf("create: %d %+v", code, c)
	}
	// A planned control without evidence is not overdue yet.
	var planned evidenceControlJSON
	ciso.do("POST", "/api/v1/spaces/ISMS/controls", `{"ref":"C-02","title":"Logging","status":"planned","ownerId":"`+om.User.ID+`","evidenceFrequencyMonths":12}`, &planned)
	if planned.EvidenceOverdue {
		t.Fatalf("planned control overdue: %+v", planned)
	}

	// The owner is reminded once about missing evidence.
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	today := time.Now().UTC()
	if n, err := controls.RemindEvidence(ctx, pool, log, today); err != nil || n != 1 {
		t.Fatalf("remind: %d %v", n, err)
	}
	if n, _ := controls.RemindEvidence(ctx, pool, log, today); n != 0 {
		t.Fatalf("reminded twice: %d", n)
	}
	var inbox struct {
		Notifications []struct{ Kind, Title, Body, Link string }
	}
	owner.do("GET", "/api/v1/notifications", "", &inbox)
	if len(inbox.Notifications) != 1 || inbox.Notifications[0].Kind != "reminder" || inbox.Notifications[0].Title != "C-01 Backups" ||
		!strings.Contains(inbox.Notifications[0].Body, "no evidence") || inbox.Notifications[0].Link != "/spaces/ISMS/controls?control="+c.ID {
		t.Fatalf("inbox: %+v", inbox)
	}

	// The wheel shows the missing evidence as due today.
	var wheel struct {
		Events []struct{ Date, Kind, Title, Status, ControlID string }
	}
	ciso.do("GET", "/api/v1/wheel?year="+strconv.Itoa(today.Year()), "", &wheel)
	found := false
	for _, e := range wheel.Events {
		if e.Kind == "control_evidence" && e.ControlID == c.ID && e.Date == today.Format(time.DateOnly) {
			found = true
		}
	}
	if !found {
		t.Fatalf("wheel: %+v", wheel.Events)
	}

	// Viewers may list evidence files but not upload; the owner uploads,
	// which starts a new interval.
	if code, _ := viewer.uploadFiles("/api/v1/controls/"+c.ID+"/attachments", map[string]string{"x.txt": "x"}); code != http.StatusForbidden {
		t.Fatalf("viewer upload: %d", code)
	}
	code, list := owner.uploadFiles("/api/v1/controls/"+c.ID+"/attachments", map[string]string{"restore-test.txt": "restored fine"})
	if code != http.StatusCreated || len(list) != 1 {
		t.Fatalf("upload: %d %+v", code, list)
	}
	var files struct{ Attachments []attachmentJSON }
	if code := viewer.do("GET", "/api/v1/controls/"+c.ID+"/attachments", "", &files); code != http.StatusOK || len(files.Attachments) != 1 {
		t.Fatalf("viewer lists: %d %+v", code, files)
	}
	if rec := viewer.download(list[0].URL); rec.Code != http.StatusOK || rec.Body.String() != "restored fine" {
		t.Fatalf("viewer download: %d", rec.Code)
	}
	ciso.do("GET", "/api/v1/controls/"+c.ID, "", &c)
	want := today.AddDate(0, 3, 0).Format(time.DateOnly)
	if c.EvidenceOverdue || c.LastEvidenceAt == nil || *c.LastEvidenceAt != today.Format(time.DateOnly) || c.NextEvidenceDue == nil {
		t.Fatalf("after upload: %+v", c)
	}
	if today.Day() <= 28 && *c.NextEvidenceDue != want {
		t.Fatalf("next due %s, want %s", *c.NextEvidenceDue, want)
	}

	// Close to the due date the owner is reminded again, and once overdue.
	due, _ := time.Parse(time.DateOnly, *c.NextEvidenceDue)
	if n, _ := controls.RemindEvidence(ctx, pool, log, due.AddDate(0, 0, -20)); n != 0 {
		t.Fatalf("reminded too early: %d", n)
	}
	if n, _ := controls.RemindEvidence(ctx, pool, log, due.AddDate(0, 0, -10)); n != 1 {
		t.Fatalf("due soon: %d", n)
	}
	if n, _ := controls.RemindEvidence(ctx, pool, log, due.AddDate(0, 0, 1)); n != 1 {
		t.Fatalf("overdue: %d", n)
	}
	owner.do("GET", "/api/v1/notifications", "", &inbox)
	if len(inbox.Notifications) != 3 || !strings.Contains(inbox.Notifications[0].Body, "was due") || !strings.Contains(inbox.Notifications[1].Body, "in 10 days") {
		t.Fatalf("inbox: %+v", inbox.Notifications)
	}

	// Recording an older date by hand moves the cycle back; linking an
	// evidence item brings it to today again.
	ciso.do("PATCH", "/api/v1/controls/"+c.ID, `{"lastEvidenceAt":"2020-01-01"}`, &c)
	if !c.EvidenceOverdue || c.NextEvidenceDue == nil || *c.NextEvidenceDue != "2020-04-01" {
		t.Fatalf("manual date: %+v", c)
	}
	ciso.do("POST", "/api/v1/spaces/ISMS/items", `{"type":"task","title":"Restore test report"}`, nil)
	if code := owner.do("POST", "/api/v1/controls/"+c.ID+"/links", `{"kind":"evidence","item":"ISMS-1"}`, &c); code != http.StatusOK ||
		c.EvidenceOverdue || c.LastEvidenceAt == nil || *c.LastEvidenceAt != today.Format(time.DateOnly) {
		t.Fatalf("evidence link: %d %+v", code, c)
	}
}

// TestWheelEvidenceDates: the wheel lists the next evidence date and the
// planned ones after it with the same rule as the control's own due date,
// month-end clamping included.
func TestWheelEvidenceDates(t *testing.T) {
	h, pool := newAPIWithPool(t)
	ciso := devLogin(t, h, "ciso@example.com")
	ciso.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"ISMS","type":"management-system"}`, nil)
	var c evidenceControlJSON
	if code := ciso.do("POST", "/api/v1/spaces/ISMS/controls", `{"ref":"C-01","title":"Backups","status":"implemented","evidenceFrequencyMonths":1}`, &c); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE controls SET last_evidence_at = '2028-01-31 12:00Z' WHERE id = $1`, c.ID); err != nil {
		t.Fatal(err)
	}
	var got evidenceControlJSON
	ciso.do("GET", "/api/v1/controls/"+c.ID, "", &got)
	if got.NextEvidenceDue == nil || *got.NextEvidenceDue != "2028-02-29" {
		t.Fatalf("next due: %v", got.NextEvidenceDue)
	}
	var wheel struct {
		Events []struct {
			Date, Kind, Status, ControlID string
			Planned                       bool
		}
	}
	ciso.do("GET", "/api/v1/wheel?year=2028", "", &wheel)
	var dates []string
	for _, e := range wheel.Events {
		if e.Kind == "control_evidence" && e.ControlID == c.ID {
			dates = append(dates, e.Date)
			if (e.Date == "2028-02-29") == e.Planned {
				t.Errorf("%s planned = %v", e.Date, e.Planned)
			}
		}
	}
	if len(dates) != 11 || dates[0] != "2028-02-29" || dates[1] != "2028-03-31" || dates[10] != "2028-12-31" {
		t.Fatalf("evidence dates: %v", dates)
	}
}
