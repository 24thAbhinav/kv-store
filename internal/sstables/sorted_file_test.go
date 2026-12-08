package sstables_test

import (
	"bytes"
	"path/filepath"
	"testing"

	"kvstore/internal/kv"
	"kvstore/internal/sstables"
)

func TestSortedFileRoundTripAndSeek(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.sst")
	var source kv.SortedArray
	source.Push([]byte("a"), []byte("one"), false)
	source.Push([]byte("b"), []byte("two"), false)

	file := &sstables.SortedFile{FileName: path}
	if err := file.CreateFromSorted(&source); err != nil {
		t.Fatalf("CreateFromSorted() returned error: %v", err)
	}
	defer file.Close()

	iter, err := file.Iter()
	if err != nil {
		t.Fatalf("Iter() returned error: %v", err)
	}
	for _, want := range [][2]string{{"a", "one"}, {"b", "two"}} {
		if !iter.Valid() {
			t.Fatalf("iterator became invalid before %q", want[0])
		}
		if got := string(iter.Key()); got != want[0] {
			t.Fatalf("key = %q, want %q", got, want[0])
		}
		if got := string(iter.Val()); got != want[1] {
			t.Fatalf("value = %q, want %q", got, want[1])
		}
		if err := iter.Next(); err != nil {
			t.Fatalf("Next() returned error: %v", err)
		}
	}
	if iter.Valid() {
		t.Fatal("iterator remained valid after final record")
	}

	iter, err = file.Seek([]byte("b"))
	if err != nil {
		t.Fatalf("Seek(b) returned error: %v", err)
	}
	if !iter.Valid() || string(iter.Key()) != "b" || !bytes.Equal(iter.Val(), []byte("two")) {
		t.Fatalf("Seek(b) = %q=%q, want b=two", iter.Key(), iter.Val())
	}
}

func TestSortedFileKeepsTombstones(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.sst")
	var source kv.SortedArray
	source.Push([]byte("a"), []byte("one"), false)
	source.Push([]byte("b"), nil, true)
	source.Push([]byte("c"), []byte("three"), false)

	file := &sstables.SortedFile{FileName: path}
	if err := file.CreateFromSorted(&source); err != nil {
		t.Fatalf("CreateFromSorted() returned error: %v", err)
	}
	defer file.Close()

	iter, err := file.Iter()
	if err != nil {
		t.Fatalf("Iter() returned error: %v", err)
	}

	want := []struct {
		key     string
		deleted bool
	}{{"a", false}, {"b", true}, {"c", false}}

	for _, entry := range want {
		if !iter.Valid() {
			t.Fatalf("iterator became invalid before %q", entry.key)
		}
		if got := string(iter.Key()); got != entry.key {
			t.Fatalf("key = %q, want %q", got, entry.key)
		}
		if got := iter.Deleted(); got != entry.deleted {
			t.Fatalf("Deleted(%q) = %t, want %t", entry.key, got, entry.deleted)
		}
		if err := iter.Next(); err != nil {
			t.Fatalf("Next() returned error: %v", err)
		}
	}
	if iter.Valid() {
		t.Fatal("iterator remained valid after final record")
	}
}

func TestMergedSortedKVDuplicatePriorityAndDirection(t *testing.T) {
	var newer kv.SortedArray
	newer.Push([]byte("a"), []byte("new"), false)
	newer.Push([]byte("b"), []byte("b"), false)
	var older kv.SortedArray
	older.Push([]byte("a"), []byte("old"), false)
	older.Push([]byte("c"), []byte("c"), false)

	merged := sstables.MergedSortedKV{&newer, &older}
	iter, err := merged.Iter()
	if err != nil {
		t.Fatalf("Iter() returned error: %v", err)
	}

	var keys []string
	var values []string
	for iter.Valid() {
		keys = append(keys, string(iter.Key()))
		values = append(values, string(iter.Val()))
		if err := iter.Next(); err != nil {
			t.Fatalf("Next() returned error: %v", err)
		}
	}
	if len(keys) != 3 || keys[0] != "a" || keys[1] != "b" || keys[2] != "c" {
		t.Fatalf("merged keys = %v, want [a b c]", keys)
	}
	if values[0] != "new" {
		t.Fatalf("duplicate value = %q, want new", values[0])
	}

	if err := iter.Prev(); err != nil {
		t.Fatalf("Prev() at end returned error: %v", err)
	}
	if !iter.Valid() {
		t.Fatal("Prev() at end became invalid, want c")
	}
	if string(iter.Key()) != "c" {
		t.Fatalf("Prev() at end = %q, want c", iter.Key())
	}

	if err := iter.Prev(); err != nil {
		t.Fatalf("second Prev() returned error: %v", err)
	}
	if !iter.Valid() || string(iter.Key()) != "b" {
		t.Fatalf("second Prev() = %q, want b", iter.Key())
	}
	if err := iter.Next(); err != nil {
		t.Fatalf("Next() after Prev() returned error: %v", err)
	}
	if !iter.Valid() || string(iter.Key()) != "c" {
		t.Fatalf("Next() after Prev() = %q, want c", iter.Key())
	}
}

func TestMergedSortedKVPrevAtBeginningIsInvalid(t *testing.T) {
	var source kv.SortedArray
	source.Push([]byte("a"), []byte("a"), false)
	source.Push([]byte("b"), []byte("b"), false)

	iter, err := (sstables.MergedSortedKV{&source}).Iter()
	if err != nil {
		t.Fatalf("Iter() returned error: %v", err)
	}
	if err := iter.Prev(); err != nil {
		t.Fatalf("Prev() at beginning returned error: %v", err)
	}
	if iter.Valid() {
		t.Fatalf("Prev() at beginning remained valid at key %q", iter.Key())
	}
	if err := iter.Next(); err != nil {
		t.Fatalf("Next() after beginning returned error: %v", err)
	}
	if !iter.Valid() {
		t.Fatal("Next() after beginning remained invalid, want a")
	}
	if string(iter.Key()) != "a" {
		t.Fatalf("Next() after beginning = %q, want a", iter.Key())
	}
}
