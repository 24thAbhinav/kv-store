package kv

import (
	"bytes"
	"errors"
	"kvstore/internal/sstables"
	"kvstore/internal/wal"
	"os"
	"path"
	"path/filepath"
	"syscall"
)

var ErrKeyNotFound = errors.New("key not found")

const mainFileName = "store.sst"

type KV struct {
	log  wal.Log
	mem  SortedArray
	main sstables.SortedFile
}

func (kv *KV) Open() error {

	kv.mem.Clear()
	kv.main = sstables.SortedFile{FileName: mainFileName}
	if err := kv.main.Open(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	kv.log = wal.Log{FileName: "store.wal"}

	if err := kv.log.Open(); err != nil {
		_ = kv.main.Close()
		return err
	}
	if err := kv.replayWAL(); err != nil {
		_ = kv.main.Close()
		_ = kv.log.Close()
		return err
	}

	return nil
}

func (kv *KV) Close() error {
	return errors.Join(kv.main.Close(), kv.log.Close())
}

func (kv *KV) Get(key []byte) (val []byte, ok bool, err error) {
	iter, err := kv.Seek(key)
	if err != nil {
		return nil, false, err
	}
	if !iter.Valid() || !bytes.Equal(iter.Key(), key) {
		return nil, false, ErrKeyNotFound
	}
	return iter.Val(), true, nil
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
	_, exists, err := kv.Get(key)
	if err != nil && err != ErrKeyNotFound {
		return false, err
	}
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

	if _, err := kv.mem.Set(key, val); err != nil {
		return false, err
	}
	return exists, nil
}

// Set preserves the original upsert API and returns whether an existing value
// was replaced.
func (kv *KV) Set(key []byte, val []byte) (updated bool, err error) {
	return kv.SetEx(key, val, ModeUpsert)
}

func (kv *KV) Del(key []byte) (deleted bool, err error) {
	_, existed, err := kv.Get(key)
	if err != nil && err != ErrKeyNotFound {
		return false, err
	}
	if !existed {
		return false, nil
	}
	entry := wal.Entry{
		Key:     key,
		Deleted: true,
	}

	if err := kv.log.Write(&entry); err != nil {
		return false, err
	}

	if _, err := kv.mem.Del(key); err != nil {
		return false, err
	}
	return existed, nil

}

func (kv *KV) Compact() error {
	// 1. Merge MemTable and SSTable, output to a temporary file.

	//create a temp path
	tmp, err := os.CreateTemp(filepath.Dir(kv.main.FileName), "kvstore-compact-*.sst")
	if err != nil {
		return err
	}

	tempPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		return err
	}
	defer os.Remove(tempPath)

	file := sstables.SortedFile{FileName: tempPath}
	m := sstables.MergedSortedKV{&kv.mem, &kv.main}
	if err := file.CreateFromSorted(m); err != nil {
		_ = file.Close()
		return err
	}
	// 2. Replace the original SSTable (atomic operation).
	if err := renameSync(file.FileName, kv.main.FileName); err != nil {
		_ = file.Close()
		return err
	}
	file.FileName = kv.main.FileName
	if err := kv.main.Close(); err != nil {
		_ = file.Close()
		return err
	}
	kv.main = file
	// 3. Drop the MemTable and the log.

	if err := kv.log.Truncate(); err != nil {
		return err
	}

	kv.mem.Clear()
	return nil
}

func (kv *KV) replayWAL() error {
	for {
		var entry wal.Entry
		eof, err := kv.log.Read(&entry)
		if err != nil {
			return err
		}
		if eof {
			return nil
		}

		if entry.Deleted {
			if _, err := kv.mem.Del(entry.Key); err != nil {
				return err
			}
			continue
		}
		if _, err := kv.mem.Set(entry.Key, entry.Val); err != nil {
			return err
		}
	}
}

func renameSync(src string, dst string) error {
	if err := os.Rename(src, dst); err != nil {
		return err
	}
	return syncDir(dst)
}

func syncDir(file string) error {
	flags := os.O_RDONLY | syscall.O_DIRECTORY

	dirfd, err := syscall.Open(path.Dir(file), flags, 0o644)

	if err != nil {
		return err
	}
	defer syscall.Close(dirfd)
	return syscall.Fsync(dirfd)
}
