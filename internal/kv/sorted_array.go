package kv

import (
	"bytes"
	"kvstore/internal/sstables"
	"slices"
)

type SortedArray struct {
	keys    [][]byte
	vals    [][]byte
	deleted []bool
}

func (arr *SortedArray) EstimatedSize() int {
	return len(arr.keys)
}

func (arr *SortedArray) Iter() (sstables.SortedKVIter, error) {
	return &SortedArrayIter{
		keys:    arr.keys,
		vals:    arr.vals,
		deleted: arr.deleted,
	}, nil
}

func (arr *SortedArray) Seek(key []byte) (sstables.SortedKVIter, error) {
	pos, _ := slices.BinarySearchFunc(arr.keys, key, bytes.Compare)

	return &SortedArrayIter{
		keys:    arr.keys,
		vals:    arr.vals,
		deleted: arr.deleted,
		pos:     pos,
	}, nil
}

func (arr *SortedArray) Key(i int) []byte {
	return arr.keys[i]
}

func (arr *SortedArray) Clear() {
	arr.keys = nil
	arr.vals = nil
	arr.deleted = nil
}

func (arr *SortedArray) Push(key []byte, val []byte, deleted bool) {
	arr.keys = append(arr.keys, key)
	arr.vals = append(arr.vals, val)
	arr.deleted = append(arr.deleted, deleted)
}

func (arr *SortedArray) Pop() {
	if len(arr.keys) == 0 {
		return
	}

	arr.keys = arr.keys[:len(arr.keys)-1]
	arr.vals = arr.vals[:len(arr.vals)-1]
	arr.deleted = arr.deleted[:len(arr.deleted)-1]
}

func (arr *SortedArray) Get(key []byte) (val []byte, ok bool, err error) {
	idx, found := slices.BinarySearchFunc(arr.keys, key, bytes.Compare)
	if !found || arr.deleted[idx] {
		return nil, false, ErrKeyNotFound
	}

	return arr.vals[idx], true, nil
}

func (arr *SortedArray) Set(key []byte, val []byte) (updated bool, err error) {
	idx, exists := slices.BinarySearchFunc(arr.keys, key, bytes.Compare)

	if exists {
		arr.vals[idx] = val
		arr.deleted[idx] = false
		return true, nil
	}

	arr.keys = slices.Insert(arr.keys, idx, key)
	arr.vals = slices.Insert(arr.vals, idx, val)
	arr.deleted = slices.Insert(arr.deleted, idx, false)

	return false, nil
}

func (arr *SortedArray) Del(key []byte) (deleted bool, err error) {
	idx, exists := slices.BinarySearchFunc(arr.keys, key, bytes.Compare)

	if exists {
		wasLive := !arr.deleted[idx]
		arr.vals[idx] = nil
		arr.deleted[idx] = true
		return wasLive, nil
	}

	arr.keys = slices.Insert(arr.keys, idx, key)
	arr.vals = slices.Insert(arr.vals, idx, nil)
	arr.deleted = slices.Insert(arr.deleted, idx, true)

	return false, nil
}
