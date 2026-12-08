package sstables

import (
	"bytes"
	"encoding/binary"
	"errors"
)

func (file *SortedFile) index(pos int) (key []byte, val []byte, deleted bool, err error) {
	var buf [8]byte
	if _, err = file.fp.ReadAt(buf[:], int64(8+8*pos)); err != nil {
		return nil, nil, false, err
	}
	// KV offset
	offset := int64(binary.LittleEndian.Uint64(buf[:]))
	if int64(8+8*file.nkeys) > offset {
		return nil, nil, false, errors.New("corrupted file")
	}
	var header [9]byte
	if _, err = file.fp.ReadAt(header[:], offset); err != nil {
		return nil, nil, false, err
	}

	keyLen := int32(binary.LittleEndian.Uint32(header[0:4]))
	valLen := int32(binary.LittleEndian.Uint32(header[4:8]))
	deleted = header[8] == 1

	key = make([]byte, keyLen)
	if _, err = file.fp.ReadAt(key[:], offset+9); err != nil {
		return nil, nil, false, err
	}

	val = make([]byte, valLen)
	if _, err = file.fp.ReadAt(val, offset+8+int64(keyLen)); err != nil {
		return nil, nil, false, err
	}

	return key, val, deleted, nil

}

func (file *SortedFile) Seek(key []byte) (SortedKVIter, error) {
	left, right := 0, file.nkeys

	for left < right {
		mid := left + (right-left)/2

		k, _, _, err := file.index(mid)
		if err != nil {
			return nil, err
		}

		if bytes.Compare(k, key) < 0 {
			left = mid + 1
		} else {
			right = mid
		}
	}

	iter := &SortedFileIter{
		file: file,
		pos:  left,
	}

	if iter.Valid() {
		k, v, deleted, err := file.index(iter.pos)
		if err != nil {
			return nil, err
		}

		iter.key = k
		iter.val = v
		iter.deleted = deleted

	}

	return iter, nil
}
