package kv

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"kvstore/internal/wal"
)

func TestKVRecoversWALAfterReopen(t *testing.T) {
	t.Chdir(t.TempDir())

	first := &KV{}
	if err := first.Open(); err != nil {
		t.Fatalf("first Open() returned error: %v", err)
	}
	if _, err := first.Set([]byte("name"), []byte("Ada")); err != nil {
		t.Fatalf("Set() returned error: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("first Close() returned error: %v", err)
	}

	second := &KV{}
	if err := second.Open(); err != nil {
		t.Fatalf("second Open() returned error: %v", err)
	}
	defer second.Close()

	value, ok, err := second.Get([]byte("name"))
	if err != nil || !ok || !bytes.Equal(value, []byte("Ada")) {
		t.Fatalf("Get(name) = %q, %t, %v; want Ada, true, nil", value, ok, err)
	}
}

func TestKVCompactReadsFromSSTable(t *testing.T) {
	store := newStore(t)
	if _, err := store.Set([]byte("name"), []byte("Ada")); err != nil {
		t.Fatalf("Set() returned error: %v", err)
	}
	if err := store.Compact(); err != nil {
		t.Fatalf("Compact() returned error: %v", err)
	}

	value, ok, err := store.Get([]byte("name"))
	if err != nil || !ok || !bytes.Equal(value, []byte("Ada")) {
		t.Fatalf("Get(name) after Compact() = %q, %t, %v; want Ada, true, nil", value, ok, err)
	}

	if _, err := store.Set([]byte("name"), []byte("Grace")); err != nil {
		t.Fatalf("Set(updated) returned error: %v", err)
	}
	value, ok, err = store.Get([]byte("name"))
	if err != nil || !ok || !bytes.Equal(value, []byte("Grace")) {
		t.Fatalf("Get(name) after update = %q, %t, %v; want Grace, true, nil", value, ok, err)
	}
}

func TestKVModesCheckSSTableKeys(t *testing.T) {
	store := newStore(t)
	if _, err := store.Set([]byte("name"), []byte("Ada")); err != nil {
		t.Fatalf("Set() returned error: %v", err)
	}
	if err := store.Compact(); err != nil {
		t.Fatalf("Compact() returned error: %v", err)
	}

	updated, err := store.SetEx([]byte("name"), []byte("Grace"), ModeInsert)
	if err != nil {
		t.Fatalf("ModeInsert returned error: %v", err)
	}
	if updated {
		t.Fatal("ModeInsert reported an update for an SSTable key")
	}

	updated, err = store.SetEx([]byte("name"), []byte("Grace"), ModeUpdate)
	if err != nil || !updated {
		t.Fatalf("ModeUpdate = %t, %v; want true, nil", updated, err)
	}
}

func TestKVDeleteSSTableKeyAndCompact(t *testing.T) {
	store := newStore(t)
	if _, err := store.Set([]byte("name"), []byte("Ada")); err != nil {
		t.Fatalf("Set() returned error: %v", err)
	}
	if err := store.Compact(); err != nil {
		t.Fatalf("first Compact() returned error: %v", err)
	}

	deleted, err := store.Del([]byte("name"))
	if err != nil || !deleted {
		t.Fatalf("Del() = %t, %v; want true, nil", deleted, err)
	}
	if _, ok, err := store.Get([]byte("name")); err != ErrKeyNotFound || ok {
		t.Fatalf("Get(deleted) = %t, %v; want false, %v", ok, err, ErrKeyNotFound)
	}

	if err := store.Compact(); err != nil {
		t.Fatalf("second Compact() returned error: %v", err)
	}
	if _, ok, err := store.Get([]byte("name")); err != ErrKeyNotFound || ok {
		t.Fatalf("Get(deleted after compact) = %t, %v; want false, %v", ok, err, ErrKeyNotFound)
	}
}

func TestKVCompactionKeepsLatestValuesAndDeletes(t *testing.T) {
	store := newStore(t)
	for _, entry := range []struct {
		key string
		val string
	}{
		{key: "a", val: "one"},
		{key: "b", val: "one"},
		{key: "c", val: "one"},
	} {
		if _, err := store.Set([]byte(entry.key), []byte(entry.val)); err != nil {
			t.Fatalf("Set(%q) returned error: %v", entry.key, err)
		}
	}
	if err := store.Compact(); err != nil {
		t.Fatalf("first Compact() returned error: %v", err)
	}
	if _, err := store.Set([]byte("a"), []byte("two")); err != nil {
		t.Fatalf("Set(a update) returned error: %v", err)
	}
	if _, err := store.Del([]byte("b")); err != nil {
		t.Fatalf("Del(b) returned error: %v", err)
	}
	if err := store.Compact(); err != nil {
		t.Fatalf("second Compact() returned error: %v", err)
	}

	value, ok, err := store.Get([]byte("a"))
	if err != nil || !ok || !bytes.Equal(value, []byte("two")) {
		t.Fatalf("Get(a) = %q, %t, %v; want two, true, nil", value, ok, err)
	}
	if _, ok, err := store.Get([]byte("b")); err != ErrKeyNotFound || ok {
		t.Fatalf("Get(b) = %t, %v; want false, %v", ok, err, ErrKeyNotFound)
	}
	value, ok, err = store.Get([]byte("c"))
	if err != nil || !ok || !bytes.Equal(value, []byte("one")) {
		t.Fatalf("Get(c) = %q, %t, %v; want one, true, nil", value, ok, err)
	}
}

func TestKVReplaysUpdatesAndTombstonesFromWAL(t *testing.T) {
	t.Chdir(t.TempDir())
	first := &KV{}
	if err := first.Open(); err != nil {
		t.Fatalf("first Open() returned error: %v", err)
	}
	if _, err := first.Set([]byte("a"), []byte("one")); err != nil {
		t.Fatalf("first Set(a) returned error: %v", err)
	}
	if _, err := first.Set([]byte("a"), []byte("two")); err != nil {
		t.Fatalf("second Set(a) returned error: %v", err)
	}
	if _, err := first.Set([]byte("b"), []byte("one")); err != nil {
		t.Fatalf("Set(b) returned error: %v", err)
	}
	if _, err := first.Del([]byte("b")); err != nil {
		t.Fatalf("Del(b) returned error: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("first Close() returned error: %v", err)
	}

	second := &KV{}
	if err := second.Open(); err != nil {
		t.Fatalf("second Open() returned error: %v", err)
	}
	defer second.Close()
	value, ok, err := second.Get([]byte("a"))
	if err != nil || !ok || !bytes.Equal(value, []byte("two")) {
		t.Fatalf("replayed Get(a) = %q, %t, %v; want two, true, nil", value, ok, err)
	}
	if _, ok, err := second.Get([]byte("b")); err != ErrKeyNotFound || ok {
		t.Fatalf("replayed Get(b) = %t, %v; want false, %v", ok, err, ErrKeyNotFound)
	}
}

func TestKVIgnoresTruncatedWALTail(t *testing.T) {
	t.Chdir(t.TempDir())
	first := &KV{}
	if err := first.Open(); err != nil {
		t.Fatalf("first Open() returned error: %v", err)
	}
	if _, err := first.Set([]byte("name"), []byte("Ada")); err != nil {
		t.Fatalf("Set() returned error: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("first Close() returned error: %v", err)
	}

	fp, err := os.OpenFile("store.wal", os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatalf("OpenFile() returned error: %v", err)
	}
	if _, err := fp.Write([]byte{1, 2, 3}); err != nil {
		t.Fatalf("Write(truncated tail) returned error: %v", err)
	}
	if err := fp.Close(); err != nil {
		t.Fatalf("truncated tail Close() returned error: %v", err)
	}

	second := &KV{}
	if err := second.Open(); err != nil {
		t.Fatalf("Open() with truncated tail returned error: %v", err)
	}
	defer second.Close()
	value, ok, err := second.Get([]byte("name"))
	if err != nil || !ok || !bytes.Equal(value, []byte("Ada")) {
		t.Fatalf("Get(name) after truncated tail = %q, %t, %v; want Ada, true, nil", value, ok, err)
	}
}

func TestKVRejectsCorruptWALDuringRecovery(t *testing.T) {
	t.Chdir(t.TempDir())
	first := &KV{}
	if err := first.Open(); err != nil {
		t.Fatalf("first Open() returned error: %v", err)
	}
	if _, err := first.Set([]byte("name"), []byte("Ada")); err != nil {
		t.Fatalf("Set() returned error: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("first Close() returned error: %v", err)
	}

	fp, err := os.OpenFile("store.wal", os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("OpenFile() returned error: %v", err)
	}
	if _, err := fp.WriteAt([]byte{0xff}, 0); err != nil {
		t.Fatalf("WriteAt() returned error: %v", err)
	}
	if err := fp.Close(); err != nil {
		t.Fatalf("corrupt WAL Close() returned error: %v", err)
	}

	second := &KV{}
	if err := second.Open(); !errors.Is(err, wal.ErrBadSum) {
		t.Fatalf("Open() with corrupt WAL returned %v, want %v", err, wal.ErrBadSum)
	}
}

func TestKVSeekHidesDeletedKeysAcrossSources(t *testing.T) {
	store := newStore(t)
	if _, err := store.Set([]byte("a"), []byte("one")); err != nil {
		t.Fatalf("Set(a) returned error: %v", err)
	}
	if _, err := store.Set([]byte("b"), []byte("two")); err != nil {
		t.Fatalf("Set(b) returned error: %v", err)
	}
	if err := store.Compact(); err != nil {
		t.Fatalf("Compact() returned error: %v", err)
	}
	if _, err := store.Del([]byte("a")); err != nil {
		t.Fatalf("Del(a) returned error: %v", err)
	}

	iter, err := store.Seek([]byte("a"))
	if err != nil {
		t.Fatalf("Seek(a) returned error: %v", err)
	}
	if !iter.Valid() || string(iter.Key()) != "b" {
		t.Fatalf("Seek(a) = %q, want b", iter.Key())
	}
}

func TestKVERecoversVersionFromSSTableFiles(t *testing.T) {
	t.Chdir(t.TempDir())

	first := &KV{}
	if err := first.Open(); err != nil {
		t.Fatalf("first Open() returned error: %v", err)
	}
	if _, err := first.Set([]byte("a"), []byte("one")); err != nil {
		t.Fatalf("Set(a) returned error: %v", err)
	}
	if err := first.Compact(); err != nil {
		t.Fatalf("first Compact() returned error: %v", err)
	}
	if _, err := first.Set([]byte("b"), []byte("two")); err != nil {
		t.Fatalf("Set(b) returned error: %v", err)
	}
	if err := first.Compact(); err != nil {
		t.Fatalf("second Compact() returned error: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("first Close() returned error: %v", err)
	}

	// Snapshot the SSTable files that exist on disk.
	existing, err := filepath.Glob("sstable_*")
	if err != nil || len(existing) == 0 {
		t.Fatalf("Glob(sstable_*) = %v, %v; want at least one SSTable", existing, err)
	}

	var maxVersion uint64
	for _, name := range existing {
		var version uint64
		if _, err := fmt.Sscanf(name, "sstable_%d", &version); err != nil {
			t.Fatalf("Sscanf(%q) returned error: %v", name, err)
		}
		if version > maxVersion {
			maxVersion = version
		}
	}

	// Simulate lost metadata: both slots removed.
	for _, name := range []string{"meta0", "meta1"} {
		if err := os.Remove(name); err != nil {
			t.Fatalf("Remove(%s) returned error: %v", name, err)
		}
	}

	second := &KV{}
	if err := second.Open(); err != nil {
		t.Fatalf("second Open() returned error: %v", err)
	}
	defer second.Close()

	if second.version < maxVersion {
		t.Fatalf("version = %d, want >= %d recovered from SSTable files", second.version, maxVersion)
	}

	if _, err := second.Set([]byte("c"), []byte("three")); err != nil {
		t.Fatalf("Set(c) returned error: %v", err)
	}
	if err := second.Compact(); err != nil {
		t.Fatalf("third Compact() returned error: %v", err)
	}

	// The flush must not have reused (truncated) an existing SSTable name.
	for _, name := range existing {
		if _, err := os.Stat(name); err != nil {
			t.Fatalf("Stat(%s) returned error, existing SSTable was lost: %v", name, err)
		}
	}
}
