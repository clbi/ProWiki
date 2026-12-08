package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/clbi/prowiki/internal/authz"
)

// CRM tools. The CRM lives in CRM spaces, and every tool works in one of
// them (the space argument, optional when the user reaches only one). A
// user in no CRM space sees none of these tools, someone who is only a
// viewer only the read tools, and the API checks the role in the space
// again on every call.

const crmNote = " CRM data is only for people with CRM access; do not copy it into wiki pages or items unless asked."

var crmTools = inCRMSpaces([]Tool{
	{
		Name:  "crm_pipeline",
		Title: "CRM pipeline",
		CRM:   authz.CRMView,
		Description: "Shows the sales pipeline: the deal stages in order with their win probability, number of open deals and " +
			"open value." + crmNote,
		Schema: object(map[string]any{}),
		Run:    crmPipeline,
	},
	{
		Name:        "crm_list_organizations",
		Title:       "List CRM organizations",
		CRM:         authz.CRMView,
		Description: "Lists or searches customer organizations in the CRM, with owner, number of contacts and open deals." + crmNote,
		Schema:      object(map[string]any{"query": str("Optional words to search names for.")}),
		Run:         crmListOrganizations,
	},
	{
		Name:        "crm_get_organization",
		Title:       "Get CRM organization",
		CRM:         authz.CRMView,
		Description: "Reads a CRM organization with its contacts, deals and open activities. Pass its id or exact name." + crmNote,
		Schema:      object(map[string]any{"organization": str("Organization id or name.")}, "organization"),
		Run:         crmGetOrganization,
	},
	{
		Name:        "crm_list_contacts",
		Title:       "List CRM contacts",
		CRM:         authz.CRMView,
		Description: "Lists or searches CRM contacts (people), optionally at one organization." + crmNote,
		Schema: object(map[string]any{
			"query":        str("Optional words to search names and emails for."),
			"organization": str("Optional organization id or name."),
		}),
		Run: crmListContacts,
	},
	{
		Name:  "crm_list_deals",
		Title: "List CRM deals",
		CRM:   authz.CRMView,
		Description: "Lists deals with stage, value, probability, status, organization, contact, owner, expected close and the next " +
			"planned activity. Filters combine." + crmNote,
		Schema: object(map[string]any{
			"status":       enum("Optional status.", "open", "won", "lost"),
			"stage":        str("Optional stage name or id."),
			"organization": str("Optional organization id or name."),
			"contact":      str("Optional contact id or name."),
			"owner":        str("Optional owner: \"me\", an email address or a name."),
			"query":        str("Optional words to search titles for."),
		}),
		Run: crmListDeals,
	},
	{
		Name:        "crm_get_deal",
		Title:       "Get CRM deal",
		CRM:         authz.CRMView,
		Description: "Reads a deal with notes and all its activities." + crmNote,
		Schema:      object(map[string]any{"id": str("Deal id.")}, "id"),
		Run:         crmGetDeal,
	},
	{
		Name:        "crm_list_activities",
		Title:       "List CRM activities",
		CRM:         authz.CRMView,
		Description: "Lists calls, meetings, emails, tasks and notes, open ones by due date first. Filters combine." + crmNote,
		Schema: object(map[string]any{
			"deal":         str("Optional deal id."),
			"contact":      str("Optional contact id or name."),
			"organization": str("Optional organization id or name."),
			"owner":        str("Optional owner: \"me\", an email address or a name."),
			"openOnly":     boolean("Only activities that are not done."),
		}),
		Run: crmListActivities,
	},
	{
		Name:  "crm_save_organization",
		Title: "Create or update CRM organization",
		CRM:   authz.CRMEdit,
		Write: true,
		Description: "Creates an organization, or changes one when id is given. Only the fields you pass change; an empty string " +
			"clears a field.",
		Schema: object(map[string]any{
			"id":      str("Organization id, to update one."),
			"name":    str("Name (required when creating)."),
			"website": str("Website."),
			"phone":   str("Phone."),
			"address": str("Address."),
			"notes":   str("Notes."),
			"owner":   str("Owner with CRM access: \"me\", an email address or a name; empty clears."),
		}),
		Run: crmSaveOrganization,
	},
	{
		Name:  "crm_save_contact",
		Title: "Create or update CRM contact",
		CRM:   authz.CRMEdit,
		Write: true,
		Description: "Creates a contact, or changes one when id is given. Only the fields you pass change; an empty string clears " +
			"a field.",
		Schema: object(map[string]any{
			"id":           str("Contact id, to update one."),
			"name":         str("Name (required when creating)."),
			"email":        str("Email address."),
			"phone":        str("Phone."),
			"jobTitle":     str("Job title."),
			"notes":        str("Notes."),
			"organization": str("Organization id or name; empty clears."),
			"owner":        str("Owner with CRM access: \"me\", an email address or a name; empty clears."),
		}),
		Run: crmSaveContact,
	},
	{
		Name:  "crm_save_deal",
		Title: "Create or update CRM deal",
		CRM:   authz.CRMEdit,
		Write: true,
		Description: "Creates a deal, or changes one when id is given: move it to another stage, mark it won or lost, change " +
			"value or expected close. Only the fields you pass change; an empty string clears a field.",
		Schema: object(map[string]any{
			"id":            str("Deal id, to update one."),
			"title":         str("Title (required when creating)."),
			"value":         number("Value."),
			"currency":      str("Three-letter currency code, such as SEK or EUR (default SEK)."),
			"stage":         str("Stage name or id (default the first stage)."),
			"status":        enum("Status.", "open", "won", "lost"),
			"lostReason":    str("Why the deal was lost."),
			"organization":  str("Organization id or name; empty clears."),
			"contact":       str("Contact id or name; empty clears."),
			"owner":         str("Owner with CRM access: \"me\", an email address or a name; empty clears."),
			"expectedClose": str("Expected close date, YYYY-MM-DD; empty clears."),
			"notes":         str("Notes."),
		}),
		Run: crmSaveDeal,
	},
	{
		Name:  "crm_save_activity",
		Title: "Log or plan CRM activity",
		CRM:   authz.CRMEdit,
		Write: true,
		Description: "Logs or plans a call, meeting, email, task or note on a deal, contact or organization, or changes one when " +
			"id is given (for example done: true). Notes are logged as done.",
		Schema: object(map[string]any{
			"id":           str("Activity id, to update one."),
			"kind":         enum("Kind (default task).", "call", "meeting", "email", "task", "note"),
			"subject":      str("Subject (required when creating)."),
			"notes":        str("Notes."),
			"due":          str("When: YYYY-MM-DD or an RFC 3339 time; empty clears."),
			"done":         boolean("Whether it is done."),
			"deal":         str("Deal id."),
			"contact":      str("Contact id or name."),
			"organization": str("Organization id or name."),
			"owner":        str("Owner with CRM access: \"me\", an email address or a name; empty clears."),
		}),
		Run: crmSaveActivity,
	},
})

// inCRMSpaces gives every CRM tool the space argument.
func inCRMSpaces(list []Tool) []Tool {
	for i := range list {
		t := &list[i]
		t.Schema["properties"].(map[string]any)["space"] = str("Key of the CRM space, such as SALES. Optional when you are in only one CRM space.")
		t.Run = inCRMSpace(t.Run)
	}
	return list
}

// inCRMSpace resolves the space argument to a CRM space before run, and
// points env's CRM calls at it.
func inCRMSpace(run func(ctx context.Context, env Env, args json.RawMessage) (any, error)) func(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	return func(ctx context.Context, env Env, args json.RawMessage) (any, error) {
		var a struct{ Space string }
		if err := decode(args, &a); err != nil {
			return nil, err
		}
		key, err := crmSpace(ctx, env, a.Space)
		if err != nil {
			return nil, err
		}
		env.crmBase = "/spaces/" + esc(key) + "/crm"
		return run(ctx, env, args)
	}
}

// crmSpace returns the key of the CRM space to work in: the one named, or
// the only CRM space the user reaches.
func crmSpace(ctx context.Context, env Env, key string) (string, error) {
	var out struct {
		Spaces []struct{ Key, Type string } `json:"spaces"`
	}
	if err := env.call(ctx, http.MethodGet, "/spaces", nil, &out); err != nil {
		return "", err
	}
	var keys []string
	for _, s := range out.Spaces {
		if s.Type != authz.CRMSpaceType {
			continue
		}
		if key != "" && strings.EqualFold(s.Key, strings.TrimSpace(key)) {
			return s.Key, nil
		}
		keys = append(keys, s.Key)
	}
	switch {
	case key != "" && len(keys) == 0:
		return "", argErr("%q is not a CRM space you can reach", key)
	case key != "":
		return "", argErr("%q is not a CRM space you can reach; CRM spaces are %s", key, strings.Join(keys, ", "))
	case len(keys) == 0:
		return "", argErr("you are not a member of any CRM space")
	case len(keys) > 1:
		return "", argErr("you are in several CRM spaces (%s); pass space", strings.Join(keys, ", "))
	}
	return keys[0], nil
}

func crmPipeline(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var out struct {
		Stages []map[string]any `json:"stages"`
	}
	if err := env.call(ctx, http.MethodGet, env.crmBase+"/stages", nil, &out); err != nil {
		return nil, err
	}
	return map[string]any{"stages": out.Stages}, nil
}

func crmList(ctx context.Context, env Env, path, field string, v url.Values) ([]map[string]any, error) {
	if len(v) > 0 {
		path += "?" + v.Encode()
	}
	var out map[string][]map[string]any
	if err := env.call(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	list := out[field]
	if list == nil {
		list = []map[string]any{}
	}
	return prune(list), nil
}

// crmRef resolves an id or exact name of an organization or contact to an id.
func crmRef(ctx context.Context, env Env, kind, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || isID(value) {
		return value, nil
	}
	path, field := env.crmBase+"/organizations", "organizations"
	if kind == "contact" {
		path, field = env.crmBase+"/contacts", "contacts"
	}
	list, err := crmList(ctx, env, path, field, url.Values{"q": {value}})
	if err != nil {
		return "", err
	}
	var hits []string
	for _, r := range list {
		name, _ := r["name"].(string)
		email, _ := r["email"].(string)
		if strings.EqualFold(name, value) || (email != "" && strings.EqualFold(email, value)) {
			hits = append(hits, r["id"].(string))
		}
	}
	if len(hits) == 0 && len(list) == 1 {
		return list[0]["id"].(string), nil
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return "", argErr("no %s matches %q", kind, value)
	}
	return "", argErr("%q matches %d %ss; use the id", value, len(hits), kind)
}

func crmStage(ctx context.Context, env Env, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || isID(value) {
		return value, nil
	}
	var out struct {
		Stages []struct{ ID, Name string } `json:"stages"`
	}
	if err := env.call(ctx, http.MethodGet, env.crmBase+"/stages", nil, &out); err != nil {
		return "", err
	}
	names := []string{}
	for _, s := range out.Stages {
		if strings.EqualFold(s.Name, value) {
			return s.ID, nil
		}
		names = append(names, s.Name)
	}
	return "", argErr("no stage %q; stages are %s", value, strings.Join(names, ", "))
}

// crmUser resolves "me", an email address or a name to a user with CRM
// access. An empty string stays empty, which clears an owner.
func crmUser(ctx context.Context, env Env, who string) (string, error) {
	who = strings.TrimSpace(who)
	if who == "" || isID(who) {
		return who, nil
	}
	if strings.EqualFold(who, "me") {
		return resolveUser(ctx, env, who)
	}
	var out struct {
		Users []struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
			Email       string `json:"email"`
		} `json:"users"`
	}
	if err := env.call(ctx, http.MethodGet, env.crmBase+"/users", nil, &out); err != nil {
		return "", err
	}
	var hits []string
	for _, u := range out.Users {
		if strings.EqualFold(u.Email, who) || strings.EqualFold(u.DisplayName, who) {
			hits = append(hits, u.ID)
		}
	}
	if len(hits) == 1 {
		return hits[0], nil
	}
	if len(hits) == 0 {
		return "", argErr("no user with CRM access matches %q", who)
	}
	return "", argErr("%q matches %d users; use an email address", who, len(hits))
}

func crmListOrganizations(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ Query string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	v := url.Values{}
	if a.Query != "" {
		v.Set("q", a.Query)
	}
	list, err := crmList(ctx, env, env.crmBase+"/organizations", "organizations", v)
	if err != nil {
		return nil, err
	}
	return map[string]any{"organizations": list}, nil
}

func crmGetOrganization(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ Organization string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("organization", a.Organization); err != nil {
		return nil, err
	}
	id, err := crmRef(ctx, env, "organization", a.Organization)
	if err != nil {
		return nil, err
	}
	var org map[string]any
	if err := env.call(ctx, http.MethodGet, env.crmBase+"/organizations/"+esc(id), nil, &org); err != nil {
		return nil, err
	}
	by := url.Values{"organization": {id}}
	if org["contacts"], err = crmList(ctx, env, env.crmBase+"/contacts", "contacts", by); err != nil {
		return nil, err
	}
	if org["deals"], err = crmList(ctx, env, env.crmBase+"/deals", "deals", by); err != nil {
		return nil, err
	}
	by.Set("open", "true")
	if org["openActivities"], err = crmList(ctx, env, env.crmBase+"/activities", "activities", by); err != nil {
		return nil, err
	}
	return prune(org), nil
}

func crmListContacts(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ Query, Organization string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	v := url.Values{}
	if a.Query != "" {
		v.Set("q", a.Query)
	}
	if a.Organization != "" {
		id, err := crmRef(ctx, env, "organization", a.Organization)
		if err != nil {
			return nil, err
		}
		v.Set("organization", id)
	}
	list, err := crmList(ctx, env, env.crmBase+"/contacts", "contacts", v)
	if err != nil {
		return nil, err
	}
	return map[string]any{"contacts": list}, nil
}

func crmListDeals(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ Status, Stage, Organization, Contact, Owner, Query string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	v := url.Values{}
	if a.Status != "" {
		v.Set("status", a.Status)
	}
	if a.Query != "" {
		v.Set("q", a.Query)
	}
	resolved, err := crmFilters(ctx, env, a.Stage, a.Organization, a.Contact, a.Owner)
	if err != nil {
		return nil, err
	}
	for k, val := range resolved {
		v.Set(k, val)
	}
	list, err := crmList(ctx, env, env.crmBase+"/deals", "deals", v)
	if err != nil {
		return nil, err
	}
	return map[string]any{"deals": list}, nil
}

// crmFilters resolves names in list filters to ids.
func crmFilters(ctx context.Context, env Env, stage, organization, contact, owner string) (map[string]string, error) {
	out := map[string]string{}
	var err error
	if stage != "" {
		if out["stage"], err = crmStage(ctx, env, stage); err != nil {
			return nil, err
		}
	}
	if organization != "" {
		if out["organization"], err = crmRef(ctx, env, "organization", organization); err != nil {
			return nil, err
		}
	}
	if contact != "" {
		if out["contact"], err = crmRef(ctx, env, "contact", contact); err != nil {
			return nil, err
		}
	}
	if owner != "" {
		if strings.EqualFold(strings.TrimSpace(owner), "me") {
			out["owner"] = "me"
		} else if out["owner"], err = crmUser(ctx, env, owner); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func crmGetDeal(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct{ ID string }
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	var deal map[string]any
	if err := env.call(ctx, http.MethodGet, env.crmBase+"/deals/"+esc(a.ID), nil, &deal); err != nil {
		return nil, err
	}
	acts, err := crmList(ctx, env, env.crmBase+"/activities", "activities", url.Values{"deal": {a.ID}})
	if err != nil {
		return nil, err
	}
	deal["activities"] = acts
	return prune(deal), nil
}

func crmListActivities(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		Deal, Contact, Organization, Owner string
		OpenOnly                           bool
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	v := url.Values{}
	if a.Deal != "" {
		v.Set("deal", strings.TrimSpace(a.Deal))
	}
	if a.OpenOnly {
		v.Set("open", "true")
	}
	resolved, err := crmFilters(ctx, env, "", a.Organization, a.Contact, a.Owner)
	if err != nil {
		return nil, err
	}
	for k, val := range resolved {
		v.Set(k, val)
	}
	list, err := crmList(ctx, env, env.crmBase+"/activities", "activities", v)
	if err != nil {
		return nil, err
	}
	return map[string]any{"activities": list}, nil
}

// crmSave creates (POST) or updates (PATCH) a CRM record.
func crmSave(ctx context.Context, env Env, collection, id string, body map[string]any) (any, error) {
	method, path := http.MethodPost, env.crmBase+"/"+collection
	if strings.TrimSpace(id) != "" {
		method, path = http.MethodPatch, path+"/"+esc(id)
	}
	var out map[string]any
	if err := env.call(ctx, method, path, body, &out); err != nil {
		return nil, err
	}
	return prune(out), nil
}

// setStrings copies the given optional strings into body.
func setStrings(body map[string]any, fields map[string]*string) {
	for k, v := range fields {
		if v != nil {
			body[k] = *v
		}
	}
}

// setRef resolves an optional reference with resolve and stores its id.
func setRef(body map[string]any, key string, v *string, resolve func(string) (string, error)) error {
	if v == nil {
		return nil
	}
	id, err := resolve(*v)
	if err != nil {
		return err
	}
	body[key] = id
	return nil
}

func crmSaveOrganization(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		ID                                          string
		Name, Website, Phone, Address, Notes, Owner *string
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.ID == "" && strings.TrimSpace(deref(a.Name)) == "" {
		return nil, argErr("name is required when creating an organization")
	}
	body := map[string]any{}
	setStrings(body, map[string]*string{"name": a.Name, "website": a.Website, "phone": a.Phone, "address": a.Address, "notes": a.Notes})
	if err := setRef(body, "ownerId", a.Owner, func(s string) (string, error) { return crmUser(ctx, env, s) }); err != nil {
		return nil, err
	}
	return crmSave(ctx, env, "organizations", a.ID, body)
}

func crmSaveContact(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		ID                                                       string
		Name, Email, Phone, JobTitle, Notes, Organization, Owner *string
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.ID == "" && strings.TrimSpace(deref(a.Name)) == "" {
		return nil, argErr("name is required when creating a contact")
	}
	body := map[string]any{}
	setStrings(body, map[string]*string{"name": a.Name, "email": a.Email, "phone": a.Phone, "jobTitle": a.JobTitle, "notes": a.Notes})
	if err := setRef(body, "organizationId", a.Organization, func(s string) (string, error) { return crmRef(ctx, env, "organization", s) }); err != nil {
		return nil, err
	}
	if err := setRef(body, "ownerId", a.Owner, func(s string) (string, error) { return crmUser(ctx, env, s) }); err != nil {
		return nil, err
	}
	return crmSave(ctx, env, "contacts", a.ID, body)
}

func crmSaveDeal(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		ID                                                                string
		Title, Currency, Stage, Status, LostReason, Organization, Contact *string
		Owner, ExpectedClose, Notes                                       *string
		Value                                                             *float64
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.ID == "" && strings.TrimSpace(deref(a.Title)) == "" {
		return nil, argErr("title is required when creating a deal")
	}
	body := map[string]any{}
	setStrings(body, map[string]*string{"title": a.Title, "currency": a.Currency, "status": a.Status, "lostReason": a.LostReason,
		"expectedClose": a.ExpectedClose, "notes": a.Notes})
	if a.Value != nil {
		body["value"] = *a.Value
	}
	if a.Stage != nil && strings.TrimSpace(*a.Stage) != "" {
		id, err := crmStage(ctx, env, *a.Stage)
		if err != nil {
			return nil, err
		}
		body["stageId"] = id
	}
	if err := setRef(body, "organizationId", a.Organization, func(s string) (string, error) { return crmRef(ctx, env, "organization", s) }); err != nil {
		return nil, err
	}
	if err := setRef(body, "contactId", a.Contact, func(s string) (string, error) { return crmRef(ctx, env, "contact", s) }); err != nil {
		return nil, err
	}
	if err := setRef(body, "ownerId", a.Owner, func(s string) (string, error) { return crmUser(ctx, env, s) }); err != nil {
		return nil, err
	}
	return crmSave(ctx, env, "deals", a.ID, body)
}

func crmSaveActivity(ctx context.Context, env Env, args json.RawMessage) (any, error) {
	var a struct {
		ID                                                            string
		Kind, Subject, Notes, Due, Deal, Contact, Organization, Owner *string
		Done                                                          *bool
	}
	if err := decode(args, &a); err != nil {
		return nil, err
	}
	if a.ID == "" && strings.TrimSpace(deref(a.Subject)) == "" {
		return nil, argErr("subject is required when creating an activity")
	}
	body := map[string]any{}
	setStrings(body, map[string]*string{"kind": a.Kind, "subject": a.Subject, "notes": a.Notes, "dealId": a.Deal})
	if a.Done != nil {
		body["done"] = *a.Done
	}
	if a.Due != nil {
		due := strings.TrimSpace(*a.Due)
		switch {
		case due == "":
			body["clearDue"] = true
		default:
			t, err := parseDue(due)
			if err != nil {
				return nil, err
			}
			body["dueAt"] = t
		}
	}
	if err := setRef(body, "organizationId", a.Organization, func(s string) (string, error) { return crmRef(ctx, env, "organization", s) }); err != nil {
		return nil, err
	}
	if err := setRef(body, "contactId", a.Contact, func(s string) (string, error) { return crmRef(ctx, env, "contact", s) }); err != nil {
		return nil, err
	}
	if err := setRef(body, "ownerId", a.Owner, func(s string) (string, error) { return crmUser(ctx, env, s) }); err != nil {
		return nil, err
	}
	return crmSave(ctx, env, "activities", a.ID, body)
}

// parseDue reads a date (taken as 09:00 UTC) or an RFC 3339 time.
func parseDue(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if d, err := time.Parse(time.DateOnly, s); err == nil {
		return d.Add(9 * time.Hour), nil
	}
	return time.Time{}, argErr("due must be YYYY-MM-DD or an RFC 3339 time")
}
