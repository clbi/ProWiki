// Package graphsync reads group memberships from Microsoft Graph for Entra ID
// sign-in providers (backlog Later: Graph-based group sync).
//
// The group mappings say which Entra groups grant which ProWiki groups.
// Every hour Sync reads the transitive user members of the mapped Entra
// groups and sets the sign-in ("idp") memberships of the ProWiki groups to
// match, so people get and lose access without signing in again. At sign-in,
// when Entra leaves the groups claim out because a user is in too many
// groups, UserGroups reads the user's groups instead.
//
// ProWiki uses its own app registration with the client credentials flow. The
// app needs the application permission GroupMember.Read.All (admin consent).
package graphsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/settings"
)

// Provider is an Entra sign-in provider with Graph sync turned on.
type Provider struct {
	ID           string
	TenantID     string
	ClientID     string
	ClientSecret string
}

// Syncer talks to Microsoft Graph.
type Syncer struct {
	Pool      *pgxpool.Pool
	Log       *slog.Logger
	Providers []Provider
	// ProvidersFunc, when set, returns the providers in effect instead, so
	// providers added in the app are synced too.
	ProvidersFunc func() []Provider
	// HTTP defaults to a client with a 30 second timeout.
	HTTP *http.Client
	// LoginURL and GraphURL can point at a test server.
	LoginURL string
	GraphURL string

	mu     sync.Mutex
	tokens map[string]cachedToken
	runMu  sync.Mutex
}

type cachedToken struct {
	value   string
	expires time.Time
}

// StatusKey is the app_settings key of the last sync result.
const StatusKey = "graph_sync"

// Status is the result of the last sync.
type Status struct {
	RanAt    time.Time `json:"ranAt"`
	OK       bool      `json:"ok"`
	Error    string    `json:"error,omitempty"`
	Groups   int       `json:"groups"`
	Added    int       `json:"added"`
	Removed  int       `json:"removed"`
	Duration string    `json:"duration"`
}

// Enabled reports whether provider id syncs with Graph.
func (s *Syncer) Enabled(id string) bool {
	if s == nil {
		return false
	}
	_, ok := s.provider(id)
	return ok
}

// List returns the providers that sync with Graph.
func (s *Syncer) List() []Provider {
	if s == nil {
		return nil
	}
	if s.ProvidersFunc != nil {
		return s.ProvidersFunc()
	}
	return s.Providers
}

func (s *Syncer) provider(id string) (Provider, bool) {
	for _, p := range s.List() {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

func (s *Syncer) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (s *Syncer) loginURL() string {
	if s.LoginURL != "" {
		return strings.TrimSuffix(s.LoginURL, "/")
	}
	return "https://login.microsoftonline.com"
}

func (s *Syncer) graphURL() string {
	if s.GraphURL != "" {
		return strings.TrimSuffix(s.GraphURL, "/")
	}
	return "https://graph.microsoft.com/v1.0"
}

// token returns an app-only access token for Graph.
func (s *Syncer) token(ctx context.Context, p Provider) (string, error) {
	s.mu.Lock()
	if t, ok := s.tokens[p.ID]; ok && time.Now().Before(t.expires) {
		s.mu.Unlock()
		return t.value, nil
	}
	s.mu.Unlock()
	form := url.Values{"client_id": {p.ClientID}, "client_secret": {p.ClientSecret}, "grant_type": {"client_credentials"},
		"scope": {"https://graph.microsoft.com/.default"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.loginURL()+"/"+url.PathEscape(p.TenantID)+"/oauth2/v2.0/token",
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := s.client().Do(req)
	if err != nil {
		return "", fmt.Errorf("graph token: %w", err)
	}
	defer res.Body.Close()
	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil {
		return "", fmt.Errorf("graph token: %s", res.Status)
	}
	if res.StatusCode != http.StatusOK || body.AccessToken == "" {
		return "", fmt.Errorf("graph token: %s %s", body.Error, firstLine(body.Description))
	}
	s.mu.Lock()
	if s.tokens == nil {
		s.tokens = map[string]cachedToken{}
	}
	s.tokens[p.ID] = cachedToken{value: body.AccessToken, expires: time.Now().Add(time.Duration(max(body.ExpiresIn-120, 60)) * time.Second)}
	s.mu.Unlock()
	return body.AccessToken, nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(strings.TrimSuffix(line, "\r"))
}

// errNotFound is a Graph 404, such as a deleted group.
var errNotFound = errors.New("graph: not found")

// ids pages through a Graph collection and returns the object ids.
func (s *Syncer) ids(ctx context.Context, p Provider, next string) ([]string, error) {
	tok, err := s.token(ctx, p)
	if err != nil {
		return nil, err
	}
	var out []string
	for pages := 0; next != "" && pages < 500; pages++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, next, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		// OData casts such as /microsoft.graph.user need advanced queries.
		req.Header.Set("ConsistencyLevel", "eventual")
		res, err := s.client().Do(req)
		if err != nil {
			return nil, fmt.Errorf("graph: %w", err)
		}
		var body struct {
			Value []struct {
				ID string `json:"id"`
			} `json:"value"`
			Next  string `json:"@odata.nextLink"`
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		err = json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&body)
		res.Body.Close()
		switch {
		case res.StatusCode == http.StatusNotFound:
			return nil, errNotFound
		case res.StatusCode != http.StatusOK:
			return nil, fmt.Errorf("graph: %s %s %s", res.Status, body.Error.Code, body.Error.Message)
		case err != nil:
			return nil, fmt.Errorf("graph: %w", err)
		}
		for _, v := range body.Value {
			out = append(out, v.ID)
		}
		// Only follow links back to Graph, so the token goes nowhere else.
		if body.Next != "" && !strings.HasPrefix(body.Next, s.graphURL()+"/") {
			return nil, fmt.Errorf("graph: unexpected next link host")
		}
		next = body.Next
	}
	return out, nil
}

// UserGroups returns the ids of all groups the user is in, directly or
// through other groups. subject is the user's Entra object id.
func (s *Syncer) UserGroups(ctx context.Context, providerID, subject string) ([]string, error) {
	p, ok := s.provider(providerID)
	if !ok {
		return nil, errors.New("graph: sync is off for this provider")
	}
	return s.ids(ctx, p, s.graphURL()+"/users/"+url.PathEscape(subject)+"/transitiveMemberOf/microsoft.graph.group?$select=id&$top=999&$count=true")
}

func (s *Syncer) groupMembers(ctx context.Context, p Provider, groupID string) ([]string, error) {
	return s.ids(ctx, p, s.graphURL()+"/groups/"+url.PathEscape(groupID)+"/transitiveMembers/microsoft.graph.user?$select=id&$top=999&$count=true")
}

// Sync updates the sign-in memberships of every mapped group and saves the
// result as the status. Runs do not overlap.
func (s *Syncer) Sync(ctx context.Context) Status {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	start := time.Now()
	st := Status{RanAt: start.UTC(), OK: true}
	var problems []string
	for _, p := range s.List() {
		if err := s.syncProvider(ctx, p, &st); err != nil {
			problems = append(problems, p.ID+": "+err.Error())
		}
	}
	if len(problems) > 0 {
		st.OK, st.Error = false, strings.Join(problems, "; ")
		s.Log.WarnContext(ctx, "graph group sync had problems", "error", st.Error)
	}
	st.Duration = time.Since(start).Round(time.Millisecond).String()
	actx := audit.WithActor(ctx, audit.SystemActor)
	if err := settings.Set(actx, s.Pool, StatusKey, st, ""); err != nil && ctx.Err() == nil {
		s.Log.WarnContext(ctx, "could not save graph sync status", "error", err)
	}
	return st
}

// LastStatus returns the saved result of the last sync, if any.
func LastStatus(ctx context.Context, pool *pgxpool.Pool) (*Status, error) {
	var st Status
	if err := settings.Get(ctx, pool, StatusKey, &st); err != nil {
		return nil, err
	}
	if st.RanAt.IsZero() {
		return nil, nil
	}
	return &st, nil
}

func (s *Syncer) syncProvider(ctx context.Context, p Provider, st *Status) error {
	rows, err := s.Pool.Query(ctx, `SELECT external_group, group_id FROM group_mappings WHERE provider = $1`, p.ID)
	if err != nil {
		return err
	}
	type mapping struct{ External, GroupID string }
	maps, err := pgx.CollectRows(rows, pgx.RowToStructByPos[mapping])
	if err != nil {
		return err
	}
	// ProWiki group -> Entra object ids of its members.
	members := map[string]map[string]bool{}
	failed := map[string]bool{}
	var problems []string
	for _, m := range maps {
		if members[m.GroupID] == nil {
			members[m.GroupID] = map[string]bool{}
		}
		oids, err := s.groupMembers(ctx, p, m.External)
		if err != nil {
			// Leave the group alone rather than remove everyone.
			failed[m.GroupID] = true
			problems = append(problems, fmt.Sprintf("group %s: %v", m.External, err))
			continue
		}
		for _, o := range oids {
			members[m.GroupID][o] = true
		}
	}
	for groupID, oids := range members {
		if failed[groupID] {
			continue
		}
		list := make([]string, 0, len(oids))
		for o := range oids {
			list = append(list, o)
		}
		added, removed, err := s.apply(ctx, p.ID, groupID, list)
		if err != nil {
			return err
		}
		st.Groups++
		st.Added += added
		st.Removed += removed
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// apply sets the idp memberships of a group, for users who sign in with the
// provider, to the users with the given Entra object ids.
func (s *Syncer) apply(ctx context.Context, providerID, groupID string, oids []string) (added, removed int, err error) {
	ctx = audit.WithActor(ctx, audit.SystemActor)
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM group_members m WHERE m.group_id = $1 AND m.source = 'idp'
			AND EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = m.user_id AND i.provider = $2)
			AND NOT EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = m.user_id AND i.provider = $2 AND i.subject = ANY($3))`,
			groupID, providerID, oids)
		if err != nil {
			return err
		}
		removed = int(tag.RowsAffected())
		tag, err = tx.Exec(ctx, `INSERT INTO group_members (group_id, user_id, source)
			SELECT DISTINCT $1::uuid, i.user_id, 'idp' FROM user_identities i JOIN users u ON u.id = i.user_id
			WHERE i.provider = $2 AND i.subject = ANY($3) AND u.status = 'active'
			ON CONFLICT DO NOTHING`, groupID, providerID, oids)
		if err != nil {
			return err
		}
		added = int(tag.RowsAffected())
		if added == 0 && removed == 0 {
			return nil
		}
		return audit.Record(ctx, tx, audit.Entry{Action: "group.sync", ObjectType: "group", ObjectID: groupID,
			After: map[string]any{"added": added, "removed": removed}, Metadata: map[string]any{"provider": providerID, "source": "microsoft_graph"}})
	})
	return added, removed, err
}
