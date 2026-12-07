package kv

import (
	"bytes"
	"reflect"
	"testing"

	"kvstore/internal/sstables"
)

var (
	_ sstables.SortedKV     = (*SortedArray)(nil)
	_ sstables.SortedKVIter = (*SortedArrayIter)(nil)
)

func TestSortedArrayOperations(t *testing.T) {
	var arr SortedArray
	arr.Push([]byte("a"), []byte("1"), false)
	arr.Push([]byte("b"), []byte("2"), false)

	if got := arr.EstimatedSize(); got != 2 {
		t.Fatalf("EstimatedSize() = %d, want 2", got)
	}
	if got := string(arr.Key(1)); got != "b" {
		t.Fatalf("Key(1) = %q, want b", got)
	}

	value, ok, err := arr.Get([]byte("b"))
	if err != nil || !ok || string(value) != "2" {
		t.Fatalf("Get(b) = %q, %t, %v; want 2, true, nil", value, ok, err)
	}
	if _, ok, err := arr.Get([]byte("missing")); err != ErrKeyNotFound || ok {
		t.Fatalf("Get(missing) = %t, %v; want false, %v", ok, err, ErrKeyNotFound)
	}

	updated, err := arr.Set([]byte("b"), []byte("updated"))
	if err != nil || !updated {
		t.Fatalf("Set(existing) = %t, %v; want true, nil", updated, err)
	}
	updated, err = arr.Set([]byte("c"), []byte("3"))
	if err != nil || updated {
		t.Fatalf("Set(new) = %t, %v; want false, nil", updated, err)
	}

	deleted, err := arr.Del([]byte("b"))
	if err != nil || !deleted {
		t.Fatalf("Del(existing) = %t, %v; want true, nil", deleted, err)
	}
	deleted, err = arr.Del([]byte("missing"))
	if err != nil || deleted {
		t.Fatalf("Del(missing) = %t, %v; want false, nil", deleted, err)
	}

	iter, err := arr.Iter()
	if err != nil {
		t.Fatalf("Iter() returned error: %v", err)
	}
	var keys []string
	var deletedFlags []bool
	for iter.Valid() {
		keys = append(keys, string(bytes.Clone(iter.Key())))
		deletedFlags = append(deletedFlags, iter.Deleted())
		if err := iter.Next(); err != nil {
			t.Fatalf("Iter.Next() returned error: %v", err)
		}
	}
	if got, want := keys, []string{"a", "b", "c", "missing"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("iterated keys = %q, want %q", got, want)
	}
	if got, want := deletedFlags, []bool{false, true, false, true}; !reflect.DeepEqual(got, want) {
		t.Fatalf("iterated tombstones = %t, want %t", got, want)
	}

	arr.Pop()
	if got := arr.EstimatedSize(); got != 3 {
		t.Fatalf("EstimatedSize() after Pop = %d, want 3", got)
	}
	arr.Clear()
	if got := arr.EstimatedSize(); got != 0 {
		t.Fatalf("EstimatedSize() after Clear = %d, want 0", got)
	}
}
