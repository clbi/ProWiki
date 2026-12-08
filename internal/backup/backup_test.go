package backup

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clbi/prowiki/internal/sysconfig"
)

func TestOrder(t *testing.T) {
	list := []Table{{Name: "comments"}, {Name: "items"}, {Name: "pages"}, {Name: "spaces"}, {Name: "users"}}
	deps := map[string][]string{
		"comments": {"items", "users"},
		"items":    {"spaces", "items"}, // self reference
		"pages":    {"spaces", "pages"},
		"spaces":   {"users"},
	}
	var got []string
	for _, t := range order(list, deps) {
		got = append(got, t.Name)
	}
	pos := map[string]int{}
	for i, n := range got {
		pos[n] = i
	}
	for child, parents := range deps {
		for _, p := range parents {
			if p != child && pos[p] > pos[child] {
				t.Fatalf("order %v: %s before %s", got, child, p)
			}
		}
	}
	if len(got) != len(list) {
		t.Fatalf("order: %v", got)
	}
	// A cycle still lists every table.
	if n := len(order([]Table{{Name: "a"}, {Name: "b"}}, map[string][]string{"a": {"b"}, "b": {"a"}})); n != 2 {
		t.Fatalf("cycle: %d tables", n)
	}
}

func TestSchedule(t *testing.T) {
	daily := sysconfig.Backup{Target: "local", Schedule: "daily", Hour: 2}
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := Slot(daily, at("2026-12-08T01:59:00Z")); !got.Equal(at("2026-12-07T02:00:00Z")) {
		t.Fatalf("before the hour: %s", got)
	}
	if got := Slot(daily, at("2026-12-08T02:00:00Z")); !got.Equal(at("2026-12-08T02:00:00Z")) {
		t.Fatalf("at the hour: %s", got)
	}
	if got := Next(daily, at("2026-12-08T10:00:00Z")); !got.Equal(at("2026-12-09T02:00:00Z")) {
		t.Fatalf("next: %s", got)
	}
	weekly := sysconfig.Backup{Target: "local", Schedule: "sunday", Hour: 23}
	// 2026-12-08 is a Tuesday.
	if got := Slot(weekly, at("2026-12-08T10:00:00Z")); !got.Equal(at("2026-12-06T23:00:00Z")) {
		t.Fatalf("weekly slot: %s", got)
	}
	if got := Next(weekly, at("2026-12-08T10:00:00Z")); !got.Equal(at("2026-12-13T23:00:00Z")) {
		t.Fatalf("weekly next: %s", got)
	}
}

func TestEncryptAndParts(t *testing.T) {
	var enc bytes.Buffer
	w, err := Encrypt(&enc, "a long enough passphrase")
	if err != nil {
		t.Fatal(err)
	}
	plain := bytes.Repeat([]byte("ProWiki backup "), 5000)
	w.Write(plain)
	w.Close()
	if _, err := Decrypt(bytes.NewReader(enc.Bytes()), "another passphrase!"); err == nil || !strings.Contains(err.Error(), "wrong passphrase") {
		t.Fatalf("wrong passphrase: %v", err)
	}

	// Split into parts on disk, as the storage holds them, and read back.
	dir := t.TempDir()
	data := enc.Bytes()
	for i, n := 0, 1; i < len(data); i, n = i+1000, n+1 {
		os.WriteFile(filepath.Join(dir, partName(n)), data[i:min(i+1000, len(data))], 0o600)
	}
	rc, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Decrypt(rc, "a long enough passphrase")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("round trip: %v, %d bytes", err, len(got))
	}

	// A missing part is noticed.
	os.Remove(filepath.Join(dir, partName(2)))
	rc, _ = Open(dir)
	if r, err := Decrypt(rc, "a long enough passphrase"); err == nil {
		if _, err := io.ReadAll(r); err == nil {
			t.Fatal("read a backup with a missing part")
		}
	}

	// With an index, a damaged part is named.
	pw := &partWriter{st: dirStore(dir), name: "x", size: 1000}
	pw.Write(data)
	pw.flush()
	idx := `{"parts":[`
	for i, p := range pw.parts {
		if i > 0 {
			idx += ","
		}
		idx += `{"name":"` + p.Name + `","size":` + itoa(p.Size) + `,"sha256":"` + p.SHA256 + `"}`
	}
	idx += `]}`
	sub := filepath.Join(dir, "backups", "x")
	os.WriteFile(filepath.Join(sub, "index.json"), []byte(idx), 0o600)
	b, _ := os.ReadFile(filepath.Join(sub, partName(1)))
	b[100] ^= 1
	os.WriteFile(filepath.Join(sub, partName(1)), b, 0o600)
	rc, _ = Open(sub)
	if _, err := io.ReadAll(rc); err == nil || !strings.Contains(err.Error(), "part-00001.age is damaged") {
		t.Fatalf("damaged part: %v", err)
	}
}
