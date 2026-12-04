package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/pages"
)

type confSpace struct {
	ID         string `json:"id"`
	Key        string `json:"key"`
	Name       string `json:"name"`
	HomepageID string `json:"homepageId"`
}

type confPage struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	ParentID  string `json:"parentId"`
	Position  *int   `json:"position"`
	AuthorID  string `json:"authorId"`
	CreatedAt string `json:"createdAt"`
	Body      struct {
		ADF struct {
			Value string `json:"value"`
		} `json:"atlas_doc_format"`
	} `json:"body"`
	// storage is the Data Center body; author the Data Center creator.
	storage string
	author  *atlassianUser
}

// confDCPage is a page as Confluence Data Center's content API returns it.
type confDCPage struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Ancestors []struct {
		ID string `json:"id"`
	} `json:"ancestors"`
	History struct {
		CreatedBy   *atlassianUser `json:"createdBy"`
		CreatedDate string         `json:"createdDate"`
	} `json:"history"`
	Extensions struct {
		Position json.RawMessage `json:"position"`
	} `json:"extensions"`
	Body struct {
		Storage struct {
			Value string `json:"value"`
		} `json:"storage"`
	} `json:"body"`
}

func confluenceSpace(ctx context.Context, c *client, key string, dc bool) (confSpace, error) {
	if dc {
		var sp struct {
			ID   json.Number `json:"id"`
			Key  string      `json:"key"`
			Name string      `json:"name"`
		}
		if err := c.get(ctx, "/rest/api/space/"+url.PathEscape(key), nil, &sp); err != nil {
			return confSpace{}, err
		}
		return confSpace{ID: sp.ID.String(), Key: sp.Key, Name: sp.Name}, nil
	}
	var res struct {
		Results []confSpace `json:"results"`
	}
	if err := c.get(ctx, "/wiki/api/v2/spaces", url.Values{"keys": {key}}, &res); err != nil {
		return confSpace{}, err
	}
	for _, s := range res.Results {
		if strings.EqualFold(s.Key, key) {
			return s, nil
		}
	}
	return confSpace{}, errNotFound
}

func (r *run) confluenceUser(ctx context.Context, id string) (*atlassianUser, error) {
	var u atlassianUser
	var err error
	if r.dc {
		err = r.c.get(ctx, "/rest/api/user", url.Values{"key": {id}}, &u)
	} else {
		err = r.c.get(ctx, "/wiki/rest/api/user", url.Values{"accountId": {id}}, &u)
	}
	return &u, err
}

// confluenceDCPages reads a Data Center space's current pages with offsets.
func (r *run) confluenceDCPages(ctx context.Context, sp confSpace) ([]confPage, error) {
	var all []confPage
	const limit = 50
	for start := 0; start < 1_000_000; start += limit {
		var res struct {
			Results []confDCPage `json:"results"`
			Size    int          `json:"size"`
		}
		q := url.Values{"spaceKey": {sp.Key}, "type": {"page"}, "status": {"current"}, "start": {strconv.Itoa(start)},
			"limit": {strconv.Itoa(limit)}, "expand": {"body.storage,ancestors,history,extensions.position"}}
		if err := r.c.get(ctx, "/rest/api/content", q, &res); err != nil {
			return nil, fmt.Errorf("read pages: %w", err)
		}
		for _, d := range res.Results {
			p := confPage{ID: d.ID, Title: d.Title, CreatedAt: d.History.CreatedDate, storage: d.Body.Storage.Value, author: d.History.CreatedBy}
			if n := len(d.Ancestors); n > 0 {
				p.ParentID = d.Ancestors[n-1].ID
			}
			if pos, err := strconv.Atoi(strings.Trim(string(d.Extensions.Position), `"`)); err == nil {
				p.Position = &pos
			}
			all = append(all, p)
		}
		if len(res.Results) < limit {
			break
		}
	}
	return all, nil
}

// confluence imports the current pages of a space with their hierarchy.
// The space's home page becomes a root page and keeps its children.
func (r *run) confluence(ctx context.Context, sp confSpace) error {
	if r.dc {
		all, err := r.confluenceDCPages(ctx, sp)
		if err != nil {
			return err
		}
		return r.confluenceTree(ctx, all)
	}
	var all []confPage
	next := "/wiki/api/v2/spaces/" + url.PathEscape(sp.ID) + "/pages"
	q := url.Values{"body-format": {"atlas_doc_format"}, "limit": {"250"}, "status": {"current"}}
	for pagesRead := 0; next != "" && pagesRead < 10000; pagesRead++ {
		var res struct {
			Results []confPage `json:"results"`
			Links   struct {
				Next string `json:"next"`
			} `json:"_links"`
		}
		if err := r.c.get(ctx, next, q, &res); err != nil {
			return fmt.Errorf("read pages: %w", err)
		}
		all = append(all, res.Results...)
		next, q = res.Links.Next, nil
	}
	return r.confluenceTree(ctx, all)
}

// confluenceTree creates the pages, parents first.
func (r *run) confluenceTree(ctx context.Context, all []confPage) error {
	byID := map[string]bool{}
	for _, p := range all {
		byID[p.ID] = true
	}
	children := map[string][]confPage{}
	for _, p := range all {
		parent := p.ParentID
		if !byID[parent] {
			parent = "" // under a folder, whiteboard or a page we can't see
		}
		children[parent] = append(children[parent], p)
	}
	for _, list := range children {
		slices.SortStableFunc(list, func(a, b confPage) int {
			pa, pb := 1<<30, 1<<30
			if a.Position != nil {
				pa = *a.Position
			}
			if b.Position != nil {
				pb = *b.Position
			}
			if pa != pb {
				return pa - pb
			}
			return strings.Compare(a.Title, b.Title)
		})
	}
	mention := r.mention(ctx, r.confluenceUser)
	var walk func(parent string, parentPage *string) error
	walk = func(parent string, parentPage *string) error {
		for _, p := range children[parent] {
			id, err := r.confluencePage(ctx, mention, p, parentPage)
			if err != nil {
				if errors.Is(err, identity.ErrInvalid) {
					r.warn(ctx, "page %q skipped, with its children: %v", p.Title, err)
					continue
				}
				return fmt.Errorf("page %q: %w", p.Title, err)
			}
			if err := walk(p.ID, &id); err != nil {
				return err
			}
		}
		return nil
	}
	return walk("", nil)
}

func (r *run) confluencePage(ctx context.Context, mention mentionFunc, p confPage, parent *string) (string, error) {
	if id, ok := r.mapped(ctx, "page", p.ID); ok {
		r.count(ctx, false)
		return id, nil
	}
	author := r.userID
	if p.author != nil {
		if u := r.user(ctx, p.author); u != nil {
			author = *u
		}
	} else if p.AuthorID != "" {
		if _, seen := r.users[p.AuthorID]; !seen {
			mention(p.AuthorID)
		}
		if u := r.users[p.AuthorID]; u != nil {
			author = *u
		}
	}
	var body json.RawMessage
	if r.dc {
		body = ConvertStorage(p.storage, mention)
	} else {
		body = ConvertADF(json.RawMessage(p.Body.ADF.Value), mention)
	}
	title := strings.TrimSpace(p.Title)
	if title == "" {
		title = "Untitled"
	}
	if len(title) > 300 {
		title = title[:300]
	}
	link := r.site + "/wiki/pages/viewpage.action?pageId=" + url.QueryEscape(p.ID)
	if r.dc {
		link = r.site + "/pages/viewpage.action?pageId=" + url.QueryEscape(p.ID)
	}
	var id string
	err := pgx.BeginFunc(ctx, r.s.Pool, func(tx pgx.Tx) error {
		pg, err := pages.Create(ctx, tx, r.spaceID, author, pages.New{ParentID: parent, Title: title, Body: body})
		if err != nil {
			return err
		}
		id = pg.ID
		if t, err := time.Parse(time.RFC3339, p.CreatedAt); err == nil {
			if _, err := tx.Exec(ctx, `UPDATE pages SET created_at = $2 WHERE id = $1`, id, t); err != nil {
				return err
			}
		}
		return r.record(ctx, tx, "page", p.ID, id, link)
	})
	if err != nil {
		return "", err
	}
	r.count(ctx, true)
	return id, nil
}
