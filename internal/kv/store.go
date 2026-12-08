package kv

import (
	"bytes"
	"errors"
	"fmt"
	"kvstore/internal/sstables"
	"kvstore/internal/wal"
	"os"
	"path"
	"syscall"
)

var ErrKeyNotFound = errors.New("key not found")

// SSTablees use dyanmic names stored in KV metadata

type KVOptions struct {
	Dirpath string
}
type KV struct {
	Options KVOptions
	meta    sstables.KVMetaStore
	version uint64
	log     wal.Log
	mem     SortedArray
	main    sstables.SortedFile
}

func (kv *KV) Open() error {
	kv.mem.Clear()

	if err := os.MkdirAll(kv.Options.Dirpath, 0755); err != nil {
		return err
	}

	// Configure metadata paths.
	kv.meta.Slots[0].FileName = path.Join(kv.Options.Dirpath, "meta0")
	kv.meta.Slots[1].FileName = path.Join(kv.Options.Dirpath, "meta1")

	// Open metadata.
	if err := kv.meta.Open(); err != nil {
		return err
	}

	// Recover the latest metadata.
	data := kv.meta.Get()
	kv.version = data.Version

	// Open the current SSTable, if one exists.
	if data.SSTable != "" {
		kv.main = sstables.SortedFile{
			FileName: path.Join(kv.Options.Dirpath, data.SSTable),
		}

		if err := kv.main.Open(); err != nil {
			_ = kv.meta.Close()
			return err
		}
	}

	// Open WAL.
	kv.log = wal.Log{
		FileName: path.Join(kv.Options.Dirpath, "kv_log"),
	}

	if err := kv.log.Open(); err != nil {
		_ = kv.main.Close()
		_ = kv.meta.Close()
		return err
	}

	// Replay WAL.
	if err := kv.replayWAL(); err != nil {
		_ = kv.main.Close()
		_ = kv.log.Close()
		_ = kv.meta.Close()
		return err
	}

	return nil
}

func (kv *KV) Close() error {
	return errors.Join(kv.main.Close(), kv.log.Close(), kv.meta.Close())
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
	nextVersion := kv.version + 1
	sstable := fmt.Sprintf("sstable_%d", nextVersion)

	newFile := sstables.SortedFile{
		FileName: path.Join(kv.Options.Dirpath, sstable),
	}

	merged := sstables.MergedSortedKV{&kv.mem, &kv.main}

	//  Create the new SST from MemTable + old SST
	if err := newFile.CreateFromSorted(merged); err != nil {
		_ = newFile.Close()
		_ = os.Remove(newFile.FileName)
		return err
	}

	oldFile := kv.main

	//  Update metadata to point to the new SST
	if err := kv.meta.Set(sstables.KVMetaData{
		SSTable: sstable,
	}); err != nil {
		_ = newFile.Close()
		_ = os.Remove(newFile.FileName)
		return err
	}

	//  Switch to the new SST
	kv.main = newFile
	kv.version = nextVersion

	//  Close the old SST
	if err := oldFile.Close(); err != nil {
		return err
	}

	// clear WAL and MemTable
	if err := kv.log.Truncate(); err != nil {
		return err
	}

	kv.mem.Clear()

	//  Remove old sst
	if oldFile.FileName != "" {
		if err := os.Remove(oldFile.FileName); err != nil {
			return err
		}
	}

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
