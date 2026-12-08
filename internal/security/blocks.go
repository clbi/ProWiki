package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Block is a client address whose requests are refused until BlockedUntil.
type Block struct {
	IP           string    `json:"ip"`
	Reason       string    `json:"reason"`
	Automatic    bool      `json:"automatic"`
	BlockedBy    *string   `json:"-"`
	CreatedAt    time.Time `json:"createdAt"`
	BlockedUntil time.Time `json:"blockedUntil"`
}

// DB is what blocks need from a pool or transaction.
type DB interface {
	Execer
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ErrInvalidIP is returned for an address that cannot be blocked.
var ErrInvalidIP = errors.New("security: not a valid public IP address")

// Blockable reports whether ip may be blocked: a valid address that is not
// loopback, private or unspecified, so a proxy or the server itself is
// never locked out.
func Blockable(ip string) bool {
	a := net.ParseIP(ip)
	return a != nil && !a.IsLoopback() && !a.IsPrivate() && !a.IsUnspecified() && !a.IsLinkLocalUnicast()
}

// SetBlock blocks ip until until, replacing an earlier block of it, and
// logs it. by is the superadmin who set it, nil for automatic blocks.
func SetBlock(ctx context.Context, db DB, ip, reason string, until time.Time, automatic bool, by *string) (Block, error) {
	if ip = net.ParseIP(ip).String(); !Blockable(ip) {
		return Block{}, ErrInvalidIP
	}
	b := Block{IP: ip, Reason: Truncate(reason, 300), Automatic: automatic, BlockedBy: by, BlockedUntil: until}
	err := db.QueryRow(ctx, `
		INSERT INTO ip_blocks (ip, reason, automatic, blocked_by, blocked_until) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (ip) DO UPDATE SET reason = $2, automatic = $3, blocked_by = $4, blocked_until = $5, created_at = now()
		RETURNING created_at`, b.IP, b.Reason, automatic, by, until).Scan(&b.CreatedAt)
	if err != nil {
		return Block{}, fmt.Errorf("security: block: %w", err)
	}
	actorType := "system"
	msg := "Address blocked automatically"
	if by != nil {
		actorType, msg = "user", "Address blocked"
	}
	return b, Log(ctx, db, Event{Category: CategoryAdmin, Event: "ip.block", Severity: SeverityHigh, Message: msg,
		ActorID: by, ActorType: actorType, Details: map[string]any{"blockedIp": b.IP, "until": until.UTC().Format(time.RFC3339), "reason": b.Reason}})
}

// RemoveBlock lifts the block of ip and logs it. It reports whether there
// was one.
func RemoveBlock(ctx context.Context, db DB, ip string, by *string) (bool, error) {
	tag, err := db.Exec(ctx, `DELETE FROM ip_blocks WHERE ip = $1`, ip)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	return true, Log(ctx, db, Event{Category: CategoryAdmin, Event: "ip.unblock", Severity: SeverityMedium, Message: "Address unblocked",
		ActorID: by, ActorType: "user", Details: map[string]any{"blockedIp": ip}})
}

// ActiveBlocks lists blocks that have not expired, newest first.
func ActiveBlocks(ctx context.Context, db DB) ([]Block, error) {
	rows, err := db.Query(ctx, `
		SELECT ip, reason, automatic, blocked_by, created_at, blocked_until FROM ip_blocks
		WHERE blocked_until > now() ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Block, error) {
		var b Block
		return b, r.Scan(&b.IP, &b.Reason, &b.Automatic, &b.BlockedBy, &b.CreatedAt, &b.BlockedUntil)
	})
}

// PruneBlocks deletes expired blocks.
func PruneBlocks(ctx context.Context, db Execer) error {
	_, err := db.Exec(ctx, `DELETE FROM ip_blocks WHERE blocked_until < now() - interval '1 day'`)
	return err
}

// Blocklist answers whether an address is blocked from a copy of the
// active blocks, reloaded at most every refresh, so requests do not query
// the database.
type Blocklist struct {
	DB interface {
		Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	}
	Refresh time.Duration

	mu     sync.Mutex
	loaded time.Time
	until  map[string]time.Time
}

// Blocked reports whether ip has an active block.
func (l *Blocklist) Blocked(ctx context.Context, ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.until == nil || now.Sub(l.loaded) > l.refresh() {
		if m, err := l.load(ctx); err == nil {
			l.until, l.loaded = m, now
		} else if l.until == nil {
			return false // fail open: a database problem must not lock everyone out
		}
	}
	t, ok := l.until[ip]
	return ok && now.Before(t)
}

// Invalidate makes the next check reload the blocks, after a change.
func (l *Blocklist) Invalidate() {
	l.mu.Lock()
	l.loaded = time.Time{}
	l.mu.Unlock()
}

func (l *Blocklist) refresh() time.Duration {
	if l.Refresh <= 0 {
		return 15 * time.Second
	}
	return l.Refresh
}

func (l *Blocklist) load(ctx context.Context) (map[string]time.Time, error) {
	rows, err := l.DB.Query(ctx, `SELECT ip, blocked_until FROM ip_blocks WHERE blocked_until > now()`)
	if err != nil {
		return nil, err
	}
	m := map[string]time.Time{}
	for rows.Next() {
		var ip string
		var t time.Time
		if err := rows.Scan(&ip, &t); err != nil {
			rows.Close()
			return nil, err
		}
		m[ip] = t
	}
	return m, rows.Err()
}
