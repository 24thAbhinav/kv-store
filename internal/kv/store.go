package kv

import (
	"errors"
	"kvstore/internal/wal"
)

var ErrKeyNotFound = errors.New("key not found")

type KV struct {
	log wal.Log
	mem map[string][]byte
}

func (kv *KV) Open() error {
	kv.mem = map[string][]byte{}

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
	value, success := kv.mem[string(key)]

	if !success {
		return nil, false, ErrKeyNotFound
	}

	return value, true, nil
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
	_, exists := kv.mem[string(key)]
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

	kv.mem[string(key)] = val

	return exists, nil
}

// Set preserves the original upsert API and returns whether an existing value
// was replaced.
func (kv *KV) Set(key []byte, val []byte) (updated bool, err error) {
	return kv.SetEx(key, val, ModeUpsert)
}

func (kv *KV) Del(key []byte) (deleted bool, err error) {
	_, deleted = kv.mem[string(key)]
	if !deleted {
		return false, nil
	}

	entry := wal.Entry{
		Key:     key,
		Deleted: true,
	}

	if err := kv.log.Write(&entry); err != nil {
		return false, err
	}
	delete(kv.mem, string(key))

	return deleted, nil
}
