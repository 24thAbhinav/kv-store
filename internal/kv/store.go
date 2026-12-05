package kv

import (
	"bytes"
	"errors"
	"kvstore/internal/wal"
	"slices"
)

var ErrKeyNotFound = errors.New("key not found")

type KV struct {
	log  wal.Log
	keys [][]byte
	vals [][]byte
}

func (kv *KV) Open() error {

	kv.keys = make([][]byte, 0)
	kv.vals = make([][]byte, 0)
	kv.log = wal.Log{FileName: "store.wal"}

	if err := kv.log.Open(); err != nil {
		return err
	}

	return nil
}

func (kv *KV) Close() error {
	if err := kv.log.Close(); err != nil {
		return err
	}
	return nil
}

func (kv *KV) Get(key []byte) (val []byte, ok bool, err error) {

	idx, found := slices.BinarySearchFunc(
		kv.keys,
		key,
		bytes.Compare,
	)

	if !found {
		return nil, false, ErrKeyNotFound
	}

	return kv.vals[idx], true, nil
}

type UpdateMode int

const (
	ModeUpsert UpdateMode = 0 // insert or update
	ModeInsert UpdateMode = 1 // insert new
	ModeUpdate UpdateMode = 2 // update existing
)

// SetEx writes val according to mode and returns whether an existing value was
// replaced. A rejected mode operation returns false, nil and writes nothing.
func (kv *KV) SetEx(key []byte, val []byte, mode UpdateMode) (bool, error) {
	// _, exists := kv.mem[string(key)]
	idx, exists := slices.BinarySearchFunc(
		kv.keys,
		key,
		bytes.Compare,
	)
	switch mode {
	case ModeInsert:
		if exists {
			return false, nil
		}
	case ModeUpdate:
		if !exists {
			return false, nil
		}
	case ModeUpsert:

	default:
		return false, errors.New("invalid update mode")

	}

	ent := &wal.Entry{
		Key: key,
		Val: val,
	}

	if err := kv.log.Write(ent); err != nil {
		return false, err
	}

	if exists {
		kv.vals[idx] = val
	} else {
		kv.keys = slices.Insert(kv.keys, idx, key)
		kv.vals = slices.Insert(kv.vals, idx, val)
	}

	return exists, nil
}

// Set preserves the original upsert API and returns whether an existing value
// was replaced.
func (kv *KV) Set(key []byte, val []byte) (updated bool, err error) {
	return kv.SetEx(key, val, ModeUpsert)
}

func (kv *KV) Del(key []byte) (deleted bool, err error) {
	idx, exists := slices.BinarySearchFunc(
		kv.keys,
		key,
		bytes.Compare,
	)
	if !exists {
		return false, nil
	}

	entry := wal.Entry{
		Key:     key,
		Deleted: true,
	}

	if err := kv.log.Write(&entry); err != nil {
		return false, err
	}
	kv.keys = slices.Delete(kv.keys, idx, idx+1)
	kv.vals = slices.Delete(kv.vals, idx, idx+1)

	return true, nil

}
