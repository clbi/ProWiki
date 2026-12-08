package attachments

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// SharePointConfig configures a SharePoint or OneDrive document library
// reached through Microsoft Graph with an app registration in Entra ID.
// The app needs the application permission Sites.Selected (granted on the
// site) or Sites.ReadWrite.All, with admin consent.
type SharePointConfig struct {
	TenantID     string
	ClientID     string
	ClientSecret string
	// SiteURL is the site, such as https://contoso.sharepoint.com/sites/ProWiki.
	SiteURL string
	// Library is the document library's name; empty is the site's default
	// library (Documents).
	Library string
	// DriveID names the drive directly, such as a user's OneDrive; it
	// takes the place of SiteURL and Library.
	DriveID string
	// Folder is the folder in the library that holds ProWiki's files.
	Folder string

	// GraphURL and LoginURL are only changed by tests.
	GraphURL string
	LoginURL string
}

// SharePoint stores files in a document library with Microsoft Graph.
type SharePoint struct {
	cfg    SharePointConfig
	client *http.Client

	mu      sync.Mutex
	token   string
	expires time.Time
	driveID string
}

// simpleUploadMax is the largest file sent in one request; larger files
// use an upload session.
const simpleUploadMax = 4 << 20

// uploadChunk is the size of each upload session request: a multiple of
// 320 KiB, as Graph requires.
var uploadChunk = 32 * 320 << 10

// NewSharePoint returns a client for cfg.
func NewSharePoint(cfg SharePointConfig) (*SharePoint, error) {
	if cfg.TenantID == "" || cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, fmt.Errorf("sharepoint: tenant id, client id and client secret are required")
	}
	if cfg.DriveID == "" {
		u, err := url.Parse(cfg.SiteURL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return nil, fmt.Errorf("sharepoint: the site URL must be an https URL, such as https://contoso.sharepoint.com/sites/ProWiki")
		}
	}
	if cfg.GraphURL == "" {
		cfg.GraphURL = "https://graph.microsoft.com/v1.0"
	}
	if cfg.LoginURL == "" {
		cfg.LoginURL = "https://login.microsoftonline.com"
	}
	cfg.Folder = strings.Trim(cfg.Folder, "/ ")
	client := &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("sharepoint: too many redirects")
		}
		// Downloads redirect to a pre-authorized URL; the token stays
		// with Graph.
		req.Header.Del("Authorization")
		return nil
	}}
	return &SharePoint{cfg: cfg, client: client, driveID: cfg.DriveID}, nil
}

// accessToken returns an app-only token for Graph, reusing it until shortly
// before it expires.
func (s *SharePoint) accessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Now().Before(s.expires) {
		return s.token, nil
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {s.cfg.ClientID},
		"client_secret": {s.cfg.ClientSecret},
		"scope":         {"https://graph.microsoft.com/.default"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.LoginURL+"/"+url.PathEscape(s.cfg.TenantID)+"/oauth2/v2.0/token",
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("sharepoint token: %w", err)
	}
	defer res.Body.Close()
	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil {
		return "", fmt.Errorf("sharepoint token: %s", res.Status)
	}
	if res.StatusCode != http.StatusOK || body.AccessToken == "" {
		desc, _, _ := strings.Cut(body.Description, "\n")
		return "", fmt.Errorf("sharepoint token: %s %s", body.Error, strings.TrimSpace(desc))
	}
	s.token = body.AccessToken
	s.expires = time.Now().Add(time.Duration(max(body.ExpiresIn-120, 60)) * time.Second)
	return s.token, nil
}

// call sends a Graph request with the app token and returns the response
// for 2xx statuses. ok lists other statuses that are not errors.
func (s *SharePoint) call(ctx context.Context, method, path string, body io.Reader, contentType string, ok ...int) (*http.Response, error) {
	tok, err := s.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, s.cfg.GraphURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sharepoint %s: %w", method, err)
	}
	if res.StatusCode < 300 {
		return res, nil
	}
	for _, code := range ok {
		if res.StatusCode == code {
			return res, nil
		}
	}
	defer res.Body.Close()
	return nil, graphError(method, res)
}

func graphError(method string, res *http.Response) error {
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if json.Unmarshal(raw, &body) == nil && body.Error.Code != "" {
		return fmt.Errorf("sharepoint %s: %s: %s %s", method, res.Status, body.Error.Code, body.Error.Message)
	}
	return fmt.Errorf("sharepoint %s: %s", method, res.Status)
}

// drive returns the id of the document library, looking it up once.
func (s *SharePoint) drive(ctx context.Context) (string, error) {
	s.mu.Lock()
	id := s.driveID
	s.mu.Unlock()
	if id != "" {
		return id, nil
	}
	u, _ := url.Parse(s.cfg.SiteURL)
	sitePath := "/sites/" + u.Host
	if p := strings.TrimRight(u.EscapedPath(), "/"); p != "" {
		sitePath += ":" + p + ":"
	}
	var site struct {
		ID string `json:"id"`
	}
	if err := s.getJSON(ctx, sitePath+"?$select=id", &site); err != nil {
		return "", fmt.Errorf("find the site: %w", err)
	}
	var drive struct {
		ID string `json:"id"`
	}
	if s.cfg.Library == "" {
		if err := s.getJSON(ctx, "/sites/"+url.PathEscape(site.ID)+"/drive?$select=id", &drive); err != nil {
			return "", fmt.Errorf("find the document library: %w", err)
		}
	} else {
		var list struct {
			Value []struct {
				ID     string `json:"id"`
				Name   string `json:"name"`
				WebURL string `json:"webUrl"`
			} `json:"value"`
		}
		if err := s.getJSON(ctx, "/sites/"+url.PathEscape(site.ID)+"/drives?$select=id,name,webUrl", &list); err != nil {
			return "", fmt.Errorf("list document libraries: %w", err)
		}
		for _, d := range list.Value {
			last := d.WebURL[strings.LastIndex(d.WebURL, "/")+1:]
			if dec, err := url.PathUnescape(last); err == nil {
				last = dec
			}
			if strings.EqualFold(d.Name, s.cfg.Library) || strings.EqualFold(last, s.cfg.Library) {
				drive.ID = d.ID
				break
			}
		}
		if drive.ID == "" {
			return "", fmt.Errorf("the site has no document library named %q", s.cfg.Library)
		}
	}
	s.mu.Lock()
	s.driveID = drive.ID
	s.mu.Unlock()
	return drive.ID, nil
}

func (s *SharePoint) getJSON(ctx context.Context, path string, out any) error {
	res, err := s.call(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
}

// itemPath is the Graph path of the file for key.
func (s *SharePoint) itemPath(ctx context.Context, key string) (string, error) {
	drive, err := s.drive(ctx)
	if err != nil {
		return "", err
	}
	full := key
	if s.cfg.Folder != "" {
		full = s.cfg.Folder + "/" + key
	}
	parts := strings.Split(full, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "/drives/" + url.PathEscape(drive) + "/root:/" + strings.Join(parts, "/"), nil
}

// Put stores data under key, replacing a file of the same name.
func (s *SharePoint) Put(ctx context.Context, key, contentType string, data []byte) error {
	p, err := s.itemPath(ctx, key)
	if err != nil {
		return err
	}
	if len(data) <= simpleUploadMax {
		res, err := s.call(ctx, http.MethodPut, p+":/content", bytes.NewReader(data), contentType)
		if err != nil {
			return err
		}
		return res.Body.Close()
	}
	res, err := s.call(ctx, http.MethodPost, p+":/createUploadSession",
		strings.NewReader(`{"item":{"@microsoft.graph.conflictBehavior":"replace"}}`), "application/json")
	if err != nil {
		return err
	}
	var session struct {
		UploadURL string `json:"uploadUrl"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&session)
	res.Body.Close()
	if err != nil || session.UploadURL == "" {
		return fmt.Errorf("sharepoint: no upload session")
	}
	for start := 0; start < len(data); start += uploadChunk {
		end := min(start+uploadChunk, len(data))
		// The upload URL carries its own authorization; Graph refuses a
		// bearer token on it.
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, session.UploadURL, bytes.NewReader(data[start:end]))
		if err != nil {
			return err
		}
		req.ContentLength = int64(end - start)
		req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end-1, len(data)))
		res, err := s.client.Do(req)
		if err != nil {
			return fmt.Errorf("sharepoint upload: %w", err)
		}
		if res.StatusCode >= 300 {
			err := graphError("upload", res)
			res.Body.Close()
			cancel, _ := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodDelete, session.UploadURL, nil)
			if r, cerr := s.client.Do(cancel); cerr == nil {
				r.Body.Close()
			}
			return err
		}
		res.Body.Close()
	}
	return nil
}

// Get opens the file under key. The caller closes the reader.
func (s *SharePoint) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	p, err := s.itemPath(ctx, key)
	if err != nil {
		return nil, err
	}
	// Graph answers with a redirect to a short-lived download URL on
	// SharePoint; the client drops the bearer token when it follows it.
	res, err := s.call(ctx, http.MethodGet, p+":/content", nil, "")
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}

// Delete removes the file under key. A missing file is not an error.
func (s *SharePoint) Delete(ctx context.Context, key string) error {
	p, err := s.itemPath(ctx, key)
	if err != nil {
		return err
	}
	res, err := s.call(ctx, http.MethodDelete, p, nil, "", http.StatusNotFound)
	if err != nil {
		return err
	}
	return res.Body.Close()
}
