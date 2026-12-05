package pages

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Page statuses and classifications (spec 4.3, document control).
var (
	Statuses        = []string{"draft", "in_review", "approved", "retired"}
	Classifications = []string{"public", "internal", "confidential", "restricted"}
)

// Properties is a page's document metadata (backlog P-07).
type Properties struct {
	Owner                *Person           `json:"owner"`
	Status               string            `json:"status"`
	Classification       string            `json:"classification"`
	ReviewDate           *string           `json:"reviewDate"` // YYYY-MM-DD
	ReviewIntervalMonths *int              `json:"reviewIntervalMonths"`
	ReviewDue            bool              `json:"reviewDue"`
	LastReviewedAt       *time.Time        `json:"lastReviewedAt"`
	LastReviewedBy       *Person           `json:"lastReviewedBy"`
	Custom               map[string]string `json:"custom"`
}

// PropertiesInput sets all of a page's properties. Empty strings clear.
type PropertiesInput struct {
	OwnerID              *string           `json:"ownerId"`
	Status               string            `json:"status"`
	Classification       string            `json:"classification"`
	ReviewDate           *string           `json:"reviewDate"`
	ReviewIntervalMonths *int              `json:"reviewIntervalMonths"`
	Custom               map[string]string `json:"custom"`
}

const propertySelect = `SELECT p.status, p.classification, to_char(p.review_date, 'YYYY-MM-DD'), p.review_interval_months,
	coalesce(p.review_date <= current_date, false), p.last_reviewed_at, p.properties,
	o.id, o.display_name, o.email, r.id, r.display_name, r.email
	FROM pages p LEFT JOIN users o ON o.id = p.owner_id LEFT JOIN users r ON r.id = p.last_reviewed_by`

func scanProperties(row pgx.Row, extra ...any) (Properties, error) {
	var pr Properties
	var oid, oname, oemail, rid, rname, remail *string
	dest := append(extra, &pr.Status, &pr.Classification, &pr.ReviewDate, &pr.ReviewIntervalMonths, &pr.ReviewDue,
		&pr.LastReviewedAt, &pr.Custom, &oid, &oname, &oemail, &rid, &rname, &remail)
	if err := row.Scan(dest...); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pr, identity.ErrNotFound
		}
		return pr, err
	}
	if oid != nil {
		pr.Owner = &Person{ID: *oid, DisplayName: *oname, Email: *oemail}
	}
	if rid != nil {
		pr.LastReviewedBy = &Person{ID: *rid, DisplayName: *rname, Email: *remail}
	}
	if pr.Custom == nil {
		pr.Custom = map[string]string{}
	}
	return pr, nil
}

// GetProperties returns a page's properties.
func GetProperties(ctx context.Context, db identity.DB, pageID string) (Properties, error) {
	return scanProperties(db.QueryRow(ctx, propertySelect+` WHERE p.id = $1 AND p.deleted_at IS NULL`, pageID))
}

func oneOf(v string, allowed []string) bool {
	if v == "" {
		return true
	}
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

// validate checks and normalizes the input.
func (in *PropertiesInput) validate() error {
	if !oneOf(in.Status, Statuses) {
		return fmt.Errorf("%w: status must be one of %s", identity.ErrInvalid, strings.Join(Statuses, ", "))
	}
	if !oneOf(in.Classification, Classifications) {
		return fmt.Errorf("%w: classification must be one of %s", identity.ErrInvalid, strings.Join(Classifications, ", "))
	}
	if in.ReviewDate != nil {
		if *in.ReviewDate == "" {
			in.ReviewDate = nil
		} else if _, err := time.Parse(time.DateOnly, *in.ReviewDate); err != nil {
			return fmt.Errorf("%w: review date must be YYYY-MM-DD", identity.ErrInvalid)
		}
	}
	if in.ReviewIntervalMonths != nil && (*in.ReviewIntervalMonths < 1 || *in.ReviewIntervalMonths > 120) {
		return fmt.Errorf("%w: review interval must be 1 to 120 months", identity.ErrInvalid)
	}
	if in.OwnerID != nil && *in.OwnerID == "" {
		in.OwnerID = nil
	}
	if len(in.Custom) > 20 {
		return fmt.Errorf("%w: at most 20 custom properties", identity.ErrInvalid)
	}
	clean := map[string]string{}
	for k, v := range in.Custom {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "" && v == "" {
			continue
		}
		if k == "" || utf8.RuneCountInString(k) > 40 || utf8.RuneCountInString(v) > 500 {
			return fmt.Errorf("%w: property names are 1 to 40 characters and values at most 500", identity.ErrInvalid)
		}
		clean[k] = v
	}
	in.Custom = clean
	return nil
}

// SetProperties replaces a page's properties. Properties are metadata and
// do not create a page version; changes are audited.
func SetProperties(ctx context.Context, db identity.DB, pg Page, in PropertiesInput) (Properties, error) {
	if err := in.validate(); err != nil {
		return Properties{}, err
	}
	if in.OwnerID != nil {
		var ok bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id::text = $1 AND status = 'active')`, *in.OwnerID).Scan(&ok); err != nil {
			return Properties{}, err
		}
		if !ok {
			return Properties{}, fmt.Errorf("%w: owner must be an active user", identity.ErrInvalid)
		}
	}
	before, err := GetProperties(ctx, db, pg.ID)
	if err != nil {
		return Properties{}, err
	}
	if _, err := db.Exec(ctx, `UPDATE pages SET owner_id = $2, status = $3, classification = $4, review_date = $5::date,
		review_interval_months = $6, properties = $7 WHERE id = $1`,
		pg.ID, in.OwnerID, in.Status, in.Classification, in.ReviewDate, in.ReviewIntervalMonths, in.Custom); err != nil {
		return Properties{}, err
	}
	after, err := GetProperties(ctx, db, pg.ID)
	if err != nil {
		return Properties{}, err
	}
	return after, audit.Record(ctx, db, audit.Entry{Action: "page.properties", ObjectType: "page", ObjectID: pg.ID, SpaceID: &pg.SpaceID,
		Before: auditProps(before), After: auditProps(after)})
}

func auditProps(p Properties) map[string]any {
	m := map[string]any{"status": p.Status, "classification": p.Classification, "reviewDate": p.ReviewDate,
		"reviewIntervalMonths": p.ReviewIntervalMonths, "custom": p.Custom}
	if p.Owner != nil {
		m["ownerId"] = p.Owner.ID
	}
	return m
}

// MarkReviewed records a review and moves the review date forward by the
// review interval (from today). Without an interval the date is cleared.
func MarkReviewed(ctx context.Context, db identity.DB, pg Page, userID string) (Properties, error) {
	if _, err := db.Exec(ctx, `UPDATE pages SET last_reviewed_at = now(), last_reviewed_by = $2,
		review_date = CASE WHEN review_interval_months IS NULL THEN NULL
			ELSE (current_date + make_interval(months => review_interval_months))::date END
		WHERE id = $1`, pg.ID, userID); err != nil {
		return Properties{}, err
	}
	after, err := GetProperties(ctx, db, pg.ID)
	if err != nil {
		return Properties{}, err
	}
	return after, audit.Record(ctx, db, audit.Entry{Action: "page.review", ObjectType: "page", ObjectID: pg.ID, SpaceID: &pg.SpaceID,
		After: map[string]any{"reviewDate": after.ReviewDate}})
}

// RegisterRow is a page with its properties, for the page register.
type RegisterRow struct {
	ID       string    `json:"id"`
	ParentID *string   `json:"parentId"`
	Title    string    `json:"title"`
	Version  int       `json:"version"`
	Updated  time.Time `json:"updatedAt"`
	Labels   []string  `json:"labels"`
	Properties
}

// Register returns the properties of the given pages, ordered by title.
func Register(ctx context.Context, db identity.DB, ids []string) ([]RegisterRow, error) {
	rows, err := db.Query(ctx, strings.Replace(propertySelect, "SELECT ", "SELECT p.id, p.parent_id, p.title, p.current_version, p.updated_at, p.labels, ", 1)+
		` WHERE p.id::text = ANY($1) AND p.deleted_at IS NULL ORDER BY lower(p.title), p.id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RegisterRow
	for rows.Next() {
		var r RegisterRow
		pr, err := scanProperties(rows, &r.ID, &r.ParentID, &r.Title, &r.Version, &r.Updated, &r.Labels)
		if err != nil {
			return nil, err
		}
		r.Properties = pr
		out = append(out, r)
	}
	return out, rows.Err()
}
