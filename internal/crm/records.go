package crm

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// --- Organizations ---

// Organization is a company or other body the sales team deals with.
type Organization struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Website   string    `json:"website"`
	Phone     string    `json:"phone"`
	Address   string    `json:"address"`
	Notes     string    `json:"notes"`
	Owner     *UserRef  `json:"owner"`
	Contacts  int       `json:"contacts"`
	OpenDeals int       `json:"openDeals"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// OrganizationInput creates or changes an organization; nil fields stay.
type OrganizationInput struct {
	Name    *string `json:"name"`
	Website *string `json:"website"`
	Phone   *string `json:"phone"`
	Address *string `json:"address"`
	Notes   *string `json:"notes"`
	OwnerID *string `json:"ownerId"`
}

const orgSelect = `SELECT o.id, o.name, o.website, o.phone, o.address, o.notes, o.owner_id, ou.display_name, ou.email,
	(SELECT count(*) FROM crm_contacts c WHERE c.organization_id = o.id),
	(SELECT count(*) FROM crm_deals d WHERE d.organization_id = o.id AND d.status = 'open'),
	o.created_at, o.updated_at
	FROM crm_organizations o LEFT JOIN users ou ON ou.id = o.owner_id`

func scanOrg(r pgx.Row) (Organization, error) {
	var o Organization
	var oid, oname, oemail *string
	err := r.Scan(&o.ID, &o.Name, &o.Website, &o.Phone, &o.Address, &o.Notes, &oid, &oname, &oemail,
		&o.Contacts, &o.OpenDeals, &o.CreatedAt, &o.UpdatedAt)
	o.Owner = userRef(oid, oname, oemail)
	return o, err
}

// ListOrganizations lists organizations, filtered by name when q is set.
func ListOrganizations(ctx context.Context, db DB, spaceID, q string) ([]Organization, error) {
	rows, err := db.Query(ctx, orgSelect+` WHERE o.space_id = $3 AND ($1 = '' OR o.name ILIKE $2) ORDER BY lower(o.name) LIMIT 1000`,
		strings.TrimSpace(q), like(q), spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Organization, error) { return scanOrg(r) })
}

// GetOrganization returns one organization.
func GetOrganization(ctx context.Context, db DB, spaceID, id string) (Organization, error) {
	if !validID(id) {
		return Organization{}, ErrNotFound
	}
	o, err := scanOrg(db.QueryRow(ctx, orgSelect+` WHERE o.id = $1 AND o.space_id = $2`, id, spaceID))
	return o, mapErr(err)
}

// SaveOrganization creates an organization when id is empty, otherwise
// changes it. A new organization belongs to actor unless it names an owner.
func SaveOrganization(ctx context.Context, tx DB, spaceID, id string, in OrganizationInput, actor string) (Organization, error) {
	var before Organization
	o := Organization{}
	if id != "" {
		var err error
		if before, err = GetOrganization(ctx, tx, spaceID, id); err != nil {
			return before, err
		}
		o = before
	} else {
		o.Owner = &UserRef{ID: actor}
	}
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&o.Name, in.Name)
	set(&o.Website, in.Website)
	set(&o.Phone, in.Phone)
	set(&o.Address, in.Address)
	set(&o.Notes, in.Notes)
	if in.OwnerID != nil {
		o.Owner = nil
		if *in.OwnerID != "" {
			o.Owner = &UserRef{ID: *in.OwnerID}
		}
	}
	if err := required("name", o.Name); err != nil {
		return o, err
	}
	var owner *string
	if o.Owner != nil {
		owner = &o.Owner.ID
	}
	ownerArg, err := optID("ownerId", owner)
	if err != nil {
		return o, err
	}
	if err := ownerInSpace(ctx, tx, spaceID, in.OwnerID); err != nil {
		return o, err
	}
	if id == "" {
		err = tx.QueryRow(ctx, `INSERT INTO crm_organizations (name, website, phone, address, notes, owner_id, space_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, o.Name, o.Website, o.Phone, o.Address, o.Notes, ownerArg, spaceID).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, `UPDATE crm_organizations SET name = $2, website = $3, phone = $4, address = $5, notes = $6,
			owner_id = $7, updated_at = now() WHERE id = $1`, id, o.Name, o.Website, o.Phone, o.Address, o.Notes, ownerArg)
	}
	if err != nil {
		return o, mapErr(err)
	}
	after, err := GetOrganization(ctx, tx, spaceID, id)
	if err != nil {
		return after, err
	}
	action := "crm.organization.update"
	if before.ID == "" {
		action = "crm.organization.create"
		return after, record(ctx, tx, spaceID, action, "crm_organization", id, nil, after)
	}
	return after, record(ctx, tx, spaceID, action, "crm_organization", id, before, after)
}

// DeleteOrganization removes an organization. Its contacts and deals stay,
// without the organization; its own activities go.
func DeleteOrganization(ctx context.Context, tx DB, spaceID, id string) error {
	before, err := GetOrganization(ctx, tx, spaceID, id)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM crm_organizations WHERE id = $1`, id); err != nil {
		return mapErr(err)
	}
	return record(ctx, tx, spaceID, "crm.organization.delete", "crm_organization", id, before, nil)
}

// --- Contacts ---

// Contact is a person at an organization, or on their own.
type Contact struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	Phone        string    `json:"phone"`
	JobTitle     string    `json:"jobTitle"`
	Notes        string    `json:"notes"`
	Organization *Ref      `json:"organization"`
	Owner        *UserRef  `json:"owner"`
	OpenDeals    int       `json:"openDeals"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// ContactInput creates or changes a contact; nil fields stay.
type ContactInput struct {
	Name           *string `json:"name"`
	Email          *string `json:"email"`
	Phone          *string `json:"phone"`
	JobTitle       *string `json:"jobTitle"`
	Notes          *string `json:"notes"`
	OrganizationID *string `json:"organizationId"`
	OwnerID        *string `json:"ownerId"`
}

const contactSelect = `SELECT c.id, c.name, c.email, c.phone, c.job_title, c.notes, c.organization_id, o.name,
	c.owner_id, ou.display_name, ou.email,
	(SELECT count(*) FROM crm_deals d WHERE d.contact_id = c.id AND d.status = 'open'),
	c.created_at, c.updated_at
	FROM crm_contacts c LEFT JOIN crm_organizations o ON o.id = c.organization_id LEFT JOIN users ou ON ou.id = c.owner_id`

func scanContact(r pgx.Row) (Contact, error) {
	var c Contact
	var orgID, orgName, oid, oname, oemail *string
	err := r.Scan(&c.ID, &c.Name, &c.Email, &c.Phone, &c.JobTitle, &c.Notes, &orgID, &orgName, &oid, &oname, &oemail,
		&c.OpenDeals, &c.CreatedAt, &c.UpdatedAt)
	c.Organization = ref(orgID, orgName)
	c.Owner = userRef(oid, oname, oemail)
	return c, err
}

// ListContacts lists contacts, filtered by name, email or organization
// name when q is set, and by organization when orgID is set.
func ListContacts(ctx context.Context, db DB, spaceID, q, orgID string) ([]Contact, error) {
	if orgID != "" && !validID(orgID) {
		return nil, invalid("organization is not a valid id")
	}
	var org any
	if orgID != "" {
		org = orgID
	}
	rows, err := db.Query(ctx, contactSelect+` WHERE ($1 = '' OR c.name ILIKE $2 OR c.email ILIKE $2 OR o.name ILIKE $2)
		AND ($3::uuid IS NULL OR c.organization_id = $3) AND c.space_id = $4 ORDER BY lower(c.name) LIMIT 1000`,
		strings.TrimSpace(q), like(q), org, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Contact, error) { return scanContact(r) })
}

// GetContact returns one contact.
func GetContact(ctx context.Context, db DB, spaceID, id string) (Contact, error) {
	if !validID(id) {
		return Contact{}, ErrNotFound
	}
	c, err := scanContact(db.QueryRow(ctx, contactSelect+` WHERE c.id = $1 AND c.space_id = $2`, id, spaceID))
	return c, mapErr(err)
}

// SaveContact creates a contact when id is empty, otherwise changes it.
func SaveContact(ctx context.Context, tx DB, spaceID, id string, in ContactInput, actor string) (Contact, error) {
	var before Contact
	c := Contact{}
	if id != "" {
		var err error
		if before, err = GetContact(ctx, tx, spaceID, id); err != nil {
			return before, err
		}
		c = before
	} else {
		c.Owner = &UserRef{ID: actor}
	}
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&c.Name, in.Name)
	set(&c.Email, in.Email)
	set(&c.Phone, in.Phone)
	set(&c.JobTitle, in.JobTitle)
	set(&c.Notes, in.Notes)
	if err := required("name", c.Name); err != nil {
		return c, err
	}
	if c.Email != "" && (!strings.Contains(c.Email, "@") || len(c.Email) > 320) {
		return c, invalid("email is not an email address")
	}
	if in.OrganizationID != nil {
		c.Organization = nil
		if *in.OrganizationID != "" {
			c.Organization = &Ref{ID: *in.OrganizationID}
		}
	}
	if in.OwnerID != nil {
		c.Owner = nil
		if *in.OwnerID != "" {
			c.Owner = &UserRef{ID: *in.OwnerID}
		}
	}
	var orgPtr, ownerPtr *string
	if c.Organization != nil {
		orgPtr = &c.Organization.ID
	}
	if c.Owner != nil {
		ownerPtr = &c.Owner.ID
	}
	orgArg, err := optID("organizationId", orgPtr)
	if err != nil {
		return c, err
	}
	ownerArg, err := optID("ownerId", ownerPtr)
	if err != nil {
		return c, err
	}
	if err := ownerInSpace(ctx, tx, spaceID, in.OwnerID); err != nil {
		return c, err
	}
	if err := inSpace(ctx, tx, "crm_organizations", "organization", spaceID, orgArg); err != nil {
		return c, err
	}
	if id == "" {
		err = tx.QueryRow(ctx, `INSERT INTO crm_contacts (name, email, phone, job_title, notes, organization_id, owner_id, space_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`, c.Name, c.Email, c.Phone, c.JobTitle, c.Notes, orgArg, ownerArg, spaceID).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, `UPDATE crm_contacts SET name = $2, email = $3, phone = $4, job_title = $5, notes = $6,
			organization_id = $7, owner_id = $8, updated_at = now() WHERE id = $1`,
			id, c.Name, c.Email, c.Phone, c.JobTitle, c.Notes, orgArg, ownerArg)
	}
	if err != nil {
		return c, mapErr(err)
	}
	after, err := GetContact(ctx, tx, spaceID, id)
	if err != nil {
		return after, err
	}
	if before.ID == "" {
		return after, record(ctx, tx, spaceID, "crm.contact.create", "crm_contact", id, nil, after)
	}
	return after, record(ctx, tx, spaceID, "crm.contact.update", "crm_contact", id, before, after)
}

// DeleteContact removes a contact. Their deals stay, without the contact.
func DeleteContact(ctx context.Context, tx DB, spaceID, id string) error {
	before, err := GetContact(ctx, tx, spaceID, id)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM crm_contacts WHERE id = $1`, id); err != nil {
		return mapErr(err)
	}
	return record(ctx, tx, spaceID, "crm.contact.delete", "crm_contact", id, before, nil)
}

// --- Deals ---

// Deal statuses.
const (
	StatusOpen = "open"
	StatusWon  = "won"
	StatusLost = "lost"
)

// Deal is a sale in progress, won or lost.
type Deal struct {
	ID            string     `json:"id"`
	Title         string     `json:"title"`
	Value         float64    `json:"value"`
	Currency      string     `json:"currency"`
	Stage         Ref        `json:"stage"`
	Probability   int        `json:"probability"`
	Status        string     `json:"status"`
	LostReason    string     `json:"lostReason"`
	Organization  *Ref       `json:"organization"`
	Contact       *Ref       `json:"contact"`
	Owner         *UserRef   `json:"owner"`
	ExpectedClose *string    `json:"expectedClose"`
	Position      float64    `json:"position"`
	Notes         string     `json:"notes"`
	NextActivity  *NextDue   `json:"nextActivity"`
	ClosedAt      *time.Time `json:"closedAt"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

// NextDue is a deal's next open activity, for the pipeline cards.
type NextDue struct {
	Subject string     `json:"subject"`
	Kind    string     `json:"kind"`
	DueAt   *time.Time `json:"dueAt"`
}

// DealInput creates or changes a deal; nil fields stay.
type DealInput struct {
	Title          *string  `json:"title"`
	Value          *float64 `json:"value"`
	Currency       *string  `json:"currency"`
	StageID        *string  `json:"stageId"`
	Status         *string  `json:"status"`
	LostReason     *string  `json:"lostReason"`
	OrganizationID *string  `json:"organizationId"`
	ContactID      *string  `json:"contactId"`
	OwnerID        *string  `json:"ownerId"`
	ExpectedClose  *string  `json:"expectedClose"`
	Position       *float64 `json:"position"`
	Notes          *string  `json:"notes"`
}

// DealFilter narrows ListDeals. Empty fields match everything.
type DealFilter struct {
	Status         string
	StageID        string
	OrganizationID string
	ContactID      string
	OwnerID        string
	Q              string
}

const dealSelect = `SELECT d.id, d.title, d.value::float8, d.currency, s.id, s.name, s.probability, d.status, d.lost_reason,
	d.organization_id, o.name, d.contact_id, c.name, d.owner_id, ou.display_name, ou.email,
	to_char(d.expected_close, 'YYYY-MM-DD'), d.position, d.notes, na.subject, na.kind, na.due_at,
	d.closed_at, d.created_at, d.updated_at
	FROM crm_deals d JOIN crm_stages s ON s.id = d.stage_id
	LEFT JOIN crm_organizations o ON o.id = d.organization_id
	LEFT JOIN crm_contacts c ON c.id = d.contact_id
	LEFT JOIN users ou ON ou.id = d.owner_id
	LEFT JOIN LATERAL (SELECT a.subject, a.kind, a.due_at FROM crm_activities a WHERE a.deal_id = d.id AND NOT a.done
		ORDER BY a.due_at NULLS LAST, a.created_at LIMIT 1) na ON true`

func scanDeal(r pgx.Row) (Deal, error) {
	var d Deal
	var orgID, orgName, cID, cName, oid, oname, oemail, naSubject, naKind *string
	var naDue *time.Time
	err := r.Scan(&d.ID, &d.Title, &d.Value, &d.Currency, &d.Stage.ID, &d.Stage.Name, &d.Probability, &d.Status, &d.LostReason,
		&orgID, &orgName, &cID, &cName, &oid, &oname, &oemail, &d.ExpectedClose, &d.Position, &d.Notes,
		&naSubject, &naKind, &naDue, &d.ClosedAt, &d.CreatedAt, &d.UpdatedAt)
	d.Organization = ref(orgID, orgName)
	d.Contact = ref(cID, cName)
	d.Owner = userRef(oid, oname, oemail)
	if naSubject != nil {
		d.NextActivity = &NextDue{Subject: *naSubject, DueAt: naDue}
		if naKind != nil {
			d.NextActivity.Kind = *naKind
		}
	}
	return d, err
}

// ListDeals lists deals by stage and position, newest closed first.
func ListDeals(ctx context.Context, db DB, spaceID string, f DealFilter) ([]Deal, error) {
	args := []any{spaceID}
	where := []string{"d.space_id = $1"}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	if f.Status != "" {
		if f.Status != StatusOpen && f.Status != StatusWon && f.Status != StatusLost {
			return nil, invalid("status must be open, won or lost")
		}
		add("d.status = ?", f.Status)
	}
	for _, x := range []struct{ col, v, name string }{
		{"d.stage_id", f.StageID, "stage"}, {"d.organization_id", f.OrganizationID, "organization"},
		{"d.contact_id", f.ContactID, "contact"}, {"d.owner_id", f.OwnerID, "owner"},
	} {
		if x.v == "" {
			continue
		}
		if !validID(x.v) {
			return nil, invalid("%s is not a valid id", x.name)
		}
		add(x.col+" = ?", x.v)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		add("(d.title ILIKE ? OR o.name ILIKE ? OR c.name ILIKE ?)", like(q))
	}
	rows, err := db.Query(ctx, dealSelect+" WHERE "+strings.Join(where, " AND ")+
		` ORDER BY s.position, d.position, d.created_at LIMIT 2000`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Deal, error) { return scanDeal(r) })
}

// GetDeal returns one deal.
func GetDeal(ctx context.Context, db DB, spaceID, id string) (Deal, error) {
	if !validID(id) {
		return Deal{}, ErrNotFound
	}
	d, err := scanDeal(db.QueryRow(ctx, dealSelect+` WHERE d.id = $1 AND d.space_id = $2`, id, spaceID))
	return d, mapErr(err)
}

// SaveDeal creates a deal when id is empty, otherwise changes it. A new
// deal without a stage starts in the first stage, last in its column.
// Moving a deal to another stage without a position puts it last there.
// Setting won or lost records when; reopening clears it.
func SaveDeal(ctx context.Context, tx DB, spaceID, id string, in DealInput, actor string) (Deal, error) {
	var before Deal
	d := Deal{Currency: "SEK", Status: StatusOpen}
	if id != "" {
		var err error
		if before, err = GetDeal(ctx, tx, spaceID, id); err != nil {
			return before, err
		}
		d = before
	} else {
		d.Owner = &UserRef{ID: actor}
	}
	if in.Title != nil {
		d.Title = strings.TrimSpace(*in.Title)
	}
	if err := required("title", d.Title); err != nil {
		return d, err
	}
	if in.Value != nil {
		if *in.Value < 0 || *in.Value >= 1e12 || math.IsNaN(*in.Value) {
			return d, invalid("value must be between 0 and 999 999 999 999")
		}
		d.Value = math.Round(*in.Value*100) / 100
	}
	if in.Currency != nil {
		d.Currency = strings.ToUpper(strings.TrimSpace(*in.Currency))
		if len(d.Currency) != 3 || strings.Trim(d.Currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
			return d, invalid("currency must be a three-letter code such as SEK or EUR")
		}
	}
	if in.Status != nil && *in.Status != d.Status {
		switch *in.Status {
		case StatusOpen:
			d.ClosedAt = nil
			d.LostReason = ""
		case StatusWon, StatusLost:
			now := time.Now()
			d.ClosedAt = &now
		default:
			return d, invalid("status must be open, won or lost")
		}
		d.Status = *in.Status
	}
	if in.LostReason != nil {
		d.LostReason = strings.TrimSpace(*in.LostReason)
	}
	if d.Status != StatusLost {
		d.LostReason = ""
	}
	if in.Notes != nil {
		d.Notes = strings.TrimSpace(*in.Notes)
	}
	if in.ExpectedClose != nil {
		d.ExpectedClose = nil
		if s := strings.TrimSpace(*in.ExpectedClose); s != "" {
			if _, err := time.Parse(time.DateOnly, s); err != nil {
				return d, invalid("expected close must be a date like 2026-12-31")
			}
			d.ExpectedClose = &s
		}
	}
	link := func(v *string, cur **Ref) {
		if v != nil {
			*cur = nil
			if *v != "" {
				*cur = &Ref{ID: *v}
			}
		}
	}
	link(in.OrganizationID, &d.Organization)
	link(in.ContactID, &d.Contact)
	if in.OwnerID != nil {
		d.Owner = nil
		if *in.OwnerID != "" {
			d.Owner = &UserRef{ID: *in.OwnerID}
		}
	}
	stageMoved := false
	if in.StageID != nil && *in.StageID != d.Stage.ID {
		if !validID(*in.StageID) {
			return d, invalid("stageId is not a valid id")
		}
		d.Stage = Ref{ID: *in.StageID}
		stageMoved = true
	}
	if d.Stage.ID == "" {
		if err := tx.QueryRow(ctx, `SELECT id FROM crm_stages WHERE space_id = $1 ORDER BY position, created_at LIMIT 1`, spaceID).Scan(&d.Stage.ID); err != nil {
			return d, invalid("the pipeline has no stages")
		}
		stageMoved = true
	}
	if err := inSpace(ctx, tx, "crm_stages", "stage", spaceID, d.Stage.ID); err != nil {
		return d, err
	}
	if in.Position != nil {
		d.Position = *in.Position
	} else if stageMoved {
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(position), 0) + 1 FROM crm_deals WHERE stage_id = $1`, d.Stage.ID).Scan(&d.Position); err != nil {
			return d, mapErr(err)
		}
	}
	idOf := func(r *Ref) *string {
		if r == nil {
			return nil
		}
		return &r.ID
	}
	orgArg, err := optID("organizationId", idOf(d.Organization))
	if err != nil {
		return d, err
	}
	contactArg, err := optID("contactId", idOf(d.Contact))
	if err != nil {
		return d, err
	}
	var ownerPtr *string
	if d.Owner != nil {
		ownerPtr = &d.Owner.ID
	}
	ownerArg, err := optID("ownerId", ownerPtr)
	if err != nil {
		return d, err
	}
	if err := ownerInSpace(ctx, tx, spaceID, in.OwnerID); err != nil {
		return d, err
	}
	if err := inSpace(ctx, tx, "crm_organizations", "organization", spaceID, orgArg); err != nil {
		return d, err
	}
	if err := inSpace(ctx, tx, "crm_contacts", "contact", spaceID, contactArg); err != nil {
		return d, err
	}
	// A deal for a contact at an organization belongs to that organization
	// too, unless it says otherwise.
	if contactArg != nil && orgArg == nil && in.OrganizationID == nil {
		var org *string
		if err := tx.QueryRow(ctx, `SELECT organization_id FROM crm_contacts WHERE id = $1`, contactArg).Scan(&org); err == nil && org != nil {
			orgArg = *org
		}
	}
	if id == "" {
		err = tx.QueryRow(ctx, `INSERT INTO crm_deals (title, value, currency, stage_id, status, lost_reason, organization_id,
			contact_id, owner_id, expected_close, position, notes, closed_at, space_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id`,
			d.Title, d.Value, d.Currency, d.Stage.ID, d.Status, d.LostReason, orgArg, contactArg, ownerArg, d.ExpectedClose,
			d.Position, d.Notes, d.ClosedAt, spaceID).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, `UPDATE crm_deals SET title = $2, value = $3, currency = $4, stage_id = $5, status = $6,
			lost_reason = $7, organization_id = $8, contact_id = $9, owner_id = $10, expected_close = $11, position = $12,
			notes = $13, closed_at = $14, updated_at = now() WHERE id = $1`,
			id, d.Title, d.Value, d.Currency, d.Stage.ID, d.Status, d.LostReason, orgArg, contactArg, ownerArg, d.ExpectedClose,
			d.Position, d.Notes, d.ClosedAt)
	}
	if err != nil {
		return d, mapErr(err)
	}
	after, err := GetDeal(ctx, tx, spaceID, id)
	if err != nil {
		return after, err
	}
	if before.ID == "" {
		return after, record(ctx, tx, spaceID, "crm.deal.create", "crm_deal", id, nil, after)
	}
	action := "crm.deal.update"
	if before.Status != after.Status {
		action = "crm.deal." + map[string]string{StatusOpen: "reopen", StatusWon: "won", StatusLost: "lost"}[after.Status]
	} else if before.Stage.ID != after.Stage.ID {
		action = "crm.deal.move"
	}
	before.NextActivity, after.NextActivity = nil, nil
	return after, record(ctx, tx, spaceID, action, "crm_deal", id, before, after)
}

// DeleteDeal removes a deal and its activities.
func DeleteDeal(ctx context.Context, tx DB, spaceID, id string) error {
	before, err := GetDeal(ctx, tx, spaceID, id)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM crm_deals WHERE id = $1`, id); err != nil {
		return mapErr(err)
	}
	return record(ctx, tx, spaceID, "crm.deal.delete", "crm_deal", id, before, nil)
}

// --- Activities ---

// Activity kinds.
var ActivityKinds = []string{"call", "meeting", "email", "task", "note"}

// Activity is a call, meeting, email, task or note on a deal, contact or
// organization.
type Activity struct {
	ID           string     `json:"id"`
	Kind         string     `json:"kind"`
	Subject      string     `json:"subject"`
	Notes        string     `json:"notes"`
	DueAt        *time.Time `json:"dueAt"`
	Done         bool       `json:"done"`
	DoneAt       *time.Time `json:"doneAt"`
	Deal         *Ref       `json:"deal"`
	Contact      *Ref       `json:"contact"`
	Organization *Ref       `json:"organization"`
	Owner        *UserRef   `json:"owner"`
	CreatedBy    *UserRef   `json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
}

// ActivityInput creates or changes an activity; nil fields stay.
type ActivityInput struct {
	Kind           *string    `json:"kind"`
	Subject        *string    `json:"subject"`
	Notes          *string    `json:"notes"`
	DueAt          *time.Time `json:"dueAt"`
	ClearDue       bool       `json:"clearDue"`
	Done           *bool      `json:"done"`
	DealID         *string    `json:"dealId"`
	ContactID      *string    `json:"contactId"`
	OrganizationID *string    `json:"organizationId"`
	OwnerID        *string    `json:"ownerId"`
}

// ActivityFilter narrows ListActivities. A contact's activities include
// those on their deals; an organization's those on its contacts and deals.
type ActivityFilter struct {
	DealID         string
	ContactID      string
	OrganizationID string
	OwnerID        string
	OpenOnly       bool
}

const activitySelect = `SELECT a.id, a.kind, a.subject, a.notes, a.due_at, a.done, a.done_at,
	a.deal_id, d.title, a.contact_id, c.name, a.organization_id, o.name,
	a.owner_id, ou.display_name, ou.email, a.created_by, cu.display_name, cu.email, a.created_at
	FROM crm_activities a
	LEFT JOIN crm_deals d ON d.id = a.deal_id
	LEFT JOIN crm_contacts c ON c.id = a.contact_id
	LEFT JOIN crm_organizations o ON o.id = a.organization_id
	LEFT JOIN users ou ON ou.id = a.owner_id
	LEFT JOIN users cu ON cu.id = a.created_by`

func scanActivity(r pgx.Row) (Activity, error) {
	var a Activity
	var dID, dName, cID, cName, oID, oName, uid, uname, uemail, bid, bname, bemail *string
	err := r.Scan(&a.ID, &a.Kind, &a.Subject, &a.Notes, &a.DueAt, &a.Done, &a.DoneAt, &dID, &dName, &cID, &cName, &oID, &oName,
		&uid, &uname, &uemail, &bid, &bname, &bemail, &a.CreatedAt)
	a.Deal, a.Contact, a.Organization = ref(dID, dName), ref(cID, cName), ref(oID, oName)
	a.Owner, a.CreatedBy = userRef(uid, uname, uemail), userRef(bid, bname, bemail)
	return a, err
}

// ListActivities lists activities: open ones by due date first, then done
// ones newest first.
func ListActivities(ctx context.Context, db DB, spaceID string, f ActivityFilter) ([]Activity, error) {
	for _, s := range []string{f.DealID, f.ContactID, f.OrganizationID, f.OwnerID} {
		if s != "" && !validID(s) {
			return nil, invalid("not a valid id")
		}
	}
	nul := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	rows, err := db.Query(ctx, activitySelect+` WHERE
		($1::uuid IS NULL OR a.deal_id = $1)
		AND ($2::uuid IS NULL OR a.contact_id = $2 OR d.contact_id = $2)
		AND ($3::uuid IS NULL OR a.organization_id = $3 OR d.organization_id = $3 OR c.organization_id = $3)
		AND ($4::uuid IS NULL OR a.owner_id = $4)
		AND (NOT $5 OR NOT a.done)
		AND a.space_id = $6
		ORDER BY a.done, CASE WHEN a.done THEN NULL ELSE a.due_at END NULLS LAST, coalesce(a.done_at, a.created_at) DESC
		LIMIT 1000`, nul(f.DealID), nul(f.ContactID), nul(f.OrganizationID), nul(f.OwnerID), f.OpenOnly, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Activity, error) { return scanActivity(r) })
}

// GetActivity returns one activity.
func GetActivity(ctx context.Context, db DB, spaceID, id string) (Activity, error) {
	if !validID(id) {
		return Activity{}, ErrNotFound
	}
	a, err := scanActivity(db.QueryRow(ctx, activitySelect+` WHERE a.id = $1 AND a.space_id = $2`, id, spaceID))
	return a, mapErr(err)
}

// SaveActivity creates an activity when id is empty, otherwise changes it.
// A new activity must be on a deal, contact or organization. Notes are
// done when created.
func SaveActivity(ctx context.Context, tx DB, spaceID, id string, in ActivityInput, actor string) (Activity, error) {
	var before Activity
	a := Activity{Kind: "task"}
	if id != "" {
		var err error
		if before, err = GetActivity(ctx, tx, spaceID, id); err != nil {
			return before, err
		}
		a = before
	} else {
		a.Owner = &UserRef{ID: actor}
	}
	if in.Kind != nil {
		a.Kind = *in.Kind
	}
	ok := false
	for _, k := range ActivityKinds {
		ok = ok || k == a.Kind
	}
	if !ok {
		return a, invalid("kind must be call, meeting, email, task or note")
	}
	if in.Subject != nil {
		a.Subject = strings.TrimSpace(*in.Subject)
	}
	if err := required("subject", a.Subject); err != nil {
		return a, err
	}
	if in.Notes != nil {
		a.Notes = strings.TrimSpace(*in.Notes)
	}
	if in.DueAt != nil {
		a.DueAt = in.DueAt
	}
	if in.ClearDue {
		a.DueAt = nil
	}
	if id == "" && a.Kind == "note" && in.Done == nil {
		t := true
		in.Done = &t
	}
	if in.Done != nil && *in.Done != a.Done {
		a.Done = *in.Done
		a.DoneAt = nil
		if a.Done {
			now := time.Now()
			a.DoneAt = &now
		}
	}
	link := func(v *string, cur **Ref) {
		if v != nil {
			*cur = nil
			if *v != "" {
				*cur = &Ref{ID: *v}
			}
		}
	}
	link(in.DealID, &a.Deal)
	link(in.ContactID, &a.Contact)
	link(in.OrganizationID, &a.Organization)
	if in.OwnerID != nil {
		a.Owner = nil
		if *in.OwnerID != "" {
			a.Owner = &UserRef{ID: *in.OwnerID}
		}
	}
	if a.Deal == nil && a.Contact == nil && a.Organization == nil {
		return a, invalid("an activity must be on a deal, contact or organization")
	}
	args := []any{}
	for _, x := range []struct {
		name, table, field string
		r                  *Ref
	}{{"dealId", "crm_deals", "deal", a.Deal}, {"contactId", "crm_contacts", "contact", a.Contact},
		{"organizationId", "crm_organizations", "organization", a.Organization}} {
		var p *string
		if x.r != nil {
			p = &x.r.ID
		}
		v, err := optID(x.name, p)
		if err != nil {
			return a, err
		}
		if err := inSpace(ctx, tx, x.table, x.field, spaceID, v); err != nil {
			return a, err
		}
		args = append(args, v)
	}
	var ownerPtr *string
	if a.Owner != nil {
		ownerPtr = &a.Owner.ID
	}
	ownerArg, err := optID("ownerId", ownerPtr)
	if err != nil {
		return a, err
	}
	if err := ownerInSpace(ctx, tx, spaceID, in.OwnerID); err != nil {
		return a, err
	}
	if id == "" {
		err = tx.QueryRow(ctx, `INSERT INTO crm_activities (kind, subject, notes, due_at, done, done_at, deal_id, contact_id,
			organization_id, owner_id, created_by, space_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id`,
			a.Kind, a.Subject, a.Notes, a.DueAt, a.Done, a.DoneAt, args[0], args[1], args[2], ownerArg, actor, spaceID).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, `UPDATE crm_activities SET kind = $2, subject = $3, notes = $4, due_at = $5, done = $6, done_at = $7,
			deal_id = $8, contact_id = $9, organization_id = $10, owner_id = $11, updated_at = now() WHERE id = $1`,
			id, a.Kind, a.Subject, a.Notes, a.DueAt, a.Done, a.DoneAt, args[0], args[1], args[2], ownerArg)
	}
	if err != nil {
		return a, mapErr(err)
	}
	after, err := GetActivity(ctx, tx, spaceID, id)
	if err != nil {
		return after, err
	}
	if before.ID == "" {
		return after, record(ctx, tx, spaceID, "crm.activity.create", "crm_activity", id, nil, after)
	}
	return after, record(ctx, tx, spaceID, "crm.activity.update", "crm_activity", id, before, after)
}

// DeleteActivity removes an activity.
func DeleteActivity(ctx context.Context, tx DB, spaceID, id string) error {
	before, err := GetActivity(ctx, tx, spaceID, id)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM crm_activities WHERE id = $1`, id); err != nil {
		return mapErr(err)
	}
	return record(ctx, tx, spaceID, "crm.activity.delete", "crm_activity", id, before, nil)
}
