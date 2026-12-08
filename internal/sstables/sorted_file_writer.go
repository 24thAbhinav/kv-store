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
//[ key length | val length | key data | val data ]
//    4bytes       4bytes

func (file *SortedFile) CreateFromSorted(kv SortedKV) error {
	iter, err := kv.Iter()
	if err != nil {
		return err
	}

	n := 0

	// counting valid enteries (removing the tombstone ones)
	for iter.Valid() {
		if !iter.Deleted() {
			n++
		}
		if err := iter.Next(); err != nil {
			return err
		}
	}

	fp, err := os.Create(file.FileName)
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
		if iter.Deleted() {
			if err := iter.Next(); err != nil {
				_ = fp.Close()
				return err
			}
			continue
		}

		key := iter.Key()

		value := iter.Val()

		keyLen := len(key)
		valueLen := len(value)

		record := make([]byte, 8+keyLen+valueLen)

		binary.LittleEndian.PutUint32(record[0:4], uint32(keyLen))
		binary.LittleEndian.PutUint32(record[4:8], uint32(valueLen))

		copy(record[8:8+keyLen], key)
		copy(record[8+keyLen:], value)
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
