package support

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/authz"
	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/items"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/pages"
	"github.com/clbi/prowiki/internal/security"
)

// Status names of the Support workflow that mail moves tickets between.
const (
	StatusOpen    = "Open"
	StatusWaiting = "Waiting on customer"
)

// Poll reads new mail from every enabled mailbox. Several ProWiki instances
// can poll at once: each mailbox is claimed for a few minutes.
func (s *Service) Poll(ctx context.Context) {
	rows, err := s.Pool.Query(ctx, `SELECT m.id FROM support_mailboxes m JOIN spaces s ON s.id = m.space_id
		WHERE m.enabled AND `+authz.ActiveSpace("s")+` ORDER BY m.last_polled_at NULLS FIRST`)
	if err != nil {
		if ctx.Err() == nil {
			s.Log.Warn("support: list mailboxes", "error", err)
		}
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.PollMailbox(ctx, id); err != nil && !errors.Is(err, errBusy) && ctx.Err() == nil {
			s.Log.Warn("support: read mailbox", "mailbox", id, "error", err)
		}
	}
}

var errBusy = errors.New("the mailbox is being read already")

// PollMailbox reads new mail from one mailbox and returns how many messages
// it took in.
func (s *Service) PollMailbox(ctx context.Context, id string) (int, error) {
	var claimed bool
	err := s.Pool.QueryRow(ctx, `UPDATE support_mailboxes SET polling_until = now() + interval '5 minutes'
		WHERE id = $1 AND (polling_until IS NULL OR polling_until < now()) RETURNING true`, id).Scan(&claimed)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errBusy
	}
	if err != nil {
		return 0, err
	}
	m, err := getByID(ctx, s.Pool, id)
	if err != nil {
		return 0, err
	}
	n := 0
	state, err := func() (json.RawMessage, error) {
		sec, err := s.secrets(m)
		if err != nil {
			return nil, fmt.Errorf("the stored password cannot be read; enter it again: %w", err)
		}
		pctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
		defer cancel()
		return s.conn(m, sec).Fetch(pctx, m.state, func(in Inbound) error {
			created, err := s.Ingest(audit.WithActor(ctx, audit.SystemActor), m, in)
			if created {
				n++
			}
			return err
		})
	}()
	errText := ""
	if err != nil {
		errText = err.Error()
		if len(errText) > 500 {
			errText = errText[:500]
		}
	}
	_, uerr := s.Pool.Exec(context.WithoutCancel(ctx), `UPDATE support_mailboxes SET polling_until = NULL, last_polled_at = now(), last_error = $2,
		state = coalesce($3, state) WHERE id = $1`, id, errText, nilIfEmpty(state))
	if err != nil {
		return n, err
	}
	return n, uerr
}

func nilIfEmpty(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	return []byte(b)
}

var keyInSubject = regexp.MustCompile(`\[([A-Z][A-Z0-9]{1,9}-[0-9]+)\]`)

// Ingest adds one email: to the ticket it answers, or as a new ticket. It
// reports whether the message was new.
func (s *Service) Ingest(ctx context.Context, m Mailbox, in Inbound) (bool, error) {
	if strings.EqualFold(in.From, m.Address) {
		return false, nil // our own mail, such as a copy of a reply
	}
	if in.From == "" {
		return false, nil
	}
	if in.MessageID == "" {
		// Without a Message-ID the message cannot be deduplicated; make one
		// from its content so a retry does not add it twice.
		in.MessageID = fmt.Sprintf("prowiki-%x@%s", hashOf(in.From+in.Subject+in.Date.String()+in.Body), "no-message-id")
	}
	var added bool
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM support_messages WHERE mailbox_id = $1 AND direction = 'in' AND message_id = $2)`,
			m.ID, in.MessageID).Scan(&exists); err != nil || exists {
			return err
		}
		it, found, err := findTicket(ctx, tx, m.SpaceID, in)
		if err != nil {
			return err
		}
		if !found {
			if it, err = newTicket(ctx, tx, m, in); err != nil {
				return err
			}
		}
		if err := insertInbound(ctx, tx, it, m, in); err != nil {
			return err
		}
		if err := s.saveAttachments(ctx, tx, it, in.Attachments); err != nil {
			return err
		}
		added = true
		if found && !in.Auto {
			return customerReplied(ctx, tx, it, in)
		}
		return nil
	})
	return added, err
}

// findTicket finds the ticket an email answers: by its In-Reply-To and
// References headers, or by a ticket key such as [SUP-12] in the subject.
func findTicket(ctx context.Context, db identity.DB, spaceID string, in Inbound) (items.Item, bool, error) {
	ids := append([]string{}, in.References...)
	if in.InReplyTo != "" {
		ids = append(ids, in.InReplyTo)
	}
	if len(ids) > 0 {
		var itemID string
		err := db.QueryRow(ctx, `SELECT m.item_id FROM support_messages m JOIN items i ON i.id = m.item_id
			WHERE m.message_id = ANY($1) AND i.space_id = $2 AND i.deleted_at IS NULL ORDER BY m.created_at DESC LIMIT 1`, ids, spaceID).Scan(&itemID)
		if err == nil {
			it, err := items.Get(ctx, db, itemID)
			return it, err == nil, err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return items.Item{}, false, err
		}
	}
	if k := keyInSubject.FindStringSubmatch(in.Subject); k != nil {
		it, err := items.GetByKey(ctx, db, k[1])
		if err == nil && it.SpaceID == spaceID {
			return it, true, nil
		}
		if err != nil && !errors.Is(err, identity.ErrNotFound) {
			return items.Item{}, false, err
		}
	}
	return items.Item{}, false, nil
}

var replyPrefix = regexp.MustCompile(`(?i)^\s*((re|sv|aw|vs|fw|fwd|vb)\s*(\[\d+\])?\s*:\s*)+`)

// CleanSubject removes reply prefixes and the ticket key from a subject.
func CleanSubject(s string) string {
	s = replyPrefix.ReplaceAllString(s, "")
	s = strings.TrimSpace(keyInSubject.ReplaceAllString(s, ""))
	return strings.Join(strings.Fields(s), " ")
}

func newTicket(ctx context.Context, db identity.DB, m Mailbox, in Inbound) (items.Item, error) {
	title := CleanSubject(in.Subject)
	if title == "" {
		title = "Email from " + firstNonEmpty(in.FromName, in.From)
	}
	if len(title) > 500 {
		title = strings.ToValidUTF8(title[:500], "")
	}
	typ, err := items.GetType(ctx, db, m.SpaceID, m.ItemType)
	if err != nil {
		return items.Item{}, fmt.Errorf("item type %q for new tickets: %w", m.ItemType, err)
	}
	fields := map[string]json.RawMessage{}
	str := func(v string) json.RawMessage { b, _ := json.Marshal(v); return b }
	for _, f := range typ.Fields {
		switch {
		case f.Key == "requester_email":
			fields[f.Key] = str(in.From)
		case f.Key == "requester_name" && in.FromName != "":
			fields[f.Key] = str(in.FromName)
		case f.Key == "channel" && containsFold(f.Options, "Email"):
			fields[f.Key] = str("Email")
		}
	}
	n := items.New{Type: m.ItemType, Title: title, Fields: fields}
	if in.Body != "" {
		n.Description = pages.DocFromText(in.Body)
	}
	return items.Create(ctx, db, m.SpaceID, "", n)
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func insertInbound(ctx context.Context, db identity.DB, it items.Item, m Mailbox, in Inbound) error {
	created := time.Now()
	if !in.Date.IsZero() && in.Date.Before(created) && in.Date.After(created.AddDate(0, 0, -30)) {
		created = in.Date
	}
	_, err := db.Exec(ctx, `INSERT INTO support_messages (item_id, mailbox_id, direction, from_addr, from_name, to_addrs, cc_addrs, subject,
		body, quoted, message_id, in_reply_to, refs, external_id, auto, status, created_at)
		VALUES ($1, $2, 'in', $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, 'received', $15)`,
		it.ID, m.ID, in.From, in.FromName, nonNil(in.To), nonNil(in.Cc), in.Subject, in.Body, in.Quoted, in.MessageID, in.InReplyTo,
		nonNil(in.References), in.ExternalID, in.Auto, created)
	if err != nil {
		return err
	}
	return audit.Record(ctx, db, audit.Entry{Action: "support.email_received", ObjectType: "item", ObjectID: it.ID, SpaceID: &it.SpaceID,
		Metadata: map[string]any{"key": it.Key, "from": in.From, "subject": in.Subject}})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (s *Service) saveAttachments(ctx context.Context, db identity.DB, it items.Item, files []File) error {
	if len(files) == 0 {
		return nil
	}
	svc := attachments.Service{}
	if s.Files != nil {
		svc = s.Files()
	}
	for _, f := range files {
		if fs := security.InspectUpload(f.Name, f.ContentType, http.DetectContentType(f.Data), f.Data); len(fs) > 0 {
			name, sev := security.Worst(fs)
			if err := security.Log(ctx, db, security.Event{Category: security.CategoryUpload, Event: name, Severity: sev,
				Message: security.Describe(name) + " (support email attachment)", ActorType: "system",
				Details: map[string]any{"findings": fs, "filename": security.Truncate(f.Name, 200), "size": len(f.Data),
					"declaredType": security.Truncate(f.ContentType, 100), "item": it.Key, "spaceId": it.SpaceID, "blocked": false}}); err != nil {
				return err
			}
		}
		if _, err := svc.Create(ctx, db, attachments.Owner{SpaceID: it.SpaceID, ItemID: it.ID}, "", f.Name, f.ContentType, f.Data); err != nil {
			if errors.Is(err, attachments.ErrTooLarge) || errors.Is(err, identity.ErrInvalid) {
				s.Log.Info("support: attachment skipped", "item", it.Key, "file", f.Name, "error", err)
				continue
			}
			return err
		}
	}
	return nil
}

// customerReplied opens a ticket that was waiting or done again and tells
// the people who watch it.
func customerReplied(ctx context.Context, db identity.DB, it items.Item, in Inbound) error {
	if it.StatusCategory == items.CategoryDone || strings.EqualFold(it.StatusName, StatusWaiting) {
		if _, err := items.Move(ctx, db, it.ID, StatusOpen, authz.RoleAdmin); err != nil && !errors.Is(err, identity.ErrInvalid) {
			return err
		}
	}
	snippet := strings.Join(strings.Fields(in.Body), " ")
	if len(snippet) > 140 {
		snippet = strings.ToValidUTF8(snippet[:140], "") + "…"
	}
	recipients := []string{}
	if it.Assignee != nil {
		recipients = append(recipients, it.Assignee.ID)
	}
	return items.NotifyWatchers(ctx, db, it, notify.KindUpdated, "got an email from "+firstNonEmpty(in.FromName, in.From)+": "+snippet, recipients...)
}
