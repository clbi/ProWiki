// Package trackers syncs ProWiki items to issues in GitLab, GitHub and Azure
// DevOps. Product managers work on stories in ProWiki; a story sent to a
// tracker becomes an issue developers work on there. ProWiki keeps the
// issue's title, description and open/closed state up to date, and moves
// the item when the issue is closed or reopened (found by polling, so no
// public URL is needed).
package trackers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/httpx"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/outbound"
	"github.com/clbi/prowiki/internal/pages"
	"github.com/clbi/prowiki/internal/secretbox"
)

// Providers.
const (
	GitLab      = "gitlab"
	GitHub      = "github"
	AzureDevOps = "azure-devops"
)

// JobPush creates or updates the issue of an item.
const JobPush = "tracker.push"

// Connection links a space to a project in a tracker.
type Connection struct {
	ID           string     `json:"id"`
	SpaceID      string     `json:"spaceId"`
	Provider     string     `json:"provider"`
	Name         string     `json:"name"`
	BaseURL      string     `json:"baseUrl"`
	Project      string     `json:"project"`
	WorkItemType string     `json:"workItemType"`
	AutoTypes    []string   `json:"autoTypes"`
	Enabled      bool       `json:"enabled"`
	LastPolledAt *time.Time `json:"lastPolledAt"`
	LastError    string     `json:"lastError"`
	CreatedAt    time.Time  `json:"createdAt"`
	Linked       int        `json:"linked"`
	token        []byte
}

// Input creates or changes a connection. On change, an empty Token keeps
// the current one.
type Input struct {
	Provider     string   `json:"provider"`
	Name         string   `json:"name"`
	BaseURL      string   `json:"baseUrl"`
	Project      string   `json:"project"`
	WorkItemType string   `json:"workItemType"`
	Token        string   `json:"token"`
	AutoTypes    []string `json:"autoTypes"`
	Enabled      *bool    `json:"enabled"`
}

// Link is an item's issue.
type Link struct {
	ConnectionID   string    `json:"connectionId"`
	ConnectionName string    `json:"connectionName"`
	Provider       string    `json:"provider"`
	ExternalKey    string    `json:"externalKey"`
	URL            string    `json:"url"`
	State          string    `json:"state"`
	SyncedAt       time.Time `json:"syncedAt"`
}

// Service talks to trackers.
type Service struct {
	Pool *pgxpool.Pool
	Log  *slog.Logger
	Box  secretbox.Box
	// BaseURL is ProWiki's public URL, for links back from issues.
	BaseURL string
	// AllowPrivate lets connections reach private addresses and plain http.
	AllowPrivate bool
	// HTTP overrides the outbound client (tests).
	HTTP *http.Client
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{identity.ErrInvalid}, a...)...)
}

const selectConn = `SELECT c.id, c.space_id, c.provider, c.name, c.base_url, c.project, c.work_item_type, c.auto_types, c.enabled,
	c.last_polled_at, c.last_error, c.created_at, (SELECT count(*) FROM tracker_links l WHERE l.connection_id = c.id)::int, c.token_enc
	FROM tracker_connections c`

func scanConn(row pgx.CollectableRow) (Connection, error) {
	var c Connection
	err := row.Scan(&c.ID, &c.SpaceID, &c.Provider, &c.Name, &c.BaseURL, &c.Project, &c.WorkItemType, &c.AutoTypes, &c.Enabled,
		&c.LastPolledAt, &c.LastError, &c.CreatedAt, &c.Linked, &c.token)
	return c, err
}

// List returns a space's connections.
func List(ctx context.Context, db identity.DB, spaceID string) ([]Connection, error) {
	rows, err := db.Query(ctx, selectConn+` WHERE c.space_id = $1 ORDER BY c.created_at`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanConn)
}

// Get returns a connection of a space.
func Get(ctx context.Context, db identity.DB, spaceID, id string) (Connection, error) {
	rows, err := db.Query(ctx, selectConn+` WHERE c.space_id = $1 AND c.id::text = $2`, spaceID, id)
	if err != nil {
		return Connection{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanConn)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, identity.ErrNotFound
	}
	return c, err
}

var defaultBase = map[string]string{GitLab: "https://gitlab.com", GitHub: "https://api.github.com"}

func (s *Service) normalize(in *Input) error {
	in.Name, in.Project, in.WorkItemType = strings.TrimSpace(in.Name), strings.Trim(strings.TrimSpace(in.Project), "/"), strings.TrimSpace(in.WorkItemType)
	if in.Provider != GitLab && in.Provider != GitHub && in.Provider != AzureDevOps {
		return invalid("provider must be gitlab, github or azure-devops")
	}
	base := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if base == "" {
		base = defaultBase[in.Provider]
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" {
		if in.Provider == AzureDevOps {
			return invalid("enter the organization URL, such as https://dev.azure.com/acme")
		}
		return invalid("enter the server address, such as %s", defaultBase[in.Provider])
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && s.AllowPrivate) {
		return invalid("the address must start with https://")
	}
	in.BaseURL = u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/")
	if in.Project == "" || len(in.Project) > 300 {
		return invalid("enter the project")
	}
	if in.Provider == GitHub && strings.Count(in.Project, "/") != 1 {
		return invalid("enter the repository as owner/name")
	}
	if in.Provider != AzureDevOps {
		in.WorkItemType = ""
	} else if in.WorkItemType == "" {
		in.WorkItemType = "User Story"
	}
	if in.Name == "" {
		in.Name = in.Project
	}
	if len(in.Name) > 200 {
		in.Name = in.Name[:200]
	}
	var types []string
	for _, t := range in.AutoTypes {
		if t = strings.TrimSpace(t); t != "" && !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	in.AutoTypes = types
	if in.AutoTypes == nil {
		in.AutoTypes = []string{}
	}
	return nil
}

func (s *Service) client(provider, base, project, itemType, token string) provider {
	h := s.HTTP
	if h == nil {
		h = httpx.NewOutboundClient(30*time.Second, s.AllowPrivate)
	}
	switch provider {
	case GitLab:
		return newGitLab(h, base, project, token)
	case GitHub:
		return newGitHub(h, base, project, token)
	default:
		return newAzure(h, base, project, itemType, token)
	}
}

func (s *Service) providerFor(c Connection) (provider, error) {
	tok, err := s.Box.Open(c.token, []byte(c.ID))
	if err != nil {
		return nil, err
	}
	return s.client(c.Provider, c.BaseURL, c.Project, c.WorkItemType, string(tok)), nil
}

func checkErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errAuth):
		return invalid("%s", errAuth.Error())
	case errors.Is(err, errMissing):
		return invalid("the project was not found, or the token has no access to it")
	default:
		return invalid("could not reach the server: %v", err)
	}
}

// Create checks the connection with the token and saves it.
func (s *Service) Create(ctx context.Context, spaceID, userID string, in Input) (Connection, error) {
	if !s.Box.Enabled() {
		return Connection{}, invalid("%s", secretbox.ErrNoKey.Error())
	}
	if err := s.normalize(&in); err != nil {
		return Connection{}, err
	}
	if strings.TrimSpace(in.Token) == "" {
		return Connection{}, invalid("enter an access token")
	}
	if err := checkErr(s.client(in.Provider, in.BaseURL, in.Project, in.WorkItemType, strings.TrimSpace(in.Token)).check(ctx)); err != nil {
		return Connection{}, err
	}
	var id string
	if err := s.Pool.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		return Connection{}, err
	}
	sealed, err := s.Box.Seal([]byte(strings.TrimSpace(in.Token)), []byte(id))
	if err != nil {
		return Connection{}, err
	}
	enabled := in.Enabled == nil || *in.Enabled
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO tracker_connections (id, space_id, provider, name, base_url, project, work_item_type, token_enc,
			auto_types, enabled, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			id, spaceID, in.Provider, in.Name, in.BaseURL, in.Project, in.WorkItemType, sealed, in.AutoTypes, enabled, userID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "tracker.create", ObjectType: "tracker_connection", ObjectID: id, SpaceID: &spaceID,
			After: map[string]any{"provider": in.Provider, "baseUrl": in.BaseURL, "project": in.Project, "autoTypes": in.AutoTypes}})
	})
	if err != nil {
		return Connection{}, err
	}
	return Get(ctx, s.Pool, spaceID, id)
}

// Update changes a connection's name, automatic types, enabled flag and,
// when given, token. The provider, server and project stay.
func (s *Service) Update(ctx context.Context, spaceID, id string, in Input) (Connection, error) {
	c, err := Get(ctx, s.Pool, spaceID, id)
	if err != nil {
		return Connection{}, err
	}
	in.Provider, in.BaseURL, in.Project, in.WorkItemType = c.Provider, c.BaseURL, c.Project, c.WorkItemType
	if err := s.normalize(&in); err != nil {
		return Connection{}, err
	}
	token := c.token
	if t := strings.TrimSpace(in.Token); t != "" {
		if err := checkErr(s.client(c.Provider, c.BaseURL, c.Project, c.WorkItemType, t).check(ctx)); err != nil {
			return Connection{}, err
		}
		if token, err = s.Box.Seal([]byte(t), []byte(c.ID)); err != nil {
			return Connection{}, invalid("%s", err.Error())
		}
	}
	enabled := c.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE tracker_connections SET name = $2, auto_types = $3, enabled = $4, token_enc = $5,
			last_error = CASE WHEN $6 THEN '' ELSE last_error END WHERE id = $1`,
			id, in.Name, in.AutoTypes, enabled, token, strings.TrimSpace(in.Token) != ""); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "tracker.update", ObjectType: "tracker_connection", ObjectID: id, SpaceID: &spaceID,
			After: map[string]any{"name": in.Name, "autoTypes": in.AutoTypes, "enabled": enabled, "tokenChanged": strings.TrimSpace(in.Token) != ""}})
	})
	if err != nil {
		return Connection{}, err
	}
	return Get(ctx, s.Pool, spaceID, id)
}

// Delete removes a connection and its links; the issues stay.
func Delete(ctx context.Context, db identity.DB, spaceID, id string) error {
	tag, err := db.Exec(ctx, `DELETE FROM tracker_connections WHERE space_id = $1 AND id::text = $2`, spaceID, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return identity.ErrNotFound
	}
	return audit.Record(ctx, db, audit.Entry{Action: "tracker.delete", ObjectType: "tracker_connection", ObjectID: id, SpaceID: &spaceID})
}

// GetLink returns an item's issue, or nil.
func GetLink(ctx context.Context, db identity.DB, itemID string) (*Link, error) {
	var l Link
	err := db.QueryRow(ctx, `SELECT l.connection_id, c.name, c.provider, l.external_key, l.url, l.state, l.synced_at
		FROM tracker_links l JOIN tracker_connections c ON c.id = l.connection_id WHERE l.item_id = $1`, itemID).
		Scan(&l.ConnectionID, &l.ConnectionName, &l.Provider, &l.ExternalKey, &l.URL, &l.State, &l.SyncedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &l, err
}

// Unlink stops syncing an item; the issue stays.
func Unlink(ctx context.Context, db identity.DB, it items.Item) error {
	if _, err := db.Exec(ctx, `DELETE FROM tracker_links WHERE item_id = $1`, it.ID); err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "tracker.unlink", ObjectType: "item", ObjectID: it.ID, SpaceID: &it.SpaceID,
		Metadata: map[string]any{"key": it.Key}})
}

// Send creates the item's issue in the connection's project now, or updates
// the issue it already has.
func (s *Service) Send(ctx context.Context, it items.Item, connectionID string) (*Link, error) {
	if l, err := GetLink(ctx, s.Pool, it.ID); err != nil {
		return nil, err
	} else if l != nil && l.ConnectionID != connectionID {
		return nil, fmt.Errorf("%w: %s is already synced to %s %s", identity.ErrConflict, it.Key, l.ConnectionName, l.ExternalKey)
	}
	c, err := Get(ctx, s.Pool, it.SpaceID, connectionID)
	if err != nil {
		if errors.Is(err, identity.ErrNotFound) {
			return nil, invalid("unknown connection")
		}
		return nil, err
	}
	if !c.Enabled {
		return nil, invalid("the connection %s is turned off", c.Name)
	}
	if err := s.push(ctx, it.ID, c.ID); err != nil {
		return nil, checkErr(err)
	}
	return GetLink(ctx, s.Pool, it.ID)
}

func (s *Service) itemURL(it items.Item) string {
	return strings.TrimRight(s.BaseURL, "/") + "/spaces/" + url.PathEscape(it.SpaceKey) + "/items/" + url.PathEscape(it.Key)
}

func (s *Service) input(it items.Item) IssueInput {
	link := s.itemURL(it)
	md := pages.ToMarkdown(it.Description)
	html := pages.ToHTML(it.Description)
	if md != "" {
		md += "\n\n---\n"
	}
	md += "_Synced from ProWiki: [" + it.Key + "](" + link + ")_"
	html += `<hr><p><em>Synced from ProWiki: <a href="` + link + `">` + it.Key + `</a></em></p>`
	return IssueInput{Title: it.Title, Markdown: md, HTML: html, Labels: it.Labels, Closed: it.StatusCategory == items.CategoryDone}
}

// push creates or updates the issue of an item. connectionID is used when
// the item has no issue yet.
func (s *Service) push(ctx context.Context, itemID, connectionID string) error {
	it, err := items.Get(ctx, s.Pool, itemID)
	if errors.Is(err, identity.ErrNotFound) {
		return nil // deleted since
	}
	if err != nil {
		return err
	}
	var externalID string
	err = s.Pool.QueryRow(ctx, `SELECT connection_id, external_id FROM tracker_links WHERE item_id = $1`, it.ID).Scan(&connectionID, &externalID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if connectionID == "" {
		return nil // unlinked since
	}
	c, err := Get(ctx, s.Pool, it.SpaceID, connectionID)
	if errors.Is(err, identity.ErrNotFound) || (err == nil && !c.Enabled) {
		return nil
	}
	if err != nil {
		return err
	}
	p, err := s.providerFor(c)
	if err != nil {
		s.setError(ctx, c.ID, err)
		return err
	}
	in := s.input(it)
	var is Issue
	if externalID == "" {
		is, err = p.create(ctx, in)
	} else {
		is, err = p.update(ctx, externalID, in)
	}
	if err != nil {
		s.setError(ctx, c.ID, fmt.Errorf("%s: %w", it.Key, err))
		return err
	}
	state := "open"
	if is.Closed {
		state = "closed"
	}
	if externalID == "" {
		// Record the link straight away, so a failure after this point never
		// creates a second issue. A racing push may have linked it first.
		tag, err := s.Pool.Exec(ctx, `INSERT INTO tracker_links (item_id, connection_id, external_id, external_key, url, state)
			VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING`, it.ID, c.ID, is.ID, is.Key, is.URL, state)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			if err := audit.Record(ctx, s.Pool, audit.Entry{Action: "tracker.link", ObjectType: "item", ObjectID: it.ID, SpaceID: &it.SpaceID,
				Metadata: map[string]any{"key": it.Key, "provider": c.Provider, "issue": is.Key, "url": is.URL}}); err != nil {
				s.Log.WarnContext(ctx, "could not audit tracker link", "item", it.Key, "error", err)
			}
		}
	} else if _, err := s.Pool.Exec(ctx, `UPDATE tracker_links SET state = $2, synced_at = now(), url = coalesce(nullif($3, ''), url)
		WHERE item_id = $1`, it.ID, state, is.URL); err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `UPDATE tracker_connections SET last_error = '' WHERE id = $1 AND last_error <> ''`, c.ID)
	return err
}

func (s *Service) setError(ctx context.Context, connectionID string, err error) {
	msg := err.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	_, _ = s.Pool.Exec(ctx, `UPDATE tracker_connections SET last_error = $2 WHERE id = $1`, connectionID, msg)
}

type pushJob struct {
	ItemID       string `json:"itemId"`
	ConnectionID string `json:"connectionId"`
}

// HandlePush is the job handler for JobPush.
func (s *Service) HandlePush() jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		var p pushJob
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return s.push(audit.WithActor(ctx, audit.SystemActor), p.ItemID, p.ConnectionID)
	}
}

type fromSyncKey struct{}

func init() {
	items.OnChange(onChange)
}

// onChange queues a push when a synced item changes, or when a new item's
// type is sent to a tracker automatically. Deletes and comments are not
// sent: a deleted item's issue stays as it is in the tracker.
func onChange(ctx context.Context, db identity.DB, c items.ItemChange) error {
	// Changes made by the sync itself, and bulk changes such as an import,
	// are not sent.
	if v, _ := ctx.Value(fromSyncKey{}).(bool); v || outbound.Quiet(ctx) {
		return nil
	}
	it := c.Item
	switch c.Kind {
	case items.ChangeCreated:
		var connID string
		err := db.QueryRow(ctx, `SELECT id FROM tracker_connections WHERE space_id = $1 AND enabled AND $2 = ANY (auto_types)
			ORDER BY created_at LIMIT 1`, it.SpaceID, it.TypeKey).Scan(&connID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return jobs.Enqueue(ctx, db, JobPush, pushJob{ItemID: it.ID, ConnectionID: connID})
	case items.ChangeUpdated:
		if !slices.ContainsFunc(c.Fields(), func(f string) bool {
			return f == "title" || f == "description" || f == "labels"
		}) {
			return nil
		}
	case items.ChangeTransitioned:
	default:
		return nil
	}
	var linked bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tracker_links WHERE item_id = $1)`, it.ID).Scan(&linked); err != nil || !linked {
		return err
	}
	return jobs.Enqueue(ctx, db, JobPush, pushJob{ItemID: it.ID})
}

// Poll reads the state of linked issues and moves items whose issue was
// closed or reopened in the tracker.
func (s *Service) Poll(ctx context.Context) {
	ctx = audit.WithActor(ctx, audit.SystemActor)
	rows, err := s.Pool.Query(ctx, selectConn+` WHERE c.enabled AND EXISTS (SELECT 1 FROM tracker_links l WHERE l.connection_id = c.id)`)
	if err != nil {
		s.Log.WarnContext(ctx, "could not list tracker connections", "error", err)
		return
	}
	conns, err := pgx.CollectRows(rows, scanConn)
	if err != nil {
		s.Log.WarnContext(ctx, "could not list tracker connections", "error", err)
		return
	}
	for _, c := range conns {
		if err := s.pollConnection(ctx, c); err != nil && ctx.Err() == nil {
			s.Log.WarnContext(ctx, "tracker poll failed", "connection", c.ID, "error", err)
			s.setError(ctx, c.ID, err)
		}
	}
}

type linkRow struct {
	ItemID, ExternalID, State string
}

func (s *Service) pollConnection(ctx context.Context, c Connection) error {
	p, err := s.providerFor(c)
	if err != nil {
		return err
	}
	started := time.Now()
	rows, err := s.Pool.Query(ctx, `SELECT item_id, external_id, state FROM tracker_links WHERE connection_id = $1`, c.ID)
	if err != nil {
		return err
	}
	links, err := pgx.CollectRows(rows, pgx.RowToStructByPos[linkRow])
	if err != nil {
		return err
	}
	byID := map[string]linkRow{}
	ids := make([]string, 0, len(links))
	for _, l := range links {
		byID[l.ExternalID] = l
		ids = append(ids, l.ExternalID)
	}
	var since time.Time
	if c.LastPolledAt != nil {
		since = c.LastPolledAt.Add(-2 * time.Minute)
	}
	issues, err := p.fetch(ctx, ids, since)
	if err != nil {
		return err
	}
	var problems []string
	for _, is := range issues {
		l, ok := byID[is.ID]
		if !ok {
			continue
		}
		state := "open"
		if is.Closed {
			state = "closed"
		}
		if state == l.State {
			continue
		}
		if err := s.applyState(ctx, l.ItemID, is.Closed, state); err != nil {
			problems = append(problems, err.Error())
		}
	}
	msg := strings.Join(problems, "; ")
	if len(msg) > 500 {
		msg = msg[:500]
	}
	_, err = s.Pool.Exec(ctx, `UPDATE tracker_connections SET last_polled_at = $2, last_error = $3 WHERE id = $1`, c.ID, started, msg)
	return err
}

// applyState moves an item to the first done status when its issue was
// closed, or back to work when it was reopened.
func (s *Service) applyState(ctx context.Context, itemID string, closed bool, state string) error {
	ctx = context.WithValue(audit.WithActor(ctx, audit.SystemActor), fromSyncKey{}, true)
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE tracker_links SET state = $2, synced_at = now() WHERE item_id = $1`, itemID, state); err != nil {
			return err
		}
		it, err := items.Get(ctx, tx, itemID)
		if errors.Is(err, identity.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		isDone := it.StatusCategory == items.CategoryDone
		if isDone == closed {
			return nil
		}
		var wfID string
		if err := tx.QueryRow(ctx, `SELECT workflow_id FROM item_types WHERE id = $1`, it.TypeID).Scan(&wfID); err != nil {
			return err
		}
		wf, err := items.GetWorkflow(ctx, tx, wfID)
		if err != nil {
			return err
		}
		want := []string{items.CategoryDone}
		if !closed {
			want = []string{items.CategoryInProgress, items.CategoryTodo}
		}
		for _, cat := range want {
			for _, st := range wf.Statuses {
				if st.Category == cat {
					if _, err := items.Move(ctx, tx, it.ID, st.ID, authz.RoleAdmin); err != nil {
						return fmt.Errorf("%s: %w", it.Key, err)
					}
					return nil
				}
			}
		}
		return nil
	})
}
