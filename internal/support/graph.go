package support

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/clbi/prowiki/internal/httpx"
)

// graphConn reads and sends mail of an Exchange Online mailbox through
// Microsoft Graph, with an app registration's client credentials. The app
// needs the application permissions Mail.ReadWrite and Mail.Send; an
// application access policy can limit it to the support mailbox.
type graphConn struct {
	svc    *Service
	m      Mailbox
	secret string
	token  string
}

// graphState remembers how far the inbox was read: the receive time of the
// last message, and the ids of the messages read with that time.
type graphState struct {
	Since time.Time `json:"since"`
	IDs   []string  `json:"ids,omitempty"`
}

func (c *graphConn) client() *http.Client {
	if c.svc.HTTP != nil {
		return c.svc.HTTP
	}
	return httpx.NewOutboundClient(60*time.Second, false)
}

func (c *graphConn) loginURL() string {
	if c.svc.LoginURL != "" {
		return strings.TrimSuffix(c.svc.LoginURL, "/")
	}
	return "https://login.microsoftonline.com"
}

func (c *graphConn) graphURL() string {
	if c.svc.GraphURL != "" {
		return strings.TrimSuffix(c.svc.GraphURL, "/")
	}
	return "https://graph.microsoft.com/v1.0"
}

func (c *graphConn) getToken(ctx context.Context) error {
	if c.token != "" {
		return nil
	}
	form := url.Values{"client_id": {c.m.Config.ClientID}, "client_secret": {c.secret}, "grant_type": {"client_credentials"},
		"scope": {"https://graph.microsoft.com/.default"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.loginURL()+"/"+url.PathEscape(c.m.Config.TenantID)+"/oauth2/v2.0/token",
		strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var body struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error_description"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body)
	if res.StatusCode != http.StatusOK || body.AccessToken == "" {
		msg := firstLine(body.Error)
		if msg == "" {
			msg = res.Status
		}
		return fmt.Errorf("Entra ID sign in: %s", msg)
	}
	c.token = body.AccessToken
	return nil
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}

// call sends a Graph request and decodes a JSON answer into out (if not nil).
func (c *graphConn) call(ctx context.Context, method, path string, in, out any) ([]byte, error) {
	if err := c.getToken(ctx); err != nil {
		return nil, err
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.graphURL()+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxMessageSize+1))
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error.Message != "" {
			return nil, fmt.Errorf("Microsoft Graph: %s (%s)", firstLine(e.Error.Message), e.Error.Code)
		}
		return nil, fmt.Errorf("Microsoft Graph: %s", res.Status)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func (c *graphConn) user() string { return "/users/" + url.PathEscape(c.m.Address) }

func (c *graphConn) Check(ctx context.Context) error {
	_, err := c.call(ctx, http.MethodGet, c.user()+"/mailFolders/inbox?$select=id", nil, nil)
	return err
}

func (c *graphConn) Fetch(ctx context.Context, raw json.RawMessage, fn func(Inbound) error) (json.RawMessage, error) {
	var st graphState
	_ = json.Unmarshal(raw, &st)
	if fn == nil || st.Since.IsZero() {
		return json.Marshal(graphState{Since: time.Now().UTC().Truncate(time.Second)})
	}
	q := url.Values{
		"$filter":  {"receivedDateTime ge " + st.Since.UTC().Format(time.RFC3339)},
		"$orderby": {"receivedDateTime asc"},
		"$top":     {fmt.Sprint(maxFetchPerPoll)},
		"$select":  {"id,receivedDateTime"},
	}
	var list struct {
		Value []struct {
			ID       string    `json:"id"`
			Received time.Time `json:"receivedDateTime"`
		} `json:"value"`
	}
	if _, err := c.call(ctx, http.MethodGet, c.user()+"/mailFolders/inbox/messages?"+q.Encode(), nil, &list); err != nil {
		return nil, err
	}
	save := func() (json.RawMessage, error) { return json.Marshal(st) }
	for _, msg := range list.Value {
		if slices.Contains(st.IDs, msg.ID) {
			continue
		}
		if ctx.Err() != nil {
			return save()
		}
		data, err := c.call(ctx, http.MethodGet, c.user()+"/messages/"+url.PathEscape(msg.ID)+"/$value", nil, nil)
		if err != nil {
			s, _ := save()
			return s, err
		}
		if len(data) > maxMessageSize {
			c.svc.Log.Warn("support: skipped a message that is too large", "mailbox", c.m.Address, "id", msg.ID)
		} else if in, perr := Parse(data); perr != nil {
			c.svc.Log.Warn("support: could not read a message", "mailbox", c.m.Address, "id", msg.ID, "error", perr)
		} else {
			in.ExternalID = msg.ID
			if err := fn(in); err != nil {
				s, _ := save()
				return s, err
			}
			_, _ = c.call(ctx, http.MethodPatch, c.user()+"/messages/"+url.PathEscape(msg.ID), map[string]any{"isRead": true}, nil)
		}
		received := msg.Received.UTC()
		if received.After(st.Since) {
			st.Since, st.IDs = received, nil
		}
		st.IDs = append(st.IDs, msg.ID)
	}
	return save()
}

type graphRecipient struct {
	EmailAddress struct {
		Address string `json:"address"`
	} `json:"emailAddress"`
}

func recipients(list []string) []graphRecipient {
	out := make([]graphRecipient, len(list))
	for i, a := range list {
		out[i].EmailAddress.Address = a
	}
	return out
}

// Send creates the reply as a draft, in the customer's conversation when
// the message answered came through this mailbox, and sends it. Graph sets
// the Message-ID; it is read from the draft.
func (c *graphConn) Send(ctx context.Context, m Outgoing) (string, error) {
	msg := map[string]any{
		"subject":      m.Subject,
		"body":         map[string]string{"contentType": "text", "content": m.Body},
		"toRecipients": recipients(m.To),
		"ccRecipients": recipients(m.Cc),
	}
	var draft struct {
		ID                string `json:"id"`
		InternetMessageID string `json:"internetMessageId"`
	}
	var err error
	if m.ReplyToExternal != "" {
		_, err = c.call(ctx, http.MethodPost, c.user()+"/messages/"+url.PathEscape(m.ReplyToExternal)+"/createReply",
			map[string]any{"message": msg}, &draft)
		if err != nil && !strings.Contains(err.Error(), "ErrorItemNotFound") {
			return "", err
		}
	}
	if draft.ID == "" {
		if _, err := c.call(ctx, http.MethodPost, c.user()+"/messages", msg, &draft); err != nil {
			return "", err
		}
	}
	if draft.ID == "" {
		return "", errors.New("Microsoft Graph did not create the message")
	}
	if _, err := c.call(ctx, http.MethodPost, c.user()+"/messages/"+url.PathEscape(draft.ID)+"/send", nil, nil); err != nil {
		return "", err
	}
	return cleanID(draft.InternetMessageID), nil
}
