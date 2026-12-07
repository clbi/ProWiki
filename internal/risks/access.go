package risks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/clbi/prowiki/internal/auth"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
)

// View is a risk with what the caller may do with it.
type View struct {
	Risk
	CanDecide  bool `json:"canDecide"`
	NeedsAdmin bool `json:"needsAdmin"`
}

// Opened is a risk item the caller may see, with the risk matrix. Changes
// go through its methods, which apply the caller's rules (ADR 0004).
type Opened struct {
	items.Opened
	Matrix Matrix
	p      auth.Principal
}

// Open finds the risk on an item by key for a person. Items the caller may
// not see are identity.ErrNotFound; items whose type is not a risk type are
// identity.ErrInvalid.
func Open(ctx context.Context, db identity.DB, p auth.Principal, key string) (Opened, error) {
	o, err := items.As(p).Open(ctx, db, key)
	if err != nil {
		return Opened{}, err
	}
	typ, err := items.GetType(ctx, db, o.Item.SpaceID, o.Item.TypeID)
	if err != nil {
		return Opened{}, err
	}
	if !typ.Risk {
		return Opened{}, fmt.Errorf("%w: items of type %s are not risks", identity.ErrInvalid, typ.Name)
	}
	m, err := GetMatrix(ctx, db)
	if err != nil {
		return Opened{}, err
	}
	return Opened{Opened: o, Matrix: m, p: p}, nil
}

func (o Opened) ref() ItemRef {
	it := o.Item
	return ItemRef{ID: it.ID, SpaceID: it.SpaceID, SpaceKey: it.SpaceKey, Key: it.Key, Title: it.Title}
}

func (o Opened) view(r Risk) View { return ViewOf(o.p, o.Role, o.Matrix, r) }

// ViewOf adds to a risk what a person with the given space role may do
// with it.
func ViewOf(p auth.Principal, role authz.Role, m Matrix, r Risk) View {
	needsAdmin := NeedsAdmin(m, r)
	can := r.Acceptance.Status == "pending" && !p.ReadOnly &&
		role.Allows(authz.AdminSpace) && (p.User.IsAdmin() || !needsAdmin)
	return View{Risk: r, CanDecide: can, NeedsAdmin: needsAdmin}
}

// Get returns the risk.
func (o Opened) Get(ctx context.Context, db identity.DB) (View, error) {
	r, err := Get(ctx, db, o.Matrix, o.Item.ID)
	return o.view(r), err
}

// Assess replaces the risk's attributes.
func (o Opened) Assess(ctx context.Context, db identity.DB, in Input) (View, error) {
	if !o.CanEdit() {
		return View{}, fmt.Errorf("%w: you cannot edit items in %s", authz.ErrDenied, o.Item.SpaceKey)
	}
	r, err := Update(ctx, db, o.Matrix, o.ref(), o.p.User.ID, in)
	return o.view(r), err
}

// Patch changes only the attributes named in patch, keeping the others. A
// JSON null clears a score, the owner or the review date.
func (o Opened) Patch(ctx context.Context, db identity.DB, patch map[string]json.RawMessage) (View, error) {
	cur, err := Get(ctx, db, o.Matrix, o.Item.ID)
	if err != nil {
		return View{}, err
	}
	in := InputOf(cur)
	raw, _ := json.Marshal(patch)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return View{}, fmt.Errorf("%w: %v", identity.ErrInvalid, err)
	}
	return o.Assess(ctx, db, in)
}

// InputOf is the input that would save r unchanged.
func InputOf(r Risk) Input {
	in := Input{Category: r.Category, Threat: r.Threat, Vulnerability: r.Vulnerability, Assets: r.Assets,
		Likelihood: r.Likelihood, Impact: r.Impact, Treatment: r.Treatment, TreatmentPlan: r.TreatmentPlan,
		ResidualLikelihood: r.ResidualLikelihood, ResidualImpact: r.ResidualImpact, ReviewDate: r.ReviewDate}
	if r.Owner != nil {
		in.OwnerID = &r.Owner.ID
	}
	return in
}

// Decide approves or rejects a pending acceptance. Only space admins may,
// and only organization admins when the risk is above the appetite or the
// matrix says so.
func (o Opened) Decide(ctx context.Context, db identity.DB, approve bool, note string) (View, error) {
	cur, err := o.Get(ctx, db)
	if err != nil {
		return View{}, err
	}
	if cur.Acceptance.Status != "pending" {
		return View{}, ErrNotPending
	}
	if !cur.CanDecide {
		if cur.NeedsAdmin {
			return View{}, fmt.Errorf("%w: this risk is above the risk appetite; an admin must decide", authz.ErrDenied)
		}
		return View{}, fmt.Errorf("%w: only space admins can decide on accepting this risk", authz.ErrDenied)
	}
	r, err := Decide(ctx, db, o.Matrix, o.ref(), o.p.User.ID, approve, note)
	return o.view(r), err
}
