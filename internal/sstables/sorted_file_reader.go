package sstables

import (
	"bytes"
	"encoding/binary"
	"errors"
)

func (file *SortedFile) index(pos int) (key []byte, val []byte, err error) {
	var buf [8]byte
	if _, err = file.fp.ReadAt(buf[:], int64(8+8*pos)); err != nil {
		return nil, nil, err
	}
	// KV offset
	offset := int64(binary.LittleEndian.Uint64(buf[:]))
	if int64(8+8*file.nkeys) > offset {
		return nil, nil, errors.New("corrupted file")
	}
	// read KV
	if _, err = file.fp.ReadAt(buf[:], offset); err != nil {
		return nil, nil, err
	}

	keyLen := int32(binary.LittleEndian.Uint32(buf[0:4]))
	valLen := int32(binary.LittleEndian.Uint32(buf[4:]))

	key = make([]byte, keyLen)
	if _, err = file.fp.ReadAt(key[:], offset+8); err != nil {
		return nil, nil, err
	}

	val = make([]byte, valLen)
	if _, err = file.fp.ReadAt(val, offset+8+int64(keyLen)); err != nil {
		return nil, nil, err
	}

	return key, val, nil

	// TODO
}

func (file *SortedFile) Seek(key []byte) (SortedKVIter, error) {
	left, right := 0, file.nkeys

	for left < right {
		mid := left + (right-left)/2

		k, _, err := file.index(mid)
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
		k, v, err := file.index(iter.pos)
		if err != nil {
			return nil, err
		}

		iter.key = k
		iter.val = v
	}

	return iter, nil
}
