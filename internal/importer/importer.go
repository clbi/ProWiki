// Package importer brings Jira issues and Confluence pages from Atlassian
// Cloud or Data Center (and Server) into a ProWiki space. Sign-in details are used only
// while the import runs and are never stored. Every imported issue, comment
// and page is recorded, so running the same import again adds only what is
// new and an interrupted import can be resumed.
package importer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/outbound"
)

// Sources that can be imported.
const (
	SourceJira       = "jira"
	SourceConfluence = "confluence"
)

// Editions of Jira and Confluence.
const (
	EditionCloud      = "cloud"
	EditionDataCenter = "datacenter"
)

// Request starts an import.
type Request struct {
	Source string `json:"source"`
	// Edition is cloud (the default) or datacenter, which also covers Server.
	Edition string `json:"edition"`
	Site    string `json:"site"`
	Email   string `json:"email"`
	Token   string `json:"token"`
	Key     string `json:"key"`
	SpaceID string `json:"spaceId"`
}

// Import is the record of an import run.
type Import struct {
	ID          string     `json:"id"`
	Source      string     `json:"source"`
	Site        string     `json:"site"`
	ExternalKey string     `json:"externalKey"`
	SpaceID     string     `json:"spaceId"`
	SpaceKey    string     `json:"spaceKey"`
	Status      string     `json:"status"`
	Created     int        `json:"created"`
	Skipped     int        `json:"skipped"`
	Warnings    []string   `json:"warnings"`
	Error       string     `json:"error"`
	CreatedBy   *string    `json:"createdBy"`
	StartedAt   time.Time  `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt"`
}

// Service runs imports.
type Service struct {
	Pool *pgxpool.Pool
	Log  *slog.Logger
	// AllowPrivate lets imports reach private addresses and plain http.
	AllowPrivate bool
	// HTTP overrides the outbound client (tests).
	HTTP *http.Client

	wg sync.WaitGroup
}

// Wait blocks until running imports finish (tests).
func (s *Service) Wait() { s.wg.Wait() }

const selectImport = `SELECT i.id, i.source, i.site, i.external_key, i.space_id, s.key, i.status, i.created, i.skipped,
	i.warnings, i.error, i.created_by, i.started_at, i.finished_at FROM imports i JOIN spaces s ON s.id = i.space_id`

// List returns the most recent imports.
func List(ctx context.Context, db identity.DB) ([]Import, error) {
	rows, err := db.Query(ctx, selectImport+` ORDER BY i.started_at DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Import])
}

// Get returns one import.
func Get(ctx context.Context, db identity.DB, id string) (Import, error) {
	rows, err := db.Query(ctx, selectImport+` WHERE i.id::text = $1`, id)
	if err != nil {
		return Import{}, err
	}
	im, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Import])
	if errors.Is(err, pgx.ErrNoRows) {
		return im, identity.ErrNotFound
	}
	return im, err
}

// MarkInterrupted fails imports that were running when the server stopped.
func MarkInterrupted(ctx context.Context, db identity.DB) error {
	_, err := db.Exec(ctx, `UPDATE imports SET status = 'failed', finished_at = now(),
		error = 'the server restarted during the import; start it again to continue' WHERE status = 'running'`)
	return err
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{identity.ErrInvalid}, a...)...)
}

// normalizeSite checks the site URL and returns it as scheme://host, with
// the path for Data Center, which often runs under one such as /jira.
func (s *Service) normalizeSite(raw string, keepPath bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return "", invalid("enter the site address, such as https://acme.atlassian.net")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && s.AllowPrivate) {
		return "", invalid("the site address must start with https://")
	}
	if keepPath {
		return u.Scheme + "://" + u.Host + strings.TrimRight(u.EscapedPath(), "/"), nil
	}
	return u.Scheme + "://" + u.Host, nil
}

func (s *Service) client(site, email, token string) *client {
	h := s.HTTP
	if h == nil {
		h = httpx.NewOutboundClient(60*time.Second, s.AllowPrivate)
	}
	return &client{site: site, email: email, token: token, http: h}
}

// Start checks the request and the connection, records the import and runs
// it in the background as the given user.
func (s *Service) Start(ctx context.Context, req Request, userID string) (Import, error) {
	req.Key = strings.TrimSpace(req.Key)
	if req.Source != SourceJira && req.Source != SourceConfluence {
		return Import{}, invalid("source must be jira or confluence")
	}
	if req.Edition == "" {
		req.Edition = EditionCloud
	}
	if req.Edition != EditionCloud && req.Edition != EditionDataCenter {
		return Import{}, invalid("edition must be cloud or datacenter")
	}
	dc := req.Edition == EditionDataCenter
	site, err := s.normalizeSite(req.Site, dc)
	if err != nil {
		return Import{}, err
	}
	if strings.TrimSpace(req.Token) == "" || (!dc && strings.TrimSpace(req.Email) == "") {
		if dc {
			return Import{}, invalid("enter a personal access token, or a username and password")
		}
		return Import{}, invalid("enter the account email and an API token")
	}
	if req.Key == "" || len(req.Key) > 255 {
		return Import{}, invalid("enter the project or space key")
	}
	var exists, running bool
	if err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM spaces WHERE id::text = $1 AND `+authz.ActiveSpace("spaces")+`),
		EXISTS (SELECT 1 FROM imports WHERE space_id::text = $1 AND status = 'running')`, req.SpaceID).Scan(&exists, &running); err != nil {
		return Import{}, err
	}
	if !exists {
		return Import{}, invalid("choose a space to import into")
	}
	if running {
		return Import{}, fmt.Errorf("%w: an import into this space is already running", identity.ErrConflict)
	}
	c := s.client(site, strings.TrimSpace(req.Email), strings.TrimSpace(req.Token))
	var job func(context.Context, *run) error
	switch req.Source {
	case SourceJira:
		var p jiraProject
		req.Key = strings.ToUpper(req.Key)
		if err := c.get(ctx, jiraAPI(dc)+"/project/"+url.PathEscape(req.Key), nil, &p); err != nil {
			return Import{}, connectErr("Jira project", req.Key, err)
		}
		req.Key = p.Key
		job = func(ctx context.Context, r *run) error { return r.jira(ctx, p) }
	case SourceConfluence:
		sp, err := confluenceSpace(ctx, c, req.Key, dc)
		if err != nil {
			return Import{}, connectErr("Confluence space", req.Key, err)
		}
		req.Key = sp.Key
		job = func(ctx context.Context, r *run) error { return r.confluence(ctx, sp) }
	}
	var id string
	if err := s.Pool.QueryRow(ctx, `INSERT INTO imports (source, site, external_key, space_id, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		req.Source, site, req.Key, req.SpaceID, userID).Scan(&id); err != nil {
		return Import{}, err
	}
	if err := audit.Record(ctx, s.Pool, audit.Entry{Action: "import.start", ObjectType: "import", ObjectID: id, SpaceID: &req.SpaceID,
		After: map[string]any{"source": req.Source, "site": site, "key": req.Key}}); err != nil {
		return Import{}, err
	}
	im, err := Get(ctx, s.Pool, id)
	if err != nil {
		return Import{}, err
	}
	// The import outlives the request and changes nothing anyone needs to
	// be told about one by one.
	bg := context.WithoutCancel(ctx)
	bg = audit.WithActor(bg, audit.Actor{ID: &userID, Type: audit.ActorUser, Source: audit.SourceImport})
	bg = notify.WithQuiet(outbound.WithQuiet(items.WithDepth(bg, items.MaxDepth)))
	r := &run{s: s, c: c, dc: dc, id: id, source: req.Source, site: site, spaceID: req.SpaceID, userID: userID, users: map[string]*string{}}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		err := job(bg, r)
		r.finish(bg, err)
	}()
	return im, nil
}

func connectErr(what, key string, err error) error {
	switch {
	case errors.Is(err, errAuth):
		return invalid("%s", errAuth.Error())
	case errors.Is(err, errNotFound):
		return invalid("%s %s was not found, or the account can't see it", what, key)
	default:
		return invalid("could not reach the site: %v", err)
	}
}

// run is one import in progress.
type run struct {
	s       *Service
	c       *client
	dc      bool // Data Center or Server
	id      string
	source  string
	site    string
	spaceID string
	userID  string

	// users maps an Atlassian account id to a ProWiki user id (nil when
	// there is no match).
	users map[string]*string
	names map[string]string
}

func (r *run) warn(ctx context.Context, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	if _, err := r.s.Pool.Exec(ctx, `UPDATE imports SET warnings = warnings[1:199] || $2::text WHERE id = $1`, r.id, msg); err != nil {
		r.s.Log.WarnContext(ctx, "could not record import warning", "error", err)
	}
}

func (r *run) count(ctx context.Context, created bool) {
	col := "skipped"
	if created {
		col = "created"
	}
	_, _ = r.s.Pool.Exec(ctx, `UPDATE imports SET `+col+` = `+col+` + 1 WHERE id = $1`, r.id)
}

func (r *run) finish(ctx context.Context, err error) {
	status, msg := "done", ""
	if err != nil {
		status, msg = "failed", err.Error()
		r.s.Log.WarnContext(ctx, "import failed", "import", r.id, "error", err)
	}
	if _, e := r.s.Pool.Exec(ctx, `UPDATE imports SET status = $2, error = $3, finished_at = now() WHERE id = $1`, r.id, status, msg); e != nil {
		r.s.Log.WarnContext(ctx, "could not finish import", "import", r.id, "error", e)
	}
	_ = audit.Record(ctx, r.s.Pool, audit.Entry{Action: "import.finish", ObjectType: "import", ObjectID: r.id, SpaceID: &r.spaceID,
		After: map[string]any{"status": status, "error": msg}})
}

// mapped returns the ProWiki object an external object was imported as, if
// it still exists.
func (r *run) mapped(ctx context.Context, objectType, externalID string) (string, bool) {
	var id string
	q := `SELECT o.object_id FROM import_objects o WHERE o.source = $1 AND o.site = $2 AND o.space_id = $3 AND o.object_type = $4
		AND o.external_id = $5 AND `
	switch objectType {
	case "item":
		q += `EXISTS (SELECT 1 FROM items i WHERE i.id = o.object_id AND i.deleted_at IS NULL)`
	case "page":
		q += `EXISTS (SELECT 1 FROM pages p WHERE p.id = o.object_id AND p.deleted_at IS NULL)`
	default:
		q += `EXISTS (SELECT 1 FROM comments c WHERE c.id = o.object_id AND c.deleted_at IS NULL)`
	}
	err := r.s.Pool.QueryRow(ctx, q, r.source, r.site, r.spaceID, objectType, externalID).Scan(&id)
	return id, err == nil
}

func (r *run) record(ctx context.Context, tx pgx.Tx, objectType, externalID, objectID, url string) error {
	_, err := tx.Exec(ctx, `INSERT INTO import_objects (source, site, space_id, external_id, object_type, object_id, url)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (source, site, space_id, object_type, external_id) DO UPDATE SET object_id = EXCLUDED.object_id, url = EXCLUDED.url`,
		r.source, r.site, r.spaceID, externalID, objectType, objectID, url)
	return err
}

// atlassianUser is how Jira and Confluence describe a person. Cloud has
// account ids; Jira Data Center has usernames and Confluence Data Center
// user keys.
type atlassianUser struct {
	AccountID   string `json:"accountId"`
	UserKey     string `json:"userKey"`
	Name        string `json:"name"`
	Username    string `json:"username"`
	Email       string `json:"emailAddress"`
	DisplayName string `json:"displayName"`
	PublicName  string `json:"publicName"`
	ConfEmail   string `json:"email"`
}

// id is the identifier mentions use.
func (u *atlassianUser) id() string {
	for _, s := range []string{u.AccountID, u.UserKey, u.Name, u.Username} {
		if s != "" {
			return s
		}
	}
	return ""
}

// user maps an Atlassian person to a ProWiki user by email, or else by a
// display name that only one active user has. Emails are often hidden by
// Atlassian privacy settings, so the name is the usual match.
func (r *run) user(ctx context.Context, u *atlassianUser) *string {
	if u == nil || u.id() == "" {
		return nil
	}
	key := u.id()
	if id, ok := r.users[key]; ok {
		return id
	}
	email := u.Email
	if email == "" {
		email = u.ConfEmail
	}
	name := u.DisplayName
	if name == "" {
		name = u.PublicName
	}
	if r.names == nil {
		r.names = map[string]string{}
	}
	r.names[key] = name
	var ids []string
	if email != "" {
		rows, err := r.s.Pool.Query(ctx, `SELECT id FROM users WHERE lower(email) = lower($1) AND status = 'active'`, email)
		if err == nil {
			ids, _ = pgx.CollectRows(rows, pgx.RowTo[string])
		}
	}
	if len(ids) == 0 && name != "" {
		rows, err := r.s.Pool.Query(ctx, `SELECT id FROM users WHERE lower(display_name) = lower($1) AND status = 'active' LIMIT 2`, name)
		if err == nil {
			ids, _ = pgx.CollectRows(rows, pgx.RowTo[string])
		}
	}
	var id *string
	if len(ids) == 1 {
		id = &ids[0]
	}
	r.users[key] = id
	return id
}

// mention resolves @mentions in documents. Unknown account ids are looked
// up on the site once.
func (r *run) mention(ctx context.Context, lookup func(ctx context.Context, accountID string) (*atlassianUser, error)) mentionFunc {
	return func(accountID string) (string, string, bool) {
		if accountID == "" {
			return "", "", false
		}
		if _, seen := r.users[accountID]; !seen {
			u, err := lookup(ctx, accountID)
			if err != nil || u == nil {
				r.users[accountID] = nil
			} else {
				u.AccountID = accountID
				r.user(ctx, u)
			}
		}
		id := r.users[accountID]
		if id == nil {
			return "", "", false
		}
		var name string
		_ = r.s.Pool.QueryRow(ctx, `SELECT display_name FROM users WHERE id = $1`, *id).Scan(&name)
		return *id, name, true
	}
}
