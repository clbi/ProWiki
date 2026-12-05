package support

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// imapConn reads an IMAP mailbox and sends over SMTP.
type imapConn struct {
	svc *Service
	m   Mailbox
	sec Secrets
}

// imapState remembers the last message read, by UID.
type imapState struct {
	UIDValidity uint32 `json:"uidValidity"`
	LastUID     uint32 `json:"lastUid"`
}

const (
	maxFetchPerPoll = 50
	maxMessageSize  = 40 << 20
)

func (c *imapConn) login(ctx context.Context) (*imapclient.Client, error) {
	cfg := c.m.Config
	conn, err := c.svc.dial(ctx, cfg.IMAPHost, cfg.IMAPPort, cfg.IMAPTLS == "tls")
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(4 * time.Minute))
	var client *imapclient.Client
	if cfg.IMAPTLS == "starttls" {
		client, err = imapclient.NewStartTLS(conn, &imapclient.Options{TLSConfig: &tls.Config{ServerName: cfg.IMAPHost, MinVersion: tls.VersionTLS12}})
		if err != nil {
			return nil, fmt.Errorf("starttls: %w", err)
		}
	} else {
		client = imapclient.New(conn, nil)
	}
	if err := client.WaitGreeting(); err != nil {
		client.Close()
		return nil, err
	}
	if err := client.Login(cfg.Username, c.sec.Password).Wait(); err != nil {
		client.Close()
		return nil, fmt.Errorf("IMAP sign in: %w", err)
	}
	return client, nil
}

func (c *imapConn) Check(ctx context.Context) error {
	client, err := c.login(ctx)
	if err != nil {
		return err
	}
	_, err = client.Select(c.m.Config.Folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	_ = client.Logout().Wait()
	client.Close()
	if err != nil {
		return fmt.Errorf("open folder %s: %w", c.m.Config.Folder, err)
	}
	if err := c.svc.smtpSend(ctx, c.m.Config, c.smtpPassword(), Outgoing{}); err != nil {
		return fmt.Errorf("SMTP: %w", err)
	}
	return nil
}

func (c *imapConn) smtpPassword() string {
	if c.sec.SMTPPassword != "" {
		return c.sec.SMTPPassword
	}
	return c.sec.Password
}

func (c *imapConn) Fetch(ctx context.Context, raw json.RawMessage, fn func(Inbound) error) (json.RawMessage, error) {
	client, err := c.login(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = client.Logout().Wait()
		client.Close()
	}()
	sel, err := client.Select(c.m.Config.Folder, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("open folder %s: %w", c.m.Config.Folder, err)
	}
	var st imapState
	_ = json.Unmarshal(raw, &st)
	if fn == nil || st.UIDValidity == 0 || st.UIDValidity != sel.UIDValidity {
		// Start after the newest message: mail that is already there does
		// not become tickets.
		last, err := c.lastUID(client, sel)
		if err != nil {
			return nil, err
		}
		return json.Marshal(imapState{UIDValidity: sel.UIDValidity, LastUID: last})
	}
	var set imap.UIDSet
	set.AddRange(imap.UID(st.LastUID+1), 0)
	found, err := client.UIDSearch(&imap.SearchCriteria{UID: []imap.UIDSet{set}}, nil).Wait()
	if err != nil {
		return nil, err
	}
	var uids []imap.UID
	for _, u := range found.AllUIDs() {
		if uint32(u) > st.LastUID {
			uids = append(uids, u)
		}
	}
	slices.Sort(uids)
	if len(uids) > maxFetchPerPoll {
		uids = uids[:maxFetchPerPoll]
	}
	section := &imap.FetchItemBodySection{Peek: true}
	save := func() (json.RawMessage, error) { return json.Marshal(st) }
	for _, uid := range uids {
		if ctx.Err() != nil {
			return save()
		}
		one := imap.UIDSetNum(uid)
		sizes, err := client.Fetch(one, &imap.FetchOptions{UID: true, RFC822Size: true}).Collect()
		if err != nil {
			s, _ := save()
			return s, err
		}
		if len(sizes) == 1 && sizes[0].RFC822Size > maxMessageSize {
			c.svc.Log.Warn("support: skipped a message that is too large", "mailbox", c.m.Address, "uid", uid, "size", sizes[0].RFC822Size)
			st.LastUID = uint32(uid)
			continue
		}
		msgs, err := client.Fetch(one, &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
		if err != nil {
			s, _ := save()
			return s, err
		}
		if len(msgs) == 1 {
			in, perr := Parse(msgs[0].FindBodySection(section))
			if perr != nil {
				c.svc.Log.Warn("support: could not read a message", "mailbox", c.m.Address, "uid", uid, "error", perr)
			} else if err := fn(in); err != nil {
				s, _ := save()
				return s, err
			}
			_ = client.Store(one, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil).Close()
		}
		st.LastUID = uint32(uid)
	}
	return save()
}

func (c *imapConn) lastUID(client *imapclient.Client, sel *imap.SelectData) (uint32, error) {
	if sel.UIDNext > 0 {
		return uint32(sel.UIDNext) - 1, nil
	}
	if sel.NumMessages == 0 {
		return 0, nil
	}
	found, err := client.UIDSearch(&imap.SearchCriteria{}, nil).Wait()
	if err != nil {
		return 0, err
	}
	var last uint32
	for _, u := range found.AllUIDs() {
		last = max(last, uint32(u))
	}
	return last, nil
}

func (c *imapConn) Send(ctx context.Context, m Outgoing) (string, error) {
	if err := c.svc.smtpSend(ctx, c.m.Config, c.smtpPassword(), m); err != nil {
		return "", err
	}
	return m.MessageID, nil
}
