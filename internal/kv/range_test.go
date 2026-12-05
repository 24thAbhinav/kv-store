package kv

import "testing"

func TestRangeAscendingStopsAtUpperBound(t *testing.T) {
	store := newStore(t)
	for _, key := range []string{"a", "c", "e"} {
		if _, err := store.Set([]byte(key), []byte(key)); err != nil {
			t.Fatalf("Set(%q) returned error: %v", key, err)
		}
	}

	iter, err := store.Range([]byte("b"), []byte("d"), false)
	if err != nil {
		t.Fatalf("Range() returned error: %v", err)
	}
	if !iter.Valid() || string(iter.Key()) != "c" {
		t.Fatalf("first range key = %q, want c", iter.Key())
	}

	if err := iter.Next(); err != nil {
		t.Fatalf("Next() returned error: %v", err)
	}
	if iter.Valid() {
		t.Fatalf("range remained valid at upper bound with key %q", iter.Key())
	}
}

func TestRangeDescendingMovesBackward(t *testing.T) {
	store := newStore(t)
	for _, key := range []string{"a", "c", "e"} {
		if _, err := store.Set([]byte(key), []byte(key)); err != nil {
			t.Fatalf("Set(%q) returned error: %v", key, err)
		}
	}

	iter, err := store.Range([]byte("e"), []byte("a"), true)
	if err != nil {
		t.Fatalf("Range() returned error: %v", err)
	}
	want := []string{"e", "c", "a"}
	for _, key := range want {
		if !iter.Valid() {
			t.Fatalf("range became invalid before key %q", key)
		}
		if got := string(iter.Key()); got != key {
			t.Fatalf("range key = %q, want %q", got, key)
		}
		if err := iter.Next(); err != nil {
			t.Fatalf("Next() returned error: %v", err)
		}
	}
	if iter.Valid() {
		t.Fatalf("range remained valid after lower bound with key %q", iter.Key())
	}
}
