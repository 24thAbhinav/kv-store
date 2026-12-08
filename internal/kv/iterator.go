package kv

type SortedArrayIter struct {
	keys    [][]byte
	vals    [][]byte
	deleted []bool
	pos     int // position
}

// func (kv *KV) Seek(key []byte) (sstables.SortedKVIter, error) {
// 	return kv.mem.Seek(key)

// 	// pos, _ := slices.BinarySearchFunc(kv.mem.keys, key, bytes.Compare)
// 	// return &SortedArrayIter{keys: kv.mem.keys, vals: kv.mem.vals, pos: pos}, nil
// }

func (iter *SortedArrayIter) Valid() bool {
	return 0 <= iter.pos && iter.pos < len(iter.keys)
}
func (iter *SortedArrayIter) Key() []byte {
	if !iter.Valid() {
		return nil
	}
	return iter.keys[iter.pos]
}
func (iter *SortedArrayIter) Val() []byte {
	if !iter.Valid() {
		return nil
	}
	return iter.vals[iter.pos]
}

func (iter *SortedArrayIter) Next() error {
	if iter.pos < len(iter.keys) {
		iter.pos++
	}
	return nil
}
func (iter *SortedArrayIter) Prev() error {
	if iter.pos >= 0 {
		iter.pos--
	}
	return nil
}

func (iter *SortedArrayIter) Deleted() bool {
	return iter.Valid() && iter.deleted[iter.pos]
}
