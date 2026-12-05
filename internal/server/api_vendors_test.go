package server

import (
	"net/http"
	"testing"
	"time"
)

func TestVendorSpace(t *testing.T) {
	h := newAPI(t)
	u := devLogin(t, h, "procurement@example.com")
	var me struct{ User struct{ ID string } }
	u.do("GET", "/api/v1/me", "", &me)
	var e map[string]any
	if code := u.do("POST", "/api/v1/spaces", `{"key":"VEN","name":"Vendors","type":"vendors"}`, &e); code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, e)
	}
	var types struct{ ItemTypes []struct{ Key string } }
	u.do("GET", "/api/v1/spaces/VEN/item-types", "", &types)
	keys := map[string]bool{}
	for _, ty := range types.ItemTypes {
		keys[ty.Key] = true
	}
	for _, k := range []string{"task", "risk", "vendor", "assessment", "offboarding"} {
		if !keys[k] {
			t.Fatalf("missing type %s: %+v", k, types)
		}
	}
	var tree struct{ Pages []struct{ Title string } }
	u.do("GET", "/api/v1/spaces/VEN/pages", "", &tree)
	if len(tree.Pages) < 15 || tree.Pages[0].Title != "Vendor management" {
		t.Fatalf("pages: %d %+v", len(tree.Pages), tree.Pages)
	}
	var recs struct{ Recurrences []struct{ Title string } }
	if u.do("GET", "/api/v1/spaces/VEN/recurrences", "", &recs); len(recs.Recurrences) != 4 {
		t.Fatalf("recurrences: %+v", recs)
	}

	// A vendor can be quick-created, but approving it needs criticality,
	// owner and an assessment date.
	var v struct{ Key string }
	if code := u.do("POST", "/api/v1/spaces/VEN/items", `{"type":"vendor","title":"Acme Cloud"}`, &v); code != http.StatusCreated {
		t.Fatalf("quick-create vendor: %d", code)
	}
	if code := u.do("POST", "/api/v1/items/"+v.Key+"/transition", `{"status":"Active"}`, nil); code == 200 {
		t.Fatal("approved without criticality")
	}
	today := time.Now().Format(time.DateOnly)
	fields := `{"fields":{"services":"Hosting","criticality":"Critical","vendor_owner":"` + me.User.ID + `","last_assessed":"` + today +
		`","ict_service":true,"critical_function":true,"personal_data":true,"data_processed":["Personal data","Customer data"]}}`
	if code := u.do("PATCH", "/api/v1/items/"+v.Key, fields, &e); code != 200 {
		t.Fatalf("fill in vendor: %d %v", code, e)
	}
	if code := u.do("POST", "/api/v1/items/"+v.Key+"/transition", `{"status":"Active"}`, &e); code != 200 {
		t.Fatalf("approve: %d %v", code, e)
	}
	// A processor gets a task to sign a data processing agreement.
	var tasks struct{ Items []struct{ Title string } }
	if u.do("GET", "/api/v1/spaces/VEN/items?q=type+%3D+task", "", &tasks); len(tasks.Items) != 1 || tasks.Items[0].Title != "Data processing agreement: Acme Cloud" {
		t.Fatalf("dpa task: %+v", tasks)
	}
	// The DORA register view finds it.
	var dora struct{ Items []struct{ Key string } }
	if u.do("GET", "/api/v1/spaces/VEN/items?q=type+%3D+vendor+AND+ict_service+%3D+true+AND+critical_function+%3D+true", "", &dora); len(dora.Items) != 1 {
		t.Fatalf("dora view: %+v", dora)
	}
	// A vendor risk links to the vendor and shows in the risk register.
	var risk struct{ Key string }
	if code := u.do("POST", "/api/v1/spaces/VEN/items", `{"type":"risk","title":"Acme outage stops sales"}`, &risk); code != http.StatusCreated {
		t.Fatalf("risk: %d", code)
	}
	if code := u.do("POST", "/api/v1/items/"+risk.Key+"/links", `{"type":"relates_to","target":"`+v.Key+`"}`, &e); code >= 300 {
		t.Fatalf("link risk: %d %v", code, e)
	}
	// Offboarding cannot complete before access, data and contract are handled.
	var off struct{ Key string }
	if code := u.do("POST", "/api/v1/spaces/VEN/items", `{"type":"offboarding","title":"Offboard Acme","parent":"`+v.Key+`"}`, &off); code != http.StatusCreated {
		t.Fatalf("offboarding: %d", code)
	}
	u.do("POST", "/api/v1/items/"+off.Key+"/transition", `{"status":"In progress"}`, nil)
	if code := u.do("POST", "/api/v1/items/"+off.Key+"/transition", `{"status":"Completed"}`, nil); code == 200 {
		t.Fatal("offboarding completed with access left")
	}
	u.do("PATCH", "/api/v1/items/"+off.Key, `{"fields":{"access_revoked":true,"data_returned":true,"contract_terminated":true}}`, nil)
	if code := u.do("POST", "/api/v1/items/"+off.Key+"/transition", `{"status":"Completed"}`, &e); code != 200 {
		t.Fatalf("complete offboarding: %d %v", code, e)
	}
}
