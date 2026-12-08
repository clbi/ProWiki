package notify

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/jobs"
)

// Mailer sends plain text email.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// SMTPConfig configures email delivery. An empty Host disables email.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	// TLS is "starttls" (default), "tls" (implicit, port 465) or "none".
	TLS string
}

// SMTP sends email through an SMTP server.
type SMTP struct{ Config SMTPConfig }

// Send delivers one message.
func (s SMTP) Send(ctx context.Context, to, subject, body string) error {
	c := s.Config
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	d := net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	var err error
	if c.TLS == "tls" {
		conn, err = tls.DialWithDialer(&d, "tcp", addr, &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(time.Minute))
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer client.Close()
	if c.TLS == "" || c.TLS == "starttls" {
		if err := client.StartTLS(&tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}
	if c.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
			return fmt.Errorf("auth: %w", err)
		}
	}
	if err := client.Mail(c.From); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(message(c.From, to, subject, body)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func message(from, to, subject, body string) []byte {
	clean := func(s string) string { return strings.NewReplacer("\r", "", "\n", " ").Replace(s) }
	var b strings.Builder
	b.WriteString("From: " + clean(from) + "\r\n")
	b.WriteString("To: " + clean(to) + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", clean(subject)) + "\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n")
	b.WriteString("Auto-Submitted: auto-generated\r\n\r\n")
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, ".") {
			line = "." + line
		}
		b.WriteString(line + "\r\n")
	}
	return []byte(b.String())
}

// HandleEmail is the JobEmail handler: it emails one notification unless it
// was read or emailed meanwhile, or the user turned instant email off.
func HandleEmail(pool *pgxpool.Pool, m Mailer, baseURL string) jobs.Handler {
	return func(ctx context.Context, job jobs.Job) error {
		var p struct{ ID string }
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return err
		}
		var n Notification
		var to string
		var aName *string
		err := pool.QueryRow(ctx, `
			UPDATE notifications n SET emailed_at = now()
			FROM users u
			WHERE n.id = $1 AND u.id = n.user_id AND n.read_at IS NULL AND n.emailed_at IS NULL
				AND u.status = 'active' AND u.email <> ''
				AND coalesce((SELECT email FROM notification_settings s WHERE s.user_id = u.id), 'instant') = 'instant'
			RETURNING n.kind, n.title, n.body, n.link, u.email, (SELECT display_name FROM users a WHERE a.id = n.actor_id)`,
			p.ID).Scan(&n.Kind, &n.Title, &n.Body, &n.Link, &to, &aName)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // read, already sent, or email turned off
		}
		if err != nil {
			return err
		}
		if aName != nil {
			n.Actor = &Actor{DisplayName: *aName}
		}
		why := "You get this email because you watch this item in ProWiki."
		switch n.Kind {
		case KindSecurity, KindBackup:
			why = "You get this email because you are a superadmin in ProWiki."
		case KindReminder:
			why = "You get this email because ProWiki reminds you about something you are responsible for."
		}
		body := Describe(n) + "\n\n" + baseURL + n.Link + "\n\n-- \n" + why + "\nChange email settings: " +
			baseURL + "/settings/notifications\n"
		if err := m.Send(ctx, to, "[ProWiki] "+n.Title, body); err != nil {
			// Let the job retry; sending again is allowed.
			_, _ = pool.Exec(ctx, `UPDATE notifications SET emailed_at = NULL WHERE id = $1`, p.ID)
			return err
		}
		return nil
	}
}

// SendDigests emails each user with the daily setting their unread
// notifications that have not been emailed, in one message. It claims the
// notifications before sending, so concurrent runs do not send twice.
func SendDigests(ctx context.Context, pool *pgxpool.Pool, m Mailer, baseURL string) error {
	rows, err := pool.Query(ctx, `
		SELECT DISTINCT u.id, u.email FROM notifications n
		JOIN users u ON u.id = n.user_id
		JOIN notification_settings s ON s.user_id = u.id AND s.email = 'daily'
		WHERE n.read_at IS NULL AND n.emailed_at IS NULL AND u.status = 'active' AND u.email <> ''`)
	if err != nil {
		return err
	}
	type user struct{ id, email string }
	users, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (user, error) {
		var u user
		return u, r.Scan(&u.id, &u.email)
	})
	if err != nil {
		return err
	}
	for _, u := range users {
		rows, err := pool.Query(ctx, `
			UPDATE notifications n SET emailed_at = now()
			WHERE n.user_id = $1 AND n.read_at IS NULL AND n.emailed_at IS NULL
			RETURNING n.id, n.kind, n.title, n.body, n.link, n.created_at, (SELECT display_name FROM users a WHERE a.id = n.actor_id)`, u.id)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Notification, error) {
			var n Notification
			var aName *string
			err := r.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Link, &n.CreatedAt, &aName)
			if aName != nil {
				n.Actor = &Actor{DisplayName: *aName}
			}
			return n, err
		})
		if err != nil || len(list) == 0 {
			if err != nil {
				return err
			}
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "You have %d unread notifications in ProWiki.\n", len(list))
		for _, n := range list {
			fmt.Fprintf(&b, "\n%s\n  %s\n  %s\n", n.Title, Describe(n), baseURL+n.Link)
		}
		b.WriteString("\n-- \nChange email settings: " + baseURL + "/settings/notifications\n")
		if err := m.Send(ctx, u.email, fmt.Sprintf("[ProWiki] %d unread notifications", len(list)), b.String()); err != nil {
			ids := make([]string, len(list))
			for i, n := range list {
				ids[i] = n.ID
			}
			_, _ = pool.Exec(ctx, `UPDATE notifications SET emailed_at = NULL WHERE id = ANY($1::uuid[])`, ids)
			return err
		}
	}
	return nil
}

// LogMailer stands in when SMTP is not configured: it sends nothing and
// reports nothing as an error, so inbox notifications still work.
type LogMailer struct{ Log func(to, subject string) }

// Send records the message instead of sending it.
func (l LogMailer) Send(_ context.Context, to, subject, _ string) error {
	if l.Log != nil {
		l.Log(to, subject)
	}
	return nil
}
