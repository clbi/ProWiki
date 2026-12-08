// Package attachments stores files on pages and items (backlog P-06).
// Content lives in Postgres by default and in S3-compatible storage when a
// bucket is configured (ADR 0002).
package attachments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/identity"
)

// Attachment is a file's metadata.
type Attachment struct {
	ID          string    `json:"id"`
	SpaceID     string    `json:"spaceId"`
	PageID      *string   `json:"pageId"`
	ItemID      *string   `json:"itemId"`
	ControlID   *string   `json:"controlId,omitempty"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"contentType"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	UploadedBy  *Person   `json:"uploadedBy"`
	CreatedAt   time.Time `json:"createdAt"`
	URL         string    `json:"url"`
	storage     string
}

// Person is the uploader.
type Person struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

// Owner is the page, item or control an attachment belongs to. Exactly one
// of PageID, ItemID and ControlID is set.
type Owner struct {
	SpaceID   string
	PageID    string
	ItemID    string
	ControlID string
}

// Store keeps attachment content outside Postgres.
type Store interface {
	Put(ctx context.Context, key, contentType string, data []byte) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

// Service creates, reads and deletes attachments. A nil Store keeps content
// in Postgres.
type Service struct {
	Store Store
	// MaxSize is the largest accepted file in bytes.
	MaxSize int64
}

// ErrTooLarge is returned for files over MaxSize.
var ErrTooLarge = errors.New("attachment too large")

const selectSQL = `SELECT a.id, a.space_id, a.page_id, a.item_id, a.control_id, a.filename, a.content_type, a.size, a.sha256, a.storage, a.created_at,
	u.id, u.display_name, u.email
	FROM attachments a LEFT JOIN users u ON u.id = a.uploaded_by`

func scan(row pgx.CollectableRow) (Attachment, error) {
	var a Attachment
	var uid, uname, uemail *string
	if err := row.Scan(&a.ID, &a.SpaceID, &a.PageID, &a.ItemID, &a.ControlID, &a.Filename, &a.ContentType, &a.Size, &a.SHA256, &a.storage, &a.CreatedAt,
		&uid, &uname, &uemail); err != nil {
		return a, err
	}
	if uid != nil {
		a.UploadedBy = &Person{ID: *uid, DisplayName: *uname, Email: *uemail}
	}
	a.URL = "/api/v1/attachments/" + a.ID
	return a, nil
}

// List returns the attachments of a page, item or control, oldest first.
func List(ctx context.Context, db identity.DB, o Owner) ([]Attachment, error) {
	col, id := o.column()
	rows, err := db.Query(ctx, selectSQL+` WHERE a.`+col+` = $1 ORDER BY a.created_at, a.id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

// Get returns an attachment's metadata.
func Get(ctx context.Context, db identity.DB, id string) (Attachment, error) {
	rows, err := db.Query(ctx, selectSQL+` WHERE a.id::text = $1`, id)
	if err != nil {
		return Attachment{}, err
	}
	a, err := pgx.CollectExactlyOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, identity.ErrNotFound
	}
	return a, err
}

func (o Owner) column() (string, string) {
	if o.PageID != "" {
		return "page_id", o.PageID
	}
	if o.ControlID != "" {
		return "control_id", o.ControlID
	}
	return "item_id", o.ItemID
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Create stores a file. With an external store the object is written before
// the row, so a failed upload leaves no row; a failed transaction can leave
// an orphan object, which is harmless.
// An empty uploaderID means ProWiki added the file, such as from an email.
func (s Service) Create(ctx context.Context, db identity.DB, o Owner, uploaderID, filename, declaredType string, data []byte) (Attachment, error) {
	if s.MaxSize > 0 && int64(len(data)) > s.MaxSize {
		return Attachment{}, ErrTooLarge
	}
	filename = cleanName(filename)
	if filename == "" {
		return Attachment{}, fmt.Errorf("%w: file name is required", identity.ErrInvalid)
	}
	ctype := detectType(filename, declaredType, data)
	sum := sha256.Sum256(data)

	var id string
	if err := db.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		return Attachment{}, err
	}
	storage, content := "db", data
	if s.Store != nil {
		if err := s.Store.Put(ctx, "attachments/"+id, ctype, data); err != nil {
			return Attachment{}, err
		}
		storage, content = "s3", nil
	}
	if _, err := db.Exec(ctx, `INSERT INTO attachments (id, space_id, page_id, item_id, control_id, filename, content_type, size, sha256, storage, data, uploaded_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		id, o.SpaceID, nullable(o.PageID), nullable(o.ItemID), nullable(o.ControlID), filename, ctype, len(data), hex.EncodeToString(sum[:]), storage, content, nullable(uploaderID)); err != nil {
		return Attachment{}, err
	}
	a, err := Get(ctx, db, id)
	if err != nil {
		return a, err
	}
	err = audit.Record(ctx, db, audit.Entry{Action: "attachment.create", ObjectType: "attachment", ObjectID: id, SpaceID: &o.SpaceID,
		After: map[string]any{"filename": a.Filename, "size": a.Size, "contentType": a.ContentType, "pageId": a.PageID, "itemId": a.ItemID, "controlId": a.ControlID}})
	return a, err
}

// Open returns the content of a.
func (s Service) Open(ctx context.Context, db identity.DB, a Attachment) (io.ReadCloser, error) {
	if a.storage == "s3" {
		if s.Store == nil {
			return nil, fmt.Errorf("attachment %s is in S3 but no bucket is configured", a.ID)
		}
		return s.Store.Get(ctx, "attachments/"+a.ID)
	}
	var data []byte
	if err := db.QueryRow(ctx, `SELECT data FROM attachments WHERE id = $1`, a.ID).Scan(&data); err != nil {
		return nil, err
	}
	return io.NopCloser(strings.NewReader(string(data))), nil
}

// Delete removes a. Call cleanup after the transaction commits to remove
// the stored object.
func (s Service) Delete(ctx context.Context, db identity.DB, a Attachment) (cleanup func(context.Context), err error) {
	if _, err := db.Exec(ctx, `DELETE FROM attachments WHERE id = $1`, a.ID); err != nil {
		return nil, err
	}
	if err := audit.Record(ctx, db, audit.Entry{Action: "attachment.delete", ObjectType: "attachment", ObjectID: a.ID, SpaceID: &a.SpaceID,
		Before: map[string]any{"filename": a.Filename, "size": a.Size, "pageId": a.PageID, "itemId": a.ItemID, "controlId": a.ControlID}}); err != nil {
		return nil, err
	}
	cleanup = func(context.Context) {}
	if a.storage == "s3" && s.Store != nil {
		cleanup = func(ctx context.Context) { _ = s.Store.Delete(ctx, "attachments/"+a.ID) }
	}
	return cleanup, nil
}

// cleanName keeps the base name, drops control characters and limits the
// length to 255 bytes.
func cleanName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(strings.TrimSpace(name))
	if name == "." || name == "/" {
		return ""
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' {
			return -1
		}
		return r
	}, name)
	for len(name) > 255 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

// detectType picks the content type from the content, falling back to the
// file extension and then the browser's declared type for generic results.
func detectType(filename, declared string, data []byte) string {
	sniffed := http.DetectContentType(data)
	base, _, _ := mime.ParseMediaType(sniffed)
	if base != "application/octet-stream" && base != "text/plain" {
		return sniffed
	}
	if t := mime.TypeByExtension(strings.ToLower(path.Ext(filename))); t != "" {
		return t
	}
	if d, _, err := mime.ParseMediaType(declared); err == nil && d != "" {
		return d
	}
	return sniffed
}

// Inline reports whether the browser may show the file in the page. Only
// passive formats are shown inline; everything else (HTML, SVG, scripts)
// is downloaded so it cannot run in ProWiki's origin.
func Inline(contentType string) bool {
	base, _, _ := mime.ParseMediaType(contentType)
	switch base {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf", "text/plain":
		return true
	}
	return false
}

// IsImage reports whether the file can be shown with an img tag.
func IsImage(contentType string) bool {
	base, _, _ := mime.ParseMediaType(contentType)
	return base == "image/png" || base == "image/jpeg" || base == "image/gif" || base == "image/webp"
}

// Purge removes stored objects for attachment ids whose rows are already
// gone, such as after a space is deleted. Errors are logged by the caller's
// store and otherwise ignored: a leftover object is harmless and unreachable.
func (s Service) Purge(ctx context.Context, ids []string) (failed int) {
	if s.Store == nil {
		return 0
	}
	for _, id := range ids {
		if err := s.Store.Delete(ctx, "attachments/"+id); err != nil {
			failed++
		}
	}
	return failed
}
