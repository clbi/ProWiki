// Package securityalert watches the security log: when one client address
// causes many suspicious events in a short time, superadmins get a
// notification (and an email, by their notification settings), and with
// automatic blocking on, the address is blocked for a while.
package securityalert

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/clbi/prowiki/internal/db"
	"github.com/clbi/prowiki/internal/jobs"
	"github.com/clbi/prowiki/internal/notify"
	"github.com/clbi/prowiki/internal/security"
	"github.com/clbi/prowiki/internal/sysconfig"
)

// Suspicious is the SQL condition for events that count toward an alert:
// attacks, odd uploads and failed or refused sign-ins and tokens. Denied
// requests of signed-in users, admin changes and successful sign-ins do not.
const Suspicious = `(category IN ('attack', 'upload') OR (category = 'auth' AND severity <> 'info')) AND event NOT IN ('security.alert')`

// Alert is one address that crossed the threshold.
type Alert struct {
	IP      string
	Count   int
	Events  []string
	Blocked bool
}

// Check alerts on every address with at least the threshold of suspicious
// events in the window that has not been alerted on in that window. It
// returns the alerts raised. blocklist, if set, is told about new blocks.
func Check(ctx context.Context, pool *pgxpool.Pool, v sysconfig.Values, blocklist *security.Blocklist) ([]Alert, error) {
	if v.SecurityAlertThreshold <= 0 || v.SecurityAlertWindowMinutes <= 0 {
		return nil, nil
	}
	window := time.Duration(v.SecurityAlertWindowMinutes) * time.Minute
	rows, err := pool.Query(ctx, `
		SELECT e.ip, count(*), array_agg(DISTINCT e.event ORDER BY e.event)
		FROM security_events e
		WHERE e.occurred_at > now() - make_interval(secs => $1) AND e.ip <> '' AND `+Suspicious+`
		  AND NOT EXISTS (SELECT 1 FROM security_events a WHERE a.event = 'security.alert' AND a.ip = e.ip
		                  AND a.occurred_at > now() - make_interval(secs => $1))
		GROUP BY e.ip HAVING count(*) >= $2
		ORDER BY count(*) DESC LIMIT 50`, window.Seconds(), v.SecurityAlertThreshold)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Alert, error) {
		var a Alert
		return a, r.Scan(&a.IP, &a.Count, &a.Events)
	})
	if err != nil {
		return nil, err
	}
	for i := range found {
		a := &found[i]
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error { return raise(ctx, tx, v, window, a) })
		if err != nil {
			return found[:i], fmt.Errorf("security alert for %s: %w", a.IP, err)
		}
		if a.Blocked && blocklist != nil {
			blocklist.Invalidate()
		}
	}
	return found, nil
}

func raise(ctx context.Context, tx pgx.Tx, v sysconfig.Values, window time.Duration, a *Alert) error {
	summary := fmt.Sprintf("%d suspicious events from %s in %d minutes (%s)", a.Count, a.IP, v.SecurityAlertWindowMinutes, strings.Join(a.Events, ", "))
	if v.SecurityAutoBlock && security.Blockable(a.IP) {
		until := time.Now().Add(time.Duration(v.SecurityBlockMinutes) * time.Minute)
		if _, err := security.SetBlock(ctx, tx, a.IP, summary, until, true, nil); err != nil {
			return err
		}
		a.Blocked = true
	}
	msg := summary
	if a.Blocked {
		msg += fmt.Sprintf("; blocked for %d minutes", v.SecurityBlockMinutes)
	}
	if err := security.Log(ctx, tx, security.Event{Category: security.CategoryAttack, Event: "security.alert", Severity: security.SeverityHigh,
		Message: msg, ActorType: "system", IP: a.IP,
		Details: map[string]any{"count": a.Count, "events": a.Events, "windowMinutes": v.SecurityAlertWindowMinutes, "blocked": a.Blocked}}); err != nil {
		return err
	}
	return notifySuperadmins(ctx, tx, "Security alert: "+a.IP, msg, "/settings/security?ip="+a.IP)
}

// notifySuperadmins sends a security notification to every active
// superadmin, queueing an email for those who want instant email.
func notifySuperadmins(ctx context.Context, tx pgx.Tx, title, body, link string) error {
	rows, err := tx.Query(ctx, `
		INSERT INTO notifications (user_id, kind, title, body, link)
		SELECT id, $1, $2, $3, $4 FROM users WHERE global_role = 'superadmin' AND status = 'active'
		RETURNING id, coalesce((SELECT email FROM notification_settings s WHERE s.user_id = notifications.user_id), 'instant')`,
		notify.KindSecurity, title, security.Truncate(body, 500), link)
	if err != nil {
		return err
	}
	type sent struct{ id, mode string }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sent, error) {
		var s sent
		return s, r.Scan(&s.id, &s.mode)
	})
	if err != nil {
		return err
	}
	for _, s := range list {
		if s.mode == notify.EmailInstant {
			if err := jobs.Enqueue(ctx, tx, notify.JobEmail, map[string]string{"id": s.id}); err != nil {
				return err
			}
		}
	}
	return nil
}
