package attachments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"

	"github.com/clbi/prowiki/internal/identity"
)

// Counts returns how many attachments each backend holds. Backends without
// files are left out.
func Counts(ctx context.Context, db identity.DB) (map[string]int, error) {
	rows, err := db.Query(ctx, `SELECT storage, count(*) FROM attachments GROUP BY storage`)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	defer rows.Close()
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return nil, err
		}
		out[name] = n
	}
	return out, rows.Err()
}

// ErrChanged is returned by Move when the attachment was deleted or moved
// by someone else while it was copied.
var ErrChanged = errors.New("attachment changed while it was moved")

// Move copies one attachment's content from the backend from to the
// backend to, checks it against the stored SHA-256, points the row at the
// new copy once it reads back with the same checksum, and then removes
// the old one. The row only changes if it still names from, so a file
// deleted meanwhile leaves no copy behind.
func (s Service) Move(ctx context.Context, db identity.DB, id, from, to string) error {
	if from == to {
		return nil
	}
	var ctype, sum string
	if err := db.QueryRow(ctx, `SELECT content_type, sha256 FROM attachments WHERE id::text = $1 AND storage = $2`, id, from).
		Scan(&ctype, &sum); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrChanged
		}
		return err
	}
	rc, err := s.open(ctx, db, id, from)
	if err != nil {
		return fmt.Errorf("read from %s: %w", from, err)
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return fmt.Errorf("read from %s: %w", from, err)
	}
	if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != sum {
		return fmt.Errorf("the copy in %s does not match its checksum", from)
	}
	var content []byte
	var dst Store
	if to == BackendDB {
		content = data
	} else {
		if dst, err = s.store(to); err != nil {
			return err
		}
		if err := dst.Put(ctx, ObjectKey(id), ctype, data); err != nil {
			return fmt.Errorf("write to %s: %w", to, err)
		}
		// Read the new copy back before anything points at it, so a cut
		// or damaged upload never costs the only good copy.
		if err := verify(ctx, dst, ObjectKey(id), sum); err != nil {
			_ = dst.Delete(ctx, ObjectKey(id))
			return fmt.Errorf("check the copy in %s: %w", to, err)
		}
	}
	tag, err := db.Exec(ctx, `UPDATE attachments SET storage = $3, data = $4 WHERE id::text = $1 AND storage = $2`, id, from, to, content)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrChanged
	}
	if err != nil {
		if dst != nil {
			_ = dst.Delete(ctx, ObjectKey(id))
		}
		return err
	}
	if from != BackendDB {
		if src, err := s.store(from); err == nil {
			// A leftover old copy is harmless: no row points at it.
			_ = src.Delete(ctx, ObjectKey(id))
		}
	}
	return nil
}

// verify reads key back from st and compares it with the SHA-256 sum.
func verify(ctx context.Context, st Store, key, sum string) error {
	rc, err := st.Get(ctx, key)
	if err != nil {
		return err
	}
	defer rc.Close()
	h := sha256.New()
	if _, err := io.Copy(h, rc); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return errors.New("it does not match its checksum")
	}
	return nil
}

// MigrateResult sums up a migration batch.
type MigrateResult struct {
	Moved  int `json:"moved"`
	Failed int `json:"failed"`
	// After is the last attachment id looked at; pass it to the next batch.
	After string `json:"after"`
	// Done is true when no attachments after After remain in from.
	Done bool `json:"done"`
	// LastError describes the last failure, if any.
	LastError string `json:"lastError,omitempty"`
}

// Migrate moves up to limit attachments with ids after after from one
// backend to another, in id order. Files that fail are skipped and counted,
// so one broken file does not stop the rest; run it again to retry them.
func (s Service) Migrate(ctx context.Context, db identity.DB, from, to, after string, limit int) (MigrateResult, error) {
	res := MigrateResult{After: after}
	if !ValidBackend(from) || !ValidBackend(to) {
		return res, fmt.Errorf("%w: unknown storage backend", identity.ErrInvalid)
	}
	if from == to {
		res.Done = true
		return res, nil
	}
	if to != BackendDB {
		if _, err := s.store(to); err != nil {
			return res, err
		}
	}
	rows, err := db.Query(ctx, `SELECT id::text FROM attachments WHERE storage = $1 AND ($2 = '' OR id > $2::uuid) ORDER BY id LIMIT $3`, from, after, limit)
	if err != nil {
		return res, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return res, err
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		res.After = id
		switch err := s.Move(ctx, db, id, from, to); {
		case err == nil:
			res.Moved++
		case errors.Is(err, ErrChanged):
		default:
			res.Failed++
			res.LastError = err.Error()
		}
	}
	res.Done = len(ids) < limit
	return res, nil
}
