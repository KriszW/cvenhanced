package blobstore

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func newStore(t *testing.T) *FS {
	t.Helper()
	s, err := NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPutOpenDelete(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)

	if err := s.Put(ctx, "uploads/l1/f1", strings.NewReader("hello")); err != nil {
		t.Fatal(err)
	}
	b, err := s.Open(ctx, "uploads/l1/f1")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(b)
	_ = b.Close()
	if string(data) != "hello" || b.Info().Size != 5 {
		t.Errorf("read %q size %d", data, b.Info().Size)
	}

	if err := s.Delete(ctx, "uploads/l1/f1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(ctx, "uploads/l1/f1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("open after delete: %v", err)
	}
	if err := s.Delete(ctx, "uploads/l1/f1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Root, "uploads", "l1")); !os.IsNotExist(err) {
		t.Errorf("empty directory left behind: %v", err)
	}
}

func TestPutReplacesAtomicallyAndLeavesNoTempFiles(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_ = s.Put(ctx, "a/b", strings.NewReader("one"))
	_ = s.Put(ctx, "a/b", strings.NewReader("two"))

	entries, _ := os.ReadDir(filepath.Join(s.Root, "a"))
	if len(entries) != 1 {
		t.Errorf("files in dir = %d, want 1", len(entries))
	}
	b, _ := s.Open(ctx, "a/b")
	defer b.Close()
	data, _ := io.ReadAll(b)
	if string(data) != "two" {
		t.Errorf("content %q", data)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestFailedPutLeavesNothing(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if err := s.Put(ctx, "a/b", failingReader{}); err == nil {
		t.Fatal("want error")
	}
	var keys []string
	_ = s.Walk(ctx, "a", func(key string, _ Info) error { keys = append(keys, key); return nil })
	entries, _ := os.ReadDir(filepath.Join(s.Root, "a"))
	if len(keys) != 0 || len(entries) != 0 {
		t.Errorf("left behind: keys %v, entries %d", keys, len(entries))
	}
}

func TestRejectsUnsafeKeys(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	for _, key := range []string{"../x", "a/../../x", "/abs", "A/B", "a//b", "a/b/", "", `a\b`, "a/.tmp"} {
		if err := s.Put(ctx, key, strings.NewReader("x")); err == nil {
			t.Errorf("Put(%q) accepted", key)
		}
	}
}

func TestWalkListsKeysUnderPrefix(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	for _, key := range []string{"uploads/l1/a", "uploads/l2/b", "other/c"} {
		_ = s.Put(ctx, key, strings.NewReader("x"))
	}
	var keys []string
	if err := s.Walk(ctx, "uploads", func(key string, info Info) error {
		keys = append(keys, key)
		if info.Size != 1 || info.ModTime.IsZero() {
			t.Errorf("info %+v", info)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"uploads/l1/a", "uploads/l2/b"}) {
		t.Errorf("keys %v", keys)
	}
	if err := s.Walk(ctx, "missing", func(string, Info) error { return nil }); err != nil {
		t.Errorf("walk of missing prefix: %v", err)
	}
}
