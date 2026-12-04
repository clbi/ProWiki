package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// client calls an Atlassian Cloud site with an account email and API token.
type client struct {
	site  string // https://acme.atlassian.net, no trailing slash
	email string
	token string
	http  *http.Client
}

// errAuth is a rejected email or API token.
var errAuth = errors.New("the site rejected the email or API token")

// errNotFound is a missing project, space or object (or one the account
// can't see).
var errNotFound = errors.New("not found, or the account has no access")

// get fetches a path on the site (or an absolute URL on the same site) and
// decodes the JSON response.
func (c *client) get(ctx context.Context, path string, q url.Values, out any) error {
	u := path
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = c.site + path
	}
	if !strings.HasPrefix(u, c.site+"/") {
		return fmt.Errorf("refusing to follow a link off the site: %s", u)
	}
	if len(q) > 0 {
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		u += sep + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.email, c.token)
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return errAuth
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusForbidden:
		return errNotFound
	case res.StatusCode != http.StatusOK:
		b, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("%s: %s %s", path, res.Status, strings.TrimSpace(string(b)))
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(out); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
