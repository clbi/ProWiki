package attachments

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestLocal(t *testing.T) {
	ctx := context.Background()
	if _, err := NewLocal("relative/dir"); err == nil {
		t.Fatal("relative folder accepted")
	}
	dir := filepath.Join(t.TempDir(), "files")
	l, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(ctx, l); err != nil {
		t.Fatalf("check: %v", err)
	}
	if err := l.Put(ctx, "attachments/abc", "text/plain", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	rc, err := l.Get(ctx, "attachments/abc")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	rc.Close()
	if string(b) != "hello" {
		t.Fatalf("read %q", b)
	}
	if err := l.Delete(ctx, "attachments/abc"); err != nil {
		t.Fatal(err)
	}
	if err := l.Delete(ctx, "attachments/abc"); err != nil {
		t.Fatalf("delete missing: %v", err)
	}
	for _, key := range []string{"../escape", "a/../../b", "/abs", `a\b`, "", "a//b"} {
		if err := l.Put(ctx, key, "", []byte("x")); err == nil {
			t.Errorf("key %q accepted", key)
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != "attachments" {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}
