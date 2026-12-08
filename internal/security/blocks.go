package security

import (
	"context"
	"errors"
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

// ScanBlock reads a row of ip_blocks selected as BlockColumns.
func ScanBlock(r pgx.Row) (Block, error) {
	var b Block
	return b, r.Scan(&b.IP, &b.Reason, &b.Automatic, &b.BlockedBy, &b.CreatedAt, &b.BlockedUntil)
}

// BlockColumns are the ip_blocks columns ScanBlock reads.
const BlockColumns = `ip, reason, automatic, blocked_by, created_at, blocked_until`

// ActiveBlocks lists blocks that have not expired, newest first.
func ActiveBlocks(ctx context.Context, db DB) ([]Block, error) {
	rows, err := db.Query(ctx, `SELECT `+BlockColumns+` FROM ip_blocks WHERE blocked_until > now() ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Block, error) { return ScanBlock(r) })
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
