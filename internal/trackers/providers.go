package trackers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Issue is the state of an issue or work item in the other system.
type Issue struct {
	ID        string // used in API calls: GitLab iid, GitHub number, Azure DevOps id
	Key       string // shown to people, such as "#12"
	URL       string
	Closed    bool
	UpdatedAt time.Time
}

// IssueInput is what ProWiki writes to an issue.
type IssueInput struct {
	Title    string
	Markdown string
	HTML     string
	Labels   []string
	Closed   bool
}

type provider interface {
	check(ctx context.Context) error
	create(ctx context.Context, in IssueInput) (Issue, error)
	update(ctx context.Context, id string, in IssueInput) (Issue, error)
	// fetch returns the current state of the given issues; issues not
	// changed since the time may be left out.
	fetch(ctx context.Context, ids []string, since time.Time) ([]Issue, error)
}

// errAuth is a rejected token.
var errAuth = errors.New("the token was rejected or lacks access")

// errMissing is a project or issue that doesn't exist or can't be seen.
var errMissing = errors.New("not found, or the token has no access")

type rest struct {
	http   *http.Client
	header func(*http.Request)
}

func (r rest) do(ctx context.Context, method, u, contentType string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	if body != nil {
		if contentType == "" {
			contentType = "application/json"
		}
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	r.header(req)
	res, err := r.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return errAuth
	case res.StatusCode == http.StatusNotFound:
		return errMissing
	case res.StatusCode >= 300:
		b, _ := io.ReadAll(io.LimitReader(res.Body, 500))
		return fmt.Errorf("%s %s: %s %s", method, req.URL.Path, res.Status, strings.TrimSpace(string(b)))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out)
}

// ---- GitLab ----

type gitlab struct {
	rest
	base    string // https://gitlab.com
	project string // group/project or numeric id
}

func newGitLab(h *http.Client, base, project, token string) *gitlab {
	return &gitlab{rest: rest{http: h, header: func(r *http.Request) { r.Header.Set("PRIVATE-TOKEN", token) }}, base: base, project: project}
}

func (g *gitlab) projectURL() string {
	return g.base + "/api/v4/projects/" + strings.ReplaceAll(url.PathEscape(g.project), "/", "%2F")
}

type glIssue struct {
	IID       int64     `json:"iid"`
	WebURL    string    `json:"web_url"`
	State     string    `json:"state"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (i glIssue) issue() Issue {
	id := strconv.FormatInt(i.IID, 10)
	return Issue{ID: id, Key: "#" + id, URL: i.WebURL, Closed: i.State == "closed", UpdatedAt: i.UpdatedAt}
}

func (g *gitlab) check(ctx context.Context) error {
	return g.do(ctx, http.MethodGet, g.projectURL(), "", nil, &struct{}{})
}

func (g *gitlab) create(ctx context.Context, in IssueInput) (Issue, error) {
	var out glIssue
	err := g.do(ctx, http.MethodPost, g.projectURL()+"/issues", "", map[string]any{
		"title": in.Title, "description": in.Markdown, "labels": strings.Join(in.Labels, ","),
	}, &out)
	if err == nil && in.Closed {
		return g.update(ctx, strconv.FormatInt(out.IID, 10), in)
	}
	return out.issue(), err
}

func (g *gitlab) update(ctx context.Context, id string, in IssueInput) (Issue, error) {
	event := "reopen"
	if in.Closed {
		event = "close"
	}
	var out glIssue
	err := g.do(ctx, http.MethodPut, g.projectURL()+"/issues/"+url.PathEscape(id), "", map[string]any{
		"title": in.Title, "description": in.Markdown, "state_event": event,
	}, &out)
	return out.issue(), err
}

func (g *gitlab) fetch(ctx context.Context, ids []string, since time.Time) ([]Issue, error) {
	var all []Issue
	for start := 0; start < len(ids); start += 100 {
		q := url.Values{"per_page": {"100"}, "scope": {"all"}}
		for _, id := range ids[start:min(start+100, len(ids))] {
			q.Add("iids[]", id)
		}
		if !since.IsZero() {
			q.Set("updated_after", since.UTC().Format(time.RFC3339))
		}
		var page []glIssue
		if err := g.do(ctx, http.MethodGet, g.projectURL()+"/issues?"+q.Encode(), "", nil, &page); err != nil {
			return nil, err
		}
		for _, i := range page {
			all = append(all, i.issue())
		}
	}
	return all, nil
}

// ---- GitHub ----

type github struct {
	rest
	base string // https://api.github.com, or https://host/api/v3
	repo string // owner/name
}

func newGitHub(h *http.Client, base, repo, token string) *github {
	return &github{rest: rest{http: h, header: func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}}, base: base, repo: repo}
}

func (g *github) repoURL() string {
	owner, name, _ := strings.Cut(g.repo, "/")
	return g.base + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

type ghIssue struct {
	Number      int64     `json:"number"`
	HTMLURL     string    `json:"html_url"`
	State       string    `json:"state"`
	UpdatedAt   time.Time `json:"updated_at"`
	PullRequest any       `json:"pull_request"`
}

func (i ghIssue) issue() Issue {
	id := strconv.FormatInt(i.Number, 10)
	return Issue{ID: id, Key: "#" + id, URL: i.HTMLURL, Closed: i.State == "closed", UpdatedAt: i.UpdatedAt}
}

func (g *github) check(ctx context.Context) error {
	var repo struct {
		HasIssues bool `json:"has_issues"`
	}
	if err := g.do(ctx, http.MethodGet, g.repoURL(), "", nil, &repo); err != nil {
		return err
	}
	if !repo.HasIssues {
		return errors.New("issues are turned off for this repository")
	}
	return nil
}

func (g *github) create(ctx context.Context, in IssueInput) (Issue, error) {
	var out ghIssue
	body := map[string]any{"title": in.Title, "body": in.Markdown}
	if len(in.Labels) > 0 {
		body["labels"] = in.Labels
	}
	err := g.do(ctx, http.MethodPost, g.repoURL()+"/issues", "", body, &out)
	if err == nil && in.Closed {
		return g.update(ctx, strconv.FormatInt(out.Number, 10), in)
	}
	return out.issue(), err
}

func (g *github) update(ctx context.Context, id string, in IssueInput) (Issue, error) {
	state := "open"
	if in.Closed {
		state = "closed"
	}
	var out ghIssue
	err := g.do(ctx, http.MethodPatch, g.repoURL()+"/issues/"+url.PathEscape(id), "", map[string]any{
		"title": in.Title, "body": in.Markdown, "state": state,
	}, &out)
	return out.issue(), err
}

func (g *github) fetch(ctx context.Context, ids []string, since time.Time) ([]Issue, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var all []Issue
	q := url.Values{"state": {"all"}, "per_page": {"100"}, "sort": {"updated"}, "direction": {"desc"}}
	if !since.IsZero() {
		q.Set("since", since.UTC().Format(time.RFC3339))
	}
	for page := 1; page <= 50; page++ {
		q.Set("page", strconv.Itoa(page))
		var list []ghIssue
		if err := g.do(ctx, http.MethodGet, g.repoURL()+"/issues?"+q.Encode(), "", nil, &list); err != nil {
			return nil, err
		}
		for _, i := range list {
			if i.PullRequest == nil && want[strconv.FormatInt(i.Number, 10)] {
				all = append(all, i.issue())
			}
		}
		if len(list) < 100 {
			break
		}
	}
	return all, nil
}

// ---- Azure DevOps ----

type azure struct {
	rest
	base     string // https://dev.azure.com/org
	project  string
	itemType string // such as "User Story"

	states *adoStates
}

type adoStates struct {
	closed, open string
	completed    map[string]bool
}

func newAzure(h *http.Client, base, project, itemType, token string) *azure {
	if itemType == "" {
		itemType = "User Story"
	}
	return &azure{rest: rest{http: h, header: func(r *http.Request) { r.SetBasicAuth("", token) }}, base: base, project: project, itemType: itemType}
}

const adoVersion = "api-version=7.1"

func (a *azure) projectURL() string { return a.base + "/" + url.PathEscape(a.project) }

// loadStates finds the states that close and reopen work items of the type.
func (a *azure) loadStates(ctx context.Context) (*adoStates, error) {
	if a.states != nil {
		return a.states, nil
	}
	var res struct {
		Value []struct {
			Name     string `json:"name"`
			Category string `json:"category"`
		} `json:"value"`
	}
	if err := a.do(ctx, http.MethodGet, a.projectURL()+"/_apis/wit/workitemtypes/"+url.PathEscape(a.itemType)+"/states?"+adoVersion, "", nil, &res); err != nil {
		return nil, err
	}
	st := &adoStates{completed: map[string]bool{}}
	for _, s := range res.Value {
		switch s.Category {
		case "Completed":
			st.completed[s.Name] = true
			if st.closed == "" {
				st.closed = s.Name
			}
		case "InProgress":
			if st.open == "" {
				st.open = s.Name
			}
		case "Proposed":
			if st.open == "" {
				st.open = s.Name
			}
		}
	}
	if st.closed == "" || st.open == "" {
		return nil, fmt.Errorf("the work item type %q has no done or active state", a.itemType)
	}
	a.states = st
	return st, nil
}

type adoItem struct {
	ID     int64 `json:"id"`
	Fields struct {
		State   string    `json:"System.State"`
		Changed time.Time `json:"System.ChangedDate"`
	} `json:"fields"`
}

func (a *azure) issue(w adoItem, st *adoStates) Issue {
	id := strconv.FormatInt(w.ID, 10)
	return Issue{ID: id, Key: id, URL: a.projectURL() + "/_workitems/edit/" + id, Closed: st.completed[w.Fields.State], UpdatedAt: w.Fields.Changed}
}

func (a *azure) check(ctx context.Context) error {
	_, err := a.loadStates(ctx)
	return err
}

func (a *azure) patch(in IssueInput, st *adoStates, withState bool) []map[string]any {
	ops := []map[string]any{
		{"op": "add", "path": "/fields/System.Title", "value": in.Title},
		{"op": "add", "path": "/fields/System.Description", "value": in.HTML},
	}
	if len(in.Labels) > 0 {
		ops = append(ops, map[string]any{"op": "add", "path": "/fields/System.Tags", "value": strings.Join(in.Labels, "; ")})
	}
	if withState {
		state := st.open
		if in.Closed {
			state = st.closed
		}
		ops = append(ops, map[string]any{"op": "add", "path": "/fields/System.State", "value": state})
	}
	return ops
}

func (a *azure) create(ctx context.Context, in IssueInput) (Issue, error) {
	st, err := a.loadStates(ctx)
	if err != nil {
		return Issue{}, err
	}
	var out adoItem
	err = a.do(ctx, http.MethodPost, a.projectURL()+"/_apis/wit/workitems/$"+url.PathEscape(a.itemType)+"?"+adoVersion,
		"application/json-patch+json", a.patch(in, st, false), &out)
	if err == nil && in.Closed {
		return a.update(ctx, strconv.FormatInt(out.ID, 10), in)
	}
	return a.issue(out, st), err
}

func (a *azure) update(ctx context.Context, id string, in IssueInput) (Issue, error) {
	st, err := a.loadStates(ctx)
	if err != nil {
		return Issue{}, err
	}
	// Leave the state alone when it already matches, so a "Resolved" or
	// "Closed" item isn't moved between done states.
	var cur adoItem
	if err := a.do(ctx, http.MethodGet, a.base+"/_apis/wit/workitems/"+url.PathEscape(id)+"?fields=System.State,System.ChangedDate&"+adoVersion, "", nil, &cur); err != nil {
		return Issue{}, err
	}
	var out adoItem
	err = a.do(ctx, http.MethodPatch, a.base+"/_apis/wit/workitems/"+url.PathEscape(id)+"?"+adoVersion,
		"application/json-patch+json", a.patch(in, st, st.completed[cur.Fields.State] != in.Closed), &out)
	return a.issue(out, st), err
}

func (a *azure) fetch(ctx context.Context, ids []string, _ time.Time) ([]Issue, error) {
	st, err := a.loadStates(ctx)
	if err != nil {
		return nil, err
	}
	var all []Issue
	for start := 0; start < len(ids); start += 200 {
		q := "ids=" + url.QueryEscape(strings.Join(ids[start:min(start+200, len(ids))], ",")) +
			"&fields=System.State,System.ChangedDate&errorPolicy=omit&" + adoVersion
		var res struct {
			Value []*adoItem `json:"value"`
		}
		if err := a.do(ctx, http.MethodGet, a.base+"/_apis/wit/workitems?"+q, "", nil, &res); err != nil {
			return nil, err
		}
		for _, w := range res.Value {
			if w != nil {
				all = append(all, a.issue(*w, st))
			}
		}
	}
	return all, nil
}
