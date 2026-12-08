package securityalert

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/security"
)

// Block blocks ip until until, replacing an earlier block of it. by is the
// superadmin who set it, nil for an automatic block. The block, its audit
// entry (ADR 0008) and its security-log event are written with tx, so call
// it inside the transaction that should hold all three. The actor in ctx
// is recorded; automatic blocks run as audit.SystemActor.
func Block(ctx context.Context, tx security.DB, ip, reason string, until time.Time, by *string) (security.Block, error) {
	if ip = net.ParseIP(ip).String(); !security.Blockable(ip) {
		return security.Block{}, security.ErrInvalidIP
	}
	automatic := by == nil
	b, err := security.ScanBlock(tx.QueryRow(ctx, `
		INSERT INTO ip_blocks (ip, reason, automatic, blocked_by, blocked_until) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (ip) DO UPDATE SET reason = $2, automatic = $3, blocked_by = $4, blocked_until = $5, created_at = now()
		RETURNING `+security.BlockColumns, ip, security.Truncate(reason, 300), automatic, by, until))
	if err != nil {
		return security.Block{}, fmt.Errorf("security: block: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{Action: "ip.block", ObjectType: "ip_block", ObjectID: b.IP, After: b}); err != nil {
		return security.Block{}, err
	}
	actorType, msg := "system", "Address blocked automatically"
	if !automatic {
		actorType, msg = "user", "Address blocked"
	}
	return b, security.Log(ctx, tx, security.Event{Category: security.CategoryAdmin, Event: "ip.block", Severity: security.SeverityHigh, Message: msg,
		ActorID: by, ActorType: actorType, Details: map[string]any{"blockedIp": b.IP, "until": until.UTC().Format(time.RFC3339), "reason": b.Reason}})
}

// Unblock lifts the block of ip, records the lifted block as the audit
// entry's before value and logs it, all with tx. It reports whether there
// was a block.
func Unblock(ctx context.Context, tx security.DB, ip string, by *string) (bool, error) {
	before, err := security.ScanBlock(tx.QueryRow(ctx, `DELETE FROM ip_blocks WHERE ip = $1 RETURNING `+security.BlockColumns, ip))
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("security: unblock: %w", err)
	}
	if err := audit.Record(ctx, tx, audit.Entry{Action: "ip.unblock", ObjectType: "ip_block", ObjectID: ip, Before: before}); err != nil {
		return false, err
	}
	return true, security.Log(ctx, tx, security.Event{Category: security.CategoryAdmin, Event: "ip.unblock", Severity: security.SeverityMedium,
		Message: "Address unblocked", ActorID: by, ActorType: "user", Details: map[string]any{"blockedIp": ip}})
}
