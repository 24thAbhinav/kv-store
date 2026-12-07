package kv

import (
	"bytes"
	"kvstore/internal/sstables"
)

type RangedKVIter struct {
	kvIter sstables.SortedKVIter
	stop   []byte
	desc   bool
}

func (iter *RangedKVIter) Key() []byte {
	return iter.kvIter.Key()
}

func (iter *RangedKVIter) Val() []byte {
	return iter.kvIter.Val()
}

func (iter *RangedKVIter) Valid() bool {
	if !iter.kvIter.Valid() {
		return false
	}

	r := bytes.Compare(iter.kvIter.Key(), iter.stop)

	if iter.desc && r < 0 {
		return false
	} else if !iter.desc && r > 0 {
		return false
	}

	return true
}

func (iter *RangedKVIter) Next() error {
	if !iter.kvIter.Valid() {
		return nil
	}
	if iter.desc {
		return iter.kvIter.Prev()
	}

	return iter.kvIter.Next()
}

// Range works on encoded keys because their byte order matches key order.
func (kv *KV) Range(start, stop []byte, desc bool) (*RangedKVIter, error) {
	iter, err := kv.Seek(start)

	if err != nil {
		return nil, err
	}

	if desc {
		if !iter.Valid() || bytes.Compare(iter.Key(), start) > 0 {
			iter.Prev()
		}
	}

	return &RangedKVIter{
		kvIter: iter,
		stop:   stop,
		desc:   desc,
	}, nil
}
