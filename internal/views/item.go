// Package views assembles what a person sees when they open an item or a
// page: the record itself plus everything around it (workflow moves, links,
// risk, controls, approval) filtered to what the person may see. The REST
// API and the assistant/MCP tools share it, so both show the same thing.
package views

import (
	"context"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/controls"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/risks"
	"github.com/clbi/prowiki/internal/support"
)

// NextStatus is a status the item can move to from its current one.
type NextStatus struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Label    string `json:"label"`
}

// ItemView is an item as its page shows it.
type ItemView struct {
	Item        items.Item     `json:"item"`
	Type        items.ItemType `json:"type"`
	Statuses    []items.Status `json:"statuses"`
	Transitions []NextStatus   `json:"transitions"`
	Children    []items.Item   `json:"children"`
	Links       []items.Link   `json:"links"`
	CanEdit     bool           `json:"canEdit"`
	MyRole      authz.Role     `json:"myRole"`
	// Users referred to by user-type custom fields, by id.
	FieldUsers map[string]*items.UserRef `json:"fieldUsers"`
	// Links to GitLab branches, merge requests, commits and pipelines.
	ExternalLinks []items.ExternalLink `json:"externalLinks"`
	// Whether the caller watches the item, and how many users do.
	Watching bool `json:"watching"`
	Watchers int  `json:"watchers"`
	// Risk assessment, for items of risk types.
	Risk *risks.View `json:"risk,omitempty"`
	// Controls linked to the item (mitigating a risk, or with the item as evidence).
	Controls []controls.ControlRef `json:"controls"`
	// Restricted is set when the item or its type is limited to some users and groups.
	Restricted bool `json:"restricted"`
	// Support is set for support tickets: the item shows its email conversation.
	Support bool `json:"support"`
}

// Item is the view of item id, which p has opened (items.As(p).Open)
// with role in its space. Linked and child items, controls in other
// spaces and restricted fields p may not see are left out.
func Item(ctx context.Context, db identity.DB, p auth.Principal, id string, role authz.Role) (ItemView, error) {
	var v ItemView
	it, err := items.Get(ctx, db, id)
	if err != nil {
		return v, err
	}
	typ, err := items.GetType(ctx, db, it.SpaceID, it.TypeID)
	if err != nil {
		return v, err
	}
	wf, err := items.GetWorkflow(ctx, db, typ.WorkflowID)
	if err != nil {
		return v, err
	}
	next := []NextStatus{}
	for _, s := range wf.Statuses {
		if s.ID == it.StatusID {
			continue
		}
		if t, ok := wf.Allowed(it.StatusName, s.Name); ok {
			label := t.Name
			if label == "" {
				label = s.Name
			}
			next = append(next, NextStatus{ID: s.ID, Name: s.Name, Category: s.Category, Label: label})
		}
	}
	caller := items.As(p)
	childFilter, childArgs := caller.Visible(items.Scope{ArgOffset: 1, IncludeArchived: true})
	children, err := items.Children(ctx, db, it.ID, childFilter, childArgs)
	if err != nil {
		return v, err
	}
	filter, args := caller.Visible(items.Scope{Item: "o", ArgOffset: 1, IncludeArchived: true})
	links, err := items.Links(ctx, db, it.ID, filter, args)
	if err != nil {
		return v, err
	}
	external, err := items.ExternalLinks(ctx, db, it.ID)
	if err != nil {
		return v, err
	}
	watching, watchers, err := items.Watching(ctx, db, it, p.User.ID)
	if err != nil {
		return v, err
	}
	var risk *risks.View
	if typ.Risk {
		m, err := risks.GetMatrix(ctx, db)
		if err != nil {
			return v, err
		}
		rk, err := risks.Get(ctx, db, m, it.ID)
		if err != nil {
			return v, err
		}
		rv := risks.ViewOf(p, role, m, rk)
		risk = &rv
	}
	ctrlFilter, ctrlArgs := authz.SpaceFilter(p, "s", 0)
	linkedControls, err := controls.ForItem(ctx, db, it.ID, ctrlFilter, ctrlArgs)
	if err != nil {
		return v, err
	}
	hidden, err := caller.Hidden(ctx, db)
	if err != nil {
		return v, err
	}
	var restricted bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM item_restrictions WHERE item_id = $1 OR type_id = $2)`, it.ID, it.TypeID).Scan(&restricted); err != nil {
		return v, err
	}
	isSupport, err := support.IsSupportItem(ctx, db, it)
	if err != nil {
		return v, err
	}
	one := []items.Item{it}
	if err := caller.Redact(ctx, db, one); err != nil {
		return v, err
	}
	it = one[0]
	if err := caller.Redact(ctx, db, children); err != nil {
		return v, err
	}
	if keys := hidden[typ.ID]; len(keys) > 0 {
		defs := []items.FieldDef{}
		for _, f := range typ.Fields {
			if !keys[f.Key] {
				defs = append(defs, f)
			}
		}
		typ.Fields = defs
	}
	fieldUsers, err := items.FieldUsers(ctx, db, typ, it)
	if err != nil {
		return v, err
	}
	return ItemView{
		Watching: watching, Watchers: watchers, Risk: risk, Controls: nonNil(linkedControls), Restricted: restricted, Support: isSupport,
		Item: it, Type: typ, Statuses: wf.Statuses, Transitions: next,
		Children: nonNil(children), Links: nonNil(links),
		CanEdit: role.Allows(authz.EditContent), MyRole: role, FieldUsers: fieldUsers, ExternalLinks: nonNil(external),
	}, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
