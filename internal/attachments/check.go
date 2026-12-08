package attachments

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// ErrCheck wraps failures of Check.
var ErrCheck = errors.New("storage check failed")

// Check writes, reads back and deletes a small test file in store.
func Check(ctx context.Context, store Store) error {
	key := "prowiki-check-" + time.Now().UTC().Format("20060102T150405.000000000") + ".txt"
	want := []byte("ProWiki storage check")
	if err := store.Put(ctx, key, "text/plain", want); err != nil {
		return err
	}
	rc, err := store.Get(ctx, key)
	if err != nil {
		return err
	}
	got, err := io.ReadAll(io.LimitReader(rc, 1<<10))
	rc.Close()
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("%w: the file read back differs from the one written", ErrCheck)
	}
	return store.Delete(ctx, key)
}
