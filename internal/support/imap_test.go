package support

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"strconv"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

func TestIMAPFetch(t *testing.T) {
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("support@acme.se", "pw")
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	mem.AddUser(user)
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}},
		InsecureAuth: true,
		Logger:       slog.NewLogLogger(slog.NewTextHandler(io.Discard, nil).WithAttrs(nil), slog.LevelError),
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { srv.Close() })
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	appendMsg := func(subject string) {
		c, err := imapclient.DialInsecure(ln.Addr().String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if err := c.Login("support@acme.se", "pw").Wait(); err != nil {
			t.Fatal(err)
		}
		raw := crlf("From: anna@example.com\nTo: support@acme.se\nSubject: " + subject + "\nMessage-ID: <" + subject + "@example.com>\n\nHello\n")
		cmd := c.Append("INBOX", int64(len(raw)), nil)
		_, _ = cmd.Write(raw)
		_ = cmd.Close()
		if _, err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	appendMsg("old")

	svc := &Service{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), AllowPrivate: true}
	c := &imapConn{svc: svc, m: Mailbox{Address: "support@acme.se", Config: Config{IMAPHost: host, IMAPPort: port, IMAPTLS: "none",
		Username: "support@acme.se", Folder: "INBOX"}}, sec: Secrets{Password: "pw"}}
	ctx := context.Background()
	// The first read only notes where the mailbox is.
	state, err := c.Fetch(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var st imapState
	_ = json.Unmarshal(state, &st)
	if st.LastUID != 1 || st.UIDValidity == 0 {
		t.Fatalf("state %s", state)
	}
	appendMsg("new1")
	appendMsg("new2")
	var got []string
	state, err = c.Fetch(ctx, state, func(in Inbound) error {
		got = append(got, in.Subject+"/"+in.Body)
		return nil
	})
	if err != nil || len(got) != 2 || got[0] != "new1/Hello" || got[1] != "new2/Hello" {
		t.Fatalf("%v %v", got, err)
	}
	// Nothing new: nothing is read again.
	got = nil
	if _, err := c.Fetch(ctx, state, func(in Inbound) error { got = append(got, in.Subject); return nil }); err != nil || len(got) != 0 {
		t.Fatalf("again: %v %v", got, err)
	}
	// Loopback is refused unless private addresses are allowed.
	svc.AllowPrivate = false
	if _, err := c.Fetch(ctx, state, nil); err == nil {
		t.Fatal("loopback allowed")
	}
}
