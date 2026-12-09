package kv

import (
	"bytes"
	"errors"
	"fmt"
	"kvstore/internal/sstables"
	"kvstore/internal/wal"
	"math"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"
)

var ErrKeyNotFound = errors.New("key not found")

// SSTablees use dyanmic names stored in KV metadata

type KVOptions struct {
	Dirpath      string
	LogShreshold int     //max keys in the mem table before flush
	GrowthFactor float32 //size ratio between adjacent tables
}
type KV struct {
	Options KVOptions
	meta    sstables.KVMetaStore
	version uint64
	log     wal.Log
	mem     SortedArray
	main    []sstables.SortedFile
}

func (kv *KV) Open() error {
	kv.mem.Clear()

	if kv.Options.Dirpath == "" {
		kv.Options.Dirpath = "."
	}

	if kv.Options.LogShreshold == 0 {
		kv.Options.LogShreshold = 1
	}

	if kv.Options.GrowthFactor == 0 {
		kv.Options.GrowthFactor = 4
	}

	if kv.Options.LogShreshold < 0 || kv.Options.GrowthFactor <= 1 {
		return fmt.Errorf("invalid KVOptions: LogShreshold=%d, GrowthFactor=%v", kv.Options.LogShreshold, kv.Options.GrowthFactor)
	}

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

	// Make the metadata files' directory entries durable before any metadata
	// is committed to them.
	if err := syncDir(path.Join(kv.Options.Dirpath, "meta0")); err != nil {
		_ = kv.meta.Close()
		return err
	}

	// Recover the latest metadata.
	data := kv.meta.Get()
	kv.version = data.Version

	// Never reuse a version that already exists on disk, even if metadata is
	// stale or was lost: a reused name would truncate a live SSTable.
	entries, err := os.ReadDir(kv.Options.Dirpath)
	if err != nil {
		_ = kv.meta.Close()
		return err
	}

	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "sstable_") {
			continue
		}

		version, err := strconv.ParseUint(strings.TrimPrefix(name, "sstable_"), 10, 64)
		if err != nil {
			continue
		}

		if version > kv.version {
			kv.version = version
		}
	}

	kv.main = make([]sstables.SortedFile, 0, len(data.SSTables))

	// Open the current SSTable, if one exists.
	for _, name := range data.SSTables {
		file := sstables.SortedFile{
			FileName: path.Join(kv.Options.Dirpath, name),
		}

		if err := file.Open(); err != nil {
			for i := range kv.main {
				_ = kv.main[i].Close()
			}
			_ = kv.meta.Close()
			return err
		}

		kv.main = append(kv.main, file)
	}

	// Open WAL.
	kv.log = wal.Log{
		FileName: path.Join(kv.Options.Dirpath, "kv_log"),
	}

	if err := kv.log.Open(); err != nil {
		for i := range kv.main {
			_ = kv.main[i].Close()
		}

		_ = kv.meta.Close()
		return err
	}

	// Replay WAL.
	if err := kv.replayWAL(); err != nil {
		for i := range kv.main {
			_ = kv.main[i].Close()
		}

		_ = kv.log.Close()
		_ = kv.meta.Close()
		return err
	}

	return nil
}

func (kv *KV) Close() error {
	var errs []error

	for i := range kv.main {
		errs = append(errs, kv.main[i].Close())
	}

	errs = append(errs, kv.log.Close())
	errs = append(errs, kv.meta.Close())

	return errors.Join(errs...)
}

// Seek returns a merged iterator over the MemTable and all SSTables.
// The iterator is only valid until the next mutation of kv.main (Compact):
// compaction closes the SSTable files the iterator points into, and the
// iterator API has no Close, so callers must not keep it across a Compact.
func (kv *KV) Seek(key []byte) (sstables.SortedKVIter, error) {
	levels := sstables.MergedSortedKV{&kv.mem}

	for i := range kv.main {
		levels = append(levels, &kv.main[i])
	}

	iter, err := levels.Seek(key)
	if err != nil {
		return nil, err
	}

	return sstables.FilterDeleted(iter)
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
	if kv.mem.EstimatedSize() >= kv.Options.LogShreshold {
		if err := kv.CompactLog(); err != nil {
			return err
		}
	}

	for i := 0; i < len(kv.main)-1; i++ {
		if kv.shouldMerge(i) {
			if err := kv.compactSSTable(i); err != nil {
				return err
			}
			i--
			continue
		}
	}

	return nil
}

func (kv *KV) shouldMerge(level int) bool {
	capacity := float64(kv.Options.LogShreshold) *
		math.Pow(float64(kv.Options.GrowthFactor), float64(level))

	return float64(kv.main[level].EstimatedSize()) >= capacity
}
func (kv *KV) compactSSTable(level int) error {
	nextVersion := kv.version + 1
	filename := fmt.Sprintf("sstable_%d", nextVersion)

	newFile := sstables.SortedFile{
		FileName: path.Join(kv.Options.Dirpath, filename),
	}

	// Merge newer SSTable first, older SSTable second.
	var merged sstables.SortedKV = sstables.MergedSortedKV{
		&kv.main[level],
		&kv.main[level+1],
	}

	// Remove tombstones when merging into the last level.
	if len(kv.main) == level+2 {
		merged = sstables.NoDeletedSortedKV{
			SortedKV: merged,
		}
	}

	// Write merged data into a new SSTable.
	if err := newFile.CreateFromSorted(merged); err != nil {
		_ = newFile.Close()
		// A name collision means the file is not ours
		if !os.IsExist(err) {
			_ = os.Remove(newFile.FileName)
		}
		return err
	}

	// Make the new SSTable's directory entry durable before metadata
	// references it.
	if err := syncDir(newFile.FileName); err != nil {
		_ = newFile.Close()
		_ = os.Remove(newFile.FileName)
		return err
	}

	// Prepare updated metadata.
	names := make([]string, 0, len(kv.main)-1)

	for i, file := range kv.main {
		if i == level {
			names = append(names, filename)
		} else if i != level+1 {
			names = append(names, path.Base(file.FileName))
		}
	}

	// Commit metadata.
	if err := kv.meta.Set(sstables.KVMetaData{
		Version:  nextVersion,
		SSTables: names,
	}); err != nil {
		_ = newFile.Close()
		_ = os.Remove(newFile.FileName)
		return err
	}

	// Save old files before replacing them.
	oldFiles := []sstables.SortedFile{
		kv.main[level],
		kv.main[level+1],
	}

	// Replace two SSTables with the merged SSTable.
	updated := make([]sstables.SortedFile, 0, len(kv.main)-1)

	updated = append(updated, kv.main[:level]...)
	updated = append(updated, newFile)
	updated = append(updated, kv.main[level+2:]...)

	kv.main = updated
	kv.version = nextVersion

	// Close and remove old SSTables.
	for _, oldFile := range oldFiles {
		if err := oldFile.Close(); err != nil {
			return err
		}

		if err := os.Remove(oldFile.FileName); err != nil {
			return err
		}
	}

	// Make the removals durable.
	if err := syncDir(newFile.FileName); err != nil {
		return err
	}

	return nil
}
func (kv *KV) CompactLog() error {
	if len(kv.mem.keys) == 0 {
		return nil
	}

	nextVersion := kv.version + 1
	sstable := fmt.Sprintf("sstable_%d", nextVersion)

	newFile := sstables.SortedFile{
		FileName: path.Join(kv.Options.Dirpath, sstable),
	}

	// 1. Flush MemTable only, including tombstones.
	if err := newFile.CreateFromSorted(&kv.mem); err != nil {
		_ = newFile.Close()
		// A name collision means the file is not ours: never remove it.
		if !os.IsExist(err) {
			_ = os.Remove(newFile.FileName)
		}
		return err
	}

	// Make the new SSTable's directory entry durable before metadata
	// references it.
	if err := syncDir(newFile.FileName); err != nil {
		_ = newFile.Close()
		_ = os.Remove(newFile.FileName)
		return err
	}

	// 2. Prepare metadata with newest SSTable first.
	names := []string{sstable}

	for _, file := range kv.main {
		names = append(names, path.Base(file.FileName))
	}

	// 3. Commit metadata.
	if err := kv.meta.Set(sstables.KVMetaData{
		Version:  nextVersion,
		SSTables: names,
	}); err != nil {
		_ = newFile.Close()
		_ = os.Remove(newFile.FileName)
		return err
	}

	// 4. Add new SSTable at index 0.
	kv.main = append([]sstables.SortedFile{newFile}, kv.main...)
	kv.version = nextVersion

	// 5. Truncate WAL and clear MemTable.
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

func syncDir(file string) error {
	flags := os.O_RDONLY | syscall.O_DIRECTORY

	dirfd, err := syscall.Open(path.Dir(file), flags, 0o644)
	if err != nil {
		return err
	}
	defer syscall.Close(dirfd)
	return syscall.Fsync(dirfd)
}
