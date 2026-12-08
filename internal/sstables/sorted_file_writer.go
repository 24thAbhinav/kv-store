package sstables

import (
	"encoding/binary"
	"os"
)

//SStable
// write the entire KV in map to the file
//ss tanle format
// [ n keys | offset1 | offset2 | ... | offsetn | KV1 | KV2 | ... | KVn ]
//   8bytes   8bytes

//KV1/KV2 format
//[ key length | val length | deleted | key data | val data ]
//    4bytes       4bytes		1

func (file *SortedFile) CreateFromSorted(kv SortedKV) error {
	iter, err := kv.Iter()
	if err != nil {
		return err
	}

	n := 0

	// Count all entries; tombstones are stored in the SSTable too.
	for iter.Valid() {
		n++

		if err := iter.Next(); err != nil {
			return err
		}
	}

	// O_EXCL: a name collision must fail instead of truncating an existing
	// SSTable.
	fp, err := os.OpenFile(file.FileName, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	file.fp = fp
	file.nkeys = n

	var count [8]byte
	binary.LittleEndian.PutUint64(count[:], uint64(n))
	if _, err := fp.WriteAt(count[:], 0); err != nil {
		_ = fp.Close()
		return err
	}
	// Header: 8 bytes for count + 8 bytes per offset.
	dataStart := int64(8 + n*8)
	offset := dataStart

	iter, err = kv.Iter()
	if err != nil {
		_ = fp.Close()
		return err
	}

	for i := 0; iter.Valid(); {

		key := iter.Key()

		value := iter.Val()
		deleted := iter.Deleted()

		keyLen := len(key)
		valueLen := len(value)

		record := make([]byte, 9+keyLen+valueLen)

		binary.LittleEndian.PutUint32(record[0:4], uint32(keyLen))
		binary.LittleEndian.PutUint32(record[4:8], uint32(valueLen))
		if deleted {
			record[8] = 1
		}

		copy(record[9:9+keyLen], key)
		copy(record[9+keyLen:], value)

		var offsetBuf [8]byte
		binary.LittleEndian.PutUint64(offsetBuf[:], uint64(offset))

		if _, err := fp.WriteAt(offsetBuf[:], int64(8+i*8)); err != nil {
			_ = fp.Close()
			return err
		}
		if _, err := fp.WriteAt(record[:], offset); err != nil {
			_ = fp.Close()
			return err
		}
		offset += int64(len(record))
		if err := iter.Next(); err != nil {
			_ = fp.Close()
			return err
		}
		i++
	}
	if err := fp.Sync(); err != nil {
		_ = fp.Close()
		return err
	}
	return nil
}
