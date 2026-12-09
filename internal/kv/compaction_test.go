package kv

import (
	"os"
	"path/filepath"
	"testing"
)

func newStoreWithOptions(t *testing.T, opts KVOptions) *KV {
	t.Helper()

	t.Chdir(t.TempDir())

	if opts.Dirpath == "" {
		opts.Dirpath = "."
	}

	store := &KV{Options: opts}
	if err := store.Open(); err != nil {
		t.Fatalf("Open() returned error: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func flush(t *testing.T, store *KV, key, val string) {
	t.Helper()

	if _, err := store.Set([]byte(key), []byte(val)); err != nil {
		t.Fatalf("Set(%q) returned error: %v", key, err)
	}
	if err := store.CompactLog(); err != nil {
		t.Fatalf("CompactLog() returned error: %v", err)
	}
}

func flushDelete(t *testing.T, store *KV, key string) {
	t.Helper()

	if _, err := store.Del([]byte(key)); err != nil {
		t.Fatalf("Del(%q) returned error: %v", key, err)
	}
	if err := store.CompactLog(); err != nil {
		t.Fatalf("CompactLog() returned error: %v", err)
	}
}

func get(t *testing.T, store *KV, key string) (string, bool) {
	t.Helper()

	val, ok, err := store.Get([]byte(key))
	if err != nil && err != ErrKeyNotFound {
		t.Fatalf("Get(%q) returned error: %v", key, err)
	}
	return string(val), ok
}

// entriesOf returns key -> deleted for every entry of one SSTable level.
func entriesOf(t *testing.T, store *KV, level int) map[string]bool {
	t.Helper()

	iter, err := store.main[level].Iter()
	if err != nil {
		t.Fatalf("Iter(level %d) returned error: %v", level, err)
	}

	entries := map[string]bool{}
	for iter.Valid() {
		entries[string(iter.Key())] = iter.Deleted()
		if err := iter.Next(); err != nil {
			t.Fatalf("Next() returned error: %v", err)
		}
	}
	return entries
}

func TestCompactLogInsertsNewestSSTableFirst(t *testing.T) {
	store := newStoreWithOptions(t, KVOptions{LogShreshold: 100, GrowthFactor: 4})

	flush(t, store, "a", "one")
	if len(store.main) != 1 {
		t.Fatalf("SSTables = %d, want 1", len(store.main))
	}
	first := store.main[0].FileName

	flush(t, store, "b", "two")
	if len(store.main) != 2 {
		t.Fatalf("SSTables = %d, want 2", len(store.main))
	}
	if store.main[0].FileName == first {
		t.Fatal("newest SSTable is not at index 0")
	}
	if store.main[1].FileName != first {
		t.Fatal("existing SSTable was not kept at index 1")
	}
	if len(store.mem.keys) != 0 {
		t.Fatal("MemTable was not cleared after a successful flush")
	}

	if val, ok := get(t, store, "a"); !ok || val != "one" {
		t.Fatalf("Get(a) = %q, %t; want one, true", val, ok)
	}
	if val, ok := get(t, store, "b"); !ok || val != "two" {
		t.Fatalf("Get(b) = %q, %t; want two, true", val, ok)
	}
}

func TestMergeReplacesAdjacentSSTablesAndKeepsOrder(t *testing.T) {
	store := newStoreWithOptions(t, KVOptions{LogShreshold: 100, GrowthFactor: 4})

	flush(t, store, "a", "one")
	flush(t, store, "b", "two")
	flush(t, store, "c", "three")

	// main = [c, b, a], newest first.
	names := []string{
		store.main[0].FileName,
		store.main[1].FileName,
		store.main[2].FileName,
	}
	version := store.version

	// Merge the middle pair (b + a).
	if err := store.compactSSTable(1); err != nil {
		t.Fatalf("compactSSTable(1) returned error: %v", err)
	}

	if len(store.main) != 2 {
		t.Fatalf("SSTables = %d, want 2", len(store.main))
	}
	if store.main[0].FileName != names[0] {
		t.Fatal("SSTable before the merged pair changed position")
	}
	merged := store.main[1].FileName
	if merged == names[1] || merged == names[2] {
		t.Fatal("merged pair was not replaced by a new SSTable")
	}
	if store.version != version+1 {
		t.Fatalf("version = %d, want %d", store.version, version+1)
	}

	for key, want := range map[string]string{"a": "one", "b": "two", "c": "three"} {
		if val, ok := get(t, store, key); !ok || val != want {
			t.Fatalf("Get(%s) = %q, %t; want %q, true", key, val, ok, want)
		}
	}
}

func TestNewerSSTableValueWins(t *testing.T) {
	store := newStoreWithOptions(t, KVOptions{LogShreshold: 100, GrowthFactor: 4})

	flush(t, store, "a", "old")
	flush(t, store, "a", "new")

	// Priority before any merge.
	if val, ok := get(t, store, "a"); !ok || val != "new" {
		t.Fatalf("Get(a) = %q, %t; want new, true", val, ok)
	}

	// Priority after merging the two SSTables.
	if err := store.compactSSTable(0); err != nil {
		t.Fatalf("compactSSTable(0) returned error: %v", err)
	}
	if val, ok := get(t, store, "a"); !ok || val != "new" {
		t.Fatalf("Get(a) after merge = %q, %t; want new, true", val, ok)
	}

	entries := entriesOf(t, store, 0)
	if len(entries) != 1 {
		t.Fatalf("merged entries = %v, want a single a", entries)
	}
}

func TestTombstoneHidesOlderValueAndSurvivesNonOldestMerge(t *testing.T) {
	store := newStoreWithOptions(t, KVOptions{LogShreshold: 100, GrowthFactor: 4})

	flush(t, store, "a", "old") // oldest
	flushDelete(t, store, "a")
	flush(t, store, "b", "x") // newest

	// main = [b, tombstone(a), a=old]
	if _, ok := get(t, store, "a"); ok {
		t.Fatal("Get(a) found a deleted key")
	}

	// Merge the newest two: the tombstone is not at the oldest level and
	// must be kept because a=old still exists below it.
	if err := store.compactSSTable(0); err != nil {
		t.Fatalf("compactSSTable(0) returned error: %v", err)
	}

	entries := entriesOf(t, store, 0)
	deleted, ok := entries["a"]
	if !ok || !deleted {
		t.Fatalf("merged entries = %v, want a tombstone for a", entries)
	}
	if _, ok := get(t, store, "a"); ok {
		t.Fatal("Get(a) found a deleted key after merge")
	}
}

func TestTombstoneDroppedAtOldestLevel(t *testing.T) {
	store := newStoreWithOptions(t, KVOptions{LogShreshold: 100, GrowthFactor: 4})

	flush(t, store, "a", "old")
	flushDelete(t, store, "a")
	flush(t, store, "b", "x")

	// First merge keeps the tombstone (older level still exists).
	if err := store.compactSSTable(0); err != nil {
		t.Fatalf("compactSSTable(0) returned error: %v", err)
	}

	// Second merge is the oldest pair: the tombstone and the shadowed old
	// value must both disappear.
	if err := store.compactSSTable(0); err != nil {
		t.Fatalf("compactSSTable(0) returned error: %v", err)
	}
	if len(store.main) != 1 {
		t.Fatalf("SSTables = %d, want 1", len(store.main))
	}

	entries := entriesOf(t, store, 0)
	if _, ok := entries["a"]; ok {
		t.Fatalf("merged entries = %v, want no entry for a", entries)
	}
	if _, ok := get(t, store, "a"); ok {
		t.Fatal("Get(a) found a deleted key")
	}
	if val, ok := get(t, store, "b"); !ok || val != "x" {
		t.Fatalf("Get(b) = %q, %t; want x, true", val, ok)
	}
}

func TestCompactCascadesMerges(t *testing.T) {
	store := newStoreWithOptions(t, KVOptions{LogShreshold: 1, GrowthFactor: 4})

	flush(t, store, "a", "one")
	flush(t, store, "b", "two")
	flushDelete(t, store, "a")

	if len(store.main) != 3 {
		t.Fatalf("SSTables = %d, want 3", len(store.main))
	}

	// With a capacity of 1 every level overflows, so Compact must keep
	// merging until a single SSTable is left.
	if err := store.Compact(); err != nil {
		t.Fatalf("Compact() returned error: %v", err)
	}
	if len(store.main) != 1 {
		t.Fatalf("SSTables after Compact = %d, want 1", len(store.main))
	}

	if _, ok := get(t, store, "a"); ok {
		t.Fatal("Get(a) found a deleted key after cascade")
	}
	if val, ok := get(t, store, "b"); !ok || val != "two" {
		t.Fatalf("Get(b) = %q, %t; want two, true", val, ok)
	}
}

func TestReopenAfterCompaction(t *testing.T) {
	t.Chdir(t.TempDir())

	opts := KVOptions{Dirpath: ".", LogShreshold: 100, GrowthFactor: 4}

	first := &KV{Options: opts}
	if err := first.Open(); err != nil {
		t.Fatalf("first Open() returned error: %v", err)
	}
	flush(t, first, "a", "one")
	flush(t, first, "b", "two")
	flushDelete(t, first, "b")
	if err := first.Compact(); err != nil {
		t.Fatalf("Compact() returned error: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("first Close() returned error: %v", err)
	}

	second := &KV{Options: opts}
	if err := second.Open(); err != nil {
		t.Fatalf("second Open() returned error: %v", err)
	}
	defer second.Close()

	if val, ok := get(t, second, "a"); !ok || val != "one" {
		t.Fatalf("Get(a) after reopen = %q, %t; want one, true", val, ok)
	}
	if _, ok := get(t, second, "b"); ok {
		t.Fatal("Get(b) after reopen found a deleted key")
	}
}

func TestShouldMergeUsesCapacityPolicy(t *testing.T) {
	store := newStoreWithOptions(t, KVOptions{LogShreshold: 2, GrowthFactor: 2})

	// One SSTable with 3 keys, then one with a single key on top.
	for _, key := range []string{"a", "b", "c"} {
		if _, err := store.Set([]byte(key), []byte("1")); err != nil {
			t.Fatalf("Set(%q) returned error: %v", key, err)
		}
	}
	if err := store.CompactLog(); err != nil {
		t.Fatalf("CompactLog() returned error: %v", err)
	}
	flush(t, store, "d", "1")

	// level 0: size 1, capacity 2 -> no merge.
	if store.shouldMerge(0) {
		t.Fatal("shouldMerge(0) = true with size 1 and capacity 2")
	}
	// level 1: size 3, capacity 2*2 = 4 -> no merge.
	if store.shouldMerge(1) {
		t.Fatal("shouldMerge(1) = true with size 3 and capacity 4")
	}

	// Lowering the threshold to 1 lowers every capacity.
	store.Options.LogShreshold = 1

	if !store.shouldMerge(0) {
		t.Fatal("shouldMerge(0) = false with size 1 and capacity 1")
	}
	// level 1: capacity 1*2 = 2, size 3 -> merge.
	if !store.shouldMerge(1) {
		t.Fatal("shouldMerge(1) = false with size 3 and capacity 2")
	}
}

func TestCompactLogRemovesSSTableWhenMetadataFails(t *testing.T) {
	store := newStoreWithOptions(t, KVOptions{LogShreshold: 100, GrowthFactor: 4})

	if _, err := store.Set([]byte("a"), []byte("one")); err != nil {
		t.Fatalf("Set(a) returned error: %v", err)
	}

	// Force every metadata write to fail.
	if err := store.meta.Close(); err != nil {
		t.Fatalf("meta.Close() returned error: %v", err)
	}

	if err := store.CompactLog(); err == nil {
		t.Fatal("CompactLog() returned nil error, want metadata failure")
	}

	matches, err := filepath.Glob("sstable_*")
	if err != nil {
		t.Fatalf("Glob() returned error: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("partially created SSTables left behind: %v", matches)
	}

	// The data must still be readable from the MemTable.
	if val, ok := get(t, store, "a"); !ok || val != "one" {
		t.Fatalf("Get(a) = %q, %t; want one, true", val, ok)
	}
}

func TestCompactLogKeepsCollidingSSTable(t *testing.T) {
	store := newStoreWithOptions(t, KVOptions{LogShreshold: 100, GrowthFactor: 4})

	if _, err := store.Set([]byte("a"), []byte("one")); err != nil {
		t.Fatalf("Set(a) returned error: %v", err)
	}

	// Occupy the next SSTable name so the flush collides with it.
	if err := os.WriteFile("sstable_1", []byte("keep"), 0o644); err != nil {
		t.Fatalf("WriteFile() returned error: %v", err)
	}

	if err := store.CompactLog(); err == nil {
		t.Fatal("CompactLog() returned nil error, want a name collision")
	}

	content, err := os.ReadFile("sstable_1")
	if err != nil || string(content) != "keep" {
		t.Fatalf("sstable_1 = %q, %v; want keep, nil (existing file must not be removed)", content, err)
	}

	// The data must still be readable from the MemTable.
	if val, ok := get(t, store, "a"); !ok || val != "one" {
		t.Fatalf("Get(a) = %q, %t; want one, true", val, ok)
	}
}

func TestRangeAcrossSSTablesSkipsTombstones(t *testing.T) {
	store := newStoreWithOptions(t, KVOptions{LogShreshold: 100, GrowthFactor: 4})

	flush(t, store, "a", "1")
	flush(t, store, "b", "2")
	flush(t, store, "c", "3")

	if _, err := store.Del([]byte("b")); err != nil {
		t.Fatalf("Del(b) returned error: %v", err)
	}

	iter, err := store.Range([]byte("a"), []byte("c"), false)
	if err != nil {
		t.Fatalf("Range() returned error: %v", err)
	}

	var keys []string
	for iter.Valid() {
		keys = append(keys, string(iter.Key()))
		if err := iter.Next(); err != nil {
			t.Fatalf("Next() returned error: %v", err)
		}
	}

	if len(keys) != 2 || keys[0] != "a" || keys[1] != "c" {
		t.Fatalf("range keys = %v, want [a c]", keys)
	}
}
