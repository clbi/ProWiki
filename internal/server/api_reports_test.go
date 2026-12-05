package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestReports(t *testing.T) {
	h := newAPI(t)
	admin := devLogin(t, h, "admin@example.com") // global admin
	ciso := devLogin(t, h, "ciso@example.com")   // creates the ISMS space, so its admin
	sec := devLogin(t, h, "sec@example.com")     // in the security group, ISMS editor
	emp := devLogin(t, h, "emp@example.com")     // any employee, no access to ISMS
	guest := devLogin(t, h, "guest@example.com")
	id := func(c *apiClient) string {
		var me struct{ User struct{ ID string } }
		c.do("GET", "/api/v1/me", "", &me)
		return me.User.ID
	}
	secID, guestID := id(sec), id(guest)
	admin.do("PATCH", "/api/v1/admin/users/"+guestID, `{"globalRole":"guest"}`, nil)

	if code := ciso.do("POST", "/api/v1/spaces", `{"key":"ISMS","name":"Security","type":"management-system","template":"isms"}`, nil); code != http.StatusCreated {
		t.Fatalf("create ISMS: %d", code)
	}
	ciso.do("PUT", "/api/v1/spaces/ISMS/members", `{"principalType":"user","principalId":"`+secID+`","role":"editor"}`, nil)

	var forms struct {
		Forms []struct {
			SpaceKey, TypeKey string
			Fields            []struct{ Key string }
		}
	}
	if code := emp.do("GET", "/api/v1/reports/forms", "", &forms); code != 200 || len(forms.Forms) != 1 || forms.Forms[0].TypeKey != "incident" {
		t.Fatalf("forms: %d %+v", code, forms)
	}
	var keys []string
	for _, f := range forms.Forms[0].Fields {
		keys = append(keys, f.Key)
	}
	if strings.Join(keys, ",") != "incident_type,severity,detected_on,affected_assets,personal_data" {
		t.Fatalf("form fields: %v", keys)
	}
	if code := guest.do("GET", "/api/v1/reports/forms", "", nil); code != http.StatusForbidden {
		t.Fatalf("guest forms: %d", code)
	}

	// Fields outside the form, and types that are not reportable, are refused.
	if code := emp.do("POST", "/api/v1/reports", `{"spaceKey":"ISMS","type":"incident","title":"x","fields":{"lessons_learned":"none"}}`, nil); code != http.StatusBadRequest {
		t.Fatalf("lessons learned on report: %d", code)
	}
	if code := emp.do("POST", "/api/v1/reports", `{"spaceKey":"ISMS","type":"asset","title":"x"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("asset report: %d", code)
	}
	if code := guest.do("POST", "/api/v1/reports", `{"spaceKey":"ISMS","type":"incident","title":"x"}`, nil); code != http.StatusForbidden {
		t.Fatalf("guest report: %d", code)
	}

	// Without a notify group, the space admins are told.
	var rep struct{ Key, StatusName, SpaceName string }
	body := `{"spaceKey":"isms","type":"incident","title":"Phishing mail with invoice link","description":"Got it at 9.\n\nClicked the link.","fields":{"incident_type":"Phishing","severity":"High"}}`
	if code := emp.do("POST", "/api/v1/reports", body, &rep); code != http.StatusCreated || rep.StatusName != "Reported" || rep.SpaceName != "Security" {
		t.Fatalf("report: %d %+v", code, rep)
	}
	if code := emp.do("GET", "/api/v1/items/"+rep.Key, "", nil); code != http.StatusNotFound {
		t.Fatalf("reporter opened the item: %d", code)
	}
	var inbox struct {
		Notifications []struct{ Kind, Title, Body string }
	}
	ciso.do("GET", "/api/v1/notifications", "", &inbox)
	if len(inbox.Notifications) != 1 || !strings.HasSuffix(inbox.Notifications[0].Body, "reported it") || !strings.HasPrefix(inbox.Notifications[0].Title, rep.Key) {
		t.Fatalf("ciso inbox: %+v", inbox)
	}
	sec.do("GET", "/api/v1/notifications", "", &inbox)
	if len(inbox.Notifications) != 0 {
		t.Fatalf("sec told without group: %+v", inbox)
	}
	var item struct {
		Item struct {
			Description map[string]any
			Fields      map[string]any
			Reporter    struct{ Email string }
		}
		Watching bool
	}
	ciso.do("GET", "/api/v1/items/"+rep.Key, "", &item)
	if item.Item.Reporter.Email != "emp@example.com" || item.Item.Fields["severity"] != "High" || item.Item.Description == nil || !item.Watching {
		t.Fatalf("item: %+v", item)
	}

	// With a notify group, its members are told instead.
	var g struct{ ID string }
	admin.do("POST", "/api/v1/groups", `{"name":"Security team"}`, &g)
	admin.do("POST", "/api/v1/groups/"+g.ID+"/members", `{"userId":"`+secID+`"}`, nil)
	var types struct {
		ItemTypes []map[string]any
	}
	ciso.do("GET", "/api/v1/spaces/ISMS/item-types", "", &types)
	var incident map[string]any
	for _, ty := range types.ItemTypes {
		if ty["key"] == "incident" {
			incident = ty
		}
	}
	if incident["reporting"] != true || incident["notifyGroupId"] != nil {
		t.Fatalf("incident type: %+v", incident)
	}
	incident["notifyGroupId"] = g.ID
	if code := ciso.do("PUT", "/api/v1/spaces/ISMS/item-types/incident", mustJSON(t, incident), nil); code != 200 {
		t.Fatalf("set notify group: %d", code)
	}
	emp.do("POST", "/api/v1/reports", `{"spaceKey":"ISMS","type":"incident","title":"Lost laptop"}`, &rep)
	sec.do("GET", "/api/v1/notifications", "", &inbox)
	if len(inbox.Notifications) != 1 || !strings.Contains(inbox.Notifications[0].Title, "Lost laptop") {
		t.Fatalf("sec inbox: %+v", inbox)
	}

	var mine struct {
		Reports []struct{ Key, Title, StatusCategory string }
	}
	if code := emp.do("GET", "/api/v1/reports", "", &mine); code != 200 || len(mine.Reports) != 2 || mine.Reports[0].Title != "Lost laptop" || mine.Reports[0].StatusCategory != "todo" {
		t.Fatalf("my reports: %d %+v", code, mine)
	}
	ciso.do("GET", "/api/v1/reports", "", &mine)
	if len(mine.Reports) != 0 {
		t.Fatalf("ciso reports: %+v", mine)
	}
}
