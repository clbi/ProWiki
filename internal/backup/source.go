package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/clbi/prowiki/internal/attachments"
)

// Open returns the encrypted stream of a backup on disk: a folder with
// its parts (as downloaded from the storage), or one file holding the
// joined parts. With an index.json in the folder, its parts are checked
// against their checksums while they are read.
func Open(path string) (io.ReadCloser, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return os.Open(path)
	}
	var parts []Part
	if raw, err := os.ReadFile(filepath.Join(path, "index.json")); err == nil {
		var idx Index
		if err := json.Unmarshal(raw, &idx); err != nil {
			return nil, fmt.Errorf("read index.json: %w", err)
		}
		parts = idx.Parts
	} else {
		names, err := filepath.Glob(filepath.Join(path, "part-*.age"))
		if err != nil {
			return nil, err
		}
		sort.Strings(names)
		for _, n := range names {
			parts = append(parts, Part{Name: filepath.Base(n)})
		}
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("no backup parts (part-00001.age and on) in %s", path)
	}
	return &partReader{parts: parts, open: func(name string) (io.ReadCloser, error) {
		return os.Open(filepath.Join(path, name))
	}}, nil
}

// OpenStore returns the encrypted stream of the backup called name in a
// storage backend, reading its parts one by one.
func OpenStore(ctx context.Context, st attachments.Store, name string) (io.ReadCloser, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return nil, fmt.Errorf("invalid backup name %q", name)
	}
	idx, err := ReadIndex(ctx, st, name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", indexKey(name), err)
	}
	if len(idx.Parts) == 0 {
		return nil, fmt.Errorf("the backup %s has no parts", name)
	}
	return &partReader{parts: idx.Parts, open: func(part string) (io.ReadCloser, error) {
		return st.Get(ctx, key(name, part))
	}}, nil
}

// partReader joins parts, checking each against its size and checksum
// when they are known.
type partReader struct {
	parts []Part
	open  func(name string) (io.ReadCloser, error)
	i     int
	cur   io.ReadCloser
	h     hash.Hash
	n     int64
}

func (p *partReader) Read(b []byte) (int, error) {
	for {
		if p.cur == nil {
			if p.i >= len(p.parts) {
				return 0, io.EOF
			}
			rc, err := p.open(p.parts[p.i].Name)
			if err != nil {
				return 0, fmt.Errorf("open %s: %w", p.parts[p.i].Name, err)
			}
			p.cur, p.h, p.n = rc, sha256.New(), 0
		}
		n, err := p.cur.Read(b)
		p.h.Write(b[:n])
		p.n += int64(n)
		if errors.Is(err, io.EOF) {
			part := p.parts[p.i]
			p.cur.Close()
			p.cur = nil
			p.i++
			if part.SHA256 != "" && (p.n != part.Size || hex.EncodeToString(p.h.Sum(nil)) != part.SHA256) {
				return n, fmt.Errorf("%s is damaged: its checksum does not match index.json", part.Name)
			}
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}

func (p *partReader) Close() error {
	if p.cur != nil {
		return p.cur.Close()
	}
	return nil
}

// ReadIndex reads a backup's index.json from a store.
func ReadIndex(ctx context.Context, st attachments.Store, name string) (Index, error) {
	var idx Index
	rc, err := st.Get(ctx, indexKey(name))
	if err != nil {
		return idx, err
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, 16<<20))
	if err != nil {
		return idx, err
	}
	return idx, json.NewDecoder(bytes.NewReader(raw)).Decode(&idx)
}
