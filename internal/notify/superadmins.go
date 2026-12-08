package notify

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/identity"
	"github.com/clbi/prowiki/internal/jobs"
)

// KindBackup is a failed backup, for superadmins.
const KindBackup = "backup"

// Superadmins sends a notification about the system, not about a page or
// item, to every active superadmin, and queues an email for those who want
// instant email.
func Superadmins(ctx context.Context, db identity.DB, kind, title, body, link string) error {
	if r := []rune(body); len(r) > 500 {
		body = string(r[:500]) + "…"
	}
	rows, err := db.Query(ctx, `
		INSERT INTO notifications (user_id, kind, title, body, link)
		SELECT id, $1, $2, $3, $4 FROM users WHERE global_role = 'superadmin' AND status = 'active'
		RETURNING id, coalesce((SELECT email FROM notification_settings s WHERE s.user_id = notifications.user_id), 'instant')`,
		kind, title, body, link)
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
		if s.mode == EmailInstant {
			if err := jobs.Enqueue(ctx, db, JobEmail, map[string]string{"id": s.id}); err != nil {
				return err
			}
		}
	}
	return nil
}
