package attachments_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"

	"github.com/clbi/prowiki/internal/attachments"
	"github.com/clbi/prowiki/internal/audit"
	"github.com/clbi/prowiki/internal/testdb"
)

// memStore keeps objects in memory; damage flips a byte of every Put.
type memStore struct {
	mu     sync.Mutex
	objs   map[string][]byte
	damage bool
}

func (m *memStore) Put(_ context.Context, key, _ string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := bytes.Clone(data)
	if m.damage && len(cp) > 0 {
		cp[0] ^= 0xff
	}
	m.objs[key] = cp
	return nil
}

func (m *memStore) Get(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.objs[key]
	if !ok {
		return nil, errors.New("not found")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m *memStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objs, key)
	return nil
}

func TestMoveChecksTheNewCopy(t *testing.T) {
	pool := testdb.New(t)
	ctx := audit.WithActor(t.Context(), audit.SystemActor)
	var spaceID, pageID string
	if err := pool.QueryRow(ctx, `INSERT INTO spaces (key, name, type) VALUES ('MV', 'Move', 'general') RETURNING id`).Scan(&spaceID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO pages (space_id, title) VALUES ($1, 'Page') RETURNING id`, spaceID).Scan(&pageID); err != nil {
		t.Fatal(err)
	}
	src := &memStore{objs: map[string][]byte{}}
	bad := &memStore{objs: map[string][]byte{}, damage: true}
	svc := attachments.Service{Target: attachments.BackendLocal, Stores: map[string]attachments.Store{attachments.BackendLocal: src, attachments.BackendS3: bad}}
	a, err := svc.Create(ctx, pool, attachments.Owner{SpaceID: spaceID, PageID: pageID}, "", "note.txt", "text/plain", []byte("evidence"))
	if err != nil {
		t.Fatal(err)
	}

	// The destination damages the file: the move fails and the old copy stays.
	if err := svc.Move(ctx, pool, a.ID, attachments.BackendLocal, attachments.BackendS3); err == nil {
		t.Fatal("move into a damaging store succeeded")
	}
	if len(src.objs) != 1 || len(bad.objs) != 0 {
		t.Fatalf("after failed move: source %d, destination %d objects", len(src.objs), len(bad.objs))
	}
	var storage string
	if err := pool.QueryRow(ctx, `SELECT storage FROM attachments WHERE id = $1`, a.ID).Scan(&storage); err != nil || storage != attachments.BackendLocal {
		t.Fatalf("row points at %q (%v)", storage, err)
	}

	// A good destination takes it.
	bad.damage = false
	if err := svc.Move(ctx, pool, a.ID, attachments.BackendLocal, attachments.BackendS3); err != nil {
		t.Fatal(err)
	}
	if len(src.objs) != 0 || len(bad.objs) != 1 {
		t.Fatalf("after move: source %d, destination %d objects", len(src.objs), len(bad.objs))
	}
}
