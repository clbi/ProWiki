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

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/db"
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
	raised := found[:0]
	for i := range found {
		a := found[i]
		var ok bool
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var err error
			ok, err = raise(ctx, tx, v, window, &a)
			return err
		})
		if err != nil {
			return raised, fmt.Errorf("security alert for %s: %w", a.IP, err)
		}
		if !ok {
			continue
		}
		raised = append(raised, a)
		if a.Blocked && blocklist != nil {
			blocklist.Invalidate()
		}
	}
	return raised, nil
}

// raise alerts on a.IP unless another replica just did. It reports whether
// it raised the alert.
func raise(ctx context.Context, tx pgx.Tx, v sysconfig.Values, window time.Duration, a *Alert) (bool, error) {
	// Every replica runs Check; the lock and the second look make sure only
	// one of them alerts and notifies about an address.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('prowiki.security_alert:' || $1))`, a.IP); err != nil {
		return false, err
	}
	var done bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM security_events WHERE event = 'security.alert' AND ip = $1
		AND occurred_at > now() - make_interval(secs => $2))`, a.IP, window.Seconds()).Scan(&done); err != nil || done {
		return false, err
	}
	summary := fmt.Sprintf("%d suspicious events from %s in %d minutes (%s)", a.Count, a.IP, v.SecurityAlertWindowMinutes, strings.Join(a.Events, ", "))
	if v.SecurityAutoBlock && security.Blockable(a.IP) {
		until := time.Now().Add(time.Duration(v.SecurityBlockMinutes) * time.Minute)
		if _, err := Block(audit.WithActor(ctx, audit.SystemActor), tx, a.IP, summary, until, nil); err != nil {
			return false, err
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
		return false, err
	}
	return true, notify.Superadmins(ctx, tx, notify.KindSecurity, "Security alert: "+a.IP, msg, "/settings/security?ip="+a.IP)
}
